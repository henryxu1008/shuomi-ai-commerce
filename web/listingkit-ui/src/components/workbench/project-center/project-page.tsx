"use client";
import Link from "next/link";
import {ProjectFields} from "./project-fields";
import {ResearchPanel} from "./research-panel";
import {handoffMessage,HandoffChanged,stopHandoff} from "@/lib/api/research-handoff";
import {handoffToken} from "@/lib/workbench/research-handoff";
import {researchHandoffScope,useResearchHandoff} from "./research-handoff-provider";
import {ResearchSelectionGate} from "./research-selection-gate";
import { ProjectExecution } from "./project-execution";
import { ProjectRecovery, projectOperation } from "./project-recovery";
import { ProjectGuide } from "./project-guide";
import { taskState } from "../ai-workbench/task-presentation";
import {researchStep,researchWorkflow} from "@/lib/workbench/research-navigation";
import {findConsoleRoute} from "@/lib/workbench/console-navigation";
import {projectCenterPath,projectDetailHref,projectSearchMaxLength,type ProjectListFilters,type ProjectListView} from "@/lib/workbench/project-navigation";
import {ResearchWorkflowNav} from "./research-workflow-nav";
import {knowledgeRequest,sourcesSchema,type KnowledgeSource} from "@/lib/api/knowledge";
import { useEffect,useMemo,useRef,useState } from "react";
import { useRouter } from "next/navigation";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { ConsolePage,ConsoleState } from "../console/console-page";
import {WorkbenchViewNav,workbenchViewPage} from "../console/workbench-view-nav";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { executionReceipt,executionStatusLabel,kinds,page,project,templates,receipt,projectBody,projectEndpoint,referenceFromLink,type Project,type Template,type ProjectBody,type Reference,type Overview } from "@/lib/contracts/project-center";
import { CreationBlocked,withCreation,type CreationMarker } from "../resources/pending-creation";
import { projectRequest,projectOverviewRequest,ProjectError,type Intent,type ProjectScope } from "@/lib/api/project-center";
import styles from "./project-page.module.css";
import records from "../console/workbench-record-list.module.css";

type Mode=ProjectListView|"guide"|"templates";
const root=projectCenterPath;
const titles:Record<ProjectListView,string>={active:"我的项目",recent:"最近访问",archived:"已归档项目"};
const projectViews = [
  { mode: "guide", label: "项目指南", href: root },
  { mode: "templates", label: "项目模板", href: root + "/templates" },
  { mode: "active", label: "我的项目", href: root + "/active" },
  { mode: "archived", label: "已归档", href: root + "/archived" },
] as const;
const messages:Record<string,string>={OUTCOME_UNKNOWN:"操作结果暂无法确认，请重试原操作。",REVISION_MISMATCH:"项目已更新，请刷新后重新操作。",PROJECT_ARCHIVED:"项目已归档，请先恢复。",NOT_FOUND:"内容不存在或当前不可访问。",FORBIDDEN:"当前权限不可用，请重新确认企业。",IDENTITY_CONTEXT_CHANGED:"登录身份已变化，请刷新。",ORGANIZATION_CONTEXT_CHANGED:"企业已变化，请重新确认。",IDEMPOTENCY_CONFLICT:"操作内容与原请求不一致，请刷新。",INVALID_REQUEST:"请检查项目名称、目标、类型和截止日期。"};
function errorText(e:unknown){return e instanceof ProjectError?messages[e.code]??"服务暂不可用，请稍后重试。":"服务暂不可用，请稍后重试。";}
function isProjectCreation(intent:Intent){
 return intent.method==="POST" && (intent.path==="" || intent.path.endsWith("/copy") || intent.path==="/templates");
}
const terminalRejections=new Set(["REVISION_MISMATCH","PROJECT_ARCHIVED","NOT_FOUND","INVALID_REQUEST","IDEMPOTENCY_CONFLICT"]);
const accessRejections=new Set(["FORBIDDEN","PERMISSION_DENIED","AUTHENTICATION_REQUIRED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_DENIED","ORGANIZATION_ACCESS_REVOKED"]);
function mayReleaseRequest(error:unknown, recovering:boolean, execution:boolean, marker?:CreationMarker){
 if(!(error instanceof ProjectError) || error.code==="OUTCOME_UNKNOWN")return false;
 if(!marker)return (!execution && !recovering) || terminalRejections.has(error.code);
 // Loss of access or visibility cannot disprove a previous successful commit.
 if(accessRejections.has(error.code) || error.code==="NOT_FOUND")return !recovering && !marker.replay;
 return terminalRejections.has(error.code);
}
messages.PROJECT_EXECUTION_ORDER="项目步骤或状态已变化，请刷新项目后查看下一步。";
terminalRejections.add("PROJECT_EXECUTION_ORDER");
type Center="research"|"selection";
const centerRoot=(center:Center)=>researchWorkflow(center).root;
export function ProjectPage({mode="active",projectId,roundID,center,initialSearch="",initialFilters,returnListHref,sample="",candidateAfter="",workflowStep="",showSheinTrial=false,showResearchFixture=false,showResearchPaginationFixture=false,researchToken}:{researchToken?:string;initialFilters?:ProjectListFilters;returnListHref?:string;mode?:Mode;roundID?:string;showSheinTrial?:boolean;showResearchFixture?:boolean;showResearchPaginationFixture?:boolean;projectId?:string;center?:Center;initialSearch?:string;sample?:string;candidateAfter?:string;workflowStep?:string}){
 const startingSearch=initialFilters?.search??initialSearch;
 const c=useWorkbenchContext();const ready=c.user && c.effectiveOrganization && !c.isLoading && !c.isSwitching && !c.selectionRequired && !c.error && !c.blockingError;
 const userId=ready?c.user!.id:"",organizationId=ready?c.effectiveOrganization!.id:"";
 const scope=useMemo(()=>userId&&organizationId?{userId,organizationId}:null,[userId,organizationId]);
 const read=c.permissions.includes("workbench.project.read"),manage=c.permissions.includes("workbench.project.manage");
 const content=center&&!c.marketResearchAvailable?<ConsoleState kind="unavailable" title="当前应用尚未启用研究选品"/>:!scope?<ConsoleState kind={c.isLoading || c.isSwitching?"loading":"unavailable"} title="请先确认当前企业"/>:!c.projectCenterAvailable?<ConsoleState kind="unavailable" title="当前应用暂未启用项目中心"/>:!read?<ConsoleState kind="unavailable" title="当前身份没有项目查看权限"/>:null;
 return content?<ProjectFrame center={center} workflowStep={workflowStep} initialSearch={startingSearch} returnListHref={returnListHref} mode={mode} projectId={projectId} sample={sample} candidateAfter={candidateAfter} researchToken={researchToken}>{content}</ProjectFrame>:<ProjectContent key={JSON.stringify([scope,c.effectiveMemberId,c.permissions,mode,projectId,roundID,center,startingSearch,initialFilters])} scope={scope!} center={center} showSheinTrial={showSheinTrial} showResearchFixture={showResearchFixture} showResearchPaginationFixture={showResearchPaginationFixture} workflowStep={workflowStep} initialSearch={startingSearch} initialFilters={initialFilters} returnListHref={returnListHref} sample={sample} candidateAfter={candidateAfter} researchToken={researchToken} mode={mode} projectId={projectId} roundID={roundID} manage={manage}/>;
}
function ProjectFrame({mode,projectId,center,workflowStep="",initialSearch="",returnListHref=root,sample,candidateAfter,researchToken,actions,children}:{mode:Mode;returnListHref?:string;projectId?:string;center?:Center;workflowStep?:string;initialSearch?:string;sample?:string;candidateAfter?:string;researchToken?:string;actions?:React.ReactNode;children:React.ReactNode}){
 if(center){const title=researchWorkflow(center).label,root=centerRoot(center),step=researchStep(center,workflowStep),query=new URLSearchParams({mode,search:initialSearch});return <ConsolePage title={title} description={center==="research"?"明确想了解的问题，整理商品资料，比较价格和特点。":"比较同一调研项目的重点商品，参考建议并记录选择理由。"} actions={actions} breadcrumbs={[{label:"智能体市场",href:"/workbench/agents/market"},{label:title,href:root+"?"+query},...(step?[{label:step.label}]:projectId?[{label:center==="research"?"项目研究":"项目评审"}]:[])]} className={styles.page+" "+styles.center}>{researchToken===undefined?<ResearchWorkflowNav center={center} projectId={projectId} step={step?.id} mode={mode} search={initialSearch} sample={sample} candidateAfter={candidateAfter}/>:null}{children}</ConsolePage>;}
 const breadcrumbs=projectId
   ? [{label:"AI工作台",href:"/workbench/ai"},{label:"项目中心",href:returnListHref},{label:"项目详情"}]
   : findConsoleRoute(mode==="guide"?root:`${root}/${mode}`)?.trail;
 return <ConsolePage layout={projectId?undefined:"overview"} title={projectId?"项目详情":"项目中心"} description={projectId?"目标和关联内容仅由你在当前企业内查看。":"查看项目目标、当前进度、待处理事项和成果。"} actions={actions}
   breadcrumbs={breadcrumbs} className={projectId?`${styles.page} ${workbenchViewPage} ${records.page}`:styles.page}>
   {!projectId?<WorkbenchViewNav className={records.segments+" "+styles.projectViews} label="项目中心分类">
     {projectViews.map(view=><Link key={view.mode} href={view.href} prefetch={false} aria-current={(mode==="recent"?"active":mode)===view.mode?"page":undefined}>{view.label}</Link>)}
   </WorkbenchViewNav>:null}{children}
 </ConsolePage>;
}

