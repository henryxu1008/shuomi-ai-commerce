"use client";

import {useLayoutEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {previewUploadPlan,readSupplyPublication,type SupplyScope} from "@/lib/api/supply-chain";
import {shopifyTargetInputSchema,type ShopifySupplyTarget,type SupplyPublication,type SupplySourceDetail} from "@/lib/contracts/supply-chain";
import type {UploadPlanPreview} from "@/lib/contracts/upload-plan";
import {ShopifyDraftEditor} from "../listing/shopify-draft";
import type {ListingCommandState} from "../listing/use-listing-command";

type DraftContext={
  scope:SupplyScope;
  source:SupplySourceDetail;
  target:ShopifySupplyTarget;
  publication:SupplyPublication;
  planId:string;
};

// Only the independent Chat plan can reopen its unsubmitted target.
// Absence of a receipt alone does not rule out an operation in progress.
export function editableDraft({scope,source,target,publication,planId}:DraftContext,view:UploadPlanPreview){
  const {plan,items}=view;
  const {input}=plan;
  const entry=items[0];
  const {id,preparationId,collectionItemId,source:original}=source.source;
  const storeId=target.merchant.store_id;
  if(!entry||entry.step!=="upload"||plan.id!==planId||plan.cancelled||plan.count!==1||
    view.count!==1||items.length!==1||view.actionable!==1||view.counts.upload!==1||
    input.storeId!==storeId||input.preparationId!==preparationId||input.publicationMode!=="platform_draft"||
    input.sourceIds?.length!==1||input.sourceIds[0]!==id||input.titleTemplateId)return false;
  if(publication.sourceId!==id||publication.storeId!==storeId||publication.receiptId||publication.recordId||
    publication.shopify||publication.shopifyAttemptId||
    (publication.shopifyAttemptStatus!==undefined&&publication.shopifyAttemptStatus!=="not_started"))return false;
  const {item,facts}=entry;
  return !source.contentChanged && original.kind==="own" && target.merchant.organization_id===scope.organizationId &&
    target.merchant.platform==="shopify" && target.source.id===id && target.source.preparationId===preparationId &&
    target.source.collectionItemId===collectionItemId && target.source.source.productKey===original.productKey &&
    target.source.source.publicationId===original.publicationId && target.source.source.version===original.version &&
    target.input.sourceId===id && target.input.storeId===storeId && target.input.effectiveVersion===target.effectiveVersion &&
    target.effectiveVersion===(source.adopted?.version??original.version) && target.applyReceiptId===source.adopted?.applyReceiptId &&
    item.sourceId===id && item.sourceVersion===original.version && !item.uploadOperationId && !item.optimizeOperationId && !item.adaptOperationId &&
    facts.hasTarget && facts.ready && facts.publicationMode==="platform_draft" && !!facts.shopifyConfirmation &&
    facts.target.sourceId===id && facts.target.recordId===target.id && facts.target.revision===target.revision &&
    !facts.uploadConfirmed && !facts.uploadStatus && !facts.existingPublicationRecordId && !facts.publicationOutcome && !facts.uploadResultOutcome;
}

type Props=DraftContext & {
  view:UploadPlanPreview;storeName:string;blocked:boolean;command:ListingCommandState;
  onClose:(stale:boolean)=>void;
};

export function ChatShopifyDraftEdit(props:Props){
  const {scope,source,target,planId,view,storeName,blocked,command,onClose}=props;
  const storeId=target.merchant.store_id;
  const active=useRef<AbortController|null>(null);
  const [checking,setChecking]=useState(false);
  useLayoutEffect(()=>()=>active.current?.abort(),[scope,planId,view,source,target,blocked]);
  async function save(route:string,body:unknown){
    if(blocked||active.current||route!=="save-target")return;
    const input=shopifyTargetInputSchema.safeParse(body);
    if(!input.success||input.data.expectedRevision!==target.revision||input.data.sourceId!==source.source.id||
      input.data.storeId!==storeId||input.data.effectiveVersion!==target.effectiveVersion||
      input.data.applyReceiptId!==target.applyReceiptId){onClose(true);return}
    const controller=new AbortController();
    const {signal}=controller;
    active.current=controller;
    setChecking(true);
    try{
      const [current,publication]=await Promise.all([
        previewUploadPlan(scope,planId,{expectedRevision:view.plan.revision},signal),
        readSupplyPublication(scope,source.source.id,storeId,signal),
      ]);
      if(signal.aborted)return;
      if(current.hash!==view.hash||current.plan.revision!==view.plan.revision||!editableDraft({...props,publication},current)){
        onClose(true);
        return;
      }
      // Preserve the existing command, revision check and unknown-result recovery.
      return command.execute("save-target",input.data);
    }catch{
      if(!signal.aborted)onClose(true);
    }finally{
      active.current=null;
      setChecking(false);
    }
  }
  return <section className="min-w-0 space-y-2" aria-label="修改刊登资料">
    <Button variant="outline" disabled={blocked||checking} onClick={()=>onClose(false)}>放弃修改</Button>
    <ShopifyDraftEditor scope={scope} source={source} storeId={storeId} storeName={storeName} existing={target} chat
      disabled={blocked||checking} command={{busy:command.busy||checking,execute:save}}/>
    {checking&&<p role="status">正在核对原刊登资料和提交状态…</p>}
  </section>;
}
