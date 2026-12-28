"use client";
import styles from "./listing-page.module.css";
import { listingBreadcrumbs } from "@/lib/workbench/console-navigation";
import {ColorSplitLinks} from "./color-split-panel";
import {ExecutionModelSummary} from "../agents/execution-model-summary";
import {formatMicropoints} from "@/lib/contracts/ai-points";
import {ListingConfiguration,ListingConfigurationStep,ListingContinuationNotice} from "./listing-configuration";
import {UploadPlanPanel} from "./upload-plan-panel";
import {productName} from "./listing-product-name";
import {uploadPlanReceiptSchema,uploadPlanAdvanceSchema,type UploadPlan} from "@/lib/contracts/upload-plan";
import {listingStageHref,sheinDraftPreparationHref} from "@/lib/workbench/listing-navigation";
import { ListingStagePage } from "./listing-stage-page";
import {SourceMaterialsPanel} from "./source-materials-panel";
import {SheinUploadedProduct} from "./shein-uploaded-product";
import {WalmartTargetEditor,walmartRepairResults} from "./walmart-target-editor";
import {WalmartFeedResult} from "./walmart-feed-result";
import {AmazonListingPanel} from "./amazon-listing-panel";
import type {AmazonListingResult} from "@/lib/contracts/amazon-listing";
import {TemuCreatedProduct} from "./temu-created-product";
import {ShopifyDraftEditor,ShopifyDraftResult} from "./shopify-draft";
import {ShopifyMediaPreviewPanel} from "./shopify-media-preview";
import type {ShopifyMediaPreviewInput} from "@/lib/contracts/shopify-media-preview";

import { useEffect,useMemo,useState,useRef } from "react";
import Link from "next/link";
import Image from "next/image";
import { targetReportHref } from "@/lib/contracts/report-center";
import {BulkListingReviewPanel} from "./bulk-review-panel";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Table,TableHeader,TableHead,TableBody,TableRow,TableCell } from "@/components/ui/table";
import { ConsolePage,ConsoleState } from "../console/console-page";
import { CollectionDialog } from "../collections/collection-page";
import { useListingCommand } from "./use-listing-command";
import { ListingCommandFeedback } from "./command-feedback";
import { ListingTargetEditor } from "./target-editor";
import {TemuTargetEditor} from "./temu-target-editor"; import {TikTokTargetEditor} from "./tiktok-target-editor"; import {TikTokCreatedProduct} from "./tiktok-created-product";
import {UploadResolutionPanel} from "./upload-resolution-panel";
import {ListingReviewPanel} from "./review-panel";
import type {ProductTitleProposal} from "@/lib/api/product-title-review";
import { supplyAccessChanged } from "@/lib/api/supply-error";
import { readAmazonListing,readSupplyRecord,SupplyAPIError,listSupplyPreparations,readSupplyPreparation,listSupplySources,listSupplyStages,readSupplySource,readSupplyTarget,readSupplySavedTarget,readSupplyPublication,listSupplyOperations,readSupplyOperation,listSupplyOperationItems,controlSupplyOperation,readSupplyOptimizationOptions,type SupplyScope,type SupplyIntent } from "@/lib/api/supply-chain";
import { uploadResolutionSchema,operationReceiptSchema,operationSchema,walmartTargetInputSchema,sourceVersion,type SupplySourceSummary,type SupplyPreparation,type SupplySourceDetail,type SupplySavedTarget,type TemuSupplyTarget,type TikTokSupplyTarget,type WalmartSupplyTarget,type ShopifySupplyTarget,type SupplyOperation,type SupplyOperationItem,type SupplyPublication,type SupplyOptimizationOptions,type SupplyOptimizationChoice,type SupplyStagePage,type Stage } from "@/lib/contracts/supply-chain";
import { getWorkbenchStore,listWorkbenchStores,type WorkbenchStore } from "@/lib/api/workbench-stores";
import {isResearchFixtureProduct,type CollectionSourceKind} from "@/lib/contracts/product-collection";
const stages=["全部","待上传","待补全","待审核","已上传"] as const;
const itemLabels:Record<string,string>={pending:"等待处理",running:"处理中",succeeded:"已完成",missing:"待补全",review:"待审核",unknown:"结果待核实",denied:"权限不足",failed:"处理失败",cancelled:"已取消"};
const operationLabels:Record<string,string>={adapt:"适配",upload:"上传",optimize:"智能体优化",pending:"等待执行",running:"处理中",completed:"处理完成",cancelled:"已取消"};
export function ListingPage({initialPreparation,initialStore,initialOperation,initialPlan,initialStage,initialRecord,reportSourcesAvailable=false,completionAvailable=false,materialsAvailable=false,sourceMaterialsAvailable=false,amazonAvailable=false,shopifyImagesAvailable=false,shopifyMediaTrial}:{initialPreparation?:string;initialStore?:string;initialOperation?:string;initialPlan?:string;initialStage?:Stage;initialRecord?:string;reportSourcesAvailable?:boolean;completionAvailable?:boolean;materialsAvailable?:boolean;sourceMaterialsAvailable?:boolean;amazonAvailable?:boolean;shopifyImagesAvailable?:boolean;shopifyMediaTrial?:ShopifyMediaPreviewInput}){
 const context=useWorkbenchContext();const userId=context.user?.id,organizationId=context.effectiveOrganization?.id;
 const scope=useMemo(()=>userId&&organizationId?{userId,organizationId}:null,[userId,organizationId]);
 if(context.isLoading||context.isSwitching)return <ConsoleState kind="loading" title="正在确认当前企业"/>;
 if(!scope||context.selectionRequired||context.error||context.blockingError)return <ConsoleState kind="error" title="请先确认登录身份与当前企业"/>;
 if(!context.permissions.includes("workbench.supply.read"))return <ConsoleState kind="unavailable" title="当前成员没有查看刊登管理的权限"/>;
 if (shopifyMediaTrial) {
  if (!context.permissions.includes("workbench.supply.manage") || !context.permissions.includes("workbench.store.read")) {
   return <ConsoleState kind="unavailable" title="当前身份无法核对这份 Shopify 草稿"/>;
  }
  const {sourceId,storeId,product} = shopifyMediaTrial;
  const disabled = !context.supplyIntentReady || !context.collectionIntentReady ||
   !!context.pendingSupplyIntent || !!context.pendingCollectionIntent;
  return <ConsolePage title="核对 Shopify 草稿图片">
   <ShopifyMediaPreviewPanel
    key={JSON.stringify([userId,organizationId,sourceId,storeId,product])}
    scope={scope} sourceId={sourceId} storeId={storeId} storeName="Shopify 开发店"
    disabled={disabled} canConfirm={context.permissions.includes("workbench.listing.submit")}
    initialProduct={product} productReadOnly
   />
  </ConsolePage>;
 }
 if(initialRecord)return <SavedListingRecord key={JSON.stringify([userId,organizationId,initialRecord,context.roles,context.permissions])} scope={scope} recordId={initialRecord} reportSourcesAvailable={reportSourcesAvailable}/>;
 return <ScopedListingPage key={JSON.stringify([userId,organizationId,context.effectiveMemberId,context.permissions,initialStage])} scope={scope} initialPreparation={initialPreparation} initialStore={initialStore} initialOperation={initialOperation} initialPlan={initialPlan} initialStage={initialStage} completionAvailable={completionAvailable} materialsAvailable={materialsAvailable} sourceMaterialsAvailable={sourceMaterialsAvailable} amazonAvailable={amazonAvailable} shopifyImagesAvailable={shopifyImagesAvailable}/>;
}
const stageKeys:Record<(typeof stages)[number],Stage>={全部:"all",待上传:"waiting",待补全:"missing",待审核:"review",已上传:"uploaded"};
// Exact, read-only history on the existing Supply page. No head/rules/store or
// execution read is needed to open the immutable original report source.
function SavedListingRecord({scope,recordId,reportSourcesAvailable}:{scope:SupplyScope;recordId:string;reportSourcesAvailable:boolean}) {
 const context=useWorkbenchContext();
 const [record,setRecord]=useState<Awaited<ReturnType<typeof readSupplyRecord>>>(),[error,setError]=useState("");
 useEffect(()=>{const controller=new AbortController();let alive=true;
  void readSupplyRecord(scope,recordId,controller.signal).then(value=>{if(alive){if(value.id!==recordId){setError("来源记录与请求不一致。");return}setRecord(value)}}).catch(()=>{if(alive)setError("未找到本人当前企业内的原资料，或原来源权限、服务暂不可用。")});
  return ()=>{alive=false;controller.abort()};
 },[scope,recordId]);
 const mayReport=reportSourcesAvailable&&context.permissions.includes("workbench.report.read")&&context.permissions.includes("workbench.report.manage");
 return <ConsolePage title="已保存 SHEIN 资料" description="准确历史版本，只读查看；不代表当前上传或平台发布许可。" breadcrumbs={[...listingBreadcrumbs,{label:"已保存资料"}]}>
  {error?<ConsoleState kind="error" title="原资料读取失败">{error}</ConsoleState>:!record?<ConsoleState kind="loading" title="正在读取原资料版本"/>:<Card className="space-y-4 p-5">
   <p className="break-all">资料记录：{record.id}</p><p>修订：{record.revision} · {record.source.source.productKey}</p><p className="break-all">店铺：{record.merchant.store_id} · {record.merchant.site}</p><p>保存时间：{record.createdAt}</p>
   {record.input.draft.product.multi_language_name_list.map((name,index)=><p key={index}>{name.name}</p>)}
   {record.input.draft.product.multi_language_desc_list?.map((description,index)=><p className="whitespace-pre-wrap" key={index}>{description.name}</p>)}
   <h2>保存时构建结果（非当前许可或离线诊断）</h2><p>保存时 ReadyForUpload：{String(record.result.ready_for_upload)}</p>
   <ul>{record.result.issues.map((issue,index)=><li key={index}>{issue.field} · {issue.code}：{issue.message}</li>)}</ul>
   {mayReport?<Button asChild variant="outline"><Link href={targetReportHref(record.id)} prefetch={false}>保存报告</Link></Button>:null}
  </Card>}
 </ConsolePage>;
}
type Row={amazonResult?:AmazonListingResult;fact?:SupplyStagePage["items"][number];detail:SupplySourceDetail;target?:SupplySavedTarget;publication?:SupplyPublication;appliedProposal?:ProductTitleProposal};
type ListRow={summary:SupplySourceSummary; fact?:SupplyStagePage["items"][number]; full?:Row; failed?:boolean};

