import { z } from "zod";
import {
  collectionID,
  collectionDetailSchema,
  collectionSourceKindSchema,
} from "./product-collection";
import { configVersion } from "./agent-configuration";
import {
  executionModeSchema,
  modeRevisionSchema,
  modeSnapshotRefSchema,
} from "./execution-mode";
import { materialsStartSchema } from "./listing-materials";
const materialsConfigurationRefSchema =
  materialsStartSchema.shape.configurationSnapshotRef;
const text = (max: number) =>
  z
    .string()
    .refine(
      (v) => new TextEncoder().encode(v).length <= max && !v.includes("\0"),
    );
const count = z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER);
const ref = z.strictObject({
  ItemID: collectionID,
  ItemRevision: configVersion,
  ProductKey: text(128).min(1),
  CatalogVersion: configVersion,
  PublicationID: text(128).min(1),
});
const product = collectionDetailSchema.shape.product.shape;
const pair = z.tuple([text(512), text(512)]);
export const selectionFactValueSchema = z
  .union([
    text(512),
    z.number().finite(),
    z.boolean(),
    z.array(text(512)),
    z.array(pair),
    z.strictObject({ Name: text(512), Value: text(512) }),
    z.strictObject({
      amount: z.number().finite().nonnegative(),
      currency: text(16).min(1),
    }),
    z.strictObject({
      needs_review: z.boolean(),
      reasons: z.array(text(512)).optional(),
    }),
    product.specifications.unwrap(),
    product.warnings.unwrap(),
  ])
  .refine((v) => new TextEncoder().encode(JSON.stringify(v)).length <= 512);
export const selectionInspectionSchema = z
  .strictObject({
    products: z
      .array(
        z.strictObject({
          ref,
          sourceKind: collectionSourceKindSchema,
          facts: z
            .array(
              z.strictObject({
                id: z.string().regex(/^fact:[0-9a-f]{64}$/),
                path: text(128).min(1),
                value: selectionFactValueSchema,
              }),
            )
            .max(32),
          missing: z.array(text(128)).max(32),
        }),
      )
      .min(2)
      .max(5),
  })
  .superRefine((v, ctx) => {
    const ids = new Set<string>(),
      products = new Set<string>();
    for (const p of v.products) {
      if (ids.has(p.ref.ItemID) || products.has(p.ref.ProductKey))
        ctx.addIssue({ code: "custom", message: "候选商品不可重复" });
      ids.add(p.ref.ItemID);
      products.add(p.ref.ProductKey);
    }
    if (new TextEncoder().encode(JSON.stringify(v)).length > 32768)
      ctx.addIssue({ code: "custom", message: "对比事实超过读取限制" });
  });
const selectionChoiceSchema = z.strictObject({
  itemId: collectionID,
  expectedRevision: configVersion,
  originalPublicationId: text(128).min(1),
  originalVersion: configVersion,
});
export const selectionInputSchema = z
  .strictObject({
    contextId: collectionID,
    candidates: z.array(selectionChoiceSchema).min(2).max(5),
  })
  .refine(
    (v) =>
      new Set(v.candidates.map((c) => c.itemId)).size === v.candidates.length,
  );
