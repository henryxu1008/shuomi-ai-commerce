import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ListingEntry from "./page";
import ProcurementEntry from "../supply/mine/procurement/page";
import Stage from "./[stage]/page";
import MaterialsEntry from "./materials/[recordId]/page";
const fixture = vi.hoisted(() => ({ preparations: vi.fn(), supply: vi.fn(),completion:vi.fn(),materials:vi.fn() }));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({effectiveOrganization:null,user:null,permissions:[]})}));
vi.mock("next/server", () => ({ connection: async () => {} }));
vi.mock("@/components/workbench/listing/preparations-page", () => ({ PreparationsPage: fixture.preparations }));
vi.mock("@/components/workbench/listing/listing-page", () => ({ ListingPage: fixture.supply }));
vi.mock("@/components/workbench/listing/completion-drafts-page",()=>({CompletionDraftsPage:fixture.completion}));
vi.mock("@/components/workbench/listing/materials-page",()=>({MaterialsPage:fixture.materials}));
afterEach(() => { cleanup(); vi.unstubAllEnvs(); vi.clearAllMocks(); });
it("enters the waiting stage directly, preserving the validated listing context", async () => {
 const id="550e8400-e29b-41d4-a716-446655440000";
 const params={preparation:id,store:id,operation:id,plan:id};
 await expect(ListingEntry({searchParams:Promise.resolve(params)})).rejects.toMatchObject({message:"NEXT_REDIRECT",digest:expect.stringContaining(";/workbench/listing/waiting?"+new URLSearchParams(params)+";")});
 await expect(ListingEntry({searchParams:Promise.resolve({plan:[id,id]})})).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
});
it("opens the materials agent record under listing with its existing feature gate", async () => {
 const recordId="550e8400-e29b-41d4-a716-446655440000";
 const params=Promise.resolve({recordId});
 vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED","true");
 vi.stubEnv("LISTINGKIT_PRODUCT_AGENT_ENABLED","true");
 render(await MaterialsEntry({params}));
 expect(fixture.materials.mock.lastCall?.[0]).toMatchObject({recordId});
 vi.stubEnv("LISTINGKIT_PRODUCT_AGENT_ENABLED","false");
 await expect(MaterialsEntry({params})).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
});
it("takes the previous procurement link to the Orders purchase step with its original order", async () => {
 const searchParams=Promise.resolve({storeId:"store-1",sourceId:"source-1",kind:"platform_supply",step:"stock"});
 await expect(ProcurementEntry({searchParams})).rejects.toMatchObject({message:"NEXT_REDIRECT",digest:expect.stringContaining(";/workbench/store-orders/fulfill?step=purchase&storeId=store-1&sourceId=source-1&kind=platform_supply;")});
});
it.each([
 ["ready", "刊登管理"],
 ["missing", "待补全"],
 ["review", "待审核"],
 ["uploaded", "已上传"],
])("keeps the %s stage header and navigation when the platform is unavailable", async (stage, title) => {
 vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED", "true");
 vi.stubEnv("LISTINGKIT_ACQUISITION_PLANS_ENABLED", "true");
 vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED", "false");
 const preparation="550e8400-e29b-41d4-a716-446655440000";
 render(await Stage({params:Promise.resolve({stage}),searchParams:Promise.resolve({preparation})}));
 expect(screen.getByText("当前阶段暂未开放")).toBeVisible();
 expect(screen.getByText("可返回待上传查看已保存的商品和批次。")).toBeVisible();
 expect(screen.getByRole("heading", { name: title, level: 1 })).toBeVisible();
 const stageNav = screen.getByRole("navigation", { name: "商品刊登阶段" });
 expect(stageNav.querySelector('[aria-current="page"]')?.textContent).toBe(stage === "ready" ? undefined : title);
 expect(screen.getByRole("navigation",{name:"商品刊登阶段"})).toBeVisible();
 expect(screen.getByRole("link",{name:"待上传"})).toHaveAttribute("href","/workbench/listing/waiting?preparation="+preparation);
 const parent = screen.getByRole("navigation", { name: "面包屑" });
 const listingPath = parent.querySelector('a[href^="/workbench/listing"]');
 if (stage !== "ready") expect(listingPath).toHaveAttribute("href", "/workbench/listing/waiting?preparation=" + preparation);
 expect(fixture.preparations).not.toHaveBeenCalled();
 expect(fixture.supply).not.toHaveBeenCalled();
});
it.each([
 ["waiting", "true", "false"],
 ["review", "false", "true"],
])("does not suggest returning to a closed waiting stage from %s", async (stage, collections, preparation) => {
 vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED", collections);
 vi.stubEnv("LISTINGKIT_ACQUISITION_PLANS_ENABLED", preparation);
 vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED", "false");
 vi.stubEnv("LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED", "false");
 render(await Stage({ params: Promise.resolve({ stage }), searchParams: Promise.resolve({}) }));
 expect(screen.getByText("当前环境暂不能办理商品刊登。")).toBeVisible();
 expect(screen.queryByRole("link", { name: "刊登管理" })).not.toBeInTheDocument();
 expect(screen.queryByText("可返回待上传查看已保存的商品和批次。")).not.toBeInTheDocument();
});

