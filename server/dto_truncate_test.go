package server

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chu0119/pojun/db"
)

func TestTruncateNodePayloadTruncatesBodyPreservesMemberIDs(t *testing.T) {
	longBody := strings.Repeat("中", 700) // 700 个三字节汉字，远超 600 rune 上限
	raw := json.RawMessage(`{"body":"` + longBody + `","member_ids":{"facts":[8344,8363],"intents":[]}}`)

	out, truncated := truncateNodePayload(raw)
	if !truncated {
		t.Fatalf("expected truncated=true, got false")
	}

	var p struct {
		Body      string `json:"body"`
		MemberIDs struct {
			Facts   []int64 `json:"facts"`
			Intents []int64 `json:"intents"`
		} `json:"member_ids"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatalf("truncated payload is not valid JSON: %v", err)
	}
	// 截断到 600 rune + 省略号；必须是合法 UTF-8（没在汉字中间切断）。
	if !utf8.ValidString(p.Body) {
		t.Fatalf("truncated body is not valid UTF-8")
	}
	if got := len([]rune(p.Body)); got != payloadTruncateCap+1 {
		t.Fatalf("body rune count = %d, want %d", got, payloadTruncateCap+1)
	}
	// member_ids 结构字段必须原样保留（数字不丢、不被截断）。
	if len(p.MemberIDs.Facts) != 2 || p.MemberIDs.Facts[0] != 8344 || p.MemberIDs.Facts[1] != 8363 {
		t.Fatalf("member_ids.facts mangled: %v", p.MemberIDs.Facts)
	}
}

func TestTruncateNodePayloadSkipsMemberIDStrings(t *testing.T) {
	// body 触发截断 → 整个 payload 重序列化；member_ids 里即使出现超长字符串也
	// 不得被截断（结构 id，非显示文本）。
	longBody := strings.Repeat("中", 700)
	longID := strings.Repeat("x", 1000)
	raw := json.RawMessage(`{"body":"` + longBody + `","member_ids":{"facts":["` + longID + `"]}}`)

	out, truncated := truncateNodePayload(raw)
	if !truncated {
		t.Fatalf("expected truncated=true, got false")
	}
	var p struct {
		MemberIDs struct {
			Facts []string `json:"facts"`
		} `json:"member_ids"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(p.MemberIDs.Facts) != 1 || p.MemberIDs.Facts[0] != longID {
		t.Fatalf("member_ids string was truncated: got %q", p.MemberIDs.Facts)
	}
}

func TestTruncateNodePayloadShortAndNonJSONUntouched(t *testing.T) {
	short := json.RawMessage(`{"body":"ok"}`)
	out, truncated := truncateNodePayload(short)
	if truncated || string(out) != string(short) {
		t.Fatalf("short payload changed: truncated=%v out=%s", truncated, out)
	}

	nonJSON := json.RawMessage(`this is not json at all`)
	out, truncated = truncateNodePayload(nonJSON)
	if truncated || string(out) != string(nonJSON) {
		t.Fatalf("non-JSON payload changed: truncated=%v out=%s", truncated, out)
	}
}

func TestTaskNodeGraphDTOSetsFlag(t *testing.T) {
	longBody := strings.Repeat("a", 700)
	n := &db.Node{ID: 42, Kind: "digest", Payload: json.RawMessage(`{"body":"` + longBody + `"}`)}

	dto := taskNodeGraphDTO(n)
	if !dto.PayloadTruncated {
		t.Fatalf("expected PayloadTruncated=true")
	}
	if dto.Payload == "" || strings.Contains(dto.Payload, strings.Repeat("a", 700)) {
		t.Fatalf("payload not truncated: len=%d", len(dto.Payload))
	}
	// 非图谱 DTO 不得标记截断。
	full := taskNodeDTO(n)
	if full.PayloadTruncated || !strings.Contains(full.Payload, strings.Repeat("a", 700)) {
		t.Fatalf("taskNodeDTO should keep full payload, got truncated=%v len=%d", full.PayloadTruncated, len(full.Payload))
	}
}
