import type { UseQueryResult } from "@tanstack/react-query";
import { MarketAPIError } from "@/lib/api/supply-market";
import { type canRetryResume, matchesDecisionRequest } from "@/lib/contracts/product-selection";
import type { ConfigurationScope } from "@/lib/api/agent-configuration";
import { templateAuthority } from "./template-receipt-scope";

// Both owners allow facts without a model. Direct run and preparation reads
// additionally require the local Agent grant, independent of list discovery.
export function decisionAccess(
  scope: ConfigurationScope,
  {effectiveMemberId, roles, permissions}: {effectiveMemberId?: string; roles: string[]; permissions: string[]},
  source: "products" | "shops",
) {
  const authority = templateAuthority(scope.userId, scope.organizationId, effectiveMemberId, roles, permissions);
  const canInspect = !!effectiveMemberId && permissions.includes("workbench.agent.use") && (source === "products"
    ? permissions.includes("workbench.collection.read")
    : permissions.includes("workbench.cockpit.stores.read") && permissions.includes("workbench.cockpit.advice.read"));
  return {authority, canInspect, canRead: canInspect && permissions.includes("local_agent.write")};
}

export function decisionAccessDenied(error: unknown) {
  return error instanceof MarketAPIError && (error.status === 401 || error.status === 403 ||
    error.code === "IDENTITY_CONTEXT_CHANGED" || error.code === "ORGANIZATION_CONTEXT_CHANGED");
}

type Run = Parameters<typeof canRetryResume>[1];
type Prepared = Pick<Run, "contextId" | "requestKey" | "configurationSnapshotRef">;

// History and the saved preparation share a viewer. Only a completed read of
// the saved request can decide whether to start it or retire its local pointer.
export function preparedRunActions(
  prepared: Prepared | undefined,
  pointer: { contextId: string; key: string } | null,
  run: Pick<UseQueryResult<Run>, "data" | "error" | "fetchStatus">,
) {
  const current = !!prepared && pointer?.contextId === prepared.contextId && pointer.key === prepared.requestKey;
  const ready = current && run.fetchStatus === "idle";
  // A previously observed run can become unreadable (including 404 for an
  // archived product). Its cached result cannot authorize either action.
  const canStart = ready && !run.data && run.error instanceof MarketAPIError &&
    run.error.status === 404 && run.error.code === "NOT_FOUND";
  const matched = ready && !run.error && run.data &&
    matchesDecisionRequest({ ...pointer, body: prepared }, run.data) ? run.data : undefined;
  const canClear = canStart || (!!matched && matched.phase !== "running" &&
    matched.usageStatus !== "pending" && matched.usageStatus !== "unknown_reserved");
  return { current, canStart, canClear, unavailable: ready && !canStart && !matched };
}
