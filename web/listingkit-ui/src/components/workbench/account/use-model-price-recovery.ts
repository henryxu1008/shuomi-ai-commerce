"use client";

import {useEffect,useEffectEvent,useRef,useState} from "react";
import type {z} from "zod";
import {useIsFetching,useQueryClient} from "@tanstack/react-query";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {type platformChannelList,recoveredTextPrice} from "@/lib/contracts/platform-model-channels";
import {type AbilitiesReply,matchesAbilityPrice,recoveredAbilityPrice} from "@/lib/contracts/model-abilities";

type Channel=Pick<z.infer<typeof platformChannelList>["channels"][number],"connection"|"pendingTextPrices"|"pendingAbilityPrices">;
type Recovery=z.infer<typeof recoveredAbilityPrice>;
type Status=z.infer<typeof recoveredTextPrice>["result"]["status"]|Recovery["status"]|"unavailable";
const messages:Partial<Record<Status,string>>={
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
export function useModelPriceRecovery(scope:ModelRouteScope,member:string,owner:"enterprise"|"platform",channels:Channel[]|undefined,enabled:boolean,refresh:(priceBook:boolean)=>void){
 const {organizationId,userId}=scope;
 const [attempts,setAttempts]=useState<Record<string,Attempt>>({});
 const [running,setRunning]=useState<string>();
 const confirmed=useRef(new Set<string>());
 const previous=useRef(new Set<string>());
 const client=useQueryClient();
 const readingDetail=useIsFetching({queryKey:["model-abilities",owner,organizationId,userId,member]})>0;
 const reload=useEffectEvent(refresh);
 function key(row:Channel,model:string,modelVersion:string,ability?:Recovery["ability"]){
  const {connectionId,revision,registration}=row.connection;
  return JSON.stringify([organizationId,userId,member,owner,connectionId,revision,registration?.revision,model,modelVersion,ability]);
 }
 const keyFor=useEffectEvent(key);

 useEffect(()=>{
  if(!channels||!member||!enabled||readingDetail)return;
  const pending=channels.flatMap(row=>{
   if(!row.connection.enabled||!row.connection.keyPresent||row.connection.readOnly)return [];
   const enqueue=(item:{model:string;modelVersion:string},ability?:Recovery["ability"])=>{
    const id=keyFor(row,item.model,item.modelVersion,ability);
    const previous=attempts[id];
    return {id,item,ability,connection:row.connection,count:previous?.count??0,after:previous?.after??0};
   };
   return [
    ...(owner==="platform"?(row.pendingTextPrices??[]).map(item=>enqueue(item)):[]),
    ...(row.pendingAbilityPrices??[]).flatMap(({model,modelVersion,abilities})=>
     abilities.map(ability=>enqueue({model,modelVersion},ability))),
   ];
  });
  // A confirmed lookup stays suppressed while a stale list still includes
  // it. Once absent, a later expiry of the same rate gets a fresh retry budget.
  const listed=new Set(pending.map(item=>item.id));
  for(const id of confirmed.current)if(!listed.has(id))confirmed.current.delete(id);
  // Shared public rates can clear a second account's pending item. Refresh
  // only its own open detail, never copy a different account's proof or rate.
  const prior=previous.current;
  previous.current=listed;
  if([...prior].some(id=>!listed.has(id))){
   const active=client.getQueryCache().findAll({type:"active",queryKey:["model-abilities",owner,organizationId,userId,member]});
   for(const {queryKey} of active){
    const data=client.getQueryData<AbilitiesReply>(queryKey);
    if(!data)continue;
    const row=channels.find(({connection:c})=>c.connectionId===data.connectionId&&c.revision===data.credentialRevision&&
     c.enabled&&c.keyPresent&&!c.readOnly);
    if(!row)continue;
    const cleared=(ability:Recovery["ability"])=>{
     const id=keyFor(row,data.model,data.modelVersion,ability);
     return prior.has(id)&&!listed.has(id);
    };
    if(data.textPricePending&&cleared("text")||data.abilities.some(item=>item.pricePending&&cleared(item.ability)))
     void client.invalidateQueries({queryKey,exact:true});
   }
  }
  const queue=pending.filter(item=>!confirmed.current.has(item.id)&&Number.isFinite(item.after)).sort((a,b)=>a.after-b.after);
  if(!queue.length)return;
  // Serialize writes to the shared price book. Retry transient failures at
  // most twice per target, even across repeated network and focus events.
  const {id,item,ability,connection,count,after}=queue[0];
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
    if(ability){
     const path=(owner==="enterprise"?"/managed-channels/":"/platform-channels/")+connectionId+"/abilities?";
     const target={...item,recover:ability,credentialRevision};
     const reply=await modelRouteRequest({organizationId,userId},path+new URLSearchParams(target),recoveredAbilityPrice,{
      method:"GET",signal:controller.signal,headers:{"X-Expected-Member-ID":member},
     });
     if(reply.organizationId!==organizationId||reply.actorId!==userId||reply.memberId!==member||
      reply.connectionId!==connectionId||!matchesAbilityPrice(reply,target))throw new ModelRouteError("CONFLICT",409);
     status=reply.status;
    }else{
     const response=await modelRouteRequest({organizationId,userId},"/platform-channels/"+connectionId+"/recover-text-price",recoveredTextPrice,{
      method:"POST",signal:controller.signal,headers:{"Content-Type":"application/json","Idempotency-Key":crypto.randomUUID(),"X-Expected-Member-ID":member},
      body:JSON.stringify({...item,credentialRevision,expectedMemberId:member}),
     });
     status=response.result.status;
    }
   }catch(error){
    status=error instanceof ModelRouteError&&error.status<500?"unavailable":"pending";
   }
   if(controller.signal.aborted)return;
   const next=status==="pending"&&count<delays.length?Date.now()+delays[count]:Infinity;
   if(status==="current")confirmed.current.add(id);
   setAttempts(old=>{
    const updated={...old};
    if(status==="current")delete updated[id];
    else updated[id]={count:count+1,after:next,status};
    return updated;
   });
   setRunning(undefined);
   const queryKey=["model-abilities",owner,organizationId,userId,member,connectionId,credentialRevision,item.model,item.modelVersion];
   if(ability){
    // The active detail reloads its own inventory. Never open a hidden
    // model or look up any other ability just to refresh its list entry.
    if(status==="current"||status==="changed"||status==="blocked"){
     if(client.getQueryCache().find({queryKey,exact:true})?.isActive())void client.invalidateQueries({queryKey,exact:true});
     else reload(false);
    }
   }else{
    if(status==="changed")void client.invalidateQueries({queryKey,exact:true});
    if(status==="linked"||status==="pending"||status==="conflict"||status==="changed")reload(true);
   }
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
 },[enabled,channels,member,owner,organizationId,userId,attempts,client,readingDetail]);

 function notice(row:Channel,model:string){
  const item=row.pendingTextPrices?.find(item=>item.model===model);
  if(!item)return;
  const id=key(row,model,item.modelVersion);
  // A confirmed change can invalidate the previous test. Let the newly
  // authorized detail decide which capabilities can be tested manually.
  const status=attempts[id]?.status;
  if(status==="changed")return;
  const message=messages[status]??"联网后将自动关联参考价。";
  return "文字回复已通过，无需重复测试。"+(running===id?"正在关联参考价。":message);
 }
 // A manual test of a changed snapshot has a new receipt even when the
 // registration has not advanced. Ordinary list refreshes keep the retry cap.
 function afterTest(row:Channel,model:string){
  const item=row.pendingTextPrices?.find(item=>item.model===model);
  const rates=row.pendingAbilityPrices?.find(item=>item.model===model);
  const ids=rates?.abilities.map(ability=>key(row,model,rates.modelVersion,ability))??[];
  if(item)ids.push(key(row,model,item.modelVersion));
  if(!ids.length)return;
  setAttempts(old=>{
   if(!ids.some(id=>old[id]?.status==="changed"))return old;
   const next={...old};
   for(const id of ids)if(old[id]?.status==="changed")delete next[id];
   return next;
  });
 }
 return {busy:!!running,notice,afterTest};
}
