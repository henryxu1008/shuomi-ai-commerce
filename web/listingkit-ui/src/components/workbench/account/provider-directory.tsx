"use client";

import {useEffect,useEffectEvent,useId,useRef,useState,type RefObject} from "react";
import {ArrowUpRight,Check,RefreshCw,Search} from "lucide-react";
import {Button} from "@/components/ui/button";
import type {ProviderResult} from "@/lib/contracts/channel-credentials";
import {bailianDirectoryMaxPage,platformTextDirectoryReply,type PlatformTextDirectory} from "@/lib/contracts/platform-model-channels";
import {formatCurrencyMicros} from "@/lib/contracts/model-route-pricing";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {abilityLabels,formatImageTokenRates,formatPresetImagePrice} from "@/lib/contracts/model-abilities";
import {officialOpenAIModelServices,publicOpenAIServiceLabels} from "@/lib/contracts/official-openai-services";
import type {ProviderServices} from "@/lib/contracts/provider-services";
import {AccountDialog} from "./account-dialog";
import {categoryLabel,matchesCategory,modelCategories} from "./model-category";
import styles from "./provider-directory.module.css";

const serviceLabels={...publicOpenAIServiceLabels,...abilityLabels};
type Service=keyof typeof serviceLabels;
export type EnrolledModel={name:string;state:string;ready?:boolean};

// Only an explicit selection action or a confirmed Key save may
// request a read. Rendering or revisiting the panel alone never requests one.
export function useDirectoryRequest(consume:(()=>void)|undefined,load:()=>void){
 const requested=!!consume;
 const run=useEffectEvent(()=>{if(consume){consume();load()}});
 useEffect(()=>{
  if(!requested)return;
  const timer=window.setTimeout(()=>run(),0);
  return ()=>window.clearTimeout(timer);
 },[requested]);
}

export function ServiceSummary({profile}:{profile:ProviderServices}){
 return <section className={styles.services} aria-label="提供方服务类型">
  <div className={styles.heading}>
   <strong>{profile.name} 提供的服务</strong>
   <a href={profile.source} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">
    官方说明<ArrowUpRight aria-hidden size={14}/>
   </a>
  </div>
  <div className={styles.chips}>{profile.types.map(type=><span key={type}>{type}</span>)}</div>
 </section>;
}

type Props={
 trigger:RefObject<HTMLButtonElement|null>;profile:ProviderServices;account:string;registered:EnrolledModel[];supported?:string;
 busy:boolean;message:string;error:string;result?:ProviderResult;
 onClose:()=>void;onRefresh?:(()=>void);onChooseModel?:(model:string)=>void;
};

export function ProviderDirectoryDialog({trigger,profile,account,registered,supported,busy,message,error,result,onRefresh,onClose,onChooseModel}:Props){
 return <AccountDialog returnFocusRef={trigger} title="型号与服务" className={styles.dialog} onClose={onClose}>
  <ServiceSummary profile={profile}/>
  <section className={styles.account} aria-label="当前账号">
   <div className={styles.heading}>
    <div><strong>{account}</strong>
     <p>当前账号{result?" · "+new Date(result.checkedAt).toLocaleString("zh-CN"):""}</p>
    </div>
    {onRefresh&&<Button variant="outline" size="sm" type="button" disabled={busy} onClick={onRefresh}>
     <RefreshCw size={14} aria-hidden className={busy?styles.spin:undefined}/>{busy?"读取中…":"刷新型号"}
    </Button>}
   </div>
   {error?<p className={styles.error} role="alert">{error}</p>:<p role="status">{message}</p>}
   {result?.models?.length?<DirectoryRows models={result.models} registered={registered} supported={supported} onChooseModel={onChooseModel}/>:null}
  </section>
 </AccountDialog>;
}

