import { z } from "zod";
import {parseTree,type ParseError} from "jsonc-parser";
import {descriptionFormatSchema} from "./product-description";
import { isAcquisitionUUID } from "./product-acquisition";

export const COLLECTION_MAX_BYTES = 2 * 1024 * 1024;
export const COLLECTION_DETAIL_RESPONSE_MAX_BYTES = 3 * 1024 * 1024;
const sourceOfferSchema = z.object({amount:z.string().regex(/^(0|[1-9][0-9]{0,15})(\.[0-9]{1,8})?$/),currency:z.string().regex(/^[A-Z]{3}$/).nullable(),minQuantity:z.string().regex(/^[1-9][0-9]{0,19}$/).nullable().optional(),condition:z.enum(['new','used']).optional(),conditionNote:z.string().refine(v=>!!v.trim()&&new TextEncoder().encode(v).length<=256).optional()}).strict();
const sourcePriceSchema = sourceOfferSchema.extend({alternative:sourceOfferSchema.optional()}).refine(p=>(!p.conditionNote||p.condition==='used')&&(!p.alternative||p.condition==='new'&&p.alternative.condition==='used')&&(!p.alternative?.conditionNote||p.alternative.condition==='used'));
export function parseSourcePriceFact(raw:string|undefined){
  if(!raw||new TextEncoder().encode(raw).length>8192)return null;
  try{
    const errors:ParseError[]=[];const root=parseTree(raw,errors,{disallowComments:true,allowTrailingComma:false});
    if(!root||root.type!=="object"||errors.length)return null;
    const unique=(node:NonNullable<typeof root>):boolean=>{if(node.type==='object'){const names=(node.children??[]).map(property=>property.children?.[0]?.value);if(new Set(names).size!==names.length)return false;}return (node.children??[]).every(unique);};
    if(!unique(root))return null;
    const parsed=sourcePriceSchema.safeParse(JSON.parse(raw));return parsed.success?parsed.data:null;
  }catch{return null;}
}
export const collectionID = z.string().refine(isAcquisitionUUID);
export const isResearchFixtureProduct = (key: string) => key.startsWith("research-fixture-v1-");
const bytes = (max: number) => z.string().refine(value => new TextEncoder().encode(value).length <= max && !value.includes("\0"));
const revision = z.number().int().positive().max(Number.MAX_SAFE_INTEGER);
const count = z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER);
const timestamp = z.iso.datetime({ offset: true });
export const collectionVersion = z.string().regex(/^[1-9][0-9]{0,18}$/).refine(value => /^[1-9][0-9]{0,18}$/.test(value)&&BigInt(value) <= BigInt("9223372036854775807"));
const version = collectionVersion;
const name = bytes(200).refine(value => value.length > 0 && value.trim() === value && !/[\r\n]/.test(value));
const httpsURL = bytes(2048).refine(value => { try { const url = new URL(value); return url.protocol === "https:" && url.hostname !== "" && !url.username && !url.password && !url.hash; } catch { return false; } });
const attributes = z.record(bytes(200), bytes(8192)).refine(value => Object.keys(value).length <= 256);
const packageMeasurement=z.number().finite().positive().max(Number.MAX_SAFE_INTEGER).nullish().transform(value=>value??undefined).optional();
const skuPackagingSchema=z.strictObject({weightGrams:packageMeasurement,lengthCm:packageMeasurement,widthCm:packageMeasurement,heightCm:packageMeasurement});
const optionalPackaging=skuPackagingSchema.nullish().transform(value=>value??undefined).optional();
const ownVariant = z.strictObject({
  sourceId: bytes(128).refine(v=>v.trim().length>0), title: bytes(2000), sku: bytes(200), attributes,
  currency: z.string().regex(/^[A-Z]{3}$/), price: z.number().finite().nonnegative(), stock: count.optional(), images: z.array(httpsURL).max(40).optional(),
  packaging:optionalPackaging,
});
export const editableOwnProductSchema = z.object({
  title: bytes(2000).refine(value => value.trim().length > 0), description: bytes(8192), descriptionFormat:descriptionFormatSchema, brand: bytes(2000).optional(),
  attributes: attributes.optional(), images: z.array(httpsURL).max(40),
  variants: ownVariant.array().max(256).optional(),
}).strict().superRefine((product,ctx)=>{
 const ids=new Set<string>(),skus=new Set<string>();let items=Object.keys(product.attributes??{}).length+product.images.length+(product.variants?.length??0);
 product.variants?.forEach((variant,index)=>{const sku=variant.sku.trim();if(ids.has(variant.sourceId)||sku&&skus.has(sku))ctx.addIssue({code:"custom",path:["variants",index,"sku"],message:"变体标识和SKU不能重复"});ids.add(variant.sourceId);if(sku)skus.add(sku);items+=Object.keys(variant.attributes).length+(variant.images?.length??0)});
 if(items>1024)ctx.addIssue({code:"custom",path:["variants"],message:"规格与图片资料总量超过保存限制"});
 if(new TextEncoder().encode(JSON.stringify(product)).length>COLLECTION_MAX_BYTES)ctx.addIssue({code:"custom",message:"商品资料超过2MB保存限制"});
});
export const ownProductSchema = editableOwnProductSchema.safeExtend({variants: ownVariant.required({stock:true}).array().max(256).optional()});
export const mediaHashSchema=z.string().regex(/^[a-f0-9]{64}$/);
export const mediaImageSchema=z.object({hash:mediaHashSchema,bytes:z.number().int().positive().max(3*1024*1024),url:httpsURL,mediaType:z.enum(["image/jpeg","image/png"]),width:z.number().int().positive().max(10000),height:z.number().int().positive().max(10000)}).strict().refine(v=>v.width*v.height<=40000000);
export const importPreviewSchema = z.object({products: z.array(ownProductSchema).min(1).max(200)}).strict();
export const importTemplateSchema = z.object({content:z.string().regex(/^[A-Za-z0-9+/]+={0,2}$/).max(16384)}).strict();
export const collectionCommandSchema = z.discriminatedUnion("action", [
  z.object({ action: z.literal("create_batch"), name }).strict(),
  z.object({ action: z.literal("import_products"), name, products:z.array(ownProductSchema).min(1).max(200) }).strict(),
  z.object({ action: z.literal("rename_batch"), batchId: collectionID, expectedRevision: revision, name }).strict(),
  z.object({ action: z.literal("archive_batch"), batchId: collectionID, expectedRevision: revision }).strict(),
  z.object({ action: z.literal("move_item"), itemId: collectionID, targetBatchId: collectionID, expectedRevision: revision }).strict(),
  z.object({ action: z.literal("archive_item"), itemId: collectionID, expectedRevision: revision }).strict(),
  z.object({ action: z.literal("add_acquisition"), batchId: collectionID.optional(), sourceOperationId: collectionID }).strict(),
  z.object({ action: z.literal("create_product"), batchId: collectionID.optional(), product: editableOwnProductSchema }).strict(),
  z.object({ action:z.literal("revise_product"), itemId:collectionID, expectedRevision:revision, expectedSourceVersion:version, expectedPublicationId:collectionID, product:editableOwnProductSchema }).strict().superRefine((input,ctx)=>{
    const product=input.product;
    const items=2+Object.keys(product.attributes??{}).length+product.images.length+(product.variants??[]).reduce((sum,v)=>sum+1+Object.keys(v.attributes).length+(v.images?.length??0),0);
    if(items>1024)ctx.addIssue({code:"custom",message:"商品资料已达修订保存限制，请减少两项属性或图片后保存新版本。"});
  }),
]);
export type CollectionCommand = z.infer<typeof collectionCommandSchema>;
export const collectionSourceKindSchema = z.enum(["acquisition", "own", "market", "sds_template", "sds_finished", "amazon_data", "custom_dataset", "shein_us_data"]);
export type CollectionSourceKind = z.infer<typeof collectionSourceKindSchema>;
export const collectionBatchSchema = z.object({ id: collectionID, name, kind: z.enum(["acquisition", "own", "manual", "market", "sds_template", "sds_finished", "amazon_data", "custom_dataset", "shein_us_data"]),
  revision, count, supplyTransferSupported:z.boolean(),
  selectableSourceKinds:collectionSourceKindSchema.array().min(1).max(collectionSourceKindSchema.options.length).optional(), createdAt: timestamp, archivedAt: timestamp.optional() });
