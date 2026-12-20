"use client";

import {useId,useRef,useState,type ReactNode} from "react";
import {useSearchParams} from "next/navigation";
import Link from "next/link";
import {useQuery} from "@tanstack/react-query";
import {Activity,Coins,Globe,ImageIcon,Link2,MessageSquare,Paintbrush,ScanEye,Search,ShieldCheck,type LucideIcon} from "lucide-react";
import type {z} from "zod";
import {Button} from "@/components/ui/button";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {formatCurrencyMicros,routeCurrent} from "@/lib/contracts/model-route-pricing";
import {currentPlatformProductImageDefault,platformChannelList} from "@/lib/contracts/platform-model-channels";
import {platformBusinessApprovalsHref,platformModelPricesPath,platformMultimodalModelsPath,platformProductImagesPath,platformSearchServicesPath,platformServiceTypeFromQuery,withPlatformServiceType,type PlatformServiceType} from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import {searchKeyResponse,searchPlatformResponse} from "@/lib/contracts/web-search";
import {ProviderMark} from "./common-model-providers";
import {compactReferenceRates,currentExchangeRate} from "./model-price-period";
import {readWorkspace} from "./model-workspace-data";
import {platformImageSettingsEntries,type PlatformImageService} from "./platform-image-settings-entries";
import {PlatformSettingsOverview} from "./platform-settings-overview";
import styles from "./platform-model-workspace.module.css";
import ui from "./platform-service-types.module.css";

const types=[
 {id:"text",label:"文本模型",icon:MessageSquare},{id:"vision",label:"看图理解",icon:ScanEye},
 {id:"generation",label:"图片生成",icon:ImageIcon},{id:"editing",label:"图片编辑",icon:Paintbrush},
 {id:"search",label:"联网搜索",icon:Globe},
] as const;
type Kind=PlatformServiceType;
type ImageKind=Exclude<Kind,"text"|"search">;
type ScopeProps={scope:ModelRouteScope;member:string;disabled:boolean};
type Line={title:string;icon:LucideIcon;status:string;good?:boolean;text:string;action?:{label:string;href:string}};
type Entry={id:string;title:string;subtitle:string;brand?:string;status:string;lines:Line[]};
const conditions="业务状态";
const waiting="正在读取",unknown="状态待确认";
const providerList=providerWorkspaceHref("platform",{step:"list"});
const setupPath=(kind:ImageKind)=>kind==="vision"?platformMultimodalModelsPath:platformProductImagesPath;
const serviceLabel=(kind:Kind)=>types.find(t=>t.id===kind)!.label;
const readOptions={retry:false,gcTime:0,refetchOnWindowFocus:false} as const;

export function PlatformServiceWorkspace({scope,member,disabled,children}:ScopeProps&{children:ReactNode}){
 const kind=platformServiceTypeFromQuery(useSearchParams())??"text";
 const [purposes,setPurposes]=useState(false);
 function select(next:Kind){
  if(next===kind)return;
  const url=new URL(window.location.href);
  if(next==="text")url.searchParams.delete("serviceType");else url.searchParams.set("serviceType",next);
  window.history.pushState(null,"",url.pathname+url.search+url.hash);
 }
 return <>
  <div className={ui.tabs} role="group" aria-label="平台服务类型">{types.map(({id,label,icon:Icon})=>
   <button key={id} type="button" aria-pressed={id===kind} onClick={()=>select(id)}><Icon size={16} aria-hidden/>{label}</button>
  )}</div>
  <div hidden={kind!=="text"}>{children}
   <section id="platform-text-purposes" className={ui.purposes} aria-label="文本模型业务用途">
    <Button asChild variant="link" size="sm"><Link href={platformBusinessApprovalsHref} prefetch={false}>查看店铺识别与采集商品英文标题授权</Link></Button>
    <details open={purposes} onToggle={e=>setPurposes(e.currentTarget.open)}>
     <summary>普通聊天与任务的用途记录</summary>
     {purposes&&kind==="text"&&<PlatformSettingsOverview scope={scope} member={member} disabled={disabled}/>}
    </details>
   </section>
  </div>
  {kind==="search"?<SearchWorkspace scope={scope} member={member} disabled={disabled}/>:
   kind!=="text"?<ImageWorkspace key={kind} kind={kind} scope={scope} member={member} disabled={disabled}/>:null}
 </>;
}

