"use client";

import Link from "next/link";
import {createContext,useContext,useState} from "react";
import {ModelListDetail} from "./model-list-detail";
import layout from "./provider-model-workspace.module.css";
import abilityStyles from "./model-abilities.module.css";
import {Button} from "@/components/ui/button";
import type {ModelRouteScope} from "@/lib/api/model-route-pricing";
import type {ManagedConnection} from "@/lib/contracts/channel-credentials";
import {enterpriseBailianCatalogTemplate} from "@/lib/contracts/enterprise-bailian-catalog";
import type {EnterpriseTextProvider} from "@/lib/contracts/managed-model-channels";
import {providerPurposeHref} from "@/lib/contracts/provider-workspace-navigation";
import {DraftRegistration,textRegistrationOnlyNotice,type RegistrationOutcome} from "./provider-models";
import {PlatformTextDirectoryPicker} from "./provider-directory";
import {commerceTestStep,ModelAbilities,testBudget} from "./model-abilities";
import {EnterpriseTextChoice,ProviderContentDefault} from "./model-channel-configuration";
import {ModelCategoryFilter,abilityLabel,matchesCategory,type ModelCategory} from "./model-category";
import {PlatformTextTest,type TestStep} from "./platform-text-test";
import styles from "./model-route-pricing.module.css";

export const ProviderSelectionAvailability=createContext<{text:boolean;purposes:boolean;revision?:string;checking?:boolean;retry?:()=>void}|undefined>(undefined);

function commerceStatus(item:EnterpriseTextProvider["models"][number]){
 if(item.commerceDocumentsPending)return item.commerceActionCurrent
  ?"经营动作已验证，正在自动核对规格和费率。确认前暂停使用，无需重复测试。"
  :"原经营动作已验证，正在自动核对规格和费率。确认前暂停使用，商品录入仍需测试。";
 if(item.commerceActionCurrent)return item.commerceCapacityVerified
  ?"已通过经营动作测试（含商品录入）。"
  :"经营动作已验证，规格和费率尚未确认。确认前暂停使用，无需重复测试。";
 if(item.commerceActionVerified)return "已通过原经营动作测试，商品录入仍需测试。";
 return "需要验证模型能否按要求选择工具，仅通过文字回复测试还不够。";
}

type Props={
 scope:ModelRouteScope;member:string;connection:ManagedConnection;provider:EnterpriseTextProvider;
 category?:ModelCategory;onCategoryChange?:(category:ModelCategory)=>void;
 disabled:boolean;canSelect:boolean;retryRead?:()=>void;consumeFreshKey?:()=>void;
 register:(model:string,revision:string)=>Promise<RegistrationOutcome>;
 refresh:(model?:string)=>Promise<boolean>;onBusyChange?:(busy:boolean)=>void;onChoosingDefault?:(busy:boolean)=>void;
};

