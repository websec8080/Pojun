package server

// 峰谷价调度与重启自动恢复（#99）。
//
// 两个功能共用一个调度 goroutine：
//   1. peak_valley_enabled=true 时，在高峰时段自动暂停所有非用户暂停的运行中
//      任务（写 peak_hold=true），退出高峰时自动恢复（清 peak_hold）。
//   2. auto_resume_on_restart=true 时，服务启动后自动恢复之前处于 running
//      状态的任务（restoreTaskRuntimes 已重置残留意图，这里补 Engine.Resume）。

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
)

const (
	peakValleyTickInterval   = 5 * time.Minute
	settingPeakValleyEnabled = "peak_valley_enabled"
	settingPeakWindows       = "peak_windows"
	settingPeakStart         = "peak_start"
	settingPeakEnd           = "peak_end"
	settingPeakTimezone      = "peak_timezone"
	settingAutoResumeRestart = "auto_resume_on_restart"
)

// peakValleySettings holds the current peak-valley configuration.
type peakValleySettings struct {
	Enabled  bool
	Windows  []string // 多窗口 ["09:00-12:00","14:00-18:00"]，优先于 Start/End
	Start    string   // "HH:MM"，旧字段，仅当 Windows 为空时兜底
	End      string   // "HH:MM"，旧字段，仅当 Windows 为空时兜底
	Timezone string   // IANA name or "" = system local
}

func (s *Server) loadPeakValleySettings() peakValleySettings {
	out := peakValleySettings{
		Enabled:  false,
		Start:    "22:00",
		End:      "06:00",
		Timezone: "",
	}
	if s == nil || s.m == nil || s.m.pg == nil {
		return out
	}
	out.Enabled = s.m.pg.GetBool(settingPeakValleyEnabled, false)
	if v, ok, _ := s.m.pg.GetSetting(settingPeakWindows); ok && strings.TrimSpace(v) != "" {
		var ws []string
		if err := json.Unmarshal([]byte(v), &ws); err == nil {
			out.Windows = ws
		}
	}
	if v, ok, _ := s.m.pg.GetSetting(settingPeakStart); ok && v != "" {
		out.Start = v
	}
	if v, ok, _ := s.m.pg.GetSetting(settingPeakEnd); ok && v != "" {
		out.End = v
	}
	if v, ok, _ := s.m.pg.GetSetting(settingPeakTimezone); ok {
		out.Timezone = v
	}
	return out
}

// autoResumeRestart reports whether running tasks should be auto-resumed on
// restart. Default true (autonomous operation is the platform's core value).
func (s *Server) autoResumeRestart() bool {
	if s == nil || s.m == nil || s.m.pg == nil {
		return true
	}
	return s.m.pg.GetBool(settingAutoResumeRestart, true)
}

// parseHHMM parses "HH:MM" into hours and minutes.
func parseHHMM(s string) (int, int, error) {
	s = strings.TrimSpace(s)
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid time format %q (want HH:MM)", s)
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil || h < 0 || h > 23 {
		return 0, 0, fmt.Errorf("invalid hour in %q", s)
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil || m < 0 || m > 59 || len(parts[1]) != 2 {
		return 0, 0, fmt.Errorf("invalid minute in %q", s)
	}
	return h, m, nil
}

// windowContains reports whether curMin (minutes since midnight) falls inside
// the window [startMin, endMin). Handles cross-midnight windows.
func windowContains(curMin, startMin, endMin int) bool {
	if startMin == endMin {
		return false
	}
	if startMin < endMin {
		return curMin >= startMin && curMin < endMin
	}
	return curMin >= startMin || curMin < endMin
}

// parseWindow parses "HH:MM-HH:MM" into start/end minutes since midnight.
func parseWindow(w string) (int, int, error) {
	w = strings.TrimSpace(w)
	parts := strings.SplitN(w, "-", 2)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("窗口格式应为 HH:MM-HH:MM，实际 %q", w)
	}
	sh, sm, err := parseHHMM(parts[0])
	if err != nil {
		return 0, 0, err
	}
	eh, em, err := parseHHMM(parts[1])
	if err != nil {
		return 0, 0, err
	}
	return sh*60 + sm, eh*60 + em, nil
}

// isPeakNow returns true when the current time in the configured timezone falls
// within any peak window. Multi-window (Windows) takes precedence; otherwise the
// legacy single window (Start/End) is used. Handles cross-midnight windows.
func isPeakNow(cfg peakValleySettings) bool {
	if !cfg.Enabled {
		return false
	}
	loc := time.Local
	if cfg.Timezone != "" {
		if l, lErr := time.LoadLocation(cfg.Timezone); lErr == nil {
			loc = l
		}
	}
	now := time.Now().In(loc)
	return isPeakAtMinutes(cfg, now.Hour()*60+now.Minute())
}

// isPeakAtMinutes reports whether the given minute-of-day is inside any peak
// window. Pure (time-free) core so it can be unit-tested directly.
func isPeakAtMinutes(cfg peakValleySettings, curMin int) bool {
	if !cfg.Enabled {
		return false
	}
	if len(cfg.Windows) > 0 {
		for _, w := range cfg.Windows {
			startMin, endMin, err := parseWindow(w)
			if err != nil {
				continue
			}
			if windowContains(curMin, startMin, endMin) {
				return true
			}
		}
		return false
	}

	sh, sm, err := parseHHMM(cfg.Start)
	if err != nil {
		return false
	}
	eh, em, err := parseHHMM(cfg.End)
	if err != nil {
		return false
	}
	return windowContains(curMin, sh*60+sm, eh*60+em)
}

