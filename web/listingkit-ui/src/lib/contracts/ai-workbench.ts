import {goalImageView,goalOriginalView,goalOriginalReceipt} from "./listing-goal-image";
import {galleryExpansion} from "./gallery-expansion";
import { imageSetTemplateSchema } from "./image-set-configuration";
import { deliverySourceSchema } from "./image-delivery";
import { z } from "zod";
import { galleryResponses, galleryRole, galleryRoles, type GalleryRoute } from "./chat-gallery";
import {executionModelSchema,productContentPurpose} from "./model-route-pricing";
import { micropoints, positiveMicropoints } from "./ai-points";
import { projectPlanDraft } from "./project-center";
import { taskMetrics } from "./cockpit-metrics";
import {copySourcesShape,validCopySources,copyTargetsSchema,sameContentSelection,contentSelectionSchema} from "./content-selection";
import {collectionCommandSchema,collectionVersion} from "./product-collection";
import {messageDeliveryView,chatListingReferenceVersion,shopifyChannelPreview} from "./shopify-channel";
import {listingGoalView,messageListingStage,messageListingView} from "./chat-message-listing";
import { isAcquisitionUUID } from "./product-acquisition";
import { productKnowledgeSchema } from "./product-knowledge";
import {executionModeSchema,modeRevisionSchema,modeSnapshotRefSchema,titlePolicyAdoptionSchema,contentPolicyAdoptionSchema} from "./execution-mode";

const id = z.string().refine(isAcquisitionUUID);
export const maximumOwnIntakeWire = 2359296;
import {shopifyUploadConfirmation,stockLocation,stockHash} from "./shopify-model";
import {draftView, ownIntakeImage, proposalAction} from "./own-proposal";
import {intakeResult} from "./own-product-intake";
export const ownIntakeBody = z.strictObject({
  command: collectionCommandSchema.refine(command=>command.action==="create_product"),
  images: z.array(ownIntakeImage).min(1).max(1024),
  draftRevision:z.int().positive().optional(),
});
// The old photo intake still requires its verified images. Only the
// existing save endpoint accepts this second, strictly text-only shape;
// the server checks the actual native assistant preparation before saving.
export const nativeOwnIntakeBody=z.strictObject({
 command:collectionCommandSchema.refine(command=>command.action==="create_product"&&!command.batchId&&command.product.images.length===0&&
 !command.product.descriptionFormat&&
 (command.product.variants??[]).every(v=>!!v.sku.trim()&&!(v.images?.length)&&!v.packaging)),
 images:z.array(ownIntakeImage).length(0),
 suggestedRows:z.array(z.strictObject({index:z.number().int().min(0).max(255),sourceId:z.string().min(1).max(128).nullable()})).max(256),
}).superRefine((value,ctx)=>{
 if(value.command.action!=="create_product")return;
 const ids=new Set((value.command.product.variants??[]).map(v=>v.sourceId)),seen=new Set<number>();
 for(const decision of value.suggestedRows){
  if(seen.has(decision.index)||decision.sourceId!==null&&!ids.delete(decision.sourceId))ctx.addIssue({code:"custom",path:["suggestedRows"],message:"原建议 SKU 与确认的规格无法一一对应"});
  seen.add(decision.index);
 }
});
export const ownIntakeSaveBody=z.union([ownIntakeBody,nativeOwnIntakeBody]);
export const ownShopifyPreviewBody = z.strictObject({storeId:id,expected:z.int().positive(),locationHash:stockHash.optional(),product:ownIntakeBody.omit({draftRevision:true})});
const ownShopifyPreview = z.strictObject({messageId:id,revision:z.int().positive(),storeId:id,storeVersion:z.int().positive(),draft:shopifyUploadConfirmation,
  inventory:z.strictObject({
    state:z.enum(["ready","choose","changed","empty","unavailable","incomplete","invalid"]),
    locations:z.array(stockLocation.extend({hash:stockHash})).max(400).optional(),
  }).optional(),
}).refine(value=>{
  const stock=value.draft.initialInventory;
  if(value.inventory?.state!=="ready")return !stock&&!value.draft.initialInventoryHash;
  return !!stock&&!!value.draft.initialInventoryHash&&value.inventory.locations?.some(l=>l.id===stock.location.id&&
    l.name===stock.location.name&&l.city===stock.location.city&&l.country===stock.location.country);
});
export type OwnShopifyPreview=z.infer<typeof ownShopifyPreview>;
export type OwnIntakeBody = z.infer<typeof ownIntakeBody>;
export const proposalBody=proposalAction.extend({save:ownIntakeBody.optional()});
const galleryStoryboard=z.strictObject({
 policy:z.literal("product-gallery-storyboard-v1"),family:z.enum(["generic","apparel","storage","accessory"]),
 digest:z.string().regex(/^[a-f0-9]{64}$/),
 slots:z.array(z.strictObject({
  role:galleryRole,action:z.enum(["reuse","pad","crop","offer_generation","layout_facts","missing"]),
  reason:z.enum(["need_a_matching_original","need_confirmed_details","confirmed_product_fields","existing_photo_fits","keep_photo_fit_frame","confirmed_visible_crop","confirm_same_view_if_needed"]),
  image:ownIntakeImage.shape.url.optional(),title:z.string().max(53).optional(),
  facts:z.array(z.strictObject({label:z.string().max(24),value:z.string().max(43)})).max(3).optional(),
 })).length(5).refine(entries=>entries.every((entry,i)=>entry.role===galleryRoles[i]&&(entry.action==="missing")!==Boolean(entry.image))),
});
const savedShots=z.array(z.strictObject({purpose:z.string(),decision:z.enum(["covered","recommend","photograph","unnecessary","unsure"]),
 value:z.string().min(1),image:ownIntakeImage.shape.url.optional()}));
const savedGallery=z.strictObject({conversationId:z.uuid(),messageId:z.uuid(),
 key:z.uuid(),image:imageSetTemplateSchema,originals:z.array(ownIntakeImage.shape.url).min(1),
 remainingKey:z.uuid(),remainingAction:z.uuid(),expansion:galleryExpansion.optional(),storyboard:galleryStoryboard.optional(),
 assessment:savedShots.length(6).optional(),
 shots:savedShots.min(1).max(11),
}).refine(g=>g.expansion?
 g.expansion.total===g.shots.length+g.originals.length&&new Set(g.originals).size===g.originals.length&&g.shots.length===g.expansion.frames.length&&
 g.shots.every((s,i)=>s.decision==="recommend"&&s.purpose==="extra-"+(i+1)&&s.value===g.expansion?.frames[i].value&&g.originals.includes(s.image??""))
 :g.shots.length===6).refine(g=>!(g.expansion&&g.storyboard));
const savedScene=z.strictObject({gallery:savedGallery.optional(),manual:z.literal(true).optional(),home:z.strictObject({key:z.uuid(),image:imageSetTemplateSchema}).optional(),transferKey:z.uuid(),planKey:z.uuid(),confirmKey:z.uuid(),approvalKey:z.uuid(),value:z.string().min(1),image:ownIntakeImage.shape.url,publicationId:z.string().min(1),version:z.string().regex(/^[1-9][0-9]*$/)});
export type SavedScene=z.infer<typeof savedScene>;
const nativeCandidate=intakeResult.shape.candidate.unwrap().refine(c=>!(c.rows??[]).some(r=>r.image));
const ownIntakeView = z.discriminatedUnion("state",[
  z.strictObject({state:z.literal("draft_unavailable"),messageId:id}),
  z.strictObject({state:z.literal("editing"),messageId:id,draft:draftView.optional(),preparation:nativeCandidate.optional()}),
  z.strictObject({state:z.literal("native_pending"),messageId:id}),
  z.strictObject({state:z.literal("pending"),messageId:id,key:id}),
  z.strictObject({state:z.literal("saved"),messageId:id,itemId:id,title:z.string().optional(),scene:savedScene.optional(),galleryDeliveryAvailable:z.literal(true).optional()}),
  z.strictObject({state:z.literal("recheck"),messageId:id,galleryDeliveryAvailable:z.literal(true).optional()}),
]);
export type OwnPreparationView=z.infer<typeof ownIntakeView>;
const aiTaskSubject = z.strictObject({kind:z.enum(["own_product","acquisition"]),id,catalogVersion:collectionVersion,publicationId:z.string().min(1).max(128).regex(/^[A-Za-z0-9][A-Za-z0-9._:-]*$/)});
export const aiTaskSelection = z.strictObject({subject:aiTaskSubject,capability:z.literal("product.content.localize"),parameters:contentSelectionSchema});
export type AITaskSubject=z.infer<typeof aiTaskSubject>;
const timestamp = z.string().datetime({ offset: true });
const scope = z.object({ OrganizationID: z.string(), ActorID: z.string() });
const scopeId = z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/);
export const workScopeSelection = z.discriminatedUnion("kind", [
  z.strictObject({kind:z.literal("general")}),
  z.strictObject({kind:z.literal("project"),projectId:scopeId}),
  z.strictObject({kind:z.literal("store"),storeId:scopeId}),
]);
export type WorkScopeSelection = z.infer<typeof workScopeSelection>;
const fixedScope = z.strictObject({version:z.literal("workbench-scope-v1"),kind:z.enum(["general","project","store"]),projectId:scopeId.optional(),storeId:scopeId.optional(),trialQuoteOnly:z.literal(true).optional()});
const scopeView = z.object({scope:fixedScope,projectName:z.string().optional(),storeName:z.string().optional()});
const scopeOption = scopeView.extend({confirmation:z.string().regex(/^[a-f0-9]{64}$/)});
export type WorkScopeOption = z.infer<typeof scopeOption>;
const conversation = z.object({
  businessScope:fixedScope.optional(),
  ID: id, Scope: scope, Title: z.string(), Favorite: z.boolean(), Archived: z.boolean(),
  MetadataRevision: z.number().int().positive(), NextSequence: z.number().int().positive(),
  CreatedAt: timestamp, UpdatedAt: timestamp,
});
const storeOverview = z.strictObject({total:z.number().int().nonnegative().safe(),platforms:z.record(z.string().min(1).max(64),z.number().int().nonnegative().safe()),statuses:z.record(z.string().min(1).max(64),z.number().int().nonnegative().safe()),operatingTypeUnknown:z.number().int().nonnegative().safe(),readStartedAt:timestamp});
const revisionHint=z.enum(["title","description","sellingPoints","clarify","point-1","point-2","point-3","point-4","point-5","point-6","point-7","point-8","point-9","point-10","continue","previous","previous-title","previous-description","previous-sellingPoints","previous-point-1","previous-point-2","previous-point-3","previous-point-4","previous-point-5","previous-point-6","previous-point-7","previous-point-8","previous-point-9","previous-point-10"]);
export type ChatRevisionHint=z.infer<typeof revisionHint>;
const listingAdopted = z.strictObject({itemId:id,taskId:id,proposalId:id,field:z.literal("description"),
  reviewId:id,productVersion:collectionVersion,publicationId:aiTaskSubject.shape.publicationId});
