"use client";

import Image from "next/image";
import {useEffect,useLayoutEffect,useRef,useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {Select} from "@/components/ui/select";
import {formatMicropoints} from "@/lib/contracts/ai-points";
import type {GoalImageView} from "@/lib/contracts/listing-goal-image";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {useOriginalDisplay} from "../acquisition/use-original-display";

type ImageAction="prepare"|"confirm"|"approve";
type Review=Extract<GoalImageView,{state:"review"}>["review"];
const reasons:Record<string,string>={
  NO_ORIGINAL:"没有可用于这件商品的已授权原图。",NO_MODEL:"没有已授权的参考图编辑模型。",
  NO_CONFIGURATION:"当前企业还没有配置参考图编辑。",UNKNOWN_PRICE:"无法核实费用上限，不能开始处理。",
  VERSION_CHANGED:"商品版本已变化，请重新核对原计划。",FORBIDDEN:"当前身份没有这件商品的主图处理权限。",
};
function readableReason(reason:string|undefined,fallback:string){
  if(!reason)return fallback;
  return reasons[reason]??(/[\u3400-\u9fff]/u.test(reason)?reason:fallback);
}
function ImagePreview({url,alt,onSeen}:{url:string;alt:string;onSeen?:(loaded:boolean)=>void}){
  const {imageURL,failed}=useOriginalDisplay(url);
  const [broken,setBroken]=useState(false),seen=useRef(onSeen);
  useLayoutEffect(()=>{seen.current=onSeen},[onSeen]);
  // A previous render of the same URL is not proof that the current preview loaded.
  useLayoutEffect(()=>{seen.current?.(false);return ()=>seen.current?.(false)},[imageURL]);
  if(broken||failed)return <p role="status">无法预览图片，请重新核对。不要采用看不到的结果。</p>;
  if(!imageURL)return <p role="status">正在读取图片…</p>;
  return <Image src={imageURL} width={480} height={360} unoptimized referrerPolicy="no-referrer" alt={alt}
    className="h-auto max-h-64 w-full rounded-md border object-contain" onLoad={()=>seen.current?.(true)} onError={()=>{setBroken(true);seen.current?.(false)}}/>;
}
function approveBody(itemVersion:number,r:Review){
  return {itemVersion,runId:r.runId,planRevision:r.planRevision,resultDigest:r.resultDigest,
    assetId:r.assetId,slotId:r.slotId,attempt:r.attempt,actionId:r.actionId,expectedHead:r.expectedHead,selectionDigest:r.selectionDigest};
}

// This card orchestrates the existing one-image edit and approval. A GET is the
// only automatic operation. No generic source, store, asset or model can be
// supplied to these original-goal endpoints by the browser.
export function ChatListingGoalImage({scope,access,conversation,message,item,version,canWrite,onAdopted}:{
  scope:AIScope;access:string;conversation:string;message:string;item:string;version:number;canWrite:boolean;onAdopted:()=>void;
}){
  const client=useQueryClient(),base=`chat/conversations/${conversation}/listing/goals/${message}/image/`;
  const queryKey=["listing-goal-image",scope.userId,scope.organizationId,access,conversation,message,item,version];
  const read=(signal?:AbortSignal)=>requestAIWorkbench({scope,path:base+"status",method:"GET",route:"goal-image-status",signal});
  const status=useQuery({queryKey,retry:false,gcTime:0,staleTime:0,queryFn:({signal})=>read(signal)});
  const current=status.isSuccess&&!status.isFetching&&status.data.itemVersion===version?status.data:undefined;
  const [original,setOriginal]=useState(""),[option,setOption]=useState(""),[notice,setNotice]=useState("");
  const [sourceSeen,setSourceSeen]=useState(""),[seen,setSeen]=useState(""),[declined,setDeclined]=useState(""),[busy,setBusy]=useState(false);
  const [uncertain,setUncertain]=useState(false),active=useRef<AbortController|null>(null);
  const allowed=useRef(canWrite),keys=useRef(new Map<string,string>());
  useLayoutEffect(()=>{
    allowed.current=canWrite;
    if(!canWrite&&active.current){active.current.abort();active.current=null;setBusy(false);setUncertain(true);}
  },[canWrite]);
  useEffect(()=>()=>{active.current?.abort()},[]);
  const photo=current?.state==="choose"?current.originals.find(i=>i.id===original):undefined;
  const photoKey=photo?JSON.stringify([photo.id,photo.url]):"";
  const choice=current?.state==="choose"?current.options.find(i=>i.id===option):undefined;
  const result=current?.state==="review"?current.review:undefined;
  const reviewKey=result?JSON.stringify([result.runId,result.planRevision,result.attempt,result.assetId,result.resultDigest,
    result.selectionDigest,result.actionId,result.expectedHead,result.url]):"";
  const quote=current?.state==="quote"?current.quote:undefined;
  const priced=!!quote&&quote.unit==="ai-micropoint-v1"&&quote.maxPoints>0;
  const locked=!canWrite||busy||uncertain;
  async function act(action:ImageAction){
    if(!current||locked||active.current||!allowed.current)return;
    let body:Record<string,unknown>,key:string|undefined;
    if(action==="prepare"&&current.state==="choose"&&photo&&choice&&sourceSeen===photoKey)body={itemVersion:version,originalId:photo.id,optionId:choice.id};
    else if(action==="confirm"&&quote&&priced)body={itemVersion:version,runId:quote.runId,planRevision:quote.planRevision,planDigest:quote.planDigest,quoteDigest:quote.quoteDigest};
    else if(action==="approve"&&result&&seen===reviewKey&&declined!==reviewKey){body=approveBody(version,result);key=result.actionId;}
    else return;
    const ctrl=new AbortController();active.current=ctrl;setBusy(true);setNotice("");
    const fingerprint=JSON.stringify([base,action,body]);
    try{
      // Another tab might have confirmed, adopted, or lost its authority since
      // this preview. Do not translate stale consent into a different command.
      const now=await read(ctrl.signal);
      if(ctrl.signal.aborted||!allowed.current)return;
      if(JSON.stringify(now)!==JSON.stringify(current)){
        client.setQueryData(queryKey,now);setNotice("原记录已变化，请按当前状态核对。");return;
      }
      key??=keys.current.get(fingerprint)??crypto.randomUUID();keys.current.set(fingerprint,key);
      await requestAIWorkbench({scope,path:base+action,route:`goal-image-${action}`,method:"POST",key,body,signal:ctrl.signal});
      if(ctrl.signal.aborted)return;
      const checked=await read(ctrl.signal);
      if(ctrl.signal.aborted)return;
      client.setQueryData(queryKey,checked);
      if(checked.itemVersion===version&&checked.state==="approved")onAdopted();
    }catch{if(!ctrl.signal.aborted){setUncertain(true);setNotice("暂时无法确认结果。只核对原记录，不重新处理或扣费。");}}
    finally{if(active.current===ctrl){active.current=null;if(!ctrl.signal.aborted)setBusy(false);}}
  }
  async function reread(){
    const fresh=await status.refetch();
    if(!fresh.isSuccess)return;
    if(fresh.data.itemVersion!==version){setNotice("商品版本已变化，请重新核对原计划。");return;}
    setUncertain(false);setNotice("");
    if(fresh.data.state==="approved")onAdopted();
  }
  return <section aria-label="商品主图" className="grid min-w-0 gap-2 rounded-md border bg-muted/20 p-3">
    <h4 className="font-medium">商品主图</h4>
    {!current?<p role="status">{status.isFetching?"正在核对原图和处理记录…":status.isSuccess?"商品版本已变化，请重新核对原计划。":"无法读取原图、模型或处理记录，请核对权限后重试。"}</p>:null}
    {current?.state==="choose"&&<>
      {!current.originals.length?<p>没有可用于这件商品的已授权原图。</p>:!current.options.length?<p>没有可用的参考图编辑模型，请检查授权和配置。</p>:<>
        <label>选择原图<Select value={photo?.id??""} disabled={locked} onChange={e=>setOriginal(e.target.value)}>
          <option value="">请选择这件商品的已授权原图</option>{current.originals.map(o=><option key={o.id} value={o.id}>{o.label}</option>)}</Select></label>
        {photo&&<ImagePreview key={photoKey} url={photo.url} alt={"原图："+photo.label} onSeen={ok=>setSourceSeen(old=>ok?photoKey:old===photoKey?"":old)}/>}
        <label>参考图编辑模型<Select value={choice?.id??""} disabled={locked} onChange={e=>setOption(e.target.value)}>
          <option value="">请选择已授权的模型</option>{current.options.map(o=><option key={o.id} value={o.id}>{o.label}</option>)}</Select></label>
        <Button size="sm" variant="outline" disabled={locked||!photo||!choice||sourceSeen!==photoKey} onClick={()=>void act("prepare")}>查看一张主图的报价</Button></>}
    </>}
    {quote&&<><p>{quote.providerLabel} · 编辑 1 张主图</p>
      {priced?<><p>本次最多扣 {formatMicropoints(String(quote.maxPoints))} 点，按实际用量结算。确认后才开始处理。</p>
        <Button size="sm" disabled={locked} onClick={()=>void act("confirm")}>确认费用并处理主图</Button></>:
        <p role="status">无法核实费用上限，未发起处理。{quote.unit==="provider-image-count-v1"?"供应商按图片计费，1 张不是金额上限。":""}</p>}</>}
    {current?.state==="processing"&&<p role="status">正在处理这张主图，可稍后核对原记录。不需要再次生成。</p>}
    {current?.state==="unknown"&&<p role="status">{readableReason(current.reason,"上次处理的结果尚未确认。")}只核对原记录，不会重新生成。</p>}
    {current?.state==="blocked"&&<p role="status">{readableReason(current.reason,"当前缺少可核实的原图、模型配置或报价，不能开始处理。")}</p>}
    {result&&<><p>查看处理结果，确认商品外观和细节后再采用。</p>
      <ImagePreview key={reviewKey} url={result.url} alt="待审核的商品主图" onSeen={ok=>setSeen(old=>ok?reviewKey:old===reviewKey?"":old)}/>
      {declined===reviewKey?<><p>尚未采用，不会用这张图创建草稿。</p><Button size="sm" variant="outline" disabled={locked} onClick={()=>setDeclined("")}>继续审核这张图</Button></>:
      <div className="flex flex-wrap gap-2"><Button size="sm" disabled={locked||seen!==reviewKey} onClick={()=>void act("approve")}>采用为商品主图</Button>
        <Button size="sm" variant="outline" disabled={locked} onClick={()=>setDeclined(reviewKey)}>暂不采用</Button></div>}</>}
    {current?.state==="approved"&&<p role="status">主图已采用。核对当前商品版本后即可继续原草稿。</p>}
    {!canWrite&&<p>当前只能查看，无法处理或采用主图。</p>}
    {notice&&<p role="status">{notice}</p>}
    <Button size="sm" variant="ghost" onClick={()=>void reread()} disabled={busy||status.isFetching}>核对主图原记录</Button>
  </section>;
}
