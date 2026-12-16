"use client";

import {useState} from "react";
import {queryOptions,useQuery} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {fetchProductTitleProposal} from "@/lib/api/product-title-review-client";
import type {ProductContentProposal} from "@/lib/api/product-title-review";
import type {AIWorkbenchTask,ChatRevisionHint,ChatVersionChange,AITaskSubject} from "@/lib/contracts/ai-workbench";
import {copyTargetsLabel,copyTargetsSchema,sameContentSelection,type CopyTargets} from "@/lib/contracts/content-selection";
import {Difference,contentValueLabels,listItems,sameContentValue} from "../task-center/content-review-presentation";
import styles from "../task-center/title-review.module.css";
import type {ChatReviewAnchor} from "./chat-proposal-review";
import {contentRevision} from "./content-return";

export type ReadContext={scope:AIScope;access:string;conversation:string};
export type RevisionSource={anchor:ChatReviewAnchor; label:string; sequence:number; change?:ChatVersionChange};

export function sameVersion(a:AITaskSubject,b:AITaskSubject) {
  return a.kind==="own_product" && b.kind===a.kind && a.id===b.id &&
    a.catalogVersion===b.catalogVersion && a.publicationId===b.publicationId;
}

// Walk back through exact receipt edges, never through adjacent messages.
// A fork, duplicate or missing edge ends the visible chain.
export function predecessors(sources:RevisionSource[],end:RevisionSource) {
  const chain=[end];
  const same=sources.filter(s=>s.change && s.change.after.id===end.change?.after.id);
  while(chain.length<same.length){
    const from=chain[chain.length-1].change?.before;
    if(!from || same.filter(s=>sameVersion(s.change!.before,from)).length!==1)break;
    const prior=same.filter(s=>sameVersion(s.change!.after,from));
    if(prior.length!==1 || chain.includes(prior[0]))break;
    chain.push(prior[0]);
  }
  return chain;
}

export function singleChainHead(sources:RevisionSource[]) {
  if(sources.length<=1)return sources[0];
  if(sources.some(s=>!s.change))return;
  const heads=sources.filter(s=>!sources.some(other=>sameVersion(s.change!.after,other.change!.before)));
  if(heads.length===1 && predecessors(sources,heads[0]).length===sources.length)return heads[0];
}

function matchesOrigin(task:AIWorkbenchTask,p:ProductContentProposal,scope:AIScope) {
  const original=task.taskSelection;
  if(!p.execution)return false;
  const {binding,runId}=p.execution;
  return !!(original && p.owner===scope.userId &&
    p.execution.scope.ActorID===scope.userId && p.execution.scope.OrganizationID===scope.organizationId &&
    binding.ContextKind==="own_product" && binding.TargetPlatform==="product" && task.reviewId===p.proposal_id &&
    task.agentRunId===runId && !task.scopeUnavailable && !task.historyUnavailable && task.productKey===binding.ProductKey &&
    original.subject.kind==="own_product" && original.subject.id===binding.ContextID && original.subject.catalogVersion===binding.CatalogVersion &&
    original.subject.publicationId===binding.PublicationID && original.capability===task.kind &&
    sameContentSelection(original.parameters,p.content.selection));
}

function matchesReview(task:AIWorkbenchTask,p:ProductContentProposal,scope:AIScope) {
  const receipt=p.apply_receipt;
  return !!receipt&&p.state==="applied"&&receipt.actor===scope.userId&&receipt.revision===p.revision&&
    receipt.proposal_id===task.reviewId&&matchesOrigin(task,p,scope);
}

export function appliedRevision(task:AIWorkbenchTask,p:ProductContentProposal,scope:AIScope) {
  const choice=contentRevision(task);
  if(choice?.applied && matchesReview(task,p,scope) && choice.subject.catalogVersion===p.apply_receipt?.product_version &&
    choice.subject.publicationId===p.apply_receipt.publication_id)return choice;
}

export function useVerifiedCopy(context:ReadContext,source:RevisionSource|undefined,current:boolean){
  return useQuery(verifiedCopyOptions(context,source,current));
}

