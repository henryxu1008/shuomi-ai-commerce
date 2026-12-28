import { isBrowserCapturePath, isBrowserCaptureRequestURL } from "@/lib/contracts/browser-capture";
import {agentPath,ownAgentPath} from "@/lib/contracts/product-agent";
import {materialsPath} from "@/lib/contracts/listing-materials";
import {supplyPath} from "@/lib/contracts/supply-chain";
import { aiWorkbenchPath } from "@/lib/contracts/ai-workbench";
import { collectionPath } from "@/lib/contracts/product-collection";
import {isPlainReplyEventStream,plainReplyEventStream} from "@/lib/contracts/plain-reply-stream";
import {planPath} from "@/lib/contracts/acquisition-plan";
import { imageSetMethods, imageSetPath, imageSetRoutes } from "@/lib/contracts/product-image-set";
import {analysisMethods,analysisPath,analysisRoutes} from "@/lib/contracts/product-image-analysis";
import { NextRequest } from "next/server";

import { serverAuth } from "@/auth";
import {
  buildWorkbenchBrowserResponse,
  buildWorkbenchUpstreamRequest,
  workbenchProtocolError,
} from "@/lib/server/workbench-proxy";
import { readZitadelIdentityFromSession } from "@/lib/server/zitadel-auth";
import { readZitadelServerAccessToken } from "@/lib/server/zitadel-server-token";

export const dynamic = "force-dynamic";

const UPSTREAM_TIMEOUT_MS = 15_000;
const SHOPIFY_CHANNEL_TIMEOUT_MS = 130_000;
const ACQUISITION_TIMEOUT_MS = 22_000;
// Preserve the backend's 30s image window plus bounded proxy transport time.
const IMAGE_SET_TIMEOUT_MS = 32_000;
const SHEIN_PUBLICATION_TIMEOUT_MS = 32_000;
const GOOGLE_LISTING_TIMEOUT_MS = 62_000;
const SHOPIFY_MEDIA_PREVIEW_TIMEOUT_MS = 69_000;

type AuthenticatedWorkbenchRequest = NextRequest & { auth?: unknown };
type WorkbenchDispatchState = {
  dispatched: boolean;
  requestId: string;
  sourceRequest: boolean;
  sourceMutation: boolean;
  acquisitionRequest: boolean;
  endStream?: (abortUpstream: boolean) => void;
};
type WorkbenchRouteContext = {
  params: Promise<{ path: string[] }>;
  dispatchState: WorkbenchDispatchState;
};

async function proxyWorkbenchRequest(
  request: AuthenticatedWorkbenchRequest,
  { params, dispatchState }: WorkbenchRouteContext,
) {
  if (request.signal.aborted) return deadlineFailure(dispatchState);
  const { path } = await params;
  if (request.signal.aborted) return deadlineFailure(dispatchState);
  const session = request.auth as never;
  const identity = readZitadelIdentityFromSession(session);
  const actorSubject =
    typeof identity?.userId === "string" ? identity.userId : "";
  const accessToken = readZitadelServerAccessToken(request.auth as never);
  if (!accessToken || (isSourceMutation(request.method, path) && !actorSubject)) {
    return workbenchProtocolError(
      401,
      "AUTHENTICATION_REQUIRED",
      "Authentication is required",
    );
  }

  const upstreamRequest = await buildWorkbenchUpstreamRequest(
    request,
    path,
    accessToken,
    actorSubject,
  );
  if (upstreamRequest instanceof Response) {
    return request.signal.aborted
      ? deadlineFailure(dispatchState)
      : upstreamRequest;
  }
  dispatchState.requestId = upstreamRequest.requestId;
  dispatchState.acquisitionRequest =
    upstreamRequest.responseContract.startsWith("product-acquisition-plan-") ||
    upstreamRequest.responseContract === "product-acquisition" ||
    upstreamRequest.responseContract === "product-acquisition-product" ||
    upstreamRequest.responseContract.startsWith("acquisition-image-");
  dispatchState.sourceRequest = dispatchState.acquisitionRequest || upstreamRequest.responseContract.startsWith("source-account-");
  dispatchState.sourceMutation = upstreamRequest.sourceMutation;
  if (request.signal.aborted) return deadlineFailure(dispatchState);
  try {
    dispatchState.dispatched = true;
    const upstream = await fetch(upstreamRequest.url, {
      ...upstreamRequest.init,
      redirect: "manual",
      signal: request.signal,
    });
    const response = await buildWorkbenchBrowserResponse(
      upstream,
      upstreamRequest.responseContract,
      upstreamRequest.expectedStoreId,
      {
        sourceMutation: upstreamRequest.sourceMutation,
        shopifyDraftConfirmation: upstreamRequest.shopifyDraftConfirmation,
        requestId: upstreamRequest.requestId,
        signal: request.signal,
        plainStreamEnd: new Headers(upstreamRequest.init.headers).get("Accept")===plainReplyEventStream
          ? dispatchState.endStream : undefined,
      },
    );
    return request.signal.aborted ? deadlineFailure(dispatchState) : response;
  } catch {
    if (request.signal.aborted) return deadlineFailure(dispatchState);
    if (dispatchState.sourceMutation && dispatchState.dispatched) {
      return unknownMutationFailure(dispatchState.requestId, dispatchState.acquisitionRequest);
    }
    return workbenchProtocolError(
      502,
      "DEPENDENCY_UNAVAILABLE",
      "Workbench upstream is unavailable",
      dispatchState.requestId,
    );
  }
}

