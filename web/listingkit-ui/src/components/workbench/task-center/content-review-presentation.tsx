"use client";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { editedContentValuesSchema, type ContentValue, type ProductTitleProposal, type ProductContentProposal } from "@/lib/api/product-title-review";
import { descriptionPlainText } from "@/lib/contracts/product-description";
import { contentSelectionLabel,type CopyTargets } from "@/lib/contracts/content-selection";
import styles from "./title-review.module.css";

export const contentValueLabels = { title: "标题", description: "描述", selling_points: "卖点", seo_keywords: "SEO关键词" } as const;
function listField(field: ContentValue["field"]) { return field === "selling_points" || field === "seo_keywords"; }
export function ValueDisplay({ field, value }: ContentValue) {
  let list: string[] | undefined;
  if (listField(field)) {
    try {
      const values: unknown = JSON.parse(value);
      if (Array.isArray(values) && values.every(v => typeof v === "string")) list = values;
    } catch {}
  }
  if (list) return list.length ? <ul>{list.map((v, i) => <li key={i}>{v}</li>)}</ul> : <p>暂无内容</p>;
  return <p className="whitespace-pre-wrap break-words">{value || "暂无内容"}</p>;
}
export function listItems(v:ContentValue):string[]|undefined {
  if(!listField(v.field))return;
  try{
    const list:unknown=JSON.parse(v.value);
    if(list===null)return [];
    if(Array.isArray(list)&&list.every(item=>typeof item==="string"))return list;
  }catch{}
}

// A stored JSON list and a freshly edited list can escape the same text differently.
export function sameContentValue(a:ContentValue,b:ContentValue){
  if(a.field!==b.field)return false;
  if(a.value===b.value)return true;
  const left=listItems(a),right=listItems(b);
  return !!left&&!!right&&left.length===right.length&&left.every((text,i)=>text===right[i]);
}

function status(before?:string,after?:string){
  return before===after?"未变":!before?"新增":!after?"已移除":"已修改";
}

export function Difference({before,after,preview=false,position,left=preview?"上版建议":"修改前",right=preview?"本次修改":"当前建议"}:{
  before:ContentValue;after:ContentValue;preview?:boolean;left?:string;right?:string;position?:number;
}){
  const old=listItems(before),next=listItems(after);
  if(old&&next)return Array.from({length:Math.max(old.length,next.length)},(_,i)=>
    <div className={styles.pointRow} key={i}>
      <h4>第 {position??i+1} 条{position?"卖点":""} · {status(old[i],next[i])}</h4>
      {old[i]===next[i]?<p>{old[i]}</p>:<>
        <div className={styles.before}><h5>{left}</h5><p>{old[i]??"原来没有此条"}</p></div>
        <div className={styles.after}><h5>{right}</h5><p>{next[i]??"已移除"}</p></div>
      </>}
    </div>);
  if(before.value===after.value)return <div className={styles.common}><ValueDisplay {...after}/></div>;
  return <>
    <div className={styles.before}><h4>{left}</h4><ValueDisplay {...before}/></div>
    <div className={styles.after}><h4>{right}</h4><ValueDisplay {...after}/></div>
  </>;
}

export function ContentChanges({before,after}:{before:ContentValue[];after:ContentValue[]}){
  return <div className={styles.changePreview} aria-label="本次编辑差异">
    {after.map((v,i)=>v.value!==before[i].value&&<div key={v.field} className={`${styles.comparison} ${styles.comparisonGrid}`}>
      <h3>{contentValueLabels[v.field]}</h3>
      <Difference before={before[i]} after={v} preview/>
    </div>)}
  </div>;
}

export function canRepeatReviewAction(proposal: ProductTitleProposal, action: "edit"|"accept"|"reject"|"apply", permissions: readonly string[], userId: string) {
  if (proposal.state==="applied" || proposal.state==="rejected" ||
      (action==="apply" && proposal.state!=="accepted") || (action==="accept" && proposal.state!=="pending")) return false;
  const content = proposal.policy === "product-content-review-v1";
  if (proposal.execution_mode?.mode === "read_only" ||
      (!proposal.execution_mode && (content ? !proposal.restored_from : proposal.execution))) return false;
  const admin = permissions.includes("listingkit.admin.write");
  if (action === "edit") return admin || (permissions.includes("local_agent.write") && proposal.owner === userId);
  return admin && (action === "reject" || !content || !needsDescriptionRewrite(proposal));
}

