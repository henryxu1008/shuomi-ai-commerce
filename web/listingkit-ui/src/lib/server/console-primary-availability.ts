import { isProductAcquisitionAvailable } from "./product-acquisition-availability";

// Same serving assertions as RootLayout and the destination pages, never grants.
export function consolePrimaryDeploymentCapabilities() {
  const productCollectionsAvailable = process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED === "true";
  const supplyCompletionDraftsAvailable = productCollectionsAvailable && process.env.LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED === "true";
  const supplyChainAvailable = productCollectionsAvailable && process.env.LISTINGKIT_SUPPLY_CHAIN_ENABLED === "true";
  const supplyPreparationAvailable = supplyChainAvailable || supplyCompletionDraftsAvailable ||
    (productCollectionsAvailable && process.env.LISTINGKIT_ACQUISITION_PLANS_ENABLED === "true");

  return {
    productAcquisitionAvailable: isProductAcquisitionAvailable(),
    supplyMarketAvailable: process.env.LISTINGKIT_SUPPLY_MARKET_ENABLED === "true",
    supplyCompletionDraftsAvailable,
    supplyChainAvailable,
    supplyPreparationAvailable,
    dataServicesAvailable: process.env.LISTINGKIT_DATA_SERVICES_ENABLED === "true",
    productCollectionsAvailable,
  };
}
