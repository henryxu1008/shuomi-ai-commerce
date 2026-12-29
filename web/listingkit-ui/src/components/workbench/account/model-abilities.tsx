"use client";

import {useEffect,useLayoutEffect,useRef,useState,type ReactNode} from "react";
import Link from "next/link";
import {providerPurposeHref} from "@/lib/contracts/provider-workspace-navigation";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {abilitiesReply,abilityLabels,formatImageTokenRates,formatPresetImagePrice,formatTextRate,imageSpendStopped,isOwnedAbilityReply,matchesPublication,type AbilitiesReply,type AbilityItem,type PublishAbility} from "@/lib/contracts/model-abilities";
import {formatCurrencyMicros} from "@/lib/contracts/model-route-pricing";
import {temporaryReadFailure} from "./model-workspace-data";
import {AccountDialog} from "./account-dialog";
import {PlatformTextTest,type TestStep} from "./platform-text-test";
import {matchesCategory,type ModelCategory} from "./model-category";
import styles from "./model-route-pricing.module.css";
import css from "./model-abilities.module.css";

type AccessSelection={
 current:string[];available:string[];canAdd:boolean;checked:Set<string>;setChecked:(next:Set<string>)=>void;
};
type Target={
 owner:"enterprise"|"platform";scope:ModelRouteScope;member:string;connectionId:string;revision:string;
 model:string;modelVersion:string;disabled:boolean;currency:"USD"|"CNY";maxCostMicros:number;provider?:string;
 renderAccess?:(state:AccessSelection)=>ReactNode;
};
type Props=Target&{
 children:ReactNode|((checking:boolean,retry?:()=>void)=>ReactNode);heading?:ReactNode;category?:ModelCategory;canChoose?:boolean;canChooseVision?:boolean;
 textStep?:TestStep;commerceStep?:TestStep;automaticPriceOnly?:boolean;
 onBusyChange?:(busy:boolean)=>void;
 refreshModel:()=>Promise<boolean|"advanced">;
};
const reasons={
 "price-missing":"缺少适用的官方参考价，暂时无法测试。",
 "over-limit":"预计费用超过单次测试上限。请改选费用较低的型号。",
 "unsupported-protocol":"目前无法通过此账号测试该能力。请核对服务地址和协议，或改用支持该能力的账号。",
 "image-spend-stopped":imageSpendStopped,
};
function price(row:AbilityItem){
 if(row.pricePending)return;
 if(row.presetPrice)return formatPresetImagePrice(row.presetPrice);
 if(row.imageTokens)return formatImageTokenRates(row.imageTokens);
 const unit=row.currency==="CNY"?"¥":"US$";
 if(row.currency&&row.imageMicros)return unit+formatCurrencyMicros(row.imageMicros)+" / 张";
 if(row.currency&&row.inputText&&row.outputText)
  return "每百万 token · 输入 "+unit+formatCurrencyMicros(row.inputText)+" · 输出 "+unit+formatCurrencyMicros(row.outputText);
}
function testBlock(row:AbilityItem){
 return row.reason&&row.reason!=="image-fx-unavailable"?reasons[row.reason]:!price(row)?reasons["price-missing"]:undefined;
}
const usage={generation:"原创图案",editing:"手动商品图",vision:"图片理解"};
function mayPublish(row:AbilityItem,data:AbilitiesReply){
 return row.verified&&!!row.proof&&!!price(row)&&!row.reason&&!row.publicationBlocked&&!!data.availableOrganizations?.length;
}
// Display the existing per-check limits. The quote and final eligibility
// remain server-owned, including the reduced OpenAI Mini text allowance.
export function testBudget({currency,maxCostMicros}:Pick<Target,"currency"|"maxCostMicros">,textProvider?:string){
 return "单次预算 "+(currency==="CNY"?"¥":"US$")+formatCurrencyMicros(maxCostMicros)+
  (textProvider==="openai"?"，gpt-5.4-mini 系列为 US$0.000240。":"。");
}
export function commerceTestStep(account:Pick<Target,"currency"|"maxCostMicros">,current?:boolean):TestStep{
 return {ability:"commerce-action-v2",terms:"仅发送固定合成测试，不执行任何业务工具。"+testBudget(account),verified:!!current};
}
function terms(row:AbilityItem,account:Target){
 const operation=row.ability==="vision"?"识别 1 张测试图。":row.ability==="editing"?"编辑 1 张测试图。":"生成 1 张测试图。";
 const budget=testBudget({currency:account.currency,maxCostMicros:account.maxCostMicros*(row.ability==="vision"?1:10)});
 return operation+(row.imageTokens?"1024×1024，low 画质。":"")+budget;
}

