"use client";

import Link from "next/link";
import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Textarea} from "@/components/ui/textarea";
import {AIWorkbenchError,requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {nativeOwnIntakeBody,type OwnPreparationView} from "@/lib/contracts/ai-workbench";
import type {IntakeCandidate} from "@/lib/contracts/own-product-intake";
import {OwnProductIdentityFields} from "../collections/own-product-identity-fields";
import {newVariantRow,prepareOwnProduct,type ProductAttributeRow,type VariantRow} from "../collections/own-product-model";

type Props={scope:AIScope;member:string;conversation:string;message:string;canSave:boolean;initial:OwnPreparationView};

function variantDraft(candidate:IntakeCandidate):VariantRow|undefined{
 const row=candidate.rows?.[0];
 if(!row)return undefined;
 return {...newVariantRow(row.attributes??{}),sku:row.sku??"",currency:row.priceSuggestion?.currency??"",price:row.priceSuggestion?String(row.priceSuggestion.amount):"",stock:row.stockSuggestion?String(row.stockSuggestion.quantity):""};
}

// Same Collection identity fields and prepareOwnProduct validation as the
// existing form. The smaller Chat card deliberately offers no media,
// multi-variant, listing or independent create command.
function NativeOwnFields({candidate,disabled,save}:{candidate:IntakeCandidate;disabled:boolean;save:(body:object)=>void}){
 const [title,setTitle]=useState(candidate.title??""),[brand,setBrand]=useState(candidate.brand?.value??""),[description,setDescription]=useState(candidate.description??"");
 const [row,setRow]=useState(()=>variantDraft(candidate)),[attrs,setAttrs]=useState<ProductAttributeRow[]>(()=>Object.entries(candidate.attributes??{}).map(([name,f],i)=>({id:String(i),name,value:f.value})));
 const [error,setError]=useState("");
 const source=candidate.rows?.[0];
 function submit(e:React.FormEvent){
  e.preventDefault();
  if(disabled)return;
  try{
   // Removing a suggested SKU is an explicit user choice, not a missing-field fallback.
   // Keeping a row requires the SKU, currency and price.
   const product=prepareOwnProduct({title,brand,description,images:[],mode:row?"multiple":"single",rows:row?[row]:[],attributes:attrs});
   if(row&&!product.variants?.length)throw new Error("请补齐 SKU、币种和价格");
   if(row&&(!row.sku.trim()||!row.currency.trim()||!row.price.trim()))throw new Error("请补齐 SKU、币种和价格");
   save(nativeOwnIntakeBody.parse({command:{action:"create_product",product},images:[],...(source&&!row?{omitSuggestedVariant:true}:{})}));
   setError("");
  }catch(e){setError(e instanceof Error?e.message:"请检查商品资料")}
 }
 const patch=(field:"sku"|"currency"|"price"|"stock",value:string)=>setRow(old=>old?{...old,[field]:value}:old);
 return <form className="space-y-3" onSubmit={submit} aria-label="自有商品草稿">
  <p className="text-sm text-muted-foreground">根据本轮消息整理的建议，请核对并补齐。确认保存后才会新增自有商品。</p>
  <div className="grid gap-3 sm:grid-cols-2"><OwnProductIdentityFields title={title} brand={brand} onTitle={setTitle} onBrand={setBrand} disabled={disabled}/></div>
  <label className="grid gap-2 text-sm">商品描述<Textarea value={description} maxLength={8192} rows={3} disabled={disabled} onChange={e=>setDescription(e.target.value)}/></label>
  {attrs.length>0&&<div className="space-y-2"><p className="text-sm font-medium">商品属性</p>{attrs.map(a=><div key={a.id} className="grid gap-2 sm:grid-cols-2">
   <label className="grid gap-1 text-xs">属性名<Input disabled={disabled} value={a.name} onChange={e=>setAttrs(old=>old.map(x=>x.id===a.id?{...x,name:e.target.value}:x))}/></label>
   <label className="grid gap-1 text-xs">属性值<Input disabled={disabled} value={a.value} onChange={e=>setAttrs(old=>old.map(x=>x.id===a.id?{...x,value:e.target.value}:x))}/></label>
  </div>)}</div>}
  <Button type="button" variant="outline" size="sm" disabled={disabled||attrs.length>=64} onClick={()=>setAttrs(old=>[...old,{id:crypto.randomUUID(),name:"",value:""}])}>添加商品属性</Button>
  {row?<fieldset className="space-y-2 rounded-md border p-3" disabled={disabled}>
   <legend className="px-1 text-sm font-medium">SKU</legend>
   {Object.entries(row.attributes).map(([name,value])=><label key={name} className="grid gap-1 text-sm break-words">{name}<Input value={value} onChange={e=>setRow(old=>old?{...old,attributes:{...old.attributes,[name]:e.target.value}}:old)}/></label>)}
   <div className="grid gap-2 sm:grid-cols-2">
    <label className="grid gap-1 text-sm">SKU<Input required value={row.sku} onChange={e=>patch("sku",e.target.value)}/></label>
    <label className="grid gap-1 text-sm">币种<Input required maxLength={3} value={row.currency} placeholder="USD / CNY" onChange={e=>patch("currency",e.target.value.toUpperCase())}/></label>
    <label className="grid gap-1 text-sm">价格<Input required type="number" step="any" min="0" value={row.price} onChange={e=>patch("price",e.target.value)}/></label>
    <label className="grid gap-1 text-sm">库存（未知留空）<Input type="number" step="1" min="0" value={row.stock} onChange={e=>patch("stock",e.target.value)}/></label>
   </div>
   {source?.priceSuggestion&&<p className="break-words text-xs text-muted-foreground">待核对的价格建议，来自消息：{source.priceSuggestion.evidence}</p>}
   {source?.stockSuggestion&&<p className="break-words text-xs text-muted-foreground">待核对的库存建议，来自消息：{source.stockSuggestion.evidence}</p>}
   <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={()=>setRow(undefined)}>暂不添加 SKU</Button>
  </fieldset>:<div className="space-y-2">
   {source&&<p className="text-sm text-muted-foreground">仅保存商品资料，不添加 SKU。</p>}
   <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={()=>setRow(variantDraft(candidate)??newVariantRow())}>添加 SKU</Button>
  </div>}
  {!!candidate.questions?.length&&<ul className="list-disc break-words pl-5 text-sm text-muted-foreground">{candidate.questions.map((q,i)=><li key={i}>{q}</li>)}</ul>}
  {error&&<p role="alert" className="text-sm text-destructive">{error}</p>}
  <Button type="submit" disabled={disabled}>确认保存</Button>
 </form>;
}

export function NativeOwnProductPreparation({scope,member,conversation,message,canSave,initial}:Props){
 const path="chat/conversations/"+conversation+"/own-product-intakes/"+message;
 const marker=JSON.stringify(["native-own-save-v1",scope.userId,scope.organizationId,member,conversation,message]);
 const [view,setView]=useState(initial),[busy,setBusy]=useState(false),[uncertain,setUncertain]=useState(true),[error,setError]=useState("");
 const active=useRef<AbortController|null>(null);
 useEffect(()=>{
  const ctl=new AbortController();
  queueMicrotask(()=>{
   if(ctl.signal.aborted)return;
   try{if(initial.state==="saved"||initial.state==="recheck"){localStorage.removeItem(marker);setUncertain(false)}else setUncertain(localStorage.getItem(marker)!==null)}
   catch{setUncertain(true);setError("无法确认上次保存状态")}
  });
  return()=>{ctl.abort();active.current?.abort()};
 },[marker,initial.state]);
 const latest=initial.state==="saved"||initial.state==="recheck"?initial:view;
 async function request(body?:object){
  if(active.current)return;
  if(body&&(!canSave||uncertain||latest.state!=="editing"))return;
  const ctl=new AbortController();active.current=ctl;setBusy(true);setError("");
  try{
   let result:OwnPreparationView;
   if(body){
    // Store only a request marker, not private product fields. Across reload
    // an unknown POST can only be looked up, never silently submitted again.
    const key=crypto.randomUUID();
    if(localStorage.getItem(marker)!==null){setUncertain(true);return;}
    localStorage.setItem(marker,key);setUncertain(true);
    result=await requestAIWorkbench({route:"own-intake-save",method:"POST",scope,expectedMember:member,path,key,body,signal:ctl.signal});
   }else result=await requestAIWorkbench({route:"own-intake-read",method:"GET",scope,expectedMember:member,path,signal:ctl.signal});
   if(ctl.signal.aborted)return;
   if(result.messageId!==message)throw new Error("stale result");
   if(result.state==="saved"||result.state==="recheck"){localStorage.removeItem(marker);setUncertain(false)}
   setView(result);
  }catch(e){
   if(ctl.signal.aborted)return;
   if(body&&e instanceof AIWorkbenchError&&e.commandAccepted===false){
    try{localStorage.removeItem(marker);setUncertain(false);setError("商品未保存，请检查资料后再试。");return}catch{/* unknown marker stays */}
   }
   setError("暂时无法核实保存结果。请查看保存状态，不要重复提交。");
  }finally{if(active.current===ctl)active.current=null;if(!ctl.signal.aborted)setBusy(false)}
 }
 if(latest.messageId!==message)return null;
 if(latest.state==="saved")return <section className="space-y-2"><p role="status">已保存{latest.title?"《"+latest.title+"》":"为自有商品"}</p><Button asChild size="sm" variant="outline"><Link href={"/workbench/data/mine/own/"+latest.itemId}>查看自有商品</Link></Button></section>;
 if(latest.state==="recheck")return <p role="status">原保存记录已存在，资料当前无法核对。</p>;
 if(latest.state==="editing"&&latest.preparation&&!uncertain)return <section>{error&&<p role="alert">{error}</p>}<NativeOwnFields candidate={latest.preparation} disabled={!canSave||busy} save={body=>void request(body)}/></section>;
 return <section className="space-y-2">{error&&<p role="alert">{error}</p>}<p role="status">保存结果待核对，不会重复提交。</p><Button size="sm" variant="outline" disabled={busy} onClick={()=>void request()}>查看保存状态</Button></section>;
}
