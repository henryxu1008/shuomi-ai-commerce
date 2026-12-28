import { metaContracts, metaUpstreamPath, type MetaAction, type MetaRouteContract } from "@/lib/contracts/meta-catalog";
import { googleContracts, googleUpstreamPath, type GoogleAction, type GoogleRouteContract } from "@/lib/contracts/google-merchant";
import { cockpitMetricsFilter, isCockpitMetricsQuery } from "@/lib/contracts/cockpit-metrics";
import { isShopifyReuseAvailable, isWalmartReuseDraftAvailable } from "./shopify-reuse-availability";
import { catalogVersionSchema, COMPLETION_MAX_BYTES, SUPPLY_MAX_BYTES, supplyRouteMethods, supplyPath, supplyRequestSchema, supplyUsesKey, supplyMutates, supplyWalmartReview, parseSupplyResponse, type SupplyRoute } from "@/lib/contracts/supply-chain";
import {completionRevision} from "@/lib/contracts/completion-draft-navigation";
import {materialsErrorStatuses} from "@/lib/contracts/listing-materials";
import { hasValidStoreServiceFacts, workbenchStorePlatformSchema, workbenchStoreResponsePlatformSchema } from "@/lib/validation/workbench-store";
import { planPath, planMethods, planRequestSchema, planResponseSchema, type PlanRoute } from "@/lib/contracts/acquisition-plan";
import {officialConnectionViewSchema,officialConnectionBeginSchema,officialConnectionCompleteSchema,officialConnectionQuerySchema,officialConnectionRefreshSchema,officialApplicationListSchema,officialConnectionStartSchema,officialConnectionInstallSchema} from "@/lib/contracts/store-connection";
import { BROWSER_CAPTURE_MAX_BYTES, browserCaptureSchema } from "@/lib/contracts/browser-capture";
import {agentModelPreviewPath,agentModelInputSchema,agentModelPreviewSchema,agentEmptyRequestSchema,agentStartRequestSchema,contentAgentStartRequestSchema,ownContentStartRequestSchema,ownContentSourceSchema,ownAgentPath,agentResumeRequestSchema,agentResultSchema,contentAgentResultSchema,agentReviewLinkSchema,agentPath} from "@/lib/contracts/product-agent";
import {deliveryQuery,matchesDeliveryQuery,messageDeliveryView,chatListingReferenceVersion,shopifyChannelRecoveryConfirmation} from "@/lib/contracts/shopify-channel";
import { createHash } from "node:crypto";
import { galleryArchiveName, galleryConfirm, gallerySave, galleryDigest, galleryFileLimit, galleryFilename, galleryPhotoFrame, galleryPhotoFrameHeader, galleryPreview, galleryRole, gallerySelection, galleryStoryboardConfirm, galleryZipLimit } from "@/lib/contracts/chat-gallery";
import { maximumConversationReadResponseBytes, aiStoreChoice, restoreCopyBody, aiWorkbenchPath, aiChatTurnBody, aiChatImageBody, aiChatImageCheck, maximumChatImageWire, maximumChatImageBytes, maximumOwnIntakeWire, ownIntakeSaveBody, ownShopifyPreviewBody, proposalBody, aiCreateRequest, aiMessageBody, aiProductHistoryRange, aiSellingPointEvidenceGap, aiStoreRouteBody, aiStoreOverviewBody, aiMetadataBody, aiResumeBody, aiScheduleReceiptInput, aiScheduleInput,aiScheduleControl,aiScheduleEdit, aiTitleSkillDraft, aiAuthoringStart, aiAuthoringSavePackage, aiAuthoringValidation, isProjectPlanRequestKey, parseAIWorkbenchResponse, type AIWorkbenchRoute } from "@/lib/contracts/ai-workbench";
import {originalSelectionRejected,goalOriginalInput,goalImagePrepare,goalImageConfirm,goalImageApprove} from "@/lib/contracts/listing-goal-image";
import {listingGoalSelection,messageListingActions,messageListingBind,messageListingStage,recheckedMainConfirmationInput,stoppedListingRecheckInput} from "@/lib/contracts/chat-message-listing";
import { projectPlanRequirement } from "@/lib/contracts/project-center";
import { positiveMicropoints } from "@/lib/contracts/ai-points";
import {isPlainReplyEventStream,plainReplyEventHeaders,plainReplyEventStream,validatePlainReplyStream} from "@/lib/contracts/plain-reply-stream";
import { NextResponse } from "next/server";
import { COLLECTION_MAX_BYTES, COLLECTION_DETAIL_RESPONSE_MAX_BYTES, collectionRoutes, collectionCommandSchema, collectionSourceKindSchema, collectionVersion, adoptedSheinSaveSchema, parseCollectionResponse, type CollectionRoute } from "@/lib/contracts/product-collection";
import {
  findNodeAtLocation,
  parseTree,
  type Node as JSONNode,
  type ParseError,
} from "jsonc-parser";
import { z } from "zod";

import {
  parseWorkbenchContextPayload,
  parseWorkbenchErrorEnvelopePayload,
} from "@/lib/api/workbench-context";
import {
  isCanonicalSourceAccountCursor,
  isCanonicalSourceAccountId,
  isCanonicalSourceAccountOperationId,
  isStrongSourceAccountETag,
  SOURCE_ACCOUNT_CURSOR_MAX_BYTES,
  SOURCE_ACCOUNT_QUERY_MAX_BYTES,
  SOURCE_ACCOUNT_REQUEST_BODY_MAX_BYTES,
  SOURCE_ACCOUNT_RESPONSE_MAX_BYTES,
  sourceAccountCreateRequestSchema,
  sourceAccountDetailResponseSchema,
  sourceAccountMutationResponseSchema,
  sourceAccountPageResponseSchema,
} from "@/lib/contracts/source-account";
import { newRequestLogId } from "@/lib/server/request-log";
import { hasTrustedSameOriginRecovery, hasTrustedSameOriginWrite } from "@/lib/server/same-origin-write";
import { ACQUISITION_BODY_MAX_BYTES, ACQUISITION_RESPONSE_MAX_BYTES, acquisitionRequestSchema, acquisitionProductSchema, acquisitionResultSchema, acquisitionErrorStatuses, isAcquisitionUUID } from "@/lib/contracts/product-acquisition";
import { mainImageAcceptedSchema, mainImageApprovalRequestSchema, mainImageCandidatesSchema, mainImageResultSchema, mainImageStartRequestSchema } from "@/lib/contracts/acquisition-main-image";
import {deliveryArchiveLimitFor,deliveryDigest,deliveryFileLimit,deliveryResponseSpec,deliverySourceSchema,deliverySpecHeader} from "@/lib/contracts/image-delivery";
import {imageSetRoutes,imageSetMethods,imageSetPath,imageSetRequestSchema,imageSetResponseSchema,imageSetSuccessStatus,imageSetErrorStatuses,imageSetResponseBinding,imageSetResponseBindingSchema,imageSetResponseMatches,type ImageSetRoute} from "@/lib/contracts/product-image-set";
import {analysisRoutes,analysisMethods,analysisPath,analysisRequestSchema,analysisResponseSchema,analysisBinding,analysisBindingSchema,analysisMatches,type AnalysisRoute} from "@/lib/contracts/product-image-analysis";

export const WORKBENCH_COOKIE_NAME = "shuomi_effective_organization";
const EXPECTED_ORGANIZATION_ID_HEADER = "X-Expected-Organization-ID";
const EXPECTED_USER_ID_HEADER = "X-Expected-User-ID";

const DEFAULT_SERVICE_API_BASE = "http://localhost:8085/api/v1";
const SWITCH_REQUEST_BODY_MAX_BYTES = 4 * 1024;
const STORE_REQUEST_BODY_MAX_BYTES = 16 * 1024;
const REQUEST_BODY_READ_TIMEOUT_MS = 15_000;
const UPSTREAM_RESPONSE_MAX_BYTES = 1024 * 1024;
const STORE_QUERY_MAX_BYTES = 2 * 1024;
const REQUEST_ID_MAX_BYTES = 128;
const imageErrorStatuses: Readonly<Record<string, number>> = { INVALID_IMAGE_REQUEST: 400, FORBIDDEN: 403, IMAGE_NOT_FOUND: 404, IMAGE_CONFLICT: 409, IMAGE_BLOCKED: 409, IMAGE_UNAVAILABLE: 503 };

export type WorkbenchResponseContract =
  | GoogleRouteContract | MetaRouteContract
  | `product-acquisition-plan-${PlanRoute}`
  | `image-set-${ImageSetRoute}`
  | `collection-${CollectionRoute}`
  | `supply-${SupplyRoute}`
  | `ai-${AIWorkbenchRoute}`
  | "product-agent-model-preview"
  | "product-agent-result"
  | `product-agent-image-analysis-${AnalysisRoute}`
  | "product-agent-source"
  | "product-agent-content-result"
  | "product-agent-review"
  | "product-acquisition"
  | "product-acquisition-product"
  | "acquisition-image-candidates"
  | "acquisition-image-accepted"
  | "acquisition-image-result"
  | "context"
  | "context-switch"
  | "store-list"
  | "store-create"
  | "store-item"
  | "store-delete"
  | "store-service-lifecycle"
  | "store-connection-applications"
  | "store-connection-view"
  | "store-connection-begin"
  | "source-account-list"
  | "source-account-create"
  | "source-account-detail"
  | "source-account-mutation";

type WorkbenchRequestContract =
  | GoogleRouteContract | MetaRouteContract
  | `product-acquisition-plan-${PlanRoute}`
  | `image-set-${ImageSetRoute}`
  | `collection-${CollectionRoute}`
  | `supply-${SupplyRoute}`
  | `ai-${AIWorkbenchRoute}`
  | "product-agent-model-preview"
  | "product-agent-start"
  | `product-agent-image-analysis-${AnalysisRoute}`
  | "product-agent-read"
  | "product-agent-resume"
  | "product-agent-review"
  | "browser-capture-create"
  | "browser-capture-verify"
  | "browser-capture-by-key"
  | "browser-capture-read"
  | "product-acquisition-create"
  | "product-acquisition-verify"
  | "product-acquisition-read"
  | "product-acquisition-product"
  | "acquisition-image-candidates"
  | "acquisition-image-start"
  | "acquisition-image-read"
  | "acquisition-image-approve"
  | "context-get"
  | "context-switch"
  | "store-list"
  | "store-create"
  | "store-get"
  | "store-update"
  | "store-delete"
  | "store-enable"
  | "store-disable"
  | "store-service-activate"
  | "store-service-renew"
  | "store-service-reactivate"
  | "store-connection-applications"
  | "store-connection-read"
  | "store-connection-begin"
  | "store-connection-complete"
  | "store-connection-refresh"
  | "store-connection-query"
  | "store-connection-token"
  | "store-connection-disconnect"
  | "source-account-list"
  | "source-account-create"
  | "source-account-detail"
  | "source-account-enable"
  | "source-account-disable";

type WorkbenchRouteDescriptor = {
  requestContract: WorkbenchRequestContract;
  responseContract: WorkbenchResponseContract;
  upstreamPath: string;
};

type WorkbenchRouteDefinition = Omit<
  WorkbenchRouteDescriptor,
  "upstreamPath"
> & {
  method: "GET" | "PUT" | "POST" | "PATCH" | "DELETE";
  resolveUpstreamPath: (path: string[]) => string | null;
};

type WorkbenchUpstreamRequest = {
  url: string;
  init: RequestInit;
  responseContract: WorkbenchResponseContract;
  expectedStoreId?: string;
  requestId: string;
  sourceMutation: boolean;
  shopifyDraftConfirmation: boolean;
};

type ParsedJSONBody = {
  payload: Record<string, unknown>;
  root: JSONNode;
  text: string;
};

const canonicalUUIDSchema = z.string().refine(isCanonicalUUID);
const positiveSafeIntegerSchema = z
  .number()
  .int()
  .min(1)
  .max(Number.MAX_SAFE_INTEGER);
const nonnegativeSafeIntegerSchema = z
  .number()
  .int()
  .min(0)
  .max(Number.MAX_SAFE_INTEGER);
const normalizedPublicString = (minimum: number, maximum: number) =>
  z
    .string()
    .refine(
      (value) =>
        value === value.trim() &&
        !hasUnicodeControl(value) &&
        Array.from(value).length >= minimum &&
        Array.from(value).length <= maximum,
    );
const utcRFC3339Schema = z.string().refine(isUTCRFC3339Timestamp);
const storeResponseSchema = z
  .object({
    id: canonicalUUIDSchema,
    name: normalizedPublicString(1, 120),
    platform: workbenchStoreResponsePlatformSchema,
    region: normalizedPublicString(1, 64),
    externalStoreId: normalizedPublicString(0, 128),
    recordStatus: z.enum([
      "active",
      "disabled",
      "deleting",
    ]),
    serviceStatus: z.enum(["pending_activation", "active", "expired", "suspended"]).nullable(),
    serviceStartedAt: utcRFC3339Schema.nullable(),
    serviceExpiresAt: utcRFC3339Schema.nullable(),
    connectionStatus: z.enum([
      "disconnected",
      "connected",
      "expired",
      "unavailable",
    ]),
    version: positiveSafeIntegerSchema,
    createdAt: utcRFC3339Schema,
    updatedAt: utcRFC3339Schema,
  })
  .strict().refine(hasValidStoreServiceFacts, "Inconsistent record/service facts");
const listStoresResponseSchema = z
  .object({
    shopifyAvailable: z.boolean().optional(),
    items: z.array(storeResponseSchema).max(100),
    pagination: z
      .object({
        page: positiveSafeIntegerSchema,
        pageSize: positiveSafeIntegerSchema.max(100),
        total: nonnegativeSafeIntegerSchema,
      })
      .strict(),
  })
  .strict()
  .superRefine((response, refinement) => {
    if (
      response.items.length > response.pagination.pageSize ||
      response.items.length > response.pagination.total
    ) {
      refinement.addIssue({
        code: "custom",
        message: "Pagination state is inconsistent",
      });
    }
  });
const deleteStoreResponseSchema = z
  .object({
    id: canonicalUUIDSchema,
    deleted: z.literal(true),
    version: positiveSafeIntegerSchema,
  })
  .strict();
const canonicalPositiveDecimalSchema = z
  .string()
  .regex(/^[1-9][0-9]*$/)
  .refine((value) => BigInt(value) <= BigInt("12"));
const canonicalNonnegativeDecimalSchema = z
  .string()
  .regex(/^(0|[1-9][0-9]*)$/)
  .refine((value) => BigInt(value) <= BigInt("9223372036854775807"));
const serviceLifecycleResponseSchema = z
  .object({
    storeId: canonicalUUIDSchema,
    recordStatus: z.literal("active"),
    serviceStatus: z.literal("active"),
    serviceStartedAt: utcRFC3339Schema,
    serviceExpiresAt: utcRFC3339Schema,
    version: positiveSafeIntegerSchema,
    quantity: canonicalPositiveDecimalSchema,
    resourceBalanceAfter: canonicalNonnegativeDecimalSchema,
  })
  .strict()
  .superRefine((result, refinement) => {
    if (Date.parse(result.serviceExpiresAt) <= Date.parse(result.serviceStartedAt)) {
      refinement.addIssue({
        code: "custom",
        message: "Service period is inconsistent",
      });
    }
  });

const documentedWorkbenchErrorStatuses: Readonly<Record<string, number>> = {
  INVALID_REQUEST: 400,
  AUTHENTICATION_REQUIRED: 401,
  ORGANIZATION_SELECTION_REQUIRED: 409,
  ORGANIZATION_ACCESS_DENIED: 403,
  ORGANIZATION_ACCESS_REVOKED: 403,
  ORGANIZATION_SUSPENDED: 403,
  PERMISSION_DENIED: 403,
  DEPENDENCY_UNAVAILABLE: 503,
  STORE_NOT_FOUND: 404,
  STORE_ALREADY_EXISTS: 409,
  STORE_VERSION_CONFLICT: 409,
  STORE_INVALID_STATE: 422,
  STORE_SERVICE_STATE_CORRUPT: 409,
  STORE_CONNECTION_UNAVAILABLE: 503,
  STORE_SERVICE_OUTCOME_UNKNOWN: 503,
  STORE_AUTHORIZATION_OUTCOME_UNKNOWN: 503,
  STORE_OFFICIAL_SETUP_UNAVAILABLE: 503,
  STORE_AUTHORIZATION_REJECTED: 422,
  STORE_CONNECTION_NOT_CONNECTED: 422,
  SHOPIFY_SERVICE_CHARGE_REJECTED: 422,
  RESOURCE_QUANTITY_INVALID: 422,
  RESOURCE_INSUFFICIENT_BALANCE: 409,
  IDEMPOTENCY_KEY_CONFLICT: 409,
  RESOURCE_CONCURRENCY_RETRY: 503,
  SUBSCRIPTION_REQUIRED: 409,
  STORE_LIMIT_REACHED: 409,
  ORGANIZATION_CONTEXT_CHANGED: 409,
  IDENTITY_CONTEXT_CHANGED: 409,
  SOURCE_ACCOUNT_NOT_FOUND: 404,
  IDEMPOTENCY_CONFLICT: 409,
  VERSION_CONFLICT: 409,
  INVALID_TRANSITION: 409,
  RESOURCE_LIMIT_REACHED: 409,
  INPUT_TOO_LARGE: 413,
  OUTCOME_UNKNOWN: 503,
  DEADLINE_EXCEEDED: 504,
};

const sourceAccountErrorStatuses: Readonly<Record<string, number>> = {
  INVALID_REQUEST: 400,
  AUTHENTICATION_REQUIRED: 401,
  ORGANIZATION_SELECTION_REQUIRED: 409,
  ORGANIZATION_ACCESS_DENIED: 403,
  ORGANIZATION_ACCESS_REVOKED: 403,
  ORGANIZATION_SUSPENDED: 403,
  PERMISSION_DENIED: 403,
  SOURCE_ACCOUNT_NOT_FOUND: 404,
  IDEMPOTENCY_CONFLICT: 409,
  VERSION_CONFLICT: 409,
  INVALID_TRANSITION: 409,
  RESOURCE_LIMIT_REACHED: 409,
  ORGANIZATION_CONTEXT_CHANGED: 409,
  IDENTITY_CONTEXT_CHANGED: 409,
  INPUT_TOO_LARGE: 413,
  DEPENDENCY_UNAVAILABLE: 503,
  OUTCOME_UNKNOWN: 503,
  DEADLINE_EXCEEDED: 504,
};

