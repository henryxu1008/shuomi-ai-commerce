"use client";

import {useLayoutEffect,useRef,useState,useSyncExternalStore} from "react";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {abilityLabels} from "@/lib/contracts/model-abilities";
import {miniKey} from "@/lib/contracts/platform-fixed-mini";
import type {platformChannelList} from "@/lib/contracts/platform-model-channels";
import {textTestReply,type TextTestResult} from "@/lib/contracts/platform-text-test";
import {selectedModelOrigin} from "./platform-selected-model-check";

const {connectionId,credentialRevision,model,modelVersion,ability}=textTestReply.shape.result.shape;
const locator=z.strictObject({connectionId,credentialRevision,model,modelVersion,ability,requestKey:miniKey});
type Locator=z.infer<typeof locator>;
const recent=z.array(locator).max(10);
const eventName="platform-test-receipts";
function slot(scope:ModelRouteScope,member:string){
 return JSON.stringify([eventName,scope.organizationId,scope.userId,member]);
}
function snapshot(key:string){
 try{
  const raw=sessionStorage.getItem(key)??"[]";
  return raw.length<=16384?raw:null;
 }catch{return null}
}
function entries(raw:string|null){
 if(raw===null)return;
 try{
  const parsed=recent.safeParse(JSON.parse(raw));
  if(parsed.success&&new Set(parsed.data.map(item=>item.requestKey)).size===parsed.data.length)return parsed.data;
 }catch{/* Corrupt browser storage cannot establish a receipt. */}
}
function subscribe(refresh:()=>void){
 window.addEventListener(eventName,refresh);
 return ()=>window.removeEventListener(eventName,refresh);
}

// A tab-local shortcut only. Never read, replace or clear pending request slots.
export function rememberPlatformTest(scope:ModelRouteScope,member:string,requestKey:string,result:TextTestResult){
 if(result.status==="ready"||result.status==="unavailable"||result.reason==="not-recorded")return;
 try{
  const {connectionId,credentialRevision,model,modelVersion,ability}=result;
  const item=locator.parse({connectionId,credentialRevision,model,modelVersion,ability,requestKey});
  const key=slot(scope,member),previous=entries(snapshot(key))??[];
  sessionStorage.setItem(key,JSON.stringify([item,...previous.filter(row=>row.requestKey!==requestKey)].slice(0,10)));
  window.dispatchEvent(new Event(eventName));
 }catch{/* This convenience history must never change the test outcome. */}
}

export function testUsage(result:TextTestResult,includeFee=true){
 const quantity=result.images?`已生成 ${result.images} 张图片`:result.usage?`输入 ${result.usage.input}、输出 ${result.usage.output} token`:"";
 const fee=includeFee&&result.costMicros!==undefined&&result.currency?
  "参考费 "+(result.currency==="CNY"?"¥":"US$")+(result.costMicros/1e6).toFixed(6):"";
 return [quantity,fee].filter(Boolean).join(" · ");
}

type Props={scope:ModelRouteScope;member:string;connections:z.infer<typeof platformChannelList>["channels"]};
export function PlatformTestUsage({scope,member,connections}:Props){
 const key=slot(scope,member);
 const raw=useSyncExternalStore(subscribe,()=>snapshot(key),()=>"[]");
 const records=entries(raw);
 const rows=records?.map(item=>{
  const row=connections.find(({connection:c})=>c.connectionId===item.connectionId&&c.revision===item.credentialRevision);
  // Price association may advance an enrolled version. Validate the receipt
  // against the original version, never project it onto the new version.
  if(!row?.connection.registration||!selectedModelOrigin(row,item.model))return null;
  return <Receipt key={JSON.stringify([key,item])} item={item} scope={scope} member={member} name={row.connection.registration.name}/>;
 }).filter(Boolean);
 return <section aria-label="平台测试用量" className="grid gap-2">
  <h2 className="font-medium">平台测试用量</h2>
  <p className="text-sm text-muted-foreground">仅列出本标签页最近 10 次仍可核对的测试，不是完整账单。查看原记录不会重新测试。</p>
  {rows?.length?<ol className="divide-y">{rows}</ol>:<p className="text-sm">{records?"本标签页暂无可核对的测试。":"无法读取本标签页的测试记录。"}</p>}
 </section>;
}

function Receipt({scope,member,item,name}:Omit<Props,"connections">&{item:Locator;name:string}){
 const active=useRef<AbortController|null>(null);
 const [message,setMessage]=useState<string|null>("");
 const {connectionId,model,modelVersion,credentialRevision,ability,requestKey}=item;
 const label=ability==="commerce-action-v1"||ability==="commerce-action-v2"?"经营动作协议":abilityLabels[ability??"text"];
 useLayoutEffect(()=>()=>active.current?.abort(),[]);
 async function lookup(){
  if(active.current)return;
  const controller=new AbortController();
  active.current=controller;setMessage(null);
  try{
   const query=new URLSearchParams({model,requestKey,...ability?{ability}:{}});
   const reply=await modelRouteRequest(scope,"/platform-channels/"+connectionId+"/text-test?"+query,textTestReply,{
    headers:{"X-Expected-Member-ID":member},signal:controller.signal,
   });
   controller.signal.throwIfAborted();
   const r=reply.result;
   if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.memberId!==member||reply.requestKey!==requestKey||
    r.connectionId!==connectionId||r.model!==model||r.modelVersion!==modelVersion||r.credentialRevision!==credentialRevision||
    r.ability!==ability||r.status==="ready"||r.status==="unavailable")throw new Error();
   setMessage(r.status==="unknown"?"用量与费用待核实。":(r.status==="verified"?"测试成功。":"测试失败。")+(testUsage(r)||"用量与费用待核实。"));
  }catch{
   if(!controller.signal.aborted)setMessage("无法核对原测试，请刷新页面后再查看。");
  }finally{active.current=null}
 }
 return <li className="flex flex-wrap items-center gap-2 py-2 text-sm">
  <span className="min-w-0 flex-1 wrap-anywhere">{name} · {model} · {label}</span>
  <Button type="button" variant="outline" size="sm" disabled={message===null} onClick={lookup}>查看用量</Button>
  <span className="basis-full" role="status">{message??"正在核对…"}</span>
 </li>;
}
