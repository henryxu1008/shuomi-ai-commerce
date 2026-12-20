"use client";

import Image from "next/image";
import Link from "next/link";
import {useEffect,useId,useRef,useState,type ReactNode,type Ref} from "react";
import {Aperture,ArrowLeft,ArrowRight,Blocks,Boxes,Check,ChevronRight,Info,KeyRound,PlugZap,Plus,Search} from "lucide-react";
import {channelName,openAIQueryModel,isCredentialSetupTemplate,platformSetupGRSaiBase,canonicalSetupBase,type PlatformTextSetupTemplate,type ManagedConnection,type PresetRegistrationDescriptor} from "@/lib/contracts/channel-credentials";
import {beijingWorkspace,enterpriseBailianCatalogTemplate} from "@/lib/contracts/enterprise-bailian-catalog";
import {grsaiChinaImageURL,type EnterpriseTextProvider,type InventoryModels} from "@/lib/contracts/managed-model-channels";
import {modelServicesPath} from "@/lib/contracts/model-services-navigation";
import {documentedProviderServices} from "@/lib/contracts/provider-services";
import {fixedProviderModel} from "./provider-models";
import {ServiceSummary} from "./provider-directory";
import {ModelCategoryFilter,matchesCategory,modelCategories,type ModelCategory} from "./model-category";
import styles from "./common-model-providers.module.css";
import platformUI from "./platform-provider-directory.module.css";

type Template = NonNullable<ManagedConnection["registration"]>["template"];
type Provider = {brand:string;name:string;description:string;tags:string[];models?:string[];template?:Template;capabilityTemplate?:Template;href?:string;registrationBaseUrl?:string;defaultName?:string};
type Capabilities = {presets?:PresetRegistrationDescriptor[]} & (
 | {platform?:false;organization?:string;grsai?:boolean;grsaiGlobal?:boolean;toapis?:boolean;bailian?:boolean;searchHref?:string}
 | {platform:true;openAIText?:boolean;grsaiText?:boolean;grsaiImage?:boolean;bailian?:boolean;setup?:PlatformTextSetupTemplate[];searchHref?:string});
type ProviderInput = {template:Template;name:string;baseUrl?:string;account?:string;workspace?:string;apiKey:string};

const moreProviders = [
 ["deepseek-official-chat-v1","DeepSeek","深度求索","DS"],["anthropic-official-messages-v1","Anthropic","Claude","A"],
 ["google-gemini-content-v1","Google","Gemini","G"],["ark-beijing-chat-v1","火山方舟","北京节点","火"],
 ["moonshot-cn-chat-v1","月之暗面","Kimi 中国站","K"],["zhipu-cn-chat-v1","智谱","GLM","智"],
 ["minimax-cn-chat-v1","MiniMax","中国站","M"],["siliconflow-cn-chat-v1","硅基流动","SiliconFlow 中国站","硅"],
 ["openrouter-chat-v1","OpenRouter","服务账号","OR"],
] as const;

export function presetProviderName(template?:string) {
 return template==="platform-grsai-text-setup-v1"?"GRSai 文本":
  template==="platform-bailian-text-setup-v1"?"阿里云百炼文本":moreProviders.find(([id])=>id===template)?.[1];
}

function catalogCapabilities(provider:Provider):readonly string[] {
 return documentedProviderServices(provider.capabilityTemplate??provider.template)?.types??provider.tags;
}

const capabilityFilters=[
 ["文本模型",["文本模型","文本生成"]],
 ["看图分析",["看图分析","看图理解"]],
 ["图片生成与编辑",["商品生图","图片生成","图片生成与编辑","图片编辑"]],
 ["联网搜索",["联网搜索"]],
 ["视频",["视频理解","视频生成"]],
 ["语音",["音频理解","实时语音","语音对话","语音转文字","语音合成","语音翻译"]],
 ["文档",["文档理解","文件解析"]],
 ["向量检索",["向量检索"]],
 ["内容审核",["内容审核"]],
 ["自定义",["自定义"]],
] as const;
type CapabilityFilter="全部"|typeof capabilityFilters[number][0];