async function readListingDetail(scope:SupplyScope,id:string,storeId:string,preparationId:string,signal:AbortSignal,expected?:SupplySourceSummary){
 const [source,target,result]=await Promise.allSettled([
  readSupplySource(scope,id,signal),
  readSupplySavedTarget(scope,id,storeId,signal).catch(e=>{if(e instanceof SupplyAPIError&&e.code==="NOT_FOUND")return undefined;throw e}),
  readSupplyPublication(scope,id,storeId,signal),
 ]);
 // A transient error from one service must never hide a denied read from another.
 for(const read of [source,target,result])if(read.status==="rejected"&&scopeChanged(read.reason))throw read.reason;
 if(source.status==="rejected")throw source.reason;
 if(target.status==="rejected")throw target.reason;
 if(result.status==="rejected")throw result.reason;
 const detail=source.value;
 if(detail.source.preparationId!==preparationId||detail.source.id!==id||
   expected&&sourceVersion(expected)!==sourceVersion(detail)||
   target.value&&sourceVersion(target.value)!==sourceVersion(detail)){
  throw new SupplyAPIError("REVISION_CONFLICT",409);
 }
 return {detail,target:target.value,publication:result.value};
}
function scopeChanged(e:unknown){
 return supplyAccessChanged(e)||codeOf(e)==="REVISION_CONFLICT";
}
function listingStore(store:WorkbenchStore,amazonAvailable:boolean){
 return store.recordStatus==="active"&&store.platform!=="googlemerchant"&&store.platform!=="metacatalog"&&(amazonAvailable||store.platform!=="amazon");
}
function ScopedListingPage({scope,initialPreparation,initialStore,initialOperation,initialPlan,initialStage,completionAvailable=false,materialsAvailable=false,sourceMaterialsAvailable=false,amazonAvailable=false,shopifyImagesAvailable=false}:{scope:SupplyScope;initialPreparation?:string;initialStore?:string;initialOperation?:string;initialPlan?:string;initialStage?:Stage;completionAvailable?:boolean;materialsAvailable?:boolean;sourceMaterialsAvailable?:boolean;amazonAvailable?:boolean;shopifyImagesAvailable?:boolean}){
 const [planId,setPlanId]=useState(initialPlan??""),[newPlanId,setNewPlanId]=useState("");
 const [sourceMaterialsID,setSourceMaterialsID]=useState("");
 const [batchPicker,setBatchPicker]=useState(false);
 const context=useWorkbenchContext();const [preparationId,setPreparationId]=useState(initialPreparation??"");const [storedPreparation,setPreparation]=useState<SupplyPreparation>();
 const preparation=storedPreparation?.id===preparationId?storedPreparation:undefined;
 const batchRequest=useRef<AbortController|null>(null);
 const [prepError,setPrepError]=useState<{code:string;denied:boolean}>();
 const [preparations,setPreparations]=useState<SupplyPreparation[]>([]),[prepNext,setPrepNext]=useState<string>(),[prepAfter,setPrepAfter]=useState<string>(),[prepLoadedKey,setPrepLoadedKey]=useState("");
 const [storeId,setStoreId]=useState(initialStore??""),[directory,setDirectory]=useState<WorkbenchStore[]|null>(),[storePage,setStorePage]=useState(1),[storeTotal,setStoreTotal]=useState(0);
 const detailRequest=useRef<AbortController|null>(null);
 const [reading,setReading]=useState<{key:string;id:string}>();
 const [pageError,setPageError]=useState<string>();
 const [rows,setRows]=useState<ListRow[]>([]),[total,setTotal]=useState(0),[after,setAfter]=useState<string>(),[next,setNext]=useState<string>();
 const tab=stages.find(s=>stageKeys[s]===initialStage)??"全部";
 const [reload,setReload]=useState(0),[loadedKey,setLoadedKey]=useState(""),[error,setError]=useState<string>(),[notice,setNotice]=useState("");
 const readOnly=tab==="已上传";
 const [resolveItem,setResolveItem]=useState<SupplyOperationItem>();
 const [historyAfter,setHistoryAfter]=useState<string>();
 const [operationId,setOperationId]=useState(initialOperation??""),[itemAfter,setItemAfter]=useState<string>();
 const selectedOperationId=useRef(operationId);
 const [controlFailure,setControlFailure]=useState<{id:string;message:string}>();
 const [stagePage,setStagePage]=useState<SupplyStagePage>(),[keyword,setKeyword]=useState(""),[search,setSearch]=useState(""),[sourceKind,setSourceKind]=useState<CollectionSourceKind|"">("");
 const [choices,setChoices]=useState(new Map<string,{version:string;title:string}>());
 const clearChoices=()=>setChoices(new Map());
 const [editor,setEditor]=useState<Row & {repairOnly?:boolean}>(),[uploaded,setUploaded]=useState<Row>(),[saved,setSaved]=useState(0);
 const [repairHandoff,setRepairHandoff]=useState<string>();
 const [shopifyMediaRow,setShopifyMediaRow]=useState<{sourceId:string;storeId:string;product?:string}>();
 const [configuration,setConfiguration]=useState(initialStage!=="missing"&&initialStage!=="review"&&initialStage!=="uploaded"),[ruleDetails,setRuleDetails]=useState(false);
 const [publicationMode,setPublicationMode]=useState<"platform"|"platform_draft">("platform");
 const [agentEnabled,setAgentEnabled]=useState(false),[agentOptions,setAgentOptions]=useState<SupplyOptimizationOptions>(),[titleChoice,setTitleChoice]=useState<SupplyOptimizationChoice>(),[agentAfter,setAgentAfter]=useState<string>();
 const [offPageStore,setOffPageStore]=useState<WorkbenchStore>();
 const [failedStore,setFailedStore]=useState("");
 const [storeRetry,setStoreRetry]=useState(0);
 const listedStore=directory?.find(store=>store.id===storeId);
 const selectedStore=listedStore??(offPageStore?.id===storeId?offPageStore:undefined);
 const stores=selectedStore&&!listedStore?[selectedStore,...(directory??[])]:directory??[];
 function refreshListing(){
  if(directory===null||(storeId&&failedStore===storeId&&!selectedStore)){
   setFailedStore("");
   setStoreRetry(n=>n+1);
  }
  setReload(n=>n+1);
 }
 function changeStorePage(page:number){
  setOffPageStore(selectedStore);
  setStorePage(page);
 }
 const amazonStore=amazonAvailable&&selectedStore?.platform==="amazon";
 const isShopify=selectedStore?.platform==="shopify";
 const platformLabel=selectedStore?`${selectedStore.platform==="shopify"?"Shopify":selectedStore.platform.toUpperCase()}${selectedStore.region?` · ${selectedStore.region}`:""}`:"请选择目标店铺";
 const targetLabel=selectedStore?storeTargetLabel(selectedStore):"请选择目标店铺";
 const titleOptimizationSupported=selectedStore?.platform==="shein";
 const validTitle=titleChoice&&agentOptions?.titles.some(t=>t.templateId===titleChoice.templateId&&t.revision===titleChoice.revision&&t.quoteHash===titleChoice.quoteHash&&t.modeRevision===titleChoice.modeRevision&&t.executionMode!=="read_only")?titleChoice:undefined;
 useEffect(()=>{if(!agentEnabled)return;const c=new AbortController();let live=true;void readSupplyOptimizationOptions(scope,{after:agentAfter,limit:100},c.signal).then(value=>{if(live)setAgentOptions(value)}).catch(e=>{if(live)setError(codeOf(e))});return()=>{live=false;c.abort()};},[scope,agentEnabled,agentAfter,reload]);
 const rowsKey=JSON.stringify([preparationId,storeId,after,reload,tab,keyword,sourceKind,planId,amazonStore]);
 const needsStore=!storeId&&tab!=="全部"&&tab!=="待上传";
 const loading=!!preparationId&&!needsStore&&loadedKey!==rowsKey;
 const [controlBusy,setControlBusy]=useState(false);
 const [review,setReview]=useState<SupplyOperationItem>();const [bulkReview,setBulkReview]=useState<SupplyOperationItem[]>();
 const selectionRef=useRef("");useEffect(()=>{selectionRef.current=JSON.stringify([preparationId,storeId,planId])},[preparationId,storeId,planId]);
 const controlRequest=useRef<AbortController|null>(null);
 useEffect(()=>()=>{controlRequest.current?.abort()},[]);
 function savePlanSelection(p:UploadPlan){const url=new URL(window.location.href);url.searchParams.set("plan",p.id);url.searchParams.set("preparation",p.input.preparationId);url.searchParams.set("store",p.input.storeId);window.history.replaceState(null,"",url);}
 const supply=useListingCommand(scope,(result,intent)=>{
  if(intent.route==="resolve-upload"){const v=uploadResolutionSchema.parse(result);setNotice(v.message??"已核实原上传");setResolveItem(undefined);setSaved(n=>n+1);setReload(n=>n+1);return;}
  if(intent.route==="cancel-upload-plan"){setReload(n=>n+1);setNotice("计划后续步骤已停止。已创建的原操作继续保留，可查看其进度与待核实结果。");return;}
  if(intent.route==="create-upload-plan"){const p=uploadPlanReceiptSchema.parse(result).plan;setPlanId(p.id);setNewPlanId(p.id);savePlanSelection(p);setSaved(n=>n+1);return;}
  if(intent.route==="continue-upload-plan"){const v=uploadPlanAdvanceSchema.parse(result);chooseOperation(v.operationIds[0]);setSaved(n=>n+1);setReload(n=>n+1);setNotice("原计划已继续，待补全或待审核的商品处理后可再次核对。");return;}
  setNotice("原操作结果已保存");setSaved(n=>n+1);
  if(intent.route==="create-operation"){const receipt=operationReceiptSchema.safeParse(result);const op=receipt.success?receipt.data.operation:operationSchema.parse(result);chooseOperation(op.id)}
  if(intent.route==="save-target"){
   setEditor(undefined);setReload(n=>n+1);
   if(readOnly&&isWalmartRepairSave(intent,storeId)){
    setNotice("Walmart 修复版已保存，等待核对并批准。");
    setRepairHandoff(listingStageHref("waiting",{preparation:preparationId,store:storeId}));
   }
  }
 },()=>setSaved(n=>n+1));
 const canManage=context.permissions.includes("workbench.supply.manage"),canSubmit=context.permissions.includes("workbench.listing.submit"),canReadStores=context.permissions.includes("workbench.store.read");
 const selectionBlocked=supply.busy||!!supply.pending||!supply.ready||!!context.pendingCollectionIntent||controlBusy;
 const blocked=!!pageError||!!prepError?.denied||!canManage||selectionBlocked;
 const showRepairFeedback=canManage&&(editor?.repairOnly||isWalmartRepairSave(supply.pending,storeId));
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!controlBusy),[context,controlBusy]);
 useEffect(()=>{const c=new AbortController();let live=true;
  batchRequest.current=c;
  const request=preparationId&&!batchPicker?readSupplyPreparation(scope,preparationId,c.signal):listSupplyPreparations(scope,{after:prepAfter,limit:50},c.signal);
  void request.then(value=>{
   if(!live||c.signal.aborted)return;
   if("items" in value){setPreparations(value.items);setPrepNext(value.nextCursor)}else setPreparation(value);
   setPrepError(undefined);
  }).catch(e=>{
   if(!live||c.signal.aborted)return;
   if(preparationId&&!batchPicker)setPreparation(undefined);
   else {setPreparations([]);setPrepNext(undefined)}
   const denied=supplyAccessChanged(e);
   if(denied){setPreparation(undefined);setChoices(new Map())}
   setPrepError({code:codeOf(e),denied});
  }).finally(()=>{if(live&&!c.signal.aborted)setPrepLoadedKey(JSON.stringify([preparationId,prepAfter,reload,batchPicker]))});
  return()=>{live=false;c.abort()};
 },[scope,preparationId,prepAfter,reload,batchPicker]);
 useEffect(()=>{if(!canReadStores)return;const c=new AbortController();let live=true;
  void listWorkbenchStores({page:storePage,pageSize:100,status:"active"},scope.organizationId,c.signal).then(value=>{
   if(!live)return;
   setDirectory(value.items.filter(store=>listingStore(store,amazonAvailable)));
   setStoreTotal(value.pagination.total);
  }).catch(()=>{if(live){setDirectory(null);setOffPageStore(undefined)}});
  return()=>{live=false;c.abort()};
 },[scope,canReadStores,storePage,storeRetry,amazonAvailable]);
 useEffect(()=>{
  if(!canReadStores||!storeId||!directory||selectedStore)return;
  let live=true;
  void getWorkbenchStore(storeId,scope.organizationId).then(store=>{
   if(!live)return;
   if(store.id===storeId&&listingStore(store,amazonAvailable))setOffPageStore(store);
   else setFailedStore(storeId);
  }).catch(()=>{if(live)setFailedStore(storeId)});
  return()=>{live=false};
 },[scope,canReadStores,storeId,directory,selectedStore,amazonAvailable]);
 useEffect(()=>{if(!preparationId||needsStore)return;const c=new AbortController();let live=true;
  void (storeId&&!amazonStore?listSupplyStages(scope,preparationId,storeId,stageKeys[tab],{planId:planId||undefined,after,keyword:keyword||undefined,sourceKind:sourceKind||undefined,limit:20},c.signal):listSupplySources(scope,preparationId,{after,keyword:keyword||undefined,limit:20},c.signal)).then(async page=>{
   const facts="batchTotal" in page?page:undefined;
   const values:ListRow[]="batchTotal" in page
    ?page.items.flatMap(fact=>fact.summary?[{summary:fact.summary,fact}]:[])
    :await Promise.all(page.items.map(async ({id})=>{
      const detail=await readSupplySource(scope,id,c.signal);
      const amazonResult=amazonStore?await readAmazonListing(scope,id,storeId,false,c.signal).catch(e=>{
       if(e instanceof SupplyAPIError&&e.code==="NOT_FOUND")return undefined;
       throw e;
      }):undefined;
      const summary={source:detail.source,title:detail.product.title??"",sku:detail.product.variants?.[0]?.sku,thumbnail:detail.images[0]?.url};
      return {summary,full:{detail,amazonResult}};
    }));
   if(live){setRows(values);setStagePage(facts);setTotal(page.total);setNext(page.nextCursor);setPageError(undefined);setError(undefined)}
  }).catch(e=>{if(live){setPageError(codeOf(e));setStagePage(undefined);setNext(undefined);setTotal(0);setRows([]);if(scopeChanged(e)){invalidateBatches();setChoices(new Map())}}})
   .finally(()=>{if(live)setLoadedKey(rowsKey)});
  return()=>{
   live=false;c.abort();
   detailRequest.current?.abort();
   detailRequest.current=null;
   setReading(undefined);
  };
 },[scope,preparationId,storeId,after,tab,keyword,sourceKind,planId,amazonStore,needsStore,rowsKey]);
 const historyRequest=useMemo(()=>preparationId&&storeId&&!amazonStore?
  {scope,preparationId,storeId,after:historyAfter,reload,saved}:undefined,
  [scope,preparationId,storeId,historyAfter,reload,saved,amazonStore]);
 const [history,setHistory]=useState<{
  request:NonNullable<typeof historyRequest>;
  page?:Awaited<ReturnType<typeof listSupplyOperations>>;
  error?:string;
 }>();
 const currentHistory=history?.request===historyRequest?history:undefined;
 useEffect(()=>{
  if(!historyRequest)return;
  const c=new AbortController(),{scope,preparationId,storeId,after}=historyRequest;
  void listSupplyOperations(scope,preparationId,storeId,{after,limit:20},c.signal).then(page=>{
   if(!c.signal.aborted)setHistory({request:historyRequest,page});
  }).catch(e=>{
   if(c.signal.aborted)return;
   const error=supplyAccessChanged(e)?"请确认登录状态、当前企业和查看权限后刷新。":
    codeOf(e)==="REVISION_CONFLICT"?"资料或店铺已变化，请刷新核对。":"请刷新后重试。";
   setHistory({request:historyRequest,error});
  });
  return ()=>c.abort();
 },[historyRequest]);
 function chooseOperation(id:string){
  // An in-flight control keeps its original target even if the user changes the selection.
  selectedOperationId.current=id;
  setOperationId(id);
  setItemAfter(undefined);
  setResolveItem(undefined);
  const url=new URL(window.location.href);
  if(id===(url.searchParams.get("operation")??""))return;
  if(id)url.searchParams.set("operation",id);
  else url.searchParams.delete("operation");
  window.history.replaceState(null,"",url);
 }
 function clearOperationSelection(){
  setHistoryAfter(undefined);
  setControlFailure(undefined);
  chooseOperation("");
 }
 const operationRequest=useMemo(()=>operationId?
  {scope,preparationId,storeId,operationId,after:itemAfter,reload,saved}:undefined,
  [scope,preparationId,storeId,operationId,itemAfter,reload,saved]);
 const [detail,setDetail]=useState<{
  request:NonNullable<typeof operationRequest>;
  result?:{operation:SupplyOperation;page:Awaited<ReturnType<typeof listSupplyOperationItems>>};
  error?:string;
 }>();
 const currentDetail=detail?.request===operationRequest?detail:undefined;
 const operation=currentDetail?.result?.operation;
 const operationItems=currentDetail?.result?.page.items??[],itemNext=currentDetail?.result?.page.nextCursor;
 useEffect(()=>{
  if(!operationRequest)return;
  const c=new AbortController(),{scope,preparationId,storeId,operationId,after}=operationRequest;
  void Promise.all([
   readSupplyOperation(scope,operationId,c.signal),
   listSupplyOperationItems(scope,operationId,{after,limit:100},c.signal),
  ]).then(([operation,page])=>{
   if(c.signal.aborted)return;
   if(operation.id!==operationId||operation.input.preparationId!==preparationId||operation.input.storeId!==storeId){
    setDetail({request:operationRequest,error:"操作与当前选择不一致，请刷新核对。"});
    return;
   }
   setDetail({request:operationRequest,result:{operation,page}});
  }).catch(e=>{
   if(c.signal.aborted)return;
   const error=supplyAccessChanged(e)?"请确认登录状态、当前企业和查看权限后刷新。":"请刷新后重试。";
   setDetail({request:operationRequest,error});
  });
  return ()=>c.abort();
 },[operationRequest]);
 function saveSelection(batch:string,store:string){const url=new URL(window.location.href);for(const [key,value] of [["preparation",batch],["store",store]]){if(value)url.searchParams.set(key,value);else url.searchParams.delete(key)}url.searchParams.delete("operation");window.history.replaceState(null,"",url);}
 function choosePreparation(id:string){if(!id)setPageError(undefined);newPlan();saveSelection(id,storeId);setPreparationId(id);setPreparation(undefined);setAfter(undefined);clearChoices();clearOperationSelection();setKeyword("");setSearch("");setSourceKind("");setStagePage(undefined);setEditor(undefined);setUploaded(undefined);setReview(undefined)}
 function invalidateBatches(){
  batchRequest.current?.abort();
  setPreparation(undefined);setPreparations([]);setPrepNext(undefined);setPrepLoadedKey("");
 }
 function chooseStore(id:string){
  if(pageError)setReload(n=>n+1);
  setLoadedKey("");setPageError(undefined);
  const platform=stores.find(store=>store.id===id)?.platform;
  setOffPageStore(undefined);setFailedStore("");
  if(storeId || platform==="amazon" || (platform==="shopify" && choices.size>1)){
   if(choices.size) setNotice(platform==="shopify"||platform==="amazon"?"该平台一次处理一件商品，请在店铺下重新选择。":"目标店铺已更换，请重新勾选商品。");
   clearChoices();
  }else setNotice("");
  newPlan();setPublicationMode("platform");setAgentEnabled(false);setTitleChoice(undefined);saveSelection(preparationId,id);setStoreId(id);setAfter(undefined);clearOperationSelection();setKeyword("");setSearch("");setSourceKind("");setStagePage(undefined);setEditor(undefined);setUploaded(undefined);setReview(undefined)}

 function loadPlan(p:UploadPlan){
  if(p.input.preparationId!==preparationId||p.input.storeId!==storeId){
   clearOperationSelection();
   setAfter(undefined);setKeyword("");setSearch("");setSourceKind("");setStagePage(undefined);
  }
  clearChoices();setConfiguration(false);setPreparationId(p.input.preparationId);setStoreId(p.input.storeId);savePlanSelection(p);
 }
 function newPlan(){setPlanId("");setNewPlanId("");setRepairHandoff(undefined);const url=new URL(window.location.href);url.searchParams.delete("plan");window.history.replaceState(null,"",url);setConfiguration(true);}
 function createPlan(whole:boolean){if(amazonStore||readOnly||!preparation||!selectedStore||blocked||planId||whole&&incomplete||!whole&&!selected.size||agentEnabled&&!validTitle||isShopify&&(whole||selected.size!==1))return;void supply.execute("create-upload-plan",{preparationId:preparation.id,expectedRevision:preparation.revision,storeId,rule:"standard",publicationMode:selectedStore?.platform==="shopify"?"platform_draft":publicationMode,...!whole?{sourceIds:Array.from(selected)}:{},...agentEnabled&&validTitle?{titleTemplateId:validTitle.templateId,titleTemplateRevision:validTitle.revision,titleQuoteHash:validTitle.quoteHash,titleModeRevision:validTitle.modeRevision}:{}});}
 async function openItem(id:string,mode:"edit"|"result"|"plan",expected?:SupplySourceSummary){
  detailRequest.current?.abort();
  const request=new AbortController();
  detailRequest.current=request;
  setReading({key:rowsKey,id});
  try{
   const full=await readListingDetail(scope,id,storeId,preparationId,request.signal,expected);
   if(request.signal.aborted)return;
   const fact=rows.find(row=>row.summary.source.id===id)?.fact;
   if(expected&&((fact?.stage==="ready"||fact?.stage==="missing")&&!full.target||
     fact?.stage==="uploaded"&&!full.publication.receiptId))throw new Error("missing stage detail");
   setRows(items=>items.map(row=>row.summary.source.id===id?{...row,full,failed:false}:row));
   if(mode==="plan"||mode==="edit"&&!full.publication.recordId)setEditor(full);
  }catch(e){
   if(request.signal.aborted)return;
   if(scopeChanged(e)){
    invalidateBatches();setPageError(codeOf(e));clearChoices();setStagePage(undefined);setTotal(0);setNext(undefined);setRows([]);
    setEditor(undefined);setUploaded(undefined);setReview(undefined);setBulkReview(undefined);
   }else if(expected){
    setRows(items=>items.map(row=>row.summary.source.id===id?{...row,full:undefined,failed:true}:row));
   }else setError(codeOf(e));
  }finally{
   if(detailRequest.current===request){
    detailRequest.current=null;
    setReading(undefined);
   }
  }
 }
 async function openPlanReview(source:string,operation:string){const selection=selectionRef.current;try{const page=await listSupplyOperationItems(scope,operation,{limit:100});const item=page.items.find(i=>i.sourceId===source);if(!item||item.status!=="review")throw new Error("review");if(selectionRef.current!==selection)return;setReview(item);}catch(e){setError(codeOf(e))}}
 async function control(action:"ensure"|"cancel"){
  if(!operation||operation.id!==selectedOperationId.current||blocked||controlRequest.current)return;
  const c=new AbortController();
  controlRequest.current=c;
  setControlBusy(true);
  setControlFailure(undefined);
  try{
   await controlSupplyOperation(scope,operation.id,action,c.signal);
   if(!c.signal.aborted&&operation.id===selectedOperationId.current)setReload(n=>n+1);
  }catch(e){
   if(!c.signal.aborted){
    const message=codeOf(e)==="OUTCOME_UNKNOWN"?"结果待核实，请查看原操作进度。":
     supplyAccessChanged(e)?"请确认登录状态、当前企业和操作权限。":"未能完成请求，请刷新核对原操作进度。";
    setControlFailure({id:operation.id,message});
   }
  }finally{
   controlRequest.current=null;
   if(!c.signal.aborted)setControlBusy(false);
  }
 }
 const visible=amazonStore?rows.filter(row=>(!sourceKind||row.summary.source.source.kind===sourceKind)&&(tab==="全部"||tab==="已上传"&&row.full?.amazonResult?.submission==="accepted"||tab==="待上传"&&row.full?.amazonResult?.submission!=="accepted")):needsStore?[]:rows;
 const unavailable=stagePage?.items.filter(item=>!item.summary).length??0;
 const incomplete=unavailable>0||rows.some(row=>row.failed);
 // Only the current page can establish that a choice still names the exact same source version.
 const selected = new Set(loading ? [] : Array.from(choices.keys()).filter(id =>
  visible.some(({summary,failed})=>!failed&&summary.source.id===id && choices.get(id)?.version===sourceVersion(summary))
 ));
 const excluded = !loading && !pageError && !error ? Array.from(choices, ([id,item])=>selected.has(id)?null:item.title).filter(Boolean) : [];
 const platformCompletion=!completionAvailable||initialStage==="missing"||!!(storeId||operationId||planId);
 const batchName=preparation?(productName(preparation)||preparation.name):undefined;
 const batches=preparations.map(p=>({p,product:productName(p),time:new Date(p.createdAt).toLocaleString("zh-CN")}));
 const batchSelection=<div className="space-y-3">
  {prepLoadedKey!==JSON.stringify([preparationId,prepAfter,reload,batchPicker])?<p>正在读取批次</p>:
   prepError?<p role="alert" className="text-sm text-destructive">{errorMessage(prepError.code)}</p>:
   batches.length?batches.map(({p,product,time},index)=>{
    const name=product||p.name;
    const others=batches.filter(b=>b.p!==p&&(b.product||b.p.name)===name);
    const position=others.some(b=>b.time===time)?" · 本页第 "+(index+1)+" 项":"";
    const label=others.length?name+" · "+time+position:product;
    return <div key={p.id} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border p-4">
     <div className="min-w-0 flex-1 basis-48 break-words">
      <h3 className="font-medium">{product||p.name}</h3>
      <p className="text-xs text-muted-foreground">{product?p.name+" · ":""}{p.count} 件 · {time}{position}</p>
     </div>
     <Button aria-label={label?"选择批次 "+label:undefined} onClick={()=>{choosePreparation(p.id);setBatchPicker(false)}}>选择批次</Button>
    </div>;
   }):<p className="text-sm text-muted-foreground">还没有商品批次，请先从“我的数据”加入。</p>}
  <Pager next={prepNext} after={prepAfter} onNext={()=>setPrepAfter(prepNext)} onFirst={()=>setPrepAfter(undefined)}/>
  <Button asChild variant="outline"><Link href="/workbench/data/mine">从我的数据添加商品</Link></Button>
 </div>;
 return <ListingStagePage
   current={initialStage ?? "all"}
   context={{ preparation: preparationId, store: storeId, operation: operationId, plan: planId, mode: platformCompletion ? "platform" : undefined }}
   counts={loading||needsStore ? undefined : stagePage?.counts}
   contentClassName="space-y-5" description={tab==="待补全"?"补齐并保存准确商品资料，再检查原计划继续。":tab==="待审核"?"审核并应用建议后，检查原计划继续上传。":tab==="已上传"?"只读查看原上传资料与回执；平台商品管理进入店铺商品。":"选择商品、目标店铺、规则与智能体，核对后提交。"} actions={<>{initialStage==="waiting"&&context.permissions.includes("workbench.collection.read")?<Button asChild variant="outline"><Link href={sheinDraftPreparationHref} prefetch={false}>SHEIN 草稿准备</Link></Button>:null}{completionAvailable&&!readOnly?<Button asChild variant="outline"><Link href={`/workbench/listing/waiting?mode=local${preparationId?`&preparation=${preparationId}`:""}`}>保存未绑定草稿</Link></Button>:null}{!readOnly&&process.env.NEXT_PUBLIC_GOOGLE_MERCHANT_ENABLED==="true"?<Button asChild variant="outline"><Link href={"/workbench/listing/waiting?mode=google"+(preparationId?"&preparation="+preparationId:"")}>上传到 Google Shopping</Link></Button>:null}<Link href="/workbench/data/mine" prefetch={false} className="text-sm text-success-foreground">从我的数据添加商品</Link><Button variant="outline" disabled={supply.busy||controlBusy} onClick={refreshListing}>刷新</Button></>}>
  {sourceMaterialsID&&sourceMaterialsAvailable?<SourceMaterialsPanel scope={scope} sourceId={sourceMaterialsID} onClose={()=>setSourceMaterialsID("")}/>:null}
   {(directory===null||storeId&&failedStore===storeId&&!selectedStore)?<p role="alert">无法核对目标店铺，请刷新重试，或确认店铺状态和查看权限。</p>:null}
   {!readOnly||showRepairFeedback||supply.pending?.route==="resolve-upload"?<ListingCommandFeedback state={supply}/>:supply.pending?<p className="text-sm"><Link href={listingStageHref("waiting",{preparation:preparationId,store:storeId,plan:planId})}>回到原上传计划核实待确认操作</Link></p>:null}{pageError||error?<Card role="alert" className="p-4 text-sm text-destructive">{errorMessage(pageError||error!)}</Card>:null}{notice?<p role="status" className="text-sm text-success-foreground">{notice}</p>:null}
   {repairHandoff?<Button asChild variant="outline"><Link href={repairHandoff} prefetch={false}>去待上传核对修复版</Link></Button>:null}
  {!readOnly&&!amazonStore?<UploadPlanPanel key={planId} scope={scope}
   stores={canReadStores?stores:[]} historyBlocked={!!pageError||!!prepError?.denied}
   onNew={tab==="全部"||tab==="待上传"?()=>{newPlan();if(!preparationId)setBatchPicker(true)}:undefined} storePlatform={selectedStore?.platform} storeName={selectedStore?.name} planId={planId} autoPreview={newPlanId} reload={reload+saved} command={supply} blocked={blocked} canSubmit={canSubmit} onOpen={id=>{setPlanId(id);setNewPlanId("")}} onLoaded={loadPlan} onItem={id=>void openItem(id,"plan")} onOperation={chooseOperation} onReview={(source,op)=>void openPlanReview(source,op)}/>:null}
  {configuration&&!readOnly?<><ListingConfiguration>
    <ListingConfigurationStep step={1} description="从我的数据选择采集批次或自有商品。"><p className="break-words">{batchName??"请选择商品"}</p>{preparation?<p>完整批次 {preparation.count} 件</p>:null}<Button variant="outline" disabled={selectionBlocked} onClick={()=>setBatchPicker(true)}>{preparationId?"更换商品批次":"选择商品"}</Button><p>{isShopify?"在商品列表中选择一件商品。":"固定本次所选成员，原始商品资料不变。也可在列表勾选商品后创建所选计划。"}</p></ListingConfigurationStep>
    <ListingConfigurationStep step={2} description="先确定平台、站点及经营模式，再校验资料。"><p aria-label="当前目标平台" className="rounded-lg bg-muted px-3 py-2 text-sm">{platformLabel}</p><label className="grid gap-2 text-sm">目标店铺<Select value={storeId} disabled={!canReadStores||blocked||!!planId} onChange={e=>chooseStore(e.target.value)}><option value="">选择店铺</option>{stores.map(s=><option key={s.id} value={s.id}>{storeTargetLabel(s)} · {storeTargetStatus(s)}</option>)}</Select></label>{!canReadStores?<p className="text-xs text-warning-foreground">需要店铺查看权限。</p>:null}{storeTotal>100?<Pager next={storePage*100<storeTotal?"next":undefined} after={storePage>1?"previous":undefined} onNext={()=>changeStorePage(storePage+1)} onFirst={()=>changeStorePage(1)}/>:null}{planId&&<p className="mt-auto text-xs text-muted-foreground">已保存计划固定目标店铺，更换目标请新建计划。</p>}</ListingConfigurationStep>
    {amazonStore?<ListingConfigurationStep step={3} description="核对 Amazon 美国站商品"><p>在商品列表中打开一件商品，核对资料后确认提交。</p></ListingConfigurationStep>:<>
    <ListingConfigurationStep step={3} description="自动应用标准规则，智能体优化按需开启。"><p className="text-sm">{selectedStore?"已应用当前店铺的标准适配规则":"选择店铺后自动应用标准适配规则"}</p><p className="text-xs text-muted-foreground">校验类目、属性、价格、库存与图片。只有需要补齐或审核的商品才进入对应阶段。</p><Button variant="outline" size="sm" onClick={()=>setRuleDetails(true)}>查看规则</Button>{selectedStore?.platform==="tiktokshop"?<p className="text-xs text-muted-foreground">TikTok 首次准备请逐件打开“查看 / 补全”，选择官方发布方式与类目并保存。批量自动适配尚未开放。</p>:null}<label className="flex items-center gap-2 text-sm"><input type="checkbox" aria-label="开启智能体优化" checked={agentEnabled&&titleOptimizationSupported} disabled={blocked||!titleOptimizationSupported} onChange={e=>{setAgentEnabled(e.target.checked);setTitleChoice(undefined)}}/>可选智能体优化</label>{stores.find(store=>store.id===storeId)?.platform==="temu"?<p className="text-xs text-warning-foreground">TEMU 标题优化尚未开放，可继续手动补全商品资料。</p>:null}{agentEnabled&&titleOptimizationSupported?<div className="space-y-3"><label className="grid gap-2 text-sm">标题优化模板<Select value={validTitle?`${validTitle.templateId}:${validTitle.revision}`:""} onChange={e=>setTitleChoice(agentOptions?.titles.find(t=>`${t.templateId}:${t.revision}`===e.target.value))}><option value="">选择已启用模板</option>{agentOptions?.titles.filter(t=>t.executionMode!=="read_only").map(t=><option key={`${t.templateId}:${t.revision}`} value={`${t.templateId}:${t.revision}`}>{t.name} · v{t.revision}</option>)}</Select></label>{!agentOptions?<p className="text-xs text-muted-foreground">正在读取可用智能体与预算</p>:null}{agentOptions?.reason?<p className="text-xs text-warning-foreground">{agentOptions.reason}</p>:null}{validTitle?<p className="text-xs text-muted-foreground">每件预算上限 {formatMicropoints(validTitle.maximumPoints)} 积分 · 价格版本 {validTitle.priceVersion}</p>:null}{agentOptions?.imageReason?<p className="text-xs text-muted-foreground">图片优化：{agentOptions.imageReason}</p>:null}<Pager next={agentOptions?.nextCursor} after={agentAfter} onNext={()=>{setAgentAfter(agentOptions?.nextCursor);setTitleChoice(undefined)}} onFirst={()=>{setAgentAfter(undefined);setTitleChoice(undefined)}}/></div>:null}</ListingConfigurationStep>
    <ListingConfigurationStep step={4} description="核对所选商品、准确版本、目标、预算与发布方式。">{preparation?<p className="break-words text-sm">{batchName} · {preparation.count} 件</p>:null}<p className="text-sm">{targetLabel}</p><label className="grid gap-2 text-sm">提交方式{selectedStore?.platform==="shopify"?<p className="text-sm">上传为 Shopify 草稿</p>:<Select value={publicationMode} disabled={blocked||!!planId} onChange={e=>setPublicationMode(e.target.value as "platform"|"platform_draft")}><option value="platform">按平台原生方式提交</option>{selectedStore?.platform==="tiktokshop"?<option value="platform_draft">TikTok 平台草稿</option>:null}</Select>}</label><p className="text-xs text-muted-foreground">{isShopify?"每次上传一件商品。请在下方核对店铺和商品资料。":"预约时间由商品资料中的平台原生字段决定。预览时核对准确版本，符合条件后再确认继续。"}</p>{agentEnabled&&validTitle?<><ExecutionModelSummary model={validTitle}/><p className="text-xs">模板 {validTitle.name} v{validTitle.revision} · 整批预算上限 {formatMicropoints(BigInt(validTitle.maximumPoints)*BigInt(preparation?.count??0))} 积分 · {validTitle.executionMode==="full_access"?"按已授权策略本地采用":validTitle.executionMode==="auto_approve"?"程序校验后本地采用，需人工判断的保留审核":"人工审核并应用"}</p></>:null}<div className="mt-auto space-y-2">{planId?<Button variant="outline" disabled={blocked} onClick={newPlan}>新建上传计划</Button>:<>{!isShopify?<Button disabled={blocked||incomplete||!preparation||!selectedStore||agentEnabled&&!validTitle} onClick={()=>createPlan(true)}>预览整批上传</Button>:null}<Button variant="outline" disabled={blocked||!selected.size||!selectedStore||!preparation||agentEnabled&&!validTitle||isShopify&&selected.size!==1} onClick={()=>createPlan(false)}>{isShopify?"核对 Shopify 上传资料":`预览所选 ${selected.size||""} 件`}</Button></>}</div></ListingConfigurationStep>
    </>}
  </ListingConfiguration><ListingContinuationNotice/></>:null}
  {batchPicker?<CollectionDialog title="选择商品批次" onClose={()=>setBatchPicker(false)}>{batchSelection}</CollectionDialog>:null}
  {!preparationId&&(!configuration||readOnly)?<Card className="space-y-4 p-5"><h2>选择商品批次</h2>{batchSelection}</Card>:null}
  {preparationId&&!batchPicker&&prepError?<p role="alert" className="text-sm text-destructive">{errorMessage(prepError.code)}</p>:null}
  {preparationId?<>
   {!readOnly&&!amazonStore?<div className="flex flex-wrap justify-between gap-3"><div className="flex gap-2"><Button size="sm" variant={configuration?"default":"outline"} disabled={blocked} onClick={()=>{if(planId)newPlan();else setConfiguration(true)}}>{planId?"新建计划":"上传配置"}</Button><Button size="sm" variant={!configuration?"default":"outline"} onClick={()=>setConfiguration(false)}>商品列表</Button></div></div>:null}
   {(!configuration||readOnly)?<Card className="flex flex-wrap items-end gap-4 p-4"><div className="mr-auto"><p className="break-words text-sm font-medium">{batchName??(prepError?"批次暂不可读":"正在读取批次")}</p>{preparation?<p className="mt-1 text-xs text-muted-foreground">完整批次 {preparation.count} 件</p>:null}<Button variant="ghost" size="sm" onClick={()=>choosePreparation("")}>更换批次</Button></div><label className="grid min-w-48 gap-2 text-sm">目标店铺<Select value={storeId} disabled={!canReadStores||supply.busy||controlBusy} onChange={e=>chooseStore(e.target.value)}><option value="">选择店铺</option>{stores.map(s=><option key={s.id} value={s.id}>{storeTargetLabel(s)}</option>)}</Select></label></Card>:null}
   {needsStore?<Card className="p-5 text-sm" role="status">{canReadStores?"请选择目标店铺后查看此阶段的商品。":"查看此阶段的商品需要店铺查看权限。"}</Card>:<>
   {!readOnly && !amazonStore && <p className="text-sm text-muted-foreground">勾选仅限本页。翻页、筛选或更换店铺会清空选择，首次选店后将重新核对商品。</p>}
   {excluded.length>0 && <p role="status" className="text-sm text-warning-foreground">本页无法核对以下商品的原版本，已从本次选择中排除：{excluded.join("、")}。</p>}
   <Card className={styles.products}><div className="flex flex-wrap items-center justify-between gap-3 p-4"><p className="text-xs text-muted-foreground">{!loading&&!pageError?<>完整批次 {stagePage?.batchTotal??preparation?.count??total} 件，{amazonStore?`当前页显示 ${visible.length} 件。`:`筛选结果 ${total} 件。`}</>:null}</p><form className="flex min-w-0 gap-2" onSubmit={e=>{e.preventDefault();setKeyword(search.trim());setAfter(undefined);clearChoices()}}><Input aria-label="搜索供应链商品" disabled={!storeId} placeholder={storeId?"商品名称 / SKU / 批次":"请先选择目标店铺"} value={search} onChange={e=>setSearch(e.target.value)}/><label className="sr-only" htmlFor="supply-source-kind">商品来源</label><Select id="supply-source-kind" value={sourceKind} disabled={!storeId||loading} onChange={e=>{setSourceKind(e.target.value as CollectionSourceKind|"");setAfter(undefined);clearChoices()}}><option value="">来源：全部</option><option value="own">自有商品</option><option value="acquisition">采集商品</option><option value="market">供应市场</option><option value="sds_template">SDS 模板（未定制）</option><option value="sds_finished">SDS 定制成品</option></Select><Button type="button" variant="ghost" onClick={()=>{setKeyword("");setSearch("");setSourceKind("");setAfter(undefined);clearChoices()}}>重置</Button><Button type="submit" variant="outline">搜索</Button></form><div className="flex flex-wrap gap-2">{!amazonStore&&tab==="待审核"?<Button disabled={blocked||!context.permissions.includes("listingkit.admin.write")||!selected.size||visible.filter(r=>selected.has(r.summary.source.id)).some(r=>!r.fact?.review)} onClick={()=>setBulkReview(visible.filter(r=>selected.has(r.summary.source.id)).map(r=>r.fact!.review!))}>批量审核通过</Button>:null}{!readOnly&&!amazonStore?(planId?<p className="text-xs text-muted-foreground">保存或应用后，使用“检查进度并继续”推进原计划。</p>:<Button variant="outline" disabled={blocked||!selected.size||!storeId} onClick={()=>setConfiguration(true)}>配置所选商品上传</Button>):null}</div></div>
    {loading?<p className="p-6 text-sm">正在读取商品资料</p>:<Table className={styles.productTable}><TableHeader><TableRow><TableHead>选择</TableHead><TableHead>商品</TableHead><TableHead>来源 / 批次</TableHead><TableHead>目标</TableHead><TableHead>智能体</TableHead><TableHead>资料状态</TableHead><TableHead>操作</TableHead></TableRow></TableHeader><TableBody>{visible.map(({summary,fact,full,failed})=>{
     const {source,title,sku,thumbnail}=summary;
     const {target,publication,amazonResult}=full??{};
     const readingThis=reading?.key===rowsKey&&reading.id===source.id;
     return <TableRow key={source.id}><TableCell><input type="checkbox" disabled={amazonStore||failed} aria-label={`选择 ${title||source.source.productKey}`} checked={selected.has(source.id)} onChange={e=>{
     const checked=e.target.checked;
     setChoices(prior=>{
      const copy=new Map(prior);
      if (checked) {
       if(isShopify)copy.clear();
       copy.set(source.id,{version:sourceVersion(summary),title:title||source.id});
      } else copy.delete(source.id);
      return copy;
     });
    }}/></TableCell><TableCell>{!failed&&sourceMaterialsAvailable&&context.permissions.includes("workbench.supply.manage")&&(tab==="待上传"||fact?.stage==="waiting")?<Button size="sm" variant="outline" onClick={()=>setSourceMaterialsID(source.id)}>来源素材</Button>:null}<div className="flex items-center gap-3">{thumbnail?<Image src={thumbnail} alt="" width={48} height={48} unoptimized className="size-12 rounded-md object-cover"/>:<span aria-hidden="true" className="flex size-12 shrink-0 items-center justify-center rounded-md bg-muted text-xs text-muted-foreground">商品</span>}<div><p className="font-medium">{title||"未命名商品"}</p><p className="mt-1 text-xs text-muted-foreground">{sku??source.source.productKey}</p></div></div></TableCell><TableCell data-label="来源 / 批次"><p>{isResearchFixtureProduct(source.source.productKey)?"合成原件":source.source.kind==="own"?"自有商品":"采集商品"}</p><p className="mt-1 text-xs text-muted-foreground">{preparation?.name} · 来源版本 {source.source.version}</p></TableCell><TableCell data-label="目标"><p>{platformLabel}</p><p className="mt-1 text-xs text-muted-foreground">{selectedStore?.name??"未选择店铺"}</p></TableCell><TableCell data-label="智能体">{fact?.review?"标题优化 · 人工审核":target?.applyReceiptId?"标题优化 · 已应用":!full&&fact&&fact.stage!=="waiting"?"查看详情核对":"未启用"}</TableCell>
       <TableCell data-label="资料状态">{amazonStore?(amazonResult?.submission==="accepted"?"Amazon 已受理":amazonResult?.submission==="rejected"?"Amazon 未受理":amazonResult?.submission==="unknown"?"提交结果待确认":"待核对"):fact?fact.stage==="ready"?"待上传":stages.find(s=>stageKeys[s]===fact.stage):"待上传"}
       {failed?<p role="alert" className="text-destructive">无法读取此商品详情，请重试。</p>:null}
       {readingThis?<p role="status">正在核对商品资料…</p>:null}
       {fact&&full&&!target&&!publication?.receiptId&&!publication?.shopifyAttemptId?<p className="text-xs text-muted-foreground">未查到已保存的平台资料或发布回执。</p>:null}
       {publication?.product?<p className="mt-1 break-all text-xs text-success-foreground">SPU：{publication.product.spu_name}{target&&publication.recordId!==target.id?" · 原资料版本已上传":""}</p>:null}
       {publication?.product?<details className="mt-1 text-xs"><summary className="cursor-pointer">平台 SKC / SKU 编号</summary>{publication.product.skc_list.map(skc=><div className="my-2" key={skc.skc_name}><p>SKC：{skc.skc_name}</p>{skc.sku_list.map(sku=><p key={sku.sku_code}>{sku.supplier_sku} → {sku.sku_code}</p>)}</div>)}</details>:null}
       {publication?.walmart?<WalmartFeedResult key={`${scope.userId}:${scope.organizationId}:${storeId}:${publication.receiptId}`} value={publication} scope={scope} sourceId={source.id} storeId={storeId} onChanged={()=>setReload(n=>n+1)}/>:null}{selectedStore?.platform==="shopify"&&(target||publication?.shopify)?<ShopifyDraftResult key={`${scope.organizationId}:${scope.userId}:${storeId}:${source.id}:${publication?.receiptId??""}`} scope={scope} sourceId={source.id} storeId={storeId} publication={publication}/>:null}
       {publication?.temuProduct?<TemuCreatedProduct value={publication.temuProduct}/>:null}
       {publication?.tiktok?<TikTokCreatedProduct key={`${storeId}:${publication.receiptId}:${scope.userId}:${scope.organizationId}`} value={publication.tiktok} scope={scope} sourceId={source.id} storeId={storeId}/>:null}
       {target?<p className="text-xs text-muted-foreground">目标版本 {target.revision} · {(isWalmartTarget(target)||isShopifyTarget(target)?[]:isTikTokTarget(target)?target.tiktok.issues:isTemuTarget(target)?target.temu.issues:target.result.issues).length} 项待处理</p>:null}</TableCell>
       <TableCell>
       {fact&&!full?<Button variant="outline" disabled={readingThis||supply.busy} onClick={()=>void openItem(source.id,"result",summary)}>{failed?"重读此商品":fact.stage==="uploaded"?"查看发布结果":"查看资料与结果"}</Button>:null}
       {full&&publication?.product&&publication.receiptId&&publication.recordId?<Button variant="outline" disabled={supply.busy} onClick={()=>setUploaded(full)}>查看商品</Button>:null}{storeId&&full&&target&&"result" in target?<ColorSplitLinks scope={scope} detail={full.detail} storeId={storeId}/>:null}
       {!readOnly&&!failed&&process.env.NEXT_PUBLIC_GOOGLE_MERCHANT_ENABLED==="true"&&source.source.kind==="own"&&!isResearchFixtureProduct(source.source.productKey)?<Button asChild variant="outline"><Link href={"/workbench/listing/google/"+source.id+"?preparation="+source.preparationId}>上传到 Google Shopping</Link></Button>:null}
       {!readOnly&&!failed&&process.env.NEXT_PUBLIC_META_CATALOG_SIMULATION==="true"&&source.source.kind==="own"&&!isResearchFixtureProduct(source.source.productKey)?<Button asChild variant="outline"><Link href={"/workbench/listing/meta-catalog/"+source.id+"?preparation="+source.preparationId}>上传到 Meta 商品目录</Link></Button>:null}{amazonStore&&full?<Button variant="outline" disabled={!storeId||supply.busy} onClick={()=>setEditor(full)}>{amazonResult?.submission==="accepted"||amazonResult?.submission==="unknown"?"查看 Amazon 结果":"核对 Amazon 资料"}</Button>:!readOnly&&fact?.stage!=="uploaded"&&!publication?.recordId?<Button variant="outline" disabled={!storeId||failed||readingThis||supply.busy} onClick={()=>full?setEditor(full):void openItem(source.id,"edit",summary)}>查看 / 补全</Button>:null}
       {canManage && !failed && isShopify && shopifyImagesAvailable && source.source.kind==="own" ?
         <Button variant="outline" disabled={blocked} onClick={()=>setShopifyMediaRow({
          sourceId:source.id,storeId,product:publication?.shopify?.id.split("/").at(-1),
         })}>核对 Shopify 草稿图片</Button> : null}
       {canManage && full && target && isWalmartTarget(target) && publication?.recordId && publication.walmart &&
        (!readOnly || target.id===publication.recordId) && walmartRepairResults(publication).length>0 ?
         <Button variant="outline" disabled={blocked} onClick={()=>setEditor({...full,repairOnly:true})}>修复失败 SKU</Button> : null}{target&&!isTemuTarget(target)&&!isTikTokTarget(target)&&!isWalmartTarget(target)&&!isShopifyTarget(target)?<Button asChild size="sm" variant="outline"><Link href={`/workbench/listing/ready?record=${target.id}`} prefetch={false}>查看已保存资料</Link></Button>:null}{!failed&&!readOnly&&fact?.review?<Button size="sm" variant="outline" disabled={blocked} onClick={()=>setReview(fact!.review)}>查看重构结果</Button>:null}</TableCell></TableRow>
    })}</TableBody></Table>}
    {!loading&&unavailable>0?<p role="alert" className="p-4 text-sm">{unavailable===1?"此商品资料暂不可读":unavailable+" 件商品资料暂不可读"}，本页第 {stagePage?.items.flatMap((item,index)=>item.summary?[]:[index+1]).join("、")} 件未列出。请刷新后再操作整批商品。</p>:null}
    {!loading&&!pageError&&!unavailable&&!visible.length?<p className="p-6 text-sm text-muted-foreground">完整批次中没有符合此阶段及搜索条件的商品。</p>:null}<div className="p-4"><Pager next={next} after={after} onNext={()=>{setAfter(next);clearChoices()}} onFirst={()=>{setAfter(undefined);clearChoices()}}/></div></Card>
   </>}
   {!amazonStore?<Card className="space-y-3 p-5"><h2 className="font-semibold">操作进度</h2>
    {!storeId?<p className="text-sm text-muted-foreground">选择目标店铺后，可查看保存的操作历史。</p>:
     currentHistory?.error?<p role="alert" className="text-sm text-destructive">操作历史读取失败。{currentHistory.error}</p>:
     !currentHistory?.page?<p role="status" className="text-sm text-muted-foreground">正在读取操作历史…</p>:
     currentHistory.page.items.length?<label className="grid gap-2 text-sm">历史操作
      <Select value={operationId} onChange={e=>chooseOperation(e.target.value)}>
       <option value="">选择操作</option>
       {operationId&&!currentHistory.page.items.some(o=>o.id===operationId)&&<option value={operationId}>当前操作（不在本页）</option>}
       {currentHistory.page.items.map(o=><option key={o.id} value={o.id}>{operationLabels[o.input.action]} · {new Date(o.createdAt).toLocaleString("zh-CN")} · {operationLabels[o.status]} {o.completed}/{o.count}</option>)}
      </Select>
     </label>:<p className="text-sm text-muted-foreground">{historyAfter?"本页没有更多操作记录。":"当前批次在这家店铺还没有操作记录。"}</p>}
    <Pager next={currentHistory?.page?.nextCursor} after={historyAfter} onNext={()=>setHistoryAfter(currentHistory?.page?.nextCursor)} onFirst={()=>setHistoryAfter(undefined)}/>
    {controlFailure&&<p role="alert" className="break-all text-sm text-destructive">操作编号：{controlFailure.id}。{controlFailure.message}</p>}
   {operationId&&!currentDetail&&<p role="status" className="text-sm text-muted-foreground">正在读取操作详情…</p>}
   {currentDetail?.error&&<p role="alert" className="text-sm text-destructive">操作详情读取失败。{currentDetail.error}</p>}
   {operation?<><p className="text-sm">{operationLabels[operation.input.action]} · {operationLabels[operation.status]} · {operation.completed}/{operation.count}</p><p className="break-all text-xs text-muted-foreground">操作编号：{operation.id}</p>{!readOnly&&operation.status!=="completed"&&operation.status!=="cancelled"?<div className="flex gap-2"><Button variant="outline" disabled={blocked} onClick={()=>void control("ensure")}>确认原执行已启动</Button><Button variant="outline" disabled={blocked} onClick={()=>void control("cancel")}>取消未开始商品</Button></div>:null}<Table><TableHeader><TableRow><TableHead>商品编号</TableHead><TableHead>结果</TableHead><TableHead>说明</TableHead></TableRow></TableHeader><TableBody>{operationItems.map(i=><TableRow key={i.sourceId}><TableCell className="max-w-48 break-all text-xs">{i.sourceId}</TableCell><TableCell>{i.confirmedShopify?"已核实 Shopify 商品":i.confirmedProduct?"原执行 UNKNOWN，已核实成功":i.confirmedTemuProduct?"原执行 UNKNOWN，已保留创建回执":itemLabels[i.status]}</TableCell><TableCell>{i.note}{i.confirmedShopify?<p className="mt-1 break-all text-xs">Shopify 商品编号 {i.confirmedShopify.id.split("/").at(-1)}</p>:null}{i.confirmedProduct?<p className="mt-1 break-all text-xs text-success-foreground">SPU：{i.confirmedProduct.spu_name}</p>:null}{i.confirmedTemuProduct?<TemuCreatedProduct value={i.confirmedTemuProduct}/>:null}{i.confirmedWalmart?<p className="break-all text-xs">已受理 Feed：{i.confirmedWalmart.feedId}；处理结果请在商品中查询。</p>:null}{i.confirmedTikTok?<TikTokCreatedProduct value={i.confirmedTikTok}/>:null}{operation?.input.action==="upload"&&i.status==="unknown"&&selectedStore?.platform!=="shopify"&&!i.confirmedProduct&&!i.confirmedTemuProduct&&!i.confirmedTikTok&&!i.confirmedWalmart&&!i.confirmedShopify&&i.recordId&&i.resultReference?<Button variant="outline" size="sm" disabled={blocked||!canSubmit} onClick={()=>setResolveItem(i)}>查看待核实结果</Button>:null}{!readOnly&&i.status==="review"&&i.recordId&&i.resultReference?<Button variant="outline" size="sm" disabled={blocked} onClick={()=>setReview(i)}>查看 / 审核</Button>:null}</TableCell></TableRow>)}</TableBody></Table><Pager next={itemNext} after={itemAfter} onNext={()=>setItemAfter(itemNext)} onFirst={()=>setItemAfter(undefined)}/></>:null}
   </Card>:null}
  </>:null}
  {ruleDetails?<CollectionDialog title="标准适配规则" onClose={()=>setRuleDetails(false)}><p className="text-sm">标准规则读取当前店铺对应应用的官方要求，包括类目、属性、品牌、售价或供货价、库存及图片。选择具体商品后，可在“查看 / 补全”中读取该类目的详细字段。</p><p className="text-sm text-muted-foreground">规则只生成目标平台资料，保留原始商品信息。各平台字段分别按实际经营模式与官方规格校验。</p><Button variant="outline" onClick={()=>{setRuleDetails(false);setConfiguration(false)}}>查看商品资料</Button></CollectionDialog>:null}
  {!readOnly&&bulkReview?<CollectionDialog title="批量审核通过" onClose={()=>{if(!supply.busy&&!supply.pending){setBulkReview(undefined);setReload(n=>n+1)}}}><BulkListingReviewPanel scope={scope} storeId={storeId} items={bulkReview} command={supply} permissions={context.permissions}/></CollectionDialog>:null}
  {!readOnly&&review?<CollectionDialog title="审核智能体建议" onClose={()=>{if(!supply.busy)setReview(undefined)}}><ListingReviewPanel scope={scope} storeId={storeId} item={review} command={supply} saved={saved} permissions={context.permissions} roles={context.roles} onApplied={(p,r)=>{setSaved(n=>n+1);setReload(n=>n+1);setNotice("审核结果已应用，请核对原计划后继续上传。");void Promise.all([readSupplySource(scope,r.source.id),readSupplyTarget(scope,r.source.id,storeId)]).then(([detail,target])=>{if(target.id!==r.id){setError("REVISION_CONFLICT");return}setReview(undefined);setEditor({detail,target,appliedProposal:p})}).catch(e=>setError(codeOf(e)))}}/></CollectionDialog>:null}
  {resolveItem?<CollectionDialog title="核实原上传结果" onClose={()=>{if(!supply.busy)setResolveItem(undefined)}}><UploadResolutionPanel scope={scope} item={resolveItem} command={supply} disabled={blocked||!canSubmit}/></CollectionDialog>:null}
  {canManage && selectedStore?.platform==="shopify" && shopifyMediaRow?.storeId===storeId ?
   <CollectionDialog title="核对已有 Shopify 草稿的图片" className="w-[min(880px,calc(100vw-32px))]" onClose={()=>setShopifyMediaRow(undefined)}>
    <ShopifyMediaPreviewPanel key={shopifyMediaRow.sourceId} scope={scope} sourceId={shopifyMediaRow.sourceId}
     storeId={storeId} storeName={selectedStore.name} disabled={blocked} canConfirm={canSubmit} initialProduct={shopifyMediaRow.product}/>
   </CollectionDialog> : null}
  {uploaded?.publication?<CollectionDialog title="已上传商品详情" className="w-[min(1120px,calc(100vw-32px))]" onClose={()=>{if(!supply.busy)setUploaded(undefined)}}><SheinUploadedProduct key={scope.organizationId+":"+storeId+":"+uploaded.publication.receiptId} scope={scope} sourceId={uploaded.detail.source.id} storeId={storeId} storeName={selectedStore?.name??storeId} publication={uploaded.publication} command={supply} canSubmit={canSubmit&&canManage&&!blocked}/></CollectionDialog>:null}
  {editor&&(!readOnly||editor.repairOnly||amazonStore)?<CollectionDialog title={amazonStore?"Amazon 商品刊登":editor.repairOnly?"修复 Walmart 失败 SKU":"商品资料与平台适配"} onClose={()=>{if(!supply.busy){setEditor(undefined);if(amazonStore)setReload(n=>n+1)}}}>{amazonStore&&selectedStore?<AmazonListingPanel key={`${scope.userId}:${scope.organizationId}:${editor.detail.source.id}:${storeId}`} scope={scope} source={editor.detail} storeId={storeId} storeName={selectedStore.name} canManage={canManage} canSubmit={canSubmit} resultOnly={readOnly}/>:selectedStore?.platform==="shopify"?<ShopifyDraftEditor key={`${editor.detail.source.id}:${storeId}`} scope={scope} source={editor.detail} storeId={storeId} storeName={selectedStore.name} imagesAvailable={shopifyImagesAvailable} inventoryRevision={saved} appliedProposal={editor.appliedProposal} existing={editor.target&&isShopifyTarget(editor.target)?editor.target:undefined} command={supply} disabled={blocked}/>:(editor.target&&isWalmartTarget(editor.target)||selectedStore?.platform==="walmart")?<WalmartTargetEditor key={`${scope.userId}:${scope.organizationId}:${editor.detail.source.id}:${storeId}`} scope={scope} source={editor.detail} storeId={storeId} existing={editor.target&&isWalmartTarget(editor.target)?editor.target:undefined} command={supply} disabled={blocked} saved={saved} completionAvailable={completionAvailable} publication={editor.publication} repairOnly={editor.repairOnly}/>:(editor.target&&isTikTokTarget(editor.target)||selectedStore?.platform==="tiktokshop")?<TikTokTargetEditor key={`${editor.detail.source.id}:${storeId}`} scope={scope} source={editor.detail} storeId={storeId} existing={editor.target&&isTikTokTarget(editor.target)?editor.target:undefined} command={supply} disabled={blocked} saved={saved} completionAvailable={completionAvailable}/>:(editor.target&&isTemuTarget(editor.target)||stores.find(s=>s.id===storeId)?.platform==="temu")?<TemuTargetEditor key={`${editor.detail.source.id}:${storeId}`} scope={scope} source={editor.detail} storeId={storeId} existing={editor.target&&isTemuTarget(editor.target)?editor.target:undefined} command={supply} disabled={blocked} saved={saved} completionAvailable={completionAvailable}/>:<ListingTargetEditor key={`${editor.detail.source.id}:${storeId}`} scope={scope} source={editor.detail} storeId={storeId} existing={editor.target&&!isWalmartTarget(editor.target)&&!isShopifyTarget(editor.target)&&!isTemuTarget(editor.target)&&!isTikTokTarget(editor.target)?editor.target:undefined} appliedProposal={editor.appliedProposal} command={supply} disabled={blocked} saved={saved} completionAvailable={completionAvailable} materialsAvailable={materialsAvailable}/>}</CollectionDialog>:null}
 </ListingStagePage>;
}
function storeTargetLabel(store:WorkbenchStore){return store.platform==="amazon"?`${store.name} · Amazon 美国站`:`${store.name} · ${store.platform==="shopify"?"Shopify":store.platform.toUpperCase()}${store.region?` · ${store.region}`:""}`}
function storeTargetStatus(store:WorkbenchStore){
 if(store.platform==="shopify"){
  if(store.connectionStatus!=="connected")return "需连接店铺";
  if(store.serviceStatus==="suspended")return "店铺服务已暂停";
  return "已连接";
 }
 return store.connectionStatus==="connected"&&store.serviceStatus==="active"?"已连接":"需完善连接或服务";
}
function isWalmartRepairSave(intent:SupplyIntent|null|undefined,storeId:string){
 if(intent?.route!=="save-target")return false;
 const result=walmartTargetInputSchema.safeParse(intent.command);
 return result.success&&result.data.storeId===storeId&&!!result.data.walmart.repairFrom&&!!result.data.walmart.repairSKUs?.length;
}
function isWalmartTarget(value:SupplySavedTarget):value is WalmartSupplyTarget{return "walmart" in value}
function isShopifyTarget(value:SupplySavedTarget):value is ShopifySupplyTarget{return "shopify" in value}
function isTikTokTarget(value:SupplySavedTarget):value is TikTokSupplyTarget{return "tiktok" in value} function isTemuTarget(value:SupplySavedTarget):value is TemuSupplyTarget{return "temu" in value}
function Pager({next,after,onNext,onFirst}:{next?:string;after?:string;onNext:()=>void;onFirst:()=>void}){return <div className="flex gap-2">{after?<Button size="sm" variant="ghost" onClick={onFirst}>回到首页</Button>:null}{next?<Button size="sm" variant="outline" onClick={onNext}>下一页</Button>:null}</div>}
function codeOf(e:unknown){return e instanceof SupplyAPIError?e.code:"DEPENDENCY_UNAVAILABLE"}
function errorMessage(code:string){return ({NOT_FOUND:"未找到当前身份下的记录。",PERMISSION_DENIED:"当前权限不足。",REVISION_CONFLICT:"资料或店铺上下文已变化，请刷新核对。",NOT_READY:"当前资料尚未满足条件。",OUTCOME_UNKNOWN:"原操作结果待核实，请保留原操作编号。",DEPENDENCY_UNAVAILABLE:"暂时无法读取资料，请刷新重试。"} as Record<string,string>)[code]??code}