const authenticatedProxyRequest = serverAuth(async (request, context) =>
  proxyWorkbenchRequest(
    request as AuthenticatedWorkbenchRequest,
    context as unknown as WorkbenchRouteContext,
  ),
) as (
  request: NextRequest,
  context: WorkbenchRouteContext,
) => Promise<Response | void> | Response | void;

async function handleWorkbenchRequest(
  request: NextRequest,
  context: { params: Promise<{ path: string[] }> },
) {
  const dispatchState: WorkbenchDispatchState = {
    dispatched: false,
    requestId: "",
    sourceRequest: isSourceRequestURL(request.url),
    sourceMutation: isSourceMutationURL(request.method, request.url),
    acquisitionRequest: isAcquisitionRequestURL(request.method, request.url),
  };
  const controller = new AbortController();
  let resolveAbort = () => {};
  const aborted = new Promise<Response>((resolve) => {
    resolveAbort = () => resolve(deadlineFailure(dispatchState));
    controller.signal.addEventListener("abort", resolveAbort, { once: true });
  });
  const abort = () => controller.abort();
  request.signal.addEventListener("abort", abort, { once: true });
  if (request.signal.aborted) abort();
  const path = new URL(request.url).pathname.split("/").filter(Boolean).slice(2);
  const workbenchAction = aiWorkbenchPath(request.method, path) ?? "";
  const imageSetRequest = workbenchAction.startsWith("chat-gallery-") || imageSetRoutes.some((action) => imageSetMethods[action] === request.method && imageSetPath(path, action) !== null);
  const ownAgentRunRequest = path[4] === "runs" && ownAgentPath(path) !== null &&
    (request.method === "GET" && path.length === 6 || request.method === "POST" && (path.length === 5 || path.length === 7));
  const agentRequest=analysisRoutes.some(a=>analysisMethods[a]===request.method&&analysisPath(path,a)!==null)||agentPath(path)!==null || ownAgentRunRequest || ["materials-start","materials-resume","materials-adopt"].includes(materialsPath(request.method,path)??"") || ["chat-turn-submit", "chat-turn-recover", "project-plan-generate", "message", "store-route", "confirm", "task-start", "task-resume", "task-review"].includes(workbenchAction);
  const supplyAction=supplyPath(request.method,path)??"";
  const shopifyChannelRequest = supplyAction.startsWith("shopify-channel-") ||
    workbenchAction === "message-listing-recovery-preview" || workbenchAction === "message-listing-recovery-confirm" ||
    workbenchAction==="message-listing-delivery" ||
    (workbenchAction === "message-listing-action" && ["publish","delivery_repair"].includes(path.at(-1)??"")) ||
    (workbenchAction === "message-listing-continue" && ["continue-publication","delivery-recheck"].includes(path.at(-1)??""));
  const sheinPublicationRequest=["shein-status","shein-shelf-prepare","shein-shelf-confirm","shein-shelf-result"].includes(supplyAction);
  const amazonListingRequest=supplyAction.startsWith("amazon-");
  const shopifyMediaPreviewRequest=supplyAction==="shopify-draft-media-preview";
  const skillGeneration = ["skill-authoring-start", "skill-authoring-recover-generation"].includes(workbenchAction);
  const ownIntakeSave = workbenchAction === "own-intake-proposal" || workbenchAction === "own-intake-save" || workbenchAction === "own-intake-continue";
  const googleListing = path[0] === "supply-preparations" && path[1] === "google";
  const multiStoreMetrics = workbenchAction === "task-cockpit-metrics" || supplyAction === "cockpit-metrics" || supplyAction === "submission-overview-metrics";
  const timeout = setTimeout(abort, multiStoreMetrics ? 12_000 : shopifyChannelRequest ? SHOPIFY_CHANNEL_TIMEOUT_MS : googleListing ? GOOGLE_LISTING_TIMEOUT_MS : shopifyMediaPreviewRequest?SHOPIFY_MEDIA_PREVIEW_TIMEOUT_MS:amazonListingRequest?105000:sheinPublicationRequest?SHEIN_PUBLICATION_TIMEOUT_MS:planPath(request.method,path)?52000:imageSetRequest ? IMAGE_SET_TIMEOUT_MS : agentRequest || skillGeneration || ownIntakeSave ?125000:dispatchState.acquisitionRequest ? ACQUISITION_TIMEOUT_MS : UPSTREAM_TIMEOUT_MS);
  const cleanup = () => {
    clearTimeout(timeout);
    request.signal.removeEventListener("abort", abort);
    controller.signal.removeEventListener("abort", resolveAbort);
    controller.signal.removeEventListener("abort", cleanup);
  };
  dispatchState.endStream = (abortUpstream) => {
    cleanup();
    if (abortUpstream) abort();
  };
  controller.signal.addEventListener("abort",cleanup,{once:true});
  let streaming=false;
  try {
    const scopedRequest = new NextRequest(request, { signal: controller.signal });
    const result = await Promise.race([
      authenticatedProxyRequest(scopedRequest, {
        ...context,
        dispatchState,
      }),
      aborted,
    ]);
    streaming=Boolean(result && isPlainReplyEventStream(result));
    return result ?? workbenchProtocolError(
      503,
      "DEPENDENCY_UNAVAILABLE",
      "Workbench upstream is unavailable",
      dispatchState.requestId,
    );
  } catch {
    return controller.signal.aborted
      ? deadlineFailure(dispatchState)
      : workbenchProtocolError(
          502,
          "DEPENDENCY_UNAVAILABLE",
          "Workbench upstream is unavailable",
          dispatchState.requestId,
        );
  } finally {
    // A streamed Response is returned after headers, not after the body.
    // The bounded stream owns cancellation and timeout until EOF.
    if (!streaming) cleanup();
  }
}