const workbenchRouteAllowlist = [
  ...imageSetRoutes.map(action=>routeDefinition(imageSetMethods[action],`image-set-${action}`,`image-set-${action}`,path=>imageSetPath(path,action))),
  ...analysisRoutes.map(action=>routeDefinition(analysisMethods[action],`product-agent-image-analysis-${action}`,`product-agent-image-analysis-${action}`,path=>analysisPath(path,action))),
  ...supplyRouteMethods.map(([method,name])=>routeDefinition(method,`supply-${name}`,`supply-${name}`,path=>supplyPath(method,path)===name?path.join("/"):null)),
  ...collectionRoutes.map(({name, method, matches}) =>
    routeDefinition(method, `collection-${name}`, `collection-${name}`, path => matches(path) ? path.join("/") : null)),
  ...([
    ["GET","image-question-readiness"], ["POST","image-question-submit"], ["POST","image-question-receipt"], ["GET","image-question-attachment"],
    ["GET","project-plan-readiness"], ["GET","project-plan-list"], ["GET","project-plan-read"], ["POST","project-plan-generate"],
    ["GET","subject-read"], ["GET","scope-options"], ["GET", "conversation-list"], ["POST", "conversation-create"],
    ["GET", "conversation-read"], ["PATCH", "conversation-metadata"], ["GET","listing-reference-read"], ["PATCH","listing-reference-save"],
    ["POST","listing-recheck"], ["POST","message-listing-confirm-content-main"],
    ["GET","chat-gallery-overview"], ["GET","chat-gallery-status"], ["POST","chat-gallery-preview"], ["POST","chat-gallery-confirm"], ["POST","chat-gallery-storyboard-confirm"], ["POST","chat-gallery-recover"], ["POST","chat-gallery-retire-outline"], ["GET","chat-gallery-image"], ["GET","chat-gallery-origin"], ["GET","chat-gallery-zip"],
    ["POST","own-intake-shopify-preview"], ["POST","own-intake-proposal"], ["POST","own-intake-open"], ["GET","own-intake-read"], ["POST","own-intake-save"], ["POST","own-intake-continue"],
    ["GET","goal-image-originals"],["POST","goal-image-adopt-original"],["GET","goal-image-status"],["POST","goal-image-prepare"],["POST","goal-image-confirm"],["POST","goal-image-approve"],
    ["GET","listing-goal-read"], ["POST","listing-goal-select"], ["GET", "message-listing-read"], ["POST", "message-listing-bind"], ["POST", "message-listing-action"], ["POST", "message-listing-target-save"], ["POST", "message-listing-target-check"], ["POST", "message-listing-continue"],
    ["POST","message-listing-delivery"],["POST", "message-listing-recovery-preview"], ["POST", "message-listing-recovery-confirm"],
    ["GET", "skill-authoring-catalog"], ["GET", "skill-authoring-list"],
    ["POST", "skill-authoring-start"], ["POST", "skill-authoring-recover-generation"], ["POST", "skill-authoring-save-package"],
    ["POST", "skill-authoring-validate"], ["POST", "skill-authoring-save"], ["POST", "skill-authoring-save-recover"],
    ["POST","chat-turn-submit"],["GET","chat-turn-read"],["POST","chat-turn-recover"],["GET","plain-reply-read"],["POST", "message"],["POST","message-receipt"], ["POST", "store-route"], ["POST", "store-overview"], ["POST", "confirm"], ["POST", "confirm-receipt"],
    ["GET", "shop-title-receipts"], ["GET", "shop-title-receipt"],
    ["GET", "task-list"], ["POST", "task-cockpit-metrics"], ["GET", "task-read"], ["GET", "task-scope-options"],
    ["POST", "task-start"], ["POST", "task-resume"], ["POST", "task-review"], ["POST", "task-review-receipt"], ["POST", "task-restore-copy"], ["POST","task-restore-copy-receipt"],
    ["GET","schedule-availability"],["GET","schedule-list"],["GET","schedule-read"],["GET","schedule-history"],
    ["POST","schedule-quote"],["POST","schedule-receipt"],["POST","schedule-create"],["PATCH","schedule-edit"],["POST","schedule-pause"],["POST","schedule-resume"],["POST","schedule-close"],["POST","schedule-delete"],
  ] as const).map(([method, name]) => routeDefinition(method, `ai-${name}`, `ai-${name}`,
    path => aiWorkbenchPath(method, path) === name ? path.join("/") : null)),
  routeDefinition("POST", "browser-capture-create", "product-acquisition", (path) =>
    exactPath(path, "sourcing", "1688", "browser-captures") ? "sourcing/1688/browser-captures" : null),
  routeDefinition("POST", "browser-capture-verify", "product-acquisition", (path) =>
    exactPath(path, "sourcing", "1688", "browser-captures", "verify") ? "sourcing/1688/browser-captures/verify" : null),
  routeDefinition("GET", "browser-capture-by-key", "product-acquisition", (path) =>
    path.length === 5 && exactPath(path.slice(0, 4), "sourcing", "1688", "browser-captures", "by-key") && isAcquisitionUUID(path[4]!) ? `sourcing/1688/browser-captures/by-key/${path[4]}` : null),
  routeDefinition("GET", "browser-capture-read", "product-acquisition", (path) =>
    path.length === 4 && exactPath(path.slice(0, 3), "sourcing", "1688", "browser-captures") && isAcquisitionUUID(path[3]!) ? `sourcing/1688/browser-captures/${path[3]}` : null),
  routeDefinition("POST", "product-acquisition-create", "product-acquisition", (path) =>
    exactPath(path, "sourcing", "1688", "acquisitions") ? "sourcing/1688/acquisitions" : null),
  ...Object.entries(planMethods).map(([action,method])=>routeDefinition(method,`product-acquisition-plan-${action as PlanRoute}`,`product-acquisition-plan-${action as PlanRoute}`,path=>planPath(method,path)===action?path.join("/"):null)),
  routeDefinition("POST","product-agent-model-preview","product-agent-model-preview",agentModelPreviewPath),
  routeDefinition("POST","product-agent-start","product-agent-result",path=>path.length===6?agentPath(path,"product-agent"):null),
  routeDefinition("GET","product-agent-read","product-agent-result",path=>path.length===7?agentPath(path,"product-agent"):null),
  routeDefinition("POST","product-agent-resume","product-agent-result",path=>path.length===8&&path[7]==="resume"?agentPath(path,"product-agent"):null),
  routeDefinition("POST","product-agent-review","product-agent-review",path=>path.length===8&&path[7]==="review"?agentPath(path,"product-agent"):null),
  routeDefinition("POST","product-agent-start","product-agent-content-result",path=>path.length===6?agentPath(path,"content-agent"):null),
  routeDefinition("GET","product-agent-read","product-agent-source",path=>path.length===5&&path[4]==="source"?ownAgentPath(path):null),
  routeDefinition("POST","product-agent-start","product-agent-content-result",path=>path.length===5&&path[4]==="runs"?ownAgentPath(path):null),
  routeDefinition("GET","product-agent-read","product-agent-content-result",path=>path.length===6?ownAgentPath(path):null),
  routeDefinition("POST","product-agent-resume","product-agent-content-result",path=>path.length===7&&path[6]==="resume"?ownAgentPath(path):null),
  routeDefinition("POST","product-agent-review","product-agent-review",path=>path.length===7&&path[6]==="review"?ownAgentPath(path):null),
  routeDefinition("GET","product-agent-read","product-agent-content-result",path=>path.length===7?agentPath(path,"content-agent"):null),
  routeDefinition("POST","product-agent-resume","product-agent-content-result",path=>path.length===8&&path[7]==="resume"?agentPath(path,"content-agent"):null),
  routeDefinition("POST","product-agent-review","product-agent-review",path=>path.length===8&&path[7]==="review"?agentPath(path,"content-agent"):null),
  routeDefinition("POST", "product-acquisition-verify", "product-acquisition", (path) =>
    exactPath(path, "sourcing", "1688", "acquisitions", "verify") ? "sourcing/1688/acquisitions/verify" : null),
  routeDefinition("GET", "product-acquisition-read", "product-acquisition", (path) =>
    path.length === 4 && path[0] === "sourcing" && path[1] === "1688" && path[2] === "acquisitions" && isAcquisitionUUID(path[3]!) ? `sourcing/1688/acquisitions/${path[3]}` : null),
  routeDefinition("GET", "product-acquisition-product", "product-acquisition-product", (path) =>
    path.length === 5 && path[0] === "sourcing" && path[1] === "1688" && path[2] === "acquisitions" && isAcquisitionUUID(path[3]!) && path[4] === "product" ? `sourcing/1688/acquisitions/${path[3]}/product` : null),
  routeDefinition("GET", "acquisition-image-candidates", "acquisition-image-candidates", (path) =>
    path.length === 6 && path[0] === "sourcing" && path[1] === "1688" && path[2] === "acquisitions" && isAcquisitionUUID(path[3]!) && path[4] === "main-image" && path[5] === "candidates" ? `sourcing/1688/acquisitions/${path[3]}/main-image/candidates` : null),
  routeDefinition("POST", "acquisition-image-start", "acquisition-image-accepted", (path) =>
    path.length === 5 && path[0] === "sourcing" && path[1] === "1688" && path[2] === "acquisitions" && isAcquisitionUUID(path[3]!) && path[4] === "main-image" ? `sourcing/1688/acquisitions/${path[3]}/main-image` : null),
  routeDefinition("GET", "acquisition-image-read", "acquisition-image-result", (path) =>
    path.length === 7 && path[0] === "sourcing" && path[1] === "1688" && path[2] === "acquisitions" && isAcquisitionUUID(path[3]!) && path[4] === "main-image" && path[5] === "runs" && isAcquisitionUUID(path[6]!) ? `sourcing/1688/acquisitions/${path[3]}/main-image/runs/${path[6]}` : null),
  routeDefinition("POST", "acquisition-image-approve", "acquisition-image-accepted", (path) =>
    path.length === 8 && path[0] === "sourcing" && path[1] === "1688" && path[2] === "acquisitions" && isAcquisitionUUID(path[3]!) && path[4] === "main-image" && path[5] === "runs" && isAcquisitionUUID(path[6]!) && path[7] === "approve" ? `sourcing/1688/acquisitions/${path[3]}/main-image/runs/${path[6]}/approve` : null),
  routeDefinition("GET", "context-get", "context", (path) =>
    exactPath(path, "context") ? "context" : null,
  ),
  routeDefinition("PUT", "context-switch", "context-switch", (path) =>
    exactPath(path, "context", "effective-organization")
      ? "context/effective-organization"
      : null,
  ),
  routeDefinition("GET", "store-list", "store-list", (path) =>
    exactPath(path, "stores") ? "stores" : null,
  ),
  routeDefinition("POST", "store-create", "store-create", (path) =>
    exactPath(path, "stores") ? "stores" : null,
  ),
  routeDefinition("GET", "store-get", "store-item", storeItemPath),
  routeDefinition("PUT", "store-update", "store-item", storeItemPath),
  routeDefinition("DELETE", "store-delete", "store-delete", storeItemPath),
  routeDefinition("POST", "store-enable", "store-item", (path) =>
    storeActionPath(path, "enable"),
  ),
  routeDefinition("POST", "store-disable", "store-item", (path) =>
    storeActionPath(path, "disable"),
  ),
  routeDefinition("POST","store-service-activate","store-service-lifecycle",path=>storeActionPath(path,"activate")),
  routeDefinition("POST","store-service-renew","store-service-lifecycle",path=>storeActionPath(path,"renew")),
  routeDefinition("POST","store-service-reactivate","store-service-lifecycle",path=>storeActionPath(path,"reactivate")),
  ...(Object.keys(metaContracts) as MetaAction[]).map(action =>
    routeDefinition(metaContracts[action].method, ("meta-"+action) as MetaRouteContract, ("meta-"+action) as MetaRouteContract,
      path => process.env.NEXT_PUBLIC_META_CATALOG_SIMULATION==="true" ? metaUpstreamPath(action,path) : null)),
  ...(Object.keys(googleContracts) as GoogleAction[]).map(action =>
    routeDefinition(googleContracts[action].method, ("google-"+action) as GoogleRouteContract, ("google-"+action) as GoogleRouteContract, path => googleUpstreamPath(action,path))),
  routeDefinition("GET","store-connection-applications","store-connection-applications",path=>path.length===4&&path[0]==="stores"&&isAcquisitionUUID(path[1]!)&&path[2]==="connection"&&path[3]==="applications" ? `stores/${path[1]}/connection/applications`:null),
  routeDefinition("GET","store-connection-read","store-connection-view",path=>path.length === 3&&path[0] === "stores"&&isAcquisitionUUID(path[1]!)&&path[2] === "connection" ? `stores/${path[1]}/connection`:null),
  ...(["begin","complete","query","disconnect","token","refresh"] as const).map(action=>routeDefinition("POST",`store-connection-${action}`,action === "begin" ? "store-connection-begin":"store-connection-view",path=>path.length === 4&&path[0] === "stores"&&isAcquisitionUUID(path[1]!)&&path[2] === "connection"&&path[3] === action ? `stores/${path[1]}/connection/${action}`:null)),
  routeDefinition("GET", "source-account-list", "source-account-list", (path) =>
    exactPath(path, "source-accounts") ? "source-accounts" : null,
  ),
  routeDefinition("POST", "source-account-create", "source-account-create", (path) =>
    exactPath(path, "source-accounts") ? "source-accounts" : null,
  ),
  routeDefinition(
    "GET",
    "source-account-detail",
    "source-account-detail",
    sourceAccountItemPath,
  ),
  routeDefinition(
    "POST",
    "source-account-disable",
    "source-account-mutation",
    (path) => sourceAccountActionPath(path, "disable"),
  ),
  routeDefinition(
    "POST",
    "source-account-enable",
    "source-account-mutation",
    (path) => sourceAccountActionPath(path, "enable"),
  ),
] as const satisfies readonly WorkbenchRouteDefinition[];

