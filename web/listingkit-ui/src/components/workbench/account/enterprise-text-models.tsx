"use client";

import Link from "next/link";
import {useState} from "react";
import {Button} from "@/components/ui/button";
import type {ModelRouteScope} from "@/lib/api/model-route-pricing";
import type {ManagedConnection} from "@/lib/contracts/channel-credentials";
import {enterpriseBailianCatalogTemplate} from "@/lib/contracts/enterprise-bailian-catalog";
import type {EnterpriseTextProvider} from "@/lib/contracts/managed-model-channels";
import {formatCurrencyMicros} from "@/lib/contracts/model-route-pricing";
import {modelServicesPath} from "@/lib/contracts/model-services-navigation";
import {DraftRegistration,textRegistrationOnlyNotice,type RegistrationOutcome} from "./provider-models";
import {PlatformTextDirectoryPicker} from "./provider-directory";
import {ModelAbilities} from "./model-abilities";
import {ModelCategoryFilter,abilityLabel,matchesCategory,type ModelCategory} from "./model-category";
import {PlatformTextTest} from "./platform-text-test";
import styles from "./model-route-pricing.module.css";

type Props={
 scope:ModelRouteScope;member:string;connection:ManagedConnection;provider:EnterpriseTextProvider;
 category?:ModelCategory;onCategoryChange?:(category:ModelCategory)=>void;
 disabled:boolean;canSelect:boolean;consumeFreshKey?:()=>void;
 register:(model:string,revision:string)=>Promise<RegistrationOutcome>;
 refresh:()=>Promise<boolean>;
};