const goalRevision=z.string().regex(/^[0-9a-f]{64}$/);
const goalMode=z.enum(["platform_points","usage_only"]);
const goalOffer=z.strictObject({revision:goalRevision,routeRevision:goalRevision.optional(),model:z.string().min(1).max(512).refine(v=>v.trim()===v&&!/[\u0000-\u001f]/.test(v)),
  billingMode:goalMode,maxMicropoints:micropoints,maxModelCalls:z.number().int().min(1).max(8),textOnly:z.literal(true).optional()})
  .refine(v=>(v.billingMode==="usage_only")===(v.maxMicropoints==="0")&&
    (!v.routeRevision||v.routeRevision!==v.revision&&v.textOnly===true)&&
    (v.billingMode==="usage_only"||!v.textOnly||!!v.routeRevision&&v.maxModelCalls<=4));
const goalUsage=z.strictObject({billingMode:goalMode,maxMicropoints:micropoints,settledMicropoints:micropoints,
  modelCalls:z.number().int().min(0).max(8),state:z.enum(["settled","pending","unknown","not_sent"]),inputCountState:z.enum(["sent","unknown"]).optional()})
  .refine(v=>{try{return (v.billingMode==="usage_only")===(v.maxMicropoints==="0")&&(!v.inputCountState||v.billingMode==="usage_only"||v.modelCalls+(v.inputCountState==="sent"?1:0)<=4)&&(v.inputCountState!=="unknown"||v.state==="pending"||v.state==="unknown")&&
    BigInt(v.settledMicropoints)<=BigInt(v.maxMicropoints)&&
    (v.state!=="not_sent"||v.settledMicropoints==="0"&&v.modelCalls===0);}catch{return false}});
export type CommerceGoalOffer=z.infer<typeof goalOffer>;
export type CommerceGoalUsage=z.infer<typeof goalUsage>;
// One existing page contains at most 50 messages. At 24 KiB each, even
// six-byte JSON escaping plus receipt/page metadata fits this finite ceiling.
export const maximumConversationReadResponseBytes=8*1024*1024;
export const commerceLongReplyContent="此回复已保存。";
const commerceGoalText=z.string().max(24*1024).refine(text=>!!text.trim()&&!text.includes("\0")&&new TextEncoder().encode(text).length<=24*1024);
const goalRefFields=new Set(["ID","Sequence","ConversationID","Author","CreatedAt","Content","kind","commerceGoal","ordinaryReply"]);
const message = z.preprocess((raw,ctx)=>{
  if(raw&&typeof raw==="object"&&"kind" in raw&&raw.kind==="COMMERCE_GOAL_REF"&&Object.keys(raw).some(k=>!goalRefFields.has(k))){
    ctx.addIssue({code:"custom",message:"Unexpected field on a goal reference"});
    return z.NEVER;
  }
  return raw;
},z.object({
  commerceGoalUsage:goalUsage.optional(),
  commerceGoal:z.strictObject({text:commerceGoalText,markdown:z.literal(true).optional(),draftSourceMessageId:id.optional(),ownPreparation:ownIntakeView.optional()}).refine(v=>!v.draftSourceMessageId||!v.ownPreparation||v.ownPreparation.state==="saved").optional(),
  revisionHint:revisionHint.optional(),ordinaryReply:z.literal(true).optional(),
  ID: id, ConversationID: id, Sequence: z.number().int().positive(),
  textSkillVersion: z.number().int().positive().optional(),
  imageCount: z.number().int().min(1).max(4).optional(),
  Author: z.enum(["USER", "ASSISTANT"]), Content: z.string(), CreatedAt: timestamp,
  kind:z.enum(["TEXT","STORE_OVERVIEW_REF","AGENT_SKILL_REF","OWN_PRODUCT_INTAKE","COMMERCE_GOAL_REF"]).optional(),turnKey:id.optional(),storeQueryStatus:z.enum(["ALL_NON_DELETED","ACTIVE"]).optional(),currentStoreOverview:storeOverview.optional(),storeOverviewUnavailable:z.boolean().optional(),listingBound:z.boolean().optional(),listingManualAllowed:z.boolean().optional(),listingSuggested:z.boolean().optional(),listingGoalSelected:z.literal(true).optional(),listingResearchSuggested:z.literal(true).optional(),listingSavedOwn:z.strictObject({itemId:id,title:z.string()}).optional(),listingTitle:z.strictObject({itemId:id,taskId:id,proposalId:id}).optional(),listingAdopted:listingAdopted.optional(),
}).superRefine((m,ctx)=>{
  if(m.commerceGoalUsage&&(m.Author!=="USER"||m.kind!=="TEXT"&&m.kind!==undefined))ctx.addIssue({code:"custom",message:"Misbound goal usage"});
  if(m.kind==="COMMERCE_GOAL_REF"){
    const long=m.Content===commerceLongReplyContent;
    if(m.Author!=="ASSISTANT"||!long&&m.Content!=="此回复引用了经营资料。"||m.commerceGoal?.draftSourceMessageId===m.ID)
      ctx.addIssue({code:"custom",message:"Invalid goal reference"});
    if(m.commerceGoal?.ownPreparation&&m.commerceGoal.ownPreparation.messageId!==m.ID)ctx.addIssue({code:"custom",message:"Misbound own preparation"});
    if(long){
      if(m.commerceGoal&&(!m.ordinaryReply||!m.commerceGoal.markdown||m.commerceGoal.ownPreparation||m.commerceGoal.draftSourceMessageId||new TextEncoder().encode(m.commerceGoal.text).length<=16*1024)||!m.commerceGoal&&m.ordinaryReply)
        ctx.addIssue({code:"custom",message:"Invalid long ordinary reply reference"});
    }else if(m.ordinaryReply||m.commerceGoal?.markdown)ctx.addIssue({code:"custom",message:"Invalid protected goal rendering"});
  }else if(m.commerceGoal)ctx.addIssue({code:"custom",message:"Unexpected goal projection"});
  if(m.listingResearchSuggested&&(m.Author!=="USER"||m.kind&&m.kind!=="TEXT"||m.listingBound||m.listingManualAllowed||m.listingSuggested||m.imageCount||m.textSkillVersion||m.listingTitle||m.listingAdopted))ctx.addIssue({code:"custom",message:"Invalid research listing origin"});
  if(m.listingSavedOwn&&(m.Author!=="USER"||m.kind&&m.kind!=="TEXT"||m.listingBound||m.listingManualAllowed||m.listingSuggested||m.listingResearchSuggested||m.imageCount||m.textSkillVersion||m.listingTitle||m.listingAdopted))ctx.addIssue({code:"custom",message:"Invalid saved own listing origin"});
  if(m.listingManualAllowed && (m.Author!=="USER" || m.kind && m.kind!=="TEXT"))ctx.addIssue({code:"custom",message:"Invalid manual listing origin"});
  if(m.listingAdopted && (m.Author!=="USER" || m.kind && m.kind!=="TEXT" || m.listingTitle))
    ctx.addIssue({code:"custom",message:"Invalid adopted listing origin"});
  if(m.ordinaryReply && (m.Author!=="ASSISTANT" || m.kind && m.kind!=="TEXT" && !(m.kind==="COMMERCE_GOAL_REF"&&m.Content===commerceLongReplyContent&&m.commerceGoal?.markdown) || m.textSkillVersion))
    ctx.addIssue({code:"custom",message:"Invalid ordinary reply"});
  if(m.revisionHint && (m.Author!=="USER" || m.kind && m.kind!=="TEXT" || m.imageCount || m.listingBound || m.listingSuggested || !m.Content.trim()))
    ctx.addIssue({code:"custom",message:"Invalid revision hint"});
  if((m.kind==="AGENT_SKILL_REF")!==(!!m.turnKey)||m.kind==="AGENT_SKILL_REF"&&(m.Author!=="ASSISTANT"||m.Content!=="技能草稿"))ctx.addIssue({code:"custom",message:"Invalid skill reference"});if(m.kind==="STORE_OVERVIEW_REF"){if(m.Author!=="ASSISTANT"||m.Content!=="店铺概况"||!m.storeQueryStatus||Boolean(m.currentStoreOverview)===Boolean(m.storeOverviewUnavailable))ctx.addIssue({code:"custom",message:"Invalid store reference"});}else if(m.storeQueryStatus||m.currentStoreOverview||m.storeOverviewUnavailable)ctx.addIssue({code:"custom",message:"Unexpected store projection"});}));