function matchesCapability(types:readonly string[],filter:CapabilityFilter){
 return filter==="全部"||capabilityFilters.find(([name])=>name===filter)?.[1].some(type=>types.includes(type))===true;
}

function catalog(options:Capabilities):Provider[] {
 const rows:Provider[]=[
  {brand:"openai",name:options.platform?"OpenAI 官方 · GPT-5.4 mini":"OpenAI 官方",defaultName:"OpenAI 官方",description:options.platform?"保存后显示 "+openAIQueryModel+"；参考价和企业开放另行设置。":"使用 OpenAI 官方账号和密钥；符合条件后可关联 "+openAIQueryModel,tags:options.platform?["文本模型","看图分析","商品生图"]:["文本模型"],models:[openAIQueryModel],template:"openai-mini-v1"},
  {brand:"compatible",name:"OpenAI 兼容接口",description:"通过已获准的兼容服务地址接入",tags:["自定义"],models:[openAIQueryModel],template:"openai-compatible-mini-v1"},
 ];
 if(options.platform){
  if(options.grsaiImage)rows.push({brand:"grsai",name:"GRSai 商品生图",description:"中国节点 · 商品生图专用账号，手动生图按张计费",tags:["商品生图"],
   template:"platform-grsai-product-image-v1",registrationBaseUrl:grsaiChinaImageURL,defaultName:"GRSai 商品生图"});
  rows.push({brand:"brave",name:"Brave Search",description:"平台联网搜索账号，服务开放与用量限制另行设置",tags:["联网搜索"],href:options.searchHref});
  if(options.openAIText)rows.push({brand:"openai",name:"OpenAI 官方 · GPT-6.2 Sol",defaultName:"OpenAI 官方文本",description:"先保存官方账号，再添加 "+fixedProviderModel("openai-responses-v1")+"（Responses 文本）。",tags:["文本模型"],template:"openai-responses-v1"});
  const setup=options.setup?.includes("platform-grsai-text-setup-v1");
  if(options.grsaiText||!setup)rows.push({brand:"grsai",name:"GRSai 文本",description:"使用平台的 GRSai 账号管理文本型号",
   tags:options.grsaiText?["文本模型","看图分析"]:["文本模型"],capabilityTemplate:"grsai-responses-v1",template:options.grsaiText?"grsai-responses-v1":undefined});
  if(setup)rows.push({brand:"grsai",name:options.grsaiText?"GRSai 文本 · 平台账号":"GRSai 文本",defaultName:"GRSai 文本",
   description:"全球节点 · 可添加图片型号，按能力测试和开放。文本型号仅可登记。",tags:["文本模型","商品生图"],template:"platform-grsai-text-setup-v1",registrationBaseUrl:platformSetupGRSaiBase});
 }else{
  rows.push(
   {brand:"grsai",name:"GRSai",description:options.grsaiGlobal?"全球节点支持按型号测试图片生成和图片编辑":"在商品图片流程中选择生图型号",tags:["商品生图"],models:["gpt-image-2.6","gpt-image-2.5-flare"],capabilityTemplate:"grsai-product-image-v1",template:options.grsai||options.grsaiGlobal?"grsai-product-image-v1":undefined},
   {brand:"toapis",name:"ToAPIs",description:"在商品图片流程中选择生图型号",tags:["商品生图"],models:["gpt-image-2.6-flare"],capabilityTemplate:"toapis-product-image-v1",template:options.toapis?"toapis-product-image-v1":undefined},
   {brand:"brave",name:"Brave Search",description:"供硕米 Chat 查询公开网页",tags:["联网搜索"],href:options.searchHref},
  );
 }
 const setupBailian=options.platform&&options.setup?.includes("platform-bailian-text-setup-v1");
 const fullBailian=options.platform&&options.bailian;
 if(fullBailian||!setupBailian)rows.push({brand:"bailian",name:"阿里云百炼",description:"千问 · Qwen4-Max",
  tags:fullBailian?["文本模型","看图分析"]:["文本模型"],capabilityTemplate:"bailian-responses-v1",template:fullBailian?"bailian-responses-v1":!options.platform&&options.bailian?enterpriseBailianCatalogTemplate:undefined});
 if(setupBailian)rows.push({brand:"bailian",name:fullBailian?"阿里云百炼 · 平台账号":"阿里云百炼",defaultName:"阿里云百炼",
  description:"保存北京业务空间账号密钥，不启用型号",tags:["文本模型"],template:"platform-bailian-text-setup-v1"});
 return [...rows,...moreProviders.map(([id,name,description,brand])=>{
  const preset=options.presets?.find(item=>item.template===id);
  return {brand,name,description,tags:[],capabilityTemplate:id,template:preset?.template,registrationBaseUrl:preset?.baseUrl};
 })];
}

