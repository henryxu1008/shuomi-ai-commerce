import {requestAIWorkbench} from "./ai-workbench";
import {deliveryQuery,deliveryView,shopifyPreviewRequest,shopifyChannelConfirmation,shopifyChannelPreview,shopifyChannelQuery,shopifyChannelResult} from "../contracts/shopify-channel";
import {
 matchesShopifyMediaPreview, shopifyMediaConfirmInput, shopifyMediaConfirmSchema,
 shopifyMediaPreviewInput, shopifyMediaPreviewSchema, type ShopifyMediaConfirmInput, type ShopifyMediaPreviewInput,
} from "../contracts/shopify-media-preview";
import {sheinSalesRequestSchema,type SheinSalesRequest} from "../contracts/shein-sales-mapping";
import * as plans from "@/lib/contracts/upload-plan";
import {sourceProductInputsSchema} from "@/lib/contracts/source-materials";
import { z } from "zod";
import * as c from "../contracts/supply-chain";
import {completionContentEqual} from "../contracts/completion-content";
import { collectionID, type CollectionSourceKind } from "../contracts/product-collection";
import type { CollectionScope } from "./product-collection";
import { readBoundedStrictJSON } from "./strict-json-response";
import { supplyReviewCommand,supplyReviewApplyCommandSchema,supplyReviewDecisionCommandSchema } from "./supply-review-command";
import { SupplyAPIError } from "./supply-error";
import {matchesWalmartReview,walmartReviewConfirm,walmartReviewFields,walmartReviewInput,walmartReviewOptions,walmartReviewPreview,walmartRuleCatalog,walmartRuleCaptureInput,walmartRuleCaptureState,type WalmartRuleCaptureInput,type WalmartReviewConfirm,type WalmartReviewInput} from "../contracts/walmart-copy-review";
import {amazonListingInputSchema,amazonConfirmSchema,amazonListingResultSchema,amazonReviewInputSchema,amazonReviewSchema,matchesAmazonListingResponse} from "@/lib/contracts/amazon-listing";

export type SupplyScope=CollectionScope & {draftKind?:c.DraftKind;draftSourceId?:string};
export async function previewShopifyDraftMedia(scope: SupplyScope, input: ShopifyMediaPreviewInput, signal?: AbortSignal) {
 const command = shopifyMediaPreviewInput.parse(input);
 const result = await send(base+"/shopify-draft-media-preview",scope,shopifyMediaPreviewSchema,signal,{method:"POST",command});
 if (!matchesShopifyMediaPreview(result, command)) throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return result;
}

export async function confirmShopifyDraftMedia(scope:SupplyScope,input:ShopifyMediaConfirmInput,key:string,signal?:AbortSignal) {
 const result = await send(base+"/shopify-draft-media-confirm",scope,shopifyMediaConfirmSchema,signal,{
  method:"POST",command:shopifyMediaConfirmInput.parse(input),key:collectionID.parse(key),mutates:true,
 });
 if(result.operationId!==key)throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
 return result;
}

export type SupplyIntent=Readonly<SupplyScope & { key:string; route:"create-color-split"|"cancel-upload-plan"|"create-upload-plan"|"continue-upload-plan"|"shein-shelf-confirm"|"save-completion-draft"|"transfer"|"save-target"|"approve"|"create-operation"|"resolve-upload"|"review-decision"|"review-apply"; command:unknown; lookupOnly?:true }>;
// An existing unresolved local command is retained without assigning a URL
// namespace. Only an explicit matching page purpose may look up its key.
export function requiresDraftPurpose(intent:SupplyIntent){
 return intent.route==="save-target"&&intent.draftKind===undefined&&typeof intent.command==="object"&&intent.command!==null&&"localTrial" in intent.command&&!!intent.command.localTrial;
}
export function supplyIntentRequestSchema(route:SupplyIntent["route"]){
 if(route==="cancel-upload-plan")return plans.uploadPlanCancelIntentSchema;
 if(route==="continue-upload-plan")return plans.uploadPlanContinueIntentSchema;
 if(route==="review-decision")return supplyReviewDecisionCommandSchema;
 if(route==="review-apply")return supplyReviewApplyCommandSchema;
 return c.supplyRequestSchema(route);
}
export {SupplyAPIError} from "./supply-error";
const base="/api/workbench/supply-preparations";
const draftBase=(scope:SupplyScope)=>scope.draftKind==="local"?"/api/workbench/local-platform-drafts":base;
export const readLocalDraftContext=(scope:SupplyScope,sourceId:string,recordId:string,revision:number,signal?:AbortSignal)=>send(`/api/workbench/local-platform-drafts/context?${new URLSearchParams({sourceId:collectionID.parse(sourceId),completionRecordId:collectionID.parse(recordId),revision:String(revision)})}`,scope,c.localDraftContextSchema,signal);

