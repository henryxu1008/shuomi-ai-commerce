"use client";

import {useEffect,useId,useLayoutEffect,useRef,useState} from "react";
import {TestTube2} from "lucide-react";
import {Button} from "@/components/ui/button";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {abilityLabels as mediaLabels,imageSpendStopped} from "@/lib/contracts/model-abilities";
import {miniKey} from "@/lib/contracts/platform-fixed-mini";
import {routeFact} from "@/lib/contracts/model-route-pricing";
import {textTestReply,type TextTestResult,type TestAbility} from "@/lib/contracts/platform-text-test";
import {rememberPlatformTest,testUsage} from "./platform-test-usage";
import {miniReasons,useStoredTestKey} from "./platform-fixed-mini-test";
import css from "./platform-provider-detail.module.css";
const abilityLabels={...mediaLabels,"commerce-action-v1":"经营动作协议","commerce-action-v2":"经营动作协议"} as const;

const causes:Partial<Record<NonNullable<TextTestResult["reason"]>,string>>={
 ...miniReasons,
 "already-verified":"该项仍有效，已跳过。",
 probe_authentication:"服务商未接受密钥，请核对账号。",
 probe_permission:"密钥无权使用这个型号。",
 probe_rate_limit:"服务商限制了请求频率，请稍后再试。",
 probe_quota:"服务商账号可用额度不足。",
 probe_invalid_request:"服务商不接受测试参数。",
 probe_provider_error:"服务商暂时无法响应。",
 probe_usage_unverified:"暂时不能确认用量。",
 probe_reply_unverified:"没有收到正常的文字回复。",
 probe_truncated:"回复达到长度限制，未能完整返回。",
 "unsupported-protocol":"该账号的接口暂不支持文字测试。",
 "account-changed":"账号或型号已变化，请刷新后再试。",
 "not-configured":"此账号尚未启用文本测试。",
 "price-missing":"官方价目表中未找到适用的价格，请核对型号。",
 "price-unavailable":"暂时无法获取官方价格，请稍后再试。",
 "price-expired":"测试报价已失效，请重新测试。",
 "over-limit":"预计费用或用量超过测试上限。",
 "image-spend-stopped":imageSpendStopped,
 probe_image_budget_exceeded:"实际费用超出预留，已暂停该账号的图片调用。",
 "not-recorded":"暂未查到原请求的记录。",
 "test-budget-exhausted":"一分钟内的测试额度已用完，请稍后再试。",
 "prior-test-awaits-verification":"同一服务商仍有测试待核实，暂时无法发起新测试。",
};
const pending="结果待核实，请查看原测试结果，不会重复发送。";
const changed="账号或型号已变化，未发送。请刷新页面。";
// A successful association can advance the model revision before the
// browser gets the receipt. An older slot permits only a GET for its UUID.
function pendingVersion(identity:string){
 const prefix=identity.slice(0,-1)+",";
 for(let i=0;i<localStorage.length;i++){
  const slot=localStorage.key(i);
  if(!slot?.startsWith(prefix))continue;
  const version=JSON.parse(slot).at(-1);
  if(routeFact.safeParse(version).success&&slot===prefix+JSON.stringify(version)+"]")return version as string;
 }
 return null;
}
const priceNotice={
 automatic:"已关联自动参考价。",
 manual:"已保留手动参考价。",
 draft:"已保存参考价草稿，暂不用于企业扣点。",
 pending:"测试完成时参考价尚未关联，可手动补充。",
};
function describe(result:TextTestResult,platform=false){
 const mediaCauses={
  "unsupported-protocol":"该账号的接口暂不支持此项测试。","not-configured":"此账号尚未启用此项测试。",
  probe_reply_unverified:(result.ability==="commerce-action-v1"||result.ability==="commerce-action-v2")?"回复未满足严格经营动作协议。":result.ability==="vision"?"未能正确识别测试图。":"未收到可确认的图片。",
 };
 const cause=result.reason&&({...causes,...(result.ability?mediaCauses:{})})[result.reason];
 if(result.status==="unknown")return (cause??"")+pending;
 if(result.status==="unavailable")return (cause??"当前测试条件不满足。")+"未发送。";
 const detail=[result.latencyMs!==undefined?`${result.latencyMs} 毫秒`:"",
  testUsage(result,platform||result.status==="failed")].filter(Boolean).join(" · ");
 const outcome=result.status==="verified"?(result.ability?"测试成功，"+abilityLabels[result.ability]+"已通过。":result.response?"测试成功，模型回复 OK。":"测试成功，已收到文字回复。"):
  "测试失败，"+(cause??"服务商未能完成测试。");
 return outcome+detail;
}
function NewTest({after,notice,terms,disabled,start}:{after:string;notice:string;terms:string;disabled:boolean;start:()=>void}){
 const details=useId(),until=Date.parse(after);
 const [ready,setReady]=useState(()=>Date.now()>=until);
 useEffect(()=>{
  if(ready)return;
  // Reaching the deadline can only enable the button. The server checks the budget again.
  const timer=window.setTimeout(()=>setReady(true),Math.max(0,until-Date.now()+1));
  return ()=>window.clearTimeout(timer);
 },[ready,until]);
 return <>
  <span id={details} role="status">{notice}
   {!ready&&new Date(Math.ceil(until/1000)*1000).toLocaleTimeString("zh-CN",{hour12:false})+" 后可重新测试。"}
   {terms}</span>
  <Button type="button" size="sm" variant="outline" className="justify-self-start" aria-describedby={details}
   disabled={disabled||!ready} onClick={event=>{if(event.detail<2)start()}}>测试模型</Button>
 </>;
}
export type TestStep={ability?:TestAbility;verified?:boolean;terms:string;unavailable?:string};
type Props={
 owner?:"enterprise"|"platform";scope:ModelRouteScope;member:string;connectionId:string;revision:string;
 model:string;modelVersion:string;disabled:boolean;automaticPriceOnly?:boolean;onVerified:()=>Promise<boolean>;
 onBusyChange?:(busy:boolean)=>void;
 steps:readonly TestStep[];
};
type Target=Pick<Props,"scope"|"member"|"connectionId"|"revision"|"model">&{owner:"platform"|"enterprise"};
type Stored={ability?:TestAbility;slot:string;version:string;key:string};
type Retry=Stored&{after:string;notice:string};
type Feedback={message:string;price?:string};
type Outcome=Feedback&{refresh?:boolean;stop?:boolean;retry?:Retry;nextVersion?:string};

