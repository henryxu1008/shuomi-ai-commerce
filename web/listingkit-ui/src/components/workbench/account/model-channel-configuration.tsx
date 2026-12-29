"use client";

import {platformImageServiceLabel,platformImageSettingsEntries,accountImageServices,type PlatformImageService} from "./platform-image-settings-entries";
import {disabledSearch,usePlatformSearchCredential} from "./search-service-settings";

import {Fragment,useId,useEffect,useLayoutEffect,useRef,useState,type ReactNode} from "react";
import Link from "next/link";
import {abilityLabel,categoryLabel,changePlatformCategory,matchesCategory,type ModelCategory} from "./model-category";
import {modelServicesPath,platformModelPricesPath,platformModelServicesPath,withPlatformServiceType} from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref,providerPurposeHref,type ProviderModelHint} from "@/lib/contracts/provider-workspace-navigation";
import {readWorkspace,temporaryReadFailure,useModelOffline,useTextChoice} from "./model-workspace-data";
import {preferenceOrigin} from "./platform-model-preference-origin";
import {PlatformModelPreferencesEditor} from "./platform-model-preferences-editor";
import {PreferencesForm} from "./platform-model-preferences-form";
import {PlatformFixedMiniTest} from "./platform-fixed-mini-test";
import {ModelAbilities,testBudget,useDeferredModelCategories} from "./model-abilities";
import {formatImageTokenRates,formatPresetImagePrice} from "@/lib/contracts/model-abilities";
import {documentedProviderServices} from "@/lib/contracts/provider-services";
import {PlatformTextTest} from "./platform-text-test";
import {useModelPriceRecovery} from "./use-model-price-recovery";
import {PlatformSelectedModelCheck,selectedModelOrigin} from "./platform-selected-model-check";
import {PlatformAccountWorkspace} from "./platform-account-workspace";
import {PlatformProviderAccounts} from "./platform-provider-accounts";
import {PlatformOpenAITextProbe} from "./platform-openai-text-probe";
import platformStyles from "./platform-model-workspace.module.css";
import {CategoryIcon, ModelName, modelCost, PurposeShortcut, StatePill, countableImageChoice, purposeSettings, purposeFollowsDefault, purposeNeedsAttention, purposeUnconfigured} from "./model-workspace";
import purposeStyles from "./enterprise-model-purposes.module.css";
import panel from "./model-workspace.module.css";
import {BusinessServiceRow,SourceChoiceGroups,businessFeeLabel,serviceSourceLabel} from "./business-service-row";
import {isVisionPreset} from "./model-unavailable-reasons";
import {Activity,ArrowLeft,Building2,ChevronDown,ChevronRight,Coins,RotateCcw,Search,Settings2,ShieldCheck,Plus,X} from "lucide-react";
import {useQuery} from "@tanstack/react-query";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import type {WorkbenchContext} from "@/lib/api/workbench-context";
import {currentRegisteredChat,matchesRegisteredChatSelection,registeredChatProfile,registeredChatReceipt,registeredChatSelection,platformPublishReceipt,platformModelDraftReceipt,officialOpenAIModelDraftProfile,bailianPlainChatDraftProfile,platformBailianChatDraftReceipt,currentModelPurposes,modelPurposeConfirmation,modelPurposeReceipt,currentImagePurposeChoices,currentPlatformProductImageDefault,platformChannelList,selectionEndpoint,
 storeRouteChoiceApprovalPath,currentStoreRouteChoiceApproval,purposeApprovalConfirmation,storeRouteChoiceApprovalReceipt,
 matchesStoreRouteChoiceApprovalReceipt,acquisitionTitleApprovalPath,currentAcquisitionTitleApproval,acquisitionTitleApprovalReceipt,
 matchesAcquisitionTitleApprovalReceipt,platformRegisteredTextSettingsIntent,matchesPlatformRegisteredTextSettings} from "@/lib/contracts/platform-model-channels";
import {officialOpenAIModelServices} from "@/lib/contracts/official-openai-services";
import {compatibleDirectoryReply} from "@/lib/contracts/platform-model-channels";
import {providerResult,openAIQueryModel,isPresetRegistrationTemplate,isPlatformTextSetupTemplate,canonicalSetupBase,presetRegistrationIntent,matchesPresetCreateResult,type PresetRegistrationIntent} from "@/lib/contracts/channel-credentials";
import {formatCurrencyMicros,generationPurposes,isPresetImagePrice,openAIImageTokensVersion,modelChannelLabel,routeCurrent,presetTextProtocol,publishedModelManufacturers,type ModelOption,type PriceInput} from "@/lib/contracts/model-route-pricing";
import {useResourcePending} from "../resources/resource-pending";
import {AccountDialog} from "./account-dialog";
import {DraftRegistration,ProviderTools,fixedProviderModel,textRegistrationOnlyNotice,type RegistrationOutcome} from "./provider-models";
import {PlatformTextDirectoryPicker} from "./provider-directory";
import {AddProvider,ProviderMark,ProviderSteps,presetProviderName} from "./common-model-providers";
import type {ProviderWorkspaceRoute} from "./provider-workspace-route";
import providerStyles from "./common-model-providers.module.css";
import {BailianVerification} from "./bailian-verification";

import styles from "./model-route-pricing.module.css";
import {currentExchangeRate,pricePeriod} from "./model-price-period";

const intentSchema=z.strictObject({
 presetRegistration:presetRegistrationIntent.optional(),
 modelChoice:modelPurposeConfirmation.optional(),
 registeredChat:registeredChatSelection.optional(),
 registeredTextSettings:platformRegisteredTextSettingsIntent.optional(),
 providerModel:z.strictObject({
  connectionId:z.string().regex(/^uc-[a-f0-9-]{36}$/),model:z.string().max(128),action:z.enum(["register","configure"]),
  expectedConnectionRevision:z.string(),expectedRevision:z.string(),capabilityProfile:z.string(),registeredText:z.literal(true).optional(),
 }).optional(),
 key:z.uuid(),receiptPath:z.string().max(260),approval:purposeApprovalConfirmation.optional(),
});
const operationLabels:Record<string,string>={
 aiworkbench_chat_intent:"Chat 意图判断",
 aiworkbench_skill_authoring:"技能编写",
 aiworkbench_chat_plan:"Chat 任务规划",
 aiworkbench_project_plan:"生成项目计划",
 aiworkbench_store_route:"Chat 店铺范围判断",
 product_agent_decision:"商品标题优化",
 "product.content.decision":"商品内容",
 "product.content.default":"商品内容智能体默认模型",
 "product.title":"商品标题",
 "product.content.title":"生成商品标题",
 "product.content.description":"生成商品描述",
 "product.content.selling_points":"生成商品卖点",
 "product.content.seo_keywords":"生成搜索关键词",
 "product.image.analysis":"分析商品图片",
 "product.image.manual":"图片编辑",
 "image.generation.default":"图片生成",
 "product.own.intake.generate":"自有商品录入",
 aiworkbench_chat_image_question:"Chat 图片提问",
 "product.research.decision":"市场调研",
 "commerce.goal.decision":"经营任务",
 "product.selection.decision":"商品选品",
 "shop.operations-diagnosis.decision":"店铺诊断",
 "listing.materials.decision":"刊登资料",
};
const explanation:Record<string,string>={
 PLATFORM_ACCESS_WITHDRAWN:"此渠道已停止向本企业开放，请切换。",
 PLATFORM_BINDING_REPLACED:"此渠道的型号配置已更新，请重新选择。",
 PLATFORM_CHANNEL_UNAVAILABLE:"平台渠道当前不可用，请切换。",
 CHANNEL_DISABLED:"当前渠道已停用，请切换。",
 MODEL_BINDING_DISABLED:"当前型号已停用，请切换。",
 MODEL_EVIDENCE_MISSING:"该型号的调用和用量还未核实，请联系平台管理员。",
 MODEL_CAPACITY_MISSING:"已核实经营动作协议；尚未核实模型的安全输入输出容量，暂不可选。",
 OPEN_CONSUMER_MISSING:"此渠道暂不支持该用途，请选择其他可用型号。",
 COST_BOUND_MISSING:"此型号无法在当前费用上限内使用，请选择其他可用型号。",
 POINT_BUDGET_MISSING:"此型号缺少适用的点数额度，请联系平台管理员。",
 POINT_BUDGET_EXCEEDED:"此型号超出当前点数上限，请选择其他可用型号。",
 OFFICIAL_PRICE_MISSING:"缺少适用参考价，请联系维护人员。",
 PRICE_OR_FX_NOT_APPLICABLE:"适用参考价或汇率暂不可用。",
 BINDING_NOT_ADMITTED:"当前企业或用途暂不能使用此型号。",
 CONSUMER_NOT_QUALIFIED:"此型号暂不能用于这项业务，请检查可选型号。",
 CONSUMER_BINDING_MISMATCH:"此型号与当前用途不匹配，请重新选择。",
 CREDENTIAL_NOT_ADMITTED:"渠道暂不可用，请核对渠道配置。",
 DEPENDENCY_MISSING:"当前环境缺少模型所需服务，请联系维护人员。",
};

function providerModelReceiptPath(intent:NonNullable<z.infer<typeof intentSchema>["providerModel"]>,key:string){
 return "/platform-channels/"+intent.connectionId+
  (intent.registeredText?"/registered-text-receipts/":intent.capabilityProfile===officialOpenAIModelDraftProfile?"/model-draft-receipts/":
   intent.capabilityProfile===bailianPlainChatDraftProfile?"/bailian-chat-draft-receipts/":"/receipts/")+key;
}

type SavedKey={connectionId:string;revision:string;location:string};
function useConfigurationCommand(scope:ModelRouteScope,member:string,onSaved:(receiptPath:string,result:unknown,signal:AbortSignal,freshKey?:SavedKey)=>Promise<unknown>,family:string,
 needsConfiguration="渠道暂不可选，请重新读取状态并查看原因。") {
 const pending=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},["channel-configuration",family,member],intentSchema,{storage:"session"});
 const [missingReceipt,setMissingReceipt]=useState("");
 const titleApproval=family==="acquisition-title-approval";
 const active=useRef<AbortController|null>(null);
 const [busy,setBusy]=useState(false);
 const [message,setMessage]=useState("");
 useEffect(()=>()=>active.current?.abort(),[]);
 async function run(intent:z.infer<typeof intentSchema>,path:string,body?:unknown,deferRefresh=false):Promise<RegistrationOutcome|undefined> {
  const endpoint=selectionEndpoint(path.slice(1).split("/"),body===undefined?"GET":"POST");
  if(intent.providerModel&&(family!=="platform"||intent.receiptPath!==providerModelReceiptPath(intent.providerModel,intent.key)||
   path!==(body===undefined?intent.receiptPath:"/platform-channels/"+intent.providerModel.connectionId+"/publish")))return;
  if(intent.registeredTextSettings&&(family!=="platform"||intent.receiptPath!=="/platform-channels/"+intent.registeredTextSettings.connectionId+
   (intent.registeredTextSettings.bailianEnterpriseText?"/receipts/":"/registered-text-receipts/")+intent.key||
   path!==(body===undefined?intent.receiptPath:"/platform-channels/"+intent.registeredTextSettings.connectionId+"/publish")))return;
  if(intent.presetRegistration&&(family!=="platform"||intent.receiptPath!=="/platform-channels/create/receipts/"+intent.key||
   path!==(body===undefined?intent.receiptPath:"/platform-channels/create")))return;
  if(!endpoint||active.current||body===undefined&&endpoint.receiptKey!==intent.key)return;
  if(family==="registered-chat"&&(!intent.registeredChat||intent.receiptPath!==registeredChatPath+"/receipts/"+intent.key||path!==(body===undefined?intent.receiptPath:registeredChatPath+"/select")))return;
  if(family==="enterprise-model-purposes"&&(!intent.modelChoice||intent.receiptPath!==purposePath+"/receipts/"+intent.key))return;
  if(titleApproval&&(!intent.approval||intent.receiptPath!==acquisitionTitleApprovalPath+"/receipts/"+intent.key))return;
  const controller=new AbortController();
  active.current=controller;
  const atSubmit=window.location.href;
  setBusy(true);
  setMessage("");
  try {
   const result=await modelRouteRequest(scope,path,endpoint.output as z.ZodType<unknown>,body===undefined?{signal:controller.signal}:{
    method:"POST",signal:controller.signal,headers:{"Content-Type":"application/json","Idempotency-Key":intent.key},
    body:JSON.stringify(body),
   });
   if(controller.signal.aborted)return;
   if(intent.presetRegistration&&!matchesPresetCreateResult((result as {result:unknown}).result,intent.presetRegistration))
    throw new ModelRouteError("OUTCOME_UNKNOWN");
   if(family==="enterprise-model-purposes"){
    const receipt=modelPurposeReceipt.parse(result);
    if(!intent.modelChoice||receipt.requestKey!==intent.key||receipt.organizationId!==scope.organizationId||receipt.actorId!==scope.userId||
     receipt.purpose!==intent.modelChoice.purpose||JSON.stringify(receipt.reference)!==JSON.stringify(intent.modelChoice.reference))
     throw new ModelRouteError("OUTCOME_UNKNOWN");
   }
   if(intent.registeredChat){
    const receipt=registeredChatReceipt.parse(result);
    if(receipt.requestKey!==intent.key||receipt.actorId!==scope.userId||receipt.memberId!==member||receipt.organizationId!==scope.organizationId||
     !matchesRegisteredChatSelection(intent.registeredChat,receipt.result))
     throw new ModelRouteError("OUTCOME_UNKNOWN");
   }
   if(intent.approval){
    const matches=titleApproval
     ? matchesAcquisitionTitleApprovalReceipt(acquisitionTitleApprovalReceipt.parse(result),intent.approval)
     : matchesStoreRouteChoiceApprovalReceipt(storeRouteChoiceApprovalReceipt.parse(result),intent.approval);
    if((result as {requestKey:string}).requestKey!==intent.key||!matches)
     throw new ModelRouteError("OUTCOME_UNKNOWN");
   }
   if(intent.registeredTextSettings){
    const resultReceipt=platformPublishReceipt.parse(result);
    if(resultReceipt.requestKey!==intent.key||resultReceipt.actorId!==scope.userId||resultReceipt.organizationId!==scope.organizationId||
      !matchesPlatformRegisteredTextSettings(resultReceipt,intent.registeredTextSettings))throw new ModelRouteError("OUTCOME_UNKNOWN");
   }
   let saved:RegistrationOutcome|undefined;
   if(intent.providerModel){
    const wanted=intent.providerModel;
    const bailianDraft=wanted.capabilityProfile===bailianPlainChatDraftProfile;
    const draft=wanted.capabilityProfile===officialOpenAIModelDraftProfile;
    const receipt=bailianDraft?platformBailianChatDraftReceipt.parse(result):
     draft?platformModelDraftReceipt.parse(result):platformPublishReceipt.parse(result);
    if(receipt.requestKey!==intent.key||receipt.actorId!==scope.userId||receipt.organizationId!==scope.organizationId||
     receipt.result.connectionId!==wanted.connectionId)throw new ModelRouteError("OUTCOME_UNKNOWN");
    if("model" in receipt.result){
     if(wanted.action!=="register"||receipt.result.model!==wanted.model||receipt.result.version!==receipt.revision||
      bailianDraft&&(!("credentialRevision" in receipt.result)||receipt.result.credentialRevision!==wanted.expectedConnectionRevision))throw new ModelRouteError("OUTCOME_UNKNOWN");
    }else{
     const model=receipt.result.textModels?.find(item=>item.model===wanted.model);
     if(("registeredText" in receipt)!==!!wanted.registeredText||
       "registeredText" in receipt&&(!("credentialRevision" in receipt)||receipt.credentialRevision!==wanted.expectedConnectionRevision)||
       !model||model.version!==receipt.revision||model.publicationVersion!==receipt.revision||
       wanted.action==="register"&&(model.priceId||model.organizations.length))throw new ModelRouteError("OUTCOME_UNKNOWN");
    }
    saved={revision:receipt.revision};
   }
   // Never carry the secret into the callback or trigger a directory read on
   // recovery. Match the receipt to this POST before following the new Key.
   let freshKey:SavedKey|undefined;
   if(family==="platform"&&body&&typeof body==="object"&&"apiKey" in body&&typeof body.apiKey==="string"){
    const receipt=z.object({organizationId:z.literal(scope.organizationId),actorId:z.literal(scope.userId),requestKey:z.literal(intent.key),
     result:z.object({connection:z.object({connectionId:z.string(),revision:z.string()})}).passthrough()}).parse(result);
    const {connectionId,revision}=receipt.result.connection;
    const creating=path==="/platform-channels/create"&&"template" in body&&"name" in body&&revision==="1"&&
     z.object({template:z.literal(String(body.template)),name:z.literal(String(body.name)),connectionId:z.literal(connectionId)}).safeParse(receipt.result.registration).success;
    const rotating=path==="/platform-channels/"+connectionId+"/credentials"&&"action" in body&&body.action==="set-key"&&
     "expectedRevision" in body&&body.expectedRevision===receipt.result.expectedRevision&&receipt.result.action==="set-key";
    if(!creating&&!rotating)throw new ModelRouteError("OUTCOME_UNKNOWN");
    freshKey={connectionId,revision,location:atSubmit};
   }
   pending.clear(intent);
   if(deferRefresh)return saved;
   setMessage("已保存。");
   try {await onSaved(intent.receiptPath,result,controller.signal,freshKey)} catch {if(!controller.signal.aborted)setMessage("本次已保存，当前状态暂时无法确认。")}
  } catch(error) {
   if(controller.signal.aborted)return;
   const code=error instanceof ModelRouteError?error.code:"UNAVAILABLE";
   const known=body!==undefined&&error instanceof ModelRouteError&&error.status<500&&code!=="OUTCOME_UNKNOWN";
   if(known)pending.clear(intent);
   if(!body&&intent.providerModel&&code==="NOT_FOUND"){
    setMissingReceipt(intent.key);
    setMessage("暂未查到原回执。可以按原请求号重新提交同一项，已保存的结果不会重复写入。");
   }else if(code==="CONFLICT")setMessage("配置或参考价已更新，请重新读取并确认。");
   else if(known&&code==="NEEDS_CONFIGURATION"&&intent.providerModel?.action==="register"&&
    (intent.providerModel.registeredText||intent.providerModel.capabilityProfile===bailianPlainChatDraftProfile)){
    const failure="添加失败，请重新获取型号列表后再选择。";
    setMessage(failure);
    return {failure};
   }
   else if(code==="NEEDS_CONFIGURATION")setMessage(needsConfiguration);
   else if(code==="FORBIDDEN")setMessage("当前账号无权完成这项操作。");
   else if(code==="INVALID")setMessage("请检查填写内容。");
   else setMessage("结果暂未确认，请使用原请求查询结果。");
   return {failure:known?"添加失败":"结果待核实"};
  } finally {
   if(!controller.signal.aborted)setBusy(false);
   if(active.current===controller)active.current=null;
  }
 }
 function send(path:string,receiptPrefix:string,body:object,presetRegistration?:PresetRegistrationIntent) {
  if(!pending.ready||pending.error||pending.command||active.current||!member)return;
  try {
   const key=crypto.randomUUID();
   const approval=path===storeRouteChoiceApprovalPath+"/publish"||titleApproval?purposeApprovalConfirmation.parse(body):undefined;
   const modelChoice=family==="enterprise-model-purposes"?modelPurposeConfirmation.parse(body):undefined;
   const registeredChat=family==="registered-chat"?registeredChatSelection.parse("useDefault" in body
    ?{useDefault:body.useDefault}
    :{connectionId:(body as z.infer<typeof registeredChatProfile>).connectionId,model:(body as z.infer<typeof registeredChatProfile>).model,protocol:(body as z.infer<typeof registeredChatProfile>).protocol}
   ):undefined;
   const registeredTextSettings=family==="platform"&&"textModel" in body&&"expectedConnectionRevision" in body?platformRegisteredTextSettingsIntent.parse({
    ...("registeredText" in body?{}:{bailianEnterpriseText:true}),
    connectionId:(body as {channel?:{connectionId:string}}).channel?.connectionId,
    expectedConnectionRevision:(body as {expectedConnectionRevision?:string}).expectedConnectionRevision,
    ...(body as {textModel?:{model:string,priceId:string,organizations:string[]}}).textModel,
   }):undefined;
   const intent={key,receiptPath:receiptPrefix+key,approval,modelChoice,presetRegistration,registeredChat,registeredTextSettings};
   pending.persist(intent);
   return run(intent,path,{...body,expectedMemberId:member});
  } catch {setMessage("暂无法记录本次操作，请重新打开页面。")}
 }
 function sendProvider(intent:z.infer<typeof intentSchema>,batch:boolean){
  if(!intent.providerModel)return;
  const {connectionId,model,action,expectedRevision,expectedConnectionRevision,capabilityProfile,registeredText}=intent.providerModel;
  return run(intent,"/platform-channels/"+connectionId+"/publish",{expectedMemberId:member,expectedRevision,expectedConnectionRevision,capabilityProfile,
   modelAction:action,channel:{connectionId,priceId:"",organizations:[]},textModel:{model,priceId:"",organizations:[]},...(registeredText?{registeredText}:{})},batch);
 }
 async function providerModel(connectionId:string,expectedConnectionRevision:string,expectedRevision:string,model:string,capabilityProfile:string,action:"register"|"configure",isRegisteredText=false):Promise<RegistrationOutcome>{
  if(!pending.ready||pending.error||active.current||!member)return {failure:"未处理"};
  try{
   const key=crypto.randomUUID(),providerModel={connectionId,model,action,expectedConnectionRevision,expectedRevision,capabilityProfile,...(isRegisteredText?{registeredText:true as const}:{})};
   const intent={key,receiptPath:providerModelReceiptPath(providerModel,key),providerModel};
   pending.persist(intent);
   return await sendProvider(intent,action==="register")??{failure:"结果待核实"};
  }catch{setMessage("无法记录本次操作，请先查询上次结果。");return {failure:"未处理"}}
 }
 const verify=()=>{if(pending.command)void run(pending.command,pending.command.receiptPath)};
 return {blocked:!pending.ready||pending.error||!!pending.command||busy, message, hasPending:!!pending.command,
  pendingApproval:pending.command?.approval, pendingChoice:pending.command?.modelChoice, verify, send, providerModel, busy,
  replay:pending.command?.providerModel&&missingReceipt===pending.command.key?()=>{
   const original=pending.read();
   if(original?.key===missingReceipt)void sendProvider(original,false);
  }:undefined,
  clearFeedback:()=>{if(!pending.command&&!active.current)setMessage("")}};
}

export function PlatformStoreRouteChoiceApproval({scope,member,organizationName,canPublish,disabled,inline=false}:{
 scope:ModelRouteScope;member:string;organizationName:string;canPublish:boolean;disabled:boolean;inline?:boolean;
}) {
 const path=storeRouteChoiceApprovalPath;
 const current=useQuery({
  queryKey:["model-services",scope,"store-route-choice-approval"],
  queryFn:({signal})=>modelRouteRequest(scope,path,currentStoreRouteChoiceApproval,{signal}),
  retry:false,gcTime:0,
 });
 type ApprovalView=z.infer<typeof currentStoreRouteChoiceApproval>;
 type ApprovedTarget=Extract<ApprovalView["result"],{enabled:true}>;
 const [confirmation,setConfirmation]=useState<
  {revision:string;approval:ApprovedTarget;action:"publish";targetVersion:string}
  |{revision:string;approval:ApprovedTarget;action:"withdraw"}
 >();
 const [receipt,setReceipt]=useState<z.infer<typeof storeRouteChoiceApprovalReceipt>>();
 const publishButton=useRef<HTMLButtonElement>(null);
 const withdrawButton=useRef<HTMLButtonElement>(null);
 const command=useConfigurationCommand(scope,member,async(_path,result)=>{
  setReceipt(storeRouteChoiceApprovalReceipt.parse(result));
  const refreshed=await current.refetch();
  if(refreshed.error)throw refreshed.error;
 },"store-route-choice-approval","用途条件或参考价已变化，请重新读取。");
 const view=current.isError?undefined:current.data;
 const target=view?.target;
 const activeApproval=view?.result.enabled?view.result:undefined;
 const stale=confirmation&&(confirmation.revision!==view?.revision||
  confirmation.action==="publish"&&confirmation.targetVersion!==target?.version);
 const blocked=disabled||!member||command.blocked||current.isFetching||!view;
 const organization=(id:string)=>id===scope.organizationId?organizationName:id;

 return <Card className={inline?"space-y-1 rounded-none border-0 bg-transparent text-sm":styles.panel} role={inline?"region":undefined} aria-label="聊天中识别店铺">
  {inline?<h3 className="text-sm font-semibold">专项授权：识别店铺</h3>:<h2>聊天中识别店铺</h2>}
  {!inline&&<p>让 Chat 根据你的话识别要用哪家店。这里仅管理开通许可，不会发起模型请求，也不会上架商品。</p>}
  {current.isError?<p role="alert">暂时无法确认是否允许识别店铺。</p>:!view?<p role="status">正在查看开通状态…</p>:
   <p>{view.result.enabled?`当前批准适用企业：${organization(view.result.organizationId)}`:
    view.revision==="NONE"?"尚未允许识别店铺。":"已取消识别店铺许可。"}</p>}
  {target&&<p>待发布范围：{organization(target.approval.organizationId)} · 北京百炼 {target.approval.model}</p>}
  {view&&!target&&<p>{inline?"暂不能开通：缺少可发布的店铺识别配置。由平台维护者准备此用途后再授权；添加普通型号不会开通。":"暂不能开通：平台还没有设置可用的店铺识别服务。"}</p>}
  <div className={styles.actions}>
   {(!inline||current.isError||!!target||!!activeApproval)&&<Button variant="outline" disabled={disabled||current.isFetching} onClick={()=>void current.refetch()}>重新读取</Button>}
   {inline&&!canPublish&&target&&<p>当前权限只能查看，请联系平台管理员发布。</p>}
   {canPublish&&target&&view&&<Button ref={publishButton} disabled={blocked}
    onClick={()=>setConfirmation({revision:view.revision,action:"publish",approval:target.approval,targetVersion:target.version})}>允许 Chat 识别店铺</Button>}
   {canPublish&&activeApproval&&view&&<Button ref={withdrawButton} variant="outline" disabled={blocked}
    onClick={()=>setConfirmation({revision:view.revision,action:"withdraw",approval:activeApproval})}>取消识别店铺许可</Button>}
   {command.hasPending&&<Button disabled={disabled||command.busy} onClick={command.verify}>
    {command.pendingApproval?.enabled===false?"查询本次撤回结果":"查询本次发布结果"}</Button>}
  </div>
  {command.message&&<p role="status">{command.message}</p>}
  {receipt&&<section aria-label="本次用途批准回执">
   <h3>{receipt.result.enabled?"发布回执":"撤回回执"}</h3>
   <dl><dt>批准版本</dt><dd className="break-all">{receipt.revision}</dd>
    <dt>请求编号</dt><dd className="break-all">{receipt.requestKey}</dd>
    {receipt.result.enabled&&<><dt>适用企业</dt><dd>{organization(receipt.result.organizationId)}</dd></>}</dl>
  </section>}
  {confirmation&&<AccountDialog title={confirmation.action==="publish"?"确认允许 Chat 识别店铺":"确认取消识别店铺许可"}
   onClose={()=>setConfirmation(undefined)} returnFocusRef={confirmation.action==="publish"?publishButton:withdrawButton}>
   {confirmation.action==="withdraw"&&<p>撤回后，该用途不能发起新的模型请求，已有请求和账务记录仍可查询。</p>}
   <dl><dt>适用企业</dt><dd>{organization(confirmation.approval.organizationId)}</dd>
    <dt>用途</dt><dd>普通 Chat 的店铺范围判断</dd>
    <dt>模型</dt><dd>北京百炼 {confirmation.approval.model}</dd>
    <dt>平台渠道编号</dt><dd className="break-all">{confirmation.approval.connectionId}</dd>
    <dt>参考价版本</dt><dd className="break-all">{confirmation.approval.priceVersion}</dd>
    <dt>有效期至（北京时间）</dt><dd><time dateTime={confirmation.approval.validUntil}>{
     new Intl.DateTimeFormat("zh-CN",{dateStyle:"medium",timeStyle:"short",timeZone:"Asia/Shanghai"}).format(new Date(confirmation.approval.validUntil))
    }</time></dd></dl>
   {stale&&<p role="alert">用途范围或当前批准已更新，请重新确认。</p>}
   <div className={styles.actions}>
    <Button variant="outline" onClick={()=>setConfirmation(undefined)}>取消</Button>
    <Button disabled={!canPublish||blocked||!!stale} onClick={()=>{
     const input=confirmation.action==="publish"
      ? {expectedRevision:confirmation.revision,expectedTargetVersion:confirmation.targetVersion,enabled:true}
      : {expectedRevision:confirmation.revision,enabled:false};
     void command.send(path+"/publish",path+"/receipts/",input);
     setConfirmation(undefined);
    }}>{confirmation.action==="publish"?"确认发布":"确认撤回"}</Button>
   </div>
  </AccountDialog>}
 </Card>;
}

