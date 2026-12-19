import { ModelRoutePricingPage } from "@/components/workbench/account/model-route-pricing";
import type {PlatformImageService} from "@/components/workbench/account/platform-image-settings-entries";
import { platformBusinessApprovalsHref,platformMultimodalModelsPath,platformModelPricesPath,platformModelServicesPath,platformProductImagesPath,platformSearchServicesPath,readPlatformModelSection,readPlatformServiceType,withPlatformServiceType } from "@/lib/contracts/model-services-navigation";
import { platformProviderHref,providerWorkspaceLocationFromQuery,selectedProviderChannel } from "@/lib/contracts/provider-workspace-navigation";
import { requireAccountUserId } from "@/lib/server/account-page-auth";

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const query = await searchParams;
  const section = readPlatformModelSection(query);
  const openBusinessApprovals = section === "overview" && query.section === "chat-features" && query.setup === undefined;
  const location=section==="providers"?providerWorkspaceLocationFromQuery(query):undefined;
  const platformService=openBusinessApprovals?"text":readPlatformServiceType(query.serviceType);
  const channel=selectedProviderChannel(query.providerChannel);
  const imageSetup=section==="images"||section==="multimodal";
  const imageService:PlatformImageService=section==="multimodal"?"planning":query.imageService==="grsai"?"grsai":"openai";
  const imageTarget=!imageSetup || query.providerChannel===undefined&&query.imageService===undefined?undefined:
    channel&&(query.imageService===undefined||section==="images"&&query.imageService==="grsai")?{connectionId:channel,service:imageService}:null;
  const returnTo = openBusinessApprovals ? platformBusinessApprovalsHref : location ? platformProviderHref(location)
    : section==="images"?platformProductImagesPath:section==="multimodal"?platformMultimodalModelsPath
    : section==="search"?platformSearchServicesPath:section==="prices"?platformModelPricesPath:platformModelServicesPath;
  // Preserve even an invalid image target through sign-in; it must not select an unrelated default account.
  const scopedReturn=imageTarget===null?returnTo+"&providerChannel=unavailable":imageTarget
    ?returnTo+"&providerChannel="+imageTarget.connectionId+(imageTarget.service==="grsai"?"&imageService=grsai":""):returnTo;
  const user = await requireAccountUserId(withPlatformServiceType(scopedReturn,platformService));
  return <ModelRoutePricingPage expectedUserId={user} surface="platform" platformSection={section} platformProvider={location}
    platformService={platformService} imageTarget={imageTarget} openBusinessApprovals={openBusinessApprovals} />;
}
