"use client";
import {useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {listCollectionBatches,listCollectionItems} from "@/lib/api/product-collection";
import type {MarketScope} from "@/lib/api/supply-market";
import type {CollectionItem} from "@/lib/contracts/product-collection";
import {Button} from "@/components/ui/button";
import {ConsoleState} from "@/components/workbench/console/console-page";
import {CollectionProductImage} from "../collections/collection-product-image";
import productGrid from "../collections/product-grid.module.css";
export function CollectionPicker({scope,kind,onSelect,onBatchChange,disabled=false,authorizationKey,isEligible,emptyMessage,productLayout}:{scope:MarketScope;kind:"template"|"artwork"|"product";onSelect:(item:CollectionItem)=>void;onBatchChange?:(batchId:string)=>void;disabled?:boolean;authorizationKey?:string;isEligible?:(item:CollectionItem)=>boolean;emptyMessage?:string;productLayout?:"grid"}){
 const [batch,setBatch]=useState(""),[batchesAfter,setBatchesAfter]=useState<string>(),[itemsAfter,setItemsAfter]=useState<string>();
 function selectBatch(next:string){setBatch(next);setItemsAfter(undefined);onBatchChange?.(next)}
 const key=["pod",scope.userId,scope.organizationId,"collections",...(authorizationKey?[authorizationKey]:[])];
 const batches=useQuery({queryKey:[...key,"batches",batchesAfter],queryFn:({signal})=>listCollectionBatches(scope,{after:batchesAfter,limit:50},signal),...(authorizationKey?{staleTime:0,refetchOnMount:"always" as const}:{})});
 const items=useQuery({queryKey:[...key,"items",batch,itemsAfter],queryFn:({signal})=>listCollectionItems(scope,batch,{after:itemsAfter,limit:50},signal),enabled:!!batch,...(authorizationKey?{staleTime:0,refetchOnMount:"always" as const}:{})});
 const visibleBatches=authorizationKey?(batches.isSuccess&&!batches.isFetching?batches.data:undefined):batches.data;
 const visibleItems=authorizationKey?(visibleBatches&&items.isSuccess&&!items.isFetching?items.data:undefined):items.data;
 const available=visibleItems?.items.filter(i=>!i.archivedAt&&(kind==="product"|| (kind==="template"?i.source.kind==="sds_template":i.source.kind!=="sds_template"))&&(!isEligible||isEligible(i)));
 return <div className="space-y-3"><label className="block">从我的数据选择批次<select className="mt-1 block w-full rounded-md border bg-background p-2" aria-label="我的数据批次" disabled={disabled||batches.isPending} value={batch} onChange={e=>selectBatch(e.target.value)}><option value="">请选择批次</option>{visibleBatches?.items.map(b=><option key={b.id} value={b.id}>{b.name}（{b.count} 项）</option>)}</select></label>
 {batches.error?<ConsoleState kind="error" title="无法读取我的数据"><Button variant="outline" onClick={()=>void batches.refetch()}>重新读取</Button></ConsoleState>:null}
 <div className="flex gap-2">{batchesAfter?<Button variant="outline" disabled={disabled} onClick={()=>{setBatchesAfter(undefined);selectBatch("")}}>批次首页</Button>:null}{visibleBatches?.nextCursor?<Button variant="outline" disabled={disabled} onClick={()=>{setBatchesAfter(batches.data!.nextCursor);selectBatch("")}}>下一页批次</Button>:null}</div>
 {batch&&items.isPending?<p role="status">正在读取商品…</p>:null}{items.error?<ConsoleState kind="error" title="无法读取批次商品"><Button variant="outline" onClick={()=>void items.refetch()}>重新读取</Button></ConsoleState>:null}
 {available?.length===0?<p>{emptyMessage??`当前页没有${kind==="product"?"可比较商品":kind==="template"?"已保存的 SDS 模板":"可用图案商品"}。`}</p>:null}
 <div className={productLayout==="grid"?productGrid.grid:"grid gap-2 sm:grid-cols-2"}>
 {available?.map(item=>{
  const title=item.title||`未命名商品 · ${item.source.productKey || item.id}`;
  return <Button variant="outline"
    className={productLayout==="grid"?`${productGrid.card} ${productGrid.choice}`:"h-auto justify-start whitespace-normal p-3 text-left"}
    key={item.id} aria-label={title} disabled={disabled} onClick={()=>onSelect(item)}>
    {productLayout==="grid"?<CollectionProductImage url={item.thumbnailUrl} alt=""/>:null}
    <span>{title}</span>
  </Button>;
 })}
 </div>
 <div className="flex gap-2">{itemsAfter?<Button variant="outline" disabled={disabled} onClick={()=>setItemsAfter(undefined)}>商品首页</Button>:null}{visibleItems?.nextCursor?<Button variant="outline" disabled={disabled} onClick={()=>setItemsAfter(items.data!.nextCursor)}>下一页商品</Button>:null}</div>
 </div>;
}