export function needsDescriptionRewrite(p: ProductContentProposal) {
  const {selection, before, after} = p.content;
  if (p.execution?.binding.ContextKind !== "own_product" || selection.targetLanguage !== "en-US" ||
    !selection.description || !selection.sellingPoints || selection.title || selection.seoKeywords) return false;
  // The Review contract keeps both rows in field order, starting with description.
  const words = (text: string) => text.split(/\p{White_Space}+/u).filter(Boolean).join(" ");
  const source = words(before[0].value), suggestion = after[0].value;
  return source === words(suggestion) || /[<&]/u.test(suggestion) && source === words(descriptionPlainText(suggestion, "html-v1"));
}

export function ContentComparison({ proposal: p }: { proposal: ProductContentProposal }) {
  const descriptionUnchanged = needsDescriptionRewrite(p);
  const original = p.content.decisions?.[0]?.before ?? p.content.after;
  return <section aria-label="内容修改前后对比"><p>{contentSelectionLabel(p.content.selection)}</p>
    {p.selling_point_position && <p>只改第 {p.selling_point_position} 条卖点，其他条目保持原样。</p>}
    {p.content.after.map((after, i) => <section key={after.field} className={`${styles.comparison} ${styles.comparisonGrid}`} aria-label={`${contentValueLabels[after.field]}修改`}>
      <h3>{contentValueLabels[after.field]}{!listField(after.field)&&` · ${after.field === "description" && descriptionUnchanged ? "未改写" : status(p.content.before[i].value,after.value)}`}</h3>
      <Difference before={p.content.before[i]} after={after}/>
      {original[i]?.value !== after.value && <details><summary>查看原始内容建议</summary><ValueDisplay {...original[i]} /></details>}
    </section>)}
  </section>;
}

export type CopyDraft = {
  recovery?: string;
  values?: Record<string,string>;
  scope?: string;
  update: (values?: Record<string,string>, scope?: string) => void;
};

// Recovery uses the same field projection and list positions as an interactive edit.
export function contentEdit(values:ContentValue[], scope:string, edits:Record<string,string>, targets?:CopyTargets) {
  const item=values.find(v=>v.field==="selling_points");
  const points=item&&listItems(item);
  const options=points?.map((_,i)=>`point-${i+1}`)??[];
  const index=options.indexOf(scope);
  const inputs=values.flatMap(v=>{
    if(targets&&v===item&&points){
      return (targets.positions??[]).map(pos=>({id:"point-"+pos,label:"第 "+pos+" 条卖点",text:points[pos-1],list:false}));
    }
    if(index>=0)return v===item&&points?[{id:scope,label:`第 ${index+1} 条卖点`,text:points[index],list:false}]:[];
    if(scope!=="all"&&v.field!==scope)return [];
    return [{id:v.field,label:contentValueLabels[v.field],text:listItems(v)?.join("\n")??v.value,list:listField(v.field)}];
  });
  const candidate=values.map(v=>{
    if(targets&&v===item&&points){
      return {...v,value:JSON.stringify(points.map((text,i)=>edits["point-"+(i+1)]??text))};
    }
    if(index>=0){
      if(v!==item||!points||edits[scope]===undefined)return v;
      return {...v,value:JSON.stringify(points.map((text,i)=>i===index?edits[scope]:text))};
    }
    const text=edits[v.field];
    if(text===undefined||scope!=="all"&&scope!==v.field)return v;
    return {...v,value:listField(v.field)?JSON.stringify(text.split("\n")):text};
  });
  return {item,points,options,index,inputs,candidate};
}

