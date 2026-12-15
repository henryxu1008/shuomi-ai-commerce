"use client";

import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { requestAIWorkbench, type AIScope } from "@/lib/api/ai-workbench";
import {contentRevision, type ContentRevision} from "./content-return";
import {resolveTaskSubject} from "./chat-task-selection";
import {fetchProductTitleProposal} from "@/lib/api/product-title-review-client";
import type {ProductContentProposal} from "@/lib/api/product-title-review";
import {useTaskAction} from "./use-task-action";
import {ChatContentStatus} from "./chat-content-status";
import type {AIWorkbenchTask, ChatContentSummary, ChatRevisionHint} from "@/lib/contracts/ai-workbench";
import {contentFieldLabels, contentSelectionLabel, sameContentSelection } from "@/lib/contracts/content-selection";
import { ProposalSession, type AppliedOwnTitle } from "../task-center/review-session";
import styles from "./chat-page.module.css";

const noop = () => {};

export type ChatReviewAnchor = { proposalId: string; taskId: string; messageId: string; reviewId?: string; submission?: boolean; progress?:boolean; summary?:ChatContentSummary };
type ReviewIdentity = { id: string; kind?: string; agentRunId?: string };

export function ChatProposalReview({ scope, authorizationKey, conversationId, anchor, field, locked, recheckingHistory, outsidePage, historyReadAt, refreshHistory, watchProgress, onSelect, beginSelection, onChanged, onLocked, renderListingAction }: InlineSelection & {
  scope: AIScope; authorizationKey: string; conversationId: string; anchor: ChatReviewAnchor;
  field?: "sellingPoints" | "description";
  locked: boolean;
  recheckingHistory: boolean;
  outsidePage: boolean;
  historyReadAt: number;
  refreshHistory: () => void;
  watchProgress: boolean;
  onChanged?: (product:{itemId:string},applied?:AIWorkbenchTask["taskSelection"])=>void;
  onLocked: (anchor: ChatReviewAnchor, locked: boolean) => void;
  renderListingAction?: (anchor: ChatReviewAnchor, sourceMessageId: string, adopted: AppliedOwnTitle) => ReactNode;
}) {
  const { proposalId, taskId, messageId, reviewId, submission } = anchor;
  const { roles, permissions } = useWorkbenchContext();
  // Applying may finish after the user has already begun a new draft.
  // Consult the current composer and selection only once, on receipt.
  const latestChange=useRef(onChanged);
  useLayoutEffect(()=>{latestChange.current=onChanged},[onChanged]);
  const [submittedReview, setSubmittedReview] = useState<string>();
  const [opened, setOpened] = useState(false);
  const [outsideTaskVerifiedAt, setOutsideTaskVerifiedAt] = useState<number>();
  const [heldReview, setHeldReview] = useState<ReviewIdentity>();
  const setLocked = useCallback((locked: boolean) => onLocked({ proposalId, taskId, messageId, reviewId, submission }, locked),
    [onLocked, proposalId, taskId, messageId, reviewId, submission]);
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
    (reviewId ? task.reviewId === reviewId && (!submittedReview || submittedReview === reviewId) :
      submission ? !task.reviewId && !task.reviewState && task.canReview && task.state==="WAITING_CONFIRMATION" &&
        task.productDetailsAvailable && task.kind==="product.content.localize" && task.agentRunId && task.chatOrigin &&
        task.taskSelection?.capability===task.kind && task.taskSelection.subject.kind==="own_product" :
        task.chatOrigin?.messageId === messageId);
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
  if (!opened || anchor.progress) {
    const action = anchor.progress ? null : <Button type="button" variant="outline" disabled={recheckingHistory} onClick={() => setOpened(true)}>{submission ? "查看待送审文案" : field === "sellingPoints" ? "查看卖点建议" : field === "description" ? "查看描述建议" : "查看商品建议"}</Button>;
    if(!anchor.summary||recheckingHistory||locked||outsidePage)return action;
    return <ChatContentStatus key={historyReadAt} summary={anchor.summary} submission={submission} taskId={taskId}
      watch={watchProgress?{scope,conversationId,taskId,proposalId,refresh:refreshHistory}:undefined}>
      {action}
    </ChatContentStatus>;
  }
  if (!heldReview && (taskQuery.isPending || taskQuery.isFetching)) return <p role="status">正在读取商品建议…</p>;
  if (submission && submittedReview) return <div role="status">已提交，正在核对原审核记录。
    {!recheckingHistory && <Button onClick={refreshHistory} variant="outline">重新读取会话</Button>}</div>;
  if (submission && taskReadable && task) return <InlineSubmission scope={scope} task={task}
    locked={recheckingHistory || outsidePage} setLocked={setLocked} onSubmitted={id=>{setSubmittedReview(id);refreshHistory()}}
    onClose={()=>setOpened(false)} />;
  if (!sessionReview) {
    if (!taskReadable) return <p role="status">当前无法在会话中查看商品建议，请打开原任务。</p>;
    return <p role="status">原任务暂无可查看的商品审核记录。</p>;
  }
  const recoveryOnly = outsidePage || Boolean(heldReview && taskUnverified);
  const checkingOriginalTask = !recheckingHistory && (outsidePage || heldReview) && taskUnverified;
  const retryOriginalTask = checkingOriginalTask && !taskQuery.isFetching && !liveSessionMatches;
  return <section aria-label="商品建议审核" className={styles.messageReview}>
    {!outsidePage && <Button type="button" variant="ghost" disabled={locked} onClick={() => {setOpened(false);if(anchor.summary)refreshHistory()}}>收起商品建议</Button>}
    {checkingOriginalTask && <p role="status">{retryOriginalTask ? "暂时无法核对原任务。" : "正在重新核对原任务。"}</p>}
    {retryOriginalTask && <Button variant="outline" onClick={verifyOriginalTask}>重新读取原任务</Button>}
    <ProposalSession key={sessionReview.id} proposalId={sessionReview.id} userId={scope.userId} organizationId={scope.organizationId}
      scope={JSON.stringify([scope, authorizationKey])} roles={roles} permissions={permissions}
      interactionLocked={recheckingHistory || taskUnverified} recoveryOnly={recoveryOnly}
      onLocked={setSessionLocked} onDenied={noop} onChanged={updated=>{
        if(anchor.summary)refreshHistory();
        if(updated.state==="applied")void refetchTask();
        const subject=task?.taskSelection?.subject;
        if(subject?.kind==="own_product")latestChange.current?.({itemId:subject.id},updated.state==="applied"?task?.taskSelection:undefined);
      }}
      renderAppliedContentAction={proposal=>task && !field && <InlineRevision task={task} scope={scope}
        proposal={proposal} beginSelection={beginSelection} onSelect={onSelect}/>}
      renderAppliedTitleAction={adopted => task?.chatOrigin && renderListingAction?.(anchor, task.chatOrigin.messageId, adopted)}
      acceptsProposal={proposal => {
        if (proposal.policy === "title-review-v1") return !field && sessionReview.kind === "product.title.optimize";
        const selection = proposal.content.selection;
        const {binding, scope: owner, runId} = proposal.execution;
        if (sessionReview.kind !== "product.content.localize" || runId !== sessionReview.agentRunId ||
          owner.ActorID !== scope.userId || owner.OrganizationID !== scope.organizationId || selection.seoKeywords) return false;
        if (!field && !selection.description && binding.ContextKind !== "own_product") return Boolean(selection.title || selection.sellingPoints);
        const selected = task?.taskSelection;
        const subject = selected?.subject;
        return Boolean(reviewId && taskReadable && task?.productDetailsAvailable && selected?.capability === sessionReview.kind && subject &&
          (!field || !selection.title && (field === "sellingPoints" ? selection.sellingPoints && !selection.description : selection.description && !selection.sellingPoints)) &&
          sameContentSelection(selected.parameters, selection) && subject.kind === "own_product" && subject.kind === binding.ContextKind &&
          subject.id === binding.ContextID && task.productKey === binding.ProductKey &&
          subject.catalogVersion === binding.CatalogVersion && subject.publicationId === binding.PublicationID);
      }} />
  </section>;
}

