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
import {newVariantRow,prepareOwnProduct,variantCombinationKey,type ProductAttributeRow,type VariantRow} from "../collections/own-product-model";

type Props={scope:AIScope;member:string;conversation:string;message:string;canSave:boolean;initial:OwnPreparationView;onSaved?:()=>void};

type Axis={id:string;name:string};
type DraftVariant={row:VariantRow;original?:number};

function variantDrafts(candidate:IntakeCandidate){
 const sources=candidate.rows??[],names=new Map<string,string>();
 for(const source of sources)for(const name of Object.keys(source.attributes??{}))if(!names.has(name))names.set(name,crypto.randomUUID());
 const axes=[...names].map(([name,id])=>({id,name}));
 const rows:DraftVariant[]=sources.map((source,original)=>({original,row:{
  ...newVariantRow(Object.fromEntries(axes.map(axis=>[axis.id,source.attributes?.[axis.name]??""]))),
  sku:source.sku??"",currency:source.priceSuggestion?.currency??"",price:source.priceSuggestion?String(source.priceSuggestion.amount):"",stock:source.stockSuggestion?String(source.stockSuggestion.quantity):"",
 }}));
 return {axes,rows};
}

function explicitVariantRows(axes:Axis[],rows:DraftVariant[]){
 const names=axes.map(a=>a.name.trim());
 if(names.some(n=>!n)||new Set(names).size!==names.length)throw new Error("请填写不同的规格名称");
 if(rows.length>1&&!axes.length)throw new Error("多 SKU 需要明确各行规格，例如颜色、尺码");
 const combinations=new Set<string>(),skus=new Set<string>();
 return rows.map(({row},index)=>{
  const sku=row.sku.trim();
  if(!sku||!row.currency.trim()||!row.price.trim())throw new Error(`第 ${index+1} 个 SKU：请补齐 SKU、币种和价格`);
  if(skus.has(sku.toLowerCase()))throw new Error("SKU 不能重复");
  skus.add(sku.toLowerCase());
  const attributes=Object.fromEntries(axes.map((a,i)=>[names[i],(row.attributes[a.id]??"").trim()]));
  if(Object.values(attributes).some(v=>!v))throw new Error(`第 ${index+1} 个 SKU：请补齐规格值`);
  const combination=variantCombinationKey(attributes);
  if(combinations.has(combination))throw new Error("规格组合不能重复");
  combinations.add(combination);
  return {...row,attributes};
 });
}

