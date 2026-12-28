"use client";

import {useCallback,useEffect,useMemo,useRef,useState} from "react";
import {useDeferredModelCategories} from "./model-abilities";
import {useModelPriceRecovery} from "./use-model-price-recovery";
import {temporaryReadFailure,useManagedChannels} from "./model-workspace-data";
import Link from "next/link";
import {ArrowLeft,PencilLine} from "lucide-react";
import {Button} from "@/components/ui/button";
import {providerModelsHref} from "@/lib/contracts/provider-workspace-navigation";
import {modelServicesPath} from "@/lib/contracts/model-services-navigation";
import {ProviderFirstUseStatus} from "./provider-first-use-status";
import {ProviderModelWorkspace} from "./provider-model-workspace";
import {StatePill} from "./model-workspace";
import {Card} from "@/components/ui/card";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {openAIQueryModel,isPresetRegistrationTemplate,matchesPresetCreateResult,type ManagedConnection,type PresetRegistrationIntent} from "@/lib/contracts/channel-credentials";
import {createChannel,createChannelReceipt,editBinding,editBindingReceipt,enterpriseBailianDraftInput,enterpriseBailianDraftReceipt,managedChannelPath,managedChannelPending,renameChannel,renameChannelReceipt,type ManagedChannelPending,type ManagedChannelReceipt} from "@/lib/contracts/managed-model-channels";
import {useResourcePending} from "../resources/resource-pending";
import {AccountDialog} from "./account-dialog";
import {ProviderTools} from "./provider-models";
import {AddProvider,enterpriseCategoryView,ProviderDirectory,ProviderIdentity,ProviderSteps,presetProviderName} from "./common-model-providers";
import type {ProviderWorkspaceRoute} from "./provider-workspace-route";
import providerStyles from "./common-model-providers.module.css";
import {beijingBailianBase,enterpriseBailianCatalogTemplate} from "@/lib/contracts/enterprise-bailian-catalog";
import {EnterpriseBailianDraftEditor} from "./enterprise-bailian-draft-editor";
import {EnterpriseTextModels} from "./enterprise-text-models";
import {abilityLabel,matchesCategory,ModelCategoryFilter,type ModelCategory} from "./model-category";
import {ChannelModelQuery} from "./channel-model-query";
import styles from "./model-route-pricing.module.css";

const definitiveFailures=new Set(["INVALID","FORBIDDEN","CONFLICT","NEEDS_CONFIGURATION","CHANNEL_LIMIT","NOT_FOUND","AUTHENTICATION_REQUIRED","PERMISSION_DENIED","ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_ACCESS_DENIED","ORGANIZATION_SUSPENDED","ORGANIZATION_SELECTION_REQUIRED","ORGANIZATION_CONTEXT_CHANGED","IDENTITY_CONTEXT_CHANGED"]);
function isProductImageChannel(template?:string){return template==="grsai-product-image-v1"||template==="toapis-product-image-v1"}
const names={"openai-mini-v1":"OpenAI 官方","openai-compatible-mini-v1":"OpenAI-compatible","grsai-product-image-v1":"GRSai 商品图片","platform-grsai-product-image-v1":"平台 GRSai 商品图片","toapis-product-image-v1":"ToAPIs 商品图片","grsai-responses-v1":"GRSai 文本","openai-responses-v1":"OpenAI 官方文本","bailian-responses-v1":"阿里云百炼文本",[enterpriseBailianCatalogTemplate]:"阿里云百炼（北京）"};
type Props={
 scope:ModelRouteScope;
 memberId:string;
 testMemberId?:string;onChoosingDefault?:(active:boolean)=>void;retryConnection?:()=>void;
 focusModelId?:string;
 providerWorkspace?:boolean;
 activeChannelId?:string;
 canEditKeys?:boolean;
 providerRoute?:ProviderWorkspaceRoute;
 directoryOrganization?:string;
 searchHref?:string;
 blocked:boolean;
 onSaved:()=>Promise<unknown>;
 onCredentials:(channel:ManagedConnection,action:"set-key"|"disable",onKeySaved?:(revision:string)=>Promise<void>)=>void;
 onSelect?:(channel:ManagedConnection,reference:{id:string;version:string})=>void;
};

