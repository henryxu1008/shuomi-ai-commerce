"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {useDirectoryRequest} from "./provider-directory";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {bailianDirectoryMaxPage,platformBailianDirectoryReply,type PlatformBailianDirectoryPage} from "@/lib/contracts/platform-model-channels";
import styles from "./model-route-pricing.module.css";

type Scope={scope:ModelRouteScope;member:string;connectionId:string;revision:string;disabled:boolean;existing:string[];
 selected:ReadonlySet<string>;consumeDirectoryRequest?:()=>void;onDirectoryChange?:(state:"loading"|"loaded"|"failed")=>void;onChooseModel?:(model:string)=>void};

export function BailianDirectoryPicker(props:Scope){
 const key=JSON.stringify([props.scope.userId,props.scope.organizationId,props.member,props.connectionId,props.revision]);
 return <BailianDirectorySession key={key} {...props}/>;
}

const feedback={
 "listed":"",
 "empty":"这一页没有可显示的文本型号。",
 "authentication-rejected":"百炼未接受当前密钥。",
 "permission-denied":"当前密钥没有读取百炼目录的权限。",
 "unavailable":"暂时无法连接百炼目录。",
 "unconfirmed":"无法识别百炼的目录结果。",
 "timeout":"读取百炼目录超时。",
 "throttled":"查询太快，请稍后再试。",
};
function BailianDirectorySession({scope,member,connectionId,revision,disabled,existing,selected,onChooseModel,onDirectoryChange,consumeDirectoryRequest}:Scope){
 useDirectoryRequest(consumeDirectoryRequest,()=>void load(1));
 const [page,setPage]=useState<PlatformBailianDirectoryPage>();
 const [busy,setBusy]=useState(false);
 const [message,setMessage]=useState("");
 const [stale,setStale]=useState(false);
 const request=useRef<AbortController|null>(null);
 useEffect(()=>()=>request.current?.abort(),[]);
 async function load(number:number){
  if(disabled||stale||request.current)return;
  const controller=new AbortController();request.current=controller;
  setBusy(true);setMessage("");onDirectoryChange?.("loading");
  try{
   const reply=await modelRouteRequest(scope,"/platform-channels/"+connectionId+"/bailian-model-directory",platformBailianDirectoryReply,{
    method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({expectedMemberId:member,expectedRevision:revision,page:number}),signal:controller.signal});
   if(controller.signal.aborted)return;
   if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.memberId!==member||
    reply.connectionId!==connectionId||reply.expectedRevision!==revision||reply.result.page!==number)throw new ModelRouteError("CONFLICT",409);
   setMessage(feedback[reply.result.status]);
   if(reply.result.status==="listed"||reply.result.status==="empty"){
    setPage(reply.result);onDirectoryChange?.("loaded");
   }else{setPage(undefined);onDirectoryChange?.("failed");}
  }catch(err){
   if(controller.signal.aborted)return;
   const status=err instanceof ModelRouteError?err.status:0;
   setPage(undefined);onDirectoryChange?.("failed");
   if([401,403,404,409].includes(status))setStale(true);
   setMessage(status===401?"登录已失效，请重新登录。":status===403?"当前登录账号没有读取此目录的权限。":
    status===409||status===404?"账号设置已变化，请刷新后再试。":"暂时无法读取百炼目录。");
  }finally{
   if(request.current===controller){request.current=null;setBusy(false);}
  }
 }
 const locked=disabled||busy||stale;
 return <section aria-label="百炼型号目录" className={styles.directory}>
  <div className={styles.actions}>
   <Button type="button" variant="outline" disabled={locked} onClick={()=>void load(page?.page??1)}>
    {busy?"正在加载…":page?"刷新本页":"从百炼加载"}
   </Button>
  </div>
  <p>仅显示当前业务空间的目录候选，不代表当前密钥能调用。</p>
  {message&&<p role="status">{message}</p>}
  {page&&<>
   {page.models.length>0&&<ul>{page.models.map(model=><li key={model}>
    <Button type="button" size="sm" variant="ghost" disabled={locked||!onChooseModel||existing.includes(model)||selected.has(model)}
     aria-label={"选择型号 "+model} onClick={()=>onChooseModel?.(model)}>
     {model}{existing.includes(model)?" · 已添加":selected.has(model)?" · 已选":""}</Button>
   </li>)}</ul>}
   {(page.page>1||page.hasMore)&&<div className={styles.actions}>
    <Button type="button" size="sm" variant="outline" disabled={locked||page.page<=1} onClick={()=>void load(page.page-1)}>上一页</Button>
    <span>第 {page.page} 页</span>
    <Button type="button" size="sm" variant="outline" disabled={locked||!page.hasMore||page.page>=bailianDirectoryMaxPage} onClick={()=>void load(page.page+1)}>下一页</Button>
   </div>}
   {page.hasMore&&page.page>=bailianDirectoryMaxPage&&<p>已达到目录读取上限，暂时只能选择前面的型号。</p>}
  </>}
 </section>;
}