export function PlatformAcquisitionTitleApproval({scope,member,organizationName,canPublish,disabled,inline=false}:{
 scope:ModelRouteScope;member:string;organizationName:string;canPublish:boolean;disabled:boolean;inline?:boolean;
}) {
 const path=acquisitionTitleApprovalPath;
 const current=useQuery({
  queryKey:["model-services",scope,"acquisition-title-approval"],
  queryFn:({signal})=>modelRouteRequest(scope,path,currentAcquisitionTitleApproval,{signal}),
  retry:false,gcTime:0,
 });
 type Approval=Extract<z.infer<typeof currentAcquisitionTitleApproval>["result"],{enabled:true}>;
 type Confirmation=z.infer<typeof purposeApprovalConfirmation>;
 const [confirmation,setConfirmation]=useState<{approval:Approval;command:Confirmation}>();
 const [receipt,setReceipt]=useState<z.infer<typeof acquisitionTitleApprovalReceipt>>();
 const publishButton=useRef<HTMLButtonElement>(null);
 const withdrawButton=useRef<HTMLButtonElement>(null);
 const command=useConfigurationCommand(scope,member,async(_path,result)=>{
  setReceipt(acquisitionTitleApprovalReceipt.parse(result));
  const refreshed=await current.refetch();
  if(refreshed.error)throw refreshed.error;
 },"acquisition-title-approval","标题批准条件已变化，请重新读取。");
 const view=current.isError?undefined:current.data;
 const target=view?.target;
 const active=view?.result.enabled?view.result:undefined;
 const expected=confirmation?.command;
 const stale=expected&&(expected.expectedRevision!==view?.revision||
  expected.enabled&&expected.expectedTargetVersion!==target?.version);
 const blocked=disabled||!member||command.blocked||current.isFetching||!view;
 const organization=(id:string)=>id===scope.organizationId?organizationName:id;
 const expiry=(value:string)=>new Intl.DateTimeFormat("zh-CN",{dateStyle:"medium",timeStyle:"short",timeZone:"Asia/Shanghai"}).format(new Date(value));

 return <Card className={inline?"space-y-1 rounded-none border-0 bg-transparent text-sm":styles.panel} role={inline?"region":undefined} aria-label="聊天中生成英文商品标题">
  {inline?<h3 className="text-sm font-semibold">专项授权：采集商品英文标题</h3>:<h2>聊天中生成英文商品标题</h2>}
  <p>{inline?"开通只是授予许可；仍需启用 Chat，标题须人工确认。":"适用于已采集的商品。开通后仍需启用 Chat；建议标题要人工确认才会采用。"}</p>
  {current.isError?<p role="alert">暂时无法读取标题批准状态。</p>:!view?<p role="status">正在读取标题批准…</p>:
   <p>{active?(`当前批准适用企业：${organization(active.organizationId)}`):
    view.revision==="NONE"?"尚未开放生成英文标题。":"当前标题批准已撤回。"}</p>}
  {view&&<p>{target?`待发布企业：${organization(target.approval.organizationId)}`:inline?"暂不能开通：缺少可发布的英文标题配置。由平台维护者接入此用途后再授权；添加普通型号不会开通。":"暂不能开通：平台还没有设置可用的标题生成服务。"}</p>}
  <div className={styles.actions}>
   {(!inline||current.isError||!!target||!!active)&&<Button variant="outline" disabled={disabled||current.isFetching} onClick={()=>void current.refetch()}>重新读取标题开通状态</Button>}
   {inline&&!canPublish&&target&&<p>当前权限只能查看，请联系平台管理员发布。</p>}
   {canPublish&&target&&view&&<Button ref={publishButton} disabled={blocked} onClick={()=>setConfirmation({
    approval:target.approval,command:{enabled:true,expectedRevision:view.revision,expectedTargetVersion:target.version},
   })}>发布标题批准</Button>}
   {canPublish&&active&&view&&<Button ref={withdrawButton} variant="outline" disabled={blocked} onClick={()=>setConfirmation({
    approval:active,command:{enabled:false,expectedRevision:view.revision},
   })}>撤回标题批准</Button>}
   {command.hasPending&&<Button disabled={disabled||command.busy} onClick={command.verify}>查询本次标题批准结果</Button>}
  </div>
  {command.message&&<p role="status">{command.message}</p>}
  {receipt&&<section aria-label="本次标题批准回执">
   <h3>{receipt.result.enabled?"标题批准发布回执":"标题批准撤回回执"}</h3>
   <dl><dt>适用企业</dt><dd>{organization(receipt.result.organizationId)}</dd>
    <dt>批准版本</dt><dd className="break-all">{receipt.revision}</dd>
    <dt>请求编号</dt><dd className="break-all">{receipt.requestKey}</dd></dl>
  </section>}
  {confirmation&&<AccountDialog title={confirmation.command.enabled?"确认发布标题批准":"确认撤回标题批准"}
   onClose={()=>setConfirmation(undefined)} returnFocusRef={confirmation.command.enabled?publishButton:withdrawButton}>
   {!confirmation.command.enabled&&<p>撤回后停止新的标题生成请求，已有任务和审核结果仍可查询。</p>}
   <dl><dt>适用企业</dt><dd>{organization(confirmation.approval.organizationId)}</dd>
    <dt>用途</dt><dd>普通 Chat 生成采集商品英文标题</dd>
    <dt>模型</dt><dd>北京百炼 Qwen4-Max</dd>
    <dt>参考价版本</dt><dd className="break-all">{confirmation.approval.priceVersion}</dd>
    <dt>有效期至（北京时间）</dt><dd><time dateTime={confirmation.approval.validUntil}>{expiry(confirmation.approval.validUntil)}</time></dd></dl>
   {stale&&<p role="alert">标题用途或当前批准已更新，请重新确认。</p>}
   <div className={styles.actions}>
    <Button variant="outline" onClick={()=>setConfirmation(undefined)}>取消</Button>
    <Button disabled={!canPublish||blocked||!!stale} onClick={()=>{
     void command.send(path+"/publish",path+"/receipts/",confirmation.command);
     setConfirmation(undefined);
    }}>{confirmation.command.enabled?"确认发布标题批准":"确认撤回标题批准"}</Button>
   </div>
  </AccountDialog>}
 </Card>;
}

function matchesSearch(search:string,...terms:string[]) {
 const needle=search.trim().toLowerCase();
 return terms.some(term=>term.toLowerCase().includes(needle));
}

function ModelSearch({value,onChange,label="搜索型号或渠道"}:{value:string;onChange:(value:string)=>void;label?:string}) {
 return <label className={styles.search}>
  <Search size={16} aria-hidden="true"/>
  <input type="search" aria-label={label} placeholder={label} value={value}
   onKeyDown={event=>{if(event.key==="Enter")event.preventDefault()}} onChange={event=>onChange(event.target.value)}/>
 </label>;
}

function purposeFee(option:ModelOption,purpose?:string){
 if(!option.ready&&!option.billingMode)return "暂不可选";
 if(option.configurationOnly)return "发起任务时会核验模型是否可用";
 if(purpose==="product.image.manual"&&option.billingMode==="usage_only")return businessFeeLabel(option);
 if(purpose==="product.image.manual"||generationPurposes.some(p=>p===purpose)){
  if(option.billingMode==="usage_only"&&option.channel!=="bailian"&&option.channel!=="enterprise-bailian-beijing-catalog-v1")
   return "企业直接向 "+(option.channel==="openai-direct"?"OpenAI":"服务商")+" 付费，硕米不扣点。超额由企业承担，并暂停该账号的图片调用";
  if(option.price?.usageVersion===openAIImageTokensVersion||isPresetImagePrice(option.price?.usageVersion))return "按实际用量结算，每张最多扣 70 点。超额由平台承担，并暂停该账号的图片调用";
 }
 return businessFeeLabel(option);
}

function ChoiceDetails({option,purpose}:{option:ModelOption;purpose?:string}) {
 const price=option.price;
 return <>
  <strong className="block">{modelChannelLabel(option.channel,option.channelName)}</strong>
  <span className="block">{option.model} · {serviceSourceLabel(option.source)}</span>
  <span className="block">{purposeFee(option,purpose)}</span>
  {price&&(option.category==="image-generation"?
   isPresetImagePrice(price.usageVersion)?<span className="block">{formatPresetImagePrice({
    ability:purpose==="product.image.manual"?"editing":"generation",currency:price.currency==="CNY"?"CNY":"USD",imageMicros:price.rates.outputImagePerItem,
    inputText:price.rates.inputText,inputImage:price.rates.inputImage,outputText:price.rates.outputText,outputImage:price.rates.outputImage,
   })}</span>:
   price.usageVersion===openAIImageTokensVersion?
    <span className="block">{formatImageTokenRates({textInput:price.rates.inputText,imageInput:price.rates.inputImage,imageOutput:price.rates.outputImage})}</span>:
   !!price.rates.outputImagePerItem&&<span className="block">每张 {formatCurrencyMicros(price.rates.outputImagePerItem)} {price.currency}</span>:
   <span className="block">{option.category==="multimodal"?"看图":"文字"}参考价（每百万计费单位） · 输入 {formatCurrencyMicros(price.rates.inputText)} {price.currency} · 输出 {formatCurrencyMicros(price.rates.outputText)} {price.currency}</span>)}
 </>;
}

const chatPlan="aiworkbench_chat_plan";
const conversation="commerce.goal.decision";
const conversationLabel="Chat · 普通聊天与经营任务";
const chatLabel="Chat · 普通聊天与任务规划";
const purposePath="/enterprise/model-purposes";
const chatHref=modelServicesPath+"?view=purposes#chat";
function usePurposeView(scope:ModelRouteScope,enabled:boolean) {
 return useQuery({queryKey:["model-services",scope,"model-purposes"],
  queryFn:({signal})=>readWorkspace(scope,purposePath,currentModelPurposes,{signal}),enabled,retry:false,gcTime:0});
}
function usePurposeOptions(scope:ModelRouteScope,purpose?:PurposeRow["purpose"]){
 return useQuery({queryKey:["model-services",scope,"purpose-options",purpose],
  queryFn:({signal})=>readWorkspace(scope,purposePath+"/options/"+purpose,currentModelPurposes,{signal}),
  enabled:!!purpose,retry:false,gcTime:0});
}
export function EnterpriseConversation({scope,disabled}:{scope:ModelRouteScope;disabled:boolean}) {
 const query=usePurposeView(scope,!disabled);
 const selection=query.data?.view.rows.find(row=>row.purpose===conversation);
 const current=!disabled&&!query.isError&&!query.isFetching?selection?.current:undefined;
 return <BusinessServiceRow title={conversationLabel} category="text"
  identity={current?<ModelName model={current}/>:"型号待确认"} source={current?.source}
  fee={current?.ready?businessFeeLabel(current):undefined}
  status={!current?"待确认":!current.ready?"暂不可用":selection?.specified?"已选用":"跟随企业文本模型"} ready={current?.ready} attention={!current?.ready}
  note={current?.configurationOnly?"发送时核验模型是否可用。":undefined}
  action={<Link className={panel.link} prefetch={false} href={chatHref}>按业务选 Chat 模型</Link>}/>;
}
const registeredChatPath="/enterprise/registered-chat";
function registeredChatModelLabel(model:string){
 // A saved provider/model reference is not a display label. Keep the wire value unchanged.
 return /^settings\/[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(model)?"已选用模型，名称待确认":model;
}
function useRegisteredChatView(scope:ModelRouteScope,enabled=true,refetchOnMount=true){
 return useQuery({queryKey:["model-services",scope,"registered-chat"],queryFn:({signal})=>readWorkspace(scope,registeredChatPath,currentRegisteredChat,{signal}),enabled,refetchOnMount,retry:false,gcTime:0});
}
type ChatCatalog=z.infer<typeof providerResult>["result"];
function directoryNotice(status:ChatCatalog["status"]|"forbidden",compatible:boolean){
 switch(status){
  case "empty":return compatible?"账号返回的型号列表为空，可以手填准确型号。":"账号没有可显示的型号，请核对目录权限。";
  case "unsupported":return compatible?"此兼容服务不提供型号列表，可以手填准确型号。":"此账号未启用型号目录，请联系管理员核对。";
  case "partial":return "仅显示提供方返回的部分型号。";
  case "listed":return "";
  case "denied":return "服务商拒绝读取型号，请检查密钥和目录权限。";
  case "forbidden":return "此账号暂未获准读取服务目录，请联系管理员核对权限。";
  case "throttled":return "请求过于频繁，请稍后重新获取。";
  case "timeout":return "读取型号超时，请稍后重试。";
  case "unconfirmed":return "服务商返回的列表不完整或格式有误，请核对服务地址后重试。";
  default:return "获取型号失败，请核对账号设置和网络后重试。";
 }
}
export function EnterpriseRegisteredChat({scope,member,disabled=false,onSaved,inline=false,inPurpose=false,sharedEnabled=false,pendingOnly=false}:{
 scope:ModelRouteScope;member:string;disabled?:boolean;onSaved:()=>Promise<unknown>;inline?:boolean;inPurpose?:boolean;sharedEnabled?:boolean;pendingOnly?:boolean;
}){
 const [connection,setConnection]=useState("");
 const [model,setModel]=useState("");
 const [explicitProtocol,setExplicitProtocol]=useState<z.infer<typeof registeredChatProfile>["protocol"]>();
 const [useDefault,setUseDefault]=useState(false);
 const [openedRevision,setOpenedRevision]=useState<string>();
 const [credentialAtChoice,setCredentialAtChoice]=useState<string>();
 const trigger=useRef<HTMLButtonElement>(null);
 const query=useRegisteredChatView(scope,true,!inPurpose);
 // In the purpose list the parent already owns this query. Read the same cache for reset previews.
 const purposes=usePurposeView(scope,sharedEnabled&&!inPurpose);
 const plan=sharedEnabled&&!disabled&&!purposes.isError&&!purposes.isFetching?purposes.data?.view.rows.find(row=>row.purpose===chatPlan):undefined;
 const unified=!!purposes.data?.view.rows.some(row=>row.purpose===conversation);
 const restoreChat=unified?"取消普通聊天指定":"恢复与任务规划共用";
 const shared=plan?.current?.plainChatReady?plan.current:undefined;
 const sharedInfo=shared?<><strong>{shared.model}</strong> · {modelChannelLabel(shared.channel,shared.channelName)} · {businessFeeLabel(shared)}</>:
  plan?"当前 Chat 设置无法用于普通聊天，请选择支持普通聊天的型号。":"尚未确认原设置的型号和费用。";
 const sharedLink=<Link className={panel.link} prefetch={false} href={chatHref}>按业务选 Chat 模型</Link>;
 const command=useConfigurationCommand(scope,member,async()=>{
  const updated=await query.refetch();await onSaved();if(updated.error)throw updated.error;
  setOpenedRevision(undefined);
 },"registered-chat","这个服务连接已变化。请核对服务账号后重新选择。");
 const view=query.data?.view;
 const chosen=view?.channels.find(row=>row.connectionId===connection);
 const responsesEligible=chosen?.responsesModels?.includes(model.trim())??false;
 const savedResponsesUnavailable=view?.models.some(row=>row.connectionId===connection&&row.model===model.trim()&&row.protocol==="responses"&&!row.ready)??false;
 const savedLegacyReady=view?.models.some(row=>row.connectionId===connection&&row.model===model.trim()&&
  (row.protocol==="chat-completions"&&row.ready||row.savedLegacyReady))??false;
 const legacyEligible=savedLegacyReady||!!chosen?.chatCompletionsModels?.includes(model.trim());
 const hasDirectory=!!(chosen?.officialDirectory||chosen?.compatibleOpenAI);
 const target=JSON.stringify([scope.userId,scope.organizationId,member,connection,chosen?.credentialRevision,view?.revision]);
 const [catalog,setCatalog]=useState<{target:string;status:ChatCatalog["status"]|"forbidden"|"loading";models?:string[]}>();
 const request=useRef<AbortController|null>(null);
 useEffect(()=>()=>{request.current?.abort();request.current=null;},[target,openedRevision]);
 const result=catalog?.target===target?catalog:undefined;
 const manual=chosen?.compatibleOpenAI&&(result?.status==="empty"||result?.status==="unsupported");
 const textOptions=result?.models?.filter(name=>{
  const services=officialOpenAIModelServices(name);
  return !services.length||services.includes("text");
 });
 const fromDirectory=chosen?.officialDirectory&&!savedResponsesUnavailable&&textOptions?.includes(model);
 const officialModels=[...new Set([...(chosen?.responsesModels??[]),...(chosen?.chatCompletionsModels??[]),...(textOptions??[]),
  ...(view?.models.filter(item=>item.connectionId===connection).map(item=>item.model)??[])])];
 const compatibleEligible=chosen?.compatibleOpenAI&&(savedLegacyReady||manual||result?.models?.includes(model));
 const protocol=explicitProtocol??(responsesEligible?"responses":"chat-completions");
 const profile=chosen&&(chosen.officialOpenAI?
  protocol==="responses"?responsesEligible:fromDirectory||explicitProtocol==="chat-completions"&&legacyEligible
  :compatibleEligible&&protocol==="chat-completions")?registeredChatProfile.safeParse({connectionId:chosen.connectionId,model:model.trim(),protocol}):undefined;
 const changed=inline&&openedRevision!==undefined&&(view?.revision!==openedRevision||
  credentialAtChoice!==undefined&&chosen?.credentialRevision!==credentialAtChoice);
 const locked=disabled||command.blocked||query.isFetching||query.isError||!member||changed;
 async function loadChatDirectory(){
  if(locked||!chosen||!hasDirectory||request.current)return;
  const controller=new AbortController();
  request.current=controller;
  setModel("");setExplicitProtocol(undefined);setCatalog({target,status:"loading"});
  command.clearFeedback();
  try{
   const endpoint=chosen.compatibleOpenAI?"/compatible-model-directory":"/model-directory";
   const reply=await modelRouteRequest<z.infer<typeof providerResult>>(scope,"/managed-channels/"+connection+endpoint,chosen.compatibleOpenAI?compatibleDirectoryReply:providerResult,{
    method:"POST",headers:{"Content-Type":"application/json"},signal:controller.signal,
    body:JSON.stringify({expectedRevision:chosen.credentialRevision,expectedMemberId:member}),
   });
   if(controller.signal.aborted)return;
   if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.memberId!==member||
    reply.connectionId!==connection||reply.expectedRevision!==chosen.credentialRevision)throw new Error();
   setCatalog({target,...reply.result});
  }catch(error){
   if(!controller.signal.aborted)setCatalog({target,status:error instanceof ModelRouteError&&error.status===403?"forbidden":"unavailable"});
  }finally{if(request.current===controller)request.current=null}
 }
 function chooseChannel(id:string,name:string,nextProtocol?:typeof protocol){
  request.current?.abort();request.current=null;setCatalog(undefined);
  setConnection(id);setModel(name);setExplicitProtocol(nextProtocol);
  setCredentialAtChoice(view?.channels.find(item=>item.connectionId===id)?.credentialRevision);
  command.clearFeedback();
 }
 function chooseExisting(value:string){
  setUseDefault(value==="default");
  const found=view?.models[Number(value)];
  chooseChannel(found?.connectionId??"",found?.model??"",found?.protocol);
 }
 const form=<>
  {inline&&<p>单独指定自有账号后，普通聊天优先使用该账号。失效时停止发送。</p>}
  {changed&&<p role="alert">配置或企业账号已变化，请返回后重新选择。</p>}
  {!view?<p role={query.isError?"alert":"status"}>{query.isError?"暂时无法读取普通聊天设置。":"正在读取普通聊天设置。"}</p>:
  !view.channels.length&&!view.models.length&&!view.current?<p>如需单独指定普通聊天，请先在「服务提供方」保存企业自有账号。</p>:
   <form className={styles.form} onSubmit={event=>{
    event.preventDefault();
    if(locked)return;
    if(useDefault){
     if(view.current)void command.send(registeredChatPath+"/select",registeredChatPath+"/receipts/",{useDefault:true,expectedRevision:view.revision});
     return;
    }
    if(!profile?.success||!chosen)return;
    void command.send(registeredChatPath+"/select",registeredChatPath+"/receipts/",{...profile.data,expectedCredentialRevision:chosen.credentialRevision,expectedRevision:view.revision});
   }}>
    {(view.models.length>0||view.current)&&<label className={styles.field}>已保存型号
     <select aria-label="已保存型号" disabled={locked} onChange={event=>chooseExisting(event.target.value)} value={useDefault?"default":view.models.findIndex(row=>row.connectionId===connection&&row.model===model&&row.protocol===protocol).toString()}>
      <option value="-1">选择已有型号或从列表添加</option>
      <option value="default">{plan?restoreChat:"使用原默认"}</option>
      {view.models.map((row,index)=><option value={index} key={row.connectionId+":"+row.model+":"+row.protocol}>{view.channels.find(item=>item.connectionId===row.connectionId)?.label??"原服务账号"} · {registeredChatModelLabel(row.model)}{row.protocol==="responses"?" · Responses":""}{row.ready?"":"（连接已变化）"}</option>)}
     </select></label>}
    {useDefault?<p>恢复后保留已保存型号。{sharedInfo}</p>:<>
    <label className={styles.field}>服务账号<select aria-label="服务账号" required disabled={locked} value={connection} onChange={event=>{setUseDefault(false);chooseChannel(event.target.value,"")}}>
     <option value="">选择已保存的账号</option>
     {view.channels.map(row=><option key={row.connectionId} value={row.connectionId}>{row.label}</option>)}
    </select></label>
    {hasDirectory&&<>
     <Button type="button" variant="outline" disabled={locked||result?.status==="loading"} onClick={()=>void loadChatDirectory()}>
      {result?.status==="loading"?"正在获取…":result?"重新获取":"获取模型列表"}
     </Button>
     {result&&result.status!=="loading"&&result.status!=="listed"&&<p role="status">{directoryNotice(result.status,!!chosen?.compatibleOpenAI)}</p>}
     {manual&&<label className={styles.field}>型号 ID<input aria-label="型号 ID" required maxLength={128} autoComplete="off" spellCheck={false} value={model}
      disabled={locked} onChange={event=>{setModel(event.target.value);setExplicitProtocol(undefined)}}/></label>}
    </>}
    {chosen?.officialDirectory&&result?.status==="listed"&&!textOptions?.length&&<p role="status">目录中没有可选的文字型号。</p>}
    {fromDirectory&&<p>接口：Chat Completions。目录可见不代表已测试通过。</p>}
    {chosen?.officialOpenAI&&!hasDirectory&&!officialModels.length&&<p role="status">此账号暂无已确认支持普通聊天的型号，请联系管理员核对型号和接口配置。</p>}
    {(chosen?.officialOpenAI&&officialModels.length>0||chosen?.compatibleOpenAI&&result?.models)&&
     <label className={styles.field}>型号<select aria-label="型号 ID" required disabled={locked} value={model}
      onChange={event=>{setModel(event.target.value);setExplicitProtocol(undefined)}}>
      <option value="">请选择型号</option>
      {(chosen.officialOpenAI?officialModels:result?.models??[]).map(name=><option key={name} value={name}>{registeredChatModelLabel(name)}</option>)}
     </select></label>}
    {responsesEligible&&<><p>接口：{protocol==="responses"?"Responses":"Chat Completions（旧接口）"}。型号有文字与流式能力记录，不代表此账号已实际连通。</p>
    {legacyEligible&&<details><summary>高级：旧接口</summary><label className={styles.field}><input type="checkbox" checked={protocol==="chat-completions"} disabled={locked}
     onChange={event=>setExplicitProtocol(event.target.checked?"chat-completions":"responses")}/>使用旧接口 Chat Completions</label></details>}</>}
    {chosen?.officialOpenAI&&!fromDirectory&&model.trim()&&(!responsesEligible||savedResponsesUnavailable)&&explicitProtocol!=="chat-completions"&&
     <p role="status">{savedLegacyReady?"Responses 当前不可用。可以手动切回已保存的旧接口。":"这个型号还没有文字与流式能力记录，不能选用 Responses。账号保存不代表型号可用。"}</p>}
    {chosen?.officialOpenAI&&(!responsesEligible||savedResponsesUnavailable)&&savedLegacyReady&&explicitProtocol!=="chat-completions"&&
     <Button type="button" variant="outline" disabled={locked} onClick={()=>setExplicitProtocol("chat-completions")}>切回旧接口</Button>}
    {chosen&&<p>{businessFeeLabel({source:"enterprise",billingMode:"usage_only"})}。</p>}</>}
    <div className={styles.actions}>
     {inline&&<Button type="button" variant="outline" disabled={command.busy} onClick={()=>setOpenedRevision(undefined)}>取消</Button>}
     <Button type="submit" disabled={locked||(useDefault?!view.current:!profile?.success)}>保存并选用</Button>
    </div>
   </form>}
  {query.isError&&<Button variant="outline" onClick={()=>void query.refetch()}>重新读取</Button>}
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending&&<Button type="button" variant="outline" disabled={command.busy} onClick={command.verify}>查询本次保存结果</Button>}
 </>;
 const current=view?.current;
 const followsPlan=plan&&view&&!current&&!query.isFetching&&!query.isError;
 if(inline){
  const confirmed=current&&!query.isFetching&&!query.isError&&!disabled?current:undefined;
  const label=view?.channels.find(item=>item.connectionId===confirmed?.connectionId)?.label;
  const mode=confirmed?"单独指定":view&&!query.isError&&!disabled&&!query.isFetching?"沿用原设置":"未确认";
  const identity=confirmed?<><strong>{(confirmed.ready?"":"原配置 · ")+registeredChatModelLabel(confirmed.model)}</strong>{label&&<small>{label}{confirmed.protocol==="responses"?" · Responses":""}</small>}</>:view&&!query.isError&&!disabled?"沿用原设置":"未能确认当前型号";
  const feedback=openedRevision===undefined&&<>
    {command.message&&<small role="status">{command.message}</small>}
    {command.hasPending&&<Button type="button" variant="outline" disabled={command.busy} onClick={command.verify}>查询本次保存结果</Button>}
  </>;
  if(pendingOnly)return feedback;
  const action=<div className={inPurpose?purposeStyles.actions:panel.businessAction}>
    {query.isError?<Button variant="link" onClick={()=>void query.refetch()}>重新读取</Button>:
     <Button ref={trigger} variant={inPurpose?"outline":"link"} className={inPurpose?styles.prototypeMode:undefined} data-specified={inPurpose&&!!confirmed||undefined} disabled={!view||locked&&openedRevision===undefined} onClick={()=>{
      if(!view)return;
      chooseChannel(current?.connectionId??"",current?.model??"",current?.protocol);setUseDefault(false);setOpenedRevision(view.revision);
     }} aria-label="选择普通聊天模型">{followsPlan?"单独用自有账号":inPurpose?<>{mode}<ChevronDown size={14} aria-hidden="true"/></>:"更换"}</Button>}
    {inPurpose&&confirmed&&plan&&view&&<Button type="button" variant="ghost" aria-label={restoreChat} title={restoreChat}
     disabled={locked} onClick={()=>{chooseExisting("default");setOpenedRevision(view.revision)}}><RotateCcw size={16} aria-hidden/></Button>}
    {feedback}
    {openedRevision!==undefined&&<AccountDialog title="选择普通聊天模型" onClose={()=>{if(!command.busy)setOpenedRevision(undefined)}} returnFocusRef={trigger}>{form}</AccountDialog>}
   </div>;
  if(followsPlan){
   const custom=view.channels.length||view.models.length||command.hasPending?action:null;
   if(inPurpose&&unified)return <section className={styles.prototypePurposeRow} aria-label="普通聊天" id="chat">
    <div><h3>普通聊天</h3><small>未启用共用 Chat 时使用此设置</small></div>
    <div className={styles.registeredChatIdentity}>{sharedInfo}</div>
    {custom}
   </section>;
   if(inPurpose)return custom;
   return <BusinessServiceRow title="普通聊天" description="不执行任务的文字问答" category="text"
    identity={shared?<ModelName model={shared}/>:"尚未选用聊天型号"} source={shared?.source} fee={shared&&businessFeeLabel(shared)}
    status={shared?"已选用":"待配置"} ready={!!shared} attention={!shared}
    note={shared?unified?"未启用共用 Chat，沿用原普通聊天设置。":"与任务规划共用 Chat 模型。":"请在按业务选模型中选择支持普通聊天的型号。"}
    action={<div className={panel.businessAction}>{sharedLink}{feedback}</div>}/>;
  }
  if(inPurpose)return <section className={styles.prototypePurposeRow} aria-label="普通聊天" id={unified?"chat":undefined}>
   <div><h3>普通聊天</h3><small>回答日常问题，不执行任务</small></div>
   <div className={styles.registeredChatIdentity}>{confirmed?identity:<strong>{query.isFetching?"正在读取…":"型号未确认"}</strong>}
    <p>{confirmed?confirmed.ready?"企业自有 · "+businessFeeLabel({source:"enterprise",billingMode:"usage_only"}):"连接已变化，不会自动换账号。":"费用未确认"}</p>
   </div>{action}
  </section>;
  return <BusinessServiceRow title="普通聊天" description="不执行任务的文字问答" category="text" identity={identity}
   source={confirmed?"enterprise":undefined} fee={confirmed?.ready?businessFeeLabel({source:"enterprise",billingMode:"usage_only"}):undefined}
   status={query.isFetching?"读取中":query.isError||disabled?"待确认":confirmed?.ready?"已选用":confirmed?"不可用":"沿用原设置"}
   ready={confirmed?.ready} attention={!query.isFetching&&(query.isError||!!confirmed&&!confirmed.ready)}
   note={confirmed?(confirmed.ready?"普通聊天单独指定":"连接已变化，不会自动换账号。"):view&&!query.isError&&!query.isFetching&&!disabled?"未单独指定；原型号与费用不由此处确认。":undefined}
   action={action}/>;
 }
 return <Card className={styles.panel} role="region" aria-label="普通聊天模型">
  <h2>普通聊天</h2>
  {view&&!query.isError&&<p>{current?<>{current.ready?"当前选用":"原配置"} <strong>{registeredChatModelLabel(current.model)}</strong>{!current.ready?"，连接已变化，重新选择前不会发送。":" · 企业自有账号付费"}</>:followsPlan?sharedInfo:"未单独设置普通聊天型号，沿用原设置。"}</p>}
  {plan&&sharedLink}
  <p>单独指定的自有账号优先用于普通聊天，失效后停止发送。</p>
  {form}
 </Card>;
}