// Use the same Collection row model and prepareOwnProduct validation as the
// existing editor. Each row is an actual explicitly supplied or edited SKU;
// the Chat card never builds a Cartesian table from the specification axes.
function NativeOwnFields({candidate,disabled,save}:{candidate:IntakeCandidate;disabled:boolean;save:(body:object)=>void}){
 const [title,setTitle]=useState(candidate.title??""),[brand,setBrand]=useState(candidate.brand?.value??""),[description,setDescription]=useState(candidate.description??"");
 const [initial]=useState(()=>variantDrafts(candidate));
 const [axes,setAxes]=useState(initial.axes),[rows,setRows]=useState(initial.rows),[attrs,setAttrs]=useState<ProductAttributeRow[]>(()=>Object.entries(candidate.attributes??{}).map(([name,f],i)=>({id:String(i),name,value:f.value})));
 const [error,setError]=useState("");
 const sources=candidate.rows??[];
 function submit(e:React.FormEvent){
  e.preventDefault();
  if(disabled)return;
  try{
   const explicit=rows.length?explicitVariantRows(axes,rows):[];
   const product=prepareOwnProduct({title,brand,description,images:[],mode:explicit.length?"multiple":"single",rows:explicit,attributes:attrs});
   // Every original row has an explicit retained sourceId or null after the
   // user's remove action. New rows are not disguised as a model suggestion.
   const suggestedRows=sources.map((_,index)=>({index,sourceId:rows.find(v=>v.original===index)?.row.id??null}));
   save(nativeOwnIntakeBody.parse({command:{action:"create_product",product},images:[],suggestedRows}));
   setError("");
  }catch(e){setError(e instanceof Error?e.message:"请检查商品资料")}
 }
 const patch=(id:string,field:"sku"|"currency"|"price"|"stock",value:string)=>setRows(old=>old.map(v=>v.row.id===id?{...v,row:{...v.row,[field]:value}}:v));
 const patchAttribute=(id:string,axis:string,value:string)=>setRows(old=>old.map(v=>v.row.id===id?{...v,row:{...v.row,attributes:{...v.row.attributes,[axis]:value}}}:v));
 function addRow(){
  setRows(old=>[...old,{row:newVariantRow(Object.fromEntries(axes.map(axis=>[axis.id,""])))}]);
 }
 function removeAxis(id:string){
  setAxes(prior=>prior.filter(a=>a.id!==id));
  setRows(prior=>prior.map(v=>({...v,row:{...v.row,attributes:Object.fromEntries(Object.entries(v.row.attributes).filter(([key])=>key!==id))}})));
 }
 return <form className="space-y-3" onSubmit={submit} aria-label="自有商品草稿">
  <p className="text-sm text-muted-foreground">根据本轮信息整理的建议，请核对并补齐。确认保存后才会创建自有商品。</p>
  <div className="grid gap-3 sm:grid-cols-2"><OwnProductIdentityFields title={title} brand={brand} onTitle={setTitle} onBrand={setBrand} disabled={disabled}/></div>
  <label className="grid gap-2 text-sm">商品描述<Textarea value={description} maxLength={8192} rows={3} disabled={disabled} onChange={e=>setDescription(e.target.value)}/></label>
  {attrs.length>0&&<div className="space-y-2"><p className="text-sm font-medium">商品属性</p>{attrs.map(a=><div key={a.id} className="grid gap-2 sm:grid-cols-2">
   <label className="grid gap-1 text-xs">属性名<Input disabled={disabled} value={a.name} onChange={e=>setAttrs(old=>old.map(x=>x.id===a.id?{...x,name:e.target.value}:x))}/></label>
   <label className="grid gap-1 text-xs">属性值<Input disabled={disabled} value={a.value} onChange={e=>setAttrs(old=>old.map(x=>x.id===a.id?{...x,value:e.target.value}:x))}/></label>
  </div>)}</div>}
  <Button type="button" variant="outline" size="sm" disabled={disabled||attrs.length>=64} onClick={()=>setAttrs(old=>[...old,{id:crypto.randomUUID(),name:"",value:""}])}>添加商品属性</Button>
  <div className="space-y-3 rounded-md border p-3">
   <div><p className="text-sm font-medium">销售规格 · {rows.length} 个 SKU</p><p className="text-xs text-muted-foreground">只保存下方实际组合，不会自动生成其他规格。</p></div>
   {rows.length>0&&<>
    {axes.map((axis,i)=><div className="flex items-end gap-2" key={axis.id}>
     <label className="grid min-w-0 flex-1 gap-1 text-xs">规格名称 {i+1}<Input required value={axis.name} maxLength={200} disabled={disabled} onChange={e=>setAxes(old=>old.map(a=>a.id===axis.id?{...a,name:e.target.value}:a))}/></label>
     <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={()=>removeAxis(axis.id)}>移除规格 {i+1}</Button>
    </div>)}
    <Button type="button" variant="outline" size="sm" disabled={disabled||axes.length>=256} onClick={()=>setAxes(old=>[...old,{id:crypto.randomUUID(),name:""}])}>添加规格</Button>
   </>}
   {rows.map(({row,original},index)=>{
    const source=original===undefined?undefined:sources[original];
    return <fieldset key={row.id} className="space-y-2 rounded-md border p-3" disabled={disabled} aria-label={`SKU ${index+1}`}>
     <legend className="px-1 text-sm font-medium">{rows.length===1?"SKU":`SKU ${index+1}`}</legend>
     {source&&<p className="break-words text-xs text-muted-foreground">原文：{source.evidence}</p>}
     <div className="grid gap-2 sm:grid-cols-2">
      {axes.map((axis,i)=><label key={axis.id} className="grid min-w-0 gap-1 text-sm break-words">{axis.name||`规格值 ${i+1}`}<Input required value={row.attributes[axis.id]??""} onChange={e=>patchAttribute(row.id,axis.id,e.target.value)}/></label>)}
      <label className="grid gap-1 text-sm">SKU<Input required value={row.sku} maxLength={200} onChange={e=>patch(row.id,"sku",e.target.value)}/></label>
      <label className="grid gap-1 text-sm">币种<Input required maxLength={3} value={row.currency} placeholder="USD / CNY" onChange={e=>patch(row.id,"currency",e.target.value.toUpperCase())}/></label>
      <label className="grid gap-1 text-sm">价格<Input required type="number" step="any" min="0" value={row.price} onChange={e=>patch(row.id,"price",e.target.value)}/></label>
      <label className="grid gap-1 text-sm">库存（未知留空）<Input type="number" step="1" min="0" value={row.stock} onChange={e=>patch(row.id,"stock",e.target.value)}/></label>
     </div>
     {source?.priceSuggestion&&<p className="break-words text-xs text-muted-foreground">待核对的价格建议，原始信息：{source.priceSuggestion.evidence}</p>}
     {source?.stockSuggestion&&<p className="break-words text-xs text-muted-foreground">待核对的库存建议，原始信息：{source.stockSuggestion.evidence}</p>}
     <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={()=>setRows(old=>old.filter(v=>v.row.id!==row.id))}>{rows.length===1?"暂不添加 SKU":`移除 SKU ${index+1}`}</Button>
    </fieldset>
   })}
   {!rows.length&&sources.length>0&&<p className="text-sm text-muted-foreground">仅保存商品资料，不添加 SKU。</p>}
   <Button type="button" variant="outline" size="sm" disabled={disabled||rows.length>=256} onClick={addRow}>添加 SKU</Button>
  </div>
  {!!candidate.questions?.length&&<ul className="list-disc break-words pl-5 text-sm text-muted-foreground">{candidate.questions.map((q,i)=><li key={i}>{q}</li>)}</ul>}
  {error&&<p role="alert" className="text-sm text-destructive">{error}</p>}
  <Button type="submit" disabled={disabled}>确认保存</Button>
 </form>;
}

export function NativeOwnProductPreparation({scope,member,conversation,message,canSave,initial,onSaved}:Props){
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
   if(result.state==="saved")onSaved?.();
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
