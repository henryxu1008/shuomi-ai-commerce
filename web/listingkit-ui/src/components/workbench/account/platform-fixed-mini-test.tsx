"use client";

import {useId,useLayoutEffect,useRef,useState,useSyncExternalStore} from "react";
import {TestTube2} from "lucide-react";
import {Button} from "@/components/ui/button";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {openAIQueryModel as model} from "@/lib/contracts/channel-credentials";
import {miniKey,miniReply,type MiniResult} from "@/lib/contracts/platform-fixed-mini";
import css from "./platform-provider-detail.module.css";

const pending="没能确认测试结果。请查看原结果，避免重复发送。";
export const miniReasons:Partial<Record<NonNullable<MiniResult["reason"]>,string>>={
 probe_authentication:"OpenAI 没有接受密钥，请检查密钥是否有效。",
 probe_permission:"当前密钥没有调用该模型的权限。",
 probe_model_not_accessible:"当前项目无法使用这个型号，请检查模型权限。",
 probe_rate_limit:"OpenAI 限制了请求，请检查调用频率和可用额度。",
 probe_quota:"项目可用额度不足，请检查 OpenAI 账单。",
 probe_invalid_request:"OpenAI 不接受本次测试参数。",
 probe_provider_error:"OpenAI 服务暂时无法处理请求。",
 probe_reply_unverified:"没有收到预期的 OK 回复。",
 probe_usage_unverified:"无法核实 OpenAI 返回的用量，测试结果待确认。",
 probe_usage_bound_exceeded:"返回的用量超出了测试限制。",
 rejected_before_dispatch:"发送前账号或测试条件发生变化，未发送生成请求。",
 "input-count-authentication":"OpenAI 没有接受密钥，未发送生成请求。",
 "input-count-permission":"当前密钥没有核对输入用量的权限，未发送生成请求。",
 "input-count-model-unavailable":"OpenAI 不支持此型号的输入用量检查，未发送生成请求。",
 "input-count-rate-limit":"OpenAI 限制了请求，未发送生成请求。",
 "input-count-rejected":"OpenAI 拒绝核对输入用量，未发送生成请求。",
 "input-count-exceeded":"测试消息超过用量限制，未发送生成请求。",
 "input-count-failed":"无法核实输入用量，未发送生成请求。",
 "input-count-unknown":"未收到输入用量，未发送生成请求。",
 "unproven-input-bound":"无法确认本次测试的用量上限，未发送。",
 "no-priced-approval":"测试授权或参考价已失效，请联系平台管理员。",
 "previous-evidence-expired":"上次测试结果已过期。",
 "verification-configuration-changed":"模型设置已更改，上次结果不再适用。",
 "prior-test-awaits-verification":"上次测试费用尚未确认，未重复发送。",
 "test-budget-exhausted":"本次平台测试额度已用完。",
 "original-test-record-exists":"此账号已有一次测试，请在原浏览器查看结果。",
};
export function describeMini(v:MiniResult){
 if(v.status==="verified")return "测试成功，模型回复 OK。";
 if(v.status==="checking")return "正在等待测试结果，请稍后查看。";
 const cause=v.reason&&miniReasons[v.reason];
 if(v.status==="unavailable")return cause??"平台尚未启用该型号的测试。";
 if(!cause)return pending;
 if(v.reason==="probe_usage_unverified")return cause;
 return "测试失败，"+cause+(v.status==="unknown"&&v.reason?.startsWith("probe_")?"费用待核实。":"");
}

