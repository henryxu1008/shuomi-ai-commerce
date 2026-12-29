"use client";

import {useCallback,useEffect,useLayoutEffect,useMemo,useRef,useState,useSyncExternalStore} from "react";
import Image from "next/image";
import {z} from "zod";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Select} from "@/components/ui/select";
import {AnalysisError,analysisRequest,requestAnalysisPreview,type AnalysisScope} from "@/lib/api/product-image-analysis";
import {analysisSourcesSchema,analysisResultSchema,analysisRecentSchema,type AnalysisSources,type AnalysisResult,type AnalysisRecent} from "@/lib/contracts/product-image-analysis";
import {formatMicropoints} from "@/lib/contracts/ai-points";
import {isAcquisitionUUID} from "@/lib/contracts/product-acquisition";
import {executionModeViewSchema} from "@/lib/contracts/execution-mode";
import {useConfigurationRead} from "../agents/agent-configuration-hooks";
import {ModelServicesLink} from "../account/model-services-link";
import {visionBillingText} from "../agents/execution-model-summary";

type Props={kind:AnalysisScope["kind"];contextId:string};
const pendingSchema=z.strictObject({key:z.string().refine(isAcquisitionUUID),uncertain:z.boolean(),followUp:z.enum(["confirm","read"]).optional()});
type Pending=z.infer<typeof pendingSchema>;
const changed="原请求已变化，请核实当前编号。";
const unavailable="无法保留原请求编号，请检查浏览器存储后再操作。";
const receiptEvent="product-image-analysis";
function readSlot(slot:string){
 try{return localStorage.getItem(slot)}catch{return "unavailable"}
}
function decode(raw:string|null){
 if(raw===null)return;
 try{return pendingSchema.parse(JSON.parse(raw))}catch{return}
}
const areas={subject:"主体",framing:"构图",background:"背景",clarity:"清晰度"};
const observationLabels={possible_issue:"可能有问题",no_obvious_issue:"未发现明显问题",unknown:"无法判断"};
const suggestionLabels={check:"人工核实",change_image:"考虑更换图片",open_image_workflow:"到原图片流程处理"};
const reasons:Record<string,string>={MODEL_NOT_READY:"请管理员检查企业图片理解模型的配置和使用权限。",AGENT_NOT_ENABLED:"商品图片智能体未启用。",RUN_PERMISSION_REQUIRED:"当前身份可查看，但没有运行权限。",CONFIGURATION_CHANGED:"图片、模型或配置已变化。原请求保留，请读取当前来源后重新准备。",REVISION_MISMATCH:"执行模式已变化，请重新读取并准备。",FORBIDDEN:"当前身份无权执行此操作。",NOT_FOUND:"暂未找到原请求，请保留编号继续核实。",OUTCOME_UNKNOWN:"结果尚未确认，请核实原请求，不要重新发起检查。"};
function definitePreparationRejection(action:string,error:unknown){
 if(action!=="prepare"||!(error instanceof AnalysisError))return false;
 const statuses:Record<string,number>={INVALID_REQUEST:400,INVALID_AGENT_REQUEST:400,FORBIDDEN:403,CONFIGURATION_CHANGED:409,AGENT_NOT_ENABLED:409,AGENT_DEFINITION_UNAVAILABLE:409,REVISION_MISMATCH:412,PRECONDITION_REQUIRED:428};
 return statuses[error.code]===error.status;
}

export function ProductImageAnalysisPanel(props:Props){
 const c=useWorkbenchContext(),userId=c.user?.id,organizationId=c.effectiveOrganization?.id;
 const permissions=c.permissions??[];
 if(!userId||!organizationId||c.isLoading||c.isSwitching||c.error||c.blockingError||c.selectionRequired||!permissions.includes("workbench.agent.use"))return null;
 const scope={userId,organizationId,...props};
 const storageKey=`product-image-analysis:${scope.userId}:${scope.organizationId}:${scope.kind}:${scope.contextId}`;
 if(c.imageAnalysisAvailable!==true)return <UnavailableAnalysis storageKey={storageKey}/>;
 return <ScopedAnalysis key={JSON.stringify([userId,organizationId,c.effectiveMemberId,c.roles,props,permissions])} scope={scope} storageKey={storageKey} canRun={permissions.includes("local_agent.write")}/>;
}

