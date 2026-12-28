"use client";

import type {ReviewedProduct} from "../ai-workbench/chat-product-summary";
import {useCallback, useEffect, useRef, useState} from "react";
import Image from "next/image";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {readSupplyPublicationStatus, shopifySupplyRules, supplyInventory, type SupplyScope} from "@/lib/api/supply-chain";
import {inventorySchema, shopifyTargetInputSchema, type shopifyDraftProductCheck, type shopifyRulesResponseSchema, type ShopifySupplyTarget, type SupplyPublication, type SupplySourceDetail} from "@/lib/contracts/supply-chain";
import {readSelectedProductGallery} from "@/lib/api/product-image-set";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {SHOPIFY_MAX_DRAFT_IMAGES} from "@/lib/contracts/shopify-model";
import type {z} from "zod";
import type {ProductTitleProposal} from "@/lib/api/product-title-review";
import {ProductImageSetPanel} from "../acquisition/product-image-set-panel";
import type {ListingCommandState} from "./use-listing-command";
import {UploadedOriginalsControl} from "./uploaded-originals-control";

type ProductProblem = NonNullable<z.infer<typeof shopifyDraftProductCheck>["problem"]>;
type RulesView = z.infer<typeof shopifyRulesResponseSchema>["shopify"];
const priceFormat = shopifyTargetInputSchema.shape.shopify.shape.prices.element;

function productProblemText(problem: ProductProblem, variantNames: string[]) {
 const name = "variant" in problem ? variantNames[problem.variant - 1] || `规格 ${problem.variant}` : "";
 switch (problem.field) {
  case "title": return "请补充或修正商品标题。";
  case "description": return "请检查商品描述的长度和格式。";
  case "variantCount": return "此商品最多可带 30 个规格，请减少规格后重新核对。";
  case "optionCount": return "此商品最多可带 3 种规格选项，请减少选项后重新核对。";
  case "optionName": return `${name}：请核对规格选项名称，确保已填写且不重复。`;
  case "sku": return `${name}：请核对 SKU 格式，最多可填 128 个字符。`;
  case "variantOptions": return `${name}：请核对规格选项，每个规格需要填写同一组选项。`;
  case "duplicateVariant": return `${name}：与另一规格的选项组合重复，请修改商品资料。`;
  case "variantOptionMissing": return `${name}：请补充「${problem.option}」。`;
  case "variantOptionValue": return `${name}：请核对「${problem.option}」的值和大小写。`;
 }
}

type ApprovedImage = z.infer<typeof inventorySchema>["assets"][number];


function usableImage(image:ApprovedImage){
 return image.role!=="design" && image.url.startsWith("https://");
}

// Only the complete public carousel can carry the product's cover and order.
// Ordinary uploads also have positions, but may have a separately chosen cover.
async function confirmedCarousel(
 scope:SupplyScope, itemId:string, original:Pick<SupplySourceDetail["source"]["source"],"productKey"|"publicationId"|"version">,
 assets:ApprovedImage[], signal:AbortSignal, adopted?:{version:string;applyReceiptId:string},
){
 if(!assets.some(a=>a.presentation))return;
 if(assets.length>SHOPIFY_MAX_DRAFT_IMAGES || new Set(assets.map(a=>a.id)).size!==assets.length ||
    new Set(assets.map(a=>a.url)).size!==assets.length)return [];
 const ordered=[...assets].sort((a,b)=>(a.presentation?.order??0)-(b.presentation?.order??0));
 if(!ordered.every((a,i)=>usableImage(a)&&a.presentation?.group==="carousel"&&a.presentation.order===i+1&&
    !a.presentation.color&&!a.presentation.variant_id))return [];
 try{
  const gallery=await readSelectedProductGallery(scope,itemId,original,signal,adopted);
  if(!gallery)return;
  if(gallery.length===ordered.length&&ordered.every((a,i)=>a.url===gallery[i].url))return ordered.map(a=>a.id);
 }catch{
  signal.throwIfAborted();
 }
 return [];
}

type ShopifyDraftEditorProps = {
 scope: SupplyScope;
 source: SupplySourceDetail;
 storeId: string;
 storeName: string;
 appliedProposal?: ProductTitleProposal;
 disabled: boolean;
 chat?:boolean;
 reviewed?:ReviewedProduct;
 takeApproval?:()=>boolean;
 onConfirmedTarget?:(input:z.infer<typeof shopifyTargetInputSchema>)=>Promise<void>;
 onEdit?:()=>void;
 saved?:boolean;
 imagesAvailable?: boolean;
 inventoryRevision?: number;
 rulesRevision?: number;
 requiredMainImageId?: string;
 priorTargetRevision?: number;
} & (
 {previewOnly:true;existing:ShopifySupplyTarget;command?:never} |
 {previewOnly?:false;existing?:ShopifySupplyTarget;command:Pick<ListingCommandState,"execute"|"busy">}
);

