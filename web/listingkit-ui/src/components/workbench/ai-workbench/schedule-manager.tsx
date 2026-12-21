"use client";
import Link from "next/link";
import {useSearchParams} from "next/navigation";
import {useEffect,useRef,useState} from "react";
import {useInfiniteQuery,useQuery,useQueryClient} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {Select} from "@/components/ui/select";
import {ResourceDialog} from "../resources/resource-dialog";
import {ConsolePage,ConsoleState} from "../console/console-page";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {useScheduleCommand} from "./schedule-recovery";
import {type AIScheduleInput,type AIScheduledPlan} from "@/lib/contracts/ai-workbench";
import {ScheduleForm,schedulePoints,scheduleTime} from "./schedule-form";
import {errorText} from "./task-presentation";
import {occurrenceLabel,reasons} from "./schedule-presentation";
import {ScheduleRecentResult} from "./schedule-recent-result";
import styles from "./schedules.module.css";

const states:Record<string,string>={ACTIVE:"已启用",PAUSED:"已暂停",CLOSED:"已结束",PENDING_REGISTRATION:"正在准备",REGISTRATION_UNKNOWN:"启用状态待确认"};
type ScheduleProps={scope:AIScope;authorizationKey:string;canUse:boolean;onBack:()=>void};
export function ScheduleManager(props:ScheduleProps){
 const {scope,authorizationKey,canUse}=props;
 return <ScheduleView key={JSON.stringify([scope.userId,scope.organizationId,authorizationKey,canUse])} {...props}/>;
}
function ScheduleView({scope,authorizationKey,canUse,onBack}:ScheduleProps){
 const [kindFilter,setKindFilter]=useState("");
 const client=useQueryClient(),[selected,setSelected]=useState<string>(),[form,setForm]=useState<"create"|"edit"|"copy">();
 const [error,setError]=useState(""),[notice,setNotice]=useState("");
 const [confirmation,setConfirmation]=useState<{action:"close"|"delete";plan:AIScheduledPlan}>();
 const cancelRef=useRef<HTMLButtonElement>(null);
 const scheduleSearch=useSearchParams()?.toString()??(typeof window==="undefined"?"":window.location.search);
 const retiredProposal=new URLSearchParams(scheduleSearch).has("schedule_proposal");
 useEffect(()=>{let active=true;queueMicrotask(()=>{if(!active)return;const params=new URLSearchParams(scheduleSearch);setSelected(params.get("schedule_id")??undefined);setForm(undefined);setConfirmation(undefined);});return()=>{active=false};},[scheduleSearch]);
 const prefix=["ai-schedules",scope.userId,scope.organizationId,authorizationKey];
 const availability=useQuery({queryKey:[...prefix,"availability"],queryFn:({signal})=>requestAIWorkbench({route:"schedule-availability",method:"GET",path:"schedules/availability",scope,signal}),retry:false});
 const plans=useInfiniteQuery({queryKey:[...prefix,"list",kindFilter],initialPageParam:"",queryFn:({signal,pageParam})=>requestAIWorkbench({route:"schedule-list",method:"GET",path:`schedules?limit=20${kindFilter?`&kind=${kindFilter}`:""}${pageParam?`&after=${pageParam}`:""}`,scope,signal}),getNextPageParam:(last,_pages,lastParam)=>last.next&&last.next!==lastParam?last.next:undefined,retry:false,refetchOnWindowFocus:false});
 const detail=useQuery({queryKey:[...prefix,selected],enabled:!!selected,queryFn:({signal})=>requestAIWorkbench({route:"schedule-read",method:"GET",path:`schedules/${selected}`,scope,signal}),retry:false,refetchOnWindowFocus:false});
 const history=useInfiniteQuery({queryKey:[...prefix,selected,"history"],enabled:!!selected,initialPageParam:"",queryFn:({signal,pageParam})=>requestAIWorkbench({route:"schedule-history",method:"GET",path:`schedules/${selected}/occurrences?limit=20${pageParam?`&after=${pageParam}`:""}`,scope,signal}),getNextPageParam:(last,_pages,lastParam)=>last.next&&last.next!==lastParam?last.next:undefined,retry:false,refetchOnWindowFocus:false});
 const creationReady=availability.data?.storeDailyReportEnabled===true&&availability.data.ready;
 const readingPlan=detail.isPending||detail.isFetching;
 const plan=detail.isSuccess&&detail.data.plan.id===selected&&(!detail.isFetching||form==="edit"||form==="copy")?detail.data.plan:undefined;
 const historyTimeZone=plan?.rule.timeZone;
 const planTitle=plan?`${plan.storeName?`${plan.storeName} · `:""}${plan.goalSummary??"当前无权查看任务内容"}`:"";
 function open(id?:string){setForm(undefined);setSelected(id);setError("");const url=new URL(window.location.href);url.searchParams.delete("schedule_proposal");if(id)url.searchParams.set("schedule_id",id);else url.searchParams.delete("schedule_id");window.history.replaceState(null,"",url);}
 const {locked,execute,recovery}=useScheduleCommand({scope,canUse,ready:!!availability.data?.ready,creationReady,plan,selected,open,setNotice,setError,refresh:()=>void client.invalidateQueries({queryKey:prefix})});
 async function save(input:AIScheduleInput){if(locked||!canUse)return;if(form==="edit"&&plan)await execute({action:"edit",path:`schedules/${plan.id}`,key:crypto.randomUUID(),body:{expectedRevision:input.expectedRevision,rule:input.rule,confirmation:input.confirmation,changes:{selection:input.selection,report:input.report,goalSummary:input.goalSummary,maxOccurrences:input.maxOccurrences}}});else await execute({action:"create",path:"schedules",key:crypto.randomUUID(),body:input});}
 function control(action:"pause"|"resume"|"close"|"delete",current:AIScheduledPlan){if(locked||!plan||plan.id!==current.id||plan.revision!==current.revision||plan.deleted||!canUse)return;void execute({action,path:`schedules/${current.id}/${action}`,key:crypto.randomUUID(),body:{expectedRevision:current.revision}});}
 const items=Array.from(new Map(plans.data?.pages.flatMap(p=>p.plans).map(p=>[p.id,p])??[]).values());
 const formTitle=form==="edit"?"编辑计划":form==="copy"?"复制新建定时任务":"创建定时任务";
 return <ConsolePage className={`${styles.page} ${form?styles.editorPage:""}`} title={form?formTitle:"定时任务"} description={form?form==="edit"?"调整后续安排，已经开始的任务和历史记录保持不变":form==="copy"?"带入原计划设置，核对新的执行时间后保存":"选择店铺，安排日报生成时间":"安排业务执行时间，查看每次处理结果"} actions={<Button variant="ghost" disabled={locked} onClick={form?()=>open(selected):onBack}>{form?"返回定时任务":"返回任务中心"}</Button>}>
  {confirmation?<ResourceDialog className={styles.dialog} title={confirmation.action==="delete"?"删除计划":"结束计划"} onClose={()=>setConfirmation(undefined)} initialFocusRef={cancelRef}>
   <p className={styles.dialogDescription}>{confirmation.action==="delete"?"删除后，此计划不再执行，也不再显示在定时列表中。":"结束后，此计划不再执行，且不能恢复。"}</p>
   <p className={styles.hint}>已经开始的任务会继续执行，已有报告和执行记录会保留。</p>
   <div className={styles.dialogActions}><Button ref={cancelRef} variant="outline" onClick={()=>setConfirmation(undefined)}>取消</Button><Button variant="destructive" disabled={locked||!plan||confirmation.plan.id!==plan.id||confirmation.plan.revision!==plan.revision} onClick={()=>{const current=confirmation;setConfirmation(undefined);control(current.action,current.plan);}}>{confirmation.action==="delete"?"删除计划":"结束计划"}</Button></div>
  </ResourceDialog>:null}
  <div className={styles.content}>
   {error?<p className={styles.error} role="alert">{error}</p>:null}{notice?<p className={styles.notice} role="status">{notice}</p>:null}
   {recovery}
   {availability.data&&!creationReady?<p className={styles.warning}>店铺经营日报暂不可新建，已有计划仍可查看和管理</p>:null}
   {retiredProposal?<ConsoleState kind="unavailable" title="该定时入口已停止新建"><p>商品内容不再提供新建定时计划，已有计划和执行记录仍可查看</p><Button variant="outline" disabled={locked} onClick={()=>open()}>返回定时任务</Button></ConsoleState>:form?(form!=="create"&&!plan?<ConsoleState kind={detail.isError?"error":"loading"} title="当前计划暂不可编辑"><Button variant="outline" onClick={()=>open(selected)}>返回计划</Button></ConsoleState>:<ScheduleForm key={`${form}:${selected??"new"}`} scope={scope} authorizationKey={authorizationKey} plan={form==="edit"?plan:undefined} copyFrom={form==="copy"?plan:undefined} dailyReportEnabled={availability.data?.storeDailyReportEnabled} disabled={locked||detail.isFetching||!canUse||!availability.data?.ready||(form!=="edit"&&!creationReady)} onSave={save} onStale={()=>void client.invalidateQueries({queryKey:[...prefix,selected],exact:true})} onCancel={()=>open(selected)}/>):selected?<>
    <div className={styles.backRow}><Button variant="ghost" disabled={locked} onClick={()=>open()}>返回定时列表</Button></div>
    {readingPlan?<ConsoleState kind="loading" title="正在读取计划"/>:detail.isError?<ConsoleState kind="error" title="计划读取失败">{errorText(detail.error)}<Button variant="outline" onClick={()=>void detail.refetch()}>重试</Button></ConsoleState>:plan?<section className={styles.detail} aria-label="计划信息">
     <header className={styles.detailHeading}><div className={styles.planIdentity}><p className={styles.eyebrow}>{plan.kind==="store.operating-daily-report"?"店铺经营日报":"商品内容计划"}</p><h2 className={planTitle.length>100?styles.longTitle:undefined}>{planTitle}</h2></div><span className={styles.state} data-state={plan.deleted?"CLOSED":plan.state}><span aria-hidden="true"/>{plan.deleted?"已删除":states[plan.state]}</span></header>
     {planTitle.length>100?<details className={styles.request}><summary>查看完整计划内容</summary><p>{planTitle}</p></details>:null}
     <dl className={styles.facts}>
      <div><dt>时间规则</dt><dd>{plan.rule.frequency==="once"?"仅一次":plan.rule.frequency==="daily"?"每天":"每周"}{plan.rule.frequency!=="once"?` ${String(plan.rule.hour).padStart(2,"0")}:${String(plan.rule.minute).padStart(2,"0")}`:""}</dd><dd className={styles.hint}>{plan.rule.timeZone}</dd></div>
      <div><dt>下一次执行</dt><dd>{plan.nextAt?scheduleTime(plan.nextAt,plan.rule.timeZone):plan.state==="CLOSED"?"不再安排执行":plan.state==="PAUSED"?"已暂停":"执行时间待确认"}</dd></div>
      <div><dt>执行次数</dt><dd><span className={styles.figure}>{plan.consumedOccurrences}</span><span className={styles.hint}> / {plan.maxOccurrences} 次</span></dd></div>
      {plan.kind!=="store.operating-daily-report"?<div><dt>单次 / 计划积分上限</dt><dd>{schedulePoints(plan.perRunUpperBoundMicros)} / {schedulePoints(plan.totalUpperBoundMicros)}</dd><dd className={styles.hint}>AI 积分</dd></div>:<div><dt>报告保存</dt><dd>每次自动保存一份</dd></div>}
     </dl>
     {plan.activeOccurrenceId?<p className={styles.warning}>上一次任务仍在处理中，结果确认前会跳过后续执行。暂停、结束或删除计划不会取消已开始的任务。</p>:null}
     {plan.registrationState!=="MATCHED"?<p className={styles.warning}>计划已保存，启用状态仍在确认，请勿重复创建</p>:null}
     {canUse&&!plan.deleted?<div className={styles.detailActions}>
      <div className={styles.actions}>{plan.state!=="CLOSED"?<><Button variant="outline" disabled={locked||!plan.detailsAvailable||!availability.data?.ready} onClick={()=>setForm("edit")}>编辑计划</Button>{plan.state==="PAUSED"?<Button variant="outline" disabled={locked||!availability.data?.ready} onClick={()=>control("resume",plan)}>恢复未来执行</Button>:<Button variant="outline" disabled={locked} onClick={()=>control("pause",plan)}>暂停未来执行</Button>}</>:null}{plan.kind==="store.operating-daily-report"?<Button variant="outline" disabled={locked||!plan.detailsAvailable||!creationReady} onClick={()=>setForm("copy")}>复制新建</Button>:null}</div>
      <div className={styles.secondaryActions}>{plan.state!=="CLOSED"?<Button variant="ghost" disabled={locked} onClick={()=>setConfirmation({action:"close",plan})}>结束计划</Button>:null}<Button variant="ghost" className={styles.deleteAction} disabled={locked} onClick={()=>setConfirmation({action:"delete",plan})}>删除计划</Button></div>
     </div>:null}
    </section>:null}
    <section className={styles.history} aria-label="执行历史"><div className={styles.sectionHeading}><h2>执行历史</h2><p>查看每次计划的处理状态与结果</p></div>
     {history.isPending?<p className={styles.hint} role="status">正在读取执行历史…</p>:null}
     {history.isError?<ConsoleState kind="error" title={history.data?"暂时无法刷新执行历史":"历史读取失败"}>{history.data?<p>以下为上次读取的记录</p>:null}<Button variant="outline" onClick={()=>void history.refetch()}>重试</Button></ConsoleState>:null}
     <ol className={styles.timeline}>
      {history.data?.pages.flatMap(p=>p.occurrences).map(item=><li key={item.id}>
       {historyTimeZone
        ?<time className={styles.historyTime} dateTime={item.scheduledAt}>{scheduleTime(item.scheduledAt,historyTimeZone)}</time>
        :<span className={styles.historyTime}>{readingPlan?"正在读取执行时间…":"执行时间暂不可用"}</span>}
       <div className={styles.historyResult}><strong className={styles.state} data-state={item.state}><span aria-hidden="true"/>{occurrenceLabel(item)}</strong>{item.reason?<p>{reasons[item.reason]??"执行结果仍在确认"}</p>:null}<div className={styles.resultLinks}>{item.reportId?<Link href={`/workbench/ai/reports?reportId=${item.reportId}`} prefetch={false}>查看经营日报</Link>:null}{item.businessTaskId?<Link href={`/workbench/ai/tasks/${item.businessTaskId}`} prefetch={false}>{item.reason==="RUN_QUIESCENT"?"查看原任务":"查看原任务与人工审核"}</Link>:null}</div></div>
      </li>)}
     </ol>
     {history.isSuccess&&!history.data.pages[0].occurrences.length?<div className={styles.emptyHistory}><p>尚无触发记录</p><p className={styles.hint}>计划开始处理后，记录会显示在这里</p></div>:null}
     {history.hasNextPage?<Button className={styles.loadMore} variant="outline" disabled={history.isFetching} onClick={()=>void history.fetchNextPage()}>加载更早记录</Button>:null}
    </section>
   </>:<>
    <div className={styles.toolbar}><label className={styles.filter}>任务类型<Select value={kindFilter} disabled={locked} onChange={e=>setKindFilter(e.target.value)}><option value="">全部</option><option value="product.content.localize">商品内容</option><option value="store.operating-daily-report">店铺经营日报</option></Select></label><div className={styles.actions}>{canUse?<Button disabled={locked||!creationReady} onClick={()=>{setForm("create");setNotice("");}}>创建定时任务</Button>:null}<Button variant="outline" disabled={locked||plans.isFetching} onClick={()=>void client.invalidateQueries({queryKey:prefix})}>刷新状态</Button></div></div>
    {plans.isPending?<ConsoleState kind="loading" title="正在读取定时任务"/>:plans.isError?<ConsoleState kind="error" title="定时任务读取失败">{errorText(plans.error)}</ConsoleState>:!items.length?<ConsoleState kind="empty" title="还没有定时任务">选择要安排的业务和执行时间，创建计划</ConsoleState>:null}
    {items.length?<div className={styles.planList}><div className={styles.listHeader} aria-hidden="true"><div className={styles.listHeading}><span>计划</span><span>执行时间</span><span>状态</span><span>执行次数</span></div><span className={styles.recentHeading}>最近执行结果</span></div><ul className={styles.rows}>{items.map(item=><li key={item.id} className={styles.planEntry}><button disabled={locked} className={styles.row} onClick={()=>open(item.id)}>
     <span className={styles.rowIdentity}><strong>{item.storeName?`${item.storeName} · `:""}{item.goalSummary??"当前无权查看任务内容"}</strong><small>{item.kind==="store.operating-daily-report"?"店铺经营日报":"商品内容"} · {item.rule.frequency==="once"?"仅一次":item.rule.frequency==="daily"?"每天":"每周"}</small></span>
     <span className={styles.rowTime}>{item.nextAt?scheduleTime(item.nextAt,item.rule.timeZone):item.state==="CLOSED"?"不再安排执行":item.state==="PAUSED"?"已暂停":"执行时间待确认"}<small>{item.rule.timeZone}</small></span>
     <span className={styles.state} data-state={item.state}><span aria-hidden="true"/>{states[item.state]}</span><span className={styles.rowCount}>{item.consumedOccurrences} <small>/ {item.maxOccurrences} 次</small></span>
    </button><ScheduleRecentResult plan={item} scope={scope} authorizationKey={authorizationKey} refreshing={plans.isFetching}/></li>)}</ul></div>:null}
    {plans.hasNextPage?<Button className={styles.loadMore} variant="outline" disabled={locked||plans.isFetching} onClick={()=>void plans.fetchNextPage()}>加载更多计划</Button>:null}
   </>}
  </div>
 </ConsolePage>;
}
