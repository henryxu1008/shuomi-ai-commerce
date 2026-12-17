"use client";

import Link from "next/link";
import {useSearchParams} from "next/navigation";
import {ArrowLeft,Boxes,Building2,Clock3,Globe,ImageIcon,LayoutGrid,Link2,MessageSquareText,Server,SlidersHorizontal,Tag} from "lucide-react";
import {modelServicesPath,platformModelServicesPath,platformModelPricesPath,platformMultimodalModelsPath,platformProductImagesPath,platformSearchServicesPath,readPlatformModelSection} from "@/lib/contracts/model-services-navigation";
import styles from "./model-route-pricing.module.css";

export function ModelSettingsSidebar({platform,permissions,onNavigate,label}:{platform:boolean;permissions:string[];onNavigate?:()=>void;label:string}) {
 const search=useSearchParams();
 const enterpriseView=search.get("view")??"overview";
 const platformSection=readPlatformModelSection({section:search.getAll("section").length===1?search.get("section"):undefined,setup:search.getAll("setup").length===1?search.get("setup"):undefined});
 const enterprise=(view:string)=>modelServicesPath+"?view="+view;
 const configure=permissions.includes("workbench.agent.configure");
 const manageModels=permissions.includes("workbench.ai.channels.manage");
 const manage=permissions.includes("workbench.ai.credentials.manage")||permissions.includes("workbench.ai.channels.manage");
 const groups=platform?[
  {label:"平台设置",items:[
   {id:"overview",label:"服务总览",href:platformModelServicesPath,Icon:Server},
   {id:"providers",label:"提供方模型",href:platformModelServicesPath+"?section=providers",Icon:Boxes},
   {id:"prices",label:"参考价格与汇率",href:platformModelPricesPath,Icon:Tag},
   {id:"multimodal",label:"看图分析",href:platformMultimodalModelsPath,Icon:ImageIcon},
   {id:"images",label:"生图与图片编辑",href:platformProductImagesPath,Icon:ImageIcon},
   {id:"search",label:"联网搜索",href:platformSearchServicesPath,Icon:Globe},
  ]},
 ]:[
  {label:"模型与服务",items:[
   {id:"overview",label:"使用概览",href:modelServicesPath,Icon:LayoutGrid},
   ...(manage?[{id:"providers",label:"自有服务账号",href:enterprise("providers"),Icon:Link2}]:[]),
   ...(manageModels?[{id:"provider-models",label:"自有账号可用模型",href:enterprise("provider-models"),Icon:Boxes}]:[]),
  ]},
  {label:"模型设置",items:configure?[
   {id:"purposes",label:"按业务选模型",href:enterprise("purposes"),Icon:SlidersHorizontal},
   {id:"text",label:"企业文本模型",href:enterprise("text"),Icon:MessageSquareText},
   {id:"images",label:"商品图片模型",href:enterprise("images"),Icon:ImageIcon},
   {id:"search",label:"联网搜索",href:enterprise("search"),Icon:Globe},
   {id:"history",label:"变更记录",href:enterprise("history"),Icon:Clock3},
  ]:[]},
  ...(permissions.includes("listingkit.platform_admin")?[{label:"管理",items:[{id:"platform",label:"平台模型与服务",href:platformModelServicesPath,Icon:Building2}]}]:[]),
 ];
 const selected=platform?platformSection:enterpriseView;
 return <nav className={styles.modelNavigation} aria-label={label}>
  <Link href={platform?modelServicesPath:"/workbench/account/organization"} prefetch={false} onClick={onNavigate}><ArrowLeft size={17} aria-hidden="true"/><span>{platform?"返回企业视角":"返回企业空间"}</span></Link>
  {groups.filter(group=>group.items.length).map(group=><div key={group.label}>
   <p>{group.label}</p>
   {group.items.map(({id,label:caption,href,Icon})=><Link key={id} href={href} prefetch={false} onClick={onNavigate} aria-current={selected===id?"page":undefined}><Icon size={18} aria-hidden="true"/><span>{caption}</span></Link>)}
  </div>)}
 </nav>;
}
