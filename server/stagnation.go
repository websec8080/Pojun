package server

import (
	"log"
	"sort"
	"sync"
	"time"

	"github.com/chu0119/pojun/traffic"
)

// 流量停滞观察器（v0.13 移植，去 jepa）：把录制代理的每个响应喂给
// StagnationTracker，按 (host, method, template) 判「同一响应结构反复出现」，
// 并维护 host → 最近一次新签名时间的映射，供 autopilot 判定任务是否仍在探索
// 新端点（区别于空转重试）。
//
// 录制代理是任务无关的（traffic 行没有 task_id），所以这里只做 host 级记账；
// 任务归属由 autopilot 用 scope 匹配（novelInScope）完成——不在这里臆造归属。
const (
	maxNovelHosts      = 4096
	maxNovelHostsCheck = 256
)

type stagnationWatch struct {
	tracker   *traffic.StagnationTracker
	mu        sync.Mutex
	hostNovel map[string]time.Time // host → 最近一次 Novelty 时间
	now       func() time.Time
}

func newStagnationWatch() *stagnationWatch {
	return &stagnationWatch{
		tracker:   traffic.NewStagnationTracker(0),
		hostNovel: map[string]time.Time{},
		now:       time.Now,
	}
}

// startStagnationWatch 把停滞观察器挂到录制代理的观察者上。traffic 未开启时不调用。
func (m *Manager) startStagnationWatch() {
	if m == nil || m.traffic == nil {
		return
	}
	m.stagnation = newStagnationWatch()
	m.traffic.AddObserver(m.stagnation.observed)
}

// observed 是 traffic.AddObserver 的回调，跑在录制 goroutine 上——必须快、不阻塞。
func (w *stagnationWatch) observed(o traffic.Observed) {
	if w == nil || o.Host == "" {
		return
	}
	skeleton, headerFP := traffic.SignatureOf(o.Status, o.RespHeader, o.RespBody)
	ev := w.tracker.Observe(traffic.StagnationSample{
		Host: o.Host, Method: o.Method, Template: o.Template,
		StatusCode: o.Status, Skeleton: skeleton, HeaderFP: headerFP,
		ContentType: o.RespHeader.Get("Content-Type"),
		Body:        o.RespBody, BodyTruncated: o.RespBodyTruncated,
	})
	if ev.Novelty {
		w.noteNovel(o.Host)
	}
	if ev.Warn {
		log.Printf("[stagnation] %s %s%s 连续 %d 次同一响应结构（tier %d）——疑似空转重试",
			ev.Key.Method, ev.Key.Host, ev.Key.Template, ev.Consecutive, ev.Tier)
	}
}

func (w *stagnationWatch) noteNovel(host string) {
	now := w.now()
	w.mu.Lock()
	if w.hostNovel == nil {
		w.hostNovel = map[string]time.Time{}
	}
	w.hostNovel[host] = now
	if len(w.hostNovel) > maxNovelHosts {
		for k := range w.hostNovel {
			delete(w.hostNovel, k)
			break
		}
	}
	w.mu.Unlock()
}

// novelHostsSince 返回自 t0 起产生过新响应签名的 host，最新在前，封顶
// maxNovelHostsCheck 个。autopilot 用它判断某任务 scope 内的 host 是否有新进展。
func (w *stagnationWatch) novelHostsSince(t0 time.Time) []string {
	if w == nil {
		return nil
	}
	type kv struct {
		h string
		t time.Time
	}
	w.mu.Lock()
	arr := make([]kv, 0, len(w.hostNovel))
	for h, t := range w.hostNovel {
		if t.After(t0) {
			arr = append(arr, kv{h, t})
		}
	}
	w.mu.Unlock()
	sort.Slice(arr, func(i, j int) bool { return arr[i].t.After(arr[j].t) })
	if len(arr) > maxNovelHostsCheck {
		arr = arr[:maxNovelHostsCheck]
	}
	out := make([]string, len(arr))
	for i := range arr {
		out[i] = arr[i].h
	}
	return out
}
