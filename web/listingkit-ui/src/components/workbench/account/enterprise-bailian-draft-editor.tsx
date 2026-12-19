"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {enterpriseBailianDirectoryReply,enterpriseBailianModelID} from "@/lib/contracts/enterprise-bailian-catalog";
import {type EnterpriseBailianDraftView} from "@/lib/contracts/managed-model-channels";
import {ProviderFirstUseStatus} from "./provider-first-use-status";
import styles from "./model-route-pricing.module.css";

const notices={listed:"",empty:"本页没有返回型号。","permission-denied":"此 Key 没有读取该业务空间目录的权限。","authentication-rejected":"百炼未接受此业务空间的 Key。",throttled:"请求过于频繁，请稍后再加载。",timeout:"加载超时，请稍后再试。",unconfirmed:"暂时无法确认目录，请稍后再试。",unavailable:"暂时无法加载目录，请稍后重试。"};
type Result=(typeof enterpriseBailianDirectoryReply)["_output"]["result"];
export function EnterpriseBailianDraftEditor({scope,connectionId,credentialRevision,memberId,directory,draft,disabled,accountSaved,save}:{
 scope:ModelRouteScope;connectionId:string;credentialRevision:string;memberId:string;directory:boolean;
 draft?:EnterpriseBailianDraftView;disabled:boolean;accountSaved:boolean;save:(model:string,revision:string)=>void;
}){
 const [model,setModel]=useState("");
 const [result,setResult]=useState<Result>();
 const [pending,setPending]=useState(false);
 const [error,setError]=useState("");
 const request=useRef<AbortController|null>(null);
 useEffect(()=>()=>request.current?.abort(),[]);
 async function load(page:number){
  if(!directory||disabled||request.current||page<1||page>100)return;
  const controller=new AbortController();request.current=controller;
  setPending(true);setError("");
  setModel("");
  setResult(undefined);
  try{
   const reply=await modelRouteRequest(scope,"/managed-channels/"+connectionId+"/bailian-model-directory",enterpriseBailianDirectoryReply,{
    method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({expectedMemberId:memberId,expectedRevision:credentialRevision,page}),signal:controller.signal,
   });
   if(controller.signal.aborted)return;
   if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.memberId!==memberId||reply.connectionId!==connectionId||
    reply.expectedRevision!==credentialRevision||reply.result.page!==page)throw new Error();
   setResult(reply.result);
  }catch{if(!controller.signal.aborted)setError("暂时无法加载目录，请稍后重试。")}
  finally{if(request.current===controller){request.current=null;if(!controller.signal.aborted)setPending(false)}}
 }
 const alreadySaved=draft?.models.some(item=>item.model===model);
 const directoryAction=directory&&!model&&<Button type="button" disabled={disabled||pending} onClick={()=>void load(1)}>{pending?"正在加载…":"从百炼加载型号"}</Button>;
 const modelStatus=draft?.unavailable?"暂时无法读取型号草稿。":draft?.models.length?"已登记 · 未测试":"尚未登记型号。";
 return <div className={styles.history}>
  {accountSaved?<ProviderFirstUseStatus modelStatus={modelStatus} usageStatus="这里只登记草稿，不启用或选用型号。"
   next={directoryAction||(model?"确认型号后保存草稿。":"当前账号没有可用的百炼目录，暂时无法添加型号。")}/>:
   <><h3>型号草稿</h3>{directoryAction||(!directory&&<p>当前账号没有可用的百炼目录，暂时无法添加型号。</p>)}</>}
  {draft?.unavailable&&<p role="alert">暂时无法读取型号草稿。</p>}
  {draft?.models.map(item=><p key={item.version}>{item.model} · 已登记，未测试</p>)}
  {error&&<p role="alert">{error}</p>}
  {directory&&result&&!model&&<>
   {notices[result.status]&&<p role={result.status==="empty"?"status":"alert"}>{notices[result.status]}</p>}
   {result.models.length>0&&<div className={styles.actions} aria-label="百炼返回的型号">{result.models.map(item=>
    <Button key={item} variant="outline" type="button" aria-pressed={item===model} disabled={disabled||pending||!draft?.canRegister}
     onClick={()=>setModel(item)}>{item}</Button>)}</div>}
   {(result.status==="listed"||result.status==="empty")&&(result.page>1||result.hasMore)&&<div className={styles.actions}>
    <span>第 {result.page} 页</span>
    <Button type="button" variant="outline" disabled={disabled||pending||result.page<=1} onClick={()=>void load(result.page-1)}>上一页</Button>
    <Button type="button" variant="outline" disabled={disabled||pending||!result.hasMore||result.page>=100} onClick={()=>void load(result.page+1)}>下一页</Button>
    {result.page===100&&result.hasMore&&<span>已达到目录读取上限。</span>}
   </div>}
  </>}
  {directory&&draft?.canRegister&&model&&result?.models.includes(model)&&<form className={styles.form} onSubmit={event=>{
   event.preventDefault();if(disabled||pending||alreadySaved||!enterpriseBailianModelID.safeParse(model).success)return;
   save(model,draft.revision);
  }}>
   <p>型号 {model}</p>
   <p>保存只登记草稿，不测试或启用模型。</p>
   {directory&&<button className="text-left text-xs underline underline-offset-4" type="button" disabled={disabled} onClick={()=>{setModel("")}}>返回目录</button>}
   <Button type="submit" disabled={disabled||pending||alreadySaved||!enterpriseBailianModelID.safeParse(model).success}>保存型号草稿</Button>
   {alreadySaved&&<p>此型号已登记。</p>}
  </form>}
 </div>;
}
