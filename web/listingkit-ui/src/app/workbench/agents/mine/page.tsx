import { connection } from "next/server";
import { AgentPage } from "@/components/workbench/agents/agent-page";
export default async function Page() {
  await connection();
  return <AgentPage mode="mine" collectionsAvailable={process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED === "true"} />;
}
