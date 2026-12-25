"use client";

import {useState} from "react";
import Link from "next/link";
import {useQuery} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Select} from "@/components/ui/select";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {readCollectionItem} from "@/lib/api/product-collection";
import type {MarketScope} from "@/lib/api/supply-market";
import {collectionID,isResearchFixtureProduct,type CollectionItem} from "@/lib/contracts/product-collection";
import type {SupplierDetail} from "@/lib/contracts/pod-supplier";
import {CollectionPicker} from "./collection-picker";

type Capabilities={ownProductsAvailable:boolean;completionAvailable:boolean};
type Props={scope:MarketScope;authorizationKey:string;detail:SupplierDetail;disabled:boolean}&Capabilities;

function ownCandidate(item:CollectionItem):boolean{
 return item.source.kind==="own"&&!item.archivedAt&&!isResearchFixtureProduct(item.source.productKey)&&collectionID.safeParse(item.id).success;
}

function sameOwnVersion(picked:CollectionItem,actual:CollectionItem):boolean{
 return ownCandidate(actual)&&picked.id===actual.id&&picked.batchId===actual.batchId&&picked.revision===actual.revision&&
  picked.source.productKey===actual.source.productKey&&picked.source.publicationId===actual.source.publicationId&&picked.source.version===actual.source.version&&picked.source.operationId===actual.source.operationId;
}

// The catalog is a reference, never an adopted product or an approved artwork.
// A new or existing independently owned product continues in the original flow.
export function PODCatalogHandoff({scope,authorizationKey,detail,disabled,ownProductsAvailable,completionAvailable}:Props){
 const [variantID,setVariantID]=useState("");
 const context=useWorkbenchContext(),permissions=context.permissions;
 const variant=detail.variants.find(v=>v.id===variantID);
 const factory=detail.manufacturers.find(m=>m.id===detail.manufacturerId);
 const ownAllowed=ownProductsAvailable&&permissions.includes("workbench.collection.read");
 const canCreate=ownProductsAvailable&&permissions.includes("workbench.collection.manage");
 const canPrepare=ownAllowed&&completionAvailable&&["workbench.supply.read","workbench.supply.manage"].every(p=>permissions.includes(p));
 if(!detail.variants.length||detail.connection.provider==="printify"&&!factory)return null;
 return <section aria-label="POD 商品资料准备" className="space-y-3 rounded-md border p-4">
  <h4 className="font-semibold">准备商品资料</h4>
  <label className="block space-y-1">准备参考规格
   <Select aria-label="准备参考规格" value={variantID} disabled={disabled} onChange={e=>setVariantID(e.target.value)}>
    <option value="">选择供应商已返回的规格</option>
    {detail.variants.map(v=><option key={v.id} value={v.id}>{v.name} · {v.id}</option>)}
   </Select>
  </label>
  {variant?<div className="space-y-2 text-sm">
   <p className="break-words"><strong>{detail.product.name}</strong> · {variant.name}（供应商规格编号 {variant.id}）</p>
   {factory?<p>印刷工厂：{factory.name}（{factory.id}）</p>:null}
   {variant.options.length?<p className="break-words">{variant.options.map(o=>o.name+"："+o.value).join(" · ")}</p>:null}
   {variant.placements.length?<ul className="space-y-1">{variant.placements.map((p,i)=><li key={i}>印刷位：{p.position||p.name||p.code}{p.decorationMethod?" · "+p.decorationMethod:""} · {p.geometry?p.geometry.width+" × "+p.geometry.height+" px":"尺寸未提供"}</li>)}</ul>:<p>规格对应的印刷区域与尺寸未提供。</p>}
   {variant.originalPrice?<p>供应商原始价格：{variant.originalPrice.amount}{variant.originalPrice.currency?" "+variant.originalPrice.currency:"（币种未提供）"}，不是采购报价。</p>:<p>供应商原始价格：未提供。</p>}
   <p>库存、运费与完整采购成本：未提供</p>
   <p className="text-muted-foreground">目录参考，不建立供货商品与自有成品的事实关联；此处尚无供应商成品及其批准效果图凭证。</p>
   {!disabled?<OwnHandoff key={JSON.stringify([authorizationKey,variant.id,ownAllowed])} scope={scope} authorizationKey={authorizationKey+":"+variant.id} canRead={ownAllowed} canCreate={canCreate} canPrepare={canPrepare}/>:null}
  </div>:<p className="text-sm text-muted-foreground">选定一个实际规格，核对原始资料，再根据你已拥有的定制成品准备自有商品。</p>}
 </section>;
}