const proposal = z.object({
  estimatedMicropoints: positiveMicropoints.optional(), maximumMicropoints: positiveMicropoints.optional(),
  shortDescriptionPilot: z.boolean().optional(),
  contentVerificationState: z.enum(["ready", "unavailable", "quote_only", "one_shot_ready"]).optional(),
 selectedStoreId:scopeId.optional(),selectedStoreName:z.string().max(512).optional(),
 businessScope:scopeView.optional(),
 kind:z.enum(["product.title.optimize","product.content.localize"]).optional(),taskSelection:aiTaskSelection.optional(),executionProfileReady:z.boolean().optional(),maximumSteps:z.number().int().positive().optional(),maximumModelCalls:z.number().int().positive().optional(),maximumRuntimeSeconds:z.number().int().positive().optional(),
  executionMode:executionModeSchema.optional(),modeRevision:modeRevisionSchema.optional(),modeUnavailableReason:z.string().optional(),
  id, confirmedTaskId: id.optional(), digest: z.string().length(64), sourceSequence: z.number().int().positive(),
  goalSummary: z.string(), sellingPointPosition:z.number().int().positive().optional(), sellingPointsCount:z.number().int().positive().optional(), userRequirements:z.array(z.string().min(1)).min(1).max(50).optional(), operationId: z.string().optional(), productKey: z.string().optional(),
  targetPlatform: z.enum(["shein", "temu", "amazon","product"]).optional(),
  templateId: z.string().optional(), templateRevision: z.string().optional(), knowledgeBaseId: z.string().optional(),
  providerId: z.string().optional(), modelId: z.string().optional(), maximumTokens: z.number().int().optional(),
  usageOnly: z.boolean().optional(), maximumCostMicros: z.number().int().optional(), currency: z.string().optional(),
  humanReviewRequired: z.literal(true), detailsAvailable: z.boolean(), titleProfileReady: z.boolean(), executionAuthorized: z.boolean(),
});
const failureReason = z.enum(["input_too_large", "member_points", "organization_points", "not_sent", "output_limit", "output_empty", "output_format", "output_unavailable", "outcome_pending"]);
const textFailureFeedback = z.discriminatedUnion("pointsStatus", [
  z.strictObject({reason: failureReason, pointsStatus: z.literal("charged"), micropoints}),
  z.strictObject({reason: failureReason, pointsStatus: z.enum(["not_charged", "provider_usage", "pending"])}),
]);
export type AITextFailureFeedback = z.infer<typeof textFailureFeedback>;
const estimatedUsage = z.object({tokens: z.number().int().nonnegative(), chargedMicropoints: micropoints});
export type EstimatedUsage = z.infer<typeof estimatedUsage>;

const protectedTaskFields = new Set([
  "id","kind","createdAt","title","goalSummary","conversationId","proposalId","projectionAvailable",
  "canStart","canReconcile","canResume","canReview","productDetailsAvailable","historyUnavailable",
]);
const contentStage = z.strictObject({
  sellingPointPosition:z.number().int().positive().optional(),
  parameters:contentSelectionSchema,
  state:z.enum(["RUNNING","WAITING_CONFIRMATION","PAUSED","ERROR","COMPLETED"]),
  reason:z.string().max(128).optional(),
});
const excerpt = z.string().min(1).max(193);
const ownVersion=aiTaskSubject.extend({kind:z.literal("own_product")});
const versionChange=z.strictObject({before:ownVersion,after:ownVersion}).refine(({before,after})=>
  before.id===after.id && BigInt(before.catalogVersion)<BigInt(after.catalogVersion) && before.publicationId!==after.publicationId);
export type ChatVersionChange=z.infer<typeof versionChange>;
const reviewedContent = contentStage.extend({
  versionChange:versionChange.optional(),
  reviewState:z.enum(["pending","accepted","applied","rejected"]),
  title:excerpt.optional(), description:excerpt.optional(),
  revisedSellingPoint:excerpt.optional(),firstSellingPoint:excerpt.optional(), sellingPointsCount:z.number().int().positive().optional(),
}).refine(s=>(!s.versionChange||s.reviewState==="applied") && !!s.parameters.title===!!s.title && !!s.parameters.description===!!s.description &&
  !!s.parameters.sellingPoints===!!s.sellingPointsCount &&
  (s.sellingPointPosition!==undefined
    ? !!s.revisedSellingPoint&&!s.firstSellingPoint&&!s.title&&!s.description&&s.sellingPointPosition<=(s.sellingPointsCount??0)
    : !s.revisedSellingPoint&&!!s.firstSellingPoint===!!s.sellingPointsCount) &&
  !s.parameters.seoKeywords && (s.reviewState==="applied" || s.reviewState==="rejected" ? s.state==="COMPLETED" : s.state==="WAITING_CONFIRMATION"));
const contentLink = z.strictObject({assistantMessageId:id,proposalId:id,taskId:id});
export type ChatContentSummary = z.infer<typeof contentStage> | z.infer<typeof reviewedContent>;

