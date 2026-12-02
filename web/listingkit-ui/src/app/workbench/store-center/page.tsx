import { StoreCenterEntry } from "@/components/workbench/console/store-center-entry";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import { firstConnectedConsoleEntry } from "@/lib/workbench/console-primary-entry";
import { listingHome } from "@/lib/workbench/listing-navigation";

export default function Page() {
  const listingAvailable = !!firstConnectedConsoleEntry(listingHome, consolePrimaryDeploymentCapabilities());
  return <StoreCenterEntry listingAvailable={listingAvailable} />;
}