export async function buildWorkbenchUpstreamRequest(
  request: Request,
  path: string[],
  accessToken: string,
  authenticatedActorSubject = "",
): Promise<WorkbenchUpstreamRequest | Response> {
  const route = resolveAllowlistedRoute(request.method, path);
  if (!route) {
    return protocolError(
      404,
      "INVALID_REQUEST",
      "Workbench route is not allowed",
    );
  }
  const googleContract = route.requestContract.startsWith("google-");
  const metaContract = route.requestContract.startsWith("meta-");
  const catalogContract = googleContract || metaContract;
  const collectionContract = route.requestContract.startsWith("collection-");
  const supplyContract = route.requestContract.startsWith("supply-");
  const multiStoreMetrics = route.requestContract === "ai-task-cockpit-metrics" ||
    route.requestContract === "supply-cockpit-metrics" || route.requestContract === "supply-submission-overview-metrics";
  const reviewHandshake = supplyContract && supplyWalmartReview(route.requestContract.slice(7) as SupplyRoute);
  const imageSetContract = route.requestContract.startsWith("image-set-");
  const analysisContract = route.requestContract.startsWith("product-agent-image-analysis-");
  if (
    (catalogContract || supplyContract || collectionContract || route.requestContract.startsWith("store-") ||
      route.requestContract.startsWith("source-account-") ||
      (route.requestContract.startsWith("product-acquisition-") || route.requestContract.startsWith("browser-capture-") || (imageSetContract || route.requestContract.startsWith("acquisition-image-")) || route.requestContract.startsWith("product-agent-") || route.requestContract.startsWith("ai-"))) &&
    new URL(request.url).pathname !==
      `/api/workbench/${route.upstreamPath}`
  ) {
    return protocolError(
      404,
      "INVALID_REQUEST",
      "Workbench route is not allowed",
    );
  }

  const headers = new Headers({
    Accept: "application/json",
    Authorization: `Bearer ${accessToken}`,
  });
  const requestId = readRequestId(request.headers);
  headers.set("X-Request-ID", requestId);
  let body: BodyInit | undefined;
  let query = "";
  let expectedCollectionMedia: string | undefined;
  let expectedGalleryPreviewRole: string | undefined;

  if (route.requestContract === "context-switch") {
    const rawBody = await readRequestBody(request, SWITCH_REQUEST_BODY_MAX_BYTES);
    if (rawBody instanceof Response) return rawBody;
    const organizationId = parseSwitchOrganizationBody(rawBody);
    if (!organizationId) {
      return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
    }
    body = JSON.stringify({ organizationId });
    headers.set("Content-Type", "application/json");
    headers.set("X-Requested-Organization-ID", organizationId);
  } else {
    const selectedOrganization = (catalogContract || supplyContract || collectionContract || route.requestContract.startsWith("source-account-") || (route.requestContract.startsWith("product-acquisition-") || route.requestContract.startsWith("browser-capture-") || (imageSetContract || route.requestContract.startsWith("acquisition-image-")) || route.requestContract.startsWith("product-agent-") || route.requestContract.startsWith("ai-")))
      ? readSourceSelectedOrganization(request)
      : readSelectedOrganization(request);
    if (selectedOrganization instanceof Response) return selectedOrganization;
    if (
      catalogContract || supplyContract || collectionContract || route.requestContract.startsWith("store-") ||
      route.requestContract.startsWith("source-account-") || (route.requestContract.startsWith("product-acquisition-") || route.requestContract.startsWith("browser-capture-") || (imageSetContract || route.requestContract.startsWith("acquisition-image-")) || route.requestContract.startsWith("product-agent-") || route.requestContract.startsWith("ai-"))
    ) {
      const expectedOrganization = readExpectedOrganizationAssertion(
        request.headers,
      );
      if (
        !expectedOrganization ||
        !selectedOrganization ||
        expectedOrganization !== selectedOrganization
      ) {
        return protocolError(
          409,
          "ORGANIZATION_CONTEXT_CHANGED",
          "Organization context changed",
        );
      }
    }
    if (selectedOrganization) {
      headers.set("X-Requested-Organization-ID", selectedOrganization);
    }

    if (catalogContract) {
      const action = route.requestContract.slice(metaContract ? 5 : 7) as GoogleAction | MetaAction;
      const spec = metaContract ? metaContracts[action as MetaAction] : googleContracts[action as GoogleAction];
      if (!hasExactNoQuery(request) || !authenticatedActorSubject || request.headers.get(EXPECTED_USER_ID_HEADER) !== authenticatedActorSubject)
        return protocolError(409,"IDENTITY_CONTEXT_CHANGED","Identity context changed");
      if (spec.method === "GET") {
        if (!(await requestHasNoBody(request))) return protocolError(400,"INVALID_REQUEST","Body is not allowed");
      } else {
        const boundary = validateSourceMutationBoundary(request,authenticatedActorSubject);
        if (boundary) return boundary;
        if (request.headers.get("content-type") !== "application/json" || request.headers.has("content-encoding"))
          return protocolError(400,"INVALID_REQUEST","Invalid content type");
        const raw = await readRequestBody(request,32768);
        if (raw instanceof Response) return raw;
        const parsed = parseJSONBody(raw);
        const result = spec.body.safeParse(parsed?.payload);
        if (!parsed || !result.success) return protocolError(400,"INVALID_REQUEST",metaContract?"Invalid Meta catalog request":"Invalid Google Merchant request");
        if (action === "prepare") {
          const key = readCanonicalUUIDHeader(request.headers,"Idempotency-Key");
          if (!key) return protocolError(400,"INVALID_REQUEST","Invalid request key");
          headers.set("Idempotency-Key",key);
        } else if (request.headers.has("Idempotency-Key")) {
          return protocolError(400,"INVALID_REQUEST","Unexpected request key");
        }
        body = JSON.stringify(result.data);
        headers.set("Content-Type","application/json");
      }
    } else if (analysisContract) {
      const action=route.requestContract.slice("product-agent-image-analysis-".length) as AnalysisRoute,url=new URL(request.url);
      if(!authenticatedActorSubject||request.headers.get(EXPECTED_USER_ID_HEADER)!==authenticatedActorSubject)return protocolError(409,"IDENTITY_CONTEXT_CHANGED","Identity context changed");
      if(analysisMethods[action]==="GET"){
        if(!(await requestHasNoBody(request))||request.headers.has("Idempotency-Key"))return protocolError(400,"INVALID_REQUEST","Analysis read invalid");
        for(const key of url.searchParams.keys())if(action!=="recent"||key!=="cursor"||url.searchParams.getAll(key).length!==1||!isAcquisitionUUID(url.searchParams.get(key)??""))return protocolError(400,"INVALID_REQUEST","Analysis query invalid");
        query=url.search;
      }else{
        const boundary=validateSourceMutationBoundary(request,authenticatedActorSubject);if(boundary)return boundary;
        if(url.search||request.headers.get("content-type")!=="application/json"||request.headers.has("content-encoding"))return protocolError(400,"INVALID_REQUEST","Analysis body invalid");
        const raw=await readRequestBody(request,8192,"INPUT_TOO_LARGE");if(raw instanceof Response)return raw;
        const parsed=parseJSONBody(raw),checked=analysisRequestSchema(action).safeParse(parsed?.payload);
        if(!parsed||!checked.success)return protocolError(400,"INVALID_REQUEST","Analysis body invalid");
        if(action==="prepare"){const key=request.headers.get("Idempotency-Key")??"";if(!isAcquisitionUUID(key))return protocolError(400,"INVALID_REQUEST","Analysis key invalid");headers.set("Idempotency-Key",key)}
        else if(request.headers.has("Idempotency-Key"))return protocolError(400,"INVALID_REQUEST","Unexpected analysis key");
        body=JSON.stringify(checked.data);headers.set("Content-Type","application/json");
      }
    } else if (imageSetContract) {
      const action=route.requestContract.slice(10) as ImageSetRoute;
      const url=new URL(request.url);
      if(!authenticatedActorSubject || request.headers.get(EXPECTED_USER_ID_HEADER)!==authenticatedActorSubject)return protocolError(409,"IDENTITY_CONTEXT_CHANGED","Identity context changed");
      if(imageSetMethods[action]==="GET"){
        if(!(await requestHasNoBody(request))||request.headers.has("Idempotency-Key"))return protocolError(400,"INVALID_REQUEST","Image read request invalid");
        const deliveryRead=action==="delivery-start-status"||action==="delivery-status"||action==="delivery-download"||action==="delivery-task";
        const allowed=deliveryRead?["publicationId","originalVersion","effectiveVersion","applyReceiptId"]:action==="sources"?["effectiveCatalogVersion","applyReceiptId",...(path[0]==="collections"?["originalCatalogVersion"]:[])]:action==="originals"?["effectiveCatalogVersion","applyReceiptId","publicationId",...(path[0]==="collections"?["originalCatalogVersion"]:[])]:action==="recent"?["cursor"]:action==="member-templates"?["effectiveCatalogVersion","applyReceiptId","cursor"]:action==="member-settings"||action==="member-default-template"?["effectiveCatalogVersion","applyReceiptId"]:[];
        for(const key of url.searchParams.keys()){
          const values=url.searchParams.getAll(key);const value=values[0]??"";
          if(!allowed.includes(key)||values.length!==1||!value||(key==="effectiveCatalogVersion"||key==="originalCatalogVersion")&&!catalogVersionSchema.safeParse(value).success||(key==="applyReceiptId"||key==="cursor")&&!isAcquisitionUUID(value))return protocolError(400,"INVALID_REQUEST","Image query invalid");
        }
        if(deliveryRead&&!deliverySourceSchema.safeParse(Object.fromEntries(url.searchParams.entries())).success)return protocolError(400,"INVALID_REQUEST","Image delivery source invalid");
        query=url.search;
      }else{
        const boundary=validateSourceMutationBoundary(request,authenticatedActorSubject);if(boundary)return boundary;
        if(url.search||request.headers.get("content-type")!=="application/json"||request.headers.has("content-encoding"))return protocolError(400,"INVALID_REQUEST","Image body invalid");
        const raw=await readRequestBody(request,128*1024,"INPUT_TOO_LARGE");if(raw instanceof Response)return raw;
        const parsed=parseJSONBody(raw);const validated=parsed?imageSetRequestSchema(action).safeParse(parsed.payload):null;
        if(!validated?.success)return protocolError(400,"INVALID_REQUEST","Image body invalid");
        if(action==="prepare"||action==="regenerate"){
          const key=request.headers.get("Idempotency-Key")??"";if(!isAcquisitionUUID(key))return protocolError(400,"INVALID_REQUEST","Image key invalid");headers.set("Idempotency-Key",key);
        }else if(request.headers.has("Idempotency-Key"))return protocolError(400,"INVALID_REQUEST","Unexpected image key");
        headers.set("Content-Type","application/json");body=JSON.stringify(validated.data);
      }
    } else if (multiStoreMetrics || route.requestContract === "supply-walmart-feed-metrics" ||
        route.requestContract === "supply-tiktok-publish-metrics" || route.requestContract === "supply-shein-publish-metrics" ||
        route.requestContract === "supply-temu-create-metrics") {
      if (!authenticatedActorSubject || request.headers.get(EXPECTED_USER_ID_HEADER) !== authenticatedActorSubject)
        return protocolError(409, "IDENTITY_CONTEXT_CHANGED", "Identity context changed");
      if (request.headers.has("Idempotency-Key") || request.headers.has("content-encoding"))
        return protocolError(400, "INVALID_REQUEST", "Metrics headers are invalid");
      if (multiStoreMetrics) {
        if (!hasTrustedSameOriginWrite(request)) return protocolError(403, "FORBIDDEN", "Origin mismatch");
        if (request.url.includes("?") || !/^application\/json(?:\s*;\s*charset=utf-8)?$/i.test(request.headers.get("Content-Type") ?? ""))
          return protocolError(400, "INVALID_REQUEST", "Metrics request is invalid");
        const raw = await readRequestBody(request, 24 * 1024);
        if (raw instanceof Response) return raw;
        const input = cockpitMetricsFilter.safeParse(parseJSONBody(raw)?.payload);
        if (!input.success || input.data.endDate >= new Date(Date.now() + 8 * 3600000).toISOString().slice(0,10))
          return protocolError(400, "INVALID_REQUEST", "Metrics filter is invalid");
        headers.set("Content-Type", "application/json");
        body = JSON.stringify(input.data);
      } else {
        const url = new URL(request.url);
        if (!isCockpitMetricsQuery(url, 1) || !(await requestHasNoBody(request)))
          return protocolError(400, "INVALID_REQUEST", "Metrics query is invalid");
        query = url.search;
      }
    } else if (supplyContract) {
      const action=route.requestContract.slice(7) as SupplyRoute;
      const listingReuse = action==="shopify-history" || action==="walmart-text-preview";
      const walmartDraft=action==="walmart-copy-draft"||action==="save-walmart-copy-draft"||action==="walmart-copy-draft-command";
      if((walmartDraft || reviewHandshake) && !isWalmartReuseDraftAvailable())return protocolError(404,"NOT_FOUND","Listing draft unavailable");
      if(listingReuse && !isShopifyReuseAvailable())return protocolError(404,"NOT_FOUND","Listing history unavailable");
      if(action.startsWith("amazon-") && process.env.LISTINGKIT_ISOLATED_AMAZON_LISTING_ENABLED!=="true")return protocolError(404,"NOT_FOUND","Amazon listing unavailable");
      if(!authenticatedActorSubject || request.headers.get(EXPECTED_USER_ID_HEADER)!==authenticatedActorSubject)return protocolError(409,"IDENTITY_CONTEXT_CHANGED","Identity context changed");
      const url=new URL(request.url);
      if((action==="walmart-rule-catalog"||action==="walmart-rule-command"||action==="capture-walmart-rule")&&!hasExactNoQuery(request))return protocolError(400,"INVALID_REQUEST","Rule request query is not allowed");
      const schema=supplyRequestSchema(action);
      if(supplyMutates(action)){const boundary=validateSourceMutationBoundary(request,authenticatedActorSubject);if(boundary)return boundary;}
      if(schema){
        const key=readCanonicalUUIDHeader(request.headers,"Idempotency-Key");
        if(url.search || request.headers.get("content-type")!=="application/json" || request.headers.has("content-encoding") || (supplyUsesKey(action)?!key:request.headers.has("Idempotency-Key")))return protocolError(400,"INVALID_REQUEST","Supply command invalid");
        const raw=await readRequestBody(request,action==="capture-walmart-rule"?1024:(action.startsWith("amazon-")||reviewHandshake)?16384:action.startsWith("materials-")?8192:action==="save-completion-draft"?COMPLETION_MAX_BYTES:action==="save-walmart-copy-draft"?COMPLETION_MAX_BYTES+512:SUPPLY_MAX_BYTES,"INPUT_TOO_LARGE");if(raw instanceof Response)return raw;
        const parsed=parseJSONBody(raw);const checked=schema.safeParse(parsed?.payload);
        if(!parsed || !checked.success)return protocolError(400,"INVALID_REQUEST","Supply command invalid");
        if(action==="approve" && "actionId" in checked.data && checked.data.actionId && checked.data.actionId!==key)return protocolError(400,"INVALID_REQUEST","Approval action differs from its original key");
        body=JSON.stringify(checked.data);headers.set("Content-Type","application/json");if(key)headers.set("Idempotency-Key",key);
      }else{
        if(request.headers.has("Idempotency-Key") || ((listingReuse||walmartDraft||reviewHandshake||action==="item-completion-drafts"||action.startsWith("completion-history"))&&request.headers.has("content-encoding")) || !(await requestHasNoBody(request)))return protocolError(400,"INVALID_REQUEST","Body or command key is not allowed");
        const allowed=action==="shopify-history"?new Set(["after"]):action==="local-context"?new Set(["sourceId","completionRecordId","revision"]):action==="completion-history"?new Set(["before","limit"]):["upload-plans","item-completion-drafts","completion-drafts","list","sources","stages","operation-items","operations","optimization-options"].includes(action)?new Set(["limit","after",...action==="stages"?["storeId","stage","keyword","sourceKind","planId"]:action==="operations"?["storeId"]:action==="optimization-options"||action==="upload-plans"?[]:["keyword"]]):new Set<string>();
        if(/%(?![0-9A-Fa-f]{2})/.test(url.search)||(action==="operations"||action==="stages")&&!isAcquisitionUUID(url.searchParams.get("storeId")??"")||action==="stages"&&!["all","waiting","missing","ready","review","uploaded"].includes(url.searchParams.get("stage")??""))return protocolError(400,"INVALID_REQUEST","Supply query invalid");
        for(const key of url.searchParams.keys()){
          const values=url.searchParams.getAll(key);if(!allowed.has(key)||values.length!==1||!values[0])return protocolError(400,"INVALID_REQUEST","Supply query invalid");
          const value=values[0];if(key==="before"&&completionRevision(value)===null||key==="limit"&&(!/^[1-9][0-9]*$/.test(value)||Number(value)>100)||(key==="after"||key==="storeId"||key==="planId")&&!isAcquisitionUUID(value)||key==="sourceKind"&&!collectionSourceKindSchema.safeParse(value).success||key==="keyword"&&(new TextEncoder().encode(value).length>80||/[\0\r\n]/.test(value)))return protocolError(400,"INVALID_REQUEST","Supply query invalid");
        }
        if(action==="local-context" && ([...url.searchParams.keys()].length!==3 || !isAcquisitionUUID(url.searchParams.get("sourceId")??"") || !isAcquisitionUUID(url.searchParams.get("completionRecordId")??"") || completionRevision(url.searchParams.get("revision"))===null))return protocolError(400,"INVALID_REQUEST","Local context invalid");
        query=url.search;
      }
    } else if (collectionContract) {
      const action = route.requestContract.slice(11) as CollectionRoute;
      const url = new URL(request.url);
      if (!authenticatedActorSubject || request.headers.get(EXPECTED_USER_ID_HEADER)!==authenticatedActorSubject)return protocolError(409,"IDENTITY_CONTEXT_CHANGED","Identity context changed");
      if(action === "media-upload") {
        const boundary=validateSourceMutationBoundary(request,authenticatedActorSubject);if(boundary)return boundary;
        const hash=request.headers.get("X-Content-SHA256");
        if(url.search||request.headers.get("content-type")!=="application/octet-stream"||!hash||! /^[a-f0-9]{64}$/.test(hash)||request.headers.has("content-encoding")||request.headers.has("Idempotency-Key"))return protocolError(400,"INVALID_REQUEST","Media upload invalid");
        const raw=await readRequestBody(request,3*1024*1024,"INPUT_TOO_LARGE");if(raw instanceof Response)return raw;
        if(!raw.length)return protocolError(400,"INVALID_REQUEST","Media upload empty");
        body=new Blob([new Uint8Array(raw)]);headers.set("Content-Type","application/octet-stream");headers.set("X-Content-SHA256",hash);expectedCollectionMedia=`${hash}:${raw.length}`;
      } else if(action === "media-read") {
        if(!(await requestHasNoBody(request))||request.headers.has("Idempotency-Key")||[...url.searchParams.keys()].length!==1||url.searchParams.getAll("bytes").length!==1||! /^[1-9][0-9]*$/.test(url.searchParams.get("bytes")??"")||Number(url.searchParams.get("bytes"))>3*1024*1024)return protocolError(400,"INVALID_REQUEST","Media verification invalid");
        query=url.search;expectedCollectionMedia=`${path[2]}:${url.searchParams.get("bytes")}`;
      } else if (action === "import-preview") {
        const boundary=validateSourceMutationBoundary(request,authenticatedActorSubject); if(boundary)return boundary;
        const media="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
        if(url.search||request.headers.get("content-type")!==media||request.headers.has("content-encoding")||request.headers.has("Idempotency-Key"))return protocolError(400,"INVALID_REQUEST","Import request invalid");
        const raw=await readRequestBody(request,COLLECTION_MAX_BYTES,"INPUT_TOO_LARGE");if(raw instanceof Response)return raw;
        body=new Blob([new Uint8Array(raw)]);headers.set("Content-Type",media);
      } else if (action === "save-adopted-shein-draft") {
        const boundary = validateSourceMutationBoundary(request, authenticatedActorSubject);
        if (boundary) return boundary;
        if (url.search || request.headers.get("content-type") !== "application/json" || request.headers.has("content-encoding") || request.headers.has("Idempotency-Key"))
          return protocolError(400, "INVALID_REQUEST", "Local draft request is invalid");
        const raw = await readRequestBody(request, 256, "INPUT_TOO_LARGE");
        if (raw instanceof Response) return raw;
        const parsed = parseJSONBody(raw);
        const checked = adoptedSheinSaveSchema.safeParse(parsed?.payload);
        if (!parsed || !checked.success) return protocolError(400, "INVALID_REQUEST", "Local draft request is invalid");
        body = JSON.stringify(checked.data);
        headers.set("Content-Type", "application/json");
      } else if (action === "command") {
        const boundary = validateSourceMutationBoundary(request, authenticatedActorSubject);
        if (boundary) return boundary;
        const key = readCanonicalUUIDHeader(request.headers, "Idempotency-Key");
        if (!key || url.search || request.headers.get("content-type") !== "application/json" || request.headers.has("content-encoding"))
          return protocolError(400, "INVALID_REQUEST", "Collection command is invalid");
        const raw = await readRequestBody(request, COLLECTION_MAX_BYTES, "INPUT_TOO_LARGE");
        if (raw instanceof Response) return raw;
        const parsed = parseJSONBody(raw);
        const checked = collectionCommandSchema.safeParse(parsed?.payload);
        if (!parsed || !checked.success) return protocolError(400, "INVALID_REQUEST", "Collection command is invalid");
        body = JSON.stringify(checked.data);
        headers.set("Content-Type", "application/json");
        headers.set("Idempotency-Key", key);
      } else {
        if (!(await requestHasNoBody(request))) return protocolError(400, "INVALID_REQUEST", "Body is not allowed");
        if((action==="batch"||action==="history"||action==="history-detail"||action==="adopted-shein-preview"||action==="adopted-shein-draft")&&(request.headers.has("Idempotency-Key")||request.headers.has("content-encoding")))return protocolError(400,"INVALID_REQUEST","Collection read invalid");
        const allowed = action==="history"?new Set(["limit","before"]):action === "batches" || action === "items" || action === "own" ? new Set(["limit", "after", "keyword"]) : new Set<string>();
        for (const key of url.searchParams.keys()) {
          const values = url.searchParams.getAll(key);
          if (!allowed.has(key) || values.length !== 1 || values[0] === "") return protocolError(400, "INVALID_REQUEST", "Collection query is invalid");
          const value = values[0]!;
          if (key === "limit" && (!/^[1-9][0-9]*$/.test(value) || Number(value) > (action==="history"?20:100)) || key==="before"&&!collectionVersion.safeParse(value).success ||
              key === "after" && !isAcquisitionUUID(value) ||
              key === "keyword" && (new TextEncoder().encode(value).length > 80 || /[\0\r\n]/.test(value)))
            return protocolError(400, "INVALID_REQUEST", "Collection query is invalid");
        }
        query = url.search;
      }
    } else if (route.requestContract.startsWith("ai-")) {
      const action = route.requestContract.slice(3) as AIWorkbenchRoute;
      if (!authenticatedActorSubject || request.headers.get(EXPECTED_USER_ID_HEADER) !== authenticatedActorSubject)
        return protocolError(409, "IDENTITY_CONTEXT_CHANGED", "Identity context changed");
      const scopeOptions = action === "scope-options" || action === "task-scope-options";
      const listed = action === "conversation-list" || action === "conversation-read" || action === "project-plan-list" || action === "skill-authoring-list" || action === "task-list" || scopeOptions || action==="schedule-list"||action==="schedule-history";
      const titleRead=action==="shop-title-receipts" || action==="shop-title-receipt";
      if (action.startsWith("chat-gallery-") || titleRead) {
        const member=request.headers.get("X-Expected-Member-ID")??"";
        const org=request.headers.get("X-Expected-Organization-ID")??"";
        if(!/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/.test(member))return protocolError(400,"INVALID_REQUEST","Expected member is invalid");
        if(!org || headers.get("X-Requested-Organization-ID")!==org)return protocolError(409,"ORGANIZATION_CONTEXT_CHANGED","Organization context changed");
        headers.set("X-Expected-Member-ID",member);
        if(titleRead){
          const params=new URL(request.url).searchParams;
          const raw=params.get("connectionVersion");
          const choice=aiStoreChoice.safeParse({kind:"store",storeId:params.get("storeId"),
            scopeConfirmation:params.get("scopeConfirmation"),connectionVersion:Number(raw)});
          if(params.size!==3 || !choice.success || raw!==String(Number(raw)) ||
            request.headers.has("Idempotency-Key") || request.headers.has("content-encoding"))
            return protocolError(400,"INVALID_REQUEST","Invalid receipt lookup");
          query="?"+params.toString();
        } else if(action==="chat-gallery-zip") {
          const params=new URL(request.url).searchParams;
          const slots=gallerySelection(params.get("slots"));
          if(params.size!==1 || !slots)return protocolError(400,"INVALID_REQUEST","Image selection is invalid");
          query="?"+new URLSearchParams({slots:slots.join(",")}).toString();
        } else if(!hasExactNoQuery(request))return protocolError(400,"INVALID_REQUEST","Query is not allowed");
        if(request.method==="GET") {
          if(action==="chat-gallery-origin"&&(request.headers.has("Idempotency-Key")||request.headers.has("content-encoding")))
            return protocolError(400,"INVALID_REQUEST","Source lookup is not a write");
          if(!(await requestHasNoBody(request)))return protocolError(400,"INVALID_REQUEST","Body is not allowed");
        } else if(action==="chat-gallery-recover"){
          const assertion=validateSourceMutationBoundary(request,authenticatedActorSubject);
          if(assertion)return assertion;
          const key=readCanonicalUUIDHeader(request.headers,"Idempotency-Key");
          if(!key || key!==path[7] || !(await requestHasNoBody(request)))return protocolError(400,"INVALID_REQUEST","Recovery is invalid");
          headers.set("Idempotency-Key",key);
        } else {
          const assertion=validateSourceMutationBoundary(request,authenticatedActorSubject);
          if(assertion)return assertion;
          if(request.headers.get("content-type")!=="application/json" || request.headers.has("content-encoding"))
            return protocolError(400,"INVALID_REQUEST","Content type is invalid");
          const raw=await readRequestBody(request,16*1024,"INPUT_TOO_LARGE");
          if(raw instanceof Response)return raw;
          const parsed=parseJSONBody(raw);
          if(action==="chat-gallery-confirm"||action==="chat-gallery-storyboard-confirm"||action==="chat-gallery-retire-outline") {
            const checked=(action==="chat-gallery-confirm"?galleryConfirm:
              action==="chat-gallery-retire-outline"?gallerySave:galleryStoryboardConfirm).safeParse(parsed?.payload),key=readCanonicalUUIDHeader(request.headers,"Idempotency-Key");
            if(!checked.success || !key || key!==checked.data.actionId || action==="chat-gallery-retire-outline"&&key!==path[7])
              return protocolError(400,"INVALID_REQUEST","Review is invalid");
            headers.set("Idempotency-Key",key);
            body=JSON.stringify(checked.data);
          } else {
            const checked=galleryPreview.safeParse(parsed?.payload);
            if(!checked.success || request.headers.has("Idempotency-Key"))return protocolError(400,"INVALID_REQUEST","Preview is invalid");
            expectedGalleryPreviewRole=checked.data.edit.role;
            body=JSON.stringify(checked.data);
          }
          headers.set("Content-Type","application/json");
        }
      } else if(action==="subject-read"&&!hasExactNoQuery(request)){
        const params=new URL(request.url).searchParams, conversation=params.get("conversationId");
        if(path[2]!=="own_product"||params.size!==1||!conversation||!isAcquisitionUUID(conversation)||!(await requestHasNoBody(request)))
          return protocolError(400,"INVALID_REQUEST","Subject conversation query is invalid");
        query="?conversationId="+conversation;
      } else if (action === "project-plan-readiness") {
        const params = new URL(request.url).searchParams;
        const conversation = params.get("conversationId");
        if (!(await requestHasNoBody(request)) || (params.size !== 0 &&
          (params.size !== 1 || !conversation || !isAcquisitionUUID(conversation)))) {
          return protocolError(400, "INVALID_REQUEST", "Project plan readiness query is invalid");
        }
        if (conversation) query = `?conversationId=${conversation}`;
      } else if (listed) {
        if (!(await requestHasNoBody(request))) return protocolError(400, "INVALID_REQUEST", "Body is not allowed");
        const url = new URL(request.url);
        const allowed = action === "project-plan-list" ? new Set(["after"])
          : action === "skill-authoring-list" ? new Set(["purpose", "after"])
          : action === "conversation-read" ? new Set(["limit", "before", "prepare"])
          : action === "conversation-list" ? new Set(["limit", "after", "saved", "archived"])
          : scopeOptions ? new Set(["kind", "projectId", "storeId", "after"]) : action.startsWith("schedule-")?new Set(["limit","after",...(action==="schedule-list"?["kind"]:[])]):new Set(["limit", "after", "scopeKind", "projectId", "storeId"]);
        const selected = new URLSearchParams();
        for (const [name, value] of url.searchParams) {
          if (!allowed.has(name) || selected.has(name) || !value ||
            (name === "purpose" && value !== "chat-text" && value !== "product-title") ||
            (name === "prepare" && (value !== "send" || url.searchParams.has("before"))) ||
            (name === "limit" && (!/^[1-9][0-9]?$/.test(value) || Number(value) > 50)) ||
            (name === "after" && !(action === "conversation-list" ? /^[A-Za-z0-9_-]{32}$/.test(value) : scopeOptions || url.searchParams.has("scopeKind") ? /^[A-Za-z0-9_-]{1,512}$/.test(value) : isAcquisitionUUID(value))) ||
            ((name === "kind" || name === "scopeKind") && !(action==="schedule-list"&&name==="kind"?["product.content.localize","store.operating-daily-report"]:["all","general","project","store","unrecorded"]).includes(value)) ||
            ((name === "projectId" || name === "storeId") && !/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/.test(value)) ||
            ((name === "saved" || name === "archived") && value !== "true") ||
            (name === "before" && !/^[1-9][0-9]*$/.test(value))) return protocolError(400, "INVALID_REQUEST", "Query is invalid");
          selected.set(name, value);
        }
        if (selected.has("saved") && selected.has("archived")) return protocolError(400, "INVALID_REQUEST", "Query is invalid");
        query = selected.size ? `?${selected.toString()}` : "";
      } else {
        if (!hasExactNoQuery(request)) return protocolError(400, "INVALID_REQUEST", "Query is not allowed");
        if (action.startsWith("own-intake-") || request.headers.has("X-Expected-Member-ID") &&
            ["conversation-create","message","chat-turn-submit","store-route","confirm","confirm-receipt"].includes(action)) {
          const member=request.headers.get("X-Expected-Member-ID")??"";
          if(!/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/.test(member))return protocolError(400,"INVALID_REQUEST","Expected member is invalid");
          headers.set("X-Expected-Member-ID",member);
        }
        if (action === "goal-image-originals" || action === "goal-image-status" || action === "listing-reference-read" || action === "listing-goal-read" || action === "message-listing-read" || action === "own-intake-read" || action === "image-question-attachment" || action === "image-question-readiness" || action === "chat-turn-read" || action === "plain-reply-read" || action === "task-read" || action === "subject-read" || action==="schedule-read"||action==="schedule-availability" || request.method === "GET" && (action.startsWith("skill-authoring-") || action.startsWith("project-plan-"))) {
          if (!(await requestHasNoBody(request))) return protocolError(400, "INVALID_REQUEST", "Body is not allowed");
        } else {
          const assertion = validateSourceMutationBoundary(request, authenticatedActorSubject);
          if (assertion) return assertion;
          const targetRequest = action === "message-listing-target-save" || action === "message-listing-target-check";
          if (targetRequest || action.startsWith("own-intake-") || ["goal-image-adopt-original","goal-image-prepare","goal-image-confirm","goal-image-approve","listing-goal-select","message-listing-bind", "message-listing-action", "message-listing-recovery-confirm", "image-question-submit", "image-question-receipt", "chat-turn-submit", "project-plan-generate", "conversation-create", "message", "message-receipt", "store-route", "store-overview", "confirm", "confirm-receipt", "task-start", "task-resume", "task-review","task-restore-copy","task-restore-copy-receipt","schedule-create","schedule-receipt","schedule-edit","schedule-pause","schedule-resume","schedule-close","schedule-delete", "skill-authoring-start", "skill-authoring-save", "skill-authoring-save-package"].includes(action)) {
            const projectKey = action === "project-plan-generate" ? request.headers.get("Idempotency-Key") ?? "" : "";
            const key = action === "project-plan-generate"
              ? (isProjectPlanRequestKey(projectKey) ? projectKey : null)
              : readCanonicalUUIDHeader(request.headers, "Idempotency-Key");
            if (!key) return protocolError(400, "INVALID_REQUEST", "Idempotency-Key is invalid");
            headers.set("Idempotency-Key", key);
          }
          if (action === "task-review-receipt") {
            const key = readCanonicalUUIDHeader(request.headers, "Idempotency-Key");
            if (!key) return protocolError(400, "INVALID_REQUEST", "Original review key is required");
            headers.set("Idempotency-Key", key);
          }
          if (action === "conversation-metadata") {
            const revision = request.headers.get("If-Match") ?? "";
            if (!/^[1-9][0-9]*$/.test(revision)) return protocolError(400, "INVALID_REQUEST", "If-Match is invalid");
            headers.set("If-Match", revision);
          }
          if (["confirm", "confirm-receipt", "own-intake-open", "own-intake-continue", "message-listing-continue", "message-listing-recovery-preview", "chat-turn-recover", "task-start", "task-review", "task-review-receipt", "skill-authoring-recover-generation", "skill-authoring-save-recover"].includes(action)) {
            if (!(await requestHasNoBody(request))) return protocolError(400, "INVALID_REQUEST", "Body is not allowed");
          } else {
            if (request.headers.get("content-type") !== "application/json" || request.headers.has("content-encoding"))
              return protocolError(400, "INVALID_REQUEST", "Content type is invalid");
            const listingStage = action === "message-listing-action" ? messageListingStage.safeParse(path.at(-1)) : null;
            const bodyLimit = targetRequest ? 96 * 1024
              : action === "own-intake-proposal" ? 4*1024*1024
              : action === "own-intake-save" || action === "own-intake-shopify-preview" ? maximumOwnIntakeWire
              : action === "project-plan-generate" || action === "image-question-receipt" ? 50 * 1024
              : action === "image-question-submit" ? maximumChatImageWire
              : action === "chat-turn-submit" || action.startsWith("skill-authoring-") ? 96 * 1024
              : action === "schedule-receipt" ? 16 * 1024 + 256 : 16 * 1024;
            const raw = await readRequestBody(request, bodyLimit, "INPUT_TOO_LARGE");
            if (raw instanceof Response) return raw;
            const parsed = parseJSONBody(raw);
            const schema=action==="goal-image-adopt-original"?goalOriginalInput:action==="goal-image-prepare"?goalImagePrepare:action==="goal-image-confirm"?goalImageConfirm:action==="goal-image-approve"?goalImageApprove:action==="task-restore-copy"||action==="task-restore-copy-receipt"?restoreCopyBody:action==="message-listing-delivery"?deliveryQuery:action==="listing-goal-select"?listingGoalSelection:action === "message-listing-bind" ? messageListingBind : targetRequest ? messageListingActions.target : listingStage?.success ? messageListingActions[listingStage.data]
              : action === "listing-recheck" ? stoppedListingRecheckInput
              : action === "message-listing-confirm-content-main" ? recheckedMainConfirmationInput
              : action === "own-intake-proposal" ? proposalBody
              : action === "own-intake-shopify-preview" ? ownShopifyPreviewBody
              : action === "own-intake-save" ? ownIntakeSaveBody
              : action === "message-listing-recovery-confirm" ? shopifyChannelRecoveryConfirmation
              : action === "listing-reference-save" ? chatListingReferenceVersion : action === "project-plan-generate" ? projectPlanRequirement : action === "image-question-submit" ? aiChatImageBody : action==="image-question-receipt" ? aiChatImageCheck : action === "chat-turn-submit" ? aiChatTurnBody
              : action === "skill-authoring-start" ? aiAuthoringStart
              : action === "skill-authoring-save-package" ? aiAuthoringSavePackage
              : action === "skill-authoring-save" ? aiTitleSkillDraft
              : action === "skill-authoring-validate" ? aiAuthoringValidation

              : action === "schedule-receipt" ? aiScheduleReceiptInput
              : action==="schedule-quote"||action==="schedule-create"?aiScheduleInput:action==="schedule-edit"?aiScheduleEdit:action.startsWith("schedule-")?aiScheduleControl:action === "conversation-create" ? aiCreateRequest : action === "message" || action === "message-receipt" ? aiMessageBody : action === "store-route" ? aiStoreRouteBody : action === "store-overview" ? aiStoreOverviewBody : action === "conversation-metadata" ? aiMetadataBody : aiResumeBody;
            const valid = schema.safeParse(parsed?.payload);
            if (!parsed || !valid.success) return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
            if (action==="message-receipt" && (!valid.data || !("textSkill" in valid.data || "recentProductHistory" in valid.data || "useRecentProjectHistory" in valid.data)))
              return protocolError(400,"INVALID_REQUEST","Invalid message receipt");
            if(action==="goal-image-approve"&&(!valid.data||!("actionId" in valid.data)||valid.data.actionId!==headers.get("Idempotency-Key")))return protocolError(400,"INVALID_REQUEST","Approval key changed");
            body = JSON.stringify(valid.data);
            headers.set("Content-Type", "application/json");
            if (action==="message" && request.headers.get("Accept")===plainReplyEventStream &&
                typeof valid.data==="object" && valid.data && "plainReply" in valid.data && !("commerceGoalApproval" in valid.data) && !("commerceGoalRouteRevision" in valid.data)) {
              headers.set("Accept",plainReplyEventStream);
            }
          }
        }
      }
    } else switch (route.requestContract) {
      case "store-connection-applications":
      case "store-connection-read":
      case "store-connection-begin":
      case "store-connection-complete":
      case "store-connection-refresh":
      case "store-connection-query":
      case "store-connection-token":
      case "store-connection-disconnect": {
        if(!hasExactNoQuery(request) || request.headers.get(EXPECTED_USER_ID_HEADER) !== authenticatedActorSubject || !authenticatedActorSubject) return protocolError(409,"IDENTITY_CONTEXT_CHANGED","Identity context changed");
        if(route.requestContract === "store-connection-read" || route.requestContract === "store-connection-applications") {if(!(await requestHasNoBody(request)))return protocolError(400,"INVALID_REQUEST","Body is not allowed");break;}
        const assertion=validateSourceMutationBoundary(request,authenticatedActorSubject);if(assertion)return assertion;
        if(route.requestContract === "store-connection-begin" || route.requestContract === "store-connection-disconnect") {
          if(route.requestContract === "store-connection-disconnect" && !(await requestHasNoBody(request)))return protocolError(400,"INVALID_REQUEST","Body is not allowed");
          const key=readCanonicalUUIDHeader(request.headers,"Idempotency-Key"),match=readIfMatchHeader(request.headers);
          if(!key||!match)return protocolError(400,"INVALID_REQUEST","Required header is invalid");
          headers.set("Idempotency-Key",key);headers.set("If-Match",match);
          if(route.requestContract==="store-connection-begin") {
            if(request.headers.get("content-type")!=="application/json" || request.headers.has("content-encoding"))return protocolError(400,"INVALID_REQUEST","Invalid content type");
            const raw=await readRequestBody(request,1024);if(raw instanceof Response)return raw;
            const parsed=parseJSONBody(raw),valid=officialConnectionStartSchema.safeParse(parsed?.payload);
            if(!parsed||!valid.success)return protocolError(400,"INVALID_REQUEST","Invalid application choice");
            body=JSON.stringify(valid.data);headers.set("Content-Type","application/json");
          }
          break;
        }
        if(request.headers.has("Idempotency-Key")||request.headers.has("If-Match")||request.headers.get("content-type") !== "application/json"||request.headers.has("content-encoding"))return protocolError(400,"INVALID_REQUEST","Request is invalid");
        const raw=await readRequestBody(request,8192);if(raw instanceof Response)return raw;const parsed=parseJSONBody(raw);
        const valid=(route.requestContract === "store-connection-refresh" ? officialConnectionRefreshSchema:route.requestContract === "store-connection-query" ? officialConnectionQuerySchema:route.requestContract === "store-connection-token" ? officialConnectionInstallSchema:officialConnectionCompleteSchema).safeParse(parsed?.payload);
        if(!parsed||!valid.success)return protocolError(400,"INVALID_REQUEST","Request is invalid");body=JSON.stringify(valid.data);headers.set("Content-Type","application/json");break;
      }
      case "product-agent-model-preview":
      case "product-agent-start":
      case "product-agent-read":
      case "product-agent-resume":
      case "product-agent-review": {
        if(!hasExactNoQuery(request))return protocolError(400,"INVALID_REQUEST","Query is not allowed");
        const actor=request.headers.get(EXPECTED_USER_ID_HEADER);
        if(!actor || actor!==authenticatedActorSubject)return protocolError(409,"IDENTITY_CONTEXT_CHANGED","Identity context changed");
        if(route.requestContract==="product-agent-read") {if(!(await requestHasNoBody(request)))return protocolError(400,"INVALID_REQUEST","Body is not allowed");break;}
        const assertion=validateSourceMutationBoundary(request,authenticatedActorSubject);if(assertion)return assertion;
        if(request.headers.get("content-type")!=="application/json" || request.headers.has("content-encoding"))return protocolError(400,"INVALID_REQUEST","Invalid content type");
        const raw=await readRequestBody(request,16384,"INPUT_TOO_LARGE");if(raw instanceof Response)return raw;
        const parsed=parseJSONBody(raw);
        const preview = route.requestContract === "product-agent-model-preview";
        if (preview && request.headers.has("Idempotency-Key")) return protocolError(400,"INVALID_REQUEST","Unexpected request key");
        const schema = preview ? agentModelInputSchema(path[0]==="collections",path[4]==="content-agent")
          : route.requestContract==="product-agent-start" ? (ownAgentPath(path)?ownContentStartRequestSchema:path[4]==="content-agent"?contentAgentStartRequestSchema:agentStartRequestSchema)
          : route.requestContract==="product-agent-resume" ? agentResumeRequestSchema : agentEmptyRequestSchema;
        const valid = schema.safeParse(parsed?.payload);
        if(!parsed || !valid.success)return protocolError(400,"INVALID_REQUEST","Invalid Agent request");
        if(route.requestContract==="product-agent-start") {const key=request.headers.get("Idempotency-Key")??"";if(!isAcquisitionUUID(key))return protocolError(400,"INVALID_REQUEST","Invalid request key");headers.set("Idempotency-Key",key);}
        body=JSON.stringify(valid.data);headers.set("Content-Type","application/json");break;
      }
      case "product-acquisition-plan-list":
      case "product-acquisition-plan-create":
      case "product-acquisition-plan-read":
      case "product-acquisition-plan-by-key":
      case "product-acquisition-plan-advance":
      case "product-acquisition-plan-rules":
      case "product-acquisition-plan-mutate-rule": {
        if(route.requestContract==="product-acquisition-plan-list"){
          const requested=new URL(request.url);
          const parameters=requested.searchParams;
          if([...parameters.keys()].some(key=>key!=="after")||parameters.has("after")&&(parameters.getAll("after").length!==1||!isAcquisitionUUID(parameters.get("after")!)))return protocolError(400,"INVALID_REQUEST","Invalid cursor");
          query=requested.search;
        }else if(!hasExactNoQuery(request))return protocolError(400,"INVALID_REQUEST","Query is not allowed");
        const actor=request.headers.get(EXPECTED_USER_ID_HEADER);
        if(!actor||actor!==authenticatedActorSubject)return protocolError(409,"IDENTITY_CONTEXT_CHANGED","Identity context changed");
        const action=route.requestContract.slice(25) as PlanRoute;
        if(request.method==="GET"){
          if(!(await requestHasNoBody(request)))return protocolError(400,"INVALID_REQUEST","Request body is invalid");
          break;
        }
        const boundary=validateSourceMutationBoundary(request,authenticatedActorSubject);if(boundary)return boundary;
        if(request.headers.get("content-type")!=="application/json"||request.headers.has("content-encoding"))return protocolError(400,"INVALID_REQUEST","Content-Type is invalid");
        const key=request.headers.get("Idempotency-Key")??"";
        if(action!=="advance"&&!isAcquisitionUUID(key))return protocolError(400,"INVALID_REQUEST","Idempotency-Key is invalid");
        const raw=await readRequestBody(request,65536,"SOURCE_TOO_LARGE");if(raw instanceof Response)return raw;
        const parsed=parseJSONBody(raw),checked=planRequestSchema(action)?.safeParse(parsed?.payload);
        if(!parsed||!checked?.success)return protocolError(400,"INVALID_REQUEST","Request body is invalid");
        body=JSON.stringify(checked.data);headers.set("Content-Type","application/json");
        if(action!=="advance")headers.set("Idempotency-Key",key);
        break;
      }
      case "browser-capture-create":
      case "browser-capture-verify":
      case "browser-capture-by-key":
      case "browser-capture-read":
      case "product-acquisition-create":
      case "product-acquisition-verify":
      case "product-acquisition-read":
      case "product-acquisition-product": {
        if (!hasExactNoQuery(request)) return protocolError(400, "INVALID_REQUEST", "Query is not allowed");
        const assertedActor = request.headers.get(EXPECTED_USER_ID_HEADER);
        if (!assertedActor || !isSafeOrganizationId(assertedActor) || assertedActor !== authenticatedActorSubject) {
          return protocolError(409, "IDENTITY_CONTEXT_CHANGED", "Identity context changed");
        }
        if (route.requestContract === "browser-capture-by-key") {
          const assertion = validateSourceMutationBoundary(request, authenticatedActorSubject, true);
          if (assertion) return assertion;
          if (!(await requestHasNoBody(request))) return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
          break;
        }
        if (route.requestContract === "product-acquisition-read" || route.requestContract === "product-acquisition-product" || route.requestContract === "browser-capture-read") {
          if (!(await requestHasNoBody(request))) return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
          break;
        }
        const assertion = validateSourceMutationBoundary(request, authenticatedActorSubject);
        if (assertion) return assertion;
        if (request.headers.get("content-type") !== "application/json" || request.headers.has("content-encoding")) {
          return protocolError(400, "INVALID_REQUEST", "Content-Type or encoding is invalid");
        }
        const key = request.headers.get("Idempotency-Key") ?? "";
        if (!isAcquisitionUUID(key)) return protocolError(400, "INVALID_REQUEST", "Idempotency-Key is invalid");
        const browser = route.requestContract.startsWith("browser-capture-");
        const raw = await readRequestBody(request, browser ? BROWSER_CAPTURE_MAX_BYTES : ACQUISITION_BODY_MAX_BYTES, "SOURCE_TOO_LARGE");
        if (raw instanceof Response) return raw;
        const parsed = parseJSONBody(raw);
        const validated = browser ? browserCaptureSchema.safeParse(parsed?.payload) : acquisitionRequestSchema.safeParse(parsed?.payload);
        if (!parsed || !validated.success) return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
        body = browser ? parsed.text : JSON.stringify(validated.data);
        headers.set("Content-Type", "application/json"); headers.set("Idempotency-Key", key);
        break;
      }
      case "acquisition-image-candidates":
      case "acquisition-image-start":
      case "acquisition-image-read":
      case "acquisition-image-approve": {
        if (!hasExactNoQuery(request)) return protocolError(400, "INVALID_REQUEST", "Query is not allowed");
        const assertedActor = request.headers.get(EXPECTED_USER_ID_HEADER);
        if (!assertedActor || !isSafeOrganizationId(assertedActor) || assertedActor !== authenticatedActorSubject) {
          return protocolError(409, "IDENTITY_CONTEXT_CHANGED", "Identity context changed");
        }
        if (route.requestContract === "acquisition-image-candidates" || route.requestContract === "acquisition-image-read") {
          if (!(await requestHasNoBody(request))) return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
          break;
        }
        const assertion = validateSourceMutationBoundary(request, authenticatedActorSubject);
        if (assertion) return assertion;
        if (request.headers.get("content-type") !== "application/json" || request.headers.has("content-encoding")) {
          return protocolError(400, "INVALID_REQUEST", "Content-Type or encoding is invalid");
        }
        const raw = await readRequestBody(request, ACQUISITION_BODY_MAX_BYTES, "INPUT_TOO_LARGE");
        if (raw instanceof Response) return raw;
        const parsed = parseJSONBody(raw);
        if (!parsed) return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
        const schema = route.requestContract === "acquisition-image-start" ? mainImageStartRequestSchema : mainImageApprovalRequestSchema;
        const validated = schema.safeParse(parsed.payload);
        if (!validated.success || parsed.root.children?.length !== Object.keys(validated.data).length) return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
        if (route.requestContract === "acquisition-image-start") {
          const key = request.headers.get("Idempotency-Key") ?? "";
          if (!isAcquisitionUUID(key)) return protocolError(400, "INVALID_REQUEST", "Idempotency-Key is invalid");
          headers.set("Idempotency-Key", key);
        }
        body = JSON.stringify(validated.data);
        headers.set("Content-Type", "application/json");
        break;
      }
      case "context-get":
        break;
      case "store-list": {
        const parsedQuery = parseStoreListQuery(new URL(request.url).searchParams);
        if (parsedQuery === null) {
          return protocolError(400, "INVALID_REQUEST", "Query is invalid");
        }
        query = parsedQuery ? `?${parsedQuery}` : "";
        break;
      }
      case "store-create": {
        if (!hasNoQuery(request)) {
          return protocolError(400, "INVALID_REQUEST", "Query is not allowed");
        }
        const idempotencyKey = readCanonicalUUIDHeader(
          request.headers,
          "Idempotency-Key",
        );
        if (!idempotencyKey) {
          return protocolError(400, "INVALID_REQUEST", "Idempotency-Key is invalid");
        }
        const rawBody = await readRequestBody(request, STORE_REQUEST_BODY_MAX_BYTES);
        if (rawBody instanceof Response) return rawBody;
        const payload = parseStoreBody(rawBody, "create");
        if (!payload) {
          return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
        }
        body = JSON.stringify(payload);
        headers.set("Content-Type", "application/json");
        headers.set("Idempotency-Key", idempotencyKey);
        break;
      }
      case "store-update": {
        if (!hasNoQuery(request)) {
          return protocolError(400, "INVALID_REQUEST", "Query is not allowed");
        }
        const ifMatch = readIfMatchHeader(request.headers);
        if (!ifMatch) {
          return protocolError(400, "INVALID_REQUEST", "If-Match is invalid");
        }
        const rawBody = await readRequestBody(request, STORE_REQUEST_BODY_MAX_BYTES);
        if (rawBody instanceof Response) return rawBody;
        const payload = parseStoreBody(rawBody, "update");
        if (!payload) {
          return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
        }
        body = JSON.stringify(payload);
        headers.set("Content-Type", "application/json");
        headers.set("If-Match", ifMatch);
        break;
      }
      case "store-delete": {
        if (!hasNoQuery(request) || !(await requestHasNoBody(request))) {
          return protocolError(400, "INVALID_REQUEST", "Request is invalid");
        }
        const idempotencyKey = readCanonicalUUIDHeader(
          request.headers,
          "Idempotency-Key",
        );
        const ifMatch = readIfMatchHeader(request.headers);
        if (!idempotencyKey || !ifMatch) {
          return protocolError(400, "INVALID_REQUEST", "Required header is invalid");
        }
        headers.set("Idempotency-Key", idempotencyKey);
        headers.set("If-Match", ifMatch);
        break;
      }
      case "store-enable":
      case "store-disable":
      {
        if (!hasNoQuery(request) || !(await requestHasNoBody(request))) {
          return protocolError(400, "INVALID_REQUEST", "Request is invalid");
        }
        const ifMatch = readIfMatchHeader(request.headers);
        if (!ifMatch) {
          return protocolError(400, "INVALID_REQUEST", "If-Match is invalid");
        }
        headers.set("If-Match", ifMatch);
        break;
      }
      case "store-service-activate":
      case "store-service-renew":
      case "store-service-reactivate": {
        const assertion=validateSourceMutationBoundary(request,authenticatedActorSubject);if(assertion)return assertion;
        if (!hasNoQuery(request)) {
          return protocolError(400, "INVALID_REQUEST", "Query is not allowed");
        }
        const idempotencyKey = readCanonicalUUIDHeader(
          request.headers,
          "Idempotency-Key",
        );
        const ifMatch = readIfMatchHeader(request.headers);
        if (!idempotencyKey || !ifMatch) {
          return protocolError(400, "INVALID_REQUEST", "Required header is invalid");
        }
        const rawBody = await readRequestBody(request, STORE_REQUEST_BODY_MAX_BYTES);
        if (rawBody instanceof Response) return rawBody;
        const action = route.requestContract.slice("store-service-".length) as
          | "activate"
          | "renew"
          | "reactivate";
        const payload = parseServiceLifecycleBody(rawBody, action);
        if (!payload) {
          return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
        }
        body = JSON.stringify(payload);
        headers.set("Content-Type", "application/json");
        headers.set("Idempotency-Key", idempotencyKey);
        headers.set("If-Match", ifMatch);
        break;
      }
      case "store-get":
        if (!hasNoQuery(request)) {
          return protocolError(400, "INVALID_REQUEST", "Query is not allowed");
        }
        break;
      case "source-account-list": {
        if (!(await requestHasNoBody(request))) {
          return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
        }
        const parsedQuery = parseSourceAccountListQuery(request.url);
        if (parsedQuery === null) {
          return protocolError(400, "INVALID_REQUEST", "Query is invalid");
        }
        query = `?${parsedQuery}`;
        break;
      }
      case "source-account-detail":
        if (!hasExactNoQuery(request) || !(await requestHasNoBody(request))) {
          return protocolError(400, "INVALID_REQUEST", "Request is invalid");
        }
        break;
      case "source-account-create": {
        const assertion = validateSourceMutationBoundary(
          request,
          authenticatedActorSubject,
        );
        if (assertion) return assertion;
        if (!hasExactNoQuery(request)) {
          return protocolError(400, "INVALID_REQUEST", "Query is not allowed");
        }
        if (request.headers.get("content-type") !== "application/json") {
          return protocolError(400, "INVALID_REQUEST", "Content-Type is invalid");
        }
        const idempotencyKey = readSourceAccountOperationHeader(
          request.headers,
          "Idempotency-Key",
        );
        if (!idempotencyKey) {
          return protocolError(400, "INVALID_REQUEST", "Idempotency-Key is invalid");
        }
        const rawBody = await readRequestBody(
          request,
          SOURCE_ACCOUNT_REQUEST_BODY_MAX_BYTES,
          "INPUT_TOO_LARGE",
        );
        if (rawBody instanceof Response) return rawBody;
        const payload = parseSourceAccountCreateBody(rawBody);
        if (!payload) {
          return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
        }
        body = JSON.stringify(payload);
        headers.set("Content-Type", "application/json");
        headers.set("Idempotency-Key", idempotencyKey);
        break;
      }
      case "source-account-enable":
      case "source-account-disable": {
        const assertion = validateSourceMutationBoundary(
          request,
          authenticatedActorSubject,
        );
        if (assertion) return assertion;
        if (!hasExactNoQuery(request) || !(await requestHasNoBody(request))) {
          return protocolError(400, "INVALID_REQUEST", "Request is invalid");
        }
        const idempotencyKey = readSourceAccountOperationHeader(
          request.headers,
          "Idempotency-Key",
        );
        const ifMatch = readSourceAccountIfMatch(request.headers);
        if (!idempotencyKey || !ifMatch) {
          return protocolError(400, "INVALID_REQUEST", "Required header is invalid");
        }
        headers.set("Idempotency-Key", idempotencyKey);
        headers.set("If-Match", ifMatch);
        break;
      }
    }
  }

  return {
    url: `${getServiceRoot()}/workbench/${route.upstreamPath}${query}`,
    init: {
      method: request.method.toUpperCase(),
      headers,
      body,
      cache: "no-store",
    },
    responseContract: route.responseContract,
    expectedStoreId:route.requestContract==="ai-conversation-read"?JSON.stringify([path[2],headers.get("X-Requested-Organization-ID"),authenticatedActorSubject]):
      route.requestContract==="ai-goal-image-adopt-original"?headers.get("Idempotency-Key")??undefined:
      route.requestContract==="ai-shop-title-receipt"?path[4]:
      route.requestContract==="ai-chat-gallery-preview"?expectedGalleryPreviewRole:
      route.requestContract==="ai-chat-gallery-retire-outline"&&typeof body==="string"?path[7]+":"+JSON.parse(body).basisDigest:
      (route.requestContract==="ai-chat-gallery-status"||route.requestContract==="ai-chat-gallery-recover")?path[7]:(route.requestContract==="ai-chat-gallery-confirm"||route.requestContract==="ai-chat-gallery-storyboard-confirm")?headers.get("Idempotency-Key")??undefined:route.requestContract==="ai-chat-gallery-image"?path[9]:route.requestContract==="ai-chat-gallery-origin"?path[7]+":"+path[9]:route.requestContract==="ai-message-listing-delivery"&&typeof body==="string"?body:analysisContract?JSON.stringify(analysisBinding(path,headers.get("Idempotency-Key")??undefined)):route.requestContract==="ai-subject-read"?`${path[2]}:${path[3]}${query?":gaps":""}`: imageSetContract ? JSON.stringify(imageSetResponseBinding(path,route.requestContract.slice(10) as ImageSetRoute,route.requestContract==="image-set-delivery-confirm"&&typeof body==="string"?JSON.parse(body).actionId:undefined)) : expectedCollectionMedia ?? (
      route.requestContract.startsWith("supply-amazon-")&&typeof body==="string"?body:
      route.requestContract==="supply-shopify-draft-media-confirm"?headers.get("Idempotency-Key")??undefined:
      route.requestContract.startsWith("supply-shein-")&&route.requestContract!=="supply-shein-completion-preview"&&route.requestContract!=="supply-shein-sales-mapping-preview"&&typeof body==="string"?JSON.stringify({...JSON.parse(body),key:headers.get("Idempotency-Key")??JSON.parse(body).key}):
      route.requestContract==="supply-local-context"?`${new URL(request.url).searchParams.get("sourceId")}:${new URL(request.url).searchParams.get("completionRecordId")}:${new URL(request.url).searchParams.get("revision")}`:
      route.requestContract==="supply-color-split-list"?`${path[2]}:${path[4]}`:
 route.requestContract==="supply-color-split-family"?`${path[2]}:${path[4]}`:
 ["supply-color-split-preview","supply-create-color-split","supply-shopify-draft-media-preview","supply-shopify-channel-delivery","supply-shopify-channel-preview","supply-shopify-channel-confirm","supply-shopify-channel-result"].includes(route.requestContract)&&typeof body==="string"?body:
 (route.requestContract==="supply-shein-completion-preview"||route.requestContract==="supply-shein-sales-mapping-preview")&&typeof body==="string"?body:
      route.requestContract.startsWith("supply-materials-")?`${path[2]}:${path[5]??request.headers.get("Idempotency-Key")??(typeof body==="string"?JSON.parse(body).requestKey:"")}`:
      route.requestContract==="product-acquisition-plan-read"||route.requestContract==="product-acquisition-plan-advance"?path[3]:
      ["supply-cancel-upload-plan","supply-upload-plan","supply-upload-plan-preview","supply-continue-upload-plan","supply-upload-plan-command"].includes(route.requestContract)?path[2]:
      reviewHandshake?JSON.stringify([path[2],path[4],typeof body==="string"?JSON.parse(body):path[8]??path[7]??null,headers.get("Idempotency-Key")]):
      route.requestContract==="supply-walmart-copy-draft"?`${path[2]}:${path[4]}:`:
      route.requestContract==="supply-save-walmart-copy-draft"?`${path[2]}:${path[4]}:${headers.get("Idempotency-Key")}`:
      route.requestContract==="supply-walmart-copy-draft-command"?`${path[2]}:${path[4]}:${path[6]}`:
      route.requestContract==="supply-shopify-history"?path[2]:
      route.requestContract==="supply-walmart-text-preview"?`${path[2]}:${path[4]}`:
      route.requestContract==="supply-completion-history"?`${path[2]}:${new URL(request.url).searchParams.get("before")??0}:${new URL(request.url).searchParams.get("limit")??20}`:
      route.requestContract==="supply-completion-history-detail"?`${path[2]}:${path[5]}`:
      (route.requestContract==="supply-target"||route.requestContract==="supply-publication"||route.requestContract==="supply-publication-status") ? `${path[2]}:${path[4]}` :
      ["supply-product-inputs","supply-item-completion-drafts","supply-completion-draft","supply-completion-drafts","supply-source","supply-preparation","supply-record","supply-operation","supply-ensure","supply-cancel"].includes(route.requestContract) ? (["supply-preparation","supply-completion-drafts"].includes(route.requestContract)?path[1]:path[2]) :
      route.requestContract === "collection-detail" || route.requestContract === "collection-batch" ? path[2] :
      route.requestContract === "collection-history" ? path[2] :
      route.requestContract === "collection-history-detail" || route.requestContract === "collection-adopted-shein-preview" || route.requestContract === "collection-adopted-shein-draft" || route.requestContract === "collection-save-adopted-shein-draft" ? `${path[2]}:${path[4]}` :
      route.requestContract === "product-agent-model-preview" ? undefined :
      route.requestContract.startsWith("product-agent-") ? (ownAgentPath(path)?path[5]??request.headers.get("Idempotency-Key")??undefined:path[6]??request.headers.get("Idempotency-Key")??undefined) :
      (route.requestContract === "acquisition-image-candidates") ? path[3] :
      (route.requestContract === "acquisition-image-read" || route.requestContract === "acquisition-image-approve") ? path[6] :
      (route.requestContract === "product-acquisition-read" || route.requestContract === "product-acquisition-product" || route.requestContract === "browser-capture-read") ? path[3] :
      route.responseContract === "store-item" ||
      route.responseContract === "store-delete" ||
      route.responseContract === "store-service-lifecycle" ||
      route.responseContract === "source-account-detail" ||
      route.responseContract === "source-account-mutation"
        ? path[1]
        : undefined),
    requestId,
    shopifyDraftConfirmation: route.requestContract==="ai-message-listing-action" && path[6]==="draft",
    sourceMutation: multiStoreMetrics || route.requestContract === "ai-message-receipt" || route.requestContract === "ai-image-question-receipt" ? false :
      (catalogContract && request.method==="POST") ||
      (route.requestContract.startsWith("product-acquisition-plan-")&&request.method==="POST") ||
      (imageSetContract && request.method==="POST" && route.requestContract!=="image-set-preview" && route.requestContract!=="image-set-delivery-preview" && route.requestContract!=="image-set-delivery-plan" && route.requestContract!=="image-set-requirements") ||
      (supplyContract && route.requestContract!=="supply-prepare-walmart-copy-review" && supplyMutates(route.requestContract.slice(7) as SupplyRoute)) ||
      route.requestContract === "collection-command" || route.requestContract === "collection-media-upload" || route.requestContract === "collection-save-adopted-shein-draft" ||
      (route.requestContract.startsWith("ai-") && request.method!=="GET" && route.requestContract!=="ai-chat-gallery-preview" && route.requestContract!=="ai-schedule-quote" && route.requestContract!=="ai-schedule-receipt" && route.requestContract!=="ai-task-review-receipt" && route.requestContract!=="ai-task-restore-copy-receipt" && route.requestContract!=="ai-message-listing-delivery") ||
      (route.requestContract.startsWith("store-connection-") && route.requestContract !== "store-connection-read" && route.requestContract !== "store-connection-applications") ||
      route.requestContract.startsWith("store-service-") ||
      (route.requestContract.startsWith("product-agent-") && (analysisContract?request.method==="POST":route.requestContract!=="product-agent-read" && route.requestContract!=="product-agent-model-preview")) ||
      route.requestContract === "browser-capture-create" ||
      route.requestContract === "browser-capture-verify" ||
      route.requestContract === "browser-capture-by-key" ||
      route.requestContract === "product-acquisition-create" ||
      route.requestContract === "product-acquisition-verify" ||
      route.requestContract === "acquisition-image-start" ||
      route.requestContract === "acquisition-image-approve" ||
      route.requestContract === "source-account-create" ||
      route.requestContract === "source-account-enable" ||
      route.requestContract === "source-account-disable",
  };
}

