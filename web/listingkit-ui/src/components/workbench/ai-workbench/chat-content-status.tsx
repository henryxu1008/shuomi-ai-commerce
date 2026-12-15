"use client";

import Link from "next/link";
import {useEffect, useState, type ReactNode} from "react";
import {ArrowUpRight, CircleCheck, CircleDashed, CirclePause, ClipboardCheck, FileText, LoaderCircle, TriangleAlert} from "lucide-react";
import type {ChatContentSummary} from "@/lib/contracts/ai-workbench";
import {contentSelectionLabel} from "@/lib/contracts/content-selection";
import {requestAIWorkbench, type AIScope} from "@/lib/api/ai-workbench";
import styles from "./chat-content-status.module.css";

const stages = {
  pending:["待审核", ClipboardCheck, "active"],
  accepted:["已接受，待应用", ClipboardCheck, "active"],
  applied:["已应用", CircleCheck, "done"],
  rejected:["已拒绝", CirclePause, "neutral"],
  submission:["已生成，待送审", FileText, "active"],
  running:["生成中", LoaderCircle, "active"],
  paused:["已暂停", CirclePause, "neutral"],
  start:["尚未启动", CircleDashed, "neutral"],
  unknown:["结果待核实", TriangleAlert, "warning"],
  missing:["需要补充资料", TriangleAlert, "warning"],
  failed:["生成失败", TriangleAlert, "warning"],
  blocked:["暂不可送审", CirclePause, "neutral"],
  unavailable:["进度暂不可用", TriangleAlert, "neutral"],
} as const;

function stage(summary:ChatContentSummary, submission:boolean):keyof typeof stages {
  if("reviewState" in summary)return summary.reviewState;
  if(summary.reason==="EXECUTION_OUTCOME_UNKNOWN")return "unknown";
  if(summary.reason==="START_NOT_CLAIMED")return "start";
  if(summary.reason==="CONTENT_EVIDENCE_MISSING")return "missing";
  if(summary.state==="ERROR")return "failed";
  if(summary.state==="PAUSED")return "paused";
  if(summary.state==="RUNNING")return "running";
  if(summary.state==="WAITING_CONFIRMATION")return submission?"submission":"blocked";
  return "unavailable";
}

type ProgressSource = {scope:AIScope;conversationId:string;proposalId:string;taskId:string;refresh:()=>void};

// Watch only the newest running task, never poll all loaded chat pages.
// A change of phase requires a new authoritative reply link before any action.
function useRunningTask(source:ProgressSource|undefined) {
  const {scope,conversationId,proposalId,taskId,refresh}=source??{};
  const [stopped,setStopped]=useState(false);
  const userId=scope?.userId, organizationId=scope?.organizationId;
  useEffect(()=>{
    if(!taskId||!userId||!organizationId||!refresh)return;
    const controller=new AbortController();
    const {signal}=controller;
    let remaining=12;
    async function check(){
      try{
        const {task}=await requestAIWorkbench({route:"task-read",method:"GET",path:`tasks/${taskId}`,
          scope:{userId:userId!,organizationId:organizationId!},signal});
        if(signal.aborted)return;
        if(task.id!==taskId||task.proposalId!==proposalId||task.conversationId!==conversationId||
          !task.projectionAvailable||!task.productDetailsAvailable||task.scopeUnavailable||task.historyUnavailable){
          setStopped(true);
          return;
        }
        if(task.state!=="RUNNING"||task.reviewId||task.canReview){
          refresh?.();
          return;
        }
        if(--remaining>0)timer=window.setTimeout(check,10_000);
        else setStopped(true);
      }catch{
        if(!signal.aborted)setStopped(true);
      }
    }
    let timer=window.setTimeout(check,10_000);
    return ()=>{controller.abort();window.clearTimeout(timer)};
  },[taskId,proposalId,conversationId,userId,organizationId,refresh]);
  return stopped;
}

export function ChatContentStatus({summary,taskId,submission,watch,children}:{
  summary:ChatContentSummary; taskId:string; submission?:boolean; watch?:ProgressSource; children?:ReactNode;
}){
  const stopped=useRunningTask(watch);
  const status=stopped?"unavailable":stage(summary,!!submission);
  const [label,Icon,tone]=stages[status];
  const copy="reviewState" in summary?summary:undefined;
  return <section className={styles.card} aria-label="商品文案进展">
    <div className={styles.header}>
      <span className={styles.badge} data-tone={tone} role="status">
        <Icon aria-hidden size={15} className={status==="running"?"motion-safe:animate-spin":undefined}/>{label}
      </span>
      <span className={styles.fields}>{contentSelectionLabel(summary.parameters)}{summary.sellingPointPosition&&` · 只改第 ${summary.sellingPointPosition} 条`}</span>
    </div>
    {copy && <dl className={styles.excerpts}>
      {copy.title && <><dt>标题</dt><dd dir="auto">{copy.title}</dd></>}
      {copy.description && <><dt>描述</dt><dd dir="auto">{copy.description}</dd></>}
      {copy.revisedSellingPoint&&<><dt>第 {copy.sellingPointPosition} 条 · 共 {copy.sellingPointsCount} 条</dt><dd dir="auto">{copy.revisedSellingPoint}</dd></>}
      {copy.firstSellingPoint && <><dt>卖点 · {copy.sellingPointsCount} 条</dt><dd dir="auto">{copy.firstSellingPoint}</dd></>}
    </dl>}
    {status==="unknown" && <span className={styles.note}>请到原任务核实结果，避免重复生成。</span>}
    {status==="blocked" && <span className={styles.note}>请在原任务核对商品版本和送审条件。</span>}
    {status==="unavailable" && <span className={styles.note}>请刷新会话或查看原任务。</span>}
    <div className={styles.actions}>
      {children}
      <Link href={`/workbench/ai/tasks/${taskId}`} prefetch={false}>查看原任务<ArrowUpRight aria-hidden size={15}/></Link>
    </div>
  </section>;
}
