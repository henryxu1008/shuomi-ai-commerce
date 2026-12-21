"use client";

import {formatMicropoints} from "@/lib/contracts/ai-points";
import Image from "next/image";
import Link from "next/link";
import {useCallback,useEffect,useMemo,useRef,useState} from "react";
import {z} from "zod";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Select} from "@/components/ui/select";
import {Input} from "@/components/ui/input";
import {ResourceDialog} from "../resources/resource-dialog";
import {SkillPicker,ImageMethodSummary} from "../skills/skill-picker";
import type {SkillSelection} from "@/lib/contracts/skill";
import {SourceImageUploader} from "../collections/source-image-uploader";
import {configurationRequest} from "@/lib/api/agent-configuration";
import {catalogEntrySchema} from "@/lib/contracts/agent-configuration";
import {executionModeLabels} from "../agents/execution-mode-settings";
import {executionModeViewSchema} from "@/lib/contracts/execution-mode";
import {useConfigurationRead} from "../agents/agent-configuration-hooks";
import {imageTemplatesPageSchema,imageTemplateSchema,carouselTasks,detailTasks,type ImageAgentTemplate} from "@/lib/contracts/image-set-configuration";
import {genericImagePresetForSkill,matchesGenericImagePreset} from "@/lib/image-template-presets";
import {ImageSetError,imageSetRequest,type ImageSetScope} from "@/lib/api/product-image-set";
import {isAcquisitionUUID} from "@/lib/contracts/product-acquisition";
import {imageMemberDefaultTemplateSchema,imageMemberSettingsSchema,imageMemberTemplatesSchema,imageSetApprovalSchema,imageSetRunSchema,imageSetSourcesSchema,imageSetRecentSchema,imageSetInventorySchema,imageSetPreviewSchema,imageSetAcceptedSchema,imageSetRequirementsSchema,imageSetRequestSchema,imageCompositionSchema,managedImageSetOriginalPath,maxImageSetImages,imageAbilityCharge,imageProviderName,providerImageUsageUnit,type ImageSetRun,type ImageSetPrepare,type ImageSetChoice,type ImageSetSelection,type ImageSetRequirements,type ImageSetInventory,type ImageRouteSelection} from "@/lib/contracts/product-image-set";

import {ImagePlanRoutePicker} from "./image-plan-route-picker";
import {ImageTextCopy,imageTextLanguageNames} from "./image-text-copy";
import {ProductImageDelivery} from "./product-image-delivery";
import {ProductImageAnalysisPanel} from "./product-image-analysis-panel";
import {ModelServicesLink} from "../account/model-services-link";

type Props={initialImageTaskId?:string;guidedReuse?:boolean;ownProduct?:boolean;colorGroupsAvailable?:boolean;translationItemId?:string;kind:ImageSetScope["kind"];contextId:string;target?:ImageSetPrepare["target"];originalVersion?:string;effectiveVersion?:string;applyReceiptId?:string;onSaved?:()=>void;initialRunId?:string;initialSkill?:SkillSelection};
type RunImageTemplate=Pick<ImageAgentTemplate,"image"|"targetPlatform"|"templateId"|"version">&{name?:string};
const imageActions={
 prepare:"准备图片计划",regenerate:"重新准备图片计划",confirm:"确认生成图片",
 approve:"批准并保存素材",cancel:"取消剩余工作",recover:"核实原调用",
 resume:"继续原任务的待处理操作",restart:"恢复原失败任务",
};
type Intent={action:keyof typeof imageActions;runId?:string;requestKey?:string;body:unknown};
const changedIntent="其他页面已更新原操作，请刷新后核实。";

// A product can have many runs. Only the exact displayed target can be acted upon.
function matchesImageCommand(command:Intent,run:ImageSetRun|undefined){
 if(command.action==="prepare")return !command.runId;
 if(!run||run.runId!==command.runId||imageIntentTargetsReleasedRun(command,run))return false;
 const body=command.body as {actionId:string;planRevision:number;planDigest:string;quoteDigest:string;resultDigest:string;slotId:string;attempt:number};
 if(command.action==="regenerate"){
  const plan=command.body as ImageSetPrepare;
  return run.generationAllowed&&run.executionMode!=="read_only"&&!run.pendingCommand&&
   (plan.colorRework?run.colorReworkAvailable:run.regenerationAvailable)&&
   plan.target.Platform===run.plan.Target.Platform&&
   (!plan.template||plan.template.templateId===run.template?.templateId&&plan.template.revision===run.template.revision)&&
   (!plan.effectiveCatalogVersion||plan.effectiveCatalogVersion===run.plan.Source.EffectiveVersion)&&
   plan.applyReceiptId===run.plan.Source.ApplyReceiptID&&
   (!plan.selectedTaskIds||plan.selectedTaskIds.every(id=>run.slots.some(slot=>slot.slotId===id)));
 }
 if(command.action==="resume")return run.pendingCommand?.ActionID===body.actionId&&
  run.pendingCommand.Phase!=="approval.not_saved"&&run.pendingCommand.Phase!=="cancel.recovery";
 if(run.planRevision!==body.planRevision)return false;
 switch(command.action){
  case "cancel":return !run.pendingCommand&&!["completed","failed","cancelled"].includes(run.status);
  case "restart":return run.status==="failed"&&run.generationAdmitted&&!run.regenerationAvailable&&!run.pendingCommand&&
   run.planDigest===body.planDigest&&run.quoteDigest===body.quoteDigest;
  case "confirm":return run.planDigest===body.planDigest&&run.quoteDigest===body.quoteDigest&&
   (!run.confirmationActionId||run.confirmationActionId===body.actionId)&&
   !["completed","cancelled"].includes(run.status)&&(run.generationAdmitted||run.generationAllowed&&run.executionMode!=="read_only");
  case "approve":return run.generationAllowed&&run.executionMode!=="read_only"&&run.approvalAvailable&&body.resultDigest===run.resultDigest&&
   (!run.pendingCommand||run.pendingCommand.ActionID===body.actionId);
  case "recover":return run.status==="blocked"&&hasRecoveryEffect(run,body.slotId,body.attempt)&&
   !run.outputRecoverySummary?.slots.some(slot=>slot.slotId===body.slotId&&slot.attempt===body.attempt&&slot.unavailable)&&
   !run.outputRecoverySummary?.releasedSlots?.some(slot=>slot.slotId===body.slotId&&slot.attempt===body.attempt);
 }
}
type RetainedRequest={key:string;raw:string;intent:Intent;reason?:"IMAGE_ROUTE_CHANGED"};
type PhotoView={url:string;label:string;width?:number;height?:number};
type ChoiceView={key:string;url:string;label:string;choice:ImageSetChoice};
const stateNames:Record<string,string>={awaiting_plan_approval:"等待确认生成",executing:"生成中",evaluating:"处理结果中",repairing:"处理结果中",awaiting_final_approval:"等待人工选择",blocked:"已阻止",completed:"已保存正式素材",failed:"生成失败",cancelled:"已取消",pending:"等待执行",accepted:"已生成",rejected:"失败"};
const reasons:Record<string,string>={COLOR_IMAGE_REWORK_CONFIRMED:"这个图位已有一次确认的返工，请查看原任务。",IMAGE_ROUTE_CHANGED:"所选图片模型版本已不可用，请重新读取并显式选择模型后准备新计划。原任务和准确技能版本保留，不会自动改用其他模型。",IMAGE_TEXT_REVIEW_CHANGED:"审核译文已变化或不可用于本次图片，请重新读取并确认文案后准备计划；原请求和准确技能版本已保留。",IMAGE_METHOD_UNAVAILABLE:"所选图片技能版本已不可用，请重新选择或明确不使用技能，再准备新计划。原请求仍可核实。",OUTCOME_UNKNOWN:"本次请求结果尚未确认，请核实原请求。",IMAGE_UNAVAILABLE:"当前图片执行或依赖不可用。",IMAGE_AGENT_DISABLED:"请先由管理员启用商品图片智能体。",IMAGE_BLOCKED:"当前素材、任务依据或平台位置不满足要求，请核实后重新准备。",IMAGE_CONFIGURATION_CHANGED:"配置已变化，请重新读取并准备计划。",IMAGE_CONFLICT:"原任务或版本已变化，请读取当前结果。",IMAGE_SELECTION_CHANGED:"正式图片集合或规则已变化，请刷新后重新选择。",FORBIDDEN:"当前身份没有这项操作的权限。",IMAGE_ASSETS_NOT_READY:"图片或结算依据尚未收束，请继续核实原任务。",IMAGE_NOT_FOUND:"原请求暂未找到，请保留原编号继续核实。"};
const labels=new Map<string,string>([...carouselTasks,...detailTasks].map(task=>[task.purpose,task.label]));

function ownedImageSourcesReady(template:Pick<ImageAgentTemplate,"image">,tasks:string[],sources:Pick<ImageSetPrepare,"sharedOriginalIds"|"carouselOriginalIds"|"detailOriginalIds">){
 if(template.image.shareOriginals)return sources.sharedOriginalIds?.length===1;
 const usesCarousel=template.image.carousel.some(task=>tasks.includes(task.id));
 const usesDetail=template.image.detail.some(task=>tasks.includes(task.id));
 return (!usesCarousel||sources.carouselOriginalIds?.length===1)&&(!usesDetail||sources.detailOriginalIds?.length===1);
}

export function ProductImageSetPanel(props:Props){
 const context=useWorkbenchContext(),userId=context.user?.id,organizationId=context.effectiveOrganization?.id;
 if(!userId||!organizationId||context.isSwitching||context.isLoading||context.error||context.blockingError||context.selectionRequired)return null;
 const permissions=context.permissions??[];
 const memberRead=props.kind!=="acquisition"&&!!props.ownProduct&&props.target?.Platform!=="shein"&&
  !permissions.includes("workbench.agent.read")&&!permissions.includes("workbench.agent.configure");
 return <div className="space-y-4">{!props.guidedReuse&&<ProductImageAnalysisPanel kind={props.kind} contextId={props.contextId}/>}{permissions.includes("listingkit.image_agent.read")&&<ScopedImageSetPanel key={`${userId}:${organizationId}:${props.kind}:${props.contextId}:${props.initialRunId}:${permissions.join(",")}`} {...props} memberRead={memberRead} imageWriteAllowed={permissions.includes("listingkit.image_agent.write")} scope={{userId,organizationId,kind:props.kind,contextId:props.contextId}}/>}</div>;
}

