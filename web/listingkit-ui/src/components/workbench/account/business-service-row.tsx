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

export function SourceChoiceGroups({options,render,preferred}:{options:ModelOption[];preferred?:ModelOption;render:(option:ModelOption)=>ReactNode}) {
 const groups=[{source:"platform",label:"平台已开放"},{source:"enterprise",label:"企业自有"},{source:undefined,label:"来源待确认"}] as const;
 const ordered=preferred?[...groups].sort((a,b)=>Number(b.source===preferred.source)-Number(a.source===preferred.source)):groups;
 return <div className={styles.sourceGroups}>{ordered.flatMap(({source,label})=>{
  const items=options.filter(option=>option.source===source);
  if(preferred)items.sort((a,b)=>Number(b===preferred)-Number(a===preferred));
  return source===undefined&&!items.length?[]:[<section key={label} aria-label={label}>
   <h4>{label}</h4>
   {items.length?items.map(render):<p>没有匹配的型号。</p>}
  </section>];
 })}</div>;
}

export function BusinessServiceRow({title,description,category,identity,source,fee,status,attention,ready,note,action}:{
 title:string;description?:string;category:ModelServiceCategory;identity:ReactNode;
 source?:ChoiceSource;fee?:string;status:string;note?:string;attention?:boolean;ready?:boolean;action?:ReactNode;
}) {
 return <tr>
  <th scope="row"><div className={styles.identity}><CategoryIcon category={category}/><div><strong>{title}</strong>{description&&<small>{description}</small>}</div></div></th>
  <td>{identity}</td>
  <td><strong className={styles.source} data-source={source}>{serviceSourceLabel(source)}</strong><small>{fee??"费用待确认"}</small></td>
  <td><StatePill ready={ready} attention={attention}>{status}</StatePill>{note&&<small>{note}</small>}</td>
  <td>{action??<span aria-label="暂不可操作">—</span>}</td>
 </tr>;
}
