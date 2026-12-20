import type { UseQueryResult } from "@tanstack/react-query";
import { MarketAPIError } from "@/lib/api/supply-market";
import { type canRetryResume, matchesDecisionRequest } from "@/lib/contracts/product-selection";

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
