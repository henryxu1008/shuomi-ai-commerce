import {useEffect, useEffectEvent, useState} from "react";
import type {z} from "zod";
import type {shopifyChannelResult} from "@/lib/contracts/shopify-channel";

export function awaitingChannel(channel?: z.infer<typeof shopifyChannelResult>){
  if(!channel)return true;
  if(channel.published||channel.canContinue||channel.recoveryAvailable||channel.recoveryContinuation)return false;
  const phase=channel.active?channel.publication:channel.activation;
  return phase==="claimed"||phase==="outcome_unknown";
}

// Poll only the original result. Never replay a confirmation or advance a stage.
export function useShopifyRecheck(identity:string|undefined, read:()=>Promise<void>){
  const check=useEffectEvent(read);
  const [finished,setFinished]=useState<string>();
  useEffect(()=>{
    if(!identity)return;
    let cancelled=false;
    let timer:number;
    const delays=[800,1800,3500];
    function schedule(index:number){
      timer=window.setTimeout(async()=>{
        if(cancelled)return;
        if(document.visibilityState!=="hidden")await check();
        if(cancelled)return;
        if(index+1<delays.length)schedule(index+1);
        else setFinished(identity);
      },delays[index]);
    }
    schedule(0);
    return ()=>{cancelled=true;window.clearTimeout(timer);};
  },[identity]);
  return !!identity&&finished!==identity;
}

export function ShopifySteps({stage}:{stage:number}){
  return <ol aria-label="刊登进度" className="grid grid-cols-3 gap-2 text-sm">
    {["核对商品","创建草稿","发布到店面"].map((title,i)=>
      <li key={title} aria-current={i===stage?"step":undefined}
        className={"border-t-2 pt-2 "+(i<stage?"border-emerald-600":i===stage?"border-primary font-semibold":"border-border text-muted-foreground")}>
        {i<stage?"✓ ":i+1+". "}{title}
      </li>)}
  </ol>;
}
