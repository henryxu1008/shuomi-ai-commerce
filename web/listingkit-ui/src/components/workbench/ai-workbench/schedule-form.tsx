"use client";
import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {ExecutionModelSummary} from "../agents/execution-model-summary";
import {Input} from "@/components/ui/input";
import {Select} from "@/components/ui/select";
import {Textarea} from "@/components/ui/textarea";
import {requestAIWorkbench,AIWorkbenchError,type AIScope} from "@/lib/api/ai-workbench";
import {aiScheduleInput,type AIScheduleInput,type AIScheduleQuote,type AIScheduledPlan,type AITaskSubject} from "@/lib/contracts/ai-workbench";
import type {ContentSelection} from "@/lib/contracts/content-selection";
import {contentSelectionLabel} from "@/lib/contracts/content-selection";
import {ChatTaskSelection} from "./chat-task-selection";
import {errorText} from "./task-presentation";
import {ConsoleState} from "../console/console-page";
import {DailyReportStoreSelect} from "./daily-report-store-select";
import styles from "./schedules.module.css";

export function schedulePoints(micros:string){const n=BigInt(micros),unit=BigInt(1000000);return `${n/unit}${n%unit?`.${String(n%unit).padStart(6,"0").replace(/0+$/,"")}`:""}`;}
export function scheduleTime(at:string,zone:string){return new Intl.DateTimeFormat("zh-CN",{timeZone:zone,dateStyle:"medium",timeStyle:"short"}).format(new Date(at));}

// Store the original instant until the input changes, including any sub-minute precision.
function scheduleField(utc:string,report:boolean){
 return utc?new Date(utc).toLocaleString("sv-SE",{timeZone:report?"Asia/Shanghai":undefined}).slice(0,16).replace(" ","T"):"";
}
function fieldInstant(value:string,report:boolean){
 if(!value)return "";
 // Daily reports use the same fixed UTC+8 business day for every browser.
 const date=new Date(report?`${value}+08:00`:value);
 return Number.isFinite(date.getTime())?date.toISOString():"";
}
function ReportTime({at}:{at:string}){
 const local=Intl.DateTimeFormat().resolvedOptions().timeZone;
 return <>
  <dd>北京时间 {scheduleTime(at,"Asia/Shanghai")}</dd>
  {local!=="Asia/Shanghai"?<dd className={styles.hint}>本机时间 {new Intl.DateTimeFormat("zh-CN",{year:"numeric",month:"numeric",day:"numeric",hour:"2-digit",minute:"2-digit",timeZoneName:"shortOffset"}).format(new Date(at))}</dd>:null}
 </>;
}