const task = z.object({
  historyUnavailable:z.literal(true).optional(),
  estimatedUsage: estimatedUsage.optional(),
  failureFeedback: textFailureFeedback.optional(),
 selectedStoreName:z.string().max(512).optional(),
 projectExecutionState:z.enum(["active","paused","stopping","stopped"]).optional(),
 projectHref:z.string().regex(/^\/workbench\/ai\/projects\/[0-9a-f-]{36}(\?roundId=[0-9a-f-]{36})?$/).optional(),
 businessScope:scopeView.optional(),scopeUnavailable:z.boolean().optional(),
 kind:z.enum(["product.title.optimize","product.content.localize","product.image.delivery"]).optional(),taskSelection:aiTaskSelection.optional(),
  executionMode:executionModeSchema.optional(),modeRevision:modeRevisionSchema.optional(),modeSnapshotRef:modeSnapshotRefSchema.optional(),policyAdoption:z.union([titlePolicyAdoptionSchema,contentPolicyAdoptionSchema]).optional(),
  chatOrigin: z.strictObject({messageId:id,before:z.number().int().min(2).max(Number.MAX_SAFE_INTEGER),resumeOwnTitle:z.literal(true).optional(),appliedContent:z.strictObject({
    subject:aiTaskSubject,route:z.enum(["planned","native","direct"]),sellingPointsCount:z.number().int().positive().optional(),
  }).optional()}).optional(),
  id, conversationId: z.union([id,z.literal("")]), proposalId: z.union([id,z.literal("")]), scheduleId:id.optional(), scheduledOccurrenceId:id.optional(), title: z.string(), goalSummary: z.string(), createdAt: timestamp,
  projectionAvailable: z.boolean(), state: z.enum(["RUNNING", "WAITING_CONFIRMATION", "COMPLETED", "ERROR", "PAUSED"]).optional(),
  missingDescriptionEvidence: z.array(z.string().min(1).max(512)).max(4).optional(),
  missingContentEvidence: z.array(z.string().min(1).max(512)).min(1).max(4).optional(),
  reason: z.string().optional(), canStart: z.boolean(), canReconcile: z.boolean(), canResume: z.boolean(), canReview: z.boolean(),
  productDetailsAvailable: z.boolean(), operationId: z.string().optional(), productKey: z.string().optional(),
  imageSource: deliverySourceSchema.optional(), imageSourceKind:z.enum(["supply","own_product"]).optional(),
  targetPlatform: z.string().optional(), agentRunId: z.string().optional(), agentPhase: z.string().optional(),
  agentRevision: z.string().optional(), providerId: z.string().optional(), modelId: z.string().optional(),
  tokens: z.number().int().optional(), estimatedCostMicros: z.number().int().optional(), currency: z.string().optional(),
  usageReceipts: z.array(z.strictObject({invocationId: z.string().min(1).max(128), usageKnown: z.boolean(), settlementConfirmed: z.boolean(), tokens: z.number().int().nonnegative().optional(), notSent: z.boolean()})).max(50).optional(),
  usageStatus: z.string().optional(), reviewId: z.string().optional(), reviewState: z.string().optional(),
  knowledge: productKnowledgeSchema.optional(),
}).superRefine((value,context)=>{
 if(value.historyUnavailable){
  if(value.kind!=="product.content.localize" || value.title!=="相关商品当前不可访问" ||
    value.goalSummary!=="" || value.conversationId!=="" || value.proposalId!=="" ||
    value.projectionAvailable || value.canStart || value.canReconcile || value.canResume ||
    value.canReview || value.productDetailsAvailable || Object.keys(value).some(key=>!protectedTaskFields.has(key))){
   context.addIssue({code:"custom",path:["historyUnavailable"],message:"Invalid protected task placeholder"});
  }
  return;
 }
 if(value.chatOrigin && (value.kind==="product.image.delivery" || value.scheduleId || value.scheduledOccurrenceId ||
   !isAcquisitionUUID(value.conversationId) || !isAcquisitionUUID(value.proposalId))) {
  context.addIssue({code:"custom",path:["chatOrigin"],message:"Confirmed Chat source required"});
 }
 if(value.kind==="product.image.delivery"){
  if(value.conversationId!==""||value.proposalId!==""||value.scheduleId||value.scheduledOccurrenceId||value.agentRunId||!value.projectionAvailable||value.canStart||value.canResume||value.canReview||value.policyAdoption||value.productDetailsAvailable!==Boolean(value.imageSource))context.addIssue({code:"custom",message:"Image task scope is invalid"});
  return;
 }
 if(value.scheduleId||value.scheduledOccurrenceId){if(!value.scheduleId||!value.scheduledOccurrenceId||value.conversationId!==""||value.proposalId!=="")context.addIssue({code:"custom",message:"Scheduled source must be exclusive"});}
 else if(!isAcquisitionUUID(value.conversationId)||!isAcquisitionUUID(value.proposalId))context.addIssue({code:"custom",message:"Chat source required"});
 const proof=value.policyAdoption;
 if(!proof)return;
 const content=proof.actionVersion==="product.content.policy-adopt-v1";
 if(content!==(value.kind==="product.content.localize"))context.addIssue({code:"custom",message:"Policy proof must match exact task kind"});
 if(content&&value.taskSelection){const {subject,parameters}=value.taskSelection,binding=proof.execution.binding;
 if(subject.kind!==binding.ContextKind||subject.id!==binding.ContextID||subject.catalogVersion!==binding.CatalogVersion||subject.publicationId!==binding.PublicationID||!sameContentSelection(parameters,proof.execution.ContentSelection))context.addIssue({code:"custom",message:"Policy proof must match frozen content intent"});}
});
const scopedCreateBody = z.strictObject({ favorite: z.boolean().optional(), scopeSelection:workScopeSelection,scopeConfirmation:z.string().regex(/^[a-f0-9]{64}$/) });
const titleCreateBody = z.strictObject({favorite:z.boolean().optional()});
export const aiCreateBody = z.union([scopedCreateBody,titleCreateBody]);
const receiptCheck = {receiptOnly:z.literal(true)};
export const aiCreateRequest = z.union([aiCreateBody,scopedCreateBody.extend(receiptCheck),titleCreateBody.extend(receiptCheck)]);
export const aiStoreChoice = z.discriminatedUnion("kind",[z.strictObject({kind:z.literal("none")}),z.strictObject({kind:z.literal("store"),storeId:id,scopeConfirmation:z.string().regex(/^[a-f0-9]{64}$/),connectionVersion:z.number().int().positive().max(Number.MAX_SAFE_INTEGER)})]);
const aiTitleMessageBody = z.strictObject({
  content: z.string().min(1).refine(v => new TextEncoder().encode(v).length <= 8192), operationId: id,
  targetPlatform: z.enum(["shein", "temu", "amazon"]), templateId: id.optional(),
  templateRevision: z.string().regex(/^[1-9][0-9]*$/).optional(), knowledgeBaseId: id.optional(), storeChoice:aiStoreChoice.optional(),
});
const aiTextSkillRef = z.strictObject({id, version: z.number().int().positive(), digest: z.string().regex(/^[a-f0-9]{64}$/)});
export type AITextSkillRef = z.infer<typeof aiTextSkillRef>;
export const aiProductHistoryRange = z.strictObject({
  startSequence: z.number().int().min(2),
  sourceSequence: z.number().int().min(4),
}).refine(({startSequence, sourceSequence}) => sourceSequence - startSequence >= 2 && sourceSequence - startSequence < 50);
export type ProductHistoryRange = z.infer<typeof aiProductHistoryRange>;
export const aiSellingPointEvidenceGap = z.strictObject({
  available: z.number().int().nonnegative(),
  missing: z.number().int().positive(),
  question: z.string().min(1).max(512),
});
export type SellingPointEvidenceGap = z.infer<typeof aiSellingPointEvidenceGap>;

const aiContentMessageBody = z.strictObject({
  content: aiTitleMessageBody.shape.content,
  taskSelection: aiTaskSelection,
  completeMissing:z.literal(true).optional(),listingGoalMessageId:id.optional(),
  prepareProductContent: z.literal(true).optional(),
  requestedSellingPointsCount: z.number().int().positive().optional(),
  requestedSellingPointPosition: z.number().int().positive().optional(),
  revisionTaskId:id.optional(),
  useRecentProjectHistory: z.literal(true).optional(),
  recentProductHistory: aiProductHistoryRange.optional(),
  templateId: id.optional(),
  templateRevision: aiTitleMessageBody.shape.templateRevision,
  knowledgeBaseId: id.optional(),
  storeChoice: aiStoreChoice.optional(),
  budgetVersion: z.literal("responses-authorized-budget-v1").optional(),
}).refine(({completeMissing,listingGoalMessageId,prepareProductContent, requestedSellingPointsCount, requestedSellingPointPosition, revisionTaskId, storeChoice, taskSelection:{subject,parameters},
  useRecentProjectHistory, recentProductHistory, templateId, templateRevision, knowledgeBaseId}) => {
  if(listingGoalMessageId&&!completeMissing)return false;
  if(completeMissing&&(subject.kind!=="own_product"||parameters.targetLanguage!=="en-US"||parameters.seoKeywords||
    [parameters.title,parameters.description,parameters.sellingPoints].filter(Boolean).length!==1||
    !!parameters.sellingPoints!==(requestedSellingPointsCount!==undefined)||requestedSellingPointPosition||revisionTaskId||
    useRecentProjectHistory||recentProductHistory||templateId||templateRevision||knowledgeBaseId||storeChoice?.kind==="store"))return false;
  if(revisionTaskId && (!prepareProductContent&&!requestedSellingPointsCount || storeChoice?.kind==="store"||parameters.seoKeywords))return false;
  if(requestedSellingPointPosition!==undefined && (!revisionTaskId||prepareProductContent||storeChoice?.kind==="store"||
    !parameters.sellingPoints||parameters.title||parameters.description||parameters.seoKeywords||
    !requestedSellingPointsCount||requestedSellingPointPosition>requestedSellingPointsCount))return false;
  if (!prepareProductContent && requestedSellingPointsCount === undefined) return true;
  if (subject.kind !== "own_product" || useRecentProjectHistory || recentProductHistory ||
    templateId || templateRevision || knowledgeBaseId) return false;
  return Boolean(parameters.sellingPoints) === (requestedSellingPointsCount !== undefined);
});
const aiBusinessMessageBody=z.union([aiTitleMessageBody,aiContentMessageBody]).refine(value=>Boolean(value.templateId)===Boolean(value.templateRevision));
const aiShortDescriptionPilotBody = z.strictObject({content: aiTitleMessageBody.shape.content, taskSelection: aiTaskSelection, shortDescriptionPilot: z.literal(true)})
  .refine(({taskSelection: {subject, parameters}}) => subject.kind === "own_product" && parameters.description &&
    !parameters.title && !parameters.sellingPoints && !parameters.seoKeywords);
// V1 is retained only for reading a pending receipt. New sends always use v2.
const plainReplyVersion = z.enum(["chat-plain-reply-v1","chat-plain-reply-v2"]);
const aiPlainReplyBody = z.strictObject({content:aiTitleMessageBody.shape.content.refine(value=>Boolean(value.trim())),plainReply:plainReplyVersion,commerceGoalApproval:goalRevision.optional(),commerceGoalRouteRevision:goalRevision.optional()}).refine(v=>!(v.commerceGoalApproval&&v.commerceGoalRouteRevision)&&(!(v.commerceGoalApproval||v.commerceGoalRouteRevision)||v.plainReply==="chat-plain-reply-v2"));
export const aiMessageBody=z.union([aiPlainReplyBody,aiBusinessMessageBody,z.strictObject({content:aiTitleMessageBody.shape.content,textSkill:aiTextSkillRef}),aiShortDescriptionPilotBody]);
export const aiStoreRouteBody=z.strictObject({content:aiTitleMessageBody.shape.content});
export const aiStoreOverviewBody=z.strictObject({status:z.enum(["ALL_NON_DELETED","ACTIVE"])});
export const aiMetadataBody = z.strictObject({ title: z.string().max(256).optional(), favorite: z.boolean().optional(), archived: z.boolean().optional() });
export const aiResumeBody = z.strictObject({ revision: z.string().regex(/^[1-9][0-9]*$/),
  feedback: z.string().refine(v => new TextEncoder().encode(v).byteLength <= 8192) });

export type AIWorkbenchTask = z.infer<typeof task>;
export type AIConversation = z.infer<typeof conversation>;
export type AIProposal = z.infer<typeof proposal>;

