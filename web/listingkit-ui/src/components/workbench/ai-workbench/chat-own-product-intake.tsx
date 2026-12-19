"use client";

import Link from "next/link";
import {ImagePlus,PackagePlus} from "lucide-react";
import {storageKey,notesError} from "./chat-product-notes";
import {ChatSceneCard} from "./chat-scene";
import {ChatGalleryDelivery} from "./chat-gallery-delivery";
import type {ProductReplySlot} from "./chat-product-reply";
import {ChatProductSummary,type ReviewedProduct} from "./chat-product-summary";
import {ImagePreview} from "./chat-image-draft";
import {photoSelectionError,type StagedPhotos} from "../collections/source-image-uploader";
import {useCallback,useEffect,useId,useRef,useState} from "react";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {AIWorkbenchError,requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {ownIntakeBody} from "@/lib/contracts/ai-workbench";

type Intake = Awaited<ReturnType<typeof requestAIWorkbench<"own-intake-read">>>;
const pendingSchema=z.strictObject({key:z.uuid(),body:ownIntakeBody});
type Pending = z.infer<typeof pendingSchema>;

// The server returns editing only before Freeze. A later committed revision
// makes the exact older save impossible under the same conversation lock.
function outdatedSave(store:string,reply:Intake,prior?:Pending){
 if(!prior||!prior.body.draftRevision||reply.state!=="editing"||!reply.draft||reply.draft.revision<=prior.body.draftRevision)return false;
 const held=localStorage.getItem(store);
 if(!held||pendingSchema.parse(JSON.parse(held)).key!==prior.key)return false;
 localStorage.removeItem(store);
 return true;
}

// Owned by the identity-keyed conversation. Files never enter a message or browser storage.
export function useProductPhotos(){
 const [files,setFiles]=useState<File[]>([]);
 const [references,setReferences]=useState<File[]>([]);
 const [problem,setProblem]=useState("");
 const [target,setTarget]=useState("");
 const [opening,setOpening]=useState(false);
 function clear(){setTarget("");setFiles([]);setReferences([]);setProblem("")}
 const restore=useCallback((batch:File[])=>setFiles(current=>current.length?current:batch),[]);
 function add(list:FileList){
  if(opening||target||!list.length)return;
  const batch=Array.from(list);
  const error=batch.length+files.length>40?"最多选择 40 张商品照片。":photoSelectionError(batch);
  setProblem(error);
  if(!error)setFiles(current=>[...current,...batch]);
 }
 return {files,references,addReferences:(list:FileList)=>{
   if(opening||target||!list.length)return;
   if(!files.length){setProblem("请用「商品图片」选择要公开的商品图，再粘贴仅作资料的截图。");return}
   const next=[...references,...Array.from(list)];
   const problem=notesError(files,"",next);
   setProblem(problem);if(!problem)setReferences(next);
  },removeReference:(index:number)=>{setReferences(current=>current.filter((_,n)=>n!==index));setProblem("")},
  problem,opening,setOpening,restore,add,clear,target,setTarget,
  remove:(index:number)=>{if(files.length===1)setReferences([]);setProblem("");setFiles(current=>current.filter((_,n)=>n!==index))},
  staged:(message:string):StagedPhotos|undefined=>message===target&&files.length?{files,onTaken:clear}:undefined,
 };
}

export function ChatProductPhotos({photos,disabled,onOpened,notes,manual}:{
  photos:ReturnType<typeof useProductPhotos>;disabled:boolean;onOpened?:()=>void;notes?:string;manual?:React.ReactNode;
}){
  const input=useRef<HTMLInputElement>(null);
  const referenceInput=useRef<HTMLInputElement>(null);
  const linkHint=useId();
  const referenceHint=useId();
  const {opening:busy,files,target,references}=photos;
  const canAttachReference=files.length+references.length<4;
  return <>
    <div className="inline-flex min-w-0 flex-wrap items-center gap-1">
      <Button type="button" variant="outline" aria-describedby={linkHint} disabled={disabled||busy||!!target} onClick={()=>input.current?.click()}><ImagePlus aria-hidden size={16}/>商品图片</Button>
      <span id={linkHint} className={files.length?"sr-only":"text-xs text-muted-foreground"}>商品图上传后可通过链接访问。</span>
    </div>
    <input ref={input} type="file" hidden aria-label="选择商品照片" aria-describedby={linkHint} multiple accept="image/jpeg,image/png" disabled={disabled||busy||!!target}
      onChange={e=>{if(e.target.files)photos.add(e.target.files);e.target.value=""}}/>
    {files.length>0&&<div className="order-first grid min-w-0 basis-full gap-2 text-sm">
      <div aria-label="待添加的商品照片" className="flex gap-2 overflow-x-auto p-1">
        {files.map((file,index)=><ImagePreview compact key={index} blob={file} index={index} onRemove={busy||target||disabled?undefined:()=>photos.remove(index)}/>)}
      </div>
      {notes!==undefined&&!target?<div className="text-xs text-muted-foreground">
        <div className="flex flex-wrap items-center gap-2">
         {references.map((file,index)=><div key={index} className="flex flex-col items-center">
           <ImagePreview compact blob={file} index={files.length+index} onRemove={disabled||busy?undefined:()=>photos.removeReference(index)}/>
           <span>仅作资料</span>
         </div>)}
         {canAttachReference&&<span className="inline-flex flex-wrap items-center gap-1">
           <button type="button" className="underline underline-offset-2" aria-describedby={referenceHint} disabled={disabled||busy} onClick={()=>referenceInput.current?.click()}>附资料截图</button>
           <span id={referenceHint}>仅作资料，不进商品图库。</span>
         </span>}
         <input hidden ref={referenceInput} aria-label="附加私有资料截图" aria-describedby={canAttachReference?referenceHint:undefined} type="file" accept="image/jpeg,image/png" multiple disabled={disabled||busy}
           onChange={e=>{if(e.target.files)photos.addReferences(e.target.files);e.target.value=""}}/>
        </div>
        {notesError(files,notes,references)&&<p role="status">{notesError(files,notes,references)}</p>}
        {manual&&!references.length&&<details><summary className="cursor-pointer">其他方式</summary>{manual}</details>}
      </div>:<p>{!onOpened?"图片只在当前标签页预览，刷新后需重选。进入会话后再确认上传。":target?"正在查找刚创建的商品录入，请在会话中核对。":"照片仅在本页预览。添加自有商品后，请在会话中确认上传，上传后的图片可通过链接访问。"}</p>}
      {target&&onOpened&&<div><Button type="button" variant="outline" onClick={onOpened}>刷新会话</Button><Button type="button" variant="ghost" onClick={photos.clear}>放弃待添加照片</Button></div>}
    </div>}
    {photos.problem&&<p role="alert">{photos.problem}</p>}
  </>;
}

export function ChatOwnProductStart({scope,member,conversation,onOpened,photos,disabled}:{
  scope:AIScope;member:string;conversation:string;onOpened:()=>void;
  photos:ReturnType<typeof useProductPhotos>;disabled:boolean;
}){
  const {opening:busy,setOpening:setBusy,files,target}=photos;
  const original=useRef<string>("");
  const [error,setError]=useState("");
  const active=useRef<AbortController|null>(null);
  useEffect(()=>()=>{if(active.current){active.current.abort();setBusy(false)}},[setBusy]);
  const keyStore=storageKey(scope,member,conversation,"open");
  async function open(){
    if(active.current||disabled||target)return;
    const controller=new AbortController();
    active.current=controller;
    setBusy(true);
    setError("");
    try{
      const prior=localStorage.getItem(keyStore);
      const key=prior===null?crypto.randomUUID():z.uuid().parse(prior);
      if(!prior)original.current=key;
      localStorage.setItem(keyStore,key);
      const result=await requestAIWorkbench({route:"own-intake-open",method:"POST",
        path:`chat/conversations/${conversation}/own-product-intakes`,scope,key,expectedMember:member,signal:controller.signal});
      if(controller.signal.aborted)return;
      if(result.messageId!==key)throw new Error("unexpected intake message");
      if(localStorage.getItem(keyStore)===key)localStorage.removeItem(keyStore);
      if(files.length){
        if(result.state==="editing"&&original.current===key)photos.setTarget(key);
        else setError("已找回之前的录入。照片仍在输入区，请另行添加。");
      }
      original.current="";
      onOpened();
    }catch{
      if(!controller.signal.aborted)setError("暂时无法核对商品录入入口。请再点一次，系统会查找原操作。");
    }finally{
      if(active.current===controller)active.current=null;
      if(!controller.signal.aborted)setBusy(false);
    }
  }
  return <>
    {!target&&<Button type="button" variant={files.length?"default":"outline"} disabled={busy||disabled} onClick={()=>void open()}><PackagePlus aria-hidden/>{busy?"正在打开…":"添加自有商品"}</Button>}
    {error&&<p role="alert">{error}</p>}
  </>;
}

export type IntakeProduct={id:string;title?:string;storeId?:string;reviewed?:ReviewedProduct;takeStart?:()=>boolean};
export function ChatOwnProductIntake({scope,member,conversation,message,canSave,savedActions,onListing,publishedItemId,staged,replySlot,suggestedStoreId,canSubmit}:{
  canSubmit?:boolean;
  suggestedStoreId?:string;
  replySlot?:ProductReplySlot;
  staged?:StagedPhotos;
  scope:AIScope;member:string;conversation:string;message:string;canSave:boolean;
  publishedItemId?:string;
  savedActions?:(product:{id:string;title?:string})=>React.ReactNode;
  onListing?:(product:IntakeProduct)=>void;
}){
  const {organizationId,userId}=scope;
  const path=`chat/conversations/${conversation}/own-product-intakes/${message}`;
  const keyStore=storageKey(scope,member,conversation,message);
  const [view,setView]=useState<Intake>();
  const [skipPics,setSkipPics]=useState(false);
  const [recoverMedia,setRecoverMedia]=useState(false);
  const [pending,setPending]=useState<Pending>();
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const active=useRef<AbortController|null>(null);
  useEffect(()=>{
    const controller=new AbortController();
    queueMicrotask(async()=>{
      if(controller.signal.aborted)return;
      try{
        const prior=localStorage.getItem(keyStore);
        const held=prior===null?undefined:pendingSchema.parse(JSON.parse(prior));
        setRecoverMedia(!!localStorage.getItem(keyStore+":media"));
        setPending(held);
        const reply=await requestAIWorkbench({route:"own-intake-read",method:"GET",path,
          scope:{organizationId,userId},expectedMember:member,signal:controller.signal});
        if(controller.signal.aborted)return;
        if(reply.messageId!==message)throw new Error("unexpected intake message");
        if(outdatedSave(keyStore,reply,held)){setPending(undefined);setError("其他窗口已更新草稿，之前的保存未生效。请核对最新资料。")}
        if(reply.state==="saved"||reply.state==="recheck"){
          localStorage.removeItem(keyStore);
          setPending(undefined);
        }
        setView(reply);
      }catch{
        if(!controller.signal.aborted)setError("暂时无法读取这次商品录入，请查看最新状态。");
      }
    });
    return ()=>{controller.abort();active.current?.abort()};
  },[keyStore,member,message,organizationId,path,userId]);

  async function request(action:"read"|"save"|"continue",original?:Pending,reviewed?:ReviewedProduct){
    if(active.current||action!=="read"&&!canSave)return;
    const controller=new AbortController();
    active.current=controller;
    setBusy(true);
    setError("");
    try{
      let reply:Intake;
      if(action==="read"){
        reply=await requestAIWorkbench({route:"own-intake-read",method:"GET",path,scope,expectedMember:member,signal:controller.signal});
      }else if(action==="save" && original){
        localStorage.setItem(keyStore,JSON.stringify(original));
        setPending(original);
        reply=await requestAIWorkbench({route:"own-intake-save",method:"POST",path,scope,key:original.key,body:original.body,expectedMember:member,signal:controller.signal});
      }else if(action==="continue"&&view?.state==="pending"){
        reply=await requestAIWorkbench({route:"own-intake-continue",method:"POST",path:path+"/continue",scope,key:view.key,expectedMember:member,signal:controller.signal});
      }else return;
      if(controller.signal.aborted)return;
      if(reply.messageId!==message)throw new Error("unexpected intake message");
      if(action==="read"&&outdatedSave(keyStore,reply,pending)){setPending(undefined);setError("其他窗口已更新草稿，之前的保存未生效。请核对最新资料。")}
      if(reply.state==="saved"||reply.state==="recheck"){
        localStorage.removeItem(keyStore);
        setPending(undefined);
      }
      setView(reply);
      if(action==="save"&&reviewed&&reply.state==="saved"&&publishedItemId!==reply.itemId){
        // This capability lives only in the response to the user's combined
        // action. Reloads, recovery and another render cannot replay it.
        let unused=true;
        onListing?.({id:reply.itemId,title:reply.title,storeId:reviewed.confirmation?.storeId??suggestedStoreId,reviewed,takeStart:()=>{
          if(!unused)return false;
          unused=false;return true;
        }});
      }
    }catch(error){
      if(controller.signal.aborted)return;
      if(action==="save"&&original&&error instanceof AIWorkbenchError&&error.commandAccepted===false){
        try{
          const stored=localStorage.getItem(keyStore);
          const current=stored===null?undefined:pendingSchema.parse(JSON.parse(stored));
          if(current?.key===original.key)localStorage.removeItem(keyStore);
          setPending(current?.key===original.key?undefined:current);
          setError("商品未保存。请检查商品资料和图片后再试。");
          return;
        }catch{
          // Keep the original request available if storage cannot be checked.
        }
      }
      setError("暂时无法核对商品保存结果，请查看最新状态。");
    }finally{
      if(active.current===controller)active.current=null;
      if(!controller.signal.aborted)setBusy(false);
    }
  }

  const gallery=(view?.state==="saved"||view?.state==="recheck")&&view.galleryDeliveryAvailable
    ? <ChatGalleryDelivery key={keyStore} binding={{scope,member,conversation,message}} canEdit={canSave&&view.state==="saved"} family={view.state==="saved"?view.scene?.gallery?.storyboard?.family:undefined}/>:null;
  if(view?.state==="saved")return <div className="flex min-w-0 flex-wrap items-center justify-between gap-2 text-sm">
    <p className="min-w-0" role="status">{view.title?`已保存「${view.title}」`:"已保存为自有商品"}</p>
    {view.scene&&canSave&&publishedItemId!==view.itemId&&<div className="w-full min-w-0">{skipPics?<button type="button" className="text-xs text-muted-foreground underline" onClick={()=>setSkipPics(false)}>已保留原图 · 查看补图建议</button>:
      <ChatSceneCard scope={scope} member={member} itemId={view.itemId} scene={view.scene}/>}</div>}
    {gallery}
    <div className="flex flex-wrap gap-2">
    {publishedItemId!==view.itemId&&savedActions?.({id:view.itemId,title:view.title})}
    <Button asChild variant="outline" size="sm"><Link href={`/workbench/data/mine/own/${view.itemId}`}>查看自有商品</Link></Button>
    {publishedItemId===view.itemId?<Button asChild><a href="#chat-published-result">查看发布结果</a></Button>:
      onListing?<Button onClick={()=>onListing({id:view.itemId,title:view.title})}>继续刊登到 Shopify</Button>:null}
    </div>
  </div>;
  if(view?.state==="draft_unavailable")return <p role="status">这件商品有已保存的草稿。当前暂时无法读取，请核对账号权限或联系管理员后再打开。</p>;
  if(view?.state==="recheck")return <><p role="status">商品已保存，原资料版本发生变化。请先在自有商品库核对。</p>{gallery}</>;
  return <section aria-label="录入自有商品" className="space-y-3">
    {error?<p role="alert">{error}</p>:null}
    {view?.state==="editing"&&canSave&&<div hidden={!!pending}><ChatProductSummary key={keyStore+":"+view.draft?.revision}
      reply={replySlot} canList={!!onListing} canSubmit={canSubmit} suggestedStoreId={suggestedStoreId} scope={scope} message={message} skipPics={skipPics} setSkipPics={setSkipPics} recoverMedia={recoverMedia} busy={busy||!!pending} staged={pending?undefined:staged} mediaKey={keyStore+":media"}
      proposal={view.draft?{member,path,message,draft:view.draft,onResolved:reply=>{
        if(reply.state==="saved"||reply.state==="recheck"){
          localStorage.removeItem(keyStore);
          setPending(undefined);
        }
        setView(reply);
      }}:undefined}
      save={(body,reviewed)=>void request("save",{key:crypto.randomUUID(),body},reviewed)}/></div>}
    {view?.state==="editing"&&!pending&&!canSave?<p>当前没有保存这件商品的权限。</p>:null}
    {view?.state==="pending"||pending?<p role="status">商品保存结果待核实。</p>:null}
    {!view||view.state==="pending"||pending?<Button variant="outline" disabled={busy} onClick={()=>void request("read")}>查看最新状态</Button>:null}
    {canSave&&view?.state==="pending"?<Button variant="outline" disabled={busy} onClick={()=>void request("continue")}>继续原保存</Button>:null}
    {canSave&&view?.state==="editing"&&pending?<Button variant="outline" disabled={busy} onClick={()=>void request("save",pending)}>继续原保存</Button>:null}
  </section>;
}
