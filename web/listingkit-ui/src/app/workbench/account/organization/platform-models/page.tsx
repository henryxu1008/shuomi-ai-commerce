import { ModelRoutePricingPage } from "@/components/workbench/account/model-route-pricing";
import { platformChatFeaturesPath, platformMultimodalModelsPath, platformModelPricesPath, platformModelServicesPath, platformProductImagesPath, platformSearchServicesPath } from "@/lib/contracts/model-services-navigation";
import { requireAccountUserId } from "@/lib/server/account-page-auth";

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const query = await searchParams;
  const section = query.setup === "product-images" ? "images" : query.section === "multimodal" || query.section === "search" || query.section === "prices" || query.section === "providers" || query.section === "chat-features" ? query.section : "overview";
  const returnTo = section === "images" ? platformProductImagesPath : section === "multimodal" ? platformMultimodalModelsPath
    : section === "chat-features" ? platformChatFeaturesPath
    : section === "search" ? platformSearchServicesPath
    : section === "prices" ? platformModelPricesPath : section==="providers"?platformModelServicesPath+"?section=providers":platformModelServicesPath;
  const user = await requireAccountUserId(returnTo);
  return <ModelRoutePricingPage expectedUserId={user} surface="platform" platformSection={section} />;
}
