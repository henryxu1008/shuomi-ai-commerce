import { z } from "zod";
import { collectionID } from "./product-collection";

const publicationID = z.string().regex(/^gid:\/\/shopify\/Publication\/[1-9][0-9]{0,19}$/);
const productID = z.string().regex(/^gid:\/\/shopify\/Product\/[1-9][0-9]{0,19}$/);
const previewHash = z.string().regex(/^[0-9a-f]{64}$/);
const expiresAt = z.iso.datetime({ offset: true });
const phase = z.enum(["claimed","outcome_unknown","succeeded","failed_definitive","cancelled","not_sent"]).optional();
export const shopifyChannelBase = z.strictObject({sourceId:collectionID,storeId:collectionID,receiptId:collectionID});
export const shopifyChannelConfirmation = shopifyChannelBase.extend({previewHash,expiresAt});
export const shopifyChannelRecoveryConfirmation = z.strictObject({previewHash,expiresAt});
export const shopifyChannelQuery = shopifyChannelBase.extend({publicationId:publicationID.optional()});
export const shopifyChannelPreview = shopifyChannelConfirmation.extend({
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
    case "shopify-channel-preview": return shopifyChannelBase;
    case "shopify-channel-confirm": return shopifyChannelConfirmation;
    case "shopify-channel-result": return shopifyChannelQuery;
    default: return null;
  }
}
