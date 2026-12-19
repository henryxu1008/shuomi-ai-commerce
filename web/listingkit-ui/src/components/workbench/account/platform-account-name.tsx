"use client";

import {useEffect,useRef,useState} from "react";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {channelRegistration,channelTemplate} from "@/lib/contracts/channel-credentials";
import {matchesPlatformAccountName,platformAccountNameInput,platformAccountNameReceipt} from "@/lib/contracts/platform-model-channels";
import {useResourcePending} from "../resources/resource-pending";
import styles from "./platform-model-workspace.module.css";
import workspace from "./provider-model-workspace.module.css";

export type PlatformAccountNameOptions={
 scope:ModelRouteScope;member:string;registration:z.infer<typeof channelRegistration>;refresh:()=>Promise<void>;
};
const pendingName=z.strictObject({key:z.uuid(),command:platformAccountNameInput,template:channelTemplate});
type PendingName=z.infer<typeof pendingName>;

export function PlatformAccountName({scope,member,registration,refresh}:PlatformAccountNameOptions) {
 const pending=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},
  ["platform-account-name",member,registration.connectionId],pendingName,{storage:"session",maxLength:1024});
 const [edit,setEdit]=useState<{name:string;revision:string;template:PendingName["template"]}>();
 const [busy,setBusy]=useState(false);
 const [message,setMessage]=useState("");
 const active=useRef<AbortController|null>(null);
 const trigger=useRef<HTMLButtonElement>(null),refocus=useRef(false);
 useEffect(()=>()=>active.current?.abort(),[]);
 useEffect(()=>{if(!edit&&!pending.command&&refocus.current){refocus.current=false;trigger.current?.focus()}},[edit,pending.command]);
 const path="/platform-channels/"+registration.connectionId+"/name";
 const draft=platformAccountNameInput.safeParse({expectedMemberId:member,input:{name:edit?.name.trim(),expectedRevision:edit?.revision}});

 async function run(original:PendingName,send:boolean) {
  if(active.current||original.command.expectedMemberId!==member)return;
  const controller=new AbortController();
  active.current=controller;setBusy(true);setMessage("");
  try{
   const reply=await modelRouteRequest(scope,send?path:path+"/receipts/"+original.key,platformAccountNameReceipt,send?{
    method:"POST",headers:{"Content-Type":"application/json","Idempotency-Key":original.key},body:JSON.stringify(original.command),signal:controller.signal,
   }:{headers:{"X-Expected-Member-ID":member},signal:controller.signal});
   if(controller.signal.aborted)return;
   if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.requestKey!==original.key||
    reply.result.connectionId!==registration.connectionId||reply.result.template!==original.template||
    !matchesPlatformAccountName(original.command,reply))throw new ModelRouteError("OUTCOME_UNKNOWN");
   pending.clear(original);refocus.current=true;setEdit(undefined);
   setMessage("名称已保存。");
   try{await refresh()}catch{if(!controller.signal.aborted)setMessage("名称已保存，列表暂未刷新。请刷新后查看。")}
  }catch(error){
   if(controller.signal.aborted)return;
   const code=error instanceof ModelRouteError?error.code:"UNAVAILABLE";
   if(send&&error instanceof ModelRouteError&&error.status>=400&&error.status<500&&
    ["INVALID","CONFLICT","FORBIDDEN","NOT_FOUND","AUTHENTICATION_REQUIRED","ORGANIZATION_CONTEXT_CHANGED","IDENTITY_CONTEXT_CHANGED"].includes(code)){
    try{pending.clear(original)}catch{setMessage("无法清除原保存，请重新打开后查询。");return}
    if(code==="CONFLICT"){
     refocus.current=true;setEdit(undefined);
     setMessage("名称刚被更新，请重新确认后再修改。");
     try{await refresh()}catch{if(!controller.signal.aborted)setMessage("名称刚被更新，请刷新后再修改。")}
    }else setMessage(code==="INVALID"?"请检查填写的名称。":"当前无法修改此账号的名称。");
   }else setMessage(code==="NOT_FOUND"?"暂未找到原保存结果，请稍后再查。未重新提交。":
    code==="FORBIDDEN"?"当前无权查询这次保存。":"暂未确认是否保存，请查询原结果。");
  }finally{if(active.current===controller)active.current=null;if(!controller.signal.aborted)setBusy(false)}
 }
 function save(){
  if(active.current||pending.command||!pending.ready||!edit||!draft.success||draft.data.input.name===registration.name)return;
  const original={key:crypto.randomUUID(),command:draft.data,template:edit.template};
  try{pending.persist(original);void run(original,true)}catch{setMessage("暂时无法保存，请刷新后再试。")}
 }
 return <div className={styles.accountNameEditor}>
  {pending.command?<Button type="button" variant="outline" disabled={busy} onClick={()=>{if(pending.command)void run(pending.command,false)}}>
   {busy?"正在保存或查询…":"查询原保存结果"}</Button>:
   edit?<form onSubmit={event=>{event.preventDefault();save()}}>
    <label htmlFor="platform-account-display-name">显示名称</label>
    <input id="platform-account-display-name" maxLength={128} autoFocus value={edit.name}
     onChange={event=>setEdit({...edit,name:event.currentTarget.value})}/>
    <div className={workspace.settingActions}>
     <Button type="submit" disabled={busy||!draft.success||draft.data.input.name===registration.name}>保存名称</Button>
     <Button type="button" variant="ghost" onClick={()=>{refocus.current=true;setEdit(undefined);setMessage("")}}>取消修改</Button>
    </div>
   </form>:
   <Button ref={trigger} type="button" variant="outline" disabled={!pending.ready} onClick={()=>{setMessage("");setEdit({
    name:registration.name,revision:registration.revision,template:registration.template,
   })}}>修改名称</Button>}
  {pending.error&&<p role="status">暂时无法核对之前的保存，请刷新后再操作。</p>}
  {message&&<p role="status">{message}</p>}
 </div>;
}