const directoryStatus:Record<PlatformTextDirectory["status"],string>={
 listed:"已读取型号。",partial:"仅获取到部分型号或公开参考价。",empty:"目录中没有可添加的型号。",
 "permission-denied":"当前账号无权读取型号目录，请核对权限。","invalid-key":"服务商未接受密钥，请核对后更换。",
 unavailable:"暂时无法读取型号和参考价，请重试。","rate-limited":"查询过于频繁，请稍后重试。",
 unsupported:"当前渠道暂不支持查询型号目录。",stale:"账号已变更，请刷新后重试。",
};
type CatalogView=PlatformTextDirectory&{openAI:boolean};
export function PlatformTextDirectoryPicker({scope,member,connectionId,revision,registered,selected,onChooseModel,disabled,consumeDirectoryRequest,onDirectoryChange,paged,openAI,owner,ability}:{
 owner?:"enterprise"|"platform";
 ability?:"commerce-action-v1"|"commerce-action-v2";
 scope:ModelRouteScope;member:string;connectionId:string;revision:string;registered:EnrolledModel[];selected:ReadonlySet<string>;
 disabled:boolean;paged:boolean;openAI:boolean;onChooseModel?:(model:string)=>void;consumeDirectoryRequest?:()=>void;
 onDirectoryChange?:(state:"loading"|"loaded"|"failed")=>void;
}){
 const active=useRef<AbortController|null>(null);
 const [catalog,setCatalog]=useState<PlatformTextDirectory>();
 const [loading,setLoading]=useState(false);
 const [failure,setFailure]=useState("");
 useEffect(()=>()=>active.current?.abort(),[]);
 useDirectoryRequest(consumeDirectoryRequest,()=>void load());
 async function load(page=paged?1:undefined){
  if(disabled||active.current)return;
  const controller=new AbortController();active.current=controller;
  setLoading(true);setFailure("");setCatalog(undefined);onDirectoryChange?.("loading");
  try{
   const path=(owner==="enterprise"?"/managed-channels/":"/platform-channels/")+connectionId+"/text-directory";
   const reply=await modelRouteRequest(scope,path,platformTextDirectoryReply,{
    method:"POST",headers:{"Content-Type":"application/json"},signal:controller.signal,
    body:JSON.stringify({expectedMemberId:member,expectedRevision:revision,page,ability}),
   });
   if(controller.signal.aborted)return;
   if(reply.actorId!==scope.userId||reply.organizationId!==scope.organizationId||reply.memberId!==member||
    reply.connectionId!==connectionId||reply.expectedRevision!==revision||reply.result.page!==page)throw new ModelRouteError("CONFLICT",409);
   setCatalog(reply.result);onDirectoryChange?.(reply.result.models.length||reply.result.status==="empty"?"loaded":"failed");
  }catch(error){
   if(controller.signal.aborted)return;
   const code=error instanceof ModelRouteError?error.status:0;
   setFailure(code===403?directoryStatus["permission-denied"]:code===409||code===404?directoryStatus.stale:directoryStatus.unavailable);
   onDirectoryChange?.("failed");
  }finally{
   if(!controller.signal.aborted)setLoading(false);
   active.current=null;
  }
 }
 const failed=!!catalog&&!catalog.models.length&&catalog.status!=="empty";
 const message=!catalog?"正在读取型号与公开参考价…":(catalog.public?"含公开目录型号，能否使用以测试为准。":"")+
  (catalog.status==="empty"&&paged?"本页没有可添加的型号。":directoryStatus[catalog.status])+(catalog.truncated?"仅显示部分型号。":"");
 const page=catalog?.page??1;
 return <>
  <ProviderDirectoryPicker busy={loading} disabled={disabled} attempted message={message} error={failed?message:failure}
   result={catalog?{models:catalog.models.map(m=>m.model)}:undefined} catalog={catalog&&{...catalog,openAI}} onLoad={()=>void load(catalog?.page)}
   registered={registered} selected={selected} onChooseModel={disabled?undefined:onChooseModel}/>
  {paged&&(page>1||catalog?.hasMore)&&<div className={styles.heading}>
   <Button type="button" size="sm" variant="outline" disabled={disabled||loading||page<=1} onClick={()=>void load(page-1)}>上一页</Button>
   <span>第 {page} 页</span>
   <Button type="button" size="sm" variant="outline" disabled={disabled||loading||!catalog?.hasMore||page>=bailianDirectoryMaxPage} onClick={()=>void load(page+1)}>下一页</Button>
  </div>}
  {catalog?.hasMore&&page>=bailianDirectoryMaxPage&&<p>已达到目录读取上限，暂时只能选择前面的型号。</p>}
 </>;
}

