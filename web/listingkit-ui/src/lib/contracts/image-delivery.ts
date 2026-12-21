import { z } from "zod";
import { isAcquisitionUUID } from "./product-acquisition";
import { catalogVersionSchema } from "./supply-chain";

export const deliveryFileLimit = 3 * 1024 * 1024;
export const deliveryTemplateSpec = "product-image-square-png-v1";
export const deliveryBatchSpec = "product-image-square-png-batch-v2";
export const deliveryBatchMaxFiles = 12;
export const deliverySpecHeader = "X-Image-Delivery-Spec";
const deliverySpecSchema = z.enum([deliveryTemplateSpec, deliveryBatchSpec]);
type DeliverySpec = z.infer<typeof deliverySpecSchema>;

export function deliveryArchiveLimitFor(spec: DeliverySpec) {
  const files = spec === deliveryBatchSpec ? deliveryBatchMaxFiles : 3;
  return deliveryFileLimit * files + 64 * 1024;
}

export function deliveryResponseSpec(headers: Headers) {
  const parsed = deliverySpecSchema.safeParse(headers.get(deliverySpecHeader) ?? deliveryTemplateSpec);
  return parsed.success ? parsed.data : undefined;
}

export const deliveryDigest = z.string().regex(/^[a-f0-9]{64}$/);
const uuid = z.string().refine(isAcquisitionUUID);
const reference = z.string().min(1).max(192);

export const deliveryAvailabilitySchema = z.strictObject({
  spec: z.literal(deliveryTemplateSpec),
  batchSpec: z.literal(deliveryBatchSpec).optional(),
  width: z.literal(1024),
  height: z.literal(1024),
  maxBytes: z.literal(deliveryFileLimit),
  writeEnabled: z.boolean(),
  taskSupported: z.literal(true).optional(),
  taskStartSupported: z.literal(true).optional(),
  autonomousSupported: z.boolean().optional(),
  singleFillSupported: z.literal(true).optional(),
  fixedTrialTaskKey: uuid.optional(),
  fixedTrialGoal: z.boolean().optional(),
  existingFillTrial: z.literal(true).optional(),
  planningContinuationTrial: z.literal(true).optional(),
  autonomousMaxImages: z.number().int().min(1).max(deliveryBatchMaxFiles).optional(),
  managedOriginals: z.array(z.strictObject({
    id: reference, displayUrl: z.string().max(4096).url().refine((value) => value.startsWith("https:")),
    width: z.number().int().nonnegative(), height: z.number().int().nonnegative(),
  })).max(4096).optional(),
  approved: z.array(z.strictObject({ approvalActionId: reference, assetId: reference,
    displayUrl: z.string().max(4096).url().refine((value) => /^https?:/.test(value)),
    width: z.number().int().nonnegative(), height: z.number().int().nonnegative(),
  })).max(40),
});

export const deliverySourceSchema = z.strictObject({
  publicationId: z.string().min(1).max(128),
  originalVersion: catalogVersionSchema,
  effectiveVersion: catalogVersionSchema,
  applyReceiptId: uuid.optional(),
});

const deliveryMaterialSchema = z.union([
  z.strictObject({ sourceId: reference }),
  z.strictObject({ approvalActionId: reference, assetId: reference }),
  z.strictObject({ existingTaskId: uuid }),
  z.strictObject({ candidate: z.strictObject({
    kind: z.literal("generated"), run_id: uuid, plan_revision: z.number().int().positive(),
    slot_id: reference, attempt: z.number().int().positive(), asset_id: reference, result_digest: deliveryDigest,
    presentation: z.strictObject({ group: z.literal(""), order: z.literal(0) }).optional(),
  }) }),
]);

const deliverySlotSchema = z.strictObject({
  material: deliveryMaterialSchema,
  edit: z.discriminatedUnion("operation", [
    z.strictObject({ operation: z.literal("direct") }),
    z.strictObject({ operation: z.literal("pad") }),
    z.strictObject({ operation: z.literal("crop"), x: z.number().int().min(0).max(4096), y: z.number().int().min(0).max(4096), side: z.number().int().min(1024).max(4096) }),
  ]),
});

