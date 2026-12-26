"use client";
import { listingBreadcrumbs } from "@/lib/workbench/console-navigation";
import {ImageAdvicePanel} from "../acquisition/image-advice-panel";
import Link from "next/link";
import {useEffect,useLayoutEffect,useMemo,useRef,useState} from "react";
import {useSearchParams} from "next/navigation";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Textarea} from "@/components/ui/textarea";
import {Select} from "@/components/ui/select";
import {ConsolePage,ConsoleState} from "../console/console-page";
import {readSupplyRecord,supplyRules,SupplyAPIError,type SupplyScope} from "@/lib/api/supply-chain";
import {categoryLeaves} from "./draft-fields";
import {CandidateRulesPanel} from "./candidate-rules-panel";
import {prepareMaterials,startMaterials,readMaterials,resumeMaterials,adoptMaterials,readMaterialsAdoption} from "@/lib/api/listing-materials";
import type {MaterialsRun,SupplyTarget} from "@/lib/contracts/supply-chain";
import {matchesMaterialsRefs,materialsResumeSchema} from "@/lib/contracts/listing-materials";
import {collectionID} from "@/lib/contracts/product-collection";
import {materialsTemplatesPageSchema,type AgentTemplate} from "@/lib/contracts/agent-configuration";
import {executionModeViewSchema} from "@/lib/contracts/execution-mode";
import {executionModeLabels} from "../agents/execution-mode-settings";
import {useConfigurationRead,configurationError} from "../agents/agent-configuration-hooks";
import {listingMaterialsAgentId,useListingMaterialsAccess} from "./listing-materials-access";
import {useMaterialsPending,sameMaterialsStart,readMaterialsIntent,storeMaterialsIntent,readMaterialsMutation,storeMaterialsMutation,
 matchesResumeRun,resumeMarker,sameResume,storeResumeLocation,type ResumeMarker,type MaterialsIntent,type MaterialsMutation} from "./materials-intent";
import styles from "../task-center/title-review.module.css";

