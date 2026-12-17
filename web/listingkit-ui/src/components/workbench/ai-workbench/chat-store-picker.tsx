"use client";

import {useEffect,useRef,useState} from "react";
import {useInfiniteQuery} from "@tanstack/react-query";
import Link from "next/link";
import {Check,Store,X} from "lucide-react";
import {Input} from "@/components/ui/input";
import {Select} from "@/components/ui/select";
import {Button} from "@/components/ui/button";
import {AccountDialog} from "@/components/workbench/account/account-dialog";
import styles from "./chat-store-picker.module.css";
import {getStoreConnection} from "@/lib/api/store-connection";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {aiStoreChoice} from "@/lib/contracts/ai-workbench";
import type {z} from "zod";

export type ChatStoreChoice = z.infer<typeof aiStoreChoice>;
export function chatStoreChoiceKey(scope:AIScope, context:string) {return `ai-workbench:store-choice:${JSON.stringify([scope.userId,scope.organizationId,context])}`;}
const filterLabels={platform:"平台",site:"站点",type:"店铺类型"};
const emptyFilters={platform:"",site:"",type:"",search:""};
const filterKeys=Object.keys(filterLabels) as (keyof typeof filterLabels)[];
const platforms={shein:"SHEIN",temu:"Temu",tiktokshop:"TikTok Shop",walmart:"Walmart",shopify:"Shopify"};
const modes={fully_managed:"全托管",semi_managed:"半托管",local:"本土店"};
function storeDetails(c:Awaited<ReturnType<typeof getStoreConnection>>) {
 const market=c.platform==="walmart"?c.walmart?.market:c.platform==="tiktokshop"?c.tiktok?.market:undefined;
 return {shopifyApprovedAt:c.platform==="shopify"?c.observedAt:undefined,platform:platforms[c.platform]??"",site:market==="US"?"美国":"",type:c.mode?modes[c.mode]:c.tiktok?.sellerType==="CROSS_BORDER"?"跨境店":""};
}
export type ChatStoreState={choice:ChatStoreChoice|undefined; ready:boolean;name?:string;shopify?:true};

export async function verifyChatStoreChoice(scope:AIScope,choice:Extract<ChatStoreChoice,{kind:"store"}>,signal:AbortSignal) {
  const identity={expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId};
  const query=new URLSearchParams({kind:"store",storeId:choice.storeId});
  const [scopes,connection]=await Promise.all([requestAIWorkbench({route:"scope-options",method:"GET",path:`chat/conversations/scopes?${query}`,scope,signal}),getStoreConnection(identity,choice.storeId,signal)]);
  const item=scopes.options.length===1&&!scopes.incomplete?scopes.options[0]:undefined;
  if(!item||item.scope.kind!=="store"||item.scope.storeId!==choice.storeId||item.confirmation!==choice.scopeConfirmation||connection.connectionStatus!=="connected"||connection.version!==choice.connectionVersion||!connection.observedAt||connection.credentialExpiresAt&&Date.parse(connection.credentialExpiresAt)<=Date.now())throw new Error("unavailable");
  return {name:item.storeName||"已连接店铺",...(connection.platform==="shopify"?{shopify:true as const}:{})};
 }