export async function buildWorkbenchBrowserResponse(
  upstream: Response,
  contract: WorkbenchResponseContract = "context",
  expectedStoreId?: string,
  options: {
    sourceMutation?: boolean;
    shopifyDraftConfirmation?: boolean;
    requestId?: string;
    signal?: AbortSignal;
    plainStreamEnd?: (abortUpstream: boolean) => void;
  } = {},
) {
  if (isPlainReplyEventStream(upstream)) {
    if (contract==="ai-message" && options.sourceMutation && options.plainStreamEnd &&
        upstream.status===200 && upstream.body && !upstream.headers.has("content-encoding")) {
      return new NextResponse(validatePlainReplyStream(upstream.body,options.signal,options.plainStreamEnd),
        {status:200,headers:plainReplyEventHeaders});
    }
    void upstream.body?.cancel().catch(()=>undefined);
    return protocolError(options.sourceMutation?503:502,options.sourceMutation?"OUTCOME_UNKNOWN":"DEPENDENCY_UNAVAILABLE",
      "Chat stream was not negotiated", options.requestId ?? "");
  }
  const planContract=contract.startsWith("product-acquisition-plan-");
  const acquisitionContract = planContract || contract === "product-acquisition" || contract === "product-acquisition-product";
  const imageSetContract=contract.startsWith("image-set-");
  const imageContract = imageSetContract || contract.startsWith("acquisition-image-");
  const agentContract = contract.startsWith("product-agent-");
  const aiContract = contract.startsWith("ai-");
  const collectionContract = contract.startsWith("collection-");
  const supplyContract=contract.startsWith("supply-");
  const sourceContract = contract.startsWith("source-account-") || acquisitionContract;
  const invalidSource = () =>
    acquisitionContract
      ? protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "INVALID_UPSTREAM_RESPONSE", "Product acquisition response is unavailable", options.requestId ?? "")
      : sourceProtocolFailure(Boolean(options.sourceMutation), options.requestId ?? "");
  if (upstream.ok && (contract==="ai-chat-gallery-preview" || contract==="ai-chat-gallery-image" || contract==="ai-chat-gallery-zip")) {
    const preview=contract==="ai-chat-gallery-preview",zip=contract==="ai-chat-gallery-zip",type=zip?"application/zip":"image/png";
    try {
      if(upstream.status!==200 || upstream.headers.get("content-type")!==type || upstream.headers.has("content-encoding"))throw new InvalidUpstreamBodyError();
      const sha=galleryDigest.parse(upstream.headers.get("X-Chat-Gallery-SHA256"));
      const length=readContentLength(upstream.headers);
      if(length===null || length<1 || length>(zip?galleryZipLimit:galleryFileLimit))throw new InvalidUpstreamBodyError();
      const headers=new Headers({"Content-Type":type,"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff","X-Chat-Gallery-SHA256":sha});
      if(preview) {
        headers.set("X-Chat-Gallery-Preview",galleryDigest.parse(upstream.headers.get("X-Chat-Gallery-Preview")));
        const frame=upstream.headers.get(galleryPhotoFrameHeader);
        if(frame!==null){
          if(expectedStoreId!=="benefits")throw new InvalidUpstreamBodyError();
          const {x,y,width,height}=galleryPhotoFrame.parse(frame);
          headers.set(galleryPhotoFrameHeader,[x,y,width,height].join(","));
        }
      } else {
        const name=zip?galleryArchiveName:galleryFilename(galleryRole.parse(expectedStoreId));
        if(upstream.headers.get("Content-Disposition")!=='attachment; filename="'+name+'"')throw new InvalidUpstreamBodyError();
        headers.set("Content-Disposition",'attachment; filename="'+name+'"');
      }
      const data=await readBodyWithinLimit(upstream.body,length,undefined,options.signal);
      if(data.length!==length || createHash("sha256").update(data).digest("hex")!==sha)throw new InvalidUpstreamBodyError();
      headers.set("X-Chat-Gallery-Bytes",String(data.length));
      headers.set("Content-Length",String(data.length));
      return new NextResponse(new Uint8Array(data),{headers});
    } catch {
      void upstream.body?.cancel().catch(()=>undefined);
      return protocolError(502,"DEPENDENCY_UNAVAILABLE","Image file is unavailable",options.requestId??"");
    }
  }
  if ((contract === "image-set-delivery-preview" || contract === "image-set-delivery-download") && upstream.ok) {
    const preview = contract === "image-set-delivery-preview";
    const type = preview ? "image/png" : "application/zip";
    try {
      if (upstream.status !== 200 || upstream.headers.get("content-type") !== type || upstream.headers.has("content-encoding")) throw new InvalidUpstreamBodyError();
      const headers = new Headers({"Content-Type":type,"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"});
      let limit = deliveryFileLimit;
      if (preview) {
        for (const name of ["X-Image-Delivery-SHA256","X-Image-Delivery-Preview"]) {
          const value = deliveryDigest.parse(upstream.headers.get(name));
          headers.set(name,value);
        }
      } else {
        headers.set("Content-Disposition",'attachment; filename="product-images.zip"');
        const spec = deliveryResponseSpec(upstream.headers);
        if (!spec) throw new InvalidUpstreamBodyError();
        limit = deliveryArchiveLimitFor(spec);
        if (upstream.headers.has(deliverySpecHeader)) headers.set(deliverySpecHeader, spec);
      }
      const length = readContentLength(upstream.headers);
      if (length === null || length < 1 || length > limit) throw new InvalidUpstreamBodyError();
      const data = await readBodyWithinLimit(upstream.body,length,undefined,options.signal);
      if (data.length !== length) throw new InvalidUpstreamBodyError();
      headers.set("Content-Length",String(data.length));
      return new NextResponse(new Uint8Array(data),{headers});
    } catch {
      void upstream.body?.cancel().catch(() => undefined);
      return protocolError(502,"DEPENDENCY_UNAVAILABLE","Image file is unavailable",options.requestId??"");
    }
  }
  if ((contract === "ai-image-question-attachment" || contract === "image-set-originals" || contract === "product-agent-image-analysis-preview") && upstream.ok) {
    const managedOriginal = contract === "image-set-originals";
    const type = upstream.headers.get("content-type");
    try {
      if(upstream.status!==200 || type!=="image/png"&&type!=="image/jpeg") throw new InvalidUpstreamBodyError();
      const data = await readBodyWithinLimit(upstream.body, managedOriginal ? 3 * 1024 * 1024 : maximumChatImageBytes, undefined, options.signal);
      if (!data.length) throw new InvalidUpstreamBodyError();
      return new NextResponse(new Uint8Array(data),{headers:{"Content-Type":type,"Cache-Control":"private, no-store","X-Content-Type-Options":"nosniff"}});
    } catch {
      return protocolError(502,"DEPENDENCY_UNAVAILABLE","Image is unavailable",options.requestId??"");
    }
  }
  let body: Uint8Array;
  try {
    if (
      (supplyContract || sourceContract || imageContract || agentContract || aiContract || collectionContract) &&
      !/^application\/json(?:\s*;|$)/i.test(
        upstream.headers.get("content-type") ?? "",
      )
    ) {
      void upstream.body?.cancel().catch(() => undefined);
      throw new InvalidUpstreamBodyError();
    }
    const responseLimit = imageSetContract ? 2*1024*1024 : supplyContract ? SUPPLY_MAX_BYTES : collectionContract ? contract === "collection-detail" || contract === "collection-history-detail" ? COLLECTION_DETAIL_RESPONSE_MAX_BYTES : COLLECTION_MAX_BYTES : aiContract ? contract==="ai-conversation-read"?maximumConversationReadResponseBytes:256*1024 : (acquisitionContract || imageContract || agentContract) ? ACQUISITION_RESPONSE_MAX_BYTES : sourceContract
      ? SOURCE_ACCOUNT_RESPONSE_MAX_BYTES
      : UPSTREAM_RESPONSE_MAX_BYTES;
    const contentLength = readContentLength(upstream.headers);
    if (contentLength !== null && contentLength > responseLimit) {
      void upstream.body?.cancel().catch(() => undefined);
      throw new BodyTooLargeError();
    }
    body = await readBodyWithinLimit(
      upstream.body,
      responseLimit,
      undefined,
      options.signal,
    );
  } catch {
    if (supplyContract) return protocolError(options.sourceMutation?503:502,options.sourceMutation?"OUTCOME_UNKNOWN":"DEPENDENCY_UNAVAILABLE","Supply response unavailable",options.requestId??"");
    if (collectionContract) return protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE", "Collection response unavailable", options.requestId ?? "");
    if (aiContract) return protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE", "AI Workbench response unavailable", options.requestId ?? "");
    if(agentContract)return protocolError(options.sourceMutation?503:502,options.sourceMutation?"OUTCOME_UNKNOWN":"DEPENDENCY_UNAVAILABLE","Agent response unavailable",options.requestId??"");
    if (sourceContract) return invalidSource();
    if (imageContract) return protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE", "Image response is unavailable", options.requestId ?? "");
    return protocolError(
      502,
      "DEPENDENCY_UNAVAILABLE",
      "Workbench upstream response is unavailable",
    );
  }

  const parsedBody = parseJSONBody(body);
  const payload = parsedBody?.payload ?? null;
  if (contract.startsWith("google-") || contract.startsWith("meta-")) {
    const action = contract.slice(7) as GoogleAction;
    const spec = contract.startsWith("meta-") ? metaContracts[contract.slice(5) as MetaAction] : googleContracts[action];
    const checked = spec.response.safeParse(payload);
    if (upstream.status === 200 && checked.success) return new NextResponse(JSON.stringify(checked.data), {status:200,headers:safeJSONHeaders()});
    const code = typeof payload?.code === "string" ? payload.code : "";
    const permitted = new Set(["INVALID_REQUEST","AUTHENTICATION_REQUIRED","PERMISSION_DENIED","NOT_FOUND","STORE_NOT_FOUND",
      "STORE_VERSION_CONFLICT","VERSION_CONFLICT","OUTCOME_UNKNOWN","NOT_READY","REVISION_CONFLICT","DEPENDENCY_UNAVAILABLE",
      "STORE_OFFICIAL_SETUP_UNAVAILABLE","STORE_AUTHORIZATION_REJECTED","STORE_AUTHORIZATION_OUTCOME_UNKNOWN","STORE_CONNECTION_NOT_CONNECTED","STORE_CONNECTION_UNAVAILABLE","STORE_INVALID_STATE","IDEMPOTENCY_KEY_CONFLICT","ORGANIZATION_ACCESS_DENIED","ORGANIZATION_ACCESS_REVOKED"]);
    if (!upstream.ok && permitted.has(code)) return protocolError(upstream.status,code,contract.startsWith("meta-")?"Meta catalog request failed":"Google Merchant request failed",options.requestId??"");
    return protocolError(502,options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE",contract.startsWith("meta-")?"Meta catalog response invalid":"Google Merchant response invalid",options.requestId??"");
  }
  if(supplyContract){
    const invalid=()=>protocolError(options.sourceMutation?503:502,options.sourceMutation?"OUTCOME_UNKNOWN":"DEPENDENCY_UNAVAILABLE","Supply response invalid",options.requestId??"");
    if(!parsedBody||!payload)return invalid();
    if(upstream.ok){const checked=parseSupplyResponse(contract.slice(7) as SupplyRoute,payload,expectedStoreId);return upstream.status===200 && checked?new NextResponse(JSON.stringify(checked),{status:200,headers:safeJSONHeaders()}):invalid();}
    const standard=parseWorkbenchErrorEnvelopePayload(payload);const code=typeof payload.code==="string"?payload.code:standard.success?standard.data.code:"";
    const statuses:Record<string,number>={...acquisitionErrorStatuses,INVALID_REQUEST:400,PERMISSION_DENIED:403,NOT_FOUND:404,REVISION_CONFLICT:409,NOT_READY:409,SPLIT_ALREADY_EXISTS:409,OUTCOME_UNKNOWN:409,...(contract==="supply-approve"?{UPLOADED_ORIGINALS_CHANGED:409}:{}),...(contract.startsWith("supply-materials-")?materialsErrorStatuses:{}),
      ...(supplyWalmartReview(contract.slice(7) as SupplyRoute)?{UNSUPPORTED_WALMART_FIELDS:422,WALMART_LOCAL_VALIDATION_FAILED:422}:{})};
    if(statuses[code]!==upstream.status)return invalid();
    const response=protocolError(upstream.status,code,"Supply request could not be completed",options.requestId??"");
    if(code==="ORGANIZATION_ACCESS_REVOKED"||code==="ORGANIZATION_ACCESS_DENIED")clearSelectionCookie(response);return response;
  }
  if (collectionContract) {
    const invalid = () => protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE", "Collection response invalid", options.requestId ?? "");
    if (!parsedBody || !payload) return invalid();
    if (upstream.ok) {
      const checked = parseCollectionResponse(contract.slice(11) as CollectionRoute, payload, expectedStoreId);
      return upstream.status === 200 && checked ? new NextResponse(JSON.stringify(checked), { status: 200, headers: safeJSONHeaders() }) : invalid();
    }
    const standard = parseWorkbenchErrorEnvelopePayload(payload);
    const code = typeof payload.code === "string" ? payload.code : standard.success ? standard.data.code : "";
    const statuses: Record<string, number> = { ...acquisitionErrorStatuses, INVALID_REQUEST: 400, PERMISSION_DENIED: 403, NOT_FOUND: 404, REVISION_CONFLICT: 409, STORAGE_LIMIT_EXCEEDED: 409, OUTCOME_UNKNOWN: 409 };
    if (statuses[code] !== upstream.status) return invalid();
    const response = protocolError(upstream.status, code, "Collection request could not be completed", options.requestId ?? "");
    if (code === "ORGANIZATION_ACCESS_REVOKED" || code === "ORGANIZATION_ACCESS_DENIED") clearSelectionCookie(response);
    return response;
  }
  if (aiContract) {
    const unavailable = () => protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE", "AI Workbench response invalid", options.requestId ?? "");
    if (!parsedBody || !payload) return unavailable();
    if (upstream.ok) {
      const checked = parseAIWorkbenchResponse(contract.slice(3) as AIWorkbenchRoute, upstream.status, payload);
      if(contract==="ai-conversation-read"&&checked&&"messages" in checked&&Array.isArray(checked.messages)&&"conversation" in checked&&
          ("commerceGoalOffer" in checked&&checked.commerceGoalOffer||"commerceGoalUnavailable" in checked&&checked.commerceGoalUnavailable||
            checked.messages.some(message=>message.commerceGoalUsage||message.kind==="COMMERCE_GOAL_REF"&&message.commerceGoal))&&
          (!checked.conversation || JSON.stringify([checked.conversation.ID,checked.conversation.Scope.OrganizationID,checked.conversation.Scope.ActorID])!==expectedStoreId))return unavailable();
      if(contract==="ai-shop-title-receipt"&&(!checked || !("receipt" in checked) ||
          !checked.receipt || !("taskId" in checked.receipt) || checked.receipt.taskId!==expectedStoreId))return unavailable();
      if((contract==="ai-chat-gallery-status"||contract==="ai-chat-gallery-confirm"||contract==="ai-chat-gallery-storyboard-confirm"||contract==="ai-chat-gallery-recover")&&
        (!checked || !("actionId" in checked) || checked.actionId!==expectedStoreId))return unavailable();
      if(contract==="ai-chat-gallery-retire-outline"&&
        (!checked||!("actionId" in checked)||!("basisDigest" in checked)||checked.actionId+":"+checked.basisDigest!==expectedStoreId))return unavailable();
      if(contract==="ai-chat-gallery-origin"&&
        (!checked||!("actionId" in checked)||!("role" in checked)||checked.actionId+":"+checked.role!==expectedStoreId))return unavailable();
      if(contract==="ai-message-listing-delivery"){
        try{
          const query=deliveryQuery.parse(JSON.parse(expectedStoreId??""));
          if(!matchesDeliveryQuery(query,messageDeliveryView.parse(checked)))return unavailable();
        }catch{return unavailable()}
      }
      if(contract==="ai-subject-read"&&expectedStoreId&&checked&&("subject" in checked)){
        const hasState="gapWorkState" in checked&&checked.gapWorkState!==undefined;
        if(`${checked.subject.kind}:${checked.subject.id}${hasState?":gaps":""}`!==expectedStoreId ||
          hasState&&!("contentFacts" in checked&&checked.contentFacts))return unavailable();
      }
      return checked ? new NextResponse(JSON.stringify(checked), { status: upstream.status, headers: safeJSONHeaders() }) : unavailable();
    }
    const standard = parseWorkbenchErrorEnvelopePayload(payload);
    const code = typeof payload.code === "string" ? payload.code : standard.success ? standard.data.code : "";
    if(code==="ORIGINAL_SELECTION_STALE"){
      const proof=originalSelectionRejected.safeParse(payload);
      return contract==="ai-goal-image-adopt-original"&&upstream.status===409&&proof.success&&proof.data.requestKey===expectedStoreId
        ? NextResponse.json(proof.data,{status:409,headers:safeJSONHeaders()}) : unavailable();
    }
    const statuses: Record<string, number> = { INVALID_REQUEST: 400, FORBIDDEN: 403, NOT_FOUND: 404,
      ...(contract === "ai-confirm" || (contract === "ai-message" && payload.messageAccepted === false)
        ? {KNOWLEDGE_CONTEXT_TOO_LARGE: 409} : {}),
      ...(contract.startsWith("ai-chat-gallery-")?{GALLERY_INPUT:400,GALLERY_SOURCE_FORMAT:422,GALLERY_CHANGED:409,GALLERY_INCOMPLETE:409,GALLERY_PENDING:503}:{}),
      ...(["ai-chat-gallery-preview","ai-chat-gallery-confirm","ai-chat-gallery-storyboard-confirm"].includes(contract)?{GALLERY_RENDER_CHANGED:409}:{}),
      ...(contract==="ai-chat-gallery-retire-outline"?{GALLERY_RETIREMENT_UNAVAILABLE:503}:{}),
      IDEMPOTENCY_CONFLICT: 409, PROPOSAL_STALE: 409, PROJECT_STEP_NOT_AVAILABLE: 409, STORAGE_LIMIT_EXCEEDED: 409, PLAIN_REPLY_UNAVAILABLE: 409, TEXT_SKILL_UNAVAILABLE: 409, TEXT_SKILL_INPUT_LIMIT: 413, REVISION_MISMATCH: 409,
      CONVERSATION_ARCHIVED: 409, MANUAL_REVIEW_REQUIRED:409,SCHEDULE_COMMAND_REJECTED:409, TASK_OUTCOME_UNKNOWN: 503, DEPENDENCY_UNAVAILABLE: 503,
      AUTHENTICATION_REQUIRED: 401, ORGANIZATION_SELECTION_REQUIRED: 409, ORGANIZATION_ACCESS_DENIED: 403,
      ORGANIZATION_ACCESS_REVOKED: 403, ORGANIZATION_SUSPENDED: 403, PERMISSION_DENIED: 403,
      ORGANIZATION_CONTEXT_CHANGED: 409, IDENTITY_CONTEXT_CHANGED: 409, OUTCOME_UNKNOWN: 503,
      INPUT_TOO_LARGE: 413, PROJECT_RECENT_HISTORY_AVAILABLE: 413, PRODUCT_RECENT_HISTORY_AVAILABLE: 413, CONTENT_INPUT_TOO_LARGE: 413, CONTENT_EVIDENCE_TOO_LARGE: 413, CONTENT_QUOTE_LIMIT: 409,
      CONTENT_POINTS_INSUFFICIENT: 409, CONFIRMED_SELLING_POINT_EVIDENCE_MISSING: 422, DEADLINE_EXCEEDED: 504 };
    if (statuses[code] !== upstream.status) return unavailable();
    let response = protocolError(upstream.status, code, "AI Workbench request could not be completed", options.requestId ?? "");

    if (code === "CONFIRMED_SELLING_POINT_EVIDENCE_MISSING") {
      const gap = aiSellingPointEvidenceGap.safeParse(payload.sellingPointEvidenceGap);
      if (!gap.success || contract !== "ai-message" && contract !== "ai-confirm" ||
          contract === "ai-message" && payload.messageAccepted !== false) return unavailable();
      return new NextResponse(JSON.stringify({...await response.json(), sellingPointEvidenceGap: gap.data,
        ...(contract === "ai-message" ? {messageAccepted: false} : {})}),
        {status: response.status, headers: response.headers});
    }
    if (code === "CONTENT_POINTS_INSUFFICIENT" && contract !== "ai-confirm" && contract !== "ai-message") return unavailable();
    if (code === "CONTENT_POINTS_INSUFFICIENT" && payload.requiredMicropoints !== undefined) {
      const required = positiveMicropoints.safeParse(payload.requiredMicropoints);
      if (contract !== "ai-confirm" || !required.success) return unavailable();
      response = new NextResponse(JSON.stringify({...await response.json(), requiredMicropoints: required.data}),
        {status: response.status, headers: response.headers});
    }
    if(code==="SCHEDULE_COMMAND_REJECTED"){
      if(!contract.startsWith("ai-schedule-")||contract==="ai-schedule-quote"||payload.commandAccepted!==false)return unavailable();
      response=new NextResponse(JSON.stringify({...await response.json(),commandAccepted:false}),{status:response.status,headers:response.headers});
    }
    const knownInvalidSave = (contract === "ai-message-listing-target-save" || contract === "ai-own-intake-save" || contract === "ai-own-intake-proposal") &&
      code === "INVALID_REQUEST";
    const knownDraftPreviewChanged = options.shopifyDraftConfirmation && contract === "ai-message-listing-action" && code === "PROPOSAL_STALE";
    if ((knownInvalidSave || knownDraftPreviewChanged) && payload.commandAccepted === false) {
      response = new NextResponse(JSON.stringify({...await response.json(), commandAccepted:false}), {status:response.status, headers:response.headers});
    }
    if (code === "PRODUCT_RECENT_HISTORY_AVAILABLE") {
      const history = aiProductHistoryRange.safeParse(payload.recentProductHistory);
      if (contract !== "ai-message" || payload.messageAccepted !== false || !history.success) return unavailable();
      return new NextResponse(JSON.stringify({...await response.json(), messageAccepted: false, recentProductHistory: history.data}),
        {status: response.status, headers: response.headers});
    }
    const messageRejected = contract === "ai-message" &&
      ["INVALID_REQUEST", "PROPOSAL_STALE", "PROJECT_STEP_NOT_AVAILABLE", "PLAIN_REPLY_UNAVAILABLE", "TEXT_SKILL_UNAVAILABLE", "TEXT_SKILL_INPUT_LIMIT", "PROJECT_RECENT_HISTORY_AVAILABLE", "INPUT_TOO_LARGE", "CONTENT_INPUT_TOO_LARGE", "CONTENT_EVIDENCE_TOO_LARGE", "CONTENT_POINTS_INSUFFICIENT", "CONTENT_QUOTE_LIMIT", "KNOWLEDGE_CONTEXT_TOO_LARGE"].includes(code);
    const turnRejected = (contract === "ai-chat-turn-submit" || contract === "ai-image-question-submit") && code === "INVALID_REQUEST";
    const imageCapacityRejected = contract === "ai-image-question-submit" && ["STORAGE_LIMIT_EXCEEDED", "CONTENT_QUOTE_LIMIT"].includes(code);
    if (payload.messageAccepted === false && (messageRejected || turnRejected || imageCapacityRejected)) {
      response=new NextResponse(JSON.stringify({...await response.json(),messageAccepted:false}),{status:response.status,headers:response.headers});
    }
    if(contract==="ai-conversation-create"&&payload.conversationAccepted===false&&["NOT_FOUND","PROPOSAL_STALE"].includes(code)){
      response=new NextResponse(JSON.stringify({...await response.json(),conversationAccepted:false}),{status:response.status,headers:response.headers});
    }
    if (code === "ORGANIZATION_ACCESS_REVOKED" || code === "ORGANIZATION_ACCESS_DENIED") clearSelectionCookie(response);
    return response;
  }
  if(agentContract) {
    const invalid=()=>protocolError(options.sourceMutation?503:502,options.sourceMutation?"OUTCOME_UNKNOWN":"DEPENDENCY_UNAVAILABLE","Agent response unavailable",options.requestId??"");
    if(upstream.ok) {
      if(contract.startsWith("product-agent-image-analysis-")){
        const action=contract.slice("product-agent-image-analysis-".length) as AnalysisRoute,checked=analysisResponseSchema(action).safeParse(payload);
        let binding:unknown;try{binding=JSON.parse(expectedStoreId??"")}catch{return invalid()}
        const expected=analysisBindingSchema.safeParse(binding);
        if(upstream.status!==200||!checked.success||!expected.success||!analysisMatches(checked.data,expected.data))return invalid();
        return new NextResponse(JSON.stringify(checked.data),{status:200,headers:safeJSONHeaders()});
      }
      const checked=(contract==="product-agent-model-preview"?agentModelPreviewSchema:contract==="product-agent-source"?ownContentSourceSchema:contract==="product-agent-review"?agentReviewLinkSchema:contract==="product-agent-content-result"?contentAgentResultSchema:agentResultSchema).safeParse(payload);
      if(upstream.status!==200 || !checked.success || (expectedStoreId!==undefined && !("requestKey" in checked.data && checked.data.requestKey===expectedStoreId)))return invalid();
      return new NextResponse(JSON.stringify(checked.data),{status:200,headers:safeJSONHeaders()});
    }
    const code=payload&&typeof payload==="object"&&"code" in payload&&typeof payload.code==="string"?payload.code:"";
    const statuses:Record<string,number>={...(!options.sourceMutation&&(contract==="product-agent-result"||contract==="product-agent-content-result")?{AGENT_RUN_NOT_FOUND:404}:{}),INVALID_AGENT_REQUEST:400,FORBIDDEN:403,AGENT_CONFLICT:409,PRODUCT_AGENT_UNAVAILABLE:503,CONTENT_INPUT_TOO_LARGE:409,CONTENT_QUOTE_LIMIT:409,KNOWLEDGE_CONTEXT_TOO_LARGE:409,KNOWLEDGE_FORBIDDEN:403,KNOWLEDGE_DISABLED:409,KNOWLEDGE_NOT_READY:409,KNOWLEDGE_NOT_FOUND:409,...acquisitionErrorStatuses,
      CONFIGURATION_CHANGED:409,AGENT_NOT_ENABLED:409,TEMPLATE_ARCHIVED:409,AGENT_DEFINITION_UNAVAILABLE:409,MANUAL_REVIEW_REQUIRED:409,
      NOT_FOUND:404,TEMPLATE_IS_DEFAULT:409,REVISION_MISMATCH:412,PRECONDITION_REQUIRED:428,
      SKILL_INVALID:400,SKILL_UNSUPPORTED_FIELD:400,SKILL_FORBIDDEN:403,SKILL_NOT_FOUND:409,SKILL_NOT_ENABLED:409,SKILL_IDEMPOTENCY_CONFLICT:409,SKILL_REVISION_MISMATCH:409,SKILL_UNAVAILABLE:503};
    if(upstream.status===404 && statuses[code]===undefined)return protocolError(503,"PRODUCT_AGENT_UNAVAILABLE","Product Agent is not enabled",options.requestId??"");
    if(statuses[code]!==upstream.status)return invalid();
    const response=protocolError(upstream.status,code,"Agent request could not be completed",options.requestId??"");
    if(code==="ORGANIZATION_ACCESS_REVOKED" || code==="ORGANIZATION_ACCESS_DENIED")clearSelectionCookie(response);
    return response;
  }
  if (acquisitionContract) {
    if (!parsedBody || !payload) return invalidSource();
    if (upstream.ok) {
      const checked = (planContract?planResponseSchema(contract.slice(25) as PlanRoute):contract === "product-acquisition-product" ? acquisitionProductSchema : acquisitionResultSchema).safeParse(payload);
      if (upstream.status !== 200 || !checked.success || (expectedStoreId !== undefined && (planContract?("id" in checked.data?checked.data.id:undefined):("operationId" in checked.data?checked.data.operationId:undefined)) !== expectedStoreId)) return invalidSource();
      return new NextResponse(JSON.stringify(checked.data), {status: 200, headers: safeJSONHeaders()});
    }
    const nested = z.object({schemaVersion: z.literal(1), error: z.object({code: z.string()}).strict()}).strict().safeParse(payload);
    const standard = parseWorkbenchErrorEnvelopePayload(payload);
    const code = nested.success ? nested.data.error.code : standard.success ? standard.data.code : "";
    if (!code || acquisitionErrorStatuses[code] !== upstream.status) return invalidSource();
    const response = protocolError(upstream.status, code, "Product acquisition request could not be completed", options.requestId ?? "");
    if (code === "ORGANIZATION_ACCESS_REVOKED" || code === "ORGANIZATION_ACCESS_DENIED") clearSelectionCookie(response);
    return response;
  }
  if(imageSetContract){
    const invalid=()=>protocolError(options.sourceMutation?503:502,options.sourceMutation?"OUTCOME_UNKNOWN":"DEPENDENCY_UNAVAILABLE","Image response invalid",options.requestId??"");
    if(!parsedBody||!payload)return invalid();
    const action=contract.slice(10) as ImageSetRoute;
    if(upstream.ok){
      const checked=imageSetResponseSchema(action).safeParse(payload);
      let binding:unknown;
      try{binding=JSON.parse(expectedStoreId??"")}catch{return invalid()}
      const expected=imageSetResponseBindingSchema.safeParse(binding);
      if(upstream.status!==imageSetSuccessStatus(action)||!checked.success||!expected.success||!imageSetResponseMatches(action,checked.data,expected.data))return invalid();
      return new NextResponse(JSON.stringify(checked.data),{status:upstream.status,headers:safeJSONHeaders()});
    }
    const standard=parseWorkbenchErrorEnvelopePayload(payload);const code=typeof payload.code==="string"?payload.code:standard.success?standard.data.code:"";
    if(imageSetErrorStatuses[code]!==upstream.status && acquisitionErrorStatuses[code]!==upstream.status)return invalid();
    if(action==="confirm"&&code==="COLOR_IMAGE_REWORK_CONFIRMED"&&typeof payload.runId==="string"&&isAcquisitionUUID(payload.runId)){
      return new NextResponse(JSON.stringify({code,runId:payload.runId}),{status:409,headers:safeJSONHeaders()});
    }
    const response=protocolError(upstream.status,code,"Image request could not be completed",options.requestId??"");
    if(upstream.status===503&&code==="IMAGE_UNAVAILABLE"&&upstream.headers.get("Retry-After")==="1")response.headers.set("Retry-After","1");
    if(code==="ORGANIZATION_ACCESS_REVOKED"||code==="ORGANIZATION_ACCESS_DENIED")clearSelectionCookie(response);return response;
  }
  if (imageContract) {
    if (!parsedBody || !payload) return protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE", "Image response is unavailable", options.requestId ?? "");
    if (upstream.ok) {
      const schema = contract === "acquisition-image-candidates" ? mainImageCandidatesSchema : contract === "acquisition-image-result" ? mainImageResultSchema : mainImageAcceptedSchema;
      const checked = schema.safeParse(payload);
      const expectedStatus = contract === "acquisition-image-accepted" ? 202 : 200;
      if (upstream.status !== expectedStatus || !checked.success ||
        (expectedStoreId !== undefined && (("operationId" in checked.data && checked.data.operationId !== expectedStoreId) || ("runId" in checked.data && checked.data.runId !== expectedStoreId)))) {
        return protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE", "Image response is invalid", options.requestId ?? "");
      }
      return new NextResponse(JSON.stringify(checked.data), { status: upstream.status, headers: safeJSONHeaders() });
    }
    const backend = z.object({code: z.string()}).strict().safeParse(payload);
    const standard = parseWorkbenchErrorEnvelopePayload(payload);
    const code = backend.success ? backend.data.code : standard.success ? standard.data.code : "";
    if (!(imageErrorStatuses[code] === upstream.status || acquisitionErrorStatuses[code] === upstream.status)) {
      return protocolError(options.sourceMutation ? 503 : 502, options.sourceMutation ? "OUTCOME_UNKNOWN" : "DEPENDENCY_UNAVAILABLE", "Image response is invalid", options.requestId ?? "");
    }
    const response = protocolError(upstream.status, code, "Image request could not be completed", options.requestId ?? "");
    if (code === "ORGANIZATION_ACCESS_REVOKED" || code === "ORGANIZATION_ACCESS_DENIED") clearSelectionCookie(response);
    return response;
  }
  const parsedError =
    upstream.status >= 400 && upstream.status <= 599
      ? parseWorkbenchErrorEnvelopePayload(payload)
      : null;
  if (!upstream.ok) {
    if (!parsedError?.success) {
      return sourceContract ? invalidSource() : invalidUpstreamResponse();
    }
    const documentedStatus = sourceContract
      ? sourceAccountErrorStatuses[parsedError.data.code]
      : documentedWorkbenchErrorStatuses[parsedError.data.code];
    if (
      (sourceContract && documentedStatus === undefined) ||
      (documentedStatus !== undefined && documentedStatus !== upstream.status)
    ) {
      return sourceContract ? invalidSource() : invalidUpstreamResponse();
    }
    const response = new NextResponse(JSON.stringify(parsedError.data), {
      status: upstream.status,
      headers: safeJSONHeaders(),
    });
    if (
      contract !== "context-switch" &&
      (parsedError.data.code === "ORGANIZATION_ACCESS_REVOKED" ||
        parsedError.data.code === "ORGANIZATION_ACCESS_DENIED")
    ) {
      clearSelectionCookie(response);
    }
    return response;
  }

  const validatedPayload = parseSuccessfulPayload(
    contract,
    upstream.status,
    parsedBody,
    expectedStoreId,
  );
  if (!validatedPayload) {
    return sourceContract ? invalidSource() : invalidUpstreamResponse();
  }
  const sourceETag = sourceContract
    ? readSourceResponseETag(upstream.headers, validatedPayload, contract)
    : null;
  if (sourceContract && contract !== "source-account-list" && !sourceETag) {
    return invalidSource();
  }
  const response = new NextResponse(JSON.stringify(validatedPayload), {
    status: upstream.status,
    headers: safeJSONHeaders(),
  });
  if (sourceETag) response.headers.set("ETag", sourceETag);

  if (contract === "context" || contract === "context-switch") {
    const effectiveOrganizationId = validatedPayload.effectiveOrganizationId;
    if (effectiveOrganizationId) {
      response.cookies.set(WORKBENCH_COOKIE_NAME, String(effectiveOrganizationId), {
        httpOnly: true,
        sameSite: "lax",
        path: "/",
        secure: process.env.NODE_ENV !== "development",
      });
    } else {
      clearSelectionCookie(response);
    }
  }

  return response;
}