export function ShopifyDraftEditor(props: ShopifyDraftEditorProps) {
 if (!props.previewOnly && props.source.contentChanged) {
  return <p role="status">商品资料已有变化。请从已保存商品重新选择当前版本，再准备刊登。</p>;
 }
 return <CurrentShopifyDraftEditor {...props}/>;
}

function CurrentShopifyDraftEditor({scope, source, storeId, storeName, existing, appliedProposal, command, disabled:blocked, reviewed, takeApproval, onConfirmedTarget, chat=false, onEdit, saved=false, previewOnly = false, imagesAvailable = false, inventoryRevision = 0, rulesRevision = 0, requiredMainImageId, priorTargetRevision}: ShopifyDraftEditorProps) {
 const preparing=useRef<AbortController|null>(null);
 const [continuing,setContinuing]=useState(false);
 const disabled=blocked||continuing;
 const original = source.source.source;
 const adopted = appliedProposal?.state === "applied" && appliedProposal.input.product_key === original.productKey ? appliedProposal : undefined;
 const applied = source.adopted?.applyReceiptId ?? adopted?.apply_receipt?.proposal_id ?? existing?.applyReceiptId;
 const version = source.adopted?.version ?? adopted?.apply_receipt?.product_version ?? existing?.effectiveVersion ?? original.version;
 const title = adopted?.policy === "product-content-review-v1" ? adopted.content.after.find(field=>field.field==="title")?.value
  : adopted?.after;
 const selectedTitle = source.adopted?.title || title || existing?.shopify.title || source.product.title;
 const selectedDescription = source.adopted ? source.adopted.description : source.product.description;
 const variants = source.product.variants?.length ? source.product.variants : [{sku: "", attributes: []}];
 const variantNames = variants.map((variant, index) => variant.sku || (variants.length === 1 ? "商品" : `规格 ${index + 1}`));
 const [shopifyRules, setShopifyRules] = useState<{request: string; value?: RulesView; storeVersion?:number; organization?:string}>();
 const [editedPrices, setPrices] = useState<string[]>();
 const [inventory, setInventory] = useState<{key:string;assets:ApprovedImage[];carousel?:string[]}>();
 const [imageRefresh, setImageRefresh] = useState(0);
 const [editedImages, setSelectedImages] = useState<string[]>();
 const [variantImages, setVariantImages] = useState(existing?.input.shopify.variantImageIds ?? variants.map(() => ""));
 const [imageError, setImageError] = useState(false);
 const sourceId = source.source.id;
 const revision = existing?.revision ?? 0;
 const confirmed=reviewed?.confirmation;
 const reviewedStock=confirmed?.draft.initialInventory;
 const reviewedLocation=confirmed?.inventory?.locations?.find(v=>v.id===reviewedStock?.location.id);
 const declared=variants.filter(v=>v.own_stock_declared && v.stock!==undefined);
 const askForStock=chat && original.kind==="own" && !previewOnly && !confirmed && !existing?.input.shopify.initialInventory && declared.length>0;
 const [stockMode,setStockMode]=useState<boolean|undefined>(askForStock&&!existing?undefined:!previewOnly&&!!(existing?.input.shopify.initialInventory||reviewedStock));
 const withStock=stockMode===true;
 function chooseStock(include:boolean){
  setStockMode(include);
  setChoice(undefined);
  setEdited(undefined);
 }
 const [choice,setChoice]=useState<{request:string; id:string; hash:string}>();
 const [edited,setEdited]=useState<{request:string; values:Record<string,string>}>();
 const [retry,setRetry]=useState(0);
 const rulesRequest = JSON.stringify([scope.userId, scope.organizationId, sourceId, storeId, revision, version, applied, rulesRevision, withStock, retry]);
 const currentRules = shopifyRules?.request === rulesRequest ? shopifyRules : undefined;
 const checkedCurrency = currentRules?.value?.currency;
 const currency = (previewOnly && checkedCurrency ? existing?.shopify.currency : checkedCurrency) ?? "";
 const rulesFailed = !!currentRules && !currentRules.value;
 const productCheck = currentRules?.value?.productCheck;
 const variantCountMatches = productCheck?.priceCount === variants.length;
 const newChatTarget=chat && original.kind==="own" && !existing && !previewOnly;
 const prefill=newChatTarget && !currentRules?.value?.priorRevision;
 const imagePrefill=prefill && !!currentRules?.value && !priorTargetRevision && !requiredMainImageId;
 const checkCarousel=newChatTarget&&!priorTargetRevision&&!requiredMainImageId&&(!!applied||version===original.version);
 const itemId=source.source.collectionItemId;
 const {productKey,publicationId,version:originalVersion}=original;
 const inventoryKey=JSON.stringify([scope.organizationId,scope.userId,sourceId,itemId,original.productKey,original.publicationId,original.version,version,applied,checkCarousel,imageRefresh,inventoryRevision]);
 const currentInventory=inventory?.key===inventoryKey?inventory:undefined;
 const images=currentInventory?.assets;
 const prices = editedPrices ?? existing?.input.shopify.prices ?? variants.map(variant=>{
  const price=variant.price;
  if(!prefill||!currency||price?.currency!==currency||price.amount===undefined)return "";
  const amount=String(price.amount);
  if(!priceFormat.safeParse(amount).success)return "";
  return currency==="USD" && /^\d+(\.\d)?$/.test(amount)?price.amount.toFixed(2):amount;
 });
 const missingPrices = variantCountMatches && !productCheck?.problem ? variantNames.filter((_, index) => !prices[index]?.trim()) : [];
 useEffect(() => {
  const controller = new AbortController();
  void shopifySupplyRules(scope, {
   sourceId, storeId, expectedRevision: revision, effectiveVersion: version, ...(applied ? {applyReceiptId:applied} : {}), shopify: {currency: "", prices: [], ...(withStock?{inventoryLocations:true as const}:{})},
  }, controller.signal).then(value => {
   if (controller.signal.aborted) return;
   if (value.merchant.store_id === storeId) setShopifyRules({request:rulesRequest, value:value.shopify,storeVersion:value.merchant.store_version,organization:value.merchant.organization_id});
   else setShopifyRules({request:rulesRequest});
  }).catch(() => {
   if (!controller.signal.aborted) setShopifyRules({request:rulesRequest});
  });
  return () => controller.abort();
 }, [scope, sourceId, storeId, revision, version, applied, rulesRequest, withStock]);
 const loadImages=useCallback(async(signal:AbortSignal)=>{
  const value=await supplyInventory(scope, {
   itemId:sourceId,originalPublicationId:original.publicationId,originalSnapshotVersion:original.version,
   effectiveCatalogVersion:version,...(applied?{applyReceiptId:applied}:{}),targetPlatform:"product",
  },signal);
  signal.throwIfAborted();
  if(value.scope.tenant_id!==scope.organizationId||value.scope.product_key!==original.productKey||
    value.scope.target_platform!=="product"||value.scope.source_snapshot_version!==version)throw new Error();
  return value.assets;
 },[scope,sourceId,original.publicationId,original.version,original.productKey,version,applied]);
 useEffect(()=>{
  if(previewOnly)return;
  const controller=new AbortController();
  void loadImages(controller.signal).then(async assets=>{
   const carousel=checkCarousel?await confirmedCarousel(scope,itemId,{productKey,publicationId,version:originalVersion},assets,controller.signal,
    applied?{version,applyReceiptId:applied}:undefined):undefined;
   if(!controller.signal.aborted){setInventory({key:inventoryKey,assets,carousel});setImageError(false)}
  }).catch(()=>{
   if(!controller.signal.aborted){setInventory(undefined);setImageError(true)}
  });
  return ()=>controller.abort();
 },[loadImages,inventoryKey,previewOnly,checkCarousel,scope,itemId,productKey,publicationId,originalVersion,version,applied]);
 useEffect(()=>()=>{preparing.current?.abort()},[loadImages,storeId,rulesRequest,inventoryRevision]);
 const usableImages = images?.filter(usableImage);
 const uploaded = source.images.filter(image=>image.uploaded);
 const originals = uploaded.flatMap(original=>{
  const matches=usableImages?.filter(asset=>asset.url===original.url);
  return matches?.length===1?[matches[0]]:[];
 });
 // A missing projection is not proof of ordinary uploads. Chat can reorder originals alone.
 const explicitCover=images && originals.length===images.length && new Set(originals.map(a=>a.id)).size===images.length &&
  originals.filter(a=>a.role==="main").length===1;
 const carousel=currentInventory?.carousel??(checkCarousel&&images?.some(a=>a.presentation)&&!explicitCover?[]:undefined);
 const chooseCarousel=!!applied && !!carousel?.length;
 const suggested=chooseCarousel?[]:carousel??Array.from(new Set(originals.sort((a,b)=>Number(b.role==="main")-Number(a.role==="main")).map(asset=>asset.id)));
 const selectedImages = editedImages ?? existing?.input.shopify.imageIds ??
  (requiredMainImageId ? [requiredMainImageId] : imagePrefill && suggested.length<=SHOPIFY_MAX_DRAFT_IMAGES ? suggested : []);
 const imageIds = selectedImages.filter(id => usableImages?.some(image => image.id === id));
 const variantImageIds = variants.map((_, index) => imageIds.includes(variantImages[index]) ? variantImages[index] : "");
 const locations=currentRules?.value?.locations??[];
 const savedStock=existing?.input.sourceId===sourceId && existing.input.storeId===storeId &&
  existing.effectiveVersion===version && existing.applyReceiptId===applied ? existing.input.shopify.initialInventory : undefined;
 const savedLocation=locations.find(v=>v.id===savedStock?.locationId && v.hash===savedStock.locationHash);
 const currentLocation=locations.find(v=>v.id===reviewedLocation?.id&&v.hash===reviewedLocation.hash);
 const selected=choice?.request===rulesRequest ? locations.find(v=>choice.id===v.id && choice.hash===v.hash) : savedLocation??currentLocation;
 const stock=currentRules?.value?.stock??[];
 const stockRows=stock.map(line=>{
  const savedValue=savedStock?.rows.find(row=>row.sourceId===line.sourceId)?.quantity;
  const text=(edited?.request===rulesRequest&&Object.hasOwn(edited.values,line.sourceId)?edited.values[line.sourceId]:undefined)??String(savedValue??line.declared??"");
  const quantity=/^[0-9]{1,10}$/.test(text)&&Number(text)<=2147483647?Number(text):undefined;
  return {...line,text,quantity};
 });
 const rowsMatch=stock.length===variants.length && new Set(stock.map(row=>row.sourceId)).size===variants.length &&
  new Set(stock.map(row=>row.sku)).size===variants.length &&
  stock.every(row=>variants.some(v=>v.source_id===row.sourceId && v.sku===row.sku)) &&
  (!savedStock||savedStock.rows.length===stock.length&&stock.every(row=>savedStock.rows.some(saved=>saved.sourceId===row.sourceId)));
 const stockReady=!!selected&&rowsMatch&&stockRows.every(row=>row.quantity!==undefined);
 const input = shopifyTargetInputSchema.safeParse({
  sourceId, storeId, expectedRevision: existing?.revision ?? priorTargetRevision ?? currentRules?.value?.priorRevision ?? 0, effectiveVersion: version, ...(applied ? {applyReceiptId:applied} : {}), shopify: {currency, prices, imageIds,
   ...(withStock?{initialInventory:{version:1,locationId:selected?.id,locationHash:selected?.hash,rows:stockRows.map(({sourceId,quantity})=>({sourceId,quantity}))}}:{}), ...(variantImageIds.some(Boolean) ? {variantImageIds} : {})},
 });
 const staleSelection = images !== undefined &&
  (imageIds.length !== selectedImages.length || variantImages.some(id => id && !imageIds.includes(id)));
 const canSave = (!requiredMainImageId || imageIds.length===1 && imageIds[0]===requiredMainImageId) &&
  stockMode!==undefined&&(!withStock||stockReady)&&variantCountMatches && !productCheck?.problem && input.success && !disabled && !staleSelection &&
  (!imageError && images !== undefined || imageError && selectedImages.length === 0);
 // Only the just-reviewed product can take this shortcut. The shop, prices
 // and gallery are still editable before the first target is saved.
 const allowSubmit=canSave&&(!reviewed||imageIds.length>0);
 const ambiguous=reviewed?.variants.some(row=>row.images.length>1);
 const exactOriginals=reviewed&&!ambiguous&&prefill&&uploaded.length>0&&uploaded.length<=SHOPIFY_MAX_DRAFT_IMAGES&&
  uploaded.length===reviewed.images.length&&uploaded.every((image,i)=>image.url===reviewed.images[i])&&
  variants.length===reviewed.variants.length&&variants.every((v,i)=>!!v.sku&&v.sku===reviewed.variants[i].sku);
 // Re-read declared quantities and the selected location from the saved product.
 // A manual change or a different source row cannot inherit the preview's confirmation.
 const stockMatches=reviewedStock?withStock&&stockReady&&!!currentLocation&&!edited&&!choice&&
  stockRows.length===reviewedStock.rows.length&&reviewedStock.rows.every(row=>
   stockRows.some(v=>v.sourceId===row.sourceId&&v.sku===row.sku&&v.quantity===row.quantity)):!withStock;
 const automatic=exactOriginals&&reviewed?.auto&&!editedPrices&&stockMatches&&!editedImages&&
   (!confirmed||confirmed.storeId===storeId&&confirmed.storeVersion===currentRules?.storeVersion&&currentRules.organization===scope.organizationId)&&
   reviewed.variants.every((row,i)=>row.currency===currency&&!!prices[i]&&Number(row.price)===Number(prices[i]));
 async function adoptAndPreview(approve:()=>Promise<unknown>|undefined,fromConfirmation=false){
  if(!canSave||!input.success||!exactOriginals||!reviewed||preparing.current||!command||previewOnly)return;
  const controller=new AbortController();
  const {signal}=controller;
  preparing.current=controller;
  setContinuing(true);
  try{
   const receipt=await approve();
   if(signal.aborted||!receipt)return;
   const assets=await loadImages(signal);
   signal.throwIfAborted();
   setInventory({key:inventoryKey,assets});
   const ordered=reviewed.images.map((url,i)=>{
    const matches=assets.filter(a=>a.url===url&&a.url.startsWith("https://")&&a.role===(i===0?"main":"gallery"));
    return matches.length===1?matches[0].id:"";
   });
   const mapped=reviewed.variants.map(row=>row.images.length?ordered[reviewed.images.indexOf(row.images[0])]:"");
   if(assets.length!==ordered.length||ordered.some(id=>!id)||new Set(ordered).size!==ordered.length||
      mapped.some((id,i)=>reviewed.variants[i].images.length&&!id))return;
   const target=shopifyTargetInputSchema.safeParse({...input.data,shopify:{...input.data.shopify,imageIds:ordered,
    ...(mapped.some(Boolean)?{variantImageIds:mapped}:{})}});
   if(!target.success)return;
   setVariantImages(mapped);
   if(fromConfirmation&&automatic&&confirmed&&onConfirmedTarget)await onConfirmedTarget(target.data);
   else await command.execute("save-target",target.data);
  }catch{
   if(!signal.aborted)setImageError(true);
  }finally{
   if(preparing.current===controller){preparing.current=null;setContinuing(false)}
  }
 }
 const priceFields = <>
  {rulesFailed && !withStock ? <p role="alert">无法读取店铺币种。请检查店铺授权和服务状态后重试。</p> : null}
  {!currency && !currentRules && !withStock ? <p role="status">正在读取店铺币种…</p> : null}
  {productCheck?.problem ? <p role="alert">{productProblemText(productCheck.problem, variantNames)}</p> : null}
  {productCheck && !variantCountMatches ? <p role="alert">商品规格已变化，请重新打开刊登核对。</p> : null}
  {missingPrices.length ? <p role="status">请补充售价（{currency}）：{missingPrices.join("、")}。</p> : null}
  {currency ? <fieldset className="space-y-2" disabled={disabled || variants.length > 30}>
   <legend className="font-medium">确认售价（{currency}）</legend>
   {variants.length > 30 ? <p>此商品有 {variants.length} 个规格，当前最多支持 30 个。</p> : variants.map((variant, index) => {
    const specs = variant.attributes?.map(attribute => `${attribute.name} ${attribute.value}`).join(" · ");
    return <label key={index} className="grid grid-cols-[minmax(0,1fr)_minmax(7ch,10ch)] items-center gap-3 text-sm">
     <span className="break-words">{variantNames[index]}{specs ? ` · ${specs}` : ""}</span>
     <Input value={prices[index] ?? ""} inputMode="decimal" maxLength={17}
      aria-invalid={!!prices[index] && !priceFormat.safeParse(prices[index]).success}
      onChange={event => setPrices(prices.map((price, position) => position === index ? event.target.value : price))}/>
    </label>;
   })}
   {prices.some(price => price.trim() && !priceFormat.safeParse(price).success) ? <p role="alert">请填写有效的售价，最多可保留 4 位小数。</p> : null}
  </fieldset> : null}
 </>;
 if (previewOnly) return <section aria-label="关联前核对售价" className="space-y-2">
  <p className="text-sm text-muted-foreground">可临时修改售价以核对缺项。继续已有草稿时会保留原售价。</p>
  {priceFields}
 </section>;

 return <div className="space-y-5">
 {imagesAvailable ? <ProductImageSetPanel key={JSON.stringify([sourceId,version,applied])} effectiveVersion={version} applyReceiptId={applied} colorGroupsAvailable kind="supply" contextId={sourceId} ownProduct={source.source.source.kind==="own"}
  translationItemId={source.source.source.kind === "own" ? source.source.collectionItemId : undefined}
  onSaved={() => {
   setInventory(undefined);
   setImageError(false);
   setImageRefresh(value => value + 1);
  }} /> : null}
 <form className="min-w-0 space-y-4" onChange={onEdit} onSubmit={event => {
  event.preventDefault();
  if (!saved && allowSubmit && input.success) void command?.execute("save-target", input.data);
 }}>
  <div>
   <h3 className="font-semibold">{selectedTitle || "未命名商品"}</h3>
   <p className="text-sm text-muted-foreground">{storeName} · Shopify 草稿</p>
   <p className="text-sm text-muted-foreground">{chat?"保存后可预览草稿，确认创建后才会发送到 Shopify。":"保存资料后，在上传计划中核对并确认发送。草稿可在 Shopify 后台查看。"}</p>
  </div>
  {selectedDescription ? <details className="text-sm"><summary>查看商品描述</summary>
   <p className="max-h-36 overflow-auto whitespace-pre-wrap">{selectedDescription}</p>
  </details> : null}
  {prefill&&currency&&!editedPrices&&prices.some(Boolean)&&<p className="text-sm text-muted-foreground">已带入自有商品的同币种售价，可直接修改。</p>}
  {priceFields}
  {original.kind==="own"&&(chat||existing?.input.shopify.initialInventory)&&<fieldset disabled={disabled} className="min-w-0 space-y-2 rounded border p-3 text-sm">
   <legend className="px-1 font-medium">首次库存</legend>
   {askForStock?<div className="space-y-2">
    <p>自有商品已申报 {declared.length} 个规格的库存，共 {declared.reduce((sum,v)=>sum+(v.stock??0),0)} 件。</p>
    <label className="flex items-center gap-2"><input type="radio" name="inventory" checked={withStock} onChange={()=>chooseStock(true)}/>选择发货地点，带入已申报库存</label>
    <label className="flex items-center gap-2"><input type="radio" name="inventory" checked={stockMode===false} onChange={()=>chooseStock(false)}/>本次不设置库存</label>
   </div>:<label className="flex items-center gap-2"><input type="checkbox" checked={withStock} disabled={!!existing?.input.shopify.initialInventory} onChange={event=>chooseStock(event.target.checked)}/>创建草稿并设置首次库存</label>}
   <p className="text-muted-foreground">设置库存需店主授权读取地点和本次新商品的库存。创建草稿和核对库存免服务期，发布需授权和有效服务期。</p>
   {!withStock?(askForStock?null:<p>本次不设置库存。</p>):!currentRules?<p role="status">正在核对店铺币种和库存地点…</p>:!locations.length?<div className="space-y-2">
    <p role="alert">{rulesFailed
     ? "暂时无法核对店铺资料。请确认店主已授权读取地点和库存，并检查每个规格的 SKU。"
     : "没有可选的库存地点。请在 Shopify 检查自营地点是否已启用在线订单发货。"}</p>
    <Button type="button" size="sm" variant="outline" onClick={()=>setRetry(n=>n+1)}>重新读取店铺资料</Button>
   </div>:!rowsMatch?<p role="alert">库存规格与商品不一致，请重新核对商品资料。</p>:<>
    <label className="grid gap-1">库存地点
     <select aria-label="库存地点" className="min-w-0 w-full rounded border bg-background p-2" value={selected?.id??""} onChange={event=>{
      const v=locations.find(l=>l.id===event.target.value);
      setChoice({request:rulesRequest,id:v?.id??"",hash:v?.hash??""});
     }}>
      <option value="">请选择地点</option>
      {locations.map(v=><option key={v.id} value={v.id}>{[v.name,v.city,v.country].filter(Boolean).join(" · ")}</option>)}
     </select>
    </label>
    {((savedStock&&!savedLocation)||(reviewedStock&&!currentLocation))&&!selected&&<p role="alert">已保存的地点已变更或不可用，请重新选择库存地点。</p>}
    {reviewedStock&&currentLocation&&!stockMatches&&!choice&&!edited&&<p role="alert">库存与预览不一致，尚未创建草稿。请重新核对各规格数量。</p>}
    {selected&&<p className="text-muted-foreground">请确认该地点可配送到目标市场，否则有库存也可能显示售罄。</p>}
    {stockRows.map(row=><label key={row.sourceId} className="grid grid-cols-[minmax(0,1fr)_7rem] items-center gap-2 border-t pt-2">
     <span className="break-words">{row.sku} {variants.find(v=>v.sku===row.sku)?.attributes?.map(o=>o.value).join(" · ")}
      <span className="block text-muted-foreground">{row.declared===undefined?"未申报":"原申报 "+row.declared+" 件"}{row.quantity!==undefined&&row.quantity!==row.declared?(row.declared===undefined?" · 手填":" · 已修改"):""}</span>
     </span>
     <Input aria-label={row.sku+" 首次库存"} aria-invalid={row.quantity===undefined} value={row.text} inputMode="numeric" placeholder="请填写" onChange={event=>{
      const value=event.target.value;
      setEdited(prev=>({request:rulesRequest,values:{...(prev?.request===rulesRequest?prev.values:{}),[row.sourceId]:value}}));
     }}/>
    </label>)}
    {stockRows.some(row=>row.quantity===undefined)&&<p role="status">请逐行填写 0 至 2147483647 的整数。</p>}
    {stockReady&&<p className="font-medium">首次库存合计 {stockRows.reduce((sum,v)=>sum+(v.quantity??0),0)} 件</p>}
    <p>确认创建时开启库存追踪。手填和修改只用于本次草稿。</p>
   </>}
  </fieldset>}
  <fieldset className="space-y-2" disabled={disabled}>
   <legend className="font-medium">随商品发送的图片{!reviewed&&"（可选）"}</legend>
   {imagePrefill && !editedImages && (chooseCarousel
    ? <Button type="button" variant="outline" size="sm" onClick={()=>setSelectedImages(carousel)}>使用已采用套图（{carousel.length} 张）</Button>
    : carousel ? <p className="text-sm text-muted-foreground">{carousel.length?`已带入自有商品的 ${carousel.length} 张图片，第一张为主图。`:"未能核对完整套图，未自动选图。请手动选择要发送的图片。"}</p>
    : imageIds.length>0 && <p className="text-sm text-muted-foreground">已选中 {imageIds.length} 张采用的原图，可取消或调整顺序。</p>)}
   {staleSelection ? <div role="alert" className="flex flex-wrap items-center gap-2">
    <p>部分已选图片或规格配图已失效，请核对后再保存。</p>
    <Button type="button" variant="outline" size="sm" onClick={() => {
     onEdit?.();
     setSelectedImages(imageIds);
     setVariantImages(variantImageIds);
    }}>移除失效的选择</Button>
   </div> : null}
   {imageError ? <p>暂时无法读取已批准图片。</p> : !usableImages ? <p role="status">正在读取已批准图片…</p> :
    usableImages.length === 0 ? <p>{prefill&&uploaded.length?"请先确认采用下方原图。直接保存将创建无图刊登资料。":"暂无可上传的已批准图片。"}</p> : <div className="flex flex-wrap gap-3">
     {usableImages.map((image, index) => <label key={image.id+":"+index} className="grid items-center justify-items-center gap-2 rounded border p-2">
      <Image src={image.url} alt="" width={64} height={64} unoptimized className="size-16 rounded object-cover"/>
      <input type="checkbox" aria-label={`选择图片 ${index + 1}`} checked={imageIds.includes(image.id)}
       disabled={selectedImages.length >= SHOPIFY_MAX_DRAFT_IMAGES && !imageIds.includes(image.id)}
       onChange={event => {
        setSelectedImages(event.target.checked ? [...selectedImages, image.id] : selectedImages.filter(id => id !== image.id));
        if (!event.target.checked) setVariantImages(values => values.map(id => id === image.id ? "" : id));
       }}/>
      {image.presentation ? <span className="text-xs">{[image.presentation.color, image.presentation.group === "carousel" ? "主图 / 轮播" : "详情图"].filter(Boolean).join(" · ")}</span> : null}
      {imageIds.includes(image.id) ? <span className="text-xs">{imageIds[0]===image.id?"主图":`图片 ${imageIds.indexOf(image.id) + 1}`}</span> : null}
     </label>)}
    </div>}
  </fieldset>
 {source.images.some(image => image.uploaded) ? <UploadedOriginalsControl key={JSON.stringify([scope.organizationId, scope.userId, sourceId, version, applied])}
  scope={scope} source={source} version={version} applyReceiptId={applied} preselect={prefill} available={images?.length === 0 && !imageError} disabled={disabled || !!command?.busy}
  prepare={exactOriginals&&canSave?adoptAndPreview:undefined} takeApproval={automatic?takeApproval:undefined}
  onAdopted={() => { setInventory(undefined); if(!preparing.current)setImageRefresh(value => value + 1); }} /> : null}
  {continuing&&<p role="status">正在核对图库、价格和草稿预览…</p>}
  {ambiguous&&<p role="status">一个规格有多张原图，请在采用后为该规格选一张配图。</p>}
  {chat && imageIds.length > 0 && variants.length <= 30 ? <fieldset className="min-w-0 space-y-3" disabled={disabled}>
   <legend className="font-medium">为每个规格选择配图（可选）</legend>
   {variants.map((variant,index)=><fieldset className="min-w-0 space-y-2" key={index}>
    <legend className="text-sm">{[variantNames[index],...(variant.attributes??[]).map(attribute=>attribute.value)].join(" · ")}</legend>
    <div className="flex flex-wrap gap-2">
     {["",...imageIds].map((id,position)=>{
       const image=usableImages?.find(asset=>asset.id===id);
       const label=image ? `图片 ${position} ${image.presentation?.color??""}`.trim() : "不单独配图";
       return <label key={id} className="flex min-h-12 cursor-pointer items-center gap-1 rounded-lg border p-1.5 text-xs has-checked:border-primary has-checked:bg-muted">
        <input type="radio" name={`variant-${index}`} aria-label={label} checked={variantImageIds[index]===id}
          onChange={()=>setVariantImages(values=>variants.map((_,n)=>n===index?id:values[n]??""))}/>
        {image?<Image src={image.url} alt="" width={48} height={48} unoptimized className="size-12 rounded object-cover"/>:label}
       </label>;
     })}
    </div>
   </fieldset>)}
  </fieldset> : imageIds.length > 0 && variants.length <= 30 ? <fieldset className="space-y-2" disabled={disabled}>
   <legend className="font-medium">规格配图（可选）</legend>
   {variants.map((variant, index) => {
    const specs = variant.attributes?.map(attribute => `${attribute.name} ${attribute.value}`).join(" · ");
    return <label key={index} className="grid grid-cols-[minmax(0,1fr)_minmax(8ch,12ch)] items-center gap-3 text-sm">
     <span className="break-words">{variant.sku || `规格 ${index + 1}`}{specs ? ` · ${specs}` : ""}</span>
     <select className="h-9 rounded border bg-background px-2" value={variantImageIds[index]}
      onChange={event => setVariantImages(values => variants.map((_, position) => position === index ? event.target.value : values[position] ?? ""))}>
      <option value="">不单独配图</option>
      {imageIds.map((id, position) => <option key={id} value={id}>图库第 {position + 1} 张</option>)}
     </select>
    </label>;
   })}
  </fieldset> : null}
  {!saved && !(reviewed&&images?.length===0&&uploaded.length>0) && <Button type="submit" disabled={!allowSubmit}>{withStock?"保存价格、图片和首次库存":chat?"保存价格和图片":"保存待上传资料"}</Button>}
 </form>
 </div>;
}

