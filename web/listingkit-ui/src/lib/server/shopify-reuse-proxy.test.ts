import { afterEach, expect, it, vi } from "vitest";
import { buildWorkbenchUpstreamRequest, buildWorkbenchBrowserResponse } from "./workbench-proxy";

const itemId = "550e8400-e29b-41d4-a716-446655440001";
const receiptId = "550e8400-e29b-41d4-a716-446655440002";
const source = {
  receiptId, status: "DRAFT", observedAt: "2026-12-17T00:00:00Z", version: "3",
  title: "Oak case", description: "Solid oak.", language: "en-US", imageCount: 0, state: "available",
};
const page = { itemId, drafts: [source] };
const preview = {
  itemId, source, market: "walmart-us", language: "en-US", state: "pending_completion",
  content: { productName: source.title, shortDescription: source.description },
};
const path = ["supply-preparations", "collection-items", itemId, "shopify-drafts"];
const target = [...path, receiptId, "walmart-us-preview"];

function request(parts: string[], query = "", headers: Record<string,string> = {}) {
  return buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${parts.join("/")}${query}`, {
    headers: { cookie: "shuomi_effective_organization=org-a", "X-Expected-Organization-ID": "org-a",
      "X-Expected-User-ID": "actor-a", ...headers },
  }), parts, "server-token", "actor-a");
}

afterEach(() => vi.unstubAllEnvs());

it("exposes these reads only in the full private product surface", async () => {
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost");
  vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED", "false");
  expect(await request(path)).toBeInstanceOf(Response);
  vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED", "true");
  vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED", "true");
  for (const parts of [path, target]) {
    const r = await request(parts);
    expect(r).not.toBeInstanceOf(Response);
    if (r instanceof Response) throw new Error("private read not available");
    expect(r.sourceMutation).toBe(false);
    expect(r.expectedStoreId).toBe(parts === target ? `${itemId}:${receiptId}` : itemId);
    const response = await buildWorkbenchBrowserResponse(Response.json(parts === target ? preview : page), r.responseContract, r.expectedStoreId);
    expect(response.status).toBe(200);
    expect(await request(parts, "?memberId=other")).toBeInstanceOf(Response);
    expect(await request(parts, "", { "X-Expected-User-ID": "changed" })).toBeInstanceOf(Response);
    expect(await request(parts, "", { "Content-Encoding": "gzip" })).toBeInstanceOf(Response);
    expect(await request(parts, "", { "Idempotency-Key": itemId })).toBeInstanceOf(Response);
  }
  expect(await request(path, "?after=" + receiptId)).not.toBeInstanceOf(Response);
  expect(await request(path, "?after=" + receiptId + "&after=" + receiptId)).toBeInstanceOf(Response);
  expect(await request(path, "?limit=50")).toBeInstanceOf(Response);
  expect(await request(target, "?after=" + receiptId)).toBeInstanceOf(Response);
  vi.stubEnv("LISTINGKIT_CONTROLLED_LOCAL_DRAFT_ENABLED", "true");
  expect(await request(path)).toBeInstanceOf(Response);
});

it("rejects substituted, unapproved or already localized copy and private fields", async () => {
  const read = (body: unknown) => buildWorkbenchBrowserResponse(Response.json(body), "supply-shopify-history", itemId);
  for (const bad of [{...page,itemId:receiptId},{...page,drafts:[source,source]},
    {...page,drafts:[{...source,status:"ACTIVE"}]},{...page,drafts:[{...source,state:"changed"}]},
    {...page,drafts:[{...source,storeId:receiptId}]},{...page,next:receiptId}]) {
    expect((await read(bad)).status).toBe(502);
  }
  const show = (body: unknown) => buildWorkbenchBrowserResponse(Response.json(body), "supply-walmart-text-preview", `${itemId}:${receiptId}`);
  for (const bad of [{...preview,itemId:receiptId},{...preview,market:"walmart-jp"},
    {...preview,source:{...source,receiptId:itemId}}, {...preview,source:{...source,language:"fr-FR"}},
    {...preview,source:{...source,state:"unconfirmed"}}, {...preview,state:"approved"},
    {...preview,content:{...preview.content,productName:"swapped"}}, {...preview,content:{...preview.content,price:"9.99"}}]) {
    expect((await show(bad)).status).toBe(502);
  }
  const french = {...preview,source:{...source,language:"fr-FR"},state:"pending_localization",content:{productName:"",shortDescription:""}};
  expect((await show(french)).status).toBe(200);
  expect((await show({...french,content:preview.content})).status).toBe(502);
});