function InlineSubmission({scope, task, locked, setLocked, onSubmitted, onClose}:{
  scope:AIScope; task:AIWorkbenchTask; locked:boolean; setLocked:(value:boolean)=>void;
  onSubmitted:(reviewId:string)=>void; onClose:()=>void;
}) {
  const {act, restored, pending, uncertain, error} = useTaskAction(scope,task.id,locked);
  const [invalid, setInvalid] = useState(false);
  const recovering = uncertain?.action === "review";
  useEffect(()=>{
    setLocked(pending || recovering);
    return ()=>setLocked(false);
  },[pending,recovering,setLocked]);
  async function submit(){
    const response=await act("review",uncertain?.attempt);
    if(!response)return;
    const updated=response.task;
    if(!updated?.reviewId || updated.id!==task.id || updated.proposalId!==task.proposalId ||
      updated.conversationId!==task.conversationId || updated.agentRunId!==task.agentRunId){
      setInvalid(true);
      return;
    }
    onSubmitted(updated.reviewId);
  }
  return <section aria-label="商品建议送审" className={styles.messageReview}>
    <Button type="button" variant="ghost" disabled={pending||recovering} onClick={onClose}>收起商品建议</Button>
    {task.taskSelection && <p>{contentSelectionLabel(task.taskSelection.parameters)}</p>}
    {invalid || uncertain && !recovering ? <p role="status">请返回原任务核实操作结果。</p> : <>
      <p role="status">{recovering?"送审结果待核实，请核实原操作。":pending?"正在提交审核…":"文案已生成，提交审核后可在这里核对原文与建议。"}</p>
      {error && !recovering && <p role="alert">{error}</p>}
      <Button type="button" disabled={!restored||pending||locked} onClick={()=>void submit()}>
        {recovering?"核实原操作结果":"提交建议供人工审核"}
      </Button>
    </>}
  </section>;
}

