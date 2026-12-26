"use client";
import {formatMicropoints} from "@/lib/contracts/ai-points";
import Link from "next/link";
import {useEffect,useLayoutEffect,useRef,useState,useSyncExternalStore} from "react";
import {useQuery} from "@tanstack/react-query";
import {Card} from "@/components/ui/card";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {configurationRequest,ConfigurationError,type ConfigurationScope} from "@/lib/api/agent-configuration";
import {imageProviderName,providerImageUsageUnit} from "@/lib/contracts/product-image-set";
import {readArtworkModels,readArtworkRun,readArtworkByKey,writeArtwork} from "@/lib/api/pod-artwork";
import {MarketAPIError} from "@/lib/api/supply-market";
import {knowledgeId} from "@/lib/api/knowledge";
import {artworkIntentSchema,artworkStartSchema,artworkRecentSchema,type ArtworkRun,type ArtworkIntent} from "@/lib/contracts/pod-artwork";
import {executionModeViewSchema} from "@/lib/contracts/execution-mode";
import type {CatalogEntry,AgentTemplate} from "@/lib/contracts/agent-configuration";
import {useResourcePending} from "../resources/resource-pending";
import {ResourceDialog} from "../resources/resource-dialog";
import {configurationError} from "./agent-configuration-hooks";
import {executionModeLabels} from "./execution-mode-settings";
import {templateAuthority} from "./template-receipt-scope";
import styles from "./pod-artwork-flow.module.css";
const statusNames:Record<ArtworkRun["status"],string>={planning:"准备中",awaiting_plan_approval:"尚未开始生成",executing:"正在生成",evaluating:"正在核对图案",repairing:"正在恢复原结果",awaiting_final_approval:"待确认保存作品",blocked:"原操作待处理",completed:"作品已保存",failed:"生成未完成",cancelled:"已取消"};
type TemplateChoice = Pick<AgentTemplate, "templateId" | "version" | "name">;
const templateKey = (choice: TemplateChoice) => choice.templateId + "/" + choice.version;
type ModelOption = Awaited<ReturnType<typeof readArtworkModels>>["options"][number];

function modelInputSummary(model:ModelOption) {
 return `向 ${model.provider?imageProviderName(model.provider):"本次所选生图模型"} 发送主题和设计要求，使用 ${model.quality} 画质。`;
}

function sameSave(run:ArtworkRun,key:string){
 const command=run.pendingCommand;
 return command?.Kind==="approve_results"&&command.ActionID===key&&command.PlanRevision===run.planRevision;
}

function matchesIntent(intent:ArtworkIntent,run:ArtworkRun) {
 if(intent.kind!=="start")return run.runId===intent.runId&&run.planRevision===intent.body.planRevision;
 const {contextId,theme,requirements,expectedModeRevision,template}=intent.body;
 return run.contextId===contextId&&run.requestKey===intent.key&&run.theme===theme&&run.requirements===requirements&&
  run.modeRevision===expectedModeRevision&&(!template||template.templateId===run.template.templateId&&template.revision===run.template.revision);
}

function canRetryCommand(intent:ArtworkIntent,run:ArtworkRun|undefined,canUse:boolean){
 if(!run||!matchesIntent(intent,run))return false;
 switch(intent.kind){
  case "save":return canUse&&run.saveAvailable&&intent.body.resultDigest===run.resultDigest;
  case "resume":return sameSave(run,intent.key);
  case "cancel":return !["completed","failed","cancelled"].includes(run.status);
  case "recover":return run.status==="blocked"&&!!run.recoverableEffects?.some(effect=>effect.SlotID===intent.body.slotId&&effect.Attempt===intent.body.attempt);
  default:return false;
 }
}

function originalObserved(intent:ArtworkIntent,run:ArtworkRun){
 switch(intent.kind){
  case "start":return run.confirmationActionId===intent.key&&!["planning","awaiting_plan_approval","executing"].includes(run.status);
  case "save":return run.resultDigest===intent.body.resultDigest&&(!!run.saved||sameSave(run,intent.key));
  case "resume":return !!run.saved||sameSave(run,intent.key);
  case "cancel":return run.status==="cancelled";
  case "recover":return !run.recoverableEffects?.length&&(["failed","cancelled"].includes(run.status)||
   !!run.resultDigest&&run.candidates.length===1&&["awaiting_final_approval","completed"].includes(run.status));
 }
}