function summary(p:Project){return !p.taskSummaryAvailable?"任务状态暂不可用":p.taskTotal===0?"尚未关联任务":`${p.taskCompleted} / ${p.taskTotal} 项关联任务已完成`;}
function projectStatus(p:Project){return p.archived?"已归档":p.execution?executionStatusLabel[p.execution.status]:p.taskSummaryAvailable && p.taskPending>0?"等待确认":p.planSaved && p.taskTotal===0?"计划已保存":"进行中";}
const dateAndTime = new Intl.DateTimeFormat("zh-CN", { dateStyle:"short", timeStyle:"short" });
const executionNextStep: Partial<Record<NonNullable<Project["execution"]>["status"],string>> = {
  READY:"等待确认项目方案",
  WAITING_CONFIRMATION:"等待确认后继续",
  PAUSED:"项目已暂停",
  STOPPING:"正在核对已提交的任务",
  STOPPED:"本轮已停止",
  COMPLETED:"全部步骤已完成",
  ARCHIVED:"项目已归档",
};

function ProjectRecords({items,mode,filters}:{items:Project[];mode:ProjectListView;filters:ProjectListFilters}) {
  return <div className={records.scroll} tabIndex={0} role="region" aria-label="项目列表">
    <table className={records.table} aria-label={titles[mode]}>
      <thead><tr>
        {["项目名称","关联范围","开始时间","当前任务","项目进展","操作"].map(label=><th scope="col" key={label}>{label}</th>)}
      </tr></thead>
      <tbody>{items.map(item=>{
        const execution=item.execution;
        const current=execution?.steps.find(step=>step.id===execution.currentStepId);
        const progress=execution?.roundId && execution.steps.length
          ? execution.completed+" / "+execution.steps.length
          : item.taskSummaryAvailable && item.taskTotal>0 ? item.taskCompleted+" / "+item.taskTotal : null;
        const caption=execution
          ? current?.title ?? executionNextStep[execution.status] ?? "暂无可进入的步骤"
          : summary(item);
        const action=mode==="recent"?"继续项目":mode==="archived"?"查看归档":"查看详情";
        return <tr key={item.id}>
          <td><strong>{item.title}</strong><small className={records.muted}>{item.goal}</small></td>
          <td>{item.storeScope ? item.store?.available ? item.store.title : "店铺当前不可访问" : "通用业务"}<small className={records.muted}>{kinds[item.kind]}</small></td>
          <td>{execution?.startedAt?<time dateTime={execution.startedAt}>{dateAndTime.format(new Date(execution.startedAt))}</time>:"—"}</td>
          <td>{caption}</td>
          <td>{progress && <small className={records.muted}>{progress}</small>}<span className={records.pill} data-state={item.archived?"ARCHIVED":execution?.status}>{projectStatus(item)}</span></td>
          <td><Button variant="outline" size="sm" asChild><Link href={projectDetailHref(item.id,mode,filters)} prefetch={false} aria-label={action+" "+item.title}>{action}</Link></Button></td>
        </tr>;
      })}</tbody>
    </table>
  </div>;
}

