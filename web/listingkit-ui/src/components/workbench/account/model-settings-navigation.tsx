"use client";

import Link from "next/link";
import {useState} from "react";
import {useSearchParams} from "next/navigation";
import {ArrowLeft,BookOpen,Boxes,ChartNoAxesCombined,SlidersHorizontal} from "lucide-react";
import {modelServicesPath,platformModelPricesPath,platformModelServicesPath,platformServiceTypeFromQuery,platformWorkspaceType,readPlatformModelSection,withPlatformServiceType} from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import {AccountDialog} from "./account-dialog";
import chrome from "./model-settings-navigation.module.css";

export function PlatformSettingsBreadcrumb(){
 const query=useSearchParams();
 return readPlatformModelSection({section:query.get("section"),setup:query.get("setup")})==="prices"?"用量与费用":"模型管理";
}

export function ModelSettingsNavigation({platform,permissions,onNavigate,label}:{platform:boolean;permissions:readonly string[];onNavigate?:()=>void;label?:string}) {
 const search=useSearchParams();
 const [help,setHelp]=useState(false);
 const purpose=search.get("purpose");
 const enterpriseView=search.get("view")??(purpose==="text"||purpose==="search"?purpose:purpose==="multimodal"||purpose==="image-generation"?"images":"overview");
 const platformSection=readPlatformModelSection({section:search.get("section"),setup:search.get("setup")});
 const enterprise=(view:string)=>modelServicesPath+"?view="+view;
 const configure=permissions.includes("workbench.agent.configure");
 const credentials=permissions.includes("workbench.ai.credentials.manage");
 const channels=permissions.includes("workbench.ai.channels.manage");
 const manage=credentials||channels;
 const serviceType=platformWorkspaceType(platformSection,platformServiceTypeFromQuery(search));
 const modelHome=configure?modelServicesPath:providerWorkspaceHref("enterprise",{step:"list"});
 const groups=platform?[
  {label:"平台设置",items:[
   {id:"manage",label:"模型管理",href:withPlatformServiceType(platformModelServicesPath,serviceType),Icon:Boxes},
   {id:"usage",label:"用量与费用",href:withPlatformServiceType(platformModelPricesPath,serviceType),Icon:ChartNoAxesCombined},
  ]},
 ]:[
  {label:"模型与服务",items:[
   ...(configure||manage?[{id:"manage",label:"模型管理",href:modelHome,Icon:Boxes}]:[]),
   ...(configure?[{id:"defaults",label:"默认模型",href:enterprise("purposes"),Icon:SlidersHorizontal}]:[]),
   ...(permissions.includes("workbench.commercial.read")?[{id:"usage",label:"用量与费用",href:"/workbench/plans/usage",Icon:ChartNoAxesCombined}]:[]),
  ]},
 ];
 const selected=platform?(platformSection==="prices"?"usage":"manage"):
  configure&&["purposes","text","images","history","search"].includes(enterpriseView)?"defaults":"manage";
 const backHref=platform&&(configure||manage)?modelServicesPath:"/workbench/account/organization";
 const backLabel=backHref===modelServicesPath?"返回企业视角":"返回企业空间";
 return <><nav className={chrome.navigation} aria-label={label??(platform?"平台模型配置分区":"企业模型配置分区")}>
  <Link href={backHref} prefetch={false} aria-label={backLabel} title={backLabel} onClick={onNavigate}><ArrowLeft size={17} aria-hidden/><span>{backLabel}</span></Link>
  {groups.filter(group=>group.items.length).map(group=><div className={chrome.group} key={group.label}>
   <p>{group.label}</p>
   {group.items.map(({id,label,href,Icon})=><Link key={id} href={href} prefetch={false} aria-label={label} title={label}
    onClick={onNavigate} aria-current={selected===id?"page":undefined}><Icon size={17} aria-hidden/><span>{label}</span></Link>)}
  </div>)}
  <button type="button" aria-label="配置帮助" title="配置帮助" onClick={()=>setHelp(true)}><BookOpen size={17} aria-hidden/><span>配置帮助</span></button>
 </nav>
 {help&&<AccountDialog title="配置帮助" onClose={()=>setHelp(false)}>
   <div className={chrome.help}>
    {platform?<><h3>怎样向企业开放模型？</h3>
     <p>在「模型管理」选择型号，测试需要的能力。测试通过并确认价格适用后，点「设置开放企业」，勾选企业并保存。</p>
     <p>开放后，企业可以为符合条件的业务选用。不同能力的测试和开放范围分别管理。</p></>:<>
     <h3>从使用场景开始</h3>
     <p>在「默认模型」选择各项能力使用的型号。只有需要例外的业务才单独指定。普通聊天和经营任务共用一个 Chat 模型。</p>
     <h3>使用企业自己的账号</h3>
     <p>在「模型管理」添加账号，选择型号并测试。通过后按可用范围设为默认或指定给业务。保存账号或测试不会自动切换模型。</p></>}
    <h3>费用怎么算？</h3>
    <p>使用企业自有账号，由服务商向企业结算。使用平台计费的模型，按实际用量和适用价格结算。1 AI 点等于 ¥0.01。</p>
   </div>
  </AccountDialog>}</>;
}
