// Discovery and prefill belong to the full supply chain, never a trial store
// or a single-purpose media preview. The API checks the original live grants.
export function isShopifyReuseAvailable() {
  return process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED === "true"
    && process.env.LISTINGKIT_SUPPLY_CHAIN_ENABLED === "true"
    && process.env.LISTINGKIT_CONTROLLED_LOCAL_DRAFT_ENABLED !== "true"
    && !process.env.LISTINGKIT_SHOPIFY_MEDIA_TRIAL_TARGET
    && process.env.LISTINGKIT_SHOPIFY_ISOLATED_GENERATED_IMAGES_ENABLED !== "true";
}

export function isWalmartReuseDraftAvailable(){
  return isShopifyReuseAvailable() && process.env.LISTINGKIT_WALMART_REUSE_DRAFTS_ENABLED === "true";
}