const reuseCount = z.number().int().min(1).max(deliveryBatchMaxFiles);
export const deliveryReuseRequestSchema = z.strictObject({
  source: deliverySourceSchema,
  basis: z.enum(["originals", "approved"]),
  count: reuseCount,
});
const deliveryReusePlanFields = {
  requested: reuseCount,
  slots: z.array(deliverySlotSchema).max(deliveryBatchMaxFiles),
};
const validReusePlan = ({ requested, slots }: { requested: number; slots: DeliverySlot[] }) =>
  slots.length <= requested && slots.every(({ material, edit }) => !("candidate" in material) && !("existingTaskId" in material) && edit.operation === "pad");
export const deliveryReusePlanSchema = z.strictObject({
  contextId: uuid,
  ...deliveryReusePlanFields,
}).refine(validReusePlan);
export const deliveryTaskStartSchema = deliveryReuseRequestSchema.extend({
  taskKey: uuid,
  existingFillOnly: z.literal(true).optional(),
  fixedTrial: z.literal(true).optional(),
  consent: z.union([
    z.strictObject({ useAvailablePoints: z.literal(true), reusePriorPlanning: z.literal(true).optional(), brief: z.string().max(500).optional(), singleFill: z.literal(true).optional() }),
    z.strictObject({ maximumMicropoints: z.string().regex(/^[1-9][0-9]{0,14}$/), brief: z.string().max(500).optional() }),
  ]).optional(),
}).refine(({ basis, consent }) => !consent || basis === "originals");
export const deliveryStartReceiptSchema = z.strictObject({
  taskId: uuid, contextId: uuid, request: deliveryTaskStartSchema,
});
export type DeliveryTaskStart = z.infer<typeof deliveryTaskStartSchema>;
export const deliveryTaskReviewSchema = z.strictObject({
  source: deliverySourceSchema,
  previewDigests: z.array(deliveryDigest).min(1).max(deliveryBatchMaxFiles),
  acceptPartial: z.literal(true).optional(),
});
export type DeliveryReuseRequest = z.infer<typeof deliveryReuseRequestSchema>;

const deliveryTemplateSelection = z.strictObject({
  source: deliverySourceSchema,
  slots: z.array(deliverySlotSchema).length(3),
});
const deliveryBatchSelection = z.strictObject({
  spec: z.literal(deliveryBatchSpec),
  source: deliverySourceSchema,
  slots: z.array(deliverySlotSchema).min(1).max(deliveryBatchMaxFiles),
});

export const deliveryPreviewSchema = z.union([
  deliveryTemplateSelection.extend({slot: z.number().int().min(0).max(2)}),
  deliveryBatchSelection.extend({
    slot: z.number().int().min(0).max(deliveryBatchMaxFiles - 1),
    existingTaskId: uuid.optional(),
  }),
]).refine((body) => {
  const existing = body.slots.filter(({ material }) => "existingTaskId" in material);
  const taskId = "existingTaskId" in body ? body.existingTaskId : undefined;
  return body.slot < body.slots.length && (taskId
    ? existing.length === 1 && existing.every(({ material, edit }) =>
      "existingTaskId" in material && material.existingTaskId === taskId && edit.operation === "direct")
    : existing.length === 0);
});
export const deliveryConfirmSchema = z.union([
  deliveryTemplateSelection.extend({actionId: uuid, previewDigests: z.array(deliveryDigest).length(3)}),
  deliveryBatchSelection.extend({actionId: uuid, previewDigests: z.array(deliveryDigest).min(1).max(deliveryBatchMaxFiles)}),
]).refine(({slots, previewDigests}) => slots.length === previewDigests.length &&
  slots.every(({ material }) => !("existingTaskId" in material)));

