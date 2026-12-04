import { requireAccountUserId } from "@/lib/server/account-page-auth";
import { ModelRoutePricingPage } from "@/components/workbench/account/model-route-pricing";
import { modelServicesPath, platformProductImagesPath, readModelServicesNavigation } from "@/lib/contracts/model-services-navigation";

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const query = await searchParams;
  const openPlatformImages = query.setup === "product-images";
  const user = await requireAccountUserId(openPlatformImages ? platformProductImagesPath : modelServicesPath);
  return <ModelRoutePricingPage expectedUserId={user} navigation={readModelServicesNavigation(query)} openPlatformImages={openPlatformImages} />;
}