// The owner is determined by the endpoint. Only read the selected model,
// never run a test or change an enterprise selection on a query refresh.
const inventoryKey=(scope:ModelRouteScope,owner:Target["owner"])=>[
 "model-services",scope,owner==="enterprise"?"managed-channels":"platform-channels",
];

// Refresh the local inventory after leaving the unknown-only list. Updating
// it in place could select and inspect the next unknown model automatically.
export function useDeferredModelCategories(scope:ModelRouteScope,owner:Target["owner"],category:ModelCategory){
 const client=useQueryClient();
 const previous=useRef(category);
 useEffect(()=>{
  const leaving=previous.current==="unknown"&&category!=="unknown";
  previous.current=category;
  const queryKey=inventoryKey(scope,owner);
  if(leaving&&client.getQueryState(queryKey)?.isInvalidated)
   void client.refetchQueries({queryKey,exact:true,type:"active"},{cancelRefetch:false});
 },[client,scope,owner,category]);
}

export function ModelAbilities({children,heading,category="all",textStep,commerceStep,automaticPriceOnly,refreshModel,onBusyChange,...target}:Props){
 const {scope,member,owner,model,modelVersion,connectionId,revision,disabled,renderAccess}=target;
 const owned=owner==="enterprise";
 const client=useQueryClient();
 const activeCategory=useRef(category);
 useLayoutEffect(()=>{activeCategory.current=category},[category]);
 const path=(owned?"/managed-channels/":"/platform-channels/")+connectionId+"/abilities";
 const baseHeaders={"X-Expected-Member-ID":member};
 const query=useQuery<AbilitiesReply>({
  queryKey:["model-abilities",owner,scope.organizationId,scope.userId,member,connectionId,revision,model,modelVersion],
  // Linking a text price may advance the registration version. Keep the
  // original text receipt mounted while fetching the new credential-bound view.
  placeholderData:previous=>previous?.text&&
   previous.actorId===scope.userId&&previous.organizationId===scope.organizationId&&previous.connectionId===connectionId&&
   previous.credentialRevision===revision&&previous.model===model&&previous.memberId===member?previous:undefined,
  retry:false,refetchOnWindowFocus:false,refetchOnReconnect:false,gcTime:0,
  queryFn:async({signal})=>{
   const reply=await modelRouteRequest(scope,path+"?"+new URLSearchParams({model}),abilitiesReply,{headers:baseHeaders,signal});
   if(reply.actorId!==scope.userId||reply.organizationId!==scope.organizationId||reply.memberId!==member||
    reply.connectionId!==connectionId||reply.model!==model||reply.modelVersion!==modelVersion||reply.credentialRevision!==revision||
    owned&&!isOwnedAbilityReply(reply))throw new ModelRouteError("CONFLICT");
   // The authorized detail read may have identified other registered models
   // in the same public sheet. Only refresh the matching, local inventory.
   // Do not advance through an unknown-only list as each row is classified.
   // Even an empty result can withdraw a capability or update other rows.
   // Use the current filter if it changed while this request was pending.
   if(!signal.aborted){
    await client.invalidateQueries({queryKey:inventoryKey(scope,owner),exact:true,
     refetchType:activeCategory.current==="unknown"?"none":"active"},{cancelRefetch:false});
   }
   return reply;
  },
 });
 const refresh=async()=>!(await query.refetch({cancelRefetch:false})).error;
 const data=query.isError?undefined:query.data;
 const [editing,setEditing]=useState<AbilityItem>();
 useLayoutEffect(()=>{
  if(!editing||!onBusyChange)return;
  onBusyChange(true);
  return ()=>onBusyChange(false);
 },[editing,onBusyChange]);
 const [notice,setNotice]=useState<{ability:AbilityItem["ability"];message:string}>();
 const busy=disabled||query.fetchStatus!=="idle"||query.isPlaceholderData;
 const selected=category==="unknown"?"all":category;
 // Only keep the form for the same authorized text detail. Never offer tests
 // or publication from the previous response while the read is unconfirmed.
 const retainText=owned&&typeof children==="function"&&query.data?.text&&temporaryReadFailure(query.error)&&matchesCategory(["text"],selected);
 if(!data)return <>
  {heading}
  <div className={css.block}>
   {query.isError?<><p role="alert">未能核对该型号的能力，请确认账号和权限后重试。</p>
    <Button size="sm" variant="outline" disabled={busy} onClick={()=>void refresh()}>重新读取能力</Button></>:<p role="status">正在读取型号能力…</p>}
  </div>
  {retainText&&<section key="text" className={css.block} aria-label="文本生成">{children(true,()=>void refresh())}</section>}
 </>;
 const showText=data.text&&matchesCategory(["text"],selected);
 const rows=data.abilities.filter(row=>matchesCategory([row.ability],selected));
 // A pending price has its own verified reply. It is not a new test or a grant.
 const textPending=owned?data.textPricePending:textStep?.verified;
 const textVerified=textPending||(owned?textStep?.verified:data.textVerified);
 const textStatus=query.isPlaceholderData?"待确认":textVerified?"已验证":
  !textStep?"未开放测试":textStep.unavailable?"测试受限":"待测试";
 // Filtering changes the detail cards, never the checks bound to this model.
 const steps:TestStep[]=[];
 if(data.text&&textStep)steps.push({...textStep,verified:textStep.verified||(owned?data.textPricePending:data.textVerified)===true});
 const action=owned?commerceStep:data.commerceActionTestEnabled?commerceTestStep(target,data.commerceActionCurrent):undefined;
 if(data.text&&action)steps.push(action);
 for(const row of data.abilities)steps.push({ability:row.ability,terms:terms(row,target),
  verified:row.verified||row.pricePending,unavailable:row.pricePending?undefined:testBlock(row)});
 async function refreshAfterTest(){
  const updated=await refreshModel();
  // The first automatic price link may change the query key. The new
  // registration will read its own abilities; never refetch an obsolete one.
  if(updated==="advanced")return true;
  return await refresh()&&updated;
 }
 return <>
  {!showText&&heading}
  <section className={css.testPanel} aria-label="型号测试">
   <PlatformTextTest owner={owner} scope={scope} member={member} connectionId={connectionId} revision={revision}
    model={model} modelVersion={modelVersion} steps={steps} automaticPriceOnly={automaticPriceOnly}
    disabled={busy} onBusyChange={onBusyChange} onVerified={refreshAfterTest}/>
  </section>
  {showText&&<section key="text" className={owned?css.block:css.platformText} aria-label="文本生成">
   <div className={owned?css.row:css.platformHeading}>
    <h3>文本生成</h3>
    <span className={css.state} data-ready={!!textVerified&&!query.isPlaceholderData}>{textStatus}</span>
    {!query.isPlaceholderData&&(owned||textPending)&&<span className={css.fee} role="status">{
     textPending?(owned?"文字参考价待更新，暂未取得适用的官方费率。":"文字参考价待确认"):
     data.textRate?"文字参考价 · "+formatTextRate(data.textRate):
     textVerified?"文字参考价待确认，请稍后刷新，无需重复测试。":"暂未提供文字参考价"
    }</span>}
    {!owned&&action?.verified&&<span role="status">{data.commerceDocumentsPending?
     "经营动作已验证，正在自动核对规格和费率。确认前暂停使用，无需重复测试。":"经营动作已验证（含商品录入）。"}</span>}
   </div>
   {typeof children==="function"?children(busy):children}
  </section>}
  {target.provider==="grsai"&&rows.some(row=>row.presetPrice)&&<p className={css.block}>GRSai 每 2 万积分折合 1 元，实际套餐差额由{owned?"企业":"平台"}承担。</p>}
  {data.priceUnavailable&&<p role="status" className={css.block}>暂时无法读取服务商的公开价格资料。请稍后重试，持续失败请联系管理员核对网络和服务地址。</p>}
  {!query.isPlaceholderData&&!data.priceUnavailable&&!showText&&!rows.length&&<p className={css.block}>{data.text||data.abilities.length?"暂未确认此分类的能力，请切换到「全部模型」核对。":"暂未确认可测试的能力。请重新读取参考价，或在提供方账号中更新型号目录。"}</p>}
  {query.isPlaceholderData?<p role="status" className={css.block}>正在读取型号能力…</p>:rows.map(row=>{
   const label=abilityLabels[row.ability],fee=price(row);
   const canGrant=mayPublish(row,data);
   const canChoose=row.ability==="vision"?target.canChooseVision:target.canChoose;
   const count=row.organizations.length;
   const inactive=count>0&&(row.stale||!canGrant);
   const fxUnavailable=row.reason==="image-fx-unavailable";
   const unavailable=testBlock(row);
   return <section key={row.ability} className={css.block} aria-label={label}>
    <div className={css.row}>
     <h3>{label}</h3>
     <span className={css.state} data-ready={row.verified&&!unavailable}>{row.pricePending?"测试通过 · 待恢复参考价":unavailable?"暂不可测试":row.verified?"测试通过":"待测试"}</span>
     {!row.pricePending&&<span className={css.fee}>{fee??"暂未提供参考价"}</span>}
    </div>
    {fxUnavailable?<p>{row.currency==="CNY"?"当前图片业务额度不足或预计费用超过每张 70 点，暂不能向企业开放。":"缺少有效美元汇率或预计费用超出每张 70 点的业务上限，暂不能向企业开放。"}</p>:
     row.publicationBlocked&&row.reason!=="image-spend-stopped"&&<p>尚未设置平台图片业务费用上限，或单价超过上限，暂不能向企业开放。</p>}
    {(row.imageTokens||row.presetPrice)&&!unavailable&&!fxUnavailable&&!row.publicationBlocked&&<p>{owned?
     "业务使用由企业直接付费，不扣点。单张实际费用如"+(row.imageTokens?"超出估算":"超过 "+(row.currency==="USD"?"US$0.10":"¥0.70"))+"，超额由企业承担":
     "企业使用时按实际用量结算，每张最多扣 70 点。超额由平台承担"}，并暂停该账号的图片调用。</p>}
    {!owned&&renderAccess&&(canGrant||count>0)&&<div className={css.actionsRow}>
     <span>{row.pricePending?"已保留 "+count+" 家企业的开放范围，参考价核对前暂停使用。":
      inactive?"开放范围已失效 · 原有 "+count+" 家企业":count?"已设置开放 "+count+" 家企业":"尚未向企业开放"}</span>
     <Button variant="outline" size="sm" aria-label={label+(count?" · 调整开放企业":" · 设置开放企业")} disabled={busy}
      onClick={()=>{setNotice(undefined);setEditing(row)}}>{count?"调整开放企业":"设置开放企业"}</Button>
    </div>}
    {!owned&&row.verified&&!count&&!data.availableOrganizations?.length&&<p>当前没有可开放的企业。</p>}
    {row.verified&&!unavailable&&(owned||count>0&&!inactive)&&<div className={css.actionsRow}>
     <p>{owned?(canChoose?"本企业":"本企业的模型配置管理员"):"已开放的企业"}可在「{(row.imageTokens||row.presetPrice)&&row.ability==="editing"?"手动商品图（自有商品）":usage[row.ability]}」中选用。</p>
     {owned&&canChoose&&!busy&&<Button variant="outline" size="sm" asChild>
      <Link prefetch={false} href={providerPurposeHref(scope.organizationId,connectionId,{model,version:modelVersion},row.ability)}>
       {row.ability==="vision"?"设为默认图片理解模型":"设置"+label}
      </Link>
     </Button>}
    </div>}
   </section>;
  })}
  {notice&&matchesCategory([notice.ability],selected)&&<p className={css.block} role="status">{notice.message}</p>}
  {(showText&&data.textPricePending||rows.some(row=>row.pricePending))&&<p className={css.block}>联网后会自动核对参考价，无需重复测试。若仍未恢复，请稍后刷新页面。</p>}
  {(data.priceUnavailable||!showText&&!rows.length||rows.some(row=>row.reason==="price-missing"||row.reason==="image-fx-unavailable"||!price(row)))&&
   <Button size="sm" variant="link" disabled={busy} onClick={()=>void refresh()}>重新读取参考价</Button>}
  {!owned&&editing&&renderAccess&&<AccessDialog data={data} row={editing} disabled={busy||!rows.includes(editing)}
   renderAccess={renderAccess} close={()=>setEditing(undefined)}
   save={async command=>{
    let message="";
    try{
     const reply=await modelRouteRequest(scope,path+"/publish",abilitiesReply,{
      method:"POST",headers:{...baseHeaders,"Content-Type":"application/json","Idempotency-Key":crypto.randomUUID()},
      body:JSON.stringify(command),
     });
     if(reply.actorId!==scope.userId||reply.organizationId!==scope.organizationId||reply.connectionId!==connectionId||
      !matchesPublication(reply,command))throw new ModelRouteError("OUTCOME_UNKNOWN");
     message=abilityLabels[command.ability]+"的开放范围已保存。";
    }catch(error){
     message=error instanceof ModelRouteError&&error.status<500?
      (error.status===403?"当前账号没有开放企业的权限。":"未能保存，型号、测试或开放范围可能已变化。"):
      "保存结果待核实，请查看最新开放范围。";
    }
    setEditing(undefined);
    setNotice({ability:command.ability,message});
    await refresh();
   }}/>}
 </>;
}

