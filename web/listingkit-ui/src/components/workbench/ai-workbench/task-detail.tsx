"use client";
import Link from "next/link";
import {requestContentReturn,contentReturnKey,contentRevision} from "./content-return";
import {textFailureMessage} from "./text-failure-feedback";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ConsoleState } from "../console/console-page";
import { requestAIWorkbench, type AIScope, type AIWorkbenchError } from "@/lib/api/ai-workbench";
import { KnowledgeCitations } from "../task-center/knowledge-citations";
import { executionModeLabels } from "../agents/execution-mode-settings";
import { taskState, taskReason, errorText } from "./task-presentation";
import {ProductImageSetPanel} from "../acquisition/product-image-set-panel";
import {contentSelectionLabel} from "@/lib/contracts/content-selection";
import {formatMicropoints} from "@/lib/contracts/ai-points";
import styles from "./task-detail.module.css";

import { useTaskAction } from "./use-task-action";

export function TaskDetail({ scope, authorizationKey, taskId, onReviewReference, onLocked, onChanged, embedded = false, interactionLocked = false }: { scope: AIScope; authorizationKey: string; taskId: string; onChanged?:()=>void; onReviewReference?: (id?: string) => void; onLocked?: (locked: boolean) => void; embedded?: boolean; interactionLocked?: boolean }) {
  const [accessFailure, setAccessFailure] = useState<AIWorkbenchError>();
  const { act: dispatch, canRetryReview, retryReview, restored, pending, uncertain, error, feedback, feedbackTooLarge, setFeedback } = useTaskAction(scope, taskId, interactionLocked, setAccessFailure);
  useEffect(() => { onLocked?.(!restored || pending || !!uncertain); }, [restored, pending, uncertain, onLocked]);
  const task = useQuery({ queryKey: ["ai-task", scope.userId, scope.organizationId, authorizationKey, taskId],
    queryFn: ({ signal }) => requestAIWorkbench({ route: "task-read", method: "GET", path: `tasks/${taskId}`, scope, signal }),
    retry: false, staleTime: 0, refetchOnWindowFocus: query => Boolean(query.state.data?.task.failureFeedback),
    refetchInterval: query => restored && !pending && !uncertain && !interactionLocked && query.state.status === "success" && query.state.data?.task.projectionAvailable && query.state.data.task.state === "RUNNING" ? 10_000 : false });
  // A cached projection can remain in data during a refetch and after a denied read.
  const reading = !restored || task.isPending || (!!uncertain && (!task.isFetchedAfterMount || task.fetchStatus !== "idle"));
  const item = !reading && !accessFailure && task.isSuccess && task.data.task.id === taskId && !task.data.task.scopeUnavailable
    ? task.data.task : undefined;
  useEffect(() => { if (item) onReviewReference?.(item.reviewId); }, [item, onReviewReference]);
  async function act(...[action, original]: Parameters<typeof dispatch>) {
    if (!item || item.historyUnavailable) return;
    if (await dispatch(action, original, item.agentRevision, task.refetch)) onChanged?.();
  }
  const retained = uncertain && <p>原请求已保留。重新读取原任务后才能核实结果。</p>;
  if (reading) return <ConsoleState kind="loading" title="正在读取任务">{retained}</ConsoleState>;
  if (!item || item.historyUnavailable) return <ConsoleState kind={item ? "unavailable" : "error"} title={item ? "相关商品当前不可访问" : "任务不可用"}>
    {item ? "此任务没有可显示的结果或可执行操作。" : errorText(accessFailure ?? task.error)}
    {retained}
    {(!item || uncertain) && <Button variant="outline" disabled={pending || interactionLocked} onClick={async () => {
      await task.refetch();
      setAccessFailure(undefined);
    }}>{uncertain ? "重新读取任务" : "重试"}</Button>}
  </ConsoleState>;
  if (item.kind === "product.image.delivery") {
    if (!item.productDetailsAvailable || !item.operationId || !item.imageSource) return <ConsoleState kind="unavailable" title="商品图片当前不可访问"/>;
    return <ProductImageSetPanel kind={item.imageSourceKind??"supply"} contextId={item.operationId} ownProduct guidedReuse initialImageTaskId={item.id}
      {...(item.imageSourceKind==="own_product"?{originalVersion:item.imageSource.originalVersion}:{})} effectiveVersion={item.imageSource.effectiveVersion} applyReceiptId={item.imageSource.applyReceiptId}/>;
  }
  const disabled = pending || interactionLocked || !!uncertain;
  const source = item.chatOrigin;
  const revision = contentRevision(item);
  const chatHref = "/workbench/ai/chat/"+item.conversationId+(source
    ? "?"+new URLSearchParams({sourceMessage:source.messageId,beforeSource:String(source.before)}) : "");
  const confirmedTokens = item.usageReceipts?.reduce((total, receipt) => total + (receipt.tokens ?? 0), 0) ?? 0;
  const usage = item.failureFeedback && task.isFetching ? "正在核对本次用量与扣点"
    : item.failureFeedback?.pointsStatus === "charged" ? "已核对本次用量与扣点"
    : item.failureFeedback?.pointsStatus === "not_charged" ? "已确认本次未扣点"
    : item.usageStatus === "unknown_reserved" || item.usageStatus === "unknown" ? (confirmedTokens > 0
      ? `已核对 ${confirmedTokens.toLocaleString("zh-CN")} Token，任务结果尚待核实` : "本次用量尚待核实")
    : item.usageStatus === "observed" ? "用量已记录" : "尚无可用用量";
  return <div className={styles.detail}>
    {!embedded ? <div className={styles.toolbar}><Button asChild variant="outline"><Link href="/workbench/ai/tasks" prefetch={false}>返回任务中心</Link></Button><Button variant="outline" onClick={() => void task.refetch()}>刷新状态</Button></div> : null}
    <Card className={styles.detailCard}>
      <div className={styles.heading}><h2>{item.title}</h2><span className={styles.badge}>{item.projectionAvailable ? taskState[item.state ?? ""] ?? "状态未知" : "状态暂不可用"}</span></div>
      <section className={styles.progress} aria-label="当前进展">
        <h3>当前进展</h3>
        {item.projectExecutionState === "paused" && <p>项目已暂停。</p>}
        {item.projectExecutionState === "stopping" && <p>项目正在停止，任务已取得的执行进展仍在这里。</p>}
        {item.projectExecutionState === "stopped" && <p>项目已停止。</p>}
        <p>{item.failureFeedback && !task.isFetching ? textFailureMessage(item.failureFeedback, true) : item.projectionAvailable ? taskReason(item.reason ?? "", item.kind) ?? (item.state === "RUNNING" ? "正在处理，暂无新的执行进展。" : "暂无更多状态信息") : "暂时无法获取当前状态"}</p>
      </section>
      {item.missingDescriptionEvidence?.length || item.missingContentEvidence?.length ? <section className={styles.progress} aria-label="待核对资料"><h3>待核对资料</h3>
        {item.missingDescriptionEvidence?.length ? <div><p>模型建议补充</p><ul>{item.missingDescriptionEvidence.map((fact, index) => <li key={index}>{fact}</li>)}</ul></div> : null}
        {item.missingContentEvidence?.length ? <div><p>需补充的商品资料</p><ul>{item.missingContentEvidence.map((fact, index) => <li key={index}>{fact}</li>)}</ul></div> : null}
      </section> : null}
      {item.projectionAvailable && (item.canReview || item.reviewState || item.state === "RUNNING") ? <section className={styles.progress} aria-label="执行步骤"><h3>执行步骤</h3>
        <ol className={styles.steps}>
          {item.state === "RUNNING" ? <li>处理商品内容 · 进行中</li> : null}
          {item.canReview && !item.reviewId ? <li>提交商品建议 · 待人工提交</li> : null}
          {item.reviewState === "pending" ? <li>审核商品建议 · 待审核</li> : null}
          {item.reviewState === "accepted" ? <><li>审核商品建议 · 已接受</li><li>采用到商品 · 待确认</li></> : null}
          {item.reviewState === "applied" ? <li>采用到商品 · 已完成</li> : null}
          {item.reviewState === "rejected" ? <li>审核商品建议 · 已拒绝</li> : null}
        </ol>
      </section> : null}
      {item.projectionAvailable && (item.reviewState === "applied" || item.reviewState === "rejected") ? <section className={styles.progress} aria-label="处理结果"><h3>处理结果</h3>
        <p>{item.reviewState === "applied" ? "商品建议已采用。" : "商品建议已拒绝，未采用。"}</p>
      </section> : null}
      {uncertain ? <ConsoleState kind="error" title="操作结果待核实">
        {error && <p>{error}</p>}
        {uncertain.action === "review"
          ? <p>{canRetryReview ? "暂未查到送审记录。" : ""}核实只查询「{item.title}」的送审结果，不会重新送审。</p>
          : <p>核实会重新提交「{item.title}」的原{uncertain.action === "resume" ? "继续执行" : "启动"}请求。若上次未生效，本次可能生效。</p>}
        {uncertain.action === "resume" && <>
          <p>原版本 {uncertain.attempt.revision}，当前版本 {item.agentRevision || "暂不可用"}。仍按原版本提交以下反馈。</p>
          <p className="my-2 whitespace-pre-wrap wrap-anywhere">{uncertain.attempt.feedback}</p>
        </>}
        <Button variant="outline" disabled={pending || interactionLocked} onClick={() => void act(uncertain.action, uncertain.attempt)}>核实原操作结果</Button>
        {canRetryReview && item.canReview && !item.reviewId && !item.historyUnavailable &&
          <Button disabled={pending || interactionLocked} onClick={async () => {
            if (await retryReview(task.refetch)) onChanged?.();
          }}>重试原送审</Button>}
      </ConsoleState> : error && <ConsoleState kind="error" title="操作未完成">{error}</ConsoleState>}
      {(item.canStart || item.canReconcile || item.canResume || item.canReview && !item.reviewId || item.reviewId && !onReviewReference) ? <section className={styles.progress} aria-label="下一步"><h3>下一步</h3>
    <div className={styles.actions}>
      {item.canStart ? <Button disabled={disabled} onClick={() => void act("start")}>启动原任务</Button> : null}
      {item.canReconcile ? <Button variant="outline" disabled={disabled} onClick={() => void act("start")}>核实超期执行结果</Button> : null}
      {item.canResume ? <Card className={styles.actionCard}><label>继续执行的反馈<textarea rows={3} disabled={disabled} value={feedback} onChange={event => setFeedback(event.target.value)} /></label>
        {feedbackTooLarge ? <small>反馈不能超过 8 KiB UTF-8 字节。</small> : null}
        <Button disabled={disabled || !feedback.trim() || feedbackTooLarge} onClick={() => void act("resume")}>继续原任务</Button></Card> : null}
      {item.canReview && !item.reviewId ? <Button disabled={disabled} onClick={() => void act("review")}>提交建议供人工审核</Button> : null}
      {item.reviewId && !onReviewReference ? <Button asChild><Link href={`/workbench/ai/tasks/pending/other?proposal_id=${item.reviewId}`} prefetch={false}>{item.reviewState === "applied" ? "查看成果" : "查看商品建议"}</Link></Button> : null}
      </div>
      </section> : null}
      <details className={styles.disclosure}><summary>查看完整需求</summary><p>{item.goalSummary}</p>
        <dl className={styles.facts}>
          {item.selectedStoreName!==undefined?<div><dt>本次任务店铺</dt><dd>{item.selectedStoreName||"未选择"}</dd></div>:null}
          {item.taskSelection?<><div><dt>任务对象</dt><dd>{item.taskSelection.subject.kind==="own_product"?"自有商品":"源商品"} · 版本 {item.taskSelection.subject.catalogVersion}</dd></div><div><dt>处理内容</dt><dd>{contentSelectionLabel(item.taskSelection.parameters)}</dd></div></>:<div><dt>目标平台</dt><dd>{item.productDetailsAvailable ? item.targetPlatform : "不可用"}</dd></div>}
          <div><dt>创建时间</dt><dd><time dateTime={item.createdAt}>{new Date(item.createdAt).toLocaleString("zh-CN")}</time></dd></div>
        </dl>
        {!task.isFetching && <KnowledgeCitations key={taskId} knowledge={item.knowledge} read={async signal => {
          const fresh = await requestAIWorkbench({ route:"task-read", method:"GET", path:`tasks/${taskId}`, scope, signal });
          return fresh.task.id === taskId && !fresh.task.historyUnavailable ? fresh.task.knowledge : undefined;
        }} />}
      </details>
      <details className={styles.disclosure}><summary>更多信息</summary><dl className={styles.records}>
        <dt>企业</dt><dd>当前企业</dd><dt>商品标识</dt><dd>{item.productDetailsAvailable ? item.productKey || "暂无商品标识" : "当前无权查看"}</dd>
        <dt>执行模型</dt><dd>{item.providerId && item.modelId ? `${item.providerId} / ${item.modelId}` : "尚无可用执行记录"}</dd>
        <dt>用量</dt><dd>{usage}</dd>
        {item.estimatedUsage ? <><dt>模型实际用量</dt><dd>{item.estimatedUsage.tokens.toLocaleString("zh-CN")} Token</dd>
          <dt>实际扣费</dt><dd>{formatMicropoints(item.estimatedUsage.chargedMicropoints)} AI 点</dd></> : null}
        <dt>执行权限</dt><dd>{item.executionMode?`${executionModeLabels[item.executionMode]} · 版本 ${item.modeRevision}`:"权限模式不可用"}</dd><dt>审核</dt><dd>{item.policyAdoption?"按策略采用，未经逐项人工审阅":item.reviewState ? taskReason(item.reviewState,item.kind) ?? "状态暂不可用" : "尚未生成"}</dd>
        </dl></details>
      <div className={styles.sourceActions}>{item.scheduleId?<Button asChild variant="outline"><Link href={`/workbench/ai/tasks?view=schedules&schedule_id=${item.scheduleId}`} prefetch={false}>查看来源定时计划</Link></Button>:null}
      {item.conversationId && !disabled && <>
        {source && revision && !task.isFetching && item.id===taskId &&
          <Button asChild variant="outline"><Link href={chatHref+(revision.applied?"&resumeAppliedContent=":"&resumeTitle=")+taskId} prefetch={false}
            onNavigate={()=>requestContentReturn(contentReturnKey(scope,authorizationKey,item.conversationId,source.messageId,source.before,taskId,revision.applied))}>
            {revision.applied?"按已采用版本继续改"+revision.label:"回到会话继续改标题"}
          </Link></Button>}
        <Button asChild variant="outline"><Link href={chatHref} prefetch={false}>{source ? "查看原消息" : "查看原对话"}</Link></Button>
      </>}
      {item.projectHref && <Button asChild variant="outline"><Link href={item.projectHref} prefetch={false}>返回项目</Link></Button>}
      {item.productDetailsAvailable && item.operationId ? <Button asChild variant="outline"><Link href={item.taskSelection?.subject.kind==="own_product"?`/workbench/data/mine/own/${item.taskSelection.subject.id}`:`/workbench/supply/acquisition/operation/${item.operationId}`} prefetch={false}>查看来源商品</Link></Button> : null}
      </div>
    </Card>
  </div>;
}
