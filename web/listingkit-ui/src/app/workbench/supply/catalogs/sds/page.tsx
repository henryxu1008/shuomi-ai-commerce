import {connection} from "next/server";
import {notFound} from "next/navigation";
import {PODCatalogPage,PODPreparationPage} from "@/components/workbench/pod/catalog";
export default async function Page(){await connection();if(process.env.LISTINGKIT_SUPPLY_MARKET_ENABLED!=="true")notFound();return process.env.LISTINGKIT_SDS_POD_ENABLED==="true"?<PODCatalogPage/>:<PODPreparationPage collectionsAvailable={process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED==="true"}/>}