export function ProviderDirectoryPicker({busy,attempted,availabilityHint,message,error,result,onLoad,registered,selected,onChooseModel,catalog,disabled}:{
 busy:boolean;attempted:boolean;availabilityHint?:string;message:string;error:string;result?:Pick<ProviderResult,"models">;
 catalog?:CatalogView;disabled?:boolean;
 onLoad:()=>void;registered:EnrolledModel[];selected?:ReadonlySet<string>;onChooseModel?:(model:string)=>void;
}){
 const status=useId();
 return <section className={styles.picker} aria-label="从提供方选型号">
  <div className={styles.heading}>
   <strong>从提供方选型号</strong>
   <Button type="button" variant="outline" size="sm" aria-describedby={status} disabled={busy||disabled||!!availabilityHint} onClick={onLoad}>
    <RefreshCw size={14} aria-hidden className={busy?styles.spin:undefined}/>{busy?"正在加载…":"从提供方加载"}
   </Button>
  </div>
  <p id={status} className={error?styles.error:undefined} role={error?"alert":"status"}>
   {error||(attempted?message:availabilityHint??"从目录选择型号，确认后再添加。")}
  </p>
  {!!result?.models?.length&&<DirectoryRows models={result.models} catalog={catalog} registered={registered} selected={selected} onChooseModel={onChooseModel}/>}
 </section>;
}

