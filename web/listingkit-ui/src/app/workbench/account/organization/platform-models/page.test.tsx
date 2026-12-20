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

it("opens the regular overview for retired or unknown areas without remembering them at sign-in", async () => {
  for (const section of ["unknown-area"]) {
    const page = await PlatformModelsPage({ searchParams: Promise.resolve({ section }) });
    expect(page.props.platformSection).toBe("overview");
    expect(auth).toHaveBeenLastCalledWith(platform);
  }
});

it("opens the multimodal area after sign-in", async () => {
  const section = "multimodal";
  const page = await PlatformModelsPage({ searchParams: Promise.resolve({ section }) });
  expect(auth).toHaveBeenLastCalledWith(platform + "?section=multimodal");
  expect(page.props.platformSection).toBe(section);
});

it("returns to the chosen model workspace after sign-in without forwarding unrelated query data", async () => {
  const enterprise = "/workbench/account/organization/model-route-pricing";
  const providerChannel = "uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
  const extra = { apiKey: "ignored", name: "ignored", next: "https://example.invalid" };
  for (const view of ["purposes", "text", "images", "search", "history"]) {
    await EnterpriseModelsPage({ searchParams: Promise.resolve({ view, ...extra }) });
    expect(auth).toHaveBeenLastCalledWith(enterprise + "?view=" + view);
  }
  const selected = await EnterpriseModelsPage({ searchParams: Promise.resolve({ view: "provider-models", providerChannel, ...extra }) });
  expect(auth).toHaveBeenLastCalledWith(enterprise + "?view=provider-models&providerChannel=" + providerChannel);
  expect(selected.props.activeChannelId).toBe(providerChannel);
  const editing = await PlatformModelsPage({ searchParams: Promise.resolve({ providerChannel, ...extra }) });
  expect(auth).toHaveBeenLastCalledWith(platform + "?providerChannel=" + providerChannel);
  expect(editing.props.activeChannelId).toBe(providerChannel);
  for (const value of [[providerChannel, providerChannel], providerChannel + "?extra", "https://example.invalid"]) {
    await PlatformModelsPage({ searchParams: Promise.resolve({ providerChannel: value }) });
    expect(auth).toHaveBeenLastCalledWith(platform);
    await EnterpriseModelsPage({ searchParams: Promise.resolve({ view: "provider-models", providerChannel: value }) });
    expect(auth).toHaveBeenLastCalledWith(enterprise + "?view=provider-models");
  }
});
it("returns retired approval links to the platform overview without restoring approval controls",async()=>{
 const settings=await PlatformModelsPage({searchParams:Promise.resolve({section:"chat-features"})});
 expect(auth).toHaveBeenLastCalledWith(platform);
 expect(settings.props.platformSection).toBe("overview");
 expect(settings.props.openBusinessApprovals).toBeUndefined();
 const duplicate=await PlatformModelsPage({searchParams:Promise.resolve({section:["chat-features","providers"]})});
 expect(duplicate.props.platformSection).toBe("overview");
 expect(duplicate.props.openBusinessApprovals).toBeUndefined();
 const image=await PlatformModelsPage({searchParams:Promise.resolve({section:"chat-features",setup:"product-images"})});
 expect(image.props.platformSection).toBe("images");
 expect(image.props.openBusinessApprovals).toBeUndefined();
});

it("keeps the fixed Brave account route independent of business approvals",async()=>{
 const brave=await PlatformModelsPage({searchParams:Promise.resolve({section:"providers",providerStep:"brave-search"})});
 expect(auth).toHaveBeenLastCalledWith(platform+"?section=providers&providerStep=brave-search");
 expect(brave.props.platformSection).toBe("providers");
 await PlatformModelsPage({searchParams:Promise.resolve({section:"providers",providerStep:"brave-search",serviceType:"search"})});
 expect(auth).toHaveBeenLastCalledWith(platform+"?section=providers&providerStep=brave-search&serviceType=search");
 await PlatformModelsPage({searchParams:Promise.resolve({section:"search",providerStep:"brave-search"})});
 expect(auth).toHaveBeenLastCalledWith(platform+"?section=search");
});

it("keeps the exact selected image account and service type on the page sign-in handoff",async()=>{
 const providerChannel="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const target=await PlatformModelsPage({searchParams:Promise.resolve({setup:"product-images",providerChannel,imageService:"grsai",serviceType:"editing",next:"https://example.invalid"})});
 expect(target.props.imageTarget).toEqual({connectionId:providerChannel,service:"grsai"});
 expect(auth).toHaveBeenLastCalledWith(imageSetup+"&providerChannel="+providerChannel+"&imageService=grsai&serviceType=editing");
});

it("does not fall through from an invalid or duplicate target to default image settings after sign-in",async()=>{
 for(const providerChannel of ["https://example.invalid",["bad","bad"]]){
  const blocked=await PlatformModelsPage({searchParams:Promise.resolve({setup:"product-images",providerChannel,serviceType:"editing"})});
  expect(blocked.props.imageTarget).toBeNull();
  expect(auth).toHaveBeenLastCalledWith(imageSetup+"&providerChannel=unavailable&serviceType=editing");
 }
 const missingAccount=await PlatformModelsPage({searchParams:Promise.resolve({setup:"product-images",imageService:"grsai",serviceType:"editing"})});
 expect(missingAccount.props.imageTarget).toBeNull();
 expect(auth).toHaveBeenLastCalledWith(imageSetup+"&providerChannel=unavailable&serviceType=editing");
 const bare=await PlatformModelsPage({searchParams:Promise.resolve({setup:"product-images"})});
 expect(bare.props.imageTarget).toBeUndefined();
 expect(auth).toHaveBeenLastCalledWith(imageSetup);
 await PlatformModelsPage({searchParams:Promise.resolve({serviceType:["generation","search"]})});
 expect(auth).toHaveBeenLastCalledWith(platform);
});