it("does not admit unknown stage names", async () => {
 await expect(Stage({params:Promise.resolve({stage:"unknown"}),searchParams:Promise.resolve({})})).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
});

const mediaTrialTarget = {
 sourceId: "550e8400-e29b-41d4-a716-446655440000",
 storeId: "550e8400-e29b-41d4-a716-446655440001",
 product: "10427342880930",
};
const mediaTrialOrigin = "https://127.0.0.1:36528";
function openMediaTrial(stage = "waiting", extra: Record<string, string | string[]> = {}) {
 return Stage({
  params: Promise.resolve({stage}),
  searchParams: Promise.resolve({mode: "shopify-media-trial", ...extra}),
 });
}

it("opens the fixed media target on the private waiting page with ordinary listing disabled", async () => {
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", mediaTrialOrigin);
 vi.stubEnv("LISTINGKIT_SHOPIFY_MEDIA_TRIAL_TARGET", JSON.stringify(mediaTrialTarget));
 vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED", "false");
 vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED", "false");
 render(await openMediaTrial());
 expect(fixture.supply.mock.lastCall?.[0]).toMatchObject({shopifyMediaTrial: mediaTrialTarget});
 expect(fixture.preparations).not.toHaveBeenCalled();
});

it("rejects unconfigured, invalid and browser-selected trial targets", async () => {
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", mediaTrialOrigin);
 vi.stubEnv("LISTINGKIT_SHOPIFY_MEDIA_TRIAL_TARGET", undefined);
 await expect(openMediaTrial()).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
 for (const config of ["{", JSON.stringify({...mediaTrialTarget, product: "https://dev-shop.myshopify.com/admin/products/10427342880930"})]) {
  vi.stubEnv("LISTINGKIT_SHOPIFY_MEDIA_TRIAL_TARGET", config);
  await expect(openMediaTrial()).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
 }
 vi.stubEnv("LISTINGKIT_SHOPIFY_MEDIA_TRIAL_TARGET", JSON.stringify(mediaTrialTarget));
 await expect(openMediaTrial("uploaded")).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
 await expect(openMediaTrial("waiting", {product: "10419372589218"})).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
 await expect(openMediaTrial("waiting", {mode: ["shopify-media-trial"]})).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "https://localhost:36524");
 await expect(openMediaTrial()).rejects.toThrow("NEXT_HTTP_ERROR_FALLBACK;404");
 expect(fixture.supply).not.toHaveBeenCalled();
});
it("opens native waiting and missing entries with drafts alone, keeping platform execution closed",async()=>{
 vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED","true");vi.stubEnv("LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED","true");vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED","false");vi.stubEnv("LISTINGKIT_ACQUISITION_PLANS_ENABLED","false");
 const preparation="550e8400-e29b-41d4-a716-446655440000",source="550e8400-e29b-41d4-a716-446655440001";
 render(await Stage({params:Promise.resolve({stage:"missing"}),searchParams:Promise.resolve({preparation,source})}));
 expect(fixture.completion.mock.lastCall?.[0]).toMatchObject({initialPreparation:preparation,initialSource:source});expect(fixture.supply).not.toHaveBeenCalled();cleanup();
 render(await Stage({params:Promise.resolve({stage:"waiting"}),searchParams:Promise.resolve({preparation})}));expect(fixture.preparations.mock.lastCall?.[0]).toMatchObject({completionAvailable:true});cleanup();
 render(await Stage({params:Promise.resolve({stage:"ready"}),searchParams:Promise.resolve({})}));expect(screen.getByText("当前阶段暂未开放")).toBeVisible();cleanup();
});

it("opens an exact saved report record without a current store or head", async () => {
 vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED","true");
 vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED","true");
 const record="550e8400-e29b-41d4-a716-446655440000";
 render(await Stage({params:Promise.resolve({stage:"ready"}),searchParams:Promise.resolve({record})}));
 expect(fixture.supply.mock.lastCall?.[0]).toMatchObject({initialRecord:record,initialStage:"ready",reportSourcesAvailable:false});
});

it("opens unbound drafts from the missing stage even when full listing is enabled", async () => {
 vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED","true");
 vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED","true");
 vi.stubEnv("LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED","true");
 const preparation="550e8400-e29b-41d4-a716-446655440000";
 render(await Stage({params:Promise.resolve({stage:"missing"}),searchParams:Promise.resolve({preparation})}));
 expect(fixture.completion.mock.lastCall?.[0]).toMatchObject({initialPreparation:preparation,fullAvailable:true});
 expect(fixture.supply).not.toHaveBeenCalled();
});

it("keeps the requested saved operation on full-chain stage links", async () => {
 vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED", "true");
 vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED", "true");
 const preparation="550e8400-e29b-41d4-a716-446655440000",store="550e8400-e29b-41d4-a716-446655440001",operation="550e8400-e29b-41d4-a716-446655440002";
 for(const stage of ["waiting","missing","review","uploaded","ready"]){
  render(await Stage({params:Promise.resolve({stage}),searchParams:Promise.resolve({preparation,store,operation, ...stage==="missing"?{mode:"platform"}:{}})}));
  expect(fixture.supply.mock.lastCall?.[0]).toMatchObject({initialStage:stage,initialPreparation:preparation,initialStore:store,initialOperation:operation});
  cleanup();
 }
});