const failureText:Record<string,string>={FEEDBACK_CHANGED:"补充意见与原请求不一致，请填写原核对意见后重试。",INVALID_FEEDBACK:"请缩短核对意见后再试。",REQUEST_NOT_RETAINED:"暂时无法安全保留本次操作，请检查其他标签页和浏览器存储后再核对。",OUTCOME_UNKNOWN:"结果尚未确认，请保留本次编号并核对原请求。",AGENT_CONFLICT:"原运行或草稿已变化，请核对原编号。",HUMAN_CONFIRMATION_REQUIRED:"当前资料需要本人核对后明确保存。",PERMISSION_DENIED:"当前身份或权限模式不允许此操作。",DEPENDENCY_UNAVAILABLE:"模型配置、店铺规则或依赖尚未就绪。",AGENT_NOT_ENABLED:"当前企业尚未启用平台资料智能体。",TEMPLATE_ARCHIVED:"原模板已归档，新执行或保存被拒绝。",CONFIGURATION_CHANGED:"配置已变化，原请求编号继续保留。",NOT_FOUND:"原结果尚未找到；这不表示可以更换编号重试。",INPUT_TOO_LARGE:"完整资料超过输入上限，本次无法继续。"};
const phaseText={running:"执行中，先核对原编号",interrupted:"等待继续",human_review_required:"建议已生成，待采用策略核对",stopped:"执行已停止"};
export function MaterialsPage({recordId}:{recordId:string}){
 const context=useWorkbenchContext();
 if(context.error||context.blockingError)return <ConsoleState kind="error" title="企业上下文不可用"/>;
 if(context.isLoading||context.isSwitching)return <ConsoleState kind="loading" title="正在确认当前企业"/>;
 if(!context.user||!context.effectiveOrganization||context.selectionRequired)return <ConsoleState kind="unavailable" title="请先选择企业"/>;
 return <MaterialsSession key={`${context.user.id}:${context.effectiveOrganization.id}:${context.effectiveMemberId}:${[...context.roles].sort().join(":")}:${[...context.permissions].sort().join(":")}:${recordId}`} recordId={recordId} userId={context.user.id} organizationId={context.effectiveOrganization.id} organization={context.effectiveOrganization.name}/>;
}
function MaterialsSession({recordId,userId,organizationId,organization}:{recordId:string;userId:string;organizationId:string;organization:string}){
 const context=useWorkbenchContext(),query=useSearchParams();
 const scope=useMemo<SupplyScope>(()=>({userId,organizationId}),[userId,organizationId]);
 const [base,setBase]=useState<SupplyTarget>(),[loadError,setLoadError]=useState("");
 const [intent,setIntent]=useState<MaterialsIntent|null>(()=>readMaterialsIntent(query.get("materials_intent")));
 const [purpose,setPurpose]=useState<"materials-edit"|"category-rules">(()=>intent?.prepare.candidateCategoryId||query.get("purpose")==="category-rules"?"category-rules":"materials-edit");
 const pending=useMaterialsPending(userId,organizationId,recordId,purpose);
 const [continuation,setContinuation]=useState<ResumeMarker|null>(null);
 const [recoveredKey,setRecoveredKey]=useState("");
 const [checkedRevision,setCheckedRevision]=useState("");
 const [missing,setMissing]=useState(false);
 const [candidateCategoryId,setCandidateCategoryId]=useState(intent?.prepare.candidateCategoryId??"");
 const [categoryResult,setCategoryResult]=useState<{base:SupplyTarget;categories:Array<{id:number;type:number;name:string}>;error:string}>();
 const [mutation,setMutation]=useState<MaterialsMutation|null>(()=>readMaterialsMutation(query.get("materials_mutation")));
 const historyKey=collectionID.safeParse(query.get("agent_key")).data??"";
 const historyActor=query.get("agent_actor"),historyOrg=query.get("agent_org");
 const key=intent?.key??(historyKey||recoveredKey);
 const brokenIntent=!!query.get("materials_intent")&&!intent;
 const brokenMutation=!!query.get("materials_mutation")&&!mutation;
 const foreign=!!intent&&(intent.userId!==userId||intent.organizationId!==organizationId||intent.recordId!==recordId)||!!mutation&&(mutation.userId!==userId||mutation.organizationId!==organizationId||mutation.recordId!==recordId||mutation.key!==key)||!!historyKey&&(historyActor!==userId||historyOrg!==organizationId);
 const [result,setResult]=useState<MaterialsRun>(),[receipt,setReceipt]=useState<MaterialsRun["adoption"]>(),[error,setError]=useState("");
 const [busy,setBusy]=useState(!!key&&!foreign),[confirm,setConfirm]=useState(false),[template,setTemplate]=useState<AgentTemplate>(),[feedback,setFeedback]=useState(""),[human,setHuman]=useState(false);
 // Bind a pending operation once. Never follow a different tab's later
 // selection, and never substitute a pending key for explicit history.
 if(!brokenIntent&&!brokenMutation&&pending.command){
  if("action" in pending.command){
   if(!continuation&&(!key||key===pending.command.key)){
    setContinuation(pending.command);setCheckedRevision("");
    if(!key){setRecoveredKey(pending.command.key);setBusy(true);setConfirm(false)}
   }
  }else if(!key&&!mutation){setIntent(pending.command);setBusy(true);setConfirm(false)}
 }
 const submitted=useRef("");
 const active=useRef(true),flight=useRef(false),abort=useRef<AbortController|null>(null),unknown=useRef(!!mutation);
 const config=useListingMaterialsAccess(scope,context.permissions.includes("local_agent.write")&&context.permissions.includes("workbench.agent.use"));
 const latest=useRef({ready:config.ready,key});
 useLayoutEffect(()=>{latest.current={ready:config.ready,key}},[config.ready,key]);
 const mode=useConfigurationRead(scope,`execution-modes/registered_agent/${listingMaterialsAgentId}`,executionModeViewSchema);
 const mayLoadCategories=pending.ready&&purpose==="category-rules"&&config.ready&&!!base&&!key&&!foreign&&!brokenIntent&&!brokenMutation;
 const categories=mayLoadCategories&&categoryResult?.base===base?categoryResult?.categories??[]:[];
 const categoryError=mayLoadCategories&&categoryResult?.base===base?categoryResult?.error??"":"";
 const categoryLoading=mayLoadCategories&&categoryResult?.base!==base;
 const selectedCategory=categories.find(v=>String(v.id)===candidateCategoryId);
 const rulesPurpose=result?result.purpose==="category-rules":!!intent?.prepare.candidateCategoryId||purpose==="category-rules";
 const resumeInput=mutation?.action==="resume"?mutation.input:null;
 const retrying=!!continuation||!!resumeInput;
 const mayResume=config.ready&&pending.ready&&!brokenIntent&&!brokenMutation&&mutation?.action!=="adopt"&&
  result?.phase==="interrupted"&&result.canResume===true&&result.usageStatus==="observed"&&
  (continuation?sameResume(continuation,pending.command):!pending.command)&&
  (!retrying||checkedRevision===result.revision);
 const mayRetry=missing&&!continuation&&!!intent&&sameMaterialsStart(intent,pending.command)&&!!base&&config.ready&&!result&&!receipt&&!brokenIntent&&!brokenMutation&&!mutation;
 const mayGenerate=pending.ready&&!!base&&!key&&!foreign&&!brokenIntent&&!brokenMutation&&config.ready&&!!mode.data&&(purpose!=="category-rules"||!!selectedCategory);
 useEffect(()=>{active.current=true;const c=new AbortController();if(!foreign)void readSupplyRecord(scope,recordId,c.signal).then(v=>{if(active.current)setBase(v)}).catch(e=>{if(active.current)setLoadError(e instanceof SupplyAPIError?e.code:"DEPENDENCY_UNAVAILABLE")});return()=>{active.current=false;c.abort();abort.current?.abort()}},[recordId,scope,foreign]);
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!flight.current&&!unknown.current&&!mutation&&!pending.command&&!continuation),[context,mutation,pending.command,continuation]);
 useEffect(()=>{
  if(!mayLoadCategories||!base)return;
  const c=new AbortController();let live=true;
  const input={sourceId:base.input.sourceId,storeId:base.input.storeId,expectedRevision:base.revision,effectiveVersion:base.effectiveVersion,...(base.applyReceiptId?{applyReceiptId:base.applyReceiptId}:{}),draft:{product:{category_id:0,product_type_id:0,source_system:"OpenAPI",suit_flag:"0",is_spu_pic:false,multi_language_name_list:[],product_attribute_list:[],skc_list:[]},images:[]}};
  void supplyRules(scope,input,c.signal).then(v=>{if(live)setCategoryResult({base,categories:categoryLeaves(v.rules.categories),error:""})}).catch(e=>{if(live)setCategoryResult({base,categories:[],error:e instanceof SupplyAPIError?failureText[e.code]??"类目目录当前不可读。":"类目目录当前不可读。"})});
  return()=>{live=false;c.abort()};
 },[mayLoadCategories,base,scope]);
 function retain(next:MaterialsIntent){storeMaterialsIntent(next);setIntent(next);return next}
 function retainMutation(next:MaterialsMutation|null){storeMaterialsMutation(next);setMutation(next);return next}
 function release(original:MaterialsIntent){
  const current=pending.read();
  if(current&&sameMaterialsStart(original,current))pending.clear(current);
 }
 function observeRun(next:MaterialsRun,marker=continuation,locked=false){
  if(intent&&((next.purpose==="category-rules")!==!!intent.prepare.candidateCategoryId||
   next.candidateCategoryId!==intent.prepare.candidateCategoryId||
   next.modeRevision!==intent.prepare.expectedModeRevision||
   next.templateSelection?.templateId!==intent.prepare.template?.templateId||
   next.templateSelection?.revision!==intent.prepare.template?.revision||
   (intent.prepared&&!matchesMaterialsRefs(next,intent.prepared)))){
   throw new SupplyAPIError("OUTCOME_UNKNOWN",502);
  }
  const revision=marker?.revision??resumeInput?.revision;
  if((marker&&!matchesResumeRun(marker,next))||
   (resumeInput&&(JSON.stringify(resumeInput.configurationSnapshotRef)!==JSON.stringify(next.configurationSnapshotRef)||
    (marker&&resumeInput.revision!==marker.revision)))||
   (revision&&BigInt(next.revision)<BigInt(revision))||
   (next.revision===revision&&next.phase!=="interrupted"&&next.phase!=="running"))throw new SupplyAPIError("OUTCOME_UNKNOWN",502);
  if(!intent)setPurpose(next.purpose??"materials-edit");
  setResult(next);setReceipt(next.adoption);unknown.current=next.phase==="running"||next.usageStatus==="unknown_reserved";
  if(revision){
   if(unknown.current)return;
   if(next.revision===revision){
    if(next.phase==="interrupted"&&next.canResume&&!locked)setCheckedRevision(revision);
    return;
   }
   // Only an observed later revision on the same frozen run proves that
   // the original checkpoint can no longer be claimed. Re-read under lock.
   const finish=()=>{
    if(!active.current)return;
    if(marker){
     const current=pending.read();
     if(current&&!sameResume(marker,current))throw new SupplyAPIError("REQUEST_NOT_RETAINED",409);
     if(current)pending.clear(marker);
     setContinuation(null);
    }
    if(resumeInput||locked)retainMutation(null);
    setFeedback("");setCheckedRevision("");
   };
   if(locked||!marker)finish();
   else if(navigator.locks)void navigator.locks.request(pending.storageKey,{mode:"exclusive"},finish)
    .catch(()=>{if(active.current)setError("REQUEST_NOT_RETAINED")});
   return;
  }
  if(intent&&!unknown.current&&navigator.locks){
   void navigator.locks.request(pending.storageKey,{mode:"exclusive"},()=>release(intent))
    .catch(()=>{if(active.current)setError("REQUEST_NOT_RETAINED")});
  }
  if(next.adoption)retainMutation(null);
 }
 async function resume(c:AbortController){
  if(!mayResume||!result||!navigator.locks)throw new SupplyAPIError("REQUEST_NOT_RETAINED",409);
  const input=materialsResumeSchema.safeParse(resumeInput??{configurationSnapshotRef:result.configurationSnapshotRef,revision:result.revision,feedback:feedback.trim()});
  if(!input.success||!input.data.feedback)throw new SupplyAPIError("INVALID_FEEDBACK",400);
  const marker=await resumeMarker(userId,organizationId,result,input.data.feedback);
  if(continuation&&!sameResume(marker,continuation))throw new SupplyAPIError("FEEDBACK_CHANGED",409);
  await navigator.locks.request(pending.storageKey,{ifAvailable:true},async lock=>{
   if(c.signal.aborted||!active.current)return;
   if(!lock||!latest.current.ready||latest.current.key!==key||marker.key!==key||marker.recordId!==recordId||
    marker.prepared.purpose!==purpose)throw new SupplyAPIError("REQUEST_NOT_RETAINED",409);
   try{
    const current=pending.read();
    if(continuation?!sameResume(marker,current):!!current)throw new Error("Pending command changed");
    if(!continuation){
     pending.persist(marker);
     setContinuation(marker);
     if(!intent)storeResumeLocation(marker);
     if(!resumeInput)retainMutation({recordId,userId,organizationId,key,action:"resume",input:input.data});
    }
   }catch{throw new SupplyAPIError("REQUEST_NOT_RETAINED",409)}
   setCheckedRevision("");
   const next=await resumeMaterials(scope,recordId,key,input.data,c.signal);
   if(active.current&&!c.signal.aborted)observeRun(next,marker,true);
  });
 }
 async function start(c:AbortController){
  if(!navigator.locks||!pending.ready||(intent?!mayRetry:!mayGenerate))throw new SupplyAPIError("REQUEST_NOT_RETAINED",409);
  await navigator.locks.request(pending.storageKey,{ifAvailable:true},async lock=>{
   // A storage event can bind this page to another tab's completed run
   // before a delayed lock grant, even if its marker has already cleared.
   if(!active.current||c.signal.aborted||latest.current.key!==key)return;
   let original=intent;
   try{
    if(!lock||!latest.current.ready)throw new Error("Start unavailable");
    const current=pending.read();
    if(original){
     if(!sameMaterialsStart(original,current))throw new Error("Original changed");
    }else{
     if(current||!mode.data)throw new Error("Another request is pending");
     const requestKey=crypto.randomUUID();
     original={recordId,userId,organizationId,key:requestKey,prepare:{
      requestKey,expectedModeRevision:mode.data.revision,
      goalSummary:purpose==="category-rules"?"查询并解释用户选择类目的基础规则":"使用当前标准商品与店铺规则完善本地平台资料",
      ...(purpose==="category-rules"?{candidateCategoryId}:{}),
      ...(template?{template:{templateId:template.templateId,revision:template.version}}:{}),
     }};
     submitted.current=requestKey;
     pending.persist(original);
     retain(original);
    }
   }catch{throw new SupplyAPIError("REQUEST_NOT_RETAINED",409)}
   try{
    if(!original.prepared){
     const prepared=await prepareMaterials(scope,recordId,original.prepare,c.signal);
     if(!active.current||c.signal.aborted)return;
     original=retain({...original,prepared});
    }
    // Readiness or the original marker may have changed while preparing.
    if(!latest.current.ready||!sameMaterialsStart(original,pending.read()))throw new SupplyAPIError("REQUEST_NOT_RETAINED",409);
    const next=await startMaterials(scope,recordId,original.key,original.prepared!,c.signal);
    if(!active.current||c.signal.aborted)return;
    setResult(next);setReceipt(next.adoption);unknown.current=next.phase==="running"||next.usageStatus==="unknown_reserved";
    if(!unknown.current)release(original);
   }catch(e){
    // The owner suppresses these specific rejections once a claim is possible.
    if(e instanceof SupplyAPIError&&e.status===409&&["CONFIGURATION_CHANGED","TEMPLATE_ARCHIVED","AGENT_NOT_ENABLED","AGENT_DEFINITION_UNAVAILABLE"].includes(e.code)){
     release(original);unknown.current=false;
    }
    throw e;
   }
  });
 }
 async function execute(action:"start"|"read"|"resume"|"adopt"|"adoption"){
  if(rulesPurpose&&(action==="adopt"||action==="adoption"))return;
  const writes=action==="start"||action==="resume"||action==="adopt";
  if(flight.current||foreign||!active.current||writes&&(brokenIntent||brokenMutation||!latest.current.ready))return;
  flight.current=true;setBusy(true);setError("");setConfirm(false);
  const c=new AbortController();abort.current=c;
  try{
   if(action==="start"){
    setMissing(false);await start(c);
   }else if(action==="read"){
    setMissing(false);setCheckedRevision("");
    const next=await readMaterials(scope,recordId,key,c.signal);if(active.current)observeRun(next);
   }else if(action==="resume"){
    await resume(c);
   }else{
    let saved:NonNullable<MaterialsRun["adoption"]>;
    if(action==="adoption")saved=await readMaterialsAdoption(scope,recordId,key,c.signal);
    else{if(mutation&&mutation.action!=="adopt")throw new SupplyAPIError("AGENT_CONFLICT",409);if(!mutation&&(!result?.canRequestAdoption||!result.candidateHash||!human))throw new SupplyAPIError("HUMAN_CONFIRMATION_REQUIRED",409);const original=mutation?.action==="adopt"?mutation:retainMutation({recordId,userId,organizationId,key,action:"adopt",input:{configurationSnapshotRef:result!.configurationSnapshotRef,candidateHash:result!.candidateHash!,humanConfirmed:human}})!;if(original.action!=="adopt")throw new SupplyAPIError("AGENT_CONFLICT",409);saved=await adoptMaterials(scope,recordId,key,original.input,c.signal)}
    if(base&&(saved.record.targetId!==base.targetId||saved.record.input.sourceId!==base.input.sourceId||saved.record.input.storeId!==base.input.storeId||saved.record.effectiveVersion!==base.effectiveVersion))throw new SupplyAPIError("OUTCOME_UNKNOWN",502);
    if(active.current){setReceipt(saved);if(!retrying){unknown.current=false;retainMutation(null)}}
   }
  }catch(e){if(active.current){const code=e instanceof SupplyAPIError?e.code:"OUTCOME_UNKNOWN";setError(code);if(action==="read"&&code==="NOT_FOUND"&&e instanceof SupplyAPIError&&e.status===404)setMissing(true);if(code==="OUTCOME_UNKNOWN")unknown.current=true}}
  finally{flight.current=false;if(active.current)setBusy(false)}
 }
 useEffect(()=>{
  if(!key||foreign||submitted.current===key)return;
  if(intent&&!historyKey)storeMaterialsIntent(intent);
  else if(continuation&&!historyKey)storeResumeLocation(continuation);
  const c=new AbortController();flight.current=true;
  void readMaterials(scope,recordId,key,c.signal).then(next=>{if(!c.signal.aborted&&active.current)observeRun(next)}).catch(e=>{if(!c.signal.aborted&&active.current){
   setMissing(e instanceof SupplyAPIError&&e.code==="NOT_FOUND"&&e.status===404);
   setError(e instanceof SupplyAPIError?e.code:"DEPENDENCY_UNAVAILABLE");
  }}).finally(()=>{if(!c.signal.aborted&&active.current){flight.current=false;setBusy(false)}});
  return()=>c.abort();/* restore by reading the original immutable key once per bound session */
 // eslint-disable-next-line react-hooks/exhaustive-deps
 },[key,foreign]);
 if(foreign)return <ConsoleState kind="unavailable" title="原请求属于另一身份或企业">请返回原身份和企业核对，本次编号不会更换。</ConsoleState>;
 if(brokenIntent&&!key)return <ConsoleState kind="unavailable" title="原确认资料不可读，请保留原编号核对。"/>;
 return <ConsolePage title="平台上架资料" description="使用已保存的标准商品和真实店铺规则完善本地草稿。商品内容由内容智能体负责，平台发布另行授权。" breadcrumbs={[...listingBreadcrumbs,{label:"平台上架资料"}]}>
  <Card className="space-y-4 p-6"><h2 className="text-lg font-semibold">本次资料依据</h2>{base?<><p>当前企业 · {organization} · SHEIN 美国站</p><p>店铺 {base.input.storeId} · 本地草稿 v{base.revision} · 标准商品 v{base.effectiveVersion}</p><p className="break-all text-sm text-muted-foreground">记录 {recordId}</p></>:<p role="status">{loadError?failureText[loadError]??"草稿当前不可读。":"正在读取原草稿…"}</p>}
   {pending.error&&<p role="alert">{failureText.REQUEST_NOT_RETAINED}</p>}
   {key?<><p className="break-all">本次编号 {key}</p>
    {base&&intent&&!result&&<p className="break-all">{intent.prepare.candidateCategoryId?`查询候选类目规则 · 候选类目 ${intent.prepare.candidateCategoryId}`:"准备平台资料"} · 权限版本 {intent.prepare.expectedModeRevision} · {intent.prepare.template?`模板 ${intent.prepare.template.templateId} · v${intent.prepare.template.revision}`:"本次不使用模板"}</p>}
    <div className="flex flex-wrap gap-3">
     <Button variant="outline" disabled={busy} onClick={()=>void execute("read")}>核对原运行</Button>
     {!rulesPurpose&&<Button variant="outline" disabled={busy} onClick={()=>void execute("adoption")}>核对原保存结果</Button>}
     {mayRetry&&<Button variant="outline" disabled={busy} onClick={()=>void execute("start")}>重试原确认与请求</Button>}
    </div>
   </>:<><p>{mode.data?`${executionModeLabels[mode.data.mode]} · 权限版本 ${mode.data.revision}`:"正在读取当前权限模式…"}</p><label className="block space-y-2">本次用途<Select value={purpose} disabled={busy} onChange={e=>setPurpose(e.target.value as "materials-edit"|"category-rules")}><option value="materials-edit">准备平台资料</option><option value="category-rules">查询候选类目规则</option></Select></label>{purpose==="category-rules"&&<section className="space-y-2"><label className="block space-y-2">候选类目<Select value={candidateCategoryId} disabled={busy||categoryLoading||!config.ready} onChange={e=>setCandidateCategoryId(e.target.value)}><option value="">先选择一个候选类目</option>{categories.map(v=><option key={v.id} value={String(v.id)}>{v.name||String(v.id)}</option>)}</Select></label><p className="text-sm text-muted-foreground">只查询基础规则，不改变已保存资料；依赖具体属性取值的关联条件未评价。</p>{categoryLoading&&<p role="status">正在读取类目目录…</p>}{categoryError&&<p role="alert">{categoryError}</p>}</section>}
    <MaterialsTemplatePicker scope={scope} enabled={!!config.data?.canUse} busy={busy} selected={template} onSelect={setTemplate}/>
    <Button disabled={!mayGenerate||busy} onClick={()=>setConfirm(true)}>{purpose==="category-rules"?"查询候选类目规则":"准备平台资料"}</Button></>}
   {key&&!config.ready&&<p role="status">平台资料智能体当前不可用，只能核对原运行和保存结果。</p>}
   {!!config.error&&<p role="status">{configurationError(config.error)}</p>}{config.data?.capabilities.filter(c=>c.support==="REQUIRED"&&c.readiness!=="AVAILABLE").map(c=><p role="status" key={c.id}>{c.reason}</p>)}
   {brokenMutation&&<p role="alert">原写入请求资料不可读，请先核对原运行或保存结果。</p>}{error&&<p role="alert">{failureText[error]??"操作暂不可用，请用原编号核对。"}</p>}{busy&&<p role="status">正在处理原请求，请保留本次编号…</p>}
  </Card>
  {result&&<Card className="space-y-4 p-6"><h2 className="text-lg font-semibold">{rulesPurpose&&result.phase==="human_review_required"?(!result.stopReason&&result.ruleExplanation?"规则解释已生成，待核对":"规则解释未完成，请核对停止原因"):phaseText[result.phase]}</h2><p>{executionModeLabels[result.executionMode]} · 冻结权限版本 {result.modeRevision} · {result.templateSelection?`模板版本 ${result.templateSelection.revision}`:"未使用模板"}</p>{result.stopReason&&<p>停止原因：{result.stopReason}</p>}
   {rulesPurpose?<CandidateRulesPanel result={result}/>:<>{result.proposal&&result.after&&<MaterialDifferences result={result} saved={!!receipt}/>}<ImageAdvicePanel advice={result.imageAdvice}/></>}
   {!!result.unresolved.length&&<section><h3 className="font-semibold">需要补齐或核对</h3><ul className="list-inside list-disc">{result.unresolved.map((v,i)=><li key={i}>{v}</li>)}</ul></section>}
   {config.ready&&!rulesPurpose&&!receipt&&!retrying&&result.canRequestAdoption&&<><label className="flex items-start gap-2"><input type="checkbox" checked={human} disabled={busy||!!mutation||brokenIntent||brokenMutation} onChange={e=>setHuman(e.target.checked)}/>我已逐项核对建议与缺项，确认保存为本地草稿。</label><Button disabled={busy||brokenIntent||brokenMutation||!human&&!mutation} onClick={()=>void execute("adopt")}>{mutation?.action==="adopt"?"重试原保存请求":"确认保存本地草稿"}</Button></>}
   {result.executionMode==="read_only"&&<p>本次为只读模式，建议可查看，不能保存到平台草稿。</p>}
   {config.ready&&result.phase==="interrupted"&&result.canResume===true&&result.usageStatus==="observed"&&<>
    {retrying&&<p>{mayResume?(resumeInput?"请核对原意见后重试。":"请重新填写与原请求完全一致的核对意见。"):"请先核对原运行，确认原版本仍在等待继续。"}</p>}
    <label className="block">补充核对意见<Textarea value={resumeInput?.feedback??feedback} maxLength={512} onChange={e=>setFeedback(e.target.value)} disabled={busy||!!mutation||brokenMutation}/></label>
    <Button disabled={busy||!mayResume||!resumeInput&&!feedback.trim()} onClick={()=>void execute("resume")}>{retrying?"重试原继续请求":"按原编号继续"}</Button>
   </>}
   <p className="text-sm text-muted-foreground">
    {result.usageStatus==="observed"
     ? <>已观察 {result.tokens} tokens · 费用估算 {result.estimatedCostMicros/1000000} {result.currency}</>
     : "本次用量待核实，请保留原请求。"}
   </p>
  </Card>}
  {receipt&&<Card className="space-y-4 p-6"><h2 className="text-lg font-semibold">本地草稿已保存 · v{receipt.record.revision}</h2><p className="break-all">原 Listing Target 记录 {receipt.record.id}</p><p>{receipt.record.result.ready_for_upload?"当前本地资料校验完整；真实发布仍需另外授权。":"已保存待补全草稿，仍有实际缺项。"}</p><ul className="list-inside list-disc">{receipt.record.result.issues.map((v,i)=><li key={i}>{v.message}</li>)}</ul>{config.ready&&<Button asChild variant="outline"><Link href={`/workbench/listing/materials/${receipt.record.id}`}>使用已保存版本继续完善</Link></Button>}</Card>}
  {confirm&&base&&mode.data&&<MaterialsConfirmation organization={organization} base={base} mode={executionModeLabels[mode.data.mode]} template={template} candidate={purpose==="category-rules"?{id:candidateCategoryId,name:selectedCategory?.name??candidateCategoryId}:undefined} busy={busy} canConfirm={mayGenerate} onCancel={()=>setConfirm(false)} onConfirm={()=>void execute("start")}/>}
 </ConsolePage>;
}
function MaterialDifferences({result,saved}:{result:MaterialsRun;saved:boolean}){
 if(!result.before||!result.after)return null;
 const before=result.before.draft,after=result.after.draft;
 const rows:[string,unknown,unknown][]=[];
 if(result.proposal?.categoryId!==undefined)rows.push(["类目",before.product.category_id,after.product.category_id]);
 if(result.proposal?.brandCode!==undefined)rows.push(["品牌代码",before.product.brand_code??"未填写",after.product.brand_code]);
 if(result.proposal?.attributes!==undefined)rows.push(["商品属性",before.product.product_attribute_list,after.product.product_attribute_list]);
 if(result.proposal?.images!==undefined)rows.push(["已批准图片位置",before.images,after.images]);
 for(const item of result.proposal?.skcs??[]){
  const old=before.product.skc_list[item.index],next=after.product.skc_list[item.index];
  if(item.saleAttribute!==undefined)rows.push([`SKC ${item.index+1} 销售属性`,old?.sale_attribute,next?.sale_attribute]);
  for(const sku of item.skus??[]){const a=old?.sku_list[sku.index],b=next?.sku_list[sku.index],label=a?.supplier_sku??`SKU ${sku.index+1}`;
   if(sku.saleAttributes!==undefined)rows.push([`${label} 销售属性`,a?.sale_attribute_list,b?.sale_attribute_list]);
   if(sku.attributes!==undefined)rows.push([`${label} SKU 属性`,a?.sku_scope_attribute_list,b?.sku_scope_attribute_list]);
  }
 }
 return <section className="overflow-x-auto"><h3 className="mb-3 font-semibold">{saved?"已采用的建议差异":"建议差异 · 尚未保存"}</h3><table className="w-full text-left text-sm"><thead><tr><th>资料</th><th>原值</th><th>建议值</th></tr></thead><tbody>{rows.map(([label,old,next])=><tr key={label} className="border-t border-border"><th className="p-3">{label}</th><td className="max-w-md break-all p-3">{typeof old==="string"?old:JSON.stringify(old)}</td><td className="max-w-md break-all p-3">{typeof next==="string"?next:JSON.stringify(next)}</td></tr>)}</tbody></table></section>;
}
function templateValue(t:AgentTemplate){
 return `${t.templateId}:${t.version}`;
}

