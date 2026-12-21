"use client";
import {useEffect,useLayoutEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {requestAIWorkbench,AIWorkbenchError,type AIScope} from "@/lib/api/ai-workbench";
import {aiScheduleInput,aiScheduleControl,aiScheduleEdit,aiWorkbenchPath,type AIScheduledPlan,type AIScheduleQuote} from "@/lib/contracts/ai-workbench";
import {isAcquisitionUUID} from "@/lib/contracts/product-acquisition";
import {ScheduleQuoteSummary} from "./schedule-form";
import {errorText} from "./task-presentation";
import styles from "./schedules.module.css";

type Command={action:"create"|"edit"|"pause"|"resume"|"close"|"delete";path:string;key:string;body:object};
function validCommand(value:unknown):value is Command{
 if(!value||typeof value!=="object")return false;
 const v=value as Command;if(!["create","edit","pause","resume","close","delete"].includes(v.action)||typeof v.path!=="string"||typeof v.key!=="string"||!isAcquisitionUUID(v.key))return false;
 const method=v.action==="edit"?"PATCH":"POST";
 return aiWorkbenchPath(method,v.path.split("/"))===`schedule-${v.action}`&&(v.action==="create"?aiScheduleInput:v.action==="edit"?aiScheduleEdit:aiScheduleControl).safeParse(v.body).success;
}

const labels={create:"新建计划",edit:"编辑计划",pause:"暂停未来执行",resume:"恢复未来执行",close:"结束计划",delete:"删除计划"};
const retryLabels={create:"继续创建原计划",edit:"继续保存原修改",pause:"继续暂停原计划",resume:"继续恢复原计划",close:"继续结束原计划",delete:"继续删除原计划"};
const target=(command:Command)=>command.action==="create"?undefined:command.path.split("/")[1];
const changed=()=>new Error("Schedule request changed");
function matches(command:Command,plan?:AIScheduledPlan){
 if(!plan?.detailsAvailable||plan.deleted||plan.id!==target(command)||plan.revision!==(command.body as {expectedRevision:string}).expectedRevision)return false;
 switch(command.action){
  case "delete":return true;
  case "resume":return plan.state==="PAUSED";
  case "pause":return plan.state!=="PAUSED"&&plan.state!=="CLOSED";
  default:return plan.state!=="CLOSED";
 }
}

// Reuse the original confirmation. A new quote must never silently replace it.
async function originalQuote(scope:AIScope,command:Command,plan?:AIScheduledPlan){
 if(command.action!=="edit"&&command.action!=="create")return;
 const input=command.action==="create"?aiScheduleInput.parse(command.body):(()=>{
  const edit=aiScheduleEdit.parse(command.body);
  if(!plan)throw changed();
  return {scheduleId:plan.id,rule:edit.rule,confirmation:edit.confirmation,...(edit.changes?{...edit.changes,expectedRevision:edit.expectedRevision}:{maxOccurrences:plan.maxOccurrences})};
 })();
 const {confirmation,...body}=input;
 const quote=await requestAIWorkbench({route:"schedule-quote",method:"POST",path:"schedules/quote",scope,body});
 if(!confirmation||quote.confirmation!==confirmation)throw new AIWorkbenchError("PROPOSAL_STALE");
 return quote;
}

type Recovery={command:Command;quote?:AIScheduleQuote};
type Options={scope:AIScope;canUse:boolean;ready:boolean;creationReady:boolean;plan?:AIScheduledPlan;selected?:string;
 open:(id?:string)=>void;refresh:()=>void;setNotice:(s:string)=>void;setError:(s:string)=>void};
export function useScheduleCommand({scope,canUse,ready,creationReady,plan,selected,open,refresh,setNotice,setError}:Options){
 const storageKey=`ai-workbench-schedule-command:${scope.userId}:${scope.organizationId}`;
 const [pending,setPending]=useState<Command>(),[busy,setBusy]=useState(false),[restored,setRestored]=useState(false);
 const [checked,setChecked]=useState<Recovery>();
 const active=useRef(false),inFlight=useRef(false);
 useLayoutEffect(()=>{active.current=true;return()=>{active.current=false};},[]);
 useEffect(()=>{
  let current=true;
  queueMicrotask(()=>{
   if(!current)return;
   try{
    const wire=sessionStorage.getItem(storageKey);
    if(wire!==null){
     const command:unknown=JSON.parse(wire);
     if(!validCommand(command)){setError("暂时无法核实上次操作，请保留页面并联系支持人员。");return;}
     setPending(command);
    }
    setRestored(true);
   }catch{setError("浏览器暂时无法记录操作，请检查浏览器设置后重试。");}
  });
  return()=>{current=false};
 },[storageKey,setError]);
 function check(command?:Command){
  if(!active.current||sessionStorage.getItem(storageKey)!==(command?JSON.stringify(command):null))throw changed();
 }
 function clear(command:Command){
  check(command);
  sessionStorage.removeItem(storageKey);
  check();
  setPending(undefined);
  setChecked(undefined);
 }
 const targetReady=pending?.action==="create"
  ?creationReady&&!selected&&aiScheduleInput.parse(pending.body).kind==="store.operating-daily-report"
  :pending&&selected===target(pending)&&matches(pending,plan);
 const mayRetry=canUse&&pending&&checked?.command===pending&&targetReady&&(
  pending.action==="edit"||pending.action==="create"?!!checked.quote&&ready:pending.action!=="resume"||ready);
 function failure(command:Command,err:unknown,recovering:boolean){
   // Only authoritative rejection can retire a mutation key. A server 503 or
   // deadline may follow a committed DB write, just like a lost HTTP response.
   if(err instanceof AIWorkbenchError&&err.commandAccepted===false){clear(command);refresh();}
   else if(!recovering&&err instanceof AIWorkbenchError&&["INVALID_REQUEST","INPUT_TOO_LARGE","FORBIDDEN","NOT_FOUND","IDEMPOTENCY_CONFLICT","PROPOSAL_STALE","REVISION_MISMATCH","MANUAL_REVIEW_REQUIRED","AUTHENTICATION_REQUIRED","ORGANIZATION_SELECTION_REQUIRED","ORGANIZATION_ACCESS_DENIED","ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_SUSPENDED","PERMISSION_DENIED","ORGANIZATION_CONTEXT_CHANGED","IDENTITY_CONTEXT_CHANGED"].includes(err.code)){clear(command);if(err.code==="REVISION_MISMATCH"||err.code==="PROPOSAL_STALE")refresh();}
   setError(err instanceof AIWorkbenchError?err.commandAccepted===false?"已核实原操作没有提交，可以调整内容后重新保存。":err.code==="REVISION_MISMATCH"?"计划已被更新。已重新读取最新状态，请核对后重新操作。":err.code==="MANUAL_REVIEW_REQUIRED"?"请先把智能体切换为默认或只读模式，并重新核对方案。":errorText(err):"暂时无法记录或恢复这次操作，请检查浏览器设置。");

 }
 async function run(operation:()=>Promise<void>){
  if(!restored||inFlight.current)return;
  inFlight.current=true;
  setBusy(true);setError("");setNotice("");setChecked(undefined);
  try{await operation();}
  catch{if(active.current)setError("无法核对浏览器中的原操作，请重新打开定时任务。");}
  finally{inFlight.current=false;if(active.current)setBusy(false);}
 }
 async function verify(command:Command){
  check(command);
  const {action,key,body}=command,id=target(command);
  const lookup=action==="create"?{action,create:body}:{action,planId:id,control:body};
  let receipt;
  try{
   receipt=await requestAIWorkbench({route:"schedule-receipt",method:"POST",path:"schedules/receipt",scope,key,body:lookup});
  }catch(err){
   check(command);failure(command,err,true);return;
  }
  check(command);
  if(receipt.key!==key||receipt.action!==action||(receipt.found&&id&&receipt.planId!==id))throw changed();
  if(receipt.found){
   clear(command);
   open(action==="delete"?undefined:receipt.planId);
   setNotice(action==="delete"?"计划已删除，已有结果和执行记录仍保留。":"已查到原操作的保存记录，请查看计划当前状态。");
   refresh();return;
  }
  open(id);
  try{
   const current=id?(await requestAIWorkbench({route:"schedule-read",method:"GET",path:"schedules/"+id,scope})).plan:undefined;
   check(command);
   if(id&&!matches(command,current)){
    setError("原计划已变化或暂时无法查看，未重新提交。请保留原操作并再次核实。");return;
   }
   const quote=canUse&&(action==="edit"&&ready||action==="create"&&creationReady&&aiScheduleInput.parse(body).kind==="store.operating-daily-report")
    ?await originalQuote(scope,command,current):undefined;
   check(command);setChecked({command,quote});
  }catch{
   check(command);setError("原计划或确认内容暂时无法核对，未重新提交。请稍后核实。");
  }
 }
 async function execute(command:Command){
  if(!canUse||!validCommand(command)||pending&&(!mayRetry||command!==pending))return;
  return run(async()=>{
   check(pending);
   if(!pending){
    sessionStorage.setItem(storageKey,JSON.stringify(command));check(command);setPending(command);
   }
   const {action,path,key,body}=command;
   try{
    const result=await requestAIWorkbench({route:`schedule-${action}`,method:action==="edit"?"PATCH":"POST",path,scope,key,body});
    check(command);
    if(action!=="create"&&result.plan.id!==target(command)||action==="delete"&&!result.plan.deleted)throw changed();
    clear(command);open(action==="delete"?undefined:result.plan.id);
    setNotice(action==="delete"?"计划已删除，已有结果和执行记录仍保留。":result.plan.registrationState==="MATCHED"?"计划已保存。":"计划已保存，启用状态仍在确认，请勿重复创建。");
    refresh();
   }catch(err){
    check(command);failure(command,err,!!pending);
   }
  });
 }
 const recovery=pending?<section className={styles.recovery} aria-label="原操作">
  <div>
   <h2>上次操作结果待核实</h2>
   <p>原操作 · {labels[pending.action]}</p>
   {pending.action==="create"?<p>请求编号 {pending.key}</p>:<p>计划编号 {target(pending)} · 版本 {(pending.body as {expectedRevision:string}).expectedRevision}</p>}
   {targetReady&&plan&&pending.action!=="create"?<p>原计划 · {plan.storeName?plan.storeName+" · ":""}{plan.goalSummary}</p>:null}
   <p>{checked?"暂未查到回执，原请求仍可能已受理。":"核实只查询原操作，不会再次提交。"}</p>
   {checked&&!canUse?<p>当前仅可查询，不能再次提交。</p>:null}
   {mayRetry&&checked?.quote?<ScheduleQuoteSummary value={checked.quote} report={!!checked.quote.report} editing={pending.action==="edit"}/>:null}
   {mayRetry&&pending.action==="delete"?<p>继续删除后，原计划不再执行，也不再显示在定时列表中。已经开始的任务、已有报告和执行记录会保留。</p>:null}
   {mayRetry&&pending.action==="close"?<p>继续结束后，原计划不再执行，且不能恢复。</p>:null}
  </div>
  <Button disabled={busy} onClick={()=>void run(()=>verify(pending))}>{busy?"正在处理…":"核实原操作"}</Button>
  {mayRetry?<Button variant={pending.action==="delete"||pending.action==="close"?"destructive":"outline"} disabled={busy} onClick={()=>void execute(pending)}>{retryLabels[pending.action]}</Button>:null}
 </section>:null;
 return {locked:!restored||busy||!!pending,execute,recovery};
}
