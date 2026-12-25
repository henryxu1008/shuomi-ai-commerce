import {connection} from "next/server";
import {notFound} from "next/navigation";
import {SupplyCatalogsPage} from "@/components/workbench/supply-market/catalogs";
import {isProductAcquisitionAvailable} from "@/lib/server/product-acquisition-availability";
export default async function Page(){await connection();if(process.env.LISTINGKIT_SUPPLY_MARKET_ENABLED!=="true")notFound();return <SupplyCatalogsPage view="selection" acquisitionAvailable={isProductAcquisitionAvailable()} sdsAvailable={process.env.LISTINGKIT_SDS_POD_ENABLED==="true"} supplierCatalogAvailable ownProductsAvailable={process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED==="true"} completionAvailable={process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED==="true"&&process.env.LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED==="true"}/>}