export function workbenchProtocolError(
  status: number,
  code: string,
  message: string,
  requestId = "",
) {
  return protocolError(status, code, message, requestId);
}

function resolveAllowlistedRoute(
  method: string,
  path: string[],
): WorkbenchRouteDescriptor | null {
  if (!path.every(isSafePathSegment)) return null;
  const verb = method.toUpperCase();
  for (const route of workbenchRouteAllowlist) {
    if (route.method !== verb) continue;
    const upstreamPath = route.resolveUpstreamPath(path);
    if (upstreamPath === null) continue;
    return {
      requestContract: route.requestContract,
      responseContract: route.responseContract,
      upstreamPath,
    };
  }
  return null;
}

function routeDefinition(
  method: WorkbenchRouteDefinition["method"],
  requestContract: WorkbenchRequestContract,
  responseContract: WorkbenchResponseContract,
  resolveUpstreamPath: WorkbenchRouteDefinition["resolveUpstreamPath"],
): WorkbenchRouteDefinition {
  return { method, requestContract, responseContract, resolveUpstreamPath };
}

function exactPath(path: string[], ...segments: string[]) {
  return (
    path.length === segments.length &&
    segments.every((segment, index) => path[index] === segment)
  );
}

function storeItemPath(path: string[]) {
  return path.length === 2 && path[0] === "stores" && isCanonicalUUID(path[1]!)
    ? `stores/${path[1]}`
    : null;
}