function Brand({id,size=35}:{id:string;size?:number}) {
 if(["openai","bailian","brave"].includes(id))return <Image alt="" unoptimized className={styles.brand} data-brand={id} width={size} height={size} src={"/brands/model-services/"+id+".svg"}/>;
 const Icon=id==="grsai"?Aperture:id==="toapis"?Blocks:id==="compatible"?PlugZap:null;
 return <span className={styles.brand} data-brand={id} style={{width:size,height:size}} aria-hidden>
  {Icon?<Icon size={Math.round(size*.8)} strokeWidth={2.05}/>:id}
 </span>;
}

export function ProviderMark({template,channel,size=24}:{template?:string;channel?:string;size?:number}) {
 const key=template??channel??"";
 const brand=moreProviders.find(([id])=>key===id)?.[3]??
  (key.includes("compatible")?"compatible":key.includes("openai")?"openai":key.includes("grsai")?"grsai":
   key.includes("bailian")?"bailian":key.includes("toapis")?"toapis":key.includes("brave")?"brave":undefined);
 return brand?<Brand id={brand} size={size}/>:<Boxes aria-hidden size={size}/>;
}

export function ProviderIdentity({template,fallback}:{template?:Template;fallback?:string}){
 const preset=moreProviders.find(([id])=>id===template);
 const item=catalog({grsai:true,toapis:true,bailian:true}).find(entry=>entry.template&&entry.template===template);
 const brand=preset?.[3]??item?.brand;
 return <span className={styles.heading}>{brand&&<Brand id={brand} size={33}/>}<strong>{preset?.[1]??item?.name??fallback??"服务提供方"}</strong></span>;
}

export function ProviderSteps({step,storageOnly=false,className}:{step:1|2|3;storageOnly?:boolean;className?:string}) {
 return <ol className={className?styles.steps+" "+className:styles.steps} aria-label="添加进度">
  {["选择提供方","填写连接",storageOnly?"查看渠道":"配置用途"].map((name,index)=><li key={name} data-complete={index<step} aria-current={index+1===step?"step":undefined}>
   <b aria-hidden>{index+1<step?<Check size={14}/>:index+1}</b>{name}
  </li>)}
 </ol>;
}

function Filter({label,placeholder,value,onChange}:{label:string;placeholder:string;value:string;onChange:(value:string)=>void}) {
 return <label className={styles.search}><Search size={18} aria-hidden/><input type="search" aria-label={label} placeholder={placeholder} value={value} onChange={e=>onChange(e.target.value)}/></label>;
}

function directoryProvider(channel:ManagedConnection) {
 const template=channel.registration?.template;
 const preset=moreProviders.find(([id])=>id===template);
 const provider=catalog({grsai:true,toapis:true,bailian:true}).find(item=>item.template===template);
 return {name:preset?.[1]??provider?.name??"自有渠道",image:provider?.tags.includes("商品生图"),preset:!!preset};
}

