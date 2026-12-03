import { SupplyOverview } from "@/components/workbench/supply-market/supply-overview";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";

export default function Page() {
  const { supplyMarketAvailable } = consolePrimaryDeploymentCapabilities();
  return <SupplyOverview marketAvailable={supplyMarketAvailable} />;
}
