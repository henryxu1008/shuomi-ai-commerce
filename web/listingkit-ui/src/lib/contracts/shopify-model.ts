import { z } from "zod";

const text = (max: number) => z.string().refine(
  value => new TextEncoder().encode(value).length <= max && !value.includes("\0"),
);

export const shopifyCurrency = z.string().regex(/^[A-Z]{3}$/);
export const SHOPIFY_MAX_DRAFT_IMAGES = 12;
export const shopifyPrice = z.string().regex(/^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$/);
export const stockQuantity = z.number().int().min(0).max(2147483647);
export const stockHash = z.string().regex(/^[a-f0-9]{64}$/);
export const stockLocation = z.strictObject({
  id:z.string().regex(/^gid:\/\/shopify\/Location\/[1-9][0-9]{0,19}$/), name:text(512).min(1),
  city:text(256).optional(), country:text(256).optional(),
});
export const stockLine = z.strictObject({sourceId:text(128).min(1),sku:text(1024).min(1)});
const options = z.array(z.strictObject({name:text(1024),value:text(1024)})).max(3).optional();
export const initialStockInput = z.strictObject({
  version:z.literal(1),locationId:stockLocation.shape.id,locationHash:stockHash,
  rows:z.array(z.strictObject({sourceId:stockLine.shape.sourceId,quantity:stockQuantity})).min(1).max(30),
});
export const stockCheck = z.strictObject({
  location:stockLocation, checkedAt:z.iso.datetime({offset:true}),verified:z.boolean(),anchored:z.boolean(),
  rows:z.array(z.strictObject({sku:stockLine.shape.sku,options,expected:stockQuantity,
    available:z.number().int().optional(),tracked:z.boolean().optional(),matches:z.boolean()})).min(1).max(30),
}).refine(v=>!v.verified||v.anchored&&v.rows.every(r=>r.matches&&r.tracked&&r.available===r.expected));
export const shopifyDraft = z.strictObject({
  initialInventory:z.strictObject({
    version:z.literal(1),location:stockLocation,
    rows:z.array(stockLine.extend({quantity:stockQuantity,options})).min(1).max(30),
  }).optional(),
  title: text(1024).min(1),
  descriptionHtml: text(65536).optional(),
  currency: shopifyCurrency,
  options: z.array(z.strictObject({
    name: text(1024),
    values: z.array(text(1024)).max(30),
  })).max(3).optional(),
  variants: z.array(z.strictObject({
    sku: text(1024).optional(),
    price: shopifyPrice,
    imageIndex: z.number().int().min(1).max(SHOPIFY_MAX_DRAFT_IMAGES).optional(),
    values: z.array(text(1024)).max(3).optional(),
  })).min(1).max(30),
  images: z.array(z.strictObject({
    url: text(2048).min(1),
    alt: text(1024).optional(),
  })).max(SHOPIFY_MAX_DRAFT_IMAGES).optional(),
});

export const shopifyUploadConfirmation = shopifyDraft.omit({ descriptionHtml: true }).extend({
  initialInventoryHash: stockHash.optional(),
  shopDomain: z.string().regex(/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.myshopify\.com$/),
  description: text(32768),
  images: shopifyDraft.shape.images.refine(
    images => !images || images.every(image => URL.canParse(image.url) && new URL(image.url).protocol === "https:"),
  ),
});