export function ProviderAccountSummary({channel:c,textProvider,matching,inventoryCount}:{channel:ManagedConnection;textProvider?:EnterpriseTextProvider;matching?:number;inventoryCount?:number}){
 const {name,image,preset}=directoryProvider(c);
 return <>
  <span className={styles.heading}><ProviderMark template={c.registration?.template} size={30}/>
    <span><strong>{c.registration?.name??"未命名渠道"}</strong><small>{name} · {textProvider||inventoryCount?"型号与能力":image?"商品生图":"文本模型"}</small></span>
    <ChevronRight size={18} aria-hidden/></span>
  <span className={styles.status}><span><KeyRound size={14} aria-hidden/>{!c.enabled?"已停用":c.keyPresent?"密钥已保存":"尚未保存密钥"}</span>
    <span>{matching!==undefined?"符合分类 "+matching+" 个型号":inventoryCount?"已添加 "+inventoryCount+" 个型号 · 仅查看":textProvider?"已添加 "+textProvider.models.length+" 个型号 · 按能力查看测试结果":
     image?"在商品图片中选用":preset?"模型尚未核验":c.models.length?"已关联文本模型":"待关联文本模型"}</span></span>
 </>;
}

type AccountBindings=readonly {organizationId:string;connectionId:string;template:string;enabled:boolean}[];

// A fixed binding contributes text evidence to a matching draft. It cannot
// turn that draft into a verified model or create a new test target.
export function enterpriseCategoryView(channel:ManagedConnection,bindings:AccountBindings,provider?:EnterpriseTextProvider,inventory?:InventoryModels){
 const {connectionId,organizationId,registration}=channel;
 const fixed=(registration?.template==="openai-mini-v1"||registration?.template==="openai-compatible-mini-v1")&&
  bindings.some(b=>b.enabled&&b.organizationId===organizationId&&b.connectionId===connectionId&&b.template===registration.template);
 if(!fixed||!(provider?.models??inventory)?.some(row=>row.model===openAIQueryModel))return {provider,inventory,fixedOnly:fixed};
 function merge<T extends {model:string;abilities?:readonly string[]}>(row:T){
  return row.model===openAIQueryModel?{...row,abilities:modelCategories([...(row.abilities??[]),"text"])}:row;
 }
 return {provider:provider&&{...provider,models:provider.models.map(merge)},inventory:inventory?.map(merge),fixedOnly:false};
}

