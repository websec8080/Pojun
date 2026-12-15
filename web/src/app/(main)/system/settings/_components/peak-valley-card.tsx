"use client";

import * as React from "react";

import { ClockIcon, Loader2Icon, PlusIcon, RotateCcwIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { api } from "@/lib/api";
import type { Settings } from "@/lib/types";
import { cn } from "@/lib/utils";

type WindowRow = { start: string; end: string };

function splitWindow(w: string): WindowRow {
  const idx = w.indexOf("-");
  if (idx < 0) return { start: w, end: "" };
  return { start: w.slice(0, idx), end: w.slice(idx + 1) };
}

/** 峰谷价调度与重启自动恢复设置卡片。 */
export function PeakValleyCard({ className }: { className?: string }) {
  const [enabled, setEnabled] = React.useState(false);
  const [windows, setWindows] = React.useState<WindowRow[]>([]);
  const [peakTimezone, setPeakTimezone] = React.useState("");
  const [autoResume, setAutoResume] = React.useState(true);
  const [loading, setLoading] = React.useState(true);
  const [saving, setSaving] = React.useState(false);

  function applySettings(s: Settings) {
    setEnabled(!!s.peak_valley_enabled);
    setPeakTimezone(s.peak_timezone ?? "");
    setAutoResume(s.auto_resume_on_restart !== false);
    const ws =
      Array.isArray(s.peak_windows) && s.peak_windows.length > 0
        ? s.peak_windows.map(splitWindow)
        : [{ start: s.peak_start ?? "22:00", end: s.peak_end ?? "06:00" }];
    setWindows(ws);
  }

  React.useEffect(() => {
    let alive = true;
    api
      .settings()
      .then((s) => {
        if (alive) applySettings(s);
      })
      .catch(() => {})
      .finally(() => { if (alive) setLoading(false); });
    return () => { alive = false; };
  }, []);

  async function save(patch: Partial<Settings>) {
    setSaving(true);
    try {
      const s = await api.setSettings(patch);
      applySettings(s);
    } catch (e) {
      toast.error(`保存失败：${(e as Error).message}`);
    } finally {
      setSaving(false);
    }
  }

  function saveWindows() {
    const out: string[] = [];
    for (const row of windows) {
      const s = row.start.trim();
      const e = row.end.trim();
      if (s === "" && e === "") continue;
      if (s === "" || e === "") {
        toast.error("每个窗口的开始与结束时间必须同时填写");
        return;
      }
      out.push(`${s}-${e}`);
    }
    void save({ peak_windows: out, peak_timezone: peakTimezone });
  }

  const summary = !enabled
    ? "未启用"
    : windows.length > 0
      ? windows.map((w) => `${w.start}–${w.end}`).join("、")
      : "无高峰窗口";

  return (
    <Card className={className}>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <ClockIcon className="size-4" /> 峰谷价调度与自动恢复
          {!loading && (
            <Badge variant={enabled ? "secondary" : "outline"} className="ml-auto px-1.5 py-0 text-[10px]">
              {summary}
            </Badge>
          )}
        </CardTitle>
        <CardDescription className="text-xs">
          高峰期自动暂停所有运行中任务（不改用户暂停），低谷期自动恢复。
          支持多个高峰窗口；未设置任何窗口时回退到旧字段 22:00–06:00。
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        {/* 峰谷调度开关 */}
        <div className="flex items-center justify-between gap-3">
          <div className="grid gap-0.5">
            <Label htmlFor="pv-enabled" className="text-sm">启用峰谷价调度</Label>
            <p className="text-muted-foreground text-xs">
              开启后，高峰期自动暂停任务、低谷期自动恢复。不影响手动暂停。
            </p>
          </div>
          <Switch
            id="pv-enabled"
            checked={enabled}
            onCheckedChange={(v) => void save({ peak_valley_enabled: v })}
            disabled={loading || saving}
          />
        </div>

        {/* 高峰窗口列表 */}
        <div className={cn("grid gap-3 transition-opacity", !enabled && "pointer-events-none opacity-40")}>
          <div className="grid gap-2">
            <Label className="text-xs">高峰时段窗口（开始 – 结束）</Label>
            {windows.map((row, i) => (
              <div key={i} className="flex items-center gap-2">
                <Input
                  type="time" value={row.start}
                  onChange={(e) => setWindows((prev) => prev.map((w, j) => (j === i ? { ...w, start: e.target.value } : w)))}
                  disabled={loading || !enabled}
                  className="w-full font-mono text-sm"
                  aria-label={`窗口 ${i + 1} 开始时间`}
                />
                <span className="text-muted-foreground text-sm">–</span>
                <Input
                  type="time" value={row.end}
                  onChange={(e) => setWindows((prev) => prev.map((w, j) => (j === i ? { ...w, end: e.target.value } : w)))}
                  disabled={loading || !enabled}
                  className="w-full font-mono text-sm"
                  aria-label={`窗口 ${i + 1} 结束时间`}
                />
                <Button
                  size="icon" variant="ghost" className="size-8 shrink-0"
                  disabled={loading || saving || !enabled}
                  onClick={() => setWindows((prev) => prev.filter((_, j) => j !== i))}
                  aria-label={`删除窗口 ${i + 1}`}
                >
                  <Trash2Icon className="size-4" />
                </Button>
              </div>
            ))}
            <Button
              size="sm" variant="outline" className="w-fit"
              disabled={loading || saving || !enabled}
              onClick={() => setWindows((prev) => [...prev, { start: "", end: "" }])}
            >
              <PlusIcon className="size-4" /> 添加窗口
            </Button>
          </div>

          <div className="grid gap-1.5">
            <Label htmlFor="pv-tz" className="text-xs">时区（IANA 名称，留空 = 系统时区）</Label>
            <Input
              id="pv-tz" value={peakTimezone}
              onChange={(e) => setPeakTimezone(e.target.value)}
              placeholder="Asia/Shanghai"
              disabled={loading || !enabled}
              className="w-full font-mono text-sm"
            />
          </div>
          <Button
            size="sm" variant="outline" className="w-fit"
            disabled={loading || saving || !enabled}
            onClick={() => saveWindows()}
          >
            {saving ? <Loader2Icon className="animate-spin" /> : null} 保存高峰窗口
          </Button>
        </div>

        {/* 重启自动恢复 */}
        <div className="flex items-center justify-between gap-3 border-t pt-3">
          <div className="grid gap-0.5">
            <Label htmlFor="pv-resume" className="flex items-center gap-1.5 text-sm">
              <RotateCcwIcon className="size-3.5" /> 重启后自动恢复任务
            </Label>
            <p className="text-muted-foreground text-xs">
              服务重启后，之前运行中（非手动暂停）的任务自动继续执行。
            </p>
          </div>
          <Switch
            id="pv-resume"
            checked={autoResume}
            onCheckedChange={(v) => void save({ auto_resume_on_restart: v })}
            disabled={loading || saving}
          />
        </div>
      </CardContent>
    </Card>
  );
}
