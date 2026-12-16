"use client";

import {useState,useRef,useEffect} from "react";
import Image from "next/image";
import {LockKeyhole} from "lucide-react";
import {Button} from "@/components/ui/button";
import {Textarea} from "@/components/ui/textarea";
import {Checkbox} from "@/components/ui/checkbox";
import {base64,ImagePreview} from "../ai-workbench/chat-image-draft";
import {AIWorkbenchError,requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {maximumChatImageBytes,type OwnIntakeBody} from "@/lib/contracts/ai-workbench";
import {proposalProtocol,type DraftCopy,type DraftView,draftCopy} from "@/lib/contracts/own-proposal";
import {variantCombinationKey} from "./own-product-model";
import {mergeProposal,restoreProposal} from "./chat-proposal-model";

type Intake=Awaited<ReturnType<typeof requestAIWorkbench<"own-intake-read">>>;
export type ProposalCard={member:string;message:string;path:string;draft:DraftView;onResolved?:(reply:Exclude<Intake,{state:"editing"}>)=>void};
type Editor=DraftCopy["form"];
const empty={notes:"",goal:"",style:"",answers:"",photos:[]};
const equal=(a:unknown,b:unknown)=>JSON.stringify(a)===JSON.stringify(b);
export function openProposal(card?:ProposalCard,mediaKey?:string){
 const key=mediaKey+":working";
 const draft=card?.draft;
 if(!draft)return;
 try{
  const raw=sessionStorage.getItem(key);
  if(raw){
   const saved=JSON.parse(raw);
   const local=restoreProposal(saved.copy);
   if(!local)throw new Error();
   if(saved.revision===draft.revision)return {key,copy:local};
   if(!equal(local,draft.copy))return {key,copy:local,conflict:true};
  }
  return {key,copy:draft.copy};
 }catch{return {key,copy:draft.copy,unavailable:true}}
}

export function useChatProposal(scope:AIScope,card:ProposalCard|undefined,opened:ReturnType<typeof openProposal>,
 form:Editor,media:OwnIntakeBody["images"],blocked:boolean,apply:(copy:DraftCopy)=>void){
 const [draft,setDraft]=useState<DraftView>(card?.draft??{revision:0});
 const [values,setValues]=useState(opened?.copy?.input??empty);
 const [problem,setProblem]=useState("");
 const [storageIssue,setStorageIssue]=useState(!!opened?.unavailable);
 const [conflict,setConflict]=useState(!!opened?.conflict);
 const [busy,setBusy]=useState(false);
 const [files,setFiles]=useState<File[]>([]);
 const [clear,setClear]=useState(false);
 const [choose,setChoose]=useState<string[]>([]);
 const [check,setCheck]=useState(false);
 const submitted=useRef<{id:string;serialized:string;files:File[];clear:boolean}|null>(null);
 const running=useRef<AbortController|null>(null);
 useEffect(()=>()=>{running.current?.abort()},[]);
 const copy:DraftCopy={form,input:{...values,photos:media},references:draft.copy?.references??{}};
 const typed=draftCopy.safeParse(copy);
 const baseline=restoreProposal(draft.copy);
 const dirty=!!card&&(!typed.success||!equal(typed.data,baseline));
 const changed=files.length>0||clear||!equal(typed.data?.input,baseline?.input);
 const serialized=typed.success?JSON.stringify({revision:draft.revision,copy:typed.data}):"";
 const key=opened?.key;
 useEffect(()=>{
  if(!key||conflict||!serialized)return;
  try{
   if(dirty)sessionStorage.setItem(key,serialized);
   else sessionStorage.removeItem(key);
  }catch{queueMicrotask(()=>setStorageIssue(true))}
 },[key,serialized,dirty,conflict]);
 function stage(add:File[]){
  const next=[...files,...add];
  if(next.length>4||next.some(f=>!["image/jpeg","image/png"].includes(f.type)||!f.size||f.size>maximumChatImageBytes)||next.reduce((n,f)=>n+f.size,0)>2*1024*1024){
   setProblem("请选用 JPG 或 PNG 资料图，每张不超过 768 KB，合计不超过 2 MB。");return false;
  }
  setFiles(next);setClear(false);setProblem("");return true;
 }
 function restore(v:DraftView){
  if(!v.copy)return;
  setDraft(v);setValues(v.copy.input);apply(v.copy);setConflict(false);
  setFiles([]);setClear(false);setChoose([]);setCheck(false);setProblem("");
 }
 const manual=draft.canRetryOnce===true;
 const canRepeat=!!draft.request&&draft.outcome==="invalid"&&!draft.proposal&&!draft.retried&&
   (manual?!draft.canReanalyze:!!draft.canReanalyze)&&!changed&&!check&&!!typed.success&&
   !draft.photosPending&&!draft.referencesPending&&draft.available!==false;
 async function act(intent:"sync"|"claim"|"reanalyze"|"adopt"|"read"|"save",save?:OwnIntakeBody,selection=choose,preview?:Editor,
  follow?:{reply:string;accepted:(request?:string)=>void}|{reviewed:Editor}){
  if(!card||running.current||blocked||conflict&&intent!=="read")return;
  if(intent==="reanalyze"&&!canRepeat)return;
  const controller=new AbortController();
  const signal=controller.signal;
  running.current=controller;setBusy(true);setProblem("");
  let current=draft;
  const common={scope,expectedMember:card.member,signal};
  async function post(body:{expected:number;[key:string]:unknown},id=crypto.randomUUID() as string){
   if(signal.aborted||!card)throw new Error();
   submitted.current={id,serialized,files,clear};
   const v=await requestAIWorkbench({...common,route:"own-intake-proposal",method:"POST",path:card.path+"/proposal",key:id,body});
   if(signal.aborted||v.state!=="editing"||v.messageId!==card.message||!v.draft?.copy||v.draft.lastAction!==id||
      v.draft.revision!==body.expected+1)throw new Error();
   if(current.request!==v.draft.request||current.proposal?.digest!==v.draft.proposal?.digest)setChoose([]);
   submitted.current=null;
   current=v.draft;setDraft(current);setCheck(false);
  }
  try{
   if(intent==="read"){
    const v=await requestAIWorkbench({...common,route:"own-intake-read",method:"GET",path:card.path});
    if(signal.aborted||v.messageId!==card.message)throw new Error();
    if(v.state!=="editing"){
     if(!card.onResolved)throw new Error();
     card.onResolved(v);
     return;
    }
    if(!v.draft)throw new Error();
    const sent=submitted.current;
    if(sent&&v.draft.copy&&sent.id===v.draft.lastAction&&sent.files===files&&sent.clear===clear&&files.length){
     // The upload may have settled while the user edited the title. A
     // receipt for the original group never overwrites newer form values.
     submitted.current=null;
     if(!v.draft.referencesPending)setFiles([]);
     if(draft.request!==v.draft.request||draft.proposal?.digest!==v.draft.proposal?.digest)setChoose([]);
     setDraft(v.draft);setCheck(false);return;
    }
    if(sent&&v.draft.copy&&sent.id===v.draft.lastAction&&sent.serialized===serialized&&sent.files===files&&sent.clear===clear){
     // Only an exact acknowledgement can replace unsynced edits.
     submitted.current=null;
     restore(v.draft);
     return;
    }
    if(v.draft.revision!==draft.revision&&(dirty||!!files.length||clear)){
     setDraft(v.draft);setConflict(true);return;
    }
    if(draft.request!==v.draft.request||draft.proposal?.digest!==v.draft.proposal?.digest)setChoose([]);
    setDraft(v.draft);setCheck(false);
    if(!dirty&&!files.length&&!clear&&v.draft.copy)restore(v.draft);
    return;
   }
   if(!typed.success){setProblem("图片或描述未能与当前商品对应，请先核对。");return}
   if(intent==="adopt"&&(!selection.length||!draft.proposal||changed))return;
   const {form:editor,input}=typed.data;
   let replyCopy:DraftCopy|undefined;
   let merged:Editor|undefined;
   if(intent==="adopt"&&draft.proposal){
    try{merged=preview??mergeProposal(typed.data,draft.proposal.result,selection)}
    catch(e){setProblem((e as Error).message);return}
   }
   if(follow&&"reply" in follow){
    // A reply can revise the untouched proposal only. Use the acknowledged
    // input, never a render's stale values, to start a new analysis.
    if(intent!=="claim"||dirty||changed||check||!draft.proposal||draft.adopted?.length||!follow.reply.trim())return;
    const answers=[input.answers,follow.reply.trim()].filter(Boolean).join("\n");
    if(new TextEncoder().encode(answers).length>4096){setProblem("补充资料较长，请精简后再发送。");return}
    const next={...input,answers};
    replyCopy={...typed.data,input:next};
    await post({kind:"edit",expected:current.revision,input:next,form:editor});
    if(!equal(restoreProposal(current.copy),replyCopy))throw new Error();
    restore(current);
   }else if(files.length||clear){
    const resume=files.length>0&&draft.referencesPending;
    const data=files.length?{files:await Promise.all(files.map(base64))}:{removeReferences:true};
    if(resume){
     const original=draft.copy;
     if(!original||!draft.lastAction||original.references.key!==draft.lastAction)throw new Error();
     await post({kind:"reference",expected:draft.revision-1,input:original.input,form:original.form,...data},draft.lastAction);
    }else{
     await post({kind:"reference",expected:current.revision,input,form:editor,...data});
    }
    if(current.referencesPending)throw new Error();
    setFiles([]);setClear(false);
    if(resume&&dirty&&intent!=="save")await post({kind:"edit",expected:current.revision,input,form:editor});
   }else if(dirty&&intent!=="save"){
    await post({kind:"edit",expected:current.revision,input,form:editor});
   }
   if(intent==="save"&&save){
    await post({kind:"edit",expected:current.revision,input,form:editor,save});
    return {...save,draftRevision:current.revision};
   }
   if(intent==="claim"&&!current.request&&current.available===true&&current.canAnalyze===true&&current.copy&&!current.photosPending&&!current.referencesPending&&!current.proposal&&!current.outcome){
    await post({kind:"claim",protocol:proposalProtocol,expected:current.revision});
   }
   if(follow&&"reply" in follow){
    if(!equal(restoreProposal(current.copy),replyCopy))throw new Error();
    restore(current);
    follow.accepted(current.proposal?current.request:undefined);
   }
   if(intent==="reanalyze"&&current.request===draft.request&&current.outcome==="invalid"&&!current.retried&&
      !current.proposal&&!current.photosPending&&!current.referencesPending&&current.available!==false&&
      current.revision===draft.revision+(dirty?1:0)&&(manual?current.canRetryOnce&&!current.canReanalyze:current.canReanalyze&&!current.canRetryOnce)){
    await post({kind:"claim",protocol:proposalProtocol,previous:current.request,expected:current.revision,...(manual?{retryOnce:true}:{})});
   }
   if(intent==="adopt"&&draft.proposal&&merged){
    await post({kind:"adopt",expected:current.revision,input,form:merged,select:{fields:selection,digest:draft.proposal.digest}});
    restore(current);
    if(save&&follow&&"reviewed" in follow){
     if(current.proposal?.digest!==draft.proposal.digest||!current.adopted||
        !selection.every(field=>current.adopted?.includes(field))||
        !equal(restoreProposal(current.copy),restoreProposal({...typed.data,form:merged})))throw new Error();
     await post({kind:"edit",expected:current.revision,input,form:follow.reviewed,save});
     if(!equal(restoreProposal(current.copy),restoreProposal({...typed.data,form:follow.reviewed})))throw new Error();
     restore(current);
     return {...save,draftRevision:current.revision};
    }
   }
  }catch(error){
   if(!signal.aborted&&error instanceof AIWorkbenchError&&error.commandAccepted===false&&error.code==="INVALID_REQUEST"){
    submitted.current=null;setCheck(false);setProblem("这次资料未提交整理。请精简商品说明或减少图片后再试。");return;
   }
   if(!signal.aborted){setCheck(true);setProblem("还没有确认本次操作的结果。请先查看最新进度，已提交的整理不会自动重发。")}
  }finally{
   running.current=null;
   if(!signal.aborted)setBusy(false);
  }
 }
 const refs=draft.copy?.references.images??[];
 const sizes=[...media.map(p=>p.bytes),...(files.length?files.map(f=>f.size):clear?[]:refs.map(r=>r.bytes))];
 const over=sizes.length>4||sizes.some(n=>n>maximumChatImageBytes)||sizes.reduce((a,b)=>a+b,0)>2*1024*1024;
 const result=draft.proposal?.result;
 const existing=new Map((form.mode==="single"?[form.single]:form.rows).map(r=>[variantCombinationKey(r.attributes),r]));
 const evidence=(v:{quote?:string;sources?:string[]})=>[...(v.sources??[]).map(hash=>{
  const i=draft.copy?.input.photos.findIndex(p=>p.hash===hash)??-1;
  return i>=0?"原图 "+(i+1):"资料图 "+(1+refs.findIndex(r=>r.sha256===hash));
 }),v.quote&&"“"+v.quote+"”"].filter(Boolean).join(" · ");
 const select=(field:string,label:string)=><label className="flex items-center gap-2 font-medium"><Checkbox aria-label={"采用"+label} checked={choose.includes(field)} onChange={event=>setChoose(event.target.checked?[...choose,field]:choose.filter(x=>x!==field))}/>采用{label}</label>;
 const suggestion=(field:string,label:string,v:{value:string;quote?:string;sources?:string[]}|undefined,prior?:string)=>v&&<div key={field} className="space-y-1 rounded-lg border bg-background p-3">
  {select(field,label)}<p className="whitespace-pre-line">{v.value}</p>
  <p className="text-xs text-muted-foreground">{evidence(v)}</p>
  {prior!==undefined&&prior!==v.value&&<p className="text-xs">选中后替换当前内容「{prior||"留空"}」</p>}
 </div>;
 const locked=blocked||busy||conflict||check||!!draft.photosPending;
 const materials=card&&<fieldset disabled={busy||blocked} className="grid min-w-0 gap-2 text-sm">
  <label className="grid gap-1">商品资料<Textarea rows={2} placeholder="把你知道的商品信息发给我" value={values.notes} onChange={e=>setValues({...values,notes:e.target.value})}/></label>
  {values.goal&&<p>销售目标 · {values.goal}</p>}
  {values.style&&<p>文案偏好 · {values.style}</p>}
  {values.answers&&<p>已补充 · {values.answers}</p>}
  <div className="space-y-2 rounded-lg border border-dashed bg-background p-3">
   <label className="flex flex-wrap items-center gap-2"><LockKeyhole size={15} aria-hidden/>仅作资料的截图
    <input className="max-w-full text-xs file:mr-2 file:rounded-md file:bg-muted file:p-2" aria-label="选择资料截图" type="file" accept="image/jpeg,image/png" multiple onChange={e=>{stage(Array.from(e.target.files??[]));e.target.value=""}}/>
   </label>
   {!!refs.length&&<div>{clear?"下次同步时移除":files.length?"新选择将替换这组资料":draft.referencesPending?"上传未完成，请按原顺序重选同一组图片或移除":"已同步"} · {refs.map((r,i)=>"资料图 "+(i+1)+"（"+r.w+"×"+r.h+"）").join("、")}
    {!files.length&&<Button type="button" variant="ghost" size="sm" onClick={()=>setClear(!clear)}>{clear?"撤销移除":"移除资料图"}</Button>}</div>}
   {!!files.length&&<><p>{draft.referencesPending?"请保持原来的截图和顺序，同步时将继续完成上次上传。":"资料图仅在本页预览，刷新前请同步。"}</p><div className="flex flex-wrap gap-2">{files.map((blob,i)=><ImagePreview key={i} blob={blob} index={i} compact onRemove={()=>setFiles(files.filter((_,n)=>n!==i))}/>)}</div></>}
  </div>
 </fieldset>;
 const choices=card&&result&&<div className="space-y-3">
   <h3 className="font-semibold">只采用勾选的内容</h3>
   {changed&&<p>资料已改变。原建议仅供核对，请按新资料重新整理。</p>}
   <fieldset disabled={changed||locked} className="grid gap-2 disabled:opacity-70">
    {suggestion("title","商品名称",result.title,form.title)}
    {suggestion("brand","品牌",result.brand,form.brand)}
    {suggestion("description","商品描述",result.description,form.description)}
    {Object.entries(result.attributes??{}).map(([k,v])=>suggestion("attribute:"+k,k,v,form.attributes.find(a=>a.name.trim()===k)?.value))}
    {!!result.variants?.length&&<div className="space-y-2 rounded-lg border bg-background p-3">
     {select("variants","建议的规格组合")}
     <p className="text-xs">核对原文后逐项选择。勾选的值会替换对应规格的现有内容。</p>
     {result.variants.map((v,i)=>{
      const row=existing.get(variantCombinationKey(v.attributes));
      return <div key={i} className="space-y-1 border-t pt-2">
      <p>规格 {i+1} · {Object.entries(v.attributes).map(([k,x])=>k+" "+x).join(" / ")||"单规格"}</p>
      {row&&(row.sku||row.currency||row.price||row.stock)&&<p className="text-xs text-muted-foreground">当前编码 {row.sku||"未填"} · 售价 {[row.currency,row.price].filter(Boolean).join(" ")||"未填"} · 库存 {row.stock||"未填"}</p>}
      <div className="flex flex-wrap gap-x-4 gap-y-2">
       {v.sku&&select("sku:"+(i+1),"编码 "+v.sku)}
       {v.priceSuggestion?.currency?select("price:"+(i+1),v.priceSuggestion.currency+" "+v.priceSuggestion.amount):v.priceSuggestion&&<span>售价 {v.priceSuggestion.amount}，请核实币种</span>}
       {v.stockSuggestion&&select("stock:"+(i+1),"库存 "+v.stockSuggestion.quantity)}
      </div>
      <p className="text-xs text-muted-foreground">{[evidence(v),v.priceSuggestion?.evidence,v.stockSuggestion?.evidence].filter(Boolean).join(" · ")}</p>
     </div>})}
    </div>}
    <div className="space-y-2 rounded-lg border bg-background p-3">{select("photos","建议的图片顺序和分配")}
     {result.photos.map((p,i)=>{
      const original=draft.copy?.input.photos.find(photo=>photo.hash===p.id);
      return <div key={p.id} className="flex items-center gap-3 border-t pt-2">
      {original&&<Image src={"/api/image-proxy?url="+encodeURIComponent(original.url)} alt={evidence({sources:[p.id]})} unoptimized width={56} height={56} className="size-14 shrink-0 rounded-md object-contain"/>}
      <p>{evidence({sources:[p.id]})} · {p.use==="skip"?"暂不选用，请在图库核对移除":p.use==="variant"?"规格 "+p.variant:i===result.photos.findIndex(x=>x.use==="common")?"商品主图":"共用图"} · {p.reason}</p></div>})}
    </div>
    <div><Button type="button" disabled={!choose.length} onClick={()=>void act("adopt")}>采用所选建议</Button></div>
   </fieldset>
   {([["建议补充",result.gallery?undefined:result.gaps],["请一起核对",result.questions]] as const).map(([label,list])=>!!list?.length&&<div key={label} className="space-y-1"><h4 className="font-medium">{label}</h4>{list.map((s,i)=><div key={i}><p>{s.value}</p><span className="text-xs text-muted-foreground">{evidence(s)}</span></div>)}</div>)}
  </div>;
 const feedback=card&&<>
  {conflict?<p role="status">另一窗口已更新</p>:storageIssue||!typed.success?<p role="status">本页改动未暂存</p>:null}
  {busy&&<p role="status">正在处理，请稍候…</p>}
  {draft.referencesPending&&<p role="status">资料截图还没有上传完成，请重新选择原截图或移除。</p>}
  {over&&<p role="alert">图片超过整理上限，请减少或压缩图片。</p>}
  {draft.photosPending&&<p role="alert">暂时无法核实商品照片，已保留草稿。请稍后查看最新进度。</p>}
  {draft.available===false&&!result&&<p role="status">智能整理暂不可用，已填写的内容仍可核对。</p>}
  {draft.available!==false&&draft.canAnalyze===false&&!draft.request&&!changed&&<p role="status">资料已保留，暂时无法智能整理。可以自行补充，或查看最新进度。</p>}
  {draft.reanalyzed&&<p className="text-xs text-muted-foreground">上一次整理未能生成可用建议，已保留原记录。以下是重新整理的进度。</p>}
  {draft.request&&!result&&!check&&<p role="status">{draft.outcome==="invalid"?
   (draft.reason||"整理已结束，返回的内容无法采用。")+
    (draft.retried?" 补充或修改资料后，可以按新资料整理。":canRepeat?" 原图和资料已保留。":" 请核对原资料。"):
   draft.outcome==="not_sent"?"本次未发送到模型，请核对智能体设置。":"结果待核实，请查看最新进度。"}</p>}
  {canRepeat&&!locked&&!over&&<div className="space-y-2">
   <p className="text-xs text-muted-foreground">原图和资料会再次发送给 OpenAI，费用由企业承担。已填内容会保留。</p>
   <Button type="button" variant="outline" onClick={()=>void act("reanalyze")}>{manual?"重新分析一次":"重新整理这份资料"}</Button>
  </div>}
  {conflict&&<p role="alert">保留了本页的改动。请先复制要保留的内容，再载入其他窗口的版本。</p>}
  {problem&&<p role="alert">{problem}</p>}
  {(!result||check||conflict||changed||!draft.copy?.input.notes)&&<div className="flex flex-wrap gap-2">
   {conflict&&draft.copy&&<Button type="button" variant="outline" onClick={()=>restore(draft)}>放弃本页更改并载入会话版本</Button>}
   <Button type="button" variant="outline" size="sm" disabled={busy} onClick={()=>void act("read")}>查看最新进度</Button>
  </div>}
 </>;
 const actions=card&&<>
  {(!draft.request||changed)&&(draft.canAnalyze||changed)&&<>
   {draft.available!==false&&<p className="text-xs text-muted-foreground">整理时，图片和文字会发给 OpenAI，费用由企业承担。</p>}
   <Button type="button" disabled={locked||!draft.available||!typed.success||!media.length||over||draft.referencesPending&&!files.length&&!clear}
     onClick={()=>void act("claim")}>{draft.request?"按新资料整理":draft.copy&&!dirty&&draft.copy.input.notes?"继续智能整理":"整理商品资料"}</Button>
  </>}
  {(dirty||changed||draft.referencesPending||!draft.copy?.input.notes)&&<Button type="button" variant="ghost" disabled={locked} onClick={()=>void act("sync")}>同步草稿</Button>}
 </>;
 return {materials,feedback,choices,actions,draft,busy,dirty,changed,copy,stage,locked,check,conflict,
  adopt:(fields:string[],preview:Editor)=>act("adopt",undefined,fields,preview),
  reply:(reply:string,accepted:(request?:string)=>void)=>act("claim",undefined,[],undefined,{reply,accepted}),
  adoptAndPrepare:(fields:string[],preview:Editor,reviewed:Editor,body:OwnIntakeBody)=>
   act("adopt",body,fields,preview,{reviewed}),
  prepare:(body:OwnIntakeBody)=>act("save",body)};
}