export const collectionItemSchema = z.object({ id: collectionID, batchId: collectionID, revision, createdAt: timestamp, archivedAt: timestamp.optional(), title: bytes(2000).optional(), thumbnailUrl: bytes(2048).optional(),
  source: z.object({ productKey: bytes(128).min(1), publicationId: bytes(128).min(1), version,
    kind: collectionSourceKindSchema, operationId: collectionID.optional() }) });
export const collectionReceiptSchema = z.object({ operationId: collectionID, batchId: collectionID.optional(), itemId: collectionID.optional(), revision, replayed: z.boolean() });
const page = <T extends z.ZodType>(schema: T) => z.object({ items: z.array(schema).max(100), total: count, nextCursor: collectionID.optional() });
export const collectionBatchesSchema = page(collectionBatchSchema);
export const collectionItemsSchema = page(collectionItemSchema);
const attribute = z.object({ name: bytes(8192).optional(), value: bytes(8192).optional() });
const image = z.object({ url: bytes(2048), role: bytes(128).optional(), width: count.optional(), height: count.optional() });
const price = z.object({ currency: bytes(16).optional(), amount: z.number().finite().optional(), compare_at: z.number().finite().optional(), cost_price: z.number().finite().optional(), wholesale_min: count.optional() });
const dimensions = z.object({ length: z.number().finite().optional(), width: z.number().finite().optional(), height: z.number().finite().optional(), unit: bytes(128).optional() });
const weight = z.object({ value: z.number().finite().optional(), unit: bytes(128).optional() });
const sourceQuotesSchema=z.discriminatedUnion("state",[
  z.object({state:z.literal("available"),publicationId:bytes(128).min(1),version,prices:z.array(sourcePriceSchema.safeExtend({minQuantity:z.string().regex(/^[1-9][0-9]{0,19}$/).nullable()})).max(256)}).strict(),
  z.object({state:z.literal("unavailable")}).strict(),z.object({state:z.literal("not_applicable")}).strict(),
]).refine(value=>new TextEncoder().encode(JSON.stringify(value)).length<=64*1024);
export const collectionDetailSchema = z.object({ item: collectionItemSchema, product: z.object({
  title: bytes(2000).optional(), description: bytes(1024 * 1024).optional(), description_format:descriptionFormatSchema, brand: bytes(2000).optional(), category_path: z.array(bytes(8192)).max(256).optional(),
  selling_points: z.array(bytes(8192)).max(256).optional(), seo_keywords: z.array(bytes(8192)).max(256).optional(), attributes: z.array(attribute).max(4096).optional(),
  images: z.array(image).max(4096).optional(), variants: z.array(z.object({ source_id: bytes(128).optional(), title: bytes(2000).optional(), sku: bytes(200).optional(),
    attributes: z.array(attribute).max(4096).optional(), price: price.optional(), stock: count.optional(), own_stock_declared: z.boolean().optional(), packaging:optionalPackaging, images: z.array(image).max(4096).optional(), barcode: bytes(128).optional(), is_default: z.boolean().optional() })).max(4096).optional(),
  specifications: z.object({ dimensions: dimensions.optional(), weight: weight.optional(), package: z.object({ dimensions: dimensions.optional(), weight: weight.optional(), quantity: count.optional() }).optional(), technical: z.record(bytes(8192), bytes(8192)).optional() }).optional(),
  warnings: z.array(z.object({ code: bytes(128), field: bytes(8192).optional(), message: bytes(8192) })).max(256).optional(),
  review: z.object({needs_review:z.boolean(),reasons:z.array(bytes(8192)).max(128).optional()}).optional(),
  sources: z.array(z.object({ type: bytes(128).optional(), detail:bytes(8192).optional(), platform: bytes(128).optional(), source_id: bytes(128).optional(), url: bytes(2048).optional(), reference_type: bytes(128).optional(), source_version:bytes(128).optional(), snapshot_id:bytes(128).optional(), checksum:bytes(128).optional(), captured_at:timestamp.optional(), metadata:z.record(bytes(8192),bytes(8192)).refine(value=>Object.keys(value).length<=256).optional(), source_run_id:bytes(8192).optional(), request_id:bytes(8192).optional(), notes:z.array(bytes(8192)).max(256).optional() })).max(4096).optional(),
}), sourceQuotes:sourceQuotesSchema.optional(), adoptedSheinPreviewAvailable:z.literal(true).optional() }).refine(value=>value.sourceQuotes?.state!=="available"||(value.sourceQuotes.publicationId===value.item.source.publicationId&&value.sourceQuotes.version===value.item.source.version));
export type CollectionBatch = z.infer<typeof collectionBatchSchema>;
export type CollectionItem = z.infer<typeof collectionItemSchema>;