const positiveDecimal=z.string().regex(/^[1-9][0-9]{0,18}$/);
const decimal=z.string().regex(/^(0|[1-9][0-9]{0,18})$/);
const aiScheduleRule=z.strictObject({frequency:z.enum(["once","daily","weekly"]),timeZone:z.string().min(1).max(128),atUtc:timestamp.optional(),hour:z.number().int().min(0).max(23),minute:z.number().int().min(0).max(59),weekday:z.number().int().min(0).max(6),untilUtc:timestamp.optional()});
const dailyReportSpec=z.strictObject({storeId:id,version:z.literal(1),periodPolicy:z.literal("previous_natural_day"),businessZone:z.literal("Asia/Shanghai")});
export const aiScheduleInput=z.strictObject({kind:z.enum(["product.content.localize","store.operating-daily-report"]).optional(),report:dailyReportSpec.optional(),proposalId:id.optional(),scheduleId:id.optional(),sourceScheduleId:id.optional(),expectedRevision:positiveDecimal.optional(),selection:aiTaskSelection.optional(),goalSummary:z.string().min(1).max(8192).optional(),rule:aiScheduleRule,maxOccurrences:positiveDecimal,confirmation:z.string().regex(/^[a-f0-9]{64}$/).optional()});
export const restoreCopyBody=z.strictObject({
  conversationId:id,assistantMessageId:id,reviewId:id,revision:collectionVersion,
  productVersion:collectionVersion,publicationId:aiTaskSubject.shape.publicationId,targets:copyTargetsSchema,
  ...copySourcesShape(id,collectionVersion,aiTaskSubject.shape.publicationId)
}).refine(s=>validCopySources(s,s.productVersion,s.publicationId,s.assistantMessageId,s.reviewId));
export const aiScheduleControl=z.strictObject({expectedRevision:positiveDecimal});
export const aiScheduleEdit=aiScheduleControl.extend({rule:aiScheduleRule,confirmation:z.string().regex(/^[a-f0-9]{64}$/),changes:z.strictObject({selection:aiTaskSelection.optional(),report:dailyReportSpec.optional(),goalSummary:z.string().min(1).max(8192).optional(),maxOccurrences:positiveDecimal}).optional()});
const scheduleAction=z.enum(["create","edit","pause","resume","close","delete"]);
export const aiScheduleReceiptInput=z.discriminatedUnion("action",[
 z.strictObject({action:z.literal("create"),create:aiScheduleInput}),
 z.strictObject({action:z.literal("edit"),planId:id,control:aiScheduleEdit}),
 z.strictObject({action:z.enum(["pause","resume","close","delete"]),planId:id,control:aiScheduleControl}),
]);
const scheduleReceipt=z.discriminatedUnion("found",[
 z.strictObject({key:id,action:scheduleAction,found:z.literal(false)}),
 z.strictObject({key:id,action:scheduleAction,found:z.literal(true),planId:id}),
]);
const scheduleBudget={maxOccurrences:positiveDecimal,unit:z.enum(["ai-micropoint-v1","none"]),perRunUpperBoundMicros:decimal,totalUpperBoundMicros:decimal};
const schedulePlan=z.object({deleted:z.boolean(),storeName:z.string().optional(),kind:z.enum(["product.content.localize","store.operating-daily-report"]).optional(),report:dailyReportSpec.optional(),id,revision:positiveDecimal,state:z.enum(["PENDING_REGISTRATION","ACTIVE","PAUSED","CLOSED","REGISTRATION_UNKNOWN"]),registrationState:z.enum(["PENDING","MATCHED","UNKNOWN"]),goalSummary:z.string().optional(),selection:aiTaskSelection.optional(),detailsAvailable:z.boolean(),rule:aiScheduleRule,...scheduleBudget,consumedOccurrences:decimal,nextAt:timestamp.optional(),activeOccurrenceId:id.optional(),createdAt:timestamp});
const validScheduleBudget=(v:{kind?:string;unit:string;perRunUpperBoundMicros:string;totalUpperBoundMicros:string;maxOccurrences:string})=>v.kind==="store.operating-daily-report"?v.unit==="none"&&v.perRunUpperBoundMicros==="0"&&v.totalUpperBoundMicros==="0":v.unit==="ai-micropoint-v1"&&BigInt(v.perRunUpperBoundMicros)>0&&BigInt(v.totalUpperBoundMicros)===BigInt(v.maxOccurrences)*BigInt(v.perRunUpperBoundMicros);
export type AIScheduledPlan=z.infer<typeof schedulePlan>;
export type AIScheduleInput=z.infer<typeof aiScheduleInput>;
const scheduleQuote=z.object({modelId:executionModelSchema.shape.modelId.optional(),billingMode:z.literal("platform_points").optional(),consumedOccurrences:decimal.optional(),storeName:z.string().optional(),confirmation:z.string().regex(/^[a-f0-9]{64}$/),kind:z.enum(["product.content.localize","store.operating-daily-report"]).optional(),report:dailyReportSpec.optional(),selection:aiTaskSelection.optional(),goalSummary:z.string(),rule:aiScheduleRule,...scheduleBudget,nextAt:timestamp,executionMode:z.enum(["default","read_only"]).optional()});
export type AIScheduleQuote=z.infer<typeof scheduleQuote>;
const scheduledSave=z.object({plan:schedulePlan.refine(validScheduleBudget),planSaved:z.literal(true)});

export const aiTitleSkillDraft = z.strictObject({
  name: z.string().max(64),
  displayName: z.string().max(512),
  description: z.string().max(1024),
  instructions: z.string().max(16384),
  script: z.strictObject({description: z.string().max(1536), source: z.string().max(16384)}).optional(),
});
const aiChatSkillReference=z.strictObject({version:z.union([z.literal(1),z.literal(2)]),digest:z.string().regex(/^[a-f0-9]{64}$/)});
const aiChatSkillRevisionSnapshot=z.strictObject({root:id,baseRevision:id,snapshot:aiTitleSkillDraft});
export const aiChatSkillRevision=z.strictObject({skill:aiChatSkillReference.extend({version:z.literal(2)}),revision:aiChatSkillRevisionSnapshot});
export const maximumChatImages = 4;
export const maximumChatImageBytes = 768 * 1024;
export const maximumChatImagesTotal = 2 * 1024 * 1024;
export const maximumChatImageWire = 3 * 1024 * 1024;
const base64Bytes=(value:string)=>value.length*3/4-(value.endsWith("==")?2:value.endsWith("=")?1:0);
const encodedChatImage=z.string().min(4).max(4*Math.ceil(maximumChatImageBytes/3))
  .refine(value=>value.length%4===0&&/^[a-zA-Z0-9+/]+={0,2}$/.test(value)&&base64Bytes(value)<=maximumChatImageBytes);
export const aiChatImageBody=z.strictObject({content:aiTitleMessageBody.shape.content,images:z.array(encodedChatImage).min(1).max(maximumChatImages)})
  .refine(value=>value.images.reduce((sum,image)=>sum+base64Bytes(image),0)<=maximumChatImagesTotal);
export const chatImageIdentity=z.strictObject({
  sha256:z.string().regex(/^[a-f0-9]{64}$/),mime:z.enum(["image/png","image/jpeg"]),
  bytes:z.number().int().positive().max(maximumChatImageBytes),w:z.number().int().positive().max(8192),h:z.number().int().positive().max(8192),
}).refine(image=>image.w*image.h<=16777216);
export const aiChatImageCheck=z.strictObject({
  content:aiChatImageBody.shape.content,images:z.array(chatImageIdentity).min(1).max(maximumChatImages),
}).refine(value=>value.images.reduce((sum,image)=>sum+image.bytes,0)<=maximumChatImagesTotal);
export const aiChatTurnBody=z.strictObject({content:aiTitleMessageBody.shape.content,creatorOnly:z.literal(true).optional(),skill:aiChatSkillReference.optional(),revision:aiChatSkillRevisionSnapshot.optional()}).refine(value=>value.creatorOnly ? !value.skill&&!value.revision : !value.revision||value.skill?.version===2);
export const aiAuthoringValidation = aiTitleSkillDraft.extend({skillVersion: z.literal(3).optional()});
export const aiAuthoringStart = z.strictObject({
  requirement: z.string().trim().min(1).max(8192),
  skillVersion: z.number().int().positive(),
  skillDigest: z.string().regex(/^[a-f0-9]{64}$/),
  root: id.optional(), baseRevision: id.optional(), snapshot: aiTitleSkillDraft.optional(),
});
export type AIAuthoringStart = z.infer<typeof aiAuthoringStart>;
export const aiAuthoringSavePackage = z.strictObject({revision: id, draft: aiTitleSkillDraft});
const authoringJob = z.strictObject({
  key: id, requirement: z.string().max(8192),
  generationKey: id.optional(), revision: id.optional(), superseded: z.boolean().optional(),
  state: z.enum(["QUOTED", "READY", "COMPLETE", "FAILED", "INVALID", "UNKNOWN"]),
  draft: aiTitleSkillDraft.nullable(), billing: z.enum(["pending", "released", "committed", "usage_only"]),
  savePending: z.boolean(), savedSkillId: id.nullable(),
  purpose: z.literal("chat-text").optional(), savedSkill: aiTextSkillRef.optional(),
});
export type AITitleSkillDraft = z.infer<typeof aiTitleSkillDraft>;

