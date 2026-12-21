import { ImageSetError, imageSetBase, imageSetRequest, type ImageSetScope } from "./product-image-set";
import { readBoundedStrictJSON } from "./strict-json-response";
import {
  deliveryArchiveLimitFor, deliveryDigest, deliveryFileLimit, deliveryPreviewSchema, deliveryReceiptSchema,
  deliveryResponseSpec, deliveryReusePlanSchema, deliveryTaskSchema, deliveryStartReceiptSchema, deliveryTaskStartSchema,
  type DeliveryConfirm, type DeliveryReceipt, type DeliveryReuseRequest, type DeliverySource, type DeliveryTask, type DeliveryTaskStart,
} from "../contracts/image-delivery";
import { isAcquisitionUUID } from "../contracts/product-acquisition";
import type { z } from "zod";

function query(source: DeliverySource) {
  return new URLSearchParams({
    publicationId: source.publicationId, originalVersion: source.originalVersion,
    effectiveVersion: source.effectiveVersion, ...source.applyReceiptId ? { applyReceiptId: source.applyReceiptId } : {},
  }).toString();
}

export async function planReusableDelivery(scope: ImageSetScope, body: DeliveryReuseRequest, signal: AbortSignal) {
  const plan = await imageSetRequest(scope, "delivery-plan", deliveryReusePlanSchema, { body, signal });
  if (plan.requested !== body.count ||
      !plan.slots.every(({ material }) => body.basis === "originals" ? "sourceId" in material : "assetId" in material)) {
    throw new ImageSetError("INVALID_UPSTREAM_RESPONSE", 502);
  }
  return plan;
}

function checkedDeliveryTask(task: DeliveryTask, source: DeliverySource) {
  if (task.source.publicationId !== source.publicationId || task.source.originalVersion !== source.originalVersion ||
      task.source.effectiveVersion !== source.effectiveVersion || task.source.applyReceiptId !== source.applyReceiptId) {
    throw new ImageSetError("CONTEXT_CHANGED", 409);
  }
  return task;
}

export async function startDeliveryTask(scope: ImageSetScope, body: DeliveryTaskStart, signal: AbortSignal) {
  const task = checkedDeliveryTask(await imageSetRequest(scope, "delivery-start", deliveryTaskSchema, { body, signal }), body.source);
  const matchesMaterialBasis = task.plan.slots.every(({ material }) =>
    body.basis === "originals" ? "sourceId" in material : "assetId" in material);
  if (task.plan.requested !== body.count || (!body.consent && Boolean(task.progress)) ||
      (!task.progress && (!matchesMaterialBasis || Boolean(body.consent) && task.plan.slots.length !== body.count))) {
    throw new ImageSetError("INVALID_UPSTREAM_RESPONSE", 502);
  }
  return task;
}

export async function readDeliveryStart(scope: ImageSetScope, body: DeliveryTaskStart, signal: AbortSignal) {
  const receipt = await imageSetRequest(scope, "delivery-start-status", deliveryStartReceiptSchema,
    { query: query(body.source), signal, deliveryActionId: body.taskKey });
  // The fixed trial selector is a precondition on creation. The stored key is authoritative on read.
  const expected = deliveryTaskStartSchema.parse({ ...body, fixedTrial: undefined });
  if (JSON.stringify(receipt.request) !== JSON.stringify(expected)) {
    throw new ImageSetError("CONTEXT_CHANGED", 409);
  }
  return receipt.taskId;
}

export async function readDeliveryTask(scope: ImageSetScope, taskId: string, source: DeliverySource, signal: AbortSignal) {
  return checkedDeliveryTask(await imageSetRequest(scope, "delivery-task", deliveryTaskSchema,
    { query: query(source), signal, deliveryActionId: taskId }), source);
}

export async function advanceDeliveryTask(scope: ImageSetScope, taskId: string, source: DeliverySource, signal: AbortSignal, retryPlanning = false) {
  return checkedDeliveryTask(await imageSetRequest(scope, "delivery-task-advance", deliveryTaskSchema,
    { body: { source, ...(retryPlanning ? { retryPlanning: true } : {}) }, signal, deliveryActionId: taskId }), source);
}

export async function confirmDeliveryTask(scope: ImageSetScope, taskId: string, source: DeliverySource, signal: AbortSignal, previewDigests?: string[], acceptPartial?: boolean) {
  const action = previewDigests ? "delivery-task-review" : "delivery-task-resume";
  return checkedDeliveryTask(await imageSetRequest(scope, action, deliveryTaskSchema,
    { body: { source, ...(previewDigests ? { previewDigests } : {}), ...(acceptPartial ? { acceptPartial: true } : {}) }, signal, deliveryActionId: taskId }), source);
}

export function confirmDelivery(scope: ImageSetScope, body: DeliveryConfirm, signal: AbortSignal) {
  return imageSetRequest(scope, "delivery-confirm", deliveryReceiptSchema, { body, signal, deliveryActionId: body.actionId });
}

