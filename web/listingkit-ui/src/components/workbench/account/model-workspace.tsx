"use client";

import {useState, type ReactNode} from "react";
import Link from "next/link";
import {useQuery} from "@tanstack/react-query";
import {ChevronRight, CircleHelp, Globe2, ImagePlus, MessagesSquare, ScanEye, SlidersHorizontal} from "lucide-react";
import {readWorkspace} from "./model-workspace-data";
import {type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {currentModelPurposes, currentImagePurposeChoices, currentRegisteredChat, type ModelPurposeRow} from "@/lib/contracts/platform-model-channels";
import {modelServicesPath, type ModelServiceCategory} from "@/lib/contracts/model-services-navigation";
import {modelChannelLabel, type ModelOption} from "@/lib/contracts/model-route-pricing";
import {AccountDialog} from "./account-dialog";
import {ProviderMark} from "./common-model-providers";
import {isVisionPreset} from "./model-unavailable-reasons";
import panel from "./model-workspace.module.css";

export const defaultsInfo = {
 text: {title:"企业默认文本模型",description:"Chat 和商品业务",Icon:MessagesSquare},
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

export function countableImageChoice(choice:{selected?:unknown;option?:unknown}) {
 return !!(choice.selected||choice.option);
}

// The planning row still carries the original plain-chat fallback. Only an
// existing override is editable (clear only) when unified Chat is enabled.
export function purposeSettings(rows:ModelPurposeRow[]) {
 const unified=rows.some(row=>row.purpose==="commerce.goal.decision");
 return {unified,rows:unified?rows.filter(row=>row.purpose!=="aiworkbench_chat_plan"||row.specified):rows};
}

export function purposeUnconfigured(row:ModelPurposeRow) {
 if(row.separateTitleSettings)return Object.values(row.separateTitleSettings).some(item=>!item.current);
 // A general text default can be returned for reference even when it cannot serve commerce.
 return !row.specified&&!row.artworkNeedsConfirmation&&!row.combinedNeedsConfirmation&&
  (!row.current||isVisionPreset(row.current)||row.purpose==="commerce.goal.decision"&&!row.current.ready);
}
export function purposeFollowsDefault(row:ModelPurposeRow) {
 return row.purpose!=="image.generation.default"&&!row.specified&&!!row.current&&!purposeUnconfigured(row);
}
export function purposeNeedsAttention(row:ModelPurposeRow,sharedChat:boolean) {
 if(row.separateTitleSettings)return Object.values(row.separateTitleSettings).some(item=>item.current&&!item.current.ready);
 return !!row.artworkNeedsConfirmation||!!row.combinedNeedsConfirmation||
  !!row.current&&!purposeUnconfigured(row)&&(!row.current.ready||sharedChat&&row.purpose==="aiworkbench_chat_plan"&&!row.current.plainChatReady);
}

type PurposeScope = {
 imageDefaults?:boolean;
 plainChat?:boolean;
 scope:ModelRouteScope;
 text?:boolean;
 image?:boolean;
 category?:Exclude<ModelServiceCategory,"search">;
};

export function PurposeShortcut({scope,text,image,category,plainChat,imageDefaults}:PurposeScope) {
 // Reuse the verified read models and cache keys of the two editors. No count
 // is inferred from the catalogue, or shown while either response is missing.
 // Manual reference-image editing is published with the general business purposes.
 const usePurposes=!!text;
 const useImages=!!image&&category!=="text";
 const normal=useQuery({queryKey:["model-services",scope,"model-purposes"],
  queryFn:({signal})=>readWorkspace(scope,"/enterprise/model-purposes",currentModelPurposes,{signal}),
  enabled:usePurposes,retry:false,gcTime:0,refetchOnWindowFocus:false});
 const images=useQuery({queryKey:["model-services",scope,"image-purpose-choices"],
  queryFn:({signal})=>readWorkspace(scope,"/enterprise/image-purpose-choices",currentImagePurposeChoices,{signal}),
  enabled:useImages,retry:false,gcTime:0,refetchOnWindowFocus:false});
 const chat=useQuery({queryKey:["model-services",scope,"registered-chat"],
  queryFn:({signal})=>readWorkspace(scope,"/enterprise/registered-chat",currentRegisteredChat,{signal}),
  enabled:!!plainChat,retry:false,gcTime:0,refetchOnWindowFocus:false});
 if(!usePurposes&&!useImages&&!plainChat)return null;
 const catalog=usePurposes?normal.data?.view.rows??[]:[];
 const settings=purposeSettings(catalog);
 const rows=settings.rows.filter(row=>(!category||category===row.category)&&(!imageDefaults||row.category!=="image-generation"));
 const selections=useImages?images.data?.view.choices.filter(row=>
  (!category||(row.purpose==="product.image.planning"?"multimodal":"image-generation")===category)
  &&countableImageChoice(row))??[]:[];
 const override=plainChat?chat.data?.view.current:undefined;
 const plan=catalog.find(row=>row.purpose==="aiworkbench_chat_plan");
 const separate=plainChat&&(!!override||settings.unified||!plan);
 const fallback=settings.unified&&separate&&!override?plan?.current:undefined;
 const pinned=rows.filter(row=>row.specified).length+selections.filter(row=>row.selected).length+Number(!!override);
 const generation=rows.find(row=>row.purpose==="image.generation.default"&&!row.specified);
 const total=rows.length+selections.length+Number(!!separate);
 const unconfigured=rows.filter(row=>row!==generation&&purposeUnconfigured(row)).length+Number(!!separate&&!override&&!fallback);
 const follow=rows.filter(purposeFollowsDefault).length+selections.filter(row=>!row.selected).length+Number(!!fallback&&!plan?.specified);
 const attention=rows.filter(row=>purposeNeedsAttention(row,!!plainChat&&!override&&!settings.unified)).length+
  selections.filter(row=>row.unavailable).length+Number(!!separate&&(override?!override.ready:!!fallback&&!fallback.plainChatReady));
 const loaded=(!usePurposes||normal.isSuccess&&!normal.isFetching)&&(!useImages||images.isSuccess&&!images.isFetching)&&
  (!plainChat||chat.isSuccess&&!chat.isFetching);
 const failed=usePurposes&&normal.isError||useImages&&images.isError||plainChat&&chat.isError;
 return <Link aria-label="按业务选模型" className={panel.shortcut} href={modelServicesPath+"?view=purposes"} prefetch={false}>
  <SlidersHorizontal size={16} aria-hidden/><strong>按业务选模型</strong>
  {loaded&&total>0?<span>{follow>0&&<>{follow} 项跟随默认 · </>}{pinned} 项单独指定{unconfigured>0&&<> · {unconfigured} 项未配置</>}{generation&&<span> · 图片生成{generation.artworkNeedsConfirmation?"待确认":generation.current?.ready?"自动选用":"未设置"}</span>}{attention>0&&<span className={panel.attention}> · {attention} 项待处理</span>}</span>:
   failed?<span>用途状态待确认，前往查看</span>:null}
  <ChevronRight size={16} aria-hidden/>
 </Link>;
}