export const selectionPrepareSchema = selectionInputSchema.safeExtend({
  requestKey: collectionID,
  expectedModeRevision: modeRevisionSchema,
  goalSummary: text(512).min(1).refine((v) => v.trim() === v),
});
const preparedBase = z.strictObject({
  contextId: collectionID,
  requestKey: collectionID,
  configurationSnapshotRef: materialsConfigurationRefSchema,
  modeSnapshotRef: modeSnapshotRefSchema,
  modeRevision: modeRevisionSchema,
  maximumTokens: count,
});
export const decisionPreparedSchema=z.discriminatedUnion("billingMode",[
 preparedBase.extend({billingMode:z.literal("usage_only")}),
 preparedBase.extend({billingMode:z.literal("platform_points"),
 maximumCostMicros: count,
  maximumCallCostMicros: count,
  referencePriceVersion: text(128).optional(),
  currency: text(16).min(1),
 }),
]);
export const selectionPreparedSchema = decisionPreparedSchema.options[0].extend({input:selectionPrepareSchema}).or(decisionPreparedSchema.options[1].extend({input:selectionPrepareSchema})).refine(p => p.input.requestKey===p.requestKey && p.input.contextId===p.contextId && p.modeRevision===p.input.expectedModeRevision);
const start = z.strictObject({
  configurationSnapshotRef: materialsConfigurationRefSchema,
});
const resume = start.extend({
  revision: configVersion,
  feedback: text(512).refine((v) => v.trim() === v),
});
const proposal = z.strictObject({
  overview: text(512).min(1),
  recommendedItemId: collectionID.optional(),
  assessments: z
    .array(
      z.strictObject({
        itemId: collectionID,
        advice: text(512).min(1),
        evidenceIds: z
          .array(z.string().regex(/^fact:[0-9a-f]{64}$/))
          .min(1)
          .max(6),
      }),
    )
    .min(1)
    .max(5),
});
export const selectionRunBaseSchema = z
  .strictObject({
    runId: collectionID,
    contextId: collectionID,
    requestKey: collectionID,
    phase: z.enum([
      "running",
      "interrupted",
      "human_review_required",
      "stopped",
    ]),
    canResume: z.boolean().optional(),
    revision: configVersion,
    stopReason: text(128).optional(),
    configurationSnapshotRef: materialsConfigurationRefSchema,
    modeSnapshotRef: modeSnapshotRefSchema,
    executionMode: executionModeSchema,
    modeRevision: modeRevisionSchema,
    goalSummary: text(512),
    inspection: selectionInspectionSchema.optional(),
    proposal: proposal.optional(),
    validated: z.boolean(),
    unresolved: z.array(text(8192)).max(4096),
  });
export function withDecisionUsage<S extends z.ZodRawShape>(shape:S) {
 const owned={...shape,billingMode:z.literal("usage_only")};
 return z.union([
  z.strictObject({...owned,tokens:count.optional(),usageStatus:z.literal("pending")}),
  z.strictObject({...owned,tokens:z.never().optional(),usageStatus:z.literal("not_sent")}),
  z.strictObject({...owned,tokens:count,usageStatus:z.literal("observed")}),
  z.strictObject({...shape,billingMode:z.literal("platform_points"),tokens:count,costMicros:count,currency:text(16).min(1),usageStatus:z.enum(["observed","unknown_reserved"]),referencePriceVersion:text(128).optional()}),
 ]);
}
export const selectionRunSchema = withDecisionUsage(selectionRunBaseSchema.shape)
  .superRefine((r, ctx) => {
    if (!r.validated) {
      if (r.proposal)
        ctx.addIssue({ code: "custom", message: "未通过检查不能标记为建议" });
      return;
    }
    if (
      r.phase !== "human_review_required" ||
      r.stopReason ||
      !r.proposal ||
      !r.inspection
    ) {
      ctx.addIssue({ code: "custom", message: "建议必须来自完整有效运行" });
      return;
    }
    const rows = new Map(r.inspection.products.map((p) => [p.ref.ItemID, p]));
    if (r.proposal.recommendedItemId && !rows.has(r.proposal.recommendedItemId))
      ctx.addIssue({ code: "custom", message: "推荐商品不在候选范围" });
    const seen = new Set<string>();
    for (const a of r.proposal.assessments) {
      const row = rows.get(a.itemId);
      if (
        !row ||
        seen.has(a.itemId) ||
        a.evidenceIds.some((id) => !row.facts.some((f) => f.id === id)) ||
        new Set(a.evidenceIds).size !== a.evidenceIds.length
      )
        ctx.addIssue({ code: "custom", message: "建议引用与实际候选不符" });
      seen.add(a.itemId);
    }
  });
