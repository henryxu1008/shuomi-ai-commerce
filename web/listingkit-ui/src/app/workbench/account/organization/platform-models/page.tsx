import { ModelRoutePricingPage } from "@/components/workbench/account/model-route-pricing";
import { platformMultimodalModelsPath, platformModelPricesPath, platformModelServicesPath, platformProductImagesPath, platformSearchServicesPath,readPlatformModelSection } from "@/lib/contracts/model-services-navigation";
import { platformProviderHref,providerWorkspaceLocationFromQuery } from "@/lib/contracts/provider-workspace-navigation";
import { requireAccountUserId } from "@/lib/server/account-page-auth";

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const query = await searchParams;
  const section = readPlatformModelSection(query);
  const openBusinessApprovals = section === "overview" && query.section === "chat-features" && query.setup === undefined;
  const location=section==="providers"?providerWorkspaceLocationFromQuery(query):undefined;
  const returnTo = openBusinessApprovals ? platformModelServicesPath + "?section=chat-features" : location ? platformProviderHref(location)
    : section==="images"?platformProductImagesPath:section==="multimodal"?platformMultimodalModelsPath
    : section==="search"?platformSearchServicesPath:section==="prices"?platformModelPricesPath:platformModelServicesPath;
  const user = await requireAccountUserId(returnTo);
  return <ModelRoutePricingPage expectedUserId={user} surface="platform" platformSection={section} platformProvider={location} openBusinessApprovals={openBusinessApprovals} />;
}