// The collection owner projects the eligible kinds only for mixed batches.
// The transfer transaction still verifies the selected originals and revision.
export function canStartTransfer(batch:CollectionBatch) {
  return !batch.archivedAt && batch.count!==0 && (batch.supplyTransferSupported || !!batch.selectableSourceKinds?.length);
}
export function canTransferItem(batch:CollectionBatch,item:CollectionItem) {
  return !item.archivedAt && item.batchId===batch.id && canStartTransfer(batch) &&
    (batch.supplyTransferSupported || !!batch.selectableSourceKinds?.includes(item.source.kind));
}
export type CollectionDetail = z.infer<typeof collectionDetailSchema>;
const ownHistoryItem=collectionItemSchema.refine(item=>item.source.kind==="own");
const ownVersion=z.object({version,publicationId:collectionID,savedAt:timestamp,title:bytes(2000)});
export const collectionOwnHistorySchema=z.object({item:ownHistoryItem,versions:z.array(ownVersion).max(20),nextBefore:version.optional()}).refine(value=>collectionVersion.safeParse(value.item.source.version).success&&value.versions.every(entry=>collectionVersion.safeParse(entry.version).success)&&value.versions.every((entry,index)=>BigInt(entry.version)<=BigInt(value.item.source.version)&&(index===0||BigInt(entry.version)<BigInt(value.versions[index-1]!.version))&&(entry.version!==value.item.source.version||entry.publicationId===value.item.source.publicationId))&&(!value.nextBefore||value.nextBefore===value.versions.at(-1)?.version));
export const collectionOwnVersionSchema=z.object({item:ownHistoryItem,version:ownVersion,product:collectionDetailSchema.shape.product}).refine(value=>collectionVersion.safeParse(value.item.source.version).success&&collectionVersion.safeParse(value.version.version).success&&BigInt(value.version.version)<=BigInt(value.item.source.version)&&(value.version.version!==value.item.source.version||value.version.publicationId===value.item.source.publicationId)&&value.version.title===value.product.title);
export type OwnHistory=z.infer<typeof collectionOwnHistorySchema>;
export type OwnVersionDetail=z.infer<typeof collectionOwnVersionSchema>;