type InlineSelection = {
  beginSelection:()=>()=>boolean;
  onSelect?:(revision:ContentRevision)=>boolean;
};

function appliedRevision(task:AIWorkbenchTask, proposal:ProductContentProposal, scope:AIScope) {
  const receipt=proposal.apply_receipt;
  const choice=contentRevision(task);
  const original=task.taskSelection;
  const {binding,runId}=proposal.execution;
  if(!choice?.applied || !original || !receipt || proposal.state!=="applied" ||
    proposal.execution.scope.ActorID!==scope.userId || proposal.execution.scope.OrganizationID!==scope.organizationId ||
    binding.ContextKind!=="own_product" || binding.TargetPlatform!=="product" || receipt.actor!==scope.userId || receipt.revision!==proposal.revision ||
    receipt.proposal_id!==task.reviewId || task.reviewId!==proposal.proposal_id || task.agentRunId!==runId ||
    task.scopeUnavailable || task.historyUnavailable || task.productKey!==binding.ProductKey ||
    original.subject.id!==binding.ContextID || original.subject.catalogVersion!==binding.CatalogVersion ||
    original.subject.publicationId!==binding.PublicationID || original.capability!==task.kind ||
    !sameContentSelection(original.parameters,proposal.content.selection) ||
    choice.subject.catalogVersion!==receipt.product_version || choice.subject.publicationId!==receipt.publication_id)return;
  return choice;
}

// A scope names an exact subset of this applied review. Never derive it
// from a message, a truncated excerpt, or a different product's draft.
function revisionOptions(choice:ContentRevision,proposal:ProductContentProposal) {
  const {parameters:p,sellingPointsCount:count}=choice;
  const values=proposal.content.after.find(value=>value.field==="selling_points");
  if(p.sellingPoints && (!values || (JSON.parse(values.value) as string[]).length!==count))return;
  const fields=(["title","description","sellingPoints"] as const).filter(key=>p[key]);
  const options:Array<{id:string;choice:ContentRevision}>=[];
  for(let mask=1;mask<(1<<fields.length)-1;mask++){
    const selected=fields.filter((_,i)=>mask&(1<<i));
    const parameters:ContentRevision["parameters"]={targetLanguage:p.targetLanguage};
    for(const field of selected)parameters[field]=true;
    options.push({id:selected.join("-"),choice:{...choice,parameters,
      field:selected.length===1?selected[0]:"combined",label:selected.map(field=>contentFieldLabels[field]).join("、"),
      sellingPointsCount:parameters.sellingPoints?count:undefined}});
  }
  if(count && count>1)for(let i=1;i<=count;i++){
    options.push({id:"point-"+i,choice:{...choice,parameters:{targetLanguage:p.targetLanguage,sellingPoints:true},
      sellingPointPosition:i,field:"sellingPoints",label:`第 ${i} 条卖点`}});
  }
  return options;
}