function ServiceLayout({kind,entries,empty,notice}:{kind:Exclude<Kind,"text">;entries:Entry[];empty:Entry;notice?:string}){
 const [id,setId]=useState(""),[filter,setFilter]=useState("");
 const title=useRef<HTMLHeadingElement>(null);
 const field=useId();
 const hits=entries.filter(x=>(x.title+" "+x.subtitle).toLowerCase().includes(filter.trim().toLowerCase()));
 const selected=hits.find(x=>x.id===id)??hits[0]??empty;
 const KindIcon=types.find(t=>t.id===kind)!.icon;
 function mark(entry:Entry,size:number){return entry.brand?<ProviderMark template={entry.brand} size={size}/>:<KindIcon size={size} aria-hidden/>;}
 const label=serviceLabel(kind);
 return <section className={styles.page} aria-label={label+"工作台"}>
  <div className={styles.grid}>
   <div className={styles.catalog} aria-label={label+"列表"}>
    <div className={styles.line}><h2>{label} <span className={styles.count}>{entries.length?entries.length:empty.status===waiting||empty.status===unknown?"…":0}</span></h2></div>
    <label htmlFor={field} className={ui.search}><Search size={16} aria-hidden/><input id={field} type="search" value={filter} onChange={e=>setFilter(e.target.value)} placeholder="查找提供方或服务" aria-label="查找当前服务"/></label>
    <div role="group" aria-label={label+"服务"}>{hits.map(entry=><button className={styles.option} key={entry.id} type="button" aria-pressed={entry.id===selected.id} onClick={()=>{setId(entry.id);requestAnimationFrame(()=>title.current?.focus());}}>
     {mark(entry,26)}<span><strong>{entry.title}</strong><small>{entry.subtitle}</small></span><span className={styles.status}>{entry.status}</span>
    </button>)}
    {!hits.length&&<p className={ui.empty}>{entries.length?<>没有匹配的服务。<button type="button" onClick={()=>setFilter("")}>清除搜索</button></>:
      empty.status===waiting?"正在读取服务连接…":empty.status===unknown?"暂时无法读取服务连接。":"尚无此类型的服务连接。"}</p>}
    </div>
   </div>
   <article className={styles.detail} aria-label={label+"详情"}>
    <header className={styles.heading}>{mark(selected,32)}<div><h2 tabIndex={-1} ref={title}>{selected.title}</h2><p>{selected.subtitle}</p></div></header>
    {selected.lines.map(({icon:Icon,title:label,status,good,text,action})=><section key={label} aria-label={label}>
     <h3><Icon aria-hidden/><span>{label}</span><span className={ui.pill} data-good={!!good}>{status}</span></h3>
     <p>{text}</p>{action&&<Button asChild variant="outline" size="sm" className={ui.action}><Link prefetch={false} href={action.href}>{action.label}</Link></Button>}
    </section>)}
   </article>
  </div>{notice&&<p className={ui.notice} role="status">{notice}</p>}
 </section>;
}

