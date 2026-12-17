import {z} from "zod";
import {collectionID} from "./product-collection";

export const walmartReviewRequestBytes = 16 * 1024;
const text = (max:number) => z.string().refine(s=>!!s && s.trim()===s && !/[\p{Cc}]/u.test(s) && new TextEncoder().encode(s).length<=max);
const time = z.iso.datetime({offset:true});
const digest = z.string().regex(/^[0-9a-f]{64}$/);
const fieldName = z.string().regex(/^[A-Za-z][A-Za-z0-9_-]{0,79}$/);
const fieldKey = z.string().regex(/^(?:orderable|visible)\.[A-Za-z][A-Za-z0-9_-]{0,79}$/);
const decimal = z.string().max(24).regex(/^(0|[1-9][0-9]*)(\.[0-9]+)?$/).refine(s=>/[1-9]/.test(s));
const revision = z.number().int().positive().max(Number.MAX_SAFE_INTEGER-1);
const imageID = text(512);
const identifier = z.object({productIdType:z.enum(["GTIN","UPC","EAN","ISBN","WPID"]),productId:text(128)}).strict();
const reviewInputShape = {
  draftId:collectionID, expectedRevision:revision, ruleRecordId:collectionID, sourceSKU:text(512),
  identifier,condition:text(128),price:decimal,shippingWeight:decimal,mainImageId:imageID,
  values:z.record(fieldKey,text(1024)).refine(v=>Object.keys(v).length<=32),englishConfirmed:z.literal(true),
};
export const walmartReviewInput=z.object(reviewInputShape).strict();
export const walmartReviewConfirm=z.object({...reviewInputShape,digest}).strict();
export type WalmartReviewInput=z.infer<typeof walmartReviewInput>;
export type WalmartReviewConfirm=z.infer<typeof walmartReviewConfirm>;

const rule=z.object({id:collectionID,productType:text(200),version:text(128),observedAt:time,hash:digest}).strict();
const target={itemId:collectionID,storeId:collectionID,draftId:collectionID};
export const walmartReviewOptions=z.object({
  ...target,revision,state:z.enum(["ready","outdated","text_missing","sku_required","rules_unavailable","image_missing"]),
  sourceSKU:text(512).optional(),rules:z.array(rule).max(24),
  images:z.array(z.object({id:imageID,width:z.number().int().positive(),height:z.number().int().positive()}).strict()).max(40),
}).strict();
const field=z.object({section:z.enum(["orderable","visible"]),name:fieldName,label:text(160),
  kind:z.enum(["string","number","integer","boolean"]),choices:z.array(text(1024)).min(1).max(32).optional()}).strict();
export const walmartReviewFields=z.object({...target,rule,fields:z.array(field).max(32),conditionChoices:z.array(text(128)).min(1).max(32).optional()}).strict()
  .refine(v=>new Set(v.fields.map(f=>`${f.section}.${f.name}`)).size===v.fields.length);
export const walmartReviewPreview=z.object({...target,revision,rule,digest}).strict();
export const walmartReviewView=z.object({state:z.enum(["confirmed","needs_recheck"]),input:walmartReviewInput,rule,reviewedAt:time}).strict()
  .refine(v=>v.rule.id===v.input.ruleRecordId);
export type WalmartReviewFields = z.infer<typeof walmartReviewFields>;
export type WalmartReviewOptions = z.infer<typeof walmartReviewOptions>;

export function matchesWalmartReview(a:WalmartReviewInput,b:WalmartReviewInput) {
  return a.draftId===b.draftId && a.expectedRevision===b.expectedRevision && a.ruleRecordId===b.ruleRecordId &&
    a.sourceSKU===b.sourceSKU && a.identifier.productIdType===b.identifier.productIdType && a.identifier.productId===b.identifier.productId &&
    a.condition===b.condition && a.price===b.price && a.shippingWeight===b.shippingWeight && a.mainImageId===b.mainImageId &&
    a.englishConfirmed===b.englishConfirmed && Object.keys(a.values).length===Object.keys(b.values).length &&
    Object.keys(a.values).every(key=>Object.hasOwn(b.values,key)&&a.values[key]===b.values[key]);
}
