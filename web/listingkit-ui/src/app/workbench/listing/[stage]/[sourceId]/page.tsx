import {connection} from "next/server";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import {notFound} from "next/navigation";
import {completionDraftNavigation} from "@/lib/contracts/completion-draft-navigation";
import {collectionID} from "@/lib/contracts/product-collection";
import {CompletionDraftPage} from "@/components/workbench/listing/completion-draft-page";

export default async function Page({params,searchParams}:{params:Promise<{stage:string;sourceId:string}>;searchParams:Promise<Record<string,string|string[]|undefined>>}){
 await connection();const {stage,sourceId}=await params;
 const { supplyCompletionDraftsAvailable, supplyChainAvailable } = consolePrimaryDeploymentCapabilities();
 if(stage!=="missing"||!supplyCompletionDraftsAvailable||!collectionID.safeParse(sourceId).success)notFound();
 const navigation=completionDraftNavigation(await searchParams);if(!navigation)notFound();
 return <CompletionDraftPage sourceId={sourceId} {...navigation} sheinAvailable={supplyChainAvailable||process.env.LISTINGKIT_CONTROLLED_LOCAL_DRAFT_ENABLED==="true"&&sourceId==="41cb802a-fa17-523e-9444-12044f47e5dc"}/>;
}
