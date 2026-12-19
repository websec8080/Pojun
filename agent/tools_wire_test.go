package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// wireUseDirect 是「直连是否允许」的唯一闸门：默认（未注入）必须禁用，direct:true
// 只能在上层开关真正打开时才生效——保证所有出站默认走记录代理。
func TestWireUseDirectGating(t *testing.T) {
	prev := wireDirectAllowed
	defer func() { wireDirectAllowed = prev }()

	wireDirectAllowed = nil
	if wireUseDirect(true) {
		t.Fatal("未注入闸门时 direct:true 应被忽略（默认禁用直连）")
	}
	if wireUseDirect(false) {
		t.Fatal("direct:false 永远不走直连")
	}

	wireDirectAllowed = func() bool { return true }
	if !wireUseDirect(true) {
		t.Fatal("闸门开启且 direct:true 应走直连")
	}
	if wireUseDirect(false) {
		t.Fatal("direct:false 即使闸门开启也不直连")
	}

	wireDirectAllowed = func() bool { return false }
	if wireUseDirect(true) {
		t.Fatal("闸门关闭时 direct:true 应被忽略")
	}
}

func TestClampWireTimeout(t *testing.T) {
	if got := clampWireTimeout(0); got != defaultWireTimeoutMS {
		t.Fatalf("clamp(0)=%d, want %d", got, defaultWireTimeoutMS)
	}
	if got := clampWireTimeout(-5); got != defaultWireTimeoutMS {
		t.Fatalf("clamp(-5)=%d, want %d", got, defaultWireTimeoutMS)
	}
	if got := clampWireTimeout(123); got != 123 {
		t.Fatalf("clamp(123)=%d, want 123", got)
	}
	if got := clampWireTimeout(999999); got != maxWireTimeoutMS {
		t.Fatalf("clamp(999999)=%d, want %d", got, maxWireTimeoutMS)
	}
}

// Body 用 string 而非 []byte，避免 encoding/json 把 body 当 base64 解。这里锁住
// 该契约：包含 NUL 字节的 body 经 toWire 后逐字节保留，重复 header 不合并。
func TestWireToolRequestToWire(t *testing.T) {
	r := wireToolRequest{
		URL:    "http://x/",
		Method: "POST",
		Headers: []wireToolHeader{
			{Name: "X-A", Value: "1"},
			{Name: "X-A", Value: "2"},
		},
		Body:          "a\x00b",
		TLSServerName: "sni.example",
		TimeoutMS:     0,
	}
	w := r.toWire()
	if w.Method != "POST" {
		t.Fatalf("Method=%q", w.Method)
	}
	if string(w.Body) != "a\x00b" {
		t.Fatalf("Body 被改写（疑似 base64 解）：%q", w.Body)
	}
	if len(w.Headers) != 2 || w.Headers[0].Name != "X-A" || w.Headers[1].Value != "2" {
		t.Fatalf("Headers 顺序/重复未保留：%+v", w.Headers)
	}
	if w.TLSServerName != "sni.example" {
		t.Fatalf("TLSServerName=%q", w.TLSServerName)
	}
	if w.TimeoutMS != defaultWireTimeoutMS {
		t.Fatalf("TimeoutMS=%d, want %d", w.TimeoutMS, defaultWireTimeoutMS)
	}
}

// 空 URL 必须在参数校验层拦下，而不是把空请求拨出去。
func TestRawHTTPToolRequiresURL(t *testing.T) {
	ts := &ToolSet{}
	res, err := ts.rawHTTPTool().Call(context.Background(), json.RawMessage(`{"method":"GET"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Flatten(), "url 必填") {
		t.Fatalf("空 URL 未拦截：%s", res.Flatten())
	}
}

// race_http 的 mode 必须是两种白名单值之一。
func TestRaceHTTPToolValidatesMode(t *testing.T) {
	ts := &ToolSet{}
	res, err := ts.raceHTTPTool().Call(context.Background(), json.RawMessage(`{"mode":"nope"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Flatten(), "mode 必须是") {
		t.Fatalf("非法 mode 未拦截：%s", res.Flatten())
	}
}