// Match the canonical Go JSON sent to the fingerprint and storage layer.
export function titleSkillSnapshotFits(snapshot: AITitleSkillDraft): boolean {
  const canonical = JSON.stringify(snapshot).replace(/[<>&\u2028\u2029]/g, value => "\\u" + value.charCodeAt(0).toString(16).padStart(4, "0"));
  return new TextEncoder().encode(canonical).length <= 64 * 1024;
}

export type AISkillAuthoringJob = z.infer<typeof authoringJob>;
export type AISkillAuthoringChoice = NonNullable<z.infer<typeof authoringCatalog>["skill"]>;
const authoringChoice = z.strictObject({
    version: z.number().int().positive(), digest: z.string().regex(/^[a-f0-9]{64}$/),
    name: z.string().min(1).max(512), description: z.string().min(1).max(4096),
});
const authoringCatalog = z.strictObject({
  skill: authoringChoice.nullable(),
  titleSkill: authoringChoice.optional(),
  textReady: z.boolean().optional(),
  ready: z.boolean(),
  scripts: z.boolean().optional(),
});

const chatTurnResult=z.strictObject({
 state:z.enum(["PROCESSING","COMPLETE","FAILED","UNKNOWN","NOT_STARTED"]),
 kind:z.enum(["CREATE_TITLE_SKILL","STORE_OVERVIEW","PRODUCT_TASK","CLARIFY"]).optional(),
 skill:aiChatSkillReference.optional(),authoring:authoringJob.optional(),requirement:aiTitleMessageBody.shape.content.optional(),
}).refine(value=>value.state!=="COMPLETE" || value.kind!=="CREATE_TITLE_SKILL" || !!value.authoring?.draft)
 .refine(value=>value.requirement===undefined || value.kind==="CREATE_TITLE_SKILL" && value.state==="PROCESSING" && !!value.skill && !value.authoring);
const projectPlanJob=z.strictObject({
 id,requirement:z.string().min(1).max(8192),state:z.enum(["PROCESSING","COMPLETE","NOT_SENT","INPUT_LIMIT","INVALID","UNKNOWN"]),draft:projectPlanDraft.optional(),
}).refine(value=>(value.state==="COMPLETE")===Boolean(value.draft));
export type ProjectPlanJob=z.infer<typeof projectPlanJob>;
const shopTitleReceipt=z.strictObject({
  taskId:id,createdAt:timestamp,
  status:z.enum(["not_started","not_reviewable","paused","expired","unknown","pending_review","accepted","applied","rejected","running","stopped"]),
});
export type ShopTitleReceipt=z.infer<typeof shopTitleReceipt>;

export type AIWorkbenchRoute = GalleryRoute | "shop-title-receipts" | "shop-title-receipt" | "project-plan-readiness" | "project-plan-list" | "project-plan-read" | "project-plan-generate" | "conversation-list" | "conversation-create" | "conversation-read" | "conversation-metadata" | "listing-reference-read" | "listing-reference-save" | "listing-recheck" | "message-listing-confirm-content-main" |
  "goal-image-originals" | "goal-image-adopt-original" | "goal-image-status" | "goal-image-prepare" | "goal-image-confirm" | "goal-image-approve" | "listing-goal-read" | "listing-goal-select" | "message-listing-read" | "message-listing-bind" | "message-listing-action" | "message-listing-target-save" | "message-listing-target-check" | "message-listing-continue" |
  "own-intake-open" | "own-intake-read" | "own-intake-save" | "own-intake-continue" | "own-intake-proposal" | "own-intake-shopify-preview" |
  "message-listing-delivery" | "message-listing-recovery-preview" | "message-listing-recovery-confirm" |
  "image-question-readiness" | "image-question-submit" | "image-question-receipt" | "image-question-attachment" |
  "chat-turn-submit" | "chat-turn-read" | "chat-turn-recover" | "scope-options" | "task-scope-options" | "subject-read" | "message" | "message-receipt" | "plain-reply-read" | "store-route" | "store-overview" | "confirm" | "confirm-receipt" | "task-list" | "task-cockpit-metrics" | "task-read" | "task-start" | "task-resume" | "task-review" | "task-restore-copy" | "task-restore-copy-receipt" |
  "schedule-availability"|"schedule-list"|"schedule-read"|"schedule-history"|"schedule-quote"|"schedule-receipt"|"schedule-create"|"schedule-edit"|"schedule-pause"|"schedule-resume"|"schedule-close"|"schedule-delete" |
  "task-review-receipt" | "skill-authoring-catalog" | "skill-authoring-list" | "skill-authoring-start" |
  "skill-authoring-validate" | "skill-authoring-recover-generation" | "skill-authoring-save" | "skill-authoring-save-package" | "skill-authoring-save-recover";

const projectPlanPilotPrefix = "qwen-project-plan:";

export function isProjectPlanPilotKey(value: string): boolean {
  return value.startsWith(projectPlanPilotPrefix) && isAcquisitionUUID(value.slice(projectPlanPilotPrefix.length));
}

export function isProjectPlanRequestKey(value: string): boolean {
  return isAcquisitionUUID(value) || isProjectPlanPilotKey(value);
}