export function ContentEditor({ values, position, targets, copyDraft, pending, onSave, onCancel, history }: {
  history?:ProductContentProposal["content"];
  copyDraft?:CopyDraft;
  values:ContentValue[]; position?:number; targets?:CopyTargets; pending:boolean; onSave:(values:ContentValue[])=>void; onCancel:()=>void;
}) {
  const [scope,setScope]=useState(copyDraft?.scope ?? (position?`point-${position}`:"all"));
  const [localEdits,setLocalEdits]=useState<Record<string,string>>({});
  const edits=copyDraft?.values??localEdits;
  function setEdits(values: Record<string,string>, nextScope = scope) {
    if (copyDraft) copyDraft.update(values, nextScope);
    else setLocalEdits(values);
  }
  const [failure,setFailure]=useState("");
  const {item,points,options,index,inputs,candidate}=contentEdit(values,scope,edits,targets);
  function priorDraft(prior?:ContentValue[]){
    if(!prior||!history)return;
    const draft:Record<string,string>={};
    const next=values.map((v,i)=>{
      const old=prior[i];
      if(!old||old.field!==v.field||!inputs.some(input=>input.id===v.field||index>=0&&v===item))return v;
      if(index>=0&&points){
        const text=listItems(old)?.[index];
        if(!text)return v;
        draft[scope]=text;
        return {...v,value:JSON.stringify(points.map((p,j)=>j===index?text:p))};
      }
      const list=listItems(old);
      draft[v.field]=list?list.join("\n"):old.value;
      return old;
    });
    if(!editedContentValuesSchema.safeParse(next).success ||
      next.every((v,i)=>sameContentValue(v,values[i])) ||
      next.every((v,i)=>sameContentValue(v,history.before[i])))return;
    for(const v of next){
      const list=listItems(v);
      if(list&&(new Set(list).size!==list.length||list.some(text=>text.includes("\n")||text.includes("\r"))))return;
    }
    return draft;
  }
  const productDraft=priorDraft(history?.before);
  const lastEdit=history?.decisions?.findLast(d=>d.action==="edit");
  const previousEdit=priorDraft(lastEdit?.before);
  const changed=candidate.some((v,i)=>v.value!==values[i].value);
  return <form className={styles.comparison} onSubmit={e=>{
    e.preventDefault(); if(pending||!changed)return;
    const parsed=editedContentValuesSchema.safeParse(candidate);
    if(!parsed.success){setFailure("请检查各项内容。文本不能为空或含首尾空白，标题与列表每条最多 4096 字节。");return;}
    onSave(parsed.data);
  }}>
    {!targets&&!position&&(values.length>1||options.length>0)&&<label>修改范围
      <select className={styles.scopeSelect} value={scope} disabled={pending||changed} onChange={event=>{setScope(event.target.value);setEdits({},event.target.value);setFailure("")}}>
        <option value="all">全部内容</option>
        {values.length>1&&values.map(v=><option key={v.field} value={v.field}>只改{contentValueLabels[v.field]}</option>)}
        {options.map((id,i)=><option key={id} value={id}>只改第 {i+1} 条卖点</option>)}
      </select>
    </label>}
    {(productDraft||previousEdit)&&<div className={styles.actions}>
      {productDraft&&<Button type="button" variant="outline" disabled={pending||changed}
        onClick={()=>{setEdits(productDraft);setFailure("")}}>填入修改前的商品文字</Button>}
      {previousEdit&&<Button type="button" variant="outline" disabled={pending||changed}
        onClick={()=>{setEdits(previousEdit);setFailure("")}}>填入上次编辑前的建议</Button>}
    </div>}
    {inputs.map(({id,label,text,list},i)=><label key={id} className="block">编辑{label}
      <Textarea value={edits[id]??text} disabled={pending} onChange={event=>{setEdits({...edits,[id]:event.target.value});setFailure("")}} autoFocus={i===0}/>
      {list&&<span className="text-sm">每行一条，保存完整列表。</span>}
    </label>)}
    {changed&&<ContentChanges before={values} after={candidate}/>}
    <p>{scope!=="all"&&"其他内容保持原样。"}保存后需重新接受整份建议，再单独应用。</p>
    {failure&&<p role="alert">{failure}</p>}
    <div className={styles.actions}><Button type="submit" disabled={pending||!changed}>保存为待审核提案</Button><Button type="button" variant="outline" disabled={pending} onClick={onCancel}>取消编辑</Button></div>
  </form>;
}
