import { requireAccountUserId } from "@/lib/server/account-page-auth";
import { ModelRoutePricingPage } from "@/components/workbench/account/model-route-pricing";
import { modelServicesPath, platformProductImagesPath, readModelServicesNavigation } from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref,providerWorkspaceLocationFromQuery,providerModelsHref,selectedProviderChannel} from "@/lib/contracts/provider-workspace-navigation";
import { redirect } from "next/navigation";

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const query = await searchParams;
  if (query.setup === "product-images") redirect(platformProductImagesPath);
  const section = query.view === "purposes" || query.view === "providers" || query.view === "provider-models" || query.view === "history" || query.view === "text" || query.view === "images" || query.view === "search" ? query.view : undefined;
  const activeChannelId=section==="provider-models"?selectedProviderChannel(query.providerChannel):undefined;
  const user = await requireAccountUserId(section==="providers"?providerWorkspaceHref("enterprise",providerWorkspaceLocationFromQuery(query)):
    section==="provider-models"?providerModelsHref(activeChannelId):section?modelServicesPath+"?view="+section:modelServicesPath);
  return <ModelRoutePricingPage workspaceNavigation activeChannelId={activeChannelId} expectedUserId={user} navigation={readModelServicesNavigation(query)} enterpriseSection={section} />;
}
