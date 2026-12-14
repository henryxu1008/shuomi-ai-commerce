import { z } from "zod";
import { collectionID } from "./product-collection";

const publicationID = z.string().regex(/^gid:\/\/shopify\/Publication\/[1-9][0-9]{0,19}$/);
const productID = z.string().regex(/^gid:\/\/shopify\/Product\/[1-9][0-9]{0,19}$/);
const previewHash = z.string().regex(/^[0-9a-f]{64}$/);
const expiresAt = z.iso.datetime({ offset: true });
const phase = z.enum(["claimed","outcome_unknown","succeeded","failed_definitive","cancelled","not_sent"]).optional();
export const shopifyChannelBase = z.strictObject({sourceId:collectionID,storeId:collectionID,receiptId:collectionID});
const marketId=z.string().regex(/^gid:\/\/shopify\/Market\/[1-9][0-9]{0,19}$/);
export const destination=z.strictObject({marketId,country:z.string().regex(/^[A-Z]{2}$/)});
const status=z.enum(["matched","blocked","undetermined"]);
const additionProof=destination.extend({version:z.literal(1),digest:previewHash});
const publicationProof=destination.extend({version:z.literal(2),digest:previewHash});
export const deliveryProof=z.union([additionProof,publicationProof]);
export const deliveryQuery=shopifyChannelBase.extend({destination:destination.optional()});
const rate=z.strictObject({currency:z.string(),price:z.string(),min:z.string(),max:z.string().optional()});
const rule=z.strictObject({id:z.string(),optionId:z.string(),option:z.string(),origins:z.array(z.string()),collections:z.array(z.string()).nullable(),rates:z.array(rate),freeOver:z.string().optional()});
const deliveryCheck=z.strictObject({
 destination,status,reason:z.string().optional(),groups:z.array(rule).optional(),digest:previewHash.optional(),
 publicationProof:publicationProof.optional(),checkout:z.literal("not_tested"),
 rows:z.array(z.strictObject({sku:z.string(),available:z.number().int().nullable(),status,reason:z.string().optional(),groupId:z.string().optional()})).min(1).max(30),
});
export const deliveryView=shopifyChannelBase.extend({
 enabled:z.boolean(),location:z.string().optional(),checkedAt:z.string().optional(),reason:z.string().optional(),
 markets:z.array(z.strictObject({id:marketId,name:z.string(),countries:z.array(destination.shape.country),parents:z.array(z.string()).optional(),shipping:z.enum(["enabled","disabled","inherit"])})).optional(),
 check:deliveryCheck.optional(),
});
export const shopifyPreviewRequest=shopifyChannelBase.extend({delivery:deliveryProof.optional()});
export const shopifyChannelConfirmation = shopifyPreviewRequest.extend({previewHash,expiresAt});
export const deliveryAddition=shopifyChannelConfirmation.extend({
 delivery:additionProof,
 collectionId:z.string().regex(/^gid:\/\/shopify\/Collection\/[1-9][0-9]{0,19}$/),
 collectionSourceId:z.string().regex(/^gid:\/\/shopify\/CollectionConditionsSource\/[1-9][0-9]{0,19}$/),
});
export const messageDeliveryView=deliveryView.extend({
 proposal:z.strictObject({input:deliveryAddition,title:z.string().min(1),collection:z.string().min(1),domain:z.string().regex(/^[a-z0-9-]+\.myshopify\.com$/)}).optional(),
}).refine(v=>{
 const p=v.proposal?.input;
 if(!p)return true;
 return v.enabled&&!v.reason&&!!v.location&&v.check?.status==="blocked"&&v.check.rows.some(r=>r.reason==="collection_missing")&&
 p.sourceId===v.sourceId&&p.storeId===v.storeId&&p.receiptId===v.receiptId&&p.delivery.digest===v.check.digest&&
 p.delivery.marketId===v.check.destination.marketId&&p.delivery.country===v.check.destination.country&&
 !!v.check.groups?.some(g=>g.collections?.includes(p.collectionId)&&g.rates.length>0);
});
export function matchesDeliveryQuery(q:z.infer<typeof deliveryQuery>,v:z.infer<typeof deliveryView>){
 return q.sourceId===v.sourceId&&q.storeId===v.storeId&&q.receiptId===v.receiptId&&
 (!v.check||q.destination?.marketId===v.check.destination.marketId&&q.destination.country===v.check.destination.country);
}
export const shopifyChannelRecoveryConfirmation = z.strictObject({previewHash,expiresAt});
export const shopifyChannelQuery = shopifyChannelBase.extend({publicationId:publicationID.optional()});
export const shopifyChannelPreview = shopifyChannelConfirmation.extend({
  deliveryCheck:deliveryCheck.optional(),
  productId:productID,publicationId:publicationID,title:z.string().min(1).max(255),
  shopDomain:z.string().regex(/^[a-z0-9-]+\.myshopify\.com$/),
});
export const shopifyChannelResult = shopifyChannelBase.extend({
  productId:productID,publicationId:publicationID,activation:phase,publication:phase,
  active:z.boolean(),published:z.boolean(),observed:z.boolean(),canContinue:z.boolean(),continuation:shopifyChannelConfirmation.optional(),
  recoveryAvailable:z.boolean().optional(),
  recoveryContinuation:shopifyChannelRecoveryConfirmation.extend({key:collectionID}).optional(),
}).refine(value=>(!value.published || value.active && value.observed) && (value.canContinue === Boolean(value.continuation)) &&
  (!(value.recoveryAvailable || value.recoveryContinuation) || value.active && value.observed && !value.published && value.activation==="succeeded" && value.publication==="not_sent") &&
  !(value.recoveryAvailable && value.recoveryContinuation) &&
  (!value.continuation || value.continuation.sourceId===value.sourceId && value.continuation.storeId===value.storeId && value.continuation.receiptId===value.receiptId));

export const chatListingReference = z.strictObject({
  itemId:collectionID.optional(), preparationId:collectionID.optional(), sourceId:collectionID.optional(),
  storeId:collectionID.optional(), planId:collectionID.optional(),
  release:z.strictObject({key:collectionID,preview:shopifyChannelPreview.omit({title:true,shopDomain:true})}).optional(),
});
export const chatListingReferenceVersion = z.strictObject({
  reference:chatListingReference, revision:z.number().int().min(0).max(2**31),
});

export function shopifyChannelRequest(route:string) {
  switch (route) {
    case "shopify-channel-delivery": return deliveryQuery;
    case "shopify-channel-preview": return shopifyPreviewRequest;
    case "shopify-channel-confirm": return shopifyChannelConfirmation;
    case "shopify-channel-result": return shopifyChannelQuery;
    default: return null;
  }
}