function identity(target:Target,ability?:TestAbility){
 const {owner,scope,member,connectionId,revision,model}=target;
 return JSON.stringify([owner+"-"+(ability??"text")+"-test",scope.organizationId,scope.userId,member,connectionId,revision,model]);
}
function slotFor(id:string,version:string){
 return id.slice(0,-1)+","+JSON.stringify(version)+"]";
}
function receipt(target:Target,abilities:readonly (TestAbility|undefined)[]):Stored|null{
 for(const ability of abilities){
  const id=identity(target,ability),version=pendingVersion(id);
  if(version===null)continue;
  const slot=slotFor(id,version),key=localStorage.getItem(slot);
  if(!key||!miniKey.safeParse(key).success)throw new DOMException();
  return {ability,slot,version,key};
 }
 return null;
}
const otherPage="另一页面已更新测试，请查看最新结果。";
type Attempt={
 target:Target;ability?:TestAbility;modelVersion:string;signal:AbortSignal;location:string;
 stored:Stored|null;querying:boolean;unchanged:()=>boolean;automaticPriceOnly?:boolean;
};
// One quote, one UUID and at most one dispatch. A receipt read never returns a
// continuation, including when it recovers a lost, successful response.
async function attempt({target,ability,modelVersion,signal,location,stored,querying,unchanged,automaticPriceOnly}:Attempt):Promise<Outcome>{
 const {scope,member,connectionId,revision,model,owner}=target;
 const path=(owner==="enterprise"?"/managed-channels/":"/platform-channels/")+connectionId+"/text-test";
 const historyOnly=ability==="commerce-action-v1";
 const id=identity(target,ability);
 const expectedVersion=querying&&stored?stored.version:modelVersion;
 const requestSlot=slotFor(id,expectedVersion);
 const headers={"X-Expected-Member-ID":member};
 const read=(params:{requestKey:string}|{offerKey:string})=>modelRouteRequest(scope,path+"?"+new URLSearchParams({model,...params,...(ability?{ability}:{})}),textTestReply,{headers,signal});
 function validate(reply:Awaited<ReturnType<typeof read>>,key?:string,posted=false){
  const r=reply.result;
  signal.throwIfAborted();
  if(reply.actorId!==scope.userId||reply.organizationId!==scope.organizationId||reply.memberId!==member||
     r.ability!==ability||reply.requestKey!==key||r.connectionId!==connectionId||r.model!==model||r.credentialRevision!==revision||
     owner==="enterprise"&&r.enterprisePrice||!posted&&r.nextModelVersion||
     (!posted||r.status!=="unavailable"||r.reason==="already-verified")&&r.modelVersion!==expectedVersion||
     (key?r.status==="ready":r.status!=="ready"&&r.status!=="unavailable"))
   throw new ModelRouteError("CONFLICT");
  return r;
 }
 let attempted=querying;
 try{
  return await navigator.locks.request(id,{ifAvailable:true},async (lock):Promise<Outcome>=>{
   signal.throwIfAborted();
   if(!lock)return {message:"另一页面正在测试，请稍后查看。",stop:true};
   if(!unchanged())return {message:otherPage,stop:true};
   const key=querying&&stored?miniKey.parse(stored.key):crypto.randomUUID();
   if(!querying&&key===stored?.key)throw new DOMException();
   function finish(result:TextTestResult,recovered=false):Outcome{
    const skipped=result.reason==="already-verified";
    if(owner==="platform"&&!skipped)rememberPlatformTest(scope,member,key,result);
    const matches=localStorage.getItem(requestSlot)===key;
    if(matches&&!result.newTestAfter&&["verified","failed","unavailable"].includes(result.status))
     localStorage.removeItem(requestSlot);
    if(result.modelVersion!==expectedVersion)return {message:changed,stop:true,refresh:true};
    const retry=result.newTestAfter?{ability,slot:requestSlot,key,version:expectedVersion,after:result.newTestAfter,
     notice:result.status==="failed"?describe(result)+"原测试会短时预留额度。":
      (result.reason==="probe_provider_error"?causes.probe_provider_error??"": "")+"上次测试的用量未核实。"}:undefined;
    const price=automaticPriceOnly&&result.enterprisePrice==="pending"?"测试完成时参考价尚未关联，无需重复测试。":
     result.enterprisePrice?priceNotice[result.enterprisePrice]:undefined;
    return {message:historyOnly?"原经营动作测试："+describe(result):retry?"":describe(result,owner==="platform"),price,retry,
     refresh:result.status==="verified"||skipped||!!ability,
     stop:recovered||!matches||!!retry||result.status==="unknown"||result.reason==="probe_image_budget_exceeded"||
      result.reason==="image-spend-stopped"||result.reason==="account-changed"||result.reason==="prior-test-awaits-verification",
     nextVersion:!recovered?result.nextModelVersion:undefined};
   }
   const recover=async()=>finish(validate(await read({requestKey:key}),key),true);
   if(querying)return recover();
   if(historyOnly)return {message:changed,stop:true};
   const quote=validate(await read({offerKey:key}));
   if(!quote.offer)return {message:describe(quote),refresh:quote.reason==="already-verified"||quote.reason==="image-spend-stopped",
    stop:quote.reason==="account-changed"||quote.reason==="image-spend-stopped"||quote.reason==="prior-test-awaits-verification"};
   const {id:offerId,quoteToken,quoteExpires}=quote.offer;
   if(location!==window.location.href)return {message:"页面已切换，未发送。",stop:true};
   if(Date.parse(quoteExpires)<=Date.now())return {message:"报价已过期，未发送。请重新测试。",stop:true};
   if(!unchanged()||requestSlot!==stored?.slot&&localStorage.getItem(requestSlot)!==null)return {message:otherPage,stop:true};
   localStorage.setItem(requestSlot,key);
   if(localStorage.getItem(requestSlot)!==key)throw new DOMException();
   if(stored&&requestSlot!==stored.slot)localStorage.removeItem(stored.slot);
   attempted=true;
   try{
    const reply=await modelRouteRequest(scope,path,textTestReply,{method:"POST",signal,
     headers:{...headers,"Content-Type":"application/json","Idempotency-Key":key},
     body:JSON.stringify({model,ability,credentialRevision:revision,modelVersion,expectedMemberId:member,offerId,quoteToken})});
    return finish(validate(reply,key,true));
   }catch(error){
    if(signal.aborted||error instanceof ModelRouteError&&error.status<500)throw error;
    return recover();
   }
  });
 }catch(error){
  const code=error instanceof ModelRouteError?error.code:"";
  return {stop:true,message:code==="FORBIDDEN"?"当前账号没有测试权限。":code==="AUTHENTICATION_REQUIRED"?"请重新登录。":
   attempted?pending:code==="CONFLICT"||code==="ORGANIZATION_CONTEXT_CHANGED"||code==="IDENTITY_CONTEXT_CHANGED"?changed:
   error instanceof DOMException?"无法保存测试编号，未发送。请允许浏览器保存数据。":"无法核对测试条件，未发送。请稍后再试。"};
 }
}

