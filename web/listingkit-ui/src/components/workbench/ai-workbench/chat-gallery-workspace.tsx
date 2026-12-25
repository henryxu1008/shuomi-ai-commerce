"use client";

import Image from "next/image";
import {useEffect,useRef,useState} from "react";
import {ArrowLeft,ArrowRight,Check,Plus,ZoomIn} from "lucide-react";
import {Button} from "@/components/ui/button";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {ImageSetError} from "@/lib/api/product-image-set";
import type {ImageSetSelection} from "@/lib/contracts/product-image-set";
import {GalleryDetail} from "./chat-gallery-detail";
import {SceneIssue} from "./chat-scene-model";
import {alternativeImage,approveGallery,photos,readVersions,regenerate,savedGallery,saveKey,selectionPreview,unknownSave,
 type Group,type Photo,type Versions} from "./chat-gallery-selection";

type Operation="read"|"prepare"|"generate"|"preview"|"save";
const processing=["planning","executing","evaluating","repairing"];
export function GalleryWorkspace(group:Group){
 let list:Photo[];
 try{list=photos(group)}catch{return <p role="alert">商品原图已变化，请重新核对资料。</p>}
 return <Selection group={group} list={list}/>;
}
function Selection({group,list}:{group:Group;list:Photo[]}){
 const [order,setOrder]=useState(()=>list.map(p=>p.key));
 const [active,setActive]=useState(list[0].key);
 const [versions,setVersions]=useState<Versions>({});
 const [useNew,setUseNew]=useState<Record<string,boolean>>({});
 const [preview,setPreview]=useState<ImageSetSelection>();
 const [saved,setSaved]=useState<Photo[]>();
 const [busy,setBusy]=useState<Operation>();
 const [ready,setReady]=useState(false);
 const [error,setError]=useState("");
 const [failed,setFailed]=useState<Record<string,boolean>>({});
 const [saving,setSaving]=useState(false);
 const readCount=useRef(0);
 const controller=useRef<AbortController|null>(null);
 const context=useWorkbenchContext();
 const shown=list.map(p=>useNew[p.key]?alternativeImage(p,versions[p.key])??p:p);
 const selected=saved??order.map(key=>shown.find(p=>p.key===key)!);
 const available=[...selected,...(saved||preview?[]:shown.filter(p=>!order.includes(p.key)))];
 const focus=available.find(p=>p.key===active)??available[0];
 const position=order.indexOf(focus.key);
 const child=versions[focus.key];
 const original=list.find(p=>p.key===focus.key)!;
 const alternative=alternativeImage(original,child);
 const waiting=Object.values(versions).some(v=>processing.includes(v.status));
 const locked=!!saved||!!preview||saving;
 const disabled=!!busy||!ready;
 const cannotKeepOriginals=selected.some(p=>p.choice.kind==="source")&&!context.permissions.includes("workbench.collection.manage");
 const blocked=selected.some(p=>failed[p.src]);
 function changeOrder(offset:number){
  const next=order.filter(k=>k!==focus.key);
  next.splice(offset,0,focus.key);
  setOrder(next);
 }
 async function step(op:Operation){
  if(controller.current||op!=="read"&&(!ready||saved||saving))return;
  const task=new AbortController(),{signal}=task;
  controller.current=task;setBusy(op);setError("");
  // A fresh read may replace the available versions. Never confirm a
  // selection digest from before that read, even if the order looks the same.
  if(op==="read")setPreview(undefined);
  try{
   if(op==="preview"){
    const result=await selectionPreview(group,selected,signal);
    if(!signal.aborted){setPreview(result);setActive(selected[0].key)}
    return;
   }
   if(op==="prepare"||op==="generate"){
    const redo=focus.alternate;
    if(!redo||op==="generate"&&!child||op==="prepare"&&child)return;
    const result=await regenerate(group,redo,child,signal);
    if(!signal.aborted)setVersions({...versions,[focus.key]:result});
    return;
   }
   if(op==="save"&&preview){
    await approveGallery(group,preview,signal);
    if(!signal.aborted){setSaving(true);readCount.current=0}
   }
   const all=await readVersions(group,list,signal);
   if(signal.aborted)return;
   const options=list.flatMap(p=>{const v=alternativeImage(p,all[p.key]);return v?[p,v]:[p]});
   const current=await savedGallery(group,options,signal);
   if(signal.aborted)return;
   if(current){
    setSaved(current);setPreview(undefined);setSaving(false);setActive(current[0].key);
   }
   setVersions(all);setReady(true);
  }catch(e){
   if(signal.aborted)return;
   let sent=false;
   try{sent=!!localStorage.getItem(saveKey(group))}catch{setReady(false)}
   if(sent){
    setSaving(true);
    if(e instanceof SceneIssue&&e.message===unknownSave&&readCount.current++<5)return;
   }
   const denied=e instanceof ImageSetError&&(e.status===401||e.status===403);
   if(op==="read"||op==="save"||denied)setReady(false);
   setError(denied?"当前无权查看这组图片，请核对登录和商品权限。":e instanceof SceneIssue?e.message:sent?unknownSave:"暂时无法核对这次操作，请查看原进度。不会自动重试。");
  }finally{
   if(controller.current===task)controller.current=null;
   if(!signal.aborted)setBusy(undefined);
  }
 }
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!controller.current),[context]);
 useEffect(()=>{
  let live=true;
  queueMicrotask(()=>{if(live)void step("read")});
  return ()=>{live=false;controller.current?.abort()};
  // Scoped to the immutable primary result, organization, member and message.
  // eslint-disable-next-line react-hooks/exhaustive-deps
 },[]);
 useEffect(()=>{
  if(busy||saved||(!waiting&&!saving)||error)return;
  const timer=setTimeout(()=>void step("read"),saving?1600:5000);
  return ()=>clearTimeout(timer);
 });
 const problem=error&&<div role="alert" className="flex flex-wrap items-center gap-2 text-xs">{error}
  <Button type="button" size="sm" variant="outline" disabled={!!busy} onClick={()=>void step("read")}>查看原进度</Button></div>;
 if(!ready||busy==="read")return problem||<p role="status">{saving?"正在核对保存结果":"正在核对商品图片…"}</p>;
 const title=saved?"已保存到自有商品":saving?"正在核对保存结果":preview?"确认图片顺序":"选择商品图";
 return <section aria-label="选用商品图" className="grid min-w-0 gap-3">
  <div className="flex items-center justify-between gap-2">
   <h4 className="font-semibold">{title}</h4>
   <span className="text-xs tabular-nums text-muted-foreground">{saved?saved.length+" 张":"已选 "+selected.length+" / "+list.length}</span>
  </div>
  <div className="grid min-w-0 grid-cols-3 gap-2 sm:grid-cols-4">
   {available.map((p,i)=>{
    const included=i<selected.length;
    return <div key={p.key} className="relative min-w-0">
     <button type="button" className={"group relative block w-full overflow-hidden rounded-xl border-2 transition-colors "+(focus.key===p.key?"border-primary":"border-transparent hover:border-primary/50")}
       aria-pressed={focus.key===p.key} aria-label={"查看"+p.name+(included?i===0?"，主图":"，第 "+(i+1)+" 张":"，已移出")} onClick={()=>setActive(p.key)}>
      <Image unoptimized src={p.src} alt={p.name} width={240} height={240} onError={()=>setFailed(old=>({...old,[p.src]:true}))}
        className={"aspect-square w-full bg-white object-contain "+(included?"":"opacity-40 grayscale")}/>
      <span className="absolute inset-x-0 bottom-0 truncate bg-gradient-to-t from-black/75 to-transparent px-1.5 pt-5 pb-1 text-left text-xs text-white">
       {p.name}{p.alternate&&p.choice.run_id!==p.alternate.parent.runId?" · 新版":""}
      </span>
      {included&&<span className={"absolute top-1 left-1 rounded-md px-1.5 py-0.5 text-xs "+(i?"bg-black/55 text-white":"bg-primary text-primary-foreground")}>{i?i+1:"主图"}</span>}
     </button>
     {!locked&&<button type="button" className={"absolute top-1.5 right-1.5 grid size-7 place-items-center rounded-full border shadow-sm disabled:opacity-60 "+(included?"border-white bg-primary text-primary-foreground":"bg-background")}
       aria-label={(included?"移出":"恢复")+p.name} disabled={!!busy} onClick={()=>{setActive(p.key);setOrder(included?order.filter(k=>k!==p.key):[...order,p.key])}}>
       {included?<Check size={16}/>:<Plus size={16}/>}
     </button>}
    </div>;
   })}
  </div>
  <div className="grid min-w-0 gap-2 rounded-xl border bg-background/60 p-2.5">
   <div className="flex flex-wrap items-center gap-2 text-xs">
    <span className="mr-auto font-medium">{focus.name}{focus.reference?" · AI 生成":""}</span>
    <GalleryDetail label={focus.reference?"放大对照原图":"放大查看"} original={{src:focus.reference??focus.src,label:focus.reference?"参考原图":focus.name}}
      candidate={focus.reference?{src:focus.src,label:focus.name}:undefined} className="inline-flex items-center gap-1 rounded-md px-1 py-1.5 text-primary hover:underline">
     <ZoomIn size={15}/>{focus.reference?"对照原图":"放大查看"}
    </GalleryDetail>
   </div>
   {!locked&&<div className="flex flex-wrap items-center gap-1.5">
    {position>=0?<><Button type="button" size="sm" variant="outline" disabled={!!busy||position===0} onClick={()=>changeOrder(0)}>设为主图</Button>
     <Button type="button" size="sm" variant="ghost" disabled={!!busy||position===0} onClick={()=>changeOrder(position-1)}><ArrowLeft/>前移</Button>
     <Button type="button" size="sm" variant="ghost" disabled={!!busy||position===order.length-1} onClick={()=>changeOrder(position+1)}>后移<ArrowRight/></Button></>:
     <span className="text-xs text-muted-foreground">这张未选中，可点右上角加号恢复。</span>}
    {focus.alternate&&!child&&<Button type="button" className="ml-auto" variant="outline" size="sm" disabled={disabled||waiting||!focus.alternate.parent.regenerationAvailable} onClick={()=>void step("prepare")}>重新生成</Button>}
   </div>}
   {!locked&&child&&<div className="flex flex-wrap items-center justify-between gap-2 border-t pt-2 text-xs">
    {alternative?<><GalleryDetail label="对照新旧版本" className="text-primary hover:underline" original={{src:original.src,label:"原先生成"}} candidate={{src:alternative.src,label:"重新生成"}}>对照新旧版本</GalleryDetail>
     <Button type="button" size="sm" variant="outline" disabled={disabled} onClick={()=>setUseNew({...useNew,[focus.key]:!useNew[focus.key]})}>{useNew[focus.key]?"换回原版":"使用新版"}</Button></>:
     child.status==="awaiting_plan_approval"?<><span>沿用原图和构图，将参考原图再次发送给企业 OpenAI。</span>
     <Button type="button" size="sm" disabled={disabled||!child.generationAllowed||!!child.pendingCommand||waiting} onClick={()=>void step("generate")}>确认重做这一张</Button></>:
     <span role="status">{processing.includes(child.status)?"正在重做，原版会保留。":"新版还不能用，原版已保留。"}</span>}
   </div>}
  </div>
  {!locked&&focus.alternate&&!child&&<p className="text-xs text-muted-foreground">可单独重做一次，确认生成后可对照两版。</p>}
  {problem}
  {!saved&&cannotKeepOriginals&&<p role="alert">选用原图需要管理自有商品的权限。</p>}
  {blocked&&<p role="alert">选中的图片有未加载成功的，请移出或重新打开会话核对。</p>}
  {!saved&&!saving&&<div className="flex flex-wrap items-center justify-end gap-2">
   <span className="mr-auto text-xs text-muted-foreground">{preview?"保存到自有商品，原始照片保留。":"首张是主图。移出不会删除图片。"}</span>
   {preview?<><Button type="button" variant="ghost" size="sm" disabled={!!busy} onClick={()=>setPreview(undefined)}>返回调整</Button>
    <Button type="button" size="sm" disabled={disabled||blocked||cannotKeepOriginals} onClick={()=>void step("save")}>确认保存 {selected.length} 张</Button></>:
    <Button type="button" size="sm" disabled={!order.length||disabled||waiting||blocked||cannotKeepOriginals} onClick={()=>void step("preview")}>{busy==="preview"?"正在核对…":"核对所选图片"}</Button>}
  </div>}
 </section>;
}
