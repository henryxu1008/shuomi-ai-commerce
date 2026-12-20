"use client";

import {Boxes,CircleHelp,Globe,ImageIcon,MessageSquare,Paintbrush,ScanEye} from "lucide-react";
import type {PlatformServiceType} from "@/lib/contracts/model-services-navigation";
import styles from "./platform-service-types.module.css";

const capabilities=["text","vision","generation","editing"] as const;
export type ModelCategory=Exclude<PlatformServiceType,"search">;
const labels={
 all:"全部模型",text:"文本模型",vision:"看图理解",generation:"图片生成",editing:"图片编辑",search:"联网搜索",unknown:"类型待确认",
};
const icons={all:Boxes,text:MessageSquare,vision:ScanEye,generation:ImageIcon,editing:Paintbrush,search:Globe,unknown:CircleHelp};
export const categoryLabel=(value:PlatformServiceType)=>labels[value];

export function modelCategories(abilities?:readonly string[]){
 return capabilities.filter(ability=>abilities?.includes(ability));
}

export function matchesCategory(abilities:readonly string[]|undefined,category:ModelCategory){
 if(category==="all")return true;
 const recognized=modelCategories(abilities);
 return category==="unknown"?!recognized.length:recognized.includes(category);
}

export function abilityLabel(abilities?:readonly string[]){
 return modelCategories(abilities).map(categoryLabel).join(" · ")||labels.unknown;
}

export function changePlatformCategory(next:PlatformServiceType){
 const url=new URL(window.location.href);
 if(next==="all")url.searchParams.delete("serviceType");
 else url.searchParams.set("serviceType",next);
 window.history.pushState(null,"",url.pathname+url.search+url.hash);
}

type Props={
 items?:readonly (readonly string[]|undefined)[];
} & ({includeSearch:true;value:PlatformServiceType;onChange:(value:PlatformServiceType)=>void}|
 {includeSearch?:false;value:ModelCategory;onChange:(value:ModelCategory)=>void});

export function ModelCategoryFilter(props:Props){
 const types:PlatformServiceType[]=["all",...capabilities];
 if(props.includeSearch)types.push("search");
 types.push("unknown");
 return <div className={styles.tabs} role="group" aria-label={props.includeSearch?"平台服务类型":"模型分类"}>
  {types.map(type=>{
   const Icon=icons[type];
   const count=type==="search"?undefined:props.items?.filter(abilities=>matchesCategory(abilities,type)).length;
   return <button key={type} type="button" aria-pressed={type===props.value} onClick={()=>{
    if(type===props.value)return;
    if(type!=="search")props.onChange(type);
    else if(props.includeSearch)props.onChange(type);
   }}>
    <Icon size={16} aria-hidden/>{labels[type]}{count!==undefined&&<small aria-hidden>{count}</small>}
   </button>;
  })}
 </div>;
}
