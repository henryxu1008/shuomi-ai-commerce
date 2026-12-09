import {z} from "zod";
import {collectionID} from "./product-collection";
import {shopifyChannelConfirmation, shopifyChannelResult} from "./shopify-channel";
import {publicationSchema, shopifyTargetInputSchema, transferInputSchema} from "./supply-chain";
import {uploadPlanContinueIntentSchema, uploadPlanInputSchema} from "./upload-plan";

export const messageListingStage = z.enum(["transfer", "target", "plan", "draft", "publish"]);
export type MessageListingStage = z.infer<typeof messageListingStage>;

export const messageListingBind = z.strictObject({
  itemId: collectionID, storeId: collectionID,
  sourceId: collectionID.optional(), draftReceiptId: collectionID.optional(),
  taskId: collectionID.optional(), proposalId: collectionID.optional(),
}).refine(value =>
  Boolean(value.taskId) === Boolean(value.proposalId) &&
    (!value.draftReceiptId || Boolean(value.sourceId) && !value.taskId));

export const messageListingActions = {
  transfer: transferInputSchema.extend({itemIds: z.tuple([collectionID])}),
  target: shopifyTargetInputSchema,
  plan: uploadPlanInputSchema.safeExtend({sourceIds: z.tuple([collectionID]), publicationMode: z.literal("platform_draft")}),
  draft: uploadPlanContinueIntentSchema.extend({sourceIds: z.tuple([collectionID])}),
  publish: shopifyChannelConfirmation,
} as const;

export const messageListingView = z.discriminatedUnion("bound", [
  z.strictObject({bound: z.literal(false)}),
  z.strictObject({
    bound: z.literal(true), stale: z.boolean().optional(), itemId: collectionID, storeId: collectionID, storeName: z.string().max(512).optional(),
    preparationId: collectionID.optional(), sourceId: collectionID.optional(), targetId: collectionID.optional(), planId: collectionID.optional(),
    draftCanContinue: z.boolean().optional(),
    stages: z.array(messageListingStage).max(5).optional(),
    draft: publicationSchema.optional(), channel: shopifyChannelResult.optional(),
  }),
]);
