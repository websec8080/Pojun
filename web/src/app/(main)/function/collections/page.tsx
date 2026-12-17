"use client";

import * as React from "react";

import { FolderSyncIcon, RefreshCwIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useConfirm } from "@/components/ui/confirm-dialog";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { PageHeader } from "@/components/page-header";
import { api } from "@/lib/api";
import type { Collection } from "@/lib/types";

// 资产合集（命名成员清单）：FOFA 资产同步会把检索结果归入以查询命名的合集，
// 合集可在「新建任务」时作为测试目标（task_scope kind='collection'）。本页只做
// 清单浏览与删除；成员资产由 FOFA 同步产生，归属不受影响。

export default function CollectionsPage() {
  const confirm = useConfirm();
  const [rows, setRows] = React.useState<Collection[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [busyId, setBusyId] = React.useState<number | null>(null);

  const load = React.useCallback(() => {
    setLoading(true);
    api
      .collections()
      .then(setRows)
      .catch((e) => toast.error(`加载合集失败：${e.message}`))
      .finally(() => setLoading(false));
  }, []);

  React.useEffect(() => {
    load();
  }, [load]);

  const remove = async (c: Collection) => {
    const ok = await confirm({
      title: `删除合集「${c.name}」？`,
      description: `将移除该合集及其成员关系，引用它的任务范围（task_scope）会一并清理。\n成员资产本身不会被删除。`,
      confirmText: "删除",
      destructive: true,
    });
    if (!ok) return;
    setBusyId(c.id);
    try {
      await api.deleteCollection(c.id);
      toast.success("合集已删除");
      setRows((prev) => prev.filter((x) => x.id !== c.id));
    } catch (e) {
      toast.error(`删除失败：${(e as Error).message}`);
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        eyebrow="TARGETS / COLLECTIONS"
        title="资产合集"
        description="FOFA 同步产生的命名成员清单，可作为任务测试目标"
      />
      <Card>
        <CardContent className="pt-6">
          <div className="mb-3 flex items-center justify-between">
            <span className="text-muted-foreground text-sm">
              共 {rows.length} 个合集 · 在「资产同步 → FOFA」运行同步后自动产生
            </span>
            <Button variant="outline" size="sm" onClick={load} disabled={loading}>
              <RefreshCwIcon className={loading ? "size-4 animate-spin" : "size-4"} /> 刷新
            </Button>
          </div>
          <div className="rounded-md border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>名称</TableHead>
                  <TableHead>来源</TableHead>
                  <TableHead>成员数</TableHead>
                  <TableHead className="hidden md:table-cell">查询</TableHead>
                  <TableHead className="text-right">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {loading ? (
                  <TableRow>
                    <TableCell colSpan={5} className="py-8 text-center text-muted-foreground text-sm">
                      加载中…
                    </TableCell>
                  </TableRow>
                ) : rows.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className="py-8 text-center text-muted-foreground text-sm">
                      <div className="flex flex-col items-center gap-2">
                        <FolderSyncIcon className="size-8 text-muted-foreground/50" />
                        <p>暂无合集。到「资产同步 → FOFA」运行一次同步即可生成。</p>
                      </div>
                    </TableCell>
                  </TableRow>
                ) : (
                  rows.map((c) => (
                    <TableRow key={c.id}>
                      <TableCell className="font-medium">{c.name}</TableCell>
                      <TableCell>
                        <Badge variant="secondary">{c.source}</Badge>
                      </TableCell>
                      <TableCell className="tabular-nums">{c.member_count}</TableCell>
                      <TableCell className="hidden max-w-xs truncate text-muted-foreground text-xs md:table-cell" title={c.query}>
                        {c.query || "—"}
                      </TableCell>
                      <TableCell className="text-right">
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={busyId === c.id}
                          onClick={() => remove(c)}
                          aria-label={`删除合集 ${c.name}`}
                        >
                          <Trash2Icon className="size-4 text-destructive" />
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
