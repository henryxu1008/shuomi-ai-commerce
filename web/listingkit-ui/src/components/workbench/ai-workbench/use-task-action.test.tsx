import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useTaskAction } from "./use-task-action";

const scope = { userId: "actor", organizationId: "org-a" };
const id = "550e8400-e29b-41d4-a716-446655440000";
const task = { id, conversationId: id, proposalId: id, title: "商品标题", goalSummary: "优化标题",
  createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true, state: "PAUSED", agentRevision: "3",
  canStart: false, canReconcile: false, canResume: true, canReview: false, productDetailsAvailable: true };
const feedback = "  保留原文案\n补充材质  ";
afterEach(() => { cleanup(); sessionStorage.clear(); vi.unstubAllGlobals() });

function responses(...errors: [number, string][]) {
  const writes: { url: string; key: string | null; body: BodyInit | null | undefined }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    writes.push({ url, key: new Headers(init.headers).get("Idempotency-Key"), body: init.body });
    const next = errors.shift();
    return next ? Response.json({ code: next[1] }, { status: next[0] }) : Response.json({ task, replay: true });
  }));
  return writes;
}
async function mount() {
  const page = renderHook(() => useTaskAction(scope, id, false));
  await waitFor(() => expect(page.result.current.restored).toBe(true));
  return page;
}

it.each(["start", "resume", "review"] as const)("preserves an uncertain %s through auth and service failures, including reopening", async action => {
  const writes = responses([503, "TASK_OUTCOME_UNKNOWN"], [401, "AUTHENTICATION_REQUIRED"],
    [403, "FORBIDDEN"], [503, "DEPENDENCY_UNAVAILABLE"]);
  const first = await mount();
  act(() => first.result.current.setFeedback(feedback));
  await act(async () => { await first.result.current.act(action, undefined, "2") });
  const slot = sessionStorage.key(0)!, original = sessionStorage.getItem(slot);
  expect(original).toBeTruthy();
  first.unmount();
  const { result } = await mount();
  expect(writes).toHaveLength(1);
  const refresh = vi.fn(async () => {});
  const verify = () => act(async () => {
    await result.current.act(action, result.current.uncertain!.attempt, "3", refresh);
  });
  for (const message of [/登录/, /权限/, /暂时无法核实/]) {
    await verify();
    expect(sessionStorage.getItem(slot)).toBe(original);
    expect(result.current.uncertain?.action).toBe(action);
    expect(result.current.error).toMatch(message);
    expect(refresh).not.toHaveBeenCalled();
    if (action === "resume") expect(result.current.feedback).toBe(feedback);
  }
  await verify();
  expect(refresh).toHaveBeenCalledOnce();
  expect(result.current.uncertain).toBeUndefined();
  const lookup = action === "review" ? { ...writes[0], url: `/api/workbench/tasks/${id}/review-receipt` } : writes[0];
  expect(writes).toEqual([writes[0], ...Array(4).fill(lookup)]);
  expect(writes[0].url).toBe(`/api/workbench/tasks/${id}/${action}`);
  if (action === "resume") expect(JSON.parse(String(writes[0].body))).toEqual({ revision: "2", feedback });
  expect(sessionStorage.getItem(slot)).toBeNull();
});

it.each(["start", "resume", "review"] as const)("retains the first %s when the committed task projection is unavailable", async action => {
  const writes = responses([404, "NOT_FOUND"], [404, "NOT_FOUND"]);
  const first = await mount();
  act(() => first.result.current.setFeedback(feedback));
  await act(async () => { await first.result.current.act(action, undefined, "2") });
  expect(first.result.current.uncertain?.action).toBe(action);
  expect(first.result.current.error).not.toMatch(/不存在|已完成|已提交|已成功|权限|NOT_FOUND/);
  const slot = sessionStorage.key(0)!;
  const original = sessionStorage.getItem(slot);
  expect(original).toBeTruthy();
  first.unmount();
  const { result } = await mount();
  expect(writes).toHaveLength(1);
  const verify = () => act(async () => { await result.current.act(action, result.current.uncertain!.attempt, "3") });
  await verify();
  expect(sessionStorage.getItem(slot)).toBe(original);
  await verify();
  const lookup = action === "review" ? { ...writes[0], url: `/api/workbench/tasks/${id}/review-receipt` } : writes[0];
  expect(writes[0].url).toBe(`/api/workbench/tasks/${id}/${action}`);
  expect(writes).toEqual([writes[0], lookup, lookup]);
  expect(result.current.uncertain).toBeUndefined();
  expect(sessionStorage.getItem(slot)).toBeNull();
});

it.each([[403, "FORBIDDEN"], [503, "DEPENDENCY_UNAVAILABLE"]] as const)(
  "does not retain a first %i rejection and unlocks on explicit revision mismatch", async (status, code) => {
  const writes = responses([status, code], [503,"OUTCOME_UNKNOWN"], [409,"REVISION_MISMATCH"]);
  const { result } = await mount();
  act(() => result.current.setFeedback(feedback));
  const submit = () => act(async () => { await result.current.act("resume", result.current.uncertain?.attempt, "2") });
  await submit();
  expect(sessionStorage.length).toBe(0);
  await submit();
  expect(sessionStorage.length).toBe(1);
  await submit();
  expect(sessionStorage.length).toBe(0);
  expect(result.current.uncertain).toBeUndefined();
  expect(writes[0].key).not.toBe(writes[1].key);
  expect(writes[1]).toEqual(writes[2]);
});

it("does not replay a changed or replaced resume marker", async () => {
  const writes = responses([503, "TASK_OUTCOME_UNKNOWN"]);
  const { result } = await mount();
  act(() => result.current.setFeedback(feedback));
  await act(async () => { await result.current.act("resume", undefined, "2") });
  const slot = sessionStorage.key(0)!;
  const replacement = JSON.stringify({ key: crypto.randomUUID(), revision: "3", feedback: "其他输入" });
  sessionStorage.setItem(slot, replacement);
  await act(async () => { await result.current.act("resume", result.current.uncertain!.attempt, "3") });
  expect(writes).toHaveLength(1);
  expect(sessionStorage.getItem(slot)).toBe(replacement);
});

it("does not clear the frozen Resume input for a different task's success receipt",async()=>{
  const writes=responses([503,"TASK_OUTCOME_UNKNOWN"]);
  const {result}=await mount();
  act(()=>result.current.setFeedback(feedback));
  await act(async()=>{await result.current.act("resume",undefined,"2")});
  const slot=sessionStorage.key(0)!, original=sessionStorage.getItem(slot);
  const other={...task,id:"61616161-6161-4161-8161-616161616161"};
  vi.mocked(fetch).mockResolvedValueOnce(Response.json({task:other,replay:true}));
  const verify=()=>act(async()=>{await result.current.act("resume",result.current.uncertain!.attempt,"3")});
  await verify();
  expect(sessionStorage.getItem(slot)).toBe(original);
  expect(result.current.uncertain?.action).toBe("resume");
  await verify();
  expect(writes).toEqual([writes[0],writes[0]]);
  expect(sessionStorage.getItem(slot)).toBeNull();
});
