"use client";

import {useEffect,useRef,useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {platformOpenAIProbeInput,platformOpenAIProbeReply} from "@/lib/contracts/platform-openai-text-probe";
import {useResourcePending} from "../resources/resource-pending";
import styles from "./model-route-pricing.module.css";

type Props={scope:ModelRouteScope;member:string;connectionId:string;model:string;modelVersion:string;credentialRevision:string;canStart:boolean};
const pendingSchema=z.strictObject({key:z.uuid(),input:platformOpenAIProbeInput});
const explanations:Record<string,string>={
 "unproven-input-bound":"尚未确认该型号测试请求的最高输入用量，无法确定费用上限，未发送请求。",
 "no-priced-approval":"当前型号尚未配置有效的测试额度与服务商参考费率。",
 "test-budget-exhausted":"测试额度已用完，未发送请求。",
 "prior-test-awaits-verification":"前一次平台测试仍待核实，未发送新请求。",
 "previous-evidence-expired":"上一次核验已过有效期。当前登记版本只核验一次，不会重复发送。",
 "probe_authentication":"服务商拒绝了此渠道的身份凭据。",
 "probe_permission":"服务商未授权此账号调用该型号。",
 "probe_model_not_accessible":"服务商未确认此账号可访问该型号。",
 "probe_rate_limit":"服务商限制了本次请求。",
 "probe_unknown":"没有收到可核对的服务商结果。",
 "probe_usage_unverified":"没有收到可信的输入、输出用量。",
 "probe_reply_unverified":"回复未通过本次文本检查。",
 "probe_usage_bound_exceeded":"服务商回报的用量超过本次限制，已停止后续测试。",
 rejected_before_dispatch:"连接或权限已变化，本次未发送。",
};

export function PlatformOpenAITextProbe({scope,member,connectionId,model,modelVersion,credentialRevision,canStart}:Props) {
 const q=useQueryClient();
 const queryKey=["platform-openai-text-probe",scope,member,connectionId,model,modelVersion,credentialRevision];
 const storage=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},
  ["platform-openai-text-probe",member,connectionId,model,modelVersion,credentialRevision],pendingSchema,{storage:"session",maxLength:1024});
 const [confirm,setConfirm]=useState(false);
 const [sending,setSending]=useState(false);
 const [notice,setNotice]=useState("");
 const [recoveryKey,setRecoveryKey]=useState<string>();
 const request=useRef<AbortController|null>(null);
 useEffect(()=>()=>request.current?.abort(),[]);
 const route="/platform-channels/"+connectionId+"/openai-text-probe";
 const exact=(v:z.infer<typeof platformOpenAIProbeReply>,key?:string)=>{
  if(v.organizationId!==scope.organizationId||v.actorId!==scope.userId||v.memberId!==member||
     v.result.connectionId!==connectionId||v.result.model!==model||v.result.modelVersion!==modelVersion||
     v.result.credentialRevision!==credentialRevision||v.requestKey!==key)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
  return v.result;
 };
 const current=useQuery({queryKey,retry:false,gcTime:0,refetchOnWindowFocus:false,enabled:!!member,
  queryFn:async({signal})=>exact(await modelRouteRequest(scope,route+"?"+new URLSearchParams({model}),platformOpenAIProbeReply,{signal}))});
 const result=current.isError?undefined:current.data, offer=result?.offer;
 const terminal=result?.status==="verified"||result?.status==="failed";
 const unresolved=Boolean(storage.command)&&!terminal;
 const canConfirm=canStart&&storage.ready&&!storage.error&&!storage.command&&!sending&&!current.isError&&
  !!offer&&result?.status==="ready";
 const resumable=canStart&&!sending&&!current.isFetching&&!current.isError&&result?.status==="ready"&&
  !!storage.command&&!!offer&&recoveryKey===storage.command.key&&storage.command.input.offerId===offer.id;
 async function send(command:z.infer<typeof pendingSchema>) {
  if(request.current)return;
  const controller=new AbortController();
  request.current=controller;setSending(true);setConfirm(false);setRecoveryKey(undefined);setNotice("");
  try{
   const v=exact(await modelRouteRequest(scope,route,platformOpenAIProbeReply,{
    method:"POST",headers:{"Content-Type":"application/json","Idempotency-Key":command.key},body:JSON.stringify(command.input),signal:controller.signal,
   }),command.key);
   if(controller.signal.aborted)return;
   q.setQueryData(queryKey,v);
   if(v.status==="verified"||v.status==="failed"||v.status==="unavailable"&&["test-budget-exhausted","prior-test-awaits-verification"].includes(v.reason??"")){
    storage.clear(command);
   }
   if(v.status==="verified")void q.invalidateQueries({queryKey:["model-services",scope,"platform-channels"],refetchType:"active"});
  }catch(e){
   if(controller.signal.aborted)return;
   if(e instanceof ModelRouteError&&e.status===409){
    setNotice("型号或密钥已变化，请刷新页面核对。");
   }else{setNotice("本次结果待核实。只查看这次记录，不会重新发送。");}
  }finally{
   request.current=null;
   if(!controller.signal.aborted)setSending(false);
  }
 }
 async function start() {
  if(!canConfirm||!offer||request.current)return;
  let command:z.infer<typeof pendingSchema>;
  try{
   if(storage.read())return;
   command={key:crypto.randomUUID(),input:{model,modelVersion,credentialRevision,offerId:offer.id,expectedMemberId:member}};
   storage.persist(command);
  } catch {
   setNotice("无法保留这次测试的记录，未发送请求。");return;
  }
  await send(command);
 }
 async function resume() {
  if(!resumable||!storage.command||!offer||request.current)return;
  try{
   const same=storage.read();
   if(!same||same.key!==recoveryKey||same.input.offerId!==offer.id)return;
   await send(same);
  }catch{setNotice("无法读取原测试记录，本次未发送。")}
 }
 async function readOriginal() {
  if(sending||current.isFetching)return;
  setRecoveryKey(undefined);
  const v=await current.refetch();
  if(v.isError){setNotice("暂时无法读取原记录，不会重新发送。");return;}
  if(v.data?.status==="ready"&&storage.command){
   if(v.data.offer?.id===storage.command.input.offerId){
    setRecoveryKey(storage.command.key);
    setNotice("");
   }else{
    setNotice("原测试确认已失效，不能补发。");
   }
  }
  if(v.data&&(v.data.status==="verified"||v.data.status==="failed")&&storage.command){
   try{storage.clear(storage.command)}catch{setNotice("原结果已读取。")}
  }
  if(v.data?.status==="verified")void q.invalidateQueries({queryKey:["model-services",scope,"platform-channels"],refetchType:"active"});
 }
 const status=sending?"正在测试":terminal&&result?.status==="verified"?"文字与用量已核验":
  result?.status==="failed"?"未通过":result?.status==="checking"?"正在核验":
  resumable?"尚无本次提交记录":unresolved||result?.status==="unknown"?"本次结果待核实":
  result?.status==="unavailable"?"暂不能测试":current.isError?"暂无法读取测试状态":undefined;
 return <div aria-label="文字连通性测试">
  {status&&<p role="status"><strong>{status}</strong></p>}
  {result?.response&&<p>测试回复：{result.response}</p>}
  {result?.usage&&<p>用量：输入 {result.usage.input}，输出 {result.usage.output}，合计 {result.usage.total} token</p>}
  {result?.reason&&<p>{explanations[result.reason]}</p>}
  {notice&&<p role="alert">{notice}</p>}
  {resumable&&<div className={styles.actions}>
   <Button size="sm" type="button" onClick={()=>void resume()}>继续原测试</Button>
  </div>}
  {!resumable&&(unresolved||result?.status==="checking"||result?.status==="unknown")&&!sending&&
   <Button size="sm" type="button" variant="outline" disabled={current.isFetching} onClick={()=>void readOriginal()}>查看本次结果</Button>}
  {canConfirm&&!confirm&&<Button size="sm" type="button" variant="outline" onClick={()=>setConfirm(true)}>测试能否使用</Button>}
  {canConfirm&&confirm&&offer&&<div>
   <p>将发 1 条固定短文本。由平台服务商账号承担，最高预计 US${(offer.worstCaseUsdMicros/1000000).toFixed(6)}；不改价格或企业开放。</p>
   <div className={styles.actions}>
    <Button size="sm" type="button" onClick={()=>void start()}>确认并测试</Button>
    <Button size="sm" type="button" variant="ghost" onClick={()=>setConfirm(false)}>取消</Button>
   </div>
  </div>}
 </div>;
}
