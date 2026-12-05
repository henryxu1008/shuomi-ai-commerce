"use client";

import Link from "next/link";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { projectRequest, type ProjectScope } from "@/lib/api/project-center";
import { page, project } from "@/lib/contracts/project-center";
import { ConsoleState } from "../console/console-page";
import records from "../console/workbench-record-list.module.css";

export function PlannedProjectSteps({ scope, projectId, storeId, authorizationKey, generation, search, locked }: {
  scope: ProjectScope;
  projectId?: string;
  storeId?: string;
  authorizationKey: string;
  generation: number;
  search: string;
  locked: boolean;
}) {
  const projects = useInfiniteQuery({
    queryKey: ["planned-project-steps", scope, authorizationKey, generation, projectId, storeId],
    initialPageParam: "",
    queryFn: async ({ signal, pageParam }) => {
      if (projectId) return { projects: [await projectRequest(scope, `/${projectId}`, project, signal)], next: "" };
      const params = new URLSearchParams({ mode: "active", after: pageParam });
      if (storeId) { params.set("workScope", "store"); params.set("storeId", storeId); }
      return projectRequest(scope, `?${params}`, page, signal);
    },
    getNextPageParam: (last, _pages, previous) => last.next && last.next !== previous ? last.next : undefined,
    retry: false,
    gcTime: 0,
  });

  if (projects.isPending) return <ConsoleState kind="loading" title="正在读取项目步骤" />;
  const items = (projects.data?.pages ?? []).flatMap(result => result.projects.flatMap(item => {
    if (!item.execution || ["STOPPING", "STOPPED", "PAUSED", "ARCHIVED", "COMPLETED"].includes(item.execution.status)) return [];
    if (item.execution.status === "READY") return [{ id: item.id, projectId: item.id, title: item.title, status: "待确认执行方案", projectTitle: "" }];
    return item.execution.steps.filter(step => !step.taskHref && (step.state === "CURRENT" || step.state === "WAITING"))
      .map(step => ({ id: step.id, projectId: item.id, title: step.title, projectTitle: item.title,
        status: item.execution?.needsConfirmation ? "待重新确认执行条件" : step.state === "CURRENT" ? "可以进入当前步骤" : "等待前序步骤" }));
  })).filter(item => `${item.title} ${item.projectTitle}`.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));

  return <Card className={records.panel} aria-label="待启动的项目步骤">
    <header className={records.panelHeader}><h2>待启动的项目步骤</h2><span className={records.muted}>已显示 {items.length} 项</span></header>
    {projects.isError && <ConsoleState kind="error" title="项目步骤暂无法读取"><Button disabled={locked} variant="outline" onClick={() => void projects.refetch()}>重试</Button></ConsoleState>}
    {items.length > 0 && <div className={records.scroll} tabIndex={0} role="region" aria-label="待启动列表">
      <table className={records.table} aria-label="待启动列表">
        <thead><tr>{["任务名称","关联项目","当前状态","操作"].map(label=><th scope="col" key={label}>{label}</th>)}</tr></thead>
        <tbody>{items.map(item=><tr key={item.id}>
          <td><strong>{item.title}</strong></td>
          <td>{item.projectTitle || "—"}</td>
          <td><span className={records.pill} data-state="READY">{item.status}</span></td>
          <td><Button variant="outline" size="sm" asChild><Link href={`/workbench/ai/projects/${item.projectId}`}
            prefetch={false} aria-disabled={locked || undefined} tabIndex={locked ? -1 : undefined}
            onClick={event=>{if(locked)event.preventDefault();}}>查看项目</Link></Button></td>
        </tr>)}</tbody>
      </table>
    </div>}
    {!projects.isError && items.length === 0 && <p>{projects.hasNextPage ? "这页没有待启动的项目步骤。" : "没有待启动的项目步骤。"}</p>}
    {projects.hasNextPage && <Button variant="outline" disabled={locked || projects.isFetching} onClick={() => void projects.fetchNextPage()}>加载更多项目</Button>}
  </Card>;
}