function AccessDialog({data,row,disabled,renderAccess,close,save}:{
 data:AbilitiesReply;row:AbilityItem;disabled:boolean;renderAccess:NonNullable<Target["renderAccess"]>;close:()=>void;
 save:(command:PublishAbility)=>Promise<void>;
}){
 const [checked,setChecked]=useState(()=>new Set(row.organizations));
 const [busy,setBusy]=useState(false),lock=useRef(false);
 const available=data.availableOrganizations??[];
 const canAdd=mayPublish(row,data);
 const changed=row.stale&&canAdd||checked.size!==row.organizations.length||row.organizations.some(id=>!checked.has(id));
 const blocked=disabled||busy||!changed||!canAdd&&checked.size>0||
  [...checked].some(id=>!available.includes(id));
 function submit(){
  if(blocked||lock.current)return;
  lock.current=true;setBusy(true);
  void save({expectedMemberId:data.memberId,model:data.model,ability:row.ability,organizations:[...checked],
   expectedProof:row.proof??"",expectedRevision:data.revision,expectedModelVersion:data.modelVersion,expectedCredentialRevision:data.credentialRevision});
 }
 return <AccountDialog title={data.model+" · "+abilityLabels[row.ability]} onClose={()=>{if(!busy)close()}}>
  {!canAdd&&<p>当前仅可收回本项能力的全部授权。</p>}
  {row.stale&&canAdd&&<p>原开放范围已失效。保存后按最新测试结果重新开放给勾选的企业。</p>}
  {renderAccess({available,current:row.organizations,canAdd,checked,setChecked})}
  <div className={styles.actions}>
   <Button type="button" disabled={blocked} onClick={submit}>{busy?"正在保存…":"保存开放范围"}</Button>
   <Button type="button" variant="outline" disabled={busy} onClick={close}>取消</Button>
  </div>
 </AccountDialog>;
}
