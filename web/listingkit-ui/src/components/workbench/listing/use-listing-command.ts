"use client";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { uploadPlanContinueIntentSchema,type UploadPlanPreview } from "@/lib/contracts/upload-plan";
import { operationInputSchema } from "@/lib/contracts/supply-chain";
import { previewUploadPlan,requiresDraftPurpose,SupplyAPIError, supplyCommand, readSupplyCommand, type SupplyScope, type SupplyIntent } from "@/lib/api/supply-chain";
import { supplyReviewApplyCommandSchema, supplyReviewDecisionCommandSchema, type readSupplyReview } from "@/lib/api/supply-review-command";
import type {ProductTitleProposal} from "@/lib/api/product-title-review";
import {canRepeatReviewAction} from "../task-center/content-review-presentation";
import { parseSupplyIntent } from "@/lib/api/supply-intent";

export function useListingCommand(scope:SupplyScope,onSaved:(result:unknown,intent:SupplyIntent)=>void,onUploadedOriginalsChanged?:(intent:SupplyIntent)=>void){
 const context=useWorkbenchContext();
 const pending=context.pendingSupplyIntent;
 const [busy,setBusy]=useState(false);const [error,setError]=useState<string|null>(null);
 const alive=useRef(true);const active=useRef(false);const abort=useRef<AbortController|null>(null);
 const saved=useRef(onSaved);
 const originalsChanged=useRef(onUploadedOriginalsChanged);
 useEffect(()=>{saved.current=onSaved;originalsChanged.current=onUploadedOriginalsChanged},[onSaved,onUploadedOriginalsChanged]);
 const pendingSource=pending?.draftSourceId??(pending?.command as {sourceId?:string;request?:{sourceId?:string}}|undefined)?.sourceId??(pending?.command as {request?:{sourceId?:string}}|undefined)?.request?.sourceId;
 const unresolvedPurpose=!!pending&&requiresDraftPurpose(pending);
 const purposeMismatch=unresolvedPurpose?scope.draftKind!=="local"||!scope.draftSourceId:(pending?.draftKind??"official")!==(scope.draftKind??"official");
 const foreign=!!pending && (pending.userId!==scope.userId||pending.organizationId!==scope.organizationId||purposeMismatch||!!scope.draftSourceId&&pendingSource!==scope.draftSourceId);
 const decision=pending?.route==="review-decision"?supplyReviewDecisionCommandSchema.parse(pending.command):undefined;
 const review=decision??(pending?.route==="review-apply"?supplyReviewApplyCommandSchema.parse(pending.command):undefined);
 const reviewAction=decision?.input.action??(review?"apply" as const:undefined);
 const available=!context.isSwitching&&!context.isLoading&&!context.error&&!context.blockingError&&!context.selectionRequired&&context.supplyIntentReady;
 const manage=context.permissions.includes("workbench.supply.manage");
 const submit=context.permissions.includes("workbench.listing.submit");
 const read=context.permissions.includes("workbench.supply.read");
 const recoveryScope=JSON.stringify([scope.userId,scope.organizationId,context.effectiveMemberId,context.permissions,foreign,available]);
 const latest=useRef({scope:recoveryScope,pending});
 useLayoutEffect(()=>{
  if(latest.current.pending && (latest.current.pending!==pending||latest.current.scope!==recoveryScope))abort.current?.abort();
  latest.current={scope:recoveryScope,pending};
 },[pending,recoveryScope]);
 const [missing,setMissing]=useState<{scope:string;intent:SupplyIntent;proposal?:ProductTitleProposal;plan?:UploadPlanPreview}>();
 const sameRequest=missing && missing.scope===recoveryScope && missing.intent===pending;
 if(missing&&!sameRequest)setMissing(undefined);
 const repeatOnly=pending?.route==="approve"||pending?.route==="resolve-upload";
 // Direct continuations are managed actions, including the source-materials dialog.
 // Only the receipt lookups require the separate supply read grant.
 const visible=available&&!foreign&&(read||repeatOnly&&manage);
 const recoveryAllowed=visible&&(!repeatOnly||manage);
 const plan=sameRequest?missing.plan:undefined;
 const retryAllowed=pending?.route==="shein-shelf-confirm"?submit:manage&&(
  pending?.route==="continue-upload-plan"?!!plan&&(!plan.counts.upload||submit):
  pending?.route==="create-operation"?submit||operationInputSchema.parse(pending.command).action!=="upload":
  pending?.route!=="cancel-upload-plan");
 const retryReview=!!(reviewAction && missing?.proposal && canRepeatReviewAction(missing.proposal,reviewAction,context.permissions,scope.userId));
 useEffect(()=>{alive.current=true;return()=>{alive.current=false;abort.current?.abort()}},[]);
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!active.current),[context]);
 async function dispatch(intent:SupplyIntent,verify:boolean){
  if(foreign||!alive.current||active.current||intent.userId!==scope.userId||intent.organizationId!==scope.organizationId)return;
  if(requiresDraftPurpose(intent)&&!verify)return;
  if(pending&&(!recoveryAllowed||latest.current.pending!==intent||latest.current.scope!==recoveryScope))return;
  setMissing(undefined);
  if(!pending&&!context.setPendingSupplyIntent(intent)){setError("BROWSER_STORAGE_UNAVAILABLE");return}
  setBusy(true);setError(null);active.current=true;
  const controller=new AbortController();abort.current=controller;
  try{
   // Keep the stored envelope/key/input intact. This request-only purpose is
   // selected by the user; an unresolved command is never automatically sent.
   const readIntent=requiresDraftPurpose(intent)?{...intent,draftKind:scope.draftKind}:intent;
   const verifyingReview=verify && !!review;
   let result=await(verify&&!repeatOnly?readSupplyCommand(readIntent,controller.signal):supplyCommand(intent,controller.signal));
   if(!alive.current||controller.signal.aborted)return;
   if(verifyingReview){
    const {found,proposal}=result as Awaited<ReturnType<typeof readSupplyReview>>;
    if(!found){
     if(proposal.revision===review.input.expected_revision && proposal.state!=="applied" && proposal.state!=="rejected"){
      setMissing({scope:recoveryScope,intent,proposal});
      setError("REVIEW_MISSING");
      return;
     }
     // A subsequent revision closes the old decision without reporting a successful write.
     if(!context.setPendingSupplyIntent(null)){setError("BROWSER_STORAGE_UNAVAILABLE");return}
     setError("REVIEW_ADVANCED");
     return;
    }
    result=proposal;
   }
   if(!context.setPendingSupplyIntent(null)){setError("BROWSER_STORAGE_UNAVAILABLE");return}
   saved.current(result,intent);
   return result;
  }catch(failure){
   if(!alive.current||controller.signal.aborted)return;
   const code=failure instanceof SupplyAPIError?failure.code:"OUTCOME_UNKNOWN";
   // A missing command receipt is different from a missing resource or a failed lookup.
   if(verify&&!repeatOnly&&!review&&failure instanceof SupplyAPIError&&failure.status===404&&code==="NOT_FOUND"
    &&intent.route!=="cancel-upload-plan"&&!intent.lookupOnly&&!requiresDraftPurpose(intent)){
    if(intent.route==="continue-upload-plan"&&manage){
     const input=uploadPlanContinueIntentSchema.parse(intent.command);
     let preview:UploadPlanPreview;
     try{
      preview=await previewUploadPlan(scope,input.planId,{expectedRevision:input.expectedRevision,sourceIds:input.sourceIds},controller.signal);
     }catch{
      if(alive.current&&!controller.signal.aborted)setError("PLAN_RECHECK_FAILED");
      return;
     }
     if(!alive.current||controller.signal.aborted)return;
     if(preview.plan.id!==input.planId||preview.plan.revision!==input.expectedRevision||preview.plan.cancelled||
        preview.hash!==input.previewHash||preview.actionable===0||
        input.initialInventoryHash!==preview.items[0]?.facts.shopifyConfirmation?.initialInventoryHash){
      setError("PLAN_CHANGED");return;
     }
     setMissing({scope:recoveryScope,intent,plan:preview});
    }else if(retryAllowed)setMissing({scope:recoveryScope,intent});
   }
   const adoptionEnded=failure instanceof SupplyAPIError&&failure.status===409&&code==="UPLOADED_ORIGINALS_CHANGED"&&
    intent.route==="approve"&&(intent.command as {uploadedOriginals?:true}).uploadedOriginals===true;
   if(adoptionEnded){
    if(!context.setPendingSupplyIntent(null)){setError("BROWSER_STORAGE_UNAVAILABLE");return}
    originalsChanged.current?.(intent);
   }else if(!verify && failure instanceof SupplyAPIError && failure.status>=400 && failure.status<500 && code!=="OUTCOME_UNKNOWN" &&
    (!pending||failure.status===409&&code==="REVISION_CONFLICT")){
    context.setPendingSupplyIntent(null);
   }
   setError(code);
  }finally{active.current=false;if(abort.current===controller)abort.current=null;if(alive.current)setBusy(false)}
 }
 function execute(route:SupplyIntent["route"],command:unknown,preparedKey?:string,lookupOnly?:true){
  if(pending||active.current||!context.supplyIntentReady)return;
  const intent=parseSupplyIntent(JSON.stringify({...scope,key:preparedKey??crypto.randomUUID(),route,command,lookupOnly}));
  if(!intent){setError("INVALID_REQUEST");return}return dispatch(intent,false);
 }
 const canRetry=!!sameRequest&&!!pending&&recoveryAllowed&&!foreign&&!pending.lookupOnly&&!requiresDraftPurpose(pending)&&!repeatOnly&&
  (review?retryReview:retryAllowed&&error==="NOT_FOUND");
 const edit=canRetry&&decision?.input.action==="edit"?decision.input:undefined;
 return {execute,pending,busy,error,foreign,ready:context.supplyIntentReady,edit,review,reviewAction,canRetry,recoveryAllowed,visible,plan,
  verify:()=>{if(pending)void dispatch(pending,true)},
  retry:()=>{if(pending&&canRetry)void dispatch(pending,false)}};
}
export type ListingCommandState=Pick<ReturnType<typeof useListingCommand>,"execute"|"pending"|"busy"|"error"|"foreign"|"ready"|"verify"|"retry">;
