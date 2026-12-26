import {nativeRunDestinationAvailability} from "@/lib/server/native-run-destination-availability";
import { connection } from "next/server";
import { notFound } from "next/navigation";
import { AgentPage } from "@/components/workbench/agents/agent-page";
import { registeredAgentIdSchema } from "@/lib/contracts/agent-configuration";
export default async function Page({
  params,
  searchParams,
}: {
  params: Promise<{ agentId: string }>;
  searchParams?: Promise<{ view?: string | string[] }>;
}) {
  await connection();
  const { agentId } = await params;
  if (!registeredAgentIdSchema.safeParse(agentId).success) notFound();
  return <AgentPage useView={(await searchParams)?.view === "use"} nativeRunDestinations={nativeRunDestinationAvailability()} mode="mine" id={agentId} podAvailable={process.env.LISTINGKIT_SDS_POD_ENABLED === "true" && process.env.LISTINGKIT_SUPPLY_MARKET_ENABLED === "true"} />;
}