function referenceTitle(r:Reference){return r.available?r.title:"内容当前不可访问";}
function ProjectContent({scope,mode,projectId,roundID,manage:canManage,center,initialSearch="",initialFilters,returnListHref,sample="",candidateAfter="",workflowStep="",showSheinTrial=false,showResearchFixture=false,showResearchPaginationFixture=false,researchToken}:{researchToken?:string;initialFilters?:ProjectListFilters;returnListHref?:string;scope:ProjectScope;showSheinTrial?:boolean;showResearchFixture?:boolean;showResearchPaginationFixture?:boolean;mode:Mode;projectId?:string;roundID?:string;manage:boolean;center?:Center;initialSearch?:string;sample?:string;candidateAfter?:string;workflowStep?:string}){
 const root=center?centerRoot(center):projectCenterPath;
 const step=center?researchStep(center,workflowStep):undefined;
 const centerQuery=(queryMode=mode)=>new URLSearchParams({mode:queryMode,search,...(step?{step:step.id}:{})});
 const context=useWorkbenchContext();
 const {store:handoffStore}=useResearchHandoff();
 const selectionToken=center==="selection"?researchToken:undefined;
 const handoffScope=selectionToken!==undefined?researchHandoffScope(context):"";
 const router=useRouter();const [items,setItems]=useState<Project[]>([]),[saved,setSaved]=useState<Template[]>([]),[detail,setDetail]=useState<Project|null>(null),[next,setNext]=useState(""),[after,setAfter]=useState(""),[search,setSearch]=useState(initialSearch),[kind,setKind]=useState(initialFilters?.kind??""),[workScope,setWorkScope]=useState(initialFilters?.workScope??""),[storeId,setStoreId]=useState(initialFilters?.storeId??""),[loading,setLoading]=useState(true),[error,setError]=useState(""),[refresh,setRefresh]=useState(0),[busy,setBusy]=useState(false),[pending,setPending]=useState<Intent|null>(null),[hydrated,setHydrated]=useState(false),[storageError,setStorageError]=useState(""),[form,setForm]=useState<{body:ProjectBody;edit?:Project}|null>(null),[tab,setTab]=useState("项目概览"),[link,setLink]=useState(""),[templateName,setTemplateName]=useState(""),[sources,setSources]=useState<KnowledgeSource[]>([]);
 const manage=canManage && !detail?.execution?.historical;
 const [overviewData,setOverviewData]=useState<Overview|null>(null),[overviewError,setOverviewError]=useState(false),[overviewLoading,setOverviewLoading]=useState(true),[overviewRefresh,setOverviewRefresh]=useState(0);
 const [status,setStatus]=useState(initialFilters?.status??"");
 const [searchDraft,setSearchDraft]=useState(initialSearch);
 const searchInput=useRef<HTMLInputElement>(null);
 const showProjectList=!center && !projectId && mode!=="guide" && mode!=="templates";
 useEffect(()=>{if(!showProjectList)return;const controller=new AbortController();void Promise.resolve().then(async()=>{if(controller.signal.aborted)return;setOverviewData(null);setOverviewError(false);setOverviewLoading(true);try{const data=await projectOverviewRequest(scope,mode,controller.signal);if(!controller.signal.aborted)setOverviewData(data);}catch{if(!controller.signal.aborted)setOverviewError(true);}finally{if(!controller.signal.aborted)setOverviewLoading(false);}});return ()=>controller.abort();},[scope,mode,showProjectList,refresh,overviewRefresh]);
 const lifetime=useRef<AbortController|null>(null);
 const owner=JSON.stringify([scope.userId,scope.organizationId]);
 const storageKey="project-center:intent:"+owner,creationSlot="project-center:creation:"+owner;
 useEffect(()=>{const controller=new AbortController();lifetime.current=controller;
  void Promise.resolve().then(()=>{if(controller.signal.aborted)return;try{const raw=sessionStorage.getItem(storageKey);if(raw){const intent=JSON.parse(raw) as Intent;const endpoint=projectEndpoint(new URL("/api/workbench/projects"+intent.path,location.origin),intent.method);if(endpoint?.input && endpoint.path===intent.path && endpoint.input.safeParse(intent.body).success && /^[0-9a-f-]{36}$/.test(intent.key) && (!endpoint.expected || Number.isSafeInteger(intent.revision) && intent.revision!>0))setPending(intent);else setStorageError("原操作记录无法读取，请保留此页面并重新确认。");}}catch{setStorageError("无法读取原操作记录，请允许浏览器会话存储后刷新。");}setHydrated(true);});
  return ()=>controller.abort();
 },[storageKey]);
 useEffect(()=>{const controller=new AbortController();
  if(mode==="guide")return;
  // The project loads before the selection gate. Only expire the exact confirmation this read started with.
  const entry=selectionToken!==undefined?handoffStore?.getSnapshot():null;
  const expireEntry=(cause:unknown)=>{
   if(handoffStore && entry?.confirmed && entry.scope===handoffScope && entry.projectId===projectId && handoffToken(entry)===selectionToken)
    stopHandoff(handoffStore,entry,cause);
  };
  const load=async()=>{await Promise.resolve();if(controller.signal.aborted)return;setLoading(true);setError("");try{
   if(projectId){const p=await projectRequest(scope,"/"+projectId+(roundID?"?roundId="+roundID:""),project,controller.signal);if(controller.signal.aborted)return;if(p.id!==projectId)throw new ProjectError("NOT_FOUND");
    if(p.archived||p.kind!=="PRODUCT_RESEARCH")expireEntry(new HandoffChanged());
    if(center&&p.kind!=="PRODUCT_RESEARCH"){setError("该项目不是产品研究项目。");setDetail(null);setLoading(false);return;}setDetail(p);setLoading(false);}
   else if(mode==="templates"){const p=await projectRequest(scope,"/templates"+(after?"?after="+encodeURIComponent(after):""),templates,controller.signal);if(controller.signal.aborted)return;setSaved(old=>after?[...old,...p.templates]:p.templates);setNext(p.next);setLoading(false);}
   else{const query=new URLSearchParams({mode,search,kind:center?"PRODUCT_RESEARCH":kind,workScope,storeId,after});if(status)query.set("status",status);const p=await projectRequest(scope,"?"+query,page,controller.signal);if(controller.signal.aborted)return;setItems(old=>after?[...old,...p.projects]:p.projects);setNext(p.next);setLoading(false);}
  }catch(e){if(!controller.signal.aborted){expireEntry(e);setDetail(null);setError(selectionToken!==undefined?handoffMessage(e):errorText(e));setLoading(false);}}};void load();return ()=>controller.abort();
 },[scope,mode,projectId,roundID,center,after,search,kind,workScope,storeId,status,refresh,handoffStore,handoffScope,selectionToken]);
 const reload=()=>{setDetail(null);setAfter("");setRefresh(v=>v+1);};
 const mutate=async(intent:Intent)=>{
  const controller=lifetime.current;if(!controller || controller.signal.aborted || busy || !hydrated)return;
  const recovering=pending===intent;
  const operation=projectOperation(intent);
  const creation=isProjectCreation(intent);
  if((pending && !recovering) || storageError || !manage ||
    (operation && (loading || projectId!==operation.id || detail?.id!==operation.id)))return;
  setBusy(true);setError("");
  const projectExecution=intent.path.endsWith("/execution");
  const submit=async(marker?:CreationMarker)=>{
   // A saved tab owns the full original command. A different tab may have
   // finished it and opened a later, independent request for the same input.
   if(recovering && marker && marker.key!==intent.key){
    sessionStorage.removeItem(storageKey);setPending(null);
    throw new CreationBlocked("原创建记录已变化，尚未提交。请刷新页面，核对最新结果。");
   }
   const command=marker?{...intent,key:marker.key}:intent;
   try{sessionStorage.setItem(storageKey,JSON.stringify(command));setPending(command);}
   catch{
    if(!marker?.replay && !recovering)marker?.clear();
    throw new CreationBlocked("请允许浏览器会话存储，以保留操作结果未知时的重试记录。");
   }
   try{
    const r=await projectRequest(scope,command.path,projectExecution?executionReceipt:receipt,controller.signal,command);
    if(controller.signal.aborted)return;
    if(creation ? r.revision!==1 || r.id===operation?.id :
     operation && (r.id!==operation.id || (!projectExecution && r.revision!==intent.revision!+1)))throw new ProjectError("OUTCOME_UNKNOWN");
    marker?.clear();
    sessionStorage.removeItem(storageKey);setPending(null);setForm(null);setLink("");setTemplateName("");setSources([]);
    if("href" in r && typeof r.href==="string")router.push(r.href);
    else if(intent.method==="POST" && (intent.path==="" || intent.path.endsWith("/copy")))router.push(root+"/"+r.id+(center?"?"+centerQuery():""));
    else reload();
   }catch(e){
    if(controller.signal.aborted)return;
    const denied=e instanceof ProjectError && accessRejections.has(e.code);
    if(mayReleaseRequest(e,recovering,projectExecution,marker)){
     marker?.clear();
     sessionStorage.removeItem(storageKey);setPending(null);
    }else setForm(null);
    if(denied){
     setDetail(null);setForm(null);
     await context.retry();
     if(controller.signal.aborted)return;
    }
    if(!(e instanceof ProjectError && e.code==="OUTCOME_UNKNOWN"))setError(errorText(e));
   }
  };
  try{
   if(creation){
    // When a tab still has its full request, its original key is also safe
    // after the shared hint was cleared. Never substitute a newer request.
    const {method,path,revision,body}=intent;
    await withCreation(creationSlot,{method,path,revision,body},intent.key,false,submit,controller.signal);
   }else await submit();
  }catch(e){
   if(!controller.signal.aborted)setError(e instanceof CreationBlocked?e.message:errorText(e));
  }finally{if(!controller.signal.aborted)setBusy(false);}
 };
 // Visits are explicit commands and never modify the project's business revision.
 useEffect(()=>{if(!projectId || !hydrated)return;const controller=new AbortController();const intent:Intent={path:"/"+projectId+"/visit",method:"POST",body:{},key:crypto.randomUUID()};void projectRequest(scope,intent.path,receipt,controller.signal,intent).catch(()=>{});return ()=>controller.abort();},[scope,projectId,hydrated]);
 const readMaterials=async()=>{const r=referenceFromLink(link),controller=lifetime.current;if(!controller || r?.kind!=="KNOWLEDGE_BASE"){setError("先粘贴知识库详情链接，再选择其中的资料。");return;}try{const result=await knowledgeRequest(scope,"knowledge-bases/"+r.targetId+"/sources",sourcesSchema,{signal:controller.signal});if(controller.signal.aborted)return;setSources(result.items.filter(item=>item.state==="ACTIVE"));}catch(e){if(!controller.signal.aborted)setError(errorText(e));}};
 const command=(path:string,body:unknown={},revision?:number,method:"POST"|"PATCH"="POST")=>void mutate({path,body,revision,method,key:crypto.randomUUID()});
 const disabled=busy || !!pending || !hydrated || !!storageError;
 const newProject=(template?:Template)=>{setError("");setForm({body:{title:template?.title??"",goal:template?.goal??"",kind:template?.kind??(center?"PRODUCT_RESEARCH":"OTHER"),dueDate:""}});};

 const resetFilters=()=>{setAfter("");setSearchDraft("");setSearch("");setKind("");setWorkScope("");setStoreId("");setStatus("");};
 const hasFilters=Boolean(search || kind || workScope || status);
 const loadMore=next && <Button variant="outline" disabled={loading} onClick={()=>setAfter(next)}>加载更多</Button>;
 return <ProjectFrame center={center} workflowStep={workflowStep} initialSearch={search} returnListHref={returnListHref} mode={mode} projectId={projectId} sample={sample} candidateAfter={candidateAfter} researchToken={researchToken} actions={!projectId?<>{center&&mode!=="templates"?<Button variant="outline" className={styles.searchButton} onClick={()=>searchInput.current?.focus()}>搜索项目</Button>:null}{manage?<Button className={styles.newButton} disabled={disabled} onClick={()=>newProject()}>{center?"＋ 新建调研项目":"＋ 新建项目"}</Button>:null}</>:undefined}>
 {pending && <ProjectRecovery intent={pending} projectId={projectId} detail={loading?null:detail} manage={manage} busy={busy} reload={reload} retry={()=>void mutate(pending)}/>}
 {storageError?<ConsoleState kind="error" title={storageError}/>:null}
 {error&&!form?<ConsoleState kind="error" title={error}>{!detail&&projectId&&selectionToken!==undefined&&<Link href={"/workbench/data/research/"+projectId} prefetch={false}>回市场调研重新确认</Link>}<Button variant="outline" disabled={busy} onClick={reload}>刷新</Button></ConsoleState>:null}
 {mode==="guide" && <ProjectGuide executionAvailable={context.projectExecutionAvailable === true} />}
 {showProjectList && <Card className={records.panel+" "+styles.listPanel}>
 <header className={records.panelHeader}>
   <div><h2 className={styles.listTitle}>{titles[mode]}</h2><p className={records.muted}>{loading||error?"个人项目仅你可见":"已显示 "+items.length+" 个项目"}</p></div>
   {mode==="active" && <Button asChild variant="outline" size="sm"><Link href={root+"/recent"} prefetch={false}>最近访问</Link></Button>}
 </header>
 <div className={styles.projectSearch}>
 {context.projectExecutionAvailable && mode!=="archived" && <div className={styles.statusFilters} role="group" aria-label="执行状态">
   {[["","全部"],...Object.entries(executionStatusLabel).filter(([key])=>key!=="ARCHIVED")].map(([key,label])=>
     <Button key={key} size="sm" variant="outline" aria-pressed={status===key} onClick={()=>{setAfter("");setStatus(key);}}>{label}</Button>)}
 </div>}
 <div className={styles.searchTools}>
   <form className={styles.searchRow} role="search" aria-label="按项目名称查找" onSubmit={e=>{e.preventDefault();setAfter("");setSearch(searchDraft);}}>
     <Input aria-label="搜索项目" placeholder="搜索项目名称" maxLength={projectSearchMaxLength} value={searchDraft} onChange={e=>setSearchDraft(e.target.value)}/>
     <Button type="button" variant="outline" onClick={resetFilters}>重置</Button>
     <Button type="submit">确定</Button>
   </form>
   <details className={styles.extraFilters} open={Boolean(initialFilters?.kind || initialFilters?.workScope)}>
     <summary>更多筛选{(kind || workScope) && <span> · 已选</span>}</summary>
     <div className={styles.filters} role="group" aria-label="项目筛选">
       <label>关联店铺<select aria-label="关联店铺" value={storeId ? `store:${storeId}` : `scope:${workScope || "all"}`} onChange={e=>{const value=e.target.value;setAfter("");if(value.startsWith("store:")){setWorkScope("store");setStoreId(value.slice(6));}else{setWorkScope(value === "scope:all" ? "" : value.slice(6));setStoreId("");}}}><option value="scope:all">全部项目</option><option value="scope:store">已关联店铺</option><option value="scope:general">未关联店铺</option>{storeId && !overviewData?.stores.some(store=>store.id===storeId)?<option value={`store:${storeId}`} disabled>已选择的店铺暂不可用</option>:null}{overviewLoading?<option disabled>正在读取店铺</option>:overviewError?<option disabled>店铺列表暂不可用</option>:null}{overviewData?.stores.length?<optgroup label="按已授权店铺筛选">{overviewData.stores.map(store=><option key={store.id} value={`store:${store.id}`}>{store.name}</option>)}</optgroup>:null}</select></label>
       <label>项目类型<select aria-label="项目类型" value={kind} onChange={e=>{setAfter("");setKind(e.target.value);}}><option value="">全部类型</option>{Object.entries(kinds).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>
     </div>
     {overviewError && <div className={styles.filterNotice} role="status">店铺选项暂不可用。<Button variant="ghost" size="sm" onClick={()=>setOverviewRefresh(v=>v+1)}>重试店铺列表</Button></div>}
     {overviewData && !overviewData.storesAvailable?<p className={styles.filterNotice} role="status">部分关联店铺当前无法读取，仅列出已授权店铺。</p>:null}
   </details>
 </div>
 </div>
 {loading && <ConsoleState kind="loading" title="正在读取项目"/>}
 {!error && !loading && items.length>0 && <ProjectRecords items={items} mode={mode} filters={{search,kind,workScope,storeId,status}} />}
 {!loading && !error && items.length===0 && (
   next ? <ConsoleState kind="empty" title="当前页没有符合条件的项目">可以加载更多项目，继续查找。</ConsoleState>
     : hasFilters ? <ConsoleState kind="empty" title="没有找到符合条件的项目">调整筛选条件或重置后再试。</ConsoleState>
     : mode==="archived" ? <ConsoleState kind="empty" title="还没有归档项目">归档后的项目会显示在这里。</ConsoleState>
     : <ConsoleState kind="empty" title="还没有项目">保存一个长期目标，开始整理相关工作。</ConsoleState>
 )}
 {!error && loadMore}
 {mode==="archived" && <p className={records.muted}>归档保留项目目标、执行记录和关联资料。需要时可在项目详情中恢复。</p>}
 {mode==="active" && <details className={styles.projectOptions}><summary>查看项目概况</summary>
   <div className={styles.summaryHeader}><span>当前企业内你的项目概况</span><Button variant="ghost" size="sm" onClick={()=>setOverviewRefresh(v=>v+1)} aria-label="刷新统计">刷新统计</Button></div>
   {overviewError?<ConsoleState kind="error" title="项目统计暂不可用"><Button variant="outline" onClick={()=>setOverviewRefresh(v=>v+1)}>重试统计</Button></ConsoleState>:<div className={styles.summaryGrid} aria-busy={overviewLoading}>
     <Card className={styles.summaryCard}><h3>未归档项目</h3><strong>{overviewData?.activeProjects??"—"}</strong><small>持续推进</small></Card>
     <Card className={styles.summaryCard}><h3>等待确认</h3><strong>{overviewData?overviewData.waitingTasks??"暂不可用":"—"}</strong><small>{overviewData?.waitingTasks===null?"关联任务状态暂不可用":"需要你处理的关联任务"}</small></Card>
     <Card className={styles.summaryCard}><h3>今日有更新</h3><strong>{overviewData?.todayUpdatedProjects??"—"}</strong><small title={overviewData?`${overviewData.today} · ${overviewData.timeZone}`:undefined}>项目资料更新 · 本地今日</small></Card>
     <Card className={styles.summaryCard}><h3>业务分布</h3><strong>{overviewData?`店铺 ${overviewData.storeProjects} · 非店铺 ${overviewData.generalProjects}`:"—"}</strong><small>按项目当前业务归属统计</small></Card>
   </div>}
 </details>}
 </Card>}
 {center&&!projectId&&step?<p role="status">当前步骤：{step.label}。选择或新建调研项目后继续。</p>:null}
 {center&&!projectId?<Card className={styles.centerFilters}><label>查找调研项目<Input ref={searchInput} aria-label="查找调研项目" value={search} placeholder="搜索调研项目名称" onChange={e=>{setAfter("");setSearch(e.target.value);const url=new URL(location.href);url.searchParams.set("search",e.target.value);history.replaceState(null,"",url);}}/></label><div className={styles.actions}><Button variant={mode==="active"?"default":"outline"} asChild><Link prefetch={false} href={root+"?"+centerQuery("active")}>进行中</Link></Button><Button variant={mode==="archived"?"default":"outline"} asChild><Link prefetch={false} href={root+"?"+centerQuery("archived")}>已归档</Link></Button><Button variant="outline" disabled={busy||loading} onClick={reload}>刷新项目</Button></div></Card>:null}
 {loading && (center || projectId)?<ConsoleState kind="loading" title="正在读取项目"/>:null}
 {!loading && !error && center && !projectId && items.length===0?<ConsoleState kind="empty" title="还没有项目">保存一个长期目标，开始整理相关工作。</ConsoleState>:null}

 {center&&!projectId&&!error&&!loading?<div className={styles.centerList}>{items.map(p=><Card key={p.id} className={styles.centerProject}><div className={styles.cardHead}><h2>{p.title}</h2><span className={styles.badge}>{p.archived?"已归档":"进行中"}</span></div><p>{p.goal}</p><div className={styles.cardFoot}><span>{new Date(p.updatedAt).toLocaleDateString("zh-CN")} 更新 · 我的调研项目</span><div className={styles.actions}><Button asChild className={styles.centerPrimary}><Link href={root+"/"+p.id+"?"+centerQuery()} prefetch={false}>{center==="research"?"查看调研":"查看选品"}</Link></Button><Button asChild variant="outline"><Link href={centerRoot(center==="research"?"selection":"research")+"/"+p.id+"?"+new URLSearchParams({mode,search})} prefetch={false}>{center==="research"?"去智能选品":"回市场调研"}</Link></Button></div></div></Card>)}</div>:null}
 {center&&detail&&!loading&&!error?<><Card id="research-project" tabIndex={-1} className={styles.centerProject}><div className={styles.toolbar}><div><h2>{detail.title}</h2><p>同一调研项目 · {detail.archived?"已归档":"进行中"}</p></div>{manage?<div className={styles.actions}><Button disabled={disabled||detail.archived} variant="outline" onClick={()=>setForm({body:{title:detail.title,goal:detail.goal,kind:detail.kind,dueDate:detail.dueDate},edit:detail})}>编辑调研目标</Button><Button disabled={disabled} variant="outline" onClick={()=>command("/"+detail.id+(detail.archived?"/restore":"/archive"),{},detail.revision)}>{detail.archived?"恢复项目":"归档项目"}</Button></div>:null}</div><div className={styles.goalPanel}><small>研究目标</small><p>{detail.goal}</p>{detail.dueDate?<small>截止日期 {detail.dueDate}</small>:null}</div></Card>{researchToken!==undefined?<ResearchSelectionGate key={researchToken} scope={scope} projectId={detail.id} archived={detail.archived} token={researchToken}>{(inspection,after)=><><ResearchWorkflowNav center={center} projectId={detail.id} step={step?.id} mode={mode} search={search} researchToken={researchToken}/><ResearchPanel scope={scope} projectId={detail.id} archived={detail.archived} view={center} workflowStep={workflowStep} initialAfter={after} researchToken={researchToken} opportunityInspection={inspection}/></>}</ResearchSelectionGate>:<ResearchPanel key={JSON.stringify([detail.id,detail.archived,context.permissions,center,sample,candidateAfter])} scope={scope} projectId={detail.id} archived={detail.archived} view={center} showSheinTrial={showSheinTrial} showResearchFixture={showResearchFixture} showResearchPaginationFixture={showResearchPaginationFixture} workflowStep={workflowStep} sample={sample} initialAfter={candidateAfter} returnQuery={centerQuery().toString()}/>}</>:null}
 {mode==="archived" && center && !projectId?<Card className={styles.archiveNotice}>归档保留项目目标、执行记录和关联资料。需要时可在项目详情中恢复。</Card>:null}
 {!projectId && mode==="templates" && <Card className={records.panel+" "+styles.listPanel}>
   <header><h2 className={styles.listTitle}>个人模板</h2><p className={records.muted}>使用已保存的项目目标创建新项目。</p></header>
   {loading && <ConsoleState kind="loading" title="正在读取项目模板"/>}
   {!loading && !error && saved.length===0 && <ConsoleState kind="empty" title="还没有个人模板">打开已有项目，选择保存为模板。</ConsoleState>}
   {saved.length>0 && <div className={styles.templateGrid}>{saved.map(t=><Card key={t.id} className={styles.card}><h3>{t.name}</h3><p className={styles.goal}>{t.goal}</p><p className={styles.meta}>{kinds[t.kind]}</p>{manage?<div className={styles.cardFoot}><Button disabled={disabled} onClick={()=>newProject(t)}>使用模板</Button><Button variant="outline" disabled={disabled} onClick={()=>command("/templates/"+t.id+"/archive",{},t.revision)}>移除模板</Button></div>:null}</Card>)}</div>}
   {!error && loadMore}
 </Card>}
 {center && !projectId && loadMore}
 {!center && detail && !loading?<Card className={styles.detail}><div className={styles.toolbar}><div><h2>{detail.title}</h2><p>{kinds[detail.kind]} · {projectStatus(detail)}</p></div>{context.aiWorkbenchAvailable && context.aiWorkbenchExecutionKind === "product.content.localize" && context.effectiveOrganization?.capabilities?.["workbench.chat.use"] && !detail.archived ? <Button asChild variant="outline"><Link href={`/workbench/ai/chat/new?projectId=${encodeURIComponent(detail.id)}`} prefetch={false}>在硕米 Chat 中讨论</Link></Button> : null}{manage?<div className={styles.actions}><Button disabled={disabled || detail.archived} variant="outline" onClick={()=>setForm({body:{title:detail.title,goal:detail.goal,kind:detail.kind,dueDate:detail.dueDate},edit:detail})}>编辑项目</Button><Button disabled={disabled || !!detail.execution?.roundId && !detail.archived && !["STOPPED","COMPLETED"].includes(detail.execution.status)} variant="outline" onClick={()=>command("/"+detail.id+(detail.archived?"/restore":"/archive"),{},detail.revision)}>{detail.archived?"恢复项目":"归档项目"}</Button>{detail.execution && <Button disabled={disabled} variant="outline" onClick={()=>command("/"+detail.id+"/copy",{},detail.revision)}>复制项目</Button>}</div>:null}</div>
 <div className={styles.detailWorkspace} data-execution={!!detail.execution} data-conditions={!!detail.plan?.unverified?.length}>
   <section className={styles.goalPanel}><h3>项目目标</h3><p>{detail.goal}</p><small>{detail.storeScope ? detail.store?.available ? detail.store.title : "店铺当前不可访问" : "通用业务"}</small>{detail.dueDate?<small>截止日期 {detail.dueDate}</small>:null}</section>
   {detail.execution && <ProjectExecution key={detail.revision} project={detail} scope={scope} manage={manage && !detail.archived} disabled={disabled} onControl={body=>command("/"+detail.id+"/execution",body,detail.revision)}/>}
   {!!detail.plan?.unverified?.length && <section className={styles.goalPanel}>
     <h3>待核对的资料与条件</h3>
     <ul className={styles.conditions}>{detail.plan.unverified.map((item,index)=><li key={index}>{item}</li>)}</ul>
   </section>}
 </div>
 {detail && !loading && !error && detail.kind==="PRODUCT_RESEARCH" && context.marketResearchAvailable?<ResearchPanel key={JSON.stringify([detail.id,detail.archived,context.permissions])} scope={scope} projectId={detail.id} archived={detail.archived}/>:null}
 <WorkbenchViewNav className={styles.viewNavigation} label="项目内容" group>{["项目概览","任务","资料","项目知识","我的报告"].map(v=><Button key={v} variant="outline" aria-pressed={tab===v} onClick={()=>setTab(v)}>{v}</Button>)}</WorkbenchViewNav>
 {tab==="项目概览"?<div className={styles.overview}>{detail.plan && <section className="grid gap-3" aria-label="项目计划">
   <h3 className="font-semibold">项目计划</h3>
   <ol className="grid list-decimal gap-2 pl-5">
     {detail.plan.stages.map((stage, index)=><li key={index} className="pl-1"><strong>{stage.title}</strong><p>{stage.description}</p>
       {stage.outcome && <p className="text-sm text-muted-foreground">预期成果 · {stage.outcome}</p>}</li>)}
   </ol>
 </section>}<h3>关联任务进展</h3><p>{summary(detail)}</p>{detail.taskSummaryAvailable && detail.taskTotal>0?<progress value={detail.taskCompleted} max={detail.taskTotal} aria-label="关联任务完成情况"/>:null}<div className={styles.metrics}><Card><small>待确认任务</small><strong>{detail.taskSummaryAvailable?detail.taskPending:"暂不可用"}</strong></Card><Card><small>关联内容</small><strong>{detail.references.length}</strong></Card><Card><small>最近更新</small><strong>{new Date(detail.updatedAt).toLocaleDateString()}</strong></Card></div><h3>关联会话</h3>{<ReferenceList references={detail.references.filter(r=>r.kind==="CONVERSATION")} canRemove={manage && !detail.archived} disabled={disabled} remove={slot=>command(`/${detail.id}/references/${slot}/remove`,{},detail.revision)}/>}</div>:tab==="任务"?<>{!detail.taskSummaryAvailable && Boolean(detail.tasks?.length)?<p role="status">部分任务状态暂不可用。</p>:null}<ReferenceList references={detail.tasks??[]} empty={detail.taskSummaryAvailable?"尚未关联任务":"任务状态暂不可用"} canRemove={manage && !detail.archived} disabled={disabled} remove={slot=>command(`/${detail.id}/references/${slot}/remove`,{},detail.revision)}/></>:tab==="资料"?<ReferenceList references={detail.references.filter(r=>r.kind==="PRODUCT" || r.kind==="KNOWLEDGE_SOURCE")} canRemove={manage && !detail.archived} disabled={disabled} remove={slot=>command(`/${detail.id}/references/${slot}/remove`,{},detail.revision)}/>:tab==="项目知识"?<ReferenceList references={detail.references.filter(r=>r.kind==="KNOWLEDGE_BASE")} canRemove={manage && !detail.archived} disabled={disabled} remove={slot=>command(`/${detail.id}/references/${slot}/remove`,{},detail.revision)}/>:<div className={styles.refs}>{detail.references.filter(r=>r.resultHref).length?detail.references.filter(r=>r.resultHref).map(r=><Link key={r.slotId} href={r.resultHref!} prefetch={false}>{r.title} · 查看任务成果</Link>):<p>暂无可读取的关联任务成果。</p>}</div>}
 {!detail.archived && manage?<form className={styles.linkForm} onSubmit={e=>{e.preventDefault();const r=referenceFromLink(link);if(!r){setError("请粘贴当前应用的会话、任务、采集结果或知识库链接。");return;}command("/"+detail.id+"/references",r,detail.revision);}}><label>关联已有内容<Input value={link} onChange={e=>setLink(e.target.value)} placeholder="粘贴会话、任务、采集结果或知识库链接" required/></label><Button type="submit" disabled={disabled}>添加关联</Button><Button variant="outline" disabled={disabled} onClick={()=>void readMaterials()}>选择知识资料</Button></form>:null}
 {sources.length>0 && detail && !detail.archived?<div className={styles.refs}>{sources.map(item=><div className={styles.row} key={item.id}><span>{item.name}</span><Button size="sm" disabled={disabled} onClick={()=>command("/"+detail.id+"/references",{kind:"KNOWLEDGE_SOURCE",targetId:item.id},detail.revision)}>关联资料</Button></div>)}</div>:null}
 {manage && !detail.archived?<form className={styles.linkForm} onSubmit={e=>{e.preventDefault();command("/templates",{projectId:detail.id,name:templateName},detail.revision);}}><label>保存为个人模板<Input aria-label="模板名称" disabled={disabled} value={pending?.path==="/templates" && projectOperation(pending)?.id===detail.id?(pending.body as {name:string}).name:templateName} onChange={e=>setTemplateName(e.target.value)} placeholder="模板名称" required/></label><Button type="submit" disabled={disabled}>保存为模板</Button></form>:null}
 </Card>:null}
 {form?<ProjectForm submissionError={error} researchOnly={!!center} initial={form.body} edit={form.edit} disabled={disabled} close={()=>setForm(null)} save={body=>command(form.edit?"/"+form.edit.id:"",body,form.edit?.revision,form.edit?"PATCH":"POST")}/>:null}
 </ProjectFrame>;
}
function ProjectForm({initial,edit,disabled,close,save,researchOnly=false,submissionError}:{submissionError:string;researchOnly?:boolean;initial:ProjectBody;edit?:Project;disabled:boolean;close:()=>void;save:(body:ProjectBody)=>void}){
 const [body,setBody]=useState(initial),[store,setStore]=useState(""),[changeStore,setChangeStore]=useState(false),[error,setError]=useState("");const dialog=useRef<HTMLDialogElement>(null);
 useEffect(()=>{const d=dialog.current;d?.showModal();return ()=>{d?.close();};},[]);
 const field=(key:keyof ProjectBody,value:string)=>setBody(old=>({...old,[key]:value}));
 return <dialog ref={dialog} className={styles.modal} onCancel={e=>{if(disabled)e.preventDefault();else close();}} aria-labelledby="project-form-title"><form onSubmit={e=>{e.preventDefault();const value={...body};if(changeStore || !edit){if(store.trim()){try{const u=new URL(store,location.origin),m=u.pathname.match(/^\/workbench\/stores\/([A-Za-z0-9._:-]+)$/);if(u.origin!==location.origin || !m || u.search || u.hash)throw new Error();value.storeId=m[1];}catch{setError("请粘贴当前应用的店铺详情链接。");return;}}else value.storeId="";}const parsed=projectBody.safeParse(value);if(!parsed.success){setError("请填写项目名称、长期目标，并检查日期和内容长度。");return;}setError("");save(parsed.data);}}>
 <header><h2 id="project-form-title">{edit?"编辑项目":"新建项目"}</h2><Button variant="ghost" aria-label="关闭" disabled={disabled} onClick={close}>×</Button></header><p>保存长期目标，再关联已有会话、任务与资料。</p>
 <ProjectFields body={body} onChange={field} researchOnly={researchOnly} disabled={disabled} autoFocus/>
 {edit?<label><input type="checkbox" disabled={disabled} checked={changeStore} onChange={e=>setChangeStore(e.target.checked)}/> 更改关联店铺（留空改为非店铺项目）</label>:null}
 {!edit || changeStore?<label>关联店铺（可选）<Input disabled={disabled} value={store} onChange={e=>setStore(e.target.value)} placeholder="粘贴店铺详情链接；留空为非店铺项目"/></label>:null}
 {error||submissionError?<p role="alert">{error||submissionError}</p>:null}<footer><Button disabled={disabled} variant="outline" onClick={close}>取消</Button><Button disabled={disabled} type="submit">{edit?"保存修改":"创建项目"}</Button></footer>
 </form></dialog>;
}

function ReferenceList({references,canRemove,disabled,remove,empty="尚未关联内容。"}:{references:Reference[];canRemove:boolean;disabled:boolean;remove:(slot:string)=>void;empty?:string}){return <div className={styles.refs}>{references.length===0?<p>{empty}</p>:references.map(r=><div className={styles.row} key={r.slotId || r.targetId}><div>{r.available?<Link prefetch={false} href={r.href!}>{referenceTitle(r)}</Link>:<span>{referenceTitle(r)}</span>}{r.taskState?<small>{taskState[r.taskState] ?? "状态暂不可用"}</small>:null}</div>{canRemove&&r.slotId?<Button size="sm" variant="outline" disabled={disabled} onClick={()=>remove(r.slotId)}>移除关联</Button>:null}</div>)}</div>;}