function subscribe(listener:()=>void){
 window.addEventListener("storage",listener);
 return ()=>window.removeEventListener("storage",listener);
}
export function useStoredTestKey(slot:string,read:(slot:string)=>string|null=key=>localStorage.getItem(key)){
 return useSyncExternalStore(subscribe,()=>{try{return read(slot)}catch{return ""}},()=>null);
}
type Props={scope:ModelRouteScope;member:string;connectionId:string;revision:string;disabled:boolean;unavailable?:string;historyOnly?:boolean};
export function PlatformFixedMiniTest({scope,member,connectionId,revision,disabled,unavailable,historyOnly}:Props){
 const description=useId(),active=useRef<AbortController|null>(null);
 const [busy,setBusy]=useState(false),[message,setMessage]=useState(""),[original,setOriginal]=useState(false);
 const slot=JSON.stringify(["mini-test",scope.organizationId,scope.userId,member,connectionId,revision,model]);
 const history=useStoredTestKey(slot);
 const path="/platform-channels/"+connectionId+"/openai-fixed-mini-diagnostic";
 useLayoutEffect(()=>()=>{active.current?.abort();active.current=null},[]);
 async function test(){
  if(active.current||unavailable||disabled)return;
  const controller=new AbortController(),signal=controller.signal;
  active.current=controller;
  setBusy(true);setMessage("");
  const headers={"X-Expected-Member-ID":member};
  const read=(key?:string)=>modelRouteRequest(scope,path+"?model="+model+(key?"&requestKey="+key:""),miniReply,{headers,signal});
  function validate(reply:Awaited<ReturnType<typeof read>>,key?:string){
   const v=reply.result;
   if(signal.aborted||reply.actorId!==scope.userId||reply.organizationId!==scope.organizationId||reply.memberId!==member||
    reply.requestKey!==key||v.connectionId!==connectionId||v.credentialRevision!==revision)throw new Error();
   return v;
  }
  let key:string|undefined;
  try{
   if(historyOnly){
    const saved=miniKey.safeParse(localStorage.getItem(slot));
    if(!saved.success){setMessage("此浏览器没有有效的历史测试编号。");return}
    const result=validate(await read(saved.data),saved.data);
    if(result.offer||result.status==="ready")throw new Error();
    const summary=describeMini(result);
    setMessage((summary===pending?"原请求已记录，结果仍待核实。":summary)+
     (result.checkedAt?" 测试时间 "+new Date(result.checkedAt).toLocaleString("zh-CN")+"。":"")+
     (result.usage?" 输入 "+result.usage.input+"、输出 "+result.usage.output+" token。":""));
    return;
   }
   if(!navigator.locks){setMessage("请在支持安全连接的浏览器中打开测试页面。");return}
   await navigator.locks.request(slot,{ifAvailable:true},async lock=>{
   if(signal.aborted)return;
   const saved=localStorage.getItem(slot);
   if(saved!==null){
    key=miniKey.parse(saved);setOriginal(true);
    setMessage(describeMini(validate(await read(key),key)));return;
   }
   if(!lock){setMessage("另一个页面正在测试，请稍后查看结果。");return}
   if(original){setMessage(pending);return}
   const quote=validate(await read());
   if(!quote.offer){setMessage(describeMini(quote));return}
   const {id:offerId,modelVersion,quoteToken,quoteExpires}=quote.offer;
   if(Date.parse(quoteExpires)<=Date.now()){setMessage("测试已过期，请重新点击。");return}
   const id=crypto.randomUUID();
   localStorage.setItem(slot,id);
   if(localStorage.getItem(slot)!==id)throw new Error();
   key=id;setOriginal(true);
   try{
    const r=await modelRouteRequest(scope,path,miniReply,{method:"POST",signal,
     headers:{...headers,"Content-Type":"application/json","Idempotency-Key":id},
     body:JSON.stringify({model,credentialRevision:revision,modelVersion,expectedMemberId:member,offerId,quoteToken})});
    const result=validate(r,id);
    if(result.modelVersion!==modelVersion)throw new Error();
    setMessage(describeMini(result));
   }catch(error){
    if(signal.aborted)return;
    if(error instanceof ModelRouteError&&["FORBIDDEN","AUTHENTICATION_REQUIRED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED"].includes(error.code))throw error;
    setMessage(describeMini(validate(await read(id),id)));
   }
   });
  }catch(error){
   if(signal.aborted)return;
   const code=error instanceof ModelRouteError?error.code:"";
   if(historyOnly){
    const status=error instanceof ModelRouteError?error.status:0;
    setMessage(status===401?"请重新登录后查看。":status===403?"当前账号没有查看测试历史的权限。":
     status===404?"未找到与当前账号和测试编号匹配的历史记录。":
     status===409?"账号设置已变化，请刷新后查看。":"暂时无法读取测试历史，请稍后重试。");
    return;
   }
   setMessage(code==="FORBIDDEN"?"当前账号没有测试权限。":code==="AUTHENTICATION_REQUIRED"?"请重新登录后查看。":
    key?pending:code==="NOT_FOUND"?"平台尚未启用此型号的测试。":code==="CONFLICT"?"账号设置已变化，请刷新页面。":
    error instanceof DOMException?"请允许浏览器保存测试编号后再试。":"暂时无法连接测试服务，未发送测试消息。");
  }finally{if(!signal.aborted){setBusy(false);active.current=null}}
 }
 if(historyOnly)return history?<div className={css.modelTestStatus}>
  <Button size="sm" variant="link" type="button" disabled={disabled||!!unavailable||busy} onClick={()=>void test()}>查看 Mini 历史测试结果</Button>
  {message&&<p role="status">历史测试 · {message}</p>}
 </div>:null;
 return <>
  <Button size="sm" variant="outline" type="button" disabled={!!unavailable||disabled||busy} aria-describedby={description} onClick={event=>{if(event.detail<2)void test()}}>
   <TestTube2 size={15} aria-hidden/>{busy?"测试中…":original?"查看测试结果":"测试模型"}
  </Button>
  <p role="status" id={description} className={css.modelTestStatus}>
   {unavailable||(busy?"正在测试，请稍候…":message||"让模型只回复 OK。核对用量、生成回复各一次，平台最多支付 US$0.000240。")}
  </p>
 </>;
}
