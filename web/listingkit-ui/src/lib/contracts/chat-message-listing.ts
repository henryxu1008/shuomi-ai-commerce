import {z} from "zod";
import {adoptedProductTitleSchema, collectionID, collectionVersion} from "./product-collection";
import {destination,deliveryAddition,shopifyChannelConfirmation, shopifyChannelResult} from "./shopify-channel";
import {publicationSchema, shopifyTargetInputSchema, transferInputSchema} from "./supply-chain";
import {uploadPlanContinueIntentSchema, uploadPlanInputSchema} from "./upload-plan";

export const messageListingStage = z.enum(["transfer", "target", "plan", "draft","delivery_repair", "publish"]);
export type MessageListingStage = z.infer<typeof messageListingStage>;

export const listingGoalSelection = z.strictObject({itemId:collectionID,storeId:collectionID});
export const listingGoalView = z.discriminatedUnion("selected",[
  z.strictObject({selected:z.literal(false)}),
  listingGoalSelection.extend({selected:z.literal(true),itemVersion:z.number().int().positive().max(Number.MAX_SAFE_INTEGER),childMessageIds:z.array(collectionID),
    mainImageApproved:z.boolean(),mainImageState:z.enum(["approved","missing","unverified"])}),
]).refine(value=>!value.selected || value.mainImageApproved===(value.mainImageState==="approved"));

export const messageListingBind = z.strictObject({
  itemId: collectionID, storeId: collectionID,
  goalItemVersion:z.number().int().positive().max(Number.MAX_SAFE_INTEGER).optional(),
  sourceId: collectionID.optional(), draftReceiptId: collectionID.optional(),
  taskId: collectionID.optional(), proposalId: collectionID.optional(),
}).refine(value =>
  (!value.goalItemVersion || !(value.sourceId || value.draftReceiptId || value.taskId || value.proposalId)) &&
  Boolean(value.taskId) === Boolean(value.proposalId) &&
    (!value.draftReceiptId || Boolean(value.sourceId) && !value.taskId));

export const stoppedListingRecheckInput=z.strictObject({planId:collectionID, revision:z.number().int().min(1).max(Number.MAX_SAFE_INTEGER)});
export const recheckedMainConfirmationInput=z.strictObject({digest:z.string().regex(/^[a-f0-9]{64}$/)});

export const messageListingActions = {
  transfer: transferInputSchema.extend({itemIds: z.tuple([collectionID])}),
  target: shopifyTargetInputSchema,
  plan: uploadPlanInputSchema.safeExtend({sourceIds: z.tuple([collectionID]), publicationMode: z.literal("platform_draft")}),
  draft: uploadPlanContinueIntentSchema.extend({sourceIds: z.tuple([collectionID])}),
  delivery_repair:deliveryAddition,
  publish: shopifyChannelConfirmation,
} as const;

const selectedProduct = z.strictObject({
  itemId: collectionID,
  productKey: z.string().min(1).max(128),
  boundVersion: collectionVersion,
  currentVersion: collectionVersion.optional(),
  title: adoptedProductTitleSchema.min(1).optional(),
});

export const messageListingView = z.discriminatedUnion("bound", [
  z.strictObject({bound: z.literal(false)}),
  z.strictObject({
    bound: z.literal(true), stale: z.boolean().optional(), itemId: collectionID, storeId: collectionID, storeName: z.string().max(512).optional(),
    selectedProduct,
    rechecked: z.boolean().optional(),
    recheckedMainId: z.string().min(1).max(128).optional(),
    recheckedMain: z.strictObject({url:z.string().url().max(2048),digest:z.string().regex(/^[a-f0-9]{64}$/)}).optional(),
    preparationId: collectionID.optional(), sourceId: collectionID.optional(), targetId: collectionID.optional(), planId: collectionID.optional(),
    targetStage: z.strictObject({key:collectionID,digest:z.string().regex(/^[a-f0-9]{64}$/),version:collectionVersion}).optional(),
    draftCanContinue: z.boolean().optional(),
    repair:z.strictObject({state:z.enum(["pending","unobserved","unavailable","stopped","complete"]),destination}).optional(),
    stages: z.array(messageListingStage).max(6).optional(),
    draft: publicationSchema.optional(), channel: shopifyChannelResult.optional(),
  }),
]);