const adviceIdentity={runId:collectionID,contextId:collectionID,requestKey:collectionID,revision:configVersion};
const notBlank=(n:number)=>text(n).refine(s=>s.trim().length>0);
// A qualifier describes the cited value's source, not an additional model citation.
const listingEvidence=z.strictObject({
  path:notBlank(128),value:text(512),qualifier:z.literal("source_uncertain").optional(),
}).refine(e=>!e.qualifier||/^(?:attributes\.\d+|variants\.\d+\.(?:sku|price|stock|attributes))$/.test(e.path));
const recommendedProduct=z.strictObject({
  itemId:collectionID,title:notBlank(512),advice:notBlank(512),
  evidence:z.array(listingEvidence).min(1).max(6),
});
export const listingAdviceSchema=z.discriminatedUnion("status",[
  z.strictObject({...adviceIdentity,status:z.literal("selectable"),overview:notBlank(512),recommendation:recommendedProduct}),
  z.strictObject({...adviceIdentity,status:z.literal("historical"),overview:notBlank(512),recommendation:recommendedProduct.optional()}),
  z.strictObject({...adviceIdentity,status:z.literal("no_advice")}),
]);
export type ListingAdvice=z.infer<typeof listingAdviceSchema>;

export const selectionRecentSchema = z.strictObject({
  items: z
    .array(
      z.strictObject({
        runId: collectionID,
        contextKind: z.literal("product-selection-v1"),
        operationId: collectionID,
        requestKey: collectionID,
        productKey: z.literal(""),
        targetPlatform: z.literal("product"),
        phase: z.enum([
          "running",
          "interrupted",
          "human_review_required",
          "stopped",
        ]),
        revision: configVersion,
        startedAt: z.string().datetime({ offset: true }),
      }),
    )
    .max(20),
  nextCursor: z.string().max(180),
});
export const selectionIntentSchema = z.discriminatedUnion("kind", [
  z
    .strictObject({
      kind: z.literal("prepare"),
      key: collectionID,
      body: selectionPrepareSchema,
    })
    .refine((v) => v.key === v.body.requestKey),
  z.strictObject({
    kind: z.literal("start"),
    key: collectionID,
    contextId: collectionID,
    body: start,
  }),
  z.strictObject({
    kind: z.literal("resume"),
    key: collectionID,
    contextId: collectionID,
    body: resume,
  }),
]);
export function matchesSelectionInput(a:z.infer<typeof selectionPrepareSchema>,b:z.infer<typeof selectionPrepareSchema>){
 return a.requestKey===b.requestKey&&a.contextId===b.contextId&&a.expectedModeRevision===b.expectedModeRevision&&a.goalSummary===b.goalSummary&&a.candidates.length===b.candidates.length&&a.candidates.every(x=>b.candidates.some(y=>x.itemId===y.itemId&&x.expectedRevision===y.expectedRevision&&x.originalPublicationId===y.originalPublicationId&&x.originalVersion===y.originalVersion));
}
export const selectionPointerSchema = z.object({input:selectionPrepareSchema});
export const selectionSavedPreparationSchema = z
  .strictObject({
    input: selectionPrepareSchema,
    prepared: selectionPreparedSchema,
  })
  .refine(
    (v) =>
      matchesSelectionInput(v.input,v.prepared.input),
  );
export type SelectionIntent = z.infer<typeof selectionIntentSchema>;
export type SelectionInspection = z.infer<typeof selectionInspectionSchema>;
export type SelectionPreparation = z.infer<
  typeof selectionSavedPreparationSchema