export function verifiedCopyOptions({scope,access,conversation}:ReadContext,source:RevisionSource|undefined,current:boolean,pendingFor?:AITaskSubject) {
  const anchor=source?.anchor, change=source?.change;
  return queryOptions({
    queryKey:["chat-revision-source",scope.organizationId,scope.userId,access,conversation,anchor,current,pendingFor],
    enabled:!!anchor, staleTime:0,refetchOnMount:"always",gcTime:0,retry:false,refetchOnReconnect:false,refetchOnWindowFocus:false,
    queryFn:async({signal})=>{
      if(!anchor?.reviewId)return null;
      const {task}=await requestAIWorkbench({route:"task-read",method:"GET",path:`tasks/${anchor.taskId}`,scope,signal});
      if(task.id!==anchor.taskId || task.conversationId!==conversation || task.proposalId!==anchor.proposalId ||
        task.reviewId!==anchor.reviewId || task.scopeUnavailable || task.historyUnavailable || !task.projectionAvailable ||
        !task.productDetailsAvailable || task.kind!=="product.content.localize" || !task.taskSelection || !task.chatOrigin ||
        (pendingFor?task.state!=="WAITING_CONFIRMATION"||task.reviewState!=="pending"||!sameVersion(task.taskSelection.subject,pendingFor):
          task.state!=="COMPLETED" || task.reviewState!=="applied" || current&&!contentRevision(task)?.applied))return null;
      const proposal=await fetchProductTitleProposal({organizationId:scope.organizationId,proposalId:anchor.reviewId,signal});
      if(proposal.policy!=="product-content-review-v1")return null;
      if(pendingFor){
        const position=proposal.selling_point_position;
        if(!matchesOrigin(task,proposal,scope)||!position||position>10||proposal.state!=="pending"||
          proposal.revision!=="1"||proposal.content.decisions?.length||anchor.summary?.sellingPointPosition!==position||
          !sameContentSelection(anchor.summary.parameters,proposal.content.selection))return null;
        return {task,proposal};
      }
      if(!matchesReview(task,proposal,scope)||current&&!appliedRevision(task,proposal,scope))return null;
      const receipt=proposal.apply_receipt;
      if(change && (!sameVersion(change.before,task.taskSelection.subject) || !receipt ||
        change.after.id!==change.before.id || change.after.catalogVersion!==receipt.product_version ||
        change.after.publicationId!==receipt.publication_id || !anchor.summary ||
        !sameContentSelection(anchor.summary.parameters,proposal.content.selection) ||
        anchor.summary.sellingPointPosition!==proposal.selling_point_position))return null;
      return {task,proposal};
    }
  });
}

function versionLabel(change:ChatVersionChange){
  return "版本 "+change.before.catalogVersion+" → "+change.after.catalogVersion;
}

export function VersionComparison({proposal,change,hint,onRestore}:{onRestore?:(targets:CopyTargets)=>void;proposal:ProductContentProposal;change:ChatVersionChange;hint?:ChatRevisionHint}) {
  const [feedback,setFeedback]=useState("");
  const requested=hint?.startsWith("previous-")?hint.slice(9):undefined;
  const position=requested?.startsWith("point-")?Number(requested.slice(6)):undefined;
  const field=position || requested==="sellingPoints"?"selling_points":requested;
  const {before,after,selection}=proposal.content;
  const rows=after.flatMap((v,i)=>{
    if(field && field!==v.field)return [];
    const base=before[i];
    if(position){
      const old=listItems(base)?.slice(position-1,position),next=listItems(v)?.slice(position-1,position);
      if(!old||!next||(!old.length&&!next.length))return [];
      return [{label:contentValueLabels[v.field],base:{...base,value:JSON.stringify(old)},next:{...v,value:JSON.stringify(next)},text:old[0]??""}];
    }
    const list=listItems(base);
    return [{label:contentValueLabels[v.field],base,next:v,text:list?list.join("\n"):v.field==="selling_points"?"":base.value}];
  });
  const copied=rows.filter(r=>!sameContentValue(r.base,r.next)&&r.text);
  const copy=copied.map(r=>r.text).join("\n\n");
  const copyHint=position?`只复制第 ${position} 条卖点的上版文字。`:
    copied.some(r=>r.base.field==="selling_points")?"复制有变化的字段，卖点按整组复制。":"只复制有变化的字段。";
  async function copyPrevious(){
    try{await navigator.clipboard.writeText(copy);setFeedback("上版文字已复制，商品未变更。")}
    catch{setFeedback("无法复制，请直接选取上版文字。")}
  }
  return <section aria-label="上版文案核对" className="grid min-w-0 gap-2 text-sm [overflow-wrap:anywhere]">
    <strong>{versionLabel(change)} · {selection.targetLanguage}</strong>
    {rows.length===0&&<p>这次采用没有对应的内容，请核对原商品建议。</p>}
    {rows.map(row=><div key={row.label} className={`${styles.comparison} ${styles.comparisonGrid}`}>
      {!position&&<h3>{row.label}{sameContentValue(row.base,row.next)?" · 未变":""}</h3>}
      <Difference before={row.base} after={row.next} left="上版文字" right="本次采用" position={position}/>
    </div>)}
    {!!copy&&<div><Button size="sm" variant="outline" type="button" onClick={()=>void copyPrevious()}>复制上版文字</Button>
      <p className="mt-1 text-xs text-muted-foreground">{copyHint}</p></div>}
    {feedback&&<p role="status">{feedback}</p>}
    {onRestore&&proposal.execution_mode&&proposal.execution_mode.mode!=="read_only"&&!selection.seoKeywords&&
      <RestoreChoices key={JSON.stringify([proposal.proposal_id,proposal.revision,hint])} proposal={proposal}
        field={field} position={position} send={onRestore}/>}
  </section>;
}