export function ChatStorePicker({scope,authorizationKey,context,disabled,baseStoreName,onChange,onUserChange,onListing,overview}:{onListing?:()=>void;overview?:{label:string;disabled:boolean;onSelect:()=>void};scope:AIScope;authorizationKey:string;context:string;disabled:boolean;baseStoreName?:string;onChange:(value:ChatStoreState)=>void;onUserChange?:()=>void}) {
 const [open,setOpen]=useState(false),[value,setValue]=useState<ChatStoreChoice>(),[name,setName]=useState(""),[error,setError]=useState("");
 const [filters,setFilters]=useState(emptyFilters);
 const [pending,setPending]=useState<ChatStoreChoice>();
 const key=chatStoreChoiceKey(scope,context), generation=useRef(0),callback=useRef(onChange);
 useEffect(()=>{callback.current=onChange},[onChange]);
 const identity={expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId};
 useEffect(()=>{
  const current=++generation.current,controller=new AbortController();
  // Clear the previous identity before restoring browser storage so a stale choice cannot be used.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  setOpen(false);setPending(undefined);setFilters(emptyFilters);setValue(undefined);setName("");setError("");callback.current({choice:undefined,ready:false});
  try {
   const raw=sessionStorage.getItem(key);
   if(raw===null){callback.current({choice:undefined,ready:true});return ()=>controller.abort();}
   const result=aiStoreChoice.safeParse(JSON.parse(raw));
   if(!result.success)throw new Error("invalid");
   setValue(result.data);
   if(result.data.kind==="none"){callback.current({choice:result.data,ready:true});return ()=>controller.abort();}
   void verifyChatStoreChoice(scope,result.data,controller.signal).then(info=>{if(current!==generation.current||controller.signal.aborted)return;setName(info.name);callback.current({choice:result.data,ready:true,...info});}).catch(()=>{if(current!==generation.current||controller.signal.aborted)return;setName("");setError("所选店铺暂不可用，请重新选择。");callback.current({choice:undefined,ready:false});});
  } catch {setError("无法读取店铺选择，请检查浏览器存储。");callback.current({choice:undefined,ready:false});}
  return ()=>{generation.current++;controller.abort();};
 // Scope identifiers and authorizationKey form the complete identity boundary.
 // eslint-disable-next-line react-hooks/exhaustive-deps
 },[key,authorizationKey]);
 useEffect(()=>{
  if(value?.kind!=="store")return;
  let controller:AbortController|undefined;
  const refresh=()=>{
   if(document.visibilityState==="hidden")return;
   controller?.abort();controller=new AbortController();const current=++generation.current,signal=controller.signal;
   setName("");callback.current({choice:undefined,ready:false});
   void verifyChatStoreChoice(scope,value,signal).then(info=>{if(current!==generation.current||signal.aborted)return;setName(info.name);setError("");callback.current({choice:value,ready:true,...info});}).catch(()=>{if(current!==generation.current||signal.aborted)return;setError("所选店铺暂不可用，请重新选择。");callback.current({choice:undefined,ready:false});});
  };
  window.addEventListener("focus",refresh);document.addEventListener("visibilitychange",refresh);
  return ()=>{controller?.abort();window.removeEventListener("focus",refresh);document.removeEventListener("visibilitychange",refresh);};
 // Recheck when returning to the page without querying a platform.
 // eslint-disable-next-line react-hooks/exhaustive-deps
 },[key,authorizationKey,value]);
 const rows=useInfiniteQuery({queryKey:["chat-store-choices",scope.userId,scope.organizationId,authorizationKey],enabled:open,initialPageParam:"",retry:false,gcTime:0,
  queryFn:async({signal,pageParam})=>{
   const params=new URLSearchParams({kind:"store",...(pageParam?{after:pageParam}:{})});
   const page=await requestAIWorkbench({route:"scope-options",method:"GET",path:`chat/conversations/scopes?${params}`,scope,signal});
   const checks=await Promise.allSettled(page.options.map(async option=>{
    if(option.scope.kind!=="store"||!option.scope.storeId)throw new Error("invalid");
    const c=await getStoreConnection(identity,option.scope.storeId,signal);
    if(c.platform==="shopify"&&c.state==="bound"&&c.connectionStatus==="connected"&&(!c.version||!c.observedAt))return "listingOnly" as const;
    return c.connectionStatus==="connected"&&c.version>0&&!!c.observedAt&&(!c.credentialExpiresAt||Date.parse(c.credentialExpiresAt)>Date.now())?{option,version:c.version,...storeDetails(c)}:null;
   }));
   return {items:checks.flatMap(result=>result.status==="fulfilled"&&result.value&&result.value!=="listingOnly"?[result.value]:[]),shopifyPending:checks.some(r=>r.status==="fulfilled"&&r.value==="listingOnly"),incomplete:page.incomplete||checks.some(result=>result.status==="rejected"),next:page.next};
  },getNextPageParam:page=>page.next||undefined});
 function save(choice:ChatStoreChoice,label:string) {
  try {sessionStorage.setItem(key,JSON.stringify(choice));generation.current++;setValue(choice);setName(label);setError("");callback.current({choice,ready:true,...(label?{name:label}:{}),...(choice.kind==="store" && selected?.shopifyApprovedAt?{shopify:true}:{})});onUserChange?.();setOpen(false);}
  catch {setError("无法保存店铺选择，请检查浏览器存储。");callback.current({choice:undefined,ready:false});}
 }
 const visible=!rows.isFetching&&!rows.isError?rows.data?.pages.flatMap(page=>page.items):undefined;
 const list=visible??[];
 const shopifyPending=visible&&rows.data?.pages.some(page=>page.shopifyPending);
 const matches=list.filter(row=>filterKeys.every(key=>!filters[key]||filters[key]===row[key])&&
   [row.option.storeName,row.platform,row.site,row.type].join(" ").toLowerCase().includes(filters.search.trim().toLowerCase()));
 const selected=pending?.kind==="store"?matches.find(row=>row.option.scope.storeId===pending.storeId&&row.option.confirmation===pending.scopeConfirmation&&row.version===pending.connectionVersion):undefined;
 const chosen=value?.kind==="store"||!value&&!!baseStoreName;
 return <div className={styles.choice}>
  <Button type="button" variant="outline" disabled={disabled} onClick={()=>{setFilters(emptyFilters);setPending(value);setOpen(true)}} aria-haspopup="dialog" aria-expanded={open}><Store aria-hidden size={16}/><span className="truncate">{value?.kind==="store"?(name||"店铺待确认"):!value&&baseStoreName?baseStoreName:"选择店铺"}</span></Button>
  {chosen?<Button type="button" aria-label="取消选择" title="取消选择" variant="ghost" size="icon" disabled={disabled} onClick={()=>save({kind:"none"},"")}><X size={16} aria-hidden/></Button>:null}
  {error?<p role="status">{error}</p>:null}
  {open?<AccountDialog title="选择店铺" drawer className={styles.drawer} onClose={()=>setOpen(false)}><div className={styles.content}><p className={styles.intro}>选择一家已连接的店铺，确认后用于本次对话。</p>
   {(onListing||overview)&&<div className="flex flex-wrap gap-2">
    {onListing&&<Button type="button" variant="outline" disabled={disabled} onClick={()=>{setOpen(false);onListing()}}>前往商品刊登</Button>}
    {overview&&<Button type="button" variant="outline" disabled={disabled||overview.disabled} onClick={()=>{setOpen(false);overview.onSelect()}}>{overview.label}</Button>}
   </div>}
   {shopifyPending&&<div className="grid gap-2 rounded-lg bg-muted p-3 text-sm">
    <p role="status">Shopify 已授权，当前对话还无法核实店铺连接。{onListing&&"刊登商品时，可在「商品刊登」中单独选择目标店铺。"}</p>
   </div>}
   {(!shopifyPending||list.length>0)&&<>
   <div className={styles.filters}>{filterKeys.map(key=>{
    const options=[...new Set(list.map(row=>row[key]).filter(Boolean))];
    if(!options.length&&!filters[key])return null;
    return <Select key={key} aria-label={filterLabels[key]} value={filters[key]} onChange={e=>setFilters({...filters,[key]:e.target.value})}>
     <option value="">全部{filterLabels[key]}</option>{options.map(item=><option key={item}>{item}</option>)}
    </Select>;
   })}</div>
   <Input type="search" aria-label="搜索店铺" placeholder="搜索店铺名称、平台、站点或类型" value={filters.search} onChange={event=>setFilters({...filters,search:event.target.value})}/>
   <div className={styles.bar}><span role="status">{rows.hasNextPage?"已加载 "+list.length+" 家，":""}匹配 {matches.length} 家</span>
    <Button type="button" variant="ghost" size="sm" onClick={()=>setFilters(emptyFilters)}>重置筛选</Button></div></>}
   {rows.isPending||rows.isFetching?<p role="status">正在读取店铺…</p>:rows.isError?<p role="status">无法读取店铺，请重试。</p>:visible?.length===0&&!shopifyPending?<p>{rows.data?.pages.some(page=>page.incomplete)?"暂未找到可选择的店铺。":"当前没有可选择的已连接店铺。"}</p>:null}
   {rows.data?.pages.some(page=>page.incomplete)?<p role="status">部分店铺暂无法确认连接状态。</p>:null}
   {!!list.length&&!matches.length&&<p>没有匹配的店铺，请更换筛选条件{rows.hasNextPage?"或加载更多":""}。</p>}
   {matches.map(row=>{
    const label=row.option.storeName||"已连接店铺";
    return <Button className={styles.store} key={row.option.scope.storeId} type="button" variant="ghost"
     disabled={disabled} aria-label={label} aria-pressed={selected===row}
     onClick={()=>setPending({kind:"store",storeId:row.option.scope.storeId!,scopeConfirmation:row.option.confirmation,connectionVersion:row.version})}>
      <span className="grid gap-1 text-left"><strong>{label}</strong><small>{[row.platform,row.site,row.type].filter(Boolean).join(" · ")}</small>
       {row.shopifyApprovedAt&&<small>上次授权确认时间 <time dateTime={row.shopifyApprovedAt}>{new Date(row.shopifyApprovedAt).toLocaleString("zh-CN")}</time></small>}
      </span>
      {selected===row&&<Check aria-hidden size={16}/>}
    </Button>;
   })}
   {rows.isError?<Button type="button" variant="outline" onClick={()=>void rows.refetch()}>重新读取</Button>:null}
   {rows.hasNextPage?<Button type="button" variant="outline" disabled={rows.isFetching} onClick={()=>void rows.fetchNextPage()}>加载更多</Button>:null}
   <Button asChild variant="outline"><Link href="/workbench/stores">连接新店铺</Link></Button>
   <div className={styles.connect}>
    {error&&<p role="alert">{error}</p>}
    <p className="truncate">{selected?"已选 1 家 · "+(selected.option.storeName||"已连接店铺"):"尚未选择店铺"}</p>
    <div className={styles.bar}>
     <Button type="button" variant="ghost" onClick={()=>setOpen(false)}>取消</Button>
     <Button type="button" disabled={disabled||!selected} onClick={()=>{if(selected&&pending)save(pending,selected.option.storeName||"已连接店铺")}}>确认关联</Button>
    </div>
   </div>
  </div></AccountDialog>:null}
 </div>;
}
