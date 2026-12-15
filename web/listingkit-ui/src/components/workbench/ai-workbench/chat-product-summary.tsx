"use client";

import Image from "next/image";
import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {AIWorkbenchError} from "@/lib/api/ai-workbench";
import {Sparkles} from "lucide-react";
import type {OwnIntakeBody} from "@/lib/contracts/ai-workbench";
import type {DraftCopy,DraftView} from "@/lib/contracts/own-proposal";
import {mergeProposal} from "../collections/chat-proposal-model";
import {storageKey,activeRows,claimNotes,missingFields,postNotes,readyToAnalyze,summaryFields,summarySave,type Card} from "./chat-product-notes";

type SummaryProps=Omit<Card,"signal">&{
 draft:DraftView&{copy:DraftCopy};disabled:boolean;
 refresh:()=>Promise<boolean>;edit:()=>void;update:(d:DraftView)=>void;save:(body:OwnIntakeBody)=>void;
};

export function ChatProductSummary({scope,member,conversation,message,draft,disabled,refresh,edit,update,save}:SummaryProps){
 const {copy,proposal}=draft;
 const result=proposal?.result;
 const adopted=!!draft.adopted?.length;
 const [preview]=useState(()=>{
  if(!result||adopted)return copy.form;
  try{return mergeProposal(copy,result,summaryFields(result))}catch{return null}
 });
 const [form,setForm]=useState(preview??copy.form);
 const [working,setWorking]=useState(false);
 const [uncertain,setUncertain]=useState(false);
 const [error,setError]=useState("");
 const active=useRef<AbortController|null>(null);
 useEffect(()=>()=>active.current?.abort(),[]);
 const locked=working||disabled;
 const rows=activeRows(form);
 const missing=missingFields(form);
 const unassigned=form.images.filter(url=>!form.commonImages.includes(url)&&!rows.some(r=>r.images.includes(url)));
 const fields={price:"售价",currency:"币种",sku:"商品编码",title:"商品名称"};
 const label=(n:number)=>Object.values(rows[n]?.attributes??{}).join(" / ")||"单规格";
 const name=(url:string)=>url===form.commonImages[0]?"主图":form.commonImages.includes(url)?"商品图":
   unassigned.includes(url)?"建议跳过":label(rows.findIndex(r=>r.images.includes(url)));
 const [required]=useState(()=>missingFields(form));
 function adjust(){
  if(adopted&&JSON.stringify(form)!==JSON.stringify(copy.form)){
   try{
    const key=storageKey(scope,member,conversation,message)+":media:working";
    if(sessionStorage.getItem(key)!==null)throw Error();
    sessionStorage.setItem(key,JSON.stringify({revision:draft.revision,copy:{...copy,form}}));
   }catch{setError("无法将补充内容带入编辑器，请先保留本页改动。");return}
  }
  edit();
 }
 function fillCodes(){
  const next=structuredClone(form);
  activeRows(next).forEach((r,i)=>{if(!r.sku.trim())r.sku="SM-"+message.slice(0,8).toUpperCase()+"-"+(i+1)});
  setForm(next);
 }
 async function run(intent:"claim"|"adopt"|"save"){
  if(active.current||locked||uncertain)return;
  const controller=new AbortController();
  active.current=controller;setWorking(true);setError("");
  const card={scope,member,conversation,message,signal:controller.signal};
  try{
   if(intent==="claim"){
    update(await claimNotes(card,draft));
   }else if(intent==="adopt"&&proposal&&preview&&!adopted){
    update(await postNotes(card,draft,{kind:"adopt",form:preview,input:copy.input,
      select:{digest:proposal.digest,fields:summaryFields(proposal.result)}}));
   }else if(intent==="save"&&adopted&&!missing.length&&!unassigned.length){
    let body:OwnIntakeBody;
    try{body=summarySave({...copy,form})}
    catch(e){setError((e as Error).message);return}
    const next=await postNotes(card,draft,{kind:"edit",form,input:copy.input,save:body});
    save({...body,draftRevision:next.revision});
   }
  }catch(e){
   if(controller.signal.aborted)return;
   if(e instanceof AIWorkbenchError&&e.commandAccepted===false){
    setError("这次操作未提交，请核对商品资料后再试。");
   }else setUncertain(true);
  }finally{
   if(!controller.signal.aborted)setWorking(false);
   active.current=null;
  }
 }
 const pending=draft.referencesPending||draft.photosPending||!!draft.request&&!result&&!draft.outcome;
 const canContinue=readyToAnalyze(draft)&&!uncertain;
 function evidence(value:{quote?:string;sources?:string[]}){
  return [value.quote,...(value.sources??[]).map(hash=>{
   const n=copy.input.photos.findIndex(p=>p.hash===hash);
   if(n>=0)return "原图 "+(n+1);
   const ref=copy.references.images?.findIndex(p=>p.sha256===hash)??-1;
   return ref>=0?"资料图 "+(ref+1):"来源待核实";
  })].filter(Boolean).join(" · ");
 }
 const primary=copy.input.photos.findIndex(p=>p.url===form.commonImages[0]);
 const prefix=adopted?"已采用，尚未保存":result?"商品资料已整理，请核对":"已收到商品资料";
 return <section aria-label="商品资料摘要" className="grid min-w-0 gap-3 text-sm [overflow-wrap:anywhere]">
  <h3 className="flex items-center gap-2 font-semibold"><Sparkles size={16} aria-hidden className="text-primary"/>{prefix}</h3>
  <div className="flex flex-wrap gap-2">
   {form.images.map((url,index)=><figure key={url} className="w-20">
    <Image unoptimized src={"/api/image-proxy?url="+encodeURIComponent(url)} alt={"商品照片 "+(index+1)} width={80} height={80} className="aspect-square rounded-lg border object-contain"/>
    {result&&<figcaption className="mt-1 text-center text-xs text-muted-foreground">{name(url)}</figcaption>}
   </figure>)}
  </div>
  {!!copy.references.images?.length&&<p className="text-xs text-muted-foreground">另有 {copy.references.images.length} 张资料截图，仅用于整理，不进入商品相册。</p>}
  {result&&preview?<div className="grid gap-2">
   {form.title&&<p className="text-base font-semibold">{form.title}</p>}
   {form.brand&&<p>{form.brand}</p>}
   {form.description&&<p className="whitespace-pre-line leading-relaxed">{form.description}</p>}
   {!!form.attributes.length&&<dl className="flex flex-wrap gap-x-4 gap-y-1 text-xs">{form.attributes.map(a=><div key={a.id} className="flex gap-1"><dt className="text-muted-foreground">{a.name}</dt><dd>{a.value}</dd></div>)}</dl>}
   {!!rows.length&&<div className="overflow-x-auto"><table className="w-full text-left text-xs tabular-nums sm:text-sm">
    <thead className="text-muted-foreground"><tr><th>规格</th><th>售价</th><th>库存</th><th>商品编码</th></tr></thead>
    <tbody>{rows.map((r,i)=><tr key={r.id} className="border-t">
     <td className="py-2 pr-2">{label(i)}</td>
     <td className="pr-2">{r.currency&&r.price?r.currency+" "+Number(r.price).toLocaleString("en-US",{minimumFractionDigits:2,maximumFractionDigits:20,useGrouping:false}):"待补充"}</td>
     <td>{r.stock||"未提供"}</td><td>{r.sku||"待补充"}</td></tr>)}</tbody>
   </table></div>}
   {primary>=0&&<p className="text-xs text-muted-foreground">原图 {primary+1} 作主图 · {result.photos.find(p=>p.id===copy.input.photos[primary].hash)?.reason}</p>}
   {result.gaps?.map((g,i)=><p key={i}>补图建议 · {g.value}</p>)}
   {!!unassigned.length&&<p>有 {unassigned.length} 张图还没安排用途，请在调整资料时选用或移除。</p>}
   {!adopted&&!!missing.length&&<p>采用后只需补充{Array.from(new Set(missing.map(v=>fields[v.name]))).join("、")}{missing.some(v=>v.name==="sku")?"，商品编码可一键生成":""}。</p>}
   {adopted&&!!required.length&&<fieldset disabled={locked||uncertain} className="grid gap-2">
    <legend className="font-medium">补齐后即可保存</legend>
    {required.some(v=>v.name==="sku")&&<Button type="button" size="sm" variant="outline" className="w-fit" onClick={fillCodes}>为缺少编码的规格生成新编码</Button>}
    <div className="grid gap-2 sm:grid-cols-3">{required.map(({name,row})=><label key={row+name} className="grid gap-1 text-xs">
      {name==="title"?fields[name]:label(row)+" · "+fields[name]}
      <Input value={name==="title"?form.title:rows[row][name]} onChange={e=>{
       const next=structuredClone(form);
       if(name==="title")next.title=e.target.value;
       else activeRows(next)[row][name]=name==="currency"?e.target.value.toUpperCase():e.target.value;
       setForm(next);
      }}/>
    </label>)}</div>
   </fieldset>}
  </div>:<p className="whitespace-pre-line">{copy.input.notes}</p>}
  {!!result?.questions?.length&&<p className="text-xs">有 {result.questions.length} 条待核实的建议，可展开原始资料查看。</p>}
  {result&&<details className="text-xs text-muted-foreground"><summary className="cursor-pointer">原始资料与图片选择依据</summary>
   <p className="my-2 whitespace-pre-wrap">{copy.input.notes}</p>
   {result.title&&<p>商品名称 · {evidence(result.title)}</p>}
   {result.description&&<p>商品描述 · {evidence(result.description)}</p>}
   {result.brand&&<p>品牌 · {evidence(result.brand)}</p>}
   {Object.entries(result.attributes??{}).map(([name,value])=><p key={name}>{name} · {evidence(value)}</p>)}
   {result.photos.map(p=><p key={p.id}>图 {1+copy.input.photos.findIndex(x=>x.hash===p.id)} · {p.reason}</p>)}
   {result.variants?.map((v,i)=><p key={i}>{label(i)} · {Array.from(new Set([evidence(v),v.priceSuggestion?.evidence,
    v.stockSuggestion?.evidence].filter(Boolean))).join(" · ")}</p>)}
   {result.questions?.map((q,i)=><p key={i}>待核实 · {q.value}</p>)}
  </details>}
  {error&&<p role="alert">{error}</p>}
  {uncertain?<p role="status">操作结果还没核实，请查看最新进度。不会自动重新提交。</p>:
    working?<p role="status">正在{result?adopted?"准备保存":"采用资料":"整理图片和文字"}…</p>:
    pending?<p role="status">还没有拿到完整结果，请稍后查看进度。</p>:
    !preview?<p role="alert">建议与现有资料有冲突，请展开核对。</p>:
    !result?<p role="status">{draft.outcome?draft.reason||"这次未取得可用建议，请核对原资料。":
      canContinue?"继续整理会将本次图片和文字发送给 OpenAI，费用由企业承担。":"这份资料暂未获准使用智能整理，已保留在本会话。"}</p>:null}
  <div className="flex flex-wrap gap-2">
   {!pending&&!uncertain&&preview&&(result?adopted?
    <Button disabled={locked||!!missing.length||!!unassigned.length} onClick={()=>void run("save")}>保存到我的数据</Button>:
    <Button disabled={locked} onClick={()=>void run("adopt")}>确认采用</Button>:
    canContinue?<Button disabled={locked} onClick={()=>void run("claim")}>继续智能整理</Button>:null)}
   {(uncertain||pending||!result)&&<Button variant="outline" disabled={locked} onClick={async()=>{
    if(await refresh())setUncertain(false);
   }}>查看最新进度</Button>}
   {!uncertain&&!pending&&<Button variant="ghost" disabled={locked} onClick={adjust}>{result?"调整资料":"手动整理"}</Button>}
  </div>
 </section>;
}
