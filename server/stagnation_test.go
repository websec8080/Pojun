package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/chu0119/pojun/traffic"
)

func testObserved(host string, status int, body string) traffic.Observed {
	return traffic.Observed{
		Host: host, Method: "GET", Template: "/api", Status: status,
		RespHeader: http.Header{"Content-Type": {"application/json"}},
		RespBody:   []byte(body),
	}
}

// 新签名出现 → host 记为新颖；时间窗口之外 → 不再返回。
func TestStagnationWatchTracksNovelHosts(t *testing.T) {
	base := time.Unix(1000, 0)
	w := newStagnationWatch()
	w.now = func() time.Time { return base }
	w.observed(testObserved("a.example", 200, `{"x":1}`))
	w.observed(testObserved("b.example", 404, `not found`))

	hosts := w.novelHostsSince(base.Add(-time.Second))
	if len(hosts) != 2 {
		t.Fatalf("novelHostsSince = %v, want 2 hosts", hosts)
	}
	if got := w.novelHostsSince(base.Add(time.Second)); len(got) != 0 {
		t.Fatalf("novelHostsSince after last novel = %v, want empty", got)
	}
}

// 同一 host 反复同一响应不再刷新新颖时间点（Novelty 只在签名变化时触发）。
func TestStagnationWatchDoesNotRefreshOnRepeat(t *testing.T) {
	base := time.Unix(1000, 0)
	w := newStagnationWatch()
	w.now = func() time.Time { return base }
	for i := 0; i < 3; i++ {
		w.observed(testObserved("a.example", 200, `{"x":1}`))
	}
	// 最后签名时间应停在 base；base 之后无新颖 host。
	if got := w.novelHostsSince(base.Add(time.Nanosecond)); len(got) != 0 {
		t.Fatalf("重复响应不应刷新新颖时间：%v", got)
	}
}

func TestStagnationWatchEmptyHostIsNoop(t *testing.T) {
	w := newStagnationWatch()
	w.observed(traffic.Observed{})
	if got := w.novelHostsSince(time.Time{}); len(got) != 0 {
		t.Fatalf("empty host should be ignored: %v", got)
	}
}

// 防御路径：watch / assets 为 nil 时 novelInScope 必须 false，不能 panic 或误判。
func TestNovelInScopeGuards(t *testing.T) {
	e := &Engine{m: &Manager{stagnation: newStagnationWatch()}}
	if e.novelInScope("1", time.Now()) {
		t.Fatal("novelInScope with nil assets must be false")
	}
	e.m.stagnation = nil
	if e.novelInScope("1", time.Now()) {
		t.Fatal("novelInScope with nil watch must be false")
	}
	e.m.stagnation = newStagnationWatch()
	if e.novelInScope("not-a-number", time.Now()) {
		t.Fatal("novelInScope with unparsable task id must be false")
	}
}
