"use client";

import Link from "next/link";
import {useQuery} from "@tanstack/react-query";
import {Boxes,ChevronRight,Globe,ImageIcon,ScanEye,Tag,type LucideIcon} from "lucide-react";
import type {z} from "zod";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {routeCurrent,type PriceInput} from "@/lib/contracts/model-route-pricing";
import {currentPlatformProductImageDefault,platformChannelList} from "@/lib/contracts/platform-model-channels";
import {platformModelPricesPath,platformModelServicesPath,platformMultimodalModelsPath,
 platformProductImagesPath,platformSearchServicesPath} from "@/lib/contracts/model-services-navigation";
import {searchKeyResponse,searchPlatformResponse} from "@/lib/contracts/web-search";
import {currentExchangeRate,pricePeriod} from "./model-price-period";
import {platformImageSettingsEntries} from "./platform-image-settings-entries";
import styles from "./platform-settings-overview.module.css";

type Channels=z.infer<typeof platformChannelList>["channels"];
type ImageDefault=z.infer<typeof currentPlatformProductImageDefault>["result"];
type State={label:string;description:string;tone:"normal"|"attention"|"muted"};
const state=(label:string,description:string,tone:State["tone"]="muted"):State=>({label,description,tone});
const pending=state("正在读取","正在核对现有设置。");
const unknown=state("状态待确认","暂时无法确认配置，请在服务设置中核对。","attention");

export function platformImageOverviewState(rows:Channels,prices:PriceInput["prices"],fx:PriceInput["fx"],now:number,
 entries:{policy:ImageDefault;mode:"planning"|"openai"|"grsai"}[]):State {
 const stages=entries.map(({policy,mode})=>{
  const x=platformImageSettingsEntries(rows,prices,now,mode);
  if(!x.imageChannels.length)return {policy,x,stage:x.officialChannels.length?1:0};
  if(!x.imagePrices.length)return {policy,x,stage:2};
  if(!policy.enabled)return {policy,x,stage:3};
  if(!x.imageChannels.some(c=>c.connectionId===policy.connectionId))return {policy,x,stage:1};
  const price=x.pricesFor(policy.connectionId).find(p=>p.id===policy.priceId);
  if(!price)return {policy,x,stage:2};
  if(price.currency!=="CNY"&&!currentExchangeRate(fx,price.currency,now))return {policy,x,stage:4};
  return {policy,x,stage:5};
 });
 const max=Math.max(0,...stages.map(x=>x.stage));
 if(max===5)return state("已发布配置","已设置默认渠道，参考价和汇率齐全；是否可用以对应企业和服务核验为准。","normal");
 if(max===4)return state("已配连接 · 待补汇率","默认服务已有参考价，需配有效汇率。","attention");
 if(max===3)return state("已配连接 · 未设默认","已有适用参考价，可在服务设置中选择默认渠道。","attention");
 if(max===2)return state("已配连接 · 缺参考价","已保存服务连接，暂无该服务适用的参考价。","attention");
 if(max===1)return state("渠道尚未就绪","检查已有连接是否启用并保存了密钥。","attention");
 return state("未开通","尚未配置此项服务。");
}

