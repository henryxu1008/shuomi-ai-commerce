import type {ReactNode} from "react";
import type {ModelServiceCategory} from "@/lib/contracts/model-services-navigation";
import type {ModelOption} from "@/lib/contracts/model-route-pricing";
import {CategoryIcon,StatePill} from "./model-workspace";
import styles from "./model-workspace.module.css";

type ChoiceSource = ModelOption["source"];
type FeeFact = Pick<ModelOption,"source"|"billingMode">;
export function serviceSourceLabel(source:ChoiceSource) {
 return source==="platform"?"平台提供":source==="enterprise"?"企业自有":"来源待确认";
}

export function businessFeeLabel(model?:FeeFact) {
 if (model?.source==="platform"&&model.billingMode==="platform_points") return "从企业的硕米点数扣除";
 if (model?.source==="enterprise"&&model.billingMode==="usage_only") return "企业向服务商付费，不扣硕米点数";
 return "费用待确认";
}

function emptySource(source:ChoiceSource,forDefault:boolean) {
 if(source==="enterprise")return forDefault?
  "当前没有可设为企业默认的自有型号。请在自有型号中核对文字测试和适用范围。":
  "此用途暂无自有型号。请在自有型号中核对对应能力的测试结果和适用范围。";
 return forDefault?
  "当前没有可设为企业默认的平台型号。仅支持部分用途的型号可按业务选用，或联系平台管理员核对开放范围。":
  "此用途暂无平台型号。请改选自有型号，或联系平台管理员核对该用途和企业开放范围。";
}

export function SourceChoiceGroups({options,render,preferred,filtering,forDefault=false}:{
 options:ModelOption[];preferred?:ModelOption;filtering:boolean;forDefault?:boolean;render:(option:ModelOption)=>ReactNode;
}) {
 const groups=[{source:"platform",label:"平台已开放"},{source:"enterprise",label:"企业自有"},{source:undefined,label:"来源待确认"}] as const;
 const ordered=preferred?[...groups].sort((a,b)=>Number(b.source===preferred.source)-Number(a.source===preferred.source)):groups;
 return <div className={styles.sourceGroups}>{ordered.flatMap(({source,label})=>{
  const items=options.filter(option=>option.source===source);
  if(preferred)items.sort((a,b)=>Number(b===preferred)-Number(a===preferred));
  return !items.length&&(source===undefined||filtering)?[]:[<section key={label} aria-label={label}>
   <h4>{label}</h4>
   {items.length?items.map(render):<p>{emptySource(source,forDefault)}</p>}
  </section>];
 })}</div>;
}

export function BusinessServiceRow({title,description,category,identity,source,fee,showBilling=true,status,attention,ready,note,action}:{
 title:string;description?:string;category:ModelServiceCategory;identity:ReactNode;
 source?:ChoiceSource;fee?:string;showBilling?:boolean;status:string;note?:string;attention?:boolean;ready?:boolean;action?:ReactNode;
}) {
 return <tr>
  <th scope="row"><div className={styles.identity}><CategoryIcon category={category}/><div><strong>{title}</strong>{description&&<small>{description}</small>}</div></div></th>
  <td>{identity}</td>
  <td>{showBilling?<><strong className={styles.source} data-source={source}>{serviceSourceLabel(source)}</strong><small>{fee??"费用待确认"}</small></>:"—"}</td>
  <td><StatePill ready={ready} attention={attention}>{status}</StatePill>{note&&<small>{note}</small>}</td>
  <td>{action??<span aria-label="暂不可操作">—</span>}</td>
 </tr>;
}