export function EnterpriseTextModels({scope,member,connection,provider,category="all",onCategoryChange,disabled,canSelect,retryRead,consumeFreshKey,register,refresh,onBusyChange,onChoosingDefault}:Props){
 const [picker,setPicker]=useState<"load"|"open">();
 const [selected,setSelected]=useState<string>();
 const [search,setSearch]=useState("");
 const {connectionId,revision}=connection,template=connection.registration?.template;
 const openAI=template==="openai-mini-v1",paged=template===enterpriseBailianCatalogTemplate;
 const {models,currency,canRegister,commerceActionTestOnly,commerceActionTestEnabled}=provider;
 const found=models.filter(item=>item.model.toLowerCase().includes(search.trim().toLowerCase()));
 const matching=found.filter(item=>matchesCategory(item.abilities,category));
 const current=matching.find(item=>item.model===selected)??matching[0];
 const notice=textRegistrationOnlyNotice(template,"enterprise");
 const unavailable=!connection.enabled||!connection.keyPresent||connection.readOnly;
 const availability=useContext(ProviderSelectionAvailability);
 // Keep an authorized chooser mounted while parent reads temporarily block writes.
 const canChoose=!!member&&(canSelect||!!availability?.retry)&&!unavailable;
 const choiceBlocked=disabled||availability?.checking===true;
 const canUsePurpose=canChoose&&!choiceBlocked&&!!availability?.purposes;
 const textDirectory={scope,member,owner:"enterprise" as const,ability:commerceActionTestOnly?"commerce-action-v2" as const:undefined,registered:models.map(item=>({
  name:item.model,ready:item.ready,state:item.ready?"已通过测试":"已登记",
 }))};
 const consumeDirectoryRequest=!disabled&&(consumeFreshKey||picker==="load")?()=>{
  consumeFreshKey?.();setPicker("open");
 }:undefined;
 function close(){consumeFreshKey?.();setPicker(undefined)}
 return <section className={layout.workspace} aria-label="企业自有型号">
  <div className={styles.sectionHeader}>
   <div><h2>自有型号</h2>
    <p>{commerceActionTestOnly?"这里测试模型能否按要求返回经营动作，不会启动经营任务。":"企业直接向服务商付费，不扣企业点数。测试不会更改已选模型。"}</p>
   </div>
   {!unavailable&&!picker&&!consumeFreshKey&&<Button variant="outline" disabled={disabled} onClick={()=>setPicker("load")}>获取型号与参考价</Button>}
  </div>
  {unavailable?<p>服务账号未启用或仅可查看，暂时不能添加或测试型号。</p>:
   (picker||consumeFreshKey)&&(canRegister?<DraftRegistration dynamic connection={connection} revision={provider.revision}
    existing={models.map(m=>m.model)} textDirectory={textDirectory} disabled={disabled} bailianDraft={paged}
    consumeDirectoryRequest={consumeDirectoryRequest} register={register} close={close}
    refresh={async added=>{if(!await refresh())throw new Error();if(added){setSearch("");setSelected(added);onCategoryChange?.("all");close()}}}/>:<>
     <p>{models.length>=32?"已达到每个账号 32 个型号的上限。":"当前账号暂时不能添加型号。"}</p>
     <PlatformTextDirectoryPicker {...textDirectory} paged={paged} openAI={openAI} connectionId={connectionId} revision={revision}
      selected={new Set()} disabled={disabled} consumeDirectoryRequest={consumeDirectoryRequest}/>
     <Button variant="outline" onClick={close}>关闭目录</Button>
    </>)}
  {!picker&&!consumeFreshKey&&!models.length&&<p>{notice??"尚未添加型号。"}</p>}
  {onCategoryChange&&<ModelCategoryFilter value={category} onChange={onCategoryChange} items={found.map(item=>item.abilities)}/>}
  {!!models.length&&<ModelListDetail total={models.length} rows={matching.map(item=>({name:item.model,abilities:item.abilities??[]}))}
   search={search} onSearch={setSearch} selected={current?.model} onSelect={setSelected}
   header={<h3>已添加型号（{matching.length}）</h3>}
   empty={<p role="status">{search.trim()?"没有匹配的型号。":"该分类暂无已添加型号。"}</p>}>
   {current&&renderModel(current)}
  </ModelListDetail>}
 </section>;

 function renderModel(item:EnterpriseTextProvider["models"][number]){
   const terms="测试会请模型回复 OK，核对文字回复和用量。"+testBudget(provider,connection.provider);
   const origin={connectionId,model:item.model,version:item.version,commerce:false};
   const canTestCommerce=commerceActionTestEnabled&&(!item.abilities?.length||matchesCategory(item.abilities,"text"));
   const commerceStep:TestStep|undefined=canTestCommerce?commerceTestStep(provider,item.commerceActionCurrent):undefined;
   const strictControls=<div className={layout.commerce}>
     <div><strong>共用 Chat · 普通聊天和经营任务</strong>
      <p>{commerceStatus(item)}</p></div>
     <div className={styles.actions}>
      {item.commerceCapacityVerified&&canUsePurpose&&<Button variant="outline" size="sm" asChild><Link prefetch={false} href={providerPurposeHref(scope.organizationId,connectionId,item,true)}>配置经营用途</Link></Button>}
      {commerceActionTestOnly&&commerceStep&&<PlatformTextTest owner="enterprise" steps={[commerceStep]} scope={scope} member={member} connectionId={connectionId}
       revision={revision} model={item.model} modelVersion={item.version} disabled={disabled||!!unavailable} onBusyChange={onBusyChange} onVerified={refresh}/>}
     </div>
    </div>;
   const controls=(checking:boolean,retryAbility?:()=>void)=><div key="controls" className={abilityStyles.actionsRow}>
     <p>{item.textReplyReused?"已通过实际聊天验证文字回复，无需重复测试。":item.ready?"文字回复测试通过":item.credentialRevision!==revision?"密钥已变更，请重新测试。":notice??(item.commerceActionCurrent&&item.commerceCapacityVerified&&!item.commerceDocumentsPending?"其他文字用途待核验，不影响已通过的共用 Chat。":"文字回复待测试")}</p>
     <div className={styles.actions}>
      {item.ready&&canChoose&&(availability?.text?<EnterpriseTextChoice key={item.version} inline workspace scope={scope} member={member} disabled={choiceBlocked||checking} publishedRevision={availability.revision} retryRead={availability.retry??retryRead??retryAbility}
       providerEntry={origin} purposesEnabled={availability.purposes} onSaved={refresh} onBusyChange={onChoosingDefault}/>:canUsePurpose?<ProviderContentDefault scope={scope} origin={origin}/>:null)}
      {item.ready&&canUsePurpose&&<Button variant="outline" size="sm" asChild>
       <Link prefetch={false} href={providerPurposeHref(scope.organizationId,connectionId,item)}>按业务选用</Link>
      </Button>}
     </div>
    </div>;
   return <article className={layout.model} key={item.model} aria-label={item.model}>
    <header className={layout.modelHeader}><div><h2>{item.model}</h2>
     {onCategoryChange&&<p>{abilityLabel(item.abilities)}</p>}</div>
    </header>
    {canTestCommerce&&(category==="all"||category==="text"||category==="unknown")&&strictControls}
    {!commerceActionTestOnly&&(unavailable?(category==="text"||category==="all"&&matchesCategory(item.abilities,"text")?controls(true):null):
     <ModelAbilities owner="enterprise" canChoose={canUsePurpose} canChooseVision={canChoose&&!choiceBlocked&&!!availability?.text} category={category} provider={connection.provider} scope={scope} member={member} connectionId={connectionId} revision={revision}
      textStep={!notice&&template!=="grsai-product-image-v1"?{terms,verified:item.ready}:undefined} commerceStep={commerceStep} refreshModel={()=>refresh(item.model)} onBusyChange={onBusyChange}
      model={item.model} modelVersion={item.version} disabled={disabled} currency={currency} maxCostMicros={provider.maxCostMicros}>{template==="grsai-product-image-v1"?null:controls}</ModelAbilities>)}
   </article>;
 }
}