export function EnterpriseTextChoice({scope,member,focusId,providerEntry,onSaved,onBusyChange,retryRead,publishedRevision,workspace=false,inline=false,card,canAdd=false,purposesEnabled=false,disabled=false}:{
 scope:ModelRouteScope;member:string;focusId?:string;providerEntry?:ProviderModelHint;publishedRevision?:string;retryRead?:()=>void;onSaved:()=>Promise<unknown>;
 onBusyChange?:(busy:boolean)=>void;
 workspace?:boolean;inline?:boolean;card?:React.ReactNode;canAdd?:boolean;purposesEnabled?:boolean;disabled?:boolean;
}) {
 const [choosing,setChoosing]=useState(false);
 const [search,setSearch]=useState("");
 const [selected,setSelected]=useState<ModelOption>();
 const [openedRevision,setOpenedRevision]=useState("");
 const button=useRef<HTMLButtonElement>(null);
 const requestedChoice=useRef<string|undefined>(undefined);
 const query=useTextChoice(scope,true);
 const offline=useModelOffline();
 const retry=retryRead??(temporaryReadFailure(query.error)?()=>void query.refetch():undefined);
 const rejected=query.isError&&!temporaryReadFailure(query.error);
 const view=rejected?undefined:query.data?.view;
 // Do not revive an unauthorized draft if a later read succeeds.
 if(rejected&&choosing){setChoosing(false);setSelected(undefined);setSearch("")}
 const command=useConfigurationCommand(scope,member,async()=>{
  setChoosing(false);setSelected(undefined);
  const refreshed=await query.refetch();
  await onSaved();
  if(refreshed.error)throw refreshed.error;
 },"enterprise-text");
 const selecting=choosing||command.busy||command.hasPending;
 useLayoutEffect(()=>{
  if(!selecting||!onBusyChange)return;
  onBusyChange(true);
  return ()=>onBusyChange(false);
 },[selecting,onBusyChange]);
 useEffect(()=>{
  if(!focusId||!view||!button.current||button.current.disabled||requestedChoice.current===focusId)return;
  requestedChoice.current=focusId;
  // An explicit “去选用模型” opens the chooser, never confirms or writes a choice.
  if(workspace)button.current.click();
  else button.current.focus();
 },[focusId,view,workspace,disabled,command.blocked,query.isError,query.isFetching]);
 if(!view&&card)return <button type="button" disabled={!query.isError||disabled} className={styles.prototypeDefaultCard} onClick={()=>void query.refetch()}>
  {card}<small>{query.isError?"重新读取文本模型":"正在读取可选型号…"}</small></button>;
 if(!view&&inline)return query.isError?<Button variant="link" onClick={()=>void query.refetch()}>重新读取文本模型</Button>:<span>读取中…</span>;
 if(!view)return <Card className={styles.panel}><h2>企业文本模型</h2><p>{query.isError?"暂时无法读取文本模型。":"正在读取文本模型…"}</p>{query.isError&&<Button onClick={()=>void query.refetch()}>重新读取</Button>}</Card>;
 const stale=choosing&&(view.revision!==openedRevision||publishedRevision!==undefined&&publishedRevision!==openedRevision);
 const options=view.options.filter(option=>matchesSearch(search,option.model,modelChannelLabel(option.channel,option.channelName)));
 const quoteChanged=!!selected&&!view.options.some(option=>option.ready&&option.reference.id===selected.reference.id&&
  option.reference.version===selected.reference.version&&option.quote===selected.quote&&
  option.source===selected.source&&option.billingMode===selected.billingMode);
 const purposes=[...new Set((view.purposes??[]).map(p=>operationLabels[p]??"其他已启用的文本用途"))];
 const cannotChoose=disabled||offline||!!retry||command.blocked||query.isError||query.fetchStatus!=="idle"||!member;
 const preferred=providerEntry?eligibleOption(view.options,providerEntry):undefined;
 const openChooser=()=>{
   command.clearFeedback();setSearch("");
   setSelected(undefined);
   setOpenedRevision(view.revision);setChoosing(true);
 };
 const selectModel=card?<button type="button" ref={button} className={styles.prototypeDefaultCard} disabled={cannotChoose} onClick={openChooser}
   aria-label="修改企业默认文本模型">{card}</button>:
  <Button variant={inline?"link":"default"} ref={button} disabled={cannotChoose} onClick={openChooser} aria-label={inline?"切换文本模型":undefined}>{inline?(view.current?"更换":"选择"):workspace?"选择文本模型":"切换"}</Button>;
 const Frame=inline?"div":Card;
 return <Frame className={card?styles.prototypeTextDefault:providerEntry&&inline?styles.actions:inline?undefined:styles.panel}>
  {providerEntry?query.isError||query.isFetching?null:
    view.current?.ready&&fromProvider(view.current,providerEntry)?<span>已是企业默认文本模型</span>:
    preferred?<Button type="button" ref={button} variant="outline" size="sm" disabled={cannotChoose} onClick={openChooser}>设为默认文本模型</Button>:
    <><span>暂不能设为企业默认文本模型。{providerDefaultReason(view.options,providerEntry)}</span>
     {purposesEnabled&&!cannotChoose&&<ProviderContentDefault scope={scope} origin={providerEntry}/>}</>:
   inline?selectModel:workspace?<div className={panel.setting}>
   <header>
    <div className={panel.identity}><CategoryIcon category="text"/><h2>企业默认文本模型</h2></div>
    <StatePill ready={view.current?.ready&&!query.isError} attention={!view.current?.ready||query.isError}>
     {query.isError?"待确认":view.current?.ready?"已配置":view.current?"待处理":"未配置"}
    </StatePill>
   </header>
   {view.current?<div className={panel.selected}>
    <ModelName model={view.current}> · {modelCost(view.current)}
     {view.current.price&&<> · 每百万计费单位，输入 {formatCurrencyMicros(view.current.price.rates.inputText)}，输出 {formatCurrencyMicros(view.current.price.rates.outputText)} {view.current.price.currency}</>}
    </ModelName>
    {!view.current.ready&&<p>{explanation[view.current.reason??""]??"当前选择暂不可用，请切换。"}</p>}
   </div>:<p>尚未选择文本模型。</p>}
   <PurposeShortcut scope={scope} text={purposesEnabled} category="text"/>
   <div className={styles.actions}>{selectModel}{canAdd&&<Button asChild variant="outline">
    <Link href={providerWorkspaceHref("enterprise",{step:"add"})} prefetch={false}>添加自有渠道</Link>
   </Button>}</div>
  </div>:<>
   <h2>企业文本模型</h2>
   <div className={styles.choiceSummary}>
    {view.current?<div><ChoiceDetails option={view.current}/><p>{view.current.ready?"当前已选":explanation[view.current.reason??""]??"当前选择暂不可用，请切换。"}</p></div>:<p>尚未选择</p>}
    {selectModel}
   </div>
   {purposes.length>0&&<div><h3>适用业务</h3>
    <ul className={styles.purposes}>{purposes.map(purpose=><li key={purpose}>{purpose}</li>)}</ul>
   </div>}
  </>}
  {query.isError&&<p role="alert">当前选择可能已变化。<Button variant="outline" onClick={()=>void query.refetch()}>重新读取</Button></p>}
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending&&<Button disabled={command.busy} onClick={command.verify}>查询本次结果</Button>}
  {choosing&&<AccountDialog title="切换企业文本模型" onClose={()=>setChoosing(false)} returnFocusRef={button}>
   <div className={styles.form}>
   {workspace&&focusId&&!view.options.some(item=>item.reference.id===focusId&&item.ready&&!!item.quote)&&<p role="status">这个型号当前不能选用，企业原来的设置没有改变。</p>}
   {view.options.length===0?<p>暂无可选文本模型，请核对自有型号的文字能力或平台开放范围。</p>:<fieldset className={styles.form}>
    <legend>选择型号</legend>
    <ModelSearch value={search} onChange={value=>{setSearch(value);setSelected(undefined)}}/>
    <div className={styles.optionList}>
     {!options.length&&<p role="status">未找到匹配的型号或渠道。</p>}
     <SourceChoiceGroups forDefault filtering={!!search.trim()} options={options} preferred={preferred} render={option=><label className={styles.option} key={option.reference.id+":"+option.reference.version}>
      <input type="radio" name="text-channel" disabled={!option.ready||!option.quote}
       checked={!quoteChanged&&selected?.reference.id===option.reference.id&&selected?.reference.version===option.reference.version}
       onChange={()=>setSelected(option)} />
      <span><ChoiceDetails option={option}/>{option===preferred&&<em className={purposeStyles.badge}>与入口账号和型号相符</em>}
       {(!option.ready||!option.quote)&&<small>{explanation[option.reason??""]??"暂不可选，请重新读取。"}</small>}
      </span>
     </label>}/>
    </div>
   </fieldset>}
   <p>这会更改企业默认文本模型。跟随默认的用途会随之切换，单独指定的用途不变。某项业务的使用条件未满足时，只影响该业务。</p>
   {purposes.length>0&&<details className={styles.help}><summary>查看跟随默认的用途（{purposes.length}）</summary><p>{purposes.join("、")}。</p></details>}
   {selected&&<p><strong>{serviceSourceLabel(selected.source)}</strong> · {businessFeeLabel(selected)}。</p>}
   {purposesEnabled&&<p>普通聊天可用的型号和费用请在「按业务选模型」中查看。</p>}

   {stale&&<p role="alert">企业选择已更新，请重新打开后确认。</p>}
   {offline?<p role="status">网络已断开。请在重新联网后确认。</p>:retry?<p role="alert">暂时无法核对可选模型，已保留本次选择。
     <Button type="button" variant="link" disabled={query.fetchStatus!=="idle"} onClick={retry}>重新核对</Button>
    </p>:!stale&&(query.isError||quoteChanged)&&<p role="alert">可选渠道或报价已变化，请重新读取并选择。</p>}
   {!retry&&(command.message||quoteChanged||query.isError)&&!command.hasPending&&<Button variant="outline" onClick={()=>{setSelected(undefined);setChoosing(false);void query.refetch();}}>重新读取可选渠道</Button>}
   {command.message&&<p role="status">{command.message}</p>}
   {command.hasPending&&<Button disabled={command.busy} onClick={command.verify}>查询本次结果</Button>}
   <div className={styles.actions}>
    <Button variant="outline" onClick={()=>setChoosing(false)}>取消</Button>
    {selected?.quote&&<Button disabled={cannotChoose||stale||quoteChanged} onClick={()=>void command.send("/enterprise/text-choice/select","/enterprise/text-choice/receipts/",{reference:selected.reference,quote:selected.quote,expectedRevision:openedRevision})}>确认切换</Button>}
   </div>
   </div>
  </AccountDialog>}
 </Frame>;
}

type PurposeRow = z.infer<typeof currentModelPurposes>["view"]["rows"][number];
const purposeGroups = [
 {label:"对话与任务", items:[conversation,"aiworkbench_chat_plan","aiworkbench_chat_intent","aiworkbench_store_route","aiworkbench_project_plan"]},
 {label:"商品文案", items:["product.content.default","product.title","product_agent_decision","product.content.title","product.content.selling_points","product.content.description","product.content.seo_keywords","product.content.decision"]},
 {label:"经营与刊登",items:["product.research.decision","product.selection.decision","shop.operations-diagnosis.decision","listing.materials.decision"]},
 {label:"技能",items:["aiworkbench_skill_authoring"]},
 {label:"图片处理",items:[...generationPurposes,"product.image.manual"]},
 {label:"图片理解",items:["aiworkbench_chat_image_question","product.image.analysis","product.own.intake.generate"]},
] as const;
const purposeHelp:Record<string,string>={
 aiworkbench_chat_plan:"理解商品任务并规划下一步",
 aiworkbench_chat_intent:"理解对话意图，判断下一步要做什么",
 aiworkbench_store_route:"识别本次操作涉及的店铺",
 aiworkbench_project_plan:"根据项目目标安排任务与步骤",
 product_agent_decision:"用于商品标题优化，生成后由你审核",
 aiworkbench_skill_authoring:"把操作要求整理成可复用的技能",
 aiworkbench_chat_image_question:"通过看图测试的新型号每次支持 1 张图片，百炼限约 100 万像素（1024 × 1024）以内",
 "product.content.decision":"根据商品资料判断要生成的内容",
 "product.image.analysis":"分析图片中的商品信息",
 "product.image.manual":"根据参考图和编辑要求处理商品图片",
 "image.generation.default":"根据文字生成新图，POD 原创图案也使用此设置",
 "product.content.default":"多类文案一起生成，或单项未指定模型时，使用此默认模型。未设置时跟随企业文本模型。",
 "product.own.intake.generate":"从图片中提取录入商品所需的信息",
 "product.title":"用于商品标题优化和单独生成商品标题",
 "product.content.title":"根据商品资料拟定标题",
 "product.content.selling_points":"提炼核心优势与使用场景",
 "product.content.description":"撰写商品详情文案",
 "product.content.seo_keywords":"整理商品的搜索关键词",
 "product.research.decision":"分析市场资料与竞争情况",
 "commerce.goal.decision":"在聊天中按经营目标查证资料并提出建议",
 "product.selection.decision":"比较候选商品与选品依据",
 "shop.operations-diagnosis.decision":"分析店铺表现并提出建议",
 "listing.materials.decision":"整理目标平台所需的商品资料",
};
const allGroupedPurposes=new Set<string>(purposeGroups.flatMap(g=>g.items));
const purposeFilters=[{key:"all",label:"全部"},{key:"pinned",label:"单独指定"},{key:"follow",label:"跟随企业"},{key:"unavailable",label:"待处理"},{key:"missing",label:"未配置"}] as const;
type PurposeFilter = (typeof purposeFilters)[number]["key"];
function sameModel(a?:ModelOption|null,b?:ModelOption) {
 return !!a&&!!b&&a.reference.id===b.reference.id&&a.reference.version===b.reference.version;
}

const purposeCategory = {"text":"文本","multimodal":"图片理解","image-generation":"图片生成"};
const generationDefault="image.generation.default";
const generationHelp="请在「服务提供方」完成文生图能力验证（测试可能收费），或请平台管理员为本企业授权已验证的文生图模型。";
const automaticGeneration="仅有一个可用的企业自有文生图模型时自动选用。平台模型需要明确指定。";
function purposeModelLabel(row:PurposeRow,current:ModelOption) {
 if(row.purpose===conversation&&purposeUnconfigured(row))
  return current.model==="UNKNOWN"?"企业默认型号暂不可用":"企业默认 · "+current.model;
 return current.model==="UNKNOWN"?"原型号暂不可用":current.ready?current.model:"原配置 · "+current.model;
}
function missingPurposeModel(row:PurposeRow) {
 if(row.purpose===generationDefault)return "请指定文生图模型。"+generationHelp;
 if(row.purpose==="commerce.goal.decision")return "尚未配置经营用途型号，请先在提供方模型添加并核验。";
 if(row.purpose==="product.image.manual")return "尚无适用于图片编辑的企业默认模型";
 return "尚未设置企业"+purposeCategory[row.category]+"模型";
}
function followLabel(row:PurposeRow) {
 if(row.category==="multimodal")return "跟随企业图片理解模型";
 return row.defaultFromAgent?"跟随智能体默认":"跟随企业设置";
}
function SeparateTitles({row}:{row:PurposeRow}) {
 const settings=row.separateTitleSettings;
 if(!settings)return null;
 function describe(label:string,{specified,current}:NonNullable<typeof settings>["generation"]) {
  const model=!current?"尚未设置":current.model==="UNKNOWN"?"原型号暂不可用":current.model;
  const payment=current?.ready?purposeFee(current):current?"当前不可用":"";
  return <p className="break-words">{[label,specified?"单独指定":followLabel(row),model,current?.channelName,payment].filter(Boolean).join(" · ")}</p>;
 }
 return <>
  {describe(operationLabels.product_agent_decision,settings.optimization)}
  {describe(operationLabels["product.content.title"],settings.generation)}
 </>;
}
function restoreLabel(row:PurposeRow, shared=false) {
 if(shared&&row.purpose===conversation)return row.default?.ready?"恢复跟随企业文本模型":"取消共用模型";
 return row.purpose===generationDefault?"清除指定":"恢复"+followLabel(row);
}
function purposePreview(row:PurposeRow,choice?:ModelOption|null) {
 if(row.purpose===generationDefault)return automaticGeneration;
 if(row.purpose==="commerce.goal.decision"&&(choice===null||choice===undefined&&!row.specified)&&!row.default?.ready)return "当前没有合格的默认经营型号，经营用途尚未配置。";
 const owner=row.defaultFromAgent?"智能体":"企业";
 if(choice===null||choice===undefined&&!row.specified) {
  return row.default?.ready?owner+"默认模型变更时，此用途会一起切换。":"当前"+owner+"默认模型暂不能用于这项业务。";
 }
 return sameModel(choice??row.current,row.default)?"与"+owner+"默认相同，指定后不会随"+owner+"设置切换。":"单独指定后，此用途不会随"+owner+"默认模型切换。";
}

const chatSteps=new Set<string>(["aiworkbench_chat_intent","aiworkbench_store_route","aiworkbench_skill_authoring"]);
function skillRouteNotice(rows:PurposeRow[]){
 const intent=rows.find(row=>row.purpose==="aiworkbench_chat_intent")?.current;
 const author=rows.find(row=>row.purpose==="aiworkbench_skill_authoring")?.current;
 if(!intent?.ready||!author?.ready)return;
 const difference=intent.model!==author.model?"型号不同":
  intent.billingMode&&author.billingMode&&intent.billingMode!==author.billingMode?"付费方式不同":
  intent.channel!==author.channel?"渠道不同":!sameModel(intent,author)?"选择记录不同，请核对账号和版本":undefined;
 return difference&&"意图判断与技能编写的"+difference+"。在对话中编写技能需要两项使用相同的账号、型号和计费条件，执行时还会核对权限与预算。";
}

// Only match an existing enterprise option for display. A link cannot supply a quote or choice.
function fromProvider(option:ModelOption,hint:ProviderModelHint){
 return option.source==="enterprise"&&option.model===hint.model&&
  option.reference.version===(hint.commerce?"commerce-v1-":"owned-v1-")+hint.connectionId+"."+hint.version;
}

function providerDefaultReason(options:ModelOption[],origin:ProviderModelHint){
 const matches=options.filter(option=>fromProvider(option,origin));
 if(matches.length!==1)return "请核对当前账号、型号版本和可选范围。";
 return explanation[matches[0].reason??""]??"当前选择条件尚未确认，请刷新后再试。";
}

function eligibleOption(options:ModelOption[],origin:ProviderModelHint){
 const matches=options.filter(option=>fromProvider(option,origin));
 return matches.length===1&&matches[0].ready&&matches[0].quote?matches[0]:undefined;
}

export function ProviderContentDefault({scope,origin}:{scope:ModelRouteScope;origin:ProviderModelHint}){
 const query=usePurposeOptions(scope,"product.content.default");
 const view=query.data?.view,row=view?.rows[0];
 if(query.isFetching||query.isError||!view||view.rows.length!==1||row?.purpose!=="product.content.default")return null;
 if(row.specified&&row.current?.ready&&!row.combinedNeedsConfirmation&&fromProvider(row.current,origin))return <span>已是商品内容默认模型</span>;
 if(!eligibleOption(view.options,origin))return null;
 return <Button variant="outline" size="sm" asChild>
  <Link prefetch={false} href={providerPurposeHref(scope.organizationId,origin.connectionId,origin,"content")}>设为商品内容默认</Link>
 </Button>;
}

const mediaPurposes={generation:generationDefault,editing:"product.image.manual",vision:"aiworkbench_chat_image_question"} as const;

function sharedChatLabels(options:ModelOption[]){
 const groups=new Map<string,ModelOption[]>();
 for(const option of options){
  const key=JSON.stringify([option.source,modelChannelLabel(option.channel,option.channelName),option.model]);
  const group=groups.get(key);
  if(group)group.push(option);
  else groups.set(key,[option]);
 }
 const labels=new Map<ModelOption,string>();
 for(const group of groups.values()){
  if(group.length<2)continue;
  group.forEach((option,index)=>{
   const status=option.ready&&option.quote?"可选":
    option.source==="enterprise"&&option.reason==="OPEN_CONSUMER_MISSING"?"仅有文本资格":"暂不可选";
   labels.set(option,"同名选项 "+(index+1)+" · "+status);
  });
 }
 return labels;
}

function advisoryPurpose(purpose:string){
 return purpose==="product.research.decision"||purpose==="product.selection.decision";
}
function unavailableOption(option:ModelOption,purpose:string){
 if(advisoryPurpose(purpose)&&option.reason==="OPEN_CONSUMER_MISSING")
  return "当前型号不满足"+operationLabels[purpose]+"的要求。请选择支持此用途的平台型号或企业自有型号。";
 if(purpose===conversation){
  if(option.reason==="OPEN_CONSUMER_MISSING")return option.source==="platform"?
   "此平台型号未获准用于共用 Chat。请选择可用的 Chat 型号。":
   "仅有文本资格不能用于共用 Chat。请在自有型号中核对经营动作测试，或选择已通过的型号。";
  if(option.reason==="MODEL_EVIDENCE_MISSING")return option.source==="enterprise"?
   "请在企业自有型号中核对经营动作测试和型号资料，或选择已通过的型号。":"该型号尚未核实能按经营目标选择工具。";
 }
 return explanation[option.reason??""]??"暂不可选，请核对该用途的使用条件。";
}