function readFailure(label:string,error:unknown){
 if(error instanceof AnalysisError){
  if(error.status===403)return "当前身份无权读取"+label+"。";
  if(error.code==="AGENT_CONFLICT")return label+"与当前商品资料无法核对，请先检查商品版本。";
 }
 return label+"暂不可读，不会自动执行检查。";
}

function useAnalysisSlot(storageKey:string,onExternalChange?:()=>void){
 const subscribe=useCallback((notify:()=>void)=>{
  function refresh(event:StorageEvent){
   if(event.key!==null&&event.key!==storageKey)return;
   onExternalChange?.();
   notify();
  }
  window.addEventListener("storage",refresh);
  window.addEventListener(receiptEvent,notify);
  return()=>{window.removeEventListener("storage",refresh);window.removeEventListener(receiptEvent,notify)};
 },[storageKey,onExternalChange]);
 return useSyncExternalStore(subscribe,()=>readSlot(storageKey),()=>null);
}

function UnavailableAnalysis({storageKey}:{storageKey:string}){
 const raw=useAnalysisSlot(storageKey);
 const pending=decode(raw);
 return <div className="space-y-2 text-sm text-muted-foreground">
  <p role="status">当前工作台暂不提供单图检查。</p>
  {pending?<><p className="break-all">原请求编号：{pending.key}</p><p>恢复后请先核实原请求，避免重复提交。</p></>:
   raw!==null&&<p role="alert">{unavailable}</p>}
 </div>;
}