// startPeakValleyScheduler runs a background goroutine that checks the peak
// window and pauses/resumes tasks accordingly.
func (s *Server) startPeakValleyScheduler(ctx context.Context) {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	s.goBackground(func() {
		ticker := time.NewTicker(peakValleyTickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.peakValleyTick()
			}
		}
	})
	s.goBackground(func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
		s.peakValleyTick()
	})
}

// peakValleyTick runs one scheduling pass.
func (s *Server) peakValleyTick() {
	cfg := s.loadPeakValleySettings()
	if !cfg.Enabled {
		s.releaseAllPeakHolds()
		return
	}
	if isPeakNow(cfg) {
		s.applyPeakHold()
	} else {
		s.releasePeakHold()
	}
}

func (s *Server) applyPeakHold() {
	for _, t := range s.m.List() {
		if t == nil {
			continue
		}
		lc := t.lifecycleSnapshot()
		if lc.Status != "running" || lc.Paused || lc.PeakHold {
			continue
		}
		if err := s.m.SetTaskPeakHold(t.ID, true); err != nil {
			log.Printf("[peak-valley] task %s peak_hold 写入失败: %v", t.ID, err)
			continue
		}
		s.engine.Pause(t.ID, fmt.Errorf("LLM 高峰价时段暂停（峰谷调度）"))
		log.Printf("[peak-valley] task %s 已因高峰价暂停", t.ID)
	}
}

func (s *Server) releasePeakHold() {
	for _, t := range s.m.List() {
		if t == nil {
			continue
		}
		lc := t.lifecycleSnapshot()
		if !lc.PeakHold {
			continue
		}
		if err := s.m.SetTaskPeakHold(t.ID, false); err != nil {
			log.Printf("[peak-valley] task %s peak_hold 释放失败: %v", t.ID, err)
			continue
		}
		if !lc.Paused && lc.Status == "running" {
			s.engine.Resume(t)
			log.Printf("[peak-valley] task %s 已因高峰价结束恢复", t.ID)
		}
	}
}

func (s *Server) releaseAllPeakHolds() {
	for _, t := range s.m.List() {
		if t == nil {
			continue
		}
		lc := t.lifecycleSnapshot()
		if !lc.PeakHold {
			continue
		}
		if err := s.m.SetTaskPeakHold(t.ID, false); err != nil {
			continue
		}
		if !lc.Paused && lc.Status == "running" {
			s.engine.Resume(t)
			log.Printf("[peak-valley] 功能已关闭，task %s 释放 peak_hold 并恢复", t.ID)
		}
	}
}

// applyPeakHoldToNewTask marks a newly created task with peak_hold if the
// current time is in the peak window.
func (s *Server) applyPeakHoldToNewTask(taskID string) {
	cfg := s.loadPeakValleySettings()
	if !cfg.Enabled || !isPeakNow(cfg) {
		return
	}
	if err := s.m.SetTaskPeakHold(taskID, true); err != nil {
		log.Printf("[peak-valley] 新任务 %s peak_hold 写入失败: %v", taskID, err)
		return
	}
	log.Printf("[peak-valley] 新任务 %s 在高峰期创建，已标记 peak_hold", taskID)
}

// autoResumeRunningTasks resumes tasks that were running before the server
// went down. Called from restoreTaskRuntimes after stale intents are reset.
func (s *Server) autoResumeRunningTasks() {
	if !s.autoResumeRestart() {
		log.Printf("[engine] auto_resume_on_restart=false，跳过运行中任务自动恢复")
		return
	}
	resumed := 0
	for _, t := range s.m.List() {
		if t == nil {
			continue
		}
		lc := t.lifecycleSnapshot()
		if lc.Status != "running" || lc.Paused || lc.PeakHold || lc.Queued {
			continue
		}
		s.engine.Resume(t)
		resumed++
		log.Printf("[engine] task %s 重启后自动恢复", t.ID)
	}
	if resumed > 0 {
		log.Printf("[engine] 共恢复 %d 个运行中任务", resumed)
	}
}

// peakSettingStr reads a string setting with a default fallback.
func (s *Server) peakSettingStr(key, def string) string {
	if s == nil || s.m == nil || s.m.pg == nil {
		return def
	}
	if v, ok, _ := s.m.pg.GetSetting(key); ok && v != "" {
		return v
	}
	return def
}

// peakValleyHoldBlocks reports whether the task should be paused due to
// user pause or peak-valley hold.
func peakValleyHoldBlocks(paused, peakHold bool) bool {
	return paused || peakHold
}

// peakWindowsSetting reads the multi-window setting as a string slice. Returns
// nil when unset or malformed, so callers can fall back to legacy fields.
func (s *Server) peakWindowsSetting() []string {
	if s == nil || s.m == nil || s.m.pg == nil {
		return nil
	}
	if v, ok, _ := s.m.pg.GetSetting(settingPeakWindows); ok && strings.TrimSpace(v) != "" {
		var ws []string
		if err := json.Unmarshal([]byte(v), &ws); err == nil {
			return ws
		}
	}
	return nil
}