export function ManagedModelChannels({scope,memberId,testMemberId,retryConnection,onChoosingDefault,focusModelId,providerWorkspace=false,activeChannelId,canEditKeys=true,providerRoute,directoryOrganization,searchHref,blocked,onSaved,onCredentials,onSelect}:Props){
 const query=useManagedChannels(scope,!blocked);
 const pending=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},
  ["model-route-pricing","managed-channels",memberId],managedChannelPending,{storage:"session",maxLength:2048});
 const [dialog,setDialog]=useState<{action:"create"|"name"|"replace";channel?:ManagedConnection}|null>(null);
 const [confirmDetach,setConfirmDetach]=useState<{connectionId:string;bindingId:string;revision:string}|null>(null);
 const [selected,setSelected]=useState<string>();
 const [busy,setBusy]=useState(false);
 const [message,setMessage]=useState("");
 const [failure,setFailure]=useState("");
 const [formError,setFormError]=useState("");
 const [created,setCreated]=useState<string>();
 const [freshKey,setFreshKey]=useState<{connectionId:string;revision:string;member:string}>();
 const [directorySearch,setDirectorySearch]=useState("");
 const [category,setCategory]=useState<ModelCategory>("all");
 useDeferredModelCategories(scope,"enterprise",category);
 const adding=useRef<HTMLButtonElement>(null);
 const detail=useRef<HTMLHeadingElement>(null);
 const controller=useRef<AbortController|null>(null);
 const active=useRef(true);
 useEffect(()=>{active.current=true;return()=>{active.current=false;controller.current?.abort()}},[]);
 const keyInput=useRef<HTMLInputElement>(null);
 const intent=pending.command;
 const canReconcile=!!intent&&intent.memberId===memberId&&intent.organizationId===scope.organizationId&&intent.userId===scope.userId;
 const commandBlocked=blocked||busy||!pending.ready||!!intent||pending.error||query.fetchStatus!=="idle"||query.isError;
 const channels=query.data?.channels??[];
 const focused=channels.find(channel=>channel.models.some(model=>model.id===focusModelId));
 const route=providerRoute?.location;
 const inSetup=route?.step==="setup"||route?.step==="add";
 const selectedChannel=channels.find(channel=>channel.connectionId===(route?(route.step==="detail"?route.connectionId:undefined):
  selected??focused?.connectionId??(providerWorkspace?activeChannelId??channels[0]?.connectionId:undefined)));
 const canReadModels=!!memberId&&testMemberId===memberId&&canEditKeys&&!query.isError;
 const [testing,setTesting]=useState(false);
 const [choosingDefault,setChoosingDefault]=useState(false);
 const trackDefault=useCallback((active:boolean)=>{
  setChoosingDefault(active);
  onChoosingDefault?.(active);
 },[onChoosingDefault]);
 const work=useMemo(()=>query.data?.channels.map(connection=>({
  connection,pendingAbilityPrices:query.data?.textProviders?.[connection.connectionId]?.pendingAbilityPrices,
 })),[query.data]);
 const recovery=useModelPriceRecovery(scope,memberId,"enterprise",work,
  canReadModels&&!commandBlocked&&!testing&&!choosingDefault&&!dialog&&!confirmDetach&&!freshKey&&
  (!route||route.step==="list"||route.step==="detail"&&!!selectedChannel),()=>{void query.refetch()});
 // Keep only the existing disabled editor through temporary errors. Never use
 // this path for initial loads, authorization failures or background recovery.
 const retryList=temporaryReadFailure(query.error)?()=>void query.refetch():undefined;
 const retainDraft=choosingDefault&&!!query.data&&(!query.isError||!!retryList)&&
  (!!retryConnection||canEditKeys&&testMemberId===memberId&&!!retryList);
 const locked=commandBlocked||recovery.busy||retainDraft;
 function selectChannel(id:string,onboarding=false) {
  if(onboarding)setCategory("all");
  setSelected(id);setCreated(onboarding?id:undefined);
  if(providerRoute)providerRoute.go({step:"detail",connectionId:id,...(onboarding?{onboarding:true}:{})},onboarding);
 }
 function backToDirectory() {
  setFreshKey(undefined);
  setCreated(undefined);setSelected("");setDialog(null);
  providerRoute?.go({step:"list"});requestAnimationFrame(()=>adding.current?.focus());
 }
 useEffect(()=>{if(selectedChannel&&!providerWorkspace)detail.current?.focus({preventScroll:true})},[selectedChannel,providerWorkspace]);
 function switchModelChannel(id:string) {
  if(locked||!channels.some(channel=>channel.connectionId===id))return;
  setFreshKey(undefined);
  setFailure("");setMessage("");setCreated(undefined);setSelected(id);
  window.history.replaceState(null,"",providerModelsHref(id));
 }

 // Keep this trigger in memory and only mint it after an acknowledged Key write.
 // Recovery, navigation and query invalidations must never recreate it.
 async function savedKey(connectionId:string,revision:string){
  const location=window.location.href;
  const latest=await query.refetch();
  if(!active.current||location!==window.location.href||!canEditKeys||memberId!==testMemberId||latest.error||
   !latest.data?.textProviders?.[connectionId]||!latest.data.channels.some(c=>c.connectionId===connectionId&&
    c.revision===revision&&c.enabled&&c.keyPresent&&!c.readOnly))return;
  setFreshKey({connectionId,revision,member:memberId});
 }
 async function command(original:ManagedChannelPending,body?:string){
  if(controller.current)return;
  const location=window.location.href;
  setBusy(true);setFailure("");setMessage("");
  const request=new AbortController();
  controller.current=request;
  try{
   if(body)pending.persist(original);
   const path=managedChannelPath(original)+(body?"":"/receipts/"+encodeURIComponent(original.key));
   const schema=original.operation==="create"?createChannelReceipt:original.operation==="name"?renameChannelReceipt:original.operation==="bailian-drafts"||original.operation==="text-drafts"?enterpriseBailianDraftReceipt:editBindingReceipt;
   const init=body?{method:"POST",headers:{"Content-Type":"application/json","Idempotency-Key":original.key},body,signal:request.signal}:{signal:request.signal};
   const receipt=await modelRouteRequest<ManagedChannelReceipt>(scope,path,schema,init);
   const connectionId="connection" in receipt.result?receipt.result.connection.connectionId:receipt.result.connectionId;
   if(receipt.organizationId!==original.organizationId||receipt.actorId!==original.userId||receipt.memberId!==original.memberId||
      receipt.requestKey!==original.key||original.connectionId&&connectionId!==original.connectionId)throw new ModelRouteError("OUTCOME_UNKNOWN");
   if(original.bailianDraft&&(!("model" in receipt.result)||receipt.result.model!==original.bailianDraft.model||
    receipt.result.credentialRevision!==original.bailianDraft.expectedCredentialRevision))throw new ModelRouteError("OUTCOME_UNKNOWN");
   if(original.bailianCreate&&(!("registration" in receipt.result)||receipt.result.registration.template!==enterpriseBailianCatalogTemplate||
    receipt.result.registration.name!==original.bailianCreate.name||receipt.result.connection.baseUrl!==beijingBailianBase(original.bailianCreate.workspace)))
     throw new ModelRouteError("OUTCOME_UNKNOWN");
   if(original.presetRegistration&&!matchesPresetCreateResult(receipt.result,original.presetRegistration))
    throw new ModelRouteError("OUTCOME_UNKNOWN");
   if(active.current){
    pending.clear(original);setDialog(null);setConfirmDetach(null);
    if(original.operation==="text-drafts"&&body&&"model" in receipt.result)return receipt.result.version;
    if(original.operation==="create"){
     if(location!==window.location.href){await onSaved();return}
     selectChannel(connectionId,true);setDirectorySearch("");
     if(body&&"connection" in receipt.result)await savedKey(connectionId,receipt.result.connection.revision);
     else await query.refetch();
    }
    else setSelected(connectionId);
    setMessage(original.operation==="create"?"渠道与密钥已保存。":original.operation==="name"?"渠道名称已保存。":"模型配置已保存。");
    if(original.operation==="text-drafts")await query.refetch();
    await onSaved();
   }
  }catch(error){
   if(!active.current)return;
   const code=error instanceof ModelRouteError?error.code:"UNAVAILABLE";
   if(body&&error instanceof ModelRouteError&&error.status<500&&definitiveFailures.has(code))pending.clear(original);
   setFailure(original.operation==="text-drafts"&&(code==="CONFLICT"||code==="INVALID"||code==="NEEDS_CONFIGURATION")?"型号目录或账号已变化，请重新获取型号与参考价。":
    code==="CONFLICT"?"渠道配置已有变化，请重新读取后再试。":
    code==="INVALID"?"请检查渠道名称、基础地址和 Key 后再试。":
    code==="FORBIDDEN"||code==="PERMISSION_DENIED"?"当前账号没有此项操作权限。":
    code==="CHANNEL_LIMIT"?"当前企业已保存 128 个渠道，暂时不能再添加。":
    code==="NEEDS_CONFIGURATION"?"此型号暂不能用于当前企业，请查看已有模型配置。":
    "暂时无法确认保存结果，请查询原请求。");
  }finally{
   controller.current=null;
   if(active.current)setBusy(false);
  }
 }
 function save(operation:ManagedChannelPending["operation"],input:unknown,connectionId?:string){
  if(locked)return;
  const schema=operation==="create"?createChannel:operation==="name"?renameChannel:editBinding;
  const parsed=schema.safeParse({expectedMemberId:memberId,input});
  if(!parsed.success){setFormError("请检查填写内容后再试。");return;}
  let presetRegistration:PresetRegistrationIntent|undefined;
  if(operation==="create"){
   const fields=createChannel.parse(parsed.data).input;
   if(isPresetRegistrationTemplate(fields.template)){
    const allowed=query.data?.presetRegistrationTemplates?.find(p=>p.template===fields.template);
    if(!allowed){setFormError("此提供方暂时不能保存密钥。");return;}
    presetRegistration={...allowed,name:fields.name};
   }
  }
  setFormError("");
  if(keyInput.current)keyInput.current.value="";
  const create=operation==="create"?createChannel.parse(parsed.data).input:undefined;
  const bailianCreate=create?.template===enterpriseBailianCatalogTemplate?{name:create.name,workspace:create.workspace!}:undefined;
  void command({key:crypto.randomUUID(),userId:scope.userId,organizationId:scope.organizationId,memberId,operation,connectionId,bailianCreate,presetRegistration},JSON.stringify(parsed.data));
 }
 function saveBailianDraft(model:string,expectedRevision:string,channel:ManagedConnection){
  if(locked)return;
  const parsed=enterpriseBailianDraftInput.safeParse({expectedMemberId:memberId,model,expectedRevision,expectedCredentialRevision:channel.revision});
  if(!parsed.success)return;
  const {expectedMemberId,...bailianDraft}=parsed.data;
  void command({key:crypto.randomUUID(),userId:scope.userId,organizationId:scope.organizationId,
   memberId:expectedMemberId,operation:"bailian-drafts",connectionId:channel.connectionId,bailianDraft},JSON.stringify(parsed.data));
 }
 function open(action:"create"|"name"|"replace",channel?:ManagedConnection){
  setFailure("");setFormError("");
  setMessage("");
  if(action==="create"&&providerRoute){providerRoute.go({step:"add"});return;}
  setDialog({action,channel});
 }
 const presetTemplate=selectedChannel?.registration?.template;
 const preset=isPresetRegistrationTemplate(presetTemplate);
 const presetWritable=preset&&query.data?.presetRegistrationTemplates?.some(t=>t.template===presetTemplate);
 const activeBinding=query.data?.bindings.find(binding=>binding.enabled&&binding.connectionId===selectedChannel?.connectionId);
 const queryTarget=query.data?.modelQueryTargets?.find(target=>target.connectionId===selectedChannel?.connectionId);
 const isBailian=selectedChannel?.registration?.template===enterpriseBailianCatalogTemplate;
 const textProviders=canReadModels||retainDraft?query.data?.textProviders:undefined;
 const modelInventory=canReadModels?query.data?.modelInventory:undefined;
 const view=selectedChannel&&enterpriseCategoryView(selectedChannel,query.data?.bindings??[],textProviders?.[selectedChannel.connectionId],modelInventory?.[selectedChannel.connectionId]);
 const textProvider=view?.provider;
 const inventory=view?.inventory;
 const bailianDirectory=!!testMemberId&&testMemberId===memberId&&!!query.data?.bailianDirectoryTargets?.some(target=>
  target.connectionId===selectedChannel?.connectionId&&target.revision===selectedChannel.revision);
 const bailianDraft=selectedChannel?query.data?.bailianDrafts?.[selectedChannel.connectionId]:undefined;
 const DetailFrame=providerRoute||providerWorkspace?"section":Card;
 const canSave=!!query.data?.canSave&&canEditKeys;
 const bindingStatus=query.data?.bindingReadiness?.find(r=>r.bindingId===activeBinding?.bindingId);
 const selectable=!!selectedChannel?.enabled&&!!selectedChannel?.keyPresent&&
  (!query.data?.bindingReadiness||!!bindingStatus?.ready);
 const textTemplate=presetTemplate==="openai-mini-v1"||presetTemplate==="openai-compatible-mini-v1";
 const canAttachText=textTemplate&&!!selectedChannel?.enabled&&!!selectedChannel.keyPresent&&!selectedChannel.readOnly&&
  !!query.data?.canAttach&&query.data.bindingTemplates.some(template=>template===presetTemplate);
 const attachUnavailable=!selectedChannel?.enabled?"此提供方已停用。":
  !selectedChannel.keyPresent?"此提供方还没有保存密钥。":
  selectedChannel.readOnly?"当前提供方仅供查看。":
  !query.data?.canAttach?"当前环境未提供文本模型关联。":
  "当前企业的文本用途配置暂不支持关联此型号，不需要更换密钥。";
 const notReadyReason=({
  CHANNEL_DISABLED:"此渠道已停用。", OFFICIAL_PRICE_MISSING:"缺少适用参考价。",
  PRICE_APPLICABILITY_MISSING:"当前参考价不适用。", PRICE_OR_FX_NOT_APPLICABLE:"参考价或汇率暂不可用。",
  OPEN_CONSUMER_MISSING:"部分已启用用途暂不能使用该型号。",
 } as Record<string,string>)[bindingStatus?.reason??""]??"请检查当前渠道及模型配置。";
 const credentialActions=selectedChannel&&<div className={styles.actions}>
     {!providerWorkspace&&!providerRoute&&<Button variant="outline" onClick={backToDirectory}>返回渠道列表</Button>}
     {!providerRoute&&query.data?.canRename&&<Button variant="outline" disabled={locked} onClick={()=>open("name",selectedChannel)}>更改名称</Button>}
     {canSave&&!selectedChannel.readOnly&&<>
      {(!preset||presetWritable)&&<Button variant="outline" disabled={locked} onClick={()=>onCredentials(selectedChannel,"set-key",
       revision=>savedKey(selectedChannel.connectionId,revision))}>{selectedChannel.enabled?"更换服务密钥":"重新填写服务密钥"}</Button>}
      {selectedChannel.enabled&&<Button variant="outline" disabled={locked} onClick={()=>onCredentials(selectedChannel,"disable")}>停用渠道</Button>}
      {!isBailian&&!preset&&(!providerRoute||presetTemplate==="openai-compatible-mini-v1")&&<Button variant="outline" disabled={locked} onClick={()=>open("replace",selectedChannel)}>更换服务地址</Button>}
     </>}
    </div>;
 const feedback=<>
   {failure&&<p role="alert">{failure}</p>}
   {message&&<p role="status">{message}</p>}
   {intent&&<div><p>保存结果待核实。原请求编号 {intent.key}</p>
    <Button variant="outline" disabled={busy||blocked||!canReconcile} onClick={()=>void command(intent)}>查询本次结果</Button></div>}
 </>;
 if((dialog?.action==="create"||inSetup)&&query.data&&canSave&&!query.isError)return <AddProvider
  selectedProvider={providerRoute?{template:route?.step==="setup"?route.template:undefined,set:template=>providerRoute.go(template?{step:"setup",template}:{step:"add"})}:undefined}
  options={{organization:directoryOrganization,grsai:query.data.grsaiImageRegistration,grsaiGlobal:query.data.grsaiGlobalImageRegistration,toapis:query.data.toapisImageRegistration,bailian:query.data.bailianAccountAvailable,searchHref,presets:query.data.presetRegistrationTemplates}}
  busy={busy} disabled={locked} feedback={<>{formError&&<p role="alert">{formError}</p>}{feedback}</>}
  onSave={input=>save("create",input)} onCancel={backToDirectory}
  onReselect={()=>{setFormError("");if(!intent)setFailure("")}}/>;
 if(directoryOrganization&&query.data&&!query.isError&&!selectedChannel)return <>
  {(route?.step==="unavailable"||route?.step==="detail")&&<p role="status">这个渠道不在当前企业，请从下方选择。</p>}
  {inSetup&&!canSave&&!blocked&&<p role="status">当前账号不能添加服务提供方。</p>}
   <ProviderDirectory organization={directoryOrganization} channels={channels} disabled={locked} textProviders={textProviders} modelInventory={modelInventory}
   category={category} onCategoryChange={setCategory} bindings={query.data.bindings}
   query={directorySearch} onQuery={setDirectorySearch} addRef={adding}
   overviewLink={!providerRoute} searchHref={searchHref} add={canSave?()=>open("create"):undefined} select={id=>selectChannel(id)}/>
  {feedback}
 </>;
 const tools=selectedChannel&&<ProviderTools mode={textProvider||isBailian?"account-check":undefined} compact={providerWorkspace||!!providerRoute} scope={scope}
     member={memberId===testMemberId?memberId:""} connection={selectedChannel} operations={query.data?.providerOperations}
     disabled={locked} registered={selectedChannel.models.map(model=>{
      const status=activeBinding?.bindingId===model.id?bindingStatus:undefined;
      const ready=!!status?.ready&&selectedChannel.enabled&&selectedChannel.keyPresent;
      return {name:model.model,ready:ready&&!!onSelect,
       state:ready?(onSelect?"可选用":"已核验 · 由企业配置人选用"):status?"已登记 · 暂不可选":"已登记"};
     })}/>;
 const textModels=selectedChannel&&textProvider&&<EnterpriseTextModels
  category={category} onCategoryChange={setCategory} onBusyChange={setTesting} onChoosingDefault={trackDefault} retryRead={retainDraft?retryConnection??retryList:undefined}
  key={JSON.stringify([scope,memberId,selectedChannel.connectionId,selectedChannel.revision])}
  scope={scope} member={memberId} connection={selectedChannel} provider={textProvider} canSelect={!!onSelect} disabled={locked}
  consumeFreshKey={freshKey?.connectionId===selectedChannel.connectionId&&freshKey.member===memberId&&freshKey.revision===selectedChannel.revision?
   ()=>setFreshKey(undefined):undefined}
  register={async(model,expectedRevision)=>{
   const bailianDraft={model,expectedRevision,expectedCredentialRevision:selectedChannel.revision};
   const input=enterpriseBailianDraftInput.safeParse({expectedMemberId:memberId,...bailianDraft});
   if(!input.success||!textProvider.canRegister)return {failure:"无法添加，请重新读取目录。"};
   const revision=await command({key:crypto.randomUUID(),userId:scope.userId,organizationId:scope.organizationId,
    memberId,operation:"text-drafts",connectionId:selectedChannel.connectionId,bailianDraft},JSON.stringify(input.data));
   return revision?{revision}:{failure:"未确认添加成功，请查看保存结果。"};
  }}
  refresh={async model=>{
   const latest=await query.refetch();
   const connection=latest.data?.channels.find(c=>c.connectionId===selectedChannel.connectionId);
   if(model&&connection&&!latest.error)recovery.afterTest({connection,pendingAbilityPrices:latest.data?.textProviders?.[connection.connectionId]?.pendingAbilityPrices},model);
   await onSaved();return !latest.error;
  }}/>;
 const bindingInModelList=providerWorkspace&&!textProvider&&!inventory;
 const legacyDetails=selectedChannel&&(isBailian?<EnterpriseBailianDraftEditor
    key={JSON.stringify([scope.organizationId,scope.userId,memberId,testMemberId,selectedChannel.connectionId,selectedChannel.revision,bailianDirectory,bailianDraft?.revision,selectedChannel.readOnly])}
    scope={scope} connectionId={selectedChannel.connectionId} credentialRevision={selectedChannel.revision}
    memberId={memberId} directory={bailianDirectory} draft={bailianDraft} disabled={locked} accountSaved={selectedChannel.keyPresent}
    save={(model,revision)=>saveBailianDraft(model,revision,selectedChannel)}/>:<>

    {preset?(selectedChannel.keyPresent?<ProviderFirstUseStatus modelStatus="模型尚未核验" usageStatus="暂不能选用" next="当前只保存账号与密钥，没有可用的型号操作。"/>:<p>模型尚未核验，暂不能选用。</p>):<>
    {!textProvider&&!providerWorkspace&&!providerRoute&&!isProductImageChannel(selectedChannel.registration?.template)&&<p>只支持文字输入和文字回复。这里暂时不能试发消息。</p>}
    {textTemplate&&selectedChannel.keyPresent?<div className={styles.history}>
     <ProviderFirstUseStatus
      modelStatus={activeBinding?openAIQueryModel+" · 已关联，此处未做调用测试":"尚未关联型号 · "+openAIQueryModel}
      usageStatus={activeBinding?(selectable?(bindingStatus?.ready?"符合选用条件；是否已选用请查看模型配置。":"是否可选用或已选用，请查看模型配置。"):"型号已关联，暂不可选用。"):"此型号尚未选用。"}
      next={activeBinding
       ?(onSelect&&selectable&&!bindingInModelList?<Button disabled={locked} onClick={()=>onSelect(selectedChannel,{id:activeBinding.bindingId,version:"v1"})}>去选用模型</Button>:
         selectable?<Link href={modelServicesPath} prefetch={false}>查看模型配置</Link>:<p>{notReadyReason}</p>)
       :canAttachText?(bindingInModelList?"请从型号列表关联。":<Button disabled={locked} onClick={()=>save("models",{action:"attach",expectedRevision:selectedChannel.revision},selectedChannel.connectionId)}>关联文本模型</Button>):<p>{attachUnavailable}</p>}/>
     {activeBinding&&query.data?.canAttach&&<Button variant="outline" disabled={locked} onClick={()=>setConfirmDetach({connectionId:selectedChannel.connectionId,bindingId:activeBinding.bindingId,revision:selectedChannel.revision})}>取消关联</Button>}
    </div>:isProductImageChannel(selectedChannel.registration?.template)?<div className={styles.history}>
     <h3>商品主图</h3>
     <p>{selectedChannel.registration?.template==="toapis-product-image-v1"?"在商品图片流程中可选择 gpt-image-2.6-flare。企业通过自己的 ToAPIs 账户付费。":"在商品图片流程中可选择 gpt-image-2.6 和 gpt-image-2.5-flare。企业通过自己的 GRSai 账户付费。"}</p>
    </div>:!textTemplate?<p>尚未关联模型。</p>:<p>{attachUnavailable}</p>}
    {isProductImageChannel(selectedChannel.registration?.template)?null:selectedChannel.registration?.template==="openai-compatible-mini-v1"?(!providerRoute&&<p>此渠道暂不支持资料查询。</p>):
     queryTarget&&testMemberId?<ChannelModelQuery key={JSON.stringify([selectedChannel.connectionId,selectedChannel.revision,queryTarget.reference])}
      scope={scope} connectionId={selectedChannel.connectionId} disabled={locked||!selectedChannel.enabled}
      input={{expectedMemberId:testMemberId,expectedRevision:selectedChannel.revision,reference:queryTarget.reference}}/>:!providerWorkspace&&!providerRoute&&<p>还没有检查这个模型的资料。</p>}
    </>}
 </>);
 const visible=inventory?.filter(row=>matchesCategory(row.abilities,category));
 const readOnlyModels=inventory&&<section aria-label="已登记型号">
  <ModelCategoryFilter value={category} onChange={setCategory} items={inventory.map(row=>row.abilities)}/>
  <p>当前只能查看已登记型号，暂不可测试。</p>
  {!visible?.length&&<p role="status">这个分类下还没有型号。</p>}
  {visible?.map(row=><article key={row.model} aria-label={row.model} className={styles.history}>
   <strong>{row.model}</strong><p>{abilityLabel(row.abilities)}</p>
  </article>)}
 </section>;
 const modelDetails=textModels||readOnlyModels?<>{textModels??readOnlyModels}
  {readOnlyModels&&isBailian&&<details className={styles.help}><summary>百炼账号设置</summary>{legacyDetails}</details>}
  {textTemplate&&(category==="all"||category==="text")&&<details className={styles.help}>
   <summary>固定 Mini 单独关联{activeBinding?" · 已关联":""}</summary>
   <p>此关联与上方按业务选用的型号分别管理。测试型号不会替换原关联。</p>
   {legacyDetails}
  </details>}
 </>:legacyDetails;
 return <>
  <DetailFrame className={providerRoute||providerWorkspace?providerStyles.detailFrame:styles.panel}>
   {providerWorkspace?query.isPending?<p role="status">正在读取企业渠道…</p>:query.isError&&!retainDraft?
    <Card className={styles.panel}><p role="alert">暂时无法读取企业渠道。</p><Button variant="outline" onClick={()=>void query.refetch()}>重新读取</Button></Card>:
    <ProviderModelWorkspace channels={channels} channel={selectedChannel} textProvider={textProvider} inventoryCount={inventory?.length} model={textTemplate&&activeBinding&&!preset?openAIQueryModel:undefined}
     missing={!!activeChannelId&&!selectedChannel} ready={query.data?.bindingReadiness?selectable:undefined} tools={tools} blocked={locked}
     onChange={switchModelChannel} canAdd={canSave}
     register={selectedChannel&&canAttachText&&!activeBinding?<Button type="button" variant="ghost" size="sm" disabled={locked}
      onClick={()=>save("models",{action:"attach",expectedRevision:selectedChannel.revision},selectedChannel.connectionId)}>关联文本模型</Button>:undefined}
     useModel={textTemplate&&selectedChannel&&activeBinding&&selectable&&onSelect?<Button type="button" variant="outline" disabled={locked}
      onClick={()=>onSelect(selectedChannel,{id:activeBinding.bindingId,version:"v1"})}>去选用模型</Button>:undefined}
     canConfigure={!!onSelect}>{modelDetails}</ProviderModelWorkspace>:<>
   {!providerRoute&&created&&created===selectedChannel?.connectionId&&<ProviderSteps step={3} storageOnly={preset&&!textProvider}/>}
   <div>
   {!selectedChannel&&<div><div className={styles.sectionHeader}>
    <h2>企业自助渠道</h2>
    {canSave&&<Button ref={adding} disabled={locked} onClick={()=>open("create")}>添加提供方</Button>}
   </div>
   {query.isPending?<p role="status">正在读取企业渠道…</p>:query.isError?<p role="alert">暂时无法读取企业渠道。</p>:<>
    {!channels.length&&<p>暂无企业自助渠道。</p>}
    {!query.data.canSave&&<p>当前无法保存渠道，请核对权限或联系维护人员。</p>}
    {channels.map(channel=><div className={styles.history} key={channel.connectionId}>
     <Button variant="outline" onClick={()=>{setCreated(undefined);setSelected(channel.connectionId)}}>{channel.registration?.name}</Button>
     <p>{channel.baseUrl} · {!channel.enabled?"已停用":channel.keyPresent?"密钥已保存":"尚未保存密钥"} · {isProductImageChannel(channel.registration?.template)?"商品图片":channel.models.length?"已关联文本模型":"尚未关联模型"}</p>
    </div>)}
   </>}</div>}
   {selectedChannel&&<div className={providerRoute?styles.stack:undefined}>
    {providerRoute?<div className={providerStyles.page}>
     <button className={providerStyles.back} type="button" onClick={backToDirectory}><ArrowLeft size={15} aria-hidden/>返回提供方</button>
     <div className={providerStyles.header}><div><h1 ref={detail} tabIndex={-1}>{selectedChannel.registration?.name}</h1>
       <p>{presetProviderName(presetTemplate)??names[selectedChannel.registration!.template as keyof typeof names]} · {textProvider||inventory?"型号与能力":isProductImageChannel(presetTemplate)?"商品生图":"文本模型"}</p></div>
      {query.data?.canRename&&<Button variant="outline" disabled={locked} onClick={()=>open("name",selectedChannel)}><PencilLine size={15} aria-hidden/>修改名称</Button>}
     </div>
     <Card className={styles.panel}>
     <h2>{textProvider||inventory?"型号与能力":isBailian?"型号草稿":preset?"模型状态":isProductImageChannel(presetTemplate)?"商品图片模型":"企业可关联型号"}</h2>
     {modelDetails}
     {tools}
     </Card>
     <div className={providerStyles.detailAccount}>
      <div className={providerStyles.header}>
       <ProviderIdentity template={presetTemplate} fallback={names[selectedChannel.registration!.template as keyof typeof names]}/>
       <StatePill ready={selectedChannel.enabled&&selectedChannel.keyPresent} attention={!selectedChannel.enabled||!selectedChannel.keyPresent}>
        {!selectedChannel.enabled?"已停用":selectedChannel.keyPresent?"密钥已保存":"尚未保存密钥"}
       </StatePill>
      </div>
      <dl><div><dt>服务地址</dt><dd>{selectedChannel.baseUrl}</dd></div>
       <div><dt>账号备注</dt><dd>{selectedChannel.account==="default"?"未填写":selectedChannel.account}</dd></div>
       <div><dt>费用来源</dt><dd>企业自有账号，由服务商结算</dd></div></dl>
      {credentialActions}
     </div>
    </div>:<>
     <h2 ref={detail} tabIndex={-1}>{selectedChannel.registration?.name}</h2>
     <p>{presetProviderName(presetTemplate)??names[selectedChannel.registration!.template as keyof typeof names]} · {selectedChannel.baseUrl}</p>
     <p>{selectedChannel.enabled?"密钥已保存":"已停用"}{selectedChannel.account!=="default"?" · "+selectedChannel.account:""}</p>
    </>}
    {!providerRoute&&<>{credentialActions}{tools}{modelDetails}</>}
   </div>}
   </div></>}
   {feedback}
  </DetailFrame>
  {confirmDetach&&<AccountDialog title="取消模型关联" onClose={()=>setConfirmDetach(null)}>
   <p>取消关联后，企业模型中已选用这个型号的配置需要更换并重新发布。</p>
   <div className={styles.actions}><Button variant="outline" onClick={()=>setConfirmDetach(null)}>返回</Button>
    <Button disabled={locked||activeBinding?.bindingId!==confirmDetach.bindingId||selectedChannel?.connectionId!==confirmDetach.connectionId||selectedChannel.revision!==confirmDetach.revision}
    onClick={()=>save("models",{action:"disable",bindingId:confirmDetach.bindingId,expectedRevision:confirmDetach.revision},confirmDetach.connectionId)}>确认取消关联</Button></div>
  </AccountDialog>}
  {dialog&&dialog.action!=="create"&&<AccountDialog title={dialog.action==="name"?"更改渠道名称":"更换服务地址"} onClose={()=>setDialog(null)}>
   <form className={styles.form} autoComplete="off" onSubmit={event=>{
    event.preventDefault();
    const data=new FormData(event.currentTarget),name=String(data.get("name")??"").trim();
    if(dialog.action==="name"){save("name",{name,expectedRevision:dialog.channel?.registration?.revision},dialog.channel?.connectionId);return;}
    save("create",{name,template:"openai-compatible-mini-v1",baseUrl:String(data.get("baseUrl")??"").trim()||undefined,
     account:String(data.get("account")??"").trim()||undefined,apiKey:keyInput.current?.value??""});
   }}>
    <label className={styles.field}>渠道名称<input name="name" required maxLength={128} defaultValue={dialog.channel?.registration?.name}/></label>
    {dialog.action!=="name"&&<>
     {dialog.action==="replace"&&<p>这会新建渠道。保存后，关联模型并发布新选择即可切换地址。</p>}
     <label className={styles.field}>服务基础地址<input name="baseUrl" type="url" required maxLength={2048} placeholder="https://models.example.com/v1"/></label>
     <label className={styles.field}>账号备注（选填）<input name="account" maxLength={128}/></label>
     <label className={styles.field}>服务密钥<input ref={keyInput} type="password" autoComplete="new-password" spellCheck={false} required maxLength={4096}/></label>
     <p>使用此渠道时，Key 和请求内容会发送到上面的服务地址。保存时不会调用模型。</p>
    </>}
    {formError&&<p role="alert">{formError}</p>}
    <div className={styles.actions}><Button type="button" variant="outline" onClick={()=>setDialog(null)}>取消</Button><Button type="submit" disabled={locked}>{busy?"正在保存…":"保存"}</Button></div>
   </form>
  </AccountDialog>}
 </>;
}
