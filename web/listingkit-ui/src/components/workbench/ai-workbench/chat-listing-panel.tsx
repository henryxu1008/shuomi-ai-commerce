"use client";
import {useDeliveryChoice,ShopifyDelivery,DeliverySummary,type DeliveryProof} from "./shopify-delivery";

import {useEffect,useEffectEvent,useImperativeHandle,useLayoutEffect,useRef,useState,type Ref} from "react";
import Link from "next/link";
import {useRouter} from "next/navigation";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Select} from "@/components/ui/select";
import {resolveTaskSubject} from "./chat-task-selection";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {requestAIWorkbench} from "@/lib/api/ai-workbench";
import {readCollectionBatch,readCollectionItem} from "@/lib/api/product-collection";
import {fetchProductTitleProposal} from "@/lib/api/product-title-review-client";
import type {ProductTitleProposal} from "@/lib/api/product-title-review";
import {
  confirmShopifyChannel,listSupplyPreparations,listSupplySources,previewShopifyChannel,readShopifyChannel,
  readSupplyPreparation,readSupplyPublication,readSupplyPublicationStatus,readSupplySource,readSupplySavedTarget,type SupplyScope,
} from "@/lib/api/supply-chain";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {getWorkbenchStore,listWorkbenchStores,type WorkbenchStore} from "@/lib/api/workbench-stores";
import type {AITaskSubject} from "@/lib/contracts/ai-workbench";
import {canTransferItem,type CollectionItem} from "@/lib/contracts/product-collection";
import {shopifyChannelPreview,type shopifyChannelResult,type chatListingReference} from "@/lib/contracts/shopify-channel";
import {transferReceiptSchema,type ShopifySupplyTarget,type SupplyPreparation,type SupplyPublication,type SupplySourceDetail} from "@/lib/contracts/supply-chain";
import {ChatShopifyDraftEdit,editableDraft} from "./chat-shopify-draft-edit";
import {uploadPlanReceiptSchema,type UploadPlanPreview} from "@/lib/contracts/upload-plan";
import {listingStageHref} from "@/lib/workbench/listing-navigation";
import {CollectionPicker} from "../pod/collection-picker";
import {ProposalSession} from "../task-center/review-session";
import {ListingCommandFeedback} from "../listing/command-feedback";
import {ShopifyDraftEditor} from "../listing/shopify-draft";
import {awaitingChannel,ShopifySteps,useShopifyRecheck} from "./shopify-recheck";
import {ChatShopifyResult} from "./chat-shopify-result";
import {UploadPlanPanel} from "../listing/upload-plan-panel";
import {useListingCommand} from "../listing/use-listing-command";


type References = z.infer<typeof chatListingReference>;
type TaskLink = {id:string;itemId:string};
type ChannelResult = z.infer<typeof shopifyChannelResult>;
type Preview = z.infer<typeof shopifyChannelPreview>;
type ReleaseReference = NonNullable<References["release"]>["preview"];
export type RevealChatListing = (saved?:{itemId:string;storeId?:string})=>void;
type Props = {
  imagesAvailable?:boolean; changedProduct?:{itemId:string};
  reveal?:Ref<RevealChatListing>; externalTrigger?:boolean;
  scope:SupplyScope;conversationId:string;authorizationKey:string;enabled:boolean;
  onRecheckOpened?:(messageId:string)=>void;
  onListingChange?:(listing?:{title:string;publishedItemId?:string})=>void;titleTasks:readonly TaskLink[];beginSelection?:()=>()=>boolean;onPrepareTitle?: (subject:AITaskSubject)=>void;
};

