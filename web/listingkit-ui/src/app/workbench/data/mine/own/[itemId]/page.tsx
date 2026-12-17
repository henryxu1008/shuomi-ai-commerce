import {isShopifyReuseAvailable,isWalmartReuseDraftAvailable} from "@/lib/server/shopify-reuse-availability";
import {isOfflineSheinRecordsAvailable} from "@/lib/server/offline-shein-records-availability";
import {connection} from "next/server";
import {notFound} from "next/navigation";
import {collectionID} from "@/lib/contracts/product-collection";
import {OwnProductDetailPage} from "@/components/workbench/collections/own-product-detail-page";

export default async function Page({params}:{params:Promise<{itemId:string}>}){
 await connection();
 const {itemId}=await params;
 if(process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED!=="true"||!collectionID.safeParse(itemId).success)notFound();
 return <OwnProductDetailPage listingHistoryAvailable={isShopifyReuseAvailable()} walmartDraftsAvailable={isWalmartReuseDraftAvailable()} offlineAvailable={isOfflineSheinRecordsAvailable()} itemId={itemId} optimizationAvailable={process.env.LISTINGKIT_PRODUCT_AGENT_ENABLED==="true"} completionAvailable={process.env.LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED==="true"}/>;
}