export function EnterpriseModelPurposes({scope,member,disabled,retryRead,publishedRevision,onSaved,presentation="section",imageDefaults=false,choicesAvailable=true,plainChat:registeredChatEnabled=false,conversationRoute,pictures,originModel}:{
 scope:ModelRouteScope;member:string;disabled:boolean;retryRead?:()=>void;publishedRevision?:string;onSaved:()=>Promise<unknown>;presentation?:"section"|"workspace"|"overview"|"images";imageDefaults?:boolean;
 choicesAvailable?:boolean;plainChat?:boolean;conversationRoute?:WorkbenchContext["aiWorkbenchCommerceRouteState"];pictures?:boolean;originModel?:ProviderModelHint;
}) {
 const [editing,setEditing]=useState<{purpose:PurposeRow["purpose"];revision:string;clearPlan?:boolean}>();
 const [choice,setChoice]=useState<ModelOption|null>();
 const [search,setSearch]=useState("");
 const [purposeSearch,setPurposeSearch]=useState(originModel?.commerce?"经营任务":"");
 const [filter,setFilter]=useState<PurposeFilter>("all");
 const [expanded,setExpanded]=useState(false);
 const trigger=useRef<HTMLButtonElement>(null);
 const query=usePurposeView(scope,choicesAvailable);
 const sharedConversation=conversationRoute==="SELECTED"||conversationRoute==="UNAVAILABLE";
 const plainChat=registeredChatEnabled&&!sharedConversation;
 const chatQuery=useRegisteredChatView(scope,plainChat);
 const images=useImagePurposeChoices({scope,member,disabled,onSaved},!!pictures);
 const options=usePurposeOptions(scope,editing?.purpose);
 const command=useConfigurationCommand(scope,member,async()=>{
  setEditing(undefined);
  const result=await query.refetch();
  await onSaved();
  if(result.error)throw result.error;
 },"enterprise-model-purposes","型号、价格或使用条件已变化，请重新读取后再选。");
 const view=query.data?.view,offer=options.data?.view,row=offer?.rows[0];
 const retryDraft=retryRead??(temporaryReadFailure(query.error)?()=>void query.refetch():
  temporaryReadFailure(options.error)?()=>void options.refetch():undefined);
 const offline=useModelOffline();
 const blocked=disabled||offline||command.blocked||query.fetchStatus!=="idle"||query.isError||!member;
 const stale=!!editing&&(editing.revision!==view?.revision||
  publishedRevision!==undefined&&publishedRevision!==editing.revision||!!offer&&(offer.revision!==editing.revision||
  offer.rows.length!==1||row?.purpose!==editing.purpose)||!!choice&&!offer?.options.some(o=>o.ready&&!!o.quote&&o.quote===choice.quote&&
   o.reference.id===choice.reference.id&&o.reference.version===choice.reference.version&&o.source===choice.source&&o.billingMode===choice.billingMode&&
   o.plainChatReady===choice.plainChatReady&&o.configurationOnly===choice.configurationOnly));
 const visible=offer?.options.filter(o=>matchesSearch(search,o.model,modelChannelLabel(o.channel,o.channelName)))??[];
 const locating=originModel&&!originModel.media&&row?.category==="text"&&originModel.commerce===(row.purpose===conversation)&&!search?originModel:undefined;
 const preferred=locating?visible.find(option=>fromProvider(option,locating)):undefined;
 const workspace=presentation!=="section";
 const imagesOnly=presentation==="images";
 const dedicated=presentation==="workspace"||imagesOnly;
 const dedicatedControls=plainChat&&dedicated;
 const availableRows=choicesAvailable&&!disabled&&!query.isError?view?.rows.map(item=>
  !item.specified&&isVisionPreset(item.current)?{...item,current:undefined}:item)??[]:[];
 const settings=purposeSettings(availableRows);
 const rows=imageDefaults?settings.rows.filter(item=>item.category!=="image-generation"):settings.rows;
 const defaults=imageDefaults?availableRows.filter(item=>item.category==="image-generation"):[];
 const editDefault=imageDefaults&&row?.purpose==="product.image.manual";
 const configuringChat=!!conversationRoute&&row?.purpose===conversation;
 const chatLabels=configuringChat&&offer?sharedChatLabels(offer.options):undefined;
 const selectingDefault=imageDefaults&&row?.category==="image-generation";
 const chatState=plainChat&&!disabled&&!chatQuery.isError?chatQuery.data?.view:undefined;
 const plan=availableRows.find(item=>item.purpose===chatPlan);
 const hasPlan=!!plan;
 const sharedChat=!settings.unified&&hasPlan&&plainChat&&!!chatState&&!chatState.current;
 const plainFallback=settings.unified&&plainChat&&chatState&&!chatState.current?plan?.current:undefined;
 const purposeLabel=(purpose:string)=>sharedConversation&&purpose===conversation?conversationLabel:
  settings.unified&&purpose===chatPlan?"原任务规划设置":purpose==="pod.artwork.generate"?"原图案设置":purpose==="product.content.combined"?"多项商品文案":purpose===chatPlan&&sharedChat?chatLabel:operationLabels[purpose]??purpose;
 const pending=command.pendingChoice;
 const feedback=<>
  {pending&&!command.busy&&<p role="status" className={purposeStyles.notice}>{purposeLabel(pending.purpose)} · {pending.reference?"指定模型":pending.purpose===generationDefault||imageDefaults&&pending.purpose==="product.image.manual"?"清除指定":"恢复跟随"}的结果待核实。请先查询本次结果。</p>}
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending&&<Button disabled={command.busy} onClick={command.verify}>查询本次结果</Button>}
 </>;
 const unchanged=choice===undefined||!row?.artworkNeedsConfirmation&&!row?.combinedNeedsConfirmation&&(choice===null?!row?.specified:row?.specified&&sameModel(choice,row.current));
 const chatChannel=chatState?.channels.find(channel=>channel.connectionId===chatState.current?.connectionId);
 const chatMatches=(key:PurposeFilter)=>dedicatedControls&&!sharedChat&&(key==="all"||key==="pinned"&&!!chatState?.current||
  key==="follow"&&!!plainFallback&&!plan?.specified||key==="missing"&&!!chatState&&!chatState.current&&!plainFallback||
  key==="unavailable"&&(chatState?.current?!chatState.current.ready:!!plainFallback&&!plainFallback.plainChatReady));
 const visibleChat=chatMatches(filter)&&matchesSearch(purposeSearch,"普通聊天","对话与任务","文本模型",chatState?.current?registeredChatModelLabel(chatState.current.model):plainFallback?.model??"",chatChannel?.label??plainFallback?.channelName??"");
 const byFilter={all:rows,pinned:rows.filter(r=>r.specified),follow:rows.filter(purposeFollowsDefault),
  unavailable:rows.filter(r=>purposeNeedsAttention(r,sharedChat)),missing:rows.filter(purposeUnconfigured)};
 const imageRows=images.rows.filter(countableImageChoice);
 const filteredImages=(key:PurposeFilter)=>imageRows.filter(r=>key==="all"||key==="pinned"&&r.selected||
  key==="follow"&&!r.selected||key==="unavailable"&&r.unavailable);
 const mixedDefaults=byFilter.follow.some(row=>row.defaultFromAgent)||chatMatches("follow")||filteredImages("follow").length>0;
 const visibleImages=filteredImages(filter).filter(r=>matchesSearch(purposeSearch,imageTitles[r.purpose],
  r.purpose==="product.image.planning"?"图片理解":"图片生成",r.selected?.model??"",r.selected?.channelName??"",r.option?.model??"",r.option?.channelName??""));
 const loaded=(!choicesAvailable||!!view&&!query.isError&&!query.isFetching)&&(!dedicatedControls||!!chatState&&!chatQuery.isFetching)&&(!pictures||!images.status&&!images.checking)&&!disabled;
 const mediaPurpose=originModel?.media?mediaPurposes[originModel.media]:undefined;
 const requestedPurpose=originModel?.commerce?conversation:originModel?.content?"product.content.default":mediaPurpose;
 const requestedButton=useRef<HTMLButtonElement>(null);
 const openedPurpose=useRef(false);
 // Navigation only opens the current chooser, never supplies a binding or quote.
 useEffect(()=>{
  if(!requestedPurpose||!loaded||blocked||editing||openedPurpose.current||!requestedButton.current)return;
  openedPurpose.current=true;
  requestedButton.current.click();
 },[requestedPurpose,loaded,blocked,editing]);
 const matchesPurpose=(item:PurposeRow)=>matchesSearch(purposeSearch,
  purposeLabel(item.purpose),purposeHelp[item.purpose]??"",item.current?.model??"",item.purpose==="product.image.manual"?"图片编辑模型":purposeCategory[item.category]+"模型",
  item.current?modelChannelLabel(item.current.channel,item.current.channelName):"",
  ...Object.values(item.separateTitleSettings??{}).flatMap(setting=>[setting.current?.model??"",setting.current?.channelName??""]),
  purposeGroups.find(group=>(group.items as readonly string[]).includes(item.purpose))?.label??"");
 const matching=byFilter[filter].filter(matchesPurpose);
 const special=dedicated&&filter==="all"&&!purposeSearch.trim()&&(hasPlan||sharedConversation||plainChat)?
  matching.filter(item=>chatSteps.has(item.purpose)&&
   !purposeNeedsAttention(item,sharedChat)&&item.purpose!==pending?.purpose):[];
 const showRows=matching.filter(item=>!special.includes(item));
 const skillNotice=dedicated&&filter==="all"&&!purposeSearch.trim()?skillRouteNotice(rows):undefined;
 const visibleDefaults=defaults.filter(matchesPurpose);
 const groups=[
  ...purposeGroups.map(group=>({label:group.label,rows:group.items.flatMap(key=>showRows.filter(item=>item.purpose===key)),
   images:visibleImages.filter(r=>(r.purpose==="product.image.planning"?"图片理解":"图片处理")===group.label)})),
  {label:"其他用途",rows:showRows.filter(item=>!allGroupedPurposes.has(item.purpose)),images:[]},
 ];
 function renderPurpose(item:PurposeRow) {
  const label=purposeLabel(item.purpose),current=item.current;
  const useChat=item.purpose===chatPlan&&sharedChat;
  const legacyPlan=settings.unified&&item.purpose===chatPlan;
  const isDefault=item.purpose===generationDefault;
  const mode=item.artworkNeedsConfirmation?"待确认":item.separateTitleSettings?"分别设置":item.specified?"单独指定":isDefault?(current?.ready?"自动选用":"未设置"):workspace&&purposeUnconfigured(item)?"未配置":item.purpose==="commerce.goal.decision"&&!current?.ready?"待配置":followLabel(item);
  function open(element:HTMLButtonElement,restore=false){
   if(!view)return;
   trigger.current=element;command.clearFeedback();setChoice(restore?null:undefined);
   setSearch(!restore&&item.purpose===mediaPurpose?originModel?.model??"":"");
   setEditing({purpose:item.purpose,revision:view.revision,clearPlan:legacyPlan});
  }
  if(imageDefaults&&item.category==="image-generation"){
   const status=item.artworkNeedsConfirmation?"待确认原图案设置":!current?"未设置":!current.ready?(current.model==="UNKNOWN"?"原型号暂不可用":current.model+" · 原型号暂不可用"):!item.specified&&isDefault?"自动选用 · "+current.model:current.model;
   return <section className={styles.imageDefault} key={item.purpose} aria-label={label}
    id={isDefault?"enterprise-default-generation":"enterprise-default-image-generation"}>
    <button type="button" ref={item.purpose===requestedPurpose?requestedButton:undefined} className={styles.prototypeDefaultCard} aria-label={"设置"+label} disabled={blocked} onClick={event=>open(event.currentTarget)}>
     <span>企业默认 · {label}<ChevronDown size={15} aria-hidden/></span>
     <strong>{status}</strong>
     {current?.ready&&!item.artworkNeedsConfirmation?<small>{modelChannelLabel(current.channel,current.channelName)} · {serviceSourceLabel(current.source)} · {purposeFee(current,item.purpose)}</small>:
      <small>{item.artworkNeedsConfirmation?"请确认后让新图案使用此设置":current&&!current.ready?unavailableOption(current,item.purpose):purposeHelp[item.purpose]}</small>}
    </button>
   </section>;
  }
  return <section key={item.purpose} id={item.purpose===(sharedConversation||settings.unified&&!plainChat?conversation:chatPlan)&&!legacyPlan?"chat":undefined} className={workspace?styles.prototypePurposeRow:styles.purposeRow} aria-label={label}>
   <div><h3>{label}</h3>{workspace?
    sharedConversation&&item.purpose===conversation?<small>{conversationRoute==="UNAVAILABLE"?
     "暂时无法核实对话设置，请刷新后再确认。":"日常问答和经营任务使用同一模型"}</small>:
    legacyPlan?<small>原指定仍保留，可取消。商品任务按实际业务选择规划模型。</small>:
    useChat?<small>选择一次，用于日常问答和任务规划</small>:
    purposeHelp[item.purpose]&&<small>{purposeHelp[item.purpose]}</small>:
    <span className={item.specified?styles.pinned:styles.follow}>{mode}</span>}
    {workspace&&item.purpose===conversation&&<small className="block">文字技能跟随 Chat 模型。商品任务规划跟随对应业务的执行模型。</small>}
    {workspace&&item.purpose===conversation&&conversationRoute==="UNSELECTED"&&!item.specified&&<small className="block">未选用经营任务时，普通聊天沿用原设置。</small>}
    {workspace&&item.purpose==="product.content.default"&&<small className="block">标题优化和单独生成标题共用「商品标题」。多条卖点仍算一类。</small>}
    {item.artworkNeedsConfirmation&&<p>原图案模型曾单独指定，确认后新建图案将跟随图片生成设置。</p>}
    {item.combinedNeedsConfirmation&&<p>多项文案生成已暂停，请确认使用的模型。</p>}
    {registeredChatEnabled&&dedicated&&(sharedConversation?item.purpose===conversation:useChat&&editing?.purpose!==chatPlan)&&<EnterpriseRegisteredChat inline inPurpose pendingOnly sharedEnabled scope={scope} member={member} disabled={disabled} onSaved={onSaved}/>}
   </div>
   <div className={workspace?styles.modelIdentity:undefined}>
    {workspace&&current&&<ProviderMark channel={current.channel} size={22}/>}
    <div>{current?<><strong>{purposeModelLabel(item,current)}</strong>
    <div className={workspace?styles.prototypeModelMeta:undefined}>
     {(current.channelName||current.channel!=="UNKNOWN")&&<p>{modelChannelLabel(current.channel,current.channelName)}</p>}
     <p>{serviceSourceLabel(current.source)} · {current.ready?purposeFee(current,item.purpose):item.purpose==="product.title"?"两项标题业务尚未全部可用":"配置未生效"}</p>
      {useChat&&current.ready&&!current.plainChatReady&&<p>仅任务规划可用，请更换支持普通聊天的型号。</p>}
     {!current.ready&&<p>{legacyPlan?"原先指定的型号已不可用。":advisoryPurpose(item.purpose)?unavailableOption(current,item.purpose):explanation[current.reason??""]??"当前模型不可用，请重新选择。"}</p>}
    </div></>:item.separateTitleSettings?<SeparateTitles row={item}/>:
     <p>{missingPurposeModel(item)}</p>}</div></div>
   <div className={workspace?purposeStyles.actions:undefined}>
    {legacyPlan?<Button variant="outline" disabled={blocked} onClick={event=>open(event.currentTarget,true)}>取消原任务规划指定</Button>:<>
    <Button variant="outline" className={workspace?styles.prototypeMode:undefined} data-specified={workspace&&item.specified||undefined}
     ref={item.purpose===requestedPurpose?requestedButton:undefined} aria-label={"设置"+label} disabled={blocked} onClick={event=>open(event.currentTarget)}>{workspace?<>{mode}<ChevronDown size={14} aria-hidden="true"/></>:"设置"}</Button>
    {dedicated&&item.specified&&<Button variant="ghost" title={restoreLabel(item,!!conversationRoute)} aria-label={(conversationRoute&&item.purpose===conversation&&!item.default?.ready?"取消共用模型":isDefault?"清除指定":"恢复跟随")+" · "+label} disabled={blocked}
     onClick={event=>open(event.currentTarget,true)}><RotateCcw size={16} aria-hidden/></Button>}
    </>}
   </div>
  </section>;
 }
 return <>
  {visibleDefaults.length>0&&<div className={styles.prototypeDefaults} data-paired="true">{visibleDefaults.map(renderPurpose)}</div>}
  {imagesOnly?<>{!editing&&feedback}
    {query.isError?<p role="alert">暂时无法读取企业图片默认模型。<Button onClick={()=>void query.refetch()}>重新读取</Button></p>:
     !view?<p role="status">正在读取图片默认模型…</p>:!disabled&&!defaults.length?<p role="status">当前企业暂无可设置的图片默认模型。</p>:null}
   </>:<Card className={workspace?styles.prototypePurposes:styles.panel}>
  {!workspace&&<div><h2>按业务用途选择模型</h2><p>未单独指定的用途跟随对应默认模型。商品文案优先跟随商品内容智能体，再跟随企业。</p></div>}
  {!editing&&feedback}
  {workspace?<><div id="business-models" className={styles.prototypePurposeTools}>
    <div role="group" aria-label="筛选业务用途">
     {purposeFilters.filter(f=>f.key!=="unavailable"&&f.key!=="missing"||byFilter[f.key].length||chatMatches(f.key)||filteredImages(f.key).length||filter===f.key).map(f=>
      <button key={f.key} type="button" aria-pressed={filter===f.key} onClick={()=>setFilter(f.key)}>
       {f.key==="follow"&&mixedDefaults?"跟随默认":f.label}{loaded&&<> <span>{byFilter[f.key].length+filteredImages(f.key).length+(chatMatches(f.key)?1:0)}</span></>}
      </button>)}
    </div>
    <div className={purposeStyles.search}><label><Search size={16} aria-hidden="true"/><input type="search" aria-label="搜索业务用途或模型" placeholder="搜索用途或模型"
     value={purposeSearch} onChange={event=>setPurposeSearch(event.target.value)}/></label>
     {purposeSearch&&<button type="button" aria-label="清空搜索" onClick={()=>setPurposeSearch("")}><X size={15} aria-hidden/></button>}</div>
   </div>
   {originModel&&loaded&&<p className={purposeStyles.notice}>
    {requestedPurpose?availableRows.some(r=>r.purpose===requestedPurpose)?"请核对候选型号、渠道和费用，确认保存后才生效。":"当前企业没有开放这项设置，请核对业务权限。":
     "请选择要使用的文本业务。匹配的账号和型号会排在候选首位，确认保存后才生效。"}
   </p>}
   {groups.map((group,index)=>group.rows.length||group.images.length||index===0&&(visibleChat||special.length>0)?
    <div key={group.label}><h2 className={styles.prototypeGroup}>{group.label}</h2>
     {index===0&&visibleChat&&<EnterpriseRegisteredChat inline inPurpose sharedEnabled={hasPlan} scope={scope} member={member} disabled={disabled} onSaved={onSaved}/>}
     {group.rows.map(renderPurpose)}
     {group.images.map(row=>images.renderRow(row,true))}
     {index===0&&skillNotice&&<p className={purposeStyles.notice}>{skillNotice}</p>}
     {index===0&&special.length>0&&<div>
      <Button type="button" variant="outline" aria-expanded={expanded} onClick={()=>setExpanded(v=>!v)}>
       Chat 专项设置（{special.length}）{expanded?"收起":"展开"}
      </Button>
      {expanded&&special.map(renderPurpose)}
     </div>}
    </div>:null)}
   {pictures&&images.status}
   {pictures&&images.feedback}
   {!choicesAvailable?null:
    query.isError?<div role="alert" className={styles.prototypeEmpty}>暂时无法读取其他业务用途。<Button onClick={()=>void query.refetch()}>重新读取</Button></div>:
    !view?<p role="status" className={styles.prototypeEmpty}>正在读取业务用途…</p>:null}
   {loaded&&!matching.length&&!visibleImages.length&&!visibleChat&&(!visibleDefaults.length||filter!=="all")&&<div className={styles.prototypeEmpty}>
    <p role="status">{purposeSearch||filter!=="all"?"未找到匹配的业务用途。":"当前企业尚未启用可设置的业务用途。"}</p>
    {(purposeSearch||filter!=="all")&&<Button variant="link" onClick={()=>{setPurposeSearch("");setFilter("all")}}>查看全部用途</Button>}
   </div>}
   {dedicated&&<div className={purposeStyles.footer}>这里只影响新发起的任务。联网搜索使用独立服务。
    <Link href={modelServicesPath+"?view=search"} prefetch={false}>配置联网搜索<ChevronRight size={15} aria-hidden/></Link>
   </div>}
   </>:query.isError?<div role="alert">暂时无法读取业务用途。<Button onClick={()=>void query.refetch()}>重新读取</Button></div>:
   !view?<p role="status">正在读取业务用途…</p>:!rows.length?<p>当前企业尚未启用可设置的业务用途。</p>:<div>{rows.map(renderPurpose)}</div>}
  </Card>}
  {editing&&<AccountDialog framed={configuringChat} title={editing.clearPlan?"取消原任务规划指定":dedicated?purposeLabel(editing.purpose)+" · 选择模型":"设置"+purposeLabel(editing.purpose)} returnFocusRef={trigger} onClose={()=>setEditing(undefined)}>
   <div className={configuringChat?styles.chatForm:styles.form}>
    {retryDraft&&<p role="alert">暂时无法核对企业配置，已保留本次选择。<Button variant="link" disabled={offline||query.isFetching||options.isFetching} onClick={retryDraft}>重新核对</Button></p>}
    {editing.purpose==="product.content.default"&&<p>多类文案一起生成时使用这个模型。只生成一类时，单独指定的模型优先。智能体未指定时跟随企业文本模型。</p>}
    {editing.purpose==="product.title"&&<p>标题优化和单独生成标题共用此设置。标题和其他文案一起生成时，跟随商品内容智能体。智能体未指定时使用企业文本模型。</p>}
     {!editing.clearPlan&&plainChat&&editing.purpose===chatPlan&&<p>{sharedChat?"普通聊天和任务规划共用所选型号。选择仅支持任务规划的型号后，普通聊天将不可用。":
      chatState?.current?"普通聊天已单独指定自有账号。此处只更改任务规划，恢复共用后普通聊天才会使用此选择。":
      "暂未确认普通聊天是否单独指定了账号。未单独指定时，普通聊天和任务规划共用所选型号。"}</p>}
    {dedicatedControls&&editing.purpose===chatPlan&&sharedChat&&<EnterpriseRegisteredChat inline inPurpose sharedEnabled scope={scope} member={member} disabled={disabled||command.blocked}
     onSaved={()=>{setEditing(undefined);return onSaved()}}/>}
    {retryDraft&&(options.isError||query.isError)?null:options.isError||query.isError||stale?<p role="alert">配置或报价可能已变化，请重新读取并选择。</p>:!offer||!row?<p role="status">正在读取可选模型…</p>:editing.clearPlan?<div>
     {row.current&&<p>原指定型号为 {row.current.model==="UNKNOWN"?"暂不可用的型号":row.current.model}。取消后不能再单独指定任务规划模型。</p>}
     <p>商品任务规划跟随对应业务的执行模型。文字技能跟随 Chat 模型。取消指定可能改变普通聊天使用的型号和计费方式。</p>
     {row.default?.ready&&<p>企业默认文本模型为 {row.default.model} · {businessFeeLabel(row.default)}。</p>}
    </div>:<>
     {row.artworkNeedsConfirmation&&<p>保存后将解除原图案指定，POD 新任务将跟随图片生成设置。请核对模型和付费账号。</p>}
     {row.combinedNeedsConfirmation&&<p>多项文案原来单独指定了模型。请选择并保存，解除原指定并改用这里的模型。请核对付费账号。</p>}
     {row.separateTitleSettings&&<><SeparateTitles row={row}/><p>原有设置仍分别生效，取消将保留原设置。</p></>}
     {advisoryPurpose(row.purpose)&&<p>默认跟随企业文本模型。可单独选择符合该用途要求的平台型号或企业自有型号。</p>}
     {!editDefault&&!configuringChat&&(dedicated||row.purpose===generationDefault)&&(!row.separateTitleSettings||choice!==undefined)&&<p className={purposeStyles.preview} aria-live="polite">{purposePreview(row,choice)}</p>}
     <div className={configuringChat?styles.chatChoices:"contents"}>
     <fieldset className={styles.form}>
      <legend>使用方式</legend>
      <label className={styles.option}>
       <input type="radio" name="purpose-choice" checked={choice===null||choice===undefined&&!row.specified&&!row.artworkNeedsConfirmation&&!row.combinedNeedsConfirmation}
        onChange={()=>setChoice(null)}/>
       {configuringChat&&row.default?.ready?<span>跟随企业文本模型
        <ChoiceDetails option={row.default} purpose={row.purpose}/>
        {row.default.configurationOnly&&<small className="block">{businessFeeLabel(row.default)}</small>}
       </span>:configuringChat?<span>{row.specified?"取消共用模型":"不单独指定"}
        <small className="block">普通聊天沿用原设置，不开启经营任务。</small>
        {row.default&&<small className="block">{unavailableOption(row.default,conversation)}</small>}
       </span>:editDefault?<span>{row.default?.ready?"沿用原图片编辑模型":"不预选图片编辑模型"}
        {row.default?.ready?<ChoiceDetails option={row.default} purpose={row.purpose}/>:<small className="block">新建计划时手动选择可用的编辑型号。</small>}
       </span>:row.purpose===generationDefault?<span>{row.specified?"清除指定":"自动选用"}
        {row.default?.ready?<ChoiceDetails option={row.default} purpose={row.purpose}/>:<small className="block">当前没有可自动选用的企业自有文生图模型。</small>}
       </span>:<span>{row.purpose==="commerce.goal.decision"&&!row.default?.ready?"不单独指定":followLabel(row)}{dedicated&&!row.specified&&<em className={purposeStyles.badge}>当前方式</em>}{row.default&&!isVisionPreset(row.default)?<ChoiceDetails option={row.default} purpose={row.purpose}/>:<span className="block">尚无可用的默认模型</span>}
        {plainChat&&row.purpose===chatPlan&&row.default?.ready&&<small>{row.default.plainChatReady?"支持普通聊天和任务规划":"仅任务规划可用"}</small>}
        {!row.default?.ready&&<small>{row.default&&advisoryPurpose(row.purpose)?unavailableOption(row.default,row.purpose):explanation[row.default?.reason??""]??(row.purpose==="product.image.manual"?"跟随后若没有适用的默认模型，仍可在新建计划时手动选择。":row.purpose==="commerce.goal.decision"?"请先添加并核验经营用途型号，再回来选择。":"跟随后，此用途需先配置可用的企业默认模型。")}</small>}</span>}
      </label>
      <h3>{selectingDefault?"选择企业默认模型":"单独指定模型"}</h3>
      {row.current&&!row.current.ready&&row.specified&&<p>{row.purpose==="product.title"?"原指定模型暂不能同时用于两项标题业务。":"原指定模型已失效。"}请重新选择，或{editDefault?"清除指定":restoreLabel(row,configuringChat)}。</p>}
      {!offer.options.length?<p>{generationPurposes.some(p=>p===row.purpose)?"暂无可选的文生图模型。"+generationHelp:row.purpose==="product.image.manual"?"暂无可选的图片编辑模型，请核对自有型号的编辑能力或平台开放范围。":row.purpose==="commerce.goal.decision"?"暂无已登记的经营用途候选。请在提供方模型添加型号并完成核验。":"此用途暂无可单独指定的模型，请检查渠道和使用权限。"}</p>:<>
       {locating&&!preferred&&<p className={purposeStyles.notice}>此用途没有匹配入口账号、型号和版本的候选。请核对测试结果与授权，或手动选择其他型号。</p>}
       {mediaPurpose===row.purpose&&<p className={purposeStyles.notice}>请核对自有渠道和型号。同名型号可能来自不同账号，需手动选择并确认。</p>}
       <ModelSearch value={search} onChange={value=>{setSearch(value);setChoice(undefined)}}/>
       <div className={styles.optionList}>
        {!visible.length&&<p role="status">未找到匹配的型号或渠道。</p>}
        <SourceChoiceGroups filtering={!!search.trim()} options={visible} preferred={preferred} render={option=>{
         const selected=choice===undefined&&row.specified&&!row.artworkNeedsConfirmation&&!row.combinedNeedsConfirmation?row.current:choice;
         return <label className={styles.option} key={option.reference.id+":"+option.reference.version}>
          <input type="radio" name="purpose-choice" checked={selected?.reference.id===option.reference.id&&selected.reference.version===option.reference.version}
           disabled={!option.ready||!option.quote} onChange={()=>setChoice(option)}/>
          <span>{chatLabels?.has(option)&&<em className={purposeStyles.badge}>{chatLabels.get(option)}</em>}
            <ChoiceDetails option={option} purpose={row.purpose}/>{option===preferred&&<em className={purposeStyles.badge}>与入口账号和型号相符</em>}{!option.ready&&<small>{unavailableOption(option,row.purpose)}</small>}{dedicated&&row.specified&&sameModel(option,row.current)&&<em className={purposeStyles.badge}>当前指定</em>}
           {plainChat&&row.purpose===chatPlan&&<small>{option.plainChatReady?"支持普通聊天和任务规划":"仅任务规划可用"}</small>}</span>
         </label>;
        }}/>
       </div>
      </>}
     </fieldset>
     </div>
     {choice!==undefined&&<p aria-live={editDefault?"polite":undefined}>保存后将{choice?"使用"+serviceSourceLabel(choice.source)+" · "+purposeFee(choice,row.purpose):
      configuringChat&&row.default?.ready?"恢复跟随企业文本模型 · "+row.default.model+" · "+businessFeeLabel(row.default)+"。原有单独指定的设置会保留":
      configuringChat?"取消共用模型，普通聊天恢复原设置，经营任务暂停":
      editDefault?(row.default?.ready?"沿用 "+row.default.model+" · "+modelChannelLabel(row.default.channel,row.default.channelName)+" · "+purposeFee(row.default,row.purpose):"不再为新计划预选图片编辑模型"):
      row.purpose===generationDefault?(row.default?.ready?"自动选用 "+row.default.model+" · "+purposeFee(row.default,row.purpose):"清除文生图默认模型"):
      followLabel(row)+(row.default?.ready?" · "+row.default.model+" · "+serviceSourceLabel(row.default.source)+" · "+purposeFee(row.default,row.purpose):"。当前还没有可用的默认模型")}。</p>}
     {row.purpose===generationDefault?<p>新建的 POD 原创图案和其他文生图任务默认使用此模型。保存设置不会生成图片，也不会改变图片编辑和已有任务。</p>:
      row.purpose==="product.image.manual"?<p>仅为新建的自有商品参考图计划预选型号。可在计划中更换，仍需核对费用并确认。已保存的计划保持不变。</p>:
      configuringChat?choice!==null&&<p>指定后，普通聊天和经营任务都使用这个模型。文字技能跟随 Chat 模型，商品任务规划跟随对应业务的执行模型。</p>:
      row.purpose==="product.content.default"?<p>仅影响多项文案和未单独指定模型的新文案任务。已指定的单项不变。</p>:
      (!plainChat||row.purpose!==chatPlan)&&<p>仅影响此用途的新任务，不改企业默认设置或其他用途。</p>}
    </>}
    {feedback}
    <div className={styles.actions}>
     <Button variant="outline" onClick={()=>setEditing(undefined)}>取消</Button>
     {!retryDraft&&(options.isError||query.isError||stale||command.message)&&!command.hasPending&&<Button variant="outline" onClick={()=>{setEditing(undefined);void query.refetch()}}>重新读取</Button>}
     <Button disabled={blocked||options.fetchStatus!=="idle"||options.isError||stale||!row||unchanged}
      onClick={()=>choice!==undefined&&void command.send(purposePath+"/select",purposePath+"/receipts/",{
       purpose:editing.purpose,expectedRevision:editing.revision,...(row?.artworkNeedsConfirmation?{confirmArtwork:true}:{}),...(row?.combinedNeedsConfirmation?{confirmCombined:true}:{}),
       ...(choice?{reference:choice.reference,quote:choice.quote}:{reference:null,clear:true}),
      })}>{editing.clearPlan?"确认取消指定":row?.artworkNeedsConfirmation?"确认使用图片生成设置":selectingDefault&&row?"保存"+purposeLabel(row.purpose)+"默认模型":!dedicated?"保存选择":unchanged?"确认选择":choice===null&&row?restoreLabel(row,configuringChat):"确认指定"}</Button>
    </div>
   </div>
  </AccountDialog>}
 </>;
}