function stepName(ability?:TestAbility){
 return ability?abilityLabels[ability]:"文字回复";
}
function distinctSteps(props:Props){
 const plan=props.steps;
 return plan.filter((step,i)=>plan.findIndex(other=>step.ability===other.ability)===i);
}

export function PlatformTextTest(props:Props){
 const target={...props,owner:props.owner??"platform"};
 // A first price association can advance the model version. Preserve the
 // original receipt across that refresh, never across accounts or identities.
 return <ModelTest key={identity(target)} {...target}/>;
}
function ModelTest(props:Props&Target){
 const {owner,disabled,modelVersion,automaticPriceOnly,onVerified,onBusyChange}=props;
 const steps:TestStep[]=distinctSteps(props);
 // Price sheets can drop a capability while its receipt is unresolved.
 // Recover against the account, never just this render's paid checks.
 const abilities:(TestAbility|undefined)[]=owner==="enterprise"?["commerce-action-v1","commerce-action-v2"]:["commerce-action-v2"];
 abilities.push(undefined,"vision","generation","editing");
 const snapshot=()=>{
  const found=receipt(props,abilities);
  return found?JSON.stringify(found):null;
 };
 const raw=useStoredTestKey(identity(props),snapshot);
 const stored:Stored|null=raw?JSON.parse(raw):null;
 const historyOnly=stored?.ability==="commerce-action-v1";
 const currentStep=steps.find(step=>step.ability===stored?.ability);
 const [previous,setPrevious]=useState<Retry>();
 const retry=previous&&previous.slot===stored?.slot&&previous.key===stored?.key?previous:undefined;
 const [feedback,setFeedback]=useState<Feedback[]>([]);
 const [busy,setBusy]=useState(false);
 useLayoutEffect(()=>{
  if(!busy||!onBusyChange)return;
  onBusyChange(true);
  return ()=>onBusyChange(false);
 },[busy,onBusyChange]);
 const active=useRef<AbortController|null>(null),description=useId();
 const planKey=JSON.stringify(steps);
 useLayoutEffect(()=>()=>active.current?.abort(),[disabled,planKey,modelVersion]);
 const eligible=steps.filter(step=>!step.verified&&!step.unavailable&&step.ability!=="commerce-action-v1");
 const details=eligible.map(step=>stepName(step.ability)+" · "+step.terms).join(" ");
 const allPassed=!!steps.length&&steps.every(step=>step.verified);
 const blocked=disabled||busy||raw===""||!stored&&!eligible.length;

 async function test(fresh=false){
  if(active.current||blocked||fresh&&(!retry||historyOnly||!currentStep||currentStep.verified||currentStep.unavailable||Date.parse(retry.after)>Date.now()))return;
  const querying=!!stored&&!fresh;
  if(!navigator.locks){setFeedback([{message:"请在支持安全连接的浏览器中使用测试。"}]);return}
  const controller=new AbortController(),signal=controller.signal,location=window.location.href;
  active.current=controller;
  setBusy(true);setFeedback([]);
  // A receipt-only click must not also initiate paid work. A cooled-down
  // retry authorizes only the previously shown item, under a fresh key.
  const work=stored?[{ability:stored.ability}]:eligible;
  const reports:Feedback[]=[];
  let version=modelVersion,refresh=false;
  try{
   for(const [i,{ability}] of work.entries()){
    if(signal.aborted)break;
    if(window.location.href!==location){reports.push({message:"页面已切换，未发送。"});break}
    const result=await attempt({target:props,ability,modelVersion:version,signal,location,stored,querying,
     unchanged:()=>snapshot()===raw,automaticPriceOnly});
    if(signal.aborted)break;
    const prefix=steps.length>1&&!historyOnly?stepName(ability)+" · ":"";
    reports.push({message:result.message?prefix+result.message:"",price:result.price});
    if(result.retry||querying||!stored)setPrevious(result.retry);
    refresh||=!!result.refresh;
    version=result.nextVersion??version;
    if(result.stop){
     const remaining=work.slice(i+1).map(item=>stepName(item.ability));
     if(remaining.length)reports.push({message:remaining.join("、")+"未发送，请先核对本次结果。"});
     break;
    }
    setFeedback([...reports]);
   }
   if(signal.aborted)return;
   setFeedback([...reports]);
   if(refresh){
    // Refresh only after the sequence. Its own inventory invalidation can
    // disable or remount the control, and must never trigger receipt recovery.
    let ok=false;
    try{ok=await onVerified()}catch{/* Report refresh failures separately from the paid request. */}
    if(!ok)setFeedback(items=>[...items,{message:owner==="enterprise"?"暂时无法确认选用资格，请刷新页面查看。":"暂时无法确认当前参考价，请刷新页面查看。"}]);
   }
  }finally{
   active.current=null;
   setBusy(false);
  }
 }
 if(!steps.length&&!stored&&!feedback.length)return null;
 const readLabel=historyOnly?"查看原经营动作测试结果":"查看测试结果";
 const bill=owner==="enterprise"?"企业直接向服务商付费，不扣企业点数。":"平台承担测试费用，不扣企业点数。";
 return <>
  {(!!steps.length||!!stored)&&<Button size="sm" variant="outline" type="button" disabled={blocked} aria-describedby={description}
   onClick={event=>{if(event.detail<2)void test()}}>
   <TestTube2 size={15} aria-hidden/>{busy?"处理中…":stored?readLabel:"测试模型"}
  </Button>}
  <div className={css.modelTestStatus} id={description}>
   {raw===""?<span>请允许浏览器保存测试编号。</span>:stored?<span>只查询原测试，不会重复发送。</span>:<>
    {allPassed?<span>适用能力已全部通过，无需重复测试。</span>:<>
     {eligible.length>0&&<span>{bill}仅测试缺少有效结果的项目，按项计费，沿用原单次和每分钟限额。</span>}
     {details&&<span>{details}</span>}
     {steps.map(step=>step.unavailable?<span key={stepName(step.ability)}>{stepName(step.ability)} · {step.unavailable}</span>:null)}
    </>}
   </>}
   {feedback.map(({message,price},i)=><span key={i} role="status">{message}{price&&<span>{price}</span>}</span>)}
   {busy&&!feedback.length&&<span role="status">请稍候…</span>}
   {retry&&!historyOnly&&(!currentStep||currentStep.verified)&&<span role="status">{retry.notice}</span>}
   {retry&&!historyOnly&&currentStep&&!currentStep.verified&&<>
    {currentStep.unavailable&&<span>{currentStep.unavailable}</span>}
    <NewTest key={retry.after} after={retry.after} notice={retry.notice}
     terms={bill+stepName(retry.ability)+" · "+currentStep.terms}
     disabled={!!currentStep.unavailable||blocked} start={()=>void test(true)}/>
   </>}
  </div>
 </>;
}
