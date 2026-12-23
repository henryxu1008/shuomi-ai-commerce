"use client";

import {useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {Select} from "@/components/ui/select";
import {Button} from "@/components/ui/button";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import type {AITaskSubject} from "@/lib/contracts/ai-workbench";

const labels={title:"标题",sellingPoints:"卖点",description:"描述"} as const;
export type GapField=keyof typeof labels;

export async function readProductGaps(scope:AIScope,itemId:string,conversation:string,signal:AbortSignal){
  const result=await requestAIWorkbench({route:"subject-read",method:"GET",path:"chat/subjects/own_product/"+itemId+"?"+new URLSearchParams({conversationId:conversation}),scope,signal});
  if(result.subject.kind!=="own_product"||result.subject.id!==itemId||!result.contentFacts)throw new Error("unverified product");
  const {titlePresent,descriptionPresent,sellingPointCount}=result.contentFacts;
  return {subject:result.subject,productKey:result.productKey,workState:result.gapWorkState??"unverified",sellingPointCount,present:{title:titlePresent,description:descriptionPresent,sellingPoints:sellingPointCount>0}};
}

export function ProductGapCheck({scope,access,itemId,conversation,refresh,available,locked,listing,onChoose,onClose}:{
  scope:AIScope;access:string;itemId:string;conversation:string;refresh:number;available:Record<GapField,boolean>;locked:boolean;
  listing?:{messages:{id:string;label:string}[];onOpen:(id:string)=>void;onManual?:()=>void};
  onChoose:(subject:AITaskSubject,field:GapField)=>void;onClose:()=>void;
}){
  const [version,setVersion]=useState(0);
  const [listingOpen,setListingOpen]=useState(false),[message,setMessage]=useState("");
  const check=useQuery({queryKey:["chat-product-gaps",scope.userId,scope.organizationId,access,itemId,conversation,refresh,version],
    queryFn:({signal})=>readProductGaps(scope,itemId,conversation,signal),staleTime:0,retry:false,gcTime:0});
  // A failed refresh never turns an unknown value into a missing field.
  const current=check.isSuccess&&!check.isFetching?check.data:undefined;
  const held=current?.workState!=="clear";
  return <section id="chat-product-gap-check" tabIndex={-1} className="min-w-0 space-y-2 rounded-md border p-3 text-sm" aria-label="商品资料缺项">
    <h3 className="font-medium">商品资料检查</h3>
    {current?<><p>当前版本 {current.subject.catalogVersion} · 生成语言：英文（en-US）</p>
      <ul className="space-y-1">{(Object.keys(labels) as GapField[]).map(field=><li key={field} className="flex flex-wrap items-center gap-2">
        <span>{labels[field]}：{current.present[field]?field==="sellingPoints"?`保留已有 ${current.sellingPointCount} 条`:"保留已有内容":"未填写"}</span>
        {!current.present[field]&&available[field]&&<Button type="button" size="sm" variant="outline" disabled={locked||held}
          onClick={()=>onChoose(current.subject,field)}>补英文{labels[field]}</Button>}
        {!current.present[field]&&!available[field]&&<span className="text-muted-foreground">当前未开通此项生成</span>}
      </li>)}</ul>
      {current.workState==="outstanding"&&<p role="status">这版商品资料已有待处理的方案，请先从原消息完成审核，再检查缺项。</p>}
      {current.workState==="unverified"&&<p role="status">暂时无法核实原方案或审核状态。请先查看原消息，再重新检查。</p>}
      {Object.values(current.present).every(Boolean)&&<p>资料已齐，无需生成。</p>}
      <p>卖点只保存在商品资料，不会写入 Shopify 描述，也不影响核对草稿。</p>
      {listing&&!listingOpen&&<Button type="button" disabled={locked||held} onClick={()=>setListingOpen(true)}>核对 Shopify 草稿</Button>}
      {listing&&listingOpen&&<div className="grid gap-2"><p>选择要保留刊登记录的普通消息，将带入这件商品，接下来选择店铺并确认。已采用的描述请从原审核结果继续。</p>
        {listing.messages.length>0?<><label>记录所属消息<Select value={message} onChange={e=>setMessage(e.target.value)}>
          <option value="">请选择原消息</option>{listing.messages.map(m=><option value={m.id} key={m.id}>{m.label}</option>)}</Select></label>
          <Button type="button" variant="outline" disabled={locked||held||!listing.messages.some(m=>m.id===message)} onClick={()=>listing.onOpen(message)}>从所选消息进入核对</Button></>:
          <p>当前没有可选的普通消息；已有的审核或刊登记录，请从原结果打开。</p>}
        {listing.onManual&&<Button type="button" disabled={locked||held} variant="outline" onClick={listing.onManual}>带入此商品，选择店铺</Button>}
      </div>}
    </>:check.isError?<p role="alert">无法读取最新资料或原审核状态，不能继续。</p>:<p role="status">正在检查最新商品资料…</p>}
    <div className="flex flex-wrap gap-2"><Button type="button" size="sm" variant="outline" disabled={check.isFetching||locked} onClick={()=>setVersion(n=>n+1)}>重新检查</Button>
      <Button type="button" size="sm" variant="ghost" disabled={locked} onClick={onClose}>退出补齐</Button></div>
  </section>;
}