export function EnterpriseTextModels({scope,member,connection,provider,category="all",onCategoryChange,disabled,canSelect,consumeFreshKey,register,refresh}:Props){
 const [picker,setPicker]=useState<"load"|"open">();
 const [selected,setSelected]=useState<string>();
 const {connectionId,revision}=connection,template=connection.registration?.template;
 const openAI=template==="openai-mini-v1",paged=template===enterpriseBailianCatalogTemplate;
 const {models,currency,maxCostMicros,canRegister,commerceActionTestOnly,commerceActionTestEnabled}=provider;
 const matching=models.filter(item=>commerceActionTestEnabled&&category==="text"||matchesCategory(item.abilities,category));
 const current=matching.find(item=>item.model===selected)??matching[0];
 const notice=textRegistrationOnlyNotice(template,"enterprise");
 const unavailable=!connection.enabled||!connection.keyPresent||connection.readOnly;
 const textDirectory={scope,member,owner:"enterprise" as const,ability:commerceActionTestEnabled?"commerce-action-v1" as const:undefined,registered:models.map(item=>({
  name:item.model,ready:item.ready,state:item.ready?"已通过测试":"已登记",
 }))};
 const consumeDirectoryRequest=!disabled&&(consumeFreshKey||picker==="load")?()=>{
  consumeFreshKey?.();setPicker("open");
 }:undefined;
 function close(){consumeFreshKey?.();setPicker(undefined)}
 return <section className={styles.form} aria-label="企业自有型号">
  <div className={styles.sectionHeader}>
   <div><h3>已添加型号（{matching.length}）</h3>
    <p>{commerceActionTestOnly?"企业直接向服务商付费。经营动作测试核实协议与用量，不代表经营用途已可执行。":"企业直接向服务商付费，不扣企业点数。测试不会更改已选模型。"}</p>
   </div>
   {!unavailable&&!picker&&!consumeFreshKey&&<Button variant="outline" disabled={disabled} onClick={()=>setPicker("load")}>获取型号与参考价</Button>}
  </div>
  {unavailable?<p>服务账号未启用或仅可查看，暂时不能添加或测试型号。</p>:
   (picker||consumeFreshKey)&&(canRegister?<DraftRegistration dynamic connection={connection} revision={provider.revision}
    existing={models.map(m=>m.model)} textDirectory={textDirectory} disabled={disabled} bailianDraft={paged}
    consumeDirectoryRequest={consumeDirectoryRequest} register={register} close={close}
    refresh={async added=>{if(!await refresh())throw new Error();if(added){setSelected(added);onCategoryChange?.("all");close()}}}/>:<>
     <p>{models.length>=32?"已达到每个账号 32 个型号的上限。":"当前账号暂时不能添加型号。"}</p>
     <PlatformTextDirectoryPicker {...textDirectory} paged={paged} openAI={openAI} connectionId={connectionId} revision={revision}
      selected={new Set()} disabled={disabled} consumeDirectoryRequest={consumeDirectoryRequest}/>
     <Button variant="outline" onClick={close}>关闭目录</Button>
    </>)}
  {notice&&!picker&&!models.length&&<p>{notice}</p>}
  {onCategoryChange&&<ModelCategoryFilter value={category} onChange={onCategoryChange} items={models.map(item=>item.abilities)}/>}
  {!!models.length&&!matching.length&&<p role="status">该分类暂无已添加型号。</p>}
  {matching.map(item=>{
   const mini=openAI&&(item.model.toLowerCase()==="gpt-5.4-mini"||item.model.toLowerCase().startsWith("gpt-5.4-mini-"));
   const cap=mini?"US$0.000240":(currency==="USD"?"US$":"¥")+formatCurrencyMicros(maxCostMicros);
   const terms="测试会请模型回复 OK。自动查价后"+(openAI?"核对输入、生成回复各一次":"生成一次")+"，单次最多支付 "+cap+"。";
   const strictControls=<div className={styles.sectionHeader}>
     <p>{item.commerceCapacityVerified?"经营动作协议与官方容量已核实；模型可配置，经营任务尚未启用。":item.commerceActionVerified?"经营动作协议已核实；容量与执行资格仍待核实。":"尚未核实经营动作协议。"}</p>
     <div className={styles.actions}>
      {item.commerceCapacityVerified&&canSelect&&!disabled&&<Button variant="outline" size="sm" asChild><Link prefetch={false} href={modelServicesPath+"?view=purposes"}>配置经营用途</Link></Button>}
      <PlatformTextTest owner="enterprise" ability="commerce-action-v1" scope={scope} member={member} connectionId={connectionId}
       revision={revision} model={item.model} modelVersion={item.version} disabled={disabled||!!unavailable}
       terms={"仅发送固定合成测试，不执行任何业务工具。一次输入计数、一次严格动作回复，供应商费用上限 US$"+formatCurrencyMicros(maxCostMicros)+"；不消耗平台积分。"} onVerified={refresh}/>
     </div>
    </div>;
   const controls=<div className={styles.sectionHeader}>
     <p>{item.ready?"测试通过 · 可按业务选用":item.credentialRevision!==revision?"密钥已变更，请重新测试。":notice??"待测试"}</p>
     <div className={styles.actions}>
      {item.ready&&canSelect&&!disabled&&<Button variant="outline" size="sm" asChild>
       <Link prefetch={false} href={modelServicesPath+"?view=purposes"}>按业务选用</Link>
      </Button>}
      {!unavailable&&!notice&&<PlatformTextTest owner="enterprise" scope={scope} member={member} connectionId={connectionId}
       revision={revision} model={item.model} modelVersion={item.version} terms={terms} disabled={disabled} onVerified={refresh}/>}
     </div>
    </div>;
   return <article className={styles.history} key={item.model} aria-label={item.model}>
    {matching.length>1?<Button variant="ghost" className="h-auto max-w-full whitespace-normal break-all"
     aria-expanded={current===item} onClick={()=>setSelected(item.model)}>{item.model}</Button>:<strong>{item.model}</strong>}
    {onCategoryChange&&<small className="block text-muted-foreground">{abilityLabel(item.abilities)}</small>}
    {current===item&&commerceActionTestEnabled&&(category==="all"||category==="text"||category==="unknown")&&strictControls}
    {current===item&&!commerceActionTestOnly&&(unavailable?(category==="text"||category==="all"&&matchesCategory(item.abilities,"text")?controls:null):
     <ModelAbilities owner="enterprise" category={category} provider={connection.provider} scope={scope} member={member} connectionId={connectionId} revision={revision}
      model={item.model} modelVersion={item.version} disabled={disabled} currency={currency}>{template==="grsai-product-image-v1"?null:controls}</ModelAbilities>)}
   </article>;
  })}
 </section>;
}
