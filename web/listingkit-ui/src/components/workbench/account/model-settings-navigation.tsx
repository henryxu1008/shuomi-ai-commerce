"use client";

import Link from "next/link";
import {useState} from "react";
import {useSearchParams} from "next/navigation";
import {ArrowLeft,BookOpen,Boxes,Clock3,Globe,ImageIcon,LayoutGrid,Link2,MessageSquareText,Server,SlidersHorizontal} from "lucide-react";
import {modelServicesPath,platformModelServicesPath,platformServiceTypeFromQuery,platformWorkspaceType,readPlatformModelSection,withPlatformServiceType} from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import {AccountDialog} from "./account-dialog";
import chrome from "./model-settings-navigation.module.css";

export function PlatformSettingsBreadcrumb(){
 const query=useSearchParams();
 return readPlatformModelSection({section:query.get("section"),setup:query.get("setup")})==="providers"?"提供方模型":"平台模型与服务";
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
 const serviceType=platformSection==="overview"&&search.get("section")==="chat-features"?"text":platformWorkspaceType(platformSection,platformServiceTypeFromQuery(search));
 const groups=platform?[
  {label:"平台设置",items:[
   {id:"overview",label:"平台模型与服务",href:withPlatformServiceType(platformModelServicesPath,serviceType),Icon:Server},
   {id:"providers",label:"提供方模型",href:withPlatformServiceType(providerWorkspaceHref("platform",{step:"list"}),serviceType),Icon:Boxes},
  ]},
 ]:[
  {label:"模型与服务",items:[
   ...(configure?[{id:"overview",label:"使用概览",href:modelServicesPath,Icon:LayoutGrid}]:[]),
   ...(manage?[{id:"providers",label:"服务提供方",href:enterprise("providers"),Icon:Link2}]:[]),
   ...(channels?[{id:"provider-models",label:"提供方模型",href:enterprise("provider-models"),Icon:Boxes}]:[]),
  ]},
  {label:"模型设置",items:[
   ...(configure?[
    {id:"purposes",label:"按业务选模型",href:enterprise("purposes"),Icon:SlidersHorizontal},
    {id:"text",label:"企业文本模型",href:enterprise("text"),Icon:MessageSquareText},
    {id:"images",label:"商品图片模型",href:enterprise("images"),Icon:ImageIcon},
   ]:[]),
   ...(configure||credentials&&channels?[{id:"search",label:"联网搜索",href:enterprise("search"),Icon:Globe}]:[]),
  ]},
  {label:"管理",items:configure?[{id:"history",label:"变更记录",href:enterprise("history"),Icon:Clock3}]:[]},
 ];
 const selected=platform?(platformSection==="providers"?"providers":"overview"):
  enterpriseView==="overview"&&!configure&&manage?"providers":enterpriseView;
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
     <p>在「提供方模型」里选择已添加的文本型号，点击「测试模型」。测试通过并确认价格适用后，点击「设置开放企业」。</p>
     <p>在「提供方模型」选择或连接账号，再在账号内添加型号。只保存密钥不会开通任何业务用途。</p></>:<>
     <h3>从使用场景开始</h3>
     <p>在「按业务选模型」查看各用途的来源、费用和选用状态。普通聊天和任务规划可以共用 Chat 模型。普通聊天单独指定自有账号时，优先用该账号。</p>
     <h3>使用企业自己的账号</h3>
     <p>在「服务提供方」保存账号，在「提供方模型」管理型号。只保存账号不会切换企业默认模型。</p></>}
    <h3>费用怎么算？</h3>
    <p>使用企业自有账号，由服务商向企业结算。使用平台计费的模型，按实际用量和适用价格结算。1 AI 点等于 ¥0.01。</p>
   </div>
  </AccountDialog>}</>;
}
