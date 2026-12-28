import {connection} from "next/server";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import {notFound} from "next/navigation";
import {parseSkillLaunchRecord} from "@/lib/contracts/skill-launch";
import {SkillUsePage} from "@/components/workbench/skills/skill-use-page";
export default async function Page({searchParams}:{searchParams:Promise<Record<string,string|string[]|undefined>>}){
 await connection();
 const { productCollectionsAvailable, supplyCompletionDraftsAvailable } = consolePrimaryDeploymentCapabilities();
 if (!productCollectionsAvailable) notFound();
 return <SkillUsePage launch={parseSkillLaunchRecord(await searchParams)} titleAvailable={process.env.LISTINGKIT_PRODUCT_AGENT_ENABLED==="true"} imageAvailable={supplyCompletionDraftsAvailable}/>;
}