function ScopedAnalysis({scope,storageKey,canRun}:{scope:AnalysisScope;storageKey:string;canRun:boolean}){
 const mode=useConfigurationRead(scope,"execution-modes/registered_agent/product.image.agent",executionModeViewSchema);
 const [receipt,setReceipt]=useState<{value:AnalysisResult;raw:string|null;history:boolean}>();
 const [error,setError]=useState("");
 const invalidate=useCallback(()=>{
   // A different tab can resolve the same key back to its original marker.
   // Its old preview is no longer a valid invitation to send.
   setReceipt(previous=>previous?.history?previous:undefined);
   setError("");
 },[]);
 const raw=useAnalysisSlot(storageKey,invalidate);
 const pending=decode(raw),invalid=raw!==null&&!pending;
 const blocked=invalid||!!pending?.uncertain||!!pending?.followUp;
 const [sourceRead,setSourceRead]=useState<AnalysisSources|string>();
 const [historyRead,setHistoryRead]=useState<AnalysisRecent|string>();
 const sources=typeof sourceRead==="string"?undefined:sourceRead;
 const recent=typeof historyRead==="string"?undefined:historyRead;
 const [sourceRetry,retrySources]=useState(0);
 const [historyRetry,retryHistory]=useState(0);
 const [older,setOlder]=useState<{cursor:string;items:AnalysisRecent["items"]}>();
 const result=receipt&&(receipt.history||receipt.value.requestKey===pending?.key)?receipt.value:undefined;
 const direct=result?.billingMode==="usage_only";
 const [selected,setSelected]=useState(""),[busy,setBusy]=useState(false),[nonce,setNonce]=useState(0);
 const [preview,setPreview]=useState<{key:string;digest:string;url:string}>(),[loadedPreview,setLoadedPreview]=useState(""),[previewFailed,setPreviewFailed]=useState("");
 const active=useRef(true),flight=useRef(false),controller=useRef<AbortController|null>(null);
 useLayoutEffect(()=>{active.current=true;return()=>{active.current=false;controller.current?.abort()}},[]);
 const {userId,organizationId,kind,contextId}=scope;
 const stableScope=useMemo(()=>({userId,organizationId,kind,contextId}),[userId,organizationId,kind,contextId]);
 useEffect(()=>{
  const abort=new AbortController();
  void analysisRequest(stableScope,"sources",analysisSourcesSchema,{signal:abort.signal})
   .then(value=>{if(!abort.signal.aborted)setSourceRead(value)})
   .catch(error=>{if(!abort.signal.aborted)setSourceRead(readFailure("图片来源",error))});
  return()=>abort.abort();
 },[stableScope,nonce,sourceRetry]);
 useEffect(()=>{
  const abort=new AbortController();
  void analysisRequest(stableScope,"recent",analysisRecentSchema,{signal:abort.signal,cursor:older?.cursor})
   .then(value=>{
    if(!abort.signal.aborted)setHistoryRead(older?{...value,items:[...older.items,...value.items]}:value);
   })
   .catch(error=>{if(!abort.signal.aborted)setHistoryRead(readFailure("检查历史",error))});
  return()=>abort.abort();
 },[stableScope,nonce,historyRetry,older]);
 const previewKey=!receipt?.history&&result?.status==="prepared"&&result.sendAvailable?result.requestKey:"";
 const previewDigest=result?.contentSha256??"";
 useEffect(()=>{
  if(!previewKey||!previewDigest)return;
  const abort=new AbortController();
  let url="";
  void requestAnalysisPreview(stableScope,previewKey,previewDigest,abort.signal).then(blob=>{
   if(abort.signal.aborted)return;
   url=URL.createObjectURL(blob);
   setPreview({key:previewKey,digest:previewDigest,url});
  }).catch(()=>{if(!abort.signal.aborted)setPreviewFailed(previewKey)});
  return()=>{abort.abort();if(url)URL.revokeObjectURL(url)};
 },[stableScope,previewKey,previewDigest]);
 const previewURL=preview?.key===previewKey&&preview.digest===previewDigest?preview.url:undefined;
 const selectedImage=sources?.choices.find(v=>`${v.kind}:${v.id}`===selected);
 const ready=canRun&&sources?.ready&&!!mode.data;
 const canConfirm=ready&&selectedImage&&result&&result.requestKey===pending?.key&&!pending.uncertain&&
  receipt?.raw===raw&&!receipt.history&&result.status==="prepared"&&result.sendAvailable&&
  sources.catalogVersion===result.catalogVersion&&sources.publicationId===result.publicationId&&
  selectedImage.kind===result.kind&&selectedImage.id===result.imageId&&
  !!previewURL&&loadedPreview===previewURL&&previewFailed!==previewKey;
 const latest=useRef({sources,selected,canConfirm,revision:mode.data?.revision});
 useLayoutEffect(()=>{latest.current={sources,selected,canConfirm,revision:mode.data?.revision}});
 async function run(action:"prepare"|"confirm"|"read",key?:string,history=false){
  if(flight.current)return;
  flight.current=true;setBusy(true);setError("");
  const abort=new AbortController();controller.current=abort;
  const alive=()=>active.current&&!abort.signal.aborted;
  let expected=raw;
  function current(){
   if(!alive())return false;
   if(readSlot(storageKey)===expected)return true;
   window.dispatchEvent(new Event(receiptEvent));
   setError(changed);
   return false;
  }
  function remember(marker:Pending){
   const next=JSON.stringify(marker);
   localStorage.setItem(storageKey,next);
   if(localStorage.getItem(storageKey)!==next)throw Error(unavailable);
   expected=next;
   window.dispatchEvent(new Event(receiptEvent));
  }
  async function execute(locked:boolean){
   if(!current())return;
   if(!history&&(invalid||action==="read"&&pending?.key!==key)){setError(invalid?unavailable:changed);return}
   const now=latest.current;
   if(action!=="read"&&(now.sources!==sources||now.selected!==selected||now.revision!==mode.data?.revision)){
    setError(reasons.CONFIGURATION_CHANGED);return;
   }
   let body:unknown;
   if(action==="prepare"){
    if(!ready||!mode.data||!selectedImage||blocked){setError(changed);return}
    key=crypto.randomUUID();
    remember({key,uncertain:true});
    body={version:"selected-image-v2",kind:selectedImage.kind,imageId:selectedImage.id,catalogVersion:sources.catalogVersion,publicationId:sources.publicationId,expectedModeRevision:mode.data.revision,...selectedImage.kind==="approved"?{inventoryDigest:sources.inventoryDigest}:{}};
   }else if(action==="confirm"){
    if(!canConfirm||!now.canConfirm){setError(changed);return}
    key=result.requestKey;
    remember({key,uncertain:true,followUp:"confirm"});
    const {preparationId,configurationDigest,selectionDigest,contentSha256,modelId}=result;
    body={version:"selected-image-v2",preparationId,configurationDigest,selectionDigest,contentSha256,modelId};
   }
   let value:AnalysisResult;
   try{
    value=await analysisRequest(scope,action,analysisResultSchema,{requestKey:key,body,signal:abort.signal});
   }catch(e){
    if(!current())return;
    const definite=definitePreparationRejection(action,e);
    if(definite&&key)remember({key,uncertain:false});
    const code=e instanceof AnalysisError&&(action==="read"||definite)?e.code:"OUTCOME_UNKNOWN";
    setError(reasons[code]??"当前操作未完成，请保留原请求并核实。");
    return;
   }
   if(!current())return;
   if(!history&&locked){
    // GET can observe the preparation before an earlier confirm reaches Claim.
    // Only an explicit same-key send is safe until the Run reaches a terminal result.
    if(action==="read"&&value.status==="prepared"&&pending?.followUp==="read"){
     setError(reasons.OUTCOME_UNKNOWN);
     return;
    }
    const confirming=value.status==="prepared"&&(action==="confirm"||action==="read"&&pending?.followUp==="confirm");
    const followUp=value.status==="unknown"?"read":confirming?"confirm":undefined;
    remember({key:value.requestKey,uncertain:value.status==="unknown",followUp});
   }
   setReceipt({value,raw:expected,history});
   if(!history&&action==="read"&&value.status==="prepared"&&sources?.catalogVersion===value.catalogVersion&&sources.publicationId===value.publicationId&&sources.choices.some(v=>v.kind===value.kind&&v.id===value.imageId))setSelected(`${value.kind}:${value.imageId}`);
   if(value.status==="unknown")setError(reasons.OUTCOME_UNKNOWN);
   if(action==="confirm"||action==="read"){
    setSourceRead(undefined);
    setHistoryRead(undefined);
    setOlder(undefined);
    setNonce(v=>v+1);
   }
  }
  try{
   if(history||!navigator.locks&&action==="read")await execute(false);
   else if(!navigator.locks)setError("请在支持安全跨页操作的浏览器中提交图片检查。");
   else await navigator.locks.request(storageKey,{ifAvailable:true},async lock=>{
    if(!alive())return;
    if(!lock){setError("另一页面正在处理本次检查，请稍后核实原请求。");return}
    await execute(true);
   });
  }catch{if(alive())setError(unavailable)}
  finally{flight.current=false;if(alive())setBusy(false)}
 }
 return <Card className="space-y-4 p-4" aria-label="单图只读检查">
  <div><h3 className="font-semibold">单图只读检查</h3><p className="text-sm text-muted-foreground">默认使用企业图片理解模型检查图片的主体、构图、背景与清晰度。检查不会修改资料、生成或批准图片。</p></div>
  {typeof sourceRead==="string"?<div>
   <p role="alert">{sourceRead}</p>
   <Button variant="outline" disabled={busy} onClick={()=>{setSourceRead(undefined);retrySources(v=>v+1)}}>重新读取图片来源</Button>
  </div>:!sources?<p role="status">正在读取图片来源</p>:<>
   {!sources.ready&&<p role="status">{sources.reason==="MODEL_NOT_READY"?"当前企业的图片分析模型还需检查配置。":reasons[sources.reason]??"当前无法分析图片。"}</p>}
   {!sources.ready&&sources.reason==="MODEL_NOT_READY"&&<ModelServicesLink category="multimodal"/>}
   {sources.ready&&!mode.data&&<p role="status">正在核实原智能体执行模式；核实前不会发送图片。</p>}
   {sources.inventoryStatus!=="READY"&&<p className="text-sm text-muted-foreground">批准素材{sources.inventoryStatus==="NOT_READY"?"尚未准备好":"状态未知"}；已有来源图仍按自身准入检查。</p>}
   <label className="block space-y-2"><span>待检查图片</span><Select value={selected} disabled={busy||blocked} onChange={e=>{setSelected(e.target.value);setReceipt(undefined)}}><option value="">选择一张已有图片</option>{sources.choices.map(v=><option key={`${v.kind}:${v.id}`} value={`${v.kind}:${v.id}`}>{v.kind==="source"?"来源图":"批准素材"} · {v.id}</option>)}</Select></label>
   {selectedImage&&!previewKey&&<Image src={selectedImage.url} alt="待检查的已有图片" width={160} height={160} unoptimized className="max-h-40 object-contain"/>}
   <Button disabled={!ready||!selectedImage||busy||blocked} onClick={()=>void run("prepare")}>核对所选图片</Button>
  </>}
  {(invalid||error)&&<p role="alert">{invalid?unavailable:error}</p>}
  {pending?.followUp==="confirm"&&!pending.uncertain&&<p role="status">尚未确认是否已发送。请继续核实，或核对图片后用原编号发送，可能产生费用。</p>}
  {pending&&<div className="space-y-2 text-sm"><p className="break-all">原请求编号：{pending.key}</p><Button variant="outline" disabled={busy} onClick={()=>void run("read",pending.key)}>核实原请求</Button></div>}
  {result&&<section className="space-y-3" aria-label="原检查结果">
   <p className="break-all">{result.kind==="source"?"来源图":"批准素材"} {result.imageId} · 商品版本 {result.catalogVersion} · {result.width}×{result.height}</p>
   <p>模型 {result.modelId}{!direct&&result.status!=="completed"&&result.actualMicropoints!==""?` · 实际 ${formatMicropoints(result.actualMicropoints)} 点`:""}</p>
   <p className="text-sm text-muted-foreground">{visionBillingText(result.billingMode)}</p>
   {result.status==="prepared"?result.sendAvailable?<>{previewURL?<Image src={previewURL} alt="即将发送给模型的图片" width={160} height={160} unoptimized className="max-h-40 object-contain" onLoad={()=>setLoadedPreview(previewURL)} onError={()=>setPreviewFailed(previewKey)}/>:null}
    {previewFailed===previewKey?<p role="status">无法核对这张图片，请重新核对后再发送。</p>:null}
    <Button disabled={!canConfirm||busy} onClick={()=>void run("confirm")}>发送所选图片并检查</Button></>:<p>这次准备已失效，请重新核对图片。</p>:result.status==="unknown"?
    <p role="status">{direct?"结果尚未确认，请核实原请求。费用以服务商账单为准。":"结果尚未确认；保留原请求和原占用，仅查询原结果。"}</p>:result.status==="not_sent"?
    <p>已确认未发送，实际用量为零。原请求不会自动重试。</p>:result.status==="failed"?
    <p>{direct?"检查未完成，费用以服务商账单为准。原请求不会自动重试。":"检查未完成可展示结果；已确认用量仍按原账本结算，不自动重试。"}</p>:<>
    <h4 className="font-medium">只读建议</h4>
    {result.opinion?.observations.map((v,i)=><p key={`o${i}`}>{areas[v.area]} · {observationLabels[v.status]}：{v.reason}</p>)}
    {result.opinion?.suggestions.map((v,i)=><p key={`s${i}`}>{areas[v.area]} · {suggestionLabels[v.action]}：{v.reason}</p>)}
    {result.opinion?.unknowns.map((v,i)=><p key={`u${i}`}>{v}</p>)}
    {!direct&&result.actualMicropoints!==""?<details className="text-xs text-muted-foreground"><summary>查看原检查用量记录</summary><p>实际 {formatMicropoints(result.actualMicropoints)} 点</p></details>:null}
   </>}
  </section>}
  <section className="space-y-2" aria-label="图片检查历史">
   <h4 className="font-medium">图片检查历史</h4>
   {typeof historyRead==="string"?<div>
    <p role="alert">{historyRead}</p>
    <Button variant="outline" disabled={busy} onClick={()=>{setHistoryRead(undefined);setOlder(undefined);retryHistory(v=>v+1)}}>重新读取检查历史</Button>
   </div>:!recent?<p role="status">正在读取检查历史</p>:<>
    {recent.items.map(v=><Button key={v.requestKey} variant="outline" disabled={busy} onClick={()=>void run("read",v.requestKey,true)}>查看原检查 · {v.requestKey}</Button>)}
    {!recent.items.length&&<p className="text-sm text-muted-foreground">当前商品暂无已开始的检查。</p>}
    {recent.nextCursor&&<Button variant="outline" disabled={busy} onClick={()=>{
     setHistoryRead(undefined);
     setOlder({cursor:recent.nextCursor,items:recent.items});
    }}>更早记录</Button>}
   </>}
  </section>
 </Card>;
}