function storeActionPath(
  path: string[],
  action:
    | "enable"
    | "disable"
    | "activate"
    | "renew"
    | "reactivate",
) {
  return path.length === 3 &&
    path[0] === "stores" &&
    isCanonicalUUID(path[1]!) &&
    path[2] === action
    ? `stores/${path[1]}/${action}`
    : null;
}

function sourceAccountItemPath(path: string[]) {
  return path.length === 2 &&
    path[0] === "source-accounts" &&
    isCanonicalSourceAccountId(path[1]!)
    ? `source-accounts/${path[1]}`
    : null;
}

function sourceAccountActionPath(path: string[], action: "enable" | "disable") {
  return path.length === 3 &&
    path[0] === "source-accounts" &&
    isCanonicalSourceAccountId(path[1]!) &&
    path[2] === action
    ? `source-accounts/${path[1]}/${action}`
    : null;
}

function isSafePathSegment(value: string) {
  return Boolean(
    value &&
    value !== "." &&
    value !== ".." &&
    !value.includes("/") &&
    !value.includes("\\") &&
    !value.includes("%") &&
    !value.includes("\0"),
  );
}

function getServiceRoot() {
  return (
    process.env.LISTINGKIT_SERVICE_API_BASE?.trim() || DEFAULT_SERVICE_API_BASE
  ).replace(/\/+$/, "");
}