export const GET = handleWorkbenchRequest;
export const PUT = handleWorkbenchRequest;
export const POST = handleWorkbenchRequest;
export const PATCH = handleWorkbenchRequest;
export const DELETE = handleWorkbenchRequest;

function isSourceMutation(method: string, path: string[]) {
  if (method === "POST" && (imageSetPath(path,"delivery-confirm") || imageSetPath(path,"delivery-close"))) return true;
  if(method==="POST"&&analysisRoutes.some(a=>analysisMethods[a]==="POST"&&analysisPath(path,a)!==null))return true;
  if(method==="POST"&&materialsPath(method,path))return true;
  if(method==="POST"&&planPath(method,path))return true;
  if(supplyPath(method,path)==="shopify-channel-confirm")return true;
  if (collectionPath(method.toUpperCase(), path) === "command") return true;
  const workbench = aiWorkbenchPath(method, path);
  if (workbench?.startsWith("chat-gallery-")) return workbench==="chat-gallery-confirm"||workbench==="chat-gallery-storyboard-confirm"||workbench==="chat-gallery-recover";
  if (workbench === "own-intake-read") return false;
  if (workbench?.startsWith("project-plan-")) return workbench === "project-plan-generate";
  if (workbench === "message-listing-recovery-preview" || workbench === "message-listing-target-check") return false;
  if (workbench && !["chat-turn-read", "plain-reply-read", "conversation-list", "conversation-read", "task-list", "task-cockpit-metrics", "task-read", "scope-options", "task-scope-options"].includes(workbench)) return true;
  if(method.toUpperCase()==="POST" && agentPath(path)!==null)return true;
  if (method === "POST" && isBrowserCapturePath(method, path)) return true;
  if (method.toUpperCase() === "GET" && path[3] === "by-key" && isBrowserCapturePath(method, path)) return true;

  return (
    method.toUpperCase() === "POST" &&
    ((path[0] === "sourcing" && path[1] === "1688" && path[2] === "acquisitions" &&
      (path.length === 3 || (path.length === 4 && path[3] === "verify") ||
        (path.length === 5 && path[4] === "main-image") ||
        (path.length === 8 && path[4] === "main-image" && path[5] === "runs" && path[7] === "approve"))) ||
    (path[0] === "source-accounts" &&
    (path.length === 1 ||
      (path.length === 3 && ["enable", "disable"].includes(path[2] ?? "")))))
  );
}

