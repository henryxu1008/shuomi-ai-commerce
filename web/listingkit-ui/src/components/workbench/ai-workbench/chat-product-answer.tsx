"use client";

import {useState} from "react";
import {ArrowUp, Barcode} from "lucide-react";
import {Button} from "@/components/ui/button";
import {Textarea} from "@/components/ui/textarea";
import type {DraftCopy} from "@/lib/contracts/own-proposal";
import {activeRows,missingFields} from "./chat-product-notes";

type Form=DraftCopy["form"];
const fields={title:"商品名称",brand:"品牌",description:"商品描述",sku:"商品编码",price:"售价",currency:"币种",stock:"库存",attribute:"属性值"};
export type Question={name:keyof typeof fields;row:number};
export const variantName=(row:Form["single"])=>Object.values(row.attributes).join(" / ")||"单规格";

function rowsForEdit(form:Form){
 return form.mode==="multiple"?form.rows:[form.single];
}
function read(form:Form,{name,row}:Question){
 if(name==="title"||name==="brand"||name==="description")return form[name];
 if(name==="attribute")return form.attributes[row].value;
 return rowsForEdit(form)[row][name];
}

export function withProductCodes(form:Form,message:string){
  const next=structuredClone(form);
  const taken=new Set(activeRows(next).map(r=>r.sku.trim()));
  activeRows(next).forEach((r,i)=>{
   if(r.sku.trim())return;
   const prefix="SM-"+message.slice(0,8).toUpperCase()+"-";
   let index=i+1;
   while(taken.has(prefix+index))index++;
   r.sku=prefix+index;
   taken.add(r.sku);
  });
  return next;
 }

export function ProductAnswer({question,form,message,disabled,optional,done,cancel}:{
 question:Question;form:Form;message:string;disabled:boolean;optional:boolean;done:(v:Form)=>void;cancel:()=>void;
}){
 const {name,row}=question;
 const [value,setValue]=useState(()=>read(form,question));
 const [error,setError]=useState("");
 const [custom,setCustom]=useState(false);
 const missing=missingFields(form).filter(f=>f.name===name);
 const many=missing.length>1;
 const rows=rowsForEdit(form);
 const label=name==="attribute"?form.attributes[row].name:(row>=0?variantName(rows[row])+" · ":"")+fields[name];
 function generate(){done(withProductCodes(form,message))}
 function reply(all=false){
  const text=value.trim(),next=structuredClone(form);
  const invalid=(msg:string)=>setError(msg);
  if(!text&&name!=="stock"&&name!=="brand"&&name!=="description")return invalid("请补充"+fields[name]+"。");
  if(name==="currency"&&!/^[A-Za-z]{3}$/.test(text))return invalid("请用三个英文字母表示币种，例如 USD。");
  if(name==="price"&&(!/^\d+(\.\d+)?$/.test(text)||!Number.isFinite(Number(text))))return invalid("请回复有效的非负金额，例如 9.90。");
  if(name==="stock"&&text&&(!/^\d+$/.test(text)||!Number.isSafeInteger(Number(text))))return invalid("请回复非负整数，未知可留空。");
  if(name==="sku"&&rows.some((r,i)=>i!==row&&r.sku.trim()===text))return invalid("这个编码已用于其他规格，请换一个。");
  if(name==="title"||name==="brand"||name==="description")next[name]=text;
  else if(name==="attribute")next.attributes[row].value=text;
  else for(const i of all?missing.map(v=>v.row):[row])rowsForEdit(next)[i][name]=name==="currency"?text.toUpperCase():text;
  done(next);
 }
 return <div role="group" aria-label="补充商品资料" className="grid min-w-0 gap-2 rounded-xl bg-muted/60 p-3">
  {name==="sku"&&!optional&&!custom?<div className="flex flex-wrap items-center gap-2">
   <span className="grow">还缺 {missing.length} 个商品编码。要我生成吗？</span>
   <Button size="sm" variant="outline" disabled={disabled} onClick={generate}><Barcode aria-hidden/>生成新编码</Button>
   <Button size="sm" variant="ghost" disabled={disabled} onClick={()=>setCustom(true)}>我有编码</Button>
  </div>:<>
   <label className="grid min-w-0 gap-2">{optional?"修改"+label:label+"是多少？"}
    <span className="flex min-w-0 items-end gap-2">
     <Textarea aria-label={label} rows={name==="description"?4:1} className="min-h-9 resize-none bg-background"
       disabled={disabled} value={value} onChange={e=>{setError("");setValue(e.target.value)}}
       placeholder={name==="currency"?"例如 USD":name==="price"?"例如 9.90":"在这里回复"}
       inputMode={name==="price"?"decimal":name==="stock"?"numeric":"text"}
       onKeyDown={e=>{if(e.key==="Enter"&&!e.shiftKey&&!e.nativeEvent.isComposing&&e.keyCode!==229){e.preventDefault();reply()}}}/>
     <Button type="button" aria-label="提交回答" size="icon" disabled={disabled} onClick={()=>reply()}><ArrowUp aria-hidden/></Button>
    </span>
   </label>
   {error&&<span role="alert" className="text-destructive">{error}</span>}
   {many&&!optional&&(name==="price"||name==="currency")&&<Button className="w-fit" variant="outline" size="sm" disabled={disabled} onClick={()=>reply(true)}>用于缺少{fields[name]}的 {missing.length} 款</Button>}
   {(optional||custom)&&<Button className="w-fit" size="sm" variant="ghost" disabled={disabled} onClick={()=>custom?setCustom(false):cancel()}>取消</Button>}
  </>}
 </div>;
}
