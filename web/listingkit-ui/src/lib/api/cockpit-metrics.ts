import type { z } from "zod";
import { cockpitMetricsFilter, type CockpitMetricsFilter } from "@/lib/contracts/cockpit-metrics";
import type { CockpitScope } from "./operations-cockpit";
import { readBoundedStrictJSON } from "./strict-json-response";

export async function readCockpitMetrics<T>(
  scope: CockpitScope, owner: "supply-preparations" | "tasks" | "submission-overview" | "walmart-feed" | "tiktok-publish" | "shein-publish" | "temu-create", filter: CockpitMetricsFilter,
  schema: z.ZodType<T>, signal: AbortSignal,
) {
  const path = owner === "submission-overview" || owner === "walmart-feed" || owner === "tiktok-publish" || owner === "shein-publish" || owner === "temu-create"
    ? "supply-preparations/" + owner + "-metrics"
    : owner + "/cockpit-metrics";
  const aggregate = owner === "supply-preparations" || owner === "tasks" || owner === "submission-overview";
  const input = cockpitMetricsFilter.parse(filter);
  if (!aggregate && input.storeIds.length !== 1) throw new Error("Expected a single store");
  const query = aggregate ? "" : "?" + new URLSearchParams({
    startDate: input.startDate, endDate: input.endDate, storeId: input.storeIds[0],
  });
  const response = await fetch("/api/workbench/" + path + query, {
    method: aggregate ? "POST" : "GET",
    body: aggregate ? JSON.stringify(input) : undefined,
    signal,
    cache: "no-store",
    credentials: "same-origin",
    redirect: "error",
    headers: {
      Accept: "application/json",
      ...(aggregate ? {"Content-Type":"application/json"} : {}),
      "X-Expected-User-ID": scope.userId,
      "X-Expected-Organization-ID": scope.organizationId,
    },
  });
  if (response.status === 401 || response.status === 403) return { message: "当前身份无查看权限" };
  if (!response.ok) throw new Error("Cockpit metrics unavailable");
  const result = schema.parse(await readBoundedStrictJSON(response, 4096, signal));
  return { result };
}
