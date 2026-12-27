package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// steerWork 对已进入终态的意图纠偏必然落空（work 已结束）。fallback 必须把纠偏
// 内容转成一条接续意图，继承原意图的资产锚点与接续链，而不是让指令白写。
func TestSteerFallbackToIntent(t *testing.T) {
	d := testDB(t)
	task, err := d.CreateTask("steer 接续", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	store := d.Exploration(task.ExplorationID)
	tools := NewToolSet(store, "planner")
	tools.SetTaskID(task.ID)

	origID, err := tools.addOneIntent(intentItem{
		Summary:  "验证 dinosn-poc-kpin PoC",
		AssetIDs: []json.RawMessage{int64Raw(12345)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetIntentState(origID, "exhausted"); err != nil {
		t.Fatal(err)
	}
	orig, _ := store.GetNode(origID)

	msg := "别再 git clone，改用 curl 下载 zip 或手工构造 PoC"
	newID, err := tools.steerFallbackToIntent(orig, msg)
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if newID <= 0 {
		t.Fatalf("fallback 应返回新建意图 id，got %d", newID)
	}

	nn, err := store.GetNode(newID)
	if err != nil || nn == nil {
		t.Fatalf("新意图不可读: %v", err)
	}
	if nn.State != "open" {
		t.Fatalf("新意图 state=%s 应为 open", nn.State)
	}
	if got := nodeSummary(nn); !strings.Contains(got, fmt.Sprintf("#%d", origID)) {
		t.Fatalf("新意图 summary 应标明接续原意图 #%d，got %q", origID, got)
	}
	// 接续链 + 资产锚点 + 纠偏内容都要带下去。
	var np struct {
		Continues  []json.RawMessage `json:"continues"`
		Hypothesis string            `json:"hypothesis"`
	}
	_ = json.Unmarshal(nn.Payload, &np)
	if got := pidList(np.Continues); len(got) != 1 || got[0] != origID {
		t.Fatalf("新意图应接续原意图 #%d，got %v", origID, got)
	}
	if got := intentAssetIDs(nn); len(got) != 1 || got[0] != 12345 {
		t.Fatalf("新意图应继承资产锚点 [12345]，got %v", got)
	}
	if np.Hypothesis != msg {
		t.Fatalf("新意图 hypothesis 应承载纠偏内容，got %q", np.Hypothesis)
	}
}

// handler 层面：终态意图 → 自动接续；open 意图 → 保留原错误不新建；运行中 → 正常注入。
func TestSteerWorkToolFallbackRouting(t *testing.T) {
	d := testDB(t)
	task, err := d.CreateTask("steer 路由", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	store := d.Exploration(task.ExplorationID)
	tools := NewToolSet(store, "planner")
	tools.SetTaskID(task.ID)

	exhaustedID, err := tools.addOneIntent(intentItem{Summary: "已收尾的方向"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetIntentState(exhaustedID, "exhausted"); err != nil {
		t.Fatal(err)
	}
	openID, err := tools.addOneIntent(intentItem{Summary: "待领取的方向"})
	if err != nil {
		t.Fatal(err)
	}
	// openID 保持 open（未设终态）。

	tools.steerWork = func(id int64, msg string) error {
		return fmt.Errorf("意图 %d 当前没有运行中的 work（可能已结束或未被领取）", id)
	}
	tool := tools.steerWorkTool()

	// 1) 终态 → fallback 接续。
	in, _ := json.Marshal(map[string]any{"intent_id": exhaustedID, "message": "改走 curl"})
	res, err := tool.Call(context.Background(), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if txt := toolResultText(t, res); !strings.Contains(txt, "已自动改为新建接续意图") {
		t.Fatalf("终态意图应 fallback 接续，got: %s", txt)
	}

	// 2) open（未运行也未结束）→ 不 fallback，保留原错误。
	in2, _ := json.Marshal(map[string]any{"intent_id": openID, "message": "聚焦 Y"})
	res2, err := tool.Call(context.Background(), in2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if txt := toolResultText(t, res2); !strings.Contains(txt, "没有运行中的 work") {
		t.Fatalf("open 意图应返回原错误而非接续，got: %s", txt)
	}

	// 3) 运行中（steer 成功）→ 正常注入，不新建。
	tools.steerWork = func(id int64, msg string) error { return nil }
	res3, err := tool.Call(context.Background(), in2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if txt := toolResultText(t, res3); !strings.Contains(txt, "已向意图") {
		t.Fatalf("运行中意图应正常注入，got: %s", txt)
	}
}

// isTerminalIntentState 必须与 db 层终态口径一致，且把 deleted 排除在外。
func TestIsTerminalIntentState(t *testing.T) {
	for _, s := range []string{"done", "blocked", "exhausted", "stopped"} {
		if !isTerminalIntentState(s) {
			t.Errorf("%s 应判为终态", s)
		}
	}
	for _, s := range []string{"", "open", "running", "paused", "pending", "deleted"} {
		if isTerminalIntentState(s) {
			t.Errorf("%s 不应判为终态", s)
		}
	}
}