export function ScheduleForm({scope,authorizationKey,plan,copyFrom,disabled,onSave,onCancel,onStale,dailyReportEnabled=false}:{scope:AIScope;authorizationKey:string;dailyReportEnabled?:boolean;plan?:AIScheduledPlan;copyFrom?:AIScheduledPlan;disabled:boolean;onSave:(input:AIScheduleInput)=>Promise<void>;onCancel:()=>void;onStale?:()=>void}){
 const initial=plan??copyFrom;
 const kind=initial?.kind??(initial?"product.content.localize":"store.operating-daily-report");
 const report=kind==="store.operating-daily-report";
 const [storeId,setStoreId]=useState(initial?.report?.storeId??"");
 const [subject,setSubject]=useState<AITaskSubject|null>(initial?.selection?.subject??null),[parameters,setParameters]=useState<ContentSelection>(initial?.selection?.parameters??{targetLanguage:"en-US",description:true});
 const [goal,setGoal]=useState(initial?.goalSummary??""),[frequency,setFrequency]=useState<"once"|"daily"|"weekly">(initial?.rule.frequency??"once");
 const [zone,setZone]=useState(initial?.rule.timeZone??Intl.DateTimeFormat().resolvedOptions().timeZone);
 const [at,setAt]=useState(plan?.rule.atUtc??""),[time,setTime]=useState(initial?`${String(initial.rule.hour).padStart(2,"0")}:${String(initial.rule.minute).padStart(2,"0")}`:"09:00"),[weekday,setWeekday]=useState(initial?.rule.weekday??1);
 const [count,setCount]=useState(initial?.maxOccurrences??(report?"30":"1")),[until,setUntil]=useState(plan?.rule.untilUtc??"");
 const [quote,setQuote]=useState<{value:AIScheduleQuote;input:AIScheduleInput}>(),[quoting,setQuoting]=useState(false),[error,setError]=useState("");
 const abort=useRef<AbortController|null>(null);useEffect(()=>()=>abort.current?.abort(),[]);
 const revision=plan?.revision;useEffect(()=>{let active=true;queueMicrotask(()=>{if(active)setQuote(undefined)});return()=>{active=false}},[revision]);
 const locked=disabled||quoting;
 const onceDeadline=report&&frequency==="once"&&plan?.rule.frequency==="once"&&!!plan.rule.untilUtc;
 const cutoff=report&&frequency==="once"&&!onceDeadline?"":until;
 const deadline=<label className={`${styles.field} ${styles.dateField}`}>{report?"截止时间（可选，北京时间）":"截止时间（可选，本机时区）"}<Input type="datetime-local" value={scheduleField(until,report)} onChange={event=>change(()=>setUntil(fieldInstant(event.target.value,report)))}/></label>;
 function change(update:()=>void){setQuote(undefined);setError("");update();}
 async function preview(){
  setError("");setQuote(undefined);
  try{
   if(frequency==="once"&&!at){setError("请填写执行日期与时间。");return}
   const [hour,minute]=time.split(":").map(Number);
   const rule={frequency,timeZone:report?"Asia/Shanghai":zone,hour:frequency==="once"?0:hour,minute:frequency==="once"?0:minute,weekday:frequency==="weekly"?weekday:0,...(frequency==="once"?{atUtc:at}:{}),...(cutoff?{untilUtc:cutoff}: {})};
   const input=aiScheduleInput.parse({...(plan?{scheduleId:plan.id,expectedRevision:plan.revision}:copyFrom?{sourceScheduleId:copyFrom.id}:{}),...(report?{kind,report:{storeId,version:1,periodPolicy:"previous_natural_day",businessZone:"Asia/Shanghai"}}:{goalSummary:goal,selection:subject?{subject,capability:"product.content.localize",parameters}:undefined}),rule,maxOccurrences:frequency==="once"?"1":count});
   if(plan&&BigInt(input.maxOccurrences)<=BigInt(plan.consumedOccurrences)){setError(`次数上限需大于已执行的 ${plan.consumedOccurrences} 次，请调整后重新核对。`);return}
   const controller=new AbortController();abort.current=controller;setQuoting(true);
   const value=await requestAIWorkbench({route:"schedule-quote",method:"POST",path:"schedules/quote",scope,body:input,signal:controller.signal});
   if(!controller.signal.aborted)setQuote({value,input});
  }catch(err){if(err instanceof AIWorkbenchError&&["REVISION_MISMATCH","PROPOSAL_STALE"].includes(err.code))onStale?.();if(!abort.current?.signal.aborted)setError(err instanceof RangeError||err instanceof Error&&err.name==="ZodError"?"请完整填写任务、时间和次数，并选择有效的时区。":errorText(err));}
  finally{if(!abort.current?.signal.aborted)setQuoting(false);}
 }
 const frequencyLabel=frequency==="once"?"仅一次":frequency==="daily"?"每天":"每周";
 if(copyFrom&&kind!=="store.operating-daily-report")return <ConsoleState kind="unavailable" title="当前无法新建这类定时计划">商品内容不再提供新建定时计划，已有计划和执行记录仍可查看<Button variant="outline" onClick={onCancel}>返回定时任务</Button></ConsoleState>;
 if(!initial&&!dailyReportEnabled)return <ConsoleState kind="unavailable" title="店铺经营日报暂不可新建">请先确认店铺经营日报已开通，已有计划仍可查看和管理<Button variant="outline" onClick={onCancel}>返回定时任务</Button></ConsoleState>;
 return <div className={styles.form}>
  <div className={styles.formBody}>
   {report?<section className={styles.subjectGroup} aria-label="报告店铺"><h2>报告店铺</h2><DailyReportStoreSelect initialStore={initial?.report?{id:initial.report.storeId,name:initial.storeName||`店铺标识 ${initial.report.storeId}`}:undefined} scope={scope} authorizationKey={authorizationKey} value={storeId} disabled={locked} onChange={id=>change(()=>setStoreId(id))}/><p className={styles.hint}>整理所选店铺前一天的已保存资料，自动保存到我的报告</p></section>:<>
    <div className={styles.subjectGroup}><ChatTaskSelection compactSummary scope={scope} authorizationKey={authorizationKey} disabled={locked} subject={subject} parameters={parameters} onSubject={value=>change(()=>setSubject(value))} onParameters={value=>change(()=>setParameters(value))}/></div>
    <label className={styles.field}>任务目标<Textarea rows={4} maxLength={8192} value={goal} disabled={locked} placeholder="说明希望处理的内容与目标" onChange={event=>change(()=>setGoal(event.target.value))}/></label>
   </>}
   <fieldset className={styles.formSection} disabled={locked}><legend>执行时间</legend><div className={styles.fields}>
    <label className={styles.field}>频率<Select value={frequency} onChange={event=>change(()=>setFrequency(event.target.value as typeof frequency))}><option value="once" disabled={!!plan&&plan.consumedOccurrences!=="0"}>仅一次</option><option value="daily">每天</option>{!report?<option value="weekly">每周</option>:null}</Select></label>
    {report?<p className={styles.hint}>日报按北京时间（UTC+8）执行</p>:<label className={styles.field}>计划时区<Input value={zone} placeholder="Asia/Shanghai" onChange={event=>change(()=>setZone(event.target.value))}/></label>}
    {frequency==="once"?<>
     <label className={`${styles.field} ${styles.dateField}`}>{report?"执行日期与时间（北京时间）":"执行日期与时间（本机时区）"}<Input type="datetime-local" value={scheduleField(at,report)} onChange={event=>change(()=>setAt(fieldInstant(event.target.value,report)))}/></label>
     {onceDeadline?deadline:null}
    </>:<>
     <label className={styles.field}>{report?"执行时刻（北京时间）":"执行时刻（计划时区）"}<Input type="time" value={time} onChange={event=>change(()=>setTime(event.target.value))}/></label>
     {frequency==="weekly"?<label className={styles.field}>星期<Select value={weekday} onChange={event=>change(()=>setWeekday(Number(event.target.value)))}>{["日","一","二","三","四","五","六"].map((day,i)=><option value={i} key={i}>星期{day}</option>)}</Select></label>:null}
     {!report?<><label className={styles.field}>最多执行次数<Input inputMode="numeric" value={count} onChange={event=>change(()=>setCount(event.target.value))}/></label>
     {deadline}</>:null}
    </>}
   </div></fieldset>
   {report&&frequency==="daily"?<fieldset className={styles.formSection} disabled={locked}><legend>执行期限</legend>
    <div className={styles.termChoices} role="group" aria-label="快速选择执行次数">{["7","30"].map(value=><Button key={value} type="button" variant="outline" aria-label={`最多${value}次`} aria-pressed={count===value} onClick={()=>change(()=>setCount(value))}>最多 {value} 次</Button>)}</div>
    <div className={styles.fields}>
     <label className={styles.field}>最多执行次数<Input inputMode="numeric" value={count} onChange={event=>change(()=>setCount(event.target.value))}/></label>
     {deadline}
    </div><p className={styles.hint}>按实际启动次数计数，暂停和跳过不计次数。先达到次数上限或截止时间时结束</p>
   </fieldset>:null}
   {plan?<p className={styles.hint}>已执行 {plan.consumedOccurrences} 次，次数上限应大于已执行次数。{plan.state==="PAUSED"?"保存后仍保持暂停。":""}</p>:null}
  </div>
  <aside className={styles.summaryRail}>
   <section className={styles.confirm} aria-label={quote?"确认定时计划":"计划摘要"}>
    <header className={styles.sectionHeading}><h2>{quote?"确认执行范围":"计划摘要"}</h2><p>{quote?"核对以下内容，确认后保存计划":"随填写更新，核对后才能保存"}</p></header>
    {quote?<ScheduleQuoteSummary value={quote.value} report={report} editing={!!plan}/>:<>
     <dl className={styles.confirmFacts}>
      <div><dt>业务</dt><dd>{report?"店铺经营日报":"商品内容"}</dd></div>
      <div><dt>{report?"报告店铺":"任务对象"}</dt><dd>{report?storeId?(storeId===initial?.report?.storeId&&initial.storeName?initial.storeName:"已选择店铺"):"待选择":subject?"已选择商品":"待选择"}</dd></div>
      <div><dt>执行安排</dt><dd>{frequencyLabel}{frequency!=="once"&&time?` · ${time}`:""}</dd>{report&&frequency==="once"&&at?<ReportTime at={at}/>:<dd className={styles.hint}>{report?"北京时间":zone||"待填写时区"}</dd>}</div>
      {report?<div><dt>执行期限</dt><dd>{frequency==="once"?"仅执行 1 次":`${plan?"总计最多执行":"最多执行"} ${count||"待填写"} 次`}</dd></div>:null}
      {report&&cutoff?<div><dt>截止时间</dt><ReportTime at={cutoff}/></div>:null}
      <div className={styles.nextExecution}><dt>下一次执行</dt><dd>核对后显示</dd></div>
      <div><dt>{report?"计划状态":"执行预算"}</dt><dd>待核对</dd></div>
     </dl>
     <p className={styles.hint}>{report?"确认后按计划生成报告，保存到我的报告": "核对当前商品、执行时间和积分上限后，再确认保存"}</p>
    </>}
   </section>
  </aside>
  <div className={styles.formActions} role="group" aria-label="计划操作">
   <div className={styles.footerMessage}>{error?<p className={styles.error} role="alert">{error}</p>:<p className={styles.hint}>{quote?"已核对，确认后保存计划":quoting?"正在核对执行安排…":"填写完成后核对计划"}</p>}</div>
   <div className={styles.actions}>
    <Button variant="ghost" disabled={locked} onClick={onCancel}>取消</Button>
    {quote?<Button disabled={locked} onClick={()=>void onSave({...quote.input,confirmation:quote.value.confirmation})}>{plan?"确认修改计划":"确认并保存计划"}</Button>:<Button disabled={locked} onClick={()=>void preview()}>{quoting?"正在核对…":report?"核对计划":"核对时间与预算"}</Button>}
   </div>
  </div>
 </div>;
}

