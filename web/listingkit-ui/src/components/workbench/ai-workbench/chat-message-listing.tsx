"use client";

import {useCallback,useEffect,useMemo,useRef,useState} from "react";
import type {z} from "zod";
import {Button} from "@/components/ui/button";
import {Select} from "@/components/ui/select";
import {AIWorkbenchError,requestAIWorkbench} from "@/lib/api/ai-workbench";
import {readCollectionBatch,readCollectionItem} from "@/lib/api/product-collection";
import {
  listSupplyPreparations,listSupplySources,previewShopifyChannel,previewUploadPlan,readSupplyPreparation,readSupplyPublication,
  readSupplySavedTarget,readSupplySource,readSupplyTargetRecord,readUploadPlan,type SupplyScope,
} from "@/lib/api/supply-chain";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {listWorkbenchStores,type WorkbenchStore} from "@/lib/api/workbench-stores";
import type {MessageListingStage,messageListingBind,messageListingView} from "@/lib/contracts/chat-message-listing";
import type {CollectionItem} from "@/lib/contracts/product-collection";
import type {shopifyChannelPreview} from "@/lib/contracts/shopify-channel";
import type {ShopifySupplyTarget,SupplyPreparation,SupplyPublication,SupplySourceDetail} from "@/lib/contracts/supply-chain";
import type {UploadPlanPreview} from "@/lib/contracts/upload-plan";
import {ShopifyDraftEditor,ShopifyDraftResult} from "../listing/shopify-draft";
import {ShopifyDraftDetails} from "../listing/upload-plan-panel";
import {CollectionPicker} from "../pod/collection-picker";
import {ResourceDialog} from "../resources/resource-dialog";
import styles from "./chat-message-listing.module.css";

type View = Extract<z.infer<typeof messageListingView>,{bound:true}>;
type BindInput = z.infer<typeof messageListingBind>;
type TitleChoice = {itemId:string;taskId:string;proposalId:string};

type OriginalChoice = {draft:SupplyPublication;source:SupplySourceDetail;target?:ShopifySupplyTarget};

async function readDraftTarget(scope:SupplyScope,recordId:string,sourceId:string,storeId:string,signal:AbortSignal){
  const value=await readSupplyTargetRecord(scope,recordId,signal);
  return value && "shopify" in value && value.id===recordId && value.source.id===sourceId && value.merchant.store_id===storeId ? value : undefined;
}

function canCheckOriginalPrices(source:SupplySourceDetail,target:ShopifySupplyTarget){
  return !source.contentChanged && target.effectiveVersion===(source.adopted?.version??source.source.source.version) &&
    target.applyReceiptId===source.adopted?.applyReceiptId;
}

