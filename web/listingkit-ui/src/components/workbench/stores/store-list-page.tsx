"use client";
import {useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {usePathname,useRouter,useSearchParams} from "next/navigation";
import Link from "next/link";
import {AlertTriangle,ArrowUpRight,ChevronDown,ChevronLeft,ChevronRight,Plus,RefreshCw,Search} from "lucide-react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {ConsolePage,ConsoleState} from "@/components/workbench/console/console-page";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Select} from "@/components/ui/select";
import {useStoreCatalog} from "@/lib/query/use-store-catalog";
import {catalogFiltersSchema,catalogSearch,type CatalogFilters,type CatalogItem,type StoreCenterScope} from "@/lib/api/store-center";
import {getMember} from "@/lib/api/members";
import {canCreateWorkbenchStore,canUpdateWorkbenchStore} from "@/lib/workbench/permissions";
import {findConsoleRoute} from "@/lib/workbench/console-navigation";
import {StoreLifecycleActions} from "./store-lifecycle-actions";
import {StoreCatalogDialogs,type CatalogDialog} from "./store-catalog-dialogs";
import {StoreReadinessNotice,useStoreReadiness} from "./store-readiness";
import styles from "./store-catalog.module.css";

export function StoreListPage(){
 const context=useWorkbenchContext(),org=context.effectiveOrganization?.id??"",user=context.user?.id??"";
 if(!org || !user || context.isSwitching)return <ConsoleState kind="loading" title="正在加载企业权限…"/>;
 return <ScopedStoreList key={JSON.stringify([org,user,context.permissions,context.roles])} scope={{organizationId:org,userId:user}}/>;
}
function ScopedStoreList({scope}:{scope:StoreCenterScope}){
 const router=useRouter(),pathname=usePathname()||"/workbench/stores",params=useSearchParams(),context=useWorkbenchContext(),queryClient=useQueryClient();
 const raw:Record<string,unknown>={page:1,pageSize:20};
 for(const key of ["page","pageSize","q","platform","region","applicationType","groupId","attention","status"]){const value=params?.getAll(key).length===1?params.get(key):null;if(params && params.getAll(key).length>1)raw.invalid=true;if(value!==null)raw[key]=key==="page" || key==="pageSize"?Number(value):value}
 const deleted=params?.getAll("notice").length===1&&params.get("notice")==="store-deleted";
 const shopify=params?.getAll("shopify").length===1 ? params.get("shopify") : null;
 const shopifyNotice=shopify==="pair" ? "请选择要关联的 Shopify 店铺记录，在授权信息中核对 Shopify 店铺并确认连接。"
  : shopify==="owner" ? "请让具备商品管理权限的 Shopify 店主重新授权。"
  : shopify==="restart" ? "这次 Shopify 授权未完成，请回到 Shopify 重新打开应用，或在店铺授权信息中重新连接。" : null;
 if(params)for(const key of params.keys()){if(!(key==="notice"&&deleted)&&!(key==="shopify"&&shopifyNotice)&&!["page","pageSize","q","platform","region","applicationType","groupId","attention","status"].includes(key))raw.invalid=true;}
 const parsed=catalogFiltersSchema.safeParse(raw),filters:CatalogFilters=parsed.success?parsed.data:{page:1,pageSize:20};
 const query=useStoreCatalog(filters,parsed.success),data=parsed.success&&!query.isError&&!query.isPending?query.data:undefined,filterIdentity=catalogSearch(filters);
 const [draft,setDraft]=useState<CatalogFilters>(filters),[draftKey,setDraftKey]=useState(filterIdentity),[selected,setSelected]=useState<string[]>([]),[dialog,setDialog]=useState<CatalogDialog|null>(null);
 if(draftKey!==filterIdentity){setDraft(filters);setDraftKey(filterIdentity);setSelected([])}
 const scopeFailed=query.isError && ["PERMISSION_DENIED","STORE_NOT_FOUND","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_ACCESS_DENIED","IDENTITY_CONTEXT_CHANGED","AUTHENTICATION_REQUIRED","ORGANIZATION_SUSPENDED"].includes((query.error as {code?:string}|null)?.code??"");
 const missing=(id:string)=>Boolean(data&&!data.items.some(item=>item.id===id));
 if(selected.length&&(scopeFailed||selected.some(missing)))setSelected([]);
 if(dialog && (scopeFailed || "item" in dialog && missing(dialog.item.id) || "items" in dialog && dialog.items.some(item=>missing(item.id))))setDialog(null);
 const canWrite=canUpdateWorkbenchStore(context.permissions),canCreate=canCreateWorkbenchStore(context.permissions);
 const readiness=useStoreReadiness(scope,context.permissions,context.storeObservationsAvailable);
 const update=(next:CatalogFilters)=>router.push(`${pathname}?${catalogSearch(next)}`);
 const reset=()=>{const next={page:1,pageSize:filters.pageSize};setDraft(next);update(next)};
 const retry=async()=>{if(["ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_ACCESS_DENIED","IDENTITY_CONTEXT_CHANGED"].includes((query.error as {code?:string}|null)?.code??"")){await context.retry();return;}await query.refetch()};
 const changed=async()=>{await queryClient.invalidateQueries({queryKey:["store-catalog",scope.organizationId,scope.userId]});await queryClient.invalidateQueries({queryKey:["workbench",scope.organizationId,"stores"]})};
 // Selection owns IDs only; capture the current catalog snapshot when opening a new intent.
 const selectedItems=data?.items.filter(item=>selected.includes(item.id))??[];
 const check=(item:CatalogItem,on:boolean)=>setSelected(current=>on?[...current.filter(id=>id!==item.id),item.id].slice(0,100):current.filter(id=>id!==item.id));
 const allSelected=Boolean(data?.items.length && data.items.every(item=>selected.includes(item.id))),errorCode=(query.error as {code?:string}|null)?.code,metrics=data?.metrics;
 const observedAt = Date.parse(metrics?.observedAt ?? "");
 const expiry = data?.pagination.page === 1 && data.items.length === data.pagination.total && Number.isFinite(observedAt)
   ? data.items.reduce((counts, item) => {
       if (item.serviceStatus === "expired") counts.expired++;
       if (remainingServiceDays(item, observedAt) !== null) counts.expiring++;
       return counts;
     }, { expiring: 0, expired: 0 })
   : null;
 const metricRows = [
   { label: "已绑定店铺", value: metrics?.total, hint: "当前筛选", tone: "total", filter: "all" as const },
   { label: "正常店铺", value: metrics?.normal, hint: "授权及数据正常", tone: "normal", filter: "normal" as const },
   { label: "即将到期", value: expiry?.expiring, hint: expiry ? "未来 7 天" : "暂无完整统计", tone: "expiring" },
   { label: "已到期", value: expiry?.expired, hint: expiry ? "服务期已过" : "暂无完整统计", tone: "expired" },
   { label: "待处理", value: metrics?.attention, hint: "授权、同步或库存异常", tone: "expiring", filter: "attention" as const },
   { label: "已删除", hint: "暂无统计", tone: "deleted" },
 ];
 const attention = metrics?.complete ? metrics.attention ?? 0 : 0;
 const attentionOnPage = metrics?.complete === false ? data?.items.filter(item => item.attention === "attention") : undefined;
 return <ConsolePage
   layout="overview"
   className={styles.catalogPage}
   title="我的店铺"
   breadcrumbs={findConsoleRoute("/workbench/stores")?.trail}
   description="统一管理店铺连接、授权、分组和数据状态。"
   actions={<>
     <Button variant="outline" disabled={!data} onClick={() => setDialog({ kind: "groups" })}>
       管理分组
     </Button>
     {canCreate ? <Button className={styles.bind} onClick={() => setDialog({ kind: "bind" })}>
       <Plus size={16} aria-hidden="true" />绑定新店铺
     </Button> : null}
   </>}
 >
  <section className={styles.metrics} aria-label="店铺运营概览">
    {metricRows.map(({ label, value, hint, tone, filter }) => {
      const selectedStatus = filter === "all" ? !filters.attention : filters.attention === filter;
      const content = <>
        <span>{label}</span><small className={styles.metricNote}>{hint}</small>
        <strong>{value ?? "—"}{value != null ? <small> 家</small> : null}</strong>
      </>;
      return filter && (filter === "all" ? data : metrics?.complete) ? (
        <button key={label} type="button" className={styles.metric} data-tone={tone}
          aria-pressed={selectedStatus}
          onClick={() => update({ ...filters, page: 1, attention: filter === "all" || selectedStatus ? undefined : filter })}>
          {content}
        </button>
      ) : <div className={styles.metric} key={label} data-tone={tone}>{content}</div>;
    })}
  </section>
  {deleted?<p role="status">店铺已删除</p>:null}
  {shopifyNotice?<p className={styles.notice} role="status">{shopifyNotice}</p>:null}
  {attention > 0 ? (
    <div className={styles.notice}>
      <AlertTriangle size={16} aria-hidden="true" />
      <span>有 {attention} 家店铺需要处理，可查看授权、同步或库存情况。</span>
      <Button variant="outline" size="sm" onClick={() => update({ ...filters, page: 1, attention: "attention" })}>查看待处理</Button>
    </div>
  ) : attentionOnPage?.length ? (
    <div className={styles.notice}>
      <AlertTriangle size={16} aria-hidden="true" />
      <span>本页已确认 {attentionOnPage.length} 家店铺需要处理。</span>
      <Button asChild variant="outline" size="sm">
        <a href={`#store-catalog-item-${attentionOnPage[0].id}`}>定位本页待处理店铺</a>
      </Button>
    </div>
  ) : null}
  {metrics && !metrics.complete ? (
    <div className={styles.coverage} role="status">
      <span>{metrics.unknown > 0 ? `${metrics.unknown} 家店铺状态尚未完整确认。` : "部分店铺状态暂时无法确认。"}</span>
      <Button variant="outline" size="sm" onClick={() => void query.refetch()}>刷新状态</Button>
    </div>
  ) : null}
  <form className={styles.filters} aria-label="店铺筛选" onSubmit={event=>{event.preventDefault();update({...draft,page:1,q:draft.q?.trim()||undefined})}}>
   <div className={styles.searchTools}>
    <label className={styles.search}><Search size={15}/><Input type="search" aria-label="搜索店铺" placeholder="输入店铺名称或 ID" value={draft.q??""} onChange={event=>setDraft({...draft,q:event.target.value})}/></label>
    <details className={styles.extraFilters} key={draftKey}>
     <summary aria-label="更多筛选" title="更多筛选" data-applied={Boolean(draft.attention || draft.groupId)}>
       <ChevronDown size={16} aria-hidden="true" />
     </summary>
     <div>
     <Select aria-label="店铺状态" value={draft.attention??""} onChange={event=>setDraft({...draft,attention:(event.target.value||undefined) as CatalogFilters["attention"]})}><option value="">全部状态</option><option value="normal">正常</option><option value="attention">需要处理</option><option value="unknown">待确认</option></Select>
     <Select aria-label="分组" value={draft.groupId??""} onChange={event=>setDraft({...draft,groupId:event.target.value||undefined})}><option value="">全部分组</option><option value="ungrouped">未分组</option>{data?.facets.groups.map(group=><option key={group.id} value={group.id}>{group.name}</option>)}</Select>
     </div>
    </details>
   </div>
   <div className={styles.filterControls}>
    <Select aria-label="平台" value={draft.platform??""} onChange={event=>setDraft({...draft,platform:(event.target.value||undefined) as CatalogFilters["platform"]})}><option value="">全部平台</option><option value="shein">SHEIN</option><option value="temu">TEMU</option><option value="tiktokshop">TikTok Shop</option><option value="walmart">Walmart 美国站</option>{process.env.NEXT_PUBLIC_GOOGLE_MERCHANT_ENABLED==="true"&&<option value="googlemerchant">Google Shopping</option>}</Select>
    <Select aria-label="站点" value={draft.region??""} onChange={event=>setDraft({...draft,region:event.target.value||undefined})}><option value="">全部站点</option>{data?.facets.regions.map(region=><option key={region} value={region}>{region}</option>)}</Select>
    <Select aria-label="店铺类型" value={draft.applicationType??""} onChange={event=>setDraft({...draft,applicationType:(event.target.value||undefined) as CatalogFilters["applicationType"]})}><option value="">全部类型</option>{draft.applicationType&&!data?.facets.applicationTypes.includes(draft.applicationType)?<option value={draft.applicationType} disabled>{typeLabel(draft.applicationType)}（当前不可用）</option>:null}{data?.facets.applicationTypes.map(type=><option key={type} value={type}>{typeLabel(type)}</option>)}</Select>
    <div className={styles.filterActions}>
     <Button type="button" variant="outline" onClick={reset}>重置</Button>
     <Button type="submit">确认</Button>
    </div>
   </div>
  </form>
  <section className={styles.catalogList} aria-labelledby="store-catalog-list-title">
  <div className={styles.listHeading}>
    <div>
      {canWrite && data?.items.length ? <label>
        <input type="checkbox" aria-label="选择本页" checked={allSelected} onChange={event=>setSelected(event.target.checked?data.items.map(item=>item.id):[])} />
        全选
      </label> : null}
      <h2 id="store-catalog-list-title">店铺列表</h2>
      <span>共 {data?.pagination.total??"—"} 家店铺</span>
    </div>
    <details className={styles.readinessDisclosure}>
      <summary>查看商品同步条件</summary>
      {metrics?.syncHealthy != null ? <p>数据同步正常：{metrics.syncHealthy} 家店铺</p> : null}
      <StoreReadinessNotice caps={readiness} permissions={context.permissions} showDirectoryLink={false} />
    </details>
  </div>
  {selected.length?<div className={styles.bulk}><span>已选择 {selected.length} 家店铺</span><Button size="sm" variant="outline" disabled={selectedItems.length!==selected.length} onClick={()=>setDialog({kind:"assign",items:selectedItems})}>加入分组</Button><button onClick={()=>setSelected([])}>取消选择</button></div>:null}
  {!parsed.success?<ConsoleState kind="error" title="筛选参数无效"><Button onClick={reset} variant="outline">重置筛选</Button></ConsoleState>:query.isPending?<ConsoleState kind="loading" title="正在加载店铺…"/>:query.isError?<ConsoleState kind="error" title={errorCode==="CATALOG_SUMMARY_UNAVAILABLE"?"当前摘要不足，无法完整应用此状态或类型筛选":errorCode==="PERMISSION_DENIED"?"没有查看当前企业店铺的权限":errorCode?.startsWith("ORGANIZATION_")?"当前企业访问已不可用":"店铺服务暂时不可用"}><p>请刷新重试，或重置筛选查看基础店铺资料。</p><Button onClick={()=>void retry()} variant="outline">重试</Button><Button onClick={reset} variant="ghost">重置筛选</Button></ConsoleState>:!data?.items.length?<ConsoleState kind="empty" title={Object.keys(filters).length>2?"没有符合筛选条件的店铺":"还没有店铺"}><p>绑定官方店铺后，在这里管理授权、分组与同步。</p></ConsoleState>:<ul className={styles.list} aria-label="我的店铺列表">{data.items.map(item=>{
  const days = remainingServiceDays(item, observedAt);
  const tone = item.serviceStatus === "expired" ? "expired" : days !== null || item.attention === "attention" ? "warning" : item.serviceStatus === "active" ? "good" : "unknown";
  return <li key={item.id} id={`store-catalog-item-${item.id}`} tabIndex={-1} className={styles.card}>
   <div className={styles.cardHeader}>
     <div className={styles.identity}>
       {canWrite ? <input aria-label={`选择${item.name}`} type="checkbox" checked={selected.includes(item.id)} onChange={event=>check(item,event.target.checked)} /> : null}
       <div>
         <h3>{item.name}</h3>
         <p>店铺 ID：{item.externalStoreId || item.id}</p>
         <p><ResponsibleName id={item.profile.responsibleMemberId} scope={scope} /> · {data.facets.groups.find(group=>group.id===item.profile.groupId)?.name ?? "未分组"}</p>
       </div>
     </div>
     <div className={styles.tags}>
       <span>{item.platform.toUpperCase()}</span>
       <span>{item.region}</span>
       <span>{item.platform==="tiktokshop"?"美国跨境":item.platform==="temu" && item.signals.applicationType==="self_operated"?"本土":typeLabel(item.signals.applicationType)}</span>
     </div>
     <div className={styles.states}>
       <strong data-tone={tone}>{days === null ? serviceLabel(item.serviceStatus) : "即将到期"}</strong>
       <span>{days !== null ? `剩余 ${days} 天 · ` : ""}{connectionLabel(item.connectionStatus)} · {item.signals.syncHealthy ? "同步正常" : syncLabel(item.signals.productSync,item.signals.orderSync)}</span>
       {item.serviceExpiresAt ? <time dateTime={item.serviceExpiresAt}>服务期限：{new Date(item.serviceExpiresAt).toLocaleDateString("zh-CN")}</time> : null}
     </div>
     <div className={styles.cardActions}>
       {canWrite ? <Button variant="outline" size="sm" onClick={()=>setDialog({kind:"assign",items:[item]})}>移动分组</Button> : null}
       {canWrite ? <details className={styles.more}>
         <summary aria-label={`${item.name}更多操作`}>更多操作</summary>
         <div>
           <button onClick={()=>setDialog({kind:"rename",item})}>修改名称</button>
           <button onClick={()=>setDialog({kind:"profile",item})}>调整负责人 / 设置预警</button>
           <Link href={`/workbench/stores/${item.id}#authorization`}>重新授权</Link>
           <StoreLifecycleActions store={item} onDeleted={()=>void changed()} />
         </div>
       </details> : null}
       <Button asChild size="sm" variant="outline" className={styles.authorizationLink}>
         <Link href={`/workbench/stores/${item.id}#authorization`}>授权信息</Link>
       </Button>
       <Button asChild size="sm" variant="outline"><Link href={`/workbench/stores/${item.id}`}>管理店铺</Link></Button>
     </div>
   </div>
   <details className={styles.cardBody}>
     <summary>查看运营数据</summary>
     <div className={styles.facts}>
       <Fact label="在线商品（SKC）" value={item.signals.products.value} reason={item.signals.products.reason} />
       <Fact label="待处理订单" value={item.signals.orders.value} reason={item.signals.orders.reason} />
       <Link href={`/workbench/store-products?storeId=${item.id}`}><Fact label="库存预警（SKU/仓库）" value={item.signals.inventory.value} reason={item.signals.inventory.reason} unknown={item.signals.inventory.unknown} warning={Boolean(item.signals.inventory.value)} /></Link>
     </div>
     <div className={styles.cardFooter}>
       <div>
         <time dateTime={item.signals.observedAt ?? undefined}>最近同步：{item.signals.observedAt ? new Date(item.signals.observedAt).toLocaleString("zh-CN") : "尚未取得"}</time>
         {item.profile.lowStockThreshold !== null ? <span>库存 ≤ {item.profile.lowStockThreshold} 件时预警</span> : null}
         {item.recordStatus !== "active" ? <span>{item.recordStatus === "disabled" ? "记录已停用" : "记录删除中"}</span> : null}
         <details className={styles.readinessDisclosure}>
           <summary>查看接入条件</summary>
           <StoreReadinessNotice caps={readiness} permissions={context.permissions} store={item} compact />
         </details>
       </div>
       {item.platform !== "googlemerchant" && item.platform !== "metacatalog" ? <div>
         {!context.storeObservationsHistoryReadOnly && !readiness.data?.historyReadOnly ? <Button size="sm" variant="outline" disabled={item.platform === "tiktokshop"} onClick={()=>setDialog({kind:"sync",item,initialKind:"products"})}><RefreshCw size={13} />立即同步</Button> : null}
         <Link className={styles.outlineLink} href={`/workbench/store-products?storeId=${item.id}`}>进入店铺<ArrowUpRight size={13} /></Link>
       </div> : null}
     </div>
   </details>
  </li>})}</ul>}
  {data?<div className={styles.pagination}><span>第 {data.pagination.page} 页，共 {data.pagination.total} 家店铺</span><div><Select aria-label="每页店铺数" value={filters.pageSize} onChange={event=>update({...filters,page:1,pageSize:Number(event.target.value)})}>{[10,20,50,100].map(size=><option key={size} value={size}>{size} 条 / 页</option>)}</Select><Button size="sm" variant="outline" aria-label="上一页" disabled={data.pagination.page<=1} onClick={()=>update({...filters,page:filters.page-1})}><ChevronLeft size={14}/></Button><span>{filters.page}</span><Button size="sm" variant="outline" aria-label="下一页" disabled={data.pagination.page*data.pagination.pageSize>=data.pagination.total} onClick={()=>update({...filters,page:filters.page+1})}><ChevronRight size={14}/></Button></div></div>:null}
  </section>
  {dialog?<StoreCatalogDialogs key={JSON.stringify([dialog.kind,"item"in dialog?dialog.item.id:""])} dialog={dialog} scope={scope} groups={data?.facets.groups??[]} canManageGroups={data?.facets.canManageGroups??false} onClose={()=>setDialog(null)} onChanged={changed}/>:null}
 </ConsolePage>;
}
function Fact({label,value,reason,unknown=0,warning=false}:{label:string;value:number|null;reason:string;unknown?:number;warning?:boolean}){return <div><span>{label}</span><strong data-warning={warning||undefined}>{value??(reason==="threshold_not_set"?"未设置":"未知")}</strong>{reason && reason!=="threshold_not_set"?<small>{unknown>0?`另 ${unknown} 项库存未知`:reason==="inventory_unknown"?"部分库存缺失":reason==="sync_incomplete"?"同步范围未完整":"暂无完整观察"}</small>:null}</div>}
function ResponsibleName({id,scope}:{id:string|null;scope:StoreCenterScope}){
 const context=useWorkbenchContext();const query=useQuery({queryKey:["store-responsible",scope.organizationId,scope.userId,id,context.permissions],queryFn:({signal})=>getMember({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId,signal},id!),enabled:Boolean(id && context.permissions.includes("workbench.organization_member.read")),retry:false,gcTime:0});
 if(!id)return <>未设置</>;const member=query.data?.items[0];if(member)return <>{member.displayName||id}{member.state!=="active"?"（已不可用）":""}</>;
 return <span title={id}>{(query.error as {status?:number}|null)?.status===404?"成员已不可用":id}</span>;
}
function typeLabel(type:string){return type==="semi_managed"?"半托管":type==="fully_managed"?"全托管":type==="self_operated"?"自运营":"类型未确认"}
function remainingServiceDays(item: CatalogItem, observedAt: number) {
 if (item.recordStatus !== "active" || item.serviceStatus !== "active" || !item.serviceExpiresAt) return null;
 const days = Math.ceil((Date.parse(item.serviceExpiresAt) - observedAt) / 86_400_000);
 return days > 0 && days <= 7 ? days : null;
}
function serviceLabel(status: CatalogItem["serviceStatus"]) {
 if (status === "active") return "服务有效";
 if (status === "expired") return "服务已到期";
 if (status === "suspended") return "服务暂停";
 if (status === "pending_activation") return "待激活";
 return "服务状态待确认";
}
function connectionLabel(status:string){return status==="connected"?"授权正常":status==="expired"?"授权已过期":status==="disconnected"?"未授权":"授权待确认"}
function syncLabel(products:string,orders:string){const statuses=[products,orders];return statuses.includes("failed")?"同步失败":statuses.includes("partial")?"部分同步":statuses.includes("suspended")?"同步暂停":statuses.includes("running")||statuses.includes("pending")?"同步中":"同步待确认"}
