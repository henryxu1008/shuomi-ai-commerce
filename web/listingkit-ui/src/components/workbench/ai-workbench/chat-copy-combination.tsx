"use client";

import {useState} from "react";
import {useQueries,useQuery} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import type {ProductContentProposal} from "@/lib/api/product-title-review";
import type {ChatRevisionHint} from "@/lib/contracts/ai-workbench";
import {allowsCopyTargets,copyTargets,copyTargetsLabel,type CopyReference,type CopySources,type CopyTargets} from "@/lib/contracts/content-selection";
import {Difference,listItems} from "../task-center/content-review-presentation";
import styles from "../task-center/title-review.module.css";
import {predecessors,verifiedCopyOptions,VersionComparison,type ReadContext,type RevisionSource} from "./chat-copy-versions";

type Field="title"|"description"|number;
type Send=(targets:CopyTargets,sources?:CopySources)=>void;
type Origin={source:RevisionSource;proposal:ProductContentProposal};
type Option={origin:Origin;value:string;label:string;text:string};
type Row={field:Field;current:string;options:Option[]};

function reference({source,proposal}:Origin,fields:Field[]):CopyReference {
  return {assistantMessageId:source.anchor.messageId,taskId:source.anchor.taskId,reviewId:proposal.proposal_id,
    revision:proposal.revision,baseVersion:proposal.input.base_version,basePublicationId:proposal.execution!.binding.PublicationID,
    ...(fields.length?{targets:copyTargets(fields)}:{})};
}

function rowsFor(history:Origin[],pending:Origin|undefined,hint:ChatRevisionHint) {
  const rows=new Map<Field,Row>();
  // The nearest applied change for a field proves its current value. A point
  // revision carries the whole list but may only supply its own position.
  let currentPoints:string[]|undefined;
  for(const origin of pending?[...history,pending]:history){
    const {proposal:p}=origin;
    const generated=origin===pending;
    const value=generated?"generated":p.input.base_version;
    const label=generated?"待审建议 · 第 "+origin.source.sequence+" 条消息":"版本 "+value;
    const add=(field:Field,before:string,after:string)=>{
      if(!allowsCopyTargets(hint,copyTargets([field])))return;
      const current=generated?before:after;
      const text=generated?after:before;
      const row=rows.get(field)??{field,current,options:[]};
      rows.set(field,row);
      if(!text?.trim()||text===row.current||generated&&row.current!==before||
        p.selling_point_position&&field!==p.selling_point_position)return;
      row.options.push({origin,value,label,text});
    };
    p.content.after.forEach((after,i)=>{
      const before=p.content.before[i];
      if(after.field==="title"||after.field==="description")add(after.field,before.value,after.value);
      if(after.field==="selling_points"){
        const prior=listItems(before)??[],next=listItems(after)??[];
        currentPoints??=generated?prior:next;
        for(let j=0;j<Math.min(10,currentPoints.length,prior.length);j++){
          add(j+1,prior[j],generated?next[j]:currentPoints[j]);
        }
      }
    });
  }
  return [...rows.values()].filter(row=>row.options.length);
}

function Selection({history,generated,hint,send}:{history:Origin[];generated?:Origin;hint:ChatRevisionHint;send:Send}){
  const [values,setValues]=useState<Record<string,string>>({});
  const rows=rowsFor(history,generated,hint);
  const selected=rows.flatMap(row=>{
    const option=row.options.find(o=>o.value===values[row.field]);
    return option?[{field:row.field,origin:option.origin}]:[];
  });
  const fieldsFor=(item:Origin)=>selected.filter(s=>s.origin===item).map(s=>s.field);
  const targets=copyTargets(selected.map(s=>s.field));
  const canSend=selected.some(s=>s.origin!==generated)&&allowsCopyTargets(hint,targets);
  function submit(){
    if(!canSend)return;
    const refs:CopySources={};
    const oldest=history.findLastIndex(item=>fieldsFor(item).length>0);
    if(oldest>0)refs.history=history.slice(1,oldest+1).map(item=>reference(item,fieldsFor(item)));
    if(generated&&fieldsFor(generated).length)refs.generated=reference(generated,fieldsFor(generated));
    send(targets,refs);
  }
  if(!rows.length)return <p>没有可替换的内容，请核对版本或修改范围。</p>;
  return <fieldset className="grid min-w-0 gap-3">
    <legend className="mb-1 font-semibold">逐项选择来源</legend>
    <p className="text-xs text-muted-foreground">至少选一项历史文案。未选内容保留当前值，送审不会重新生成或修改商品。</p>
    {rows.map(({field,current,options})=>{
      const label=copyTargetsLabel(copyTargets([field]));
      const selected=options.find(o=>o.value===values[field]);
      const asValue=(value:string)=>typeof field==="number"?{field:"selling_points" as const,value:JSON.stringify([value])}:{field,value};
      return <div key={field} className="grid min-w-0 gap-1">
        <label>{label}取自
          <select className="mt-1 block w-full min-w-0 max-w-full rounded-md border bg-background px-2 py-2 text-foreground"
            aria-label={label+"取自"} value={selected?.value??""}
            onChange={e=>setValues({...values,[field]:e.target.value})}>
            <option value="">保留当前</option>
            {options.map(o=><option key={o.value} value={o.value}>{o.label}</option>)}
          </select>
        </label>
        {selected&&<div className={styles.changePreview}>
          <Difference before={asValue(current)} after={asValue(selected.text)} left="当前内容" right={selected.label}
            position={typeof field==="number"?field:undefined}/>
        </div>}
      </div>;
    })}
    {canSend&&<p>本次修改{copyTargetsLabel(targets)}。{targets.description&&"描述仅恢复纯文本。"}</p>}
    <Button type="button" disabled={!canSend} onClick={submit}>组合送审</Button>
  </fieldset>;
}

