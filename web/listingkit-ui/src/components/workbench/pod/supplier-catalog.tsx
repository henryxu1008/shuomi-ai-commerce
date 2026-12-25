"use client";

import {useEffect,useRef,useState,type ReactNode} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import Link from "next/link";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Input} from "@/components/ui/input";
import {Select} from "@/components/ui/select";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {MarketAPIError,type MarketScope} from "@/lib/api/supply-market";
import {readSupplierBindings,configureSupplier,verifySupplier,listSupplierCatalog,readSupplierDetail,readSupplierCategories,type SupplierFilters} from "@/lib/api/pod-supplier";
import {supplierConfigureSchema,type SupplierBinding,type SupplierProvider,type SupplierAccount,type SupplierPage,type SupplierDetail,type SupplierCategory} from "@/lib/contracts/pod-supplier";
import {ConsoleState} from "../console/console-page";
import {PODCatalogHandoff} from "./catalog-product-handoff";

const settingsPath="/workbench/account/organization/resources/source-accounts";
const catalogPath="/workbench/supply/catalogs/selection";
const providers:Record<SupplierProvider,string>={printify:"Printify",printkk:"PrintKK"};
const emptyFilters:SupplierFilters={keyword:"",categoryId:"",productType:""};
type SupplierView={scope:MarketScope;identity:string;canManage:boolean};
type Pending={provider:SupplierProvider;key:string;kind:"configure"|"verify"};
type OwnPreparationCapabilities={ownProductsAvailable:boolean;completionAvailable:boolean};
function SupplierBoundary({children}:{children:(v:SupplierView)=>ReactNode}){
 const c=useWorkbenchContext(),org=c.effectiveOrganization;
 if(c.isLoading||c.isSwitching||c.error||c.blockingError||c.selectionRequired||!c.user||!org||!c.effectiveMemberId)return <ConsoleState kind="loading" title="正在确认当前企业"/>;
 if(!c.permissions.includes("workbench.supply-market.read"))return null;
 const scope={userId:c.user.id,organizationId:org.id};
 const identity=JSON.stringify([scope,c.effectiveMemberId,c.roles,c.permissions]);
 const canManage=org.capabilities?.["workbench.source_account.manage"]===true&&c.permissions.includes("workbench.source_account.manage");
 return <div key={identity}>{children({scope,identity,canManage})}</div>;
}
function useBindings(v:SupplierView){
 const queryClient=useQueryClient(),key=["pod-supplier-bindings",v.identity];
 const query=useQuery({queryKey:key,queryFn:({signal})=>readSupplierBindings(v.scope,signal),gcTime:0,staleTime:0,retry:false,refetchOnWindowFocus:true,refetchOnReconnect:true});
 const apply=(row:SupplierBinding)=>queryClient.setQueryData<SupplierBinding[]>(key,old=>old?.map(i=>i.provider===row.provider?row:i));
 return {query,apply};
}
function errorText(e:unknown){
 if(e instanceof MarketAPIError){
  if(e.code==="OUTCOME_UNKNOWN")return "结果尚未确认，请先读取当前状态。系统不会自动重试。";
  if(e.code==="REVISION_CONFLICT")return "连接状态已变化，请重新读取后操作。";
  if(e.code==="PERMISSION_DENIED"||e.code==="ORGANIZATION_CONTEXT_CHANGED"||e.code==="IDENTITY_CONTEXT_CHANGED")return "当前企业或权限已变化，请重新确认。";
  if(e.code==="INVALID_REQUEST")return "请核对填写的内容。";
 }
 return "目录暂时不可用，请核对连接或稍后明确重试。";
}
function useScopedAction(){
 const alive=useRef(true),current=useRef<AbortController|null>(null),[busy,setBusy]=useState(false);
 useEffect(()=>{alive.current=true;return()=>{alive.current=false;current.current?.abort()}},[]);
 async function run<T>(call:(signal:AbortSignal)=>Promise<T>,success:(value:T)=>void,failed:(e:unknown)=>void){
  if(current.current||!alive.current)return;
  const controller=new AbortController();current.current=controller;setBusy(true);
  try{const result=await call(controller.signal);if(alive.current&&!controller.signal.aborted)success(result)}
  catch(e){if(alive.current&&!controller.signal.aborted)failed(e)}
  finally{if(current.current===controller)current.current=null;if(alive.current)setBusy(false)}
 }
 return {busy,run};
}
function currentStatus(b:SupplierBinding){
 if(!b.configured)return "未配置";
 if(b.testState==="checking")return "正在核对目录";
 if(b.testState==="unknown")return "试读结果未确认";
 if(b.testState==="failed")return "试读失败";
 return b.verified?"目录试读成功":"凭据已保存，尚未试读";
}
function ProviderSelect({value,onChange,disabled=false}:{value:SupplierProvider;onChange:(p:SupplierProvider)=>void;disabled?:boolean}){
 return <label className="block space-y-1">POD 供应商<Select aria-label="POD 供应商" disabled={disabled} value={value} onChange={e=>onChange(e.target.value as SupplierProvider)}>{Object.entries(providers).map(([id,name])=><option key={id} value={id}>{name}</option>)}</Select></label>;
}
function statusReadback(p:Pending,b:SupplierBinding){
 return p.provider===b.provider&&(p.kind==="configure"?b.configOperationId===p.key:b.testOperationId===p.key);
}
function BindingStatus({binding}:{binding:SupplierBinding}){
 return <p role="status" className="text-sm">{providers[binding.provider]}：{currentStatus(binding)}{binding.verified&&binding.verifiedAt?<span className="text-muted-foreground"> · {new Date(binding.verifiedAt).toLocaleString("zh-CN")}</span>:null}</p>;
}
export function PODSupplierSettings(){return <SupplierBoundary>{v=><Settings v={v}/>}</SupplierBoundary>}
function Settings({v}:{v:SupplierView}){
 const {query,apply}=useBindings(v),[provider,setProvider]=useState<SupplierProvider>("printify");
 return <Card className="space-y-4 p-5">
 <div className="flex flex-wrap items-center justify-between gap-2"><h2 className="font-semibold">POD 供应商连接</h2><Button variant="outline" asChild><Link href={catalogPath} prefetch={false}>前往货盘选品</Link></Button></div>
 {query.isPending?<ConsoleState kind="loading" title="正在读取连接"/>:query.error?<><p role="alert">当前实例未开启 POD 目录连接，或连接设置暂不可读取。</p><Button variant="outline" onClick={()=>void query.refetch()}>重新读取状态</Button></>:query.data?<><ProviderSelect value={provider} onChange={setProvider}/>{query.data.filter(b=>b.provider===provider).map(b=><ConfigureBinding key={b.provider+":"+b.revision} v={v} binding={b} apply={apply} refresh={()=>query.refetch()} refreshing={query.isFetching}/>)}</>:null}
 </Card>
}
function ConfigureBinding({v,binding,apply,refresh,refreshing}:{v:SupplierView;binding:SupplierBinding;apply:(b:SupplierBinding)=>void;refresh:()=>Promise<unknown>;refreshing:boolean}){
 const [token,setToken]=useState(""),[apiKey,setAPIKey]=useState(""),[secret,setSecret]=useState(""),[notice,setNotice]=useState(""),[pending,setPending]=useState<Pending|null>(null);
 const {busy,run}=useScopedAction();
 const resolved=!!pending&&statusReadback(pending,binding), unresolved=!!pending&&!resolved;
 const clear=()=>{setToken("");setAPIKey("");setSecret("")};
 async function submit(action:"save"|"disconnect"){
  if(!v.canManage||refreshing||busy||unresolved)return;
  const operationId=crypto.randomUUID();
  const input={provider:binding.provider,accountId:binding.accountId,expectedRevision:binding.revision,operationId,action,...(action==="save"?(binding.provider==="printify"?{token}:{apiKey,secret}):{})};
  const valid=supplierConfigureSchema.safeParse(input);
  if(!valid.success){setNotice("请输入正确的供应商凭据。");return}
  setNotice("");setPending(null);clear();
  await run(signal=>configureSupplier(v.scope,valid.data,signal),b=>{apply(b);setPending(null);setNotice(action==="save"?"凭据已保存，请前往货盘选品试读目录。":"本地连接已断开。")},e=>{
   if(e instanceof MarketAPIError&&e.code==="OUTCOME_UNKNOWN")setPending({provider:binding.provider,key:operationId,kind:"configure"});
   setNotice(errorText(e));
  });
 }
 async function check(){
  await refresh();
  // The current binding comes from a fresh local metadata query, never
  // from replaying the submitted credential.
 }

 return <div className="space-y-3">
 <BindingStatus binding={binding}/>
 {!v.canManage?<p className="text-sm text-muted-foreground">仅企业账号管理员可修改连接。</p>:<>
 <form className="space-y-3" onSubmit={e=>{e.preventDefault();void submit("save")}}>
 <p className="text-sm text-muted-foreground">在供应商后台获取 API 凭据，保存后不会立即访问供应商。密钥不会再次显示。</p>
 {binding.provider==="printify"?<label className="block space-y-1">API Token<Input type="password" autoComplete="new-password" maxLength={4096} value={token} onChange={e=>setToken(e.target.value)} required disabled={busy||unresolved}/></label>:<div className="grid gap-3 sm:grid-cols-2">
 <label className="space-y-1">API Key<Input type="password" autoComplete="new-password" maxLength={4096} value={apiKey} onChange={e=>setAPIKey(e.target.value)} required disabled={busy||unresolved}/></label>
 <label className="space-y-1">API Secret<Input type="password" autoComplete="new-password" maxLength={4096} value={secret} onChange={e=>setSecret(e.target.value)} required disabled={busy||unresolved}/></label>
 </div>}
 <div className="flex flex-wrap gap-2"><Button type="submit" disabled={busy||refreshing||unresolved}>{binding.configured?"更新凭据":"保存凭据"}</Button>
 {binding.configured?<Button type="button" variant="outline" disabled={busy||refreshing||unresolved} onClick={()=>void submit("disconnect")}>断开并清除本地凭据</Button>:null}</div></form></>}
 {resolved?<p role="status">已核对当前连接状态。</p>:notice?<p role="alert">{notice}</p>:null}
 {unresolved?<div className="flex flex-wrap gap-2"><Button variant="outline" disabled={refreshing} onClick={()=>void check()}>重新读取原操作状态</Button><Button variant="ghost" disabled={refreshing} onClick={()=>{setPending(null);setNotice("已结束本地等待，请核对当前连接后再决定是否操作。")}}>结束等待</Button></div>:null}
 </div>
}
export function PODSupplierCatalog({ownProductsAvailable=false,completionAvailable=false}:Partial<OwnPreparationCapabilities>={}){return <SupplierBoundary>{v=><Explorer v={v} ownProductsAvailable={ownProductsAvailable} completionAvailable={completionAvailable}/>}</SupplierBoundary>}
function Explorer({v,ownProductsAvailable,completionAvailable}:{v:SupplierView}&OwnPreparationCapabilities){
 const {query,apply}=useBindings(v),[provider,setProvider]=useState<SupplierProvider>("printify");
 return <Card className="space-y-4 p-5">
 <div className="flex flex-wrap justify-between gap-2"><div><h2 className="font-semibold">POD 货盘目录</h2><p className="text-sm text-muted-foreground">从 Printify 或 PrintKK 浏览商品及供应商提供的规格，当前仅支持只读目录。</p></div><Button variant="outline" asChild><Link href={settingsPath} prefetch={false}>配置供应商连接</Link></Button></div>
 {query.isPending?<ConsoleState kind="loading" title="正在读取连接"/>:query.error?<><p role="alert">当前实例未配置 POD 目录能力，或连接暂不可读取。</p><Button variant="outline" onClick={()=>void query.refetch()}>重新读取状态</Button></>:query.data?<><ProviderSelect value={provider} onChange={setProvider}/>{query.data.filter(b=>b.provider===provider).map(b=><CatalogChannel key={b.provider+":"+b.accountId+":"+b.revision} v={v} binding={b} apply={apply} refreshing={query.isFetching} refresh={()=>query.refetch()} ownProductsAvailable={ownProductsAvailable} completionAvailable={completionAvailable}/>)}</>:null}
 </Card>
}
function CatalogChannel({v,binding,apply,refreshing,refresh,ownProductsAvailable,completionAvailable}:{v:SupplierView;binding:SupplierBinding;apply:(b:SupplierBinding)=>void;refreshing:boolean;refresh:()=>Promise<unknown>}&OwnPreparationCapabilities){
 const account:SupplierAccount={provider:binding.provider,accountId:binding.accountId,revision:binding.revision};
 const {busy,run}=useScopedAction();
 const [notice,setNotice]=useState(""),[pending,setPending]=useState<Pending|null>(null);
 const [pageGeneration,setPageGeneration]=useState("");
 const [detailGeneration,setDetailGeneration]=useState("");
 const [categoryGeneration,setCategoryGeneration]=useState("");
 const resolved=!!pending&&statusReadback(pending,binding)&&binding.testState!=="checking"&&binding.testState!=="unknown";
 const unresolved=!!pending&&!resolved;
 const [filters,setFilters]=useState<SupplierFilters>(emptyFilters),[observedCategories,setCategories]=useState<SupplierCategory[]>([]);
 const [observedPage,setPage]=useState<SupplierPage|null>(null),[sample,setSample]=useState(false),[observedDetail,setDetail]=useState<SupplierDetail|null>(null),[manufacturer,setManufacturer]=useState("");
 function clearResults(){setPage(null);setDetail(null);setSample(false);setManufacturer("");setCategories([])}
 // Keep observations only for the current verified test generation. A late
 // response from an older proof can never reappear after a new trial.
 const page=pageGeneration===binding.testGeneration?observedPage:null;
 const detail=detailGeneration===binding.testGeneration?observedDetail:null;
 const categories=categoryGeneration===binding.testGeneration?observedCategories:[];
 const handoffKey=detail?JSON.stringify([v.identity,binding.provider,binding.accountId,binding.revision,binding.testGeneration,detail.productId,detail.manufacturerId]):"";
 const activeFilters={...filters,categoryId:categoryGeneration===binding.testGeneration?filters.categoryId:""};
 async function verify(){
  if(!v.canManage||!binding.configured||busy||refreshing||unresolved||binding.testState==="checking")return;
  const operationId=crypto.randomUUID();setNotice("");setPending(null);clearResults();
  await run(signal=>verifySupplier(v.scope,{...account,operationId,testGeneration:binding.testGeneration},signal),r=>{
   setPageGeneration(r.binding.testGeneration);apply(r.binding);setPending(null);setNotice(r.binding.verified?"目录试读成功，可以继续浏览。":r.binding.testState==="checking"?"试读已开始，请读取状态。":"目录试读失败，未启用浏览资格。");
   if(r.page){setPage(r.page);setSample(true)}
  },e=>{
   if(e instanceof MarketAPIError&&e.code==="OUTCOME_UNKNOWN"){setPending({provider:binding.provider,key:operationId,kind:"verify"});void refresh()}
   setNotice(errorText(e));
  });
 }
 async function list(n:number,inputs:SupplierFilters){
  if(!binding.verified||busy||refreshing||unresolved)return;
  setNotice("");setDetail(null);setManufacturer("");setPage(null);setSample(false);
  await run(signal=>listSupplierCatalog(v.scope,account,n,inputs,signal),p=>{setPageGeneration(binding.testGeneration);setPage(p)},e=>setNotice(errorText(e)));
 }
 async function product(id:string,factory=""){
  if(!binding.verified||busy||refreshing||unresolved)return;
  setNotice("");setDetail(null);
  await run(signal=>readSupplierDetail(v.scope,account,id,factory,signal),d=>{setDetailGeneration(binding.testGeneration);setDetail(d);setManufacturer(d.manufacturerId)},e=>setNotice(errorText(e)));
 }
 async function category(){
  if(!binding.verified||binding.provider!=="printkk"||!filters.productType||busy||refreshing||unresolved)return;
  const type=filters.productType;setNotice("");setCategories([]);
  await run(signal=>readSupplierCategories(v.scope,account,type,signal),d=>{setCategoryGeneration(binding.testGeneration);setCategories(d.items)},e=>setNotice(errorText(e)));
 }
 const disabled=busy||refreshing||unresolved;
 const showResults=binding.verified&&!refreshing&&!unresolved;
 const flattened=(items:SupplierCategory[],depth=0):{id:string;name:string}[]=>items.flatMap(item=>[{id:item.id,name:"　".repeat(depth)+item.name},...flattened(item.children,depth+1)]);
 return <div className="space-y-4">
 <BindingStatus binding={binding}/>
 {!binding.configured?<p>请先保存此供应商的 API 凭据。</p>:null}
 {binding.configured&&v.canManage?<div className="flex flex-wrap items-center gap-2"><Button type="button" variant={binding.verified?"outline":"default"} disabled={disabled||binding.testState==="checking"} onClick={()=>void verify()}>{binding.verified?"重新试读目录":"试读目录"}</Button>{binding.testState==="checking"||binding.testState==="unknown"?<Button variant="outline" disabled={refreshing} onClick={()=>void refresh()}>读取试读状态</Button>:null}</div>:null}
 {binding.configured&&!binding.verified&&!v.canManage?<p>请企业账号管理员先完成一次目录试读。</p>:null}
 {resolved?<p role="status">{binding.verified?"已核对，目录试读成功。":"已核对，目录试读失败。"}</p>:notice?<p role="alert">{notice}</p>:null}
 {unresolved?<div className="flex flex-wrap gap-2"><Button variant="outline" disabled={refreshing} onClick={()=>void refresh()}>重新读取原试读状态</Button><Button variant="ghost" disabled={refreshing||binding.testState==="checking"} onClick={()=>{setPending(null);setNotice("已结束本地等待，请核对当前状态。")}}>结束等待</Button></div>:null}
 {showResults?<><form className="space-y-3" onSubmit={e=>{e.preventDefault();void list(1,activeFilters)}}>
 <div className="flex flex-wrap items-end gap-2"><label className="flex-1 min-w-40 space-y-1">商品名称<Input aria-label="搜索商品名称" value={filters.keyword} maxLength={200} onChange={e=>setFilters({...filters,keyword:e.target.value})} disabled={disabled}/></label>
 {binding.provider==="printkk"?<><label className="space-y-1">商品类型<Select aria-label="商品类型" value={filters.productType} disabled={disabled} onChange={e=>{setFilters({...filters,productType:e.target.value as SupplierFilters["productType"],categoryId:""});setCategories([])}}><option value="">全部类型</option><option value="template">定制商品</option><option value="brand">品牌商品</option></Select></label>
 <Button type="button" variant="outline" disabled={disabled||!filters.productType} onClick={()=>void category()}>读取分类</Button>
 {categories.length?<label>分类<Select aria-label="商品分类" value={activeFilters.categoryId} disabled={disabled} onChange={e=>setFilters({...filters,categoryId:e.target.value})}><option value="">全部分类</option>{flattened(categories).map(c=><option key={c.id} value={c.id}>{c.name}</option>)}</Select></label>:null}</>:null}
 <Button type="submit" disabled={disabled}>查询货盘</Button></div></form>
 {busy?<p role="status">正在读取供应商目录…</p>:null}
 {page?<><p className="text-sm text-muted-foreground">{sample?"本次试读样例":`第 ${page.page} 页，共 ${page.total} 项`}</p>
 {page.items.length?<div className="grid gap-2 sm:grid-cols-2">{page.items.map(p=><Card key={p.id} className="space-y-2 p-3"><h3 className="font-medium">{p.name}</h3><p className="text-sm text-muted-foreground">{p.brand||p.categoryName||"供应商目录商品"} · 商品编号 {p.id}</p><Button variant="outline" disabled={disabled} onClick={()=>void product(p.id)}>查看详情</Button></Card>)}</div>:<ConsoleState kind="empty" title="没有符合条件的商品"/>}
 {!sample?<div className="flex gap-2"><Button variant="outline" disabled={disabled||page.page<=1} onClick={()=>void list(page.page-1,{keyword:page.keyword,categoryId:page.categoryId,productType:page.productType})}>上一页</Button><Button variant="outline" disabled={disabled||page.page*page.size>=page.total} onClick={()=>void list(page.page+1,{keyword:page.keyword,categoryId:page.categoryId,productType:page.productType})}>下一页</Button></div>:null}</>:null}
 {detail?<Card className="space-y-3 p-4"><h3 className="font-semibold">{detail.product.name}</h3>{detail.product.description?<p className="whitespace-pre-wrap break-words text-sm">{detail.product.description}</p>:null}
 {detail.manufacturers.length?<div className="flex flex-wrap items-end gap-2"><label className="flex-1 space-y-1">印刷工厂<Select aria-label="印刷工厂" value={manufacturer} disabled={disabled} onChange={e=>setManufacturer(e.target.value)}><option value="">请选择工厂</option>{detail.manufacturers.map(m=><option key={m.id} value={m.id}>{m.name}{m.country?" · "+m.country:""}</option>)}</Select></label><Button disabled={!manufacturer||disabled} onClick={()=>void product(detail.productId,manufacturer)}>查看该工厂款式</Button></div>:null}
 {detail.variantFilter==="available_subset"?<p className="text-sm text-muted-foreground">显示供应商当前返回的可用款式子集，不代表库存数量或可下单承诺。</p>:null}
 {manufacturer===detail.manufacturerId?<PODCatalogHandoff key={handoffKey} scope={v.scope} authorizationKey={handoffKey} detail={detail} disabled={disabled} ownProductsAvailable={ownProductsAvailable} completionAvailable={completionAvailable}/>:null}
 {detail.variants.length?<div className="space-y-2"><h4>供应商规格</h4>{detail.variants.map(item=><div key={item.id} className="rounded-md border p-3 text-sm"><p className="font-medium">{item.name}</p><p className="text-muted-foreground">供应商规格编号 {item.id}</p><p>{item.options.map(o=>o.name==="color"?"颜色："+o.value:o.name==="size"?"尺码："+o.value:o.name+"："+o.value).join(" · ")}</p>
 {item.originalPrice?<p>供应商原始价格：{item.originalPrice.amount}{item.originalPrice.currency?" "+item.originalPrice.currency:"（币种未提供）"}，不是报价。</p>:null}
 {item.placements.map((p,i)=><p key={i}>{p.position||p.name} {p.decorationMethod} {p.geometry?`${p.geometry.width} × ${p.geometry.height} px`:"尺寸未提供"}</p>)}</div>)}</div>:<p className="text-sm text-muted-foreground">尚未读取到规格。</p>}
 {detail.printGroups.length?<div><h4>商品级印刷区域</h4>{detail.printGroups.map((g,i)=><p key={i} className="text-sm">{g.whole?"整幅印刷":"分片印刷"}：{g.areas.map(a=>a.name).join("、")}</p>)}<p className="text-sm text-muted-foreground">供应商未提供规格与印刷区域的对应关系或尺寸。</p></div>:null}
 <p className="text-sm text-muted-foreground">仅为供应商目录资料。不能直接导入为自有商品、下单或刊登。</p></Card>:null}
 </>:null}
 </div>
}