function ScopedImageSetPanel({initialImageTaskId,guidedReuse=false,ownProduct=false,scope,memberRead,imageWriteAllowed,colorGroupsAvailable,target,originalVersion,effectiveVersion,applyReceiptId,onSaved,initialRunId,initialSkill,translationItemId}:Props&{scope:ImageSetScope;memberRead:boolean;imageWriteAllowed:boolean}){
 const context=useWorkbenchContext();
 const manualControls=useRef<HTMLDetailsElement>(null);
 const [modeNonce,setModeNonce]=useState(0);
 const [memberSettings,setMemberSettings]=useState<z.infer<typeof imageMemberSettingsSchema>>();
 const configuredMode=useConfigurationRead(scope,"execution-modes/registered_agent/product.image.agent",executionModeViewSchema,modeNonce,!memberRead);
 const executionMode=memberRead?memberSettings?.mode:configuredMode.data;
 const memberModeNonce=memberRead?modeNonce:0;
 const storageKey=`product-image-set:${scope.userId}:${scope.organizationId}:${scope.kind}:${scope.contextId}`;
 const active=useRef(true),flight=useRef(false),abort=useRef<AbortController|null>(null);
 const savedCallback=useRef(onSaved),notified=useRef("");
 const restoredRun=useRef(""),rulesBinding=useRef(""),readVersion=useRef(0);
 const runTemplateBinding=useRef(""),runSourceBinding=useRef("");
 const templateEdited=useRef(false);
 const [templateNotice,setTemplateNotice]=useState("");
 useEffect(()=>{savedCallback.current=onSaved},[onSaved]);
 const [entry,setEntry]=useState<z.infer<typeof catalogEntrySchema>>(),[templates,setTemplates]=useState<ImageAgentTemplate[]>([]),[cursor,setCursor]=useState("");
 const [template,setTemplate]=useState<ImageAgentTemplate>(),[sources,setSources]=useState<z.infer<typeof imageSetSourcesSchema>>(),[run,setRun]=useState<ImageSetRun>();
 const [freshPlan,setFreshPlan]=useState(false);
 const [routeDraft,setRouteDraft]=useState<ImageRouteSelection|null|undefined>(),[routeValid,setRouteReady]=useState(false),[routeNonce,setRouteNonce]=useState(0);
 const [outdatedReferencePlans,setOutdatedReferencePlans]=useState<ReadonlySet<string>>(()=>new Set());
 const outdatedReferencePlan=!!run&&outdatedReferencePlans.has(run.planDigest);
 const invalidateReferencePreview=useCallback(()=>{
  if(run?.status==="awaiting_plan_approval"&&run.plan.PerSlotReferences){
   setOutdatedReferencePlans(previous=>previous.has(run.planDigest)?previous:new Set([...previous,run.planDigest]));
  }
 },[run]);
 const selectRoute=useCallback((route:ImageRouteSelection|null)=>{
  if(route?.BindingID!==run?.plan.Route?.BindingID||route?.RevisionID!==run?.plan.Route?.RevisionID)invalidateReferencePreview();
  setRouteDraft(route);
 },[run?.plan.Route,invalidateReferencePreview]);
 const [separatePlanFrom,setSeparatePlanFrom]=useState("");
 const [selectedOwnedRoute,setSelectedOwnedRoute]=useState(false),[managedRoute,setManagedRoute]=useState<"grsai"|"openai"|"bailian"|"image">(),[selectedPlatformDefault,setSelectedPlatformDefault]=useState(false);
 const [maximumReferences,setMaximumReferences]=useState(1);
 const onOwnedSelection=useCallback((owned:boolean,provider:"grsai"|"openai"|"bailian"|"image"|undefined,platformDefault:boolean,maximum:number)=>{setSelectedOwnedRoute(owned);setManagedRoute(provider);setSelectedPlatformDefault(platformDefault);setMaximumReferences(maximum)},[]);
 const [originalOverrides,setOriginalOverrides]=useState<Record<string,string[]>>({});
 const [reworkOriginals,setReworkOriginals]=useState<Record<string,string[]>>({});
 const routeRun=useRef("");
 const [textDraft,setTextDraft]=useState<{key:string;tasksKey:string;value:ImageSetPrepare["text"]|null}>();
 const [runTemplate,setRunTemplate]=useState<RunImageTemplate>();
 const [runSources,setRunSources]=useState<z.infer<typeof imageSetSourcesSchema>>();
 const [method,setMethod]=useState<SkillSelection|undefined>(initialSkill),[methodReady,setMethodReady]=useState(!initialSkill);
 const initialPreset=genericImagePresetForSkill(initialSkill),hasInitialSkill=!!initialSkill;
 const onMethodChange=useCallback((value:SkillSelection|undefined,ready:boolean)=>{setMethod(value);setMethodReady(ready)},[]);
 const [priorRuns,setPriorRuns]=useState<ImageSetRun[]>([]);
 const [recent,setRecent]=useState<z.infer<typeof imageSetRecentSchema>["items"]>([]),[inventory,setInventory]=useState<ImageSetInventory>();
 const [recentCursor,setRecentCursor]=useState("");
 const [recentUnavailable,setRecentUnavailable]=useState(0);
 const [requirements,setRequirements]=useState<ImageSetRequirements>(),[platform,setPlatform]=useState<"product"|"shein">("product");
 const [restoredTarget,setRestoredTarget]=useState<ImageSetPrepare["target"]>();
 const editorTarget=restoredTarget??target;
 const [shared,setShared]=useState<string[]>([]),[carousel,setCarousel]=useState<string[]>([]),[detail,setDetail]=useState<string[]>([]),[tasks,setTasks]=useState<string[]>([]);
 const [groupByColor,setGroupByColor]=useState(false);
 const [colorOption,setColorOption]=useState("");
 const [colorOriginals,setColorOriginals]=useState<Record<string,string>>({});
 const selectedColorOption=sources?.colorOptions?.find(option=>option.name===colorOption);
 const colorImages=selectedColorOption?{option:selectedColorOption.name,groups:selectedColorOption.groups.map(group=>({color:group.value,originalId:colorOriginals[group.value]??""}))}:undefined;
 const colorGroupsReady=!!colorImages&&colorImages.groups.every(group=>!!group.originalId);
 const colorTemplateReady=template?.image.shareOriginals===true;
 const colorImageCount=(colorImages?.groups.length??0)*tasks.length;
 const colorImageCountReady=colorImageCount>0&&colorImageCount<=maxImageSetImages;
 const [positions,setPositions]=useState<NonNullable<ImageSetPrepare["officialPlacements"]>>({});
 const [colorReworkDraft,setColorReworkDraft]=useState<{runId:string;slotId:string;composition:string;originalIds?:string[]}>();
 const [selected,setSelected]=useState<ChoiceView[]>([]),[regenerate,setRegenerate]=useState<string[]>([]);
 const [intent,setIntent]=useState<Intent|null>(null),[busy,setBusy]=useState(false),[loading,setLoading]=useState(true),[error,setError]=useState(""),[message,setMessage]=useState("");
 const savedIntentRaw=useRef<string|null>(null);
 const [unreadableRun,setUnreadableRun]=useState(false);
 const [retainedRequests,setRetainedRequests]=useState<RetainedRequest[]>([]);
 const routeRejectedPlan=!!run&&retainedRequests.some(record=>{const body=record.intent.body as {planRevision?:number;planDigest?:string;quoteDigest?:string};return record.reason==="IMAGE_ROUTE_CHANGED"&&record.intent.action==="confirm"&&record.intent.runId===run.runId&&body.planRevision===run.planRevision&&body.planDigest===run.planDigest&&body.quoteDigest===run.quoteDigest});
 const rejectedPreparations=retainedRequests.filter(record=>record.reason!=="IMAGE_ROUTE_CHANGED"&&record.intent.action==="prepare");
 const needsPreparationReview=rejectedPreparations.length>0;
 const textKey=JSON.stringify([sources?.source,template?.templateId,template?.version,template?.image.language,rejectedPreparations.map(record=>record.key),needsPreparationReview?tasks:null]);
 const textSelection=textDraft?.key===textKey?textDraft.value?.mode==="reviewed"&&textDraft.tasksKey!==JSON.stringify(tasks)?null:textDraft.value:needsPreparationReview?null:{mode:"none" as const};
 const rejectedRegenerations=retainedRequests.filter(record=>record.reason!=="IMAGE_ROUTE_CHANGED"&&record.intent.action==="regenerate"&&record.intent.runId===run?.runId);
 const needsRegenerationReview=rejectedRegenerations.length>0;
 const regenerationTextKey=JSON.stringify([run?.runId,run?.plan.Source,run?.template,regenerate,rejectedRegenerations.map(record=>record.key)]);
 const [regenerationTextDraft,setRegenerationTextDraft]=useState<{key:string;value:ImageSetPrepare["text"]|null}>();
 const regenerationTextSelection=regenerationTextDraft?.key===regenerationTextKey?regenerationTextDraft.value:null;
 const correctingRegeneration=needsRegenerationReview&&!!run?.regenerationAvailable&&regenerate.length>0;
 const [photo,setPhoto]=useState<PhotoView>();
 const [preview,setPreview]=useState<{command:ImageSetSelection;digest:string}|null>(null);
 const [mediaBlocked,setMediaBlocked]=useState(false);
 const blockMedia=useCallback((blocked:boolean)=>setMediaBlocked(blocked),[]);
 const {userId,organizationId,kind,contextId}=scope;
 const stableScope=useMemo(()=>({userId,organizationId,kind,contextId}),[userId,organizationId,kind,contextId]);
 const settingsQuery=useMemo(()=>{
  const query=new URLSearchParams();
  if(effectiveVersion)query.set("effectiveCatalogVersion",effectiveVersion);
  if(applyReceiptId)query.set("applyReceiptId",applyReceiptId);
  return query.toString();
 },[effectiveVersion,applyReceiptId]);
 const sourcesQuery=useMemo(()=>{
  const query=new URLSearchParams(settingsQuery);
  if(originalVersion&&scope.kind==="own_product")query.set("originalCatalogVersion",originalVersion);
  return query.toString();
 },[settingsQuery,originalVersion,scope.kind]);
 const readTemplatesPage=useCallback((cursor:string,signal?:AbortSignal)=>{
  if(memberRead){
   const query=new URLSearchParams(settingsQuery);
   if(cursor)query.set("cursor",cursor);
   return imageSetRequest(stableScope,"member-templates",imageMemberTemplatesSchema,{query:query.toString(),signal});
  }
  return configurationRequest(stableScope,`product.image.agent/templates?pageSize=1${cursor?"&cursor="+encodeURIComponent(cursor):""}`,imageTemplatesPageSchema,{signal});
 },[memberRead,settingsQuery,stableScope]);
 const locked=busy||!!intent||mediaBlocked;
 const colorRework=run?.plan.Regeneration?.ColorRework;
 const colorReworkNotSaved=run?.pendingCommand?.Phase==="approval.not_saved";
 const cancellationReceipt=run?.pendingCommand?.Kind==="cancel"?run.pendingCommand:null;
 const cancellationReconciling=cancellationReceipt?.Phase==="cancel.recovery";
 const [acceptedCancellation,setAcceptedCancellation]=useState<string>();
 const matchesReworkHead=colorRework&&inventory?.target.head.action_id===colorRework.Head.action_id&&
  inventory.target.head.payload_hash===colorRework.Head.payload_hash&&inventory.target.approval_action_id===colorRework.Head.action_id;
 const originRunId=colorRework?run?.plan.Regeneration?.RunID:undefined;
 const unresolvedRun=!run?.releaseSummary&&(!!run?.pendingCommand||!!run?.recoverableEffects?.length||!!run?.outputRecoverySummary);
 const releasedIntent=!!intent&&imageIntentTargetsReleasedRun(intent,run);
 const executionDisabled=run?.modeUnavailableReason==="EXECUTION_DISABLED";
 const activation=memberRead?memberSettings?.activation:entry?.agent.activation;
 const canReadQuote=memberRead?activation==="ENABLED":!!entry?.canUse;
 // A restored run can be visible before the route picker has even mounted.
 const showRoutePicker=!loading&&canReadQuote&&!!(sources||runSources);
 const routeReady=showRoutePicker&&routeValid;
 const mayStartSeparatePlan=imageWriteAllowed&&!executionDisabled&&activation==="ENABLED"&&canReadQuote&&
  !!executionMode&&executionMode.mode!=="read_only"&&kind==="supply"&&platform==="product"&&
  run?.status==="blocked"&&run.generationAdmitted&&run.unitVersion===providerImageUsageUnit&&
  run.slots[0]?.recipe.Quote.Model==="gpt-image-2.6"&&run.plan.Target.Platform==="product"&&
  !colorRework&&!run.pendingCommand&&!run.releaseSummary&&!run.outputRecoverySummary&&
  !!run.recoverableEffects?.some(effect=>effect.Code==="slot_provider_outcome_unknown");
 const editingSeparatePlan=mayStartSeparatePlan&&separatePlanFrom===run?.runId;
 const canPrepareFromCurrentRun=!unresolvedRun||editingSeparatePlan&&!!routeDraft&&managedRoute==="grsai";
 const differentRun=!!intent?.runId&&!!run&&intent.runId!==run.runId;
 function maySubmit(command:Intent,current:ImageSetRun|undefined){
  if(!imageWriteAllowed||current?.modeUnavailableReason==="EXECUTION_DISABLED"||command.runId&&unreadableRun)return false;
  if(command.action==="prepare"||command.action==="regenerate"){
   const plan=command.body as ImageSetPrepare;
   if(!canReadQuote||activation!=="ENABLED"||!executionMode||executionMode.mode==="read_only"||
      executionMode.revision!==plan.expectedModeRevision)return false;
  }
  return matchesImageCommand(command,current);
 }
 const canReplayIntent=!!intent&&maySubmit(intent,run);
 const readOnlyIntent=!canReplayIntent;
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!flight.current),[context]);
 useEffect(()=>{active.current=true;return()=>{active.current=false;abort.current?.abort()}},[]);
 const fail=useCallback((value:unknown)=>{setError(value instanceof ImageSetError?value.code:value instanceof Error?value.message:"IMAGE_UNAVAILABLE")},[]);
 const remember=useCallback((p:ImageSetRun)=>{if(!active.current)return;if(routeRun.current!==p.runId){routeRun.current=p.runId;setRouteDraft(undefined);setSeparatePlanFrom("")}setRun(p);localStorage.setItem(storageKey+":run",p.runId)},[storageKey]);
 const readRecentRuns=useCallback(async(signal?:AbortSignal)=>{
  const page=await imageSetRequest(stableScope,"recent",imageSetRecentSchema,{signal});
  if(!active.current||signal?.aborted)return;
  setRecent(page.items);setRecentCursor(page.nextCursor);setRecentUnavailable(page.unavailableCount??0);
 },[stableScope]);
 const checkPending=useCallback((expected:string|null)=>{
  if(savedIntentRaw.current!==expected||localStorage.getItem(storageKey+":intent")!==expected)throw new Error(changedIntent);
 },[storageKey]);
 const clearIntent=useCallback((raw:string)=>{
  checkPending(raw);
  localStorage.removeItem(storageKey+":intent");savedIntentRaw.current=null;setIntent(null);
 },[storageKey,checkPending]);
 function retainOriginalRequest(command:Intent,raw:string,reason?:"IMAGE_ROUTE_CHANGED"){
  try{
   checkPending(raw);
   const key=retainedImageRequestKey(storageKey,command,reason),existing=localStorage.getItem(key);
   if(existing!==null&&existing!==raw)throw new Error("conflict");
   localStorage.setItem(key,raw);
   if(localStorage.getItem(key)!==raw)throw new Error("not retained");
   // Retain the exact verified request before releasing its pending slot.
   const retained=readRetainedImageRequests(storageKey);
   clearIntent(raw);setRetainedRequests(retained);
  }catch{throw new Error("原请求未能完整保留，请继续核实；任务切换和新计划暂未解锁。")}
 }
 function installTemplate(t:ImageAgentTemplate,evidence?:Record<string,string>){
  setTemplate(t);setTextDraft(undefined);setPreview(null);setTasks([...t.image.carousel,...t.image.detail].filter(task=>{const definition=[...carouselTasks,...detailTasks].find(v=>v.purpose===task.purpose);return !definition||!("evidence" in definition)||!!evidence?.[definition.evidence]}).map(task=>task.id));
 }
 const readRun=useCallback(async(id:string,signal?:AbortSignal,onVerifiedRead?:(p:ImageSetRun)=>boolean)=>{
  const version=++readVersion.current,isCurrent=()=>active.current&&!signal?.aborted&&version===readVersion.current;
  const pendingRaw=savedIntentRaw.current;
  let p:ImageSetRun;
  try{p=await imageSetRequest(stableScope,"read",imageSetRunSchema,{runId:id,signal})}
  catch(e){if(isCurrent())setUnreadableRun(true);throw e}
  if(!isCurrent())return;
  if(pendingRaw)checkPending(pendingRaw);
  setUnreadableRun(false);remember(p);
  if(restoredRun.current!==p.runId){
   restoredRun.current=p.runId;setPhoto(undefined);rulesBinding.current="";setRequirements(undefined);setInventory(undefined);setPriorRuns([]);setPreview(null);setSelected([]);setRegenerate([]);setRegenerationTextDraft(undefined);setColorReworkDraft(undefined);
   setPlatform(p.plan.Target.Platform);setRestoredTarget(p.plan.Target.Platform==="shein"?p.plan.Target:undefined);
   setPositions(Object.fromEntries(p.slots.flatMap(slot=>slot.recipe.OfficialPlacement?[[slot.slotId,slot.recipe.OfficialPlacement]]:[])));
   setRunTemplate(undefined);runTemplateBinding.current="";
  }
  if(onVerifiedRead?.(p))return p;
  const pending=pendingRaw?parseImageIntent(pendingRaw):undefined;
  if(pendingRaw&&pending&&cancellationObserved(pending,p))clearIntent(pendingRaw);
  const sourceBinding=JSON.stringify([p.runId,sourceIdentity(p.plan.Source)]);
  if(runSourceBinding.current!==sourceBinding){
   runSourceBinding.current="";setRunSources(undefined);setPreview(null);setSelected([]);
   try{
    const query=new URLSearchParams({effectiveCatalogVersion:p.plan.Source.EffectiveVersion});if(scope.kind==="own_product")query.set("originalCatalogVersion",p.plan.Source.OriginalVersion);if(p.plan.Source.ApplyReceiptID)query.set("applyReceiptId",p.plan.Source.ApplyReceiptID);
    const exact=await imageSetRequest(stableScope,"sources",imageSetSourcesSchema,{query:query.toString(),signal});if(!isCurrent())return;
    if(sourceIdentity(exact.source)!==sourceIdentity(p.plan.Source))throw new ImageSetError("IMAGE_CONFLICT",409);
    setRunSources(exact);runSourceBinding.current=sourceBinding;
   }catch(e){if(!isCurrent())return;fail(e)}
  }
  const templateBinding=JSON.stringify([p.runId,p.template]);
  if(runTemplateBinding.current!==templateBinding){
   try{
    if(!p.template){
     setRunTemplate(undefined);
    }else if(memberRead){
     setRunTemplate(p.memberTemplate?{image:p.memberTemplate,targetPlatform:p.plan.Target.Platform,templateId:p.template.templateId,version:p.template.revision}:undefined);
    }else{
     const pinned=await configurationRequest(stableScope,`product.image.agent/templates/${p.template.templateId}/revisions/${p.template.revision}`,imageTemplateSchema,{signal});if(!isCurrent())return;
     if(pinned.templateId!==p.template.templateId||pinned.version!==p.template.revision)throw new Error("原任务模板版本不一致");
     setRunTemplate(pinned);
    }
    runTemplateBinding.current=templateBinding;
   }catch(e){if(!isCurrent())return;fail(e)}
  }
  const current=await imageSetRequest(stableScope,"inventory",imageSetInventorySchema,{runId:id,signal});if(!isCurrent())return;setInventory(current);
  const binding=JSON.stringify([p.runId,p.plan.Target,p.plan.Source]);
  if(p.plan.Target.Platform==="shein"&&(rulesBinding.current!==binding||!["executing","evaluating","repairing"].includes(p.status))){
   setRequirements(undefined);setPreview(null);
   try{
    const value=await imageSetRequest(stableScope,"requirements",imageSetRequirementsSchema,{body:{target:p.plan.Target,effectiveCatalogVersion:p.plan.Source.EffectiveVersion,...p.plan.Source.ApplyReceiptID?{applyReceiptId:p.plan.Source.ApplyReceiptID}:{}},signal});if(!isCurrent())return;
    rulesBinding.current=binding;setRequirements(value);
   }catch(e){if(!isCurrent())return;rulesBinding.current="";fail(e)}
  }
  if(p.plan.Regeneration){
   const parent=await imageSetRequest(stableScope,"read",imageSetRunSchema,{runId:p.plan.Regeneration.RunID,signal});if(!isCurrent())return;
   setPriorRuns(old=>old[0]?.runId===parent.runId?[parent,...old.slice(1)]:[parent]);
  }else setPriorRuns([]);
  if(p.pendingCommand?.Phase==="approval.not_saved")setMessage("商品素材已更新，本次图片未保存。");
  if(p.status==="completed"){setMessage("本次批准已保存为正式商品素材。");if(notified.current!==p.runId){notified.current=p.runId;savedCallback.current?.()}}
  return p;
 },[stableScope,scope.kind,memberRead,remember,fail,clearIntent,checkPending,setPhoto,setPreview,setSelected,setRegenerate,setRegenerationTextDraft,setColorReworkDraft,setPositions]);
 useEffect(()=>{
  const controller=new AbortController();abort.current=controller;
  void (async()=>{
   try{
    setRetainedRequests(readRetainedImageRequests(storageKey));
    const saved=localStorage.getItem(storageKey+":intent");
    const restoredIntent=saved?parseImageIntent(saved):undefined;
    if(restoredIntent){savedIntentRaw.current=saved;setIntent(restoredIntent)}
    else if(saved)localStorage.removeItem(storageKey+":intent");
    setLoading(true);
    if(memberRead)setMemberSettings(undefined);
    const request={signal:controller.signal,query:settingsQuery};
    let currentSettings:z.infer<typeof imageMemberSettingsSchema>|undefined;
    if(memberRead){
     try{currentSettings=await imageSetRequest(stableScope,"member-settings",imageMemberSettingsSchema,request)}
     catch(e){if(!controller.signal.aborted)fail(e)}
    }
    if(controller.signal.aborted)return;
    const agent=memberRead?undefined:await configurationRequest(stableScope,"product.image.agent",catalogEntrySchema,{signal:controller.signal});
    if(controller.signal.aborted)return;
    setMemberSettings(currentSettings);setEntry(agent);
    if(agent&&!agent.canReadRuns)return;
    let source:z.infer<typeof imageSetSourcesSchema>|undefined;setSources(undefined);
    try{source=await imageSetRequest(stableScope,"sources",imageSetSourcesSchema,{...request,query:sourcesQuery});if(controller.signal.aborted)return;setSources(source)}catch(e){if(controller.signal.aborted)return;fail(e)}
    // Recover the known run before optional template or recent-run discovery.
    const savedRunId=restoredIntent?.runId;
    const id=initialRunId??localStorage.getItem(storageKey+":run")??savedRunId;
    // A failed read of an existing plan or pending command is not a new plan.
    setFreshPlan(!id&&!saved);
    if(id){try{await readRun(id,controller.signal)}catch(e){if(!controller.signal.aborted)fail(e)}}
    if(controller.signal.aborted)return;
    const defaultRef=agent?.agent.defaultTemplate;
    let memberDefault:ImageAgentTemplate|null=null;
    if(memberRead&&currentSettings?.activation==="ENABLED"){try{
     const result=await imageSetRequest(stableScope,"member-default-template",imageMemberDefaultTemplateSchema,request);
     if(controller.signal.aborted)return;
     memberDefault=result.template;
    }catch(e){if(!controller.signal.aborted)fail(e)}}
    const preset=!defaultRef&&!memberDefault&&!id&&!saved?initialPreset:undefined;
    if(memberRead?currentSettings?.activation==="ENABLED":agent?.agent.activation!=="NOT_ENABLED"){
     // Each image template may contain 64 KiB; a single row fits the 128 KiB response cap.
     try{
      let page=await readTemplatesPage("",controller.signal);if(controller.signal.aborted)return;
      const rows=[...page.items],seen=new Set<string>();let pages=1;
      setTemplates(rows);setCursor(page.nextCursor);
      // Discovery reads existing enterprise facts only. Never create a template
      // during navigation, replace a default, or touch a restored run/request.
      while(preset&&!rows.some(t=>matchesGenericImagePreset(t,preset))&&page.nextCursor&&pages<20&&!templateEdited.current){
       if(seen.has(page.nextCursor))break;seen.add(page.nextCursor);
       page=await readTemplatesPage(page.nextCursor,controller.signal);if(controller.signal.aborted)return;
       rows.push(...page.items.filter(t=>!rows.some(v=>v.templateId===t.templateId&&v.version===t.version)));pages++;
       setTemplates([...rows]);setCursor(page.nextCursor);
      }
      if(preset&&!templateEdited.current){const match=rows.find(t=>matchesGenericImagePreset(t,preset));if(match){installTemplate(match,source?.evidence);setTemplateNotice(`已带入通用模板：${match.name} · v${match.version}。仅用于本次新计划，不改企业默认配置。`)}else setTemplateNotice(`未找到已保存的“${preset.name}”。可读取更多模板并手动选择，或请管理员从通用方案新建并保存；此入口不会自动写配置。`)}
     }catch(e){if(!controller.signal.aborted)fail(e)}
     }
    if(controller.signal.aborted)return;
    if(memberDefault&&!templateEdited.current){
     installTemplate(memberDefault,source?.evidence);
     if(hasInitialSkill&&!id&&!saved)setTemplateNotice("已保留企业默认模板的任务和数量。可以为本次计划另选模板。");
    }
    if(defaultRef){try{
     const pinned=await configurationRequest(stableScope,`product.image.agent/templates/${defaultRef.templateId}/revisions/${defaultRef.revision}`,imageTemplateSchema,{signal:controller.signal});if(controller.signal.aborted)return;
     if(pinned.templateId!==defaultRef.templateId||pinned.version!==defaultRef.revision||pinned.lifecycle!=="ACTIVE")throw new ImageSetError("IMAGE_CONFIGURATION_CHANGED",409);
     if(!templateEdited.current){installTemplate(pinned,source?.evidence);if(hasInitialSkill&&!id&&!saved)setTemplateNotice("已保留企业默认模板的准确版本、任务和数量；可以为本次计划显式改选，默认配置不会改变。")}
    }catch(e){if(!controller.signal.aborted)fail(e)}}
    if(controller.signal.aborted)return;
    await readRecentRuns(controller.signal);
   }catch(e){if(!controller.signal.aborted)fail(e)}finally{if(!controller.signal.aborted)setLoading(false)}
  })();return()=>controller.abort();
 },[stableScope,storageKey,memberRead,settingsQuery,sourcesQuery,memberModeNonce,initialRunId,initialPreset,hasInitialSkill,readRun,readRecentRuns,readTemplatesPage,fail]);
 const running=run&&["executing","evaluating","repairing"].includes(run.status);
 const checkingCancellation=intent?.action==="cancel"&&intent.runId===run?.runId;
 const refreshingCancellation=checkingCancellation||!!cancellationReceipt&&!cancellationReceipt.FailureCode&&!cancellationReconciling;
 useEffect(()=>{
  if(!run||busy||!refreshingCancellation&&(!running||locked))return;
  const controller=new AbortController();const timer=setTimeout(()=>{void readRun(run.runId,controller.signal).catch(e=>{if(!controller.signal.aborted)fail(e)})},5000);
  return()=>{clearTimeout(timer);controller.abort()};
 },[run,locked,running,busy,refreshingCancellation,readRun,fail]);
 function acceptPreparation(p:ImageSetRun,raw:string){
  ++readVersion.current;
  remember(p);clearIntent(raw);setInventory(undefined);setSelected([]);setPreview(null);setRegenerate([]);
  if(mayStartSeparatePlan&&p.runId!==run?.runId)void readRecentRuns().catch(fail);
 }
 async function send(command:Intent,replay=false){
  if(flight.current||!active.current||!maySubmit(command,run)||(replay?command!==intent:!!intent))return;
  const saved=replay?savedIntentRaw.current:null;
  if(replay&&!saved)return;
  const controller=new AbortController();abort.current=controller;flight.current=true;setBusy(true);setError("");setMessage("");
  const version=readVersion.current;
  try{
   if(!navigator.locks)throw new Error("请在支持安全提交的浏览器中操作。");
   await navigator.locks.request(storageKey+":intent",{ifAvailable:true},async lock=>{
    if(!lock)throw new Error("其他页面正在处理套图操作，请稍后核实。");
    if(!active.current||controller.signal.aborted)return;
    if(version!==readVersion.current)throw new Error("任务状态已更新，请重新核实。");
    checkPending(saved);
    if(replay&&command.runId){
     const current=await readRun(command.runId,controller.signal,()=>true);
     if(!current||controller.signal.aborted)return;
     checkPending(saved);
     if(!maySubmit(command,current))throw new Error("原任务已变化，请重新核实。");
    }
    const raw=saved??JSON.stringify(command);
    if(!saved){
     localStorage.setItem(storageKey+":intent",raw);
     savedIntentRaw.current=raw;setIntent(command);
     checkPending(raw);
    }
    await dispatch(command,controller,raw,replay);
   });
  }catch(e){if(!controller.signal.aborted)fail(e)}
  finally{flight.current=false;if(!controller.signal.aborted)setBusy(false)}
 }
 async function dispatch(command:Intent,controller:AbortController,raw:string,replay:boolean){
  try{
   if(command.action==="prepare"||command.action==="regenerate"){
    const p=await imageSetRequest(stableScope,command.action,imageSetRunSchema,{...command,signal:controller.signal});if(controller.signal.aborted)return;checkPending(raw);acceptPreparation(p,raw);
    if(p.plan.Regeneration?.ColorRework)await readRun(p.runId,controller.signal);
   }else{
    await imageSetRequest(stableScope,command.action,imageSetAcceptedSchema,{...command,signal:controller.signal});if(controller.signal.aborted)return;checkPending(raw);
    if(command.action==="cancel"){
     setAcceptedCancellation(imageIntentRequestId(command));
     setPreview(null);
     try{await readRun(command.runId!,controller.signal)}catch(e){if(!controller.signal.aborted)fail(e)}
     return;
    }
    clearIntent(raw);setPreview(null);await readRun(command.runId!,controller.signal);
   }
  }catch(e){if(!controller.signal.aborted){
   if(!savedIntentRaw.current){fail(e);return}
   checkPending(raw);fail(e);
   if(command.action==="confirm"&&e instanceof ImageSetError&&e.code==="COLOR_IMAGE_REWORK_CONFIRMED"){
    clearIntent(raw);
    if(e.winnerRunId){try{await readRun(e.winnerRunId,controller.signal);if(!controller.signal.aborted){setError("");setMessage("已打开这个图位原来确认的返工。")}}catch(readError){if(!controller.signal.aborted)fail(readError)}}
   }else if(e instanceof ImageSetError&&e.capacityRetry){
    setError("当前图片任务较多，请稍后继续原操作。");
   }else if(e instanceof ImageSetError&&e.status===409&&(command.action==="prepare"||command.action==="regenerate"?e.code==="IMAGE_TEXT_REVIEW_CHANGED"||e.code==="IMAGE_ROUTE_CHANGED":command.action==="confirm"&&e.code==="IMAGE_ROUTE_CHANGED")){
    try{if(e.code==="IMAGE_ROUTE_CHANGED"){setRouteDraft(command.action==="confirm"?undefined:(command.body as ImageSetPrepare).route??null);retainOriginalRequest(command,raw,"IMAGE_ROUTE_CHANGED");setRouteReady(false);setRouteNonce(v=>v+1)}else retainOriginalRequest(command,raw)}catch(retentionError){fail(retentionError)}
   }else if(!replay&&e instanceof ImageSetError&&e.code!=="OUTCOME_UNKNOWN"){
    clearIntent(raw);if((command.action==="prepare"||command.action==="regenerate")&&e.code==="IMAGE_CONFIGURATION_CHANGED")setModeNonce(v=>v+1);
   }
  }}
 }
 async function verify(){
  if(!intent||flight.current||!savedIntentRaw.current)return;
  const raw=savedIntentRaw.current;
  flight.current=true;setBusy(true);setError("");setMessage("");const controller=new AbortController();abort.current=controller;
  try{
   checkPending(raw);
   if((intent.action==="regenerate"||intent.action==="approve")&&intent.runId!==run?.runId){
    await readRun(intent.runId!,controller.signal);
    if(controller.signal.aborted)return;
    checkPending(raw);
   }
   if(intent.action==="prepare"||intent.action==="regenerate"){
    const p=await imageSetRequest(stableScope,"verify-prepare",imageSetRunSchema,{requestKey:intent.requestKey,signal:controller.signal});if(controller.signal.aborted)return;checkPending(raw);acceptPreparation(p,raw);
    if(p.plan.Regeneration?.ColorRework)await readRun(p.runId,controller.signal);
   }else{
    if(intent.action==="approve"&&!releasedIntent){const body=intent.body as ImageSetSelection;
     if(run?.plan.Regeneration?.ColorRework){
      const current=await readRun(intent.runId!,controller.signal);
      if(controller.signal.aborted)return;
      if(current?.pendingCommand?.Phase==="approval.not_saved"&&current.pendingCommand.ActionID===body.actionId){clearIntent(raw);return}
     }
     const receipt=await imageSetRequest(stableScope,"approval",imageSetApprovalSchema,{runId:intent.runId,approvalId:body.actionId,signal:controller.signal});if(controller.signal.aborted)return;if(receipt.selectionDigest!==body.selectionDigest)throw new ImageSetError("IMAGE_SELECTION_CHANGED",409);clearIntent(raw);setMessage("原批准已核实，正在读取任务状态。");await readRun(intent.runId!,controller.signal);return}
    const p=await readRun(intent.runId!,controller.signal,current=>{
     if(!imageIntentTargetsReleasedRun(intent,current)||!isRetainableImageIntent(intent))return false;
     retainOriginalRequest(intent,raw);setMessage("核实结果：未生成，点数已释放。原请求与编号已保留，可切换任务或准备新计划。");return true;
    });if(!p||controller.signal.aborted)return;
    if(imageIntentTargetsReleasedRun(intent,p)){
     if(!isRetainableImageIntent(intent))setMessage("核实结果：未生成，点数已释放。原请求和编号保留，仅支持只读核实。");
     return;
    }
    const body=intent.body as {actionId:string;planRevision?:number;slotId?:string;attempt?:number;planDigest?:string;quoteDigest?:string};
    if(intent.action==="resume"&&p.pendingCommand?.Phase==="approval.not_saved"&&p.pendingCommand.ActionID===body.actionId){
     clearIntent(raw);setMessage("商品素材已更新，本次图片未保存。");return;
    }
    if(intent.action==="resume"&&p.status==="completed"){
     await imageSetRequest(stableScope,"approval",imageSetApprovalSchema,{runId:intent.runId,approvalId:body.actionId,signal:controller.signal});if(controller.signal.aborted)return;clearIntent(raw);setMessage("原保存动作已由不可变批准回执核实。");return;
    }
    const slot=p.slots.find(value=>value.slotId===body.slotId&&value.attempt===body.attempt);
    const recovered=intent.action==="recover"&&p.planRevision===body.planRevision&&slot&&["accepted","blocked","rejected"].includes(slot.status)&&slot.closure&&["settled","no_generation","provider_usage","provider_failed","paid_provider_failed","provider_no_generation"].includes(slot.closure.Kind)&&!p.recoverableEffects?.some(effect=>effect.SlotID===body.slotId&&effect.Attempt===body.attempt);
    const confirmationObserved=["awaiting_final_approval","completed","cancelled"].includes(p.status)||["blocked","failed"].includes(p.status)&&(p.regenerationAvailable||!!p.recoverableEffects?.length);
    const confirmed=intent.action==="confirm"&&p.generationAdmitted&&p.confirmationActionId===body.actionId&&p.planRevision===body.planRevision&&p.planDigest===body.planDigest&&p.quoteDigest===body.quoteDigest&&confirmationObserved;
    const restarted=intent.action==="restart"&&p.generationAdmitted&&p.planRevision===body.planRevision&&p.planDigest===body.planDigest&&p.quoteDigest===body.quoteDigest&&!["failed","planning","awaiting_plan_approval"].includes(p.status);
    const pendingObserved=intent.action==="resume"&&p.pendingCommand?.ActionID===body.actionId;
    if(cancellationObserved(intent,p))return;
    if(recovered||confirmed||restarted||pendingObserved||intent.action==="resume"&&p.status==="cancelled")clearIntent(raw);
    else setMessage(intent.action==="confirm"&&p.modeUnavailableReason!=="EXECUTION_DISABLED"?(p.unitVersion===providerImageUsageUnit?"任务是否启动仍待核实。请继续核实同一请求编号。":"读取任务状态不能确认工作流已启动，请继续原确认；请求编号、计划和点数均沿用原值。"):"原操作尚未得到明确回执，请继续核实同一编号。");
   }
  }catch(e){if(!controller.signal.aborted)fail(e)}finally{flight.current=false;if(!controller.signal.aborted)setBusy(false)}
 }
 function editSeparatePlan(start:boolean){
  if(locked||!mayStartSeparatePlan||!run)return;
  setSeparatePlanFrom(start?run.runId:"");setRouteDraft(start?null:undefined);
  if(start){setRouteReady(false);setSelectedOwnedRoute(false);setManagedRoute(undefined)}
 }
 function newPreparation(parent?:ImageSetRun){
  const content=parent?runTemplate:template,preparationSources=parent?runSources:sources;
  const grouped=!parent&&groupByColor;
  if(locked||!(parent?!unresolvedRun:canPrepareFromCurrentRun)||!routeReady||!methodReady||!content||!preparationSources||!(parent?regenerate:tasks).length)return;
  if(grouped&&(!canPrepareColors))return;
  const usePerSlot=parent?!!parent.plan.PerSlotReferences:individualReferences;
  const selectedTasks=parent?regenerate:tasks;
  const groups=parent?{carousel:content.image.carousel.filter(t=>selectedTasks.includes(t.id)).length,detail:content.image.detail.filter(t=>selectedTasks.includes(t.id)).length}:null;
  const selectedTarget=parent?parent.plan.Target.Platform==="shein"?parent.plan.Target:{Platform:"product" as const}:platform==="shein"&&editorTarget?editorTarget:{Platform:"product" as const};
  if(!compatibleImageTemplate(content,selectedTarget.Platform))return;
  if(selectedTarget.Platform==="shein"&&!currentOfficialPositions(selectedTasks.map(id=>positions[id]),requirements))return;
  const selectedSource=parent?.plan.Source??preparationSources.source;
  const originals=(group?:"carousel"|"detail")=>[...new Set(parent!.slots.filter(slot=>selectedTasks.includes(slot.slotId)&&(!group||slot.recipe.Placement.Group===group)).flatMap(slot=>slot.recipe.References.map(ref=>ref.AssetID)))];
  if(!executionMode){setError("尚未读取当前权限模式，请刷新后确认。");return}
  let text:ImageSetPrepare["text"]|null=grouped?{mode:"none"}:textSelection;
 if(parent){
  const inherited=parent.plan.Text;
  text=needsRegenerationReview?regenerationTextSelection:inherited.Mode==="reviewed"&&inherited.Copy&&inherited.TaskIDs?.some(id=>selectedTasks.includes(id))?{mode:"reviewed",review:inherited.Copy.Review,taskIds:inherited.TaskIDs.filter(id=>selectedTasks.includes(id))}:{mode:"none"};
 }
  if(!text){setError("请先核对目标语言文案，或明确选择不加文字。");return}
  const selectedMethod=parent?parent.plan.Method?{skillId:parent.plan.Method.Skill.id,version:parent.plan.Method.Skill.version,digest:parent.plan.Method.Skill.digest}:undefined:method;
  const chosenRoute=routeDraft===undefined?run?.plan.Route:routeDraft;
  const body:ImageSetPrepare={...(chosenRoute?{route:chosenRoute}:{}),text,expectedModeRevision:executionMode.revision,...selectedMethod?{skill:selectedMethod}:{},template:{templateId:content.templateId,revision:content.version},target:selectedTarget,selectedTaskIds:selectedTasks,effectiveCatalogVersion:selectedSource.EffectiveVersion,...selectedSource.ApplyReceiptID?{applyReceiptId:selectedSource.ApplyReceiptID}:{},...content.image.shareOriginals?{sharedOriginalIds:parent?originals():shared}:{carouselOriginalIds:parent?originals("carousel"):groups&&!groups.carousel?[]:carousel,detailOriginalIds:parent?originals("detail"):groups&&!groups.detail?[]:detail},...selectedTarget.Platform==="shein"?{officialPlacements:Object.fromEntries(selectedTasks.flatMap(id=>{const position=positions[id];return position?[[id,position]]:[]}))}:{}};
  if(usePerSlot){
   const originalsBySlot=parent?parent.slots.filter(slot=>selectedTasks.includes(slot.slotId)).map(slot=>({
    taskId:slot.slotId,color:"",originalIds:reworkOriginals[photoReworkKey(parent.runId,slot.slotId)]??slot.recipe.References.map(ref=>ref.AssetID),
   })):slotPicks.map(({task,color,originalIds})=>({taskId:task.id,color,originalIds}));
   if(!originalsBySlot.length||originalsBySlot.some(pick=>!pick.originalIds.length||pick.originalIds.length>maximumReferences)||new Set(originalsBySlot.flatMap(pick=>pick.originalIds)).size>16){
    setError("请为每张成品选好参考原图。每套最多可使用 16 张不同的原图。");return;
   }
   const selections=originalsBySlot.map(({taskId,color,originalIds})=>({taskId,...color?{color}:{},...originalSelection(originalIds)}));
   body.perSlot={...grouped&&selectedColorOption?{colorOption:selectedColorOption.name}:{},selections};
   delete body.sharedOriginalIds;
   delete body.carouselOriginalIds;
   delete body.detailOriginalIds;
  }else if(grouped){
   body.colorImages=colorImages;
   delete body.sharedOriginalIds;
   delete body.carouselOriginalIds;
   delete body.detailOriginalIds;
  }
  if(selectedOwnedRoute&&!grouped&&!usePerSlot){
   if(!ownedImageSourcesReady(content,selectedTasks,body)||selectedTarget.Platform!=="product"){
    setError("请选择一张共用原图，或为每个要生成的图片组各选一张原图。");return;
   }
   if(!content.image.carousel.some(task=>selectedTasks.includes(task.id))) delete body.carouselOriginalIds;
   if(!content.image.detail.some(task=>selectedTasks.includes(task.id))) delete body.detailOriginalIds;
  }
  void send({action:parent?"regenerate":"prepare",runId:parent?.runId,requestKey:crypto.randomUUID(),body});
 }
 function prepareColorRework(){
  if(locked||!run?.colorReworkAvailable||!inventory||!executionMode||!runTemplate||!run.plan.Route||
    !colorReworkDraft||colorReworkDraft.runId!==run.runId||
    !inventory.target.assets.some(image=>image.run_id===run.runId&&image.plan_revision===run.planRevision&&image.slot_id===colorReworkDraft.slotId)||
    inventory.target.approval_action_id!==inventory.target.head.action_id)return;
  const text=imageCompositionSchema.safeParse(colorReworkDraft.composition);
  if(!text.success){setError("请将构图要求写成一行，并缩短后重试。");return}
  const skill=run.plan.Method?.Skill;
  const body:ImageSetPrepare={
   colorRework:{slotId:colorReworkDraft.slotId,head:inventory.target.head,...text.data?{composition:text.data}:{},...colorReworkDraft.originalIds?originalSelection(colorReworkDraft.originalIds):{}},
   route:run.plan.Route,text:{mode:"none"},expectedModeRevision:executionMode.revision,
   template:run.template,target:{Platform:"product"},effectiveCatalogVersion:run.plan.Source.EffectiveVersion,
   ...run.plan.Source.ApplyReceiptID?{applyReceiptId:run.plan.Source.ApplyReceiptID}:{},
   ...skill?{skill:{skillId:skill.id,version:skill.version,digest:skill.digest}}:{},
  };
  void send({action:"regenerate",runId:run.runId,requestKey:crypto.randomUUID(),body});
 }
 async function backToOriginalImages(){
  if(!originRunId||locked||flight.current)return;
  const controller=new AbortController();abort.current=controller;flight.current=true;setBusy(true);setError("");
  try{await readRun(originRunId,controller.signal)}catch(e){if(!controller.signal.aborted)fail(e)}
  finally{flight.current=false;if(!controller.signal.aborted)setBusy(false)}
 }
 function useCurrentTarget(){
  if(locked||!target)return;
  setModeNonce(v=>v+1);
  ++readVersion.current;restoredRun.current="";rulesBinding.current="";runSourceBinding.current="";setRunSources(undefined);
  setRun(undefined);setSeparatePlanFrom("");setPhoto(undefined);localStorage.removeItem(storageKey+":run");setRestoredTarget(undefined);setPlatform(target.Platform);
  setRequirements(undefined);setPositions({});setInventory(undefined);setPriorRuns([]);setPreview(null);setSelected([]);setRegenerate([]);setRegenerationTextDraft(undefined);setError("");setMessage("");
 }
 function choose(value:ChoiceView){if(locked)return;setPreview(null);setSelected(old=>old.some(v=>v.key===value.key)?old.filter(v=>v.key!==value.key):old.length<40?[...old,value]:old)}
 function updateChoice(index:number,edit:(choice:ImageSetChoice)=>void){if(locked)return;setPreview(null);setSelected(old=>old.map((v,i)=>{if(i!==index)return v;const choice=structuredClone(v.choice);edit(choice);return {...v,choice}}))}
 function priorChoice(parent:ImageSetRun,slot:ImageSetRun["slots"][number],candidate:ImageSetRun["slots"][number]["candidates"][number]):ChoiceView{
  return {key:`generated:${parent.runId}:${candidate.assetId}`,url:candidate.url,label:`原任务 ${imageSlotLabel(slot)}`,choice:{kind:"generated",run_id:parent.runId,plan_revision:parent.planRevision,slot_id:slot.slotId,attempt:slot.attempt,result_digest:parent.resultDigest,asset_id:candidate.assetId,presentation:{group:slot.recipe.Placement.Group,...slot.recipe.Placement.Color?{order:slot.recipe.Placement.Order,color:slot.recipe.Placement.Color}:{order:1}},...slot.recipe.OfficialPlacement?{official_placement:toPosition(slot.recipe.OfficialPlacement)}:{}}};
 }
 async function readEarlierParent(){
  const id=priorRuns.at(-1)?.plan.Regeneration?.RunID;if(locked||!id)return;
  const controller=new AbortController();abort.current=controller;flight.current=true;setBusy(true);setError("");
  try{const parent=await imageSetRequest(stableScope,"read",imageSetRunSchema,{runId:id,signal:controller.signal});if(!controller.signal.aborted)setPriorRuns(old=>old.some(p=>p.runId===id)?old:[...old,parent])}catch(e){if(!controller.signal.aborted)fail(e)}finally{flight.current=false;if(!controller.signal.aborted)setBusy(false)}
 }
 async function previewSelection(){
  if(!run||!inventory||locked||!selected.length||run.plan.ColorImages&&!colorRework&&selected.length!==run.slots.length)return;
  if(run.plan.Target.Platform==="shein"&&!currentOfficialPositions(selected.map(item=>item.choice.official_placement?fromPosition(item.choice.official_placement):undefined),requirements,false))return;
  const orders={carousel:0,detail:0};
  let choices=selected.map(v=>v.choice.presentation.color?v.choice:{...v.choice,presentation:{...v.choice.presentation,order:++orders[v.choice.presentation.group]}});
  if(colorRework){
   const target=selected[0]?.choice;
   if(!matchesReworkHead||!target||selected.length!==1||target.kind!=="generated"||target.slot_id!==colorRework.SlotID||
      inventory.target.assets.length!==colorRework.Count||
      !inventory.target.assets.some(image=>image.id===colorRework.ReplacedAssetID)||
      inventory.target.assets.some(image=>!image.presentation?.color))return;
   choices=inventory.target.assets.map(image=>image.id===colorRework.ReplacedAssetID?target:{
    kind:"approved",approval_action_id:colorRework.Head.action_id,asset_id:image.id,presentation:image.presentation!,
   });
  }
  const command:ImageSetSelection={actionId:crypto.randomUUID(),planRevision:run.planRevision,resultDigest:run.resultDigest,expectedHead:inventory.target.head,choices};
  const controller=new AbortController();abort.current=controller;flight.current=true;setBusy(true);setError("");
  try{const result=await imageSetRequest(stableScope,"preview",imageSetPreviewSchema,{runId:run.runId,body:command,signal:controller.signal});if(!controller.signal.aborted)setPreview({command,digest:result.digest})}catch(e){if(!controller.signal.aborted)fail(e)}finally{flight.current=false;if(!controller.signal.aborted)setBusy(false)}
 }
 async function loadRules(){
  if(locked||!editorTarget||!sources)return;setBusy(true);setError("");setRequirements(undefined);setPreview(null);const controller=new AbortController();abort.current=controller;
  const source=run?.plan.Target.Platform==="shein"?run.plan.Source:sources.source;
  try{
   const value=await imageSetRequest(stableScope,"requirements",imageSetRequirementsSchema,{body:{target:editorTarget,effectiveCatalogVersion:source.EffectiveVersion,...source.ApplyReceiptID?{applyReceiptId:source.ApplyReceiptID}:{}},signal:controller.signal});if(!controller.signal.aborted){setRequirements(value);setPositions({});setPreview(null)}
  }catch(e){if(!controller.signal.aborted)fail(e)}finally{if(!controller.signal.aborted)setBusy(false)}
 }
 async function loadMoreRuns(){
  if(locked||flight.current||!active.current||!recentCursor)return;
  const controller=new AbortController();abort.current=controller;flight.current=true;setBusy(true);setError("");
  try{
   const page=await imageSetRequest(stableScope,"recent",imageSetRecentSchema,{query:new URLSearchParams({cursor:recentCursor}).toString(),signal:controller.signal});
   if(!controller.signal.aborted&&active.current){
    setRecent(old=>{const merged=new Map(old.map(item=>[item.runId,item]));for(const item of page.items){if(!merged.has(item.runId))merged.set(item.runId,item)}return [...merged.values()]});
    setRecentCursor(page.nextCursor);setRecentUnavailable(old=>old+(page.unavailableCount??0));
   }
  }catch(e){if(!controller.signal.aborted&&active.current)fail(e)}finally{flight.current=false;if(!controller.signal.aborted&&active.current)setBusy(false)}
 }
 const generationOptions=useRef<HTMLDivElement>(null);
 const {OriginalPublicationID,OriginalVersion,EffectiveVersion,ApplyReceiptID}=sources?.source??{};
 const deliverySource=useMemo(()=>OriginalPublicationID&&OriginalVersion&&EffectiveVersion?{publicationId:OriginalPublicationID,originalVersion:OriginalVersion,effectiveVersion:EffectiveVersion,...ApplyReceiptID?{applyReceiptId:ApplyReceiptID}:{}}:undefined,[OriginalPublicationID,OriginalVersion,EffectiveVersion,ApplyReceiptID]);
 const generation=entry?.capabilities.find(capability=>capability.id==="image.generate");
 const available=executionMode?.mode!=="read_only"&&!executionDisabled&&imageWriteAllowed&&activation==="ENABLED"&&canReadQuote&&(memberRead?routeReady&&!!executionMode:generation?.readiness==="AVAILABLE"||(selectedOwnedRoute||selectedPlatformDefault)&&routeReady);
 const allTasks=template?[...template.image.carousel.map(t=>({...t,group:"carousel" as const})),...template.image.detail.map(t=>({...t,group:"detail" as const}))]:[];
 const individualReferences=!!sources?.perSlotReferencesAvailable&&(!!managedRoute||selectedPlatformDefault)&&platform==="product";
 const pickScope=JSON.stringify([sources?.source.OriginalPublicationID,sources?.source.EffectiveVersion,template?.templateId,template?.version,groupByColor?colorOption:null]);
 const eligibleOriginals=sources?.originals.filter(original=>individualReferences||!original.managed)??[];
 const slotPicks=allTasks.filter(task=>tasks.includes(task.id)).flatMap(task=>{
  const groups=groupByColor?(selectedColorOption?.groups??[]).map(group=>({
   color:group.value,originals:eligibleOriginals.filter(original=>group.originalIds.includes(original.id)),defaultID:colorOriginals[group.value],
  })):[{color:"",originals:eligibleOriginals,defaultID:template?.image.shareOriginals?shared[0]:task.group==="carousel"?carousel[0]:detail[0]}];
  return groups.map(group=>{
   const key=JSON.stringify([pickScope,task.id,group.color]);
   const originalId=[group.defaultID,group.originals.length===1?group.originals[0].id:""]
    .find(id=>!!id&&group.originals.some(original=>original.id===id))??"";
   const originalIds=originalOverrides[key]??(originalId?[originalId]:[]);
   return {...group,key,task,originalIds};
  });
 });
 const distinctOriginals=new Set(slotPicks.flatMap(pick=>pick.originalIds)).size;
 const slotPicksReady=slotPicks.length>0&&slotPicks.every(pick=>pick.originalIds.length>0&&pick.originalIds.length<=maximumReferences&&
  pick.originalIds.every(id=>pick.originals.some(original=>original.id===id)))&&distinctOriginals<=16;
 const preparePositionsReady=currentOfficialPositions(tasks.map(id=>positions[id]),requirements),regeneratePositionsReady=currentOfficialPositions(regenerate.map(id=>positions[id]),requirements);
 const positionHint="请选择当前规则允许的位置和类型，并为同一图片组设置不重复的排序。";
 const canPrepare=available&&canPrepareFromCurrentRun&&routeReady&&methodReady&&!!executionMode&&!!template&&compatibleImageTemplate(template,platform)&&tasks.length>0&&(individualReferences?slotPicksReady:(template.image.shareOriginals?shared.length>0:(!template.image.carousel.some(t=>tasks.includes(t.id))||carousel.length>0)&&(!template.image.detail.some(t=>tasks.includes(t.id))||detail.length>0)))&&(platform==="product"||preparePositionsReady)&&(!selectedOwnedRoute||individualReferences||platform==="product"&&ownedImageSourcesReady(template,tasks,{sharedOriginalIds:shared,carouselOriginalIds:carousel,detailOriginalIds:detail}));
 const canPrepareColors=available&&canPrepareFromCurrentRun&&routeReady&&methodReady&&!!executionMode&&(individualReferences?slotPicksReady:colorGroupsReady&&colorTemplateReady)&&colorImageCountReady&&(selectedOwnedRoute||selectedPlatformDefault)&&platform==="product";
 const canRegenerate=available&&!unresolvedRun&&routeReady&&methodReady&&!!executionMode&&!!runTemplate&&compatibleImageTemplate(runTemplate,run?.plan.Target.Platform)&&!!runSources&&regenerate.length>0&&regenerate.every(id=>[...runTemplate.image.carousel,...runTemplate.image.detail].some(task=>task.id===id))&&(!needsRegenerationReview||!!regenerationTextSelection)&&(run?.plan.Target.Platform!=="shein"||regeneratePositionsReady);
 function originalChoices(group:string,values:string[],change:(next:string[])=>void){const max=selectedOwnedRoute?1:8;return <section className="space-y-3"><h4 className="text-sm font-medium">{group} · {values.length}/{max}</h4><div className="grid grid-cols-3 gap-2 sm:grid-cols-4">{eligibleOriginals.map((image,i)=><label key={image.id} className={`rounded-lg border p-2 ${values.includes(image.id)?"border-success-foreground bg-success":"border-border"}`}><OriginalThumbnail url={image.displayUrl} width={100} alt={`原始素材 ${image.originalPosition??i+1}`} className="h-20 w-full object-contain"/><span className="mt-2 flex items-center gap-1 text-xs"><input type="checkbox" aria-label={`${group} 素材 ${image.originalPosition??i+1}`} disabled={locked||!values.includes(image.id)&&values.length>=max} checked={values.includes(image.id)} onChange={e=>{invalidateReferencePreview();change(e.target.checked?[...values,image.id]:values.filter(id=>id!==image.id));}}/>原图 {image.originalPosition??i+1}</span></label>)}</div></section>}
 const displayedSlots=run?.plan.ColorImages?.groups.flatMap(group=>run.slots.filter(slot=>slot.recipe.Placement.Color===group.color))??run?.slots??[];
 const official=run?.plan.Target.Platform==="shein";
 const deliveryRun=run?.plan.Target.Platform==="product"&&run.plan.Source.EffectiveVersion===deliverySource?.effectiveVersion&&run.plan.Source.OriginalPublicationID===deliverySource?.publicationId?run:undefined;
 const deliveryOriginals = new Map((sources?.originals ?? []).filter(item=>!item.managed).map(item => [item.id, item]));
 for (const item of sources?.delivery?.managedOriginals ?? []) {
  deliveryOriginals.set(item.id, {...item, displayUrl: `/api/image-proxy?url=${encodeURIComponent(item.displayUrl)}`});
 }
 const deliveryMaterials=[...Array.from(deliveryOriginals.values(),(item,index)=>({id:`source:${item.id}`,label:`商品原图 ${index+1}`,url:item.displayUrl,width:item.width,height:item.height,material:{sourceId:item.id}})),
  ...(sources?.delivery?.approved??[]).map((item,index)=>({id:`approved:${item.assetId}`,label:`已保存成图 ${index+1}`,url:item.displayUrl,width:item.width,height:item.height,material:{approvalActionId:item.approvalActionId,assetId:item.assetId}})),
  ...(deliveryRun?.candidateSelectionAvailable?deliveryRun.slots.flatMap(slot=>slot.status==="accepted"?slot.candidates.map(candidate=>({id:`candidate:${candidate.assetId}`,label:imageSlotLabel(slot)+" · 生成结果",url:candidate.url,width:candidate.width,height:candidate.height,material:{candidate:{kind:"generated" as const,run_id:deliveryRun.runId,plan_revision:deliveryRun.planRevision,slot_id:slot.slotId,attempt:slot.attempt,asset_id:candidate.assetId,result_digest:deliveryRun.resultDigest}}})):[]):[]),
 ];
 const selectedPositionsReady=!official||currentOfficialPositions(selected.map(item=>item.choice.official_placement?fromPosition(item.choice.official_placement):undefined),requirements,false);
 const reviewingReferences=run?.status==="awaiting_plan_approval"&&!!run.plan.PerSlotReferences;
 const quote=run?.slots[0]?.recipe.Quote;
 const planConfirmation=!executionDisabled&&run?.status==="awaiting_plan_approval"?(
  <div className="space-y-3 rounded-xl bg-success p-4">
   <p className="wrap-anywhere">图片模型：{run.slots[0]?.recipe.Quote.Model??"原计划冻结模型"} · {run.slots[0]?.recipe.Quote.Quality??"原计划质量"} · {run.slots[0]?.recipe.Quote.Resolution??"1024x1024"}{run.plan.Route?` · 可选版本 ${run.plan.Route.RevisionID}`:" · 企业默认版本"}。修改模型需重新准备计划。</p>
   {quote?.Provider&&quote.Quality==="low"?(
    <p>本次计划生成 {run.images} 张。确认后，每次将 1 张原图和生成要求发给 {imageProviderName(quote.Provider)}。{imageAbilityCharge(run.unitVersion,quote.Points,quote.Provider)}
     {run.unitVersion!==providerImageUsageUnit&&<>本次最多扣 {formatMicropoints(run.points)} 点。</>}</p>
   ):run.unitVersion===providerImageUsageUnit?(
    <p>本次计划生成 {run.images} 张，最多向 {imageRunProvider(run)} 提交 {run.images} 次。{imageRunProvider(run)==="ToAPIs"?"确认后会发送各项选用的 1688 公共原图链接。" :imageRunProvider(run)==="OpenAI"?"确认生成后，将按顺序向 OpenAI 发送所选原图和生成要求，每张候选图只提交一次。":"确认后会发送各项选用的原图。"}费用由企业向 {imageRunProvider(run)} 支付，硕米不扣点。</p>
   ):(
    <p>本次生成 {run.images} 张，点数上限 <strong className="text-warning-foreground">{formatMicropoints(run.points)}</strong> 点。主图与详情图分别调用模型；原图及正式素材复用不调用模型。</p>
   )}
   {run.unitVersion===providerImageUsageUnit&&imageRunProvider(run)==="GRSai"?<p>同一商品如有结果待核实的旧任务，旧任务仍可能扣费。</p>:null}
   {routeRejectedPlan?<p role="status">该计划模型版本已被明确拒绝，请重新准备计划；原计划和确认请求已保留。</p>:null}
   {outdatedReferencePlan?<p role="status">选图或生成设置已更改。请重新准备计划，再确认生成。</p>:null}
   <Button disabled={locked||routeRejectedPlan||outdatedReferencePlan||!available||!run.generationAllowed} onClick={()=>void send({
    action:"confirm",runId:run.runId,body:{actionId:crypto.randomUUID(),planRevision:run.planRevision,planDigest:run.planDigest,quoteDigest:run.quoteDigest},
   })}>{`确认生成 ${run.images} 张图片`}</Button>
  </div>
 ):null;
 return <Card className="space-y-5 p-6">
  <div className="flex flex-wrap items-start justify-between gap-3"><div><h2 className="text-lg font-semibold">商品图片智能体</h2><p className="mt-1 text-sm text-muted-foreground">{guidedReuse?"准备和审核当前商品的图片":"整套主图与详情图 · 真实素材 · 逐图人工审核"}</p></div>{!memberRead?<Button asChild variant="outline" size="sm"><Link href="/workbench/agents/mine/product.image.agent">配置与模板</Link></Button>:null}</div>
  {error?<p role="alert" className="rounded-lg bg-warning p-3 text-sm">{reasons[error]??error}</p>:null}{message?<p role="status" className="text-sm text-success-foreground">{message}</p>:null}
  {loading?<p className="text-sm text-muted-foreground">正在读取企业配置与真实商品素材…</p>:!available&&!executionDisabled?<p className="text-sm text-muted-foreground">{activation==="DISABLED"?"商品生图已停用，已有任务仍可核实。":memberRead&&activation==="NOT_ENABLED"?"请联系企业管理员启用商品生图。":memberRead&&canReadQuote&&!imageWriteAllowed?"可查看模型和报价。生成图片需要企业授予生图权限。":generation?.reason||"当前无法生成商品图片。"}</p>:null}
  {!loading&&!executionDisabled&&entry?.agent.activation==="ENABLED"&&generation?.readiness==="NEEDS_CONFIGURATION"&&!(sources&&entry.canUse)&&<ModelServicesLink category="image-generation"/>}
  {checkingCancellation&&acceptedCancellation===imageIntentRequestId(intent)?<p role="status" className="text-sm">已提交取消</p>:null}
  {intent?<section aria-label="待核实的套图操作" className={readOnlyIntent?"rounded-lg border border-border bg-muted p-4 text-sm":"rounded-lg border border-warning-foreground bg-warning p-4 text-sm"}>
   <p className="font-medium">待核实操作 · {imageActions[intent.action]}</p>
   {intent.runId?<p className="wrap-anywhere">原任务编号：{intent.runId}</p>:null}
   <p className="wrap-anywhere">保留原请求：{imageIntentRequestId(intent)}</p>
   <p className="mt-1 text-xs">{differentRun?"当前查看的是其他任务。核实后将打开原任务，核实不会提交操作。":
    releasedIntent?"该任务未生成，点数已释放。原请求和编号保留，仅支持只读核实。":
    !imageWriteAllowed?"当前没有操作权限，仅支持只读核实。":
    readOnlyIntent?"原请求和编号保留，仅支持只读核实。":
    "继续操作沿用原编号与参数。暂未找到不能视为未执行。"}</p>
   <div className="mt-3 flex flex-wrap gap-2">
    <Button variant="outline" disabled={busy} onClick={()=>void verify()}>核实原请求</Button>
    {canReplayIntent?<Button variant="outline" disabled={busy} onClick={()=>void send(intent,true)}>{intent.action==="confirm"?"继续原确认":checkingCancellation?"继续原取消":"继续原操作"}</Button>:null}
   </div>
  </section>:null}
  {!loading&&sources&&retainedRequests.length?<section className="space-y-2 rounded-lg border border-border p-4 text-sm">
   <h3 className="font-semibold">已核实的原请求</h3>
   <p>{intent?"原请求与编号已保留。请先核实当前待处理请求。":"原请求与编号已保留，可切换任务或准备新计划。"}</p>
   <p className="text-muted-foreground">此处仅读取保留记录，原请求不会再次发送。</p>
   {retainedRequests.map(record=><details key={record.key} className="break-all text-muted-foreground"><summary className="cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-ring">原请求编号：{imageIntentRequestId(record.intent)}</summary><div className="mt-2 space-y-2"><p>原任务：{record.intent.runId??"尚未创建"} · 操作：{imageActions[record.intent.action]}</p><pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs">{record.raw}</pre></div></details>)}
  </section>:null}
  {!loading&&sources?.delivery&&deliverySource&&platform==="product"&&<ProductImageDelivery key={JSON.stringify(deliverySource)} scope={stableScope} source={deliverySource} spec={context.permissions.includes("workbench.task.read")?sources.delivery:{...sources.delivery,taskSupported:undefined,taskStartSupported:undefined}} guidedReuse={guidedReuse} initialImageTaskId={initialImageTaskId} canWrite={sources.delivery.writeEnabled&&imageWriteAllowed&&!!executionMode&&executionMode.mode!=="read_only"&&(!guidedReuse||context.permissions.includes("workbench.supply.manage"))} materials={deliveryMaterials} tasks={allTasks.map(task=>({id:task.id,label:labels.get(task.purpose)??task.brief??task.id}))} onGeneration={(chosen, mode) => {
    if (manualControls.current) manualControls.current.open = true;
    if (!locked && mode === "whole-set" && template) {
      invalidateReferencePreview();
      setGroupByColor(false);
      installTemplate(template, sources.evidence);
    } else if (chosen.length) {
      invalidateReferencePreview();
      setGroupByColor(false);
      setTasks(chosen);
    }
    generationOptions.current?.focus();
   }}/>}
  {guidedReuse
   ? initialImageTaskId ? null : <details ref={manualControls} open={Boolean(run||intent)} className="rounded-lg border p-4"><summary className="cursor-pointer text-sm font-medium">手动生图和返工</summary>{manualGenerationControls()}</details>
   : manualGenerationControls()}
 {photo?<ResourceDialog title="图片预览" onClose={()=>setPhoto(undefined)}><figure className="space-y-3"><Image src={photo.url} width={photo.width||1024} height={photo.height||1024} unoptimized alt={photo.label} className="max-h-[70dvh] w-full object-contain"/><figcaption className="text-sm text-muted-foreground">{photo.label}</figcaption></figure><p className="text-xs text-muted-foreground">查看大图不改变采用选择、原任务和点数。</p></ResourceDialog>:null}
 </Card>;

 function manualGenerationControls() { return <div className="mt-3 space-y-5">
  {guidedReuse&&<ProductImageAnalysisPanel kind={scope.kind} contextId={scope.contextId}/>}
  {!loading&&sources&&context.permissions.includes("listingkit.image_agent.write")?<SkillPicker scope={stableScope} target="product-image" initialSelection={initialSkill} disabled={locked} onChange={onMethodChange}/>:null}
  <div ref={generationOptions} tabIndex={-1} className="outline-none" />
  {!loading&&sources&&mayStartSeparatePlan?<section className="space-y-2 rounded-lg border border-border p-4 text-sm">
   <p>原任务仍待核实，GRSai 仍可能扣费。另建的计划需要单独确认。</p>
   <Button disabled={locked} variant="outline" onClick={()=>editSeparatePlan(!editingSeparatePlan)}>{editingSeparatePlan?"取消另建":"另建生成计划"}</Button>
  </section>:null}
  {showRoutePicker?<ImagePlanRoutePicker key={routeNonce} scope={stableScope} value={intent&&(intent.action==="prepare"||intent.action==="regenerate")?(intent.body as ImageSetPrepare).route??null:routeDraft===undefined?run?.plan.Route??null:routeDraft} disabled={locked||unresolvedRun&&!editingSeparatePlan} onChange={selectRoute} onValidity={setRouteReady} ownProduct={ownProduct} allowOwned={platform==="product"&&kind==="supply"} grsaiOnly={editingSeparatePlan} preferPlatformDefault={!run&&!intent&&routeDraft===undefined}
   preferManualPlan={freshPlan&&ownProduct&&imageWriteAllowed&&!initialImageTaskId&&!initialRunId&&!run&&!intent&&routeDraft===undefined} onOwnedSelection={onOwnedSelection} modelSettings={executionDisabled?undefined:<ModelServicesLink category="image-generation"/>}/>:null}
  {!loading&&memberRead&&activation==="ENABLED"&&!templates.length&&!template?<p className="text-sm text-muted-foreground">暂无可用的商品图片模板，请联系企业管理员添加。</p>:null}
  {!loading&&sources&&!sources.originals.length?<p className="text-sm text-muted-foreground">当前商品没有原始图片，补充真实素材后才能准备生成计划。</p>:null}
  {available&&sources?<>
   {selectedOwnedRoute&&!individualReferences?<p className="text-sm text-muted-foreground">可生成主图、轮播图和详情图。请选择一张共用原图，或为每个需要生成的图片组各选一张。</p>:null}
   {template&&!compatibleImageTemplate(template,platform)?<p className="text-sm text-warning-foreground">当前模板不适用于此素材目标，请选择匹配的模板或切换目标。</p>:null}
   {platform==="shein"&&requirements&&tasks.length>0&&!preparePositionsReady?<p className="text-sm text-warning-foreground">{positionHint}</p>:null}
   {templateNotice?<p role="status" className="rounded-lg bg-accent/40 p-4 text-sm">{templateNotice}</p>:null}
   <div className="grid gap-4 sm:grid-cols-2"><label className="space-y-2 text-sm">图片模板<Select disabled={locked} value={template?`${template.templateId}:${template.version}`:""} onChange={e=>{const t=templates.find(v=>`${v.templateId}:${v.version}`===e.target.value);if(t&&compatibleImageTemplate(t,platform)){invalidateReferencePreview();templateEdited.current=true;setTemplateNotice("");installTemplate(t,sources.evidence)}}}><option value="">选择模板</option>{template&&!templates.some(t=>t.templateId===template.templateId&&t.version===template.version)?<option disabled={!compatibleImageTemplate(template,platform)} value={`${template.templateId}:${template.version}`}>{template.name} v{template.version}</option>:null}{templates.filter(t=>t.lifecycle==="ACTIVE").map(t=><option key={`${t.templateId}:${t.version}`} disabled={!compatibleImageTemplate(t,platform)} value={`${t.templateId}:${t.version}`}>{t.name} v{t.version}</option>)}</Select></label><label className="space-y-2 text-sm">素材目标<Select disabled={locked} value={platform} onChange={e=>{invalidateReferencePreview();setPlatform(e.target.value as typeof platform);setRequirements(undefined);setPositions({});setPreview(null)}}><option value="product">通用商品素材</option>{editorTarget?<option value="shein">当前 SHEIN 店铺与类目</option>:null}</Select></label></div>
   {cursor?<Button size="sm" variant="outline" disabled={locked} onClick={()=>{void readTemplatesPage(cursor).then(page=>{if(active.current){setTemplates(old=>[...old,...page.items.filter(t=>!old.some(v=>v.templateId===t.templateId))]);setCursor(page.nextCursor)}}).catch(fail)}}>读取更多模板</Button>:null}
   {platform==="shein"?<section className="rounded-lg bg-muted p-4 text-sm"><p>店铺 {editorTarget?.StoreID} · 站点 {editorTarget?.Site} · 类目 {editorTarget?.CategoryID}</p><Button variant="outline" size="sm" className="mt-2" disabled={locked} onClick={()=>void loadRules()}>读取当前图片规则</Button>{restoredTarget&&target&&JSON.stringify(restoredTarget)!==JSON.stringify(target)?<Button variant="outline" size="sm" className="ml-2 mt-2" disabled={locked} onClick={useCurrentTarget}>使用当前页面目标准备新计划</Button>:null}{requirements?<><p className="mt-2">规则 {requirements.version} · 当前生成尺寸 {requirements.nativeWidth} × {requirements.nativeHeight}</p>{requirements.groups.map(g=><p key={`${g.group}:${g.skc}:${g.sku}`} className="mt-1 text-xs">{g.group} / SKC {g.skc+1}{g.group==="sku"?` / SKU ${g.sku+1}`:""}：{g.types.map(t=>`类型 ${t.type}，${t.minimum}–${t.maximum} 张${t.nativeCompatible?"":"（当前生成尺寸不适用）"}`).join("；")}</p>)}</>:null}</section>:null}
   {(colorGroupsAvailable||selectedPlatformDefault)&&!!sources.colorOptions?.length&&<label className="flex items-center gap-2 text-sm">
    <input type="checkbox" checked={groupByColor} disabled={locked} onChange={event=>{invalidateReferencePreview();setGroupByColor(event.target.checked);}}/>按颜色生成图组
   </label>}
   {groupByColor&&<fieldset disabled={locked} className="space-y-3 rounded-lg border border-border p-4">
    <legend className="font-medium">各颜色的原图</legend>
    <label className="block space-y-2 text-sm">颜色规格
     <Select value={colorOption} onChange={event=>{invalidateReferencePreview();setColorOption(event.target.value);setColorOriginals({})}}>
      <option value="">选择颜色规格</option>
      {sources.colorOptions?.map(option=><option key={option.name} value={option.name}>{option.name}</option>)}
     </Select>
    </label>
    {selectedColorOption?.groups.map(group=><fieldset key={group.value} className="space-y-2">
     <legend className="font-medium">{group.value}</legend>
     {!group.originalIds.length?<p className="text-sm">缺少此颜色的原图。请先在商品资料补图。</p>:<div className="flex flex-wrap gap-3">
      {group.originalIds.map((id,index)=>{const image=eligibleOriginals.find(entry=>entry.id===id);return image?<label key={id} className="grid gap-2 rounded border p-2 text-xs">
       <OriginalThumbnail url={image.displayUrl} width={80} alt="" className="size-20 object-contain"/>
       <span><input type="radio" name={`color-original-${group.value}`} checked={colorOriginals[group.value]===id} onChange={()=>{invalidateReferencePreview();setColorOriginals(previous=>({...previous,[group.value]:id}));}}/> {individualReferences||image.originalPosition!==undefined?`${group.value} · ${originalReferenceLabel(id,eligibleOriginals)}`:`${group.value}原图 ${index+1}`}</span>
      </label>:null})}
     </div>}
    </fieldset>)}
    <p className="text-sm text-muted-foreground">同色不同尺码共用这一套。分色生成的图片不加文字。</p>
   </fieldset>}
   {template&&sources&&!groupByColor&&<div hidden={correctingRegeneration}><ImageTextCopy key={textKey} scope={scope} source={sources.source} language={template.image.language} templateKey={`${template.templateId}:${template.version}`} taskIds={tasks} taskLabels={Object.fromEntries([...template.image.carousel,...template.image.detail].map(t=>[t.id,labels.get(t.purpose)??t.brief??t.id]))} ownItemId={translationItemId} initialMode={needsPreparationReview?"reviewed":"none"} disabled={locked||correctingRegeneration} onChange={value=>setTextDraft({key:textKey,tasksKey:JSON.stringify(tasks),value})}/></div>}
   {template?<><div role="group" aria-label={groupByColor?"每个颜色要生成的图片":"要生成的图片"} className="grid gap-4 md:grid-cols-2">{(["carousel","detail"] as const).filter(group=>allTasks.some(task=>task.group===group)).map(group=><section key={group} className="space-y-3 rounded-xl border border-border p-4"><h3 className="font-semibold">{group==="carousel"?"主图 / 轮播图":"详情图"}</h3>{allTasks.filter(t=>t.group===group).map(task=>{
    const definition=[...carouselTasks,...detailTasks].find(v=>v.purpose===task.purpose),missing=definition&&"evidence" in definition&&!sources.evidence[definition.evidence];
    return <div key={task.id} className="space-y-2"><label className="flex items-start gap-2 text-sm"><input type="checkbox" disabled={locked||!!missing} checked={tasks.includes(task.id)} onChange={e=>{invalidateReferencePreview();if(needsPreparationReview)setTextDraft(undefined);setTasks(old=>e.target.checked?[...old,task.id]:old.filter(id=>id!==task.id))}}/><span>{labels.get(task.purpose)??task.brief??"自定义任务"}{missing?<small className="block text-warning-foreground">缺少真实依据，请补充商品资料或取消该项</small>:null}</span></label>{platform==="shein"&&tasks.includes(task.id)?<OfficialPosition value={positions[task.id]} requirements={requirements} disabled={locked} generated onChange={value=>setPositions(old=>({...old,[task.id]:value}))}/>:null}</div>
   })}</section>)}</div>
   {individualReferences&&slotPicks.length>0?<section aria-label="逐张选择参考原图" className="space-y-2">
    <h4 className="text-sm font-medium">逐张选择参考原图</h4>
    <p className="text-xs text-muted-foreground">{maximumReferences>1?`每张成品可使用最多 ${maximumReferences} 张原图。先选主参考，再补充其他角度。`:"每张成品使用一张参考图。已经共用的原图可以逐张换掉。"}</p>
    <div className="grid gap-2 sm:grid-cols-2">{slotPicks.map(({task,color,key,originals,originalIds})=>
     <OriginalReferenceList key={key} title={[color,labels.get(task.purpose)??task.brief??task.id].filter(Boolean).join(" · ")}
      choices={originals} allOriginals={eligibleOriginals} selected={originalIds} maximum={maximumReferences} disabled={locked} onPreview={setPhoto}
      onSelect={ids=>{invalidateReferencePreview();setOriginalOverrides(previous=>({...previous,[key]:ids}));}}/>)}</div>
    {distinctOriginals>16?<p role="alert">每套最多可使用 16 张不同的原图，请调整部分选择。</p>:null}
   </section>:null}
    {groupByColor?<div className="space-y-2">
     {!individualReferences&&!colorTemplateReady?<p className="text-sm">请选择允许共用一张原图的模板。</p>:null}
     {colorImageCount>maxImageSetImages?<p className="text-sm text-warning-foreground">每次最多生成 {maxImageSetImages} 张，请减少要生成的图片。</p>:null}
     {selectedColorOption?<p className="text-sm">每色 {tasks.length} 张 · {selectedColorOption.groups.length} 个颜色 · 共 {colorImageCount} 张</p>:null}
     <Button disabled={locked||!canPrepareColors} onClick={()=>newPreparation()}>准备分色图组{selectedColorOption?`（${colorImageCount} 张）`:""}</Button>
    </div>:<>
     <p className="text-xs text-muted-foreground">背景：{template.image.background} · 文字：{template.image.language}{!individualReferences&&(template.image.shareOriginals?" · 两组共用原始素材，分别生成与计费":" · 两组分别选择原始素材，分别生成与计费")}</p>
     {individualReferences?<details><summary className="cursor-pointer text-sm">查看原图或设置默认参考</summary>
      {template.image.shareOriginals?originalChoices("共用原始素材",shared,setShared):<div className="grid gap-4 md:grid-cols-2">{originalChoices("主图素材",carousel,setCarousel)}{originalChoices("详情素材",detail,setDetail)}</div>}
     </details>:template.image.shareOriginals?originalChoices("共用原始素材",shared,setShared):<div className="grid gap-4 md:grid-cols-2">{originalChoices("主图素材",carousel,setCarousel)}{originalChoices("详情素材",detail,setDetail)}</div>}
     <Button disabled={locked||correctingRegeneration||!canPrepare||!textSelection} onClick={()=>newPreparation()}>{`准备整套图片计划（${tasks.length} 项）`}</Button>
    </>}
   </>:<p className="text-sm">请在智能体配置中创建图片模板并设为默认，或选择已有模板。</p>}
  </>:null}
  {recentUnavailable?<p role="status">已读取页中有 {recentUnavailable} 个原任务无法读取，记录已保留。</p>:null}
   {recent.length?<label className="block space-y-2 text-sm">本商品最近任务<Select disabled={locked} value={run?.runId??""} onChange={e=>{if(e.target.value){setPreview(null);setSelected([]);void readRun(e.target.value).catch(fail)}}}><option value="">选择原任务</option>{recent.map(item=><option key={item.runId} value={item.runId}>{imageResultLabel(item.runId===run?.runId?run:item)} · {new Date(item.createdAt).toLocaleString()}</option>)}</Select></label>:null}
  {recentCursor?<Button variant="outline" disabled={locked} onClick={()=>void loadMoreRuns()}>加载更多图片任务</Button>:null}
  {run?<section className="space-y-4 border-t border-border pt-5">{run.releaseSummary?<ReleasedImageResult run={run} scope={stableScope} busy={busy} onRefresh={()=>void readRun(run.runId).catch(fail)}/>:<><div className="flex flex-wrap items-center justify-between gap-3"><div><h3 className="font-semibold">{imageResultLabel(run)}</h3><p className="text-xs text-muted-foreground">任务 {run.runId} · {run.slots.filter(s=>s.status==="accepted").length}/{run.images} 张{run.outputRecoverySummary?.slots.length?"候选可查看":"已生成"} · {run.unitVersion===providerImageUsageUnit?providerImageUsageLabel(run):`${run.outputRecoverySummary?"已结算用量":"已确认用量"} ${formatMicropoints(run.settledPoints)} 点`}</p></div><Button variant="outline" disabled={busy} onClick={()=>void readRun(run.runId).catch(fail)}>刷新原任务</Button></div>
   {run.executionMode?<p className="text-sm">本次权限：{executionModeLabels[run.executionMode]} · 模式版本 {run.modeRevision}</p>:<p className="text-sm text-warning-foreground">本次权限模式不可用，只能查看原记录。</p>}
   {run.plan.Method?<ImageMethodSummary scope={stableScope} method={run.plan.Method} refresh={run}/>:<p className="text-sm text-muted-foreground">计划使用的方法：不使用技能</p>}
   <section aria-label="已固定的图片文案" className="space-y-2 rounded-lg bg-success p-4 text-sm"><h4 className="font-semibold">目标语言：{imageTextLanguageNames[run.plan.Text.Language]??run.plan.Text.Language}（{run.plan.Text.Language}）</h4>{run.plan.Text.Mode==="reviewed"&&run.plan.Text.Copy?<><ul>{run.plan.Text.Copy.Lines.map((line,index)=><li key={index} className="break-words">{line}</li>)}</ul><p className="text-muted-foreground">审核 {run.plan.Text.Copy.Review.proposalId} · 修订 {run.plan.Text.Copy.Review.revision} · 适用任务：{run.plan.Text.TaskIDs?.join("、")}</p></>:<p>本次已选择不加文字。</p>}<p className="text-muted-foreground">语言和文案随原计划固定，恢复任务不会重新翻译。生成结果仍须人工检查，不合格图片不采用。</p></section>
   {executionDisabled?<p className="text-sm">图片执行已关闭，可查看原任务和结算记录。</p>:null}
   {run.modeUnavailableReason==="EXECUTION_MODE_CHANGED"?<p className="text-sm text-warning-foreground">权限配置已变化，本次运行不能获得新权限；请保留原请求，重新确认新运行。</p>:null}
   {run.executionMode==="read_only"?<p className="text-sm">只读模式不能生成图片或保存正式素材。</p>:null}
   {colorRework?<section aria-label="核对单图返工" className="space-y-2">
    <p className="font-medium">{imageSlotLabel(run.slots[0]!)} · 单张返工</p>
    <p className="break-words text-sm">构图要求：{run.slots[0]?.recipe.Composition||"沿用原配方"}</p>
    <p className="text-sm">采用新图时保留其余 {colorRework.Count-1} 张。</p>
    {matchesReworkHead?null:<p className="text-sm text-muted-foreground">{inventory&&run.status!=="completed"?"请核对当前正式图片，本次替换须以原素材版本保存。":""}</p>}
   </section>:null}
   {run.plan.ColorImages&&!run.plan.PerSlotReferences&&!colorRework?<section aria-label="核对本次分色图组" className="space-y-2">
    <h4 className="font-semibold">本次分色图组</h4>
    <p className="text-sm">{run.plan.ColorImages.groups.length} 个颜色 · 共 {run.images} 张</p>
    <ul className="grid gap-2 sm:grid-cols-3">{run.plan.ColorImages.groups.map(group=>{
     const original=run.originals.find(image=>image.ID===group.originalId);
     const slots=run.slots.filter(slot=>slot.recipe.Placement.Color===group.color);
     return <li key={group.color} className="space-y-2 rounded-lg border border-border p-3 text-sm">
      <p className="flex items-center justify-between gap-2"><strong>{group.color}</strong><span>{slots.length} 张</span></p>
      {original?<ImageSetPhoto photo={{url:original.DisplayURL,label:`${group.color}原图`,width:original.Width,height:original.Height}} alt={`${group.color}原图`} className="h-20 w-full object-contain" onPreview={setPhoto}/>:<p>暂时无法预览该颜色的原图。</p>}
      <p className="text-muted-foreground">{slots.map(imageSlotPurpose).join("、")}</p>
     </li>;
    })}</ul>
   </section>:null}
    {run.policyAdoption?<p className="text-sm">正式素材已按完全访问策略采用，未经逐项人工审阅。{run.status!=="completed"?"原工作流状态仍在核实，请沿用原操作编号。":""}</p>:null}
   {run.slots.some(slot=>slot.referencePriceVersion)?<p className="text-xs text-muted-foreground">本计划含图片参考估算（版本 {Array.from(new Set(run.slots.map(slot=>slot.referencePriceVersion).filter(Boolean))).join("、")}）：预留按估算参数，结算按原用量与冻结参考价；缺输入细分时按较高输入参考费率估算。缺基础用量或超出预留保持待核实，不自动补扣或重试。</p>:null}
   {!reviewingReferences?planConfirmation:(
    <div className="space-y-1">
     <h4 className="font-medium">核对本次参考原图</h4>
     <p className="text-sm text-muted-foreground">生成会使用下方的原图。若在上方改选，请先重新准备计划。</p>
    </div>
   )}
   {run.block&&!run.outputRecoverySummary?<p className="text-sm text-warning-foreground">任务暂时停止：{run.block.Code}</p>:null}
   <div role={reviewingReferences?"region":undefined} aria-label={reviewingReferences?"核对本次参考原图":undefined}
    className="grid gap-4 md:grid-cols-2">{displayedSlots.map(slot=>{
    const awaitingProvider=run.status==="executing"&&slot.providerAccepted&&!slot.errorCode;
    return <article key={slot.slotId} className="space-y-3 rounded-xl border border-border p-4"><div className="flex justify-between gap-3"><h4 className="font-medium">{imageSlotLabel(slot)}</h4><span className="text-xs text-muted-foreground">{awaitingProvider?"已受理，等待出图":paidOutputLabel(run,slot.slotId,slot.attempt)??stateNames[slot.status]??slot.status}</span></div><div className="grid grid-cols-2 gap-3"><div><p className="mb-2 text-xs text-muted-foreground">原始素材</p>{slot.recipe.References.map((ref,index)=>{const image=run.originals.find(a=>a.ID===ref.AssetID);const role=slot.recipe.References.length>1?(index===0?"主参考":`补充参考 ${index}`):"参考原图";return image?<div key={ref.AssetID}>{slot.recipe.References.length>1?<p className="text-xs text-muted-foreground">{role}</p>:null}<ImageSetPhoto photo={{url:image.DisplayURL,label:`${imageSlotLabel(slot)} · ${role}`,width:image.Width,height:image.Height}} alt="本图使用的原始素材" className="h-32 w-full object-contain" onPreview={setPhoto}/></div>:null})}</div><div><p className="mb-2 text-xs text-muted-foreground">生成结果</p>{slot.candidates.map(candidate=>{const choice:ImageSetChoice={kind:"generated",run_id:run.runId,plan_revision:run.planRevision,slot_id:slot.slotId,attempt:slot.attempt,result_digest:run.resultDigest,asset_id:candidate.assetId,presentation:{group:slot.recipe.Placement.Group,...slot.recipe.Placement.Color?{order:slot.recipe.Placement.Order,color:slot.recipe.Placement.Color}:{order:1}},...slot.recipe.OfficialPlacement?{official_placement:toPosition(slot.recipe.OfficialPlacement)}:{}};const view={key:`generated:${run.runId}:${candidate.assetId}`,url:candidate.url,label:imageSlotLabel(slot),choice};return <div key={candidate.assetId}><ImageSetPhoto photo={{url:candidate.url,label:`${view.label} · 生成结果`,width:candidate.width,height:candidate.height}} alt="生成结果" className="h-32 w-full object-contain" onPreview={setPhoto}/><Button size="sm" variant="outline" className="mt-2" disabled={locked||!run.approvalAvailable} onClick={()=>choose(view)}>{selected.some(v=>v.key===view.key)?"取消采用":colorRework?"选择采用新图":"选择采用"}</Button></div>})}{!slot.candidates.length?<p className="flex h-32 items-center justify-center rounded-lg bg-muted text-xs text-muted-foreground">{awaitingProvider?null:paidOutputLabel(run,slot.slotId,slot.attempt)||imageSlotResultLabel(run,slot)||stateNames[slot.status]||slot.status}</p>:null}</div></div>{run.colorReworkAvailable&&inventory?.target.assets.some(image=>image.run_id===run.runId&&image.plan_revision===run.planRevision&&image.slot_id===slot.slotId)?<Button type="button" variant="outline" size="sm" disabled={locked} aria-label={`重新生成这张：${imageSlotLabel(slot)}`} onClick={()=>setColorReworkDraft({runId:run.runId,slotId:slot.slotId,composition:""})}>重新生成这张</Button>:null}
   {slot.openAIUsage&&<div className="rounded-lg bg-muted/60 p-3 text-xs leading-5 text-muted-foreground">
     <p>企业自有 OpenAI · {slot.recipe.Quote.Model} · 硕米不扣 AI 点</p>
     {slot.openAIUsage.known?<>{!slot.openAIUsage.imageReturned&&<p>本次返回的图片不可用。</p>}<p>模型用量（Token）　输入 {slot.openAIUsage.input}　输出 {slot.openAIUsage.output}　合计 {slot.openAIUsage.total}</p>
      {slot.openAIUsage.requestId&&<details><summary>查看请求编号</summary><span className="break-all">{slot.openAIUsage.requestId}</span></details>}</>:<p>本次用量待核实，请勿重复提交。</p>}
    </div>}
    {colorReworkDraft?.runId===run.runId&&colorReworkDraft.slotId===slot.slotId?<div className="space-y-2">
    {runSources?.perSlotReferencesAvailable&&runSources.colorOptions?<OriginalReferenceList title="返工参考原图"
     choices={runSources.originals.filter(original=>runSources.colorOptions?.find(option=>option.name===run.plan.ColorImages?.option)?.groups.find(group=>group.value===slot.recipe.Placement.Color)?.originalIds.includes(original.id))}
     allOriginals={runSources.originals} selected={colorReworkDraft.originalIds??slot.recipe.References.map(ref=>ref.AssetID)}
     maximum={routeReady&&(!routeDraft||routeDraft.RevisionID===run.plan.Route?.RevisionID)?maximumReferences:slot.recipe.References.length}
     disabled={locked} onPreview={setPhoto}
     onSelect={ids=>setColorReworkDraft({...colorReworkDraft,originalIds:ids.length===slot.recipe.References.length&&slot.recipe.References.every((ref,i)=>ref.AssetID===ids[i])?undefined:ids})}/>:null}
    <label className="block text-sm" htmlFor={`composition-${slot.slotId}`}>构图要求（可选）</label>
    <Input id={`composition-${slot.slotId}`} autoFocus placeholder="例如：展示外套结构，画面不出现人物" value={colorReworkDraft.composition}
     disabled={locked} onChange={event=>setColorReworkDraft({...colorReworkDraft,composition:event.target.value})}/>
    <div className="flex flex-wrap gap-2"><Button disabled={locked||!runTemplate||!executionMode||!imageCompositionSchema.safeParse(colorReworkDraft.composition).success} onClick={prepareColorRework}>准备这张图片</Button>
    <Button variant="ghost" disabled={locked} onClick={()=>setColorReworkDraft(undefined)}>取消</Button></div>
    {!imageCompositionSchema.safeParse(colorReworkDraft.composition).success?<p role="alert" className="text-sm">请将构图要求写成一行，并缩短后重试。</p>:null}
   </div>:null}
   {run.regenerationAvailable?<label className="flex items-center gap-2 text-xs"><input type="checkbox" disabled={locked} checked={regenerate.includes(slot.slotId)} onChange={e=>{setRegenerationTextDraft(undefined);setRegenerate(old=>e.target.checked?[...old,slot.slotId]:old.filter(id=>id!==slot.slotId))}}/>{run.unitVersion===providerImageUsageUnit?`重新生成此项，另行确认 ${imageRunProvider(run)} 调用`:"重新生成此项"}</label>:null}{run.plan.PerSlotReferences&&runSources&&regenerate.includes(slot.slotId)?<OriginalReferenceList title="返工参考原图" choices={runSources.originals} allOriginals={runSources.originals}
    selected={reworkOriginals[photoReworkKey(run.runId,slot.slotId)]??slot.recipe.References.map(ref=>ref.AssetID)} maximum={maximumReferences} disabled={locked} onPreview={setPhoto}
    onSelect={ids=>setReworkOriginals(previous=>({...previous,[photoReworkKey(run.runId,slot.slotId)]:ids}))}/>:null}
   {official&&regenerate.includes(slot.slotId)?<div className="space-y-2"><OfficialPosition value={positions[slot.slotId]} requirements={requirements} disabled={locked||!requirements} generated onChange={position=>setPositions(old=>({...old,[slot.slotId]:position}))}/>{!currentOfficialPosition(positions[slot.slotId],requirements)?<p className="text-sm text-warning-foreground">请按当前规则确认此项的图片位置与类型。</p>:null}</div>:null}</article>})}</div>
   {reviewingReferences?planConfirmation:null}
   {priorRuns.length&&!colorRework?<section className="space-y-3 rounded-xl border border-border p-4"><h4 className="font-medium">原任务成功结果</h4><p className="text-xs text-muted-foreground">可与本次重生成结果一起明确选择，保留原结果身份，不再次生成或扣点。</p><div className="grid gap-3 sm:grid-cols-2">{priorRuns.flatMap(parent=>parent.slots.flatMap(slot=>slot.status==="accepted"?slot.candidates.map(candidate=>{const view=priorChoice(parent,slot,candidate);return <article key={view.key} className="space-y-2"><p className="text-sm">{view.label}</p><p className="text-xs text-muted-foreground">任务 {parent.runId}</p><ImageSetPhoto photo={{url:view.url,label:view.label,width:candidate.width,height:candidate.height}} alt={view.label} className="h-32 w-full object-contain" onPreview={setPhoto}/><Button size="sm" variant="outline" disabled={locked||!run.approvalAvailable||!parent.candidateSelectionAvailable} onClick={()=>choose(view)}>{selected.some(v=>v.key===view.key)?"取消采用原任务结果":"采用原任务结果"}</Button></article>}):[]))}</div>{priorRuns.at(-1)?.plan.Regeneration&&!priorRuns.some(p=>p.runId===priorRuns.at(-1)?.plan.Regeneration?.RunID)?<Button size="sm" variant="outline" disabled={locked} onClick={()=>void readEarlierParent()}>读取更早的原任务结果</Button>:null}</section>:null}
   {run.outputRecoverySummary?<>{run.outputRecoverySummary.slots.length?<p role="status" className="rounded-lg bg-accent p-4 text-sm">原生成已成功，已结算 {formatMicropoints(run.outputRecoverySummary.settledPoints)} 点。{run.outputRecoverySummary.slots.every(p=>p.unavailable)?"原结果已证明不可用；保留结算和失败证据，不重新生成。":hasRecoverablePaidOutput(run)?"候选图尚未恢复；恢复只读取原结果，不调用模型、不重复扣费。":"原结果结算已确认，当前没有可执行的恢复操作。"}</p>:null}<details className="rounded-lg border border-border p-4 text-sm"><summary>原始失败记录与结算依据</summary><p className="mt-2 break-all">原始状态：{run.status} · 原始代码：{run.block?.Code??"无"}</p>{run.outputRecoverySummary.slots.map(p=><p key={p.slotId}>{p.slotId} · 原尝试 {p.attempt} · 已结算 {formatMicropoints(p.points)} 点 · {p.unavailable?"原结果不可用":executionDisabled?"当前仅可查看原记录":hasRecoveryEffect(run,p.slotId,p.attempt)?"原结果待恢复":"原结果待核实"}</p>)}{run.outputRecoverySummary.releasedSlots?.map(p=><p key={p.slotId}>{p.slotId} · 原尝试 {p.attempt} · 未生成，点数已释放 {formatMicropoints(p.points)} 点</p>)}<p>原回执、结算和审计证据保留，原请求未重新生成。</p></details></>:null}
   {(run.recoverableEffects??[]).map(effect=>{
    const paid=run.outputRecoverySummary?.slots.find(p=>p.slotId===effect.SlotID&&p.attempt===effect.Attempt);
    const released=run.outputRecoverySummary?.releasedSlots?.find(p=>p.slotId===effect.SlotID&&p.attempt===effect.Attempt);
    const recoveryOffered=!executionDisabled&&!released&&!paid?.unavailable;
    return <div key={`${effect.SlotID}:${effect.Attempt}`} className="rounded-lg bg-warning p-3 text-sm">
     {effect.SlotID}：{run.unitVersion===providerImageUsageUnit?`${imageRunProvider(run)} 原任务待核实。查询只读取这次任务。`:released?`未生成，点数已释放 ${formatMicropoints(released.points)} 点。`:paid?(paid.unavailable?"已结算，原结果不可用。":`已生成，已结算 ${formatMicropoints(paid.points)} 点。${executionDisabled?"":"原结果待恢复。"}`):"原调用待核实，点数预留保留。"}
     {recoveryOffered&&imageWriteAllowed?<Button className="ml-3" variant="outline" size="sm" disabled={locked||run.status==="failed"} onClick={()=>void send({action:"recover",runId:run.runId,body:{actionId:crypto.randomUUID(),planRevision:run.planRevision,slotId:effect.SlotID,attempt:effect.Attempt}})}>{paid?"恢复原结果":"核实原调用"}</Button>:null}
    </div>;
   })}
   {colorReworkNotSaved?<p role="status" className="text-sm">商品素材已更新，本次图片未保存。</p>:null}
   {cancellationReceipt?<p role="status" className="text-sm">{cancellationReconciling?"已停止派发，原结果待核实":cancellationReceipt.FailureCode?"取消尚未完成，可继续原取消":"正在取消"}</p>:null}
   {imageWriteAllowed&&!executionDisabled&&run.pendingCommand&&!colorReworkNotSaved&&!cancellationReconciling&&(!cancellationReceipt||cancellationReceipt.FailureCode)?<Button variant="outline" disabled={locked} onClick={()=>void send({action:"resume",runId:run.runId,body:{actionId:run.pendingCommand!.ActionID}})}>{cancellationReceipt?"继续原取消":"继续核实原保存操作"}</Button>:null}
   {imageWriteAllowed&&!executionDisabled&&run.status==="failed"&&run.generationAdmitted&&!run.regenerationAvailable&&!run.pendingCommand?<div className="rounded-lg bg-warning p-3 text-sm"><p>{run.unitVersion===providerImageUsageUnit?"任务未完成。恢复会沿用原任务和期限，先核实已提交的生成请求。":"工作流未完成。恢复沿用原任务、点数预算和期限；原调用未明时先核实，超期后不派发新图片。"}</p><Button className="mt-2" variant="outline" disabled={locked} onClick={()=>void send({action:"restart",runId:run.runId,body:{planRevision:run.planRevision,planDigest:run.planDigest,quoteDigest:run.quoteDigest}})}>恢复原失败任务</Button></div>:null}
   {run.regenerationAvailable?<div><p className="mb-2 text-xs text-muted-foreground">{runTemplate?`重新生成沿用原任务模板${runTemplate.name?` ${runTemplate.name}`:""} v${runTemplate.version} 和原始素材。${run.unitVersion===providerImageUsageUnit?`另行确认 ${imageRunProvider(run)} 调用次数。`:"请核对本次需要重新生成的图片。"}`:"原任务模板尚不可读取，暂不能重新生成。"}</p>{correctingRegeneration&&runTemplate&&runSources?<section aria-label="重新生成文案纠正" className="mb-4 space-y-3"><p className="text-sm text-warning-foreground">原审核译文已被明确拒绝。请按原任务模板和来源重新读取并确认文案，或明确选择不加文字；原计划、准确技能和原请求保留。取消重新生成勾选后可准备整套新计划。</p><ImageTextCopy key={regenerationTextKey} scope={scope} source={run.plan.Source} language={runTemplate.image.language} templateKey={`${runTemplate.templateId}:${runTemplate.version}`} taskIds={regenerate} taskLabels={Object.fromEntries([...runTemplate.image.carousel,...runTemplate.image.detail].map(t=>[t.id,labels.get(t.purpose)??t.brief??t.id]))} ownItemId={translationItemId} initialMode="reviewed" disabled={locked} onChange={value=>setRegenerationTextDraft({key:regenerationTextKey,value})}/></section>:null}{official&&requirements&&regenerate.length>0&&!regeneratePositionsReady?<p className="mb-2 text-sm text-warning-foreground">{positionHint}</p>:null}<Button variant="outline" disabled={locked||!canRegenerate} onClick={()=>newPreparation(run)}>准备所选 {regenerate.length} 项的新计划</Button></div>:null}
   {imageWriteAllowed&&!executionDisabled&&run.status!=="completed"&&run.status!=="cancelled"&&run.status!=="failed"&&!run.pendingCommand?<Button variant="ghost" disabled={locked} onClick={()=>void send({action:"cancel",runId:run.runId,body:{actionId:crypto.randomUUID(),planRevision:run.planRevision}})}>{colorRework?run.status==="awaiting_plan_approval"?"取消本次重做计划":run.status==="awaiting_final_approval"?"保留当前图片":"取消剩余工作":"取消剩余工作"}</Button>:null}
   {originRunId&&(["cancelled","failed","completed"].includes(run.status)||colorReworkNotSaved)?<Button variant="outline" disabled={locked} onClick={()=>void backToOriginalImages()}>返回当前图片</Button>:null}
   {imageWriteAllowed&&run.approvalAvailable&&inventory?<section className="space-y-4"><h3 className="font-semibold">选择本次完整正式素材集合</h3><p className="text-sm text-muted-foreground">仅保存下面明确采用的图片，按组内顺序保存。未选择的结果保留在原任务中。</p>{!run.plan.ColorImages&&<><div className="flex flex-wrap gap-2">{runSources?.originals.filter(image=>!image.managed).map((image,i)=><Button key={image.id} variant="outline" size="sm" disabled={locked} onClick={()=>choose({key:`source:${image.id}`,url:image.displayUrl,label:`原图 ${image.originalPosition??i+1}`,choice:{kind:"source",source_id:image.id,presentation:{group:"carousel",order:1}}})}>选择原图 {image.originalPosition??i+1}</Button>)}</div>{([inventory.target,inventory.generic] as const).map((pool,poolIndex)=>pool?.assets.length?<div key={poolIndex} className="space-y-2"><p className="text-xs text-muted-foreground">{poolIndex?"已批准的通用素材（采用到当前平台）":"当前正式素材"}</p><div className="flex flex-wrap gap-2">{pool.assets.map((image,i)=><Button key={image.id} variant="outline" size="sm" disabled={locked} onClick={()=>choose({key:`approved:${pool.approval_action_id}:${image.id}`,url:image.url,label:`${poolIndex?"通用":"正式"}素材 ${i+1}`,choice:{kind:"approved",approval_action_id:pool.approval_action_id,asset_id:image.id,...poolIndex?{generic_head:pool.head}:{},presentation:image.presentation??{group:"carousel",order:1},...image.official_placement?{official_placement:image.official_placement}:{}}})}>采用素材 {i+1}</Button>)}</div></div>:null)}
    {runSources?.manualReplacementAvailable?<div className="space-y-2"><h4 className="text-sm font-medium">人工文件替换</h4><SourceImageUploader scope={stableScope} disabled={busy||!!intent} onBlocked={blockMedia} onImage={()=>undefined} onMedia={image=>{if(busy||intent)return;setPreview(null);const view:ChoiceView={key:`manual:${image.hash}`,url:image.url,label:"人工上传图片",choice:{kind:"manual",manual_media:{hash:image.hash,bytes:image.bytes},presentation:{group:"carousel",order:1}}};setSelected(old=>old.some(v=>v.key===view.key)?old:old.length<40?[...old,view]:old)}}/><p className="text-xs text-muted-foreground">上传后的图片仍需加入完整选择并人工批准，替换不会调用生成模型。</p></div>:null}</>}{!colorRework?<ol className="space-y-3">{selected.map((item,index)=><li key={item.key} className="grid gap-3 rounded-lg border border-border p-3 sm:grid-cols-[80px_1fr]"><ImageSetPhoto photo={{url:item.url,label:`拟采用：${item.label}`}} alt={`拟采用：${item.label}`} className="h-20 w-20 object-contain" onPreview={setPhoto}/><div className="space-y-2"><p className="text-sm">{index+1}. {item.label}</p><div className="flex flex-wrap gap-2"><Select aria-label={`${item.label} 素材组`} disabled={locked||!!item.choice.presentation.color} value={item.choice.presentation.group} onChange={e=>updateChoice(index,c=>{c.presentation.group=e.target.value as "carousel"|"detail"})}><option value="carousel">主图 / 轮播</option><option value="detail">详情图</option></Select><Button size="sm" variant="ghost" disabled={locked||index===0} onClick={()=>{setPreview(null);setSelected(old=>{const next=[...old];[next[index-1],next[index]]=[next[index]!,next[index-1]!];return next})}}>上移</Button><Button size="sm" variant="ghost" disabled={locked||index===selected.length-1} onClick={()=>{setPreview(null);setSelected(old=>{const next=[...old];[next[index+1],next[index]]=[next[index]!,next[index+1]!];return next})}}>下移</Button><Button size="sm" variant="ghost" disabled={locked} onClick={()=>choose(item)}>移除</Button></div>{official?<OfficialPosition value={item.choice.official_placement?fromPosition(item.choice.official_placement):undefined} requirements={requirements} generated={false} disabled={locked} onChange={value=>updateChoice(index,c=>{c.official_placement=toPosition(value)})}/>:null}</div></li>)}</ol>:null}<Button variant="outline" disabled={locked||!selected.length||!selectedPositionsReady||
    !!colorRework&&!matchesReworkHead||!!run.plan.ColorImages&&!colorRework&&selected.length!==run.slots.length} onClick={()=>void previewSelection()}>预览完整选择</Button>{preview?<div className="rounded-xl bg-success p-4 text-sm"><p>将按以上顺序保存 {preview.command.choices.length} 张图片，更新当前正式素材集合。</p><Button className="mt-3" disabled={locked||!imageWriteAllowed} onClick={()=>void send({action:"approve",runId:run.runId,body:{...preview.command,selectionDigest:preview.digest}})}>人工批准并保存素材</Button></div>:null}
   </section>:null}
   {(run.status==="completed"||colorRework)&&inventory?<section aria-label="当前正式图片" className="space-y-2"><h4 className="font-medium">当前正式图片</h4><div className="grid grid-cols-2 gap-3 sm:grid-cols-3">{inventory.target.assets.map((image,i)=><figure key={image.id}><ImageSetPhoto photo={{url:image.url,label:image.id===colorRework?.ReplacedAssetID?"正在返工的原正式图":`正式素材 ${i+1}`,width:image.width,height:image.height}} alt={image.id===colorRework?.ReplacedAssetID?"正在返工的原正式图":`正式素材 ${i+1}`} className="h-32 w-full object-contain" onPreview={setPhoto}/><figcaption className="mt-2 text-xs text-muted-foreground">{image.presentation?.color?`${image.presentation.color} · `:""}{image.presentation?.group==="detail"?"详情":"主图 / 轮播"} · {image.presentation?.order??i+1}</figcaption></figure>)}</div></section>:null}
  </>}</section>:null}
 </div>;
 }
}

function imageSlotLabel(slot:ImageSetRun["slots"][number]){
 const {Color}=slot.recipe.Placement;
 return Color?`${Color} · ${imageSlotPurpose(slot)}`:imageSlotPurpose(slot);
}

function imageSlotPurpose(slot:ImageSetRun["slots"][number]){
 return labels.get(slot.recipe.Purpose)??`${slot.recipe.Placement.Group==="detail"?"详情图":"主图 / 轮播"} ${slot.recipe.Placement.Order}`;
}

type OriginalReference = z.infer<typeof imageSetSourcesSchema>["originals"][number];

function originalReferenceLabel(id:string,originals:OriginalReference[]){
 const index=originals.findIndex(original=>original.id===id);
 return `原图 ${originals[index]?.originalPosition??index+1}`;
}

function photoReworkKey(runId:string,slotId:string){return `${runId}:${slotId}`;}

function originalSelection(ids:string[]){
 return ids.length>1?{originalIds:ids}:{originalId:ids[0]};
}

function OriginalReferenceList({title,choices,allOriginals,selected,maximum,disabled,onSelect,onPreview}:{
 title:string;
 choices:OriginalReference[];
 allOriginals:OriginalReference[];
 selected:string[];
 maximum:number;
 disabled:boolean;
 onSelect:(ids:string[])=>void;
 onPreview:(photo:PhotoView)=>void;
}){
 const [primary,...supporting]=selected;
 const available=choices.filter(photo=>!selected.includes(photo.id));
 const multiple=maximum>1||supporting.length>0;
 return <div className="space-y-2">
  <OriginalReferenceSelect title={multiple?`${title} · 主参考`:title} choices={choices.filter(photo=>!supporting.includes(photo.id))}
   allOriginals={allOriginals} selected={primary??""} disabled={disabled} onPreview={onPreview}
   onSelect={id=>onSelect([id,...supporting])}/>
  {supporting.map(id=>{
   const photo=choices.find(original=>original.id===id);
   const label=originalReferenceLabel(id,allOriginals);
   return <div key={id} className="space-y-2 rounded-lg border border-border p-3">
    {photo?<ImageSetPhoto photo={{url:photo.displayUrl,label:`补充参考 · ${label}`,width:photo.width,height:photo.height}}
     alt={`补充参考 · ${label}`} className="h-20 w-full object-contain" onPreview={onPreview}/>:<p className="text-sm">这张补充图已不可用。</p>}
    <div className="flex flex-wrap gap-2">
     <Button type="button" size="sm" variant="outline" disabled={disabled||!photo} onClick={()=>onSelect([id,...selected.filter(value=>value!==id)])}>设为主参考</Button>
     <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={()=>onSelect(selected.filter(value=>value!==id))}>移除补充图</Button>
    </div>
   </div>;
  })}
  {primary&&selected.length<maximum&&available.length>0?<label className="block text-sm">添加补充参考图
   <select className="w-full rounded border border-border bg-background p-2" value="" disabled={disabled}
    onChange={event=>{if(event.target.value)onSelect([...selected,event.target.value])}}>
    <option value="" disabled>选择其他角度</option>
    {available.map(photo=><option key={photo.id} value={photo.id}>{originalReferenceLabel(photo.id,allOriginals)}</option>)}
   </select>
  </label>:null}
  {selected.length>maximum?<p role="alert" className="text-sm">当前模型每张最多使用 {maximum} 张原图，请移除多余图片。</p>:null}
 </div>;
}

function OriginalReferenceSelect({title,choices,allOriginals,selected,disabled,onSelect,onPreview}:{
 title:string;
 choices:OriginalReference[];
 allOriginals:OriginalReference[];
 selected:string;
 disabled:boolean;
 onSelect:(id:string)=>void;
 onPreview:(photo:PhotoView)=>void;
}){
 const selectedPhoto=choices.find(original=>original.id===selected);
 const previewLabel=`${title} · ${originalReferenceLabel(selected,allOriginals)}`;
 return <div className="space-y-2 rounded-lg border border-border p-3">
  <label className="flex flex-col gap-1 text-sm">{title}
   <select className="w-full rounded border border-border bg-background p-2" value={selectedPhoto?.id??""}
    disabled={disabled||!choices.length} onChange={event=>onSelect(event.target.value)}>
    <option value="" disabled>{choices.length?"选择原图":"缺少可用原图"}</option>
    {choices.map(original=>(
     <option value={original.id} key={original.id}>
      {originalReferenceLabel(original.id,allOriginals)}{original.width>0&&original.height>0?` · ${original.width}×${original.height}`:""}
     </option>
    ))}
   </select>
  </label>
  {selectedPhoto?<ImageSetPhoto
   photo={{url:selectedPhoto.displayUrl,label:previewLabel,width:selectedPhoto.width,height:selectedPhoto.height}}
   alt={previewLabel} className="h-24 w-full rounded border border-border object-contain" onPreview={onPreview}
  />:null}
 </div>;
}

function useOriginalDisplay(url:string){
 const {user,effectiveOrganization}=useWorkbenchContext();
 const userId=user?.id,organizationId=effectiveOrganization?.id;
 const managed=managedImageSetOriginalPath(url);
 const [loaded,setLoaded]=useState<{key:string;url?:string}>();
 const key=JSON.stringify([url,userId,organizationId]);
 useEffect(()=>{
  if(!managed||!userId||!organizationId)return;
  const abort=new AbortController();
  let objectURL:string|undefined;
  void (async()=>{
   try{
    const response=await fetch(url,{headers:{"X-Expected-User-ID":userId,"X-Expected-Organization-ID":organizationId},
     credentials:"same-origin",cache:"no-store",redirect:"error",signal:abort.signal});
    if(!response.ok||!['image/jpeg','image/png'].includes(response.headers.get("content-type")??""))throw new Error("Original image unavailable");
    const data=await response.blob();
    if(abort.signal.aborted)return;
    if(!data.size||data.size>3*1024*1024)throw new Error("Original image unavailable");
    objectURL=URL.createObjectURL(data);
    setLoaded({key,url:objectURL});
   }catch{if(!abort.signal.aborted)setLoaded({key});}
  })();
  return ()=>{abort.abort();if(objectURL)URL.revokeObjectURL(objectURL);};
 },[managed,url,userId,organizationId,key]);
 return {imageURL:managed?(loaded?.key===key?loaded.url:undefined):url,failed:loaded?.key===key&&!loaded.url};
}

function OriginalThumbnail({url,width,alt,className}:{url:string;width:number;alt:string;className:string}){
 const {imageURL,failed}=useOriginalDisplay(url);
 return imageURL?<Image src={imageURL} width={width} height={width} unoptimized alt={alt} className={className}/>:<span className="text-xs">{failed?"无法预览":"正在读取原图"}</span>;
}

function ImageSetPhoto({photo,alt,className,onPreview}:{photo:PhotoView;alt:string;className:string;onPreview:(photo:PhotoView)=>void}){
 const {imageURL,failed}=useOriginalDisplay(photo.url);
 if(!imageURL)return <p className="text-xs text-muted-foreground" role="status">{failed?"暂时无法预览原图":"正在读取原图"}</p>;
 return <div className="space-y-2"><Image src={imageURL} width={photo.width||1024} height={photo.height||1024} unoptimized alt={alt} className={className}/><Button type="button" size="sm" variant="outline" aria-label={`查看${photo.label}大图`} onClick={()=>onPreview({...photo,url:imageURL})}>查看大图</Button></div>;
}

type ImageResultState = Pick<ImageSetRun, "status" | "releaseSummary" | "outputRecoverySummary" | "modeUnavailableReason"> & Partial<Pick<ImageSetRun, "recoverableEffects">>;

function imageRunProvider(run:{slots:Array<{recipe:{Quote:{Provider?:string}}}>}){const provider=run.slots[0]?.recipe.Quote.Provider;return imageProviderName(provider||"grsai");}

function providerImageUsageLabel(run:ImageSetRun){
 if(!run.providerImageCount&&run.slots.some(slot=>slot.openAIUsage?.known&&!slot.openAIUsage.imageReturned))return "已收到 OpenAI 用量，图片不可用";
 if(run.providerImageCount)return `${imageRunProvider(run)} 已确认生成 ${run.providerImageCount} 张`;
 if(run.slots.every(slot=>slot.closure?.Kind==="provider_failed"||slot.closure?.Kind==="paid_provider_failed"))return `${imageRunProvider(run)} 确认生成失败`;
 if(run.slots.every(slot=>slot.closure?.Kind==="not_dispatched"))return `尚未提交至 ${imageRunProvider(run)}`;
 if(run.slots.every(slot=>slot.closure))return "本次已结束，未生成图片";
 if(run.status==="awaiting_plan_approval")return "等待确认生成";
 return `等待确认 ${imageRunProvider(run)} 出图数`;
}

function imageSlotResultLabel(run:ImageSetRun,slot:ImageSetRun["slots"][number]){
 if(slot.errorCode==="image_points_insufficient")return "可用 AI 点数不足，本图未生成";
 if(run.unitVersion!==providerImageUsageUnit)return slot.errorCode;
 switch(slot.errorCode){
  case "image_provider_failed":return `${imageRunProvider(run)} 未能生成图片`;
  case "invalid_generated_output":return slot.openAIUsage?.known&&!slot.openAIUsage.imageReturned?"已收到用量，图片不可用":`${imageRunProvider(run)} 已生成，但图片无法使用`;
  case "slot_provider_not_dispatched":return `本图未提交至 ${imageRunProvider(run)}`;
  default:return slot.errorCode ? "本图结果待核实" : "";
 }
}

function imageResultLabel(run: ImageResultState) {
 const paid = run.outputRecoverySummary?.slots;
 if (paid?.length) {
  if (paid.every(slot => slot.unavailable)) return "已结算，原结果不可用";
  if (run.modeUnavailableReason === "EXECUTION_DISABLED" || run.recoverableEffects === undefined) return "已生成，已结算";
  return hasRecoverablePaidOutput(run) ? "已生成，结果待恢复" : "已生成，结果待核实";
 }
 return run.releaseSummary ? "未生成，点数已释放" : stateNames[run.status] ?? run.status;
}

function hasRecoveryEffect(run: Pick<ImageResultState, "recoverableEffects">, slotId: string, attempt: number) {
 return !!run.recoverableEffects?.some(effect => effect.SlotID === slotId && effect.Attempt === attempt);
}

function hasRecoverablePaidOutput(run: Pick<ImageResultState, "outputRecoverySummary" | "recoverableEffects" | "modeUnavailableReason">) {
 return run.modeUnavailableReason !== "EXECUTION_DISABLED" && !!run.outputRecoverySummary?.slots.some(slot => !slot.unavailable && hasRecoveryEffect(run, slot.slotId, slot.attempt));
}

function paidOutputLabel(run: ImageSetRun, slotId: string, attempt: number) {
 if (run.outputRecoverySummary?.releasedSlots?.some(slot => slot.slotId === slotId && slot.attempt === attempt)) return "未生成，点数已释放";
 const paid = run.outputRecoverySummary?.slots.find(slot => slot.slotId === slotId && slot.attempt === attempt);
 if (!paid) return undefined;
 if (paid.unavailable) return "已结算，原结果不可用";
 if (run.modeUnavailableReason === "EXECUTION_DISABLED") return "已生成，已结算";
 return hasRecoveryEffect(run, slotId, attempt) ? "已生成，结果待恢复" : "已生成，结果待核实";
}

function cancellationObserved(intent:Intent,run:ImageSetRun){
 if(intent.action!=="cancel"||intent.runId!==run.runId)return false;
 const body=intent.body as {actionId:string;planRevision:number};
 return run.planRevision===body.planRevision&&(
  run.pendingCommand?.Kind==="cancel"&&run.pendingCommand.ActionID===body.actionId||
  ["cancelled","failed","completed"].includes(run.status)
 );
}

function imageIntentTargetsReleasedRun(intent:Intent,run:ImageSetRun|undefined){return !!run?.releaseSummary&&intent.runId===run.runId&&intent.action!=="regenerate"&&intent.action!=="prepare"}

function parseImageIntent(raw:string):Intent|undefined{
 let decoded:unknown;try{decoded=JSON.parse(raw)}catch{return}
 const uuid=z.string().refine(isAcquisitionUUID);
 const parsed=z.object({action:z.enum(["prepare","regenerate","confirm","approve","cancel","recover","resume","restart"]),runId:uuid.optional(),requestKey:uuid.optional(),body:z.unknown()}).strict().refine(command=>(command.action==="prepare"||!!command.runId)&&(!(command.action==="prepare"||command.action==="regenerate")||!!command.requestKey)).safeParse(decoded);
 if(parsed.success&&imageSetRequestSchema(parsed.data.action).safeParse(parsed.data.body).success)return parsed.data;
}
function isRetainableImageIntent(intent:Intent){return ["prepare","regenerate","recover","cancel","restart","confirm","resume"].includes(intent.action)}
function imageIntentRequestId(intent:Intent){return intent.requestKey??(intent.action==="restart"?intent.runId:(intent.body as {actionId:string}).actionId)}
function retainedImageRequestKey(storageKey:string,intent:Intent,reason?:"IMAGE_ROUTE_CHANGED"){return `${storageKey}:${reason?"verified-route-intent":"verified-intent"}:${intent.runId}:${intent.action}:${imageIntentRequestId(intent)}`}
function readRetainedImageRequests(storageKey:string):RetainedRequest[]{
 return Object.keys(localStorage).filter(key=>(key.startsWith(storageKey+":verified-intent:")||key.startsWith(storageKey+":verified-route-intent:"))).flatMap(key=>{
  const raw=localStorage.getItem(key);if(!raw)return [];
  const intent=parseImageIntent(raw);
  const reason=key.startsWith(storageKey+":verified-route-intent:")?"IMAGE_ROUTE_CHANGED" as const:undefined;
  return intent&&isRetainableImageIntent(intent)&&retainedImageRequestKey(storageKey,intent,reason)===key?[{key,raw,intent,...reason?{reason}:{}}]:[];
 });
}

function ReleasedImageResult({run,scope,busy,onRefresh}:{run:ImageSetRun;scope:ImageSetScope;busy:boolean;onRefresh:()=>void}){
 return <>
  <div className="space-y-3 rounded-lg bg-accent p-4 text-sm">
   <h3 className="text-xl font-semibold text-primary">未生成，点数已释放</h3>
   <p>本次未生成图片，原预留 {formatMicropoints(run.releaseSummary!.releasedPoints)} 点已释放。</p>
   <p className="break-all text-xs text-muted-foreground">任务 {run.runId} · 已确认用量 {formatMicropoints(run.settledPoints)} 点</p>
   <p className="text-muted-foreground">原商品与素材保持不变，本次没有重新发起生成。</p>
   <Button size="sm" disabled={busy} onClick={onRefresh}>刷新原任务</Button>
  </div>
  <details className="rounded-lg border border-border p-4 text-sm">
   <summary className="cursor-pointer font-medium focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-ring">原始失败记录与核实依据</summary>
   <div className="mt-3 space-y-2 text-muted-foreground">
    <p>原始状态：{stateNames[run.status]??run.status}</p>
    {run.block?<p className="break-all">原始阻止代码：{run.block.Code}</p>:null}
    {run.slots.map(slot=><div key={slot.slotId} className="space-y-1 break-all"><p>原始图片项：{slot.slotId} · 计划版本 {run.planRevision} · 尝试 {slot.attempt}</p><p>原始错误代码：{slot.errorCode||"无"}</p></div>)}
    {run.recoverableEffects?.map(effect=><p key={`${effect.SlotID}:${effect.Attempt}`} className="break-all">原始核实记录：{effect.SlotID} · 尝试 {effect.Attempt} · {effect.Code}</p>)}
    <p>核实结果：未生成图片，原预留点数已释放。</p>
    <p>原始失败记录与审计证据均保留，原请求未被重试。</p>
    {run.plan.Method?<ImageMethodSummary scope={scope} method={run.plan.Method} refresh={run}/>:<p>计划使用的方法：不使用技能</p>}
   </div>
  </details>
 </>;
}

function sourceIdentity(source:ImageSetRun["plan"]["Source"]){return JSON.stringify([source.ContextKind,source.ProductID,source.OperationID,source.OriginalPublicationID,source.OriginalVersion,source.EffectiveVersion,source.ApplyReceiptID??""])}
function compatibleImageTemplate(template:Pick<ImageAgentTemplate,"targetPlatform">|undefined,platform:string|undefined){return !!template&&(template.targetPlatform==="product"||template.targetPlatform===platform)}
type OfficialPosition=NonNullable<ImageSetPrepare["officialPlacements"]>[string];
function toPosition(p:OfficialPosition):NonNullable<ImageSetChoice["official_placement"]>{return {group:p.Group,skc:p.SKC,sku:p.SKU,type:p.Type,sort:p.Sort,site:p.Site}}
function fromPosition(p:NonNullable<ImageSetChoice["official_placement"]>):OfficialPosition{return {Group:p.group,SKC:p.skc,SKU:p.sku,Type:p.type,Sort:p.sort,Site:p.site}}
function currentOfficialPosition(value:OfficialPosition|undefined,requirements:ImageSetRequirements|undefined,generated=true){
 if(!value||!requirements||value.Site!==requirements.site||!Number.isInteger(value.Sort)||value.Sort<1||value.Sort>100)return false;
 if((value.Type===1||value.Group==="sku")&&value.Sort!==1)return false;
 return requirements.groups.some(group=>group.group===value.Group&&group.skc===value.SKC&&group.sku===value.SKU&&group.types.some(type=>type.type===value.Type&&type.maximum>0&&(!generated||type.nativeCompatible)));
}
function currentOfficialPositions(values:(OfficialPosition|undefined)[],requirements:ImageSetRequirements|undefined,generated=true){
 if(!requirements)return false;
 const seen=new Set<string>(),counts=new Map<string,number>();
 return values.length>0&&values.every(value=>{
  if(!currentOfficialPosition(value,requirements,generated)||!value)return false;
  const key=`${value.Group}:${value.SKC}:${value.SKU}:${value.Sort}`;
  if(seen.has(key))return false;
  const typeKey=`${value.Group}:${value.SKC}:${value.SKU}:${value.Type}`,count=(counts.get(typeKey)??0)+1;
  const rule=requirements.groups.find(group=>group.group===value.Group&&group.skc===value.SKC&&group.sku===value.SKU)?.types.find(type=>type.type===value.Type);
  if(!rule||count>rule.maximum)return false;
  counts.set(typeKey,count);seen.add(key);return true;
 });
}
function OfficialPosition({value,requirements,disabled,generated,onChange}:{value?:OfficialPosition;requirements?:ImageSetRequirements;disabled:boolean;generated:boolean;onChange:(value:OfficialPosition)=>void}){
 const groups=requirements?.groups??[];const group=groups.find(g=>g.group===value?.Group&&g.skc===value?.SKC&&g.sku===value?.SKU);
 return <div className="grid grid-cols-3 gap-2"><Select aria-label="官方图片位置" disabled={disabled||!requirements} value={value?`${value.Group}:${value.SKC}:${value.SKU}`:""} onChange={e=>{const [name,skc,sku]=e.target.value.split(":");const selected=groups.find(g=>g.group===name&&g.skc===Number(skc)&&g.sku===Number(sku));const type=selected?.types.find(t=>t.maximum>0&&(!generated||t.nativeCompatible));if(selected&&type)onChange({Group:selected.group,SKC:selected.skc,SKU:selected.sku,Type:type.type,Sort:1,Site:requirements!.site})}}><option value="">选择平台位置</option>{groups.filter(g=>g.types.some(t=>t.maximum>0&&(!generated||t.nativeCompatible))).map(g=><option key={`${g.group}:${g.skc}:${g.sku}`} value={`${g.group}:${g.skc}:${g.sku}`}>{g.group} / SKC {g.skc+1}{g.group==="sku"?` / SKU ${g.sku+1}`:""}</option>)}</Select><Select aria-label="官方图片类型" disabled={disabled||!group} value={value?.Type??""} onChange={e=>{if(value)onChange({...value,Type:Number(e.target.value)})}}><option value="">类型</option>{group?.types.filter(t=>t.maximum>0&&(!generated||t.nativeCompatible)).map(t=><option key={t.type} value={t.type}>类型 {t.type}（最多 {t.maximum} 张）</option>)}</Select><Input aria-label="官方图片排序" type="number" min={1} max={100} disabled={disabled||!value} value={value?.Sort??""} onChange={e=>{if(value)onChange({...value,Sort:Number(e.target.value)})}}/></div>
}
