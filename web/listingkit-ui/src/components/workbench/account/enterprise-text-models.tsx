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
import {PlatformTextTest} from "./platform-text-test";
import styles from "./model-route-pricing.module.css";

type Props={
 scope:ModelRouteScope;member:string;connection:ManagedConnection;provider:EnterpriseTextProvider;
 disabled:boolean;canSelect:boolean;consumeFreshKey?:()=>void;
 register:(model:string,revision:string)=>Promise<RegistrationOutcome>;
 refresh:()=>Promise<boolean>;
};

export function EnterpriseTextModels({scope,member,connection,provider,disabled,canSelect,consumeFreshKey,register,refresh}:Props){
 const [picker,setPicker]=useState<"load"|"open">();
 const [selected,setSelected]=useState<string>();
 const {connectionId,revision}=connection,template=connection.registration?.template;
 const openAI=template==="openai-mini-v1",paged=template===enterpriseBailianCatalogTemplate;
 const {models,currency,maxCostMicros,canRegister}=provider;
 const current=models.find(item=>item.model===selected)??models[0];
 const notice=textRegistrationOnlyNotice(template,"enterprise");
 const unavailable=!connection.enabled||!connection.keyPresent||connection.readOnly;
 const textDirectory={scope,member,owner:"enterprise" as const,registered:models.map(item=>({
  name:item.model,ready:item.ready,state:item.ready?"已通过测试":"已登记",
 }))};
 const consumeDirectoryRequest=!disabled&&(consumeFreshKey||picker==="load")?()=>{
  consumeFreshKey?.();setPicker("open");
 }:undefined;
 function close(){consumeFreshKey?.();setPicker(undefined)}
 return <section className={styles.form} aria-label="企业自有型号">
  <div className={styles.sectionHeader}>
   <div><h3>已添加型号（{models.length}）</h3>
    <p>企业直接向服务商付费，不扣企业点数。测试不会更改已选模型。</p>
   </div>
   {!unavailable&&!picker&&!consumeFreshKey&&<Button variant="outline" disabled={disabled} onClick={()=>setPicker("load")}>获取型号与参考价</Button>}
  </div>
  {unavailable?<p>服务账号未启用或仅可查看，暂时不能添加或测试型号。</p>:
   (picker||consumeFreshKey)&&(canRegister?<DraftRegistration dynamic connection={connection} revision={provider.revision}
    existing={models.map(m=>m.model)} textDirectory={textDirectory} disabled={disabled} bailianDraft={paged}
    consumeDirectoryRequest={consumeDirectoryRequest} register={register} close={close}
    refresh={async added=>{if(!await refresh())throw new Error();if(added){setSelected(added);close()}}}/>:<>
     <p>{models.length>=32?"已达到每个账号 32 个型号的上限。":"当前账号暂时不能添加型号。"}</p>
     <PlatformTextDirectoryPicker {...textDirectory} paged={paged} openAI={openAI} connectionId={connectionId} revision={revision}
      selected={new Set()} disabled={disabled} consumeDirectoryRequest={consumeDirectoryRequest}/>
     <Button variant="outline" onClick={close}>关闭目录</Button>
    </>)}
  {notice&&!picker&&!models.length&&<p>{notice}</p>}
  {models.map(item=>{
   const mini=openAI&&(item.model.toLowerCase()==="gpt-5.4-mini"||item.model.toLowerCase().startsWith("gpt-5.4-mini-"));
   const cap=mini?"US$0.000240":(currency==="USD"?"US$":"¥")+formatCurrencyMicros(maxCostMicros);
   const terms="测试会请模型回复 OK。自动查价后"+(openAI?"核对输入、生成回复各一次":"生成一次")+"，单次最多支付 "+cap+"。";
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
    {models.length>1?<Button variant="ghost" className="h-auto max-w-full whitespace-normal break-all"
     aria-expanded={current===item} onClick={()=>setSelected(item.model)}>{item.model}</Button>:<strong>{item.model}</strong>}
    {current===item&&(unavailable?controls:
     <ModelAbilities owner="enterprise" provider={connection.provider} scope={scope} member={member} connectionId={connectionId} revision={revision}
      model={item.model} modelVersion={item.version} disabled={disabled} currency={currency}>{template==="grsai-product-image-v1"?null:controls}</ModelAbilities>)}
   </article>;
  })}
 </section>;
}
