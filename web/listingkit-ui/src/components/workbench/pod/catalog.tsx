"use client";
import {useState} from "react";
import {useQuery} from "@tanstack/react-query";
import Link from "next/link";
import {ConsolePage,ConsoleState} from "../console/console-page";
import {MarketBoundary,MarketLinks,MarketReadError} from "../supply-market/shared";
import {Card} from "@/components/ui/card";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Input} from "@/components/ui/input";
import {Button} from "@/components/ui/button";
import {listPODTemplates,readPODTemplate} from "@/lib/api/pod";
import type {MarketScope} from "@/lib/api/supply-market";
import {podReceiptSchema} from "@/lib/contracts/pod";
import {usePODCommands} from "./commands";

export function PODCatalogPage(){return <MarketBoundary>{scope=><Catalog scope={scope}/>}</MarketBoundary>}
export function PODPreparationPage({collectionsAvailable}:{collectionsAvailable:boolean}){
 return <MarketBoundary>{()=><PODPreparation collectionsAvailable={collectionsAvailable}/>}</MarketBoundary>;
}
function PODPreparation({collectionsAvailable}:{collectionsAvailable:boolean}){
 const context=useWorkbenchContext();
 if(!context.permissions.includes("workbench.supply-market.read"))return <ConsoleState kind="unavailable" title="当前成员没有查看供应市场的权限"/>;
 const canReadOwn=collectionsAvailable&&context.permissions.includes("workbench.collection.read");
 return <ConsolePage layout="overview" title="SDS POD · 待配置" description="当前实例未启用 SDS 定制服务，可先准备本企业自有的商品资料和已批准图案。" breadcrumbs={[{label:"供应市场",href:"/workbench/supply"},{label:"货盘集成",href:"/workbench/supply/catalogs"},{label:"SDS POD"}]}>
  <div className="grid gap-4 sm:grid-cols-2">
   <Card className="space-y-3 p-6"><h2>需要完成的接入</h2><p>由管理员配置正式 SDS 商家账户 API 凭据和允许访问的 OSS 存储域，再核对供应商连接。不要在此页填写密钥。</p><p role="status">待配置：当前不读取 SDS 模板，不上传图案或生成效果图，不创建成品或订单。</p></Card>
   <Card className="space-y-3 p-6"><h2>准备本人有权使用的原资料</h2><p>可先整理自有商品、规格及具有明确使用许可的图案。接通 SDS 后，再按已有流程选择模板、款式和已批准的图案。</p>{canReadOwn?<div className="flex flex-wrap gap-3"><Button asChild variant="outline"><Link href="/workbench/data/mine?view=own" prefetch={false}>查看自有商品</Link></Button><Button asChild variant="outline"><Link href="/workbench/data/mine" prefetch={false}>查看我的数据与图案</Link></Button></div>:<p>当前未开放自有商品资料读取，或成员无相应权限。</p>}</Card>
  </div>
 </ConsolePage>;
}
function Catalog({scope}:{scope:MarketScope}){
 const [keyword,setKeyword]=useState(""),[search,setSearch]=useState(""),[page,setPage]=useState(1),[id,setID]=useState("");
 const commands=usePODCommands(scope),key=["pod",scope.userId,scope.organizationId];
 const list=useQuery({queryKey:[...key,"templates",page,search],queryFn:({signal})=>listPODTemplates(scope,page,search,signal)});
 const detail=useQuery({queryKey:[...key,"template",id],queryFn:({signal})=>readPODTemplate(scope,id,signal),enabled:!!id});
 const receipt=commands.saved?.intent.kind==="template"?podReceiptSchema.safeParse(commands.saved.result):null;
 return <ConsolePage title="SDS 定制货盘" description="先保存模板，再选择款式与本人批准的图案。模板尚未定制，成品保存后可加入我的数据。"><MarketLinks/>{commands.notice}
 <Link href="/workbench/supply/catalogs/sds/design" prefetch={false}>使用我的数据中的模板继续定制</Link>
 {receipt?.success?<Card className="space-y-2 p-4" role="status"><p>模板已保存到我的数据，尚未完成定制。</p><Link href={"/workbench/supply/catalogs/sds/design?template="+receipt.data.itemId} prefetch={false}>选择款式并开始定制</Link></Card>:null}
 <form className="flex gap-2" onSubmit={e=>{e.preventDefault();setSearch(keyword);setPage(1);setID("")}}><Input aria-label="搜索 SDS 模板" maxLength={200} value={keyword} onChange={e=>setKeyword(e.target.value)}/><Button type="submit">搜索</Button></form>
 {list.isPending?<ConsoleState kind="loading" title="正在读取 SDS 模板"/>:list.error?<MarketReadError error={list.error} retry={()=>void list.refetch()}/>:list.data?.items.length===0?<ConsoleState kind="empty" title="没有符合条件的模板"/>:<div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">{list.data?.items.map(t=><Card className="space-y-3 p-4" key={t.id}><img className="aspect-square w-full rounded-lg object-contain" src={t.images[0]} alt={t.name}/><h2>{t.name}</h2><p className="text-sm text-muted-foreground">SKU：{t.sku||"未提供"}</p><Button variant="outline" onClick={()=>setID(t.id)}>查看款式与模板</Button></Card>)}</div>}
 <div className="flex items-center gap-3"><Button variant="outline" disabled={page===1||list.isFetching} onClick={()=>setPage(page-1)}>上一页</Button><span>第 {page} 页{list.data?`，共 ${list.data.total} 项`:""}</span><Button variant="outline" disabled={!list.data||page*list.data.size>=list.data.total||list.isFetching} onClick={()=>setPage(page+1)}>下一页</Button></div>
 {id?<Card className="space-y-3 p-5"><h2>模板详情</h2>{detail.isPending?<p role="status">正在读取…</p>:detail.error?<MarketReadError error={detail.error} retry={()=>void detail.refetch()}/>:detail.data?<><h3>{detail.data.template.name}</h3><div className="flex flex-wrap gap-2">{detail.data.template.images.map(src=><img key={src} className="h-32 w-32 rounded object-contain" src={src} alt="模板参考图"/>)}</div><p>当前模板包含 {detail.data.template.variants.length} 个款式。保存后选择款式，系统再核对可编辑区域。</p><ul>{detail.data.template.variants.map(v=><li key={v.id}>{v.name||v.sku||v.id} · {v.color} {v.size}{v.type==="FREE"?"":" · 当前定制方式暂不支持"}</li>)}</ul><Button disabled={commands.locked} onClick={()=>void commands.execute({kind:"template",body:{id:detail.data!.template.id,hash:detail.data!.hash}})}>保存模板到我的数据</Button></>:null}</Card>:null}
 </ConsolePage>;
}
