import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import Page from "./page";
import Transfer from "./research-transfer/page";
import { consolePrimaryDeploymentCapabilities } from "@/lib/server/console-primary-availability";
import { firstConnectedConsoleEntry } from "@/lib/workbench/console-primary-entry";
import { listingHome } from "@/lib/workbench/listing-navigation";

vi.mock("next/server", () => ({ connection: async () => {} }));
vi.mock("next/navigation", () => ({ notFound: () => { throw new Error("NOT_FOUND"); } }));
vi.mock("@/components/workbench/collections/collection-page", () => ({
  CollectionPage: ({ supplyAvailable, initialBatchId, initialItemId }: { supplyAvailable: boolean; initialBatchId?: string; initialItemId?: string }) =>
    <div><p>{initialBatchId}</p><p>{initialItemId}</p>{supplyAvailable ? <button>转入待上传</button> : null}</div>,
}));

afterEach(() => { cleanup(); vi.unstubAllEnvs(); });

it.each([
  { plans: true, fullChain: false, drafts: false, available: true },
  { plans: false, fullChain: true, drafts: false, available: true },
  { plans: false, fullChain: false, drafts: true, available: true },
  { plans: true, fullChain: true, drafts: true, available: true },
  { plans: false, fullChain: false, drafts: false, available: false },
])("matches navigation, collection and research transfer with plans=$plans, chain=$fullChain, drafts=$drafts", async ({ plans, fullChain, drafts, available }) => {
  vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED", "true");
  vi.stubEnv("LISTINGKIT_ACQUISITION_PLANS_ENABLED", String(plans));
  vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED", String(fullChain));
  vi.stubEnv("LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED", String(drafts));
  const caps = consolePrimaryDeploymentCapabilities();
  expect(firstConnectedConsoleEntry(listingHome, caps)).toBe(available ? listingHome : null);
  expect(caps.supplyChainAvailable).toBe(fullChain);
  expect(caps.supplyCompletionDraftsAvailable).toBe(drafts);
  const handoff = await Transfer({ searchParams: Promise.resolve({handoff:"abc"}) });
  expect(handoff.props).toMatchObject({supplyAvailable: available, researchToken: "abc"});
  const batchId = "550e8400-e29b-41d4-a716-446655440000";
  const item = "550e8400-e29b-41d4-a716-446655440001";
  render(await Page({ searchParams: Promise.resolve({ batchId, item }) }));
  expect(screen.getByText(batchId)).toBeVisible();
  expect(screen.getByText(item)).toBeVisible();
  if (available) expect(screen.getByRole("button", { name: "转入待上传" })).toBeVisible();
  else expect(screen.queryByRole("button", { name: "转入待上传" })).not.toBeInTheDocument();
});

it("keeps the collection page closed when collections are disabled even with preparations enabled", async () => {
  vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED", "false");
  vi.stubEnv("LISTINGKIT_ACQUISITION_PLANS_ENABLED", "true");
  vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED", "true");
  vi.stubEnv("LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED", "true");
  expect(firstConnectedConsoleEntry(listingHome, consolePrimaryDeploymentCapabilities())).toBeNull();
  await expect(Transfer({ searchParams: Promise.resolve({handoff:"abc"}) })).rejects.toThrow("NOT_FOUND");
  await expect(Page({ searchParams: Promise.resolve({}) })).rejects.toThrow("NOT_FOUND");
});