export const adoptedProductTitleSchema = bytes(4096);

const adoptedSheinCopySchema = z.strictObject({
  itemId: collectionID,
  version,
  title: adoptedProductTitleSchema,
  sellingPoints: z.array(bytes(8192)),
  skus: z.array(z.strictObject({label: bytes(200).optional(), packaging: skuPackagingSchema.optional()})).max(256),
});
const adoptedSheinDigestSchema = z.string().regex(/^[a-f0-9]{64}$/);
export const adoptedSheinSaveSchema = z.strictObject({expectedDigest: adoptedSheinDigestSchema});
export const adoptedSheinPreviewSchema = adoptedSheinCopySchema.extend({
  canOpenDraft: z.literal(true).optional(),
  saveDigest: adoptedSheinDigestSchema.optional(),
});
export const adoptedSheinDraftSchema = z.strictObject({draftId: collectionID, preview: adoptedSheinCopySchema});
export type AdoptedSheinDraft = z.infer<typeof adoptedSheinDraftSchema>;
export type AdoptedSheinPreview = z.infer<typeof adoptedSheinPreviewSchema>;

function matchesAdoptedShein(path: string[], draft: boolean): boolean {
  return path.length === (draft ? 7 : 6) && path[1] === "items" && isAcquisitionUUID(path[2]!) &&
    path[3] === "adopted" && collectionVersion.safeParse(path[4]).success &&
    path[5] === "shein-preview" && (!draft || path[6] === "draft");
}

