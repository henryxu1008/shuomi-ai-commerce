import {connection} from "next/server";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import {notFound} from "next/navigation";
import {collectionID} from "@/lib/contracts/product-collection";
import {sheinImportNavigation} from "@/lib/contracts/shein-import-navigation";
import {SheinImportPage} from "@/components/workbench/listing/shein-import-page";
export default async function Page({params,searchParams}:{params:Promise<{stage:string;sourceId:string}>;searchParams:Promise<Record<string,string|string[]|undefined>>}){
 await connection();const {stage,sourceId}=await params;
 const { supplyCompletionDraftsAvailable, supplyChainAvailable } = consolePrimaryDeploymentCapabilities();
 if(stage!=="missing"||!supplyCompletionDraftsAvailable||(!supplyChainAvailable&&process.env.LISTINGKIT_CONTROLLED_LOCAL_DRAFT_ENABLED!=="true")||!collectionID.safeParse(sourceId).success)notFound();
 const navigation=sheinImportNavigation(await searchParams);if(!navigation)notFound();
 return <SheinImportPage localAvailable={process.env.LISTINGKIT_CONTROLLED_LOCAL_DRAFT_ENABLED==="true"} officialAvailable={supplyChainAvailable} sourceId={sourceId} {...navigation}/>;
}