type ImagePurposeProps={scope:ModelRouteScope;member:string;disabled:boolean;onSaved:()=>Promise<unknown>};
type ImageChoice=z.infer<typeof currentImagePurposeChoices>["view"]["choices"][number];
const imageTitles={"product.image.planning":"判断商品原图","product.image.single-fill":"补一张缺少的商品图"};
function useImagePurposeChoices({scope,member,disabled,onSaved}:ImagePurposeProps,enabled:boolean) {
 const path="/enterprise/image-purpose-choices";
 const query=useQuery({queryKey:["model-services",scope,"image-purpose-choices"],queryFn:({signal})=>readWorkspace(scope,path,currentImagePurposeChoices,{signal}),enabled,retry:false,gcTime:0});
 const command=useConfigurationCommand(scope,member,async()=>{
  const result=await query.refetch();
  await onSaved();
  if(result.error)throw result.error;
 },"enterprise-image-purposes","当前发布或企业使用条件已变化，请重新读取。");
 const view=query.data?.view;
 const blocked=disabled||command.blocked||query.isFetching||query.isError;
 const status=query.isError?<><p role="alert">暂时无法读取图片模型选用状态。</p><Button onClick={()=>void query.refetch()}>重新读取</Button></>:!view?<p role="status">正在读取图片模型选用状态。</p>:null;
 function renderRow(row:ImageChoice,grouped=false){
   if(!view)return null;
   const {option,qualification}=row;
   const canSelect=option&&qualification&&(row.unavailable||!row.selected);
   const title=imageTitles[row.purpose];
   return <section className={grouped?styles.prototypePurposeRow:styles.editorRecord} key={row.purpose} aria-label={title}>
    <div><h3>{title}</h3>{grouped&&<small>{row.purpose==="product.image.planning"?"识别商品特征与可用的图片素材":"为缺少图片的商品生成一张补图"}</small>}</div>
    <div>
    {row.selected&&<p>{row.unavailable?"原配置 · ":""}{row.selected.model}{row.selected.channelName&&` · ${row.selected.channelName}`}</p>}
    <p>{row.selected?row.unavailable?"当前选择已失效。":"已为本企业选用。":row.option?"本企业跟随平台默认。":"此用途暂不可配置。"}</p>
    {(row.selected||row.option)&&<p>平台提供 · 费用待确认。这里只调整本用途，不改变企业默认。</p>}
    {canSelect&&<p>可选型号 {option.model}{option.channelName&&` · ${option.channelName}`}</p>}
    </div>
    <div className={grouped?purposeStyles.actions:styles.actions}>
     {canSelect&&<Button disabled={blocked}
       onClick={()=>void command.send(path+"/select",path+"/receipts/",{purpose:row.purpose,expectedRevision:view.revision,reference:option.reference,qualification})}>为本企业选用</Button>}
     {row.selected&&<Button disabled={blocked} variant="outline"
       onClick={()=>void command.send(path+"/select",path+"/receipts/",{purpose:row.purpose,expectedRevision:view.revision,reference:null,clear:true})}>恢复平台默认</Button>}
    </div>
   </section>;
  }
 const feedback=<>
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending?<Button disabled={command.busy} onClick={command.verify}>查询本次结果</Button>
   :command.message&&<Button variant="outline" disabled={query.isFetching} onClick={()=>void query.refetch()}>重新读取选用状态</Button>}
 </>;
 return {status,feedback,renderRow,checking:query.isFetching,rows:enabled&&!status?view?.choices??[]:[]};
}
export function EnterpriseImagePurposeChoices(props:ImagePurposeProps) {
 const images=useImagePurposeChoices(props,true);
 return <Card className={styles.panel}>
  <h2>按用途选择图片模型</h2>
  {images.status??images.rows.map(row=>images.renderRow(row))}
  {images.feedback}
 </Card>;
}

type PlatformChannelRow = z.infer<typeof platformChannelList>["channels"][number];
type ChannelEditor = "create" | "publish" | "text-model" | "link-price" | "organizations" | "rotate" | "disable";
export type PlatformTextPriceTarget = Pick<PriceInput["prices"][number],
 "platformConnectionId"|"model"|"channel"|"provider"|"region"|"serviceType"|"usageVersion"|"currency">;

function isResponsesChannel({connection}:PlatformChannelRow) {
 const template=connection.registration?.template;
 return template==="grsai-responses-v1"||template==="openai-responses-v1"||template==="bailian-responses-v1";
}

function isAdditionalTextModel(row:PlatformChannelRow,model:string){
 return !!row.registeredText?.models.some(item=>item.model===model);
}
function isResponsesModel(row:PlatformChannelRow,model:string){
 return isResponsesChannel(row)||isAdditionalTextModel(row,model);
}
function textRegistrationRows(row:PlatformChannelRow){
 return row.registeredText?.models??row.publication?.textModels??[];
}
function canRegisterTextModels(row:PlatformChannelRow){
 const template=row.connection.registration?.template;
 if(isTextPreset(row)&&!row.textProvider)return false;
 return (template==="openai-responses-v1"||template==="bailian-responses-v1")&&!row.publication?.textModels?.some(item=>item.model===fixedProviderModel(template))||
  !!row.registeredText&&!row.registeredText.unavailable;
}

function listedTextModels(row:PlatformChannelRow) {
 if(isResponsesChannel(row)||row.bailianEnterpriseText)return row.publication?.textModels??[];
 if(isTextPreset(row))return row.registeredText?.models??[];
 if(row.connection.registration?.template!=="openai-mini-v1"&&row.connection.registration?.template!=="openai-compatible-mini-v1")return [];
 return [{model:openAIQueryModel,priceId:row.publication?.priceId??"",organizations:row.publication?.organizations??[]},...(row.registeredText?.models??[])];
}

function isTextPreset(row:PlatformChannelRow){
 const template=row.connection.registration?.template;
 return !!(row.textProvider||row.registeredText)&&(isPresetRegistrationTemplate(template)||template==="platform-grsai-text-setup-v1");
}

// Presentation only. Ability checks and grants always use the selected model response.
function separateAbilitySummary(row:PlatformChannelRow){
 const profile=documentedProviderServices(row.connection.registration?.template);
 return !!row.textProvider&&(!isTextPreset(row)||!!profile?.types.some(type=>type==="图片生成"||type==="图片生成与编辑"||type==="图片编辑"));
}

type DisplayedTextModel={model:string;priceId:string;organizations:string[];draftOnly?:true;bailianDraft?:true;credentialRevision?:string};
function displayedTextModels(row:PlatformChannelRow):DisplayedTextModel[]{
 const draft=row.modelDraft?.saved;
 const configured=listedTextModels(row);
 return draft&&!configured.some(item=>item.model===draft.model)?[...configured,{model:draft.model,priceId:"",organizations:[],draftOnly:true}]:configured;
}

function accountDisplayTextModels(row:PlatformChannelRow):DisplayedTextModel[]{
 if(row.bailianChatDrafts)return row.bailianChatDrafts.models.map(entry=>{
  const published=row.bailianEnterpriseText&&row.publication?.textModels?.find(item=>item.model===entry.model);
  return published||{model:entry.model,priceId:"",organizations:[],draftOnly:true,bailianDraft:true,credentialRevision:entry.credentialRevision};
 });
 return displayedTextModels(row);
}

function ModelPurposeEvidence({channel,model}:{channel:PlatformChannelRow;model:string}){
 const active=channel.connection.enabled&&channel.connection.keyPresent;
 const proof=active?channel.verifiedPurposes?.find(item=>item.model===model):undefined;
 const labels=new Set<string>();
 if(proof?.plainChatReady)labels.add("普通聊天");
 const purposes=proof?.purposes??[];
 const bothTitles=purposes.includes("product_agent_decision")&&purposes.includes("product.content.title");
 for(const purpose of purposes){
  if(purpose==="product.title")continue;
  const combined=bothTitles&&(purpose==="product_agent_decision"||purpose==="product.content.title");
  labels.add(operationLabels[combined?"product.title":purpose]??"其他文本用途");
 }
 if(active&&channel.planningAvailable?.includes(model))labels.add("商品规划");
 if(active&&channel.sellingPointsAvailable?.includes(model))labels.add("项目卖点");
 return <section className={styles.modelCard} aria-label="用途核验">
  <h3 className={styles.detailTitle}><ShieldCheck size={18} aria-hidden/>用途核验</h3>
  {labels.size?<><p>{[...labels].join(" · ")}</p><p className="text-xs text-muted-foreground">实际使用的型号以企业选用为准。</p></>:
   <p>{active?"暂无单独的用途核验记录。":"账号停用或缺少密钥，暂时无法确认用途。"}</p>}
 </section>;
}
function platformAbilities(channel:PlatformChannelRow,model:string){
 return channel.modelAbilities?.find(row=>row.model===model)?.abilities;
}

function EnterpriseAccessFields({current,available,organizations,canAdd,checked,setChecked}:{
 checked:Set<string>;setChecked:(next:Set<string>)=>void;
 current:string[];available:string[];organizations:{id:string;name:string}[];canAdd:boolean;
}) {
 const [search,setSearch]=useState("");
 const names=new Map(organizations.map(org=>[org.id,org.name]));
 const previous=new Set(current);
 const entries=[...new Set([...available,...current,...checked])];
 const visible=entries.filter(id=>matchesSearch(search,id,names.get(id)??""));
 const added=entries.filter(id=>checked.has(id)&&!previous.has(id));
 const removed=current.filter(id=>!checked.has(id));
 const label=(id:string)=>names.get(id)??"企业编号 "+id;
 return <fieldset className={styles.form}>
  <legend>开放给指定企业</legend>
  <ModelSearch label="搜索企业" value={search} onChange={setSearch}/>
  <div className={styles.optionList}>
   {!visible.length&&<p>{entries.length?"未找到匹配的企业。":"当前没有可选择的企业。"}</p>}
   {visible.map(id=><label key={id} className={styles.option}>
    <input type="checkbox" checked={checked.has(id)} disabled={!previous.has(id)&&!checked.has(id)&&!canAdd}
     onChange={event=>{
      const next=new Set(checked);
      if(event.target.checked)next.add(id);else next.delete(id);
      setChecked(next);
     }}/>
    <span>{label(id)}{names.has(id)&&<small className="block">{id}</small>}</span>
   </label>)}
  </div>
  <div aria-live="polite" className={styles.changes}>
   <strong>新增 {added.length} 家 · 收回 {removed.length} 家</strong>
   {!!added.length&&<p>新增开放给{added.map(label).join("、")}</p>}
   {!!removed.length&&<p>以下企业将无法继续使用此型号 · {removed.map(label).join("、")}</p>}
  </div>
 </fieldset>;
}

function CapabilityDetails({workspace,children}:{workspace:boolean;children:ReactNode}){
 if(!workspace)return <section className={styles.modelCard} aria-label="型号能力">{children}</section>;
 return <details className={platformStyles.capability}>
  <summary>能力配置</summary><div>{children}</div>
 </details>;
}