export function ChatListingPanel({imagesAvailable=false,changedProduct,reveal,externalTrigger,scope,conversationId,authorizationKey,enabled,titleTasks,beginSelection,onPrepareTitle,onListingChange,onRecheckOpened}:Props) {
  const context = useWorkbenchContext();
  const router = useRouter();
  const key = JSON.stringify(["chat-listing",scope.organizationId,scope.userId,context.effectiveMemberId,conversationId]);
  const [expanded,setExpanded] = useState(false);
  const [refs,setRefs] = useState<References>({});
  const [referenceState,setReferenceState]=useState<"loading"|"ready"|"failed">("loading");
  const [readAttempt,retryReference]=useState(0);
  const ready=referenceState==="ready";
  const open=ready&&expanded;
  const heading=useRef<HTMLHeadingElement>(null);
  const [focusRequest,requestFocus]=useState(0);
  const prepareTitle=useRef(onPrepareTitle);
  useLayoutEffect(()=>{prepareTitle.current=onPrepareTitle},[onPrepareTitle]);
  const selecting=useRef<AbortController|null>(null);
  const transferRead=useRef<AbortController|null>(null);
  useLayoutEffect(()=>()=>{selecting.current?.abort();transferRead.current?.abort()},[enabled,authorizationKey,conversationId]);
  const titleRequest=useRef<AbortController|null>(null);
  const mayPrepare=!!onPrepareTitle;
  useLayoutEffect(()=>()=>titleRequest.current?.abort(),[mayPrepare,refs.itemId]);
  useEffect(()=>{
    if(!focusRequest||!enabled)return;
    // Let the closing store dialog restore its trigger before handing focus to the panel.
    const frame=requestAnimationFrame(()=>{
      heading.current?.focus({preventScroll:true});
      heading.current?.scrollIntoView?.({block:"start"});
    });
    return ()=>cancelAnimationFrame(frame);
  },[focusRequest,referenceState,enabled]);
  const [savingReference,setSavingReference] = useState(false);
  const referenceRevision = useRef(0), referenceWrite = useRef(false);
  const referencePath = "chat/conversations/"+conversationId+"/listing";
  const [error,setError] = useState("");
  const [busy,setBusy] = useState(false);
  const [reviewLocked,setReviewLocked] = useState(false);
  const [refresh,setRefresh] = useState(0);
  const [stores,setStores] = useState<WorkbenchStore[]>([]);
  const [preparations,setPreparations] = useState<SupplyPreparation[]>([]);
  const [sources,setSources] = useState<{id:string;collectionItemId:string;title:string}[]>([]);
  const [selected,setSelected] = useState<CollectionItem>();
  const [detail,setDetail] = useState<SupplySourceDetail>();
  const [editing,setEditing] = useState(false);
  const [revisionPreview,setRevisionPreview]=useState<{key:string;view:UploadPlanPreview}>();
  const [target,setTarget] = useState<ShopifySupplyTarget>();
  const [draft,setDraft] = useState<SupplyPublication>();
  const submissionKey=JSON.stringify([key,authorizationKey,refs.planId,refs.sourceId,refs.storeId]);
  const confirmation=useRef<{key:string;hash:string;recordId:string}>(undefined);
  const [submittedDraft,setSubmittedDraft]=useState<{key:string;recordId:string}>();
  const submitted=submittedDraft?.key===submissionKey?submittedDraft:undefined;
  const [review,setReview] = useState<ProductTitleProposal>();
  const [preview,setPreview] = useState<Preview>();
  const [lookup,setLookup] = useState<{key:string;channel?:ChannelResult;unavailable?:boolean}>();
  const [status,setStatus] = useState<SupplyPublication>();
  const [statusDenied,setStatusDenied] = useState(false);
  const checkRequest = useRef<AbortController|null>(null);
  useEffect(()=>()=>checkRequest.current?.abort(),[open,enabled,authorizationKey,key,refs.sourceId,refs.storeId,refs.planId]);
  const [missingRelease,setMissingRelease] = useState<{key:string; expired:boolean}>();

  async function remember(next:References) {
    if (referenceWrite.current) return false;
    referenceWrite.current=true;
    setSavingReference(true);
    try {
      const saved=await requestAIWorkbench({route:"listing-reference-save",method:"PATCH",path:referencePath,scope,
        body:{reference:next,revision:referenceRevision.current}});
      referenceRevision.current=saved.revision;
      setRefs(saved.reference);
      return true;
    } catch {
      setError("暂时无法保存选择。请重新打开对话，核对上次已保存的刊登资料。");
      return false;
    } finally {
      referenceWrite.current=false;
      setSavingReference(false);
    }
  }

  useEffect(()=>{
    const abort=new AbortController();
    void requestAIWorkbench({route:"listing-reference-read",method:"GET",path:referencePath,scope,signal:abort.signal})
      .then(saved=>{
        if (abort.signal.aborted) return;
        referenceRevision.current=saved.revision;
        setRefs(saved.reference);
        if(Object.keys(saved.reference).length>0)setExpanded(true);
        setReferenceState("ready");
      }).catch(()=>{if(!abort.signal.aborted)setReferenceState("failed")});
    return ()=>abort.abort();
  },[referencePath,scope,readAttempt]);

  const command = useListingCommand(scope,(result,intent)=>{
    // Only a receipt for the confirmed upload starts checks. A generic refresh
    // here could replace a newer Shopify observation with just the local receipt.
    if(intent.route==="continue-upload-plan"&&confirmation.current?.key===submissionKey){
      const input=intent.command as {planId:string;previewHash:string};
      if(input.planId===refs.planId&&input.previewHash===confirmation.current.hash){
        setSubmittedDraft({key:submissionKey,recordId:confirmation.current.recordId});
        confirmation.current=undefined;
        setDraft(undefined);
        return;
      }
    }
    if (intent.route === "save-target") {setEditing(false);setRevisionPreview(undefined);}
    if (intent.route === "transfer") {
      const request = intent.command as {itemIds?:string[]};
      const receipt = transferReceiptSchema.safeParse(result);
      if (request.itemIds?.length!==1 || request.itemIds[0]!==refs.itemId || !receipt.success || receipt.data.preparation.count!==1) return;
      const preparationId = receipt.data.preparation.id;
      const revision=referenceRevision.current;
      const controller=new AbortController();
      transferRead.current?.abort();
      transferRead.current=controller;
      void listSupplySources(scope,preparationId,{limit:2},controller.signal).then(page=>{
        if(controller.signal.aborted||referenceRevision.current!==revision||referenceWrite.current)return;
        const source = page.items[0];
        if (page.total!==1 || page.items.length!==1 || !source || source.preparationId!==preparationId || source.collectionItemId!==refs.itemId || source.source.kind!=="own") throw new Error("source");
        remember({...refs,preparationId,sourceId:source.id});
      }).catch(()=>{if(!controller.signal.aborted&&referenceRevision.current===revision)setError("暂时无法读取固定的商品资料，请核对已有刊登。")});
    }
    if (intent.route === "create-upload-plan") {
      const plan = uploadPlanReceiptSchema.safeParse(result);
      if (plan.success && plan.data.plan.input.preparationId===refs.preparationId && plan.data.plan.input.storeId===refs.storeId && plan.data.plan.count===1) remember({...refs,planId:plan.data.plan.id});
    }
    setRefresh(value=>value+1);
  },()=>setRefresh(value=>value+1));

  useEffect(()=>{
    if (!open) return;
    const abort = new AbortController();
    void listWorkbenchStores({page:1,pageSize:100,status:"active"},scope.organizationId,abort.signal).then(value=>{
      if (!abort.signal.aborted) setStores(value.items.filter(store=>store.platform==="shopify"));
    }).catch(()=>{if (!abort.signal.aborted) setError("暂时无法读取已授权店铺。");});
    void listSupplyPreparations(scope,{limit:50},abort.signal).then(value=>{if (!abort.signal.aborted) setPreparations(value.items);}).catch(()=>{});
    return ()=>abort.abort();
  },[scope,open]);
  useEffect(()=>{
    if (!refs.preparationId || refs.sourceId) return;
    const abort = new AbortController();
    void listSupplySources(scope,refs.preparationId,{limit:12},abort.signal).then(async value=>{
      const items = await Promise.all(value.items.filter(source=>source.source.kind==="own").map(async source=>{
        const detail=await readSupplySource(scope,source.id,abort.signal);
        return {id:source.id,collectionItemId:source.collectionItemId,title:detail.product.title||"未命名商品"};
      }));
      if (!abort.signal.aborted) setSources(items);
    }).catch(()=>{if (!abort.signal.aborted) setError("暂时无法读取本批商品。");});
    return ()=>abort.abort();
  },[scope,refs.preparationId,refs.sourceId]);
  useEffect(()=>{
    if(!refs.itemId||refs.sourceId||selected?.id===refs.itemId)return;
    const controller=new AbortController();
    void readCollectionItem(scope,refs.itemId,controller.signal).then(({item})=>{
      if(controller.signal.aborted)return;
      if(item.source.kind!=="own"||item.id!==refs.itemId)throw new Error("item");
      setSelected(item);
    }).catch(()=>{if(!controller.signal.aborted)setError("无法核对原商品，请重新打开会话。")});
    return ()=>controller.abort();
  },[scope,refs.itemId,refs.sourceId,selected?.id]);
  const updated=changedProduct?.itemId===refs.itemId?changedProduct:undefined;
  const acceptPublication=useEffectEvent((publication:SupplyPublication)=>{
    // An initial load or a title refresh can outlive the draft confirmation.
    if(!submitted||refs.release)setDraft(publication);
  });
  useEffect(()=>{
    if (!refs.sourceId || !refs.storeId) return;
    const abort = new AbortController(), sourceId=refs.sourceId, storeId=refs.storeId;
    void Promise.all([
      readSupplySource(scope,sourceId,abort.signal),
      readSupplySavedTarget(scope,sourceId,storeId,abort.signal).catch(e=>{if (e instanceof SupplyAPIError && e.status===404) return undefined;throw e;}),
      readSupplyPublication(scope,sourceId,storeId,abort.signal),
    ]).then(([source,saved,publication])=>{
      if (abort.signal.aborted) return;
      if(source.source.id!==sourceId||source.source.collectionItemId!==refs.itemId||source.source.preparationId!==refs.preparationId||source.source.source.kind!=="own")throw new Error("source");
      setDetail(source);setTarget(saved && "shopify" in saved?saved:undefined);acceptPublication(publication);
    }).catch(()=>{if (!abort.signal.aborted) {setDetail(undefined);setError("暂时无法读取这件商品和店铺的原刊登记录。");}});
    return ()=>abort.abort();
  },[scope,refs.sourceId,refs.storeId,refs.itemId,refs.preparationId,refresh,updated]);

  const taskId = titleTasks.find(task=>task.itemId===refs.itemId)?.id;
  useEffect(()=>{
    if (!taskId) return;
    const abort = new AbortController();
    void (async()=>{
      let reviewId: string|undefined;
      if (taskId) {
        const response = await requestAIWorkbench({route:"task-read",method:"GET",path:"tasks/"+taskId,scope,signal:abort.signal});
        if (response.task.conversationId!==conversationId || response.task.taskSelection?.subject.id!==refs.itemId) return;
        reviewId = response.task.reviewId;
      }
      if (!reviewId) return;
      const value = await fetchProductTitleProposal({organizationId:scope.organizationId,proposalId:reviewId,signal:abort.signal});
      if (!abort.signal.aborted) setReview(value);
    })().catch(()=>{if (!abort.signal.aborted) setError("暂时无法查询标题任务。");});
    return ()=>abort.abort();
  },[scope,refs.itemId,taskId,conversationId,refresh]);

  const store = stores.find(value=>value.id===refs.storeId);
  const source = detail && detail.source.id===refs.sourceId && detail.source.collectionItemId===refs.itemId && detail.source.preparationId===refs.preparationId && detail.source.source.kind==="own" ? detail : undefined;
  const savedTarget = target && target.source.id===refs.sourceId && target.merchant.store_id===refs.storeId ? target : undefined;
  const savedDraft = draft && draft.sourceId===refs.sourceId && draft.storeId===refs.storeId ? draft : undefined;
  const adopted = review?.state==="applied" && review.input.product_key===source?.source.source.productKey ? review : undefined;
  const appliedReceipt = source?.adopted?.applyReceiptId ?? adopted?.proposal_id;
  const needsTarget = !savedTarget || Boolean(appliedReceipt && savedTarget.applyReceiptId!==appliedReceipt);
  const canManage = enabled && context.permissions.includes("workbench.supply.manage");
  const canSubmit = enabled && context.permissions.includes("workbench.listing.submit");
  const blocked = busy || savingReference || reviewLocked || !!command.pending || command.busy || !command.ready || !ready || !canManage;
  const locked = blocked || !!refs.planId || !!refs.release;
  const draftKey=JSON.stringify([key,authorizationKey,refs.planId,savedTarget?.id,refresh]);
  const editable=canManage&&canSubmit&&refs.planId&&!refs.release&&!statusDenied&&source&&store&&savedTarget&&!needsTarget&&savedDraft
    ? {scope,source,target:savedTarget,publication:savedDraft,planId:refs.planId} : undefined;
  const revising=editable&&revisionPreview?.key===draftKey&&editableDraft(editable,revisionPreview.view)?revisionPreview.view:undefined;
  const originalDraft = savedDraft?.shopify && savedDraft.receiptId && savedDraft.recordId;
  const attempt=savedDraft?.shopifyAttemptStatus;
  // Publication reads can be empty between an accepted upload and the worker claim.
  const queued=!!submitted && (!attempt||attempt==="not_started");
  const checkingDraft = !originalDraft && !refs.release && (queued||attempt==="claimed"||attempt==="outcome_unknown");
  const displayTitle = statusDenied ? "" : savedTarget?.shopify.title || source?.product.title || (selected?.id===refs.itemId ? selected?.title : "");


  const release = refs.release;
  const productId = release?.preview.productId ?? (originalDraft ? savedDraft.shopify?.id : undefined);
  const publicationId = release?.preview.publicationId;
  const sourceId = release?.preview.sourceId ?? refs.sourceId;
  const storeId = release?.preview.storeId ?? refs.storeId;
  const receiptId = release?.preview.receiptId ?? savedDraft?.receiptId;
  const deliveryChoice=useDeliveryChoice(JSON.stringify([authorizationKey,scope.organizationId,scope.userId,conversationId,receiptId]));
  const lookupKey = JSON.stringify([sourceId,storeId,receiptId,productId,publicationId,refresh]);
  const current = lookup?.key===lookupKey ? lookup : undefined;
  const channel = current?.channel;
  const publishedDraft = channel?.published && originalDraft && savedDraft?.receiptId===receiptId &&
    savedDraft.sourceId===sourceId && savedDraft.storeId===storeId && savedDraft.shopify?.id===productId;
  const publishedItemId = publishedDraft && !statusDenied && source?.source.source.kind==="own" &&
    source.source.collectionItemId===refs.itemId ? refs.itemId : undefined;
  useLayoutEffect(()=>{
    if (!ready || !open || !onListingChange) return;
    onListingChange({title:displayTitle || "Shopify 商品刊登",publishedItemId});
    return ()=>onListingChange();
  },[ready,open,displayTitle,publishedItemId,onListingChange]);
  const checkedDraft = status && status.sourceId===sourceId && status.storeId===storeId &&
    status.receiptId===receiptId && status.shopify?.id===productId ? status : undefined;
  useEffect(()=>{
    if (!sourceId || !storeId || !receiptId || !productId) return;
    const abort = new AbortController();
    void readShopifyChannel(scope,{sourceId,storeId,receiptId,publicationId},abort.signal)
      .then(result=>{
        if (abort.signal.aborted) return;
        if (result.sourceId!==sourceId || result.storeId!==storeId || result.receiptId!==receiptId ||
          result.productId!==productId || publicationId && result.publicationId!==publicationId) throw new Error("publication");
        setMissingRelease(undefined);
        setLookup({key:lookupKey,channel:result});
      })
      .catch(e=>{
        if (abort.signal.aborted) return;
        const absent = e instanceof SupplyAPIError && e.status===404;
        setLookup({key:lookupKey,unavailable:!absent});
        setMissingRelease(absent && release ? {key:release.key,expired:Date.parse(release.preview.expiresAt)<=Date.now()} : undefined);
      });
    return ()=>abort.abort();
  },[scope,release,sourceId,storeId,receiptId,productId,publicationId,lookupKey]);

  async function checkStatus(refreshChannel=true) {
    if (!sourceId || !storeId || checkRequest.current) return;
    const controller = new AbortController();
    checkRequest.current=controller;
    setPreview(undefined);
    setStatus(undefined);
    try {
      const result=await readSupplyPublicationStatus(scope,sourceId,storeId,controller.signal,receiptId);
      if (controller.signal.aborted) return;
      if(!receiptId&&submitted&&result.receiptId&&result.recordId!==submitted.recordId){
        setStatusDenied(true);
        setError("查到的草稿与本次确认的商品资料不一致，请核对原刊登记录。");
        return;
      }
      if (receiptId && (result.receiptId!==receiptId || result.shopify?.id!==productId)) throw new Error("receipt");
      setStatusDenied(false);
      if (originalDraft) setStatus(result);
      else setDraft(result);
    } catch (failure) {
      if (!controller.signal.aborted && failure instanceof SupplyAPIError && [401,403,404].includes(failure.status)) {
        setStatusDenied(true);
        setError("暂时无法查看这件商品，请检查店铺权限后再查询。");
        return;
      }
      if (!refreshChannel) {
        if (!controller.signal.aborted) setError("暂时无法核对商品详情，请点击「查看最新状态」重试。");
        return;
      }
      throw failure;
    } finally {
      checkRequest.current=null;
      if (!controller.signal.aborted && refreshChannel && productId) setRefresh(value=>value+1);
    }
  }

  const listingContext = {preparation:refs.preparationId,store:refs.storeId,plan:refs.planId,mode:"platform" as const};

  async function run(action:()=>Promise<void>) {
    setBusy(true);setError("");
    try { await action(); }
    catch (e) {
      setError(e instanceof SupplyAPIError && e.code==="OUTCOME_UNKNOWN" ? "结果待确认，请查看最新状态。" :
        e instanceof SupplyAPIError && e.code==="NOT_READY" ? "请核对商品资料、店铺授权、在线商店渠道及开发店发布窗口。" : "操作暂未完成，请重新核对商品和店铺。");
    } finally { setBusy(false); }
  }

  // A confirmed publication needs one detail read per receipt, not another channel lookup.
  const publishedKey=enabled && ready && open && !statusDenied && publishedDraft
    ? JSON.stringify([sourceId,storeId,receiptId,productId]) : undefined;
  const lastPublishedRead=useRef<string|undefined>(undefined);
  const readPublished=useEffectEvent(()=>{
    if (!publishedKey || lastPublishedRead.current===publishedKey || busy || checkRequest.current) return;
    lastPublishedRead.current=publishedKey;
    if (!checkedDraft) void run(()=>checkStatus(false));
  });
  useEffect(()=>{
    if (!publishedKey || busy) return;
    let cancelled=false;
    queueMicrotask(()=>{if (!cancelled) readPublished();});
    return ()=>{cancelled=true;};
  },[publishedKey,busy]);

  useImperativeHandle(reveal,()=>saved=>{
    if(!enabled)return;
    setExpanded(true);
    requestFocus(value=>value+1);
    if(!saved || selecting.current)return;
    if(!ready || blocked){
      setError("请先完成当前操作，再从商品卡继续。");
      return;
    }
    if((refs.itemId && refs.itemId!==saved.itemId) || (!refs.itemId && refs.preparationId) ||
      (saved.storeId && refs.storeId && refs.storeId!==saved.storeId)){
      setError("当前会话已有其他刊登选择，已保留原记录。请核对商品和店铺。");
      return;
    }
    if(refs.itemId===saved.itemId && (!saved.storeId || refs.storeId===saved.storeId)){
      setError("");
      setRefresh(value=>value+1);
      return;
    }
    if(locked || refs.sourceId || refs.preparationId){
      setError("请在原刊登记录中核对商品和店铺。");
      return;
    }
    const controller=new AbortController();
    selecting.current=controller;
    void run(async()=>{
      try {
        const {item}=await readCollectionItem(scope,saved.itemId,controller.signal);
        if(controller.signal.aborted)return;
        if(item.source.kind!=="own" || item.id!==saved.itemId)throw new Error("item");
        if(saved.storeId){
          const target=await getWorkbenchStore(saved.storeId,scope.organizationId);
          if(controller.signal.aborted)return;
          if(target.id!==saved.storeId || target.platform!=="shopify" || target.recordStatus!=="active" || target.connectionStatus!=="connected"){
            setError("请先关联一家已连接的 Shopify 店铺。");
            return;
          }
        }
        if(await remember({itemId:item.id,storeId:refs.storeId??saved.storeId}))setSelected(item);
      } finally {
        selecting.current=null;
      }
    });
  });

  async function chooseProduct(item:CollectionItem) {
    if (locked || item.source.kind!=="own") return;
    if (await remember({itemId:item.id,storeId:refs.storeId})) {setSelected(item);setReview(undefined);setLookup(undefined);setPreview(undefined);}
  }

  async function productSelectionForTitle() {
    if (!refs.itemId || !onPrepareTitle) return;
    if(selecting.current)return;
    const controller=new AbortController();
    const isLatest=beginSelection?.();
    selecting.current=titleRequest.current=controller;
    try{
      const value=await resolveTaskSubject(scope,{kind:"own_product",id:refs.itemId},controller.signal);
      if(!controller.signal.aborted&&(!isLatest||isLatest()))prepareTitle.current?.(value);
    }finally{selecting.current=titleRequest.current=null}
  }

  async function prepareProduct() {
    if (!refs.itemId || selected?.id!==refs.itemId) return;
    const batch = await readCollectionBatch(scope,selected.batchId);
    const {item} = await readCollectionItem(scope,refs.itemId);
    if (item.id!==refs.itemId || item.source.kind!=="own" || batch.id!==selected.batchId ||
        item.revision!==selected.revision || item.source.publicationId!==selected.source.publicationId ||
        item.source.version!==selected.source.version || !canTransferItem(batch,item)) throw new Error("item");
    void command.execute("transfer",{batchId:batch.id,expectedRevision:batch.revision,itemIds:[item.id]});
  }

  async function createPlan() {
    if (!source || source.contentChanged || !store || !savedTarget || refs.planId || originalDraft || appliedReceipt && savedTarget.applyReceiptId!==appliedReceipt) return;
    const preparation = await readSupplyPreparation(scope,source.source.preparationId);
    void command.execute("create-upload-plan",{preparationId:preparation.id,expectedRevision:preparation.revision,
      storeId:store.id,sourceIds:[source.source.id],rule:"standard",publicationMode:"platform_draft"});
  }

  async function prepareChannel(delivery?:DeliveryProof) {
    if (!source || !store || !savedDraft?.receiptId) return;
    const value = await previewShopifyChannel(scope,{sourceId:source.source.id,storeId:store.id,receiptId:savedDraft.receiptId,delivery});
    if (value.productId!==savedDraft.shopify?.id) throw new Error("product");
    setPreview(value);
  }

  async function publish(value:ReleaseReference) {
    const {sourceId,storeId,receiptId,previewHash,expiresAt,productId,publicationId}=value;
    const saved=refs.release?.preview;
    if (saved && (saved.sourceId!==sourceId || saved.storeId!==storeId || saved.receiptId!==receiptId ||
      saved.productId!==productId || saved.publicationId!==publicationId)) throw new Error("publication");
    const retained=saved?.previewHash===previewHash && saved.expiresAt===expiresAt ? refs.release : undefined;
    const release=retained ?? {key:crypto.randomUUID(),preview:{sourceId,storeId,receiptId,previewHash,expiresAt,productId,publicationId,...(value.delivery?{delivery:value.delivery}:{})}};
    if (!retained && !await remember({...refs,release})) return;
    const v=release.preview;
    setStatus(undefined);
    const result = await confirmShopifyChannel(scope,{sourceId:v.sourceId,storeId:v.storeId,receiptId:v.receiptId,previewHash:v.previewHash,expiresAt:v.expiresAt,...(v.delivery?{delivery:v.delivery}:{})},release.key);
    if (result.productId!==v.productId || result.publicationId!==v.publicationId) throw new Error("publication");
    setPreview(undefined);setMissingRelease(undefined);setLookup({key:lookupKey,channel:result});
  }

  function confirmPublication(value:ReleaseReference) {
    return run(async()=>{
      try {
        await publish(value);
      } catch (failure) {
        // The result card reconciles the saved confirmation and reports uncertainty.
        if (!(failure instanceof SupplyAPIError) || failure.code!=="OUTCOME_UNKNOWN") throw failure;
      } finally {
        setRefresh(n=>n+1);
      }
    });
  }

  const pendingChannel=!!release&&awaitingChannel(channel);
  const checkingStock=originalDraft && !release && !channel && !current?.unavailable && savedTarget?.id===savedDraft?.recordId &&
    !!savedTarget?.shopify.initialInventory && !savedDraft?.shopifyInventory && !checkedDraft;
  const checking=useShopifyRecheck(ready&&open&&enabled&&!statusDenied&&(checkingDraft||checkingStock||pendingChannel)
    ?JSON.stringify([authorizationKey,key,sourceId,storeId,release?.key,checkingDraft&&submitted?submitted.key:savedDraft?.shopifyAttemptId,receiptId]):undefined,async()=>{
      if(busy||checkRequest.current)return false;
      if(checkingDraft || (checkingStock && current))await run(checkStatus);
      else if(pendingChannel&&current&&!current.unavailable)setRefresh(value=>value+1);
    },checkingDraft&&attempt!=="outcome_unknown");
  const canUseTitle = canManage && !!refs.itemId && !!onPrepareTitle && !originalDraft && !checkingDraft && !refs.release && !refs.planId;
  if (!ready) {
    if(!enabled||!expanded&&(externalTrigger||referenceState==="loading"))return null;
    return <Card className="grid gap-2 p-4">
      <h2 tabIndex={-1} ref={heading}>商品刊登</h2>
      {referenceState==="failed"?<>
        <p role="alert">暂时无法读取本次会话的刊登资料。</p>
        <Button type="button" variant="outline" onClick={()=>{
          requestFocus(value=>value+1);
          setExpanded(true);
          setReferenceState("loading");
          retryReference(value=>value+1);
        }}>重新读取刊登资料</Button>
      </>:<p role="status">正在读取刊登资料…</p>}
    </Card>;
  }
  if (externalTrigger && !open && !error) return null;
  return <Card className="grid min-w-0 grid-cols-1 gap-3 p-4 [overflow-wrap:anywhere]">
    <div className="flex items-center justify-between gap-3"><h2 ref={heading} tabIndex={-1} className="scroll-mt-6 font-semibold">商品刊登</h2>
      {!open ? <Button variant="outline" onClick={()=>setExpanded(true)}>在对话中准备刊登</Button> : null}</div>
    {error ? <p role="alert">{error}</p> : null}
    {open ? <>
      <ShopifySteps stage={channel?.published?3:originalDraft||release?2:refs.planId||checkingDraft?1:0}/>
      {checking?<p role="status">正在自动核对 Shopify 结果，请勿重复提交。</p>:null}
      <ListingCommandFeedback state={command} chat/>
      {refs.planId || originalDraft || release ? <p className="text-sm text-muted-foreground">{store?.name || "Shopify"}{displayTitle && (!originalDraft || savedTarget?.id!==savedDraft?.recordId) ? " · "+displayTitle : ""}</p> :
      <label className="grid gap-1 text-sm">目标店铺
        <Select value={refs.storeId??""} disabled={locked} onChange={async e=>{
          if (await remember({...refs,storeId:e.target.value||undefined})) {setTarget(undefined);setEditing(false);setDraft(undefined);setPreview(undefined);setLookup(undefined);}
        }}>
          <option value="">选择已授权店铺</option>{stores.map(value=><option key={value.id} value={value.id}>{value.name}</option>)}
        </Select>
      </label>}
      {!refs.sourceId ? <>
        {refs.itemId ? <div className="flex flex-wrap items-center gap-2">
          <p>{selected?.id===refs.itemId && selected.title || "已选择自有商品"}</p>
          <Button variant="outline" disabled={locked} onClick={()=>void remember({storeId:refs.storeId}).then(ok=>{if(ok){setSelected(undefined);setReview(undefined);}})}>更换商品</Button>
        </div> : <CollectionPicker scope={scope} authorizationKey={authorizationKey} kind="product" disabled={locked}
          isEligible={item=>item.source.kind==="own"} onSelect={item=>void chooseProduct(item)} emptyMessage="还没有已保存的自有商品。"/>}
        <div className="flex flex-wrap gap-2">
          {canUseTitle ? <Button variant="outline" disabled={blocked} onClick={()=>void run(productSelectionForTitle)}>在对话中准备英文标题</Button> : null}
          {refs.itemId ? <Button disabled={blocked||selected?.id!==refs.itemId} onClick={()=>void run(prepareProduct)}>使用这件商品</Button> : null}
        </div>
        <details><summary>继续已有刊登或草稿</summary>
          <label className="grid gap-1 text-sm">选择已有刊登
            <Select value={refs.preparationId??""} disabled={locked} onChange={e=>remember({preparationId:e.target.value||undefined,storeId:refs.storeId})}>
              <option value="">请选择</option>{preparations.map(value=><option key={value.id} value={value.id}>{value.name}</option>)}
            </Select>
          </label>
          {sources.map(value=><Button key={value.id} variant="outline" disabled={locked} onClick={()=>void remember({...refs,sourceId:value.id,itemId:value.collectionItemId}).then(saved=>{if (saved) setReview(undefined);})}>{value.title}</Button>)}
        </details>
      </> : null}
      {source && canUseTitle ? <Button variant="outline" disabled={blocked} onClick={()=>void run(productSelectionForTitle)}>在对话中准备英文标题</Button> : null}
      {taskId && !originalDraft && !release ? <Button variant="outline" disabled={busy} onClick={()=>setRefresh(value=>value+1)}>查看标题进度</Button> : null}
      {review && !originalDraft ? <details open={review.state!=="applied"}><summary>标题审核</summary>
        <ProposalSession key={review.proposal_id} proposalId={review.proposal_id} organizationId={scope.organizationId}
          scope={key} userId={scope.userId} roles={[...context.roles]} permissions={[...context.permissions]} onLocked={setReviewLocked}
          onDenied={()=>setError("当前权限无法读取标题审核。")} onChanged={()=>setRefresh(value=>value+1)}
          interactionLocked={!canManage||busy||command.busy||!!command.pending}/>
      </details> : null}
      {refs.sourceId && !originalDraft && !checkingDraft && !refs.planId && !refs.release ? <Button variant="outline" disabled={blocked} onClick={()=>void run(async()=>{
        if (await remember({storeId:refs.storeId})) {setSelected(undefined);setEditing(false);setReview(undefined);}
      })}>更换商品</Button> : null}
      {source?.contentChanged && !originalDraft ? <p role="status">商品资料已有变化。请从已保存商品重新选择当前版本，再准备刊登。</p> : null}
      {source && !source.contentChanged && store && !originalDraft && !release && !checkingDraft && (!refs.planId || needsTarget) ? <>
        {refs.planId && needsTarget ? <p role="status">商品已采用新资料。请保存并重新核对 Shopify 草稿。</p> : null}
        {!imagesAvailable&&<p className="text-sm text-muted-foreground">图片优化暂未开启，可先核对商品资料和已有图片。</p>}
        <ShopifyDraftEditor imagesAvailable={imagesAvailable&&!locked} key={JSON.stringify([source.source.id,store.id,savedTarget?.id,source.adopted?.version,appliedReceipt])} scope={scope} source={source}
          storeId={store.id} storeName={store.name} existing={savedTarget} appliedProposal={adopted} chat saved={!needsTarget && !editing} onEdit={()=>setEditing(true)} inventoryRevision={refresh} command={command} disabled={blocked}/>
        {savedTarget && !editing && !refs.planId ? <Button disabled={blocked || needsTarget}
          onClick={()=>void run(createPlan)}>核对 Shopify 草稿资料</Button> : null}
      </> : null}
      {refs.planId && !originalDraft && !release && !checkingDraft && !editing ? revising && editable && store ?
        <ChatShopifyDraftEdit key={draftKey} {...editable} storeName={store.name} view={revising} blocked={blocked} command={command}
          onClose={stale=>{
            setRevisionPreview(undefined);
            if(stale){
              setError("无法确认原刊登资料和提交状态，未保存修改。请重新预览并核对。");
              setRefresh(value=>value+1);
            }
          }}/> :
        <UploadPlanPanel chat scope={scope} storePlatform="shopify" storeName={store?.name}
        draftEdit={editable?{allowed:view=>editableDraft(editable,view),open:view=>{setError("");setRevisionPreview({key:draftKey,view})}}:undefined}
        planId={refs.planId} reload={refresh} command={command} blocked={blocked} canSubmit={canSubmit}
        onOpen={()=>undefined} onLoaded={()=>undefined}
        onDraftConfirm={({plan,items,hash})=>{
          const line=items[0];
          confirmation.current=plan.id===refs.planId&&plan.input.storeId===refs.storeId&&plan.input.preparationId===refs.preparationId&&
            line&&line.item.sourceId===refs.sourceId&&line.facts.target.recordId
            ?{key:submissionKey,hash,recordId:line.facts.target.recordId}:undefined;
        }}
        onRecheck={onRecheckOpened && source?.adopted && !statusDenied && !savedDraft?.shopifyAttemptId ? plan=>void run(async()=>{
          const result=await requestAIWorkbench({route:"listing-recheck",method:"POST",path:referencePath+"/recheck",scope,
            body:{planId:plan.id,revision:plan.revision}});
          onRecheckOpened(result.messageId);
        }) : undefined}
        onItem={()=>router.push(listingStageHref("missing",listingContext))}
        onOperation={operation=>router.push(listingStageHref("waiting",{...listingContext,operation}))}
        onReview={(_,operation)=>router.push(listingStageHref("review",{...listingContext,operation}))}/> : null}
      {!checking && checkingDraft && !statusDenied ? <p role="status">草稿创建结果待确认，请查看草稿状态。</p> : null}
      {!originalDraft && !release && savedDraft?.shopifyAttemptStatus==="not_sent" && refs.planId ? <div className="flex flex-wrap items-center gap-2">
        <p role="status">上次草稿没有发送。请前往商品刊登页面重新核对，再确认创建。</p>
        <Button asChild variant="outline"><Link href={listingStageHref("waiting",{...listingContext,plan:undefined})}>打开刊登页面</Link></Button>
      </div> : null}
      {source && store && !originalDraft && !release && (refs.planId || checkingDraft || savedDraft?.shopifyAttemptId) ?
        <Button variant="ghost" disabled={busy} onClick={()=>void run(checkStatus)}>查看草稿状态</Button> : null}
      {statusDenied && (originalDraft || release) ? <Button variant="outline" disabled={busy} onClick={()=>void run(checkStatus)}>查看最新状态</Button> :
        originalDraft || release ? <ChatShopifyResult resultId={publishedItemId?"chat-published-result":undefined} draft={checkedDraft ?? (savedDraft?.shopify?.id===productId ? savedDraft : undefined)}
        target={savedTarget} channel={channel} awaitingPublish={!!release||!!current?.unavailable} loading={!current}
        busy={busy} refresh={()=>void run(checkStatus)}/> : null}
      {!statusDenied && originalDraft && ((checkedDraft??savedDraft)?.shopifyInventory?.verified || !(checkedDraft??savedDraft)?.shopifyInventory&&!savedTarget?.shopify.initialInventory) && source && store && !release && current && !current.unavailable && !channel && !preview ?
        <ShopifyDelivery {...deliveryChoice} key={authorizationKey+savedDraft.receiptId} scope={scope} disabled={busy||!canSubmit} draft={{sourceId:source.source.id,storeId:store.id,receiptId:savedDraft.receiptId!}} onReady={delivery=>void run(()=>prepareChannel(delivery))}/> : null}
      {!statusDenied && preview && !refs.release && current && !current.unavailable && !channel ? <div className="grid gap-2 rounded border p-3">
        <DeliverySummary proof={preview.delivery}/><p>{preview.title} · {preview.shopDomain} · 在线商店</p>
        <p>确认后，商品将发布到这家店铺的在线商店。</p>
        <div className="flex flex-wrap gap-2"><Button disabled={busy || !canSubmit} onClick={()=>void confirmPublication(preview)}>确认发布到在线商店</Button>
        <Button variant="outline" disabled={busy} onClick={()=>setPreview(undefined)}>保留草稿</Button></div>
      </div> : null}
      {!statusDenied && current && !current.unavailable && !channel?.published && (channel?.continuation || release && !channel && missingRelease?.key===release.key) ? <div className="flex flex-wrap gap-2">
        {channel?.continuation && canSubmit ? <Button disabled={busy} onClick={()=>void confirmPublication({...channel.continuation!,productId:channel.productId,publicationId:channel.publicationId})}>继续发布到在线商店</Button> : null}
        {!channel && refs.release && missingRelease?.key===refs.release.key && canSubmit ?
          missingRelease.expired ? <Button variant="outline" disabled={busy} onClick={async()=>{
            if (await remember({...refs,release:undefined})) {setMissingRelease(undefined);setPreview(undefined);setError("");}
          }}>重新核对发布资料</Button> :
            <Button disabled={busy} onClick={()=>void confirmPublication(refs.release!.preview)}>继续已确认的发布</Button> : null}
      </div> : null}
    </> : null}
  </Card>;
}