function isAcquisitionRequestURL(method: string, rawURL: string) {
  if(planPath(method,new URL(rawURL).pathname.split("/").filter(Boolean).slice(2)))return true;
  if (isBrowserCaptureRequestURL(method, rawURL)) return true;

  const path = new URL(rawURL).pathname;
  const base = "/api/workbench/sourcing/1688/acquisitions";
  if (method === "POST" && (path === base || path === `${base}/verify`)) return true;
  if (method !== "GET" && method !== "POST") return false;
  if (!path.startsWith(`${base}/`)) return false;
  const suffix = path.slice(base.length + 1);
  const id = "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[89ab][0-9a-f]{3}-[0-9a-f]{12}";
  if (method === "POST") return new RegExp(`^${id}\\/main-image(?:\\/runs\\/${id}\\/approve)?$`).test(suffix);
  return new RegExp(`^${id}(?:\\/product|\\/main-image\\/candidates|\\/main-image\\/runs\\/${id})?$`).test(suffix);
}

function isSourceRequestURL(rawURL: string) {
  if(planPath("GET",new URL(rawURL).pathname.split("/").filter(Boolean).slice(2))||planPath("POST",new URL(rawURL).pathname.split("/").filter(Boolean).slice(2)))return true;
  if (isBrowserCaptureRequestURL("POST", rawURL) || isBrowserCaptureRequestURL("GET", rawURL)) return true;

  const path = new URL(rawURL).pathname.split("/").filter(Boolean);
  if (path[0] === "api" && path[1] === "workbench" && (collectionPath("GET", path.slice(2)) || collectionPath("POST", path.slice(2)))) return true;
  if (path[0] === "api" && path[1] === "workbench" && aiWorkbenchPath("GET", path.slice(2))) return true;
  return (
    path[0] === "api" &&
    path[1] === "workbench" &&
    (path[2] === "source-accounts" || (path[2] === "sourcing" && path[3] === "1688" && path[4] === "acquisitions"))
  );
}

function isSourceMutationURL(method: string, rawURL: string) {
  const path = new URL(rawURL).pathname.split("/").filter(Boolean).slice(2);
  return isSourceMutation(method, path);
}

function deadlineFailure(state: WorkbenchDispatchState) {
  if (state.sourceMutation && state.dispatched) {
    return unknownMutationFailure(state.requestId, state.acquisitionRequest);
  }
  if (state.sourceRequest) {
    return workbenchProtocolError(
      504,
      "DEADLINE_EXCEEDED",
      "Workbench request deadline exceeded",
      state.requestId,
    );
  }
  return workbenchProtocolError(
    502,
    "DEPENDENCY_UNAVAILABLE",
    "Workbench upstream is unavailable",
    state.requestId,
  );
}

function unknownMutationFailure(requestId: string, acquisition = false) {
  return workbenchProtocolError(
    503,
    "OUTCOME_UNKNOWN",
    acquisition ? "Acquisition or main-image action outcome is unknown" : "Workbench mutation outcome is unknown",
    requestId,
  );
}

function rejectUnsupportedRequest() {
  return workbenchProtocolError(
    405,
    "INVALID_REQUEST",
    "Workbench method is not allowed",
  );
}

export const HEAD = rejectUnsupportedRequest;
export const OPTIONS = rejectUnsupportedRequest;