export function readDelivery(scope: ImageSetScope, body: Pick<DeliveryConfirm,"source"|"actionId">, signal: AbortSignal) {
  return imageSetRequest(scope, "delivery-status", deliveryReceiptSchema, { query: query(body.source), signal, deliveryActionId: body.actionId });
}

export function closeDelivery(scope: ImageSetScope, body: DeliveryConfirm, signal: AbortSignal) {
  return imageSetRequest(scope, "delivery-close", deliveryReceiptSchema, { body: { source: body.source }, signal, deliveryActionId: body.actionId });
}

export async function previewDeliveryImage(scope: ImageSetScope, body: z.infer<typeof deliveryPreviewSchema>, signal: AbortSignal) {
  const parsed = deliveryPreviewSchema.safeParse(body);
  if (!parsed.success) throw new ImageSetError("IMAGE_DELIVERY_INPUT", 400);
  const { blob, headers, hash } = await deliveryFile(scope, "/delivery/preview", "image/png", deliveryFileLimit, signal, parsed.data);
  const expected = deliveryDigest.safeParse(headers.get("X-Image-Delivery-SHA256"));
  const preview = deliveryDigest.safeParse(headers.get("X-Image-Delivery-Preview"));
  if (!expected.success || hash !== expected.data || !preview.success) throw new ImageSetError("IMAGE_DELIVERY_FILE_UNAVAILABLE", 502);
  return { blob, digest: preview.data };
}

export async function downloadDelivery(scope: ImageSetScope, source: DeliverySource, receipt: DeliveryReceipt, signal: AbortSignal) {
  if (receipt.state !== "ready" || !isAcquisitionUUID(receipt.actionId)) throw new ImageSetError("IMAGE_DELIVERY_PENDING", 409);
  const path = "/delivery/actions/" + receipt.actionId + "/download?" + query(source);
  const { manifest } = receipt;
  const { blob, hash, headers } = await deliveryFile(scope, path, "application/zip", deliveryArchiveLimitFor(manifest.spec), signal);
  if (manifest.spec !== deliveryResponseSpec(headers) || manifest.sha256 !== hash || manifest.bytes !== blob.size) {
    throw new ImageSetError("IMAGE_DELIVERY_FILE_UNAVAILABLE", 502);
  }
  return blob;
}

async function deliveryFile(scope: ImageSetScope, path: string, type: string, max: number, signal: AbortSignal, body?: unknown) {
  if (scope.kind === "acquisition") throw new ImageSetError("INVALID_IMAGE_REQUEST", 400);
  const headers = new Headers({ Accept: type, "X-Expected-User-ID": scope.userId, "X-Expected-Organization-ID": scope.organizationId });
  if (body) headers.set("Content-Type", "application/json");
  const response = await fetch(imageSetBase(scope) + path, {
    method: body ? "POST" : "GET", headers, body: body ? JSON.stringify(body) : undefined,
    credentials: "same-origin", cache: "no-store", redirect: "error", signal,
  });
  if (!response.ok) {
    const parsed = await readBoundedStrictJSON(response, 128 * 1024, signal) as { code?: string; error?: { code?: string } } | null;
    throw new ImageSetError(parsed?.code ?? parsed?.error?.code ?? "IMAGE_DELIVERY_FILE_UNAVAILABLE", response.status);
  }
  // An intermediary may frame the response without Content-Length.
  const declared = response.headers.get("content-length");
  const bytes = declared === null ? undefined : Number(declared);
  if (response.status !== 200 || response.headers.get("content-type") !== type || !response.body ||
      (bytes !== undefined && (!Number.isSafeInteger(bytes) || bytes < 1 || bytes > max))) {
    void response.body?.cancel().catch(() => undefined);
    throw new ImageSetError("IMAGE_DELIVERY_FILE_UNAVAILABLE", 502);
  }
  let size = 0;
  const bounded = response.body.pipeThrough(new TransformStream<Uint8Array, Uint8Array>({
    transform(chunk, controller) {
      size += chunk.byteLength;
      if (size > (bytes ?? max)) throw new ImageSetError("IMAGE_DELIVERY_FILE_UNAVAILABLE", 502);
      controller.enqueue(chunk);
    },
  }), { signal });
  const data = await new Response(bounded).arrayBuffer();
  if (!data.byteLength || (bytes !== undefined && data.byteLength !== bytes)) {
    throw new ImageSetError("IMAGE_DELIVERY_FILE_UNAVAILABLE", 502);
  }
  const digest = await crypto.subtle.digest("SHA-256", data);
  const hash = Array.from(new Uint8Array(digest), (part) => part.toString(16).padStart(2, "0")).join("");
  signal.throwIfAborted();
  return { blob: new Blob([data], { type }), hash, headers: response.headers };
}