function MaterialsTemplatePicker({scope,enabled,busy,selected,onSelect}:{
 scope:SupplyScope;enabled:boolean;busy:boolean;selected?:AgentTemplate;onSelect:(template?:AgentTemplate)=>void;
}){
 const [cursors,setCursors]=useState<string[]>([]);
 const [retry,setRetry]=useState(0);
 const cursor=cursors.at(-1);
 const page=useConfigurationRead(scope,
  `${listingMaterialsAgentId}/templates?lifecycle=ACTIVE&pageSize=100${cursor?"&cursor="+encodeURIComponent(cursor):""}`,
  materialsTemplatesPageSchema,retry,enabled);
 const next=page.data?.nextCursor;
 const loading=enabled&&!page.data&&!page.error;
 const items=page.data?.items.filter(t=>t.lifecycle==="ACTIVE")??[];
 // Keep only this page and the explicit choice. A newer head on a return
 // visit must not change the version displayed or sent for confirmation.
 const choices=selected&&!items.some(t=>templateValue(t)===templateValue(selected))?[selected,...items]:items;
 return <div className="space-y-2">
  <label className="block space-y-2">本次模板
   <Select disabled={!enabled||busy||loading} value={selected?templateValue(selected):""}
    onChange={e=>onSelect(choices.find(t=>templateValue(t)===e.target.value))}>
    <option value="">本次不使用模板</option>
    {choices.map(t=><option key={templateValue(t)} value={templateValue(t)}>{t.name} · v{t.version}</option>)}
   </Select>
  </label>
  {loading&&<p role="status">正在读取模板…</p>}
  {!!page.error&&<p role="alert">模板读取失败。{configurationError(page.error)}</p>}
  {(cursor||next||!!page.error)&&<nav aria-label="模板分页" className="flex flex-wrap gap-2">
   {cursor&&<Button variant="outline" disabled={busy||loading} onClick={()=>setCursors(cursors.slice(0,-1))}>上一页模板</Button>}
   {next&&<Button variant="outline" disabled={busy} onClick={()=>setCursors([...cursors,next])}>下一页模板</Button>}
   {!!page.error&&<Button variant="outline" disabled={busy} onClick={()=>setRetry(n=>n+1)}>重试读取模板</Button>}
  </nav>}
 </div>;
}

