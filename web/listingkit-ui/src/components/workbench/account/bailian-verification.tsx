"use client";

import {useEffect,useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {ModelRouteError, modelRouteRequest, type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {formatCurrencyMicros} from "@/lib/contracts/model-route-pricing";
import {bailianVerificationReceipt, currentBailianVerification, bailianShortTaskVerificationReceipt, currentBailianShortTaskVerification} from "@/lib/contracts/platform-model-channels";
import {AccountDialog} from "./account-dialog";
import styles from "./model-route-pricing.module.css";

const resultMessages = {
 "checking": "正在核对回复和用量。可以返回后重新读取结果。",
 "verified": "回复和用量已核对。开放前还需确认企业用途和 AI 点数预算。",
 "not-verified": "本次验证未通过，请核对渠道配置和已返回的用量。",
 "unconfirmed": "本次结果未能确认，请核对百炼用量记录。",
};
const checkTime = new Intl.DateTimeFormat("zh-CN",{dateStyle:"short",timeStyle:"medium"});

type Props = {scope:ModelRouteScope; member:string; connectionId:string; revision:string; canStart:boolean; shortTaskAvailable?:boolean};

export function BailianVerification(props:Props) {
 return <>
  <VerificationMode {...props} shortTask={false}/>
  {props.shortTaskAvailable && <VerificationMode {...props} shortTask/>}
 </>;
}

function VerificationMode({scope,member,connectionId,revision,canStart,shortTask}:Props & {shortTask:boolean}) {
 const operation = shortTask ? "bailian-short-task-verification" : "bailian-verification";
 const path = `/platform-channels/${connectionId}/${operation}`;
 const query = useQuery({queryKey:["model-services",scope,path,revision],
  queryFn:({signal})=>shortTask ? modelRouteRequest(scope,path,currentBailianShortTaskVerification,{signal}) :
   modelRouteRequest(scope,path,currentBailianVerification,{signal}),retry:false,refetchOnWindowFocus:false,gcTime:0});
 const [confirming,setConfirming] = useState(false);
 const [sending,setSending] = useState(false);
 const [message,setMessage] = useState("");
 const [mustRead,setMustRead] = useState(false);
 const active = useRef<AbortController|null>(null);
 useEffect(()=>()=>active.current?.abort(),[]);
 const result = query.data?.result;
 const ready = result?.status==="not-started" && !query.isError && !query.isFetching && canStart && !mustRead && !!member;

 async function start() {
  if (!ready || active.current) return;
  const controller = new AbortController();
  active.current = controller;
  setSending(true);
  setConfirming(false);
  setMessage("");
  try {
   const request = {method:"POST",signal:controller.signal,
    headers:{"Content-Type":"application/json","Idempotency-Key":crypto.randomUUID()},
    body:JSON.stringify({expectedMemberId:member,credentialRevision:revision})} as const;
   if (shortTask) await modelRouteRequest(scope,path,bailianShortTaskVerificationReceipt,request);
   else await modelRouteRequest(scope,path,bailianVerificationReceipt,request);
   if (!controller.signal.aborted && (await query.refetch()).isError) setMustRead(true);
  } catch(error) {
   if (controller.signal.aborted) return;
   const code = error instanceof ModelRouteError ? error.code : "OUTCOME_UNKNOWN";
   if (code==="NEEDS_CONFIGURATION") setMessage("请确认渠道已启用，且关联了有效、满足测试费用上限的参考价。");
   else if (code==="FORBIDDEN") setMessage("当前账号无权验证此渠道。");
   else {
    setMustRead(true);
    setMessage("请重新读取本次验证结果。");
   }
  } finally {
   active.current = null;
   if (!controller.signal.aborted) setSending(false);
  }
 }

 async function reread() {
  const read = await query.refetch();
  if (!read.isError && read.data?.result.status!=="not-started") {
   setMustRead(false);
   setMessage("");
  }
 }

 return <section className={styles.stack} aria-label={shortTask ? "短任务模式" : "标准调用"}>
  {sending && <p role="status">正在验证调用…</p>}
  {result && result.status!=="not-started" && <p role="status">{shortTask && result.status==="verified" ? "短任务模式的回复和用量已核对。" : resultMessages[result.status]}</p>}
  {result?.checkedAt && <p>记录时间 <time dateTime={result.checkedAt}>{checkTime.format(new Date(result.checkedAt))}</time></p>}
  {result?.normal && <p>普通回复 · 输入 {result.normal.inputTokens} Token · 输出 {result.normal.outputTokens} Token · 参考费用 ¥{formatCurrencyMicros(result.normal.referenceCostMicros)}</p>}
  {result?.capped && <p>输出上限测试 · 输入 {result.capped.inputTokens} Token · 输出 {result.capped.outputTokens} Token · 参考费用 ¥{formatCurrencyMicros(result.capped.referenceCostMicros)}</p>}
  {message && <p role="alert">{message}</p>}
  {query.isError && <p role="alert">暂时无法读取验证结果。</p>}
  {result?.status==="not-started" && <p>{shortTask ? "待核对短任务模式" : "待核对调用和用量"}</p>}
  {(query.isError||mustRead||result?.status==="checking")&&
   <Button variant="outline" disabled={query.isFetching||sending} onClick={()=>void reread()}>{shortTask ? "重新读取短任务验证结果" : "重新读取验证结果"}</Button>}
  {result?.status==="not-started" && canStart && <Button variant="outline" disabled={!ready||sending} onClick={()=>setConfirming(true)}>{shortTask ? "验证短任务模式" : "验证调用"}</Button>}
  {confirming && <AccountDialog title={shortTask ? "验证千问短任务模式" : "验证千问调用"} onClose={()=>setConfirming(false)}>
   <p>将用此渠道向百炼发送最多两条短测试。参考费用最多 ¥0.05，由平台渠道承担。企业 AI 点数不参与结算。</p>
   <div className={styles.actions}>
    <Button variant="outline" onClick={()=>setConfirming(false)}>取消</Button>
    <Button disabled={!ready} onClick={()=>void start()}>开始验证</Button>
   </div>
  </AccountDialog>}
 </section>;
}