function Combination({context,head,older,pending,hint,send}:{
  context:ReadContext;head:Origin;older:RevisionSource[];pending:RevisionSource[];hint:ChatRevisionHint;send:Send;
}){
  const [chosen,setChosen]=useState("");
  const active=pending.length===1?pending[0]:pending.find(s=>s.anchor.taskId===chosen);
  const reads=useQueries({queries:older.map(s=>verifiedCopyOptions(context,s,false))});
  const point=useQuery(verifiedCopyOptions(context,active,false,head.source.change!.after));
  const eligible=(p:ProductContentProposal)=>p.execution_mode&&p.execution_mode.mode!=="read_only"&&
    p.content.selection.targetLanguage===head.proposal.content.selection.targetLanguage&&
    p.input.product_key===head.proposal.input.product_key;
  const history=[head];
  for(const [index,read] of reads.entries()){
    if(!read.isSuccess||read.fetchStatus!=="idle"||!read.data||!eligible(read.data.proposal))break;
    history.push({source:older[index],proposal:read.data.proposal});
  }
  const generated=active&&point.isSuccess&&point.fetchStatus==="idle"&&point.data&&eligible(point.data.proposal)?{source:active,proposal:point.data.proposal}:undefined;
  return <div className="grid min-w-0 gap-2">
    {pending.length>1&&<label>待审卖点来源
      <select className="block w-full rounded-md border bg-background p-2" value={chosen} onChange={e=>setChosen(e.target.value)}>
        <option value="">仅使用历史版本</option>
        {pending.map(s=><option key={s.anchor.taskId} value={s.anchor.taskId}>{s.label}</option>)}
      </select>
    </label>}
    {reads.some(r=>r.isFetching)||active&&point.isFetching?
      <p role="status">正在核对历史版本和待审建议…</p>:<>
        {history.length<=older.length&&<p role="status">部分历史版本无法核对，已停止向前查找。</p>}
        {active&&!generated&&<p role="status">这条待审建议不适用于当前版本或已变更。</p>}
        <Selection key={JSON.stringify([history.map(o=>o.proposal.proposal_id),generated?.proposal.proposal_id])}
          history={history} generated={generated} hint={hint} send={send}/>
      </>}
  </div>;
}

export function CopyComparison({context,source,proposal,hint,sources,pending,send}:Origin & {
  context:ReadContext;hint:ChatRevisionHint;sources:RevisionSource[];pending:RevisionSource[];send?:Send;
}){
  const [open,setOpen]=useState(false);
  const older=predecessors(sources,source).slice(1,4);
  const points=hint.startsWith("previous-point-")?[]:pending.filter(s=>s.anchor.summary?.parameters.targetLanguage===proposal.content.selection.targetLanguage&&
    allowsCopyTargets(hint,{positions:[s.anchor.summary.sellingPointPosition!]}));
  const available=send&&proposal.execution_mode&&proposal.execution_mode.mode!=="read_only"&&
    !proposal.content.selection.seoKeywords&&(older.length||points.length);
  return <div className="grid min-w-0 gap-2 [overflow-wrap:anywhere]">
    {!!available&&<Button type="button" variant="outline" aria-expanded={open} onClick={()=>setOpen(!open)}>
      {open?"返回上版对比":"跨版本选择"}
    </Button>}
    {open&&available&&send?<Combination context={context} head={{source,proposal}} older={older} pending={points} hint={hint} send={send}/>:
      <VersionComparison proposal={proposal} change={source.change!} hint={hint} onRestore={send}/>}
  </div>;
}
