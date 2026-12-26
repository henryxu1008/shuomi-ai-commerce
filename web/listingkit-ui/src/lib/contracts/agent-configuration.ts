import { artworkParametersSchema } from "./artwork-parameters";
import { z } from "zod";
import {skillRefSchema} from "./skill";
import { knowledgeId } from "../api/knowledge";
import { contentParametersSchema } from "./content-selection";
export const configVersion = z
  .string()
  .max(19)
  .regex(/^[1-9][0-9]*$/)
  .refine(
    (v) =>
      /^[1-9][0-9]{0,18}$/.test(v) &&
      BigInt(v) <= BigInt("9223372036854775807"),
  );
export const templateRefSchema = z.strictObject({
  templateId: knowledgeId,
  revision: configVersion,
});
export const registeredAgentIdSchema = z.enum(["product.title.agent","product.image.agent","product.content.agent","listing.materials.agent","pod.design.agent","product.research.agent","product.selection.agent","shop.operations-diagnosis.agent","product.own.intake.agent"]);
const agentId = registeredAgentIdSchema,
  timestamp = z.string().datetime({ offset: true }),
  platform = z.enum(["shein", "temu", "amazon"]);
export const templateInputSchema = z.strictObject({
  name: z
    .string()
    .trim()
    .min(1)
    .max(120)
    .refine(
      (v) =>
        new TextEncoder().encode(v).length <= 512 &&
        !/[\u0000-\u001f\u007f]/.test(v),
    ),
  targetPlatform: platform,
  defaultKnowledgeBaseId: knowledgeId.nullable().optional(),
});
export const contentTemplateInputSchema = templateInputSchema.extend({
  targetPlatform: z.enum(["product", "shein", "temu", "amazon"]),
  content: contentParametersSchema,
});
export const materialsTemplateInputSchema=templateInputSchema.omit({defaultKnowledgeBaseId:true}).extend({targetPlatform:z.literal("shein")});
export const configReceiptSchema = z.strictObject({
  commandId: knowledgeId,
  operation: z.enum([
    "enable",
    "disable",
    "default",
    "create-template",
    "update-template",
    "archive-template",
  ]),
  agentId,
  templateId: knowledgeId.optional(),
  beforeRevision: configVersion.optional(),
  revision: configVersion,
  version: configVersion.optional(),
  noop: z.boolean(),
  committedAt: timestamp,
});
export const templateReceiptLookupSchema = z.strictObject({
  requestKey: knowledgeId,
  receipt: configReceiptSchema.nullable(),
});
export const titleTemplateSchema = z.strictObject({
  templateId: knowledgeId,
  agentId:z.literal("product.title.agent"),
  lifecycle: z.enum(["ACTIVE", "ARCHIVED"]),
  revision: configVersion,
  version: configVersion,
  schemaVersion: z.literal("title-config-v1"),
  name: z.string().min(1).max(512),
  targetPlatform: platform,
  defaultKnowledgeBaseId: knowledgeId.optional(),
  knowledgeAvailability: z.enum(["AVAILABLE", "UNAVAILABLE"]).optional(),
  createdAt: timestamp,
});
export const contentTemplateSchema = titleTemplateSchema.extend({
  agentId: z.literal("product.content.agent"),
  schemaVersion: z.literal("content-config-v1"),
  targetPlatform: z.enum(["product", "shein", "temu", "amazon"]),
  content: contentParametersSchema,
});
export const materialsTemplateSchema=titleTemplateSchema.extend({agentId:z.literal("listing.materials.agent"),schemaVersion:z.literal("listing-materials-config-v1"),targetPlatform:z.literal("shein"),defaultKnowledgeBaseId:z.never().optional(),knowledgeAvailability:z.never().optional()});
export const artworkTemplateInputSchema=templateInputSchema.omit({defaultKnowledgeBaseId:true}).extend({targetPlatform:z.literal("sds"),artwork:artworkParametersSchema});
export const artworkTemplateSchema=titleTemplateSchema.extend({agentId:z.literal("pod.design.agent"),schemaVersion:z.literal("pod-artwork-config-v1"),targetPlatform:z.literal("sds"),artwork:artworkParametersSchema,defaultKnowledgeBaseId:z.never().optional(),knowledgeAvailability:z.never().optional()});
export const artworkTemplatesPageSchema=z.strictObject({items:z.array(artworkTemplateSchema).max(100),nextCursor:z.string().max(180)});
export const templateSchema = z.discriminatedUnion("agentId", [titleTemplateSchema, contentTemplateSchema,materialsTemplateSchema,artworkTemplateSchema]);
const configuration = z.strictObject({
  agentId,
  activation: z.enum(["NOT_ENABLED", "ENABLED", "DISABLED"]),
  revision: z.union([configVersion, z.literal("")]),
  activationEpoch: z.union([configVersion, z.literal("")]),
  defaultTemplate: templateRefSchema.nullable(),
  updatedAt: timestamp,
});
export const catalogEntrySchema = z.strictObject({
  agent: configuration,
  name: z.string().min(1).max(512),
  description: z.string().max(2048),
  definitionVersion: z.string().max(128),
	parameterSchema: z.enum(["title-config-v1","image-config-v1","content-config-v1","listing-materials-config-v1","pod-artwork-config-v1","market-research-config-v1","product-selection-config-v1","shop-operations-diagnosis-config-v1","own-product-intake-candidate-v3"]),
  canConfigure: z.boolean(),
  canUse: z.boolean(),
  canReadRuns: z.boolean(),
  capabilities: z
    .array(
      z.strictObject({
        id: z.enum([
          "text.generate",
          "product.source-evidence",
          "listing.materials.inspect",
          "product.research.inspect","product.selection.inspect",
 "shop.operations-diagnosis.inspect",
          "knowledge.context",
          "image.generate",
          "platform.write",
        ]),
        support: z.enum(["REQUIRED", "OPTIONAL", "NOT_SUPPORTED"]),
        readiness: z.enum([
          "AVAILABLE",
          "NEEDS_CONFIGURATION",
          "REQUIRES_AUTHORIZATION",
          "UNAVAILABLE",
        ]),
        reason: z.string().max(2048),
        observedAt: timestamp,
      }),
    )
    .max(5),
}).refine(entry=>({"product.title.agent":"title-config-v1","product.image.agent":"image-config-v1","product.content.agent":"content-config-v1","listing.materials.agent":"listing-materials-config-v1","pod.design.agent":"pod-artwork-config-v1","product.research.agent":"market-research-config-v1","product.selection.agent":"product-selection-config-v1","shop.operations-diagnosis.agent":"shop-operations-diagnosis-config-v1","product.own.intake.agent":"own-product-intake-candidate-v3"})[entry.agent.agentId]===entry.parameterSchema,{message:"智能体与参数类型不一致"});
const page = <T extends z.ZodType>(schema: T, max = 100) =>
  z.strictObject({
    items: z.array(schema).max(max),
    nextCursor: z.string().max(180),
  });
export const catalogPageSchema = page(catalogEntrySchema);
export const templatesPageSchema = page(templateSchema);
export const titleTemplatesPageSchema = page(titleTemplateSchema);
export const contentTemplatesPageSchema = page(contentTemplateSchema);
export const materialsTemplatesPageSchema=page(materialsTemplateSchema);
export const recentRunsSchema = page(
  z.strictObject({
    runId: knowledgeId,
    operationId: knowledgeId,
    contextKind:z.string().min(1).max(128),
    requestKey: knowledgeId,
    productKey: z.string().min(1).max(128),
    targetPlatform: z.enum(["product", "shein", "temu", "amazon"]),
    phase: z.enum([
      "running",
      "interrupted",
      "human_review_required",
      "stopped",
    ]),
    revision: configVersion,
    startedAt: timestamp,
    skillVersionRef:skillRefSchema.optional(),
  }),
  20,
);
export type CatalogEntry = z.infer<typeof catalogEntrySchema>;
export type AgentTemplate = z.infer<typeof templateSchema>;
export type TemplateRef = z.infer<typeof templateRefSchema>;