type Query={planId?:string;after?:string;keyword?:string;limit?:number;sourceKind?:CollectionSourceKind};
const query=(q:Query)=>{const p=new URLSearchParams({limit:String(q.limit??50)});if(q.after)p.set("after",q.after);if(q.keyword)p.set("keyword",q.keyword);if(q.sourceKind)p.set("sourceKind",q.sourceKind);if(q.planId)p.set("planId",collectionID.parse(q.planId));return `?${p}`};
export const readSupplyTransfer=(scope:SupplyScope,key:string,signal?:AbortSignal)=>send(`${base}/transfers/by-key/${collectionID.parse(key)}`,scope,c.transferReceiptSchema,signal);
export const listSupplyPreparations=(scope:SupplyScope,q:Query={},signal?:AbortSignal)=>send(base+query(q),scope,c.preparationPageSchema,signal);
export const readSupplyPreparation=async(scope:SupplyScope,id:string,signal?:AbortSignal)=>{
 const value=await send(`${base}/${collectionID.parse(id)}`,scope,c.preparationSchema,signal);if(value.id!==id)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const listSupplyOperations=async(scope:SupplyScope,preparation:string,store:string,q:Query={},signal?:AbortSignal)=>{
 const value=await send(`${base}/${collectionID.parse(preparation)}/operations${query(q)}&storeId=${collectionID.parse(store)}`,scope,c.operationPageSchema,signal);
 if(value.items.some(o=>o.input.preparationId!==preparation||o.input.storeId!==store))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const listSupplyStages=async(scope:SupplyScope,id:string,storeId:string,stage:c.Stage,q:Query={},signal?:AbortSignal)=>{
 const value=await send(`${base}/${collectionID.parse(id)}/stages${query(q)}&storeId=${collectionID.parse(storeId)}&stage=${c.stageSchema.parse(stage)}`,scope,c.stagePageSchema,signal);
 if(value.items.some(i=>i.summary&&i.summary.source.preparationId!==id))throw new SupplyAPIError("REVISION_CONFLICT",409);
 if(stage!=="all"&&value.items.some(i=>i.stage!==stage&&!(stage==="waiting"&&i.stage==="ready")))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return value;
};
export const listSupplySources=(scope:SupplyScope,id:string,q:Query={},signal?:AbortSignal)=>send(`${base}/${collectionID.parse(id)}/sources${query(q)}`,scope,c.sourcePageSchema,signal);
export const readSupplySource=async(scope:SupplyScope,id:string,signal?:AbortSignal)=>{
 const value=await send(`${base}/sources/${collectionID.parse(id)}`,scope,c.sourceDetailSchema,signal);if(value.source.id!==id)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const readSupplyCompletionDraft=async(scope:SupplyScope,id:string,signal?:AbortSignal)=>{
 const value=await send(`${base}/sources/${collectionID.parse(id)}/completion-draft`,scope,c.completionRecordSchema,signal);if(value.source.id!==id)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const listCompletionHistory=async(scope:SupplyScope,id:string,q:{before?:number;limit?:number}={},signal?:AbortSignal)=>{
 const checked=c.completionHistoryQuerySchema.parse(q),params=new URLSearchParams({limit:String(checked.limit)});
 if(checked.before)params.set("before",String(checked.before));
 const value=await send(`${base}/sources/${collectionID.parse(id)}/completion-draft/history?${params}`,scope,c.completionHistorySchema,signal);
 if(!c.parseSupplyResponse("completion-history",value,`${id}:${checked.before??0}:${checked.limit}`))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const readCompletionRevision=async(scope:SupplyScope,id:string,revision:number,signal?:AbortSignal)=>{
 const checked=c.completionHistoryQuerySchema.parse({before:revision}).before!;
 const value=await send(`${base}/sources/${collectionID.parse(id)}/completion-draft/history/${checked}`,scope,c.completionRecordSchema,signal);
 if(value.source.id!==id||value.revision!==checked)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const listSupplyCompletionDrafts=async(scope:SupplyScope,id:string,q:Query={},signal?:AbortSignal)=>{
 const value=await send(`${base}/${collectionID.parse(id)}/completion-drafts${query(q)}`,scope,c.completionPageSchema,signal);if(value.items.some(r=>r.source.preparationId!==id))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export async function readShopifyHistory(scope: SupplyScope, itemId: string, after?: string, signal?: AbortSignal) {
 const cursor = after ? `?after=${collectionID.parse(after)}` : "";
 const value = await send(`${base}/collection-items/${collectionID.parse(itemId)}/shopify-drafts${cursor}`,scope,c.shopifyHistorySchema,signal);
 if(value.itemId!==itemId || (after && value.drafts.some(d=>d.receiptId===after)))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return value;
}

export async function previewWalmartCopy(scope: SupplyScope, itemId: string, receiptId: string, signal?: AbortSignal) {
 const path = `${base}/collection-items/${collectionID.parse(itemId)}/shopify-drafts/${collectionID.parse(receiptId)}/walmart-us-preview`;
 const value = await send(path,scope,c.walmartTextPreviewSchema,signal);
 if(value.itemId!==itemId || value.source.receiptId!==receiptId)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return value;
}

const walmartDraftPath=(itemId:string,storeId:string)=>`${base}/collection-items/${collectionID.parse(itemId)}/walmart-us-drafts/${collectionID.parse(storeId)}`;

export async function readWalmartDraft(scope:SupplyScope,itemId:string,storeId:string,signal?:AbortSignal,key?:string){
 const path=walmartDraftPath(itemId,storeId)+(key?`/commands/${collectionID.parse(key)}`:"");
 const out=await send(path,scope,c.walmartCopyDraftSchema,signal);
 if(out.itemId!==itemId||out.storeId!==storeId||out.commandKey!==key)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return out;
}

export async function saveWalmartDraft(scope:SupplyScope,itemId:string,storeId:string,key:string,input:c.WalmartCopySave,signal?:AbortSignal){
 const command=c.walmartCopySaveInput.parse(input);
 const out=await send(walmartDraftPath(itemId,storeId),scope,c.walmartCopyDraftSchema,signal,{method:"POST",key:collectionID.parse(key),command,mutates:true});
 if(out.itemId!==itemId||out.storeId!==storeId||out.commandKey!==key||out.targetProof!==command.targetProof||
    out.draft?.receiptId!==command.receiptId||out.draft.revision!==command.expectedRevision+1||
    out.draft.content.title!==command.content.title||out.draft.content.description!==command.content.description)throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
 return out;
}
const walmartReviewPath=(item:string,store:string)=>walmartDraftPath(item,store)+"/review";

export async function readWalmartReviewOptions(scope:SupplyScope,item:string,store:string,signal?:AbortSignal){
 const out=await send(walmartReviewPath(item,store),scope,walmartReviewOptions,signal);
 if(out.itemId!==item||out.storeId!==store)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return out;
}
export async function readWalmartReviewFields(scope:SupplyScope,item:string,store:string,rule:string,signal?:AbortSignal){
 const out=await send(walmartReviewPath(item,store)+"/rules/"+collectionID.parse(rule),scope,walmartReviewFields,signal);
 if(out.itemId!==item||out.storeId!==store||out.rule.id!==rule)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return out;
}
export async function prepareWalmartReview(scope:SupplyScope,item:string,store:string,inb:WalmartReviewInput,signal?:AbortSignal){
 const command=walmartReviewInput.parse(inb);
 const out=await send(walmartReviewPath(item,store)+"/prepare",scope,walmartReviewPreview,signal,{method:"POST",command});
 if(out.itemId!==item||out.storeId!==store||out.draftId!==command.draftId||out.revision!==command.expectedRevision||out.rule.id!==command.ruleRecordId)
   throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return out;
}
export async function confirmWalmartReview(scope:SupplyScope,item:string,store:string,inb:WalmartReviewConfirm,key:string,signal?:AbortSignal){
 const command=walmartReviewConfirm.parse(inb);
 const out=await send(walmartReviewPath(item,store)+"/confirm",scope,c.walmartCopyDraftSchema,signal,{method:"POST",command,key:collectionID.parse(key),mutates:true});
 if(out.itemId!==item||out.storeId!==store||out.commandKey!==key||!out.draft?.localReview||!matchesWalmartReview(command,out.draft.localReview.input))
   throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
 return out;
}
export const listItemCompletionDrafts=async(scope:SupplyScope,id:string,q:Query={},signal?:AbortSignal)=>{
 const value=await send(`${base}/collection-items/${collectionID.parse(id)}/completion-drafts${query({limit:20,...q})}`,scope,c.itemCompletionPageSchema,signal);
 if(value.collectionItemId!==id||value.items.some(r=>r.source.collectionItemId!==id||r.source.source.kind!=="own"))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const readSupplyTarget=async(scope:SupplyScope,source:string,store:string,signal?:AbortSignal)=>{
	const value=await send(`${draftBase(scope)}/sources/${collectionID.parse(source)}/targets/${collectionID.parse(store)}`,scope,c.sheinTargetRecordSchema,signal);if(value.source.id!==source||value.merchant.store_id!==store)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);if(!!value.localTrial!==(scope.draftKind==="local"))throw new SupplyAPIError("PERMISSION_DENIED",403);return value;
};
export const readSupplySavedTarget=async(scope:SupplyScope,source:string,store:string,signal?:AbortSignal)=>{
 const value=await send(`${base}/sources/${collectionID.parse(source)}/targets/${collectionID.parse(store)}`,scope,c.targetRecordSchema,signal);if(value.source.id!==source||value.merchant.store_id!==store)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const readSupplyTargetRecord=async(scope:SupplyScope,id:string,signal?:AbortSignal)=>{
 const value=await send(`${base}/records/${collectionID.parse(id)}`,scope,c.targetRecordSchema,signal);
 if(value.id!==id)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return value;
};
export const readSupplyPublication=async(scope:SupplyScope,source:string,store:string,signal?:AbortSignal)=>{
 const value=await send(`${base}/sources/${collectionID.parse(source)}/publications/${collectionID.parse(store)}`,scope,c.publicationSchema,signal);if(value.sourceId!==source||value.storeId!==store)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const readSupplyPublicationStatus=async(scope:SupplyScope,source:string,store:string,signal?:AbortSignal,receiptId?:string)=>{
 const value=await send(`${base}/sources/${collectionID.parse(source)}/publications/${collectionID.parse(store)}/status${receiptId?`/${collectionID.parse(receiptId)}`:""}`,scope,c.publicationSchema,signal);if(value.sourceId!==source||value.storeId!==store||!value.tiktokStatus&&!value.walmart&&!value.sheinStatus&&!value.shopify&&!value.shopifyAttemptStatus)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const readSupplyRecord=async(scope:SupplyScope,id:string,signal?:AbortSignal)=>{
	const value=await send(`${draftBase(scope)}/records/${collectionID.parse(id)}`,scope,c.sheinTargetRecordSchema,signal);if(value.id!==id)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);if(!!value.localTrial!==(scope.draftKind==="local"))throw new SupplyAPIError("PERMISSION_DENIED",403);return value;
};
export const supplyRules=(scope:SupplyScope,input:c.SupplyTargetInput,signal?:AbortSignal)=>send(`${draftBase(scope)}/target-rules`,scope,c.rulesSchema,signal,{method:"POST",command:c.targetInputSchema.parse(input)});
export async function previewSheinSalesMapping(scope:SupplyScope,request:SheinSalesRequest,signal?:AbortSignal){
 const input=sheinSalesRequestSchema.parse(request),result=await send(`${draftBase(scope)}/shein-sales-mapping-preview`,scope,c.sheinSalesPreviewSchema,signal,{method:"POST",command:input});
 if(!c.matchesSheinSalesPreview(result,input))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return result;
}
export async function previewSheinImport(scope:SupplyScope,request:c.SheinImportRequest,signal?:AbortSignal){
 const input=c.sheinImportRequestSchema.parse(request),result=await send(`${draftBase(scope)}/shein-completion-preview`,scope,c.sheinImportPreviewSchema,signal,{method:"POST",command:input});
 if(!c.matchesSheinImportPreview(result,input))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return result;
}
export const shopifySupplyRules = (scope: SupplyScope, input: z.infer<typeof c.shopifyRulesQuerySchema>, signal?: AbortSignal) =>
 send(`${base}/target-rules`, scope, c.shopifyRulesResponseSchema, signal, {method:"POST", command:c.shopifyRulesQuerySchema.parse(input)});
export const temuSupplyRules=(scope:SupplyScope,input:z.infer<typeof c.temuRulesQuerySchema>,signal?:AbortSignal)=>send(`${base}/target-rules`,scope,c.temuRulesSchema,signal,{method:"POST",command:c.temuRulesQuerySchema.parse(input)});
export const walmartSupplyRules=(scope:SupplyScope,input:z.infer<typeof c.walmartRulesQuerySchema>,signal?:AbortSignal)=>send(`${base}/target-rules`,scope,c.walmartRulesResponseSchema,signal,{method:"POST",command:c.walmartRulesQuerySchema.parse(input)});
export const tiktokSupplyRules=(scope:SupplyScope,input:z.infer<typeof c.tiktokRulesQuerySchema>,signal?:AbortSignal)=>send(`${base}/target-rules`,scope,c.tiktokRulesSchema,signal,{method:"POST",command:c.tiktokRulesQuerySchema.parse(input)});
export const supplyInventory=(scope:SupplyScope,input:z.infer<typeof c.listingInventorySelectionSchema>,signal?:AbortSignal)=>send(`${base}/images/inventory`,scope,c.inventorySchema,signal,{method:"POST",command:c.listingInventorySelectionSchema.parse(input)});
export async function readSheinPublicationStatus(scope:SupplyScope,input:z.input<typeof c.sheinStatusInputSchema>,signal?:AbortSignal){
 const command=c.sheinStatusInputSchema.parse(input),value=await send(base+"/shein-publication/status",scope,c.sheinPublicationStatusSchema,signal,{method:"POST",command});
 if(!c.matchesSheinResponse("shein-status",value,JSON.stringify(command)))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
}
export async function prepareSheinShelf(scope:SupplyScope,input:c.SheinShelfInput,signal?:AbortSignal){
 const command=c.sheinShelfInputSchema.parse(input),key=crypto.randomUUID(),value=await send(base+"/shein-publication/prepare",scope,c.sheinShelfConfirmationSchema,signal,{method:"POST",command,key});
 if(!c.matchesSheinResponse("shein-shelf-prepare",value,JSON.stringify({...command,key})))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
}
export async function supplyCommand(intent:SupplyIntent,signal?:AbortSignal){
 if(requiresDraftPurpose(intent))throw new SupplyAPIError("INVALID_REQUEST",400);
 if(intent.draftKind==="local" && intent.route!=="save-target")throw new SupplyAPIError("INVALID_REQUEST",400);

 if(intent.route==="create-color-split"){const value=await send(`${base}/shein-color-splits`,intent,c.colorSplitReceiptSchema,signal,{method:"POST",command:c.colorSplitPlanSchema.parse(intent.command),key:intent.key,mutates:true});return commandResult(value,intent,true);}
 if(intent.route==="cancel-upload-plan"){const input=plans.uploadPlanCancelIntentSchema.parse(intent.command);const value=await send(`${base}/upload-plans/${input.planId}/cancel`,intent,plans.uploadPlanSchema,signal,{method:"POST",command:{expectedRevision:input.expectedRevision},mutates:true});return commandResult(value,intent,true);}

 if(intent.route==="create-upload-plan"||intent.route==="continue-upload-plan"){
  const input=supplyIntentRequestSchema(intent.route)!.parse(intent.command);
  const suffix=intent.route==="create-upload-plan"?"upload-plans":`upload-plans/${plans.uploadPlanContinueIntentSchema.parse(input).planId}/continue`;
  const command=intent.route==="create-upload-plan"?input:plans.uploadPlanContinueSchema.parse(Object.fromEntries(Object.entries(input).filter(([k])=>k!=="planId")));
  const value=await send(`${draftBase(intent)}/${suffix}`,intent,c.supplyResponseSchema(intent.route),signal,{method:"POST",command,key:collectionID.parse(intent.key),mutates:true});return commandResult(value,intent,true);
 }
 if(intent.route==="shein-shelf-confirm"){const input=c.sheinShelfConfirmInputSchema.parse(intent.command),value=await send(base+"/shein-publication/confirm",intent,c.sheinShelfActionSchema,signal,{method:"POST",command:input,key:intent.key,mutates:true});if(!c.matchesSheinResponse(intent.route,value,JSON.stringify({...input,key:intent.key})))throw new SupplyAPIError("OUTCOME_UNKNOWN",503);return value;}
 if(intent.route==="resolve-upload"){
  const input=c.resolveUploadSchema.parse(intent.command);
  const result=await send(`${base}/uploads/resolve`,intent,c.uploadResolutionSchema,signal,{method:"POST",command:input,mutates:true});
  if(result.recordId!==input.recordId||result.attemptId!==input.attemptId||result.status==="succeeded"&&result.product?.spu_name!==input.spu)throw new SupplyAPIError("OUTCOME_UNKNOWN",503);return result;
 }
	if(intent.route==="review-decision"||intent.route==="review-apply")return supplyReviewCommand(intent,signal);
 const schema=c.supplyRequestSchema(intent.route);if(!schema)throw new SupplyAPIError("INVALID_REQUEST",400);
 const suffix=intent.route==="save-completion-draft"?"completion-drafts":intent.route==="transfer"?"transfer":intent.route==="save-target"?"targets":intent.route==="approve"?"images/approve":"operations";
 const value=await send(`${draftBase(intent)}/${suffix}`,intent,c.supplyResponseSchema(intent.route),signal,{method:"POST",command:schema.parse(intent.command),key:collectionID.parse(intent.key),mutates:true});
 return commandResult(value,intent,true);
}
export async function readSupplyCommand(intent:SupplyIntent,signal?:AbortSignal){
 if(requiresDraftPurpose(intent))throw new SupplyAPIError("INVALID_REQUEST",400);
 if(intent.draftKind==="local" && intent.route!=="save-target")throw new SupplyAPIError("INVALID_REQUEST",400);

 if(intent.route==="create-color-split")return commandResult(await send(`${base}/shein-color-split-commands/${collectionID.parse(intent.key)}`,intent,c.colorSplitReceiptSchema,signal),intent,false);
 const key=collectionID.parse(intent.key);
 if(intent.route==="cancel-upload-plan"){const input=plans.uploadPlanCancelIntentSchema.parse(intent.command);return commandResult(await readUploadPlan(intent,input.planId,signal),intent,false);}
 if(intent.route==="create-upload-plan"||intent.route==="continue-upload-plan"){
  const suffix=intent.route==="create-upload-plan"?`upload-plans/by-key/${key}`:`upload-plans/${plans.uploadPlanContinueIntentSchema.parse(intent.command).planId}/commands/${key}`;
  const value=await send(`${base}/${suffix}`,intent,intent.route==="create-upload-plan"?plans.uploadPlanReceiptSchema:plans.uploadPlanAdvanceSchema,signal);return commandResult(value,intent,false);
 }
 if(intent.route==="shein-shelf-confirm"){const input={...c.sheinShelfConfirmInputSchema.parse(intent.command),key},value=await send(base+"/shein-publication/result",intent,c.sheinShelfActionSchema,signal,{method:"POST",command:input});if(!c.matchesSheinResponse("shein-shelf-result",value,JSON.stringify(input)))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;}
 // Approval is a safely repeatable local fact commit. Replaying the exact full
 // set with the same key reads its immutable receipt without a platform send.
 if(intent.route==="approve"||intent.route==="resolve-upload"||intent.route==="review-decision"||intent.route==="review-apply")return supplyCommand(intent,signal);
 const suffix=intent.route==="save-completion-draft"?`completion-drafts/commands/${key}`:intent.route==="transfer"?`transfers/by-key/${key}`:intent.route==="save-target"?`target-commands/${key}`:`operations/by-key/${key}`;
 const route=intent.route==="save-completion-draft"?"completion-command":intent.route==="transfer"?"transfer-read":intent.route==="save-target"?"target-command":"operation-key";
 const value=await send(`${draftBase(intent)}/${suffix}`,intent,c.supplyResponseSchema(route),signal);
 return commandResult(value,intent,false);
}
export const readSupplyOperation=async(scope:SupplyScope,id:string,signal?:AbortSignal)=>{
 const value=await send(`${base}/operations/${collectionID.parse(id)}`,scope,c.operationSchema,signal);if(value.id!==id)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;
};
export const listSupplyOperationItems=(scope:SupplyScope,id:string,q:Query={},signal?:AbortSignal)=>send(`${base}/operations/${collectionID.parse(id)}/items${query(q)}`,scope,c.operationItemPageSchema,signal);
export const controlSupplyOperation=async(scope:SupplyScope,id:string,action:"ensure"|"cancel",signal?:AbortSignal)=>{
 const value=await send(`${base}/operations/${collectionID.parse(id)}/${action}`,scope,c.operationSchema,signal,{method:"POST",mutates:true});if(value.id!==id)throw new SupplyAPIError("OUTCOME_UNKNOWN",503);return value;
};
async function send<T extends z.ZodType>(path:string,scope:SupplyScope,schema:T,signal?:AbortSignal,input?:{method:"POST";command?:unknown;key?:string;mutates?:boolean}):Promise<z.output<T>>{
 const bounded=/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/;
 if(!bounded.test(scope.userId)||!bounded.test(scope.organizationId))throw new SupplyAPIError("INVALID_REQUEST",400);
 const controller=new AbortController();const abort=()=>controller.abort();signal?.addEventListener("abort",abort,{once:true});if(signal?.aborted)abort();
 const budget=path===base+"/shopify-draft-media-preview"?73_000:path.includes("/amazon-listings/")?108_000:path.includes("/shein-publication/")?32_000:27_000;
 const timeout=setTimeout(abort,budget);const unavailable=()=>new SupplyAPIError(input?.mutates?"OUTCOME_UNKNOWN":"DEPENDENCY_UNAVAILABLE",input?.mutates?503:502);
 try{
  const headers=new Headers({Accept:"application/json","X-Expected-Organization-ID":scope.organizationId,"X-Expected-User-ID":scope.userId});
  if(input?.command!==undefined)headers.set("Content-Type","application/json");if(input?.key)headers.set("Idempotency-Key",input.key);
  const response=await fetch(path,{method:input?.method??"GET",body:input?.command!==undefined?JSON.stringify(input.command):undefined,headers,credentials:"same-origin",cache:"no-store",redirect:"error",signal:controller.signal});
  const payload=await readBoundedStrictJSON(response,c.SUPPLY_MAX_BYTES,controller.signal);
  if(!response.ok){const error=z.object({code:z.string().regex(/^[A-Z][A-Z0-9_]{0,79}$/)}).safeParse(payload);if(error.success)throw new SupplyAPIError(error.data.code,response.status);throw unavailable()}
  const value=schema.safeParse(payload);if(response.status!==200 || !value.success)throw unavailable();return value.data;
 }catch(error){if(error instanceof SupplyAPIError)throw error;throw unavailable()}finally{clearTimeout(timeout);signal?.removeEventListener("abort",abort)}
}

export async function amazonReview(scope:SupplyScope, input:z.input<typeof amazonReviewInputSchema>, key:string, signal?:AbortSignal){
 const command=amazonReviewInputSchema.parse(input);
 const value=await send(`${base}/amazon-listings/review`,scope,amazonReviewSchema,signal,{method:"POST",command,key,mutates:true});
 if(!matchesAmazonListingResponse("amazon-review",value,JSON.stringify(command)))throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
 return value;
}

export async function amazonConfirm(scope:SupplyScope, input:z.input<typeof amazonConfirmSchema>, key:string, signal?:AbortSignal){
 const command=amazonConfirmSchema.parse(input);
 const value=await send(`${base}/amazon-listings/confirm`,scope,amazonListingResultSchema,signal,{method:"POST",command,key,mutates:true});
 if(value.recordId!==command.recordId)throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
 return value;
}

export async function readAmazonReview(scope:SupplyScope, sourceId:string, storeId:string, signal?:AbortSignal){
 const command=amazonListingInputSchema.parse({sourceId,storeId});
 const value=await send(`${base}/amazon-listings/details`,scope,amazonReviewSchema,signal,{method:"POST",command});
 if(!matchesAmazonListingResponse("amazon-details",value,JSON.stringify(command)))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return value;
}

export async function readAmazonListing(scope:SupplyScope, sourceId:string, storeId:string, refresh:boolean, signal?:AbortSignal){
 const command=amazonListingInputSchema.parse({sourceId,storeId});
 const value=await send(`${base}/amazon-listings/${refresh?"check":"result"}`,scope,amazonListingResultSchema,signal,{method:"POST",command});
 if(value.sourceId!==sourceId||value.storeId!==storeId)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return value;
}

function commandResult(value:unknown,intent:SupplyIntent,mutates:boolean){
 let valid=false;
 if(intent.route==="create-color-split")valid=c.matchesColorSplitReceipt(value,intent.command);
 if(intent.route==="cancel-upload-plan"){const input=plans.uploadPlanCancelIntentSchema.parse(intent.command),plan=plans.uploadPlanSchema.parse(value);valid=plan.id===input.planId&&plan.cancelled&&plan.revision>=input.expectedRevision;}
 if(intent.route==="create-upload-plan"){const input=plans.uploadPlanInputSchema.parse(intent.command),output=plans.uploadPlanReceiptSchema.parse(value).plan.input;const canonical=(v:plans.UploadPlanInput)=>JSON.stringify({...v,sourceIds:[...(v.sourceIds??[])].sort()});valid=canonical(input)===canonical(output);}
 if(intent.route==="continue-upload-plan")valid=plans.uploadPlanAdvanceSchema.parse(value).planId===plans.uploadPlanContinueIntentSchema.parse(intent.command).planId;
 if(intent.route==="save-completion-draft"){
  const input=c.completionInputSchema.parse(intent.command),record=c.completionReceiptSchema.parse(value).record;
  valid=record.source.id===input.sourceId&&record.revision===input.expectedRevision+1&&completionContentEqual(record.content,input.content);
 }
 if(intent.route==="approve")valid=c.imageApprovalReceiptSchema.parse(value).action_id===intent.key;
 if(intent.route==="transfer"){
  const input=c.transferInputSchema.parse(intent.command),result=c.transferReceiptSchema.parse(value);
  valid=result.preparation.sourceBatchId===input.batchId&&result.preparation.sourceRevision===input.expectedRevision&&(!input.itemIds?.length||result.preparation.count===input.itemIds.length);
 }
 if(intent.route==="save-target"){
  const input=c.targetInputSchema.parse(intent.command),result=c.targetReceiptSchema.parse(value).record;
  valid=result.source.id===input.sourceId&&result.merchant.store_id===input.storeId&&result.input.expectedRevision===input.expectedRevision&&result.effectiveVersion===input.effectiveVersion&&(result.applyReceiptId??"")===(input.applyReceiptId??"");
  if("localTrial" in input&&input.localTrial)valid=valid&&!!result.localTrial&&result.revision===input.expectedRevision+1&&JSON.stringify(c.targetInputSchema.parse(result.input))===JSON.stringify(input);
  if("colorPartition" in input&&input.colorPartition)valid=valid&&result.targetId===input.targetId&&result.revision===input.expectedRevision+1&&JSON.stringify(c.targetInputSchema.parse(result.input))===JSON.stringify(input);
  if("sheinSalesMapping" in input&&input.sheinSalesMapping)valid=valid&&result.targetId===input.sheinSalesMapping.targetId&&result.revision===input.expectedRevision+1&&JSON.stringify(c.targetInputSchema.parse(result.input))===JSON.stringify(input);
  if("sheinImport" in input&&input.sheinImport)valid=valid&&result.targetId===input.sheinImport.targetId&&result.revision===input.expectedRevision+1&&JSON.stringify(c.targetInputSchema.parse(result.input))===JSON.stringify(input);
 }
 if(intent.route==="create-operation"){
  const input=c.operationInputSchema.parse(intent.command),receipt=c.operationReceiptSchema.safeParse(value);
  const output=(receipt.success?receipt.data.operation:c.operationSchema.parse(value)).input;
  const canonical=(v:z.infer<typeof c.operationInputSchema>)=>JSON.stringify([v.preparationId,v.expectedRevision,v.action,v.storeId,[...(v.sourceIds??[])].sort(),v.categoryId??0,v.titleTemplateId??"",v.titleTemplateRevision??"",v.titleQuoteHash??"",v.imageTemplateId??""]);
  valid=canonical(input)===canonical(output);
 }
 if(!valid)throw new SupplyAPIError(mutates?"OUTCOME_UNKNOWN":"DEPENDENCY_UNAVAILABLE",mutates?503:502);
 return value;
}

export const readSupplyOptimizationOptions=(scope:SupplyScope,q:Query={},signal?:AbortSignal)=>send(`${base}/optimization-options${query(q)}`,scope,c.optimizationOptionsSchema,signal);

export async function readSupplyUploadAttempt(scope:SupplyScope,record:string,attempt:string,signal?:AbortSignal){const v=await send(`${base}/uploads/${collectionID.parse(record)}/${collectionID.parse(attempt)}`,scope,c.uploadAttemptSchema,signal);if(v.recordId!==record||v.attemptId!==attempt)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return v;}

export async function readSourceProductInputs(scope:SupplyScope,source:c.SupplySourceDetail,signal?:AbortSignal){
 const value=await send(`${base}/sources/${collectionID.parse(source.source.id)}/product-inputs`,scope,sourceProductInputsSchema,signal);
 const original=source.source.source;
 if(value.sourceId!==source.source.id||value.inputs.product_key!==original.productKey||value.inputs.product_version!==original.version||value.inputs.publication_id!==original.publicationId)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return value;
}

export const listUploadPlans=(scope:SupplyScope,q:Pick<Query,"limit"|"after">={},signal?:AbortSignal)=>send(`${base}/upload-plans${query(q)}`,scope,plans.uploadPlanPageSchema,signal);
export async function readUploadPlan(scope:SupplyScope,id:string,signal?:AbortSignal){const v=await send(`${base}/upload-plans/${collectionID.parse(id)}`,scope,plans.uploadPlanSchema,signal);if(v.id!==id)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return v;}
export async function previewUploadPlan(scope:SupplyScope,id:string,input:z.input<typeof plans.uploadPlanSelectionSchema>,signal?:AbortSignal){const v=await send(`${base}/upload-plans/${collectionID.parse(id)}/preview`,scope,plans.uploadPlanPreviewSchema,signal,{method:"POST",command:plans.uploadPlanSelectionSchema.parse(input)});if(v.plan.id!==id)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return v;}

export async function previewColorSplit(scope:SupplyScope,request:z.input<typeof c.colorSplitRequestSchema>,signal?:AbortSignal){const command=c.colorSplitRequestSchema.parse(request),value=await send(base+"/shein-color-split-preview",scope,c.colorSplitPlanSchema,signal,{method:"POST",command});if(JSON.stringify(value.request)!==JSON.stringify(command))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;}

export async function listColorSplitFamilies(scope:SupplyScope,source:string,store:string,signal?:AbortSignal){const value=await send(`${base}/sources/${collectionID.parse(source)}/stores/${collectionID.parse(store)}/color-splits`,scope,z.object({items:z.array(c.colorSplitReceiptSchema).max(40)}).strict(),signal);if(value.items.some(f=>f.records.some(r=>r.source.id!==source||r.input.storeId!==store)))throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);return value;}
export function readShopifyDelivery(scope:SupplyScope,input:z.input<typeof deliveryQuery>,signal?:AbortSignal,messagePath?:string){
 if(messagePath)return requestAIWorkbench({route:"message-listing-delivery",method:"POST",scope,signal,path:messagePath+"/delivery-check",body:deliveryQuery.parse(input)});
 return send(base+"/shopify-channel/delivery",scope,deliveryView,signal,{method:"POST",command:deliveryQuery.parse(input)});
}
export function previewShopifyChannel(scope:SupplyScope,input:z.input<typeof shopifyPreviewRequest>,signal?:AbortSignal) {
 return send(base+"/shopify-channel/preview",scope,shopifyChannelPreview,signal,{method:"POST",command:shopifyPreviewRequest.parse(input)});
}

export function confirmShopifyChannel(scope:SupplyScope,input:z.input<typeof shopifyChannelConfirmation>,key:string,signal?:AbortSignal) {
 return send(base+"/shopify-channel/confirm",scope,shopifyChannelResult,signal,{
  method:"POST",command:shopifyChannelConfirmation.parse(input),key:collectionID.parse(key),mutates:true,
 });
}

export function readShopifyChannel(scope:SupplyScope,input:z.input<typeof shopifyChannelQuery>,signal?:AbortSignal) {
 return send(base+"/shopify-channel/result",scope,shopifyChannelResult,signal,{method:"POST",command:shopifyChannelQuery.parse(input)});
}


export async function readWalmartRuleCatalog(scope:SupplyScope,item:string,store:string,signal?:AbortSignal){
 const out=await send(walmartReviewPath(item,store)+"/rule-catalog",scope,walmartRuleCatalog,signal);
 if(out.itemId!==item||out.storeId!==store)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return out;
}
export async function captureWalmartRule(scope:SupplyScope,item:string,store:string,inb:WalmartRuleCaptureInput,key:string,signal?:AbortSignal){
 const command=walmartRuleCaptureInput.parse(inb);
 const out=await send(walmartReviewPath(item,store)+"/rule-evidence",scope,walmartRuleCaptureState,signal,{method:"POST",command,key:collectionID.parse(key),mutates:true});
 if(out.itemId!==item||out.storeId!==store||out.commandKey!==key||out.draftId!==command.draftId||out.revision!==command.expectedRevision||
    out.productType!==command.productType||(out.rule&&out.rule.version!==command.version))throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
 return out;
}
export async function readWalmartRuleCommand(scope:SupplyScope,item:string,store:string,key:string,signal?:AbortSignal){
 const out=await send(walmartReviewPath(item,store)+"/rule-evidence/commands/"+collectionID.parse(key),scope,walmartRuleCaptureState,signal);
 if(out.itemId!==item||out.storeId!==store||out.commandKey!==key)throw new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502);
 return out;
}
