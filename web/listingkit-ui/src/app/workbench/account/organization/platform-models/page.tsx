import { ModelRoutePricingPage } from "@/components/workbench/account/model-route-pricing";
import { platformBusinessApprovalsHref, platformMultimodalModelsPath, platformModelPricesPath, platformModelServicesPath, platformProductImagesPath, platformSearchServicesPath, readPlatformModelSection, readPlatformServiceType, withPlatformServiceType } from "@/lib/contracts/model-services-navigation";
import {providerWorkspaceHref,providerWorkspaceLocationFromQuery,selectedProviderChannel} from "@/lib/contracts/provider-workspace-navigation";
import type {PlatformImageService} from "@/components/workbench/account/platform-image-settings-entries";
import { requireAccountUserId } from "@/lib/server/account-page-auth";

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const query = await searchParams;
  const section = readPlatformModelSection(query);
  const openBusinessApprovals=section==="overview"&&query.section==="chat-features"&&query.setup===undefined;
  const channel=selectedProviderChannel(query.providerChannel);
  const activeChannelId=section==="overview"?channel:undefined;
  const imageSetup=section==="images"||section==="multimodal";
  const imageService:PlatformImageService=section==="multimodal"?"planning":query.imageService==="grsai"?"grsai":"openai";
  const imageTarget=!imageSetup||(query.providerChannel===undefined&&query.imageService===undefined)?undefined:
    channel&&(query.imageService===undefined||section==="images"&&query.imageService==="grsai")?{connectionId:channel,service:imageService}:null;
  const returnTo = section === "images" ? platformProductImagesPath : section === "multimodal" ? platformMultimodalModelsPath
    : section === "search" ? platformSearchServicesPath
    : section === "prices" ? platformModelPricesPath : section==="providers"?providerWorkspaceHref("platform",providerWorkspaceLocationFromQuery(query)):openBusinessApprovals?platformBusinessApprovalsHref:activeChannelId?platformModelServicesPath+"?providerChannel="+activeChannelId:platformModelServicesPath;
  // After sign-in an invalid target must still stop, not fall through to the default image setup.
  const scopedReturn=imageTarget===null?returnTo+"&providerChannel=unavailable":imageTarget?returnTo+"&providerChannel="+imageTarget.connectionId+
    (imageTarget.service==="grsai"?"&imageService=grsai":""):returnTo;
  const user = await requireAccountUserId(withPlatformServiceType(scopedReturn,openBusinessApprovals?undefined:readPlatformServiceType(query.serviceType)));
  return <ModelRoutePricingPage workspaceNavigation openBusinessApprovals={openBusinessApprovals} imageTarget={imageTarget} activeChannelId={activeChannelId} expectedUserId={user} surface="platform" platformSection={section} />;
}