export function ProviderDirectory({organization,channels,disabled,add,select,query,onQuery,addRef,overviewLink=false,searchHref,textProviders,modelInventory,bindings,category,onCategoryChange}:{
 textProviders?:Record<string,EnterpriseTextProvider>;modelInventory?:Record<string,InventoryModels>;
 bindings:AccountBindings;
 category:ModelCategory;onCategoryChange:(category:ModelCategory)=>void;
 organization:string;channels:ManagedConnection[];disabled:boolean;add?:()=>void;select:(id:string)=>void;
 query:string;onQuery:(query:string)=>void;addRef:Ref<HTMLButtonElement>;overviewLink?:boolean;searchHref?:string;
}){
 const accounts=channels.map(channel=>{
  const {provider,inventory,fixedOnly}=enterpriseCategoryView(channel,bindings,textProviders?.[channel.connectionId],modelInventory?.[channel.connectionId]);
  const models=(provider?.models??inventory??[]).map(({model,abilities})=>({model,abilities}));
  if(fixedOnly)models.push({model:openAIQueryModel,abilities:["text"]});
  return {channel,models};
 });
 const entries=accounts.map(({channel,models})=>({channel,matching:models.filter(m=>matchesCategory(m.abilities,category))}))
  .filter(({channel,matching})=>(category==="all"||matching.length)&&
   [channel.registration?.name,directoryProvider(channel).name,channel.account,...matching.map(item=>item.model)]
   .join(" ").toLowerCase().includes(query.trim().toLowerCase()));
 return <section className={styles.page} data-provider-page="">
  {overviewLink&&<Link className={styles.back} href={modelServicesPath} prefetch={false}><ArrowLeft size={15}/>模型与服务</Link>}
  <header className={styles.header}>
   <div><h1>提供方</h1><p>管理{organization}的自有账号。保存密钥后，可在同一个账号中查看和管理它支持的型号。</p></div>
   <div className={styles.actions}>
    {add&&<button ref={addRef} className={styles.primary} type="button" disabled={disabled} onClick={add}><Plus size={17}/>添加提供方</button>}
   </div>
  </header>
  <ModelCategoryFilter value={category} onChange={onCategoryChange} items={accounts.flatMap(account=>account.models.map(m=>m.abilities))}/>
  <Filter label="查找渠道" placeholder="查找渠道名称、型号、提供方或账号备注" value={query} onChange={onQuery}/>
  {entries.length?<div className={styles.accounts}>{entries.map(({channel,matching})=>
    <button type="button" key={channel.connectionId} className={styles.account} onClick={()=>select(channel.connectionId)}>
     <ProviderAccountSummary channel={channel} inventoryCount={modelInventory?.[channel.connectionId]?.length} textProvider={textProviders?.[channel.connectionId]} matching={category==="all"?undefined:matching.length}/>
    </button>)}</div>:<p role="status" className={styles.panel}>{channels.length?"没有找到匹配的渠道。":"尚未添加自有渠道。"}</p>}
  {searchHref&&category==="all"&&<Link className={styles.button} href={searchHref} prefetch={false}>管理企业 Brave 搜索账号<ChevronRight size={16} aria-hidden/></Link>}
  <p className={styles.note}><Info size={17}/>{add?"保存密钥不等于启用模型。符合该用途条件后，可到「模型配置」选择。":"当前无法保存账号，请核对权限或联系维护人员。"}</p>
 </section>;
}