function parseSwitchOrganizationBody(body: Uint8Array) {
  let text: string;
  try {
    text = new TextDecoder("utf-8", { fatal: true }).decode(body);
  } catch {
    return "";
  }
  const errors: ParseError[] = [];
  const root = parseTree(text, errors, {
    allowEmptyContent: false,
    allowTrailingComma: false,
    disallowComments: true,
  });
  if (
    errors.length > 0 ||
    root?.type !== "object" ||
    root.children?.length !== 1
  ) {
    return "";
  }
  const property = root.children[0];
  const key = property?.children?.[0];
  const value = property?.children?.[1];
  if (
    property?.type !== "property" ||
    property.children?.length !== 2 ||
    key?.type !== "string" ||
    key.value !== "organizationId" ||
    value?.type !== "string"
  ) {
    return "";
  }
  const organizationId = String(value.value).trim();
  return isSafeOrganizationId(organizationId) ? organizationId : "";
}

async function readRequestBody(
  request: Request,
  limit: number,
  tooLargeCode = "INVALID_REQUEST",
) {
  const contentLength = readContentLength(request.headers);
  if (contentLength !== null && contentLength > limit) {
    void request.body?.cancel().catch(() => undefined);
    return protocolError(413, tooLargeCode, "Request body is too large");
  }
  try {
    return await readBodyWithinLimit(
      request.body,
      limit,
      REQUEST_BODY_READ_TIMEOUT_MS,
      request.signal,
    );
  } catch (error) {
    if (error instanceof BodyReadTimeoutError) {
      const acquisitionBody = tooLargeCode === "SOURCE_TOO_LARGE";
      return protocolError(
        acquisitionBody ? 504 : 408,
        acquisitionBody ? "DEADLINE_EXCEEDED" : "INVALID_REQUEST",
        acquisitionBody
          ? "Request body read deadline exceeded"
          : "Request body read timed out",
      );
    }
    if (error instanceof BodyTooLargeError) {
      return protocolError(413, tooLargeCode, "Request body is too large");
    }
    return protocolError(400, "INVALID_REQUEST", "Request body is invalid");
  }
}

function readSelectedOrganization(request: Request) {
  const selectedCookie = readCookie(
    request.headers.get("cookie"),
    WORKBENCH_COOKIE_NAME,
  );
  if (selectedCookie === null) {
    return protocolError(400, "INVALID_REQUEST", "Selection cookie is invalid");
  }
  const selectedOrganization = selectedCookie.trim();
  if (selectedOrganization && !isSafeOrganizationId(selectedOrganization)) {
    return protocolError(400, "INVALID_REQUEST", "Selection cookie is invalid");
  }
  return selectedOrganization;
}

function readExpectedOrganizationAssertion(headers: Headers) {
  const value = headers.get(EXPECTED_ORGANIZATION_ID_HEADER);
  return value && !value.includes(",") && isSafeOrganizationId(value)
    ? value
    : "";
}

function hasNoQuery(request: Request) {
  return new URL(request.url).searchParams.size === 0;
}

function readSourceSelectedOrganization(request: Request) {
  const matches = (request.headers.get("cookie") ?? "")
    .split(";")
    .map((part) => part.trim())
    .filter((part) => part.startsWith(`${WORKBENCH_COOKIE_NAME}=`));
  if (matches.length !== 1) {
    return protocolError(
      409,
      matches.length === 0
        ? "ORGANIZATION_SELECTION_REQUIRED"
        : "ORGANIZATION_CONTEXT_CHANGED",
      "Organization context changed",
    );
  }
  let selected: string;
  try {
    selected = decodeURIComponent(
      matches[0]!.slice(WORKBENCH_COOKIE_NAME.length + 1),
    );
  } catch {
    return protocolError(
      409,
      "ORGANIZATION_CONTEXT_CHANGED",
      "Organization context changed",
    );
  }
  return isSafeOrganizationId(selected)
    ? selected
    : protocolError(
        409,
        "ORGANIZATION_CONTEXT_CHANGED",
        "Organization context changed",
      );
}

function hasExactNoQuery(request: Request) {
  const url = new URL(request.url);
  return url.search === "" && !request.url.endsWith("?");
}

