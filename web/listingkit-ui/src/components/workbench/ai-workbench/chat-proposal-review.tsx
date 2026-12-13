"use client";

import { useCallback, useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { requestAIWorkbench, type AIScope } from "@/lib/api/ai-workbench";
import { ProposalSession } from "../task-center/review-session";
import styles from "./chat-page.module.css";

const noop = () => {};

export function ChatProposalReview({ scope, authorizationKey, conversationId, proposalId, taskId, sourceMessageId, locked, onLocked }: {
  scope: AIScope; authorizationKey: string; conversationId: string; proposalId: string; taskId: string; sourceMessageId: string;
  locked: boolean;
  onLocked: (locked: boolean) => void;
}) {
  const { roles, permissions } = useWorkbenchContext();
  const [opened, setOpened] = useState(false);
  const unlock = useCallback(() => onLocked(false), [onLocked]);
  useEffect(() => unlock, [unlock]);
  const taskQuery = useQuery({
    queryKey: ["chat-proposal-review", scope.userId, scope.organizationId, authorizationKey, conversationId, proposalId, taskId, sourceMessageId],
    queryFn: ({ signal }) => requestAIWorkbench({ route: "task-read", method: "GET", path: `tasks/${taskId}`, scope, signal }),
    enabled: opened, retry: false, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  const task = taskQuery.data?.task;
  if (!opened) return <Button type="button" variant="outline" onClick={() => setOpened(true)}>查看商品建议</Button>;
  if (taskQuery.isPending || taskQuery.isFetching) return <p role="status">正在读取商品建议…</p>;
  if (taskQuery.isError || !task?.projectionAvailable || task.scopeUnavailable || task.historyUnavailable ||
    task.id !== taskId || task.proposalId !== proposalId || task.conversationId !== conversationId ||
    task.chatOrigin?.messageId !== sourceMessageId) {
    return <p role="status">当前无法在会话中查看商品建议，请打开原任务。</p>;
  }
  if (!task.reviewId) return <p role="status">原任务暂无可查看的商品审核记录。</p>;
  return <section aria-label="商品建议审核" className={styles.messageReview}>
    <Button type="button" variant="ghost" disabled={locked} onClick={() => setOpened(false)}>收起商品建议</Button>
    <ProposalSession key={task.reviewId} proposalId={task.reviewId} userId={scope.userId} organizationId={scope.organizationId}
      scope={JSON.stringify([scope, authorizationKey])} roles={roles} permissions={permissions}
      onLocked={onLocked} onDenied={unlock} onChanged={noop}
      acceptsProposal={proposal => {
        if (proposal.policy === "title-review-v1") return task.kind === "product.title.optimize";
        const selection = proposal.content.selection;
        return task.kind === "product.content.localize" && proposal.execution.runId === task.agentRunId &&
          Boolean(selection.title || selection.sellingPoints) && !selection.description && !selection.seoKeywords;
      }} />
  </section>;
}