function DirectoryRows({models,registered,supported,selected,onChooseModel,catalog}:{
 catalog?:CatalogView;
 models:string[];registered:EnrolledModel[];supported?:string;selected?:ReadonlySet<string>;onChooseModel?:(model:string)=>void;
}){
 const [search,setSearch]=useState("");
 const [filter,setFilter]=useState("");
 const [enrolledOnly,setEnrolledOnly]=useState(false);
 const [pageIndex,setPageIndex]=useState(0);
 const enrolled=new Map(registered.map(entry=>[entry.name,entry]));
 const priority=(name:string)=>enrolled.has(name)?0:name===supported?1:2;
 const indexed=new Map(catalog?.models.map(m=>[m.model,m]));
 const unknownLabel=catalog?categoryLabel("unknown"):"类型未确认";
 const label=(type:Service)=>catalog&&type==="text"?categoryLabel(type):serviceLabels[type];
 const selectedAbility=modelCategories([filter])[0];
 const showTextRate=!selectedAbility||selectedAbility==="text"||selectedAbility==="vision";
 const showImageRate=!selectedAbility||selectedAbility==="generation"||selectedAbility==="editing";
 const rows=models.map(name=>{
  const item=indexed.get(name);
  // The older public directory also describes audio and other non-model services.
  // Only a structured ability list classifies a registered directory entry.
  const documented=!catalog||catalog.openAI&&!item?.abilities?officialOpenAIModelServices(name):[];
  const types:readonly Service[]=catalog?modelCategories(item?.abilities):documented;
  const supported=item?.abilities?item.abilities.length>0:!documented.length||documented.includes("text");
  return {name,types,record:enrolled.get(name),supported,rate:showTextRate?item?.rate:undefined,
   imageMicros:showImageRate?item?.imageMicros:undefined,imageTokens:showImageRate?item?.imageTokens:undefined,
   imagePrices:item?.imagePrices?.filter(price=>!selectedAbility||price.ability===selectedAbility)};
 })
  .sort((a,b)=>priority(a.name)-priority(b.name));
 const count=rows.filter(row=>row.record).length;
 const needle=search.trim().toLowerCase();
 const matches=rows.filter(({name,types,record})=>
  (!enrolledOnly||record)&&name.toLowerCase().includes(needle)&&
  (!filter||(selectedAbility?matchesCategory(types,selectedAbility):filter==="unknown"?!types.length:types.some(type=>type===filter))));
 const pageSize=catalog?100:models.length||1;
 const page=Math.min(pageIndex,Math.max(0,Math.ceil(matches.length/pageSize)-1));
 const shown=matches.slice(page*pageSize,(page+1)*pageSize);
 const clear=()=>{setSearch("");setFilter("");setEnrolledOnly(false);setPageIndex(0)};
 return <>
  <div className={styles.controls}>
   <label className={styles.search}>
    <Search size={16} aria-hidden/>
    <input type="search" placeholder="搜索型号" aria-label="搜索型号" maxLength={128} value={search} onChange={e=>{setSearch(e.currentTarget.value);setPageIndex(0)}}/>
   </label>
   <select aria-label="筛选服务类型" value={filter} onChange={e=>{setFilter(e.currentTarget.value);setPageIndex(0)}}>
    <option value="">全部服务类型</option>
    {(Object.keys(serviceLabels) as Service[]).filter(type=>rows.some(row=>row.types.includes(type))).map(type=>
     <option key={type} value={type}>{label(type)}</option>)}
    {rows.some(row=>row.types.length===0)&&<option value="unknown">{unknownLabel}</option>}
   </select>
  </div>
  <div className={styles.summary}>
   <span aria-live="polite">{matches.length===models.length?"匹配 "+models.length+" 个公开型号":"显示 "+matches.length+" / "+models.length+" 个型号"}</span>
   {count>0?<button type="button" aria-pressed={enrolledOnly} onClick={()=>{setEnrolledOnly(!enrolledOnly);setPageIndex(0)}}>
    {enrolledOnly&&<Check size={14} aria-hidden/>}仅看已登记（{count}）
   </button>:<span>本次目录中暂无已登记型号</span>}
  </div>
  {matches.length?<ul className={styles.rows} aria-label="账号可见的公开型号" tabIndex={0} key={JSON.stringify([filter,search,enrolledOnly,page])}>
   {shown.map(({name,types,record,rate,imageMicros,imageTokens,imagePrices,supported})=><li key={name}>
    <div><strong>{name}</strong><div className={styles.types}>
     {types.length?types.map(type=><span key={type}>{label(type)}</span>):<span>{unknownLabel}</span>}
     {imageMicros&&<small>¥{formatCurrencyMicros(imageMicros)} / 张</small>}
     {imageTokens&&<small>{formatImageTokenRates(imageTokens)}</small>}
     {imagePrices?.map(price=><small key={price.ability}>{abilityLabels[price.ability]} · {formatPresetImagePrice(price)}</small>)}
     {catalog&&(rate||!imageMicros&&!imageTokens&&!imagePrices?.length)&&<small>{rate?rate.currency+" / 百万 token · 输入 "+formatCurrencyMicros(rate.inputText)+" · 输出 "+formatCurrencyMicros(rate.outputText)+
      (rate.cachedInputText!==undefined?" · 缓存输入 "+formatCurrencyMicros(rate.cachedInputText):""):"暂无公开参考价，测试前会重新查价"}</small>}
    </div></div>
    <span className={styles.state} data-ready={!!record?.ready} data-enrolled={!!record}>
     {record?.ready&&<Check size={13} aria-hidden/>}
     {record?.state??(selected?.has(name)?<><Check size={13} aria-hidden/>已选</>:
      onChooseModel?!supported?"暂不支持添加":<Button type="button" variant="ghost" size="sm" aria-label={"选择型号 "+name} onClick={()=>onChooseModel(name)}>选择型号</Button>:"未登记")}
    </span>
   </li>)}
  </ul>:<div className={styles.empty}>
   <span>没有符合筛选条件的型号。</span>
   <Button type="button" variant="outline" size="sm" onClick={clear}>清空筛选</Button>
  </div>}
  {matches.length>pageSize&&<div className={styles.heading}>
   <Button type="button" size="sm" variant="outline" disabled={page===0} onClick={()=>setPageIndex(page-1)}>上一页</Button>
   <span>第 {page+1} / {Math.ceil(matches.length/pageSize)} 页</span>
   <Button type="button" size="sm" variant="outline" disabled={(page+1)*pageSize>=matches.length} onClick={()=>setPageIndex(page+1)}>下一页</Button>
  </div>}
 </>;
}