function parseSourceAccountListQuery(rawURL: string) {
  const url = new URL(rawURL);
  const rawQuery = url.search.startsWith("?") ? url.search.slice(1) : url.search;
  if (utf8Length(rawQuery) > SOURCE_ACCOUNT_QUERY_MAX_BYTES) return null;
  const values = new Map<string, string>();
  for (const [key, value] of url.searchParams) {
    if (!["limit", "cursor"].includes(key) || values.has(key) || value === "") {
      return null;
    }
    values.set(key, value);
  }
  const limit = values.get("limit") ?? "20";
  if (!validCanonicalInteger(limit, 1, 100)) return null;
  const cursor = values.get("cursor");
  if (
    cursor !== undefined &&
    (utf8Length(cursor) > SOURCE_ACCOUNT_CURSOR_MAX_BYTES ||
      !isCanonicalSourceAccountCursor(cursor))
  ) {
    return null;
  }
  const rebuilt = new URLSearchParams({ limit });
  if (cursor !== undefined) rebuilt.set("cursor", cursor);
  return rebuilt.toString();
}

function validateSourceMutationBoundary(
  request: Request,
  authenticatedActorSubject: string,
  recovery = false,
) {
  if (!(recovery ? hasTrustedSameOriginRecovery(request) : hasTrustedSameOriginWrite(request))) {
    return protocolError(403, "PERMISSION_DENIED", "Same-origin request is required");
  }
  const assertedActor = request.headers.get(EXPECTED_USER_ID_HEADER);
  if (
    !assertedActor ||
    assertedActor.includes(",") ||
    !isSafeOrganizationId(assertedActor)
  ) {
    return protocolError(400, "INVALID_REQUEST", "Expected user is invalid");
  }
  if (assertedActor !== authenticatedActorSubject) {
    return protocolError(409, "IDENTITY_CONTEXT_CHANGED", "Identity context changed");
  }
  return null;
}

function parseSourceAccountCreateBody(body: Uint8Array) {
  const parsed = parseJSONBody(body);
  if (!parsed || parsed.root.children?.length !== 2) return null;
  const keys = new Set(parsed.root.children.map((property) => property.children?.[0]?.value));
  if (keys.size !== 2 || !keys.has("displayName") || !keys.has("platform")) {
    return null;
  }
  const payload = sourceAccountCreateRequestSchema.safeParse(parsed.payload);
  return payload.success ? payload.data : null;
}

function readSourceAccountIfMatch(headers: Headers) {
  const value = headers.get("If-Match") ?? "";
  return isStrongSourceAccountETag(value) ? value : "";
}

function parseStoreListQuery(search: URLSearchParams) {
  const allowed = new Set(["page", "pageSize", "platform", "status"]);
  const values = new Map<string, string>();
  for (const [key, value] of search) {
    if (!allowed.has(key) || values.has(key) || value === "") return null;
    values.set(key, value);
  }
  if (!validCanonicalInteger(values.get("page"), 1, Number.MAX_SAFE_INTEGER)) {
    return null;
  }
  if (!validCanonicalInteger(values.get("pageSize"), 1, 100)) return null;
  const platform = values.get("platform");
  if (platform !== undefined && !workbenchStorePlatformSchema.safeParse(platform).success) return null;
  const status = values.get("status");
  if (
    status !== undefined &&
    !["active", "disabled", "deleting"].includes(status)
  ) {
    return null;
  }
  const rebuilt = new URLSearchParams();
  for (const key of ["page", "pageSize", "platform", "status"]) {
    const value = values.get(key);
    if (value !== undefined) rebuilt.set(key, value);
  }
  const encoded = rebuilt.toString();
  return encoded.length <= STORE_QUERY_MAX_BYTES ? encoded : null;
}

function validCanonicalInteger(
  value: string | undefined,
  minimum: number,
  maximum: number,
) {
  if (value === undefined) return true;
  if (!/^(0|[1-9][0-9]*)$/.test(value)) return false;
  const parsed = Number(value);
  return (
    Number.isSafeInteger(parsed) && parsed >= minimum && parsed <= maximum
  );
}

function parseStoreBody(body: Uint8Array, kind: "create" | "update") {
  let text: string;
  try {
    text = new TextDecoder("utf-8", { fatal: true }).decode(body);
  } catch {
    return null;
  }
  const errors: ParseError[] = [];
  const root = parseTree(text, errors, {
    allowEmptyContent: false,
    allowTrailingComma: false,
    disallowComments: true,
  });
  if (errors.length > 0 || root?.type !== "object") return null;
  const required =
    kind === "create"
      ? new Set(["name", "platform", "region"])
      : new Set(["name", "region"]);
  const allowed =
    kind === "create"
      ? new Set(["name", "platform", "region", "externalStoreId"])
      : new Set(["name", "region"]);
  const values = new Map<string, string>();
  for (const property of root.children ?? []) {
    const key = property.children?.[0];
    const value = property.children?.[1];
    const name = key?.type === "string" ? String(key.value) : "";
    if (
      property.type !== "property" ||
      property.children?.length !== 2 ||
      !allowed.has(name) ||
      values.has(name) ||
      value?.type !== "string"
    ) {
      return null;
    }
    values.set(name, String(value.value));
  }
  if ([...required].some((key) => !values.has(key))) return null;
  const name = normalizeStoreValue(values.get("name") ?? "", 120, true);
  const region = normalizeStoreValue(values.get("region") ?? "", 64, true);
  if (name === null || region === null) return null;
  if (kind === "update") return { name, region };
  const platform = workbenchStorePlatformSchema.safeParse(values.get("platform"));
  if (!platform.success) return null;
  const externalStoreId = normalizeStoreValue(
    values.get("externalStoreId") ?? "",
    128,
    false,
  );
  if (externalStoreId === null) return null;
  return values.has("externalStoreId")
    ? { name, platform: platform.data, region, externalStoreId }
    : { name, platform: platform.data, region };
}

function parseServiceLifecycleBody(
  body: Uint8Array,
  action: "activate" | "renew" | "reactivate",
) {
  let text: string;
  try {
    text = new TextDecoder("utf-8", { fatal: true }).decode(body);
  } catch {
    return null;
  }
  const errors: ParseError[] = [];
  const root = parseTree(text, errors, {
    allowEmptyContent: false,
    allowTrailingComma: false,
    disallowComments: true,
  });
  if (errors.length > 0 || root?.type !== "object") return null;
  if (action === "activate") {
    return root.children?.length === 0 ? {} : null;
  }
  if (root.children?.length !== 1) return null;
  const property = root.children[0];
  const key = property?.children?.[0];
  const value = property?.children?.[1];
  if (
    property?.type !== "property" ||
    property.children?.length !== 2 ||
    key?.type !== "string" ||
    key.value !== "periods" ||
    value?.type !== "number" ||
    !hasCanonicalIntegerNode(value, text, false)
  ) {
    return null;
  }
  const periods = Number(value.value);
  return Number.isSafeInteger(periods) && periods >= 1 && periods <= 12
    ? { periods }
    : null;
}

function normalizeStoreValue(value: string, maximum: number, required: boolean) {
  if (hasUnicodeControl(value)) return null;
  const normalized = value.trim();
  if ((required && normalized === "") || Array.from(normalized).length > maximum) {
    return null;
  }
  return normalized;
}

function hasUnicodeControl(value: string) {
  return /\p{Cc}/u.test(value);
}

function readCanonicalUUIDHeader(headers: Headers, name: string) {
  const value = headers.get(name);
  return value && isCanonicalUUID(value) ? value : "";
}

function readSourceAccountOperationHeader(headers: Headers, name: string) {
  const value = headers.get(name);
  return value && isCanonicalSourceAccountOperationId(value) ? value : "";
}

function readRequestId(headers: Headers) {
  const value = headers.get("X-Request-ID")?.trim() ?? "";
  if (
    value &&
    new TextEncoder().encode(value).byteLength <= REQUEST_ID_MAX_BYTES &&
    /^[A-Za-z0-9][A-Za-z0-9._:/-]*$/.test(value)
  ) {
    return value;
  }
  return newRequestLogId();
}

function readIfMatchHeader(headers: Headers) {
  const value = headers.get("If-Match") ?? "";
  const matched = /^"([1-9][0-9]*)"$/.exec(value);
  if (!matched) return "";
  const version = Number(matched[1]);
  return Number.isSafeInteger(version) && version > 0 ? value : "";
}

async function requestHasNoBody(request: Request) {
  const contentLength = readContentLength(request.headers);
  if (contentLength !== null && contentLength !== 0) {
    void request.body?.cancel().catch(() => undefined);
    return false;
  }
  if (!request.body) return true;
  try {
    const body = await readBodyWithinLimit(
      request.body,
      0,
      REQUEST_BODY_READ_TIMEOUT_MS,
      request.signal,
    );
    return body.byteLength === 0;
  } catch {
    return false;
  }
}

function readCookie(header: string | null, name: string): string | null {
  if (!header) return "";
  for (const part of header.split(";")) {
    const separator = part.indexOf("=");
    if (separator < 0 || part.slice(0, separator).trim() !== name) continue;
    try {
      return decodeURIComponent(part.slice(separator + 1).trim());
    } catch {
      return null;
    }
  }
  return "";
}

export async function readBodyWithinLimit(
  stream: ReadableStream<Uint8Array> | null,
  limit: number,
  timeoutMs?: number,
  signal?: AbortSignal,
) {
  if (!stream) return new Uint8Array();
  let timeout: ReturnType<typeof setTimeout> | undefined;
  const deadline = timeoutMs
    ? new Promise<never>((_resolve, reject) => {
        timeout = setTimeout(
          () => reject(new BodyReadTimeoutError()),
          timeoutMs,
        );
      })
    : undefined;
  let reader: ReadableStreamDefaultReader<Uint8Array> | undefined;
  const cancel = () => void reader?.cancel().catch(() => undefined);
  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    reader = stream.getReader();
    signal?.addEventListener("abort", cancel, { once: true });
    while (true) {
      signal?.throwIfAborted();
      const next = reader.read();
      const { done, value } = deadline
        ? await Promise.race([next, deadline])
        : await next;
      signal?.throwIfAborted();
      if (done) break;
      if (total + value.byteLength > limit) {
        void reader.cancel().catch(() => undefined);
        throw new BodyTooLargeError();
      }
      chunks.push(value);
      total += value.byteLength;
    }
  } catch (error) {
    if (error instanceof BodyReadTimeoutError && reader) {
      void reader.cancel().catch(() => undefined);
    }
    throw error;
  } finally {
    if (timeout) clearTimeout(timeout);
    signal?.removeEventListener("abort", cancel);
    reader?.releaseLock();
  }
  const joined = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    joined.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return joined;
}

function readContentLength(headers: Headers) {
  const raw = headers.get("content-length");
  if (!raw || !/^\d+$/.test(raw)) return null;
  const value = Number(raw);
  return Number.isSafeInteger(value) ? value : null;
}

function parseJSONBody(body: Uint8Array): ParsedJSONBody | null {
  try {
    const text = new TextDecoder("utf-8", { fatal: true }).decode(body);
    const value = JSON.parse(text) as unknown;
    if (value === null || typeof value !== "object" || Array.isArray(value)) {
      return null;
    }
    const errors: ParseError[] = [];
    const root = parseTree(text, errors, {
      allowEmptyContent: false,
      allowTrailingComma: false,
      disallowComments: true,
    });
    return errors.length === 0 && root?.type === "object" && hasUniqueObjectKeys(root)
      ? { payload: value as Record<string, unknown>, root, text }
      : null;
  } catch {
    return null;
  }
}

function isSafeOrganizationId(value: string) {
  return /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/.test(value);
}

function isCanonicalUUID(value: string) {
  return (
    value !== "00000000-0000-0000-0000-000000000000" &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(
      value,
    )
  );
}

function utf8Length(value: string) {
  return new TextEncoder().encode(value).byteLength;
}

function isUTCRFC3339Timestamp(value: string) {
  const match =
    /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,9}))?Z$/.exec(
      value,
    );
  if (!match) return false;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const hour = Number(match[4]);
  const minute = Number(match[5]);
  const second = Number(match[6]);
  if (year < 1 || month < 1 || month > 12 || hour > 23 || minute > 59 || second > 59) {
    return false;
  }
  const daysInMonth = new Date(Date.UTC(year, month, 0)).getUTCDate();
  return day >= 1 && day <= daysInMonth;
}

function hasCanonicalStoreIntegerTokens(
  contract: WorkbenchResponseContract,
  body: ParsedJSONBody,
) {
  if (!hasUniqueObjectKeys(body.root)) return false;
  if (
    contract === "store-create" ||
    contract === "store-item" ||
    contract === "store-service-lifecycle"
  ) {
    return hasCanonicalIntegerNode(
      findNodeAtLocation(body.root, ["version"]),
      body.text,
      false,
    );
  }
  if (contract === "store-delete") {
    return hasCanonicalIntegerNode(
      findNodeAtLocation(body.root, ["version"]),
      body.text,
      false,
    );
  }
  if (contract !== "store-list") return true;

  const items = findNodeAtLocation(body.root, ["items"]);
  if (items?.type === "array") {
    for (const item of items.children ?? []) {
      if (
        !hasCanonicalIntegerNode(
          findNodeAtLocation(item, ["version"]),
          body.text,
          false,
        )
      ) {
        return false;
      }
    }
  }
  return (
    hasCanonicalIntegerNode(
      findNodeAtLocation(body.root, ["pagination", "page"]),
      body.text,
      false,
    ) &&
    hasCanonicalIntegerNode(
      findNodeAtLocation(body.root, ["pagination", "pageSize"]),
      body.text,
      false,
    ) &&
    hasCanonicalIntegerNode(
      findNodeAtLocation(body.root, ["pagination", "total"]),
      body.text,
      true,
    )
  );
}

function hasUniqueObjectKeys(root: JSONNode): boolean {
  const pending = [root];
  while (pending.length > 0) {
    const node = pending.pop()!;
    if (node.type === "object") {
      const names = new Set<string>();
      for (const property of node.children ?? []) {
        const key = property.children?.[0];
        const value = property.children?.[1];
        if (
          property.type !== "property" ||
          key?.type !== "string" ||
          !value ||
          names.has(String(key.value))
        ) {
          return false;
        }
        names.add(String(key.value));
        pending.push(value);
      }
    } else if (node.type === "array") {
      for (const child of node.children ?? []) pending.push(child);
    }
  }
  return true;
}

function hasCanonicalIntegerNode(
  node: JSONNode | undefined,
  text: string,
  allowZero: boolean,
) {
  if (!node || node.type !== "number") return true;
  const token = text.slice(node.offset, node.offset + node.length);
  const canonicalPattern = allowZero ? /^(0|[1-9][0-9]*)$/ : /^[1-9][0-9]*$/;
  if (!canonicalPattern.test(token)) return false;
  try {
    return BigInt(token) <= BigInt("9007199254740991");
  } catch {
    return false;
  }
}

function parseSuccessfulPayload(
  contract: WorkbenchResponseContract,
  status: number,
  body: ParsedJSONBody | null,
  expectedStoreId?: string,
): Record<string, unknown> | null {
  if (!body) return null;
  if (contract === "context" || contract === "context-switch") {
    if (status !== 200) return null;
    const parsed = parseWorkbenchContextPayload(body.payload);
    return parsed.success ? parsed.data : null;
  }
  if (contract.startsWith("source-account-")) {
    return parseSourceAccountSuccessfulPayload(
      contract,
      status,
      body.payload,
      expectedStoreId,
    );
  }
  const parser =
    contract === "store-connection-applications" ? officialApplicationListSchema :
    contract === "store-connection-view" ? officialConnectionViewSchema :
    contract === "store-connection-begin" ? officialConnectionBeginSchema :
    contract === "store-list"
      ? listStoresResponseSchema
      : contract === "store-delete"
        ? deleteStoreResponseSchema
        : contract === "store-service-lifecycle"
          ? serviceLifecycleResponseSchema
          : storeResponseSchema;
  const expectedStatus = contract === "store-create" ? 201 : 200;
  if (status !== expectedStatus) return null;
  if (!hasCanonicalStoreIntegerTokens(contract, body)) return null;
  const parsed = parser.safeParse(body.payload);
  if (!parsed.success) return null;
  if (
    (contract === "store-item" ||
      contract === "store-delete" ||
      contract === "store-service-lifecycle") &&
    expectedStoreId !== undefined &&
    (contract === "store-service-lifecycle"
      ? !("storeId" in parsed.data) || parsed.data.storeId !== expectedStoreId
      : !("id" in parsed.data) || parsed.data.id !== expectedStoreId)
  ) {
    return null;
  }
  return parsed.data;
}

function parseSourceAccountSuccessfulPayload(
  contract: WorkbenchResponseContract,
  status: number,
  payload: Record<string, unknown>,
  expectedAccountId?: string,
): Record<string, unknown> | null {
  if (contract === "source-account-list") {
    if (status !== 200) return null;
    const parsed = sourceAccountPageResponseSchema.safeParse(payload);
    return parsed.success ? parsed.data : null;
  }
  if (contract === "source-account-detail") {
    if (status !== 200) return null;
    const parsed = sourceAccountDetailResponseSchema.safeParse(payload);
    return parsed.success && parsed.data.account.id === expectedAccountId
      ? parsed.data
      : null;
  }
  if (contract === "source-account-create") {
    const parsed = sourceAccountMutationResponseSchema.safeParse(payload);
    if (!parsed.success) return null;
    const statusMatchesReplay =
      (status === 201 && !parsed.data.replayed) ||
      (status === 200 && parsed.data.replayed);
    return statusMatchesReplay ? parsed.data : null;
  }
  if (contract === "source-account-mutation") {
    if (status !== 200) return null;
    const parsed = sourceAccountMutationResponseSchema.safeParse(payload);
    return parsed.success && parsed.data.account.id === expectedAccountId
      ? parsed.data
      : null;
  }
  return null;
}

function readSourceResponseETag(
  headers: Headers,
  payload: Record<string, unknown>,
  contract: WorkbenchResponseContract,
) {
  if (contract === "source-account-list") return null;
  const account = payload.account;
  if (!account || typeof account !== "object" || Array.isArray(account)) return "";
  const version = (account as Record<string, unknown>).version;
  if (typeof version !== "string") return "";
  const etag = headers.get("ETag") ?? "";
  return etag === `"${version}"` && isStrongSourceAccountETag(etag) ? etag : "";
}

function invalidUpstreamResponse() {
  return protocolError(
    502,
    "DEPENDENCY_UNAVAILABLE",
    "Workbench upstream response is invalid",
  );
}

function sourceProtocolFailure(sourceMutation: boolean, requestId: string) {
  return sourceMutation
    ? protocolError(
        503,
        "OUTCOME_UNKNOWN",
        "Source Account mutation outcome is unknown",
        requestId,
      )
    : protocolError(
        502,
        "INVALID_UPSTREAM_RESPONSE",
        "Source Account upstream response is invalid",
        requestId,
      );
}

function clearSelectionCookie(response: NextResponse) {
  response.cookies.set(WORKBENCH_COOKIE_NAME, "", {
    httpOnly: true,
    sameSite: "lax",
    path: "/",
    secure: process.env.NODE_ENV !== "development",
    maxAge: 0,
  });
}

function protocolError(
  status: number,
  code: string,
  message: string,
  requestId = "",
) {
  return NextResponse.json(
    { code, message, requestId, fieldErrors: [] },
    { status, headers: safeJSONHeaders() },
  );
}

function safeJSONHeaders() {
  return new Headers({
    "Content-Type": "application/json",
    "Cache-Control": "private, no-store",
    "X-Content-Type-Options": "nosniff",
  });
}

export class BodyTooLargeError extends Error {}
class BodyReadTimeoutError extends Error {}
class InvalidUpstreamBodyError extends Error {}

export { getServiceRoot as getWorkbenchServiceRoot, readSourceSelectedOrganization as readStrictWorkbenchOrganization };