function MaterialsConfirmation({organization,base,mode,template,candidate,busy,canConfirm,onCancel,onConfirm}:{organization:string;base:SupplyTarget;mode:string;template?:AgentTemplate;candidate?:{id:string;name:string};busy:boolean;canConfirm:boolean;onCancel:()=>void;onConfirm:()=>void}){
 const dialog=useRef<HTMLDialogElement>(null);
 useEffect(()=>{const current=dialog.current,previous=document.activeElement;current?.showModal();return()=>{current?.close();if(previous instanceof HTMLElement&&previous.isConnected)previous.focus()}},[]);
 return <dialog ref={dialog} className={styles.confirmation} aria-labelledby="materials-confirmation-title" onCancel={e=>{e.preventDefault();onCancel()}}><h2 id="materials-confirmation-title">{candidate?"确认查询候选类目规则":"确认准备平台资料"}</h2><p>当前企业 · {organization}</p><section className="mt-4 rounded-lg border border-border bg-secondary p-4"><p>原草稿 v{base.revision} · 标准商品 v{base.effectiveVersion} · SHEIN 美国站</p><p className="break-all">店铺 {base.input.storeId}</p>{candidate&&<p>候选类目 {candidate.name} · {candidate.id}</p>}<p>{template?`${template.name} · v${template.version}`:"本次不使用模板"}</p><p>{mode}</p></section><p className="mt-4">{candidate?"只查询并解释该类目的基础规则，不改变当前资料；具体属性取值的关联条件未评价。任何权限模式下，本次都不保存或发布。":"只生成平台资料建议。合格本地资料可按当前策略采用；有缺项或不确定的资料仍需人工核对。发布、改价和下架另行授权。"}</p><p>开始前会核对企业权限、模型和成员可用点数。</p><div className={styles.actions}><Button variant="outline" disabled={busy} onClick={onCancel}>取消</Button><Button disabled={busy||!canConfirm} onClick={onConfirm}>{candidate?"确认查询并解释":"确认生成建议"}</Button></div></dialog>;
}
