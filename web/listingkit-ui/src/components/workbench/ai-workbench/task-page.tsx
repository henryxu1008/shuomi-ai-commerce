"use client";

import { useState } from "react";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { ConsolePage, ConsoleState } from "../console/console-page";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import { businessTasksEnabled, canReadBusinessTasks } from "@/lib/workbench/ai-workbench-entry";
import { TaskDetail } from "./task-detail";
import { TaskBrowser } from "./task-browser";
import { filters, type TaskMode } from "./task-presentation";
import {canDiscoverNativeRuns} from "./native-run-records";
import type {NativeRunDestinations} from "@/lib/agent-run-destination";

export function BusinessTaskPage({ mode = "all", taskId, productReviewAvailable = false, titleReportAvailable = false, sheinRecordsAvailable = false, nativeRunsAvailable = false, nativeRunDestinations, initialProposalId }: {
  mode?: TaskMode; taskId?: string; productReviewAvailable?: boolean; titleReportAvailable?:boolean; sheinRecordsAvailable?: boolean; nativeRunsAvailable?: boolean; nativeRunDestinations?:NativeRunDestinations; initialProposalId?: string;
}) {
  const context = useWorkbenchContext();
  const scope = context.user && context.effectiveOrganization && !context.isLoading && !context.selectionRequired && !context.isSwitching && !context.error && !context.blockingError
    ? { userId: context.user.id, organizationId: context.effectiveOrganization.id } : null;
  const authorizationKey = JSON.stringify([context.effectiveMemberId, context.roles, context.permissions,
    context.aiWorkbenchAvailable, context.imageDeliveryTasksAvailable]);
  const identity = scope ? JSON.stringify([scope, authorizationKey]) : "unavailable";
  const [entry, setEntry] = useState({ scope: scope ? identity : null as string | null, id: initialProposalId });
  if (scope && entry.scope !== identity) setEntry({ scope: identity, id: entry.scope === null ? entry.id : undefined });
  if (!scope && entry.scope !== null && entry.scope !== "unavailable") setEntry({ scope: "unavailable", id: undefined });
  if (!scope) {
    const breadcrumbs = taskId ? undefined : findConsoleRoute(filters.find(filter => filter.mode === mode)!.href)?.trail;
    return <ConsolePage layout={taskId ? undefined : "overview"} title="任务中心" breadcrumbs={breadcrumbs}>
      <ConsoleState kind={context.isLoading || context.isSwitching ? "loading" : "unavailable"} title="企业上下文不可用">请选择可访问的企业并登录。</ConsoleState>
    </ConsolePage>;
  }
  const tasksAvailable = canReadBusinessTasks(context, context.permissions);
  const nativeAvailable = nativeRunsAvailable && canDiscoverNativeRuns(context.permissions);
  if (!tasksAvailable && businessTasksEnabled(context) &&
    (taskId || !(nativeAvailable || productReviewAvailable || sheinRecordsAvailable && (mode === "all" || mode === "completed")))) {
    return <ConsolePage title={taskId ? "任务详情" : "任务中心"}>
      <ConsoleState kind="unavailable" title="无权查看业务任务">请联系企业管理员确认任务查看权限。</ConsoleState>
    </ConsolePage>;
  }
  if (taskId) return <ConsolePage title="任务详情" breadcrumbs={findConsoleRoute("/workbench/ai/tasks")?.trail}>
    {tasksAvailable ? <TaskDetail key={JSON.stringify([identity,taskId])} scope={scope} authorizationKey={authorizationKey} taskId={taskId} /> : <ConsoleState kind="unavailable" title="暂未启用">当前应用未启用硕米 Chat 与业务任务。</ConsoleState>}
  </ConsolePage>;
  return <TaskBrowser key={identity + mode} scope={scope} authorizationKey={authorizationKey} mode={mode}
    nativeRunDestinations={nativeRunDestinations}
    nativeRunsAvailable={nativeAvailable}
    tasksAvailable={tasksAvailable} productReviewAvailable={productReviewAvailable} titleReportAvailable={titleReportAvailable} sheinRecordsAvailable={sheinRecordsAvailable}
    initialProposalId={entry.scope === identity ? entry.id : undefined} />;
}
