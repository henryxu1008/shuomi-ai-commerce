"use client";
import {useEffect,useRef,useState} from "react";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {CollectionAPIError,uploadSourceImage,readSourceImage,type CollectionScope,type MediaIntent} from "@/lib/api/product-collection";
import {mediaHashSchema,type mediaImageSchema} from "@/lib/contracts/product-collection";
const key="shuomi_source_media_intent";
const pendingSchema=z.object({userId:z.string().min(1).max(128),organizationId:z.string().min(1).max(128),hash:mediaHashSchema,bytes:z.number().int().positive().max(3*1024*1024)}).strict();
function load(storageKey:string):MediaIntent|null{try{if(typeof window==="undefined")return null;const raw=localStorage.getItem(storageKey);return raw?pendingSchema.parse(JSON.parse(raw)):null;}catch{return null;}}
export function photoSelectionError(batch:File[],multiple=true){
 if(multiple&&batch.some(file=>!["image/jpeg","image/png"].includes(file.type)))return "请选择 JPEG 或 PNG 图片。";
 if(batch.some(file=>!file.size||file.size>3*1024*1024))return "请选择非空图片，每张最多 3 MB。";
 return "";
}

export async function preparePhoto(scope:CollectionScope,file:File){
 const bytes=await file.arrayBuffer();
 const digest=await crypto.subtle.digest("SHA-256",bytes);
 const hash=Array.from(new Uint8Array(digest),v=>v.toString(16).padStart(2,"0")).join("");
 return {bytes,intent:{...scope,hash,bytes:bytes.byteLength}};
}

// One unresolved upload per editor. Both composer and manual editor recover
// the same proof, and only the sender holding that proof can release it.
export async function uploadPhoto(storageKey:string,photo:Awaited<ReturnType<typeof preparePhoto>>,
 signal:AbortSignal,valid:()=>boolean,pending:MediaIntent|null,onStart:(intent:MediaIntent)=>void){
 const {intent,bytes}=photo;
 if(!valid())throw Error();
 const serialized=JSON.stringify(intent);
 if(localStorage.getItem(storageKey)!==null){
  const prior=load(storageKey);
  if(!pending||!prior||prior.userId!==intent.userId||prior.organizationId!==intent.organizationId||
     prior.hash!==intent.hash||prior.bytes!==intent.bytes)throw Error("pending");
 }
 localStorage.setItem(storageKey,serialized);
 onStart(intent);
 const release=()=>{if(localStorage.getItem(storageKey)===serialized)localStorage.removeItem(storageKey)};
 try{
  const image=await uploadSourceImage(intent,bytes,signal);
  if(!signal.aborted&&valid())release();
  return image;
 }catch(e){
  if(!signal.aborted&&e instanceof CollectionAPIError&&e.status>=400&&e.status<500&&e.code!=="OUTCOME_UNKNOWN")release();
  throw e;
 }
}

export type StagedPhotos={files:File[];onTaken:()=>void};
type UploadProps={onReference?:(file:File)=>boolean;staged?:StagedPhotos;maxFiles?:number;scope:CollectionScope;disabled:boolean;onImage:(url:string)=>void;onBlocked:(v:boolean)=>void;onMedia?:(image:z.infer<typeof mediaImageSchema>)=>void;allowNewUpload?:boolean;uploadLabel?:string;storageKey?:string};

export function SourceImageUploader(props:UploadProps){
 const {userId,organizationId}=props.scope;
 return <UploadQueue key={JSON.stringify([organizationId,userId,props.storageKey])} {...props}/>;
}

