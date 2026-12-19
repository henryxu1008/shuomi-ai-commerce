"use client";

import {useEffect,useId,useRef,useState,type ReactNode} from "react";
import Link from "next/link";
import {platformModelPricesPath,platformModelServicesPath,withPlatformServiceType,type PlatformServiceType} from "@/lib/contracts/model-services-navigation";
import {platformProviderHref,type ProviderWorkspaceLocation} from "@/lib/contracts/provider-workspace-navigation";
import {grsaiChinaImageURL} from "@/lib/contracts/managed-model-channels";
import {platformImageSettingsEntries,platformImageServiceLabel,platformProviderImageServices,type PlatformImageService} from "./platform-image-settings-entries";
import {disabledSearch,usePlatformSearchCredential} from "./search-service-settings";
import {Activity,Building2,ChevronDown,Coins,Search} from "lucide-react";
import {useQuery} from "@tanstack/react-query";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {modelRouteRequest,ModelRouteError,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {currentRegisteredChat,matchesRegisteredChatSelection,registeredChatProfile,registeredChatReceipt,registeredChatSelection,platformPublishReceipt,platformRegisteredTextSettingsIntent,matchesPlatformRegisteredTextSettings,currentModelPurposes,modelPurposeConfirmation,modelPurposeReceipt,currentImagePurposeChoices,currentPlatformProductImageDefault,currentTextChoice,platformChannelList,selectionEndpoint,
 storeRouteChoiceApprovalPath,currentStoreRouteChoiceApproval,purposeApprovalConfirmation,storeRouteChoiceApprovalReceipt,
 matchesStoreRouteChoiceApprovalReceipt,acquisitionTitleApprovalPath,currentAcquisitionTitleApproval,acquisitionTitleApprovalReceipt,
 matchesAcquisitionTitleApprovalReceipt} from "@/lib/contracts/platform-model-channels";
import {openAIQueryModel} from "@/lib/contracts/channel-credentials";
import {formatCurrencyMicros,modelChannelLabel,routeCurrent,type ModelOption,type PriceInput} from "@/lib/contracts/model-route-pricing";
import {useResourcePending} from "../resources/resource-pending";
import {AccountDialog} from "./account-dialog";
import {DraftRegistration,ProviderTools,type RegistrationOutcome} from "./provider-models";
import {CommonModelProviders} from "./common-model-providers";
import {BailianVerification} from "./bailian-verification";
import {PlatformOpenAITextProbe} from "./platform-openai-text-probe";
import styles from "./model-route-pricing.module.css";
import {currentExchangeRate,pricePeriod} from "./model-price-period";

const intentSchema=z.strictObject({
 modelChoice:modelPurposeConfirmation.optional(),
 registeredTextSettings:platformRegisteredTextSettingsIntent.optional(),
 registeredChat:registeredChatSelection.optional(),
 providerModel:z.strictObject({
  connectionId:z.string().regex(/^uc-[a-f0-9-]{36}$/),model:z.string().max(128),action:z.enum(["register","configure"]),
  expectedConnectionRevision:z.string(),expectedRevision:z.string(),capabilityProfile:z.string(),registeredText:z.literal(true).optional(),
 }).optional(),
 key:z.uuid(),receiptPath:z.string().max(260),approval:purposeApprovalConfirmation.optional(),
});
const operationLabels:Record<string,string>={
 aiworkbench_chat_intent:"Chat 意图判断",
 aiworkbench_skill_authoring:"技能编写",
 aiworkbench_chat_plan:"硕米 Chat",
 aiworkbench_project_plan:"生成项目计划",
 aiworkbench_store_route:"Chat 店铺范围判断",
 product_agent_decision:"商品处理",
 "product.content.decision":"商品内容",
 "product.content.combined":"组合生成商品文案",
 "product.content.title":"生成商品标题",
 "product.content.description":"生成商品描述",
 "product.content.selling_points":"生成商品卖点",
 "product.content.seo_keywords":"生成搜索关键词",
 "product.image.analysis":"分析商品图片",
 "product.own.intake.generate":"自有商品录入",
 aiworkbench_chat_image_question:"Chat 图片提问",
 "product.research.decision":"市场调研",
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
 OPEN_CONSUMER_MISSING:"此渠道暂不能覆盖企业已启用的文本用途。",
 OFFICIAL_PRICE_MISSING:"缺少适用参考价，请联系维护人员。",
 PRICE_OR_FX_NOT_APPLICABLE:"适用参考价或汇率暂不可用。",
};

function useConfigurationCommand(scope:ModelRouteScope,member:string,onSaved:(receiptPath:string,result:unknown)=>Promise<unknown>,family:string,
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
  if(intent.providerModel&&(family!=="platform"||intent.receiptPath!=="/platform-channels/"+intent.providerModel.connectionId+(intent.providerModel.registeredText?"/registered-text-receipts/":"/receipts/")+intent.key))return;
  if(intent.registeredTextSettings&&(family!=="platform"||intent.receiptPath!=="/platform-channels/"+intent.registeredTextSettings.connectionId+"/registered-text-receipts/"+intent.key))return;
  if(!endpoint||active.current||body===undefined&&endpoint.receiptKey!==intent.key)return;
  if(family==="registered-chat"&&(!intent.registeredChat||intent.receiptPath!==registeredChatPath+"/receipts/"+intent.key||path!==(body===undefined?intent.receiptPath:registeredChatPath+"/select")))return;
  if(family==="enterprise-model-purposes"&&(!intent.modelChoice||intent.receiptPath!==purposePath+"/receipts/"+intent.key))return;
  if(titleApproval&&(!intent.approval||intent.receiptPath!==acquisitionTitleApprovalPath+"/receipts/"+intent.key))return;
  const controller=new AbortController();
  active.current=controller;
  setBusy(true);
  setMessage("");
  try {
   const result=await modelRouteRequest(scope,path,endpoint.output as z.ZodType<unknown>,body===undefined?{signal:controller.signal}:{
    method:"POST",signal:controller.signal,headers:{"Content-Type":"application/json","Idempotency-Key":intent.key},
    body:JSON.stringify(body),
   });
   if(controller.signal.aborted)return;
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
    const receipt=platformPublishReceipt.parse(result);
    if(receipt.requestKey!==intent.key||receipt.organizationId!==scope.organizationId||receipt.actorId!==scope.userId||
     !matchesPlatformRegisteredTextSettings(receipt,intent.registeredTextSettings))throw new ModelRouteError("OUTCOME_UNKNOWN");
   }
   let saved:RegistrationOutcome|undefined;
   if(intent.providerModel){
    const receipt=platformPublishReceipt.parse(result);
    const model=receipt.result.textModels?.find(item=>item.model===intent.providerModel?.model);
    if(receipt.requestKey!==intent.key||receipt.actorId!==scope.userId||receipt.organizationId!==scope.organizationId||
     receipt.result.connectionId!==intent.providerModel.connectionId||!model||model.version!==receipt.revision||
     model.publicationVersion!==receipt.revision||("registeredText" in receipt)!==!!intent.providerModel.registeredText||
     "credentialRevision" in receipt&&receipt.credentialRevision!==intent.providerModel.expectedConnectionRevision||
     intent.providerModel.action==="register"&&(model.priceId||model.organizations.length))throw new ModelRouteError("OUTCOME_UNKNOWN");
    saved={revision:receipt.revision};
   }
   pending.clear(intent);
   if(deferRefresh)return saved;
   setMessage("已保存。");
   try {await onSaved(intent.receiptPath,result)} catch {setMessage("本次已保存，当前状态暂时无法确认。")}
  } catch(error) {
   if(controller.signal.aborted)return;
   const code=error instanceof ModelRouteError?error.code:"UNAVAILABLE";
   const known=body!==undefined&&error instanceof ModelRouteError&&error.status<500&&code!=="OUTCOME_UNKNOWN";
   if(known)pending.clear(intent);
   if(!body&&intent.providerModel&&code==="NOT_FOUND"){
    setMissingReceipt(intent.key);
    setMessage("暂未查到原回执。可以按原请求号重新提交同一项，已保存的结果不会重复写入。");
   }else if(code==="CONFLICT")setMessage("配置或参考价已更新，请重新读取并确认。");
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
 function send(path:string,receiptPrefix:string,body:object,settings?:z.infer<typeof platformRegisteredTextSettingsIntent>) {
  if(!pending.ready||pending.error||pending.command||active.current||!member)return;
  try {
   const key=crypto.randomUUID();
   const approval=path===storeRouteChoiceApprovalPath+"/publish"||titleApproval?purposeApprovalConfirmation.parse(body):undefined;
   const modelChoice=family==="enterprise-model-purposes"?modelPurposeConfirmation.parse(body):undefined;
   const registeredChat=family==="registered-chat"?registeredChatSelection.parse("useDefault" in body
    ?{useDefault:body.useDefault}
    :{connectionId:(body as z.infer<typeof registeredChatProfile>).connectionId,model:(body as z.infer<typeof registeredChatProfile>).model,protocol:(body as z.infer<typeof registeredChatProfile>).protocol}
   ):undefined;
    const intent={key,receiptPath:receiptPrefix+key,approval,modelChoice,registeredChat,...(settings?{registeredTextSettings:platformRegisteredTextSettingsIntent.parse(settings)}:{})};
   pending.persist(intent);
   return run(intent,path,{...body,expectedMemberId:member});
  } catch {setMessage("暂无法记录本次操作，请重新打开页面。")}
 }
 function sendProvider(intent:z.infer<typeof intentSchema>,batch:boolean){
  if(!intent.providerModel)return;
  const {connectionId,model,action,expectedRevision,expectedConnectionRevision,capabilityProfile,registeredText}=intent.providerModel;
  return run(intent,"/platform-channels/"+connectionId+"/publish",{expectedMemberId:member,expectedRevision,expectedConnectionRevision,capabilityProfile,
   modelAction:action,...(registeredText?{registeredText}:{}),channel:{connectionId,priceId:"",organizations:[]},textModel:{model,priceId:"",organizations:[]}},batch);
 }
 async function providerModel(connectionId:string,expectedConnectionRevision:string,expectedRevision:string,model:string,capabilityProfile:string,action:"register"|"configure",registeredText?:true):Promise<RegistrationOutcome>{
  if(!pending.ready||pending.error||active.current||!member)return {failure:"未处理"};
  try{
   const key=crypto.randomUUID(),root="/platform-channels/"+connectionId;
   const intent={key,receiptPath:root+(registeredText?"/registered-text-receipts/":"/receipts/")+key,providerModel:{connectionId,model,action,expectedConnectionRevision,expectedRevision,capabilityProfile,...(registeredText?{registeredText}:{})}};
   pending.persist(intent);
   return await sendProvider(intent,action==="register")??{failure:"结果待核实"};
  }catch{setMessage("无法记录本次操作，请先查询上次结果。");return {failure:"未处理"}}
 }
 const verify=()=>{if(pending.command)void run(pending.command,pending.command.receiptPath)};
 return {blocked:!pending.ready||pending.error||!!pending.command||busy, message, hasPending:!!pending.command,
  pendingApproval:pending.command?.approval, verify, send, providerModel, busy,
  replay:pending.command?.providerModel&&missingReceipt===pending.command.key?()=>{
   const original=pending.read();
   if(original?.key===missingReceipt)void sendProvider(original,false);
  }:undefined,
  clearFeedback:()=>{if(!pending.command&&!active.current)setMessage("")}};
}

export function PlatformStoreRouteChoiceApproval({scope,member,organizationName,canPublish,disabled}:{
 scope:ModelRouteScope;member:string;organizationName:string;canPublish:boolean;disabled:boolean;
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

 return <Card className={styles.panel} aria-label="聊天中识别店铺">
  <h2>聊天中识别店铺</h2>
  <p>让 Chat 根据你的话识别要用哪家店。这里仅管理开通许可，不会发起模型请求，也不会上架商品。</p>
  {current.isError?<p role="alert">暂时无法确认是否允许识别店铺。</p>:!view?<p role="status">正在查看开通状态…</p>:
   <p>{view.result.enabled?`当前批准适用企业：${organization(view.result.organizationId)}`:
    view.revision==="NONE"?"尚未允许识别店铺。":"已取消识别店铺许可。"}</p>}
  {target&&<p>待发布范围：{organization(target.approval.organizationId)} · 北京百炼 {target.approval.model}</p>}
  {view&&!target&&<p>暂不能开通：平台还没有设置可用的店铺识别服务。</p>}
  <div className={styles.actions}>
   <Button variant="outline" disabled={disabled||current.isFetching} onClick={()=>void current.refetch()}>重新读取</Button>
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

export function PlatformAcquisitionTitleApproval({scope,member,organizationName,canPublish,disabled}:{
 scope:ModelRouteScope;member:string;organizationName:string;canPublish:boolean;disabled:boolean;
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

 return <Card className={styles.panel} aria-label="聊天中生成英文商品标题">
  <h2>聊天中生成英文商品标题</h2>
  <p>适用于已采集的商品。开通后仍需启用 Chat；建议标题要人工确认才会采用。</p>
  {current.isError?<p role="alert">暂时无法读取标题批准状态。</p>:!view?<p role="status">正在读取标题批准…</p>:
   <p>{active?(`当前批准适用企业：${organization(active.organizationId)}`):
    view.revision==="NONE"?"尚未开放生成英文标题。":"当前标题批准已撤回。"}</p>}
  {view&&<p>{target?`待发布企业：${organization(target.approval.organizationId)}`:"暂不能开通：平台还没有设置可用的标题生成服务。"}</p>}
  <div className={styles.actions}>
   <Button variant="outline" disabled={disabled||current.isFetching} onClick={()=>void current.refetch()}>重新读取标题开通状态</Button>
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

function ChoiceDetails({option}:{option:ModelOption}) {
 const price=option.price;
 return <>
  <strong className="block">{modelChannelLabel(option.channel,option.channelName)}</strong>
  <span className="block">{option.model}{option.source==="platform"?" · 平台提供":option.source==="enterprise"?" · 企业自有":""}</span>
  {option.billingMode==="usage_only"&&<span className="block">不消耗硕米 AI 点数</span>}
  {price&&<span className="block">文字参考价（每百万计费单位） · 输入 {formatCurrencyMicros(price.rates.inputText)} {price.currency} · 输出 {formatCurrencyMicros(price.rates.outputText)} {price.currency}</span>}
 </>;
}

const registeredChatPath="/enterprise/registered-chat";
function registeredChatModelLabel(model:string){
 // A saved provider/model reference is not a display label. Keep the wire value unchanged.
 return /^settings\/[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(model)?"已选用模型，名称待确认":model;
}
function useRegisteredChatView(scope:ModelRouteScope){
 return useQuery({queryKey:["model-services",scope,"registered-chat"],queryFn:({signal})=>modelRouteRequest(scope,registeredChatPath,currentRegisteredChat,{signal}),retry:false,gcTime:0});
}
export function EnterpriseRegisteredChat({scope,member,disabled=false,onSaved}:{scope:ModelRouteScope;member:string;disabled?:boolean;onSaved:()=>Promise<unknown>}){
 const [connection,setConnection]=useState("");
 const [model,setModel]=useState("");
 const [explicitProtocol,setExplicitProtocol]=useState<z.infer<typeof registeredChatProfile>["protocol"]>();
 const [useDefault,setUseDefault]=useState(false);
 const [openedRevision,setOpenedRevision]=useState<string>();
 const [credentialAtChoice,setCredentialAtChoice]=useState<string>();
 const trigger=useRef<HTMLButtonElement>(null);
 const query=useRegisteredChatView(scope);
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
 const protocol=explicitProtocol??(responsesEligible?"responses":"chat-completions");
 const profile=chosen?.officialOpenAI&&(protocol==="responses"?responsesEligible:explicitProtocol==="chat-completions"&&legacyEligible)?
  registeredChatProfile.safeParse({connectionId:chosen.connectionId,model:model.trim(),protocol}):undefined;
 const changed=openedRevision!==undefined&&(view?.revision!==openedRevision||
  credentialAtChoice!==undefined&&chosen?.credentialRevision!==credentialAtChoice);
 const locked=disabled||command.blocked||query.isFetching||query.isError||!member||changed;
 function chooseChannel(id:string,name:string,nextProtocol?:typeof protocol){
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
  {<><p>普通聊天目前只支持企业自有账号。平台开放给任务和文案的模型不在这里选用。</p>
   <p>仅影响新发的普通文字聊天。失效时不会自动换账号，也不会改任务或文案设置。</p></>}
  {changed&&<p role="alert">配置或企业账号已变化，请返回后重新选择。</p>}
  {!view?<p role={query.isError?"alert":"status"}>{query.isError?"暂时无法读取普通聊天设置。":"正在读取普通聊天设置。"}</p>:
   !view.channels.length&&!view.models.length?<p>请先在「服务提供方」保存一个支持文字对话的企业自有账号。</p>:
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
    {view.models.length>0&&<label className={styles.field}>已保存型号
     <select aria-label="已保存型号" disabled={locked} onChange={event=>chooseExisting(event.target.value)} value={useDefault?"default":view.models.findIndex(row=>row.connectionId===connection&&row.model===model&&row.protocol===protocol).toString()}>
      <option value="-1">选择已有型号或填写新型号</option>
      <option value="default">使用原默认</option>
      {view.models.map((row,index)=><option value={index} key={row.connectionId+":"+row.model+":"+row.protocol}>{view.channels.find(item=>item.connectionId===row.connectionId)?.label??"原服务账号"} · {registeredChatModelLabel(row.model)}{row.protocol==="responses"?" · Responses":""}{row.ready?"":"（连接已变化）"}</option>)}
     </select></label>}
    {useDefault?<p>保留所有已保存型号。恢复原默认后，之后的新消息使用原来的设置。</p>:<>
    <label className={styles.field}>服务账号<select aria-label="服务账号" required disabled={locked} value={connection} onChange={event=>{setUseDefault(false);chooseChannel(event.target.value,"")}}>
     <option value="">选择已保存的账号</option>
     {view.channels.map(row=><option key={row.connectionId} value={row.connectionId}>{row.label}</option>)}
    </select></label>
    <label className={styles.field}>型号 ID<input aria-label="型号 ID" required maxLength={128} autoComplete="off" spellCheck={false} value={model} disabled={locked||!chosen} onChange={event=>{setModel(event.target.value);setExplicitProtocol(undefined)}}/></label>
    {responsesEligible&&<><p>接口：{protocol==="responses"?"Responses":"Chat Completions（旧接口）"}。型号有文字与流式能力记录，不代表此账号已实际连通。</p>
    {legacyEligible&&<details><summary>高级：旧接口</summary><label className={styles.field}><input type="checkbox" checked={protocol==="chat-completions"} disabled={locked}
     onChange={event=>setExplicitProtocol(event.target.checked?"chat-completions":"responses")}/>使用旧接口 Chat Completions</label></details>}</>}
    {chosen?.officialOpenAI&&model.trim()&&(!responsesEligible||savedResponsesUnavailable)&&explicitProtocol!=="chat-completions"&&
     <p role="status">{savedLegacyReady?"Responses 当前不可用。可以手动切回已保存的旧接口。":"这个型号还没有文字与流式能力记录，不能选用 Responses。账号保存不代表型号可用。"}</p>}
    {chosen?.officialOpenAI&&(!responsesEligible||savedResponsesUnavailable)&&savedLegacyReady&&explicitProtocol!=="chat-completions"&&
     <Button type="button" variant="outline" disabled={locked} onClick={()=>setExplicitProtocol("chat-completions")}>切回旧接口</Button>}
    <p>输入提供方给出的精确型号 ID；如果有带日期的版本，优先用那个编号。不需要重新填密钥。</p>
    {chosen&&<p>{"模型调用费用由所选企业账号承担"}。</p>}</>}
    <div className={styles.actions}>
     {<Button type="button" variant="outline" disabled={command.busy} onClick={()=>setOpenedRevision(undefined)}>取消</Button>}
     <Button type="submit" disabled={locked||(useDefault?!view.current:!profile?.success)}>保存并选用</Button>
    </div>
   </form>}
  {query.isError&&<Button variant="outline" onClick={()=>void query.refetch()}>重新读取</Button>}
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending&&<Button type="button" variant="outline" disabled={command.busy} onClick={command.verify}>查询本次保存结果</Button>}
 </>;
 const current=view?.current;
 return <Card className={styles.panel} role="region" aria-label="普通聊天模型">
  <h2>普通聊天</h2>
  <p>{current?<><strong>{registeredChatModelLabel(current.model)}</strong>{current.protocol==="responses"?" · Responses":" · Chat Completions"}
    {!current.ready?"（当前不可用）":""}</>:"未单独设置，沿用原来的普通聊天配置。"}</p>
  <Button ref={trigger} variant="outline" aria-label="选择普通聊天模型" disabled={!view||query.isFetching||disabled} onClick={()=>{
   if(!view)return;
   chooseChannel(current?.connectionId??"",current?.model??"",current?.protocol);
   setUseDefault(false);setOpenedRevision(view.revision);
  }}>选择普通聊天模型</Button>
  {openedRevision!==undefined&&<AccountDialog title="选择普通聊天模型" onClose={()=>{if(!command.busy)setOpenedRevision(undefined)}} returnFocusRef={trigger}>{form}</AccountDialog>}
  {openedRevision===undefined&&query.isError&&<Button variant="outline" onClick={()=>void query.refetch()}>重新读取</Button>}
  {openedRevision===undefined&&command.message&&<p role="status">{command.message}</p>}
  {openedRevision===undefined&&command.hasPending&&<Button variant="outline" disabled={command.busy} onClick={command.verify}>查询本次保存结果</Button>}
 </Card>;
}

export function EnterpriseTextChoice({scope,member,focusId,onSaved}:{scope:ModelRouteScope;member:string;focusId?:string;onSaved:()=>Promise<unknown>}) {
 const [choosing,setChoosing]=useState(false);
 const [search,setSearch]=useState("");
 const [selected,setSelected]=useState<ModelOption>();
 const [openedRevision,setOpenedRevision]=useState("");
 const button=useRef<HTMLButtonElement>(null);
 const query=useQuery({queryKey:["model-services",scope,"text-choice"],queryFn:({signal})=>modelRouteRequest(scope,"/enterprise/text-choice",currentTextChoice,{signal}),retry:false,gcTime:0});
 const view=query.data?.view;
 const command=useConfigurationCommand(scope,member,async()=>{
  setChoosing(false);setSelected(undefined);
  const refreshed=await query.refetch();
  await onSaved();
  if(refreshed.error)throw refreshed.error;
 },"enterprise-text");
 useEffect(()=>{
  if(focusId)button.current?.focus();
 },[focusId,view?.revision]);
 if(!view)return <Card className={styles.panel}><h2>企业文本模型</h2><p>{query.isError?"暂时无法读取文本模型。":"正在读取文本模型…"}</p>{query.isError&&<Button onClick={()=>void query.refetch()}>重新读取</Button>}</Card>;
 const stale=choosing&&view.revision!==openedRevision;
 const options=view.options.filter(option=>matchesSearch(search,option.model,modelChannelLabel(option.channel,option.channelName)));
 const quoteChanged=!!selected&&!view.options.some(option=>option.ready&&option.reference.id===selected.reference.id&&
  option.reference.version===selected.reference.version&&option.quote===selected.quote);
 const purposes=[...new Set((view.purposes??[]).map(p=>operationLabels[p]??"其他已启用的文本用途"))];
 return <Card className={styles.panel}>
  <h2>企业文本模型</h2>
  <div className={styles.choiceSummary}>
  {view.current?<div><ChoiceDetails option={view.current}/><p>{view.current.ready?"当前已选":explanation[view.current.reason??""]??"当前选择暂不可用，请切换。"}</p></div>:<p>尚未选择</p>}
  <Button ref={button} disabled={command.blocked||query.isError} onClick={()=>{command.clearFeedback();setSearch("");setSelected(view.options.find(item=>item.reference.id===focusId&&item.ready));setOpenedRevision(view.revision);setChoosing(true);}}>切换</Button>
  </div>
  {purposes.length>0&&<div><h3>适用业务</h3>
   <ul className={styles.purposes}>{purposes.map(purpose=><li key={purpose}>{purpose}</li>)}</ul>
  </div>}
  {query.isError&&<p role="alert">当前选择可能已变化。<Button variant="outline" onClick={()=>void query.refetch()}>重新读取</Button></p>}
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending&&<Button disabled={command.busy} onClick={command.verify}>查询本次结果</Button>}
  {choosing&&<AccountDialog title="切换企业文本模型" onClose={()=>setChoosing(false)} returnFocusRef={button}>
   <div className={styles.form}>
   {view.options.length===0?<p>暂无可选渠道，请联系平台管理员。</p>:<fieldset className={styles.form}>
    <legend>选择渠道</legend>
    <ModelSearch value={search} onChange={value=>{setSearch(value);setSelected(undefined)}}/>
    <div className={styles.optionList}>
     {!options.length&&<p role="status">未找到匹配的型号或渠道。</p>}
     {options.map(option=><label className={styles.option} key={option.reference.id+":"+option.reference.version}>
      <input type="radio" name="text-channel" disabled={!option.ready||!option.quote}
       checked={!quoteChanged&&selected?.reference.id===option.reference.id&&selected?.reference.version===option.reference.version}
       onChange={()=>setSelected(option)} />
      <span><ChoiceDetails option={option}/>
       {(!option.ready||!option.quote)&&<small>{explanation[option.reason??""]??"暂不可选，请重新读取。"}</small>}
      </span>
     </label>)}
    </div>
   </fieldset>}
   {purposes.length>0&&<p>本次切换影响{purposes.join("、")}。</p>}
   {selected?.billingMode==="usage_only"&&<p>厂商向企业的厂商账号计费。硕米只记录用量。</p>}
   {selected?.source==="platform"&&<p>业务使用时，硕米按适用参考价和实际用量结算本企业 AI 点数。</p>}

   {stale&&<p role="alert">企业选择已更新，请重新打开后确认。</p>}
   {!stale&&(query.isError||quoteChanged)&&<p role="alert">可选渠道或报价已变化，请重新读取并选择。</p>}
   {(command.message||quoteChanged||query.isError)&&!command.hasPending&&<Button variant="outline" onClick={()=>{setSelected(undefined);setChoosing(false);void query.refetch();}}>重新读取可选渠道</Button>}
   {command.message&&<p role="status">{command.message}</p>}
   {command.hasPending&&<Button disabled={command.busy} onClick={command.verify}>查询本次结果</Button>}
   <div className={styles.actions}>
    <Button variant="outline" onClick={()=>setChoosing(false)}>取消</Button>
    {selected?.quote&&<Button disabled={command.blocked||stale||quoteChanged||query.isError} onClick={()=>void command.send("/enterprise/text-choice/select","/enterprise/text-choice/receipts/",{reference:selected.reference,quote:selected.quote,expectedRevision:openedRevision})}>确认切换</Button>}
   </div>
   </div>
  </AccountDialog>}
 </Card>;
}

type PurposeRow = z.infer<typeof currentModelPurposes>["view"]["rows"][number];
const purposePath="/enterprise/model-purposes";
const purposeGroups = [
 {label:"对话与任务", items:["aiworkbench_chat_plan","aiworkbench_chat_intent","product_agent_decision","aiworkbench_store_route","aiworkbench_project_plan"]},
 {label:"商品文案", items:["product.content.title","product.content.selling_points","product.content.description","product.content.seo_keywords","product.content.combined","product.content.decision"]},
 {label:"经营与刊登",items:["product.research.decision","product.selection.decision","shop.operations-diagnosis.decision","listing.materials.decision"]},
 {label:"技能",items:["aiworkbench_skill_authoring"]},
 {label:"图片理解",items:["aiworkbench_chat_image_question","product.image.analysis","product.own.intake.generate"]},
] as const;
const purposeHelp:Record<string,string>={
 aiworkbench_chat_plan:"理解商品任务并规划下一步",
 aiworkbench_chat_intent:"理解对话意图，判断下一步要做什么",
 aiworkbench_store_route:"识别本次操作涉及的店铺",
 aiworkbench_project_plan:"根据项目目标安排任务与步骤",
 "product.content.title":"根据商品资料拟定标题",
 "product.content.selling_points":"提炼核心优势与使用场景",
 "product.content.description":"撰写商品详情文案",
 "product.content.seo_keywords":"整理商品的搜索关键词",
 "product.content.combined":"同时生成多个字段时独立选用，不改变单项设置",
 "product.research.decision":"分析市场资料与竞争情况",
 "product.selection.decision":"比较候选商品与选品依据",
 "shop.operations-diagnosis.decision":"分析店铺表现并提出建议",
 "listing.materials.decision":"整理目标平台所需的商品资料",
};
const allGroupedPurposes=new Set<string>(purposeGroups.flatMap(g=>g.items));
const purposeFilters=[{key:"all",label:"全部"},{key:"pinned",label:"单独指定"},{key:"follow",label:"跟随企业"},{key:"unavailable",label:"待处理"}] as const;
type PurposeFilter = (typeof purposeFilters)[number]["key"];
const unavailablePurpose=(row:PurposeRow)=>!row.current?.ready;

export function EnterpriseModelPurposes({scope,member,disabled,onSaved,presentation="section"}:{
 scope:ModelRouteScope;member:string;disabled:boolean;onSaved:()=>Promise<unknown>;presentation?:"section"|"workspace";
}) {
 const [editing,setEditing]=useState<{purpose:PurposeRow["purpose"];revision:string}>();
 const [choice,setChoice]=useState<ModelOption|null>();
 const [search,setSearch]=useState("");
 const [purposeSearch,setPurposeSearch]=useState("");
 const [filter,setFilter]=useState<PurposeFilter>("all");
 const trigger=useRef<HTMLButtonElement>(null);
 const query=useQuery({queryKey:["model-services",scope,"model-purposes"],
  queryFn:({signal})=>modelRouteRequest(scope,purposePath,currentModelPurposes,{signal}),retry:false,gcTime:0});
 const options=useQuery({queryKey:["model-services",scope,"purpose-options",editing?.purpose],
  queryFn:({signal})=>modelRouteRequest(scope,purposePath+"/options/"+editing!.purpose,currentModelPurposes,{signal}),
  enabled:!!editing,retry:false,gcTime:0});
 const command=useConfigurationCommand(scope,member,async()=>{
  setEditing(undefined);
  const result=await query.refetch();
  await onSaved();
  if(result.error)throw result.error;
 },"enterprise-model-purposes","型号、价格或使用条件已变化，请重新读取后再选。");
 const view=query.data?.view,offer=options.data?.view,row=offer?.rows[0];
 const blocked=disabled||command.blocked||query.isFetching||query.isError||!member;
 const stale=!!editing&&(editing.revision!==view?.revision||!!offer&&(offer.revision!==editing.revision||
  offer.rows.length!==1||row?.purpose!==editing.purpose)||!!choice&&!offer?.options.some(o=>o.quote===choice.quote&&
   o.reference.id===choice.reference.id&&o.reference.version===choice.reference.version));
 const visible=offer?.options.filter(o=>matchesSearch(search,o.model,modelChannelLabel(o.channel,o.channelName)))??[];
 const feedback=<>
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending&&<Button disabled={command.busy} onClick={command.verify}>查询本次结果</Button>}
 </>;
 const workspace=presentation==="workspace";
 const rows=view?.rows??[];
 const byFilter={all:rows,pinned:rows.filter(r=>r.specified),follow:rows.filter(r=>!r.specified),unavailable:rows.filter(unavailablePurpose)};
 const showRows=byFilter[filter].filter(item=>matchesSearch(purposeSearch,
  operationLabels[item.purpose]??item.purpose,purposeHelp[item.purpose]??"",item.current?.model??"",
  item.current?modelChannelLabel(item.current.channel,item.current.channelName):"",
  purposeGroups.find(group=>(group.items as readonly string[]).includes(item.purpose))?.label??""));
 const groups=[
  ...purposeGroups.map(group=>({label:group.label,rows:group.items.flatMap(key=>showRows.filter(item=>item.purpose===key))})),
  {label:"其他用途",rows:showRows.filter(item=>!allGroupedPurposes.has(item.purpose))},
 ];
 function renderPurpose(item:PurposeRow) {
  const label=operationLabels[item.purpose]??item.purpose,current=item.current;
  const mode=item.specified?"单独指定":"跟随企业设置";
  return <section key={item.purpose} className={workspace?styles.prototypePurposeRow:styles.purposeRow} aria-label={label}>
   <div><h3>{label}</h3>{workspace?purposeHelp[item.purpose]&&<small>{purposeHelp[item.purpose]}</small>:<span className={item.specified?styles.pinned:styles.follow}>{mode}</span>}</div>
   <div>{current?<><strong>{current.model==="UNKNOWN"?"原型号暂不可用":current.model}</strong>
    <div className={workspace?styles.prototypeModelMeta:undefined}>
     {(current.channelName||current.channel!=="UNKNOWN")&&<p>{modelChannelLabel(current.channel,current.channelName)}</p>}
     {current.ready&&<p>{current.billingMode==="usage_only"?"企业自有 · 由供应商结算":current.source==="platform"||current.billingMode==="platform_points"?"平台提供 · 按实际用量结算企业 AI 点数":current.price?"按实际用量结算企业 AI 点数":"费用归属暂未确认"}</p>}
     {!current.ready&&<p>{explanation[current.reason??""]??"当前模型不可用，请重新选择。"}</p>}
    </div></>:<p>尚未设置企业{item.category==="text"?"文本":"多模态"}模型</p>}</div>
   <Button variant="outline" className={workspace?styles.prototypeMode:undefined} data-specified={workspace&&item.specified||undefined}
    aria-label={"设置"+label} disabled={blocked} onClick={event=>{
     if(!view)return;
     trigger.current=event.currentTarget;command.clearFeedback();setChoice(undefined);setSearch("");setEditing({purpose:item.purpose,revision:view.revision});
    }}>{workspace?<>{mode}<ChevronDown size={14} aria-hidden="true"/></>:"设置"}</Button>
  </section>;
 }
 return <Card className={workspace?styles.prototypePurposes:styles.panel}>
  {!workspace&&<div><h2>按业务用途选择模型</h2><p>各用途默认跟随企业的文本或多模态设置。单独指定后，切换企业默认模型不会改变这项选择。</p></div>}
  {query.isError?<div role="alert" className={workspace?styles.prototypeEmpty:undefined}>暂时无法读取业务用途。<Button onClick={()=>void query.refetch()}>重新读取</Button></div>:
   !view?<p role="status" className={workspace?styles.prototypeEmpty:undefined}>正在读取业务用途…</p>:!rows.length?<p className={workspace?styles.prototypeEmpty:undefined}>当前企业尚未启用可设置的业务用途。</p>:
   workspace?<><div className={styles.prototypePurposeTools}>
    <div role="group" aria-label="筛选业务用途">
     {purposeFilters.filter(f=>f.key!=="unavailable"||byFilter.unavailable.length||filter===f.key).map(f=>
      <button key={f.key} type="button" aria-pressed={filter===f.key} onClick={()=>setFilter(f.key)}>{f.label} <span>{byFilter[f.key].length}</span></button>)}
    </div>
    <label><Search size={16} aria-hidden="true"/><input type="search" aria-label="搜索业务用途或模型" placeholder="搜索用途或模型"
     value={purposeSearch} onChange={event=>setPurposeSearch(event.target.value)}/></label>
   </div>
   {!showRows.length?<p role="status" className={styles.prototypeEmpty}>未找到匹配的业务用途。</p>:groups.filter(group=>group.rows.length).map(group=>
    <div key={group.label}><h2 className={styles.prototypeGroup}>{group.label}</h2>{group.rows.map(renderPurpose)}</div>)}
   </>:<div>{rows.map(renderPurpose)}</div>}
  {!editing&&feedback}
  {editing&&<AccountDialog title={"设置"+operationLabels[editing.purpose]} returnFocusRef={trigger} onClose={()=>setEditing(undefined)}>
   <div className={styles.form}>
    {editing.purpose==="product.content.combined"&&<p>一次生成标题、描述、卖点或 SEO 关键词中的两类及以上时，使用此处的模型。仅生成多条卖点仍使用卖点模型。</p>}
    {options.isError||query.isError||stale?<p role="alert">配置或报价可能已变化，请重新读取并选择。</p>:!offer||!row?<p role="status">正在读取可选模型…</p>:<>
     <fieldset className={styles.form}>
      <legend>使用方式</legend>
      <label className={styles.option}>
       <input type="radio" name="purpose-choice" checked={choice===null||choice===undefined&&!row.specified}
        onChange={()=>setChoice(null)}/>
       <span>跟随企业设置{row.default?<ChoiceDetails option={row.default}/>:<span className="block">尚未设置默认模型</span>}
        {!row.default?.ready&&<small>跟随后，此用途需先配置可用的企业默认模型。</small>}</span>
      </label>
      <h3>单独指定模型</h3>
      {!row.current?.ready&&row.specified&&<p>原指定模型已失效。请重新选择，或恢复跟随企业设置。</p>}
      {!offer.options.length?<p>此用途暂无可选模型，请检查渠道和使用权限。</p>:<>
       <ModelSearch value={search} onChange={value=>{setSearch(value);setChoice(undefined)}}/>
       <div className={styles.optionList}>
        {!visible.length&&<p role="status">未找到匹配的型号或渠道。</p>}
        {visible.map(option=>{
         const selected=choice===undefined&&row.specified?row.current:choice;
         return <label className={styles.option} key={option.reference.id+":"+option.reference.version}>
          <input type="radio" name="purpose-choice" checked={selected?.reference.id===option.reference.id&&selected.reference.version===option.reference.version}
           onChange={()=>setChoice(option)}/>
          <span><ChoiceDetails option={option}/></span>
         </label>;
        })}
       </div>
      </>}
     </fieldset>
     {choice?.source==="platform"&&<p>使用平台模型时按实际用量结算本企业 AI 点数。</p>}
     <p>仅影响此用途的新任务。需要规划与生成使用同一模型的任务，请同时核对两项设置。</p>
    </>}
    {feedback}
    <div className={styles.actions}>
     <Button variant="outline" onClick={()=>setEditing(undefined)}>取消</Button>
     {(options.isError||query.isError||stale||command.message)&&!command.hasPending&&<Button variant="outline" onClick={()=>{setEditing(undefined);void query.refetch()}}>重新读取</Button>}
     <Button disabled={blocked||options.isFetching||options.isError||stale||!row||choice===undefined||choice===null&&!row.specified}
      onClick={()=>void command.send(purposePath+"/select",purposePath+"/receipts/",{
       purpose:editing.purpose,expectedRevision:editing.revision,...(choice?{reference:choice.reference,quote:choice.quote}:{reference:null,clear:true}),
      })}>保存选择</Button>
    </div>
   </div>
  </AccountDialog>}
 </Card>;
}

export function EnterpriseImagePurposeChoices({scope,member,disabled,onSaved}:{scope:ModelRouteScope;member:string;disabled:boolean;onSaved:()=>Promise<unknown>}) {
 const path="/enterprise/image-purpose-choices";
 const query=useQuery({queryKey:["model-services",scope,"image-purpose-choices"],queryFn:({signal})=>modelRouteRequest(scope,path,currentImagePurposeChoices,{signal}),retry:false,gcTime:0});
 const command=useConfigurationCommand(scope,member,async()=>{
  const result=await query.refetch();
  await onSaved();
  if(result.error)throw result.error;
 },"enterprise-image-purposes","当前发布或企业使用条件已变化，请重新读取。");
 const view=query.data?.view;
 const blocked=disabled||command.blocked||query.isFetching||query.isError;
 return <Card className={styles.panel}>
  <h2>按用途选择图片模型</h2>
  {query.isError?<><p role="alert">暂时无法读取图片模型选用状态。</p><Button onClick={()=>void query.refetch()}>重新读取</Button></>:!view?<p role="status">正在读取图片模型选用状态。</p>:view.choices.map(row=>{
   const {option,qualification}=row;
   const canSelect=option&&qualification&&(row.unavailable||!row.selected);
   return <section className={styles.editorRecord} key={row.purpose}>
    <h3>{row.purpose==="product.image.planning"?"判断商品原图":"补一张缺少的商品图"}</h3>
    {row.selected&&<p>{row.selected.model}{row.selected.channelName&&` · ${row.selected.channelName}`}</p>}
    <p>{row.selected?row.unavailable?"当前选择已失效。":"已为本企业选用。":row.option?"本企业使用平台默认。":"此用途暂不可配置。"}</p>
    {canSelect&&<p>可选型号 {option.model}{option.channelName&&` · ${option.channelName}`}</p>}
    <div className={styles.actions}>
     {canSelect&&<Button disabled={blocked}
       onClick={()=>void command.send(path+"/select",path+"/receipts/",{purpose:row.purpose,expectedRevision:view.revision,reference:option.reference,qualification})}>为本企业选用</Button>}
     {row.selected&&<Button disabled={blocked} variant="outline"
       onClick={()=>void command.send(path+"/select",path+"/receipts/",{purpose:row.purpose,expectedRevision:view.revision,reference:null,clear:true})}>恢复平台默认</Button>}
    </div>
   </section>;
  })}
  {command.message&&<p role="status">{command.message}</p>}
  {command.hasPending?<Button disabled={command.busy} onClick={command.verify}>查询本次结果</Button>
   :command.message&&<Button variant="outline" disabled={query.isFetching} onClick={()=>void query.refetch()}>重新读取选用状态</Button>}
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

function additionalModels(row:PlatformChannelRow){return row.registeredText?.models??[]}
function additionalModel(row:PlatformChannelRow,model:string){return additionalModels(row).some(item=>item.model===model)}
function registeredResponses(row:PlatformChannelRow,model:string){return isResponsesChannel(row)||additionalModel(row,model)}
function textPriceTarget(row:PlatformChannelRow, model:string):PlatformTextPriceTarget {
 const {connection}=row;
 const bailian=connection.registration?.template==="bailian-responses-v1",additional=additionalModel(row,model);
 return {platformConnectionId:connection.connectionId,model,channel:connection.channel,provider:bailian?"qwen":"openai",
  region:bailian?"cn-beijing":"global",serviceType:"standard-sync",currency:bailian?"CNY":"USD",
  usageVersion:connection.registration?.template==="openai-mini-v1"&&!additional?"openai-text-v1":"reference-text-totals-v1"};
}

function listedTextModels(row:PlatformChannelRow) {
 if(isResponsesChannel(row))return row.publication?.textModels??[];
 if(row.connection.registration?.template!=="openai-mini-v1"&&row.connection.registration?.template!=="openai-compatible-mini-v1")return [];
 return [{model:openAIQueryModel,priceId:row.publication?.priceId??"",organizations:row.publication?.organizations??[]},...additionalModels(row)];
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

export function UnavailablePlatformProvider() {
 return <div className={styles.stack}>
  <p role="status">该提供方账号不存在或无权查看。</p>
  <Button asChild variant="ghost"><Link href={platformProviderHref({step:"list"})} prefetch={false}>返回提供方列表</Link></Button>
 </div>;
}

function PlatformUsageDetails({workspace,hasAction,identity,children}:{workspace:boolean;hasAction:boolean;identity:string;children:ReactNode}){
 return workspace&&hasAction?<details className={styles.platformUsageDetails} key={identity}><summary>核对用量</summary>{children}</details>:<>{children}</>;
}
export function PlatformChannelConfiguration({scope,member,organizations=[],onSaved,imagePurpose,onManageImagePrices,renderTextPrice,disabled=false,initialTextView="models",workspace=false,providers=false,selectedChannel,imageAccount,imageService,platformService}:{
 scope:ModelRouteScope;member:string;organizations?:{id:string;name:string}[];onSaved:()=>Promise<unknown>;
 imagePurpose?:"generation"|"planning";onManageImagePrices?:()=>void;disabled?:boolean;initialTextView?:"models"|"channels";workspace?:boolean;
 providers?:boolean;selectedChannel?:string;imageAccount?:string;imageService?:PlatformImageService;platformService?:PlatformServiceType;
 renderTextPrice?:(target:PlatformTextPriceTarget|null,onSaved:()=>Promise<void>,onClose:()=>void,channelName?:string)=>ReactNode;
}) {
 const workspaceField=useId(),workspaceHelp=workspaceField+"-help";
 const list=useQuery({queryKey:["model-services",scope,"platform-channels"],queryFn:({signal})=>modelRouteRequest(scope,"/platform-channels",platformChannelList,{signal}),retry:false,gcTime:0});
 const price=useQuery({queryKey:["model-services",scope,"prices"],queryFn:({signal})=>modelRouteRequest(scope,"/platform-prices",routeCurrent,{signal}),enabled:!!list.data,retry:false,gcTime:0});
 const [imageProvider,setImageProvider]=useState<"openai"|"grsai">(imageService==="grsai"?"grsai":"openai");
 const [serviceSetup,setServiceSetup]=useState<{id:string;service:PlatformImageService}>();
 const searchKey=usePlatformSearchCredential(scope,member,providers&&!disabled);
 const providerViewHref=(location:ProviderWorkspaceLocation)=>withPlatformServiceType(platformProviderHref(location),platformService);
 const providerHref=providerViewHref({step:"list"});
 const braveHref=providerViewHref({step:"brave-search"});
 const allowAccountManagement=providers||!workspace&&!imagePurpose;
 const planningImages=imagePurpose==="planning";
 const grsaiImages=!planningImages&&imageProvider==="grsai";
 const imageProviderName=grsaiImages?"GRSai":"OpenAI";
 const imageChannelTitle=planningImages?"多图判断渠道":`${imageProviderName} 渠道`;
 const imageRoot=planningImages?"/platform-product-image-planning-default":grsaiImages?"/platform-product-image-grsai":"/platform-product-image-default";
 const imageDefault=useQuery({queryKey:["model-services",scope,imageRoot],queryFn:({signal})=>modelRouteRequest(scope,imageRoot,currentPlatformProductImageDefault,{signal}),enabled:!!list.data&&!!imagePurpose,retry:false,gcTime:0});
 const [imageEdit,setImageEdit]=useState<
  {operation:"publish";revision:string;at:number;connectionId:string;priceId:string}|
  {operation:"disable";revision:string;at:number}
 >();
 const [selected,setSelected]=useState<string|undefined>(selectedChannel);
 const [editor,setEditor]=useState<ChannelEditor>();
 const [selectedAccess,setSelectedAccess]=useState<Set<string>>(new Set());
 const [modelSearch,setModelSearch]=useState("");
 const [textView,setTextView]=useState<"models"|"channels"|"add">(initialTextView);
 const [detail,setDetail]=useState<{connectionId:string;model:string}>();
 const [addingPrice,setAddingPrice]=useState(false);
 const [closedDefault,setClosedDefault]=useState(false);
 const focusHeading=useRef(false);
 const [drafts,setDrafts]=useState<string[]>([]);
 const [textModelName,setTextModelName]=useState("");
 const [template,setTemplate]=useState("openai-mini-v1");
 const [opened,setOpened]=useState<{id:string;revision:string;credentialRevision:string;at:number;model?:string;priceRevision?:string;registeredText?:true}>();
 const initialModel=workspace&&!closedDefault&&!imagePurpose&&textView==="models"&&!detail&&!modelSearch.trim()
  ?list.data?.channels.flatMap(channel=>listedTextModels(channel).map(model=>({connectionId:channel.connection.connectionId,model:model.model})))[0]
  :undefined;
 const activeDetail=textView==="models"?detail??initialModel:undefined;
 const channelWorkspace=workspace&&!imagePurpose&&textView==="channels";
 const activeChannel=selected??(channelWorkspace?list.data?.channels[0]?.connection.connectionId:undefined);
 const row=list.data?.channels.find(item=>item.connection.connectionId===(activeDetail?.connectionId??activeChannel));
 const [priceUnavailable,setPriceUnavailable]=useState(false);
 function openDetail(channel:PlatformChannelRow,model:string) {
  setDetail({connectionId:channel.connection.connectionId,model});setAddingPrice(false);setTextView("models");focusHeading.current=true;
 }
 function selectChannel(connectionId:string) {
  setSelected(connectionId);focusHeading.current=true;
  // Reopening or refreshing must target this exact account, never a label or a secret.
  if(providers&&window.location.pathname===platformModelServicesPath){
   window.history.replaceState(null,"",providerViewHref({step:"detail",connectionId}));
  }
 }
 const command=useConfigurationCommand(scope,member,async(receiptPath,result)=>{
  setEditor(undefined);setImageEdit(undefined);
  const channels=await list.refetch();
  if(providers&&receiptPath.startsWith("/platform-channels/create/receipts/")){
   const saved=z.object({result:z.object({connection:z.object({connectionId:z.string()})})}).parse(result).result.connection.connectionId;
   if(!channels.data?.channels.some(item=>item.connection.connectionId===saved))throw new Error("Cannot read saved provider");
   selectChannel(saved);
  }
  if(imagePurpose&&receiptPath.startsWith(imageRoot+"/receipts/")&&(await imageDefault.refetch()).error)throw new Error("Image default unavailable");
  await onSaved();
  if(channels.error)throw channels.error;
 },"platform",imagePurpose?undefined:"尚未满足所选企业的使用条件。请核对参考价、渠道和企业用途。");
 const title=planningImages?"多模态理解":imagePurpose?"生图与图片编辑":textView==="models"?"文本型号":textView==="add"?"选择渠道":"管理平台渠道";
 const blocked=disabled||command.blocked;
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
   if(providers&&selected!==undefined)return <UnavailablePlatformProvider/>;
   const message=list.error.status===403?`当前账号或企业无法管理${imagePurpose?title:"平台模型"}。`
    :`当前环境未开放${imagePurpose?title:"平台模型"}设置。`;
   return <Card className={styles.panel}><h2>{title}</h2><p role="alert">{message}</p></Card>;
  }
  return <><Card className={styles.panel}><h2>{title}</h2><p role="alert">暂时无法读取平台渠道。</p>
   <Button onClick={()=>void list.refetch()}>重新读取</Button>{commandFeedback}</Card>
   {renderTextPrice?.(null,refreshPrice,closePrice)}</>;
 }
 if(!list.data)return <Card className={styles.panel}><h2>{title}</h2><p role="status">正在读取平台渠道。</p></Card>;
 if(providers&&selected!==undefined&&!row)return <UnavailablePlatformProvider/>;
 const root="/platform-channels";
 const connection=row?.connection;
 const id=connection?.connectionId;
 const drifted=!!opened&&!!editor&&editor!=="create"&&(
   opened.id!==id || opened.revision!==(opened.registeredText?row?.registeredText?.revision:row?.revision) || opened.credentialRevision!==connection?.revision ||
   (editor==="link-price"||editor==="organizations")&&opened.priceRevision!==price.data?.revision?.id
 );
 function openEdit(action:Exclude<ChannelEditor,"create">,target:PlatformChannelRow,now:()=>number,model?:string) {
  if((action==="rotate"||action==="disable")&&!allowAccountManagement)return;
  const connection=target.connection;
  setSelected(connection.connectionId);
  command.clearFeedback();
  const previous=model?listedTextModels(target).find(item=>item.model===model)?.organizations:action==="publish"?target.publication?.organizations:undefined;
  setSelectedAccess(new Set(previous));
  const registeredText=action==="text-model"&&!model?!!target.registeredText&&!target.registeredText.unavailable:!!model&&additionalModel(target,model);
  setOpened({id:connection.connectionId,revision:registeredText?target.registeredText!.revision:target.revision,
   credentialRevision:connection.revision,at:now(),model,priceRevision:price.data?.revision?.id,...(registeredText?{registeredText:true}:{})});
  setPriceUnavailable(false);
  setEditor(action);
 }
 function openCreate(){
  if(!allowAccountManagement)return;
  command.clearFeedback();setOpened(undefined);setTemplate("openai-mini-v1");setEditor("create");
 }
 const grsai=connection?.registration?.template==="grsai-responses-v1";
 const officialText=connection?.registration?.template==="openai-responses-v1";
 const bailianText=connection?.registration?.template==="bailian-responses-v1";
 const fixedText=officialText||bailianText;
 const responsesText=grsai||fixedText;
 const imageOnly=connection?.registration?.template==="platform-grsai-product-image-v1";
 const imageServices=providers&&connection?platformProviderImageServices(connection):[];
 const officialAdditional=!!row?.registeredText&&!row.registeredText.unavailable;
 const textOrganizations=bailianText?list.data.bailianResponsesOrganizations??[]:officialText||officialAdditional?list.data.openAIResponsesOrganizations??[]:list.data.grsaiOrganizations??list.data.organizations;
 const textModels=row?[...(row.publication?.textModels??[]),...additionalModels(row)]:[];
 const editingText=textModels.find(item=>item.model===opened?.model);
 const detailModel=activeDetail&&row?listedTextModels(row).find(item=>item.model===activeDetail.model):undefined;
 const target=detailModel&&row?textPriceTarget(row,detailModel.model):null;
 const publishedPrices=price.data?.revision?.payload.platformPrices?.prices??[];
 const readTime=price.dataUpdatedAt;
 function pricesFor(target:PlatformTextPriceTarget,at:number,allowShared=false) {
  return publishedPrices.filter(item=>item.channel===target.channel&&item.model===target.model&&item.provider===target.provider&&
   item.region===target.region&&item.serviceType===target.serviceType&&item.usageVersion===target.usageVersion&&
   (allowShared||target.channel==="grsai-responses"||item.currency===target.currency)&&
   (!item.platformConnectionId?allowShared:item.platformConnectionId===target.platformConnectionId)&&
   pricePeriod(item,at)==="current");
 }
 const detailResponses=!!detailModel&&!!row&&registeredResponses(row,detailModel.model);
 const matchingPrices=target?pricesFor(target,readTime,!detailResponses):[];
 const linkedPrice=matchingPrices.find(item=>item.id===detailModel?.priceId);
 const fx=price.data?.revision?.payload.platformPrices?.fx??[];
 function hasExchangeRate(currency:string,at:number) {
  return currency==="CNY"||!!currentExchangeRate(fx,currency,at);
 }
 const missingFX=!!linkedPrice&&!hasExchangeRate(linkedPrice.currency,readTime);
 const textRows=list.data.channels.flatMap(channel=>listedTextModels(channel).map(model=>({channel,model})));
 const channelLabels=new Map<string,number>();
 for(const {connection:channel} of list.data.channels) {
  const label=modelChannelLabel(channel.channel,channel.registration?.name);
  channelLabels.set(label,(channelLabels.get(label)??0)+1);
 }
 function channelLabel(channel:PlatformChannelRow["connection"]) {
  const label=modelChannelLabel(channel.channel,channel.registration?.name);
  return (channelLabels.get(label)??0)>1?`${label} · 渠道编号 ${channel.connectionId}`:label;
 }
 const visibleModels=textRows.filter(({model,channel})=>matchesSearch(modelSearch,model.model,channelLabel(channel.connection)));
 const addChannels=list.data.channels.filter(channel=>channel.connection.enabled&&channel.connection.keyPresent&&
  (channel.registeredText&&!channel.registeredText.unavailable?channel.registeredText.models.length<32:
   isResponsesChannel(channel)&&(channel.publication?.textModels?.length??0)<(channel.connection.registration?.template==="grsai-responses-v1"?32:1)));
 const textWrite=list.data.canWrite&&!!member&&!!connection?.enabled;
 function openAIProbeModel(name:string){
  return row&&connection&&(officialText||additionalModel(row,name))?textModels.find(item=>item.model===name):undefined;
 }
 function renderOpenAIProbe(name:string){
  const model=openAIProbeModel(name);
  return model&&connection?<PlatformOpenAITextProbe key={[connection.connectionId,connection.revision,model.version,name].join(":")}
   scope={scope} member={member} connectionId={connection.connectionId} model={name} modelVersion={model.version}
   credentialRevision={connection.revision} canStart={textWrite&&!blocked&&connection.keyPresent}/>:null;
 }
 const modelCapabilities=(detailModel&&row&&connection)?<>
    {!workspace&&<h3 className={styles.detailTitle}>能力配置</h3>}
    <p>{detailResponses?"Responses":"Chat Completions"} · 文本接口；登记不代表已核验。</p>
    <p>目录只提供型号名称。专项能力需有当前渠道和型号的核验记录，启用后需要重新核对企业选用。</p>
    {detailResponses&&!additionalModel(row,detailModel.model)&&([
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
    {!openAIProbeModel(detailModel.model)&&!(bailianText&&list.data.bailianVerificationAvailable)&&<p>当前型号没有可执行的主动测试。</p>}
 </>:null;
 const scopedPriceWrite=textWrite&&!price.isError&&!price.isPending&&price.data?.platformPriceWriteAllowed!==false;
 const evidenceMissing=detailResponses&&!!detailModel&&!row?.verifiedTextModels?.includes(detailModel.model);
 function changeModelSearch(value:string) {
  setModelSearch(value);
  if(detailModel&&connection&&!matchesSearch(value,detailModel.model,channelLabel(connection)))setDetail(undefined);
 }
 function modelStatus(channel:PlatformChannelRow,model:(typeof textRows)[number]["model"]) {
  if(!channel.connection.enabled)return "渠道已停用";
  const responses=registeredResponses(channel,model.model);
  const matches=pricesFor(textPriceTarget(channel,model.model),readTime,!responses);
  const linked=matches.find(item=>item.id===model.priceId);
  if(price.isPending||price.isError)return "参考价待确认";
  if(!linked)return matches.length?"待关联参考价":"待补参考价";
  if(!hasExchangeRate(linked.currency,readTime))return "待补汇率";
  if(responses&&!channel.verifiedTextModels?.includes(model.model))return channel.verifiedOpenAITextProbes?.includes(model.model)?"文字已核验，业务尚未开放":"待核对调用与用途";
  return responses?"已有核对记录":"已关联参考价";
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
 function saveDetails(targetRow:PlatformChannelRow, model:string, priceId:string, selectedOrganizations:string[], expectedRevision:string) {
  const connectionId=targetRow.connection.connectionId;
  const channel={connectionId,priceId,organizations:selectedOrganizations};
  const textModel={model,priceId,organizations:selectedOrganizations};
  const registered=additionalModel(targetRow,model);
  const settings=registered&&opened?.registeredText?{connectionId,expectedConnectionRevision:opened.credentialRevision,...textModel}:undefined;
  if(registered&&!settings)return;
  const responses=registeredResponses(targetRow,model);
  void command.send(root+"/"+connectionId+"/publish",root+"/"+connectionId+(settings?"/registered-text-receipts/":"/receipts/"),{
   expectedRevision,channel:responses?{connectionId,priceId:"",organizations:[]}:channel,...(responses?{textModel}:{}),
   ...(settings?{registeredText:true,expectedConnectionRevision:settings.expectedConnectionRevision}:{}),
  },settings);
 }
 const duplicateText=editor==="text-model"&&!editingText&&textModels.some(item=>item.model===textModelName.trim());
 const textModelPrices=editor==="text-model"&&opened&&row?pricesFor(textPriceTarget(row,textModelName.trim()),opened.at):[];
 const organizationCount=new Set([...(row?.publication?.organizations??[]), ...textModels.flatMap(item=>item.organizations)]).size;
 function openTextModel(target:NonNullable<typeof row>,now:()=>number,name="") {
  setDrafts([]);
  setTextModelName(name);
  openEdit("text-model",target,now,name||undefined);
 }
 const channelPrices=editor==="publish"&&opened&&row?pricesFor(textPriceTarget(row,openAIQueryModel),opened.at,true):[];
 const editorPrices=editor==="text-model"?textModelPrices:channelPrices;
 const missingEditorFX=editorPrices.length>0&&!editorPrices.some(item=>hasExchangeRate(item.currency,readTime));
 const canPriceAccess=!price.isError&&editorPrices.length>0&&!missingEditorFX;
 const access=editor==="organizations"&&detailModel?
  {available:detailResponses?textOrganizations:list.data.organizations,current:detailModel.organizations,canAdd:!!linkedPrice&&!missingFX&&!evidenceMissing&&!price.isError}:
  editor==="publish"?{available:list.data.organizations,current:row?.publication?.organizations??[],canAdd:canPriceAccess}:
  editor==="text-model"&&textView!=="add"?{available:textOrganizations,current:editingText?.organizations??[],
   canAdd:canPriceAccess&&!!row?.verifiedTextModels?.includes(textModelName)}:undefined;
 const invalidAddition=access&&[...selectedAccess].some(org=>!access.current.includes(org)&&(!access.canAdd||!access.available.includes(org)));
 const accessFields=access&&<>
  {missingEditorFX&&<p role="status">缺少有效汇率，请在「参考价格与汇率」中核对。</p>}
  <EnterpriseAccessFields {...access} organizations={organizations} checked={selectedAccess} setChecked={setSelectedAccess}/>
 </>;
 const cannotSubmit=blocked||drifted||duplicateText||!!invalidAddition||!list.data.canWrite||
  (editor==="organizations"||editor==="link-price")&&(!detailModel||!textWrite);
 const imageConfig=imageDefault.data?.result;
 const imageRevision=imageDefault.data?.revision;
 const {imageChannels,imagePrices,pricesFor:pricesForImageChannel}=platformImageSettingsEntries(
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
 if(serviceSetup&&connection?.connectionId===serviceSetup.id&&imageServices.includes(serviceSetup.service)){
  return <div className={styles.stack}>
   <Button type="button" variant="ghost" onClick={()=>setServiceSetup(undefined)}>返回提供方账号</Button>
   <PlatformChannelConfiguration key={serviceSetup.id+":"+serviceSetup.service} scope={scope} member={member}
    imagePurpose={serviceSetup.service==="planning"?"planning":"generation"} imageAccount={serviceSetup.id} imageService={serviceSetup.service}
    disabled={disabled} onSaved={onSaved}/>
  </div>;
 }
 return <><Card className={styles.panel}>
  <h2 ref={detailModel?undefined:focusTitle} tabIndex={-1}>{textView==="channels"&&!channelWorkspace?connection?.registration?.name??title:title}</h2>
  {!imageEdit&&!editor&&commandFeedback}
  {imagePurpose?<div className={styles.stack}>
   {planningImages&&<p>用于判断商品原图可覆盖哪些场景，以及哪些场景需要补图。</p>}
   {!planningImages&&!imageAccount&&(list.data.platformGRSaiImageRegistration||list.data.channels.some(({connection})=>platformProviderImageServices(connection).includes("grsai")))&&<label className={styles.field}>供应商
    <select value={imageProvider} disabled={blocked||!!editor||!!imageEdit}
     onChange={event=>setImageProvider(event.target.value==="grsai"?"grsai":"openai")}>
     <option value="openai">OpenAI</option><option value="grsai">GRSai</option>
    </select>
   </label>}
   <section className={styles.editorRecord} aria-label={imageChannelTitle}>
    <h3>{imageChannelTitle}</h3>
    <p>{imageChannels.length?"已有保存密钥的候选渠道；仍需核对适用参考价和服务配置。":"没有已保存密钥的适用渠道。请到提供方添加账号。"}</p>
    {grsaiImages&&<p>这里仅配置手动生图。专供自动补图的账号不能在此发布。</p>}
    {!imageAccount&&<Button asChild variant="outline"><Link href={providerHref} prefetch={false}>前往提供方管理账号</Link></Button>}
    {imageAccount&&imageConfig?.enabled&&!publishedForAccount&&<p>当前发布项使用另一账号。本次发布才会切换平台配置。</p>}
    {imageAccount&&!price.isPending&&<Link href={platformModelPricesPath} prefetch={false}>维护适用参考价</Link>}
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
  </div>:addingPrice&&target?null:textView==="models"?<>
   {!workspace&&<div className={styles.workspaceHeader}>
    <ModelSearch value={modelSearch} onChange={changeModelSearch}/>
    <div className={styles.actions}>
     <Button variant="outline" onClick={()=>changeTextView("channels")}>{list.data.canWrite?"管理渠道":"查看渠道"}</Button>
     {list.data.canWrite&&<Button disabled={blocked} onClick={()=>changeTextView("add")}>添加型号</Button>}
    </div>
   </div>}
   <div className={workspace?styles.prototypePlatformGrid:detailModel?styles.modelWorkspace:styles.form}>
    <div className={workspace?styles.prototypePlatformList:styles.modelList}>
     {workspace&&<><div className={styles.sectionHeader}><strong>文本模型 <small>{textRows.length}</small></strong>
      {list.data.canWrite&&addChannels.length>0&&<Button variant="outline" disabled={blocked} onClick={()=>changeTextView("add")}>添加型号</Button>}</div>
      <Button variant="ghost" onClick={()=>changeTextView("channels")}>{list.data.canWrite&&!list.data.channels.length?"先添加服务账号":"查看平台服务账号"}</Button>
      <ModelSearch value={modelSearch} onChange={changeModelSearch}/></>}
     {!visibleModels.length&&<p role="status">{textRows.length?"未找到匹配的型号或渠道。":"还没有可显示的文字模型。请先添加服务账号，再从该账号添加型号。"}</p>}
     {visibleModels.map(({channel,model})=>{
      const name=channelLabel(channel.connection);
      return <button type="button" className={styles.modelItem} key={channel.connection.connectionId+":"+model.model}
       aria-label={model.model+" · "+name} aria-pressed={channel===row&&detailModel?.model===model.model}
       onClick={()=>{command.clearFeedback();openDetail(channel,model.model)}}>
       <span><strong>{model.model}</strong><small>{name}</small></span>
       <span className={styles.modelState}>{modelStatus(channel,model)}<small>开放 {model.organizations.length} 家</small></span>
      </button>;
     })}
    </div>
    {detailModel&&row&&connection&&target?<div className={workspace?styles.prototypePlatformDetail:styles.form}>
   <h2 ref={focusTitle} tabIndex={-1}>{detailModel.model}</h2>
   <div className={styles.actions}>
    <Button variant="ghost" onClick={()=>changeTextView("models")}>返回文本型号</Button>
    <Button variant="ghost" onClick={()=>changeTextView("channels",connection.connectionId)}>{workspace?"配置与测试":"管理此渠道"}</Button>
   </div>
   <p>{channelLabel(connection)} · {!connection.enabled?"渠道已停用":connection.keyPresent?"服务密钥已保存":"尚未保存服务密钥"}</p>
   <section className={styles.modelCard} aria-label="型号参考价">
    <h3 className={styles.detailTitle}><Coins size={18} aria-hidden="true"/>模型价格</h3>
    {price.isError?<><p role="alert">暂时无法读取参考价。</p><Button variant="outline" onClick={()=>void price.refetch()}>重新读取参考价</Button></>
     :<p>{price.isPending?"正在读取参考价":linkedPrice?
       `${linkedPrice.currency} / 百万计费单位 · 输入 ${formatCurrencyMicros(linkedPrice.rates.inputText)} · 输出 ${formatCurrencyMicros(linkedPrice.rates.outputText)}`:
       matchingPrices.length?"已有适用参考价，尚未关联":"缺少适用参考价"}</p>}
    {!!linkedPrice&&!price.isError&&<p>有效至 {new Date(linkedPrice.effectiveUntil).toLocaleString("zh-CN",{timeZone:"Asia/Shanghai"})}（北京时间）</p>}
    {missingFX&&!price.isError&&<p role="status">{linkedPrice.currency} 缺少有效汇率，请在「参考价格与汇率」中核对。</p>}
    {scopedPriceWrite&&!linkedPrice&&!detailModel.organizations.length&&!addingPrice&&<Button disabled={blocked}
     onClick={()=>matchingPrices.length?openEdit("link-price",row,Date.now,detailModel.model):setAddingPrice(true)}>
     {matchingPrices.length?"关联参考价":"补参考价"}
    </Button>}
    {!!detailModel.organizations.length&&!linkedPrice&&!price.isPending&&!price.isError&&<p>请到「参考价格与汇率」检查已关联价目。</p>}
   </section>
   {(detailResponses||workspace)&&<section className={styles.modelCard} aria-label="型号调用与用量">
    <h3 className={styles.detailTitle}><Activity size={18} aria-hidden="true"/>用量核对</h3>
    <p>{!detailResponses?"此型号没有独立的用量核对入口。":!evidenceMissing?"已核对这个服务；开放前还会检查企业是否可以用于这项业务。":row.verifiedOpenAITextProbes?.includes(detailModel.model)?
     "文字已核验。业务使用仍需相应的用途、参考价和企业开放。":"尚未确认这个服务能否用于当前任务。"}</p>
    {detailResponses&&<PlatformUsageDetails workspace={workspace} identity={id+":"+connection.revision+":"+detailModel.model}
     hasAction={!!openAIProbeModel(detailModel.model)||bailianText&&!!list.data.bailianVerificationAvailable}>
    {openAIProbeModel(detailModel.model)?renderOpenAIProbe(detailModel.model):
     evidenceMissing&&!(bailianText&&list.data.bailianVerificationAvailable)&&<p>请先由平台维护人员核对该型号的调用和用量，再向企业开放。</p>}
    {bailianText&&list.data.bailianVerificationAvailable&&<BailianVerification key={id+":"+connection.revision}
     scope={scope} member={member} connectionId={connection.connectionId} revision={connection.revision}
     shortTaskAvailable={list.data.bailianShortTaskVerificationAvailable} canStart={textWrite&&!blocked&&connection.keyPresent&&!price.isError&&!!linkedPrice&&!missingFX}/>}
    </PlatformUsageDetails>}
   </section>}
   <section className={styles.modelCard} aria-label="型号开放企业">
    <h3 className={styles.detailTitle}><Building2 size={18} aria-hidden="true"/>企业开放</h3>
    <p>{detailModel.organizations.length?"已向 "+detailModel.organizations.length+" 家企业开放":"未开放"}</p>
    {!!detailModel.organizations.length&&<p>{detailModel.organizations.map(org=>organizations.find(item=>item.id===org)?.name??"企业编号 "+org).join("、")}</p>}
    {!detailModel.organizations.length&&!price.isPending&&!price.isError&&(!linkedPrice||evidenceMissing)&&<p>请先完成{[!linkedPrice&&"参考价关联",evidenceMissing&&"用量核对"].filter(Boolean).join("和")}。</p>}
    {textWrite&&<Button disabled={blocked||(!detailModel.organizations.length&&(!linkedPrice||missingFX||evidenceMissing||price.isError))}
     onClick={()=>openEdit("organizations",row,Date.now,detailModel.model)}>
     {detailModel.organizations.length?"调整开放企业":"选择开放企业"}
    </Button>}
   </section>
   {workspace?<details className={styles.platformModelMore}><summary>能力配置</summary><div className={styles.modelCard} aria-label="型号能力">
    {modelCapabilities}
   </div></details>:<section className={styles.modelCard} aria-label="型号能力">{modelCapabilities}</section>}
    </div>:detail?<p role="alert">该型号已不在当前渠道中，请重新选择。</p>:null}
   </div>
  </>:textView==="add"?<>
   <Button variant="ghost" onClick={()=>changeTextView("models")}>返回文本型号</Button>
   {addChannels.length===0&&<p>暂无可继续添加型号的渠道。请先检查或添加渠道。</p>}
   {addChannels.map(channel=><Button key={channel.connection.connectionId} variant="outline" disabled={blocked}
    onClick={()=>openTextModel(channel,Date.now)}>{channelLabel(channel.connection)}</Button>)}
   <Button variant="outline" onClick={()=>changeTextView("channels")}>管理渠道</Button>
  </>:<div className={channelWorkspace?styles.prototypePlatformGrid:styles.form}>
   {channelWorkspace&&<div className={styles.prototypePlatformList}>
    {initialTextView==="models"&&<Button variant="ghost" onClick={()=>changeTextView("models")}>返回文本型号</Button>}
    <strong>服务提供方</strong>
    {list.data.canWrite&&(allowAccountManagement?<Button variant="outline" disabled={blocked||!member} onClick={openCreate}>添加平台渠道</Button>:
     <Button variant="outline" asChild><Link href={providerHref} prefetch={false}>到提供方管理账号</Link></Button>)}
    {list.data.channels.map(({connection:entry})=>
     <button type="button" className={styles.modelItem} key={entry.connectionId} aria-pressed={entry.connectionId===activeChannel}
      onClick={()=>{command.clearFeedback();selectChannel(entry.connectionId)}}>
      <strong>{channelLabel(entry)}</strong><small>{!entry.enabled?"已停用":entry.keyPresent?"密钥已保存":"尚未保存密钥"}</small>
     </button>)}
    {!list.data.channels.length&&<p role="status">暂无平台渠道。</p>}
    {providers&&<section className={styles.history} aria-label="Brave Search">
     <strong>Brave Search</strong>
     <p>{searchKey.isPending?"正在读取搜索账号。":disabledSearch(searchKey.error)?"当前环境尚未开通联网搜索。":searchKey.isError?"暂时无法确认搜索账号。":searchKey.data?.result.enabled&&searchKey.data.result.keyPresent?"搜索密钥已保存，服务开放另行设置。":searchKey.data?.result.keyPresent?"搜索账号已停用。":"尚未保存搜索密钥。"}</p>
     {!disabledSearch(searchKey.error)&&<Button asChild variant="outline"><Link href={braveHref} prefetch={false}>查看 Brave 搜索账号</Link></Button>}
    </section>}
   </div>}
   {row&&connection&&id?<div className={channelWorkspace?styles.providerDetail:styles.stack}>
   {channelWorkspace&&<h3 ref={focusTitle} tabIndex={-1}>{channelLabel(connection)}</h3>}
   <p>{imageOnly?"GRSai 商品生图":bailianText?"阿里云百炼文本":officialText?"OpenAI 官方文本":grsai?"GRSai 文本":connection.channel==="openai-direct"?"OpenAI 官方":"OpenAI-compatible"} · {!connection.enabled?"已停用":connection.keyPresent?"密钥已保存":"尚未保存密钥"}</p>
   {!imageOnly&&<ProviderTools platform scope={scope} member={member} connection={connection} operations={list.data.providerOperations}
    registered={listedTextModels(row).map(model=>model.model)} disabled={blocked}
    onPick={textWrite&&(responsesText||officialAdditional)&&textModels.length<(fixedText?1:32)?models=>{openTextModel(row,Date.now);setDrafts(models)}:undefined}/>}
   {imageServices.length>0&&<section className={styles.editorRecord} aria-label="图片服务">
    <h4>图片服务</h4>
    <p>{imageOnly?"可以核对手动生图设置。专供自动补图的账号不能用于手动生图。":"保存密钥不等于通过核验或开放。"}</p>
    <div className={styles.actions}>{imageServices.map(service=><Button type="button" key={service} variant="outline"
     disabled={blocked||!connection.enabled||!connection.keyPresent} onClick={()=>setServiceSetup({id,service})}>配置{platformImageServiceLabel[service]}</Button>)}</div>
   </section>}
   {responsesText||officialAdditional?<section aria-label="文本型号">
    {textModels.length===0&&<p>尚未添加文本型号。</p>}
    {textModels.map(item=><div className={styles.history} key={item.model}>
     <strong>{item.model}</strong>
     {row.verifiedOpenAITextProbes?.includes(item.model)&&!row.verifiedTextModels?.includes(item.model)?<p>文字已核验 · 业务尚未开放</p>:
      (!bailianText||!list.data?.bailianVerificationAvailable)&&!row.verifiedTextModels?.includes(item.model)?<p>待核对调用和用量</p>:
      <p>{item.organizations.length>0?"已向 "+item.organizations.length+" 家企业开放":item.priceId?"未开放":"待关联参考价"}</p>}
     {openAIProbeModel(item.model)&&<Button variant="outline" disabled={blocked} onClick={()=>openDetail(row,item.model)}>查看 {item.model} 的核验与用量</Button>}
     {list.data.canWrite&&<Button variant="outline" disabled={blocked||!connection.enabled} onClick={()=>openTextModel(row,Date.now,item.model)}>设置 {item.model}</Button>}
     {bailianText&&list.data?.bailianVerificationAvailable&&<BailianVerification
      key={id+":"+connection.revision} scope={scope} member={member} connectionId={id} revision={connection.revision}
      shortTaskAvailable={list.data.bailianShortTaskVerificationAvailable} canStart={textWrite&&!blocked&&connection.keyPresent&&!price.isError&&pricesFor(textPriceTarget(row,item.model),readTime).some(price=>price.id===item.priceId&&hasExchangeRate(price.currency,readTime))}/>}
    </div>)}
   </section>:null}
   {!responsesText&&!imageOnly&&<p>支持型号 gpt-5.4-mini-2026-03-17 · 已向 {row.publication?.organizations.length??0} 家企业开放</p>}
   <div className={styles.actions}>
    {!channelWorkspace&&<Button variant="outline" onClick={()=>setSelected(undefined)}>返回渠道列表</Button>}
    {list.data.canWrite&&<>
     {(responsesText||officialAdditional)&&<Button disabled={blocked||!connection.enabled||!connection.keyPresent||textModels.length>=(fixedText?1:32)} onClick={()=>openTextModel(row,Date.now)}>添加型号</Button>}
     {!responsesText&&!imageOnly&&<Button disabled={blocked||!connection.enabled} onClick={()=>openEdit("publish",row,Date.now)}>设置开放企业与价目</Button>}
     {allowAccountManagement?<><Button variant="outline" disabled={command.blocked} onClick={()=>openEdit("rotate",row,Date.now)}>{connection.enabled?"更换服务密钥":"重新填写密钥"}</Button>
      {connection.enabled&&<Button variant="outline" disabled={command.blocked} onClick={()=>openEdit("disable",row,Date.now)}>停用渠道</Button>}</>:
      <Button asChild variant="outline"><Link href={providerViewHref({step:"detail",connectionId:id})} prefetch={false}>管理此账号</Link></Button>}
    </>}
   </div>
  </div>:channelWorkspace?null:<>
    <Button variant="ghost" onClick={()=>changeTextView("models")}>返回文本型号</Button>
    {list.data.canWrite&&(allowAccountManagement?<Button disabled={command.blocked||!member} onClick={openCreate}>添加平台渠道</Button>:
     <Button asChild variant="outline"><Link href={providerHref} prefetch={false}>到提供方管理账号</Link></Button>)}
    {list.data.channels.length===0&&<p>暂无平台渠道。</p>}
    {list.data.channels.map(({connection,publication})=><div className={styles.history} key={connection.connectionId}>
     <Button variant="outline" onClick={()=>setSelected(connection.connectionId)}>{channelLabel(connection)}</Button>
     <p>{!connection.enabled?"已停用":(publication?.organizations.length||publication?.textModels?.some(item=>item.organizations.length>0))?"已开放":"待发布"}</p>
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
  {editor==="text-model"&&!opened?.model&&row&&connection&&id?<AccountDialog title="添加文本型号" onClose={()=>{setEditor(undefined);if(textView==="add")changeTextView("models")}}>
   {commandFeedback}
   {textView==="add"&&<ProviderTools platform scope={scope} member={member} connection={connection} operations={list.data.providerOperations}
    registered={textModels.map(model=>model.model)} disabled={blocked||drifted} onPick={models=>setDrafts(models)}/>}
   {drifted&&<p role="status">渠道已更新，请在型号列表中查看最新配置。</p>}
   <DraftRegistration key={JSON.stringify([id,connection.revision,scope.userId,scope.organizationId,member,drafts])}
    connection={connection} revision={opened?.revision??row.revision} initial={drafts} existing={textModels.map(model=>model.model)}
    dynamic={!!opened?.registeredText} disabled={blocked||drifted||!textWrite||!connection.keyPresent||!!row.registeredText?.unavailable}
    register={(model,revision)=>command.providerModel(id,connection.revision,revision,model,opened?.registeredText?"openai-responses-v1":connection.registration!.template,"register",opened?.registeredText)}
    refresh={async added=>{
     const channels=await list.refetch();if(channels.error)throw channels.error;await onSaved();
     const latest=channels.data?.channels.find(item=>item.connection.connectionId===id);
     if(textView==="add"&&added&&latest&&listedTextModels(latest).some(item=>item.model===added)){
      setEditor(undefined);setModelSearch("");openDetail(latest,added);
     }
    }}
    close={()=>{setEditor(undefined);if(textView==="add")changeTextView("models")}}/>
  </AccountDialog>:editor&&<AccountDialog title={{create:"添加平台渠道",publish:"设置开放企业与价目",
    "text-model":editingText?"设置文本型号":"添加文本型号","link-price":"关联参考价",organizations:"确认开放范围",rotate:"保存新密钥",disable:"停用平台渠道"}[editor]} onClose={()=>setEditor(undefined)}>
   <form className={styles.form} onSubmit={event=>{
    event.preventDefault();
    if(cannotSubmit)return;
    const form=event.currentTarget,data=new FormData(form);
    const keyInput=form.elements.namedItem("apiKey") as HTMLInputElement|null;
    const apiKey=keyInput?.value;
    if(editor==="create"){
     if(!allowAccountManagement||template==="platform-grsai-product-image-v1"&&!list.data?.platformGRSaiImageRegistration)return;
     void command.send(root+"/create",root+"/create/receipts/",{name:String(data.get("name")).trim(),template,baseUrl:data.get("baseUrl")||undefined,apiKey});
    }
    else if(id&&connection&&row&&opened) {
     if(editor==="link-price"||editor==="organizations"||editor==="text-model"||editor==="publish") {
      const model=editor==="text-model"?textModelName.trim():editor==="publish"?openAIQueryModel:detailModel?.model;
      if(!model||!textWrite)return;
      const selectedOrganizations=editor==="link-price"?(detailModel?.organizations??[]):[...selectedAccess];
      const retainedPrice=editor==="publish"&&!selectedOrganizations.length?row.publication?.priceId:"";
      const selectedPrice=editor==="organizations"?detailModel?.priceId:String(data.get("price")||retainedPrice||"");
      if(selectedPrice===undefined)return;
      const at=Date.now();
      if((editor==="link-price"||selectedOrganizations.length>0)&&(price.isError||
        !pricesFor(textPriceTarget(row,model),at,!registeredResponses(row,model)).some(item=>item.id===selectedPrice&&
          (!selectedOrganizations.length||hasExchangeRate(item.currency,at))))){
       setPriceUnavailable(true);
       void price.refetch();
       return;
      }
      setPriceUnavailable(false);
      saveDetails(row,model,selectedPrice,selectedOrganizations,opened.revision);
     }
     else if(editor==="rotate"||editor==="disable")void command.send(root+"/"+id+"/credentials",root+"/"+id+"/credentials/receipts/",{expectedRevision:opened.credentialRevision,action:editor==="rotate"?"set-key":"disable",apiKey});
    }
    if(keyInput)keyInput.value="";
   }}>
    {editor==="create"&&<>
     <label className={styles.field}>渠道名称<input name="name" required maxLength={128} placeholder={template==="platform-grsai-product-image-v1"?"GRSai 商品生图":undefined}/></label>
     {imagePurpose!=="generation"&&<label className={styles.field}>提供方<select value={template} onChange={event=>setTemplate(event.target.value)}>
      <option value="openai-mini-v1">OpenAI 官方</option>
      {!planningImages&&<option value="openai-compatible-mini-v1">OpenAI-compatible</option>}
      {list.data.openAIResponsesRegistration&&<option value="openai-responses-v1">OpenAI 官方文本（gpt-6.2-sol）</option>}
      {providers&&list.data.platformGRSaiImageRegistration&&<option value="platform-grsai-product-image-v1">GRSai 商品生图（手动）</option>}
      {list.data.grsaiResponsesRegistration&&<option value="grsai-responses-v1">{planningImages?"GRSai":"GRSai 文本"}</option>}
      {list.data.bailianResponsesRegistration&&<option value="bailian-responses-v1">{planningImages?"阿里云百炼":"阿里云百炼文本（Qwen4-Max）"}</option>}
     </select></label>}
     {!imagePurpose&&<CommonModelProviders chooseOpenAI={()=>setTemplate("openai-mini-v1")} chooseBailian={list.data.bailianResponsesRegistration?()=>setTemplate("bailian-responses-v1"):undefined}/>}
     {template==="bailian-responses-v1"?<div className={styles.field}><label htmlFor={workspaceField}>北京业务空间地址</label>
      <input key={template} id={workspaceField} name="baseUrl" required type="url" placeholder="https://workspace.cn-beijing.maas.aliyuncs.com" aria-describedby={workspaceHelp}/>
      <small id={workspaceHelp}>在百炼控制台切到北京地域，打开「业务空间管理」，复制完整 HTTPS 服务地址。不要只填写空间 ID 或通用 DashScope API 地址。</small>
     </div>:template==="openai-compatible-mini-v1"?<label className={styles.field}>服务地址<input key={template} name="baseUrl" required type="url" placeholder="https://example.com/v1"/></label>:<p>服务地址 {template==="platform-grsai-product-image-v1"?grsaiChinaImageURL:template==="grsai-responses-v1"?"https://grsaiapi.com/v1":"https://api.openai.com/v1"}</p>}
    </>}
    {(editor==="create"||editor==="rotate")&&<label className={styles.field}>服务密钥<input key={editor==="create"?template:editor} name="apiKey" required type="password" autoComplete="new-password" maxLength={4096}/></label>}
    {editor==="publish"&&<>
     <p>型号 {openAIQueryModel} · {connection&&channelLabel(connection)}</p>
     <label className={styles.field}>适用参考价<select name="price" defaultValue={row?.publication?.priceId??""}>
      <option value="">请选择参考价</option>
      {channelPrices.map(item=><option value={item.id} key={item.id}>{item.id} · {item.currency} · 输入 {formatCurrencyMicros(item.rates.inputText)}／输出 {formatCurrencyMicros(item.rates.outputText)}</option>)}
     </select></label>
     {channelPrices.length===0&&<p>请先在参考价格与汇率区发布适用价目。</p>}
     {accessFields}
     <p>取消勾选并保存会停止向对应企业开放。</p>
    </>}
    {editor==="text-model"&&<>
     {connection&&<p>渠道 {channelLabel(connection)}</p>}
     {(editingText||fixedText)?<p>型号 {textModelName}</p>:
      <label className={styles.field}>准确型号<input required maxLength={128} value={textModelName} onChange={event=>{setTextModelName(event.target.value);setSelectedAccess(new Set())}}/></label>}
     {textView!=="add"&&<><label className={styles.field}>适用参考价<select key={textModelName} name="price" defaultValue={editingText?.priceId??""}>
      <option value="">尚未关联</option>
      {editingText?.priceId&&!textModelPrices.some(item=>item.id===editingText.priceId)&&
       <option value={editingText.priceId}>{editingText.priceId}（当前不可用）</option>}
      {textModelPrices.map(item=><option value={item.id} key={item.id}>{item.id} · {item.currency} · 输入 {formatCurrencyMicros(item.rates.inputText)}／输出 {formatCurrencyMicros(item.rates.outputText)}</option>)}
     </select></label>
     {textModelPrices.length===0&&<p>可先保存型号，之后在参考价格与汇率区补齐价目。</p>}
     {!row?.verifiedTextModels?.includes(textModelName)&&<p>缺少适用的调用和用途核验。可先保存价格或撤回开放，暂不能新增企业。</p>}
     {accessFields}
     <p>开放前会核对该型号的调用、用量和费率。取消勾选并保存会撤下该企业的使用权限。</p></>}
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
     <p>开放后，所选企业可以自行选用 {detailModel.model} · {connection&&channelLabel(connection)}。取消勾选并保存会收回相应企业的访问。</p>
     {(!linkedPrice||missingFX||price.isError)&&<p role="status">参考价或汇率暂不可用。当前只能撤下全部开放范围。</p>}
     {accessFields}
    </>}
    {editor==="disable"&&<p>该渠道当前向 {organizationCount} 家企业开放。停用后，已选用的企业需要切换。</p>}
    {commandFeedback}
    <div className={styles.actions}>
     <Button type="button" variant="outline" onClick={()=>setEditor(undefined)}>取消</Button>
     {duplicateText&&<p role="alert">该型号已添加，请从型号列表打开设置。</p>}
     {priceUnavailable&&<p role="alert">参考价或汇率暂不可用，请核对价格与汇率或调整开放范围。</p>}
     {drifted&&<p role="alert">此渠道已有更新，请关闭后重新打开。</p>}
     {invalidAddition&&<p role="alert">开放条件已变化，请取消不符合条件的新增企业后再保存。</p>}
     <Button type="submit" disabled={cannotSubmit}>{editor==="disable"?"确认停用":editor==="publish"||editor==="organizations"?
      "保存开放范围":editor==="link-price"?"确认关联参考价":"保存"}</Button>
    </div>
   </form>
  </AccountDialog>}
 </Card>
 {renderTextPrice?.(addingPrice?target:null,refreshPrice,closePrice,connection&&channelLabel(connection))}
 </>;
}