export function aiWorkbenchPath(method: string, path: string[]): AIWorkbenchRoute | null {
  if(path[0]==="schedules"){
    if(path.length===1)return method==="GET"?"schedule-list":method==="POST"?"schedule-create":null;
    if(path.length===2&&path[1]==="availability"&&method==="GET")return "schedule-availability";
    if(path.length===2&&path[1]==="receipt"&&method==="POST")return "schedule-receipt";
    if(path.length===2&&path[1]==="quote"&&method==="POST")return "schedule-quote";
    if(!isAcquisitionUUID(path[1]??""))return null;
    if(path.length===2)return method==="GET"?"schedule-read":method==="PATCH"?"schedule-edit":null;
    if(path.length===3&&path[2]==="occurrences"&&method==="GET")return "schedule-history";
    if(path.length===3&&method==="POST"&&["pause","resume","close","delete"].includes(path[2]??""))return `schedule-${path[2]}` as AIWorkbenchRoute;
    return null;
  }
  if(method==="GET"&&path.length===4&&path[0]==="chat"&&path[1]==="subjects"&&["own_product","acquisition"].includes(path[2]??"")&&isAcquisitionUUID(path[3]??""))return "subject-read";
  if (path[0] === "chat" && path[1] === "conversations") {
    if (path.length === 2) return method === "GET" ? "conversation-list" : method === "POST" ? "conversation-create" : null;
    if (path.length === 3 && path[2] === "scopes" && method === "GET") return "scope-options";
    if (path.length === 3 && path[2] === "skill-authoring" && method === "GET") return "skill-authoring-catalog";
    if (path.length === 3 && path[2] === "image-questions" && method === "GET") return "image-question-readiness";
    if (path.length === 3 && path[2] === "project-plans" && method === "GET") return "project-plan-readiness";
    if (!isAcquisitionUUID(path[2] ?? "")) return null;
    if (path.length===4 && path[3]==="image-questions" && method==="POST") return "image-question-submit";
    if (path.length===5 && path[3]==="image-questions" && path[4]==="receipt" && method==="POST") return "image-question-receipt";
    if (path.length===7 && path[3]==="messages" && isAcquisitionUUID(path[4]??"") && path[5]==="images" &&
        /^[0-3]$/.test(path[6]??"") && method==="GET") return "image-question-attachment";
    if(path[3]==="project-plans"){
      if(path.length===4)return method==="GET"?"project-plan-list":method==="POST"?"project-plan-generate":null;
      if(path.length===5&&method==="GET"&&isProjectPlanRequestKey(path[4]??""))return "project-plan-read";
      return null;
    }
    if(path[3]==="plain-replies" && path.length===5 && isAcquisitionUUID(path[4]??"") && method==="GET")return "plain-reply-read";
    if(path[3]==="turns"){
      if(path.length===4&&method==="POST")return "chat-turn-submit";
      if(!isAcquisitionUUID(path[4]??""))return null;
      if(path.length===5&&method==="GET")return "chat-turn-read";
      if(path.length===6&&method==="POST"&&path[5]==="recover")return "chat-turn-recover";
      return null;
    }
    if (path[3] === "skill-authoring") {
      if (path.length === 4 && method === "GET") return "skill-authoring-list";
      if (method !== "POST") return null;
      if (path.length === 5 && path[4] === "validate") return "skill-authoring-validate";
      if (path.length !== 6 || !isAcquisitionUUID(path[4] ?? "")) return null;
      if (path[5] === "start") return "skill-authoring-start";
      if (path[5] === "recover-generation") return "skill-authoring-recover-generation";
      if (path[5] === "save") return "skill-authoring-save";
      if (path[5] === "save-package") return "skill-authoring-save-package";
      if (path[5] === "recover-save") return "skill-authoring-save-recover";
      return null;
    }
    if (path.length === 4 && path[3] === "listing") return method === "GET" ? "listing-reference-read" : method === "PATCH" ? "listing-reference-save" : null;
    if (path.length === 5 && path[3] === "listing" && path[4] === "recheck" && method === "POST") return "listing-recheck";
    if (path[3] === "own-product-intakes") {
      if (path.length === 4 && method === "POST") return "own-intake-open";
      if (!isAcquisitionUUID(path[4] ?? "")) return null;
      if (path[5] === "gallery") {
        if(path.length===6 && method==="GET")return "chat-gallery-overview";
        if(path.length===7 && method==="POST") {
          if(path[6]==="preview")return "chat-gallery-preview";
          if(path[6]==="confirm")return "chat-gallery-confirm";
          if(path[6]==="storyboard-confirm")return "chat-gallery-storyboard-confirm";
        }
        if(path[6]!=="actions" || !isAcquisitionUUID(path[7]??""))return null;
        if(method==="POST"&&path.length===9&&path[8]==="recover")return "chat-gallery-recover";
        if(method==="POST"&&path.length===9&&path[8]==="retire-outline")return "chat-gallery-retire-outline";
        if(method!=="GET")return null;
        if(path.length===8)return "chat-gallery-status";
        if(path.length===9&&path[8]==="zip")return "chat-gallery-zip";
        if(path.length===10&&galleryRole.safeParse(path[9]).success) {
          if(path[8]==="image")return "chat-gallery-image";
          if(path[8]==="origin")return "chat-gallery-origin";
        }
        return null;
      }
      if (path.length === 5) return method === "GET" ? "own-intake-read" : method === "POST" ? "own-intake-save" : null;
      if (path.length === 6 && path[5] === "proposal" && method === "POST") return "own-intake-proposal";
      if (path.length === 6 && path[5] === "shopify-preview" && method === "POST") return "own-intake-shopify-preview";
      if (path.length === 6 && path[5] === "continue" && method === "POST") return "own-intake-continue";
      return null;
    }
    if(path[3]==="listing"&&path[4]==="goals"&&isAcquisitionUUID(path[5]??"")&&path[6]==="image"&&path.length===8){
      if(method==="GET"&&path[7]==="originals")return "goal-image-originals";
      if(method==="POST"&&path[7]==="adopt-original")return "goal-image-adopt-original";
      if(method==="GET"&&path[7]==="status")return "goal-image-status";
      if(method==="POST"&&(path[7]==="prepare"||path[7]==="confirm"||path[7]==="approve"))return `goal-image-${path[7]}`;
      return null;
    }
    if(path[3]==="listing" && path[4]==="goals" && isAcquisitionUUID(path[5]??"") && path[6]==="selection" && path.length===7)
      return method==="GET"?"listing-goal-read":method==="POST"?"listing-goal-select":null;
    if (path[3] === "listing" && path[4] === "messages" && isAcquisitionUUID(path[5] ?? "")) {
      if (path.length === 6) return method === "GET" ? "message-listing-read" : method === "POST" ? "message-listing-bind" : null;
      if (path.length === 7 && method === "POST" && path[6] === "confirm-content-main") return "message-listing-confirm-content-main";
      if (path.length === 7 && method === "POST" && path[6] === "target-check") return "message-listing-target-check";
      if (path.length === 7 && method === "POST" && path[6] === "target") return "message-listing-target-save";
      if(path.length===7&&method==="POST"&&path[6]==="delivery-check")return "message-listing-delivery";
      if (path.length === 7 && method === "POST" && (path[6] === "continue-publication" || path[6]==="delivery-recheck" || path[6] === "continue-draft")) return "message-listing-continue";
      if (path.length === 7 && method === "POST" && path[6] === "resume-publication-preview") return "message-listing-recovery-preview";
      if (path.length === 7 && method === "POST" && path[6] === "resume-publication") return "message-listing-recovery-confirm";
      if (path.length === 7 && method === "POST" && messageListingStage.safeParse(path[6]).success) return "message-listing-action";
      return null;
    }
    if(path[3]==="title-receipts" && method==="GET"){
      if(path.length===4)return "shop-title-receipts";
      return path.length===5 && isAcquisitionUUID(path[4]??"") ? "shop-title-receipt" : null;
    }
    if (path.length === 3) return method === "GET" ? "conversation-read" : method === "PATCH" ? "conversation-metadata" : null;
    if (path.length === 4 && path[3] === "messages" && method === "POST") return "message";
    if (path.length === 5 && path[3] === "messages" && path[4] === "receipt" && method === "POST") return "message-receipt";
    if (path.length === 4 && path[3] === "intent" && method === "POST") return "store-route";
    if (path.length === 4 && path[3] === "store-overview" && method === "POST") return "store-overview";
    if (path.length === 6 && path[3] === "proposals" && isAcquisitionUUID(path[4] ?? "") && path[5] === "confirm" && method === "POST") return "confirm";
    if (path.length === 7 && path[3] === "proposals" && isAcquisitionUUID(path[4] ?? "") && path[5] === "confirm" && path[6] === "receipt" && method === "POST") return "confirm-receipt";
  }
  if (path[0] === "tasks") {
    if (path.length === 2 && path[1] === "cockpit-metrics" && method === "POST") return "task-cockpit-metrics";
    if (path.length === 2 && path[1] === "scopes" && method === "GET") return "task-scope-options";
    if (path.length === 1 && method === "GET") return "task-list";
    if (!isAcquisitionUUID(path[1] ?? "")) return null;
    if (path.length === 2 && method === "GET") return "task-read";
    if (path.length === 3 && method === "POST") {
      if (path[2] === "start") return "task-start";
      if (path[2] === "resume") return "task-resume";
      if (path[2] === "review") return "task-review";
      if (path[2] === "review-receipt") return "task-review-receipt";
      if (path[2] === "restore-copy") return "task-restore-copy";
      if (path[2] === "restore-copy-receipt") return "task-restore-copy-receipt";
    }
  }
  return null;
}