function UploadQueue({onReference,scope,disabled,onImage,onBlocked,onMedia,allowNewUpload=true,uploadLabel="上传并添加图片链接",storageKey=key,maxFiles,staged}:UploadProps){
 const context=useWorkbenchContext(),flight=useRef(false),abort=useRef<AbortController|null>(null);
 const current=useRef({scope,disabled,onImage,onMedia});
 useEffect(()=>{current.current={scope,disabled,onImage,onMedia}},[scope,disabled,onImage,onMedia]);
 const [pending,setPending]=useState<MediaIntent|null>(()=>load(storageKey));
 const [files,setFiles]=useState<File[]>([]);
 const received=useRef(false);
 const queue=useRef<HTMLDivElement>(null);
 useEffect(()=>{
  if(!staged||received.current||pending||disabled||files.length||!maxFiles||staged.files.length>maxFiles)return;
  received.current=true;
  // Consume only the local queue for this new message. Upload still requires a click.
  setFiles(staged.files);
  staged.onTaken();
  queue.current?.scrollIntoView?.({block:"center"});
 },[disabled,files.length,maxFiles,pending,staged]);
 const [busy,setBusy]=useState(false),[error,setError]=useState(""),[canReplay,setCanReplay]=useState(false);
 const foreign=!!pending&&(pending.userId!==scope.userId||pending.organizationId!==scope.organizationId);
 const multiple=maxFiles!==undefined;
 const blocked=busy||!!pending||(multiple&&files.length>0);
 const locked=disabled||busy||foreign||(pending?!canReplay:!allowNewUpload);
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!flight.current),[context]);
 useEffect(()=>()=>abort.current?.abort(),[]);
 useEffect(()=>{onBlocked(blocked);},[blocked,onBlocked]);

 function choose(list:FileList|null){
  if(!list?.length||flight.current||locked)return;
  const batch=Array.from(list);
  if(batch.length>(pending?1:maxFiles??1)){setError(pending?"请重新选择原文件。":"本次最多还可选择 "+maxFiles+" 张图片。");return;}
  const problem=photoSelectionError(batch,multiple);
  if(problem){setError(problem);return;}
  setFiles(pending?[batch[0],...files.slice(1)]:batch);
  setError("");
 }

 async function run(verify:boolean){
  if(flight.current||disabled||foreign||(verify?!pending:locked||!files.length))return;
  const controller=new AbortController();
  abort.current=controller;flight.current=true;setBusy(true);setError("");
  let activeIntent:MediaIntent|null=null;
  const valid=()=>!controller.signal.aborted&&!current.current.disabled&&
    current.current.scope.userId===scope.userId&&current.current.scope.organizationId===scope.organizationId;
  try{
   if(verify&&pending){
    await readSourceImage(pending,controller.signal);
    if(valid()){setCanReplay(true);setError("原图片可读取，上传确认尚未完成。请使用同一文件重试原上传。");}
    return;
   }
   // Keep one outstanding upload. A later file must never replace a pending proof.
   for(const [index,file] of files.entries()){
    if(!valid())return;
    const photo=await preparePhoto(scope,file);
    if(!valid())return;
    const {intent}=photo,hash=intent.hash;
    if(index===0&&pending&&(hash!==pending.hash||intent.bytes!==pending.bytes)){
     setError("待核实的操作只允许重新选择原文件。");return;
    }
    const result=await uploadPhoto(storageKey,photo,controller.signal,valid,index===0?pending:null,value=>{
     activeIntent=value;setPending(value);setCanReplay(false);
    });
    if(controller.signal.aborted)return;
    if(!valid()){setError("身份或权限已变化，请恢复原身份与权限后核实图片。");return;}
    setPending(null);setFiles(files.slice(index+1));
    current.current.onImage(result.url);current.current.onMedia?.(result);
   }
  }catch(e){
   if(controller.signal.aborted)return;
   if(e instanceof CollectionAPIError){
    setCanReplay(verify&&e.code==="NOT_FOUND");
    if(!verify&&e.status>=400&&e.status<500&&e.code!=="OUTCOME_UNKNOWN"){
     if(localStorage.getItem(storageKey)===JSON.stringify(activeIntent))localStorage.removeItem(storageKey);
     setPending(null);
    }
    setError(e.code==="STORAGE_LIMIT_EXCEEDED"?"企业存储空间不足，请在资源与额度购买扩容后重新上传。已有图片不会被删除。":
     verify&&e.code==="NOT_FOUND"?"未发现原图片，可重新选择同一文件后重试。":
     e.code==="INVALID_REQUEST"?"请选择有效 JPEG 或 PNG 图片，每张最多 3 MB。":"上传结果尚未确认，请核实原图片。");
   }else setError("图片处理未完成，请核对当前文件后再继续。");
  }finally{flight.current=false;if(!controller.signal.aborted)setBusy(false);}
 }
 return <div ref={queue} className="space-y-3 rounded-lg border border-dashed border-border bg-muted p-4"
  onDragOver={multiple?event=>event.preventDefault():undefined}
  onDrop={multiple?event=>{event.preventDefault();choose(event.dataTransfer.files)}:undefined}>
  <p className="text-sm text-muted-foreground">{multiple&&!pending?"可多选或拖入图片。":""}支持 JPEG / PNG，每张最多 3 MB。上传后会生成公开商品图片链接，本地试用链接仅本机可访问。</p>
  {foreign?<p role="alert">原身份与企业下有待核实的图片，请切回后处理。</p>:<>
   <label className="grid gap-2 text-sm">图片文件<Input type="file" multiple={multiple&&!pending} accept="image/jpeg,image/png" disabled={locked}
    onChange={e=>{choose(e.target.files);e.target.value="";}}/></label>
   {files.length>0&&<ul className="max-h-40 overflow-auto break-all text-xs">{files.map((file,i)=><li key={i}>
    {i===0&&busy?"正在处理 · ":null}{file.name}
    {onReference&&!pending&&!busy&&<Button type="button" size="sm" variant="outline" disabled={disabled} aria-label={"仅作资料 "+file.name}
      onClick={()=>{
        if(flight.current)return;
        // Even when private storage is unavailable a reference must never stay in the public queue.
        setFiles(prior=>prior.filter((_,n)=>n!==i));
        setError(onReference(file)?"":"资料未加入。请核实资料区的数量和文件大小，重新选择这份资料。");
      }}>仅作资料</Button>}
    {multiple&&!pending&&!busy&&<Button size="sm" type="button" variant="ghost" disabled={disabled} aria-label={"移除待上传图片 "+(i+1)}
     onClick={()=>{setFiles(files.filter((_,n)=>n!==i));setError("")}}>移除</Button>}
   </li>)}</ul>}
   {pending?<div className="space-y-2"><p className="text-xs">{storageKey===key?`原图片待核实：${pending.hash.slice(0,16)}`:"图片上传结果待核实"}</p>
    <div className="flex flex-wrap gap-2">
     <Button type="button" size="sm" disabled={disabled||busy} onClick={()=>void run(true)}>核实原图片</Button>
     {canReplay&&files.length>0?<Button type="button" size="sm" variant="outline" disabled={disabled||busy} onClick={()=>void run(false)}>重试原文件</Button>:null}
    </div></div>:<Button type="button" size="sm" disabled={locked||!files.length} onClick={()=>void run(false)}>
     {files.length>1?`上传 ${files.length} 张图片`:uploadLabel}</Button>}
  </>}
  {busy?<p role="status" className="text-sm">正在处理图片…</p>:null}
  {error?<p role="alert" className="text-sm text-destructive">{error}</p>:null}
 </div>;
}