function Address({template,presetBaseUrl,error,onChange,globalOnly}:{globalOnly?:boolean;template:Template;presetBaseUrl?:string;error?:string;onChange?:()=>void}){
 const fieldId=useId(),helpId=fieldId+"-help",errorId=fieldId+"-error";
 if(presetBaseUrl)return <label>服务地址<input value={presetBaseUrl} readOnly/></label>;
 if(template===enterpriseBailianCatalogTemplate||template==="bailian-responses-v1"||template==="platform-bailian-text-setup-v1"){
  const enterprise=template===enterpriseBailianCatalogTemplate;
  return <div>
   <label>{enterprise?"北京业务空间 ID":"北京业务空间地址"}
    <input name={enterprise?"workspace":"baseUrl"} required type={enterprise?"text":"url"} maxLength={enterprise?63:2048}
     spellCheck={false} aria-invalid={!!error||undefined} aria-describedby={helpId+(error?" "+errorId:"")} onChange={onChange}/>
   </label>
   <small id={helpId}>{enterprise
    ?<>在百炼控制台切到北京地域，打开「业务空间管理」，复制 <code>llm-</code> 开头的业务空间 ID（例如 <code>llm-example01</code>），不要填写服务地址。</>
    :<>在百炼控制台切到北京地域，打开「业务空间管理」，复制完整 HTTPS 服务地址，例如 <code className="break-all">https://workspace.cn-beijing.maas.aliyuncs.com</code>。不要只填写空间 ID 或通用 DashScope API 地址。</>}
   </small>
   {error&&<small id={errorId} role="alert">{error}</small>}
  </div>;
 }
 if(template==="openai-compatible-mini-v1")return <label>服务基础地址<input name="baseUrl" type="url" required maxLength={2048} placeholder="https://models.example.com/v1"/></label>;
 if(template==="grsai-product-image-v1")return <label>服务节点<select name="baseUrl" defaultValue="">
  <option value="">全球 · grsaiapi.com</option>{!globalOnly&&<option value={grsaiChinaImageURL}>中国大陆 · grsai.dakka.com.cn</option>}
 </select></label>;
 const address=template==="toapis-product-image-v1"?"https://api.toapis.cn":template==="grsai-responses-v1"?"https://grsaiapi.com/v1":"https://api.openai.com/v1";
 return <label>服务地址<input value={address} readOnly/></label>;
}

type AddProps={selectedProvider?:{template?:Template;set:(template?:Template)=>void};options:Capabilities;disabled:boolean;busy:boolean;feedback:ReactNode;onCancel:()=>void;onSave:(input:ProviderInput)=>void;onReselect:()=>void};

export function AddProvider({options,disabled,busy,feedback,onCancel,onSave,onReselect,selectedProvider}:AddProps){
 const [filter,setFilter]=useState<CapabilityFilter>("全部");
 const [query,setQuery]=useState("");
 const [localChoice,setLocalChoice]=useState<Template>();
 const choice=selectedProvider?selectedProvider.template:localChoice;
 const setChoice=selectedProvider?selectedProvider.set:setLocalChoice;
 const [addressError,setAddressError]=useState<string>();
 const heading=useRef<HTMLHeadingElement>(null);
 const providers=catalog(options);
 const chosen=choice?providers.find(p=>p.template===choice):undefined;
 const selected=chosen?.template;
 const storageOnly=isCredentialSetupTemplate(selected);
 const profile=documentedProviderServices(selected);
 const enterprise=options.platform?"":options.organization;
 const title=options.platform?"添加平台渠道":"添加提供方";
 const description=options.platform?(chosen?"核对服务地址并保存这个账号的密钥。":"选择要管理的提供方，再填写平台账号的连接信息。"):chosen?"为"+(enterprise||"当前企业")+"配置企业自有渠道。":"选择自有服务商，使用企业账号结算费用。";
 const prefixed=chosen&&enterprise?chosen.name+" · "+enterprise:undefined;
 const name=!storageOnly&&channelName.safeParse(prefixed).success?prefixed:chosen?.defaultName??chosen?.name;
 const cards=providers.map(provider=>({provider,capabilities:catalogCapabilities(provider)}));
 const availableFilters:CapabilityFilter[]=["全部",...capabilityFilters.map(([name])=>name)
  .filter(name=>cards.some(card=>matchesCapability(card.capabilities,name)))];
 const primaryFilters=new Set<CapabilityFilter>(["全部","文本模型","图片生成与编辑","联网搜索","自定义"]);
 const matches=cards.filter(({provider:p,capabilities})=>matchesCapability(capabilities,filter)&&
  [p.brand,p.name,p.description,...capabilities,...(p.models??[]),
   ...capabilityFilters.filter(([name])=>matchesCapability(capabilities,name)).flatMap(([name,aliases])=>[name,...aliases])]
   .join(" ").toLowerCase().includes(query.trim().toLowerCase()));
 const available=matches.filter(({provider})=>!!provider.template||!!provider.href);
 const publicOnly=matches.filter(({provider})=>!provider.template&&!provider.href);
 const browsingPublic=!!query.trim()||filter!=="全部";
 function renderCard({provider,capabilities}:(typeof cards)[number]){
  const unavailable=!provider.template&&!provider.href;
  const body=<><Brand id={provider.brand} size={options.platform?28:35}/><span className={options.platform?platformUI.catalogIdentity:undefined}><strong>{provider.name}</strong><small>{provider.description}</small>
   <span className={styles.tags}>{capabilities.map(tag=><span key={tag} data-provider-capability={options.platform?"":undefined}>{tag}</span>)}</span>{unavailable&&<small>当前无法添加</small>}</span>
   {!unavailable&&<ChevronRight size={options.platform?17:18} aria-hidden/>}</>;
  const className=options.platform?styles.provider+" "+platformUI.catalogCard:styles.provider;
  return provider.href&&!disabled?<Link key={provider.name} className={className} href={provider.href} prefetch={false}>{body}</Link>:
   <button key={provider.name} type="button" className={className} disabled={disabled||unavailable} onClick={()=>setChoice(provider.template)}>{body}</button>;
 }
 const filterButton=(tag:CapabilityFilter)=><button type="button" key={tag} aria-pressed={filter===tag} onClick={()=>setFilter(tag)}>{tag}</button>;
 useEffect(()=>{heading.current?.focus()},[selected]);
 const catalogContent=<>
  <Filter label="搜索提供方" placeholder="搜索提供方、型号或服务类型" value={query} onChange={setQuery}/>
  <div className={styles.filters} role="group" aria-label="按公开能力筛选">
   {availableFilters.filter(tag=>primaryFilters.has(tag)).map(filterButton)}
   {availableFilters.some(tag=>!primaryFilters.has(tag))&&<details className={styles.catalogFilters}>
    <summary>{primaryFilters.has(filter)?"更多能力":filter}</summary>
    <div>{availableFilters.filter(tag=>!primaryFilters.has(tag)).map(filterButton)}</div>
   </details>}
  </div>
 </>;
 return <section className={options.platform?styles.page+" "+platformUI.addPage:styles.page} data-provider-page="" data-provider-add="">
  <button type="button" className={options.platform?platformUI.back:styles.back} disabled={busy} onClick={choice?()=>{setChoice(undefined);setAddressError(undefined);onReselect()}:onCancel}>
   <ArrowLeft size={15} aria-hidden/>{choice?"重新选择提供方":options.platform?"返回提供方账号":"服务提供方"}
  </button>
  <header className={options.platform?platformUI.pageHeader:styles.header}><div><h1 tabIndex={-1} ref={heading}>{title}</h1><p>{description}</p></div></header>
  {options.platform&&<ProviderSteps step={chosen&&selected?2:1} storageOnly className={platformUI.progress}/>}
  {chosen&&selected?<div className={options.platform?styles.wizard+" "+platformUI.wizard:styles.wizard}>
   {!options.platform&&<ProviderSteps step={2} storageOnly={storageOnly}/>}
   <div className={styles.heading}><Brand id={chosen.brand} size={33}/><div><h2>{chosen.name}</h2><small>{chosen.description}</small></div></div>
   <form key={selected} className={styles.form} autoComplete="off" onSubmit={event=>{
    event.preventDefault();
    if(disabled)return;
    const form=event.currentTarget;
    const data=new FormData(form);
    const baseUrl=String(data.get("baseUrl")??"").trim()||undefined;
    if(selected==="platform-bailian-text-setup-v1"&&!canonicalSetupBase(selected,baseUrl)){
     setAddressError("请填写百炼北京业务空间的服务地址。");
     form.querySelector<HTMLInputElement>('input[name="baseUrl"]')?.focus();
     return;
    }
    const workspace=selected===enterpriseBailianCatalogTemplate?beijingWorkspace.safeParse(String(data.get("workspace")??"").trim()):undefined;
    if(workspace&&!workspace.success){setAddressError("请填写 llm- 开头的北京业务空间 ID。");form.querySelector<HTMLInputElement>('input[name="workspace"]')?.focus();return}
    const key=form.elements.namedItem("apiKey") as HTMLInputElement;
    const apiKey=key.value;
    key.value="";
    onSave({template:selected,name:String(data.get("name")??"").trim(),baseUrl,
     ...(workspace?.success?{workspace:workspace.data}:{}),...(!options.platform&&selected!==enterpriseBailianCatalogTemplate?{account:String(data.get("account")??"").trim()||undefined}:{}),apiKey});
   }}>
    <div className={options.platform?undefined:styles.fields}>
     <label>渠道名称<input name="name" defaultValue={name} required maxLength={128}/></label>
     {!options.platform&&selected!==enterpriseBailianCatalogTemplate&&<label>账号备注（选填）<input name="account" maxLength={128} placeholder="如运营团队"/></label>}
    </div>
    <Address template={selected} globalOnly={!options.platform&&!options.grsai} presetBaseUrl={chosen.registrationBaseUrl} error={selected==="platform-bailian-text-setup-v1"||selected===enterpriseBailianCatalogTemplate?addressError:undefined} onChange={()=>setAddressError(undefined)}/>
    <div>
     <label>服务密钥<input type="password" name="apiKey" autoComplete="new-password" spellCheck={false} required maxLength={4096} disabled={disabled} placeholder="填写服务商提供的 API Key"/></label>
     <small>{options.platform&&(storageOnly||selected==="openai-mini-v1")?"支持目录查询的账号保存后会自动读取型号和公开参考价，不会自动测试或向企业开放。":
      !options.platform&&(storageOnly||selected==="openai-mini-v1"||selected===enterpriseBailianCatalogTemplate||selected==="grsai-product-image-v1"&&options.grsaiGlobal)?
       "支持目录查询且有权限时，保存后会自动读取型号和公开参考价，不会自动测试或选用。":
       "保存时不会调用模型。使用此渠道时，密钥和请求内容会发往上方地址。"}{selected==="openai-compatible-mini-v1"?"当前仅支持 "+openAIQueryModel+"。":""}</small>
    </div>
    {feedback}
    <footer className={styles.end}>
     <button type="button" className={styles.button} disabled={busy} onClick={onCancel}>取消</button>
     <button type="submit" className={styles.primary} disabled={disabled}>{busy?"正在保存…":storageOnly?"保存并查看渠道":"保存并继续"}<ArrowRight size={16}/></button>
    </footer>
   </form>
   {profile&&<details className={styles.catalogNotes}><summary>查看提供方公开能力</summary><ServiceSummary profile={profile}/></details>}
  </div>:<div className={options.platform?platformUI.catalogSurface:styles.panel}>
   {!options.platform&&<ProviderSteps step={1}/>}
   {options.platform?<><div className={platformUI.catalogTools}>{catalogContent}</div>
    <p className={platformUI.capabilityNote}><Info size={15} aria-hidden/>标签是提供方公开能力，不代表硕米已接入或已对企业开放。</p>
   </>:catalogContent}
   {choice&&<p role="alert">当前已无法添加刚才选择的提供方，请重新选择。</p>}
   {available.length>0&&(options.platform?<section className={platformUI.available} aria-label="当前可添加的提供方">
    <h2>当前可添加 <span>{available.length}</span></h2>
    <div className={platformUI.catalogGrid}>{available.map(renderCard)}</div>
   </section>:<div className={styles.catalog} aria-label="当前可添加的提供方">{available.map(renderCard)}</div>)}
   {publicOnly.length>0&&(browsingPublic?<section aria-label="仅供查询公开能力"><p className={styles.catalogLabel}>以下提供方当前无法添加</p>
    <div className={options.platform?platformUI.catalogGrid:styles.catalog}>{publicOnly.map(renderCard)}</div></section>:
    <details className={styles.catalogNotes}><summary>其他提供方 · 仅供查询公开能力（{publicOnly.length}）</summary>
     <div className={options.platform?platformUI.catalogGrid:styles.catalog}>{publicOnly.map(renderCard)}</div></details>)}
   {!matches.length&&<div className={styles.empty}><b>没有匹配的提供方</b>
    <button className={styles.button} type="button" onClick={()=>{setFilter("全部");setQuery("")}}>清空筛选</button></div>}
   {feedback}
   {!options.platform&&<p className={styles.fine}><Info size={17}/>标签展示提供方公开能力，不代表硕米已接入；能否添加、哪些型号可用，请以账号和型号权限为准。</p>}
  </div>}
 </section>;
}