function InlineRevision({scope,task,proposal,beginSelection,onSelect,hint}:InlineSelection & {
  hint?:ChatRevisionHint;
  scope:AIScope; task:AIWorkbenchTask; proposal:ProductContentProposal;
}) {
  const controller=useRef<AbortController|null>(null);
  const latest=useRef(onSelect);
  useLayoutEffect(()=>{latest.current=onSelect},[onSelect]);
  useEffect(()=>()=>controller.current?.abort(),[]);
  const [checking,setChecking]=useState(false);
  const [failed,setFailed]=useState(false);
  const [target,setTarget]=useState(proposal.selling_point_position && (contentRevision(task)?.sellingPointsCount??0)>1?"point-"+proposal.selling_point_position:"");
  const choice=appliedRevision(task,proposal,scope);
  if(!choice||!onSelect)return null;
  const options=revisionOptions(choice,proposal);
  if(!options)return <p role="status">已采用的卖点数量与商品版本不一致，请重新读取。</p>;
  const selected=hint ? suggestedRevision(hint,choice,options) : options.find(option=>option.id===target)?.choice;
  if(hint&&!selected)return <p role="status">这个范围不适用于当前文案，请在原商品建议中选择续改范围。</p>;
  async function select(){
    if(controller.current)return;
    const current=beginSelection();
    const request=new AbortController();
    controller.current=request;
    setChecking(true);
    setFailed(false);
    try{
      const {signal}=request;
      const {task:fresh}=await requestAIWorkbench({route:"task-read",method:"GET",path:`tasks/${task.id}`,scope,signal});
      if(signal.aborted||!current())return;
      const revision=appliedRevision(fresh,proposal,scope);
      if(!revision||fresh.id!==task.id||fresh.conversationId!==task.conversationId||fresh.proposalId!==task.proposalId||
        fresh.chatOrigin?.messageId!==task.chatOrigin?.messageId||fresh.chatOrigin?.before!==task.chatOrigin?.before||
        revision.route!==choice?.route||revision.sellingPointsCount!==choice.sellingPointsCount){
        setFailed(true);
        return;
      }
      const expected=revision.subject;
      const subject=await resolveTaskSubject(scope,expected,signal);
      if(signal.aborted||!current())return;
      // A hint for the original planned field keeps the same planning
      // flow as a manual continuation. Subsets always require the source.
      const plannedField=hint && selected===choice && revision.route==="planned";
      const next=selected&&!plannedField?{...selected,subject,revisionTaskId:task.id}:{...revision,subject};
      if(subject.catalogVersion!==expected.catalogVersion||subject.publicationId!==expected.publicationId||
        !!target&&!selected||!latest.current?.(next))setFailed(true);
    }catch{
      if(!request.signal.aborted&&current())setFailed(true);
    }finally{
      controller.current=null;
      if(!request.signal.aborted)setChecking(false);
    }
  }
  return <div>
    {hint && selected ? <RevisionPreview revision={selected} proposal={proposal}/> : options.length>0&&<label className="mb-2 block text-sm">续改范围
      <select className="mt-1 block w-full max-w-sm rounded-md border bg-background px-3 py-2 text-foreground"
        value={target} disabled={checking} onChange={event=>{setFailed(false);setTarget(event.target.value)}}>
        <option value="">原有全部字段</option>
        {options.map(option=><option key={option.id} value={option.id}>只改{option.choice.label}</option>)}
      </select>
    </label>}
    <Button type="button" disabled={checking||!!target&&!selected} onClick={()=>void select()}>{hint?"带入本次修改":target?"按所选范围继续改":"继续改"+choice.label}</Button>
    {checking && <p role="status">正在核对已采用的商品版本…</p>}
    {failed && <p role="status">当前无法沿用这份文案，请重新选择商品。</p>}
  </div>;
}

function suggestedRevision(hint:ChatRevisionHint, choice:ContentRevision, options:ReturnType<typeof revisionOptions>) {
  if(hint==="clarify")return;
  // Single-field reviews have no subset option for the field itself.
  if(hint===choice.field)return choice;
  if(hint==="point-1" && choice.sellingPointsCount===1){
    const points=choice.field==="sellingPoints"?choice:options?.find(o=>o.id==="sellingPoints")?.choice;
    if(points)return {...points,sellingPointPosition:1,label:"第 1 条卖点"};
  }
  return options?.find(option=>option.id===hint)?.choice;
}

