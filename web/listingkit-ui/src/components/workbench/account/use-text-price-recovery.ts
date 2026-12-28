"use client";

import {useEffect,useEffectEvent,useState} from "react";
import type {z} from "zod";
import {useQueryClient} from "@tanstack/react-query";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {type platformChannelList,recoveredTextPrice} from "@/lib/contracts/platform-model-channels";

type Channel=z.infer<typeof platformChannelList>["channels"][number];
type Status=z.infer<typeof recoveredTextPrice>["result"]["status"]|"unavailable";
const messages={
 pending:"参考价暂未关联，请核对「参考价格与汇率」或稍后刷新。",
 changed:"账号或型号已变化，请刷新页面核对配置。",
 conflict:"存在其他参考价，已保留原价，请联系平台管理员核对。",
 unconfirmed:"无法核实原报价，请联系平台管理员核对参考价。",
 unavailable:"无法确认参考价是否已关联，请刷新页面核对账号和权限。",
 linked:"已关联参考价，请刷新页面确认。",
};
type Attempt={status:Status;count:number;after:number};
const delays=[15000,60000];

// The list is the server-authorized work set. Never turn a local receipt,
// a missing price alone or a business invocation into a new request.
export function useTextPriceRecovery(scope:ModelRouteScope,member:string,channels:Channel[]|undefined,enabled:boolean,refresh:()=>void){
 const {organizationId,userId}=scope;
 const [attempts,setAttempts]=useState<Record<string,Attempt>>({});
 const [running,setRunning]=useState<string>();
 const client=useQueryClient();
 const reload=useEffectEvent(refresh);
 function key(row:Channel,model:string,modelVersion:string){
  const {connectionId,revision,registration}=row.connection;
  return JSON.stringify([organizationId,userId,member,connectionId,revision,registration?.revision,model,modelVersion]);
 }
 const keyFor=useEffectEvent(key);

 useEffect(()=>{
  if(!channels||!member||!enabled)return;
  const queue=channels.flatMap(row=>{
   if(!row.connection.enabled||!row.connection.keyPresent)return [];
   return (row.pendingTextPrices??[]).map(item=>{
    const id=keyFor(row,item.model,item.modelVersion);
    const previous=attempts[id];
    return {id,item,connection:row.connection,count:previous?.count??0,after:previous?.after??0};
   });
  }).filter(item=>Number.isFinite(item.after)).sort((a,b)=>a.after-b.after);
  if(!queue.length)return;
  // Serialize writes to the shared price book. Retry transient failures at
  // most twice per target, even across repeated network and focus events.
  const {id,item,connection,count,after}=queue[0];
  const controller=new AbortController();
  let timer:number,started=false;
  const available=()=>navigator.onLine&&document.visibilityState==="visible";
  function schedule(event?:Event){
   window.clearTimeout(timer);
   if(!started&&available())timer=window.setTimeout(run,event?.type==="online"?200:Math.max(200,after-Date.now()));
  }
  async function run(){
   if(started||!available())return;
   started=true;setRunning(id);
   const {connectionId,revision:credentialRevision}=connection;
   let status:Status;
   try{
    const response=await modelRouteRequest({organizationId,userId},"/platform-channels/"+connectionId+"/recover-text-price",recoveredTextPrice,{
     method:"POST",signal:controller.signal,headers:{"Content-Type":"application/json","Idempotency-Key":crypto.randomUUID(),"X-Expected-Member-ID":member},
     body:JSON.stringify({...item,credentialRevision,expectedMemberId:member}),
    });
    status=response.result.status;
   }catch(error){
    status=error instanceof ModelRouteError&&error.status<500?"unavailable":"pending";
   }
   if(controller.signal.aborted)return;
   const next=status==="pending"&&count<delays.length?Date.now()+delays[count]:Infinity;
   setAttempts(old=>({...old,[id]:{count:count+1,after:next,status}}));
   setRunning(undefined);
   if(status==="changed"){
    void client.invalidateQueries({queryKey:["model-abilities","platform",organizationId,userId,member,connectionId,credentialRevision,item.model,item.modelVersion],exact:true});
   }
   if(status==="linked"||status==="pending"||status==="conflict"||status==="changed")reload();
  }
  schedule();
  window.addEventListener("online",schedule);
  document.addEventListener("visibilitychange",schedule);
  return ()=>{
   window.clearTimeout(timer);controller.abort();
   window.removeEventListener("online",schedule);
   document.removeEventListener("visibilitychange",schedule);
   if(started)setRunning(undefined);
  };
 },[enabled,channels,member,organizationId,userId,attempts,client]);

 function notice(row:Channel,model:string){
  const item=row.pendingTextPrices?.find(item=>item.model===model);
  if(!item)return;
  const id=key(row,model,item.modelVersion);
  // A confirmed change can invalidate the previous test. Let the newly
  // authorized detail decide which capabilities can be tested manually.
  if(attempts[id]?.status==="changed")return;
  const message=messages[attempts[id]?.status]??"联网后将自动关联参考价。";
  return "文字回复已通过，无需重复测试。"+(running===id?"正在关联参考价。":message);
 }
 // A manual test of a changed snapshot has a new receipt even when the
 // registration has not advanced. Ordinary list refreshes keep the retry cap.
 function afterTest(row:Channel,model:string){
  const item=row.pendingTextPrices?.find(item=>item.model===model);
  if(!item)return;
  const id=key(row,model,item.modelVersion);
  setAttempts(old=>{
   if(old[id]?.status!=="changed")return old;
   const next={...old};
   delete next[id];
   return next;
  });
 }
 return {busy:!!running,notice,afterTest};
}