function ArtworkIntentDetails({intent,templates,model}:{intent:ArtworkIntent;templates:AgentTemplate[];model?:ModelOption}){
 if(intent.kind!=="start"){
  const label={save:"保存作品到我的数据",resume:"继续保存原作品",cancel:"取消原运行",recover:"恢复原图案结果，不重新生成"}[intent.kind];
  return <>
   <h3>{label}</h3>
   <p>原运行 {intent.runId} · 计划 v{intent.body.planRevision}</p>
   {intent.kind==="recover"&&<p>原图案生成尝试 {intent.body.attempt}</p>}
   {intent.kind==="save"&&<p>原作品摘要 {intent.body.resultDigest}</p>}
  </>;
 }
 const {theme,requirements,template,route,expectedModeRevision}=intent.body;
 const original=templates.find(t=>t.templateId===template?.templateId&&t.version===template.revision);
 return <>
  <h3>生成一张 1024 × 1024 图案</h3>
  <dl className={styles.details}>
   <dt>图案主题</dt><dd>{theme}</dd>
   <dt>设计要求</dt><dd>{requirements||"未填写"}</dd>
   <dt>原创图案模板</dt><dd>{template?<>{original?.name??"原模板"} · v{template.revision} · {template.templateId}</>:"企业默认模板"}</dd>
   <dt>生图模型</dt><dd>{route?<>{model&&<>{model.channelName} · {model.model} · </>}{route.BindingID} / {route.RevisionID}</>:"企业默认模型"}</dd>
   <dt>执行模式版本</dt><dd>{expectedModeRevision}</dd>
  </dl>
  {!template&&<p>如果原计划尚未建立，模板会使用当前企业默认版本。</p>}
  {model&&<p>{modelInputSummary(model)}</p>}
  <p>核实只读取原结果。重试可能启动生成并计费，已受理的请求沿用原计划。图案生成后仍需另行确认保存。</p>
 </>;
}

type ArtworkProps={scope:ConfigurationScope;entry:CatalogEntry;templates:AgentTemplate[];nonce:number;podAvailable?:boolean};

function ArtworkReadUnavailable(){
 return <Card className={styles.panel}><h2>AI 生成新图案</h2>
  <p role="status">当前身份没有图案读取权限或登录状态已变化。请重新确认身份和权限后刷新页面。</p>
 </Card>;
}

function lostAccess(error:unknown,read:boolean){
 if(!(error instanceof MarketAPIError||error instanceof ConfigurationError))return false;
 // Only the image owner's reads prove loss of image access. The directory
 // can independently deny mode or history, and writes have a separate grant.
 return error.status===401||error.status===409&&["IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED"].includes(error.code)||
  read&&error instanceof MarketAPIError&&error.status===403;
}

export function PODArtworkFlow(props:ArtworkProps){
 const {effectiveMemberId,roles,permissions}=useWorkbenchContext();
 const [denied,setDenied]=useState<string>();
 const authority=templateAuthority(props.scope.userId,props.scope.organizationId,effectiveMemberId,roles,permissions);
 // Direct reads use the image owner's grant. History discovery also requires canReadRuns.
 if(!effectiveMemberId||!permissions.includes("listingkit.image_agent.read")||denied===authority)return <ArtworkReadUnavailable/>;
 return <ScopedArtworkFlow key={authority} {...props} authority={authority} canWrite={permissions.includes("listingkit.image_agent.write")}
  onDenied={()=>setDenied(authority)}/>;
}