export const aiResponseSchemas = {
 "project-plan-readiness": z.strictObject({
   available: z.boolean(),
   pilotKey: z.string().refine(isProjectPlanPilotKey).optional(),
 }).refine(value => value.pilotKey === undefined || value.available),
 "project-plan-list": z.strictObject({plans:z.array(projectPlanJob).max(3),next:z.string().refine(v=>v==="" || isAcquisitionUUID(v))}),
 "project-plan-read": projectPlanJob,
 "project-plan-generate": projectPlanJob,
 "chat-turn-submit":chatTurnResult,"chat-turn-read":chatTurnResult,"chat-turn-recover":chatTurnResult,
 "skill-authoring-catalog": authoringCatalog,
 "skill-authoring-list": z.strictObject({drafts: z.array(authoringJob).max(8), next:z.string().refine(value => value === "" || isAcquisitionUUID(value))}),
 "skill-authoring-start": authoringJob,
 "skill-authoring-recover-generation": z.union([authoringJob,z.strictObject({missing:z.literal(true),generationKey:id})]),
 "skill-authoring-validate": z.strictObject({valid: z.literal(true)}),
 "skill-authoring-save": authoringJob,
 "skill-authoring-save-package": authoringJob,
 "skill-authoring-save-recover": authoringJob,
 "schedule-availability":z.object({enabled:z.boolean(),ready:z.boolean(),contentEnabled:z.boolean().optional(),storeDailyReportEnabled:z.boolean().optional()}),
 "schedule-list":z.object({plans:z.array(schedulePlan.refine(validScheduleBudget)),next:z.string()}),
 "schedule-read":z.object({plan:schedulePlan.refine(validScheduleBudget)}),
 "schedule-history":z.object({occurrences:z.array(z.object({id,scheduledAt:timestamp,planRevision:positiveDecimal,state:z.enum(["CLAIMED","DISPATCHED","SKIPPED","BLOCKED","UNKNOWN","RECONCILED"]),reason:z.string().optional(),businessTaskId:id.optional(),reportId:id.optional()})),next:z.string()}),
 "schedule-receipt":scheduleReceipt,
 "schedule-quote":scheduleQuote.refine(v=>validScheduleBudget(v)&&(v.kind==="store.operating-daily-report"?!!v.report&&!v.selection&&!v.executionMode&&!v.modelId&&!v.billingMode:!!v.selection&&!!v.executionMode&&!!v.modelId&&!!v.billingMode)),"schedule-create":scheduledSave,"schedule-edit":scheduledSave,"schedule-pause":scheduledSave,"schedule-resume":scheduledSave,"schedule-close":scheduledSave,"schedule-delete":scheduledSave,
 "task-cockpit-metrics": taskMetrics,
 "scope-options":z.strictObject({options:z.array(scopeOption).max(20),next:z.string(),incomplete:z.boolean()}),
 "task-scope-options":z.strictObject({options:z.array(scopeOption).max(20),next:z.string(),incomplete:z.boolean()}),
 "subject-read":z.strictObject({subject:aiTaskSubject,productKey:z.string().min(1).max(128),
   gapWorkState:z.enum(["clear","outstanding","unverified"]).optional(),
   contentFacts:z.strictObject({titlePresent:z.boolean(),descriptionPresent:z.boolean(),sellingPointCount:z.number().int().nonnegative().safe()}).optional(),
 }).refine(read=>read.subject.kind==="own_product" || read.contentFacts===undefined && read.gapWorkState===undefined),
    "conversation-list": z.object({ conversations: z.array(conversation), next: z.string() }),
    "conversation-create": z.union([
      z.object({conversation,replay:z.boolean()}),
      z.strictObject({receiptOnly:z.literal(true),conversation:z.null(),replay:z.literal(false)}),
    ]),
    "shop-title-receipts": z.strictObject({
      receipts:z.array(shopTitleReceipt).max(6).refine(rows=>new Set(rows.map(row=>row.taskId)).size===rows.length),
    }),
    "shop-title-receipt": z.strictObject({receipt:shopTitleReceipt}),
    "conversation-read": z.object({ conversation,commerceGoalOffer:goalOffer.optional(),commerceGoalUnavailable:z.literal(true).optional(),commerceGoalNeedsModelRefresh:z.literal(true).optional(), shopTitleReceiptsAvailable:z.literal(true).optional(), plainReplyAvailable:z.boolean().optional(), plainReplyStreamingAvailable:z.literal(true).optional(), messages: z.array(message).max(50), proposals: z.array(proposal), before: z.string(),scopeUnavailable:z.boolean().optional(),listingAvailable:z.boolean().optional(),messageListingAvailable:z.boolean().optional(),listingGoalAvailable:z.literal(true).optional(),ownProductIntakeAvailable:z.boolean().optional(),
      contentProgressLinks: z.array(contentLink.extend({summary:contentStage})).max(50).optional(),
      contentSubmissionLinks: z.array(contentLink.extend({summary:contentStage.optional()})).max(50).optional(),
      contentReviewLinks: z.array(contentLink.extend({reviewId:id,summary:reviewedContent.optional()})).max(50).optional(),
      latestFailure: z.strictObject({messageId: id, feedback: textFailureFeedback}).optional(),
      directProductContentPurposes: z.array(productContentPurpose).min(1).max(5).optional(),
      nativeSellingPointsAvailable: z.literal(true).optional(),
      nativeDescriptionAvailable: z.literal(true).optional(),
      nativeAcquisitionTitleAvailable: z.literal(true).optional(),
      contentVerificationConfirmationOnly: z.literal(true).optional(),
      contentVerificationQuote: z.strictObject({
        estimatedMicropoints: z.number().int().positive().max(Number.MAX_SAFE_INTEGER),
        maximumMicropoints: z.number().int().positive().max(Number.MAX_SAFE_INTEGER),
        maximumOutputTokens: z.number().int().positive().max(Number.MAX_SAFE_INTEGER),
      }).refine(quote => quote.estimatedMicropoints <= quote.maximumMicropoints).optional(),
      shortDescriptionPilot: z.strictObject({commandKey: id, maximumMicropoints: z.number().int().positive().max(Number.MAX_SAFE_INTEGER)}).optional() }).refine(v=>(!v.commerceGoalOffer&&!v.commerceGoalUnavailable&&!v.commerceGoalNeedsModelRefresh&&!v.messages.some(m=>m.commerceGoalUsage) ||
        !v.scopeUnavailable&&v.conversation.businessScope?.kind==="general"&&!v.conversation.businessScope.trialQuoteOnly&&
        (!v.commerceGoalNeedsModelRefresh||v.commerceGoalUnavailable===true)&&!(v.commerceGoalOffer&&(v.commerceGoalUnavailable||v.conversation.Archived))&&!(v.commerceGoalOffer?.routeRevision&&v.plainReplyAvailable)&&v.messages.every(m=>!m.commerceGoalUsage||m.ConversationID===v.conversation.ID))
      &&v.messages.every(m=>{
        const origin=m.commerceGoal?.draftSourceMessageId;
        if(!origin&&!m.listingResearchSuggested&&!m.listingSavedOwn)return true;
        if(!v.listingGoalAvailable||!v.messageListingAvailable||v.scopeUnavailable||v.conversation.Archived||v.conversation.businessScope?.kind!=="general"||v.conversation.businessScope.trialQuoteOnly||m.ConversationID!==v.conversation.ID)return false;
        const source=origin?v.messages.find(row=>row.ID===origin):undefined;
        const own=m.commerceGoal?.ownPreparation;
        return !source||source.Author==="USER"&&source.ConversationID===m.ConversationID&&source.Sequence<m.Sequence&&
          (own?own.state==="saved"&&source.listingSavedOwn?.itemId===own.itemId:source.listingResearchSuggested===true);
      })
      &&v.messages.every(m=>m.kind!=="COMMERCE_GOAL_REF" || (
        m.ConversationID===v.conversation.ID && (!m.commerceGoal || (
          !v.scopeUnavailable && v.conversation.businessScope?.kind==="general" && !v.conversation.businessScope.trialQuoteOnly
        ))
      ))),
    "conversation-metadata": z.object({ conversation }),
    "listing-reference-read": chatListingReferenceVersion,
    "listing-reference-save": chatListingReferenceVersion,
    "listing-recheck": z.strictObject({messageId:z.uuid()}),
    "message-listing-confirm-content-main": messageListingView,
    "goal-image-originals":goalOriginalView,"goal-image-adopt-original":goalOriginalReceipt,
    "goal-image-status":goalImageView,"goal-image-prepare":goalImageView,"goal-image-confirm":goalImageView,"goal-image-approve":goalImageView,
    "listing-goal-read": listingGoalView,
    "listing-goal-select": listingGoalView,
    "message-listing-read": messageListingView,
    ...galleryResponses,
    "own-intake-open": ownIntakeView,
    "own-intake-read": ownIntakeView,
    "own-intake-proposal":ownIntakeView,
    "own-intake-shopify-preview":ownShopifyPreview,
    "own-intake-save": ownIntakeView,
    "own-intake-continue": ownIntakeView,
    "message-listing-bind": messageListingView,
    "message-listing-action": messageListingView,
    "message-listing-target-save": messageListingView,
    "message-listing-target-check": z.strictObject({state:z.enum(["pending","conflict","superseded","complete"]),targetId:id.optional()}).refine(v=>(v.state==="complete")===Boolean(v.targetId)),
    "message-listing-continue": messageListingView,
    "message-listing-delivery":messageDeliveryView,
    "message-listing-recovery-preview": shopifyChannelPreview,
    "message-listing-recovery-confirm": messageListingView,
    "image-question-readiness": z.strictObject({available:z.boolean()}),
    "image-question-receipt":z.union([
      z.strictObject({state:z.enum(["READY_TO_DISPATCH","COMPLETE","FAILED_BEFORE_DISPATCH","PLANNER_INVALID_OUTPUT","PLANNER_UNKNOWN"])}),
      z.strictObject({state:z.null(),storage:z.enum(["missing","reserved","aborted"])}),
    ]),
    "image-question-submit": z.strictObject({state:z.enum(["READY_TO_DISPATCH","COMPLETE","FAILED_BEFORE_DISPATCH","PLANNER_INVALID_OUTPUT","PLANNER_UNKNOWN"]),
      userMessageId:id, sourceSequence:z.number().int().positive(), assistantMessageId:z.string()}),
    "image-question-attachment": z.never(),
    "plain-reply-read":z.strictObject({plainReply:plainReplyVersion,state:z.enum(["READY_TO_DISPATCH","COMPLETE","FAILED_BEFORE_DISPATCH","PLANNER_INVALID_OUTPUT","PLANNER_UNKNOWN"]),userMessageId:id,sourceSequence:z.number().int().positive(),assistantMessageId:z.union([id,z.literal("")])}),
    "message-receipt":z.strictObject({state:z.enum(["READY_TO_DISPATCH","COMPLETE","FAILED_BEFORE_DISPATCH","PLANNER_INVALID_OUTPUT","PLANNER_UNKNOWN"]).nullable()}),
    message: z.object({ plainReply:plainReplyVersion.optional(), state: z.enum(["READY_TO_DISPATCH", "COMPLETE", "FAILED_BEFORE_DISPATCH", "PLANNER_INVALID_OUTPUT", "PLANNER_UNKNOWN"]),
      userMessageId: id.optional(), sourceSequence: z.number().int().positive().optional(), assistantMessageId: z.string().optional(), proposalId: z.string().optional(), proposal: proposal.optional(),scopeUnavailable:z.boolean().optional(),
      failureFeedback: textFailureFeedback.optional(), estimatedUsage: estimatedUsage.optional() }),
    "store-route":z.object({state:z.enum(["COMPLETE","ROUTING_RESULT_LOST","FAILED_BEFORE_DISPATCH","PLANNER_INVALID_OUTPUT"])}),
    "store-overview":z.object({state:z.literal("COMPLETE"),replay:z.boolean()}),
    confirm: z.object({ task, replay: z.boolean() }),
    "confirm-receipt": z.strictObject({task:task.nullable()}),
    "task-list": z.object({ tasks: z.array(task), next: z.string(), incomplete:z.boolean().optional() }),
    "task-read": z.object({ task }),
    "task-start": z.object({ task, replay: z.boolean() }),
    "task-resume": z.object({ task, replay: z.boolean() }),
    "task-review": z.object({ task, replay: z.boolean() }),
    "task-review-receipt": z.union([
      z.strictObject({ taskId: id, missing: z.literal(true) }),
      z.strictObject({ task, replay: z.literal(true) }),
    ]),
    "task-restore-copy": z.strictObject({reviewId:id}),
    "task-restore-copy-receipt": z.strictObject({reviewId:id.nullable()}),
} as const;
export function parseAIWorkbenchResponse(route: AIWorkbenchRoute, status: number, value: unknown) {
  if (!(status === 200 || route === "message" && status === 202)) return null;
  const checked = aiResponseSchemas[route].safeParse(value);
  return checked.success ? checked.data : null;
}
