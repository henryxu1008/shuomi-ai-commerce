"use client";

import { useCallback, useEffect, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { requestAIWorkbench, type AIScope } from "@/lib/api/ai-workbench";
import { ProposalSession, type AppliedOwnTitle } from "../task-center/review-session";
import styles from "./chat-page.module.css";

const noop = () => {};

export type ChatReviewAnchor = { proposalId: string; taskId: string; messageId: string; reviewId?: string };
type ReviewIdentity = { id: string; kind?: string; agentRunId?: string };

export function ChatProposalReview({ scope, authorizationKey, conversationId, anchor, locked, recheckingHistory, outsidePage, historyReadAt, onChanged, onLocked, renderListingAction }: {
  scope: AIScope; authorizationKey: string; conversationId: string; anchor: ChatReviewAnchor;
  locked: boolean;
  recheckingHistory: boolean;
  outsidePage: boolean;
  historyReadAt: number;
  onChanged?: (product:{itemId:string})=>void;
  onLocked: (anchor: ChatReviewAnchor, locked: boolean) => void;
  renderListingAction?: (anchor: ChatReviewAnchor, sourceMessageId: string, adopted: AppliedOwnTitle) => ReactNode;
}) {
  const { proposalId, taskId, messageId, reviewId } = anchor;
  const { roles, permissions } = useWorkbenchContext();
  const [opened, setOpened] = useState(false);
  const [outsideTaskVerifiedAt, setOutsideTaskVerifiedAt] = useState<number>();
  const [heldReview, setHeldReview] = useState<ReviewIdentity>();
  const setLocked = useCallback((locked: boolean) => onLocked({ proposalId, taskId, messageId, reviewId }, locked),
    [onLocked, proposalId, taskId, messageId, reviewId]);
  const unlock = useCallback(() => setLocked(false), [setLocked]);
  useEffect(() => unlock, [unlock]);
  const taskQuery = useQuery({
    queryKey: ["chat-proposal-review", scope.userId, scope.organizationId, authorizationKey, conversationId, proposalId, taskId, messageId, reviewId],
    queryFn: ({ signal }) => requestAIWorkbench({ route: "task-read", method: "GET", path: `tasks/${taskId}`, scope, signal }),
    enabled: opened, retry: false, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  const refetchTask = taskQuery.refetch;
  const verifyOriginalTask = useCallback(() => {
    void refetchTask().then(result => {
      if (result.isSuccess) setOutsideTaskVerifiedAt(historyReadAt);
    });
  }, [refetchTask, historyReadAt]);
  useEffect(() => {
    if (opened && outsidePage && !recheckingHistory) verifyOriginalTask();
  }, [opened, outsidePage, recheckingHistory, verifyOriginalTask]);
  const task = taskQuery.data?.task;
  const taskReadable = !taskQuery.isError && task?.projectionAvailable && !task.scopeUnavailable && !task.historyUnavailable &&
    task.id === taskId && task.proposalId === proposalId && task.conversationId === conversationId &&
    (reviewId ? task.reviewId === reviewId : task.chatOrigin?.messageId === messageId);
  const liveReview = taskReadable && task.reviewId ? {id:task.reviewId, kind:task.kind, agentRunId:task.agentRunId} : undefined;
  const sessionReview = heldReview ?? liveReview;
  // Keep only the identity needed to host an unresolved Review session. A
  // fresh Task read must still authorize that exact session before any retry.
  const liveSessionMatches = sessionReview && liveReview?.id === sessionReview.id &&
    liveReview.kind === sessionReview.kind && liveReview.agentRunId === sessionReview.agentRunId;
  const taskUnverified = !liveSessionMatches || taskQuery.isFetching ||
    (outsidePage && outsideTaskVerifiedAt !== historyReadAt);
  function setSessionLocked(value: boolean) {
    if (value && sessionReview) setHeldReview(sessionReview);
    else setHeldReview(undefined);
    setLocked(value);
  }
  if (!opened) return <Button type="button" variant="outline" disabled={recheckingHistory} onClick={() => setOpened(true)}>查看商品建议</Button>;
  if (!heldReview && (taskQuery.isPending || taskQuery.isFetching)) return <p role="status">正在读取商品建议…</p>;
  if (!sessionReview) {
    if (!taskReadable) return <p role="status">当前无法在会话中查看商品建议，请打开原任务。</p>;
    return <p role="status">原任务暂无可查看的商品审核记录。</p>;
  }
  const recoveryOnly = outsidePage || Boolean(heldReview && taskUnverified);
  const checkingOriginalTask = !recheckingHistory && (outsidePage || heldReview) && taskUnverified;
  const retryOriginalTask = checkingOriginalTask && !taskQuery.isFetching && !liveSessionMatches;
  return <section aria-label="商品建议审核" className={styles.messageReview}>
    {!outsidePage && <Button type="button" variant="ghost" disabled={locked} onClick={() => setOpened(false)}>收起商品建议</Button>}
    {checkingOriginalTask && <p role="status">{retryOriginalTask ? "暂时无法核对原任务。" : "正在重新核对原任务。"}</p>}
    {retryOriginalTask && <Button variant="outline" onClick={verifyOriginalTask}>重新读取原任务</Button>}
    <ProposalSession key={sessionReview.id} proposalId={sessionReview.id} userId={scope.userId} organizationId={scope.organizationId}
      scope={JSON.stringify([scope, authorizationKey])} roles={roles} permissions={permissions}
      interactionLocked={recheckingHistory || taskUnverified} recoveryOnly={recoveryOnly}
      onLocked={setSessionLocked} onDenied={noop} onChanged={()=>{
        const subject=task?.taskSelection?.subject;
        if(subject?.kind==="own_product")onChanged?.({itemId:subject.id});
      }}
      renderAppliedTitleAction={adopted => task?.chatOrigin && renderListingAction?.(anchor, task.chatOrigin.messageId, adopted)}
      acceptsProposal={proposal => {
        if (proposal.policy === "title-review-v1") return sessionReview.kind === "product.title.optimize";
        const selection = proposal.content.selection;
        if (sessionReview.kind !== "product.content.localize" || proposal.execution.runId !== sessionReview.agentRunId) return false;
        if (selection.description) {
          const subject = task?.taskSelection?.subject;
          const fields = task?.taskSelection?.parameters;
          const binding = proposal.execution.binding;
          return Boolean(reviewId && taskReadable && task?.taskSelection?.capability === sessionReview.kind &&
            subject?.kind === "own_product" && binding.ContextKind === subject.kind && binding.ContextID === subject.id &&
            binding.CatalogVersion === subject.catalogVersion && binding.PublicationID === subject.publicationId &&
            proposal.execution.scope.OrganizationID === scope.organizationId && proposal.execution.scope.ActorID === scope.userId &&
            fields?.description && !fields.title && !fields.sellingPoints && !fields.seoKeywords &&
            fields.targetLanguage === selection.targetLanguage && !selection.title && !selection.sellingPoints && !selection.seoKeywords);
        }
        return Boolean(selection.title || selection.sellingPoints) && !selection.seoKeywords;
      }} />
  </section>;
}
