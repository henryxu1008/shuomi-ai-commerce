"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {openAIQueryModel,providerResult} from "@/lib/contracts/channel-credentials";
import {openAIResponsesPrecheckReply,sameResponsesPrecheckTarget,type ResponsesPrecheckReply} from "@/lib/contracts/platform-openai-responses-precheck";
import {platformChannelList} from "@/lib/contracts/platform-model-channels";
import type {z} from "zod";
import css from "./platform-provider-detail.module.css";
import {readWorkspace} from "./model-workspace-data";

type Row=z.infer<typeof platformChannelList>["channels"][number];
export function selectedModelOrigin(row:Row,model:string){
 const connection=row.connection, registration=connection.registration;
 if(!registration)return;
 const identity=[connection.connectionId,connection.revision,registration.revision,registration.template,model];
 // Unified re-tests keep the enrollment version. Receipts, test evidence and
 // active rates must still match the current credential revision.
 const canRetest=!!row.textProvider&&!!row.bailianEnterpriseText;
 const bailian=row.bailianChatDrafts?.models.find(item=>item.model===model&&(item.credentialRevision===connection.revision||canRetest));
 if(row.bailianChatDrafts)return bailian&&!row.bailianChatDrafts.unavailable?{...origin("bailian",bailian.version),draft:true}:undefined;
 const registered=!row.registeredText?.unavailable?row.registeredText?.models.find(item=>item.model===model):undefined;
 const published=row.publication?.textModels?.find(item=>item.model===model);
 if(registered)return {...origin("text",registered.version),modelVersion:registered.version};
 if(published)return {...origin("text",published.version),modelVersion:published.version};
 if((registration.template==="openai-mini-v1"||registration.template==="openai-compatible-mini-v1")&&model===openAIQueryModel)return origin("fixed","fixed-mini-v1");
 const saved=row.modelDraft?.saved;
 if(saved?.model===model&&saved.connectionId===connection.connectionId)return {...origin("draft",saved.version),draft:true,modelVersion:"NONE"};
 function origin(kind:string,generation:string){return {key:JSON.stringify([...identity,kind,generation]),testVersion:kind==="fixed"?row.revision:generation,draft:false,modelVersion:undefined as string|undefined}}
}

type Input={scope:ModelRouteScope;member:string;connectionId:string;revision:string;model:string;originKey:string;responses?:{modelVersion:string;registrationRevision:string}};
export async function inspectSelectedModel(input:Input,signal:AbortSignal){
 const {scope,member,connectionId,revision,model,originKey,responses}=input;
 if(responses){
  const target={model,credentialRevision:revision,...responses};
  const reply=await modelRouteRequest(scope,"/platform-channels/"+encodeURIComponent(connectionId)+"/openai-responses-precheck?"+
   new URLSearchParams(target).toString(),openAIResponsesPrecheckReply,{signal,headers:{"X-Expected-Member-ID":member}});
  if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.memberId!==member||
   reply.result.connectionId!==connectionId||!sameResponsesPrecheckTarget(reply.result,target))throw new ModelRouteError("CONFLICT",409);
  return reply.result;
 }
 const exact=async()=>{
  const live=await readWorkspace(scope,"/platform-channels",platformChannelList,{signal});
  if(!live.canWrite||!live.providerOperations)throw new ModelRouteError("FORBIDDEN",403);
  const current=live.channels.find(row=>row.connection.connectionId===connectionId);
  if(!current||selectedModelOrigin(current,model)?.key!==originKey)throw new ModelRouteError("CONFLICT",409);
 };
 await exact();
 // Existing local-only check. Never substitute the real provider directory or model probe.
 const result=await modelRouteRequest(scope,"/platform-channels/"+encodeURIComponent(connectionId)+"/configuration-check",providerResult,{
  method:"POST",headers:{"Content-Type":"application/json"},
  body:JSON.stringify({expectedMemberId:member,expectedRevision:revision}),signal,
 });
 if(result.organizationId!==scope.organizationId||result.actorId!==scope.userId||result.memberId!==member||
  result.connectionId!==connectionId||result.expectedRevision!==revision)throw new ModelRouteError("CONFLICT",409);
 const status=result.result.status;
 if(!["configured","metadata-only","mismatch","missing-key","disabled"].includes(status))throw new ModelRouteError("UNAVAILABLE");
 await exact();
 return status;
}

