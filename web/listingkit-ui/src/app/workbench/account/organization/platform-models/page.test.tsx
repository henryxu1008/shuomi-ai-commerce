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
