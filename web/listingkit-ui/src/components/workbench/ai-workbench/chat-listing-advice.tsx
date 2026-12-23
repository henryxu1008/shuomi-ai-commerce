"use client";

import {useLayoutEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {configurationRequest,type ConfigurationScope} from "@/lib/api/agent-configuration";
import {readListingAdvice,type AdviceReference} from "@/lib/api/product-selection";
import {selectionRecentSchema,type ListingAdvice} from "@/lib/contracts/product-selection";
import {factLabel,listingFactValue,uncertainSourceNote} from "@/lib/contracts/product-selection-fact-label";
import type {z} from "zod";

export type AdviceChoice={ref:AdviceReference;result:Extract<ListingAdvice,{status:"selectable"}>};
export async function recheckChoice(scope:ConfigurationScope,choice:AdviceChoice,signal:AbortSignal){
  const fresh=await readListingAdvice(scope,choice.ref,signal);
  if(fresh.status!=="selectable"||fresh.overview!==choice.result.overview||
    JSON.stringify(fresh.recommendation)!==JSON.stringify(choice.result.recommendation))
    throw Error("选品建议已变更");
}
const phases={human_review_required:"待人工判断",running:"分析中",interrupted:"已中断",stopped:"已停止"};
type Recent=z.infer<typeof selectionRecentSchema>;

// No history or product data is fetched until the operator opens this chooser.
// The parent keys its lifetime to the exact actor/member/conversation/message.
export function ChatListingAdvice({scope,disabled,onChoose,onReset}:{
  scope:ConfigurationScope;disabled:boolean;onChoose:(choice:AdviceChoice)=>void;onReset:()=>void
}){
  const [open,setOpen]=useState(false),[page,setPage]=useState<Recent>(),[cursor,setCursor]=useState("");
  const [read,setRead]=useState<{ref:AdviceReference;result:ListingAdvice}>(),[loading,setLoading]=useState(false),[error,setError]=useState("");
  const active=useRef<AbortController|null>(null);
  useLayoutEffect(()=>()=>active.current?.abort(),[]);
  function clear(){active.current?.abort();active.current=null;setLoading(false);setPage(undefined);setRead(undefined);setError("");}
  async function fetchOne(fn:(signal:AbortSignal)=>Promise<void>){
    active.current?.abort();const op=new AbortController();active.current=op;setLoading(true);setError("");
    try{await fn(op.signal);}catch{
      if(!op.signal.aborted){setRead(undefined);setPage(undefined);onReset();setError("无法核实这份选品记录或当前权限。可重新查看，也可从我的数据手动选择。");}
    }finally{if(active.current===op){active.current=null;setLoading(false);}}
  }
  function recent(after:string){
    clear();onReset();setCursor(after);setOpen(true);
    const query=new URLSearchParams({pageSize:"5"});if(after)query.set("cursor",after);
    void fetchOne(async signal=>{
      const data=await configurationRequest(scope,"product.selection.agent/recent-runs?"+query,selectionRecentSchema,{signal});
      if(!signal.aborted)setPage(data);
    });
  }
  function inspect(ref:AdviceReference){
    setRead(undefined);onReset();
    void fetchOne(async signal=>{
      const result=await readListingAdvice(scope,ref,signal);
      if(!signal.aborted)setRead({ref,result});
    });
  }
  function choose(){
    if(disabled||loading||!read||read.result.status!=="selectable")return;
    const choice={ref:read.ref,result:read.result};
    void fetchOne(async signal=>{
      await recheckChoice(scope,choice,signal);if(signal.aborted)return;
      clear();setOpen(false);onChoose(choice);
    });
  }
  const result=read?.result,recommendation=result?.status!=="no_advice"?result?.recommendation:undefined;
  return <div className="min-w-0 space-y-2 [overflow-wrap:anywhere]">
    <Button type="button" variant="link" size="sm" disabled={disabled} aria-expanded={open}
      onClick={()=>{if(open){clear();setOpen(false);}else recent("");}}>从已有选品建议选择</Button>
    {open&&<section aria-label="已有选品建议" className="space-y-2 rounded-md border p-3">
      {loading&&<p role="status">正在核对选品记录…</p>}
      {error&&<><p role="alert">{error}</p><Button type="button" size="sm" variant="outline" onClick={()=>recent("")}>重新查看记录</Button></>}
      {page&&<><ul className="space-y-1">{page.items.map(row=><li key={row.runId}>
        <Button type="button" size="sm" variant="outline" disabled={loading||disabled} onClick={()=>inspect(row)}>
          {new Date(row.startedAt).toLocaleString("zh-CN")} · {phases[row.phase]}
        </Button></li>)}</ul>{!page.items.length&&<p>没有可查看的选品记录。可从我的数据手动选择。</p>}
        {cursor&&<Button type="button" size="sm" variant="link" disabled={loading||disabled} onClick={()=>recent("")}>回到最近记录</Button>}
        {page.nextCursor&&<Button type="button" size="sm" variant="link" disabled={loading||disabled} onClick={()=>recent(page.nextCursor)}>下一页选品记录</Button>}</>}
      {result&&<div className="space-y-2" aria-live="polite">
        {result.status==="no_advice"?<p>这条记录还没有可复用的建议。</p>:<>
          <p>{result.overview}</p>{recommendation&&<><h4 className="font-medium">{recommendation.title}</h4><p>{recommendation.advice}</p>
            <ul className="list-inside list-disc text-muted-foreground" aria-label="推荐依据">{recommendation.evidence.map((e,i)=><li key={i}>{factLabel(e.path)}：{listingFactValue(e)}{e.qualifier==="source_uncertain"&&<small className="ml-1">（{uncertainSourceNote}）</small>}</li>)}</ul></>}
          {result.status==="historical"?<p>仅供回看，目前不能从这份建议预选商品。</p>:
            <Button type="button" size="sm" variant="outline" disabled={disabled||loading} onClick={choose}>预选这件商品</Button>}
        </>}
      </div>}
    </section>}
  </div>;
}
