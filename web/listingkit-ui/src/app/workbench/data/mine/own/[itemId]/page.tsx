import {isShopifyReuseAvailable,isWalmartReuseDraftAvailable} from "@/lib/server/shopify-reuse-availability";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import {isOfflineSheinRecordsAvailable} from "@/lib/server/offline-shein-records-availability";
import {connection} from "next/server";
import {notFound} from "next/navigation";
import {collectionID} from "@/lib/contracts/product-collection";
import {OwnProductDetailPage} from "@/components/workbench/collections/own-product-detail-page";

export default async function Page({params}:{params:Promise<{itemId:string}>}){
 await connection();
 const {itemId}=await params;
 const { productCollectionsAvailable, supplyCompletionDraftsAvailable } = consolePrimaryDeploymentCapabilities();
 if (!productCollectionsAvailable || !collectionID.safeParse(itemId).success) notFound();
 return <OwnProductDetailPage listingHistoryAvailable={isShopifyReuseAvailable()} walmartDraftsAvailable={isWalmartReuseDraftAvailable()} offlineAvailable={isOfflineSheinRecordsAvailable()} itemId={itemId} optimizationAvailable={process.env.LISTINGKIT_PRODUCT_AGENT_ENABLED==="true"} completionAvailable={supplyCompletionDraftsAvailable}/>;
}