function RestoreChoices({proposal,field,position,send}:{
  proposal:ProductContentProposal;field?:string;position?:number;send:(targets:CopyTargets)=>void;
}){
  const [chosen,setChosen]=useState<string[]>([]);
  const {before,after}=proposal.content;
  const available=after.flatMap((current,i):string[]=>{
    if(field&&field!==current.field)return [];
    const old=before[i];
    if(!old.value||sameContentValue(old,current))return [];
    if(current.field==="title"||current.field==="description")return [current.field];
    if(current.field!=="selling_points")return [];
    const prior=listItems(old);
    return (listItems(current)??[]).flatMap((point,j)=>{
      const n=j+1;
      if(n>10||!prior?.[j]||prior[j]===point||position&&n!==position||
        proposal.selling_point_position&&n!==proposal.selling_point_position)return [];
      return [String(n)];
    });
  });
  if(!available.length)return null;
  if(position)return <div className="grid gap-1">
    <Button type="button" className="h-auto min-h-9 whitespace-normal" onClick={()=>send({positions:[position]})}>将第 {position} 条换回上版并送审</Button>
    <p className="text-xs text-muted-foreground">保留其他卖点，不重新生成。确认应用后才会修改商品。</p>
  </div>;
  const selected=available.filter(k=>chosen.includes(k));
  const positions=selected.filter(k=>k!=="title"&&k!=="description").map(Number);
  const targets=copyTargetsSchema.safeParse({
    ...(selected.includes("title")&&{title:true}),
    ...(selected.includes("description")&&{description:true}),
    ...(positions.length>0&&{positions})
  });
  return <fieldset className="grid min-w-0 gap-2 border-t pt-3">
    <legend className="font-semibold">要换回上版的内容</legend>
    <div className="flex flex-wrap gap-x-4">
      {available.map(key=><label key={key} className="inline-flex min-h-9 cursor-pointer items-center gap-2">
        <input className="size-4 accent-primary" type="checkbox" checked={chosen.includes(key)}
          onChange={event=>setChosen(event.target.checked?[...chosen,key]:chosen.filter(k=>k!==key))}/>
        {key==="title"?"标题":key==="description"?"描述":`第 ${key} 条卖点`}
      </label>)}
    </div>
    {targets.success&&<p>将恢复{copyTargetsLabel(targets.data)}。{targets.data.description&&"描述仅恢复纯文本。"}</p>}
    <p className="text-xs text-muted-foreground">未选内容保持当前版本。确认应用后才会修改商品。</p>
    <Button type="button" disabled={!targets.success} className="h-auto min-h-9 whitespace-normal"
      onClick={()=>{if(targets.success)send(targets.data)}}>恢复所选内容并送审</Button>
  </fieldset>;
}

export function VersionHistory({sources,source,...context}:ReadContext & {sources:RevisionSource[];source:RevisionSource}) {
  const [open,setOpen]=useState(false);
  const [selected,setSelected]=useState(source.anchor.taskId);
  const chain=open?predecessors(sources,source):[];
  const active=chain.find(s=>s.anchor.taskId===selected);
  const read=useVerifiedCopy(context,active,false);
  if(!source.change)return null;
  return <div className="grid min-w-0 gap-2">
    <Button type="button" variant="outline" className="h-auto max-w-full justify-self-start whitespace-normal" aria-expanded={open}
      onClick={()=>setOpen(!open)}>{open?"收起":"查看"}版本 {source.change.before.catalogVersion} → {source.change.after.catalogVersion} 的差异</Button>
    {open&&<>
      {chain.length>1&&<label className="text-sm">选择版本对比
        <select className="mt-1 block w-full rounded-md border bg-background p-2 text-foreground"
          value={selected} onChange={event=>setSelected(event.target.value)}>
          {chain.map(row=><option key={row.anchor.taskId} value={row.anchor.taskId}>{versionLabel(row.change!)}</option>)}
        </select>
      </label>}
      {active&&read.isFetching?<p role="status">正在核对采用记录…</p>:
        !active?.change||!read.isSuccess||read.isPaused||!read.data?<p role="status">无法核对这份文案，请重新查看原商品建议。</p>:
        <VersionComparison key={active.anchor.taskId} proposal={read.data.proposal} change={active.change}/>}
    </>}
  </div>;
}
