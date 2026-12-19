"use client";

import Link from "next/link";
import type {ReactNode} from "react";
import {useQuery} from "@tanstack/react-query";
import {ChevronRight,MessageSquare,FileText,type LucideIcon} from "lucide-react";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {platformChannelList} from "@/lib/contracts/platform-model-channels";
import {platformModelServicesPath} from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref} from "@/lib/contracts/provider-workspace-navigation";
import styles from "./platform-settings-overview.module.css";

type State={label:string;description:string;tone:"normal"|"attention"|"muted";models?:string[]};
const state=(label:string,description:string,tone:State["tone"]="muted"):State=>({label,description,tone});
const pending=state("正在读取","正在核对现有设置。");
const unknown=state("状态待确认","暂时无法确认配置，请到对应提供方核对。","attention");

type Props={scope:ModelRouteScope;member:string;disabled?:boolean;storeApproval?:ReactNode;titleApproval?:ReactNode};
export function PlatformSettingsOverview({scope,member,disabled=false,storeApproval,titleApproval}:Props){
 const canRead=!!member&&!disabled;
 function checkOrganization<T extends {organizationId:string}>(value:T) {
  if(value.organizationId!==scope.organizationId)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
  return value;
 }
 const read={enabled:canRead,retry:false as const,gcTime:0,refetchOnWindowFocus:false as const};
 const channels=useQuery({...read,queryKey:["model-services",scope,"platform-channels",member],queryFn:({signal})=>
  modelRouteRequest(scope,"/platform-channels",platformChannelList,{signal}).then(checkOrganization)});
 const routes=canRead&&!channels.isError?channels.data?.channels??[]:[];
 const textPending=!canRead||channels.isError?unknown:!channels.data?pending:null;
 // Only named, purpose-specific evidence can identify models here. An account,
 // catalog entry or even a text probe is not a default for ordinary Chat.
 const taskAccounts=routes.flatMap(row=>{
  if(!row.connection.enabled||!row.connection.keyPresent)return [];
  const models=row.registeredText?.models??row.publication?.textModels??[];
  return models.filter(({model})=>row.planningAvailable?.includes(model)||row.sellingPointsAvailable?.includes(model)||
   row.verifiedPurposes?.some(proof=>proof.model===model&&proof.purposes.some(p=>
    p==="aiworkbench_chat_plan"||p==="aiworkbench_project_plan"||p.startsWith("product.content."))))
   .map(({model})=>({accountId:row.connection.connectionId,label:row.connection.registration?.name?row.connection.registration.name+" · "+model:model}));
 });
 const providerHref=platformModelServicesPath+"?section=providers";
 const chatAccounts=routes.filter(row=>row.connection.enabled&&row.connection.keyPresent&&row.plainChatVerificationAvailable).map(row=>row.connection.connectionId);
 const textDestination=(ids:string[])=>{
  const [only,...others]=[...new Set(ids)];
  return only&&!others.length?providerWorkspaceHref("platform",{step:"detail",connectionId:only}):providerHref;
 };
 const cards:{label:string;href:string;action:string;icon:LucideIcon;state:State;approval?:ReactNode}[]=[
  {label:"普通聊天",href:textDestination(chatAccounts),action:"核对聊天型号",icon:MessageSquare,approval:storeApproval,
   state:textPending??state("未能确认型号","平台总览不提供企业选用的普通聊天型号。可到提供方的型号详情核对是否接入此用途；实际选用在企业模型配置查看。")},
  {label:"任务与文案",href:textDestination(taskAccounts.map(x=>x.accountId)),action:"核对任务与文案型号",icon:FileText,approval:titleApproval,
   state:textPending??(taskAccounts.length?{...state("已有用途核验","以下型号有部分任务或文案用途的核验记录，不代表已为企业开通。","normal"),models:taskAccounts.map(x=>x.label)}:
    state("未能确认型号","到型号详情核对任务规划、标题、描述和卖点；不同用途需分别核对。"))},
 ];
 return <section className={styles.overview} aria-label="平台文本用途记录">
  <h2>文本用途记录</h2>
  <ul className={styles.grid}>{cards.map(({label,href,action,icon:Icon,state:s,approval})=><li key={label} className={styles.card}>
   <div className={styles.header}>
    <span className={styles.icon}><Icon size={19} aria-hidden="true"/></span>
    <h3>{label}</h3>
    <span className={styles.status} data-tone={s.tone}>{s.label}</span>
   </div>
   <p>{s.description}</p>
   {!!s.models?.length&&<p className={styles.models}>{[...new Set(s.models)].join("；")}</p>}
   <Link href={href} prefetch={false} className={styles.action}>{action}<ChevronRight size={15} aria-hidden="true"/></Link>
   {approval&&<div className={styles.approval}>{approval}</div>}
  </li>)}</ul>
 </section>;
}
