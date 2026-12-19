"use client";

import {useState, type ReactNode} from "react";
import Link from "next/link";
import {useQuery} from "@tanstack/react-query";
import {ChevronRight, CircleHelp, Globe2, ImagePlus, MessagesSquare, ScanEye, SlidersHorizontal} from "lucide-react";
import {readWorkspace} from "./model-workspace-data";
import {type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {currentModelPurposes, currentImagePurposeChoices} from "@/lib/contracts/platform-model-channels";
import {modelServicesPath, type ModelServiceCategory} from "@/lib/contracts/model-services-navigation";
import {modelChannelLabel, type ModelOption} from "@/lib/contracts/model-route-pricing";
import {AccountDialog} from "./account-dialog";
import {ProviderMark} from "./common-model-providers";
import panel from "./model-workspace.module.css";

export const defaultsInfo = {
 text: {title:"企业默认文本模型",description:"任务规划和商品文案",Icon:MessagesSquare},
 multimodal: {title:"图片理解",description:"看图判断与商品分析",Icon:ScanEye},
 "image-generation": {title:"图片生成",description:"补一张缺少的商品图",Icon:ImagePlus},
 search: {title:"联网搜索",description:"Chat 查询公开资料",Icon:Globe2},
};

export const defaultModelEditorId=(category:Exclude<ModelServiceCategory,"search">)=>"enterprise-default-"+category;

export function CategoryIcon({category}:{category:ModelServiceCategory}) {
 const Icon=defaultsInfo[category].Icon;
 return <span className={panel.icon} data-category={category}><Icon size={20} aria-hidden/></span>;
}

export function StatePill({ready,attention,children}:{ready?:boolean;attention?:boolean;children:ReactNode}) {
 return <span className={panel.pill} data-state={ready?"ready":attention?"attention":"neutral"}>{children}</span>;
}

export function ModelName({model,children}:{model:ModelOption;children?:ReactNode}) {
 return <span className={panel.identity}>
  <ProviderMark channel={model.channel}/>
  <span><strong>{model.model==="UNKNOWN"?"原型号暂不可用":model.model}</strong>
   <small>{modelChannelLabel(model.channel,model.channelName)}{children}</small></span>
 </span>;
}

export function modelCost(model?:ModelOption) {
 if(!model?.ready)return "—";
 if(model.billingMode==="usage_only")return "企业自付";
 if(model.billingMode==="platform_points")return "企业硕米点数";
 return "待确认";
}

export function FeeDetails() {
 const [open,setOpen]=useState(false);
 return <>
  <button className={panel.link} type="button" onClick={()=>setOpen(true)}><CircleHelp size={15} aria-hidden/>费用说明</button>
  {open&&<AccountDialog title="费用说明" onClose={()=>setOpen(false)}>
   <dl className={panel.fees}>
    <dt>从企业的硕米点数扣除</dt><dd>只在用途明确采用点数结算时显示。按实际用量和适用价格结算。1 AI 点等于 ¥0.01。参考价格不是最终费用。</dd>
    <dt>企业向服务商付费</dt><dd>已确认由企业自有账号结算时，硕米不扣点数，账单以服务商为准。</dd>
    <dt>待确认</dt><dd>当前还不能确认计费方式，请先核对渠道与价格。未标价不代表免费。</dd>
   </dl>
  </AccountDialog>}
 </>;
}

type PurposeScope = {
 scope:ModelRouteScope;
 text?:boolean;
 image?:boolean;
 category?:Exclude<ModelServiceCategory,"search">;
};

export function PurposeShortcut({scope,text,image,category}:PurposeScope) {
 // Reuse the verified read models and cache keys of the two editors. No count
 // is inferred from the catalogue, or shown while either response is missing.
 const useText=!!text&&category!=="image-generation";
 const useImages=!!image&&category!=="text";
 const normal=useQuery({queryKey:["model-services",scope,"model-purposes"],
  queryFn:({signal})=>readWorkspace(scope,"/enterprise/model-purposes",currentModelPurposes,{signal}),
  enabled:useText,retry:false,gcTime:0,refetchOnWindowFocus:false});
 const images=useQuery({queryKey:["model-services",scope,"image-purpose-choices"],
  queryFn:({signal})=>readWorkspace(scope,"/enterprise/image-purpose-choices",currentImagePurposeChoices,{signal}),
  enabled:useImages,retry:false,gcTime:0,refetchOnWindowFocus:false});
 if(category&&!useText&&!useImages)return null;
 const rows=useText?normal.data?.view.rows.filter(row=>!category||category===row.category)??[]:[];
 const selections=useImages?images.data?.view.choices.filter(row=>
  (!category||(row.purpose==="product.image.planning"?"multimodal":"image-generation")===category)
  &&(row.selected||row.option))??[]:[];
 const pinned=rows.filter(row=>row.specified).length+selections.filter(row=>row.selected).length;
 const total=rows.length+selections.length;
 const loaded=(!useText||normal.isSuccess&&!normal.isFetching)&&(!useImages||images.isSuccess&&!images.isFetching);
 return <Link aria-label="按业务选模型" className={panel.shortcut} href={modelServicesPath+"?view=purposes"} prefetch={false}>
  <SlidersHorizontal size={16} aria-hidden/><strong>按业务选模型</strong>
  {loaded&&total>0&&<span>{total-pinned} 项跟随默认 · {pinned} 项单独指定</span>}
  <ChevronRight size={16} aria-hidden/>
 </Link>;
}
