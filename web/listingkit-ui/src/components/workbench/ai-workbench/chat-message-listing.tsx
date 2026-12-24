"use client";
import {useDeliveryChoice,ShopifyDelivery,DeliverySummary} from "./shopify-delivery";

import type {IntakeProduct} from "./chat-own-product-intake";
import {useCallback,useEffect,useEffectEvent,useMemo,useRef,useState} from "react";
import {z} from "zod";
import {ChevronUp, Store} from "lucide-react";
import Image from "next/image";
import {Button} from "@/components/ui/button";
import {Select} from "@/components/ui/select";
import {AIWorkbenchError,requestAIWorkbench} from "@/lib/api/ai-workbench";
import {listTargetIntents,removeTargetIntent,saveTargetIntent,type TargetIntentOwner} from "@/lib/api/chat-listing-intent";
import {shopifyTargetInputSchema} from "@/lib/contracts/supply-chain";
import {readCollectionBatch,readCollectionItem} from "@/lib/api/product-collection";
import {
  listSupplyPreparations,listSupplySources,previewShopifyChannel,previewUploadPlan,readSupplyPreparation,readSupplyPublication,
  readSupplyPublicationStatus,readSupplySavedTarget,readSupplySource,readSupplyTargetRecord,readSupplyCommand,readUploadPlan,type SupplyScope,
} from "@/lib/api/supply-chain";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {listChatShopifyStores} from "./chat-shopify-stores";
import type {WorkbenchStore} from "@/lib/api/workbench-stores";
import type {MessageListingStage,messageListingBind,messageListingView} from "@/lib/contracts/chat-message-listing";
import type {CollectionItem} from "@/lib/contracts/product-collection";
import type {shopifyChannelPreview} from "@/lib/contracts/shopify-channel";
import type {ShopifySupplyTarget,SupplyPreparation,SupplyPublication,SupplySourceDetail} from "@/lib/contracts/supply-chain";
import type {UploadPlanPreview} from "@/lib/contracts/upload-plan";
import {ShopifyDraftEditor} from "../listing/shopify-draft";
import {awaitingChannel,ShopifySteps,useShopifyRecheck} from "./shopify-recheck";
import {ChatShopifyResult} from "./chat-shopify-result";
import {ShopifyDraftDetails} from "../listing/shopify-draft-details";
import type {OwnShopifyPreview} from "@/lib/contracts/ai-workbench";
import {CollectionPicker} from "../pod/collection-picker";
import {ResourceDialog} from "../resources/resource-dialog";
import styles from "./chat-message-listing.module.css";
import type {AppliedOwnCopy} from "../task-center/review-session";

// Both previews use the same strict schema. Ignore only insignificant decimal zeroes.
export function sameShopifyDraft(reviewed:OwnShopifyPreview["draft"],actual:OwnShopifyPreview["draft"]){
  const canonical=(draft:OwnShopifyPreview["draft"])=>JSON.stringify({...draft,variants:draft.variants.map(row=>({
    ...row,price:row.price.includes(".")?row.price.replace(/0+$/,"").replace(/\.$/,""):row.price
  }))});
  return !!actual.initialInventory===!!actual.initialInventoryHash&&canonical(reviewed)===canonical(actual);
}

type View = Extract<z.infer<typeof messageListingView>,{bound:true}>;
type BindInput = z.infer<typeof messageListingBind>;
type TitleChoice = {itemId:string;taskId:string;proposalId:string};
export type AppliedListingCopy = TitleChoice & AppliedOwnCopy;

function matchesAppliedCopy(view:View, applied?:AppliedListingCopy) {
  return !applied || (view.itemId === applied.itemId && view.selectedProduct.itemId === applied.itemId &&
    view.selectedProduct.boundVersion === applied.version);
}
class TargetStorageError extends Error {}
class TargetAlreadyPendingError extends Error {}

const draftPreviewUnavailable = "商品资料已保存。暂时无法读取草稿预览，本次尚未提交 Shopify 草稿。请重新预览。";
const draftPreviewChanged = "草稿预览已变化。本次没有提交 Shopify 草稿，请确认最新预览。";

function temporaryPreviewReadFailure(error:unknown) {
  return error instanceof SupplyAPIError &&
    [502,503,504].includes(error.status) &&
    ["DEPENDENCY_UNAVAILABLE","DEADLINE_EXCEEDED"].includes(error.code);
}

async function readDraftPreviewOnceMore<T>(read:()=>Promise<T>,signal:AbortSignal) {
  try {
    return await read();
  } catch (error) {
    if (!temporaryPreviewReadFailure(error)) throw error;
    signal.throwIfAborted();
    return await read();
  }
}

type OriginalChoice = {draft:SupplyPublication;source:SupplySourceDetail;target?:ShopifySupplyTarget};

const differentListing = "原消息的刊登记录与这次采用的商品或版本不符。请返回原消息查看原记录。";
function matchesOrigin(view:View, intakeItemId?:string) {
  return !intakeItemId || (view.itemId===intakeItemId && view.selectedProduct.itemId===intakeItemId);
}

function needsDraftStatus(view:View) {
  const draft=view.draft;
  return draft?.shopify && draft.receiptId && !draft.shopifyInventory &&
    (!draft.shopifyAttemptStatus || draft.shopifyAttemptStatus==="succeeded") &&
    !view.stale && !view.channel && !view.repair && !view.stages?.some(stage=>stage==="publish"||stage==="delivery_repair");
}

function sameDraft(original:SupplyPublication,value:SupplyPublication) {
  return value.receiptId===original.receiptId && value.recordId===original.recordId &&
    value.sourceId===original.sourceId && value.storeId===original.storeId && value.shopify?.id===original.shopify?.id;
}

function sameListing(previous:View,current:View) {
  if(!previous.draft || !current.draft || current.targetId && current.targetId!==current.draft.recordId)return false;
  return previous.itemId===current.itemId && current.itemId===current.selectedProduct.itemId &&
    current.selectedProduct.itemId===previous.selectedProduct.itemId &&
    current.selectedProduct.boundVersion===previous.selectedProduct.boundVersion && current.targetId===previous.targetId &&
    current.sourceId===previous.sourceId && current.storeId===previous.storeId &&
    current.sourceId===previous.draft.sourceId && current.storeId===previous.draft.storeId && sameDraft(previous.draft,current.draft);
}

async function observeDraft(scope:SupplyScope,draft:SupplyPublication,signal?:AbortSignal) {
  if(!draft.receiptId || !draft.recordId || !draft.shopify)return;
  try {
    const latest=await readSupplyPublicationStatus(scope,draft.sourceId,draft.storeId,signal,draft.receiptId);
    if(sameDraft(draft,latest) && latest.shopifyStatus?.id===draft.shopify.id) {
      return {...draft,shopifyStatus:latest.shopifyStatus,shopifyAdminUrl:latest.shopifyAdminUrl,shopifyMediaCheck:latest.shopifyMediaCheck};
    }
  } catch(failure) {
    if(failure instanceof SupplyAPIError && [401,403,404].includes(failure.status))throw failure;
  }
}