function UnavailablePlatformProvider(){
 return <Card className={styles.panel}><p role="status">服务不在当前范围内，请重新选择。</p>
  <Button asChild variant="outline"><Link href={providerWorkspaceHref("platform",{step:"list"})} prefetch={false}>返回提供方列表</Link></Button>
 </Card>;
}
export function PlatformChannelConfiguration({category="all",scope,member,organizations=[],onSaved,imagePurpose,onManageImagePrices,renderTextPrice,disabled=false,initialTextView="models",workspace=false,providerRoute,activeChannelId,imageAccount,imageService,imagePricesHref,imageProviderHref}:{
 category?:ModelCategory;activeChannelId?:string;scope:ModelRouteScope;member:string;organizations?:{id:string;name:string}[];onSaved:()=>Promise<unknown>;
 imageAccount?:string;imageService?:PlatformImageService;imagePricesHref?:string;imageProviderHref?:string;
 imagePurpose?:"generation"|"planning";onManageImagePrices?:()=>void;disabled?:boolean;initialTextView?:"models"|"channels";workspace?:boolean;providerRoute?:ProviderWorkspaceRoute;
 renderTextPrice?:(target:PlatformTextPriceTarget|null,onSaved:()=>Promise<void>,onClose:()=>void,channelName?:string)=>ReactNode;
}) {
 useDeferredModelCategories(scope,"platform",category);
 const list=useQuery({queryKey:["model-services",scope,"platform-channels"],queryFn:({signal})=>readWorkspace(scope,"/platform-channels",platformChannelList,{signal}),retry:false,gcTime:0});
 const price=useQuery({queryKey:["model-services",scope,"prices"],queryFn:({signal})=>modelRouteRequest(scope,"/platform-prices",routeCurrent,{signal}),enabled:!!list.data,retry:false,gcTime:0});
 const [imageProvider,setImageProvider]=useState<"openai"|"grsai">(imageService==="grsai"?"grsai":"openai");
 const [serviceSetup,setServiceSetup]=useState<{id:string;service:PlatformImageService}>();
 const braveStatus=usePlatformSearchCredential(scope,member,providerRoute?.location.step==="list"||providerRoute?.location.step==="add");
 const braveHref=providerWorkspaceHref("platform",{step:"brave-search"});
 const planningImages=imagePurpose==="planning";
 const grsaiImages=!planningImages&&imageProvider==="grsai";
 const imageChannelTitle=planningImages?"多图判断渠道":grsaiImages?"GRSai 生图账号":"OpenAI 生图账号";
 const imageRoot=planningImages?"/platform-product-image-planning-default":grsaiImages?"/platform-product-image-grsai":"/platform-product-image-default";
 const imageDefault=useQuery({queryKey:["model-services",scope,imageRoot],queryFn:({signal})=>modelRouteRequest(scope,imageRoot,currentPlatformProductImageDefault,{signal}),enabled:!!list.data&&!!imagePurpose,retry:false,gcTime:0});
 const [imageEdit,setImageEdit]=useState<
  {operation:"publish";revision:string;at:number;connectionId:string;priceId:string}|
  {operation:"disable";revision:string;at:number}
 >();
 const [selected,setSelected]=useState<string|undefined>();
 const [editor,setEditor]=useState<ChannelEditor>();
 const [created,setCreated]=useState<string>();
 const providerModelsHeading=useRef<HTMLHeadingElement>(null);
 const [selectedAccess,setSelectedAccess]=useState<Set<string>>(new Set());
 const [editorPriceID,setEditorPriceID]=useState("");
 const [modelSearch,setModelSearch]=useState("");
 const [textView,setTextView]=useState<"models"|"channels"|"add">(initialTextView);
 const [detail,setDetail]=useState<{connectionId:string;model:string}>();
 const [addingPrice,setAddingPrice]=useState(false);
 const [shownUsage,setShownUsage]=useState<string>();
 const usageControls=useId();
 const [accountSelection,setAccountSelection]=useState<{connectionId:string;credentialRevision:string;model:string}>();
 const [closedDefault,setClosedDefault]=useState(false);
 const focusHeading=useRef(false);
 const modelList=useRef<HTMLDivElement>(null);
 const [registrationStart,setRegistrationStart]=useState<{model?:string;loadDirectory?:boolean}>({});
 const [opened,setOpened]=useState<{id:string;revision:string;credentialRevision:string;at:number;model?:string;priceRevision?:string;
  draftOption?:{model:string;revision:string};registeredText?:true;bailianDraft?:true;directoryOnly?:boolean}>();
 const textTests=list.data?.textTestAvailable===true;
 const overviewTextModels=textTests?accountDisplayTextModels:displayedTextModels;
 const inCategory=(channel:PlatformChannelRow,model:string)=>matchesCategory(platformAbilities(channel,model),category);
 const [lastCategory,setLastCategory]=useState(category);
 if(lastCategory!==category){
  setLastCategory(category);
  setAddingPrice(false);
  setClosedDefault(false);
  setEditor(undefined);
  setAccountSelection(undefined);
  setShownUsage(undefined);
  if(!providerRoute&&workspace&&!imagePurpose)setTextView("models");
 }
 const defaultTextModels=textTests?accountDisplayTextModels:listedTextModels;
 const channelLabels=new Map<string,string[]>();
 for(const {connection:channel} of list.data?.channels??[]) {
  const label=modelChannelLabel(channel.channel,channel.registration?.name);
  const matches=channelLabels.get(label)??[];
  matches.push(channel.connectionId);
  channelLabels.set(label,matches);
 }
 function shortChannelNumber(channel:PlatformChannelRow["connection"]) {
  const label=modelChannelLabel(channel.channel,channel.registration?.name);
  const matches=channelLabels.get(label)??[];
  if(matches.length<2)return undefined;
  const tail=channel.connectionId.slice(-6);
  const matchingTails=matches.filter(id=>id.slice(-6)===tail).sort();
  return matchingTails.length>1?`${tail}（${matchingTails.indexOf(channel.connectionId)+1}）`:tail;
 }
 function channelLabel(channel:PlatformChannelRow["connection"]) {
  const label=modelChannelLabel(channel.channel,channel.registration?.name);
  const number=shortChannelNumber(channel);
  if(!number)return label;
  return `${label} · 渠道尾号 ${number}`;
 }
 const detailChannel=detail&&list.data?.channels.find(channel=>channel.connection.connectionId===detail.connectionId);
 const filteredOut=detail&&detailChannel&&overviewTextModels(detailChannel).some(item=>item.model===detail.model)&&!inCategory(detailChannel,detail.model);
 const pinned=filteredOut||detail&&detailChannel&&!matchesSearch(modelSearch,detail.model,channelLabel(detailChannel.connection))?undefined:detail;
 const initialModel=workspace&&!closedDefault&&!imagePurpose&&textView==="models"&&!pinned&&!modelSearch.trim()
  ?list.data?.channels.filter(channel=>!activeChannelId||activeChannelId===channel.connection.connectionId).flatMap(channel=>defaultTextModels(channel)
   .filter(model=>inCategory(channel,model.model)).map(model=>({connectionId:channel.connection.connectionId,model:model.model})))[0]
  :undefined;
 const activeDetail=textView==="models"?pinned??initialModel:undefined;
 const channelWorkspace=workspace&&!imagePurpose&&textView==="channels";
 const route=providerRoute?.location;
 const inSetup=route?.step==="add"||route?.step==="setup";
 const activeChannel=providerRoute?(route?.step==="detail"?route.connectionId:route?.step==="list"?list.data?.channels[0]?.connection.connectionId:undefined):selected??(channelWorkspace?list.data?.channels[0]?.connection.connectionId:undefined);
 // On the provider surface the route (including a saved account receipt)
 // wins over any retained model selection from the separate model list.
 const row=list.data?.channels.find(item=>item.connection.connectionId===(providerRoute?activeChannel:activeDetail?.connectionId??activeChannel));
 const [priceUnavailable,setPriceUnavailable]=useState(false);
 function openDetail(channel:PlatformChannelRow,model:string) {
  setDetail({connectionId:channel.connection.connectionId,model});setAddingPrice(false);setTextView("models");focusHeading.current=true;
 }
 const command=useConfigurationCommand(scope,member,async(receiptPath,result,signal,freshKey)=>{
  const adding=channelWorkspace&&receiptPath.startsWith("/platform-channels/create/receipts/");
  const providerLocation=adding&&providerRoute?window.location.pathname+window.location.search:undefined;
  if(!adding)setEditor(undefined);
  setImageEdit(undefined);
  const channels=await list.refetch();
  if(signal.aborted)return;
  const currentSave=freshKey&&freshKey.location===window.location.href&&channels.data?.canWrite&&!channels.error&&
   (adding||activeChannel===freshKey.connectionId)&&channels.data.channels.find(item=>item.textProvider&&
    item.connection.connectionId===freshKey.connectionId&&item.connection.revision===freshKey.revision&&
    item.connection.enabled&&item.connection.keyPresent);
  if(adding){
   setEditor(undefined);
   const receipt=z.object({result:z.object({connection:z.object({connectionId:z.string()})})}).parse(result);
   const id=receipt.result.connection.connectionId;
   setSelected(id);
   if(!channels.error&&channels.data?.channels.some(row=>row.connection.connectionId===id)){
    setCreated(id);focusHeading.current=true;
    // Persist the exact receipt account before the workspace refresh; do not pull a different page back.
    if(providerLocation===window.location.pathname+window.location.search)
     providerRoute?.go({step:"detail",connectionId:id,onboarding:true},true);
   }else{
    await onSaved();
    throw new Error("Channel not yet available");
   }
  }
  if(currentSave&&member)openTextModel(currentSave,Date.now);
  if(providerRoute&&receiptPath.includes("/bailian-chat-draft-receipts/")&&!channels.error){
   const {result:saved}=platformBailianChatDraftReceipt.parse(result);
   const latest=channels.data?.channels.find(row=>row.connection.connectionId===saved.connectionId);
   if(activeChannel===saved.connectionId&&latest?.connection.revision===saved.credentialRevision&&
    latest.bailianChatDrafts?.models.some(item=>item.model===saved.model)){
    setAccountSelection({connectionId:saved.connectionId,credentialRevision:saved.credentialRevision,model:saved.model});
   }
  }
  if(imagePurpose&&receiptPath.startsWith(imageRoot+"/receipts/")&&(await imageDefault.refetch()).error)throw new Error("Image default unavailable");
  await onSaved();
  if(channels.error)throw channels.error;
 },"platform",imagePurpose?undefined:"尚未满足所选企业的使用条件。请核对参考价、渠道和企业用途。");
 const title=planningImages?"多模态理解":imagePurpose?"生图与图片编辑":textView==="models"?"型号列表":textView==="add"?"选择渠道":"管理平台渠道";
 const [testingOrEditing,setTestingOrEditing]=useState(false);
 const [editingPreferences,setEditingPreferences]=useState(false);
 const managingModels=!providerRoute||route?.step==="list"||route?.step==="detail"&&!!row;
 const recovery=useModelPriceRecovery(scope,member,"platform",list.data?.channels,
  !!list.data?.canWrite&&!disabled&&!command.blocked&&!testingOrEditing&&!editingPreferences&&!list.isError&&!list.isFetching&&
  managingModels&&!editor&&!addingPrice&&!serviceSetup&&!imagePurpose&&!imageEdit&&textView!=="add",
  priceBook=>{void list.refetch();if(priceBook)void price.refetch()});
 const blocked=disabled||command.blocked||recovery.busy;
 const allowAccountManagement=!workspace||!!providerRoute;
 const commandFeedback=<>
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending&&<Button type="button" disabled={command.busy||!list.data?.canWrite} onClick={command.verify}>查询本次结果</Button>}
  {command.replay&&<Button type="button" disabled={command.busy||list.isFetching||!list.data?.canWrite} onClick={async()=>{
    const current=await list.refetch();
    if(!current.error&&current.data?.canWrite)command.replay?.();
  }}>用原请求号重新提交</Button>}
 </>;
 const closePrice=()=>setAddingPrice(false);
 async function refreshPrice(){await onSaved();closePrice()}
 if(list.isError) {
  if(list.error instanceof ModelRouteError&&[403,404].includes(list.error.status)){
   if(providerRoute&&route?.step==="detail")return <UnavailablePlatformProvider/>;
   const message=list.error.status===403?`当前账号或企业无法管理${imagePurpose?title:"平台模型"}。`
    :`当前环境未开放${imagePurpose?title:"平台模型"}设置。`;
   return <Card className={styles.panel}><h2>{title}</h2><p role="alert">{message}</p></Card>;
  }
  return <><Card className={styles.panel}><h2>{title}</h2><p role="alert">暂时无法读取平台渠道。</p>
   <Button onClick={()=>void list.refetch()}>重新读取</Button>{commandFeedback}</Card>
   {renderTextPrice?.(null,refreshPrice,closePrice)}</>;
 }
 if(!list.data)return <Card className={styles.panel}><h2>{title}</h2><p role="status">正在读取平台渠道。</p></Card>;
 if(providerRoute&&(route?.step==="unavailable"||route?.step==="detail"&&!row))return <UnavailablePlatformProvider/>;
 const root="/platform-channels";
 const connection=row?.connection;
 const id=connection?.connectionId;
 const drifted=!!opened&&!!editor&&editor!=="create"&&(
   opened.id!==id || !opened.draftOption&&opened.revision!==(opened.bailianDraft?row?.bailianChatDrafts?.revision:
    opened.registeredText?row?.registeredText?.revision:row?.revision) ||
   opened.bailianDraft&&!row?.bailianChatDrafts?.canRegister ||
   opened.registeredText&&row?.registeredText?.unavailable || opened.credentialRevision!==connection?.revision ||
   (editor==="link-price"||editor==="organizations"||editor==="publish"||editor==="text-model"&&!!opened.model)
    &&opened.priceRevision!==price.data?.revision?.id
 );
 function openEdit(action:Exclude<ChannelEditor,"create">,target:PlatformChannelRow,now:()=>number,model?:string) {
  if((action==="rotate"||action==="disable")&&!allowAccountManagement)return;
  const connection=target.connection;
  setSelected(connection.connectionId);
  command.clearFeedback();
  const previous=model?listedTextModels(target).find(item=>item.model===model)?.organizations:action==="publish"?target.publication?.organizations:undefined;
  setSelectedAccess(new Set(previous));
  setEditorPriceID((model?listedTextModels(target).find(item=>item.model===model)?.priceId:
   action==="publish"?target.publication?.priceId:"")??"");
  const registeredText=action==="text-model"&&!model?!!target.registeredText&&!target.registeredText.unavailable:
   !!model&&isAdditionalTextModel(target,model);
  const bailianDraft=!!providerRoute&&action==="text-model"&&!model&&!!target.bailianChatDrafts?.canRegister;
  const directoryOnly=!!target.textProvider&&!bailianDraft&&(!registeredText||textRegistrationRows(target).length>=32);
  const draft=providerRoute&&action==="text-model"&&!model&&!target.registeredText&&!canRegisterTextModels(target)?target.modelDraft:undefined;
  const draftOption=draft?.availableModel&&draft.revision?{model:draft.availableModel,revision:draft.revision}:undefined;
  setOpened({id:connection.connectionId,revision:bailianDraft?target.bailianChatDrafts!.revision:registeredText?target.registeredText!.revision:target.revision,
   credentialRevision:connection.revision,at:now(),model,priceRevision:price.data?.revision?.id,draftOption,directoryOnly,...(registeredText?{registeredText:true}:{} ),
   ...(bailianDraft?{bailianDraft:true}:{})});
  setPriceUnavailable(false);
  setEditor(action);
 }
 function openCreate() {
  command.clearFeedback();
  setOpened(undefined);
  if(providerRoute){providerRoute.go({step:"add"});return;}
  if(!workspace)setEditor("create");
 }
 function backToProviderList() {
  setEditor(undefined);setCreated(undefined);setSelected(undefined);
  providerRoute?.go({step:"list"});
 }
 const presetTemplate=connection?.registration?.template;
 const setup=isPlatformTextSetupTemplate(presetTemplate);
 const preset=isPresetRegistrationTemplate(presetTemplate)||setup;
 const textPreset=!!row&&isTextPreset(row);
 const presetWritable=setup?list.data.platformTextSetupTemplates?.includes(presetTemplate):
  preset&&list.data.presetRegistrationTemplates?.some(item=>item.template===presetTemplate);
 const grsai=connection?.registration?.template==="grsai-responses-v1";
 const officialText=connection?.registration?.template==="openai-responses-v1";
 const bailianText=connection?.registration?.template==="bailian-responses-v1";
 const enterpriseBailian=!!row?.bailianEnterpriseText;
 const imageOnly=connection?.registration?.template==="platform-grsai-product-image-v1";
 const providerImageServices=row?accountImageServices(row):[];
 const responsesText=grsai||officialText||bailianText;
 const officialAdditional=!textPreset&&!!row?.registeredText&&!row.registeredText.unavailable;
 const textOrganizations=bailianText?list.data.bailianResponsesOrganizations??[]:officialText||officialAdditional?list.data.openAIResponsesOrganizations??[]:list.data.grsaiOrganizations??list.data.organizations;
 const textModels=row?textRegistrationRows(row):[];
 const bailianVerifiedTarget=bailianText?textModels.find(model=>model.model===fixedProviderModel(presetTemplate)):undefined;
 const directoryEnrollment=row?displayedTextModels(row).filter(item=>item.draftOnly||isAdditionalTextModel(row,item.model)||!!row.publication).map(item=>{
  if(item.draftOnly)return {name:item.model,state:"已登记 · 未开放"};
  const verified=!!row.verifiedTextModels?.includes(item.model);
  const state=!row.connection.enabled?"已登记 · 渠道停用":!row.connection.keyPresent?"已登记 · 缺少密钥":
   row.verifiedOpenAITextProbes?.includes(item.model)&&!verified&&!item.organizations.length?"文字已核验 · 未开放":isResponsesModel(row,item.model)&&!verified?"已登记 · 待核验":item.organizations.length?"已设置向 "+item.organizations.length+" 家企业开放":verified?"已核验 · 未开放":"已登记 · 未开放";
  return {name:item.model,state};
 }):[];
 const editingText=textModels.find(item=>item.model===opened?.model);
 const textModelName=editingText?.model??"";
 const detailName=providerRoute&&editor==="organizations"?opened?.model:activeDetail?.model;
 const detailModel=detailName&&row?listedTextModels(row).find(item=>item.model===detailName):undefined;
 const draftDetail=!detailModel&&activeDetail&&row?overviewTextModels(row).find(item=>item.draftOnly&&item.model===activeDetail.model):undefined;
 const detailResponses=!!row&&!!detailModel&&isResponsesModel(row,detailModel.model);
 // Never carry a draft price or model across accounts or credential revisions.
 const selectedAccountModel=row&&accountSelection?.connectionId===row.connection.connectionId&&accountSelection.credentialRevision===row.connection.revision?
   accountDisplayTextModels(row).find(item=>item.model===accountSelection.model&&inCategory(row,item.model)):undefined;
 const pricingModel=providerRoute&&editor!=="organizations"?(selectedAccountModel?.draftOnly?undefined:selectedAccountModel):detailModel;
 const priceSnapshot=price.data?.revision?.payload.platformPrices;
 const publishedPrices=priceSnapshot?.prices??[];
 const readTime=price.dataUpdatedAt;
 // The fixed Mini, manual prices and newly tested models can share one account.
 // Presence of the scope is significant. An empty scope still permits withdrawal.
 function enterpriseScope(channel:PlatformChannelRow,name:string){
  if(channel.bailianEnterpriseText)return list.data?.bailianEnterpriseOrganizations??[];
  const registry=channel.registeredText;
  if(isTextPreset(channel))return channel.textProvider?registry?.enterpriseOrganizations??[]:[];
  if(!registry||name===openAIQueryModel)return;
  const item=registry.models.find(m=>m.model===name);
  if(!item)return;
  const automatic=priceSnapshot?.automatic?.find(a=>a.connectionId===channel.connection.connectionId&&a.model===name&&a.priceId===item.priceId);
  if(!registry.enterpriseOrganizations)return automatic?.openAIProtocol?[]:undefined;
  const current=publishedPrices.find(p=>p.id===item.priceId&&p.platformConnectionId===channel.connection.connectionId&&p.model===name);
  if(current?.usageVersion==="reference-text-totals-v1"&&!automatic)return;
  return registry.enterpriseOrganizations;
 }
 function textPriceTarget(channel:PlatformChannelRow,model:string):PlatformTextPriceTarget {
  const c=channel.connection;
  if(isTextPreset(channel)){
   const provider=z.enum(publishedModelManufacturers).parse(c.provider);
   return {platformConnectionId:c.connectionId,model,channel:c.channel,provider,region:c.region,serviceType:"standard-sync",
    currency:channel.textProvider?.currency??"",usageVersion:"reference-text-totals-v1"};
  }
  const bailian=c.registration?.template==="bailian-responses-v1"||channel.bailianEnterpriseText;
  const openAI=c.registration?.template==="openai-mini-v1"&&(!isAdditionalTextModel(channel,model)||!!enterpriseScope(channel,model));
  return {platformConnectionId:c.connectionId,model,channel:c.channel,provider:bailian?"qwen":"openai",
   region:bailian?"cn-beijing":"global",serviceType:"standard-sync",currency:bailian?"CNY":"USD",
   usageVersion:openAI?"openai-text-v1":"reference-text-totals-v1"};
 }
 const target=pricingModel&&row?textPriceTarget(row,pricingModel.model):null;
 const enterpriseOrgs=row&&pricingModel?enterpriseScope(row,pricingModel.model):undefined;
 function matchesAutomaticProtocol(channel:PlatformChannelRow,record:{openAIProtocol?:string;presetProtocol?:string}){
  return isTextPreset(channel)?record.presetProtocol===presetTextProtocol:
   channel.bailianEnterpriseText?!record.presetProtocol&&!record.openAIProtocol:!!record.openAIProtocol;
 }
 function automaticInfo(channel:PlatformChannelRow,name:string){
  if(price.isError||!priceSnapshot?.automatic)return;
  const c=channel.connection;
  const record=priceSnapshot.automatic.find(item=>item.connectionId===c.connectionId&&item.model===name);
  if(!record)return;
  const active=c.enabled&&c.keyPresent&&record.credentialRevision===c.revision;
  const draft=record.draft;
  if(draft){
   if(!active||selectedModelOrigin(channel,name)?.testVersion!==record.modelVersion)return "参考价草稿已失效，请核对账号和型号。";
   if(Date.parse(draft.effectiveUntil)<=readTime)return "参考价草稿已过期，请重新核对。";
   return `参考价草稿 · ${draft.currency} / 百万 token · 输入 ${formatCurrencyMicros(draft.inputText)} · 输出 ${formatCurrencyMicros(draft.outputText)}。仅供参考，暂不用于企业扣点。`;
  }
  const linked=listedTextModels(channel).find(item=>item.model===name)?.priceId;
  const line=publishedPrices.find(p=>p.id===linked&&p.id===record.priceId&&p.version===record.priceVersion&&p.platformConnectionId===c.connectionId&&p.model===name);
  if(!line)return;
  if(!active)return "账号已变更或停用，自动参考价已失效。";
  if(enterpriseScope(channel,name)){
   if(selectedModelOrigin(channel,name)?.testVersion!==record.modelVersion)return "型号已变更，请重新测试。";
   if(!matchesAutomaticProtocol(channel,record))return "请重新测试以更新自动参考价。";
  }
  if(pricePeriod(line,readTime)==="expired")return "自动参考价已过期，请核对价目。";
  if(pricePeriod(line,readTime)==="current")return "自动跟随官方参考价"+((record.openAIProtocol||record.presetProtocol)&&line.rates.cachedInputText>0?
   " · 缓存输入 "+formatCurrencyMicros(line.rates.cachedInputText)+" "+line.currency+" / 百万 token":"");
 }
 const detailPriceInfo=row&&activeDetail?automaticInfo(row,activeDetail.model):undefined;
 function pricesFor(target:PlatformTextPriceTarget,at:number,allowShared=false) {
  return publishedPrices.filter(item=>item.channel===target.channel&&item.model===target.model&&item.provider===target.provider&&
   item.region===target.region&&item.serviceType===target.serviceType&&item.usageVersion===target.usageVersion&&
   (allowShared||target.channel==="grsai-responses"||item.currency===target.currency)&&
   (!item.platformConnectionId?allowShared:item.platformConnectionId===target.platformConnectionId)&&
   pricePeriod(item,at)==="current"&&
   !priceSnapshot?.automatic?.some(a=>a.priceId===item.id&&a.priceVersion===item.version&&a.connectionId===target.platformConnectionId&&a.model===target.model&&
    a.credentialRevision!==list.data?.channels.find(channel=>channel.connection.connectionId===a.connectionId)?.connection.revision));
 }
 const matchingPrices=target?pricesFor(target,readTime,!detailResponses&&!enterpriseBailian):[];
 const linkedPrice=matchingPrices.find(item=>item.id===detailModel?.priceId);
 const fx=price.data?.revision?.payload.platformPrices?.fx??[];
 function hasExchangeRate(currency:string,at:number) {
  return currency==="CNY"||!!currentExchangeRate(fx,currency,at);
 }
 const missingFX=!!linkedPrice&&!hasExchangeRate(linkedPrice.currency,readTime);
 const allRows=list.data.channels.flatMap(channel=>overviewTextModels(channel).map(model=>({channel,model})));
 const textRows=allRows.filter(({channel,model})=>inCategory(channel,model.model));
 const visibleModels=textRows.filter(({model,channel})=>matchesSearch(modelSearch,model.model,channelLabel(channel.connection)));
 const addChannels=list.data.channels.filter(channel=>channel.connection.enabled&&channel.connection.keyPresent&&canRegisterTextModels(channel)&&
  textRegistrationRows(channel).length<32);
 const accountText=!row?.services||row.services.text==="organizations";
 const textWrite=list.data.canWrite&&!!member&&!!connection?.enabled&&accountText;
 const canStartTextVerification=textWrite&&!blocked&&!addingPrice&&!!connection?.keyPresent;
 const openAIProbeModel=(name:string)=>row&&connection&&(officialText||officialAdditional)&&!enterpriseScope(row,name)?
  textModels.find(item=>item.model===name&&isResponsesModel(row,item.model)):undefined;
 function renderOrdinaryChatProbe(name:string,summaryOnly=false){
  if(!row?.plainChatVerificationAvailable)return null;
  const item=bailianText?textModels.find(item=>item.model===name&&row&&isResponsesModel(row,item.model)):openAIProbeModel(name);
  if(!item||!connection||!accountText)return null;
  return <PlatformOpenAITextProbe ordinaryChat showAvailability bailian={bailianText} summaryOnly={summaryOnly} key={"ordinary:"+connection.connectionId+":"+connection.revision+":"+item.version+":"+name}
   scope={scope} member={member} connectionId={connection.connectionId} model={name} modelVersion={item.version}
   credentialRevision={connection.revision} canStart={canStartTextVerification}/>;
 }
 function renderOpenAITextProbe(name:string,showAvailability=false,summaryOnly=false){
  const item=openAIProbeModel(name);
  if(!item||!connection||!accountText)return null;
  return <PlatformOpenAITextProbe showAvailability={showAvailability} summaryOnly={summaryOnly} key={connection.connectionId+":"+connection.revision+":"+item.version+":"+name} scope={scope} member={member}
   connectionId={connection.connectionId} model={name} modelVersion={item.version} credentialRevision={connection.revision}
   canStart={canStartTextVerification}/>;
 }
 const scopedPriceWrite=textWrite&&!enterpriseBailian&&!enterpriseOrgs&&!price.isError&&!price.isPending&&price.data?.platformPriceWriteAllowed!==false;
 const canManageAccess=enterpriseBailian||enterpriseOrgs?list.data.canWrite&&!!member:textWrite;
 function enterpriseBlock(channel:PlatformChannelRow,name:string){
  const available=enterpriseScope(channel,name);
  if(!available)return;
  const c=channel.connection;
  if(!c.enabled||!c.keyPresent)return "请先启用账号并保存密钥。";
  if(textRegistrationOnlyNotice(c.registration?.template))return "文本型号仅可登记，暂不能新增文本授权。";
  if(isTextPreset(channel)&&!channel.textProvider)return "当前账号暂不支持测试和新增开放，可撤回已开放的企业。";
  const origin=selectedModelOrigin(channel,name);
  if(!origin)return "账号或型号已变化，请核对登记。";
  const saved=textRegistrationRows(channel).find(m=>m.model===name);
  if(!saved?.priceId)return recovery.notice(channel,name)??"文本测试通过并自动关联参考价后，可在这里设置开放企业。已通过测试但仍未关联时，请在「参考价格与汇率」核对或联系平台管理员。";
  if(price.isPending||price.isError)return "暂时无法确认参考价，请刷新页面。";
  const current=pricesFor(textPriceTarget(channel,name),readTime).find(p=>p.id===saved.priceId);
  if(!current||!priceSnapshot?.automatic?.some(a=>matchesAutomaticProtocol(channel,a)&&a.connectionId===c.connectionId&&a.model===name&&
   a.credentialRevision===c.revision&&a.modelVersion===origin.testVersion&&a.priceId===current.id&&a.priceVersion===current.version))
   return "自动参考价未生效，请核对「参考价格与汇率」和测试结果，仍未生效请联系平台管理员。";
  if(!available.length)return "当前没有可开放的企业。请联系平台管理员核对企业使用范围。";
  if(!hasExchangeRate(current.currency,readTime))return <>缺少有效汇率，请在「用量与费用」核对后再开放。 <Link className={panel.link}
    href={withPlatformServiceType(platformModelPricesPath,category)} prefetch={false}>查看结算汇率</Link></>;
  if(!channel.verifiedTextModels?.includes(name))return "当前账号和型号没有有效的文本使用资格，请核对测试结果和参考价。";
 }
 const accessProblem=detailModel&&row?enterpriseBlock(row,detailModel.model):undefined;
 function enterpriseAccess(name:string){
  if(!row||!enterpriseScope(row,name))return null;
  const saved=textRegistrationRows(row).find(m=>m.model===name);
  const problem=enterpriseBlock(row,name);
  return <>
   <p>{!canManageAccess?"当前账号只能查看，请联系有权限的平台管理员设置开放企业。":
    problem??"开放后，企业可设为默认文本模型或按业务选用，按实际用量扣点。"}</p>
   {!!saved?.priceId&&canManageAccess&&<Button variant="outline" type="button" disabled={blocked||inlinePriceEditor||(!saved.organizations.length&&!!problem)}
    onClick={()=>openEdit("organizations",row,Date.now,name)}>{saved.organizations.length?"调整开放企业":"设置开放企业"}</Button>}
  </>;
 }
 const evidenceMissing=detailResponses&&!!detailModel&&!row?.verifiedTextModels?.includes(detailModel.model);
 function changeModelSearch(value:string) {
  setModelSearch(value);
  const selectedModel=detailModel??draftDetail;
  if(selectedModel&&connection&&!matchesSearch(value,selectedModel.model,channelLabel(connection)))setDetail(undefined);
 }
 function listStatus(channel:PlatformChannelRow,model:(typeof textRows)[number]["model"]) {
  const abilities=platformAbilities(channel,model.model);
  if(abilities&&channel.connection.enabled&&channel.connection.keyPresent&&(category!=="text"||!abilities.includes("text"))){
   if(!abilities.includes("text")||category!=="all")return abilityLabel(abilities);
  }
  if(recovery.notice(channel,model.model))return "文字已通过 · 待关联参考价";
  const status=modelStatus(channel,model);
  if(!separateAbilitySummary(channel)||!channel.connection.enabled||!channel.connection.keyPresent)return status;
  // This list has only text receipts. Media eligibility is intentionally
  // fetched for one selected model, never inferred from a missing text price.
  return model.priceId?"文本 · "+status:"查看能力和开放范围";
 }
 function modelStatus(channel:PlatformChannelRow,model:(typeof textRows)[number]["model"]) {
  if(!channel.connection.enabled)return "渠道已停用";
  if(!channel.connection.keyPresent)return "待补密钥";
  const available=enterpriseScope(channel,model.model);
  if(available&&(textRegistrationOnlyNotice(channel.connection.registration?.template)||isTextPreset(channel)&&!channel.textProvider))return "暂不可测试";
  if(model.draftOnly&&!available)return "已登记 · 未开放";
  if(available&&!model.priceId)return "待测试";
  const responses=isResponsesModel(channel,model.model);
  const matches=pricesFor(textPriceTarget(channel,model.model),readTime,!responses&&!channel.bailianEnterpriseText);
  const linked=matches.find(item=>item.id===model.priceId);
  if(price.isPending||price.isError)return "参考价待确认";
  if(!linked)return available?"待重新测试":matches.length?"待关联参考价":"缺少参考价";
  if(!hasExchangeRate(linked.currency,readTime))return "待补汇率";
  if(available){
   if(!available.length)return "暂无可开放企业";
   if(enterpriseBlock(channel,model.model))return "待重新测试";
   return model.organizations.length?"已开放 "+model.organizations.length+" 家":"已通过测试 · 未开放";
  }
  if(responses&&!channel.verifiedTextModels?.includes(model.model))return channel.verifiedOpenAITextProbes?.includes(model.model)?"文字已核验，业务尚未开放":"待核对调用与用途";
  return model.organizations.length?"已开放 "+model.organizations.length+" 家":responses?"已有核对记录":"已关联参考价";
 }
 function changeTextView(view:"models"|"channels"|"add",channel?:string) {
  command.clearFeedback();
  const embedded=workspace&&initialTextView==="models";
  // Pin even an implicit selection: a refresh can add a like-named model to an earlier account.
  if(embedded&&textView==="models"&&view==="channels")setDetail(activeDetail);
  else if(!(embedded&&textView==="channels"&&view==="models"))setDetail(undefined);
  setClosedDefault(true);
  setSelected(channel);setAddingPrice(false);setTextView(view);focusHeading.current=true;
 }
 function focusTitle(node:HTMLHeadingElement|null) {
  if(node&&focusHeading.current){focusHeading.current=false;node.focus()}
 }
 function saveDetails(targetRow:PlatformChannelRow, model:string, priceId:string, selectedOrganizations:string[], expectedRevision:string, expectedConnectionRevision:string) {
  const connectionId=targetRow.connection.connectionId;
  const channel={connectionId,priceId,organizations:selectedOrganizations};
  const registeredText=isAdditionalTextModel(targetRow,model),perModel=isResponsesModel(targetRow,model)||targetRow.bailianEnterpriseText;
  void command.send(root+"/"+connectionId+"/publish",root+"/"+connectionId+(registeredText?"/registered-text-receipts/":"/receipts/"),{
   expectedRevision,channel:perModel?{connectionId,priceId:"",organizations:[]}:channel,
   ...(perModel?{textModel:{model,priceId,organizations:selectedOrganizations}}:{}),...(registeredText?{registeredText:true}:{}),
   ...(registeredText||targetRow.bailianEnterpriseText?{expectedConnectionRevision}:{}),
  });
 }
 const missingText=editor==="text-model"&&!!opened?.model&&!editingText;
 const textModelPrices=editor==="text-model"&&opened&&row?pricesFor(textPriceTarget(row,textModelName.trim()),opened.at):[];
 const organizationCount=new Set([...(row?.publication?.organizations??[]), ...textModels.flatMap(item=>item.organizations)]).size;
 function openTextModel(target:NonNullable<typeof row>,now:()=>number,name="",initial="") {
  const grant=list.data?.providerOperations?.directoryTarget;
  const hasDirectory=!!target.textProvider||target.bailianChatDrafts?.directoryAvailable||
   grant?.connectionId===target.connection.connectionId&&grant.revision===target.connection.revision;
  setRegistrationStart({model:initial,loadDirectory:!name&&!initial&&hasDirectory});
  openEdit("text-model",target,now,name||undefined);
 }
 const channelPrices=editor==="publish"&&opened&&row?pricesFor(textPriceTarget(row,openAIQueryModel),opened.at,true):[];
 const editorPrices=editor==="text-model"?textModelPrices:channelPrices;
 const chosenPrice=editorPrices.find(item=>item.id===editorPriceID);
 const missingEditorFX=chosenPrice?!hasExchangeRate(chosenPrice.currency,readTime):
  editorPrices.length>0&&!editorPrices.some(item=>hasExchangeRate(item.currency,readTime));
 const canPriceAccess=!price.isError&&!!chosenPrice&&!missingEditorFX;
 const changesProbeVersion=editingText&&editingText.priceId!==editorPriceID&&row?.verifiedOpenAITextProbes?.includes(editingText.model);
 function addAccountPrice(model:string){
  if(!connection||!row||!scopedPriceWrite||blocked||!listedTextModels(row).some(item=>item.model===model))return;
  setAccountSelection({connectionId:connection.connectionId,credentialRevision:connection.revision,model});
  setEditor(undefined);setAddingPrice(true);
 }
 function renderAccountPrice(model:string){
  if(!row)return;
  const listed=listedTextModels(row).find(item=>item.model===model);
  const info=automaticInfo(row,model);
  if(!listed?.priceId)return info;
  if(price.isError||!price.data)return "暂时无法确认";
  const matches=pricesFor(textPriceTarget(row,model),readTime,!isResponsesModel(row,model)&&!enterpriseBailian);
  const linked=matches.find(item=>item.id===listed.priceId);
  if(!linked)return <>{info??"原参考价已失效"}
   {!matches.length&&scopedPriceWrite&&renderTextPrice&&!listed.organizations.length&&<Button size="sm" variant="link" disabled={blocked} onClick={()=>addAccountPrice(model)}>补充参考价</Button>}</>;
  return <>{info&&<small className={platformStyles.costNote}>{info}</small>}{linked.currency} · 输入 {formatCurrencyMicros(linked.rates.inputText)} / 输出 {formatCurrencyMicros(linked.rates.outputText)}
   <small className={platformStyles.costNote}>{hasExchangeRate(linked.currency,readTime)?"每百万计费单位，企业按实际用量扣点":"缺少有效汇率，暂不能新增开放"}</small></>;
 }
 const access=editor==="organizations"&&detailModel?
  {available:enterpriseOrgs??(detailResponses?textOrganizations:list.data.organizations),current:detailModel.organizations,canAdd:!accessProblem&&!!linkedPrice&&!missingFX&&!evidenceMissing&&!price.isError}:
  editor==="publish"?{available:list.data.organizations,current:row?.publication?.organizations??[],canAdd:canPriceAccess}:
  editor==="text-model"&&textView!=="add"?{available:textOrganizations,current:editingText?.organizations??[],
   canAdd:canPriceAccess&&!!row?.verifiedTextModels?.includes(textModelName)}:undefined;
 const invalidAddition=access&&[...selectedAccess].some(org=>!access.current.includes(org)&&(!access.canAdd||!access.available.includes(org)));
 const accessFields=access&&<>
  {missingEditorFX&&<p role="status">缺少有效汇率，请在「参考价格与汇率」中核对。</p>}
  <EnterpriseAccessFields {...access} organizations={organizations} checked={selectedAccess} setChecked={setSelectedAccess}/>
 </>;
 const cannotSubmit=blocked||drifted||missingText||!!invalidAddition||!list.data.canWrite||
  editor==="organizations"&&!!accessProblem&&selectedAccess.size>0||
  editor==="rotate"&&preset&&!presetWritable||editor==="disable"&&!connection?.enabled||
  (editor==="organizations"||editor==="link-price")&&(!detailModel||!canManageAccess);
 function priceAvailableAtSubmit(channel:PlatformChannelRow,model:string,priceID:string,opening:boolean,now:()=>number){
  const at=now();
  return !price.isError&&!accessProblem&&pricesFor(textPriceTarget(channel,model),at,!isResponsesModel(channel,model)&&!enterpriseBailian)
   .some(item=>item.id===priceID&&(!opening||hasExchangeRate(item.currency,at)));
 }
 const imageConfig=imageDefault.data?.result;
 const imageRevision=imageDefault.data?.revision;
 const {officialChannels:imageAccounts,imageChannels,imagePrices,pricesFor:pricesForImageChannel}=platformImageSettingsEntries(
  imageAccount?list.data.channels.filter(row=>row.connection.connectionId===imageAccount):list.data.channels,
  publishedPrices,imageEdit?.at??price.dataUpdatedAt,planningImages?"planning":grsaiImages?"grsai":"openai",
 );
 const publishedForAccount=imageConfig?.enabled&&(!imageAccount||imageConfig.connectionId===imageAccount)?imageConfig:undefined;
 const publishedImageModel=publishedForAccount?pricesForImageChannel(publishedForAccount.connectionId).find(p=>p.id===publishedForAccount.priceId)?.model:undefined;
 const canPublishImage=list.data.canWrite&&!price.isError&&!imageDefault.isError&&imagePrices.length>0;
 const draftImage=imageEdit?.operation==="publish"?imageEdit:undefined;
 const draftPrices=draftImage?pricesForImageChannel(draftImage.connectionId):[];
 const draftPrice=draftPrices.find(p=>p.id===draftImage?.priceId);
 const imageSubmitBlocked=blocked||!list.data.canWrite||imageDefault.isError||imageRevision!==imageEdit?.revision||
  !!draftImage&&(!canPublishImage||!draftPrice);
 function chooseImageChannel(connectionId:string,now:()=>number){
  if(!imageRevision||imageEdit&&imageEdit.revision!==imageRevision)return;
  const prices=pricesForImageChannel(connectionId);
  const priceId=publishedForAccount?.connectionId===connectionId
   ?prices.find(p=>p.id===publishedForAccount.priceId)?.id??""
   :prices.length===1?prices[0].id:"";
  setImageEdit({operation:"publish",revision:imageRevision,at:now(),connectionId,priceId});
 }
 function submitImage(form:HTMLFormElement,now:()=>number){
  if(!imageEdit||imageSubmitBlocked)return;
  const at=now();
  if(draftPrice&&(at<Date.parse(draftPrice.effectiveFrom)||at>=Date.parse(draftPrice.effectiveUntil))){
   setImageEdit({...imageEdit,at});
   return;
  }
  const imageSelection=imageEdit.operation==="disable"?{enabled:false}:{
   enabled:true,connectionId:imageEdit.connectionId,priceId:imageEdit.priceId,deadlineSeconds:Number(new FormData(form).get("timeout")),
  };
  void command.send(imageRoot+"/publish",imageRoot+"/receipts/",{expectedRevision:imageEdit.revision,default:imageSelection});
 }
 const canChooseGRSai=list.data.platformGRSaiImageRegistration||list.data.channels.some(entry=>accountImageServices(entry).includes("grsai"));
 const searchAccount={
  description:braveStatus.isPending?"正在读取搜索账号。":disabledSearch(braveStatus.error)?"当前环境尚未开通联网搜索。":braveStatus.isError?"暂时无法确认搜索账号。":braveStatus.data?.result.enabled&&braveStatus.data.result.keyPresent?"密钥已保存。可在此账号设置搜索的使用范围。":braveStatus.data?.result.keyPresent?"搜索账号已停用。":"尚未保存搜索密钥。",
  href:disabledSearch(braveStatus.error)?undefined:braveHref,
 };
 if(serviceSetup&&providerRoute&&(route?.step==="detail"||route?.step==="list")&&serviceSetup.id===connection?.connectionId&&providerImageServices.includes(serviceSetup.service)){
  return <div className={styles.stack}>
   <Button type="button" variant="ghost" onClick={()=>setServiceSetup(undefined)}>返回提供方账号</Button>
   <PlatformChannelConfiguration key={serviceSetup.id+":"+serviceSetup.service}
    imageAccount={serviceSetup.id} imageService={serviceSetup.service}
    imagePurpose={serviceSetup.service==="planning"?"planning":"generation"} scope={scope} member={member}
    organizations={organizations} onSaved={onSaved} disabled={disabled}/>
  </div>;
 }
 if((editor==="create"||inSetup)&&!imagePurpose)return !list.data.canWrite?<Card className={styles.panel}>
  <p role="alert">当前账号无法添加平台渠道。</p><Button variant="outline" onClick={backToProviderList}>返回渠道列表</Button>
 </Card>:<AddProvider
  selectedProvider={providerRoute?{template:route?.step==="setup"?route.template:undefined,set:template=>providerRoute.go(template?{step:"setup",template}:{step:"add"})}:undefined}
  options={{platform:true,grsaiText:list.data.grsaiResponsesRegistration,bailian:list.data.bailianResponsesRegistration,presets:list.data.presetRegistrationTemplates,setup:list.data.platformTextSetupTemplates,
   grsaiImage:list.data.platformGRSaiImageRegistration,searchHref:braveStatus.data&&!braveStatus.isError?braveHref:undefined}}
  feedback={commandFeedback} busy={command.busy} disabled={cannotSubmit||list.isFetching||!member}
  onSave={input=>{
   const allowed=list.data?.presetRegistrationTemplates?.find(item=>item.template===input.template);
   if(isPlatformTextSetupTemplate(input.template)){
    const baseUrl=canonicalSetupBase(input.template,input.baseUrl);
    if(list.data?.platformTextSetupTemplates?.includes(input.template)&&baseUrl)
     void command.send(root+"/create",root+"/create/receipts/",input,{template:input.template,baseUrl,name:input.name});
    return;
   }
   if(isPresetRegistrationTemplate(input.template)&&!allowed||input.template==="platform-grsai-product-image-v1"&&!list.data?.platformGRSaiImageRegistration)return;
   void command.send(root+"/create",root+"/create/receipts/",input,allowed?{...allowed,name:input.name}:undefined);
  }}
  onReselect={command.clearFeedback} onCancel={backToProviderList}/>;
 const priceWorkspace=workspace&&!imagePurpose&&textView==="models";
 const inlinePriceEditor=priceWorkspace&&!providerRoute&&addingPrice&&!!target;
 const modelTest=(name:string,hasPrice=false)=>{
  if(!id||!row||!connection?.registration)return null;
  const template=connection.registration.template;
  const fixed=template==="openai-mini-v1"&&name===openAIQueryModel;
  if(!textTests&&!fixed)return null;
  const unavailable=!list.data?.canWrite||!member?"当前账号没有测试权限。":!connection.enabled?"渠道已停用，请先启用。":
   !connection.keyPresent?"请先保存密钥。":textRegistrationOnlyNotice(template)??
   (textPreset&&!row.textProvider?"此账号暂未开放文字测试。":
   !textTests&&!hasPrice?"请先关联该型号的参考价。":list.isError?"未能读取账号，请刷新页面。":undefined);
  const props={scope,member,connectionId:id,revision:connection.revision,disabled:!!(blocked||disabled||list.isFetching||inlinePriceEditor),unavailable};
  const legacy=fixed&&<PlatformFixedMiniTest key={JSON.stringify([scope,member,id,connection.revision,connection.registration.revision,row.revision,unavailable])}
   {...props} historyOnly={textTests}/>;
  if(!textTests)return {direct:legacy};
  const origin=selectedModelOrigin(row,name);
  const budget=row.textProvider??(connection.provider==="bailian"?{currency:"CNY" as const,maxCostMicros:70000}:{currency:"USD" as const,maxCostMicros:10000});
  const terms=textPreset||enterpriseBailian||["bailian-responses-v1","platform-bailian-text-setup-v1","openai-mini-v1","openai-responses-v1"].includes(template)
   ?"测试会请模型回复 OK。"+testBudget(budget,connection.provider)
   :"此账号的接口尚未支持文字测试，检查条件不会发送测试消息。";
  const step={terms,verified:!!recovery.notice(row,name),unavailable:unavailable??(!origin?"账号或型号已变化，请刷新后核对登记。":undefined)};
  const automaticPriceOnly=!!enterpriseScope(row,name);
  const refreshModel=async()=>{
   const [channels,prices]=await Promise.all([list.refetch(),price.refetch()]);
   if(channels.error||prices.error)return false;
   const current=channels.data?.channels.find(c=>c.connection.connectionId===id);
   if(current)recovery.afterTest(current,name);
   return current&&selectedModelOrigin(current,name)?.testVersion!==origin?.testVersion?"advanced" as const:true;
  };
  if(row.textProvider&&member&&connection.enabled&&connection.keyPresent&&list.data?.canWrite&&origin){
   // Suppress the account's standalone diagnostic button while the model
   // capabilities supply the single action for all checks.
   return {direct:false,combined:{origin,step,automaticPriceOnly,refreshModel,legacy}};
  }
  const direct=<><PlatformTextTest key={JSON.stringify([scope,member,id,connection.revision,connection.registration.revision,name,unavailable])} {...props}
   onBusyChange={setTestingOrEditing} onVerified={async()=>!!await refreshModel()} model={name} modelVersion={origin?.testVersion??"NONE"}
   steps={[step]} automaticPriceOnly={automaticPriceOnly}/>{legacy}</>;
  return {direct};
 };
 function renderAbilities(model:string,body:ReactNode,heading?:ReactNode){
  const capabilities=row&&platformAbilities(row,model);
  const mediaOnly=category==="vision"||category==="generation"||category==="editing"||
   !!capabilities?.length&&!capabilities.includes("text");
  const notice=row&&!enterpriseScope(row,model)&&recovery.notice(row,model);
  const textDetail=<>{notice&&<p role="status">{notice}</p>}{body}{row&&<ModelPurposeEvidence channel={row} model={model}/>}</>;
  const unavailable=mediaOnly?<>{heading}<p className={styles.modelCard}>当前无法查看此型号的能力详情，请核对账号状态和权限。</p></>:<Fragment key="body">{textDetail}</Fragment>;
  const info=modelTest(model)?.combined;
  if(!info||!row?.textProvider||!connection||!id)return unavailable;
  return <ModelAbilities key={JSON.stringify([scope,member,id,connection.revision,connection.registration?.revision,model])}
   scope={scope} member={member} connectionId={id} owner="platform" revision={connection.revision} category={category}
   currency={row.textProvider.currency} maxCostMicros={row.textProvider.maxCostMicros} provider={connection.provider} model={model} modelVersion={info.origin.testVersion} heading={heading}
   textStep={info.step} onBusyChange={setTestingOrEditing} automaticPriceOnly={info.automaticPriceOnly} refreshModel={info.refreshModel}
   disabled={!!(blocked||disabled||list.isFetching||inlinePriceEditor)}
   renderAccess={selection=><EnterpriseAccessFields {...selection} organizations={organizations}/>}>{textDetail}{info.legacy}</ModelAbilities>;
 }
 const overviewTest=workspace&&detailModel?modelTest(detailModel.model,!!detailModel.priceId):null;
 const draftTest=textTests&&draftDetail&&modelTest(draftDetail.model)?.direct;
 const usageProbeAvailable=!!detailModel&&!!(openAIProbeModel(detailModel.model)||detailModel.model===bailianVerifiedTarget?.model&&list.data.bailianVerificationAvailable);
 const usageKey=detailModel&&id+":"+connection?.revision+":"+detailModel.model;
 const usageOpen=!!usageKey&&shownUsage===usageKey;
 const PlatformFrame=providerRoute||priceWorkspace?"section":Card;
 const canRegisterHere=!!row&&canRegisterTextModels(row);
 const canAddDraft=!!providerRoute&&!row?.registeredText&&!!row?.modelDraft?.availableModel;
 const canAddBailianDraft=!!providerRoute&&!!row?.bailianChatDrafts?.canRegister&&!!(row.textProvider||row.bailianChatDrafts.directoryAvailable)&&list.data.canWrite&&!!member&&!!connection?.enabled&&connection.keyPresent;
 const canAddModel=canAddBailianDraft||textWrite&&!!connection?.keyPresent&&(canAddDraft||canRegisterHere&&textModels.length<32);
 const registrationHint=row?.bailianChatDrafts?.canRegister&&!row.textProvider&&!row.bailianChatDrafts.directoryAvailable?"当前账号尚未开放百炼目录，暂时无法添加型号。":
  grsai?"当前渠道尚未开放型号目录，暂时无法添加型号。":preset||canAddModel?undefined:row?.modelDraft?.unavailable&&!row.registeredText?
  "暂时无法读取待核验型号，已有型号不受影响。":row?.registeredText?.unavailable?
  "暂时无法读取新增型号，已有型号不受影响。":!connection?.enabled?"此渠道已停用，暂不能添加型号。":
  !connection.keyPresent?"此渠道还没有保存服务密钥。":
  !textWrite?"当前账号没有添加型号的权限。":
  canRegisterHere?"此渠道已达到可登记的型号上限。":
  row?.modelDraft?.saved?undefined:"此渠道暂不支持添加其他文本型号。";
 const localRegistration=officialAdditional||canAddDraft;
 const directoryTarget=list.data.providerOperations?.directoryTarget;
 const canLoadModels=!!row&&!!connection&&!!(
  row.textProvider&&list.data.canWrite&&member&&connection.enabled&&connection.keyPresent||
  canAddBailianDraft&&row.bailianChatDrafts?.directoryAvailable||
  canAddModel&&canRegisterHere&&!!member&&scope.organizationId!=="platform-model-channel-owner"&&
   connection.organizationId==="platform-model-channel-owner"&&connection.registration?.organizationId===connection.organizationId&&
   connection.registration?.connectionId===id&&connection.provider==="openai"&&connection.channel==="openai-direct"&&
   connection.baseUrl==="https://api.openai.com/v1"&&connection.region==="global"&&
   connection.registration?.template==="openai-mini-v1"&&officialAdditional&&
   directoryTarget?.connectionId===id&&directoryTarget?.revision===connection.revision
 );
 // The pricing workspace opens the old Mini first; an extra model never links to that price.
 const providerPricingHref=providerRoute&&row&&id&&!responsesText&&listedTextModels(row).length>0?
  platformModelServicesPath+"?providerChannel="+encodeURIComponent(id):undefined;
 function closeModelRegistration(){
  setEditor(undefined);
  if(textView==="add")changeTextView("models");
  // A fixed channel loses the add button after its only model is added. Keep focus in the same list.
  if(providerRoute&&!canAddModel)requestAnimationFrame(()=>providerModelsHeading.current?.focus());
 }
 function accountSummary(entry:PlatformChannelRow["connection"]){
  return {id:entry.connectionId,label:channelLabel(entry),template:entry.registration?.template,endpoint:entry.baseUrl,
   enabled:entry.enabled,hasKey:entry.keyPresent};
 }
 function selectProviderAccount(connectionId:string){
  command.clearFeedback();setCreated(undefined);setSelected(connectionId);setAddingPrice(false);setAccountSelection(undefined);focusHeading.current=true;
  providerRoute?.go({step:"detail",connectionId});
 }
 return <><PlatformFrame className={providerRoute?providerStyles.page:priceWorkspace?platformStyles.page:styles.panel}>
  {providerRoute?((route?.step==="detail"&&row&&connection)||route?.step==="list"?
   null:
   <header className={providerStyles.header}><div><h1 ref={focusTitle} tabIndex={-1}>提供方模型</h1>
    <p>先选择平台账号，再添加型号。可在型号详情按能力测试、查看参考价和设置开放企业。</p></div>
    {list.data.canWrite&&<Button disabled={blocked||!member} onClick={openCreate}>添加平台渠道</Button>}
   </header>):
   <h2 className={priceWorkspace?"sr-only":undefined} ref={detailModel?undefined:focusTitle} tabIndex={-1}>{textView==="channels"&&!channelWorkspace?connection?.registration?.name??title:title}</h2>}
  {!imageEdit&&!editor&&commandFeedback}
  {imagePurpose?<div className={styles.stack}>
   {imageAccount&&<p>{imageAccounts[0]?<>所选服务账号：<strong>{channelLabel(imageAccounts[0].connection)}</strong></>:"所选账号不在此用途的配置范围。"}</p>}
   {imageAccount&&<p>{grsaiImages?"此处发布的是平台可选的手动生图服务。":"此处修改的是平台默认服务，不会给单家企业单独授权。"}</p>}
   {planningImages&&<p>用于判断商品原图可覆盖哪些场景，以及哪些场景需要补图。</p>}
   {!planningImages&&!imageAccount&&canChooseGRSai&&<label className={styles.field}>供应商
    <select value={imageProvider} disabled={blocked||!!editor||!!imageEdit}
     onChange={event=>setImageProvider(event.target.value==="grsai"?"grsai":"openai")}>
     <option value="openai">OpenAI</option><option value="grsai">GRSai</option>
    </select>
   </label>}
   <section className={styles.editorRecord} aria-label={imageChannelTitle}>
    <h3>{imageChannelTitle}</h3>
    <p>{imageChannels.length?"已有保存密钥的候选渠道；仍需核对适用参考价和服务配置。":"没有已保存密钥的适用渠道。请到提供方添加账号。"}</p>
    {grsaiImages&&<p>这里仅配置手动生图。专供自动补图的账号不能在此发布。</p>}
    {!imageAccount&&<Button variant="outline" asChild><Link prefetch={false} href={imageProviderHref??providerWorkspaceHref("platform",{step:"list"})}>前往提供方管理账号</Link></Button>}
    {imageAccount&&imageConfig?.enabled&&!publishedForAccount&&<p>当前发布项使用另一账号。本次发布才会切换平台配置。</p>}
    {(imageAccount||imagePricesHref)&&!price.isPending&&<Link href={imagePricesHref??platformModelPricesPath} prefetch={false}>维护适用参考价</Link>}
   </section>
   {!planningImages&&<section className={styles.editorRecord} aria-label="生图参考价">
    <h3>生图参考价</h3>
    {price.isError?<><p role="alert">暂时无法读取生图参考价。</p><Button variant="outline" onClick={()=>void price.refetch()}>重新读取生图参考价</Button></>
     :<p>{price.isPending?"正在读取生图参考价。":imagePrices.length>0?"已有适用的生图参考价。":"请先发布生图参考价，再设置默认模型。"}</p>}
    {onManageImagePrices&&!price.isPending&&<Button variant="outline" disabled={blocked} onClick={onManageImagePrices}>维护生图参考价</Button>}
   </section>}
   <section className={styles.editorRecord} aria-label={planningImages?"默认多图判断模型":grsaiImages?"可选生图模型":"默认生图模型"}>
    <h3>{planningImages?"默认多图判断模型":grsaiImages?"可选生图模型":"默认生图模型"}</h3>
    {imageDefault.isError?<><p role="alert">暂时无法读取模型配置。</p><Button variant="outline" onClick={()=>void imageDefault.refetch()}>重新读取默认模型</Button></>
     :publishedForAccount&&!publishedImageModel&&!price.isPending&&!price.isError?<p role="status">当前发布的渠道与参考价不再匹配，请重新选择。</p>
     :<p>{imageDefault.isPending?"正在读取模型配置。":planningImages?(publishedForAccount?"已发布配置，实际使用仍以企业资格及账户状态为准。":imagePrices.length?"尚未发布默认多图判断模型。":"请先在参考价格与汇率区发布适用的多图判断模型价目。"):publishedForAccount?(grsaiImages?"已发布 GRSai 可选模型，生成费用由发起企业的 AI 点余额结算。":"已发布默认模型，生成费用由发起企业的 AI 点余额结算。"):grsaiImages?"尚未发布 GRSai 可选模型。":"尚未发布默认模型。"}</p>}
    {publishedImageModel&&<p>当前发布型号：{publishedImageModel}</p>}
    {list.data.canWrite&&imageRevision&&<div className={styles.actions}>
     <Button disabled={blocked||!canPublishImage} onClick={()=>chooseImageChannel(publishedForAccount?.connectionId??(imageChannels.length===1?imageChannels[0].connectionId:""),Date.now)}>{planningImages?"设置多图判断模型":"设置生图模型"}</Button>
     {publishedForAccount&&<Button variant="outline" disabled={blocked||imageDefault.isError} onClick={()=>setImageEdit({operation:"disable",revision:imageRevision,at:Date.now()})}>{grsaiImages?"撤下 GRSai 模型":"撤下默认模型"}</Button>}
    </div>}
   </section>
  </div>:addingPrice&&target&&!inlinePriceEditor?null:textView==="models"?<>
   {!workspace&&<div className={styles.workspaceHeader}>
    <ModelSearch value={modelSearch} onChange={changeModelSearch}/>
    <div className={styles.actions}>
     <Button variant="outline" onClick={()=>changeTextView("channels")}>{list.data.canWrite?"管理渠道":"查看渠道"}</Button>
     {list.data.canWrite&&<Button disabled={blocked} onClick={()=>changeTextView("add")}>添加型号</Button>}
    </div>
   </div>}
   <div data-empty={workspace&&!textRows.length||undefined} className={workspace?platformStyles.grid:detailModel?styles.modelWorkspace:styles.form}>
    <div ref={modelList} tabIndex={-1} className={workspace?platformStyles.catalog:styles.modelList}>
     {workspace&&<><div className={platformStyles.line}><h2>{categoryLabel(category)} <small className={platformStyles.count}>{textRows.length}</small></h2>
      {list.data.canWrite&&addChannels.length>0&&<Button variant="ghost" size="sm" disabled={blocked||inlinePriceEditor} onClick={()=>changeTextView("add")}><Plus size={15} aria-hidden/>添加型号</Button>}</div>
      {textRows.length>0&&(inlinePriceEditor?<p>返回型号后可继续查找。</p>:<ModelSearch value={modelSearch} onChange={changeModelSearch}/>)}</>}
     {workspace&&textRows.length>0&&<Button className={platformStyles.accountPeek} disabled={inlinePriceEditor} variant="link" onClick={()=>changeTextView("channels")}>查看平台服务账号</Button>}
          {!visibleModels.length&&<p role="status">{textRows.length?"未找到匹配的型号或渠道。":!workspace?"还没有可显示的文字模型。请先添加服务账号，再从该账号添加型号。":
      allRows.length?"这个分类下还没有型号。":!list.data.canWrite?"目前没有向你展示的型号。":!list.data.channels.length?"添加平台账号后，就能在这里维护型号价格和企业开放范围。":
       addChannels.length?"为已有账号添加型号后，即可在这里配置价格。":"还没有可以定价的型号。请检查已保存账号的模型状态。"}</p>}
     {visibleModels.map(({channel,model})=>{
      const name=channelLabel(channel.connection);
      const status=listStatus(channel,model);
      return <button type="button" className={workspace?platformStyles.option:styles.modelItem} key={channel.connection.connectionId+":"+model.model}
       disabled={inlinePriceEditor} aria-label={model.model+" · "+name} aria-pressed={channel===row&&(detailModel??draftDetail)?.model===model.model}
       onClick={()=>{command.clearFeedback();openDetail(channel,model.model)}}>
       {workspace&&<ProviderMark template={channel.connection.registration?.template} size={24}/>}
       <span><strong>{model.model}</strong><small>{name}</small>
        {workspace&&category==="all"&&status!==abilityLabel(platformAbilities(channel,model.model))&&<small>{abilityLabel(platformAbilities(channel,model.model))}</small>}</span>
       {workspace?<span className={platformStyles.status} data-open={status.startsWith("已开放")}>{status}</span>:
        <span className={styles.modelState}>{status}<small>开放 {model.organizations.length} 家</small></span>}
      </button>;
     })}
     {workspace&&!textRows.length&&<Button asChild variant="outline"><Link href={withPlatformServiceType(providerWorkspaceHref("platform",{step:!list.data.channels.length&&list.data.canWrite?"add":"list"}),category)}
       prefetch={false}>{!list.data.channels.length&&list.data.canWrite?"先添加服务账号":"查看平台服务账号"}</Link></Button>}
     {workspace&&!detailModel&&<Link className={panel.link} href={platformModelPricesPath} prefetch={false}>参考价格与汇率</Link>}
    </div>
    {detailModel&&row&&connection&&target?<div className={workspace?platformStyles.detail:styles.form}>
   {workspace?<><button type="button" className={platformStyles.back} disabled={inlinePriceEditor}
    onClick={()=>{changeTextView("models");focusHeading.current=false;modelList.current?.focus()}}><ArrowLeft size={15} aria-hidden/>返回型号列表</button>
   <header className={platformStyles.heading}>
    <ProviderMark template={presetTemplate} size={30}/>
    <div><h2 ref={focusTitle} tabIndex={-1}>{detailModel.model}</h2>
    <p>{channelLabel(connection)} · {listStatus(row,detailModel)}</p></div>
    <Button variant="ghost" disabled={inlinePriceEditor} onClick={()=>changeTextView("channels",connection.connectionId)}>
     <Settings2 size={16} aria-hidden/>{overviewTest?"账号设置":"配置与测试"}</Button>
   </header></>:<>
   <h2 ref={focusTitle} tabIndex={-1}>{detailModel.model}</h2>
   <div className={styles.actions}>
    <Button variant="ghost" onClick={()=>changeTextView("models")}>返回型号列表</Button>
    <Button variant="ghost" onClick={()=>changeTextView("channels",connection.connectionId)}>{workspace?"配置与测试":"管理此渠道"}</Button>
   </div>
   <p>{channelLabel(connection)} · {!connection.enabled?"渠道已停用":connection.keyPresent?"服务密钥已保存":"尚未保存服务密钥"}</p>
   </>}
   {renderAbilities(detailModel.model,<>
   <section className={styles.modelCard} aria-label="型号参考价">
    <h3 className={styles.detailTitle}><Coins size={18} aria-hidden="true"/>模型价格
     {workspace&&<StatePill ready={!!linkedPrice&&!missingFX&&!price.isError}>{price.isError?"待确认":price.isPending?"读取中":!linkedPrice?"待配置":missingFX?"缺少汇率":"已关联"}</StatePill>}</h3>
    {detailPriceInfo&&<p>{detailPriceInfo}</p>}
    {price.isError?<><p role="alert">暂时无法读取参考价。</p><Button variant="outline" onClick={()=>void price.refetch()}>重新读取参考价</Button></>
     :<p>{price.isPending?"正在读取参考价":linkedPrice?
       `${linkedPrice.currency} / 百万计费单位 · 输入 ${formatCurrencyMicros(linkedPrice.rates.inputText)} · 输出 ${formatCurrencyMicros(linkedPrice.rates.outputText)}`:
       matchingPrices.length?"已有适用参考价，尚未关联":"缺少适用参考价"}</p>}
    {!!linkedPrice&&!price.isError&&(workspace?<details className={platformStyles.rowMore}>
     <summary>有效期与汇率</summary><p>有效至 {new Date(linkedPrice.effectiveUntil).toLocaleString("zh-CN",{timeZone:"Asia/Shanghai"})}（北京时间）</p>
     {missingFX&&<p>{linkedPrice.currency} 缺少有效汇率。<Link href={platformModelPricesPath} prefetch={false}>核对汇率</Link></p>}
    </details>:<><p>有效至 {new Date(linkedPrice.effectiveUntil).toLocaleString("zh-CN",{timeZone:"Asia/Shanghai"})}（北京时间）</p>
     {missingFX&&<p role="status">{linkedPrice.currency} 缺少有效汇率，请在「参考价格与汇率」中核对。</p>}</>)}
    {scopedPriceWrite&&!linkedPrice&&!detailModel.organizations.length&&!addingPrice&&<Button disabled={blocked}
     onClick={()=>matchingPrices.length?openEdit("link-price",row,Date.now,detailModel.model):setAddingPrice(true)}>
     {matchingPrices.length?"关联参考价":"补参考价"}
    </Button>}
    {!!detailModel.organizations.length&&!linkedPrice&&!price.isPending&&!price.isError&&<p>请到「参考价格与汇率」检查已关联价目。</p>}
    {workspace&&!inlinePriceEditor&&<p><Link className={panel.link} href={platformModelPricesPath} prefetch={false}>参考价格与汇率</Link></p>}
   </section>
   {overviewTest?.direct&&<section key="reply-test" className={styles.modelCard} aria-label="模型回复测试">{overviewTest.direct}</section>}
   {!enterpriseOrgs&&(detailResponses||workspace&&!overviewTest)&&<section className={styles.modelCard} aria-label="型号调用与用量">
    <h3 className={styles.detailTitle}><Activity size={18} aria-hidden="true"/>用量核对
     {workspace&&<StatePill ready={detailResponses&&(!evidenceMissing||!!row?.verifiedOpenAITextProbes?.includes(detailModel.model))}>{!detailResponses?"无独立核验":!evidenceMissing?"已核对":row?.verifiedOpenAITextProbes?.includes(detailModel.model)?"文字已核验":"待核对"}</StatePill>}</h3>
    <p>{workspace?(!detailResponses?"此型号没有独立用量核对入口。":evidenceMissing?"先核对调用和用量，再向企业开放。":"已核对；开放前还会检查企业资格。"):evidenceMissing?"尚未确认这个服务能否用于当前任务。":"已核对这个服务；开放前还会检查企业是否可以用于这项业务。"}</p>
    {usageProbeAvailable&&<>
     {workspace&&<Button type="button" variant="outline" aria-expanded={usageOpen} aria-controls={usageControls} disabled={inlinePriceEditor}
      onClick={()=>setShownUsage(usageOpen?undefined:usageKey)}>{usageOpen?"收起用量核对":"核对用量"}</Button>}
     <div id={usageControls} hidden={workspace&&!usageOpen} className={platformStyles.probeBody}>
      {openAIProbeModel(detailModel.model)&&renderOpenAITextProbe(detailModel.model)}
      {detailModel.model===bailianVerifiedTarget?.model&&list.data.bailianVerificationAvailable&&<BailianVerification key={id+":"+connection.revision}
       scope={scope} member={member} connectionId={connection.connectionId} revision={connection.revision}
       shortTaskAvailable={list.data.bailianShortTaskVerificationAvailable} canStart={canStartTextVerification&&!price.isError&&!!linkedPrice&&!missingFX}/>}
     </div>
    </>}
   </section>}
   <section className={styles.modelCard} aria-label="型号开放企业">
    <h3 className={styles.detailTitle}><Building2 size={18} aria-hidden="true"/>企业开放
     {workspace&&<StatePill ready={!!detailModel.organizations.length&&!accessProblem}>{detailModel.organizations.length?(accessProblem?"已设置向 ":"已向 ")+detailModel.organizations.length+" 家企业开放":"未开放"}</StatePill>}</h3>
    {!workspace&&<p>{detailModel.organizations.length?"已向 "+detailModel.organizations.length+" 家企业开放":"未开放"}</p>}
    {workspace&&!enterpriseOrgs&&<p>{detailModel.organizations.length?"仅已开放的企业可以选用。":price.isPending||price.isError?"参考价待确认。":!linkedPrice||evidenceMissing?"请先完成"+[!linkedPrice&&"参考价关联",evidenceMissing&&"用量核对"].filter(Boolean).join("和")+"。":missingFX?"请先补充有效汇率。":!connection.enabled?"渠道已停用。":"仅所选企业可以使用此型号。"}</p>}
    {!!detailModel.organizations.length&&(workspace?<details className={platformStyles.rowMore}><summary>查看已开放企业</summary>
     <p>{detailModel.organizations.map(org=>organizations.find(item=>item.id===org)?.name??"企业编号 "+org).join("、")}</p></details>:
     <p>{detailModel.organizations.map(org=>organizations.find(item=>item.id===org)?.name??"企业编号 "+org).join("、")}</p>)}
    {!workspace&&!detailModel.organizations.length&&!price.isPending&&!price.isError&&(!linkedPrice||evidenceMissing)&&<p>请先完成{[!linkedPrice&&"参考价关联",evidenceMissing&&"用量核对"].filter(Boolean).join("和")}。</p>}
    {enterpriseOrgs?enterpriseAccess(detailModel.model):textWrite&&<Button variant={workspace?"outline":"default"} disabled={blocked||inlinePriceEditor||(!detailModel.organizations.length&&(!linkedPrice||missingFX||evidenceMissing||price.isError))}
     onClick={()=>openEdit("organizations",row,Date.now,detailModel.model)}>
     {detailModel.organizations.length?"调整开放企业":"选择开放企业"}
    </Button>}
   </section>
   <CapabilityDetails workspace={workspace}>

    {!workspace&&<h3 className={styles.detailTitle}>能力配置</h3>}
    <p>{(detailResponses?"Responses":"Chat Completions")+" · 文本接口"}{workspace&&"；登记不代表已核验。"}</p>
    <p>{workspace?"专项能力需要单独核对。启用后，请检查企业的选用设置。":"目录只提供型号名称。专项能力需有当前渠道和型号的核验记录，启用后需要重新核对企业选用。"}</p>
    {detailResponses&&!isAdditionalTextModel(row,detailModel.model)&&([
     {profile:"product-planning",name:"商品规划",available:row.planningAvailable,configured:row.planningConfigured},
     {profile:"project-selling-points",name:"项目卖点规划与生成",available:row.sellingPointsAvailable,configured:row.sellingPointsConfigured},
    ]).map(({profile,name,available,configured})=>{
     const enabled=configured?.includes(detailModel.model),verified=available?.includes(detailModel.model);
     return <div key={profile} className={styles.actions}>
      <span>{name} · {enabled?"已配置":"未配置"} · {verified?"已有适用证明":"缺少有效证明"}</span>
      {!enabled&&verified&&textWrite&&<Button variant="outline" disabled={blocked||!connection.keyPresent}
       onClick={()=>void command.providerModel(connection.connectionId,connection.revision,row.revision,detailModel.model,profile,"configure")}>启用{name}</Button>}
     </div>
    })}
    {!overviewTest&&!openAIProbeModel(detailModel.model)&&!(detailModel.model===bailianVerifiedTarget?.model&&list.data.bailianVerificationAvailable)&&<p>当前型号没有可执行的主动测试。</p>}
   </CapabilityDetails>
   {inlinePriceEditor&&<div className={platformStyles.inlinePrice}>{renderTextPrice?.(target,refreshPrice,closePrice,channelLabel(connection))}</div>}
   </>)}
    </div>:draftDetail&&connection?<div className={workspace?platformStyles.detail:styles.form}>
     <h2 ref={focusTitle} tabIndex={-1}>{draftDetail.model}</h2>
     <p>{channelLabel(connection)} · {listStatus(row,draftDetail)}</p>
     {renderAbilities(draftDetail.model,<>
     {detailPriceInfo&&<p>{detailPriceInfo}</p>}
     {enterpriseBailian&&enterpriseAccess(draftDetail.model)}
     {textTests?draftTest&&<section key="reply-test" className={styles.modelCard} aria-label="模型回复测试">{draftTest}</section>:
      <p>当前账号的调用能力尚未核验。这个型号不参与企业选用，也不会调用模型。</p>}
     </>)}
    </div>:pinned?<p role="alert">该型号已不在当前渠道中，请重新选择。</p>
     :workspace&&visibleModels.length>0?<p role="status">{activeChannelId&&!modelSearch?"该渠道下没有可定价的型号，请从列表中选择。":"请选择要查看的型号。"}</p>:null}
   </div>
  </>:textView==="add"?<>
   <Button variant="ghost" onClick={()=>changeTextView("models")}>返回型号列表</Button>
   {addChannels.length===0&&<p>暂无可继续添加型号的渠道。请先检查或添加渠道。</p>}
   {addChannels.map(channel=><Button key={channel.connection.connectionId} variant="outline" disabled={blocked}
    onClick={()=>openTextModel(channel,Date.now)}>{channelLabel(channel.connection)}</Button>)}
   {workspace?<Button variant="outline" asChild><Link prefetch={false} href={withPlatformServiceType(providerWorkspaceHref("platform",{step:"list"}),category)}>管理渠道</Link></Button>:
     <Button variant="outline" onClick={()=>changeTextView("channels")}>管理渠道</Button>}
  </>:providerRoute&&route?.step==="list"?<>
   <PlatformProviderAccounts category={category} onCategoryChange={changePlatformCategory} headingRef={focusTitle} busy={blocked} addDisabled={!member} onSelect={selectProviderAccount}
    onAdd={list.data.canWrite?openCreate:undefined} searchAccount={searchAccount}
    channels={list.data.channels.map(channel=>{
     const entry=channel.connection;
     return {...accountSummary(entry),name:modelChannelLabel(entry.channel,entry.registration?.name),accessibleName:channelLabel(entry),
      channel:entry.channel,tail:shortChannelNumber(entry),models:accountDisplayTextModels(channel).map(({model})=>({name:model,abilities:platformAbilities(channel,model)})),
      imageService:accountImageServices(channel).length>0};
    })}/>
  </>:providerRoute&&row&&connection&&id?<>
   <PlatformAccountWorkspace category={category} onCategoryChange={changePlatformCategory} key={id+":"+connection.revision} onAccountList={backToProviderList}
    renderDirectTest={model=>modelTest(model.name,model.hasPrice)?.direct} textTests={textTests}
    renderEnterpriseAccess={enterpriseAccess} renderAbilities={renderAbilities}
    renderLocalModelCheck={(model,actions)=>{
     const origin=selectedModelOrigin(row,model.name);
     const responses=(officialText||officialAdditional)&&origin?.modelVersion&&connection.registration?
      {modelVersion:origin.modelVersion,registrationRevision:connection.registration.revision}:undefined;
     const unsupported=!list.data?.canWrite||!member?"当前账号没有维护平台型号的权限。":
      !responses&&!list.data.providerOperations?"此部署尚未提供本地配置检查。":
      !origin?"此型号没有对应当前账号版本的登记，请刷新后重新选择。":undefined;
     return <PlatformSelectedModelCheck key={JSON.stringify([scope,member,id,model.name,origin?.key,unsupported])}
      input={!unsupported&&origin?{scope,member,connectionId:id,revision:connection.revision,model:model.name,originKey:origin.key,responses}:undefined}
      unsupported={unsupported} draft={model.draftOnly} onRegister={actions.register} onReviewPrice={actions.reviewPrice}
      openAIResponses={!!(officialText||officialAdditional)}

      hasProbeEntry={actions.hasProbeEntry}/>;
    }}
    renderPreferences={name=>{
     const origin=preferenceOrigin(row,name);
     const unavailable=!list.data?.canWrite||!member?"当前账号没有维护平台型号的权限。":!connection.enabled?"渠道已停用；不能修改型号设置。":!connection.keyPresent?"此渠道没有保存密钥；不能修改型号设置。":
      !origin||!connection.registration?"此型号没有对应当前账号版本的独立登记记录，不能保存能力设置。":disabled?"当前平台设置暂不可修改。":undefined;
     if(unavailable||!origin||!connection.registration)return <PreferencesForm key={name} model={name} unavailable={unavailable}/>;
     const epoch={credentialRevision:connection.revision,registrationRevision:connection.registration.revision,generation:origin.generation??"fixed-mini-v1"};
     return <PlatformModelPreferencesEditor disabled={recovery.busy} onEditingChange={setEditingPreferences} key={JSON.stringify([id,scope,member,name,origin.source,epoch])} scope={scope} member={member} model={name} connectionId={id} source={origin.source} epoch={epoch}/>;
    }} channels={list.data.channels.map(item=>accountSummary(item.connection))}
    current={accountSummary(connection)} detail={route?.step==="detail"} busy={blocked} headingRef={focusTitle}
    firstUse={created===id||route?.step==="detail"&&route.onboarding?{directoryAvailable:canLoadModels}:undefined}
    selectedModel={selectedAccountModel?.model} renderPrice={renderAccountPrice}
    onSelectModel={model=>{setAddingPrice(false);setAccountSelection({connectionId:id,credentialRevision:connection.revision,model})}}
    onSwitch={selectProviderAccount}
    models={imageOnly?[]:accountDisplayTextModels(row).map(item=>({name:item.model,abilities:platformAbilities(row,item.model),bailianDraft:item.bailianDraft,
     status:textTests?listStatus(row,item):undefined,byAbility:textTests&&separateAbilitySummary(row),
     accountVersionChanged:item.bailianDraft&&item.credentialRevision!==connection.revision,
     verified:!!row.verifiedTextModels?.includes(item.model),textProbeVerified:!!row.verifiedOpenAITextProbes?.includes(item.model),
     hasPrice:!!item.priceId,count:item.organizations.length,draftOnly:item.draftOnly,verify:isResponsesModel(row,item.model)}))}
    canVerify={responsesText} canConfigure={bailianText&&!!list.data.bailianVerificationAvailable} renderTextProbe={name=>renderOpenAITextProbe(name,true)} renderOrdinaryChatProbe={renderOrdinaryChatProbe}
    renderTestStatus={name=>{
     if(disabled||list.isError)return "暂时无法确认当前测试权限。";
     if(list.isFetching)return "正在核对当前测试权限…";
     if(!list.data?.canWrite||!member)return "当前账号没有查看测试状态的权限。";

     const responses=renderOpenAITextProbe(name,true,true),ordinary=renderOrdinaryChatProbe(name,true);
     return responses||ordinary?<>{responses}{ordinary}</>:null;
    }}
    onConfigure={textWrite&&!preset&&!imageOnly?model=>isResponsesModel(row,model)?openTextModel(row,Date.now,model):openEdit("publish",row,Date.now):undefined}
    onAdd={canAddModel&&!imageOnly?()=>openTextModel(row,Date.now):undefined}
    onCompleteRegistration={canAddModel&&canRegisterHere?name=>openTextModel(row,Date.now,"",name):undefined}
    addHint={registrationHint} listHeading={providerModelsHeading} priceHref={providerPricingHref}
    directory={row.textProvider||canAddBailianDraft&&row.bailianChatDrafts?.directoryAvailable?<Button type="button" disabled={blocked||!canLoadModels} onClick={()=>openTextModel(row,Date.now)}>获取模型列表</Button>:<ProviderTools compact platform mode="platform-toolbar" scope={scope} member={member} connection={connection}
     directoryInRegistration={row.bailianChatDrafts?.directoryAvailable} operations={list.data.providerOperations} registered={directoryEnrollment} disabled={blocked} localRegistration={localRegistration}
     onChooseModel={canAddModel&&officialAdditional?name=>openTextModel(row,Date.now,"",name):undefined}/>}
    accountManagement={{canWrite:!!(list.data.canWrite&&member),
     nameEditor:list.data.platformAccountNameAvailable&&list.data.canWrite&&member&&connection.registration?{
      scope,member,registration:connection.registration,refresh:async()=>{const latest=await list.refetch();if(latest.error)throw latest.error},
     }:undefined,
     onRotate:list.data.canWrite&&member&&(!preset||presetWritable)?()=>openEdit("rotate",row,Date.now):undefined,
     onDisable:list.data.canWrite&&member&&connection.enabled?()=>openEdit("disable",row,Date.now):undefined}}
    toolbarCheck={<ProviderTools compact platform mode="toolbar-check" scope={scope} member={member} connection={connection}
     operations={list.data.providerOperations} registered={directoryEnrollment} disabled={blocked}/>}
    accountCheck={<ProviderTools compact platform mode="account-check" scope={scope} member={member} connection={connection}
     operations={list.data.providerOperations} registered={directoryEnrollment} disabled={blocked}/>}
    verificationModel={bailianVerifiedTarget?.model} verification={bailianVerifiedTarget&&list.data.bailianVerificationAvailable&&<BailianVerification
     key={id+":"+connection.revision} scope={scope} member={member} connectionId={id} revision={connection.revision}
     shortTaskAvailable={list.data.bailianShortTaskVerificationAvailable} canStart={canStartTextVerification&&!price.isError&&pricesFor(textPriceTarget(row,bailianVerifiedTarget.model),readTime).some(price=>price.id===bailianVerifiedTarget.priceId&&hasExchangeRate(price.currency,readTime))}/>}
    storageOnly={!row.textProvider&&(preset||!accountText)} setup={setup} imageOnly={imageOnly}
    bailianDrafts={row.bailianChatDrafts?{available:canAddBailianDraft,unavailable:!!row.bailianChatDrafts.unavailable,directoryAvailable:row.bailianChatDrafts.directoryAvailable}:undefined}
    services={providerImageServices.length>0&&<div className={platformStyles.serviceStrip}>
     <header><h2>图片服务</h2>
      <p>{!connection.enabled||!connection.keyPresent?"请先核对账号密钥。":imageOnly?"平台可选服务，只用于手动生图。":
       providerImageServices.includes("openai")?"这里设置平台默认服务。要按企业开放图片生成或编辑，请在上方型号详情中分别测试和设置。":"设置平台默认，不按企业授权。"}</p>
     </header>{providerImageServices.map(service=><Button type="button" key={service} variant="outline"
      disabled={blocked||!connection.enabled||!connection.keyPresent} onClick={()=>setServiceSetup({id,service})}>配置{platformImageServiceLabel[service]}</Button>)}
    </div>}/>
  </>:<div className={channelWorkspace&&!providerRoute?styles.prototypePlatformGrid:styles.form}>
   {channelWorkspace&&!providerRoute&&initialTextView==="models"&&<Button variant="ghost" onClick={()=>changeTextView("models")}>返回型号列表</Button>}
   {channelWorkspace&&(!providerRoute||!row)&&<div className={styles.prototypePlatformList}>
    {!providerRoute&&<strong>服务提供方</strong>}
    {(route?.step==="unavailable"||route?.step==="detail"&&!row)&&<p role="status">这个渠道不在当前范围，请重新选择。</p>}
    {!providerRoute&&list.data.canWrite&&(workspace?<Button asChild variant="outline">
     <Link href={providerWorkspaceHref("platform",{step:"list"})} prefetch={false}>到提供方管理账号</Link>
    </Button>:<Button variant="outline" disabled={blocked||!member} onClick={openCreate}>添加平台渠道</Button>)}
    {list.data.channels.map(({connection:entry})=>
     <button type="button" className={styles.modelItem} key={entry.connectionId} aria-pressed={entry.connectionId===activeChannel}
      onClick={()=>{command.clearFeedback();setCreated(undefined);setSelected(entry.connectionId);focusHeading.current=true;
       providerRoute?.go({step:"detail",connectionId:entry.connectionId})}}>
      <strong>{channelLabel(entry)}</strong><small>{!entry.enabled?"已停用":entry.keyPresent?"密钥已保存":"尚未保存密钥"}</small>
     </button>)}
    {!list.data.channels.length&&<p role="status">暂无平台模型渠道。</p>}
   </div>}
   {row&&connection&&id?<div className={channelWorkspace?styles.providerDetail:styles.stack}>
   {channelWorkspace&&(created===id||route?.step==="detail"&&route.onboarding&&connection.keyPresent)&&<ProviderSteps step={3} storageOnly={preset}/>}
   {channelWorkspace&&!providerRoute&&<h3 ref={focusTitle} tabIndex={-1}>{channelLabel(connection)}</h3>}
   <p>{preset?presetProviderName(presetTemplate):bailianText?"阿里云百炼文本":officialText?"OpenAI 官方文本":grsai?"GRSai 文本":connection.channel==="openai-direct"?"OpenAI 官方":"OpenAI-compatible"} · {!connection.enabled?"已停用":connection.keyPresent?"密钥已保存":"尚未保存密钥"}</p>
   <ProviderTools platform scope={scope} member={member} connection={connection} operations={list.data.providerOperations}
    registered={directoryEnrollment} disabled={blocked}/>
   {setup&&!providerRoute&&<div className={styles.editorRecord}><strong>服务地址</strong><p>{connection.baseUrl}</p></div>}
   {preset?<section aria-label="模型状态">
    <p>{enterpriseBailian||textPreset?textRegistrationOnlyNotice(presetTemplate)??"在型号列表中选择已添加的型号，测试通过并自动关联参考价后可设置开放企业。":
     setup?"此渠道只保存密钥，不能添加、测试或使用模型。":"模型尚未核验，暂不能选用或向企业开放。"}</p>
   </section>:responsesText?<section aria-label="文本型号">
    {textModels.length===0&&<p>尚未添加文本型号。</p>}
    {textModels.map(item=><div className={styles.history} key={item.model}>
     <strong>{item.model}</strong>
     {row.verifiedOpenAITextProbes?.includes(item.model)&&!row.verifiedTextModels?.includes(item.model)?<p>文字已核验 · 业务尚未开放</p>:
      (!bailianText||!list.data?.bailianVerificationAvailable)&&!row.verifiedTextModels?.includes(item.model)?<p>待核对调用和用量</p>:
      <p>{item.organizations.length>0?"已向 "+item.organizations.length+" 家企业开放":item.priceId?"未开放":"待关联参考价"}</p>}
     {openAIProbeModel(item.model)&&<Button variant="outline" disabled={blocked} onClick={()=>openDetail(row,item.model)}>查看 {item.model} 的核验与用量</Button>}
     {list.data.canWrite&&<Button variant="outline" disabled={blocked||!connection.enabled} onClick={()=>openTextModel(row,Date.now,item.model)}>设置 {item.model}</Button>}
     {item.model===bailianVerifiedTarget?.model&&list.data?.bailianVerificationAvailable&&<BailianVerification
      key={id+":"+connection.revision} scope={scope} member={member} connectionId={id} revision={connection.revision}
      shortTaskAvailable={list.data.bailianShortTaskVerificationAvailable} canStart={canStartTextVerification&&!price.isError&&pricesFor(textPriceTarget(row,item.model),readTime).some(price=>price.id===item.priceId&&hasExchangeRate(price.currency,readTime))}/>}
    </div>)}
   </section>:null}
   {!preset&&!responsesText&&!imageOnly&&<p>支持型号 gpt-5.4-mini-2026-03-17 · 已向 {row.publication?.organizations.length??0} 家企业开放</p>}
   <div className={styles.actions}>
    {!channelWorkspace&&<Button variant="outline" onClick={()=>setSelected(undefined)}>返回渠道列表</Button>}
    {list.data.canWrite&&<>
     {(!preset||textPreset)&&canRegisterHere&&<Button disabled={blocked||!canAddModel} onClick={()=>openTextModel(row,Date.now)}>添加型号</Button>}
     {!preset&&!responsesText&&<Button disabled={blocked||!connection.enabled} onClick={()=>openEdit("publish",row,Date.now)}>设置开放企业与价目</Button>}
     {workspace?<Button asChild variant="outline"><Link href={withPlatformServiceType(providerWorkspaceHref("platform",{step:"detail",connectionId:id}),category)} prefetch={false}>管理此账号</Link></Button>:<>
      {(!preset||presetWritable)&&<Button variant="outline" disabled={command.blocked} onClick={()=>openEdit("rotate",row,Date.now)}>{connection.enabled?"更换服务密钥":"重新填写密钥"}</Button>}
      {connection.enabled&&<Button variant="outline" disabled={command.blocked} onClick={()=>openEdit("disable",row,Date.now)}>停用渠道</Button>}
     </>}
    </>}
   </div>
  </div>:channelWorkspace?null:<>
    <Button variant="ghost" onClick={()=>changeTextView("models")}>返回型号列表</Button>
    {list.data.canWrite&&<Button disabled={blocked||!member} onClick={openCreate}>添加平台渠道</Button>}
    {list.data.channels.length===0&&<p>暂无平台渠道。</p>}
    {list.data.channels.map(({connection,publication})=><div className={styles.history} key={connection.connectionId}>
     <Button variant="outline" onClick={()=>setSelected(connection.connectionId)}>{channelLabel(connection)}</Button>
     <p>{!connection.enabled?"已停用":(isPresetRegistrationTemplate(connection.registration?.template)||isPlatformTextSetupTemplate(connection.registration?.template))?"模型尚未核验":(publication?.organizations.length||publication?.textModels?.some(item=>item.organizations.length>0))?"已开放":"待发布"}</p>
    </div>)}
  </>}
  </div>}
  {imageEdit&&<AccountDialog title={imageEdit.operation==="publish"?(planningImages?"设置多图判断模型":"设置商品生图模型"):grsaiImages?"撤下 GRSai 可选模型":"撤下商品生图默认模型"} onClose={()=>setImageEdit(undefined)}>
   <form className={styles.form} onSubmit={event=>{event.preventDefault();submitImage(event.currentTarget,Date.now)}}>
    {imageEdit.operation==="publish"?<>
     <p>{planningImages?"所有有权操作商品的企业共用，按发起企业实际用量扣点。":"所有有效企业可使用该模型，确认生成后按所属企业的点数扣费。"}</p>
     <label className={styles.field}>{planningImages?"平台多图判断渠道":grsaiImages?"平台 GRSai 图片渠道":"OpenAI 官方渠道"}<select name="connection" required value={imageEdit.connectionId} onChange={e=>chooseImageChannel(e.target.value,Date.now)}>
      <option value="">请选择渠道</option>{imageChannels.map(channel=><option key={channel.connectionId} value={channel.connectionId}>{channel.registration?.name}</option>)}
     </select></label>
     <label className={styles.field}>适用参考价<select name="price" required disabled={!draftPrices.length} value={draftPrice?.id??""} onChange={e=>setImageEdit({...imageEdit,priceId:e.target.value})}>
      <option value="">请选择参考价</option>{draftPrices.map(row=><option key={row.id} value={row.id}>{row.id} · {row.currency}</option>)}
     </select></label>
     <label className={styles.field}>{planningImages?"多图判断最长等待时间（秒）":"每张图最长等待时间（秒）"}<input type="number" name="timeout" required min="1" max={planningImages?120:300} defaultValue={publishedForAccount?.deadlineSeconds??(planningImages?40:undefined)}/></label>
     {imageChannels.length===0&&<p>请先保存可用的{imageChannelTitle}。</p>}
     {imageEdit.connectionId&&!draftPrices.length&&<p role="status">此渠道没有适用的参考价，请切换渠道或维护参考价。</p>}
    </>:<p>撤下后，各企业将无法使用这个模型提交新任务，原任务仍可查看。</p>}
    {imageRevision!==imageEdit.revision&&<p role="status">配置已更新，请关闭后重新读取。</p>}
    {commandFeedback}
    <Button disabled={imageSubmitBlocked} type="submit">{imageEdit.operation==="publish"?(grsaiImages?"发布 GRSai 可选模型":"发布默认模型"):"确认撤下"}</Button>
   </form>
  </AccountDialog>}
  {editor==="text-model"&&!opened?.model&&row&&connection&&id?<AccountDialog title={opened?.directoryOnly?"型号与参考价":opened?.bailianDraft?"添加百炼型号":opened?.draftOption?"添加 OpenAI 型号":row.textProvider?"添加型号":"添加文本型号"} onClose={closeModelRegistration}>
   {commandFeedback}
   {drifted&&<p role="status">渠道已更新，请在型号列表中查看最新配置。</p>}
   {opened?.directoryOnly?<><p>当前账号只能查看目录，暂不能新增型号。</p>
    {row.textProvider&&canLoadModels&&!drifted&&<PlatformTextDirectoryPicker key={JSON.stringify([scope,member,id,connection.revision])}
     scope={scope} member={member} connectionId={id} revision={connection.revision} disabled={blocked}
     paged={presetTemplate==="platform-bailian-text-setup-v1"} openAI={presetTemplate==="openai-mini-v1"} selected={new Set()}
     registered={accountDisplayTextModels(row).map(item=>({name:item.model,state:"已登记"}))}
     consumeDirectoryRequest={registrationStart.loadDirectory&&!blocked?()=>setRegistrationStart({}):undefined}/>}
   </>:<DraftRegistration key={JSON.stringify([id,connection.revision,scope.userId,scope.organizationId,member,row.textProvider,list.data.providerOperations,row.bailianChatDrafts?.directoryAvailable])}
    connection={connection} revision={opened?.draftOption?.revision??opened?.revision??row.revision}
    existing={opened?.bailianDraft?(row.bailianChatDrafts?.models.map(model=>model.model)??[]):
     opened?.draftOption?(row.modelDraft?.saved?[row.modelDraft.saved.model]:[]):textModels.map(model=>model.model)}
    availableModel={opened?.draftOption?.model} dynamic={!!opened?.bailianDraft||!!opened?.registeredText}
    bailianDraft={opened?.bailianDraft} initialModel={registrationStart.model}
    consumeDirectoryRequest={registrationStart.loadDirectory&&canLoadModels&&!blocked&&!drifted?()=>setRegistrationStart({}):undefined}
    textDirectory={row.textProvider?{scope,member,registered:accountDisplayTextModels(row).map(item=>({name:item.model,state:"已登记"}))}:undefined}
    bailianDirectory={opened?.bailianDraft&&row.bailianChatDrafts?.directoryAvailable?{scope,member}:undefined}
    reservedModel={opened?.registeredText&&!textPreset?openAIQueryModel:undefined}
    directory={canRegisterHere&&!opened?.bailianDraft?{scope,member,operations:list.data.providerOperations,
     registered:listedTextModels(row).map(item=>directoryEnrollment.find(entry=>entry.name===item.model)??{name:item.model,state:"已登记"})}:undefined}
    disabled={blocked||drifted||!(opened?.bailianDraft?canAddBailianDraft:textWrite)||!connection.keyPresent||
     !opened?.bailianDraft&&!opened?.draftOption&&!canRegisterHere||
     !!opened?.draftOption&&opened.draftOption.model!==row.modelDraft?.availableModel}
    register={(model,revision)=>command.providerModel(id,connection.revision,revision,model,
     opened?.bailianDraft?bailianPlainChatDraftProfile:opened?.registeredText?textPreset?presetTextProtocol:"openai-responses-v1":
     opened?.draftOption?officialOpenAIModelDraftProfile:connection.registration!.template,"register",opened?.registeredText)}
    refresh={async added=>{
     const channels=await list.refetch();if(channels.error)throw channels.error;await onSaved();
     const latest=channels.data?.channels.find(item=>item.connection.connectionId===id);
     if(providerRoute&&added&&latest&&latest.connection.revision===connection.revision&&accountDisplayTextModels(latest).some(item=>item.model===added)){
      setAccountSelection({connectionId:id,credentialRevision:connection.revision,model:added});
     }
     if(textView==="add"&&added&&latest&&listedTextModels(latest).some(item=>item.model===added)){
      setEditor(undefined);setModelSearch("");openDetail(latest,added);
     }
    }}
    close={closeModelRegistration}/>}
  </AccountDialog>:editor&&editor!=="create"&&<AccountDialog title={{publish:"设置开放企业与价目",
    "text-model":editingText?"设置文本型号":"添加文本型号","link-price":"关联参考价",organizations:"确认开放范围",rotate:connection&&!connection.enabled?"重新启用账号":"保存新密钥",disable:"停用平台渠道"}[editor]} onClose={()=>setEditor(undefined)}>
   <form className={styles.form} onSubmit={event=>{
    event.preventDefault();
    if(cannotSubmit)return;
    const form=event.currentTarget,data=new FormData(form);
    const keyInput=form.elements.namedItem("apiKey") as HTMLInputElement|null;
    const apiKey=keyInput?.value;
    if(id&&connection&&row&&opened) {
     if(editor==="link-price"||editor==="organizations"||editor==="text-model"||editor==="publish") {
      const model=editor==="text-model"?textModelName.trim():editor==="publish"?openAIQueryModel:detailModel?.model;
      if(!model||!canManageAccess)return;
      const selectedOrganizations=editor==="link-price"?(detailModel?.organizations??[]):[...selectedAccess];
      const retainedPrice=editor==="publish"&&!selectedOrganizations.length?row.publication?.priceId:"";
      const selectedPrice=editor==="organizations"?detailModel?.priceId:String(data.get("price")||retainedPrice||"");
      if(selectedPrice===undefined)return;
      if((editor==="link-price"||selectedOrganizations.length>0)&&!priceAvailableAtSubmit(row,model,selectedPrice,!!selectedOrganizations.length,Date.now)){
       setPriceUnavailable(true);
       void price.refetch();
       return;
      }
      setPriceUnavailable(false);
      saveDetails(row,model,selectedPrice,selectedOrganizations,opened.revision,opened.credentialRevision);
     }
     else if(editor==="rotate"||editor==="disable")void command.send(root+"/"+id+"/credentials",root+"/"+id+"/credentials/receipts/",{expectedRevision:opened.credentialRevision,action:editor==="rotate"?"set-key":"disable",apiKey});
    }
    if(keyInput)keyInput.value="";
   }}>
    {editor==="rotate"&&<>
     {connection&&<p>{channelLabel(connection)} · {connection.enabled?"更换服务密钥":"保存密钥后重新启用此账号"}</p>}
     {row?.textProvider?<p>保存后会自动读取新密钥对应的型号目录和公开参考价，不会自动测试或向企业开放。</p>:
      row?.bailianChatDrafts?.directoryAvailable&&<p>换密钥后，原来的百炼目录读取授权不会自动沿用。</p>}
     <label className={styles.field}>服务密钥<input key={editor} name="apiKey" required type="password" autoComplete="new-password" maxLength={4096}/></label>
    </>}
    {editor==="publish"&&<>
     <p>型号 {openAIQueryModel} · {connection&&channelLabel(connection)}</p>
     <label className={styles.field}>适用参考价<select name="price" value={editorPriceID} onChange={event=>setEditorPriceID(event.target.value)}>
      <option value="">请选择参考价</option>
      {channelPrices.map(item=><option value={item.id} key={item.id}>{item.id} · {item.currency} · 输入 {formatCurrencyMicros(item.rates.inputText)}／输出 {formatCurrencyMicros(item.rates.outputText)}</option>)}
     </select></label>
     {channelPrices.length===0&&<p>还没有适用的参考价。{providerRoute&&scopedPriceWrite&&renderTextPrice?<Button type="button" variant="link" disabled={blocked||drifted} onClick={()=>addAccountPrice(openAIQueryModel)}>补充参考价</Button>:providerPricingHref?<Link prefetch={false} className={panel.link} href={providerPricingHref}>补充参考价</Link>:"请先在参考价格与汇率区发布适用价目。"}</p>}
     {accessFields}
     <p>取消勾选并保存会停止向对应企业开放。</p>
    </>}
    {editor==="text-model"&&<>
     {connection&&<p>渠道 {channelLabel(connection)}</p>}
     {editingText&&<p>型号 {textModelName}</p>}
     {textView!=="add"&&<><label className={styles.field}>适用参考价<select key={textModelName} name="price" value={editorPriceID} onChange={event=>setEditorPriceID(event.target.value)}>
      <option value="">尚未关联</option>
      {editingText?.priceId&&!textModelPrices.some(item=>item.id===editingText.priceId)&&
       <option value={editingText.priceId}>{editingText.priceId}（当前不可用）</option>}
      {textModelPrices.map(item=><option value={item.id} key={item.id}>{item.id} · {item.currency} · 输入 {formatCurrencyMicros(item.rates.inputText)}／输出 {formatCurrencyMicros(item.rates.outputText)}</option>)}
     </select></label>
     {textModelPrices.length===0&&<p>还没有适用的参考价。{
      providerRoute&&editingText&&scopedPriceWrite&&renderTextPrice?<Button type="button" variant="link" disabled={blocked||drifted} onClick={()=>addAccountPrice(textModelName)}>补充参考价</Button>:
       providerRoute&&!renderTextPrice?"请在型号列表中选择该型号，补充参考价。":"可先保存型号，之后在参考价格与汇率区补齐价目。"}</p>}
     {changesProbeVersion&&<p role="status">修改关联的参考价后，不再沿用上次连接测试，也不会自动重测。</p>}
     {!row?.verifiedTextModels?.includes(textModelName)&&<p>缺少适用的调用和用途核验。可先保存价格或撤回开放，暂不能新增企业。</p>}
     {accessFields}
     <p>参考价用于按实际用量结算企业点数，不是服务商账单。取消勾选并保存即可收回权限。</p></>}
    </>}
    {editor==="link-price"&&detailModel&&<>
     <p>型号 {detailModel.model} · {connection&&channelLabel(connection)}</p>
     <label className={styles.field}>适用参考价<select name="price" required defaultValue={matchingPrices.length===1?matchingPrices[0].id:""}>
      <option value="">请选择参考价</option>{matchingPrices.map(item=><option value={item.id} key={item.id}>
       {item.currency} · 输入 {formatCurrencyMicros(item.rates.inputText)}／输出 {formatCurrencyMicros(item.rates.outputText)} · {item.effectiveFrom}
      </option>)}
     </select></label>
    </>}
    {editor==="organizations"&&detailModel&&<>
     <p>限定 {detailModel.model} · {connection&&channelLabel(connection)} 的开放范围。企业仅能在符合条件的业务中选用。取消勾选并保存会收回相应企业的访问。</p>
     {(!linkedPrice||missingFX||price.isError||accessProblem)&&<p role="status">{accessProblem??"参考价或汇率暂不可用。"}当前只能撤下全部开放范围。</p>}
     {accessFields}
    </>}
    {editor==="disable"&&<p>停用后，此账号不能用于新的任务，已登记的型号和原设置会保留。{organizationCount>0?"当前向 "+organizationCount+" 家企业开放，已选用的企业需要切换。":""}</p>}
    {commandFeedback}
    <div className={styles.actions}>
     <Button type="button" variant="outline" onClick={()=>setEditor(undefined)}>取消</Button>
     {missingText&&<p role="alert">该型号已不在当前渠道中，请重新选择。</p>}
     {priceUnavailable&&<p role="alert">参考价或汇率暂不可用，请核对价格与汇率或调整开放范围。</p>}
     {drifted&&<p role="alert">此渠道已有更新，请关闭后重新打开。</p>}
     {invalidAddition&&<p role="alert">开放条件已变化，请取消不符合条件的新增企业后再保存。</p>}
     <Button type="submit" disabled={cannotSubmit}>{editor==="disable"?"确认停用":editor==="publish"||editor==="organizations"?
      "保存开放范围":editor==="link-price"?"确认关联参考价":"保存"}</Button>
    </div>
   </form>
  </AccountDialog>}
 </PlatformFrame>
 {!inlinePriceEditor&&renderTextPrice?.(addingPrice?target:null,refreshPrice,closePrice,connection&&channelLabel(connection))}
 </>;
}