function RevisionPreview({revision,proposal}:{revision:ContentRevision;proposal:ProductContentProposal}) {
  const values=proposal.content.after;
  const title=values.find(v=>v.field==="title")?.value;
  const field=revision.field==="sellingPoints"?"selling_points":revision.field;
  const original=values.find(v=>v.field===field)?.value;
  const points=field==="selling_points"&&original?JSON.parse(original) as string[]:undefined;
  const excerpt=points ? revision.sellingPointPosition?points[revision.sellingPointPosition-1]:points.join(" · ") : original;
  return <div className="grid min-w-0 gap-1 pb-3 text-sm">
    <div className="text-muted-foreground">{title && field!=="title"?title+" · ":""}版本 {revision.subject.catalogVersion}</div>
    <strong>只改{revision.label}，其他内容保持原样。</strong>
    <div className="line-clamp-3 whitespace-pre-wrap rounded-md bg-muted px-3 py-2 [overflow-wrap:anywhere]">{excerpt}</div>
  </div>;
}

type RevisionSource = {anchor: ChatReviewAnchor; label:string};
export function NaturalRevision({scope,access,conversation,hint,sources,complete,unread,beginSelection,onSelect}:InlineSelection & {
  scope:AIScope; access:string; conversation:string; hint:ChatRevisionHint; sources:RevisionSource[]; complete:boolean; unread:boolean;
}) {
  const [selected,setSelected]=useState("");
  const unique=complete && sources.length===1;
  const source=unique?sources[0]:sources.find(s=>s.anchor.taskId===selected);
  const anchor=source?.anchor;
  const read=useQuery({
    queryKey:["chat-revision-source",scope.organizationId,scope.userId,access,conversation,anchor],
    enabled:!!anchor && hint!=="clarify",
    gcTime:0, retry:false, refetchOnReconnect:false, refetchOnWindowFocus:false,
    queryFn:async({signal})=>{
      if(!anchor?.reviewId)return null;
      const {task}=await requestAIWorkbench({route:"task-read",method:"GET",path:`tasks/${anchor.taskId}`,scope,signal});
      if(task.id!==anchor.taskId || task.conversationId!==conversation || task.proposalId!==anchor.proposalId ||
        task.reviewId!==anchor.reviewId || task.scopeUnavailable || task.historyUnavailable || !contentRevision(task)?.applied)return null;
      const proposal=await fetchProductTitleProposal({organizationId:scope.organizationId,proposalId:anchor.reviewId,signal});
      if(proposal.policy!=="product-content-review-v1"||!appliedRevision(task,proposal,scope))return null;
      return {task,proposal};
    },
  });
  const target=hint==="clarify"?"":hint==="title"||hint==="description"||hint==="sellingPoints"?contentFieldLabels[hint]:"第 "+hint.slice(6)+" 条卖点";
  return <section aria-label="核对续改" className={styles.messageReview}>
    <h3 className="mb-1 text-sm font-semibold">{target?"核对续改 · "+target:"想修改哪一部分？"}</h3>
    {hint==="clarify"?<p>请在原商品建议中选择续改范围。</p>:<>
      {unread&&<p>还有更早的消息，请加载后核对或选择已显示的成果。</p>}
      {!complete&&!unread&&sources.length>0&&<p>无法确认只有一份成果，请选择要修改的文案。</p>}
      {!sources.length?<p>未找到可续改的已采用文案，请核对原商品建议。</p>:!unique&&
        <label className="mb-2 block text-sm">选择已采用的文案
          <select className="mt-1 block w-full min-w-0 max-w-full rounded-md border bg-background px-2 py-2 text-foreground"
            value={selected} onChange={event=>{beginSelection();setSelected(event.target.value)}}>
            <option value="">请选择原成果</option>
            {sources.map(({anchor,label})=><option key={anchor.taskId} value={anchor.taskId}>{label}</option>)}
          </select>
        </label>}
      {anchor && (read.isFetching||read.isPending?<p role="status">正在核对原商品建议…</p>:
        read.isError||!read.data?<p role="status">无法核对这份文案，请重新查看原商品建议。</p>:
        <InlineRevision key={anchor.taskId} {...read.data} hint={hint} scope={scope} onSelect={onSelect} beginSelection={beginSelection}/>)}
    </>}
  </section>;
}
