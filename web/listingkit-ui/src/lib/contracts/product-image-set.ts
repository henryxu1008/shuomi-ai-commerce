import {z} from "zod";
import {deliveryAvailabilitySchema,deliveryConfirmSchema,deliveryPreviewSchema,deliveryReceiptSchema,deliveryReusePlanSchema,deliveryReuseRequestSchema,deliveryTaskSchema,deliveryTaskStartSchema,deliveryStartReceiptSchema,deliveryTaskReviewSchema,deliveryRoutes,deliverySourceSchema,imageDeliveryPath} from "./image-delivery";
import {aiPointUnit,formatMicropoints,micropoints,positiveMicropoints,sumMicropoints} from "./ai-points";
import {isAcquisitionUUID} from "./product-acquisition";
import {imageSetTemplateSchema,imageTemplateSchema,imageTemplatesPageSchema} from "./image-set-configuration";
import {templateRefSchema} from "./agent-configuration";
import {skillSelectionSchema,skillRefSchema} from "./skill";
import {catalogVersionSchema} from "./supply-chain";
import {modeRevisionSchema,executionModeSchema,modeSnapshotRefSchema,imagePolicyAdoptionSchema} from "./execution-mode";

const uuid=z.string().refine(isAcquisitionUUID), id=z.string().min(1).max(192), hash=z.string().regex(/^[a-f0-9]{64}$/);
const integer=z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER), positive=integer.min(1);
const url=z.string().max(4096).url().refine(value=>/^https?:\/\//.test(value));
export const managedImageSetOriginalPath = (value:string) => /^\/api\/workbench\/(?:supply-preparations\/sources|collections\/items)\/[0-9a-f-]{36}\/images\/originals\/[a-zA-Z0-9._-]{1,192}\?[^#]+$/.test(value);
const originalDisplayURL = z.union([url,z.string().max(4096).refine(managedImageSetOriginalPath)]);
const imageSetHeadSchema=z.strictObject({action_id:z.string().max(192),payload_hash:z.string().max(64)});
const officialImagePositionSchema=z.strictObject({Group:z.enum(["spu","skc","sku","detail"]),SKC:integer,SKU:integer,Type:positive,Sort:positive.max(100),Site:id});
const position=z.strictObject({group:z.enum(["spu","skc","sku","detail"]),skc:integer,sku:integer,type:positive,sort:positive.max(100),site:id});
const colorImageSelectionSchema=z.strictObject({option:id,groups:z.array(z.strictObject({color:id,originalId:id})).min(2).max(3)});
export const maxImageSetImages=32;
const imageSetChoiceSchema=z.strictObject({kind:z.enum(["source","approved","generated","manual"]),manual_media:z.strictObject({hash,bytes:positive.max(3*1024*1024)}).optional(),source_id:id.optional(),approval_action_id:id.optional(),asset_id:id.optional(),run_id:uuid.optional(),plan_revision:positive.optional(),slot_id:id.optional(),attempt:positive.optional(),result_digest:hash.optional(),generic_head:imageSetHeadSchema.optional(),presentation:z.strictObject({group:z.enum(["carousel","detail"]),order:positive.max(40),variant_id:id.optional(),color:id.optional()}),official_placement:position.optional()});
export type ImageSetChoice=z.infer<typeof imageSetChoiceSchema>;
const imageTextSelectionSchema=z.discriminatedUnion("mode",[z.strictObject({mode:z.literal("none")}),z.strictObject({mode:z.literal("reviewed"),review:z.strictObject({proposalId:uuid,revision:catalogVersionSchema}),taskIds:z.array(id).min(1).max(32).refine(v=>new Set(v).size===v.length)})]);
export type ImageTextSelection=z.infer<typeof imageTextSelectionSchema>;
const frozenImageText=z.object({PolicyVersion:z.literal("image-reviewed-text-v1"),Mode:z.enum(["none","reviewed"]),Language:z.enum(["en","zh","es","fr","de","ja"]),TaskIDs:z.array(id).max(32).optional(),Copy:z.object({Review:z.object({proposalId:uuid,revision:catalogVersionSchema}),ProductID:id,PublicationID:id,Version:catalogVersionSchema,Language:id,OriginRunID:uuid,ModeSnapshot:modeSnapshotRefSchema,Lines:z.array(z.string().min(1).refine(v=>[...v].length<=32)).min(1).max(2)}).optional()}).refine(v=>v.Mode==="none"?!v.Copy&&!v.TaskIDs?.length:!!v.Copy&&!!v.TaskIDs?.length&&v.Copy.Language===v.Language);
const imageRouteSelectionSchema=z.strictObject({BindingID:z.string().min(1).max(64).regex(/^[^\s\x00-\x1f\x7f]+$/),RevisionID:z.string().min(1).max(128).regex(/^[^\s\x00-\x1f\x7f]+$/)});
export const generationRouteSchema=imageRouteSelectionSchema.refine(r=>/^generation-[0-9a-f]{8}-[0-9a-f]{4}-8[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(r.BindingID));
export type ImageRouteSelection=z.infer<typeof imageRouteSelectionSchema>;
export const providerImageUsageUnit="provider-image-count-v1";
const imageUnits=z.union([aiPointUnit,z.literal(providerImageUsageUnit)]);
const providerLabels={google:"Google Gemini",openrouter:"OpenRouter",minimax:"MiniMax",siliconflow:"硅基流动",volcengine:"火山引擎",zhipu:"智谱",grsai:"GRSai",openai:"OpenAI",bailian:"阿里云百炼",toapis:"ToAPIs"} as const;
export function imageProviderName(provider:string){
 return Object.hasOwn(providerLabels,provider)?providerLabels[provider as keyof typeof providerLabels]:"企业图片服务商";
}
export function imageAbilityCharge(unit:z.infer<typeof imageUnits>,points:string,provider:string){
 if(unit===providerImageUsageUnit){
  const trigger=provider==="openai"?"超出估算":"超过 "+(provider==="google"||provider==="openrouter"?"US$0.10":"¥0.70");
  return "企业直接向 "+imageProviderName(provider)+" 付费，硕米不扣点。单张实际费用如"+trigger+"，超额由企业承担，并暂停该账号的图片调用。";
 }
 const cap=formatMicropoints(points);
 return "每张预留 "+cap+" 点，按实际用量结算，最多扣 "+cap+" 点。超额由平台承担，并暂停该账号的图片调用。";
}
export const imageGenerationOptionSchema=z.strictObject({
 ability:z.enum(["editing","generation"]).optional(),
 referencePriceVersion:id.optional(),route:imageRouteSelectionSchema.optional(),model:id,
 provider:z.enum(Object.keys(providerLabels) as (keyof typeof providerLabels)[]).optional(),quality:z.enum(["auto","medium","high","low"]),
 resolution:z.literal("1024x1024"),unitVersion:imageUnits,points:micropoints,channelName:id.optional(),
 maximumReferences:positive.min(2).max(8).optional(),recommendedForPlan:z.literal(true).optional(),
}).refine(option=>{
 if(option.recommendedForPlan&&(option.provider!=="openai"||option.ability))return false;
 if(option.ability){
  const route=option.route;
  if(!route||option.maximumReferences!==undefined||!option.channelName)return false;
  if(!option.provider||option.provider==="toapis"||option.provider==="zhipu"&&option.ability==="editing")return false;
  if(option.provider!=="bailian"){
   if(option.quality!=="low"||option.referencePriceVersion||BigInt(option.points)>BigInt(70000000))return false;
  }else if(option.quality!=="auto")return false;
  if(option.ability==="generation"?!generationRouteSchema.safeParse(route).success:
   !/^editing-[0-9a-f]{8}-[0-9a-f]{4}-8[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(route.BindingID))return false;
  return option.unitVersion===providerImageUsageUnit?option.points==="0":option.points!=="0";
 }
 if(option.quality==="low"||option.route&&/^(generation|editing)-/.test(option.route.BindingID))return false;
 if(option.unitVersion===providerImageUsageUnit){
  if(option.points!=="0"||!option.route||!option.channelName)return false;
  if(option.provider==="openai")return option.quality==="auto"&&option.model==="gpt-image-2.5-flare-2026-09-08"&&!option.referencePriceVersion&&/^[0-9a-f]{64}$/.test(option.route.BindingID)&&/^[0-9a-f]{64}$/.test(option.route.RevisionID);
  if(option.provider==="toapis")return option.quality==="high"&&option.maximumReferences===undefined;
  return option.provider==="grsai"&&option.quality==="auto"&&(option.maximumReferences??1)<=3;
 }
 return !option.provider&&option.points!=="0"&&option.quality!=="high"&&
  (option.route?.BindingID==="platform-product-image-grsai"
   ? option.model==="gpt-image-2.5-flare"&&option.quality==="auto"&&(option.maximumReferences??1)<=3
   : option.maximumReferences===undefined||option.route?.BindingID==="platform-product-image-default");
});
// 128 enterprise connections (up to two original models each), three platform or default
// routes, and the server's sixteen additional configured models per enterprise.
export const imageGenerationOptionsSchema=z.strictObject({contextKind:z.enum(["acquisition","supply","own_product"]),contextId:uuid,options:z.array(imageGenerationOptionSchema.refine(o=>o.ability!=="generation")).min(1).max(275)})
 .refine(({contextKind,options})=>options.filter(option=>option.recommendedForPlan).length<=(contextKind==="supply"?1:0));
export const imageCompositionSchema=z.string().refine(value=>new TextEncoder().encode(value).length<=2048&&!/[\u0000-\u001f\u007f-\u009f\u2028\u2029]/.test(value));
const orderedOriginalIds=z.array(id).min(2).max(8).refine(ids=>new Set(ids).size===ids.length);
const originalSelectionFields={originalId:id.optional(),originalIds:orderedOriginalIds.optional()};
const colorReworkRequest=z.strictObject({slotId:uuid,head:z.strictObject({action_id:uuid,payload_hash:hash}),composition:imageCompositionSchema.optional(),...originalSelectionFields}).refine(value=>!value.originalId||!value.originalIds);
const perSlotReferencesSchema=z.strictObject({colorOption:id.optional(),selections:z.array(z.strictObject({taskId:id,color:id.optional(),...originalSelectionFields}).refine(value=>!!value.originalId!==!!value.originalIds)).min(1).max(maxImageSetImages)})
 .refine(value=>new Set(value.selections.flatMap(pick=>pick.originalIds??(pick.originalId?[pick.originalId]:[]))).size<=16 &&
  value.selections.every(pick=>!!value.colorOption===!!pick.color));
import {galleryExpansion} from "./gallery-expansion";
const galleryReceipt=z.strictObject({runId:uuid,planRevision:positive,planDigest:hash,resultDigest:hash,slotId:id,attempt:positive,assetId:id});
const galleryStage=z.strictObject({conversationId:uuid,messageId:uuid,
 firstKey:uuid,firstAction:uuid,shots:z.array(z.strictObject({taskId:id,originalId:id})).min(1).max(11),expansion:galleryExpansion.optional(),storyboardDigest:hash.optional(),
 preview:galleryReceipt.optional(),redo:galleryReceipt.optional(),
}).refine(g=>!(g.expansion&&g.storyboardDigest)).refine(g=>g.expansion?g.shots.length===g.expansion.frames.length&&g.shots.length<g.expansion.total&&
 g.shots.every((shot,i)=>shot.taskId==="extra-"+(i+1)):g.shots.length<=6);
const imageSetRequestFields=z.strictObject({perSlot:perSlotReferencesSchema.optional(),colorImages:colorImageSelectionSchema.optional(),route:imageRouteSelectionSchema.refine(r=>!generationRouteSchema.safeParse(r).success).optional(),text:imageTextSelectionSchema.optional(),expectedModeRevision:modeRevisionSchema,skill:skillSelectionSchema.optional(),template:templateRefSchema.optional(),target:z.strictObject({Platform:z.enum(["product","shein"]),StoreID:z.string().max(192).optional(),Site:z.string().max(192).optional(),CategoryID:positive.optional(),RecordID:z.string().max(192).optional()}),sharedOriginalIds:z.array(id).max(8).optional(),carouselOriginalIds:z.array(id).max(8).optional(),detailOriginalIds:z.array(id).max(8).optional(),selectedTaskIds:z.array(id).max(maxImageSetImages).optional(),officialPlacements:z.record(id,officialImagePositionSchema).optional(),effectiveCatalogVersion:catalogVersionSchema.optional(),applyReceiptId:uuid.optional()});
const imageSetRegenerationSchema=imageSetRequestFields.extend({colorRework:colorReworkRequest.optional(),gallery:galleryStage.optional()}).refine(v=>!v.gallery||!!v.gallery.redo&&!v.colorRework)
 .refine(v=>!v.colorImages||v.selectedTaskIds===undefined||v.selectedTaskIds.length>0&&v.selectedTaskIds.length*v.colorImages.groups.length<=maxImageSetImages)
 .refine(v=>!v.colorRework||!v.perSlot&&!v.colorImages&&!v.selectedTaskIds?.length&&!v.sharedOriginalIds?.length&&!v.carouselOriginalIds?.length&&!v.detailOriginalIds?.length);
const imageSetPrepareSchema=imageSetRequestFields.extend({gallery:galleryStage.optional()}).refine(v=>!v.gallery?.redo).refine(v=>!v.colorImages||v.selectedTaskIds===undefined||v.selectedTaskIds.length>0&&v.selectedTaskIds.length*v.colorImages.groups.length<=maxImageSetImages);
export type ImageSetPrepare=z.infer<typeof imageSetRegenerationSchema>&{gallery?:z.infer<typeof galleryStage>};
const imageSetSelectionSchema=z.strictObject({actionId:uuid,planRevision:positive,resultDigest:hash,expectedHead:imageSetHeadSchema,choices:z.array(imageSetChoiceSchema).min(1).max(40),selectionDigest:hash.optional()});
export type ImageSetSelection=z.infer<typeof imageSetSelectionSchema>;
const source=z.object({ContextKind:z.enum(["acquisition","supply","own_product"]),ProductID:id,OperationID:id,OriginalPublicationID:id,OriginalVersion:catalogVersionSchema,EffectiveVersion:catalogVersionSchema,ApplyReceiptID:uuid.optional()});
const placement=z.object({Group:z.enum(["carousel","detail"]),Order:positive.max(32),VariantID:id.optional(),Color:id.optional()});
const visibleText=z.string().min(1).refine(value=>[...value].length<=32);
const recipe=z.object({Composition:imageCompositionSchema.optional(),Purpose:id,Background:z.string().max(1024),Language:id,Placement:placement,OfficialPlacement:officialImagePositionSchema.optional(),VisibleText:z.array(visibleText).max(2).optional(),References:z.array(z.object({AssetID:id})).min(1).max(8),Quote:z.object({Points:micropoints,Provider:id.optional(),Model:id.optional(),Quality:id.optional(),Resolution:id.optional(),ConfigurationVersion:id.optional(),PriceVersion:id.optional(),BillingMode:z.enum(["usage_only","platform_points"]).optional()}).refine(v=>v.BillingMode==="usage_only"?v.Points==="0":v.Points!=="0")});
const original=z.object({ID:id,DisplayURL:originalDisplayURL,Width:integer,Height:integer});
const status=z.enum(["planning","awaiting_plan_approval","executing","evaluating","repairing","awaiting_final_approval","blocked","completed","failed","cancelled"]);
const releaseSummary=z.strictObject({unitVersion:aiPointUnit,releasedPoints:positiveMicropoints});
const releasedOutputSlot=z.strictObject({slotId:id,attempt:positive,points:positiveMicropoints});
const outputRecoverySummary=z.strictObject({unitVersion:aiPointUnit,settledPoints:micropoints,slots:z.array(z.strictObject({slotId:id,attempt:positive,points:micropoints,unavailable:z.boolean()})).max(32),releasedSlots:z.array(releasedOutputSlot).max(32).optional()}).refine(v=>{const all=[...v.slots,...(v.releasedSlots??[])];return all.length>0&&new Set(all.map(s=>s.slotId)).size===all.length&&sumMicropoints(v.slots.map(s=>s.points))===BigInt(v.settledPoints)});
export const imageSetRunSchema=z.object({galleryAlternatives:z.record(id,z.strictObject({requestId:uuid,actionId:uuid})).optional(),unitVersion:imageUnits,providerImageCount:positive.max(32).optional(),executionModeAvailable:z.boolean(),generationAllowed:z.boolean(),executionMode:executionModeSchema.optional(),modeRevision:modeRevisionSchema.optional(),modeSnapshotRef:modeSnapshotRefSchema.optional(),modeUnavailableReason:z.string().optional(),policyAdoption:imagePolicyAdoptionSchema.optional(),runId:uuid,status,releaseSummary:releaseSummary.optional(),outputRecoverySummary:outputRecoverySummary.optional(),template:templateRefSchema.optional(),memberTemplate:imageSetTemplateSchema.optional(),confirmationActionId:z.string().max(192),generationAdmitted:z.boolean(),planRevision:positive,planDigest:hash,quoteDigest:hash,images:positive.max(32),points:micropoints,settledPoints:micropoints,resultDigest:z.string().max(64),approvalAvailable:z.boolean(),candidateSelectionAvailable:z.boolean(),regenerationAvailable:z.boolean(),colorReworkAvailable:z.boolean().optional(),plan:z.object({gallery:galleryStage.optional(),PerSlotReferences:z.boolean().optional(),ColorImages:colorImageSelectionSchema.optional(),Route:imageRouteSelectionSchema.optional(),Text:frozenImageText,Method:z.strictObject({Skill:skillRefSchema.refine(v=>v.ownerKind!=="USER"),PolicyVersion:z.literal("image-method-visual-brief-v4")}).optional(),Source:source,Target:z.object({Platform:z.enum(["product","shein"]),StoreID:z.string(),Site:z.string(),CategoryID:integer,RecordID:z.string().optional()}),Regeneration:z.object({RunID:uuid,ColorRework:z.object({SlotID:id,ReplacedAssetID:id,Count:positive.max(32),Head:imageSetHeadSchema}).optional()}).optional()}),slots:z.array(z.object({referencePriceVersion:z.string().max(192).optional(),slotId:id,status:z.enum(["pending","executing","evaluating","accepted","rejected","blocked"]),attempt:integer,providerAccepted:z.boolean().optional(),openAIUsage:z.discriminatedUnion("known",[z.object({known:z.literal(false)}),z.object({known:z.literal(true),imageReturned:z.boolean(),input:integer,output:integer,total:integer,requestId:id.optional()})]).optional(),errorCode:z.string().max(192),recipe,candidates:z.array(z.object({assetId:id,url,width:positive,height:positive})).max(1),closure:z.object({UnitVersion:imageUnits,Kind:id,Points:micropoints}).nullable()})).min(1).max(32),originals:z.array(original).max(16),recoverableEffects:z.array(z.object({SlotID:id,Attempt:positive,Code:id})).max(32).nullable(),pendingCommand:z.object({ActionID:id,Phase:z.string(),Kind:id,FailureCode:z.string().optional()}).nullable(),block:z.object({Code:id}).nullable()}).refine(v=>v.unitVersion===providerImageUsageUnit?v.points==="0"&&v.settledPoints==="0"&&v.slots.length===v.images&&(v.providerImageCount??0)<=v.images&&v.slots.every(slot=>slot.recipe.Quote.BillingMode==="usage_only"):v.points!=="0"&&v.providerImageCount===undefined).refine(v=>v.executionModeAvailable?!!v.executionMode&&!!v.modeRevision&&!!v.modeSnapshotRef:!v.executionMode&&!v.modeRevision&&!v.modeSnapshotRef&&!v.generationAllowed&&!v.approvalAvailable&&!v.regenerationAvailable).refine(v=>!v.generationAllowed||v.executionModeAvailable&&v.executionMode!=="read_only"&&!v.modeUnavailableReason).refine(v=>!v.policyAdoption||v.executionMode==="full_access"&&v.policyAdoption.runId===v.runId&&v.policyAdoption.planRevision===v.planRevision&&v.policyAdoption.resultDigest===v.resultDigest&&v.policyAdoption.modeRevision===v.modeRevision&&v.policyAdoption.modeSnapshotRef.ID===v.modeSnapshotRef?.ID&&v.policyAdoption.modeSnapshotRef.Digest===v.modeSnapshotRef?.Digest).refine(v=>!v.releaseSummary||["blocked","failed"].includes(v.status)&&v.generationAdmitted&&v.planRevision===1&&!v.pendingCommand&&v.settledPoints==="0"&&v.slots.length===v.images&&v.slots.every(slot=>slot.attempt===1&&slot.status!=="accepted"&&!slot.candidates.length&&!slot.closure)&&v.releaseSummary.releasedPoints===v.points&&sumMicropoints(v.slots.map(slot=>slot.recipe.Quote.Points))===BigInt(v.releaseSummary.releasedPoints)).refine(v=>!v.outputRecoverySummary||!v.releaseSummary&&["blocked","failed"].includes(v.status)&&v.generationAdmitted&&!v.pendingCommand&&BigInt(v.outputRecoverySummary.settledPoints)<=BigInt(v.points)&&BigInt(v.settledPoints)===BigInt(v.outputRecoverySummary.settledPoints)+sumMicropoints(v.slots.map(s=>s.closure?.Points??"0"))&&v.outputRecoverySummary.slots.every(p=>v.slots.some(s=>s.slotId===p.slotId&&s.attempt===p.attempt&&s.status==="blocked"&&!s.closure&&!s.candidates.length&&BigInt(p.points)<=BigInt(s.recipe.Quote.Points)))&&(v.outputRecoverySummary.releasedSlots??[]).every(p=>v.slots.some(s=>s.slotId===p.slotId&&s.attempt===p.attempt&&s.status==="blocked"&&!s.closure&&!s.candidates.length&&p.points===s.recipe.Quote.Points))&&BigInt(v.outputRecoverySummary.settledPoints)+sumMicropoints((v.outputRecoverySummary.releasedSlots??[]).map(s=>s.points))<=BigInt(v.points));
export type ImageSetRun=z.infer<typeof imageSetRunSchema>;
export const imageSetSourcesSchema=z.object({selectedGallery:z.array(z.object({url,generated:z.boolean()})).min(1).max(40).optional(),contextKind:z.enum(["acquisition","supply","own_product"]),contextId:uuid,source,manualReplacementAvailable:z.boolean(),perSlotReferencesAvailable:z.boolean().optional(),delivery:deliveryAvailabilitySchema.optional(),colorOptions:z.array(z.object({name:id,groups:z.array(z.object({value:id,originalIds:z.array(id).max(4096)})).min(2).max(3)})).max(30).optional(),originals:z.array(z.object({id,displayUrl:originalDisplayURL,managed:z.boolean().optional(),width:integer,height:integer,originalPosition:z.number().int().positive().optional()})).max(4096),evidence:z.record(z.string(),z.string())});
const approved=z.object({id,run_id:z.string().max(192).optional(),plan_revision:integer.optional(),slot_id:z.string().max(192).optional(),role:id,url,width:integer.optional(),height:integer.optional(),presentation:z.object({group:z.enum(["carousel","detail"]),order:positive,variant_id:id.optional(),color:id.optional()}).optional(),official_placement:position.optional(),selection_receipt:z.object({action_id:id,asset_id:id}).optional()});
const inventory=z.object({head:imageSetHeadSchema,approval_action_id:z.string().max(192),assets:z.array(approved).max(40)}).refine(value=>!value.assets.length||!!value.approval_action_id);
export const imageSetInventorySchema=z.object({target:inventory,generic:inventory.nullable()});
export type ImageSetInventory=z.infer<typeof imageSetInventorySchema>;
export const imageSetPreviewSchema=z.object({digest:hash,head:imageSetHeadSchema,assets:z.array(approved).min(1).max(40)});
export const imageSetRecentSchema=z.object({items:z.array(z.object({runId:uuid,contextKind:z.enum(["acquisition","supply","own_product"]),contextId:uuid,status,releaseSummary:releaseSummary.optional(),outputRecoverySummary:outputRecoverySummary.optional(),targetPlatform:id,createdAt:z.string().datetime({offset:true})}).refine(v=>(!v.releaseSummary||["blocked","failed"].includes(v.status))&&(!v.outputRecoverySummary||!v.releaseSummary&&["blocked","failed"].includes(v.status)))).max(40),nextCursor:z.string().max(192),unavailableCount:z.number().int().min(0).max(40).optional()}).refine(v=>v.items.length+(v.unavailableCount??0)<=40);
export const imageSetAcceptedSchema=z.strictObject({runId:uuid,status:z.literal("accepted")});
export const imageMemberReadRoutes=["member-settings","member-templates","member-default-template"] as const;
const memberContext=z.object({contextKind:z.enum(["supply","own_product"]),contextId:uuid});
export const imageMemberSettingsSchema=memberContext.extend({
 activation:z.enum(["NOT_ENABLED","DISABLED","ENABLED"]),
 mode:z.strictObject({mode:executionModeSchema,revision:modeRevisionSchema}).optional(),
}).refine(value=>(value.activation==="ENABLED")===Boolean(value.mode));
export const imageMemberTemplatesSchema=memberContext.extend(imageTemplatesPageSchema.shape).refine(value=>value.items.every(template=>template.lifecycle==="ACTIVE"&&template.targetPlatform==="product"));
export const imageMemberDefaultTemplateSchema=memberContext.extend({template:imageTemplateSchema.nullable()}).refine(value=>!value.template||value.template.lifecycle==="ACTIVE"&&value.template.targetPlatform==="product");
export const imageSetRoutes=[...imageMemberReadRoutes,"model-options","sources","originals","recent","requirements","verify-prepare","prepare","read","inventory","approval","confirm","regenerate","preview","approve","cancel","recover","resume","restart",...deliveryRoutes] as const;
export type ImageSetRoute=typeof imageSetRoutes[number];
export const imageSetMethods:Record<ImageSetRoute,"GET"|"POST">={"member-settings":"GET","member-templates":"GET","member-default-template":"GET","model-options":"GET",sources:"GET",originals:"GET",recent:"GET",requirements:"POST","verify-prepare":"GET",prepare:"POST",read:"GET",inventory:"GET",approval:"GET",confirm:"POST",regenerate:"POST",preview:"POST",approve:"POST",cancel:"POST",recover:"POST",resume:"POST",restart:"POST","delivery-plan":"POST","delivery-start":"POST","delivery-start-status":"GET","delivery-task":"GET","delivery-task-advance":"POST","delivery-task-review":"POST","delivery-task-resume":"POST","delivery-preview":"POST","delivery-confirm":"POST","delivery-status":"GET","delivery-download":"GET","delivery-close":"POST"};
export function imageSetPath(path:string[],action:ImageSetRoute):string|null {
 const delivery=deliveryRoutes.find(route=>route===action);
 if(delivery)return imageDeliveryPath(path,delivery);
 let rest:string[];
 if(path[0]==="sourcing"&&path[1]==="1688"&&path[2]==="acquisitions"&&isAcquisitionUUID(path[3]??"")&&path[4]==="images")rest=path.slice(5);
 else if(((path[0]==="supply-preparations"&&path[1]==="sources")||(path[0]==="collections"&&path[1]==="items"))&&isAcquisitionUUID(path[2]??"")&&path[3]==="images")rest=path.slice(4);
 else return null;
 if(imageMemberReadRoutes.some(route=>route===action))return path[0]!=="sourcing"&&rest.length===1&&rest[0]===action?path.join("/"):null;
 const match=action==="originals"?path[0]!=="sourcing"&&rest.length===2&&rest[0]==="originals"&&isAcquisitionUUID(rest[1]??""):action==="approval"?rest.length===4&&rest[0]==="runs"&&isAcquisitionUUID(rest[1]??"")&&rest[2]==="approvals"&&isAcquisitionUUID(rest[3]??""):action==="verify-prepare"?rest.length===2&&rest[0]==="by-key"&&isAcquisitionUUID(rest[1]??""):action==="model-options"||action==="sources"||action==="prepare"||action==="requirements"?rest.length===1&&rest[0]===action:action==="recent"?rest.length===1&&rest[0]==="runs":action==="read"?rest.length===2&&rest[0]==="runs"&&isAcquisitionUUID(rest[1]??""):rest.length===3&&rest[0]==="runs"&&isAcquisitionUUID(rest[1]??"")&&rest[2]===action;
 return match?path.join("/"):null;
}
export function imageSetRequestSchema(action:ImageSetRoute):z.ZodType {
 if(action==="delivery-plan")return deliveryReuseRequestSchema;
 if(action==="delivery-start")return deliveryTaskStartSchema;
 if(action==="delivery-task-review")return deliveryTaskReviewSchema;
 if(action==="delivery-task-resume")return z.strictObject({source:deliverySourceSchema});
 if(action==="delivery-task-advance")return z.strictObject({source:deliverySourceSchema,retryPlanning:z.literal(true).optional()});
 if(action==="delivery-preview")return deliveryPreviewSchema;
 if(action==="delivery-confirm")return deliveryConfirmSchema;
 if(action==="delivery-close")return z.strictObject({source:deliverySourceSchema});
 if(action==="regenerate")return imageSetRegenerationSchema;
 if(action==="prepare")return imageSetPrepareSchema;
 if(action==="requirements")return imageSetRequestFields.omit({expectedModeRevision:true});
 if(action==="preview"||action==="approve")return imageSetSelectionSchema;
 if(action==="confirm")return z.strictObject({actionId:uuid,planRevision:positive,planDigest:hash,quoteDigest:hash});
 if(action==="restart")return z.strictObject({planRevision:positive,planDigest:hash,quoteDigest:hash});
 if(action==="recover")return z.strictObject({actionId:uuid,planRevision:positive,slotId:id,attempt:positive});
 if(action==="resume")return z.strictObject({actionId:uuid});
 if(action==="cancel")return z.strictObject({actionId:uuid,planRevision:positive});
 return z.never();
}
export function imageSetResponseSchema(action:ImageSetRoute):z.ZodType {
 if(action==="delivery-plan")return deliveryReusePlanSchema;
 if(action==="delivery-start-status")return deliveryStartReceiptSchema;
 if(action==="delivery-start"||action==="delivery-task"||action==="delivery-task-advance"||action==="delivery-task-review"||action==="delivery-task-resume")return deliveryTaskSchema;
 if(action==="delivery-status"||action==="delivery-confirm"||action==="delivery-close")return deliveryReceiptSchema;
 if(action==="delivery-preview"||action==="delivery-download"||action==="originals")return z.never();
 if(action==="member-settings")return imageMemberSettingsSchema;
 if(action==="member-templates")return imageMemberTemplatesSchema;
 if(action==="member-default-template")return imageMemberDefaultTemplateSchema;
 if(action==="model-options")return imageGenerationOptionsSchema;
 if(action==="sources")return imageSetSourcesSchema;
 if(action==="requirements")return imageSetRequirementsSchema;
 if(action==="recent")return imageSetRecentSchema;
 if(action==="inventory")return imageSetInventorySchema;
 if(action==="approval")return imageSetApprovalSchema;
 if(action==="preview")return imageSetPreviewSchema;
 if(action==="prepare"||action==="regenerate"||action==="read"||action==="verify-prepare")return imageSetRunSchema;
 return imageSetAcceptedSchema;
}
export const imageSetSuccessStatus=(action:ImageSetRoute)=>action==="prepare"||action==="regenerate"?201:action.startsWith("delivery-")||action==="preview"||action==="requirements"||imageSetMethods[action]==="GET"?200:202;
export const imageSetErrorStatuses:Record<string,number>={IDEMPOTENCY_CONFLICT:409,DEPENDENCY_UNAVAILABLE:503,NOT_FOUND:404,IMAGE_DELIVERY_INPUT:400,IMAGE_DELIVERY_FORMAT:400,IMAGE_DELIVERY_CROP:400,IMAGE_DELIVERY_DIRECT:400,IMAGE_DELIVERY_SIZE:400,IMAGE_DELIVERY_NOT_FOUND:404,IMAGE_DELIVERY_PREVIEW_CHANGED:409,IMAGE_DELIVERY_BATCH_DISABLED:409,IMAGE_DELIVERY_POINTS_INSUFFICIENT:409,IMAGE_DELIVERY_PENDING:409,IMAGE_DELIVERY_FILE_UNAVAILABLE:503,INVALID_IMAGE_REQUEST:400,INVALID_IMAGE_SELECTION:400,INVALID_REQUEST:400,FORBIDDEN:403,IMAGE_NOT_FOUND:404,IMAGE_CONFLICT:409,IMAGE_BLOCKED:409,IMAGE_SELECTION_CHANGED:409,IMAGE_ASSETS_NOT_READY:409,IMAGE_AGENT_DISABLED:409,IMAGE_ROUTE_CHANGED:409,COLOR_IMAGE_REWORK_CONFIRMED:409,IMAGE_CONFIGURATION_CHANGED:409,IMAGE_TEXT_REVIEW_CHANGED:409,IMAGE_UNAVAILABLE:503,OUTCOME_UNKNOWN:503,IDENTITY_CONTEXT_CHANGED:409,ORGANIZATION_CONTEXT_CHANGED:409};

export const imageSetRequirementsSchema=z.object({groups:z.array(z.object({group:z.enum(["spu","skc","sku","detail"]),skc:integer,sku:integer,types:z.array(z.object({type:positive,minimum:integer,maximum:integer,nativeCompatible:z.boolean()})).max(20)})).max(10000),platform:z.enum(["product","shein"]),site:z.string(),categoryId:integer,version:z.string(),nativeWidth:positive,nativeHeight:positive});
export type ImageSetRequirements=z.infer<typeof imageSetRequirementsSchema>;

export const imageSetApprovalSchema=z.object({actionId:uuid,selectionDigest:hash,assets:z.array(approved).min(1).max(40)});

export const imageSetResponseBindingSchema=z.strictObject({kind:z.enum(["acquisition","supply","own_product"]),contextId:uuid,runId:uuid.optional(),approvalId:uuid.optional(),deliveryActionId:uuid.optional()});
export type ImageSetResponseBinding=z.infer<typeof imageSetResponseBindingSchema>;
export function imageSetResponseBinding(path:string[],action:ImageSetRoute,deliveryActionId?:string):ImageSetResponseBinding{
 const acquisition=path[0]==="sourcing",tail=path.slice(acquisition?5:4);
 return {kind:acquisition?"acquisition":path[0]==="collections"?"own_product":"supply",contextId:path[acquisition?3:2],...tail[0]==="runs"&&tail.length>1?{runId:tail[1]}:{},...action==="approval"?{approvalId:tail[3]}:{},...action.startsWith("delivery-")&& (deliveryActionId || tail[2])?{deliveryActionId:deliveryActionId??tail[2]}:{}};
}
export function imageSetResponseMatches(action:ImageSetRoute,data:unknown,expected:ImageSetResponseBinding):boolean{
 if(!data||typeof data!=="object")return false;
 const value=data as Record<string,unknown>;
 if(action==="model-options"||imageMemberReadRoutes.some(route=>route===action))return value.contextKind===expected.kind&&value.contextId===expected.contextId;
 if(action==="sources"){
  const source=z.object({ContextKind:z.string(),OperationID:z.string()}).safeParse(value.source);
  return value.contextKind===expected.kind&&value.contextId===expected.contextId&&source.success&&source.data.ContextKind===expected.kind&&source.data.OperationID===expected.contextId;
 }
 if(action==="recent")return Array.isArray(value.items)&&value.items.every(item=>item.contextKind===expected.kind&&item.contextId===expected.contextId);
 if(action==="approval")return value.actionId===expected.approvalId;
 if(action==="delivery-start-status")return expected.kind!=="acquisition"&&value.contextId===expected.contextId&&!!expected.deliveryActionId&&(value.request as {taskKey?:string})?.taskKey===expected.deliveryActionId;
 if(action==="delivery-plan"||action==="delivery-start")return expected.kind!=="acquisition"&&value.contextId===expected.contextId;
 if(action==="delivery-task"||action==="delivery-task-advance"||action==="delivery-task-review"||action==="delivery-task-resume")return expected.kind!=="acquisition"&&value.contextId===expected.contextId&&value.taskId===expected.deliveryActionId;
 if(action.startsWith("delivery-"))return !!expected.deliveryActionId&&value.actionId===expected.deliveryActionId;
 if("runId" in value&&!["prepare","regenerate","verify-prepare"].includes(action)&&value.runId!==expected.runId)return false;
 if("plan" in value){
  const plan=z.object({Source:z.object({ContextKind:z.string(),OperationID:z.string()})}).safeParse(value.plan);
  return plan.success&&plan.data.Source.ContextKind===expected.kind&&plan.data.Source.OperationID===expected.contextId;
 }
 return true;
}