type Props={scope:ModelRouteScope;member:string;disabled?:boolean};
export function PlatformSettingsOverview({scope,member,disabled=false}:Props){
 const canRead=!!member&&!disabled;
 function checkOrganization<T extends {organizationId:string}>(value:T) {
  if(value.organizationId!==scope.organizationId)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
  return value;
 }
 function checkMembership<T extends {organizationId:string;actorId:string;memberId:string}>(value:T){
  if(value.actorId!==scope.userId||value.memberId!==member)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
  return checkOrganization(value);
 }
 const read={enabled:canRead,retry:false as const,gcTime:0,refetchOnWindowFocus:false as const};
 const channels=useQuery({...read,queryKey:["model-services",scope,"platform-channels",member],queryFn:({signal})=>
  modelRouteRequest(scope,"/platform-channels",platformChannelList,{signal}).then(checkOrganization)});
 const prices=useQuery({...read,queryKey:["model-services",scope,"prices",member],queryFn:({signal})=>modelRouteRequest(scope,"/platform-prices",routeCurrent,{signal})});
 const defaults=useQuery({...read,queryKey:["platform-settings-overview",scope,member,"image-defaults"],queryFn:async({signal})=>{
  const paths=["/platform-product-image-planning-default","/platform-product-image-default","/platform-product-image-grsai"] as const;
  return await Promise.allSettled(paths.map(path=>modelRouteRequest(scope,path,currentPlatformProductImageDefault,{signal}).then(checkOrganization)));
 }});
 const search=useQuery({...read,queryKey:["platform-settings-overview",scope,member,"search"],queryFn:async({signal})=>{
  const values=await Promise.all([
   modelRouteRequest(scope,"/search/platform",searchPlatformResponse,{signal}).then(checkMembership),
   modelRouteRequest(scope,"/search/platform-key",searchKeyResponse,{signal}).then(checkMembership),
  ]); return {setting:values[0].result,key:values[1].result};
 }});
 const snapshot=prices.data?.revision?.payload.platformPrices;
 const now=prices.dataUpdatedAt;
 const activePrices=snapshot?.prices.filter(x=>pricePeriod(x,now)==="current")??[];
 const missingFx=[...new Set(activePrices.map(x=>x.currency).filter(c=>c!=="CNY"&&!currentExchangeRate(snapshot?.fx??[],c,now)))];
 const routes=channels.data?.channels??[];
 const connections=routes.filter(x=>x.connection.enabled&&x.connection.keyPresent).length;
 function image(rows:number[]):State {
  if(!canRead||channels.isError||prices.isError||defaults.isError)return unknown;
  if(!channels.data||!prices.data||!defaults.data)return pending;
  const modes=["planning","openai","grsai"] as const;
  const confirmed=rows.flatMap(i=>{const found=defaults.data?.[i];return found?.status==="fulfilled"?[{policy:found.value.result,mode:modes[i]}]:[];});
  if(!confirmed.length)return unknown;
  const answer=platformImageOverviewState(routes,snapshot?.prices??[],snapshot?.fx??[],now,confirmed);
  if(confirmed.length===rows.length)return answer;
  return answer.label==="已发布配置"?state("部分已发布 · 状态待确认","一项服务已发布配置，另一项暂时无法确认。","attention"):unknown;
 }
 const searchDisabled=search.error instanceof ModelRouteError&&search.error.code==="SEARCH_NOT_ENABLED";
 const searchState=!canRead?unknown:searchDisabled?state("未开通","平台搜索服务尚未开通。"):search.isError?unknown:!search.data?pending:
  search.data.key.enabled&&search.data.key.keyPresent&&search.data.setting.published
   ?state("已发布配置","已发布企业范围和使用上限；是否可用以实际服务为准。","normal")
   :search.data.key.enabled&&search.data.key.keyPresent
    ?state("已配连接 · 未发布","需配置适用企业和使用上限。","attention")
    :state("未开通","尚未启用搜索渠道或保存密钥。");
 const priceState=!canRead||prices.isError?unknown:!prices.data?pending:activePrices.length
  ?missingFx.length?state("有参考价 · 待补汇率",`${missingFx.join("、")} 暂无有效汇率。`,"attention")
   :state("已配置",`${activePrices.length} 项生效参考价，所需汇率已配置。`,"normal")
  :state("未配置","尚无生效参考价。");
 const cards:{label:string;href:string;icon:LucideIcon;state:State}[]=[
  {label:"提供方模型",href:platformModelServicesPath+"?section=providers",icon:Boxes,state:!canRead||channels.isError?unknown:!channels.data?pending:
   connections?state("已配连接",`${connections} 个渠道已启用并保存密钥；型号是否可用以各自设置为准。`,"normal"):state("未配置","尚无启用且已保存密钥的渠道。")},
  {label:"看图分析",href:platformMultimodalModelsPath,icon:ScanEye,state:image([0])},
  {label:"生图与图片编辑",href:platformProductImagesPath,icon:ImageIcon,state:image([1,2])},
  {label:"联网搜索",href:platformSearchServicesPath,icon:Globe,state:searchState},
  {label:"参考价格与汇率",href:platformModelPricesPath,icon:Tag,state:priceState},
 ];
 return <section className={styles.overview} aria-label="平台服务总览">
  <h2>服务总览</h2>
  <ul>{cards.map(({label,href,icon:Icon,state:s})=><li key={href}>
   <Link href={href} prefetch={false} className={styles.card}>
    <span className={styles.icon}><Icon size={19} aria-hidden="true"/></span>
    <span className={styles.copy}><strong>{label}</strong><span>{s.description}</span></span>
    <span className={styles.status} data-tone={s.tone}>{s.label}</span>
    <ChevronRight size={15} aria-hidden="true"/>
   </Link>
  </li>)}</ul>
 </section>;
}
