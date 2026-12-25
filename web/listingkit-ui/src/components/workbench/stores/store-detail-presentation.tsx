"use client";
import {useEffect,useState,type ReactNode} from "react";
import Link from "next/link";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {ConsolePage} from "@/components/workbench/console/console-page";
import {Button} from "@/components/ui/button";
import {StoreStateFacts} from "./store-state-facts";
import {GoogleConnection} from "./google-connection";
import {MetaConnection} from "./meta-connection";
import {StoreOfficialConnection} from "./store-official-connection";
import {StoreReadinessNotice,useStoreReadiness} from "./store-readiness";
import {StoreCatalogDialogs,type CatalogDialog} from "./store-catalog-dialogs";
import {catalogItemSchema,groupsSchema,storeCenterRequest} from "@/lib/api/store-center";
import type {WorkbenchStore} from "@/lib/api/workbench-stores";
import styles from "./store-catalog.module.css";

const tabs=[{id:"overview",label:"店铺概览"},{id:"authorization",label:"授权信息"},{id:"sync",label:"数据同步"},{id:"settings",label:"店铺设置"}] as const;
const amazonTabs = tabs.filter(({ id }) => id === "overview" || id === "authorization");
const googleTabs = tabs.filter(({ id }) => id !== "sync");
type Tab=typeof tabs[number]["id"];
export function StoreDetailPresentation({store,canUpdate,onRefresh,actions,editForm}:{store:WorkbenchStore;canUpdate:boolean;onRefresh:()=>Promise<unknown>;actions:ReactNode;editForm:ReactNode}){
 const context=useWorkbenchContext(),queryClient=useQueryClient(),scope={organizationId:context.effectiveOrganization?.id??"",userId:context.user?.id??""};
 const readiness=useStoreReadiness(scope,context.permissions,context.storeObservationsAvailable);
 const amazon = store.platform === "amazon";
 const google=store.platform==="googlemerchant";
 const meta=store.platform==="metacatalog" && process.env.NEXT_PUBLIC_META_CATALOG_SIMULATION==="true";
 const availableTabs = amazon||meta ? amazonTabs : google ? googleTabs : tabs;
 const [tab,setTab]=useState<Tab>("overview"),[dialog,setDialog]=useState<CatalogDialog|null>(null);
 useEffect(()=>{let active=true;const sync=()=>{if(!active)return;const value=window.location.hash.slice(1);if(availableTabs.some(item=>item.id===value))setTab(value as Tab)};void Promise.resolve().then(sync);window.addEventListener("hashchange",sync);return()=>{active=false;window.removeEventListener("hashchange",sync)}},[availableTabs]);
 const summary=useQuery({queryKey:["store-summary",scope.organizationId,scope.userId,store.id,store.version,context.permissions],queryFn:({signal})=>storeCenterRequest(`summaries/${store.id}`,scope,catalogItemSchema,{signal}),enabled:Boolean(scope.organizationId&&scope.userId),retry:false,gcTime:0});
 const groups=useQuery({queryKey:["store-groups",scope.organizationId,scope.userId],queryFn:({signal})=>storeCenterRequest("groups",scope,groupsSchema,{signal}),enabled:Boolean(scope.organizationId&&scope.userId),retry:false,gcTime:0});
 const changed=async()=>{await onRefresh();await summary.refetch();await groups.refetch();await queryClient.invalidateQueries({queryKey:["store-catalog",scope.organizationId,scope.userId]})};
 const item=!summary.isError&&!summary.isPending?summary.data:undefined;
 if(dialog && (!item || summary.isError))setDialog(null);
 const groupLabel=!item?"未知":!item.profile.groupId?"未分组":groups.isError||groups.isPending?"未知":groups.data?.items.find(group=>group.id===item.profile.groupId)?.name??"未知";
 return <ConsolePage className={styles.page} title={store.name} breadcrumbs={[{label:"店铺中心",href:"/workbench/store-center"},{label:"我的店铺",href:"/workbench/stores"},{label:store.name}]} description={<div className={styles.detailBadges}><span>{store.platform==="googlemerchant"?"Google Shopping":meta?"Meta 商品目录":store.platform==="shopify"?"Shopify":store.platform.toUpperCase()} · {store.region}</span><span>{item?.attention==="normal"?"店铺正常":item?.attention==="attention"?"需要处理":"状态待确认"}</span><span>{groupLabel}</span></div>} actions={<>{context.aiWorkbenchAvailable && context.aiWorkbenchExecutionKind === "product.content.localize" && context.effectiveOrganization?.capabilities?.["workbench.chat.use"] && store.recordStatus !== "deleting" ? <Button asChild variant="outline"><Link href={`/workbench/ai/chat/new?storeId=${encodeURIComponent(store.id)}`} prefetch={false}>在硕米 Chat 中讨论</Link></Button> : null}<Button asChild variant="outline"><Link href="/workbench/stores">← 返回我的店铺</Link></Button></>}>
  <div role="tablist" aria-label="店铺管理" className={styles.tabs}>{availableTabs.map(value=><button key={value.id} role="tab" aria-selected={tab===value.id} aria-controls={`store-${value.id}`} id={`tab-${value.id}`} onClick={()=>{setTab(value.id);window.history.replaceState(null,"",`#${value.id}`)}}>{value.label}</button>)}</div>
  <div role="tabpanel" id={`store-${tab}`} aria-labelledby={`tab-${tab}`}>
   {!amazon&&!google&&!meta&&tab!=="settings"?<StoreReadinessNotice caps={readiness} permissions={context.permissions} store={item} onAuthorizationSelect={()=>{setTab("authorization");window.history.replaceState(null,"","#authorization")}}/>:null}
   {tab==="overview"&&google?<section className={styles.detailPanel}>
     <h2>Google Shopping 店铺</h2><StoreStateFacts store={store}/>{actions}
     <Button asChild variant="outline"><Link href="/workbench/listing/waiting?mode=google">前往待上传商品</Link></Button>
   </section>:null}
   {tab==="overview"&&meta?<section className={styles.detailPanel}>
     <h2>Meta 商品目录模拟店铺</h2>
     <p>连接已有目录，上传商品并核对 WhatsApp 的目录绑定。</p>
     <Button onClick={()=>{setTab("authorization");window.history.replaceState(null,"","#authorization");}}>查看授权信息</Button>
     <Button asChild variant="outline"><Link href="/workbench/listing/waiting">前往待上传商品</Link></Button>
   </section>:null}
   {tab==="overview" && amazon ? <section className={styles.detailPanel}>
     <h2>Amazon 美国站</h2>
     <p>连接店铺后，可在授权信息中查看结果。</p>
     <Button onClick={() => { setTab("authorization"); window.history.replaceState(null, "", "#authorization"); }}>查看授权信息</Button>
   </section> : null}
   {tab==="overview"&&!amazon&&!google&&!meta?<><div className={styles.metrics}>{[{label:"在线商品（SKC）",value:item?.signals.products.value},{label:"待处理订单",value:item?.signals.orders.value},{label:"SKU / 仓库预警",value:item?.signals.inventory.value??(item?.signals.inventory.reason==="threshold_not_set"?"未设置":"未知")},{label:"同步状态",value:item?.signals.syncHealthy?"正常":"待确认"}].map(metric=><div className={styles.metric} key={metric.label}><div><span>{metric.label}</span><strong>{metric.value??"未知"}</strong>{metric.label==="SKU / 仓库预警"&&item&&!item.signals.inventory.complete&&item.signals.inventory.reason!=="threshold_not_set"?<small className={styles.metricNote}>{item.signals.inventory.unknown>0?`另 ${item.signals.inventory.unknown} 项库存未知`:item.signals.inventory.reason==="sync_incomplete"?"同步范围未完整":"库存尚未完整确认"}</small>:null}</div></div>)}</div><div className={styles.detailGrid}><section className={styles.detailPanel}><h2>店铺基础信息</h2><dl><dt>店铺 ID</dt><dd>{store.externalStoreId||store.id}</dd><dt>店铺记录</dt><dd>{store.recordStatus==="active"?"已启用":store.recordStatus==="disabled"?"已停用":"删除中"}</dd><dt>最近同步</dt><dd>{item?.signals.observedAt?new Date(item.signals.observedAt).toLocaleString("zh-CN"):"尚未取得"}</dd></dl><StoreStateFacts store={store}/>{actions}</section><section className={styles.detailPanel}><h2>当前运营入口</h2><p>查看已保存的商品、订单、物流和异常。</p><div className={styles.detailActions}><Button asChild variant="outline"><Link href={`/workbench/store-products?storeId=${store.id}`}>查看店铺商品</Link></Button><Button asChild variant="outline"><Link href={`/workbench/store-orders/records?storeId=${store.id}`}>查看平台订单记录</Link></Button></div>{summary.isError?<p role="status">当前无法读取完整摘要，基础记录仍可管理。</p>:null}</section></div></>:null}
   {tab==="authorization"?<section className={styles.detailPanel}><h2>{amazon||meta ? "店铺授权" : "官方 API 授权"}</h2>{!amazon&&!meta && <p>{google?"连接你的 Merchant Center 账号并选择商品数据源。":"查看店铺授权状态并管理连接。"}</p>}{scope.userId&&scope.organizationId?(meta?<MetaConnection key={JSON.stringify([scope,store.id])} storeId={store.id} scope={scope} canWrite={canUpdate}/>:store.platform==="googlemerchant"?<GoogleConnection storeId={store.id} version={store.version} scope={scope} canWrite={canUpdate} onChanged={changed}/> : <StoreOfficialConnection key={JSON.stringify([scope,context.roles,context.permissions,store.id])} store={store} scope={{expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId}} canWrite={canUpdate} administrator={context.effectiveOrganization?.capabilities?.storeServiceEnterpriseFunding===true} onChanged={changed}/>):null}</section>:null}
   {tab==="sync"?<div className={styles.detailGrid}>{[{label:"商品与库存",status:item?.signals.productSync,path:"store-products"},{label:"订单数据",status:item?.signals.orderSync,path:"store-orders"}].map(value=><section className={styles.detailPanel} key={value.path}><h2>{value.label}</h2><p>当前观察状态：{value.status||"尚未取得"}</p><p>{store.platform==="shopify"?"Shopify 商品和订单同步尚未开放。可前往商品刊登上传草稿。":store.platform==="tiktokshop"?"TikTok Shop 商品与订单同步尚未开放。":(store.platform==="temu"||store.platform==="walmart")&&value.path==="store-orders"?"该平台订单同步尚未开放。":"同步只保存平台事实。部分结果、失败和暂停保留其原状态。"}</p><div className={styles.detailActions}>{!context.storeObservationsHistoryReadOnly && !readiness.data?.historyReadOnly ? <Button disabled={!item || store.platform==="shopify" || store.platform==="tiktokshop" || (store.platform==="temu"||store.platform==="walmart")&&value.path==="store-orders"} onClick={()=>item&&setDialog({kind:"sync",item,initialKind:value.path==="store-orders"?"orders":"products"})}>立即同步</Button> : null}<Button variant="outline" asChild><Link href={`/workbench/${value.path==="store-orders"?"store-orders/records":value.path}?storeId=${store.id}`}>查看数据与历史</Link></Button></div></section>)}</div>:null}
   {tab==="settings"?<div className={styles.detailGrid}><section className={styles.detailPanel}><h2>基础设置</h2><p>管理店铺显示名称与区域。</p>{editForm||<p>当前没有修改店铺基础资料的权限。</p>}</section><section className={styles.detailPanel}><h2>分组与业务归属</h2><dl><dt>分组</dt><dd>{groupLabel}</dd><dt>负责人</dt><dd>{!item?"未知":item.profile.responsibleMemberId??"未设置"}</dd><dt>低库存阈值</dt><dd>{!item?"未知":item.profile.lowStockThreshold!==null?`≤ ${item.profile.lowStockThreshold} 件`:"未设置"}</dd></dl><p>负责人不改变访问权限。库存缺失保持未知，阈值由用户设置。</p><Button disabled={!canUpdate||!item} onClick={()=>item&&setDialog({kind:"profile",item})}>修改归属与预警设置</Button></section></div>:null}
  </div>
  {dialog?<StoreCatalogDialogs dialog={dialog} scope={scope} groups={groups.data?.items??[]} canManageGroups={false} onClose={()=>setDialog(null)} onChanged={changed}/>:null}
 </ConsolePage>;
}