async function readDraftTarget(scope:SupplyScope,recordId:string,sourceId:string,storeId:string,signal:AbortSignal){
  const value=await readSupplyTargetRecord(scope,recordId,signal);
  return value && "shopify" in value && value.id===recordId && value.source.id===sourceId && value.merchant.store_id===storeId ? value : undefined;
}

function canCheckOriginalPrices(source:SupplySourceDetail,target:ShopifySupplyTarget){
  return !source.contentChanged && target.effectiveVersion===(source.adopted?.version??source.source.source.version) &&
    target.applyReceiptId===source.adopted?.applyReceiptId;
}

export function ChatMessageListing({scope:actorScope,conversation,message,memberId,authorizationKey,canManage:manageAllowed,canSubmit:submitAllowed,canPrepareInChat,title,appliedCopy,adoptedEligible=true,intakeProduct,pickedProduct,manualAllowed=false,draftOnlyGoal=false,archivedGoal=false,suggestedStoreId,imagesAvailable=false,onCurrentVersion,onClose,onChanged}:{
  scope:SupplyScope;conversation:string;message:string;memberId:string;authorizationKey:string;canManage:boolean;canSubmit:boolean;canPrepareInChat?:boolean;
  draftOnlyGoal?:boolean;archivedGoal?:boolean;imagesAvailable?:boolean;onCurrentVersion?:(itemId:string,storeId:string)=>void;suggestedStoreId?:string;title?:TitleChoice;appliedCopy?:AppliedListingCopy;adoptedEligible?:boolean;intakeProduct?:IntakeProduct;pickedProduct?:{id:string;title:string};manualAllowed?:boolean;onClose:()=>void;onChanged:()=>void;
}){
  const {organizationId,userId}=actorScope;
  const scope=useMemo(()=>({organizationId,userId}),[organizationId,userId]);
  const owner=useMemo<TargetIntentOwner>(()=>({organizationId,userId,memberId,conversation,message}),[organizationId,userId,memberId,conversation,message]);
  const path = `chat/conversations/${conversation}/listing/messages/${message}`;
  const [view,setView] = useState<View|null>();
  // A goal must be reverified before writes. A saved receipt may still be read
  // independently when the research/source selection is no longer authorized.
  const [goalReadOnly,setGoalReadOnly]=useState(draftOnlyGoal);
  const goalWritable=useRef(!draftOnlyGoal);
  const canManage=manageAllowed&&(!draftOnlyGoal||!goalReadOnly);
  const canSubmit=submitAllowed&&(!draftOnlyGoal||!goalReadOnly);
  const [stores,setStores] = useState<WorkbenchStore[]>([]);
  const [storeId,setStoreId] = useState("");
  const [product,setProduct] = useState<CollectionItem>();
  const [preparations,setPreparations] = useState<SupplyPreparation[]>([]);
  const [selectedPreparation,setPreparation] = useState("");
  const [sourceList,setSourceList] = useState<{preparation:string;items:SupplySourceDetail[]}>();
  const sources = sourceList?.preparation===selectedPreparation ? sourceList.items : [];
  const [original,setOriginal] = useState<OriginalChoice>();
  const [details,setDetails] = useState<{sourceId:string;storeId:string;recordId?:string;refresh:number;source:SupplySourceDetail;target?:ShopifySupplyTarget}>();
  const [editingTarget,setEditingTarget] = useState(false);
  const [showRecord,setShowRecord] = useState(false);
  const panel=useRef<HTMLElement>(null);
  useEffect(()=>{
    panel.current?.focus({preventScroll:true});
    panel.current?.scrollIntoView?.({block:"nearest"});
  },[]);
  const [draftPreview,setDraftPreview] = useState<UploadPlanPreview>();
  const [channelPreview,setChannelPreview] = useState<z.infer<typeof shopifyChannelPreview>>();
  const [recoveryPreview,setRecoveryPreview] = useState<z.infer<typeof shopifyChannelPreview>>();
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState("");
  const [staleIntake,setStaleIntake]=useState(false);
  const [selectionOpen,setSelectionOpen] = useState(false);
  const [refresh,setRefresh] = useState(0);
  const [priceRulesRevision,setPriceRulesRevision] = useState(0);
  const active = useRef(false);
  const keys = useRef(new Map<string,{payload:string;key:string}>());
  const pending = useRef<AbortController|null>(null);
  const [uncertain,setUncertain]=useState<"draft"|"publish"|"delivery_repair">();
  const savingTarget = useRef(false);
  const creating=useRef<View|undefined>(undefined);
  const [preparedSource,setPreparedSource]=useState<string>();
  const [confirmedSource,setConfirmedSource]=useState<{id:string;approval:OwnShopifyPreview}>();
  const appliedOriginals=useRef(false);
  const originItemId=intakeProduct?.id??pickedProduct?.id;
  const description = appliedCopy && "description" in appliedCopy;

  const read = useCallback(async (signal?:AbortSignal,expected?:"draft"|"publish"|"delivery_repair",refreshFrom?:View,verified?:(view:View)=>void)=>{
    try {
      if(draftOnlyGoal){goalWritable.current=false;setGoalReadOnly(true);}
      const result=await requestAIWorkbench({route:"message-listing-read",method:"GET",path,scope,signal});
      let receiptOnly=false;
      if(draftOnlyGoal){
        try{
          const goal=await requestAIWorkbench({route:"listing-goal-read",method:"GET",path:"chat/conversations/"+conversation+"/listing/goals/"+message+"/selection",scope,signal});
          if(!goal.selected||!result.bound||result.storeId!==goal.storeId||result.itemId!==goal.itemId||result.selectedProduct.itemId!==goal.itemId)throw Error("Unverified original listing goal");
        }catch(failure){
          // A revoked/missing selection is not an empty selection, and a
          // mismatched/malformed receipt is not a saved draft. Only a completed,
          // independently authorized original receipt can be shown read-only.
          if(!(failure instanceof AIWorkbenchError)||!["NOT_FOUND","PERMISSION_DENIED","FORBIDDEN"].includes(failure.code)||
             !result.bound||result.selectedProduct.itemId!==result.itemId||!result.draft?.receiptId||!result.draft.shopify?.id||
             !result.targetId||result.draft.recordId!==result.targetId||result.draft.sourceId!==result.sourceId||result.draft.storeId!==result.storeId)throw failure;
          receiptOnly=true;
        }
      }
      if (!signal?.aborted) {
        if (refreshFrom && (!result.bound || !sameListing(refreshFrom,result))) {
          setView(undefined);
          setDetails(undefined);
          setError("这条消息的商品或草稿记录已变化，请返回原消息重新查看。");
          return "pending";
        }
        if (result.bound && (!matchesOrigin(result,originItemId) || !matchesAppliedCopy(result,appliedCopy))) {
          setUncertain(undefined);
          setView(undefined);
          setDetails(undefined);
          setError(differentListing);
          return "pending";
        }
        if(expected && (!result.bound || !(result.stages?.includes(expected) ||
          (expected==="delivery_repair"?result.repair:expected==="publish"?result.channel:result.draft?.receiptId)))){
          setView(undefined);
          setError("尚未查到本次操作结果，请稍后查看最新状态，无需重复提交。");
          return "pending";
        }
        setUncertain(undefined);
        if(receiptOnly&&result.bound){
          // Never recheck pending target intents via their POST, advance a
          // draft, or hand a verified write callback an expired decision.
          creating.current=undefined;
          setDraftPreview(undefined);setChannelPreview(undefined);setRecoveryPreview(undefined);
          setEditingTarget(false);
          setError("");
          setView(result);
          return "complete";
        }
        if(draftOnlyGoal){goalWritable.current=true;setGoalReadOnly(false);}
        const intents=archivedGoal?[]:listTargetIntents(owner);
        let superseded=false,pendingVerification=false;
        for(const intent of intents){
          const checked=await requestAIWorkbench({route:"message-listing-target-check",method:"POST",path:`${path}/target-check`,scope,key:intent.key,body:intent.command,signal});
          if(signal?.aborted)return "pending";
          if(checked.state==="superseded" && result.bound && !result.stale && result.targetStage && result.targetStage.key!==intent.key){
            removeTargetIntent(intent);superseded=true;continue;
          }
          if(checked.state!=="complete" || !result.bound || result.stale || result.targetStage?.key!==intent.key || checked.targetId!==result.targetId){
            pendingVerification=true;continue;
          }
          const receipt=await readSupplyCommand({...scope,route:"save-target",key:intent.key,command:intent.command},signal);
          const parsed=z.object({record:z.object({id:z.uuid()})}).safeParse(receipt);
          if(signal?.aborted)return "pending";
          if(!parsed.success || parsed.data.record.id!==checked.targetId){pendingVerification=true;continue;}
          removeTargetIntent(intent);
          setEditingTarget(false);
        }
        if(pendingVerification){setView(undefined);setError("价格和图片保存结果待核实。");return "pending";}
        const from=creating.current;
        const created=expected==="draft"&&from&&result.bound&&result.draft?.receiptId&&
          result.itemId===from.itemId&&result.storeId===from.storeId&&result.sourceId===from.sourceId&&
          result.planId===from.planId&&result.targetId===from.targetId&&result.draft.recordId===from.targetId&&
          result.draft.storeId===from.storeId&&result.draft.sourceId===from.sourceId&&
          result.selectedProduct.boundVersion===from.selectedProduct.boundVersion;
        if(created)creating.current=undefined;
        if((refreshFrom||created) && result.bound && result.draft && !result.draft.shopifyStatus && needsDraftStatus(result) && !superseded) {
          const observed=await observeDraft(scope,result.draft,signal);
          if(signal?.aborted)return "pending";
          setError(observed?"":"未能核实这份草稿在 Shopify 的当前状态，以下为创建时的记录。");
          setView(observed?{...result,draft:observed}:result);
          return "complete";
        }
        const statusUnavailable=result.bound && !result.stale && !result.channel &&
          !result.stages?.includes("publish") &&
          !!result.draft?.shopify && !!result.draft.shopifyInventory && !result.draft.shopifyStatus;
        setError(superseded?"本次价格保存未生效。这条消息已在其他窗口提交，请查看原操作结果。":
          statusUnavailable?"未能核实这份草稿在 Shopify 的当前状态，库存核对结果仍可查看。":"");
        setView(result.bound?result:null);
        if(result.bound&&!superseded&&!result.stale)verified?.(result);
        return superseded?"superseded":"complete";
      }
    } catch (failure) {
      if (!signal?.aborted) {
        if(draftOnlyGoal){goalWritable.current=false;setGoalReadOnly(true);}
        if(failure instanceof AIWorkbenchError && ["OUTCOME_UNKNOWN","DEPENDENCY_UNAVAILABLE"].includes(failure.code)){
          if(expected==="draft")setUncertain("draft");
        }else setUncertain(undefined);
        setView(undefined);
        setDetails(undefined);
      }
      throw failure;
    }
  },[path,scope,owner,originItemId,appliedCopy,conversation,message,draftOnlyGoal,archivedGoal]);

  useEffect(()=>{
    const controller = new AbortController();
    queueMicrotask(()=>{
      if (!controller.signal.aborted) void read(controller.signal)
        .catch(()=>{if (!controller.signal.aborted) setError("暂时无法读取这条消息的刊登资料。");});
    });
    return ()=>{controller.abort();pending.current?.abort();};
  },[read]);

  const startIntake=useEffectEvent((shop:WorkbenchStore)=>{
    if(view!==null||!intakeProduct?.reviewed||busy||!canManage||!intakeProduct.takeStart?.())return;
    const approval=intakeProduct.reviewed.confirmation;
    if(approval&&(!canSubmit||approval.messageId!==message||approval.storeId!==shop.id||approval.storeVersion!==shop.version)){
      setError("店铺或权限已变化，请重新核对。尚未创建 Shopify 草稿。");return;
    }
    setStoreId(shop.id);
    bind({itemId:intakeProduct.id,storeId:shop.id},approval);
  });
  const choosing = view===null;
  useEffect(()=>{
    if (!choosing) return;
    const controller = new AbortController();
    void listChatShopifyStores(scope.organizationId,controller.signal)
      .then(shops=>{
        if(controller.signal.aborted)return;
        setStores(shops);
        const selected=suggestedStoreId?shops.find(store=>store.id===suggestedStoreId):
          shops.length===1?shops[0]:undefined;
        if(suggestedStoreId&&selected)setStoreId(selected.id);
        if(selected?.connectionStatus==="connected")startIntake(selected);
      })
      .catch(()=>{if (!controller.signal.aborted) setError("暂时无法读取已授权店铺。");});
    return ()=>controller.abort();
  },[choosing,scope.organizationId,suggestedStoreId]);

  useEffect(()=>{
    if (!selectionOpen) return;
    const controller = new AbortController();
    void listSupplyPreparations(scope,{limit:50},controller.signal)
      .then(value=>{if (!controller.signal.aborted) setPreparations(value.items);})
      .catch(()=>{if (!controller.signal.aborted) setError("暂时无法读取已有刊登。");});
    return ()=>controller.abort();
  },[scope,selectionOpen]);

  useEffect(()=>{
    if (!selectedPreparation) return;
    const controller = new AbortController();
    void listSupplySources(scope,selectedPreparation,{limit:50},controller.signal).then(result=>
      Promise.all(result.items.filter(item=>item.source.kind==="own").map(item=>readSupplySource(scope,item.id,controller.signal))))
      .then(values=>{if (!controller.signal.aborted) setSourceList({preparation:selectedPreparation,items:values});})
      .catch(()=>{if (!controller.signal.aborted) setError("暂时无法读取已有刊登的商品。");});
    return ()=>controller.abort();
  },[scope,selectedPreparation]);

  const currentSource = view?.sourceId, currentStore = view?.storeId, draftRecordId = view?.draft?.recordId;
  const currentDetails = details && details.sourceId===currentSource && details.storeId===currentStore &&
    details.recordId===draftRecordId && details.refresh===refresh ? details : undefined;
  const source = currentDetails?.source, target = currentDetails?.target;
  useEffect(()=>{
    if (!currentSource || !currentStore) return;
    const controller = new AbortController();
    void Promise.all([
      readSupplySource(scope,currentSource,controller.signal),
      draftRecordId ? readDraftTarget(scope,draftRecordId,currentSource,currentStore,controller.signal) :
        readSupplySavedTarget(scope,currentSource,currentStore,controller.signal).catch(failure=>{
          if (failure instanceof SupplyAPIError && failure.status===404) return undefined;
          throw failure;
        }),
    ]).then(([next,saved])=>{
      if (controller.signal.aborted) return;
      setDetails({sourceId:currentSource,storeId:currentStore,recordId:draftRecordId,refresh,source:next,target:saved&&"shopify" in saved?saved:undefined});
    }).catch(()=>{if (!controller.signal.aborted) setError(current=>current||"暂时无法读取商品资料和价格。");});
    return ()=>controller.abort();
  },[scope,currentSource,currentStore,draftRecordId,refresh]);

  async function run(fn:(signal:AbortSignal)=>Promise<void>){
    if (active.current) return;
    active.current=true;setBusy(true);setError("");
    const controller = new AbortController();
    pending.current = controller;
    try {await fn(controller.signal);}
    catch(failure){
      if (!controller.signal.aborted) {
        const unknown = failure instanceof AIWorkbenchError && ["OUTCOME_UNKNOWN","DEPENDENCY_UNAVAILABLE"].includes(failure.code);
        const targetPending=savingTarget.current;
        if (unknown || targetPending || failure instanceof TargetAlreadyPendingError) {
          setView(undefined);
          setDetails(undefined);
          setDraftPreview(undefined);
          setChannelPreview(undefined);
          setRecoveryPreview(undefined);
        }
        if(failure instanceof TargetAlreadyPendingError||targetPending)setError("价格和图片保存结果待核实。");
        else if(failure instanceof TargetStorageError)setError("当前无法保存恢复信息，本次尚未提交。请检查浏览器存储后重试。");
        else if(failure instanceof AIWorkbenchError&&failure.code==="PROPOSAL_STALE"&&view===null&&intakeProduct&&onCurrentVersion){
          setStaleIntake(true);
          setError("商品或店铺已有变化。可用当前版本重新核对，原消息仍保留之前的资料。");
        }
        else if(unknown)setError("结果待确认，请查看最新状态。");
        else if((failure instanceof SupplyAPIError||failure instanceof AIWorkbenchError)&&failure.code==="PERMISSION_DENIED")
          setError("当前账号无权进行这项操作，请联系管理员核对授权。");
        else if(failure instanceof SupplyAPIError&&failure.code==="NOT_READY"&&view?.draft?.receiptId)
          setError("暂时无法核对发布条件。请检查开发店发布窗口、在线商店渠道和店铺授权。");
        else setError("操作暂未完成，请重新核对商品资料及店铺权限。");
      }
    } finally {
      savingTarget.current=false;
      active.current=false;
      if (pending.current===controller) pending.current=null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  async function save(kind:MessageListingStage|"bind",body:object,signal:AbortSignal,next?:(value:View)=>Promise<void>){
    signal.throwIfAborted();
    if(draftOnlyGoal&&!goalWritable.current)return;
    if (kind==="target") {
      const command=shopifyTargetInputSchema.parse(body);
      let existing;
      try {existing=listTargetIntents(owner);} catch {throw new TargetStorageError();}
      if(existing.length)throw new TargetAlreadyPendingError();
      const key = crypto.randomUUID();
      const intent = {version:1 as const,...owner,key,command};
      try {
        saveTargetIntent(intent);
      } catch {throw new TargetStorageError();}
      savingTarget.current = true;
      try {
        await requestAIWorkbench({route:"message-listing-target-save",method:"POST",path:`${path}/target`,scope,key,signal,body:command});
      } catch (failure) {
        if (signal.aborted || !(failure instanceof AIWorkbenchError) ||
            failure.code !== "INVALID_REQUEST" || failure.commandAccepted !== false) throw failure;
        removeTargetIntent(intent);
        setPriceRulesRevision(revision=>revision+1);
        if(view?.rechecked)setRefresh(revision=>revision+1);
        setError(command.shopify.initialInventory?"资料未保存。请重新核对售价、库存地点和各规格数量。":"价格和图片未保存。请按店铺当前币种核对售价后重新保存。");
        return;
      }
      if (signal.aborted) return;
      let confirmed:View|undefined;
      const recovered=await read(signal,undefined,undefined,value=>{confirmed=value});
      if(signal.aborted||recovered!=="complete" || listTargetIntents(owner).length) return;
      savingTarget.current=false;
      setRefresh(n=>n+1);onChanged();
      if(confirmed?.targetStage?.key===key&&confirmed.targetId&&confirmed.sourceId===command.sourceId&&
         confirmed.storeId===command.storeId&&confirmed.itemId===view?.itemId&&
         confirmed.selectedProduct.boundVersion===view.selectedProduct.boundVersion)await next?.(confirmed);
      return;
    }
    const payload=JSON.stringify(body);
    const previous=keys.current.get(kind);
    const key=previous?.payload===payload?previous.key:crypto.randomUUID();
    keys.current.set(kind,{payload,key});
    const stage=kind==="draft"||kind==="publish"||kind==="delivery_repair"?kind:undefined;
    const value=await requestAIWorkbench({
      route:kind==="bind"?"message-listing-bind":"message-listing-action",
      method:"POST",path:kind==="bind"?path:`${path}/${kind}`,scope,key,signal,body,
    }).catch(failure=>{
      if(!signal.aborted && stage && failure instanceof AIWorkbenchError &&
        ["OUTCOME_UNKNOWN","DEPENDENCY_UNAVAILABLE"].includes(failure.code))setUncertain(stage);
      throw failure;
    });
    if (signal.aborted || !value.bound) return;
    if(!matchesOrigin(value,originItemId) || !matchesAppliedCopy(value,appliedCopy)){
      setView(undefined);
      setError(differentListing);
      return;
    }
    setView(value);setRefresh(n=>n+1);onChanged();
    if(stage){
      setUncertain(stage);
      await read(signal,stage);
    }else if(!value.stale)await next?.(value);
  }

  function bind(value:BindInput,approval?:OwnShopifyPreview){
    if(description && !adoptedEligible || view===null&&!intakeProduct&&!appliedCopy&&!manualAllowed)return;
    void run(signal=>save("bind",value,signal,async bound=>{
      if(!intakeProduct?.reviewed||!canManage||bound.itemId!==value.itemId||bound.storeId!==value.storeId||
        bound.rechecked||bound.stages?.length||bound.sourceId||bound.draft||bound.channel||bound.targetId||bound.planId||
        bound.selectedProduct.currentVersion!==bound.selectedProduct.boundVersion)return;
      await transfer(bound,signal,approval);
    }));
  }
  async function transfer(bound:View,signal:AbortSignal,approval?:OwnShopifyPreview){
    const item=await readCollectionItem(scope,bound.itemId,signal);
    const batch=await readCollectionBatch(scope,item.item.batchId,signal);
    if(batch.id!==item.item.batchId||item.item.id!==bound.itemId)throw new Error();
    await save("transfer",{batchId:batch.id,expectedRevision:batch.revision,itemIds:[bound.itemId]},signal,async current=>{
      if(intakeProduct?.reviewed&&current.sourceId&&current.itemId===bound.itemId&&current.storeId===bound.storeId&&
         current.selectedProduct.boundVersion===bound.selectedProduct.boundVersion&&!current.targetId&&!current.planId){
        setPreparedSource(current.sourceId);
        if(approval)setConfirmedSource({id:current.sourceId,approval});
      }
    });
  }
  async function planDraft(current:View,signal:AbortSignal,advance=false,approval?:OwnShopifyPreview){
    if(!canManage||current.stale||!current.preparationId||!current.sourceId||current.planId||current.draft||
       current.channel||current.stages?.includes("plan"))return;
    const preparation=await readSupplyPreparation(scope,current.preparationId,signal);
    if(preparation.id!==current.preparationId)throw new Error();
    await save("plan",{preparationId:preparation.id,expectedRevision:preparation.revision,storeId:current.storeId,
      sourceIds:[current.sourceId],rule:"standard",publicationMode:"platform_draft"},signal,async planned=>{
        if(advance&&planned.sourceId===current.sourceId&&planned.storeId===current.storeId&&planned.targetId===current.targetId&&
          planned.preparationId===current.preparationId&&planned.itemId===current.itemId&&
          planned.selectedProduct.boundVersion===current.selectedProduct.boundVersion)await previewDraft(planned,signal,approval);
      });
  }
  async function previewDraft(current:View,signal:AbortSignal,approval?:OwnShopifyPreview){
    if(!canSubmit||draftOnlyGoal&&!goalWritable.current||!current.planId||!current.sourceId||current.stale||current.draft||current.stages?.includes("draft"))return;
    const planId=current.planId;
    let result:UploadPlanPreview;
    try{
      const plan=await readDraftPreviewOnceMore(()=>readUploadPlan(scope,planId,signal),signal);
      signal.throwIfAborted();
      if(plan.id!==planId||plan.cancelled||plan.input.storeId!==current.storeId||plan.input.publicationMode!=="platform_draft"){
        setError("原刊登计划已变化。本次尚未提交 Shopify 草稿，请查看原刊登记录。");
        return;
      }
      const selection={expectedRevision:plan.revision,sourceIds:[current.sourceId]};
      result=await readDraftPreviewOnceMore(()=>previewUploadPlan(scope,plan.id,selection,signal),signal);
      signal.throwIfAborted();
      const line=result.items[0];
      if(result.plan.id!==plan.id||result.plan.revision!==plan.revision||
        result.plan.input.storeId!==current.storeId||result.plan.input.publicationMode!==plan.input.publicationMode||result.items.length!==1||
        line?.item.sourceId!==current.sourceId||line.step!=="upload"||!line.facts.shopifyConfirmation||
        ((current.rechecked||current.targetId)&&line.facts.target.recordId!==current.targetId)){
        if(!signal.aborted)setError("当前资料无法生成有效的草稿预览。本次尚未提交 Shopify 草稿，请重新核对商品和店铺。");
        return;
      }
    }catch(error){
      if(!temporaryPreviewReadFailure(error))throw error;
      if(!signal.aborted)setError(draftPreviewUnavailable);
      return;
    }
    const confirmation=result.items[0]?.facts.shopifyConfirmation;
    if(approval){
      if(approval.storeId===current.storeId&&approval.messageId===message&&current.itemId===intakeProduct?.id&&
         current.targetId&&result.hash&&result.plan.input.storeId===current.storeId&&
         confirmation&&sameShopifyDraft(approval.draft,confirmation)){
        await confirmDraft(current,result,signal);
        return;
      }
      setError("店铺或商品资料与刚才确认的预览不一致，尚未创建 Shopify 草稿。请核对最新内容。");
    }
    setDraftPreview(result);
  }
  async function confirmDraft(current:View,preview:UploadPlanPreview,signal:AbortSignal):Promise<void>{
    const confirmed=preview.items[0]?.facts.shopifyConfirmation;
    if(!current.sourceId||!confirmed||preview.plan.id!==current.planId)return;
    setDraftPreview(undefined);
    creating.current=current;
    try{
      await save("draft",{planId:preview.plan.id,expectedRevision:preview.plan.revision,previewHash:preview.hash,
        ...(confirmed.initialInventoryHash?{initialInventoryHash:confirmed.initialInventoryHash}:{}),sourceIds:[current.sourceId]},signal);
    }catch(error){
      if(signal.aborted||!(error instanceof AIWorkbenchError)||error.code!=="PROPOSAL_STALE"||error.commandAccepted!==false)throw error;
      creating.current=undefined;
      let latest:View|undefined;
      await read(signal,undefined,undefined,value=>{latest=value;});
      if(signal.aborted||latest?.draft||latest?.stages?.includes("draft"))return;
      if(latest && latest.planId===current.planId && latest.targetId===current.targetId &&
         latest.storeId===current.storeId && latest.sourceId===current.sourceId &&
         latest.itemId===current.itemId && latest.selectedProduct.boundVersion===current.selectedProduct.boundVersion){
        await previewDraft(latest,signal);
      }
      if(!signal.aborted)setError(current=>current||draftPreviewChanged);
    }
  }
  async function continueOriginal(kind:"draft"|"publication",signal:AbortSignal){
    if(draftOnlyGoal&&!goalWritable.current)return;
    if(kind==="draft"&&view)creating.current=view;
    await requestAIWorkbench({route:"message-listing-continue",method:"POST",path:`${path}/continue-${kind}`,scope,signal});
    await read(signal,kind==="draft"?"draft":undefined);
  }
  async function confirmChannelRecovery(key:string, previewHash:string, expiresAt:string, signal:AbortSignal){
    await requestAIWorkbench({route:"message-listing-recovery-confirm",method:"POST",path:`${path}/resume-publication`,
      scope,signal,key,body:{previewHash,expiresAt}});
    await read(signal);
  }
  const storeName = view?.storeName ?? stores.find(store=>store.id===(view?.storeId??storeId))?.name;
  const staged = (kind:MessageListingStage)=>view?.stages?.includes(kind)??false;
  const selectedProduct = view?.selectedProduct;
  const locked = busy || !!view?.stale;
  const validTarget = target && source && target.source.id===source.source.id && target.merchant.store_id===view?.storeId &&
    (!view.targetId || target.id===view.targetId) &&
    (!view.rechecked || !!view.targetId && canCheckOriginalPrices(source,target));
  const originalDraft = view?.draft?.shopify && view.draft.receiptId ? view.draft : undefined;
  const recoveryContinuation = view?.channel?.recoveryContinuation;
  const deliveryChoice=useDeliveryChoice(JSON.stringify([authorizationKey,owner,originalDraft?.receiptId]));
  const awaitingRepair=staged("delivery_repair")&&view?.repair?.state!=="complete";
  const checked = draftPreview?.items[0]?.facts.shopifyConfirmation;
  const previewBlock=useRef<HTMLDivElement>(null);
  const resultBlock=useRef<HTMLDivElement>(null);
  // After a status read the saved SKU rows arrive separately from the receipt.
  const resultTarget=originalDraft&&validTarget?target?.id:undefined;
  useEffect(()=>{
    // Keep the composer and other messages undisturbed during background checks.
    if(document.activeElement!==document.body&&!panel.current?.contains(document.activeElement))return;
    const block=checked?previewBlock.current:resultBlock.current;
    block?.scrollIntoView?.({block:"nearest"});
  },[checked,originalDraft?.receiptId,resultTarget]);

  const hasResult = !!originalDraft || !!view?.channel || staged("publish");
  const draftAttempt=view?.draft?.shopifyAttemptStatus;
  const checkStage=uncertain ?? (view&&!view.stale&&staged("publish")&&awaitingChannel(view.channel)?"publish":
    view&&!view.stale&&staged("draft")&&!originalDraft&&!view.draftCanContinue&&
      (!draftAttempt||draftAttempt==="claimed"||draftAttempt==="outcome_unknown")?"draft":undefined);
  const checking=useShopifyRecheck(checkStage?JSON.stringify([authorizationKey,owner,checkStage]):undefined,async()=>{
    if(busy||active.current||!checkStage)return false;
    await run(async signal=>{await read(signal,checkStage);});
  },checkStage==="draft"&&(!draftAttempt||draftAttempt==="claimed"));
  function refreshListing(){
    void run(async signal=>{
      setDraftPreview(undefined);setChannelPreview(undefined);setRecoveryPreview(undefined);
      await read(signal,checkStage,!checkStage&&view&&needsDraftStatus(view)?view:undefined);
      if(!signal.aborted)setRefresh(n=>n+1);
    });
  }
  const priceEditor=source&&view&&(!validTarget||editingTarget)&&canManage&&!view.planId&&!originalDraft&&!staged("target")&&!view.stale&&(!view.rechecked||view.recheckedMainId)?<ShopifyDraftEditor
    imagesAvailable={imagesAvailable&&!locked&&!view.rechecked} chat scope={scope} source={source} storeId={view.storeId} storeName={storeName??"Shopify"} existing={validTarget?target:undefined}
    rulesRevision={priceRulesRevision} requiredMainImageId={view.recheckedMainId}
    priorTargetRevision={view.rechecked ? target?.revision : undefined}
    reviewed={preparedSource===view.sourceId&&canSubmit&&!editingTarget&&!view.rechecked?intakeProduct?.reviewed:undefined}
    takeApproval={()=>{
      if(appliedOriginals.current||active.current||!canManage||!canSubmit||
         (intakeProduct?.reviewed?.confirmation&&confirmedSource?.id!==view.sourceId))return false;
      appliedOriginals.current=true;return true;
    }}
    onConfirmedTarget={async body=>{
      if(!canSubmit||!canManage||!confirmedSource||confirmedSource.id!==view.sourceId||
         body.sourceId!==view.sourceId||body.storeId!==confirmedSource.approval.storeId)return;
      await run(signal=>save("target",body,signal,current=>planDraft(current,signal,true,confirmedSource.approval)));
    }}
    command={{busy,execute:(route,body)=>{if (route==="save-target"&&body&&typeof body==="object") return run(signal=>save("target",body,signal,
      preparedSource===view.sourceId&&canSubmit?current=>planDraft(current,signal,true):undefined));}}} disabled={locked}
  />:null;
  const issue=error?<p role="alert" className="text-sm text-destructive">{error}</p>:null;
  return <section ref={panel} tabIndex={-1} aria-label="核对商品刊登" className={styles.inline}>
    <header className="flex flex-wrap items-center justify-between gap-1">
      <h3 className="flex items-center gap-2 font-semibold"><Store size={17} aria-hidden/>Shopify 商品刊登</h3>
      <div className="ml-auto flex flex-wrap items-center">
        {!hasResult && (view || error) ? <Button variant="ghost" size="sm" disabled={busy} onClick={refreshListing}>查看最新状态</Button> : null}
        <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={onClose}>
          收起刊登<ChevronUp size={15} aria-hidden/>
        </Button>
      </div>
    </header>
    <div className="grid min-w-0 grid-cols-1 gap-3">
      {view!==undefined && !view?.stale && !draftOnlyGoal && <ShopifySteps stage={view?.channel?.published?3:originalDraft||staged("publish")||uncertain==="publish"?2:view?.planId||staged("draft")||uncertain==="draft"?1:0}/>}
      {draftOnlyGoal&&<p>本次目标只创建 Shopify 草稿，不发布到店面。</p>}
      {draftOnlyGoal&&goalReadOnly&&view?.draft?.receiptId&&<p role="status">原经营资料或选择当前不可核实。以下为已保存的草稿记录，只读查看，不继续提交。</p>}
      {busy&&intakeProduct?.reviewed&&!checking&&!hasResult&&<p role="status">{staged("draft")?"正在提交并核对 Shopify 草稿…":"正在核对店铺和商品，准备草稿预览…"}</p>}
      {checking?<p role="status">正在自动核对 Shopify {checkStage==="draft"?"草稿":checkStage==="delivery_repair"?"加入系列":"发布"}结果，请勿重复提交。</p>:null}
      {!editingTarget||!priceEditor?issue:null}
      {view===undefined&&!error?<p role="status">正在读取商品资料…</p>:null}
      {view===null&&canManage&&!appliedCopy&&!intakeProduct&&!manualAllowed&&<p>暂时无法核实这条消息可用于手动刊登，请返回原消息重新核对。</p>}
      {view===null&&canManage&&(!!appliedCopy||!!intakeProduct||manualAllowed)?<>
        <label className="grid gap-1">目标店铺
          <Select value={storeId} disabled={busy} onChange={e=>{setStoreId(e.target.value);setOriginal(undefined);}}>
            <option value="">选择已授权的 Shopify 店铺</option>
            {stores.map(value=><option key={value.id} value={value.id}>{value.name}</option>)}
          </Select>
        </label>
        {appliedCopy ? <>
          <div className="grid gap-1">
            <p className="text-sm text-muted-foreground">{description?"已采用的商品描述":"已采用的商品标题"}</p>
            <p className={description?"font-medium whitespace-pre-wrap break-words":"font-medium"}>{"description" in appliedCopy?(adoptedEligible?appliedCopy.description:"暂时无法核对采用记录，请重新读取原消息。"):appliedCopy.title}</p>
          </div>
          {adoptedEligible && <details className="text-sm text-muted-foreground"><summary>商品资料记录</summary>已采用的商品版本 {appliedCopy.version}</details>}
          <Button disabled={busy || !storeId || !adoptedEligible} onClick={() => bind({storeId, itemId:appliedCopy.itemId,
            taskId:appliedCopy.taskId, proposalId:appliedCopy.proposalId})}>{description?"使用此消息已采用的描述":"使用此消息已采用的标题"}</Button>
        </> : intakeProduct?<><p>{intakeProduct.title||"刚保存的自有商品"}</p>
          {storeId&&staleIntake&&onCurrentVersion?<Button disabled={busy} onClick={()=>onCurrentVersion(intakeProduct.id,storeId)}>核对当前版本</Button>:storeId?<Button disabled={busy} onClick={()=>bind({itemId:intakeProduct.id,storeId})}>核对刚保存的商品</Button>:null}
        </>:pickedProduct?<><p>已选商品：{pickedProduct.title}</p>
          <Button disabled={busy||!storeId} onClick={()=>bind({itemId:pickedProduct.id,storeId})}>核对所选商品</Button>
        </>:<><CollectionPicker scope={scope} authorizationKey={authorizationKey} kind="product" disabled={busy}
          isEligible={item=>item.source.kind==="own"} onSelect={setProduct} emptyMessage="还没有已保存的自有商品。"/>
        {product?<p>{product.title||"已选择自有商品"}</p>:null}
        {product&&storeId?<Button disabled={busy} onClick={()=>bind({itemId:product.id,storeId})}>核对所选商品</Button>:null}
        {title&&storeId?<Button variant="outline" disabled={busy} onClick={()=>bind({...title,storeId})}>使用此消息已采用的标题</Button>:null}
        <details onToggle={event=>setSelectionOpen(event.currentTarget.open)}>
          <summary>继续已有刊登或 Shopify 草稿</summary>
          <label className="grid gap-1">已有刊登
            <Select value={selectedPreparation} disabled={!storeId||busy} onChange={event=>{setPreparation(event.target.value);setSourceList(undefined);setOriginal(undefined);}}>
              <option value="">选择已有刊登</option>{preparations.map(value=><option key={value.id} value={value.id}>{value.name}</option>)}
            </Select>
          </label>
          {sources.map(choice=><div className="space-y-2 rounded border p-3" key={choice.source.id}>
            <p>{choice.product.title}</p>
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" disabled={!storeId||busy} onClick={()=>bind({
                itemId:choice.source.collectionItemId,storeId,sourceId:choice.source.id,
              })}>核对已有资料</Button>
              <Button variant="outline" disabled={!storeId||busy} onClick={()=>void run(async signal=>{
                setOriginal(undefined);
                const draft=await readSupplyPublication(scope,choice.source.id,storeId,signal);
                if (!draft.shopify || !draft.receiptId || !draft.recordId) throw new Error("missing draft");
                const target=await readDraftTarget(scope,draft.recordId,choice.source.id,storeId,signal).catch(()=>undefined);
                if (!signal.aborted) setOriginal({draft,source:choice,target});
              })}>查询已有草稿</Button>
            </div>
          </div>)}
          {original&&storeId?<div className="mt-3 space-y-3">
            {original.target&&canCheckOriginalPrices(original.source,original.target)?<ShopifyDraftEditor
              key={original.target.id} scope={scope} source={original.source} storeId={storeId} storeName={storeName??"Shopify"}
              existing={original.target} disabled={busy} previewOnly/>:
              <p role="status">暂时无法核对原草稿的售价。你仍可查看草稿记录。</p>}
            <Button disabled={busy} onClick={()=>{
              const {draft,source}=original;
              if (draft.receiptId) bind({itemId:source.source.collectionItemId,storeId,sourceId:draft.sourceId,draftReceiptId:draft.receiptId});
            }}>核对这份原 Shopify 草稿</Button>
          </div>:null}
        </details></>}
      </>:null}
      {view===null&&!canManage?<p>这条消息还没有可查的商品刊登。</p>:null}
      {view && selectedProduct ? <>
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-2 rounded-lg bg-muted/50 p-3">
          <dl className="min-w-0 space-y-1 text-sm">
            <div><dt className="sr-only">所选商品</dt><dd className="break-words font-medium">{selectedProduct.title || "已选商品"}</dd></div>
            {storeName?<div className="flex flex-wrap gap-x-2 text-muted-foreground"><dt>目标店铺</dt><dd>{storeName}</dd></div>:null}
          </dl>
          <Button type="button" size="sm" variant="ghost" aria-haspopup="dialog" disabled={busy} onClick={()=>setShowRecord(true)}>商品资料记录</Button>
        </div>
        {showRecord&&<ResourceDialog title="商品资料记录" closeLabel="返回原消息" className={styles.panel} onClose={()=>setShowRecord(false)}>
          <dl className="grid gap-4 p-4 text-sm [overflow-wrap:anywhere]">
            <div><dt>所选商品</dt><dd className="font-medium">{selectedProduct.title || "已选商品"}</dd></div>
            {storeName&&<div><dt>目标店铺</dt><dd>{storeName}</dd></div>}
            <div><dt>所选商品版本</dt><dd>{selectedProduct.boundVersion}</dd></div>
            {selectedProduct.currentVersion && selectedProduct.currentVersion!==selectedProduct.boundVersion?
              <div><dt>当前商品版本</dt><dd>{selectedProduct.currentVersion}</dd></div>:null}
          </dl>
        </ResourceDialog>}
        {!selectedProduct.currentVersion?
          <p role="status">暂时无法核对最新商品资料。请查看最新状态后再继续。</p>:
          view.stale?<p role="status">商品资料或店铺信息已变化，这条记录仅供查看。
            {canManage&&!hasResult&&!staged("draft")&&canPrepareInChat?
              "请在「商品刊登」中选择店铺，再从自有商品库选回原商品。无需重新上传图片。":null}</p>:null}
        {!view.stale&&!view.sourceId&&!staged("transfer")&&!staged("publish")&&!view.channel?
          <p role="status">请确认要刊登的商品。</p>:null}
        {!view.sourceId&&canManage&&!staged("transfer")&&!staged("publish")&&!view.channel?<Button disabled={locked} onClick={()=>void run(signal=>transfer(view,signal))}>使用这件商品</Button>:null}
        {!view.sourceId&&staged("transfer")?<p role="status">商品资料待核实。</p>:null}
        {view.rechecked&&!view.stale&&!hasResult&&!view.planId&&!staged("target")&&canManage && !view.recheckedMainId ?
          view.recheckedMain && source?.adopted ? <section className="space-y-3 rounded border p-3">
            <h3 className="font-medium">将上版主图用于版本 {selectedProduct.boundVersion}</h3>
            <Image src={view.recheckedMain.url} alt="上版已采用的主图" width={240} height={240} unoptimized className="h-auto rounded"/>
            {source.adopted.description && <p className="whitespace-pre-wrap">{source.adopted.description}</p>}
            <Button disabled={locked} onClick={()=>void run(async signal=>{
              const value=await requestAIWorkbench({route:"message-listing-confirm-content-main",method:"POST",path:`${path}/confirm-content-main`,
                scope,signal,body:{digest:view.recheckedMain!.digest}});
              if (signal.aborted||!value.bound) return;
              setView(value);
              setRefresh(n=>n+1);
            })}>确认将这张主图用于版本 {selectedProduct.boundVersion}</Button>
          </section> : <p role="status">暂时无法核对上版主图。请查看最新状态后继续。</p> : null}
        {validTarget&&canManage&&!view.planId&&!originalDraft&&!staged("target")&&!view.stale?
          <Button variant="outline" aria-haspopup="dialog" disabled={locked} onClick={()=>setEditingTarget(true)}>编辑价格和图片</Button>:null}
        {editingTarget&&priceEditor?<ResourceDialog title="编辑价格和图片" closeLabel="返回原消息" locked={busy} className={styles.panel} onClose={()=>setEditingTarget(false)}>
          <div className="grid min-w-0 gap-3 p-4 [overflow-wrap:anywhere]">{issue}{priceEditor}</div>
        </ResourceDialog>:priceEditor}
        {staged("target")&&!view.targetId?<p role="status">价格和图片保存结果待核实。</p>:null}
        {!editingTarget&&validTarget&&target&&view.preparationId&&view.sourceId&&!view.planId&&!originalDraft&&!staged("plan")&&canManage?
          <Button disabled={locked||staged("target")&&!view.targetId} onClick={()=>void run(signal=>planDraft(view,signal))}>核对 Shopify 草稿资料</Button>:null}
        {!view.planId&&staged("plan")?<p role="status">草稿准备结果待核实。</p>:null}
        {view.planId&&view.sourceId&&!staged("draft")&&!originalDraft&&canSubmit&&!draftPreview?
          <Button disabled={locked} onClick={()=>void run(signal=>previewDraft(view,signal))}>预览草稿</Button>:null}
        {checked&&draftPreview&&!staged("draft")?<div ref={previewBlock} className="scroll-my-3 space-y-3 rounded-lg border p-3 sm:p-4">
          <p className="text-sm text-muted-foreground">确认后将在 {checked.shopDomain} 创建草稿，暂不发布到在线商店。</p>
          <ShopifyDraftDetails draft={checked}/>
          <div className="flex flex-wrap gap-2">
          <Button disabled={locked||!canSubmit} onClick={()=>void run(signal=>confirmDraft(view,draftPreview,signal))}>{checked.initialInventory?"确认创建 Shopify 草稿并设置首次库存":"确认创建草稿"}</Button>
          <Button variant="outline" disabled={busy} onClick={()=>setDraftPreview(undefined)}>返回核对</Button>
          </div>
        </div>:null}
        {view.draftCanContinue&&canSubmit?<Button disabled={locked}
          onClick={()=>void run(signal=>continueOriginal("draft",signal))}>继续保存原草稿</Button>:null}
        {staged("draft")&&!originalDraft&&!view.draftCanContinue&&!checking?<p role="status">{draftAttempt==="not_sent"?"原草稿未发送。":draftAttempt==="failed_definitive"?"草稿创建失败，请核对商品资料。":draftAttempt==="cancelled"?"草稿创建已取消。":"草稿创建结果待确认，请查看最新状态。"}</p>:null}
        {hasResult ? <div ref={resultBlock} className="scroll-my-3"><ChatShopifyResult draft={originalDraft} target={validTarget ? target : undefined}
          channel={view.channel} awaitingPublish={staged("publish")} busy={busy} refresh={refreshListing}/></div> : null}
        {!draftOnlyGoal&&<>
        {awaitingRepair&&!view.channel?<div role="status" className="space-y-2 rounded-xl border p-4 text-sm">
          {view.repair?.state==="stopped"?<p>加入系列的操作已停止，没有发布。请核对店铺权限和商品资料。</p>:<>
            <p>{view.repair?.state==="unobserved"?"尚未查到加入系列的回执。":"加入系列的结果仍待核实。"}请查询原操作，暂时无法发布。</p>
            {canSubmit?<Button variant="outline" disabled={locked} onClick={()=>void run(async signal=>{
              await requestAIWorkbench({route:"message-listing-continue",method:"POST",path:`${path}/delivery-recheck`,scope,signal});
              await read(signal);
            })}>查询加入结果</Button>:null}
          </>}
        </div>:null}
        {view.repair?.state==="complete"&&!view.channel&&!channelPreview?<p role="status">已核实本次加入系列的结果。请重新核对配送，再确认发布。</p>:null}
        {!awaitingRepair&&!uncertain&&originalDraft&&(!originalDraft.shopifyStatus||originalDraft.shopifyStatus.status==="DRAFT")&&(originalDraft.shopifyInventory?.verified||!originalDraft.shopifyInventory&&!target?.shopify.initialInventory)&&!channelPreview&&!staged("publish")&&!view.channel&&canSubmit?<ShopifyDelivery {...deliveryChoice} initial={deliveryChoice.initial??view.repair?.destination} key={authorizationKey+originalDraft.receiptId+(view.repair?.state??"")}
          messagePath={path} onRepair={input=>void run(signal=>save("delivery_repair",input,signal))} scope={scope} disabled={locked}
          draft={{sourceId:originalDraft.sourceId,storeId:originalDraft.storeId,receiptId:originalDraft.receiptId!}}
          onReady={delivery=>void run(async signal=>{
          const value=await previewShopifyChannel(scope,{sourceId:originalDraft.sourceId,storeId:originalDraft.storeId,receiptId:originalDraft.receiptId!,delivery},signal);
          if (value.productId!==originalDraft.shopify?.id) throw new Error("changed draft");
          setChannelPreview(value);
        })}/>:null}
        {channelPreview&&!staged("publish")?<div className="space-y-3 rounded border p-4">
          <DeliverySummary proof={channelPreview.delivery}/><p>{channelPreview.title} · {channelPreview.shopDomain} · 在线商店</p>
          <Button disabled={locked||!canSubmit} onClick={()=>void run(signal=>{
            const {sourceId,storeId,receiptId,previewHash,expiresAt}=channelPreview;
            setChannelPreview(undefined);
            return save("publish",{sourceId,storeId,receiptId,previewHash,expiresAt,...(channelPreview.delivery?{delivery:channelPreview.delivery}:{})},signal);
          })}>确认发布到在线商店</Button>
          <Button variant="outline" disabled={busy} onClick={()=>setChannelPreview(undefined)}>保留草稿</Button>
        </div>:null}
        {view.channel?.recoveryAvailable&&staged("publish")&&canSubmit&&!recoveryPreview?<Button disabled={locked} onClick={()=>void run(async signal=>{
          const preview=await requestAIWorkbench({route:"message-listing-recovery-preview",method:"POST",path:`${path}/resume-publication-preview`,scope,signal});
          if (preview.productId!==view.channel?.productId || preview.publicationId!==view.channel.publicationId ||
            preview.receiptId!==view.channel.receiptId || preview.storeId!==view.storeId) throw new Error("changed draft");
          setRecoveryPreview(preview);
        })}>核对发布信息</Button>:null}
        {recoveryPreview&&view.channel?.recoveryAvailable&&canSubmit?<div className="space-y-3 rounded border p-4">
          <DeliverySummary proof={recoveryPreview.delivery} check={recoveryPreview.deliveryCheck}/><p>{recoveryPreview.title} · {recoveryPreview.shopDomain} · 在线商店</p>
          <p>商品已激活。确认后只发布到在线商店。</p>
          <Button disabled={locked} onClick={()=>void run(async signal=>{
            const {previewHash,expiresAt}=recoveryPreview;
            setRecoveryPreview(undefined);
            await confirmChannelRecovery(crypto.randomUUID(),previewHash,expiresAt,signal);
          })}>确认发布到在线商店</Button>
        </div>:null}
        {recoveryContinuation&&staged("publish")&&canSubmit?<Button disabled={locked} onClick={()=>void run(signal=>{
          const {key,previewHash,expiresAt}=recoveryContinuation;
          return confirmChannelRecovery(key,previewHash,expiresAt,signal);
        })}>继续已确认的发布</Button>:null}
        {!view.channel?.published&&view.channel?.canContinue&&view.channel.continuation&&canSubmit?
          <Button disabled={locked} onClick={()=>void run(async signal=>{
            if (staged("publish")) {
              await continueOriginal("publication",signal);
              return;
            }
            if (view.channel?.continuation) await save("publish",view.channel.continuation,signal);
          })}>继续发布到在线商店</Button>:null}
        </>}
      </>:null}
    </div>
  </section>;
}
