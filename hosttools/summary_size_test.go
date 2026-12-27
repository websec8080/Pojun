package hosttools

import (
	"encoding/json"
	"strings"
	"testing"
)

// graph_overview 里带用途的工具清单不能把上下文撑爆——它每轮都进 prompt。
// 预算与 SummaryText 共用同一个常量：宿主工具越装越多时 Summary 会从尾部
// 截断（保住靠前的攻击面代表），而不是让 JSON 无限膨胀。
func TestSummaryStaysCompact(t *testing.T) {
	s := Summary()
	b, _ := json.Marshal(s)
	if len(b) > SummaryTextBudget {
		t.Errorf("工具清单 %d 字节，超过预算 %d，太大会撑爆每轮 prompt", len(b), SummaryTextBudget)
	}
	// 每项都必须带用途（模型要知道这个工具是干嘛的）
	avail, _ := s["available"].([]string)
	withPurpose := 0
	for _, a := range avail {
		if strings.Contains(a, ": ") {
			withPurpose++
		}
	}
	if len(avail) > 0 && withPurpose < len(avail) {
		t.Errorf("只有 %d/%d 项带用途", withPurpose, len(avail))
	}
	t.Logf("available=%d missing=%d bytes=%d", len(avail), len(s["missing"].([]string)), len(b))
}
