import { afterEach, expect, it, vi } from "vitest";
import { getResourceEvents, parseOwnedModelUsage, parseResourceEvents } from "./resource-events";
afterEach(() => vi.unstubAllGlobals());
const row = {
  event_id: "event-1",
  operation_id: "operation-1",
  resource_type: "ai_point",
 unit_version:"ai-micropoint-v1",
  quantity: "7",
  available_delta: "23",
  allocated_delta: "0",
  reserved_delta: "-30",
  consumed_delta: "7",
  available_after: "93",
  allocated_after: "0",
  reserved_after: "0",
  consumed_after: "7",
  reason: "consumed",
  source_type: "model_invocation_v1",
  source_identity: "invocation-1",
  occurred_at: "2026-09-29T00:00:00Z",
};
it("keeps native resource units and exact signed quantities without accepting invalid integers", () => {
  expect(
    parseResourceEvents({
      organization_id: "org-B",
      items: [row],
      next_cursor: null,
    }),
  ).not.toBeNull();
  for (const changed of [
    { ...row, quantity: "invalid" },
    { ...row, purpose: "unknown_purpose" },
    { ...row, purpose: "chat_planning", source_type: "local_ai_trial_v1" },
    { ...row, available_after: "-1" },
    { ...row, consumed_delta: "9223372036854775808" },
  ]) {
    expect(() =>
      parseResourceEvents({
        organization_id: "org-B",
        items: [changed],
        next_cursor: null,
      }),
    ).not.toThrow();
    expect(
      parseResourceEvents({
        organization_id: "org-B",
        items: [changed],
        next_cursor: null,
      }),
    ).toBeNull();
  }
});
it("binds bounded filters and event pages to the current enterprise", async () => {
  const fetcher = vi
    .fn()
    .mockResolvedValue(
      Response.json({
        organization_id: "org-A",
        items: [row],
        next_cursor: null,
      }),
    );
  vi.stubGlobal("fetch", fetcher);
  await expect(
    getResourceEvents("user-B", "org-B", {
      resourceType: "ai_point",
      deductionsOnly: true,
      cursor: "original",
    }),
  ).rejects.toMatchObject({ code: "INVALID_UPSTREAM_RESPONSE" });
  expect(fetcher.mock.calls[0][0]).toBe(
    "/api/workbench/commercial/resources/events?limit=50&include_purpose=true&resource_type=ai_point&deductions_only=true&cursor=original",
  );
});

it("distinguishes measured zero, unsent and unknown owned-channel usage", () => {
  const base = { started_at: "2026-11-18T10:00:00Z", purpose: "aiworkbench_chat_plan", model: "gpt-5.4-mini" };
  const items = [
    { ...base, invocation_id: "zero", status: "observed", input_tokens: 0, output_tokens: 0 },
    { ...base, invocation_id: "unsent", status: "not_sent" },
    { ...base, invocation_id: "unknown", status: "unknown" },
  ];
  expect(parseOwnedModelUsage({ organization_id: "org-B", items, next_cursor: null })?.items).toEqual(items);
  expect(parseOwnedModelUsage({ organization_id: "org-B", items: [{ ...items[2], input_tokens: 0 }], next_cursor: null })).toBeNull();
});

it.each([
  ["aiworkbench_chat_plan", "chat_reply"],
  ["aiworkbench_chat_plan", "chat_planning"],
  ["commerce.goal.decision", "chat_reply"],
  ["commerce.goal.decision", "commerce_goal"],
])("accepts the same verified purpose for points and %s (%s) without replacing the operation", (operation, purpose) => {
  const page = { organization_id: "org-B", next_cursor: null };
  const event = { ...row, purpose };
  expect(parseResourceEvents({ ...page, items: [event] })?.items[0]).toEqual(event);
  const owned = {
    invocation_id: "original", started_at: row.occurred_at, purpose: operation, usage_purpose: purpose,
    model: "same-model", status: "unknown",
  };
  expect(parseOwnedModelUsage({ ...page, items: [owned] })?.items[0]).toEqual(owned);
  expect(parseOwnedModelUsage({ ...page, items: [{ ...owned, usage_purpose: "unexpected" }] })).toBeNull();
  expect(parseOwnedModelUsage({ ...page, items: [{ ...owned, purpose: "product_agent_decision" }] })).toBeNull();
});
