import {connection} from "next/server";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import {notFound} from "next/navigation";
import {CollectionPage} from "@/components/workbench/collections/collection-page";

export default async function Page({searchParams}:{searchParams:Promise<Record<string,string|string[]|undefined>>}) {
  await connection();
  const { productCollectionsAvailable, supplyPreparationAvailable } = consolePrimaryDeploymentCapabilities();
  if (!productCollectionsAvailable) notFound();
  const {handoff}=await searchParams;
  const token=typeof handoff==="string"&&handoff.length<=64?handoff:"";
  return <CollectionPage supplyAvailable={supplyPreparationAvailable} researchToken={token}/>;
}