>;
export function selectionEndpoint(
  url: URL,
  method: string,
): { path: string; input?: z.ZodType; output: z.ZodType } | null {
  if (
    url.search ||
    url.hash ||
    !url.pathname.startsWith("/api/workbench/product-selection/")
  )
    return null;
  const p = url.pathname
    .slice("/api/workbench/product-selection/".length)
    .split("/");
  if (p.length === 1 && method === "POST")
    return p[0] === "inspect"
      ? {
          path: p.join("/"),
          input: selectionInputSchema,
          output: selectionInspectionSchema,
        }
      : p[0] === "prepare"
        ? {
            path: p.join("/"),
            input: selectionPrepareSchema,
            output: selectionPreparedSchema,
          }
        : null;
  if(p.length===4 && method==="GET" && p[0]==="contexts" && collectionID.safeParse(p[1]).success && p[2]==="preparations" && collectionID.safeParse(p[3]).success)
    return {path:p.join("/"),output:selectionPreparedSchema};
  if (
    p[0] !== "contexts" ||
    !collectionID.safeParse(p[1]).success ||
    p[2] !== "runs"
  )
    return null;
  if (p.length===5 && method==="GET" && collectionID.safeParse(p[3]).success && p[4]==="listing-advice")
    return {path:p.join("/"),output:listingAdviceSchema};
  if (p.length === 3 && method === "POST")
    return { path: p.join("/"), input: start, output: selectionRunSchema };
  if (
    p.length === 4 &&
    method === "GET" &&
    collectionID.safeParse(p[3]).success
  )
    return { path: p.join("/"), output: selectionRunSchema };
  if (
    p.length === 5 &&
    method === "POST" &&
    collectionID.safeParse(p[3]).success &&
    p[4] === "resume"
  )
    return { path: p.join("/"), input: resume, output: selectionRunSchema };
  return null;
}

type DecisionRequest = {key:string; body:z.infer<typeof start>} & ({contextId:string} | {projectId:string});
type DecisionRecord = Pick<z.infer<typeof selectionRunSchema>,
  "contextId" | "requestKey" | "configurationSnapshotRef" | "phase" | "revision" | "usageStatus" | "canResume">;

export function matchesDecisionRequest(
  intent: DecisionRequest,
  run: Pick<DecisionRecord, "contextId" | "requestKey" | "configurationSnapshotRef">,
) {
  const ref = intent.body.configurationSnapshotRef;
  const actual = run.configurationSnapshotRef;
  return run.requestKey === intent.key &&
    run.contextId === ("contextId" in intent ? intent.contextId : intent.projectId) &&
    actual.Kind === ref.Kind && actual.ID === ref.ID && actual.Digest === ref.Digest;
}

type ResumeRequest = DecisionRequest & {kind:"resume"; body:z.infer<typeof resume>};

export function canRetryResume(intent: ResumeRequest, run: DecisionRecord) {
  return matchesDecisionRequest(intent, run) && run.revision === intent.body.revision &&
    run.phase === "interrupted" && run.canResume === true;
}

// Only dismiss the local prompt. An unchanged revision does not acknowledge the POST.
export function canLeaveResumeVerification(
  intent: ResumeRequest,
  run: DecisionRecord,
) {
  return matchesDecisionRequest(intent, run) && run.revision === intent.body.revision &&
    run.phase === "interrupted" && run.canResume === false &&
    (run.usageStatus === "observed" || run.usageStatus === "not_sent");
}

export function ownedDecisionUsage(run:{tokens?:number;usageStatus:"pending"|"not_sent"|"observed"}){
 if(run.usageStatus==="not_sent")return "未向厂商发送请求。";
 const known=run.tokens===undefined?"":"已确认 "+run.tokens+" tokens。";
 return known+(run.usageStatus==="pending"?"仍有用量待核实，请保留原请求。":"");
}

export function analysisStopMessage(reason:string){
 switch(reason){
  case "usage_unknown":return "用量尚未确认，请保留原请求。";
  case "model_outcome_unknown":
  case "execution_outcome_unknown":return "分析结果尚未确认，请查询原记录。";
  case "unauthorized":return "当前权限不足，请核对商品和项目的读取权限。";
  case "invalid_model_output":
  case "repair_limit":return "建议未通过校验，请先查看原始资料。";
  case "cancelled":return "本次分析已取消。";
  case "budget_runtime":return "本次分析超过了运行时限。";
  case "budget_steps":
  case "budget_model_calls":
  case "budget_tokens":
  case "budget_cost":return "本次分析已达到使用上限。";
  default:return "分析未能完成，请核对资料与分析设置。";
 }
}