const deliveryFileSchema = z.strictObject({
  inputSha256: deliveryDigest, outputSha256: deliveryDigest, previewDigest: deliveryDigest,
  bytes: z.number().int().positive().max(deliveryFileLimit),
});
const deliveryManifestBase = z.strictObject({
  renderer: z.string().min(1).max(64),
  sha256: deliveryDigest,
});
export const deliveryReceiptSchema = z.strictObject({
  actionId: uuid,
  state: z.enum(["pending", "ready", "quota_rejected", "closing", "closed"]),
  manifest: z.discriminatedUnion("spec", [
    deliveryManifestBase.extend({
      spec: z.literal(deliveryTemplateSpec),
      bytes: z.number().int().positive().max(deliveryArchiveLimitFor(deliveryTemplateSpec)),
      files: z.array(deliveryFileSchema).length(3),
    }),
    deliveryManifestBase.extend({
      spec: z.literal(deliveryBatchSpec),
      bytes: z.number().int().positive().max(deliveryArchiveLimitFor(deliveryBatchSpec)),
      files: z.array(deliveryFileSchema).min(1).max(deliveryBatchMaxFiles),
    }),
  ]),
});

export const deliveryTaskSchema = z.strictObject({
  taskId: uuid,
  contextId: uuid,
  source: deliverySourceSchema,
  plan: z.strictObject(deliveryReusePlanFields),
  progress: z.enum(["planning", "retry_ready", "generating", "attention", "ready", "reviewed"]).optional(),
  needsAttention: z.array(z.string().max(512)).max(14).optional(),
  delivery: deliveryReceiptSchema.optional(),
  reviewRecorded: z.boolean(),
  reviewChanged: z.literal(true).optional(),
}).refine(({ taskId, delivery, reviewRecorded, reviewChanged, progress, plan }) =>
  (progress ? plan.slots.length <= plan.requested && (progress !== "ready" || plan.slots.length === plan.requested) : validReusePlan(plan)) &&
  (!delivery || reviewRecorded && delivery.actionId !== taskId && delivery.manifest.spec === deliveryBatchSpec) &&
  (!reviewChanged || reviewRecorded && !delivery));
export type DeliveryTask = z.infer<typeof deliveryTaskSchema>;

export const deliveryRoutes = ["delivery-plan", "delivery-start", "delivery-start-status", "delivery-task", "delivery-task-advance", "delivery-task-review", "delivery-task-resume", "delivery-preview", "delivery-confirm", "delivery-status", "delivery-download", "delivery-close"] as const;
type DeliveryRoute = (typeof deliveryRoutes)[number];

export function imageDeliveryPath(path: string[], action: DeliveryRoute) {
  const supplying = path[0] === "supply-preparations" && path[1] === "sources";
  const ownProduct = path[0] === "collections" && path[1] === "items";
  if ((!supplying && !ownProduct) || !isAcquisitionUUID(path[2] ?? "") ||
      path[3] !== "images" || path[4] !== "delivery") return null;
  if (action === "delivery-start-status") {
    return path.length === 7 && path[5] === "starts" && isAcquisitionUUID(path[6]) ? path.join("/") : null;
  }
  if (action === "delivery-plan" || action === "delivery-start" || action === "delivery-preview" || action === "delivery-confirm") {
    return path.length === 6 && path[5] === action.slice(9) ? path.join("/") : null;
  }
  if (action === "delivery-task" || action === "delivery-task-advance" || action === "delivery-task-review" || action === "delivery-task-resume") {
    if (path[5] !== "tasks" || !isAcquisitionUUID(path[6] ?? "")) return null;
    return (action === "delivery-task" ? path.length === 7 : path.length === 8 && path[7] === action.slice(14)) ? path.join("/") : null;
  }
  if (path[5] !== "actions" || !isAcquisitionUUID(path[6] ?? "")) return null;
  return (action === "delivery-status" ? path.length === 7 : path.length === 8 && path[7] === action.slice(9)) ? path.join("/") : null;
}

export type DeliveryAvailability = z.infer<typeof deliveryAvailabilitySchema>;
export type DeliverySource = z.infer<typeof deliverySourceSchema>;
export type DeliverySlot = z.infer<typeof deliverySlotSchema>;
export type DeliveryConfirm = z.infer<typeof deliveryConfirmSchema>;
export type DeliveryReceipt = z.infer<typeof deliveryReceiptSchema>;