type Channel=z.infer<typeof platformChannelList>["channels"][number];
type Policy=z.infer<typeof currentPlatformProductImageDefault>["result"];
type Prices=Pick<NonNullable<NonNullable<z.infer<typeof routeCurrent>["revision"]>["payload"]["platformPrices"]>,"prices"|"fx">;
const policyPaths:Record<PlatformImageService,string>={planning:"/platform-product-image-planning-default",openai:"/platform-product-image-default",grsai:"/platform-product-image-grsai"};
const titles:Record<ImageKind,string>={vision:"平台看图连接",generation:"平台生图连接",editing:"平台图片编辑"};
export function platformImageServiceEntry(kind:ImageKind,mode:PlatformImageService,row:Channel|undefined,prices:Prices|undefined,policy:Policy|undefined,
 at:number,channelIssue?:string,priceIssue?:string,defaultIssue?:string):Entry&{published:boolean}{
 const name=serviceLabel(kind),editing=kind==="editing",c=row?.connection;
 const account=c?.registration?.name??c?.channel;
 const accountHref=withPlatformServiceType(c?providerWorkspaceHref("platform",{step:"detail",connectionId:c.connectionId}):providerList,kind);
 // Keep the direct legacy configuration page but scope it to the selected account.
 const imageHref=withPlatformServiceType(setupPath(kind)+(c?"&providerChannel="+encodeURIComponent(c.connectionId)+(mode==="grsai"?"&imageService=grsai":""):""),kind);
 const setup={href:imageHref,label:mode==="grsai"?"查看手动生图配置":"查看共用生图设置"};
 const elig=platformImageSettingsEntries(row?[row]:[],prices?.prices??[],at,mode);
 const connected=!!c?.enabled&&c.keyPresent;
 const current=!!policy?.enabled&&policy.connectionId===c?.connectionId;
 const tariff=current&&policy?.enabled?elig.imagePrices.find(p=>p.id===policy.priceId):undefined;
 const noFx=!!tariff&&tariff.currency!=="CNY"&&!currentExchangeRate(prices?.fx??[],tariff.currency,at);
 const connectionStatus=channelIssue??(!c?"未配置":!c.enabled?"已停用":!c.keyPresent?"待补密钥":editing?"沿用生图连接":"已保存");
 const priceStatus=channelIssue??priceIssue??defaultIssue??(!c||!connected?"待配置":!elig.imagePrices.length?"缺参考价":current&&!tariff?"参考价不适用":noFx?"待补汇率":current?"已关联":policy?.enabled?"非当前发布连接":"未设默认");
 const verified=!channelIssue&&!priceIssue&&!defaultIssue&&connected&&current&&!!tariff&&!noFx;
 const business=channelIssue??priceIssue??defaultIssue??(verified?editing?"编辑待核对":"已发布配置":c?"暂不可用":"未开通");
 const exact=tariff?[tariff.model,...compactReferenceRates(tariff).map(rate=>rate.label+" "+rate.amount)].join("；"):elig.imagePrices.map(x=>x.model).filter((m,i,all)=>all.indexOf(m)===i).join("、");
 const editCost=channelIssue||priceIssue||defaultIssue?"沿用的生图参考价尚未确认；它不代表编辑价格。":
  !connected?"先确认共用的生图连接。编辑能力和费用尚未核验。":
  !elig.imagePrices.length?"此连接尚无适用的生图参考价；生图参考价也不代表编辑价格。":
  tariff?"沿用的生图参考价："+exact+"（不代表编辑价格）。":"此连接有候选生图参考价，未确认关联；不代表编辑价格。";
 const priceText=priceIssue||defaultIssue||channelIssue?"尚不能确认当前服务的默认型号和适用价格。":
  !connected?"先确认服务连接，再核对这个用途的型号和参考价。":!elig.imagePrices.length?"此连接尚无当前适用的参考价。文本价格不能直接用于图片服务。":
  !current?"可选型号："+exact+"。此连接尚未作为本项服务发布。":!tariff?"已发布配置引用的价格当前不适用。":noFx?exact+"；缺少当前适用的汇率。":exact+"；当前发布配置已关联适用参考价。";
 return {id:c?.connectionId??kind,title:titles[kind],subtitle:account??"平台服务 · "+name,brand:c?.registration?.template,published:verified&&!editing,status:
  channelIssue??(editing&&connected?"待核对编辑能力":verified?"已发布配置":priceStatus==="缺参考价"?priceStatus:business),lines:[
   {title:"服务连接",icon:Link2,status:connectionStatus,good:!!c&&connected&&!channelIssue,
    text:channelIssue?"服务连接信息尚未确认。":!c?"还没有此用途的服务连接。":
    editing?"图片编辑沿用该生图连接，不需要第二套账号。":kind==="vision"?"此连接用于识别和分析图片，不代表文本或生图服务可用。":"此连接用于生成新图，不能据此确认图片编辑已接通。",
    action:{label:c?"查看所用连接":"查看服务提供方",href:accountHref}},
   {title:editing?"编辑能力与计费":mode==="grsai"?"可选型号与参考价":"默认型号与参考价",icon:editing?Activity:Coins,
    status:editing?(channelIssue??priceIssue??defaultIssue??(connected?"编辑待核对":"待配置")):priceStatus,good:!editing&&verified,
    text:editing?editCost+" 编辑能力和实际计费按具体业务核对。":priceText,
    action:!editing?{label:"参考价格与汇率",href:withPlatformServiceType(platformModelPricesPath,kind)}:setup},
   {title:conditions,icon:ShieldCheck,status:business,good:verified&&!editing,
    text:editing?"共用生图设置不单独开通企业权限。要开放图片编辑，请到服务提供方的型号详情中单独测试和授权。":verified?
    (mode==="grsai"?"此渠道已发布为可选的手动生图服务，不替换平台默认。":"该用途的默认配置已发布。")+"实际使用仍需符合当前业务条件。":
    business===unknown||business===waiting?"尚未确认发布状态或当前可用条件。":"当前连接尚未满足发布后的使用条件。",action:{label:"查看使用条件",href:imageHref}},
 ]};
}

