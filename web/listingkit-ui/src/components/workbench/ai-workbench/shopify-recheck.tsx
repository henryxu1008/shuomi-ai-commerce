import {useEffect, useEffectEvent, useMemo, useState} from "react";
import type {z} from "zod";
import type {shopifyChannelResult} from "@/lib/contracts/shopify-channel";

export function awaitingChannel(channel?: z.infer<typeof shopifyChannelResult>){
  if(!channel)return true;
  if(channel.published||channel.canContinue||channel.recoveryAvailable||channel.recoveryContinuation)return false;
  const phase=channel.active?channel.publication:channel.activation;
  return phase==="claimed"||phase==="outcome_unknown";
}

const shortDelays=[800,1800,3500];
// Queued uploads include image staging. Cover the writer's one-minute lease
// with increasingly sparse reads. Unknown outcomes and later stages stay short.
const draftDelays=[...shortDelays,3500,5000,7500,10000,13000,16000];

// Poll only the original result. Never replay a confirmation or advance a stage.
export function useShopifyRecheck(identity:string|undefined, read:()=>Promise<void|false>, waitingForDraft=false){
  const check=useEffectEvent(read);
  // A transient read error must not restart the budget for the same operation.
  const activeDelays=useEffectEvent(()=>waitingForDraft?draftDelays:shortDelays);
  const run=useMemo(()=>identity?{identity}:undefined,[identity]);
  const [finished,setFinished]=useState<typeof run>();
  useEffect(()=>{
    if(!run)return;
    let cancelled=false;
    let index=0;
    let timer=window.setTimeout(poll,shortDelays[0]);
    async function poll(){
      if(cancelled)return;
      if(document.visibilityState==="hidden"){
        document.addEventListener("visibilitychange",poll,{once:true});
        return;
      }
      const delays=activeDelays();
      if(index>=delays.length){setFinished(run);return;}
      const skipped=await check()===false;
      if(cancelled)return;
      if(!skipped)index++;
      if(index===delays.length)setFinished(run);
      else timer=window.setTimeout(poll,skipped?delays[0]:delays[index]);
    }
    return ()=>{
      cancelled=true;
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange",poll);
    };
  },[run]);
  return !!run&&finished!==run;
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