function ScopedArtworkFlow({scope,entry,templates,nonce,podAvailable=false,authority,canWrite,onDenied}:ArtworkProps&{authority:string;canWrite:boolean;onDenied:()=>void}){
 const context=useWorkbenchContext();
 const pending=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},["pod-artwork-start-v1"],artworkIntentSchema,{storage:"local",maxLength:16384});
 const [theme,setTheme]=useState(""),[requirements,setRequirements]=useState(""),[selectedRun,setRunId]=useState<string|null>(null),[busy,setBusy]=useState(false),[failure,setFailure]=useState<unknown>(),[preview,setPreview]=useState(false),[after,setAfter]=useState("");
 const [template, setTemplate] = useState<TemplateChoice | "archived" | null>(null);
 const flight=useRef(false),active=useRef(true),controller=useRef<AbortController|null>(null);
 const pointer=`pod.artwork.last:${JSON.stringify([scope.userId,scope.organizationId])}`;
 const readPointer=()=>localStorage.getItem(pointer)??new URLSearchParams(window.location.search).get("artwork_run")??"";
 const restored=useSyncExternalStore(listener=>{window.addEventListener("storage",listener);window.addEventListener("resource-pending",listener);return()=>{window.removeEventListener("storage",listener);window.removeEventListener("resource-pending",listener)}},()=>{try{return readPointer()}catch{return "unreadable"}},()=>"");
 const original=pending.command;
 const start=original?.kind==="start"?original:null;
 const [verifiedStart,setVerifiedStart]=useState<ArtworkRun>();
 const [blockedKey,setBlockedKey]=useState<string>();
 // A history pointer can belong to another tab. Only a by-key read can associate an unknown start with a run.
 const historyRunId=selectedRun??(knowledgeId.safeParse(restored).success?restored:"");
 const verifiedRunId=start&&verifiedStart&&matchesIntent(start,verifiedStart)?verifiedStart.runId:"";
 const runId=original?.kind==="start"?verifiedRunId:original?.runId??historyRunId;
 useLayoutEffect(()=>{active.current=true;return()=>{active.current=false;controller.current?.abort()}},[]);
 const register=context.registerOrganizationSwitchGuard;
 useEffect(()=>register(()=>!flight.current&&!pending.command&&!pending.error),[register,pending.command,pending.error]);
 const key=["pod-artwork",authority];
 async function observe<T>(result:Promise<T>,signal:AbortSignal){
  try{return await result}
  catch(error){
   if(active.current&&!signal.aborted&&lostAccess(error,true))onDenied();
   throw error;
  }
 }
 const run=useQuery({
  queryKey:[...key,"run",runId],queryFn:({signal})=>observe(readArtworkRun(scope,runId,signal),signal),
  enabled:!!runId,retry:false,staleTime:0,gcTime:0,
  refetchInterval:q=>q.state.data&&(["executing","evaluating","repairing"].includes(q.state.data.status)||!!q.state.data.pendingCommand)?3000:false,
  refetchIntervalInBackground:false,
 });
 const mode=useQuery({queryKey:[...key,"mode",nonce],queryFn:({signal})=>observe(configurationRequest(scope,"execution-modes/registered_agent/pod.design.agent",executionModeViewSchema,{signal}),signal),enabled:entry.agent.activation!=="NOT_ENABLED"});
 const recent=useQuery({queryKey:[...key,"recent",after,nonce,run.data?.status],queryFn:({signal})=>observe(configurationRequest(scope,`pod.design.agent/recent-runs?pageSize=20${after?"&cursor="+after:""}`,artworkRecentSchema,{signal}),signal),enabled:entry.canReadRuns,staleTime:0,gcTime:0});
 const readable=run.isSuccess&&run.isFetchedAfterMount?run.data:run.isPending&&start?verifiedStart:undefined;
 const current=readable&&readable.runId===runId&&(!start||matchesIntent(start,readable))?readable:undefined;
 const locked=busy||!!original||!pending.ready||pending.error;
 function remember(r:ArtworkRun){localStorage.setItem(pointer,r.runId);if(localStorage.getItem(pointer)!==r.runId)throw new Error("无法保留原运行编号");setRunId(r.runId)}
 function stillPending(intent:ArtworkIntent) {
  try{
   if(JSON.stringify(pending.read())===JSON.stringify(artworkIntentSchema.parse(intent)))return true;
  }catch{/* The storage subscriber will surface unreadable records. */}
  window.dispatchEvent(new Event("resource-pending"));
  return false;
 }
 async function send(intent:ArtworkIntent,action:"submit"|"retry"|"verify"="submit"){
  if(flight.current||!active.current||!pending.ready||action!=="submit"&&!stillPending(intent))return;
  flight.current=true;setBusy(true);setFailure(undefined);
  const abort=new AbortController();controller.current=abort;
  try{
   if(!navigator.locks){setFailure(new Error("当前浏览器无法安全处理图案操作，请检查浏览器设置后再试。"));return}
   // Both tabs can read an empty localStorage slot before either marker
   // propagates. Never queue a second submit behind a completed request.
   await navigator.locks.request(pending.storageKey,{ifAvailable:true},async lock=>{
    if(!active.current||abort.signal.aborted)return;
    if(!lock){setFailure(new Error("其他页面正在处理图案操作，请稍后核实原请求。"));return}
    if(action!=="submit"&&!stillPending(intent))return;
    if(action!=="verify"&&!canDispatch.current(intent,action==="retry")){
     setFailure(new Error("图案或权限已变化，请核对当前操作。"));return;
    }
    if(action==="submit"){
     if(pending.read()||readPointer()!==restored){
      window.dispatchEvent(new Event("resource-pending"));
      setFailure(new Error("其他页面已更新图案操作，请核实原请求。"));return;
     }
     pending.persist(intent);
    }
    try{
     const result=action!=="verify"?await writeArtwork(scope,intent,abort.signal):
      intent.kind==="start"?await readArtworkByKey(scope,intent.body.contextId,intent.key,abort.signal):await readArtworkRun(scope,intent.runId,abort.signal);
     if(!active.current||abort.signal.aborted||!stillPending(intent))return;
     if(!matchesIntent(intent,result)){
      if(action==="verify")setBlockedKey(intent.key);
      setFailure(new Error("读取的图案或计划与原操作不一致，已保留原请求。"));return;
     }
     if(action==="verify"){
      setBlockedKey(undefined);
      if(intent.kind==="start")setVerifiedStart(result);
     }
     remember(result);
     if(action!=="verify"||originalObserved(intent,result))pending.clear(intent);
     else setFailure("unresolved");
     if(result.runId===runId)await run.refetch();
    }catch(error){
     if(!active.current||abort.signal.aborted)return;
     if(lostAccess(error,action==="verify")){onDenied();return}
     if(!stillPending(intent))return;
     setFailure(error instanceof MarketAPIError?error:new Error("暂时无法核实图案操作的结果，请检查浏览器存储后再试。"));
     if(error instanceof MarketAPIError){
      if(action==="verify"){
       if([401,403,409,412].includes(error.status))setBlockedKey(intent.key);
      }else if(error.code!=="OUTCOME_UNKNOWN"&&[400,403,404,409,412,422].includes(error.status)){
       if(action==="retry")setBlockedKey(intent.key);else pending.clear(intent);
      }
     }
    }
   });
  }catch{
   if(active.current&&!abort.signal.aborted){
    window.dispatchEvent(new Event("resource-pending"));
    setFailure(new Error("暂时无法安全处理图案，请检查浏览器存储和其他页面的待核实请求。"));
   }
  }finally{flight.current=false;if(active.current)setBusy(false)}
 }
 // The management list is paged. An explicit choice is an immutable version,
 // independent of the current page and of subsequent changes to its head.
 const chosen = template === "archived" ? null : template;
 if (chosen && templates.some(t => t.templateId === chosen.templateId && t.lifecycle === "ARCHIVED")) {
   setTemplate("archived");
 }
 const options = templates.filter(t => t.agentId === "pod.design.agent" && t.lifecycle === "ACTIVE")
   .map(({templateId, version, name}) => ({templateId, version, name}));
 if (chosen && !options.some(t => templateKey(t) === templateKey(chosen))) options.unshift(chosen);
 const [manualRoute,setManualRoute]=useState<string | null>(null);
 const enabled=canWrite&&entry.agent.activation==="ENABLED"&&entry.canUse;
 const models=useQuery({queryKey:[...key,"model-options",nonce],queryFn:({signal})=>observe(readArtworkModels(scope,signal),signal),
  enabled:enabled&&(!runId||!!start),staleTime:0,retry:false,refetchOnWindowFocus:false});
 const choices=models.isError?[]:models.data?.options??[];
 const selected=models.isSuccess?models.data.selected:undefined;
 const source=models.isSuccess?models.data.selectionSource:undefined;
 const savedChoice=selected&&choices.find(({route})=>route?.BindingID===selected.BindingID&&route.RevisionID===selected.RevisionID);
 const savedValue=savedChoice&&selected?selected.BindingID+"/"+selected.RevisionID:"";
 const modelRoute=manualRoute??savedValue;
 const modelChoice=choices.find(o=>o.route&&o.route.BindingID+"/"+o.route.RevisionID===modelRoute);
 const defaultAvailable=models.isSuccess&&models.data.defaultAvailable;
 const stale=!!modelRoute&&!modelChoice;
 const unavailable=source==="unavailable"||!!selected&&!savedChoice;
 const writableMode=enabled&&mode.isSuccess&&!mode.isFetching&&mode.data.mode!=="read_only";
 const mayGenerate=writableMode&&models.isSuccess&&!models.isFetching;
 const readyToStart=template!=="archived"&&mayGenerate&&!stale&&(defaultAvailable||!!modelChoice);
 const newAllowed=!locked&&readyToStart;
 const originalRoute=start?.body.route;
 const originalModel=originalRoute?choices.find(o=>o.route?.BindingID===originalRoute.BindingID&&o.route.RevisionID===originalRoute.RevisionID):undefined;
 // An enterprise preselection applies only to a new design. A replay uses the original route, including an omitted binding.
 const originalModelAvailable=originalRoute?!!originalModel:defaultAvailable;
 const archived=templates.some(t=>t.templateId===start?.body.template?.templateId&&t.lifecycle==="ARCHIVED");
 const canRetry=canWrite&&!!original&&blockedKey!==original.key&&(original.kind==="start"
  ?mayGenerate&&mode.data?.revision===original.body.expectedModeRevision&&!archived&&(!runId||!!current?.generationAllowed)&&originalModelAvailable
  :!run.isFetching&&canRetryCommand(original,current,writableMode&&mode.data?.revision===current?.modeRevision));
 function startInput(contextId:string){
  return artworkStartSchema.safeParse({theme,requirements,route:modelChoice?.route,contextId,expectedModeRevision:mode.data?.revision,
   ...(chosen?{template:{templateId:chosen.templateId,revision:chosen.version}}:{})});
 }
 // Lock grants are asynchronous. Recheck the committed view immediately
 // before writing, including the current model, template and permission.
 const canDispatch=useRef<(intent:ArtworkIntent,retry:boolean)=>boolean>(()=>false);
 useLayoutEffect(()=>{
  canDispatch.current=(intent,retry)=>{
   if(!pending.ready||!canWrite)return false;
   if(retry)return canRetry&&JSON.stringify(original)===JSON.stringify(intent);
   if(original)return false;
   if(intent.kind!=="start")return canRetryCommand(intent,current,entry.canUse);
   const input=startInput(intent.body.contextId);
   return !runId&&readyToStart&&input.success&&JSON.stringify(input.data)===JSON.stringify(intent.body);
  };
 });
 const candidate=current?.candidates[0];
 return <Card className={styles.panel}>
  <h2>AI 生成新图案</h2>
  {!original&&<p>输入主题和设计要求，生成一张全新图案。确认保存作品后，继续模板布局与效果图。</p>}
  {failure&&failure!=="unresolved"?<p role="alert">{failure instanceof MarketAPIError&&original?"暂时无法确认图案操作的结果，已保留原请求。":failure instanceof Error&&!(failure instanceof MarketAPIError)?failure.message:configurationError(failure)}</p>:null}
  {restored==="unreadable"?<p role="alert">原运行记录暂不可读，请恢复浏览器存储。</p>:null}
  {pending.error?<p role="alert">原请求记录不可用，请恢复浏览器存储后核实。</p>:null}
  {original&&<section className={styles.recovery} aria-label="待核实的图案操作">
   <ArtworkIntentDetails intent={original} templates={templates} model={originalModel}/>
   {start&&models.isSuccess&&!models.isFetching&&!originalModelAvailable&&<p>无法确认原生图模型仍可用，只能核实原操作，不会改用当前企业默认模型。</p>}
   <p role="status">原请求编号 {original.key}。结果未核实前不会创建另一请求。</p>
   {failure==="unresolved"&&canRetry&&<p>原请求尚未核实，可再次读取或明确重试同一请求。</p>}
   {!busy&&!canRetry&&<p>尚未确认当前权限、配置或图案状态仍适用于原请求。可先核实原操作，暂不能重试。</p>}
   <div className={styles.actions}>
    <Button disabled={busy} onClick={()=>void send(original,"verify")}>核实原操作</Button>
    <Button variant="outline" disabled={busy||!canRetry} onClick={()=>void send(original,"retry")}>重试同一请求</Button>
   </div>
  </section>}
  {!original&&!current&&!runId?<form className={styles.form} onSubmit={e=>{e.preventDefault();if(!mode.data||!newAllowed)return;const body=startInput(crypto.randomUUID());if(!body.success){setFailure(new Error("请填写有效主题与创作要求，并选择原创图案模板。"));return}void send({kind:"start",key:crypto.randomUUID(),body:body.data})}}>
   <label>图案主题<Input required maxLength={512} value={theme} disabled={locked} onChange={e=>setTheme(e.target.value)} placeholder="例如：水彩风格的森林小狐狸"/></label>
   <label>设计要求<textarea value={requirements} maxLength={4096} disabled={locked} onChange={e=>setRequirements(e.target.value)} placeholder="构图、配色、需要避免的元素…"/></label>
   <label>原创图案模板<select value={template === "archived" ? "archived" : template ? templateKey(template) : ""} disabled={locked} onChange={e=>{
     const value = e.target.value;
     if (!value) return setTemplate(null);
     const next = options.find(t => templateKey(t) === value);
     if (next) setTemplate(next);
   }}>
    <option value="">使用企业默认精确版本</option>
    {template === "archived" && <option value="archived" disabled>原模板已归档，请重新选择</option>}
    {options.map(t => <option key={templateKey(t)} value={templateKey(t)}>{t.name} · v{t.version}</option>)}
   </select></label>
   {(!!choices.length||!!modelRoute)&&<label>生图模型<select aria-label="生图模型" value={modelRoute} disabled={locked||models.isFetching} onChange={e=>setManualRoute(e.target.value)}>
    <option value="" disabled={!defaultAvailable}>{defaultAvailable?"使用企业默认模型":"请选择生图模型"}</option>
    {stale&&<option value={modelRoute} disabled>原选择已不可用，请重新选择</option>}
    {choices.map(option=><option key={option.route!.BindingID} value={option.route!.BindingID+"/"+option.route!.RevisionID}>
     {option.channelName} · {option.model} · {option.unitVersion===providerImageUsageUnit?"企业自有":"平台提供"}
    </option>)}
   </select></label>}
   {unavailable&&!modelChoice&&<p role="status">已配置的生图模型当前不可用。{choices.length?"请为本次创作另选模型。":"请在模型与服务中检查图片生成配置。"}</p>}
   {models.isSuccess&&!unavailable&&!defaultAvailable&&!choices.length&&<p role="status">暂无可用的生图模型。请在模型与服务中测试图片生成，使用平台模型还需开放给本企业。</p>}
   {models.isError&&<p role="status">暂时无法读取可选的生图模型。<Button type="button" variant="link" disabled={locked||models.isFetching} onClick={()=>void models.refetch()}>重新读取</Button></p>}
   {modelChoice&&<div className={styles.modelCost}>
    <strong>{modelRoute===savedValue?"企业默认":"本次选用"} · {modelChoice.model}</strong>
    <p>{modelInputSummary(modelChoice)}</p>
   </div>}
   {defaultAvailable&&!modelChoice&&!modelRoute&&<p>图案主题和设计要求将发送给企业默认生图模型。</p>}
   <p>当前输出为一张 1024 × 1024 图案。画布适配不代表达到所有款式的印刷清晰度。</p>
   <Button type="submit" disabled={!newAllowed}>生成一张图案</Button>
   {!entry.canUse?<p>请先完成本企业启用、模板和图片模型配置。未配置时不会调用模型。</p>:null}
  </form>:null}
  {run.error?<p role="alert">{configurationError(run.error)} <Button variant="outline" onClick={()=>void run.refetch()}>读取原运行</Button></p>:runId&&!current?<p role="status">正在读取原图案运行…</p>:null}
  {current?<>
   <div className={styles.heading}><div><h3>{current.theme}</h3><p role="status">{statusNames[current.status]}</p><p>{executionModeLabels[current.mode]}</p></div><Button variant="outline" disabled={busy} onClick={()=>{void run.refetch();void mode.refetch()}}>核实当前状态</Button></div>
   <p>{current.requirements}</p>
   {current.generationAdmitted&&current.unitVersion!==providerImageUsageUnit?<details><summary>查看原运行用量记录</summary><p>已结算 {formatMicropoints(current.settledPoints)} 点</p></details>:null}
   {candidate?<div className={styles.result}><div className={styles.preview}><button aria-label="放大查看生成图案" onClick={()=>setPreview(true)}><img src={candidate.url} alt={current.theme}/></button><p>{candidate.width} × {candidate.height} · 原生成图案</p></div><div className={styles.controls}><h3>确认作品</h3><p>检查实际图案与使用权。保存后仍需明确批准为印花图案。</p>{current.saveAvailable?<Button disabled={locked||!canWrite||!entry.canUse} onClick={()=>void send({kind:"save",key:crypto.randomUUID(),runId:current.runId,body:{planRevision:current.planRevision,resultDigest:current.resultDigest}})}>确认并保存作品</Button>:null}{current.saved?<><p role="status">作品已保存到我的数据。</p>{podAvailable?<Link href={`/workbench/supply/catalogs/sds/design?artwork=${current.saved.itemId}`} prefetch={false}>选择模板，进入布局与效果图 →</Link>:<p>SDS 模板与效果图暂不可用；已生成作品保留，配置就绪后可继续。</p>}<Link href="/workbench/data/mine" prefetch={false}>查看我的数据</Link></>:null}</div></div>:null}
   {!current.generationAllowed&&!current.saved?<p>只读模式或当前授权、配置已变化；新生成和保存操作不可执行，原结果保留。</p>:null}
   {current.recoverableEffects?.map(effect=>typeof effect.SlotID==="string"&&effect.SlotID==="artwork"&&typeof effect.Attempt==="number"?<Button key={effect.Attempt} variant="outline" disabled={locked||!canWrite} onClick={()=>void send({kind:"recover",key:crypto.randomUUID(),runId:current.runId,body:{planRevision:current.planRevision,slotId:"artwork",attempt:effect.Attempt as number}})}>恢复原图案结果（不重新生成）</Button>:null)}
   {current.pendingCommand?.Kind==="approve_results"&&current.pendingCommand.PlanRevision===current.planRevision?<Button disabled={locked||!canWrite} variant="outline" onClick={()=>void send({kind:"resume",key:current.pendingCommand!.ActionID,runId:current.runId,body:{planRevision:current.planRevision}})}>继续核实原保存操作</Button>:null}
   {!["completed","failed","cancelled"].includes(current.status)?<Button variant="outline" disabled={locked||!canWrite} onClick={()=>void send({kind:"cancel",key:crypto.randomUUID(),runId:current.runId,body:{planRevision:current.planRevision}})}>取消原运行</Button>:<Button variant="outline" disabled={locked} onClick={()=>{localStorage.removeItem(pointer);setManualRoute(null);setRunId("");setFailure(undefined)}}>创作另一个图案</Button>}
   <p className={styles.reference}>原运行编号：{current.runId} · 请求编号：{current.requestKey}</p>
  </>:null}
  {entry.canReadRuns?<section><h3>图案运行历史</h3>{recent.error?<p role="alert">{configurationError(recent.error)}</p>:recent.data?.items.length?<ul>{recent.data.items.map(r=><li key={r.runId}><Button variant="ghost" disabled={locked} onClick={()=>{localStorage.setItem(pointer,r.runId);setRunId(r.runId)}}>{statusNames[r.status]} · {new Date(r.createdAt).toLocaleString("zh-CN")} · {r.runId}</Button></li>)}</ul>:recent.data?.unavailableCount?null:<p>暂无当前企业及本人的图案运行。</p>}{recent.data?.unavailableCount?<p role="status">本页有 {recent.data.unavailableCount} 个原任务无法读取，记录已保留。</p>:null}{recent.data?.nextCursor?<Button variant="outline" onClick={()=>setAfter(recent.data!.nextCursor)}>下一页历史</Button>:null}{after?<Button variant="outline" onClick={()=>setAfter("")}>返回第一页</Button>:null}</section>:null}
  {preview&&candidate?<ResourceDialog title="生成图案预览" locked={false} onClose={()=>setPreview(false)} className={styles.dialog}><img className={styles.large} src={candidate.url} alt={current?.theme??"生成图案"}/><Button variant="outline" onClick={()=>setPreview(false)}>关闭预览</Button></ResourceDialog>:null}
 </Card>;
}
