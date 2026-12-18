import { expect, it, vi } from "vitest";
import EnterpriseModelsPage from "../model-route-pricing/page";
import PlatformModelsPage from "./page";

const auth = vi.hoisted(() => vi.fn<(path: string) => Promise<string>>(async () => "operator"));
const redirect = vi.hoisted(() => vi.fn((path: string): never => { throw new Error(path); }));
vi.mock("@/lib/server/account-page-auth", () => ({ requireAccountUserId: auth }));
vi.mock("@/components/workbench/account/model-route-pricing", () => ({ ModelRoutePricingPage: () => null }));
vi.mock("next/navigation", () => ({ redirect }));

const platform = "/workbench/account/organization/platform-models";
const imageSetup = platform + "?setup=product-images";

it("forwards the original image setup bookmark to the platform page", async () => {
  await expect(EnterpriseModelsPage({ searchParams: Promise.resolve({ setup: "product-images" }) })).rejects.toThrow(imageSetup);
  expect(redirect).toHaveBeenCalledWith(imageSetup);
});

it("preserves the requested platform area through sign-in", async () => {
  const searchParams = Promise.resolve({ setup: "product-images" });
  await PlatformModelsPage({ searchParams });
  expect(auth).toHaveBeenLastCalledWith(imageSetup);
  await PlatformModelsPage({ searchParams: Promise.resolve({ section: "search" }) });
  expect(auth).toHaveBeenLastCalledWith(platform + "?section=search");
  await PlatformModelsPage({ searchParams: Promise.resolve({ section: "prices" }) });
  expect(auth).toHaveBeenLastCalledWith(platform + "?section=prices");
});

it("opens the multimodal area after sign-in", async () => {
  const section = "multimodal";
  const page = await PlatformModelsPage({ searchParams: Promise.resolve({ section }) });
  expect(auth).toHaveBeenLastCalledWith(platform + "?section=multimodal");
  expect(page.props.platformSection).toBe(section);
});

it("restores a valid older bookmark within the single platform settings landing",async()=>{
 const settings=await PlatformModelsPage({searchParams:Promise.resolve({section:"chat-features"})});
 expect(auth).toHaveBeenLastCalledWith(platform+"?section=chat-features");
 expect(settings.props.platformSection).toBe("overview");
 expect(settings.props.openBusinessApprovals).toBe(true);
 const duplicate=await PlatformModelsPage({searchParams:Promise.resolve({section:["chat-features","providers"]})});
 expect(duplicate.props.platformSection).toBe("overview");
 expect(duplicate.props.openBusinessApprovals).toBe(false);
 const image=await PlatformModelsPage({searchParams:Promise.resolve({section:"chat-features",setup:"product-images"})});
 expect(image.props.platformSection).toBe("images");
 expect(image.props.openBusinessApprovals).toBe(false);
});

it("keeps the fixed Brave account route independent of business approvals",async()=>{
 const brave=await PlatformModelsPage({searchParams:Promise.resolve({section:"providers",providerStep:"brave-search"})});
 expect(auth).toHaveBeenLastCalledWith(platform+"?section=providers&providerStep=brave-search");
 expect(brave.props.platformProvider).toEqual({step:"brave-search"});
 await PlatformModelsPage({searchParams:Promise.resolve({section:"search",providerStep:"brave-search"})});
 expect(auth).toHaveBeenLastCalledWith(platform+"?section=search");
});

it("carries the selected service and exact image account through sign-in without switching defaults",async()=>{
 const connectionId="uc-00000000-0000-8000-8000-000000000001";
 const scoped=await PlatformModelsPage({searchParams:Promise.resolve({setup:"product-images",serviceType:"editing",providerChannel:connectionId,imageService:"grsai"})});
 expect(auth).toHaveBeenLastCalledWith(imageSetup+"&providerChannel="+connectionId+"&imageService=grsai&serviceType=editing");
 expect(scoped.props.imageTarget).toEqual({connectionId,service:"grsai"});
 const invalid=await PlatformModelsPage({searchParams:Promise.resolve({setup:"product-images",providerChannel:[connectionId,"forged"],serviceType:"editing"})});
 expect(invalid.props.imageTarget).toBeNull();
 expect(auth).toHaveBeenLastCalledWith(imageSetup+"&providerChannel=unavailable&serviceType=editing");
 const duplicate=await PlatformModelsPage({searchParams:Promise.resolve({serviceType:["generation","search"]})});
 expect(duplicate.props.platformService).toBeUndefined();
 expect(auth).toHaveBeenLastCalledWith(platform);
});