export function ScheduleQuoteSummary({value,report,editing}:{value:AIScheduleQuote;report:boolean;editing:boolean}){
 const {rule}=value;
 const schedule=rule.frequency==="once"?"仅一次":
  (rule.frequency==="daily"?"每天":"每周"+"日一二三四五六"[rule.weekday])+
  " "+String(rule.hour).padStart(2,"0")+":"+String(rule.minute).padStart(2,"0");
 const quotedConsumed=value.consumedOccurrences??"0";
 const remaining=BigInt(value.maxOccurrences)-BigInt(quotedConsumed);
 const futureUpperBound=(BigInt(value.perRunUpperBoundMicros)*remaining).toString();
 return <>
     <p className={styles.confirmTitle}>{value.storeName?`${value.storeName} · `:""}{value.goalSummary}</p>
     <details className={styles.request}><summary>查看完整计划内容</summary><p>{value.storeName?`${value.storeName} · `:""}{value.goalSummary}</p></details>
     {value.selection?<p className={styles.hint}>{contentSelectionLabel(value.selection.parameters)}</p>:<p className={styles.hint}>统计 UTC+8 前一天的已保存资料；缺少数据时会明确说明，不会显示成零。</p>}
     {value.selection?<details className={styles.request}><summary>查看所选商品资料</summary><p>商品标识 {value.selection.subject.id}</p><p>资料版本 {value.selection.subject.catalogVersion}</p></details>:null}
     {!report && value.modelId && value.billingMode && <ExecutionModelSummary model={{modelId:value.modelId,billingMode:value.billingMode}}/>}
     <dl className={styles.confirmFacts}>
      <div><dt>执行安排</dt><dd>{schedule}{report&&rule.frequency==="daily"?"（北京时间）":""}</dd></div>
      <div className={styles.nextExecution}><dt>下一次执行</dt>{report?<ReportTime at={value.nextAt}/>:<><dd>{scheduleTime(value.nextAt,rule.timeZone)}</dd><dd className={styles.hint}>{rule.timeZone}</dd></>}</div>
      <div><dt>最多执行</dt><dd>{value.maxOccurrences} 次</dd>{editing?<dd className={styles.hint}>已执行 {quotedConsumed} 次，后续可执行 {remaining.toString()} 次</dd>:null}</div>
      {report&&rule.untilUtc?<div><dt>截止时间</dt><ReportTime at={rule.untilUtc}/>{rule.frequency==="daily"?<dd className={styles.hint}>先达到次数上限或截止时间时结束</dd>:null}</div>:null}
      {report&&rule.frequency==="daily"&&!rule.untilUtc?<div><dt>结束条件</dt><dd>执行到次数上限后结束</dd></div>:null}
      {report?<div><dt>报告保存</dt><dd>每次执行自动保存一份个人报告</dd></div>:<>
       <div><dt>单次积分上限</dt><dd>{schedulePoints(value.perRunUpperBoundMicros)} AI 积分</dd></div>
       <div><dt>{editing?"后续执行积分上限":"整个计划积分上限"}</dt><dd>{schedulePoints(editing?futureUpperBound:value.totalUpperBoundMicros)} AI 积分</dd></div>
       <div><dt>执行方式</dt><dd>{value.executionMode==="read_only"?"只读建议":"生成建议 · 人工审核"}</dd></div>
      </>}
     </dl>
     {!report?<p className={styles.hint}>按已确认用量扣除积分。上次结果未确认时，后续执行会跳过，避免重复启动。</p>:null}
    </>;
}
