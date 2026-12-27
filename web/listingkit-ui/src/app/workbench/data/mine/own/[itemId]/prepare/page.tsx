import {connection} from "next/server";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import {notFound} from "next/navigation";
import {parseSkillLaunchRecord} from "@/lib/contracts/skill-launch";
import {collectionID} from "@/lib/contracts/product-collection";
import {OwnProductPreparePage} from "@/components/workbench/collections/own-product-prepare-page";

export default async function Page({params,searchParams}:{params:Promise<{itemId:string}>;searchParams:Promise<Record<string,string|string[]|undefined>>}){
 await connection();const {itemId}=await params;
 if(!consolePrimaryDeploymentCapabilities().supplyCompletionDraftsAvailable||!collectionID.safeParse(itemId).success)notFound();
 return <OwnProductPreparePage launch={parseSkillLaunchRecord(await searchParams)} itemId={itemId}/>;
}