export function ChatMessageListing({scope:actorScope,conversation,message,authorizationKey,canManage,canSubmit,title,onClose,onChanged}:{
  scope:SupplyScope;conversation:string;message:string;authorizationKey:string;canManage:boolean;canSubmit:boolean;
  title?:TitleChoice;onClose:()=>void;onChanged:()=>void;
}){
  const {organizationId,userId}=actorScope;
  const scope=useMemo(()=>({organizationId,userId}),[organizationId,userId]);
  const path = `chat/conversations/${conversation}/listing/messages/${message}`;
  const [view,setView] = useState<View|null>();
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
  const [draftPreview,setDraftPreview] = useState<UploadPlanPreview>();
  const [channelPreview,setChannelPreview] = useState<z.infer<typeof shopifyChannelPreview>>();
  const [recoveryPreview,setRecoveryPreview] = useState<z.infer<typeof shopifyChannelPreview>>();
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState("");
  const [selectionOpen,setSelectionOpen] = useState(false);
  const [refresh,setRefresh] = useState(0);
  const active = useRef(false);
  const keys = useRef(new Map<string,{payload:string;key:string}>());
  const pending = useRef<AbortController|null>(null);

  const read = useCallback(async (signal?:AbortSignal)=>{
    try {
      const result = await requestAIWorkbench({route:"message-listing-read",method:"GET",path,scope,signal});
      if (!signal?.aborted) setView(result.bound?result:null);
    } catch (failure) {
      if (!signal?.aborted) {
        setView(undefined);
        setDetails(undefined);
      }
      throw failure;
    }
  },[path,scope]);

  useEffect(()=>{
    const controller = new AbortController();
    void requestAIWorkbench({route:"message-listing-read",method:"GET",path,scope,signal:controller.signal})
      .then(result=>{if (!controller.signal.aborted) setView(result.bound?result:null);})
      .catch(()=>{if (!controller.signal.aborted) setError("暂时无法读取这条消息的刊登资料。");});
    return ()=>{controller.abort();pending.current?.abort();};
  },[path,scope]);

  const choosing = view===null;
  useEffect(()=>{
    if (!choosing) return;
    const controller = new AbortController();
    void listWorkbenchStores({page:1,pageSize:100,status:"active"},scope.organizationId,controller.signal)
      .then(value=>{if (!controller.signal.aborted) setStores(value.items.filter(store=>store.platform==="shopify"));})
      .catch(()=>{if (!controller.signal.aborted) setError("暂时无法读取已授权店铺。");});
    return ()=>controller.abort();
  },[choosing,scope.organizationId]);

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
    }).catch(()=>{if (!controller.signal.aborted) setError("暂时无法读取商品资料和价格。");});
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
        setError(unknown?"结果暂未核实，请回查原刊登。":"操作暂未完成，请重新核对商品资料及店铺权限。");
      }
    } finally {
      active.current=false;
      if (pending.current===controller) pending.current=null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  async function save(kind:MessageListingStage|"bind",body:object,signal:AbortSignal){
    const payload=JSON.stringify(body);
    const previous=keys.current.get(kind);
    const key=previous?.payload===payload?previous.key:crypto.randomUUID();
    keys.current.set(kind,{payload,key});
    const value=await requestAIWorkbench({
      route:kind==="bind"?"message-listing-bind":"message-listing-action",
      method:"POST",path:kind==="bind"?path:`${path}/${kind}`,scope,key,signal,body,
    });
    if (signal.aborted || !value.bound) return;
    setView(value);setRefresh(n=>n+1);onChanged();
    if (kind==="target") onClose();
    if (kind==="draft" || kind==="publish") await read(signal);
  }

  function bind(value:BindInput){void run(signal=>save("bind",value,signal));}
  async function continueOriginal(kind:"draft"|"publication",signal:AbortSignal){
    await requestAIWorkbench({route:"message-listing-continue",method:"POST",path:`${path}/continue-${kind}`,scope,signal});
    await read(signal);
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
    (!view.targetId || target.id===view.targetId);
  const originalDraft = view?.draft?.shopify && view.draft.receiptId ? view.draft : undefined;
  const recoveryContinuation = view?.channel?.recoveryContinuation;
  const checked = draftPreview?.items[0]?.facts.shopifyConfirmation;

  return <ResourceDialog title="核对商品刊登" closeLabel="返回原消息" onClose={onClose} locked={busy} className={styles.panel}>
    <div className="grid gap-4 px-4 pb-4">
      {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
      <Button variant="outline" disabled={busy} onClick={()=>void run(async signal=>{
        setDraftPreview(undefined);setChannelPreview(undefined);setRecoveryPreview(undefined);await read(signal);setRefresh(n=>n+1);
      })}>回查原刊登</Button>
      {view===undefined&&!error?<p role="status">正在读取商品资料…</p>:null}
      {view===null&&canManage?<>
        <label className="grid gap-1">目标店铺
          <Select value={storeId} disabled={busy} onChange={e=>{setStoreId(e.target.value);setOriginal(undefined);}}>
            <option value="">选择已授权的 Shopify 店铺</option>
            {stores.map(value=><option key={value.id} value={value.id}>{value.name}</option>)}
          </Select>
        </label>
        <CollectionPicker scope={scope} authorizationKey={authorizationKey} kind="product" disabled={busy}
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
              <p role="status">暂时无法核对原草稿的售价。你仍可查看原草稿回执。</p>}
            <Button disabled={busy} onClick={()=>{
              const {draft,source}=original;
              if (draft.receiptId) bind({itemId:source.source.collectionItemId,storeId,sourceId:draft.sourceId,draftReceiptId:draft.receiptId});
            }}>核对这份原 Shopify 草稿</Button>
          </div>:null}
        </details>
      </>:null}
      {view===null&&!canManage?<p>这条消息还没有可查的商品刊登。</p>:null}
      {view && selectedProduct ? <>
        <dl className="grid gap-2 rounded border p-3 text-sm">
          <div>
            <dt>所选商品</dt>
            <dd className="break-words font-medium">{selectedProduct.title || "已选商品"}</dd>
            {!selectedProduct.title?<dd className="break-all">商品编号 {selectedProduct.itemId}</dd>:null}
          </div>
          {storeName?<div><dt>目标店铺</dt><dd>{storeName}</dd></div>:null}
          <div><dt>所选商品版本</dt><dd>{selectedProduct.boundVersion}</dd></div>
          {selectedProduct.currentVersion && selectedProduct.currentVersion!==selectedProduct.boundVersion?
            <div><dt>当前商品版本</dt><dd>{selectedProduct.currentVersion}</dd></div>:null}
        </dl>
        {!selectedProduct.currentVersion?
          <p role="status">商品资料的当前版本暂未核实。可回查原刊登和已有回执，核实后才能继续。</p>:
          view.stale?<p role="status">商品资料或目标店铺已变化。可继续查看原回执。要使用当前资料，请从新的消息重新核对。</p>:null}
        {!view.stale&&!view.sourceId&&!staged("transfer")&&!staged("publish")&&!view.channel?
          <p role="status">尚未确认商品资料来源。</p>:null}
        {!view.sourceId&&canManage&&!staged("transfer")&&!staged("publish")&&!view.channel?<Button disabled={locked} onClick={()=>void run(async signal=>{
          const item=await readCollectionItem(scope,view.itemId,signal);
          const batch=await readCollectionBatch(scope,item.item.batchId,signal);
          await save("transfer",{batchId:batch.id,expectedRevision:batch.revision,itemIds:[view.itemId]},signal);
        })}>确认商品资料来源</Button>:null}
        {!view.sourceId&&staged("transfer")?<p role="status">商品资料待核实。</p>:null}
        {validTarget&&canManage&&!editingTarget&&!view.planId&&!originalDraft&&!staged("target")&&!view.stale?
          <Button variant="outline" disabled={locked} onClick={()=>setEditingTarget(true)}>编辑价格和图片</Button>:null}
        {source&&(!validTarget||editingTarget)&&canManage&&!view.planId&&!originalDraft&&!staged("target")&&!view.stale?<ShopifyDraftEditor
          scope={scope} source={source} storeId={view.storeId} storeName={storeName??"Shopify"} existing={validTarget?target:undefined}
          command={{busy,execute:(route,body)=>{if (route==="save-target"&&body&&typeof body==="object") void run(signal=>save("target",body,signal));}}} disabled={locked}
        />:null}
        {staged("target")&&!view.targetId?<p role="status">价格和图片保存结果待核实。</p>:null}
        {validTarget&&target&&view.preparationId&&view.sourceId&&!view.planId&&!originalDraft&&!staged("plan")&&canManage?
          <Button disabled={locked||staged("target")&&!view.targetId} onClick={()=>void run(async signal=>{
            const preparation=await readSupplyPreparation(scope,view.preparationId!,signal);
            await save("plan",{preparationId:preparation.id,expectedRevision:preparation.revision,storeId:view.storeId,sourceIds:[view.sourceId],rule:"standard",publicationMode:"platform_draft"},signal);
          })}>核对 Shopify 草稿资料</Button>:null}
        {!view.planId&&staged("plan")?<p role="status">草稿准备结果待核实。</p>:null}
        {view.planId&&view.sourceId&&!staged("draft")&&!originalDraft&&canSubmit&&!draftPreview?
          <Button disabled={locked} onClick={()=>void run(async signal=>{
            const plan=await readUploadPlan(scope,view.planId!,signal);
            const current=await previewUploadPlan(scope,plan.id,{expectedRevision:plan.revision,sourceIds:[view.sourceId!]},signal);
            if (current.items.length!==1||current.items[0]?.step!=="upload"||!current.items[0]?.facts.shopifyConfirmation) throw new Error("unavailable draft");
            setDraftPreview(current);
          })}>预览草稿</Button>:null}
        {checked&&draftPreview&&!staged("draft")?<div className="space-y-3 rounded border p-4">
          <ShopifyDraftDetails draft={checked}/>
          <Button disabled={locked||!canSubmit} onClick={()=>void run(signal=>{
            setDraftPreview(undefined);
            return save("draft",{planId:draftPreview.plan.id,expectedRevision:draftPreview.plan.revision,previewHash:draftPreview.hash,sourceIds:[view.sourceId]},signal);
          })}>确认保存 Shopify 草稿</Button>
        </div>:null}
        {view.draftCanContinue&&canSubmit?<Button disabled={locked}
          onClick={()=>void run(signal=>continueOriginal("draft",signal))}>继续保存原草稿</Button>:null}
        {staged("draft")&&!originalDraft&&!view.draftCanContinue?<p role="status">{view.draft?.shopifyAttemptStatus==="not_sent"?"原草稿未发送。":"草稿创建结果待核实，请回查原刊登。"}</p>:null}
        {originalDraft?<ShopifyDraftResult scope={scope} sourceId={originalDraft.sourceId} storeId={originalDraft.storeId} publication={originalDraft} receiptOnly/>:null}
        {originalDraft&&target&&target.id===originalDraft.recordId?<div className="space-y-1 text-sm">
          <p>商品版本 {target.effectiveVersion}</p>
          <ul>{target.shopify.variants.map((variant,index)=><li key={index}>{variant.sku||`规格 ${index+1}`} · {target.shopify.currency} {variant.price}</li>)}</ul>
        </div>:null}
        {originalDraft&&!channelPreview&&!staged("publish")&&!view.channel&&canSubmit?<Button disabled={locked} onClick={()=>void run(async signal=>{
          const value=await previewShopifyChannel(scope,{sourceId:originalDraft.sourceId,storeId:originalDraft.storeId,receiptId:originalDraft.receiptId!},signal);
          if (value.productId!==originalDraft.shopify?.id) throw new Error("changed draft");
          setChannelPreview(value);
        })}>核对发布到 Online Store</Button>:null}
        {channelPreview&&!staged("publish")?<div className="space-y-3 rounded border p-4">
          <p>{channelPreview.title} · {channelPreview.shopDomain} · Online Store</p>
          <Button disabled={locked||!canSubmit} onClick={()=>void run(signal=>{
            const {sourceId,storeId,receiptId,previewHash,expiresAt}=channelPreview;
            setChannelPreview(undefined);
            return save("publish",{sourceId,storeId,receiptId,previewHash,expiresAt},signal);
          })}>确认发布</Button>
        </div>:null}
        {view.channel||staged("publish")?<p role="status">
          {view.channel?.published?"已发布到 Online Store":view.channel?.active&&view.channel.publication==="not_sent"?"商品已激活，尚未发送到 Online Store。":view.channel?.active?"商品已激活，Online Store 发布尚未核实":view.channel?.activation==="not_sent"?"原发布未发送。":"原发布结果待核实，请回查原刊登。"}
          {view.channel?` · Shopify 商品编号 ${view.channel.productId.split("/").at(-1)}`:""}
        </p>:null}
        {view.channel?.recoveryAvailable&&staged("publish")&&canSubmit&&!recoveryPreview?<Button disabled={locked} onClick={()=>void run(async signal=>{
          const preview=await requestAIWorkbench({route:"message-listing-recovery-preview",method:"POST",path:`${path}/resume-publication-preview`,scope,signal});
          if (preview.productId!==view.channel?.productId || preview.publicationId!==view.channel.publicationId ||
            preview.receiptId!==view.channel.receiptId || preview.storeId!==view.storeId) throw new Error("changed draft");
          setRecoveryPreview(preview);
        })}>核对未发送的渠道发布</Button>:null}
        {recoveryPreview&&view.channel?.recoveryAvailable&&canSubmit?<div className="space-y-3 rounded border p-4">
          <p>{recoveryPreview.title} · {recoveryPreview.shopDomain} · Online Store</p>
          <p>商品已激活。确认后只发布到 Online Store。</p>
          <Button disabled={locked} onClick={()=>void run(async signal=>{
            const {previewHash,expiresAt}=recoveryPreview;
            setRecoveryPreview(undefined);
            await confirmChannelRecovery(crypto.randomUUID(),previewHash,expiresAt,signal);
          })}>确认发布到 Online Store</Button>
        </div>:null}
        {recoveryContinuation&&staged("publish")&&canSubmit?<Button disabled={locked} onClick={()=>void run(signal=>{
          const {key,previewHash,expiresAt}=recoveryContinuation;
          return confirmChannelRecovery(key,previewHash,expiresAt,signal);
        })}>继续已确认的渠道发布</Button>:null}
        {view.channel?.canContinue&&view.channel.continuation&&canSubmit?
          <Button disabled={locked} onClick={()=>void run(async signal=>{
            if (staged("publish")) {
              await continueOriginal("publication",signal);
              return;
            }
            if (view.channel?.continuation) await save("publish",view.channel.continuation,signal);
          })}>继续原渠道发布</Button>:null}
      </>:null}
    </div>
  </ResourceDialog>;
}
