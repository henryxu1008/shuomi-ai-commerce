"use client";

import {useLayoutEffect,useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {z} from "zod";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {modelSettingsReply,sameSettings,saveModelSettingsDraft,type SettingsSource,type PlatformModelSettings,type SettingsEpoch} from "@/lib/contracts/platform-model-settings-draft";
import {useResourcePending} from "../resources/resource-pending";

const pendingSchema=z.strictObject({key:z.uuidv4(),input:saveModelSettingsDraft});
export function usePlatformModelSettingsDraft(scope:ModelRouteScope,memberId:string,connectionId:string,source:SettingsSource,model:string,enabled:boolean,epoch:SettingsEpoch){
 const identity=JSON.stringify([scope.userId,scope.organizationId,memberId,connectionId,source,model,enabled,epoch.registrationRevision,epoch.credentialRevision,epoch.generation]);
 const active=useRef(identity);useLayoutEffect(()=>{active.current=identity;return ()=>{active.current=""}},[identity]);
 const root="/platform-channels/"+encodeURIComponent(connectionId)+"/model-settings-draft";
 const headers={"X-Expected-Member-ID":memberId};
 const storage=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},
   ["platform-model-settings-v1",memberId,connectionId,source,model],pendingSchema,{storage:"session",maxLength:2048});
 const request=useRef(false);
 const [missing,setMissing]=useState("");
 const [status,setStatus]=useState({identity:"",busy:false,error:""});
 const exact=(r:z.infer<typeof modelSettingsReply>,cmd?:z.infer<typeof pendingSchema>)=>{
   if(r.organizationId!==scope.organizationId||r.actorId!==scope.userId||r.memberId!==memberId||r.result.connectionId!==connectionId||r.result.source!==source||r.result.model!==model||r.requestKey!==cmd?.key||
     cmd&&(r.result.revision===cmd.input.expectedRevision||r.result.originVersion!==cmd.input.originVersion||!sameSettings(r.result.settings,cmd.input.settings)))throw new ModelRouteError(cmd?"OUTCOME_UNKNOWN":"UNAVAILABLE");
   return r.result;
 };
 const current=useQuery({queryKey:["platform-settings-draft",identity],enabled:enabled&&!!memberId,retry:false,refetchOnWindowFocus:false,gcTime:0,
   queryFn:async({signal})=>exact(await modelRouteRequest(scope,root+"?"+new URLSearchParams({source,model,...epoch}),modelSettingsReply,{headers,signal}))});
 const view=enabled&&!current.isError?current.data:undefined;
 const failure=(message:string):never=>{if(active.current===identity)setStatus({identity,busy:false,error:message});throw new Error(message)};
 async function refresh(){
   if(active.current!==identity||!enabled)return;
   const result=await current.refetch();if(result.isError)failure("暂时无法读取当前型号的草稿。");
   if(active.current===identity)setStatus({identity,busy:false,error:""});
 }
 async function save(settings:PlatformModelSettings){
   if(active.current!==identity||!enabled||request.current||!view||!storage.ready||storage.error||storage.read())return failure("当前不能保存。请先刷新，或查询上次保存的回执。");
   const cmd=pendingSchema.parse({key:crypto.randomUUID(),input:{source,model,originVersion:view.originVersion,expectedRevision:view.revision,expectedMemberId:memberId,settings}});
   request.current=true;setStatus({identity,busy:true,error:""});
   try{
    setMissing("");try{storage.persist(cmd)}catch{return failure("保存记录无法写入本机，未提交。")}
    try{exact(await modelRouteRequest(scope,root+"/save",modelSettingsReply,{method:"POST",headers:{"Content-Type":"application/json","Idempotency-Key":cmd.key},body:JSON.stringify(cmd.input)}),cmd)}
    catch(e){if(e instanceof ModelRouteError&&[[400,"INVALID"],[403,"FORBIDDEN"],[404,"NOT_FOUND"],[409,"CONFLICT"],[409,"ORGANIZATION_CONTEXT_CHANGED"]].some(([status,code])=>status===e.status&&code===e.code)){storage.clear(cmd);return failure(e.status===409?"型号或设置已变化，请刷新后核对草稿。":"没有保存此型号设置的权限，或型号已不存在。")};return failure("未收到确切保存回执。请查原记录，不会重新提交。")}
    storage.clear(cmd);if(active.current===identity)await refresh();
   }finally{request.current=false}
 }
 async function recover(){
   const cmd=storage.read();if(active.current!==identity||!enabled||request.current||!cmd)return failure("没有可查的原保存记录。");
   request.current=true;setMissing("");setStatus({identity,busy:true,error:""});
   try{try{exact(await modelRouteRequest(scope,root+"/receipts/"+cmd.key,modelSettingsReply,{headers}),cmd)}
      catch(e){if(active.current===identity&&e instanceof ModelRouteError&&e.status===404&&e.code==="NOT_FOUND")setMissing(identity+":"+cmd.key);return failure("尚未找到可核对的原回执。不会重复提交。")}
    storage.clear(cmd);if(active.current===identity)await refresh();
   }finally{request.current=false}
 }
 async function stopWaiting(){
  const cmd=storage.read();
  if(active.current!==identity||!enabled||request.current||!cmd||missing!==identity+":"+cmd.key)return failure("请先核对原回执。");
  request.current=true;setStatus({identity,busy:true,error:""});
  try{await refresh();if(active.current!==identity)return;storage.clear(cmd);setMissing("");}finally{request.current=false}
 }
 return {canStopWaiting:!!storage.command&&missing===identity+":"+storage.command.key,stopWaiting,view,busy:enabled&&(current.isFetching||(status.identity===identity&&status.busy)),pending:!!storage.command,
   error:status.identity===identity&&status.error||storage.error&&"保存记录暂不可读。"||enabled&&current.isError&&"暂时无法读取当前型号的设置草稿。"||"",save,recover,refresh};
}
