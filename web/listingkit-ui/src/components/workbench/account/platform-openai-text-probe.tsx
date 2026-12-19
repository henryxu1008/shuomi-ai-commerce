"use client";

import {useEffect,useRef,useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {platformOpenAIProbeInput,platformOpenAIProbeReply} from "@/lib/contracts/platform-openai-text-probe";
import {useResourcePending} from "../resources/resource-pending";
import styles from "./model-route-pricing.module.css";

type Props={scope:ModelRouteScope;member:string;connectionId:string;model:string;modelVersion:string;credentialRevision:string;canStart:boolean;ordinaryChat?:boolean;bailian?:boolean;showAvailability?:boolean;summaryOnly?:boolean};
const pendingSchema=z.strictObject({key:z.uuid(),input:platformOpenAIProbeInput,originalReceipt:z.literal(true).optional()});
const explanations:Record<string,string>={
 "no-priced-approval":"当前账号和型号缺少有效的测试授权或服务商费率，不能发起新测试。",
 "test-budget-exhausted":"测试额度已用完，未发送请求。",
 "prior-test-awaits-verification":"前一次平台测试仍待核实，未发送新请求。",
 "previous-evidence-expired":"上次测试的有效期已过。密钥和型号未变，目前不能再次测试。这不代表提供方故障，也不会自动撤回企业权限。",
 "probe_authentication":"服务商拒绝了此渠道的身份凭据。",
 "probe_permission":"服务商未授权此账号调用该型号。",
 "probe_model_not_accessible":"服务商未确认此账号可访问该型号。",
 "probe_rate_limit":"服务商限制了本次请求。",
 "probe_unknown":"没有收到可核对的服务商结果。",
 "original-confirmation-required":"这次测试已有原回执。请用最初确认测试的账号和浏览器查询。",
 "probe_usage_unverified":"没有收到可信的输入、输出用量。",
 "probe_reply_unverified":"回复未通过本次文本检查。",
 "probe_usage_bound_exceeded":"服务商回报的用量超过本次限制，已停止后续测试。",
 rejected_before_dispatch:"连接或权限已变化，本次未发送。",
 "unproven-input-bound":"尚未核定该型号测试的输入与费用上限，不能发起新测试。",
 "verification-configuration-changed":"保留上次记录。价格已变化，这次结果不能用于确认当前配置。",
};

export function PlatformOpenAITextProbe({scope,member,connectionId,model,modelVersion,credentialRevision,canStart,ordinaryChat=false,bailian=false,showAvailability=false,summaryOnly=false}:Props) {
 const q=useQueryClient();
 const operation=ordinaryChat?(bailian?"bailian-plain-chat-verification":"openai-plain-chat-verification"):"openai-text-probe";
 const purpose=ordinaryChat?"ordinary-chat":undefined;
 const queryKey=[operation,scope,member,connectionId,model,modelVersion,credentialRevision];
 const solOriginal=!ordinaryChat&&model==="gpt-6.2-sol";
 const storage=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},
  solOriginal?[operation,member,connectionId,model,"original-v1"]:[operation,member,connectionId,model,modelVersion,credentialRevision],pendingSchema,{storage:solOriginal?"local":"session",maxLength:1024});
 const [confirm,setConfirm]=useState(false);
 const [sending,setSending]=useState(false);
 const [notice,setNotice]=useState("");
 const [historical,setHistorical]=useState<z.infer<typeof platformOpenAIProbeReply>["result"]>();
 const [reading,setReading]=useState(false);
 const [recoveryKey,setRecoveryKey]=useState<string>();
 const request=useRef<AbortController|null>(null);
 const mounted=useRef(false);
 useEffect(()=>{mounted.current=true;return ()=>{mounted.current=false;request.current?.abort();};},[]);
 const route="/platform-channels/"+connectionId+"/"+operation;
 const exact=(v:z.infer<typeof platformOpenAIProbeReply>,key?:string)=>{
  if(v.organizationId!==scope.organizationId||v.actorId!==scope.userId||v.memberId!==member||
     v.result.connectionId!==connectionId||v.result.model!==model||v.result.modelVersion!==modelVersion||
     v.result.credentialRevision!==credentialRevision||v.result.purpose!==purpose||v.result.provider!==(bailian?"bailian":undefined)||v.requestKey!==key)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
  return v.result;
 };
 const current=useQuery({queryKey,retry:false,gcTime:0,refetchOnWindowFocus:false,enabled:!!member,
  queryFn:async({signal})=>exact(await modelRouteRequest(scope,route+"?"+new URLSearchParams({model}),platformOpenAIProbeReply,{signal}))});
 const result=current.isError?undefined:current.data, offer=result?.offer;
 const shown=historical??result;
 const terminal=shown?.status==="verified"||shown?.status==="failed";
 const unresolved=Boolean(storage.command)&&!terminal;
 const canConfirm=canStart&&storage.ready&&!storage.error&&!storage.command&&!sending&&!current.isError&&
  !!offer&&result?.status==="ready"&&(!solOriginal||result.originalReceipt===true);
 const resumable=!solOriginal&&!ordinaryChat&&canStart&&!sending&&!current.isFetching&&!current.isError&&result?.status==="ready"&&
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
   if(command.originalReceipt){
    if(!v.originalReceipt)throw new ModelRouteError("OUTCOME_UNKNOWN");
    setHistorical(v);
   }else q.setQueryData(queryKey,v);
   if(v.status==="verified"||v.status==="failed"||v.status==="unavailable"&&["test-budget-exhausted","prior-test-awaits-verification"].includes(v.reason??"")){
    if(!command.originalReceipt)storage.clear(command);
   }
   if(v.status==="verified")void q.invalidateQueries({queryKey:["model-services",scope,"platform-channels"],refetchType:"active"});
  }catch(e){
   if(controller.signal.aborted)return;
   if(e instanceof ModelRouteError&&e.status===409){
    setNotice(command.originalReceipt?"当前不能提交测试。只查原确认回执，不会重新发送。":ordinaryChat?"型号、密钥或价格已变化，请刷新核对。":"型号或密钥已变化，请刷新页面核对。");
   }else{setNotice("本次结果待核实。只查看这次记录，不会重新发送。");}
  }finally{
   request.current=null;
   if(!controller.signal.aborted)setSending(false);
  }
 }
 async function start() {
  if(!canConfirm||!offer||request.current||(solOriginal&&result?.originalReceipt!==true))return;
  async function confirmOnce(){
   if(!mounted.current||request.current||!offer)return;
   let command:z.infer<typeof pendingSchema>;
   try{
    if(storage.read()){
     if(result?.originalReceipt)setNotice("这个账号的同一型号已有确认记录，请查看原回执。");
     return;
    }
    command={key:crypto.randomUUID(),input:{model,modelVersion,credentialRevision,offerId:offer.id,expectedMemberId:member},originalReceipt:result?.originalReceipt};
    storage.persist(command);
   } catch {
    setNotice("无法保留这次测试的记录，本次未发送。");return;
   }
   await send(command);
  }
  if(!result?.originalReceipt){await confirmOnce();return;}
  // Different tabs share local recovery storage. Keep the original key
  // write and confirmation in one lease so a second tab cannot overwrite
  // the winning UUID even if the server correctly rejects its POST.
  try{
   await navigator.locks.request(storage.storageKey,{ifAvailable:true},async lock=>{
    if(!mounted.current)return;
    if(!lock){setNotice("另一标签页正在确认此型号，请查看原回执。");return;}
    await confirmOnce();
   });
  }catch{
   if(mounted.current)setNotice("此浏览器无法保护原确认记录，本次未发送。");
  }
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
  if(request.current||reading||sending||current.isFetching)return;
  setRecoveryKey(undefined);
  if(solOriginal){
   let command:z.infer<typeof pendingSchema>|null;
   try{command=storage.read()}catch{setNotice("无法读取原确认编号，不会重新发送。");return}
   if(!command?.originalReceipt)return;
   const controller=new AbortController();request.current=controller;setReading(true);
   try{
    const reply=await modelRouteRequest(scope,route+"/receipts/"+encodeURIComponent(command.key),platformOpenAIProbeReply,
     {headers:{"X-Expected-Member-ID":member},signal:controller.signal});
    if(controller.signal.aborted)return;
    const v=reply.result;
    if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.memberId!==member||
     reply.requestKey!==command.key||v.connectionId!==connectionId||v.model!==command.input.model||
     v.modelVersion!==command.input.modelVersion||v.credentialRevision!==command.input.credentialRevision||!v.originalReceipt||
     v.status==="ready"||v.status==="unavailable"||v.purpose||v.provider)throw new ModelRouteError("UNAVAILABLE");
    setHistorical(v);setNotice("");
   }catch{
    if(!controller.signal.aborted)setNotice("没有查到可核对的原确认回执，不会重新发送。");
   }finally{request.current=null;if(!controller.signal.aborted)setReading(false);}
   return;
  }
  const v=await current.refetch();
  if(v.isError){setNotice("暂时无法读取原记录，不会重新发送。");return;}
  if(!ordinaryChat&&v.data?.status==="ready"&&storage.command){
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
 if(summaryOnly){
  const brief=!member?"当前身份不能读取测试条件。":current.isError?"暂时读不到测试状态。":
   current.isPending||current.isFetching?"正在核对测试条件…":
   unresolved||result?.status==="unknown"||result?.status==="checking"?"有原测试待核实，不会重复发送。":
   result?.status==="verified"?(ordinaryChat?"普通聊天已核验。":historical?"原确认回执仅代表当次结果。":"文字与用量已核验。"):result?.status==="failed"?"上次测试未通过，可查看原因。":
   result?.reason==="no-priced-approval"?"缺少有效测试授权或服务商费率。":
   result?.reason==="test-budget-exhausted"?"测试额度已用完。":
   result?.reason==="prior-test-awaits-verification"?"有原测试待核实，不会重复发送。":
   result?.reason==="unproven-input-bound"?"尚不能确定本次测试费用上限。":
   result?.reason==="previous-evidence-expired"?"上次核验已过期，暂不能复测。":
   result?.reason==="verification-configuration-changed"?"配置已变化，上次结果仅供查看。":
   result?.status==="ready"&&canConfirm?"已核对测试条件，打开后确认。":"当前条件不允许发起测试。";
  return <span>{ordinaryChat?"普通聊天：":"Responses 文本："}{brief}</span>;
 }
 if(ordinaryChat&&!showAvailability&&(!result&&!storage.command||result?.reason==="no-priced-approval"))return null;
 const unboundSolOffer=solOriginal&&result?.status==="ready"&&result.originalReceipt!==true;
 const status=sending?"正在测试":unboundSolOffer?"暂不能测试":terminal&&shown?.status==="verified"?(ordinaryChat?"普通聊天测试通过":historical?"当次文字与用量已核验":"文字与用量已核验"):
  shown?.status==="failed"?"未通过":shown?.status==="checking"?"正在核验":
  resumable?"尚无本次提交记录":unresolved||shown?.status==="unknown"?"本次结果待核实":
  result?.status==="unavailable"?"暂不能测试":current.isError?"暂无法读取测试状态":showAvailability&&!!member&&current.isPending?"正在读取测试条件":undefined;
 return <div aria-label={ordinaryChat?"普通聊天测试":"文字连通性测试"}>
  {showAvailability&&<h3>{ordinaryChat?"普通聊天核验":"Responses 文本核验"}</h3>}
  {ordinaryChat&&(!showAvailability||canConfirm||result?.status==="verified")&&<p>{result?.status==="verified"?"这次回复和用量已核验，尚不能向企业开放普通聊天。":"测试本型号是否能完成一次普通聊天，不改企业权限。"}</p>}
  {status&&<p role="status"><strong>{status}</strong></p>}
  {unboundSolOffer&&<p>此部署未接入原确认回执，不能发起新测试。</p>}
  {historical&&<p>原确认回执，仅代表当次测试结果。</p>}
  {historical&&(historical.modelVersion!==modelVersion||historical.credentialRevision!==credentialRevision)&&
   <p>这是旧配置的原回执，不代表当前配置已核验。</p>}
  {shown?.checkedAt&&(shown.status==="verified"||shown.reason==="previous-evidence-expired"||shown.reason==="verification-configuration-changed")&&
   <p>上次核验：<time dateTime={shown.checkedAt}>{new Date(shown.checkedAt).toLocaleString("zh-CN",{hour12:false})}</time></p>}
  {shown?.response&&<p>测试回复：{shown.response}</p>}
  {shown?.usage&&<p>用量：输入 {shown.usage.input}，输出 {shown.usage.output}，合计 {shown.usage.total} token</p>}
  {shown?.reason&&<p>{explanations[shown.reason]}</p>}
  {notice&&<p role="alert">{notice}</p>}
  {resumable&&<div className={styles.actions}>
   <Button size="sm" type="button" onClick={()=>void resume()}>继续原测试</Button>
  </div>}
  {solOriginal&&storage.command?.originalReceipt&&!sending&&
   <Button size="sm" type="button" variant="outline" disabled={reading||current.isFetching} onClick={()=>void readOriginal()}>查看原确认回执</Button>}
  {!solOriginal&&!resumable&&(unresolved||result?.status==="checking"||result?.status==="unknown")&&!sending&&
   <Button size="sm" type="button" variant="outline" disabled={current.isFetching} onClick={()=>void readOriginal()}>查看本次结果</Button>}
  {ordinaryChat&&canConfirm&&offer&&<div>
   <p>发送一条固定样例，平台承担费用，最高预计 {bailian?"¥"+((offer.worstCaseCnyMicros??0)/1000000).toFixed(6):"US$"+((offer.worstCaseUsdMicros??0)/1000000).toFixed(6)}。</p>
   <Button size="sm" type="button" onClick={()=>void start()}>测试普通聊天</Button>
  </div>}
  {!ordinaryChat&&canConfirm&&!confirm&&<Button size="sm" type="button" variant="outline" onClick={()=>setConfirm(true)}>测试能否使用</Button>}
  {!ordinaryChat&&canConfirm&&confirm&&offer&&<div>
   <p>将发 1 条固定短文本。由平台服务商账号承担，最高预计 US${((offer.worstCaseUsdMicros??0)/1000000).toFixed(6)}；不改价格或企业开放。</p>
   <div className={styles.actions}>
    <Button size="sm" type="button" onClick={()=>void start()}>确认并测试</Button>
    <Button size="sm" type="button" variant="ghost" onClick={()=>setConfirm(false)}>取消</Button>
   </div>
  </div>}
 </div>;
}
