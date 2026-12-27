"use client";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { requiresDraftPurpose,SupplyAPIError, supplyCommand, readSupplyCommand, type SupplyScope, type SupplyIntent } from "@/lib/api/supply-chain";
import { supplyReviewApplyCommandSchema, supplyReviewDecisionCommandSchema, type readSupplyReview } from "@/lib/api/supply-review-command";
import type {ProductTitleProposal} from "@/lib/api/product-title-review";
import {canRepeatReviewAction} from "../task-center/content-review-presentation";
import { loadSupplyIntent, parseSupplyIntent } from "@/lib/api/supply-intent";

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
 const recoveryScope=JSON.stringify([scope.userId,scope.organizationId,context.effectiveMemberId,context.permissions,foreign,context.isSwitching]);
 const latest=useRef({scope:recoveryScope,pending});
 useLayoutEffect(()=>{
  if(latest.current.pending && (latest.current.pending!==pending||latest.current.scope!==recoveryScope))abort.current?.abort();
  latest.current={scope:recoveryScope,pending};
 },[pending,recoveryScope]);
 const [missing,setMissing]=useState<{scope:string;intent:SupplyIntent;proposal?:ProductTitleProposal}>();
 const sameRequest=missing && missing.scope===recoveryScope && missing.intent===pending;
 if(missing&&!sameRequest)setMissing(undefined);
 const repeatOnly=pending?.route==="approve"||pending?.route==="resolve-upload";
 const recoveryAllowed=!context.isSwitching && (repeatOnly?context.permissions.includes("workbench.supply.manage"):
  !review||context.permissions.includes("workbench.supply.read"));
 const retryReview=!!(reviewAction && missing?.proposal && canRepeatReviewAction(missing.proposal,reviewAction,context.permissions,scope.userId));
 useEffect(()=>{alive.current=true;return()=>{alive.current=false;abort.current?.abort()}},[]);
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!active.current),[context]);
 async function dispatch(intent:SupplyIntent,verify:boolean){
  if(foreign||!alive.current||active.current||intent.userId!==scope.userId||intent.organizationId!==scope.organizationId)return;
  if(requiresDraftPurpose(intent)&&!verify)return;
  if(latest.current.scope!==recoveryScope||latest.current.pending!==pending||pending&&(!recoveryAllowed||pending!==intent))return;
  setMissing(undefined);
  if(!context.setPendingSupplyIntent(intent,pending)){
   setError(loadSupplyIntent()?"PENDING_CHANGED":"BROWSER_STORAGE_UNAVAILABLE");return;
  }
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
     if(!context.setPendingSupplyIntent(null,intent)){setError("BROWSER_STORAGE_UNAVAILABLE");return}
     setError("REVIEW_ADVANCED");
     return;
    }
    result=proposal;
   }
   if(!context.setPendingSupplyIntent(null,intent)){setError("BROWSER_STORAGE_UNAVAILABLE");return}
   saved.current(result,intent);
   return result;
  }catch(failure){
   if(!alive.current||controller.signal.aborted)return;
   const code=failure instanceof SupplyAPIError?failure.code:"OUTCOME_UNKNOWN";
   if(verify&&!repeatOnly&&!review&&code==="NOT_FOUND")setMissing({scope:recoveryScope,intent});
   const adoptionEnded=failure instanceof SupplyAPIError&&failure.status===409&&code==="UPLOADED_ORIGINALS_CHANGED"&&
    intent.route==="approve"&&(intent.command as {uploadedOriginals?:true}).uploadedOriginals===true;
   if(adoptionEnded){
    if(!context.setPendingSupplyIntent(null,intent)){setError("BROWSER_STORAGE_UNAVAILABLE");return}
    originalsChanged.current?.(intent);
   }else if(!verify && failure instanceof SupplyAPIError && failure.status>=400 && failure.status<500 && code!=="OUTCOME_UNKNOWN"){
    context.setPendingSupplyIntent(null,intent);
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
  (review?retryReview:error==="NOT_FOUND");
 return {execute,pending,busy,error,foreign,ready:context.supplyIntentReady,review,reviewAction,canRetry,recoveryAllowed,
  verify:()=>{if(pending)void dispatch(pending,true)},
  retry:()=>{if(pending&&canRetry)void dispatch(pending,false)}};
}
export type ListingCommandState=Pick<ReturnType<typeof useListingCommand>,"execute"|"pending"|"busy"|"error"|"foreign"|"ready"|"verify"|"retry">;
