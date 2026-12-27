"use client";
import {useEffect,useRef,useState} from "react";
import {productName} from "./listing-product-name";
import {ShopifyDraftDetails} from "./shopify-draft-details";
import Link from "next/link";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {CollectionDialog} from "../collections/collection-page";
import {listUploadPlans,readUploadPlan,previewUploadPlan,type SupplyScope} from "@/lib/api/supply-chain";
import type {UploadPlan,UploadPlanPreview} from "@/lib/contracts/upload-plan";
import {listingStageHref} from "@/lib/workbench/listing-navigation";
import type {ListingCommandState} from "./use-listing-command";

const labels:Record<string,string>={adapt:"生成平台资料",optimize:"智能体优化",upload:"提交到平台",missing:"待补全",review:"待审核并应用",pending:"等待执行",running:"处理中",succeeded:"已提交／回执已保留",asset_retained:"仅远端资产已保留",unknown:"原结果待核实",failed:"原操作失败",denied:"权限不足",cancelled:"已取消",rejected:"审核已拒绝",unavailable:"原结果暂不可读",channel_exists:"该渠道已有其他版本回执"};
const chatSteps:Record<string,string>={
 succeeded:"已提交，请查看草稿状态。",asset_retained:"已保存部分素材，草稿尚未创建。",unknown:"草稿创建结果待确认，请查看草稿状态。",
 failed:"未能创建草稿，请查看刊登记录。",unavailable:"暂时无法查询，请稍后重试。",channel_exists:"店铺已有刊登记录，请先核对商品。",
};
function PlanPicker({scope,stores,onOpen,onNew,blocked,historyBlocked}:PickerProps & Pick<Props,"scope"|"onOpen"|"blocked">){
 const [after,setAfter]=useState<string>();
 const [page,setPage]=useState<Awaited<ReturnType<typeof listUploadPlans>>|null>();
 const open=after!==undefined;
 function show(cursor?:string){
  setPage(undefined);
  setAfter(cursor);
 }
 useEffect(()=>{
  if(after===undefined)return;
  const request=new AbortController();
  void listUploadPlans(scope,{limit:20,after:after||undefined},request.signal)
   .then(value=>{if(!request.signal.aborted)setPage(value)})
   .catch(()=>{if(!request.signal.aborted)setPage(null)});
  return ()=>request.abort();
 },[after,scope]);

 return <Card className="space-y-3 p-4" aria-label="上传计划">
  <div className="flex flex-wrap gap-2">
   {onNew&&<Button disabled={blocked} onClick={()=>{show();onNew()}}>新建上传</Button>}
   <Button variant="outline" aria-expanded={open} disabled={historyBlocked}
    onClick={()=>show(open?undefined:"")}>继续原计划</Button>
  </div>
  {open&&(page===undefined?<p role="status">正在读取上传计划…</p>:
   page===null?<p role="alert">无法读取上传计划，请收起后重试。</p>:<>
    {!page.items.length&&<p className="text-sm text-muted-foreground">暂无已保存的上传计划。</p>}
    <ul className="space-y-2">{page.items.map(p=>{
     const store=stores?.find(s=>s.id===p.input.storeId);
     const name=productName(p);
     return <li key={p.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border p-3">
      <div className="min-w-0 flex-1 basis-56 space-y-1 break-words">
       <p className="text-sm font-medium">{name||p.count+" 件商品"}</p>
       <p className="text-sm">{store?.name??"店铺待核对"} · {p.input.publicationMode==="platform_draft"?"平台草稿":"按平台原生方式提交"}{p.cancelled?" · 后续步骤已停止":""}</p>
       <div className="flex flex-wrap gap-x-3 text-xs text-muted-foreground">
        <time dateTime={p.createdAt}>{new Date(p.createdAt).toLocaleString("zh-CN")}</time>
        <details><summary className="cursor-pointer">查看编号</summary>
         <p className="break-all">计划 {p.id} · 店铺 {p.input.storeId}</p>
        </details>
       </div>
      </div>
      <Button variant="outline" disabled={blocked} onClick={()=>onOpen(p.id)}>打开原计划</Button>
     </li>;
    })}</ul>
    {after&&<Button size="sm" variant="ghost" onClick={()=>show("")}>返回第一页</Button>}
    {page.nextCursor&&<Button size="sm" variant="outline" onClick={()=>show(page.nextCursor)}>下一页计划</Button>}
   </>)}
 </Card>;
}

type PickerProps={
 stores?:ReadonlyArray<{id:string;name:string}>;
 historyBlocked?:boolean;
 onNew?:()=>void;
};
type Props=PickerProps & {chat?:boolean;onDraftConfirm?:(view:UploadPlanPreview)=>void;draftEdit?:{allowed:(view:UploadPlanPreview)=>boolean;open:(view:UploadPlanPreview)=>void};scope:SupplyScope;storePlatform?:string;storeName?:string;planId:string;autoPreview?:string;reload:number;command:ListingCommandState;blocked:boolean;canSubmit:boolean;onOpen:(id:string)=>void;onLoaded:(plan:UploadPlan)=>void;onRecheck?:(plan:UploadPlan)=>void;onItem:(source:string)=>void;onOperation:(id:string)=>void;onReview:(source:string,operation:string)=>void};
export function UploadPlanPanel({stores,historyBlocked,onNew,chat=false,onDraftConfirm,draftEdit,scope,storePlatform,storeName,planId,autoPreview,reload,command,blocked,canSubmit,onOpen,onLoaded,onRecheck,onItem,onOperation,onReview}:Props){
 const [storedPlan,setPlan]=useState<UploadPlan>(),[loadedKey,setLoadedKey]=useState(""),[approved,setApproved]=useState<{key:string;value:UploadPlanPreview}>(),[confirm,setConfirm]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState("");
 const loaded=useRef(onLoaded);useEffect(()=>{loaded.current=onLoaded},[onLoaded]);
 const draftLabel=storePlatform==="shopify"?"Shopify 草稿":storePlatform==="tiktokshop"?"TikTok 平台草稿":"平台草稿";
 const autoDone=useRef("");
 const active=useRef(false),request=useRef<AbortController|null>(null);
 useEffect(()=>()=>request.current?.abort(),[]);
 const loadKey=JSON.stringify([scope,planId,reload]);
 const plan=loadedKey===loadKey?storedPlan:undefined;
 const preview=approved?.key===loadKey?approved.value:undefined;
 const shopify=preview?.items[0]?.facts.shopifyConfirmation;
 const isShopify=storePlatform==="shopify"||!!shopify;
 const shopifyApprovalMissing=isShopify&&!!preview?.counts.upload&&(!shopify||preview.count!==1||preview.plan.count!==1);
 useEffect(()=>{if(!planId)return;const c=new AbortController();let live=true;request.current=c;
  void readUploadPlan(scope,planId,c.signal).then(async v=>{
   if(!live)return;setError("");setLoadedKey(loadKey);setApproved(undefined);setConfirm(false);
   setPlan(v);loaded.current(v);
    if(autoPreview===v.id&&autoDone.current!==v.id&&!blocked){
     autoDone.current=v.id;setBusy(true);
     const checked=await previewUploadPlan(scope,v.id,{expectedRevision:v.revision},c.signal);
     if(live){setApproved({key:loadKey,value:checked});setPlan(checked.plan);setConfirm(true);setBusy(false)}
    }
  }).catch(()=>{if(live){setBusy(false);setPlan(undefined);setApproved(undefined);setConfirm(false);setError("无法读取本人当前企业的上传计划或当前进度，请刷新重试。")}});
  return()=>{live=false;c.abort();request.current?.abort()};
 },[scope,planId,reload,autoPreview,blocked,loadKey]);
 async function inspect(){if(!plan||blocked||active.current)return;active.current=true;setBusy(true);setError("");setApproved(undefined);const c=new AbortController();request.current=c;
  try{const v=await previewUploadPlan(scope,plan.id,{expectedRevision:plan.revision},c.signal);if(!c.signal.aborted){setApproved({key:loadKey,value:v});setPlan(v.plan);setConfirm(true)}}catch{if(!c.signal.aborted)setError("资料、店铺或原操作已变化，无法继续。请刷新后重新核对。")}finally{active.current=false;if(!c.signal.aborted)setBusy(false)}
 }
 function proceed(){
  if(!preview||blocked||preview.actionable===0||!!preview.counts.upload&&!canSubmit||shopifyApprovalMissing)return;
  setConfirm(false);
  setApproved(undefined);
  if(chat&&shopify&&preview.items.length===1&&preview.items[0]?.step==="upload")onDraftConfirm?.(preview);
  void command.execute("continue-upload-plan",{planId:preview.plan.id,expectedRevision:preview.plan.revision,previewHash:preview.hash,
   ...(shopify?.initialInventoryHash?{initialInventoryHash:shopify.initialInventoryHash,sourceIds:[preview.items[0]!.item.sourceId]}:{})});
 }
 const context=plan?{preparation:plan.input.preparationId,store:plan.input.storeId,plan:plan.id,mode:"platform" as const}:{};
 if (chat && storePlatform==="shopify" && planId) {
  const item = preview?.items[0];
  const operation = item?.item.uploadOperationId || item?.item.optimizeOperationId || item?.item.adaptOperationId;
  return <section aria-label="核对 Shopify 草稿" className="min-w-0 space-y-3 text-sm">
   {error ? <p role="alert">暂时无法读取草稿资料，请稍后重试。</p> : null}
   {plan?.cancelled ? <>
    <p>本次刊登已停止。</p>
    {onRecheck ? <Button variant="outline" disabled={blocked||busy} onClick={()=>onRecheck(plan)}>按新版资料重新核对</Button> : null}
   </> : !plan && !error ? <p role="status">正在读取草稿资料…</p> : null}
   {plan && !plan.cancelled && (confirm && preview && item ? <>
    {shopify && item.step==="upload" ? <>
     <p className="text-muted-foreground">确认后将在 {shopify.shopDomain} 创建草稿，暂不发布到在线商店。</p>
     <ShopifyDraftDetails draft={shopify}/>
    </> : <p role="status">{chatSteps[item.step]??labels[item.step]}</p>}
    {shopifyApprovalMissing ? <p role="alert">请重新核对商品和店铺后再创建草稿。</p> : null}
    {!!preview.counts.upload && !canSubmit ? <p role="alert">当前账号没有创建 Shopify 草稿的权限。</p> : null}
    <div className="flex flex-wrap gap-2">
     {item.step==="missing" && <Button variant="outline" onClick={()=>onItem(item.item.sourceId)}>补全商品资料</Button>}
     {item.step==="review" && item.item.optimizeOperationId && <Button variant="outline" onClick={()=>onReview(item.item.sourceId,item.item.optimizeOperationId!)}>审核商品建议</Button>}
     {operation && <Button variant="outline" onClick={()=>onOperation(operation)}>查看刊登记录</Button>}
     {preview.actionable>0 && <Button disabled={blocked||busy||!!preview.counts.upload&&!canSubmit||shopifyApprovalMissing} onClick={proceed}>
      {preview.counts.upload?(shopify?.initialInventory?"确认创建 Shopify 草稿并设置首次库存":"确认创建草稿"):"继续准备草稿"}
     </Button>}
     {draftEdit?.allowed(preview)?<Button variant="outline" disabled={blocked||busy||!canSubmit} onClick={()=>{
      setApproved(undefined);setConfirm(false);draftEdit.open(preview);
     }}>返回修改</Button>:<Button variant="outline" disabled={busy} onClick={()=>setConfirm(false)}>返回核对</Button>}
    </div>
   </> : <div className="flex flex-wrap gap-2">
    <Button disabled={blocked||busy} onClick={()=>void inspect()}>{busy?"正在核对…":"预览草稿"}</Button>
    <Button variant="ghost" disabled={blocked||busy} onClick={()=>void command.execute("cancel-upload-plan",{planId:plan.id,expectedRevision:plan.revision})}>停止后续步骤</Button>
   </div>)}
  </section>;
 }
 if(!planId)return <PlanPicker key={JSON.stringify([scope,reload,historyBlocked])} {...{scope,stores,historyBlocked,onNew,blocked,onOpen}}/>;
 return <Card className="space-y-4 p-5" aria-label="原上传计划">
  <div className="flex flex-wrap items-center justify-between gap-3"><div><h2 className="font-semibold">继续原上传计划</h2><p className="mt-1 text-sm text-muted-foreground">补全保存、审核应用后，回到原计划核对并继续。刷新不会重新提交。</p></div><Button variant="outline" disabled={blocked||busy||!plan||plan.cancelled} onClick={()=>void inspect()}>{busy?"正在核对完整计划…":"检查进度并继续"}</Button></div>
  {error?<p role="alert" className="text-sm text-destructive">{error}</p>:null}
  {plan?<><p className="break-all text-xs text-muted-foreground">计划 {plan.id} · 修订 {plan.revision} · {plan.cancelled?"后续步骤已停止":"进行中"} · 固定 {plan.count} 件 · {plan.input.publicationMode==="platform_draft"?draftLabel:"按原生平台方式提交"}</p><p className="break-all text-xs text-muted-foreground">规则：标准适配 · 智能体：{plan.input.titleTemplateId?`${plan.input.titleTemplateId} v${plan.input.titleTemplateRevision}`:"未启用"}</p><div className="flex flex-wrap gap-3">{!plan.cancelled?<Button variant="outline" disabled={blocked||busy} onClick={()=>void command.execute("cancel-upload-plan",{planId:plan.id,expectedRevision:plan.revision})}>停止后续步骤</Button>:null}<Button asChild variant="outline"><Link href={listingStageHref("missing",context)}>补全原计划资料</Link></Button><Button asChild variant="outline"><Link href={listingStageHref("review",context)}>审核原计划建议</Link></Button></div></>:error?null:<p role="status" className="text-sm">正在读取原计划…</p>}
  {confirm&&preview?<CollectionDialog title={isShopify?"核对 Shopify 上传资料":"确认继续上传"} onClose={()=>setConfirm(false)}>{isShopify?<>
   <p className="break-all text-sm">目标店铺：{storeName??"Shopify"}{shopify?`（${shopify.shopDomain}）`:""}</p>
   <p className="text-sm text-muted-foreground">确认后在 Shopify 创建商品草稿，商品会保留在店铺后台。</p>
  </>:<><p className="text-sm">原计划 {preview.plan.id} · 固定 {preview.plan.count} 件 · 本次核对 {preview.count} 件</p><p className="break-all text-sm">目标店铺：{preview.plan.input.storeId} · {preview.plan.input.publicationMode==="platform_draft"?`上传为 ${draftLabel}`:"按已保存的原生方式提交"}</p></>}<dl className="grid gap-2 text-sm sm:grid-cols-2">{Object.entries(preview.counts).map(([step,count])=><div key={step}><dt className="text-muted-foreground">{labels[step]}</dt><dd>{count} 件</dd></div>)}</dl><p className="text-sm text-muted-foreground">只继续当前可执行的 {preview.actionable} 件。已成功、拒绝、失败、取消及结果待核实的原操作保持原结果。平台时间与提交方式沿所列准确资料版本。</p>
   <div className="max-h-72 space-y-2 overflow-y-auto">{preview.items.map(v=><div key={v.item.sourceId} className="space-y-2 rounded-lg border border-border p-3 text-sm"><p className="break-all">{isShopify?labels[v.step]:`${v.item.sourceId} · ${labels[v.step]}${v.facts.hasTarget?` · 目标版本 ${v.facts.target.revision}`:""}`}</p>{v.facts.shopifyConfirmation?<ShopifyDraftDetails draft={v.facts.shopifyConfirmation}/>:<>
    {!isShopify&&v.facts.hasTarget?<p className="break-all text-xs text-muted-foreground">资料 {v.facts.target.recordId}</p>:null}
    {v.facts.publicationSummary?.map((text,i)=><p key={i} className="break-all text-xs">{text}</p>)}
   </>}<div className="flex flex-wrap gap-2">{v.step==="missing"?<Button size="sm" variant="outline" onClick={()=>{setConfirm(false);onItem(v.item.sourceId)}}>补全此商品</Button>:null}{v.step==="review"&&v.item.optimizeOperationId?<Button size="sm" variant="outline" onClick={()=>{setConfirm(false);onReview(v.item.sourceId,v.item.optimizeOperationId!)}}>审核并应用</Button>:null}{(v.item.uploadOperationId||v.item.optimizeOperationId||v.item.adaptOperationId)?<Button size="sm" variant="ghost" onClick={()=>{setConfirm(false);onOperation((v.item.uploadOperationId||v.item.optimizeOperationId||v.item.adaptOperationId)!)}}>查看原操作</Button>:null}</div></div>)}</div>{preview.count>preview.items.length?<p className="text-xs text-muted-foreground">明细展示前 {preview.items.length} 件，以上计数与本次确认覆盖完整 {preview.count} 件；其余商品可在原批次列表查看。</p>:null}
   {!!preview.counts.upload&&!canSubmit?<p role="alert" className="text-sm text-destructive">当前身份没有平台提交权限。</p>:null}{shopifyApprovalMissing?<p role="alert" className="text-sm text-destructive">请重新核对一件商品和目标店铺后再上传。</p>:null}
   <Button disabled={blocked||preview.actionable===0||!!preview.counts.upload&&!canSubmit||shopifyApprovalMissing} onClick={proceed}>{isShopify&&preview.counts.upload?"确认上传为草稿":`确认继续 ${preview.actionable} 件`}</Button>
  </CollectionDialog>:null}
 </Card>;
}