const results:Record<string,string>={
 configured:"型号与账号的本地配置一致。",
 "metadata-only":"已核对型号登记及账号版本。",
 mismatch:"账号设置与登记不一致，请回到账号管理核对。",
 "missing-key":"账号未保存密钥，请先在账号管理保存密钥。",
 disabled:"账号已停用，不能调用模型。",
};
function ResponsesPrecheckDetails({result}:{result:ResponsesPrecheckReply["result"]}){
 return <div className={css.diagnosticFacts} role="status">
  <ul>
   <li>{result.modelRegistration==="registered"?"型号：已正式登记。":"型号：尚未正式登记。"}</li>
   <li>{result.localContract==="official-responses"?"接口：已配置 OpenAI 官方 Responses。":"接口：账号设置与 OpenAI 官方 Responses 不一致。"}</li>
   {result.account==="disabled"?<li>账号已停用。</li>:result.account==="missing-key"?<li>账号未保存密钥。</li>:null}
   {result.authorization==="not-active"?<li>测试授权：当前账号和型号没有有效授权。</li>:
     result.authorization==="recorded"?<li>测试授权：找到对应记录；测试时仍须重新核对。</li>:null}
   {result.tariffEvidence==="unproven"?<li>费用：尚不能核定服务商固定版本和单次费用上限。</li>:
     result.tariffEvidence==="recorded"?<li>费用：找到对应的已审依据，实际测试时仍须重新核对。</li>:null}
  </ul>
  <p>本次只查本地记录，未请求服务商、未验证密钥，也没有收费。</p>
 </div>;
}
export function PlatformSelectedModelCheck({input,unsupported,draft,onRegister,onReviewPrice,openAIResponses,hasProbeEntry}:{
 input?:Input;unsupported?:string;draft?:boolean;onRegister?:()=>void;onReviewPrice?:()=>void;openAIResponses?:boolean;hasProbeEntry?:boolean;
}){
 const active=useRef<AbortController|null>(null);
 const [busy,setBusy]=useState(false),[message,setMessage]=useState(""),[failed,setFailed]=useState(false);
 const [details,setDetails]=useState<ResponsesPrecheckReply["result"]>();
 useEffect(()=>()=>active.current?.abort(),[]);
 async function check(){
  if(!input||active.current)return;
  const request=new AbortController();active.current=request;setBusy(true);setMessage("");setDetails(undefined);setFailed(false);
  try{
   const status=await inspectSelectedModel(input,request.signal);
   if(!request.signal.aborted){
    if(typeof status==="string")setMessage(results[status]);
    else setDetails(status);
   }
  }catch(error){
   if(!request.signal.aborted){
    setFailed(true);
    setMessage(error instanceof ModelRouteError&&error.status===409?"账号或型号已变化，请刷新后重新选择。":
     error instanceof ModelRouteError&&error.status===403?"当前账号没有核对平台模型的权限。":"暂时无法核对本地配置，请稍后再试。");
   }
  }finally{
   if(!request.signal.aborted){active.current=null;setBusy(false);}
  }
 }
 return <>
  {!hasProbeEntry&&<div className={css.diagnosticBody}>
   <p><strong>暂不能测试。</strong> {draft?(onRegister?"请先补全此型号登记，再申请测试授权。":"当前只有型号草稿；请管理员核对正式登记与测试授权。"):
    openAIResponses?"请管理员核对这个账号的型号登记和调用测试授权。":"当前渠道没有此型号的调用测试入口，请联系平台管理员。"}</p>
   {onRegister&&<Button size="sm" variant="outline" type="button" onClick={onRegister}>补全此型号登记</Button>}
  </div>}
  {hasProbeEntry&&onReviewPrice&&<div className={css.diagnosticPrice}>
   <span>此型号尚未关联参考价；参考价不等于测试授权。</span>
   <Button size="sm" variant="ghost" type="button" onClick={onReviewPrice}>查看参考价</Button>
  </div>}
  <section className={css.diagnosticLocal} aria-label="本地配置检查">
   <h3>本地配置检查</h3>
   <p>{input?.responses?"查看登记、接口与测试条件，不请求服务商。":"只核对型号登记和账号设置，不调用模型、不收费。"}</p>
   {unsupported?<p>{unsupported}</p>:<Button size="sm" variant="outline" type="button" disabled={busy||!input} onClick={()=>void check()}>{busy?"正在核对…":"检查本地配置"}</Button>}
   {details&&<ResponsesPrecheckDetails result={details}/>}
   {message&&<p role={failed?"alert":"status"}>{message} 未调用模型，未验证密钥可用性。</p>}
  </section>
 </>;
}
