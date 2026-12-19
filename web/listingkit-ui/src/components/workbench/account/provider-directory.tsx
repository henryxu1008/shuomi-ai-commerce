"use client";

import {useEffect,useEffectEvent,useId,useState,type RefObject} from "react";
import {ArrowUpRight,Check,RefreshCw,Search} from "lucide-react";
import {Button} from "@/components/ui/button";
import type {ProviderResult} from "@/lib/contracts/channel-credentials";
import {documentedOpenAIServiceTypes,officialOpenAIModelServices,publicOpenAIServiceLabels} from "@/lib/contracts/official-openai-services";
import type {ProviderServices} from "@/lib/contracts/provider-services";
import {AccountDialog} from "./account-dialog";
import styles from "./provider-directory.module.css";

export type EnrolledModel={name:string;state:string;ready?:boolean};

// The add button requests a single read. A directory panel mounted for any
// other reason (including preselected models) never requests a directory.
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

export function ProviderDirectoryPicker({busy,attempted,availabilityHint,message,error,result,onLoad,registered,selected,onChooseModel}:{
 busy:boolean;attempted:boolean;availabilityHint?:string;message:string;error:string;result?:ProviderResult;
 onLoad:()=>void;registered:EnrolledModel[];selected?:ReadonlySet<string>;onChooseModel?:(model:string)=>void;
}){
 const status=useId();
 return <section className={styles.picker} aria-label="从提供方选型号">
  <div className={styles.heading}>
   <strong>从提供方选型号</strong>
   <Button type="button" variant="outline" size="sm" aria-describedby={status} disabled={busy||!!availabilityHint} onClick={onLoad}>
    <RefreshCw size={14} aria-hidden className={busy?styles.spin:undefined}/>{busy?"正在加载…":"从提供方加载"}
   </Button>
  </div>
  <p id={status} className={error?styles.error:undefined} role={error?"alert":"status"}>
   {error||(attempted?message:availabilityHint??"从目录选择型号，确认后再添加。")}
  </p>
  {!!result?.models?.length&&<DirectoryRows models={result.models} registered={registered} selected={selected} onChooseModel={onChooseModel}/>}
 </section>;
}

function DirectoryRows({models,registered,supported,selected,onChooseModel}:{
 models:string[];registered:EnrolledModel[];supported?:string;selected?:ReadonlySet<string>;onChooseModel?:(model:string)=>void;
}){
 const [search,setSearch]=useState("");
 const [filter,setFilter]=useState("");
 const [enrolledOnly,setEnrolledOnly]=useState(false);
 const enrolled=new Map(registered.map(entry=>[entry.name,entry]));
 const priority=(name:string)=>enrolled.has(name)?0:name===supported?1:2;
 const rows=models.map(name=>({name,types:officialOpenAIModelServices(name),record:enrolled.get(name)}))
  .sort((a,b)=>priority(a.name)-priority(b.name));
 const count=rows.filter(row=>row.record).length;
 const needle=search.trim().toLowerCase();
 const matches=rows.filter(({name,types,record})=>
  (!enrolledOnly||record)&&name.toLowerCase().includes(needle)&&
  (!filter||(filter==="unknown"?!types.length:types.some(type=>type===filter))));
 const clear=()=>{setSearch("");setFilter("");setEnrolledOnly(false)};
 return <>
  <div className={styles.controls}>
   <label className={styles.search}>
    <Search size={16} aria-hidden/>
    <input type="search" placeholder="搜索型号" aria-label="搜索型号" maxLength={128} value={search} onChange={e=>setSearch(e.currentTarget.value)}/>
   </label>
   <select aria-label="筛选服务类型" value={filter} onChange={e=>setFilter(e.currentTarget.value)}>
    <option value="">全部服务类型</option>
    {documentedOpenAIServiceTypes.filter(type=>rows.some(row=>row.types.includes(type))).map(type=>
     <option key={type} value={type}>{publicOpenAIServiceLabels[type]}</option>)}
    {rows.some(row=>row.types.length===0)&&<option value="unknown">类型未确认</option>}
   </select>
  </div>
  <div className={styles.summary}>
   <span aria-live="polite">{matches.length===models.length?"匹配 "+models.length+" 个公开型号":"显示 "+matches.length+" / "+models.length+" 个型号"}</span>
   {count>0?<button type="button" aria-pressed={enrolledOnly} onClick={()=>setEnrolledOnly(!enrolledOnly)}>
    {enrolledOnly&&<Check size={14} aria-hidden/>}仅看已登记（{count}）
   </button>:<span>本次目录中暂无已登记型号</span>}
  </div>
  {matches.length?<ul className={styles.rows} aria-label="账号可见的公开型号" tabIndex={0} key={JSON.stringify([filter,search,enrolledOnly])}>
   {matches.map(({name,types,record})=><li key={name}>
    <div><strong>{name}</strong><div className={styles.types}>
     {types.length?types.map(type=><span key={type}>{publicOpenAIServiceLabels[type]}</span>):<span>类型未确认</span>}
    </div></div>
    <span className={styles.state} data-ready={!!record?.ready} data-enrolled={!!record}>
     {record?.ready&&<Check size={13} aria-hidden/>}
     {record?.state??(selected?.has(name)?<><Check size={13} aria-hidden/>已选</>:
      onChooseModel?types.length>0&&!types.includes("text")?"非文本型号":<Button type="button" variant="ghost" size="sm" aria-label={"选择型号 "+name} onClick={()=>onChooseModel(name)}>选择型号</Button>:"未登记")}
    </span>
   </li>)}
  </ul>:<div className={styles.empty}>
   <span>没有符合筛选条件的型号。</span>
   <Button type="button" variant="outline" size="sm" onClick={clear}>清空筛选</Button>
  </div>}
 </>;
}
