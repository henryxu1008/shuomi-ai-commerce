import { ModelRoutePricingPage } from "@/components/workbench/account/model-route-pricing";
import { platformModelServicesPath, platformProductImagesPath, platformSearchServicesPath } from "@/lib/contracts/model-services-navigation";
import { requireAccountUserId } from "@/lib/server/account-page-auth";

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const query = await searchParams;
  const section = query.setup === "product-images" ? "images" : query.section === "search" ? "search" : undefined;
  const returnTo = section === "images" ? platformProductImagesPath : section === "search" ? platformSearchServicesPath : platformModelServicesPath;
  const user = await requireAccountUserId(returnTo);
  return <ModelRoutePricingPage expectedUserId={user} surface="platform" platformSection={section} />;
}