function OwnHandoff({scope,authorizationKey,canRead,canCreate,canPrepare}:{scope:MarketScope;authorizationKey:string;canRead:boolean;canCreate:boolean;canPrepare:boolean}){
 const [open,setOpen]=useState(false),[batch,setBatch]=useState(""),[selected,setSelected]=useState<CollectionItem|null>(null);
 function changeBatch(next:string){setBatch(next);setSelected(null)}
 const eligible=(item:CollectionItem)=>item.batchId===batch&&ownCandidate(item);
 return <div className="space-y-3 border-t pt-3">
  <p>如已拥有实际定制成品，请使用你自己的商品资料、SKU、价格和有权使用的成品图片。目录资料不会自动录入、采购或刊登。</p>
  <div className="flex flex-wrap gap-2">
   {canRead?<Button variant={open?"outline":"default"} onClick={()=>{setOpen(!open);changeBatch("")}}>{open?"关闭商品选择":"选择已拥有的自有成品"}</Button>:null}
   {canCreate?<Button asChild variant="outline"><Link href="/workbench/data/mine/own/new" prefetch={false}>录入自有成品资料</Link></Button>:null}
  </div>
  {!canRead&&!canCreate?<p className="text-muted-foreground">当前实例或成员未开放自有商品准备。</p>:null}
  {canRead&&open?<>
   <CollectionPicker scope={scope} kind="product" authorizationKey={authorizationKey} isEligible={eligible} onBatchChange={changeBatch} emptyMessage="当前页没有可选择的自有商品。" onSelect={item=>setSelected(eligible(item)?item:null)}/>
   {selected&&eligible(selected)?<CurrentOwn key={JSON.stringify([selected.id,selected.revision,selected.source])} scope={scope} authorizationKey={authorizationKey} selected={selected} canPrepare={canPrepare} onReselect={()=>{changeBatch("");setOpen(false)}}/>:null}
  </>:null}
 </div>;
}

function CurrentOwn({scope,authorizationKey,selected,canPrepare,onReselect}:{scope:MarketScope;authorizationKey:string;selected:CollectionItem;canPrepare:boolean;onReselect:()=>void}){
 const current=useQuery({
  queryKey:["pod","own-handoff",authorizationKey,selected.id,selected.revision,selected.source],
  queryFn:({signal})=>readCollectionItem(scope,selected.id,signal),
  gcTime:0,staleTime:0,retry:false,refetchOnMount:"always",refetchOnWindowFocus:true,refetchOnReconnect:true
 });
 const detail=current.isSuccess&&!current.isFetching?current.data:undefined;
 if(current.isError)return <div className="space-y-2"><p role="alert">无法核实所选商品。</p><Button variant="outline" onClick={()=>void current.refetch()}>重新读取商品</Button></div>;
 if(!detail)return <p role="status">正在核实已保存的自有商品…</p>;
 if(!sameOwnVersion(selected,detail.item))return <div className="space-y-2"><p role="alert">所选商品的版本或状态已变化，请重新选择。</p><Button variant="outline" onClick={onReselect}>重新选择自有成品</Button></div>;
 const href="/workbench/data/mine/own/"+selected.id;
 return <Card className="space-y-3 p-3">
  <p className="break-words"><strong>{detail.product.title||"未命名商品"}</strong> · 来源版本 V{detail.item.source.version}</p>
  <p className="text-muted-foreground">已读取本企业保存的商品资料，尚未确认与目录款式对应。继续即表示你自行确认实际成品及图片使用权；原草稿准备还会重新核对商品版本、资料和权限。</p>
  {canPrepare?<><Button asChild><Link href={href+"/prepare"} prefetch={false}>确认自有成品，进入草稿准备</Link></Button><p className="text-muted-foreground">进入原待补全流程，尚未绑定店铺。Shopify 草稿须在原刊登流程中另行选择经配置的店铺、核对资料并确认；不会自动发布。</p></>:<><Button asChild variant="outline"><Link href={href} prefetch={false}>查看自有商品资料</Link></Button><p className="text-muted-foreground">当前实例或成员未开放原草稿准备。</p></>}
 </Card>;
}
