"use client";
import {useEffect,useLayoutEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {CollectionPicker} from "../pod/collection-picker";
import {ContentSelectionFields} from "../agents/content-selection-fields";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import type {AITaskSubject} from "@/lib/contracts/ai-workbench";
import type {CollectionItem} from "@/lib/contracts/product-collection";
import type {ContentSelection} from "@/lib/contracts/content-selection";

function contentSubject(item:CollectionItem){
 if(item.source.kind==="own")return {kind:"own_product" as const,id:item.id};
 if(item.source.kind==="acquisition"&&item.source.operationId)return {kind:"acquisition" as const,id:item.source.operationId};
 return null;
}

export async function resolveTaskSubject(scope:AIScope,{kind,id}:Pick<AITaskSubject,"kind"|"id">,signal:AbortSignal) {
 const result=await requestAIWorkbench({route:"subject-read",method:"GET",path:`chat/subjects/${kind}/${id}`,scope,signal});
 if(result.subject.kind!==kind||result.subject.id!==id)throw new Error("source changed");
 return result.subject;
}

export function SavedProductTasks({scope,beginSelection,itemId,titleAvailable,descriptionAvailable,onChoose,onCheck}:{
 scope:AIScope;beginSelection:()=>()=>boolean;itemId:string;titleAvailable:boolean;descriptionAvailable:boolean;
 onChoose:(subject:AITaskSubject,field:"title"|"description")=>void;onCheck?:()=>void;
}) {
 const request=useRef<AbortController|null>(null);
 const choose=useRef(onChoose);
 const [loading,setLoading]=useState(false);
 const [failed,setFailed]=useState(false);
 useLayoutEffect(()=>{choose.current=onChoose},[onChoose]);
 useLayoutEffect(()=>()=>request.current?.abort(),[]);
 async function select(field:"title"|"description"){
  if(request.current)return;
  const controller=new AbortController();
  const current=beginSelection();
  request.current=controller;
  setLoading(true);
  setFailed(false);
  try {
   const subject=await resolveTaskSubject(scope,{kind:"own_product",id:itemId},controller.signal);
   if(!controller.signal.aborted&&current())choose.current(subject,field);
  } catch {
   if(!controller.signal.aborted&&current())setFailed(true);
  } finally {
   request.current=null;
   if(!controller.signal.aborted)setLoading(false);
  }
 }
 return <>
  {onCheck&&<Button type="button" disabled={loading} variant="outline" onClick={onCheck}>检查并补齐商品资料</Button>}
  {titleAvailable&&<Button type="button" disabled={loading} onClick={()=>void select("title")}>优化英文标题</Button>}
  {descriptionAvailable&&<Button type="button" variant="outline" disabled={loading} onClick={()=>void select("description")}>优化英文描述</Button>}
  {loading&&<p role="status">正在核对商品资料…</p>}
  {failed&&<p role="alert">无法核对这件商品的最新资料。请刷新后重试。</p>}
 </>;
}

export function ChatTaskSelection({onChecking,summaryName,scope,subject,parameters,onSubject,onParameters,disabled,authorizationKey,compactSummary=false,checkOnly=false}:{checkOnly?:boolean;scope:AIScope;subject:AITaskSubject|null;parameters:ContentSelection;onSubject:(subject:AITaskSubject|null,title?:string)=>void;onParameters:(parameters:ContentSelection)=>void;disabled:boolean;authorizationKey:string;compactSummary?:boolean;summaryName?:string;onChecking?:(busy:boolean)=>void}) {
 const abort=useRef<AbortController|null>(null);
 const [loading,setLoading]=useState(false),[error,setError]=useState("");
 const [selectedLabel,setSelectedLabel]=useState({key:"",title:""});
 useEffect(()=>()=>{abort.current?.abort();onChecking?.(false)},[onChecking]);
 async function select(item:CollectionItem) {
  abort.current?.abort();setLoading(false);if(!onChecking)onSubject(null);setError("");
  const selected=contentSubject(item);
  if(!selected){setError("该对象尚未接入内容任务，请选择自有商品或已保存的源商品。");return}
  const {kind,id}=selected;
  const controller=new AbortController();abort.current=controller;setLoading(true);onChecking?.(true);
  try {
   const current=await resolveTaskSubject(scope,selected,controller.signal);
   if(controller.signal.aborted)return;
   onSubject(current,item.title);
   setSelectedLabel({key:`${kind}:${id}`,title:item.title??""});
  } catch {if(!controller.signal.aborted)setError("无法确认当前商品版本，请重新选择。")} finally {if(!controller.signal.aborted){setLoading(false);onChecking?.(false)}}
 }
 return <fieldset disabled={disabled} className="space-y-4"><legend>任务对象</legend>
  <CollectionPicker authorizationKey={authorizationKey} scope={scope} kind="product" isEligible={item=>checkOnly?item.source.kind==="own":contentSubject(item)!==null} emptyMessage="当前页没有可用于内容任务的自有商品或已保存源商品。" disabled={disabled||loading} onSelect={item=>void select(item)}/>
  {loading?<p role="status">正在确认商品当前版本…</p>:null}
  {error?<p role="alert">{error}</p>:null}
  {subject?<p>{summaryName!==undefined?"已选择："+(summaryName||(subject.kind==="own_product"?"自有商品":"采集商品")):compactSummary?(selectedLabel.key===`${subject.kind}:${subject.id}`?`已选择：${selectedLabel.title||`商品标识 ${subject.id}`}`:`已选择：商品标识 ${subject.id}`):<>已选择{subject.kind==="own_product"?"自有商品":"源商品"} · 商品标识 {subject.id} · 版本 {subject.catalogVersion}</>}</p>:<p>从我的数据选择商品，来源信息由原商品记录保留。</p>}
  {!checkOnly&&<ContentSelectionFields value={parameters} onChange={onParameters} disabled={disabled||loading}/>}
 </fieldset>;
}