function ImageWorkspace({kind,scope,member,disabled}:ScopeProps&{kind:ImageKind}){
 const enabled=!!member&&!disabled;
 const opts={...readOptions,enabled};
 const ch=useQuery({...opts,queryKey:["model-services",scope,"platform-channels",member],queryFn:({signal})=>readWorkspace(scope,"/platform-channels",platformChannelList,{signal})});
 const pr=useQuery({...opts,queryKey:["model-services",scope,"prices",member],queryFn:({signal})=>modelRouteRequest(scope,"/platform-prices",routeCurrent,{signal})});
 const mode=kind==="vision"?"planning":"openai";
 const policyQuery=(m:PlatformImageService)=>({...opts,queryKey:["model-services",scope,policyPaths[m],member],queryFn:({signal}:{signal:AbortSignal})=>readWorkspace(scope,policyPaths[m],currentPlatformProductImageDefault,{signal})});
 const primary=useQuery(policyQuery(mode));
 const secondary=useQuery({...policyQuery("grsai"),enabled:enabled&&kind!=="vision"});
 const channelsIssue=!enabled||ch.isError?unknown:!ch.data?waiting:undefined;
 const pricesIssue=!enabled||pr.isError?unknown:!pr.data?waiting:undefined;
 const snapshot=pr.data?.revision?.payload.platformPrices;
 const modes=kind==="vision"?[mode] as const:[mode,"grsai"] as const;
 const rows=channelsIssue?[]:ch.data?.channels??[];
 const all=modes.flatMap(m=>{
  const query=m==="grsai"?secondary:primary;
  const issue=!enabled||query.isError?unknown:!query.data?waiting:undefined;
  return platformImageSettingsEntries(rows,[],pr.dataUpdatedAt,m).officialChannels.map(row=>
   platformImageServiceEntry(kind,m,row,snapshot,query.data?.result,pr.dataUpdatedAt,undefined,pricesIssue,issue));
 });
 const issue=channelsIssue??pricesIssue??(primary.isError||kind!=="vision"&&secondary.isError?unknown:!primary.data||kind!=="vision"&&!secondary.data?waiting:undefined);
 const empty=platformImageServiceEntry(kind,mode,undefined,snapshot,undefined,pr.dataUpdatedAt,channelsIssue,pricesIssue,issue);
 // A failed read for the other image channel is not evidence that it is disabled.
 const missing=kind!=="vision"&&enabled&&(primary.isError||secondary.isError);
 const notice=!missing?undefined:all.some(entry=>entry.published)?"部分已发布配置，其余渠道待确认。":"部分生图渠道的发布状态暂未确认。";
 return <ServiceLayout kind={kind} entries={all} empty={empty} notice={notice}/>;
}

function SearchWorkspace({scope,member,disabled}:ScopeProps){
 const enabled=!!member&&!disabled;
 const q=useQuery({...readOptions,enabled,queryKey:["model-services",scope,"platform-search-overview",member],queryFn:async({signal})=>{
  function check<T extends {memberId:string;actorId:string}>(v:T){if(v.actorId!==scope.userId||v.memberId!==member)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");return v;}
  const [settings,credentials]=await Promise.all([readWorkspace(scope,"/search/platform",searchPlatformResponse,{signal}).then(check),readWorkspace(scope,"/search/platform-key",searchKeyResponse,{signal}).then(check)]);
  return {settings:settings.result,credentials:credentials.result};
 }});
 const off=q.error instanceof ModelRouteError&&q.error.code==="SEARCH_NOT_ENABLED";
 const issue=!enabled?unknown:off?"未开通":q.isError?unknown:!q.data?waiting:undefined;
 const saved=!issue&&q.data?.credentials.enabled&&q.data.credentials.keyPresent,published=!issue&&q.data?.settings.published;
 const connection=issue??(saved?"已保存":q.data?.credentials.keyPresent?"已停用":"未配置");
 const state=issue??(saved&&published?"已发布配置":saved?"未发布":"未开通");
 const setting=q.data?.settings;
 const settingsHref=withPlatformServiceType(platformSearchServicesPath,"search");
 const accountHref=withPlatformServiceType(providerWorkspaceHref("platform",{step:"brave-search"}),"search");
 const entry:Entry={id:"brave",title:"Brave Search",subtitle:"公开网页检索工具 · 非模型",brand:"brave",status:state,lines:[
  {title:"搜索服务",icon:Link2,status:connection,good:!!saved,text:off?"当前环境未开通联网搜索。":issue?"尚未确认平台搜索连接。":"查询公开网页，不是聊天型号。密钥保存不代表已验证搜索。",action:{href:accountHref,label:"查看搜索账号"}},
  {title:"计费与用量",icon:Coins,status:issue??(published?"已设上限":"未发布"),good:!!published,
   text:published&&setting?"单次成本上限 "+formatCurrencyMicros(setting.maxUsdMicros)+" USD，每日平台 "+setting.totalLimit+" 次，每家企业 "+setting.tenantLimit+" 次。":"搜索单独计量，不使用文本模型的 Token 价格。",action:{href:settingsHref,label:"查看用量设置"}},
  {title:conditions,icon:ShieldCheck,status:state,good:!!saved&&!!published,text:saved&&published?"已发布平台搜索配置。实际可用性还取决于企业范围、使用上限和请求结果。":issue===unknown||issue===waiting?"当前无法确认该工具是否可供企业选用。":"当前不能据此使用平台搜索。普通文本聊天不依赖联网搜索。",action:{href:settingsHref,label:"查看使用条件"}}
 ]};
 return <ServiceLayout kind="search" entries={[entry]} empty={entry}/>;
}