const statusLabels = {DRAFT: "草稿", ACTIVE: "已启用", ARCHIVED: "已归档", UNLISTED: "未列出"};

export function ShopifyDraftResult({scope, sourceId, storeId, publication, receiptOnly = false}: {
 scope: SupplyScope; sourceId: string; storeId: string; publication?: SupplyPublication; receiptOnly?: boolean;
}) {
 const [latest, setLatest] = useState<SupplyPublication>();
 const [resultHidden, setResultHidden] = useState(false);
 const [message, setMessage] = useState("");
 const [checking, setChecking] = useState(false);
 const activeCheck = useRef<AbortController>(null);
 useEffect(() => () => activeCheck.current?.abort(), []);
 const result = resultHidden ? undefined : latest ? latest.shopify : publication?.shopify;
 const current = latest?.shopifyStatus;
 const gallery = latest?.shopifyMediaCheck;
 const media = current?.media ?? result?.media ?? [];
 async function check() {
  if (activeCheck.current) return;
  const controller = new AbortController();
  activeCheck.current = controller;
  setChecking(true);
  setMessage("");
  try {
   const observed = await readSupplyPublicationStatus(scope, sourceId, storeId, controller.signal);
   if (controller.signal.aborted) return;
   setResultHidden(false);
   setLatest(observed);
   if (observed.shopifyAttemptStatus === "not_started") setMessage("此商品还没有发往 Shopify 的记录。");
   if (observed.shopifyAttemptStatus === "outcome_unknown") setMessage("Shopify 结果仍待核实。系统会保留原操作。");
   if (observed.shopifyAttemptStatus === "claimed") setMessage("上传正在处理，请稍后查看。");
   if (observed.shopifyAttemptStatus === "not_sent") setMessage("原操作尚未发送。请核对店铺授权和资料，再确认上传。");
  } catch (error) {
   if (controller.signal.aborted) return;
   if (error instanceof SupplyAPIError && (error.code === "NOT_FOUND" || error.code === "PERMISSION_DENIED")) {
    setResultHidden(true);
    setLatest(undefined);
    setMessage("暂时没有可查看的 Shopify 结果。");
    return;
   }
   setLatest(prior => prior ? {...prior, shopifyStatus: undefined, shopifyAdminUrl: undefined, shopifyMediaCheck: undefined, shopifyInventory:undefined} : undefined);
   setMessage("暂时无法核对 Shopify 结果。请检查店铺授权，或稍后再查。");
  } finally {
   activeCheck.current = null;
   if (!controller.signal.aborted) setChecking(false);
  }
 }
 return <div className="mt-2 space-y-1 text-xs">
  {result ? <>
   <p className="font-medium">{receiptOnly?"Shopify 草稿回执":"已创建 Shopify 草稿"}</p>
   <p className="break-all">商品编号 {result.id.split("/").at(-1)}</p>
   {current ? <p>当前状态 {statusLabels[current.status]}</p> : null}
   {latest?.shopifyInventory&&<div role="status">{latest.shopifyInventory.location.name} · {latest.shopifyInventory.verified?"各规格库存核对一致":"首次库存未通过核对"}
    {latest.shopifyInventory.rows.map(row=><p key={row.sku}>{row.sku}　预期 {row.expected} 件 · 店铺 {row.available??"未核实"}</p>)}</div>}
   {latest?.shopifyAdminUrl ? <Button asChild variant="link" size="sm" className="px-0">
    <a href={latest.shopifyAdminUrl} target="_blank" rel="noopener noreferrer">在 Shopify 后台打开商品</a>
   </Button> : null}
   {media.some(state => state === "FAILED") ? <p>部分图片处理失败，请到 Shopify 后台查看。</p> : null}
   {gallery?.status === "verified" ? <p>已核对 {gallery.imageCount} 张图片的顺序{gallery.variants ? `和 ${gallery.variants} 个规格的配图` : ""}。</p> : null}
   {gallery?.status === "unverified" ? <p>草稿已创建，图片顺序或规格配图待核对。</p> : null}
   {gallery?.status === "processing" || (!gallery && media.some(state => state === "PROCESSING" || state === "UPLOADED")) ? <p>图片正在处理。</p> : null}
  </> : null}
  {!receiptOnly?<Button variant="outline" size="sm" onClick={() => void check()} disabled={checking}>
   {checking ? "正在查看…" : "查看 Shopify 结果"}
  </Button>:null}
  {message ? <p role="status">{message}</p> : null}
 </div>;
}
