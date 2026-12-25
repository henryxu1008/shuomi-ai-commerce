"use client";

import {useEffect,useId,useLayoutEffect,useRef,useState} from "react";
import {TestTube2} from "lucide-react";
import {Button} from "@/components/ui/button";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {abilityLabels as mediaLabels,imageSpendStopped} from "@/lib/contracts/model-abilities";
import {miniKey} from "@/lib/contracts/platform-fixed-mini";
import {routeFact} from "@/lib/contracts/model-route-pricing";
import {textTestReply,type TextTestResult,type TestAbility} from "@/lib/contracts/platform-text-test";
import {miniReasons,useStoredTestKey} from "./platform-fixed-mini-test";
import css from "./platform-provider-detail.module.css";
const abilityLabels={...mediaLabels,"commerce-action-v1":"经营动作协议","commerce-action-v2":"经营动作协议"} as const;

const causes:Partial<Record<NonNullable<TextTestResult["reason"]>,string>>={
 ...miniReasons,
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
 pending:"参考价尚未就绪，可手动补充。",
};
function describe(result:TextTestResult){
 const mediaCauses={
  "unsupported-protocol":"该账号的接口暂不支持此项测试。","not-configured":"此账号尚未启用此项测试。",
  probe_reply_unverified:(result.ability==="commerce-action-v1"||result.ability==="commerce-action-v2")?"回复未满足严格经营动作协议。":result.ability==="vision"?"未能正确识别测试图。":"未收到可确认的图片。",
 };
 const cause=result.reason&&({...causes,...(result.ability?mediaCauses:{})})[result.reason];
 if(result.status==="unknown")return (cause??"")+pending;
 if(result.status==="unavailable")return (cause??"当前测试条件不满足。")+"未发送。";
 const detail=[result.latencyMs!==undefined?`${result.latencyMs} 毫秒`:"",
  result.images?`已生成 ${result.images} 张图片`:"",
  result.usage?`输入 ${result.usage.input}、输出 ${result.usage.output} token`:"",
  result.status==="failed"&&result.costMicros!==undefined&&result.currency?`参考费 ${result.currency==="CNY"?"¥":"US$"}${(result.costMicros/1e6).toFixed(6)}`:""].filter(Boolean).join(" · ");
 const outcome=result.status==="verified"?(result.ability?"测试成功，"+abilityLabels[result.ability]+"已通过。":result.response?"测试成功，模型回复 OK。":"测试成功，已收到文字回复。"):
  "测试失败，"+(cause??"服务商未能完成测试。");
 return outcome+detail;
}
function NewTest({after,notice,ability,terms,disabled,start}:{after:string;notice:string;ability?:TestAbility;terms:string;disabled:boolean;start:()=>void}){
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
   disabled={disabled||!ready} onClick={event=>{if(event.detail<2)start()}}>重新测试{ability&&abilityLabels[ability]}</Button>
 </>;
}
type Props={
 owner?:"enterprise"|"platform";ability?:TestAbility;
 scope:ModelRouteScope;member:string;connectionId:string;revision:string;model:string;modelVersion:string;
 disabled:boolean;unavailable?:string;terms:string;automaticPriceOnly?:boolean;preferPriorCommerceHistory?:boolean;onVerified:()=>Promise<boolean>;
};
export function PlatformTextTest({scope,member,connectionId,revision,model,modelVersion,disabled,unavailable,terms,automaticPriceOnly,preferPriorCommerceHistory,onVerified,owner="platform",ability:requestedAbility}:Props){
 const description=useId(),active=useRef<AbortController|null>(null);
 const [busy,setBusy]=useState(false),[message,setMessage]=useState("");
 const [priceMessage,setPriceMessage]=useState("");
 // Upgrade the one existing test entry without abandoning receipt-only
 // v1 keys saved before the protocol upgrade (including previous model versions).
 const priorIdentity=JSON.stringify([owner+"-commerce-action-v1-test",scope.organizationId,scope.userId,member,connectionId,revision,model]);
 const priorVersion=useStoredTestKey(priorIdentity,id=>preferPriorCommerceHistory?pendingVersion(id):null);
 const historyOnly=preferPriorCommerceHistory&&priorVersion!==null;
 const ability=historyOnly?"commerce-action-v1":requestedAbility;
 const target=[owner+"-"+(ability??"text")+"-test",scope.organizationId,scope.userId,member,connectionId,revision,model];
 const identity=JSON.stringify(target);
 const original=useStoredTestKey(identity,pendingVersion);
 const slot=JSON.stringify([...target,original??modelVersion]);
 const stored=useStoredTestKey(slot);
 const [previous,setPrevious]=useState<{key:string;slot:string;after:string;notice:string}|null>(null);
 const retry=previous?.slot===slot&&previous.key===stored?previous:undefined;
 // A pending image test is a receipt lookup only. A missing quote prevents
 // a fresh dispatch but must not strand an existing, possibly billed request.
 const blocked=ability&&stored?undefined:unavailable;
 const path=(owner==="enterprise"?"/managed-channels/":"/platform-channels/")+connectionId+"/text-test";
 useLayoutEffect(()=>()=>{active.current?.abort()},[disabled,unavailable,identity,modelVersion]);
 async function test(fresh=false){
  if(active.current||blocked||disabled||original===""||stored===""||historyOnly&&(fresh||!stored))return;
  if(fresh&&(unavailable||!retry||Date.parse(retry.after)>Date.now()))return;
  const querying=stored!==null&&!fresh;
  const expectedVersion=querying?(original??modelVersion):modelVersion;
  const requestSlot=JSON.stringify([...target,expectedVersion]);
  if(!navigator.locks){setMessage("请在支持安全连接的浏览器中使用测试。");return}
  const controller=new AbortController(),signal=controller.signal,location=window.location.href;
  active.current=controller;
  setBusy(true);setMessage("");setPriceMessage("");
  const headers={"X-Expected-Member-ID":member};
  const read=(params:{requestKey:string}|{offerKey:string})=>modelRouteRequest(scope,path+"?"+new URLSearchParams({model,...params,...(ability?{ability}:{})}),textTestReply,{headers,signal});
  function validate(reply:Awaited<ReturnType<typeof read>>,key?:string){
   const r=reply.result;
   signal.throwIfAborted();
   if(reply.actorId!==scope.userId||reply.organizationId!==scope.organizationId||reply.memberId!==member||
      r.ability!==ability||reply.requestKey!==key||r.connectionId!==connectionId||r.model!==model||r.credentialRevision!==revision||owner==="enterprise"&&r.enterprisePrice||
      r.status!=="unavailable"&&r.modelVersion!==expectedVersion||(key?r.status==="ready":r.status!=="ready"&&r.status!=="unavailable"))
    throw new ModelRouteError("CONFLICT");
   return r;
  }
  function unchanged(){
   return (!preferPriorCommerceHistory||historyOnly||pendingVersion(priorIdentity)===null)&&pendingVersion(identity)===original&&localStorage.getItem(slot)===stored&&
    (original===null||stored!==null)&&(requestSlot===slot||localStorage.getItem(requestSlot)===null);
  }
  let attempted=querying;
  try{
   await navigator.locks.request(identity,{ifAvailable:true},async lock=>{
    if(signal.aborted)return;
    if(!lock){setMessage("另一页面正在测试，请稍后查看。");return}
    if(!unchanged()){
     setMessage("另一页面已更新测试，请查看最新结果。");return
    }
    const key=querying?miniKey.parse(stored):crypto.randomUUID();
    if(!querying&&key===stored)throw new DOMException();
    async function finish(result:TextTestResult){
     if(!result.newTestAfter&&(result.status==="verified"||result.status==="failed"||result.status==="unavailable")&&localStorage.getItem(requestSlot)===key)
      localStorage.removeItem(requestSlot);
     setPrevious(result.newTestAfter?{slot:requestSlot,key,after:result.newTestAfter,
      notice:result.status==="failed"?describe(result)+"原测试会短时预留额度。":
       (result.reason==="probe_provider_error"?causes.probe_provider_error??"": "")+"上次测试的用量未核实。"}:null);
     setMessage(historyOnly?"原经营动作测试："+describe(result):result.newTestAfter?"":describe(result));
     if(result.status==="verified"||ability){
      // A receipt GET has no publication outcome. Always read current facts,
      // keeping a refresh failure out of the POST recovery path.
      setPriceMessage(automaticPriceOnly&&result.enterprisePrice==="pending"?"自动参考价尚未就绪，请稍后刷新查看。":
       result.enterprisePrice?priceNotice[result.enterprisePrice]:"");
      const refreshed=await onVerified().catch(()=>false);
      if(!refreshed)setPriceMessage(owner==="enterprise"?"暂时无法确认选用资格，请刷新页面查看。":"暂时无法确认当前参考价，请刷新页面查看。");
     }
    }
    const recover=async()=>finish(validate(await read({requestKey:key}),key));
    if(querying)return recover();
    if(historyOnly)return;
    const quote=validate(await read({offerKey:key}));
    if(!quote.offer){
     if(quote.reason==="image-spend-stopped")await finish(quote);
     else setMessage(describe(quote));
     return;
    }
    const {id:offerId,quoteToken,quoteExpires}=quote.offer;
    // The service-type tabs hide the text pane without unmounting it.
    if(location!==window.location.href){setMessage("页面已切换，未发送。");return}
    if(Date.parse(quoteExpires)<=Date.now()){setMessage("报价已过期，未发送。请重新测试。");return}
    // Persist only the id before dispatch. A reload, tab switch or lost response can only look up this id.
    if(!unchanged()){setMessage("另一页面已更新测试，请查看最新结果。");return}
    localStorage.setItem(requestSlot,key);
    if(localStorage.getItem(requestSlot)!==key)throw new DOMException();
    if(requestSlot!==slot)localStorage.removeItem(slot);
    attempted=true;
    try{
     const reply=await modelRouteRequest(scope,path,textTestReply,{method:"POST",signal,
      headers:{...headers,"Content-Type":"application/json","Idempotency-Key":key},
      body:JSON.stringify({model,ability,credentialRevision:revision,modelVersion,expectedMemberId:member,offerId,quoteToken})});
     await finish(validate(reply,key));
    }catch(error){
     if(signal.aborted||error instanceof ModelRouteError&&error.status<500)throw error;
     await recover();
    }
   });
  }catch(error){
   if(signal.aborted)return;
   const code=error instanceof ModelRouteError?error.code:"";
   setMessage(code==="FORBIDDEN"?"当前账号没有测试权限。":code==="AUTHENTICATION_REQUIRED"?"请重新登录。":
    attempted?pending:code==="CONFLICT"||code==="ORGANIZATION_CONTEXT_CHANGED"||code==="IDENTITY_CONTEXT_CHANGED"?changed:
    error instanceof DOMException?"无法保存测试编号，未发送。请允许浏览器保存数据。":"无法核对测试条件，未发送。请稍后再试。");
  }finally{
   active.current=null;setBusy(false);
  }
 }
 return <>
  <Button size="sm" variant="outline" type="button" disabled={!!blocked||disabled||busy||stored===""||original===""||historyOnly&&!stored}
   aria-describedby={description} onClick={event=>{if(event.detail<2)void test()}}>
   <TestTube2 size={15} aria-hidden/>{busy?"处理中…":historyOnly?"查看原经营动作测试结果":stored?(ability?"查看"+abilityLabels[ability]+"测试结果":"查看测试结果"):ability?"测试"+abilityLabels[ability]:"测试模型"}
  </Button>
  <div className={css.modelTestStatus} id={description}>
   <span>{blocked||(stored===""||original===""?"请允许浏览器保存测试编号。":stored?"只查询原测试，不会重复发送。":terms)}</span>
   <span role="status">{message||(busy?"请稍候…":"")}</span>
   {priceMessage&&<span>{priceMessage}</span>}
   {retry&&!historyOnly&&<>
    {ability&&unavailable&&<span>{unavailable}</span>}
    <NewTest key={retry.after} after={retry.after} notice={retry.notice} ability={ability} terms={terms}
     disabled={!!unavailable||disabled||busy} start={()=>void test(true)}/>
   </>}
  </div>
 </>;
}
