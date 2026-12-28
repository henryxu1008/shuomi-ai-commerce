import { z } from "zod";
import { aiStoreChoice } from "@/lib/contracts/ai-workbench";

const id = z.uuid();
export const style = z.enum(["concise", "plain"]);
const ref = z.strictObject({
  revision: z.number().int().positive(),
  proof: z.string().regex(/^[a-f0-9]{64}$/),
});
const active = z.strictObject({
  revision: z.number().int().positive(),
  ref, style, sourceId: id, savedAt: z.iso.datetime({ offset: true }),
}).refine(row => row.revision === row.ref.revision);
const empty = z.strictObject({
  revision: z.number().int().nonnegative(),
  needsReset: z.literal(true).optional(),
});
export const setting = z.union([active, empty]);
export const labels = {
  WAITING_CONFIRMATION: "待审核", PAUSED: "已中断", ERROR: "未完成",
  UNKNOWN: "结果待确认", RUNNING: "处理中", COMPLETED: "已完成",
} as const;
export const receipt = z.strictObject({
  taskId: id, conversationId: id, messageId: id, runId: z.string().min(1).max(128).optional(),
  reviewId: z.string().min(1).max(128).optional(),
  state: z.enum(["WAITING_CONFIRMATION", "PAUSED", "ERROR", "UNKNOWN", "RUNNING", "COMPLETED"]),
  createdAt: z.iso.datetime({ offset: true }),
});
export const page = z.strictObject({ items: z.array(receipt).max(12) });
export const store = aiStoreChoice.refine(c => c.kind === "store");
export const query = z.discriminatedUnion("op", [
  z.strictObject({ op: z.literal("create"), key: id }),
  z.strictObject({ op: z.literal("scope"), which: z.enum(["north", "south"]) }),
  z.strictObject({ op: z.literal("read"), chat: id, store }),
  z.strictObject({ op: z.literal("change"), chat: id, store, key: id, style: style.nullable(),
    confirmed: z.literal(true), revision: z.number().int().nonnegative() }),
  z.strictObject({ op: z.literal("tasks"), chat: id, store, task: id.optional() }),
  z.strictObject({ op: z.literal("prepare"), chat: id, store, key: id, content: z.string().trim().min(1).max(500),
    preference: ref.optional() }),
]);
export const chatView = z.strictObject({ id });
export const updated = z.strictObject({ revision: z.number().int().positive() });
export const prepared = z.strictObject({ id, authorized: z.literal(true) });
export type Setting = z.infer<typeof setting>;
export type Receipt = z.infer<typeof receipt>;
export type Choice = z.infer<typeof store>;
export type Style = z.infer<typeof style>;
export type Query = z.infer<typeof query>;
