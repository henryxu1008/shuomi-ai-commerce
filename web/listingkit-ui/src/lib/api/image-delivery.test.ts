import { createHash } from "node:crypto";
import { afterEach, expect, it, vi } from "vitest";
import { previewDeliveryImage, startDeliveryTask, readDeliveryStart } from "./image-delivery";
import { deliveryFileLimit, type DeliverySlot } from "../contracts/image-delivery";

const scope = { kind: "supply" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
const slot: DeliverySlot = { material: { sourceId: "original" }, edit: { operation: "pad" } };
const body = { source: { publicationId: "p1", originalVersion: "1", effectiveVersion: "1" }, slots: [slot, slot, slot], slot: 0 };
const png = Uint8Array.of(137, 80, 78, 71);
const digest = "a".repeat(64);
const headers = {
  "Content-Type": "image/png",
  "X-Image-Delivery-SHA256": createHash("sha256").update(png).digest("hex"),
  "X-Image-Delivery-Preview": digest,
};

afterEach(() => vi.unstubAllGlobals());

it("verifies a streamed preview when the browser response has no Content-Length", async () => {
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(png.slice(0, 2));
      controller.enqueue(png.slice(2));
      controller.close();
    },
  });
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(stream, { headers })));
  const preview = await previewDeliveryImage(scope, body, new AbortController().signal);
  expect(preview.digest).toBe(digest);
  expect(new Uint8Array(await preview.blob.arrayBuffer())).toEqual(png);
});

it.each([
  { label: "incorrect declared length", data: png, length: "3" },
  { label: "body larger than the file limit", data: new Uint8Array(deliveryFileLimit + 1) },
  { label: "incorrect SHA-256", data: Uint8Array.of(1, 2, 3) },
])("rejects a preview with $label", async ({ data, length }) => {
  const responseHeaders = new Headers(headers);
  if (length) responseHeaders.set("Content-Length", length);
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(data, { headers: responseHeaders })));
  await expect(previewDeliveryImage(scope, body, new AbortController().signal))
    .rejects.toMatchObject({ code: "IMAGE_DELIVERY_FILE_UNAVAILABLE" });
});

it("accepts a zero-model confirmed originals result from a balance-authorized start", async () => {
  const taskKey = "22222222-2222-4222-8222-222222222222";
  const response = {
    taskId: taskKey, contextId: scope.contextId, source: body.source,
    plan: { requested: 1, slots: [slot] }, reviewRecorded: false,
  };
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify(response), {
    headers: { "Content-Type": "application/json" },
  })));
  await expect(startDeliveryTask(scope, {
    taskKey, source: body.source, basis: "originals", count: 1, consent: { useAvailablePoints: true },
  }, new AbortController().signal)).resolves.toEqual(response);
});

it.each(["supply", "own_product"] as const)("binds the %s start lookup to the entire saved authorization without a POST", async (kind) => {
  const taskKey = "22222222-2222-4222-8222-222222222222", taskId = "33333333-3333-4333-8333-333333333333";
  const request = { taskKey, source: body.source, basis: "originals" as const, count: 2,
    consent: {useAvailablePoints: true as const, brief: "原要求"} };
  const lookup = () => readDeliveryStart({...scope, kind}, request, new AbortController().signal);
  const fetcher = vi.fn().mockImplementation(async () => Response.json({contextId:scope.contextId,taskId,request}));
  vi.stubGlobal("fetch",fetcher);
  expect(await lookup()).toBe(taskId);
  const [url, init] = fetcher.mock.calls[0];
  expect(url).toContain("/delivery/starts/"+taskKey+"?");
  expect(url).not.toContain(encodeURIComponent(request.consent.brief));
  expect(init.method).toBe("GET");
  expect(init.body).toBeUndefined();
  for(const mismatch of [{taskKey: taskId}, {source:{...request.source, publicationId:"other"}}, {count: 3},
    {consent:{useAvailablePoints:true,brief:"另一项"}}]){
    fetcher.mockResolvedValueOnce(Response.json({contextId:scope.contextId,taskId,request:{...request,...mismatch}}));
    await expect(lookup()).rejects.toThrow();
  }
});
