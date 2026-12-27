import {connection} from "next/server";
import {notFound} from "next/navigation";
import {SupplyCatalogsPage} from "@/components/workbench/supply-market/catalogs";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";

export default async function Page() {
  await connection();
  const { supplyMarketAvailable, productAcquisitionAvailable, productCollectionsAvailable, supplyCompletionDraftsAvailable } = consolePrimaryDeploymentCapabilities();
  if (!supplyMarketAvailable) notFound();
  return <SupplyCatalogsPage view="selection" acquisitionAvailable={productAcquisitionAvailable}
    sdsAvailable={process.env.LISTINGKIT_SDS_POD_ENABLED==="true"} supplierCatalogAvailable
    ownProductsAvailable={productCollectionsAvailable} completionAvailable={supplyCompletionDraftsAvailable} />;
}