const collectionRouteDefinitions = [
  ["batches", "GET", path => path.length === 2 && path[1] === "batches"],
  ["batch", "GET", path => path.length === 3 && path[1] === "batches" && isAcquisitionUUID(path[2]!)],
  ["items", "GET", path => path.length === 4 && path[1] === "batches" && isAcquisitionUUID(path[2]!) && path[3] === "items"],
  ["own", "GET", path => path.length === 2 && path[1] === "own-products"],
  ["detail", "GET", path => path.length === 3 && path[1] === "items" && isAcquisitionUUID(path[2]!)],
  ["history", "GET", path => path.length === 4 && path[1] === "items" && isAcquisitionUUID(path[2]!) && path[3] === "history"],
  ["history-detail", "GET", path => path.length === 5 && path[1] === "items" && isAcquisitionUUID(path[2]!) && path[3] === "history" && collectionVersion.safeParse(path[4]).success],
  ["adopted-shein-preview", "GET", path => matchesAdoptedShein(path, false)],
  ["adopted-shein-draft", "GET", path => matchesAdoptedShein(path, true)],
  ["save-adopted-shein-draft", "POST", path => matchesAdoptedShein(path, true)],
  ["operation", "GET", path => path.length === 3 && path[1] === "by-key" && isAcquisitionUUID(path[2]!)],
  ["command", "POST", path => path.length === 2 && path[1] === "commands"],
  ["import-preview", "POST", path => path.length === 3 && path[1] === "imports" && path[2] === "preview"],
  ["import-template", "GET", path => path.length === 3 && path[1] === "imports" && path[2] === "template"],
  ["media-upload", "POST", path => path.length === 2 && path[1] === "media"],
  ["media-read", "GET", path => path.length === 3 && path[1] === "media" && mediaHashSchema.safeParse(path[2]).success],
] as const satisfies readonly (readonly [string, "GET" | "POST", (path: string[]) => boolean])[];

export type CollectionRoute = (typeof collectionRouteDefinitions)[number][0];

export const collectionRoutes = collectionRouteDefinitions.map(([name, method, matches]) => ({
  name,
  method,
  matches: (path: string[]) => path[0] === "collections" && matches(path),
}));

export function collectionPath(method: string, path: string[]): CollectionRoute | null {
  return collectionRoutes.find(route => route.method === method && route.matches(path))?.name ?? null;
}
export function parseCollectionResponse(route: CollectionRoute, payload: unknown, expectedID?: string): unknown | null {
  if (route === "adopted-shein-draft" || route === "save-adopted-shein-draft") {
    const checked = adoptedSheinDraftSchema.safeParse(payload);
    return checked.success && `${checked.data.preview.itemId}:${checked.data.preview.version}` === expectedID ? checked.data : null;
  }
  if (route === "adopted-shein-preview") {
    const checked = adoptedSheinPreviewSchema.safeParse(payload);
    return checked.success && `${checked.data.itemId}:${checked.data.version}` === expectedID ? checked.data : null;
  }
  if(route==="history"||route==="history-detail"){
    const checked=(route==="history"?collectionOwnHistorySchema:collectionOwnVersionSchema).safeParse(payload);if(!checked.success)return null;
    if(expectedID){const [id,requestedVersion]=expectedID.split(":");if(checked.data.item.id!==id||route==="history-detail"&&("version" in checked.data?checked.data.version.version:undefined)!==requestedVersion)return null;}
    return checked.data;
  }
  const schema = route === "media-read" || route === "media-upload" ? mediaImageSchema : route === "import-preview" ? importPreviewSchema : route === "import-template" ? importTemplateSchema : route === "batch" ? collectionBatchSchema : route === "batches" ? collectionBatchesSchema : route === "items" || route === "own" ? collectionItemsSchema : route === "detail" ? collectionDetailSchema : collectionReceiptSchema;
  const parsed = schema.safeParse(payload);
  if (!parsed.success || route === "detail" && expectedID && (parsed.data as CollectionDetail).item.id !== expectedID) return null;
  if(route==="batch"&&expectedID&&(parsed.data as z.infer<typeof collectionBatchSchema>).id!==expectedID)return null;
  if((route==="media-read"||route==="media-upload")&&expectedID){const v=parsed.data as z.infer<typeof mediaImageSchema>;if(`${v.hash}:${v.bytes}`!==expectedID)return null;}
  return parsed.data;
}
