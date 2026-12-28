import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { WorkbenchContextProvider } from "@/components/providers/workbench-context-provider";
import { AcquisitionAPIError, type AcquisitionOperation } from "@/lib/api/product-acquisition";
import { WORKBENCH_CONTEXT_QUERY_KEY } from "@/lib/api/workbench-context";
import { installCreationLocks } from "../resources/creation-lock.fixture";
import { AcquisitionPage } from "./acquisition-page";

const calls = vi.hoisted(() => ({ acquire: vi.fn(), verify: vi.fn(), read: vi.fn(), push: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: calls.push }), useSearchParams: () => new URLSearchParams() }));
vi.mock("@/lib/api/product-acquisition", async original => ({ ...await original<object>(), acquire1688: calls.acquire, verify1688: calls.verify, readAcquisition: calls.read }));
vi.mock("./product-agent-panel", () => ({ ProductAgentPanel: () => null }));

const operationId = "11111111-1111-4111-8111-111111111111";
const storageKey = "listingkit.acquisition.intent";
function context(userId = "actor-A", organizationId = "organization-A") {
  return { user: { id: userId }, homeOrganizationId: organizationId, effectiveOrganizationId: organizationId, effectiveMemberId: "member-A", selectionRequired: false, organizations: [{ id: organizationId, name: organizationId, roles: [], permissions: ["product_sourcing.write"] }] };
}
function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return { client, ...render(<QueryClientProvider client={client}><WorkbenchContextProvider><AcquisitionPage /></WorkbenchContextProvider></QueryClientProvider>) };
}
async function submit() {
  await userEvent.type(await screen.findByLabelText("1688 商品页或 offer ID"), "123");
  await userEvent.click(screen.getByRole("button", { name: "提交采集" }));
}
beforeEach(() => {
  installCreationLocks();
  localStorage.clear(); sessionStorage.clear();
  calls.acquire.mockReset(); calls.verify.mockReset(); calls.read.mockReset(); calls.push.mockReset();
  vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockImplementation(async () => Response.json(context())));
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); localStorage.clear(); sessionStorage.clear(); });

const original = { userId: "actor-A", organizationId: "organization-A", key: operationId, source: "https://detail.1688.com/offer/123.html" };
const newer = { ...original, key: "22222222-2222-4222-8222-222222222222", source: "https://detail.1688.com/offer/456.html" };
const verifyButton = { name: "使用原 key 核实" };
const published = { outcome: "published", operationId, productKey: "crawler:1688:123" };
function holdReply() {
  let finish!: (result: unknown) => void;
  const response = new Promise(resolve => { finish = resolve; });
  return { response, finish };
}

it("keeps the shared slot locked from empty admission through terminal cleanup without queuing the competing click", async () => {
  const reply = holdReply();
  calls.acquire.mockReturnValue(reply.response);
  const lock = vi.spyOn(navigator.locks, "request");
  const pageA = mount(), pageB = mount();
  for (const page of [pageA, pageB]) {
    await userEvent.type(await within(page.container).findByPlaceholderText(/1688.com/), "123");
  }
  for (const page of [pageA, pageB]) {
    await userEvent.click(within(page.container).getByRole("button", { name: "提交采集" }));
  }
  expect(lock).toHaveBeenCalledTimes(2);
  expect(lock).toHaveBeenCalledWith(storageKey, { ifAvailable: true }, expect.any(Function));
  expect(await within(pageB.container).findByRole("alert")).toHaveTextContent(/另一页面/);
  expect(calls.acquire).toHaveBeenCalledOnce();
  const available = await navigator.locks.request(storageKey, { ifAvailable: true }, lock => !!lock);
  expect(available).toBe(false);
  await act(async () => reply.finish(published));
  expect(calls.acquire).toHaveBeenCalledOnce();
  expect(calls.push).toHaveBeenCalledOnce();
  expect(localStorage.getItem(storageKey)).toBeNull();
});

it.each(["verify", "continue", "quota"] as const)("does not replay a busy original from another window (%s)", async action => {
  const raw = JSON.stringify(action === "quota" ? { ...original, quotaPaused: true } : original);
  localStorage.setItem(storageKey, raw);
  const button = { name: action === "quota" ? "补足额度后使用原 key 重试" : action === "verify" ? verifyButton.name : "继续原请求" };
  const reply = holdReply();
  calls.verify.mockReturnValue(reply.response);
  calls.acquire.mockReturnValue(reply.response);
  const a = mount(), b = mount();
  for (const page of [a, b]) await userEvent.click(await within(page.container).findByRole("button", button));
  expect(calls.verify).toHaveBeenCalledTimes(action === "verify" ? 1 : 0);
  expect(calls.acquire).toHaveBeenCalledTimes(action === "verify" ? 0 : 1);
  expect(localStorage.getItem(storageKey)).toBe(raw);
  await act(async () => reply.finish({ outcome: "failed", operationId }));
  expect(localStorage.getItem(storageKey)).toBeNull();
});

it.each(["absent", "denied"] as const)("fails closed without cross-window exclusion (%s)", async condition => {
  if (condition === "absent") Object.defineProperty(navigator, "locks", { configurable: true, value: undefined });
  else vi.spyOn(navigator.locks, "request").mockRejectedValue(new Error("denied"));
  mount(); await submit();
  expect(await screen.findByRole("alert")).toHaveTextContent(/跨页/);
  expect(localStorage.getItem(storageKey)).toBeNull();
  expect(calls.acquire).not.toHaveBeenCalled();
});

it.each(["replace", "clear", "quota", "event"] as const)("does not accept a stale verification after a slot change (%s)", async action => {
  localStorage.setItem(storageKey, JSON.stringify(original));
  const reply = holdReply();
  calls.verify.mockReturnValue(reply.response);
  mount(); await userEvent.click(await screen.findByRole("button", verifyButton));
  await waitFor(() => expect(calls.verify).toHaveBeenCalledOnce());
  const next = action === "quota" ? { ...original, quotaPaused: true } : newer;
  if (action === "clear") localStorage.removeItem(storageKey);
  else localStorage.setItem(storageKey, JSON.stringify(next));
  if (action === "event") {
    act(() => { window.dispatchEvent(new StorageEvent("storage", { key: storageKey })); });
    expect(calls.verify.mock.calls[0][1].aborted).toBe(true);
  }
  await act(async () => reply.finish(published));
  expect(calls.push).not.toHaveBeenCalled();
  expect(screen.queryByText(new RegExp(operationId))).toBeNull();
  if (action === "clear") {
    expect(localStorage.getItem(storageKey)).toBeNull();
    expect(screen.getByRole("button", { name: "提交采集" })).toBeEnabled();
  } else {
    expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(next);
    expect(screen.getByLabelText("1688 商品页或 offer ID")).toHaveValue(next.source);
    if (action === "quota") expect(screen.getByRole("button", { name: /补足额度/ })).toBeEnabled();
  }
});

it("does not restore a removed request or submit a stale click from an old tab", async () => {
  localStorage.setItem(storageKey, JSON.stringify(original));
  mount(); const button = await screen.findByRole("button", { name: "继续原请求" });
  localStorage.removeItem(storageKey);
  await userEvent.click(button);
  expect(calls.acquire).not.toHaveBeenCalled();
  expect(localStorage.getItem(storageKey)).toBeNull();
  expect(screen.getByRole("button", { name: "提交采集" })).toBeEnabled();
});

it("preserves a missing verification receipt until the operator explicitly continues the exact request", async () => {
  localStorage.setItem(storageKey, JSON.stringify(original));
  calls.verify.mockRejectedValueOnce(new AcquisitionAPIError("ACQUISITION_NOT_FOUND", 404));
  calls.acquire.mockResolvedValueOnce(published);
  mount(); await userEvent.click(await screen.findByRole("button", verifyButton));
  expect(calls.verify.mock.calls[0][0]).toEqual(original);
  expect(calls.acquire).not.toHaveBeenCalled();
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(original);
  await userEvent.click(screen.getByRole("button", { name: "继续原请求" }));
  expect(calls.acquire).toHaveBeenCalledOnce();
  expect(calls.acquire.mock.calls[0][0]).toEqual(original);
  expect(localStorage.getItem(storageKey)).toBeNull();
});

it.each(["permission", "member"] as const)("cancels an in-flight command after a %s change and allows explicit recovery on return", async change => {
  const reply = holdReply();
  calls.acquire.mockReturnValue(reply.response);
  calls.verify.mockResolvedValueOnce(published);
  const { client } = mount(); await submit();
  const [request, signal] = calls.acquire.mock.calls[0];
  const next = context();
  if (change === "member") next.effectiveMemberId = "member-B";
  else next.organizations[0].permissions = [];
  act(() => { client.setQueryData(WORKBENCH_CONTEXT_QUERY_KEY, next); });
  await waitFor(() => expect(signal.aborted).toBe(true));
  if (change === "permission") expect(screen.queryByRole("button", verifyButton)).toBeNull();
  await act(async () => reply.finish(published));
  expect(calls.push).not.toHaveBeenCalled();
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(request);
  act(() => { client.setQueryData(WORKBENCH_CONTEXT_QUERY_KEY, context()); });
  await waitFor(() => expect(client.getQueryData(WORKBENCH_CONTEXT_QUERY_KEY)).toEqual(context()));
  await userEvent.click(await screen.findByRole("button", verifyButton));
  expect(calls.verify.mock.calls[0][0]).toEqual(request);
  expect(calls.acquire).toHaveBeenCalledOnce();
});

it("rechecks the mounted member when a click acquires the lock late", async () => {
  const gate = holdReply();
  const lock = vi.spyOn(navigator.locks, "request").mockImplementation(async (...args) => {
    await gate.response;
    return args[2]!({ name: storageKey, mode: "exclusive" });
  });
  const { client } = mount(); await submit();
  const next = { ...context(), effectiveMemberId: "member-B" };
  act(() => { client.setQueryData(WORKBENCH_CONTEXT_QUERY_KEY, next); });
  await waitFor(() => expect(screen.getByRole("button", { name: "提交采集" })).toBeEnabled());
  await act(async () => gate.finish(null));
  expect(lock).toHaveBeenCalledOnce();
  expect(calls.acquire).not.toHaveBeenCalled();
  expect(localStorage.getItem(storageKey)).toBeNull();
});

it("retains a submitted intent and discards a late publication when the active lock is lost", async () => {
  const reply = holdReply();
  calls.acquire.mockReturnValueOnce(reply.response);
  vi.spyOn(navigator.locks, "request").mockImplementation(async (...args) => {
    void args[2]!({ name: storageKey, mode: "exclusive" });
    throw new Error("lock stolen");
  });
  mount(); await submit();
  const [command, signal] = calls.acquire.mock.calls[0];
  expect(signal.aborted).toBe(true);
  await act(async () => reply.finish(published));
  expect(calls.push).not.toHaveBeenCalled();
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(command);
  expect(screen.getByRole("button", verifyButton)).toBeEnabled();
});

it.each([[401, "AUTHENTICATION_REQUIRED"], [403, "PERMISSION_DENIED"], [409, "IDENTITY_CONTEXT_CHANGED"]] as const)(
  "withdraws the original on direct request denial (%s) until fresh access", async (status, code) => {
    calls.acquire.mockRejectedValueOnce(new AcquisitionAPIError(code, status));
    calls.verify.mockResolvedValueOnce(published);
    mount(); await submit();
    const [command] = calls.acquire.mock.calls[0];
    expect(screen.queryByRole("button", verifyButton)).toBeNull();
    expect(screen.queryByRole("button", { name: "继续原请求" })).toBeNull();
    expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(command);
    await userEvent.click(await screen.findByRole("button", { name: "重新确认采集权限" }));
    await userEvent.click(await screen.findByRole("button", verifyButton));
    expect(calls.verify.mock.calls[0][0]).toEqual(command);
    expect(calls.acquire).toHaveBeenCalledOnce();
  });

it("separates a remote verification from a different unfinished local draft and operation lookup", async () => {
  calls.verify.mockResolvedValueOnce({ outcome: "failed", operationId });
  calls.acquire.mockResolvedValueOnce({ outcome: "failed", operationId });
  mount();
  const field = "1688 商品页或 offer ID";
  await userEvent.type(await screen.findByLabelText(field), "789");
  await userEvent.type(screen.getByLabelText("操作 ID"), newer.key);
  localStorage.setItem(storageKey, JSON.stringify(original));
  act(() => { window.dispatchEvent(new StorageEvent("storage", { key: storageKey })); });
  expect(screen.getByLabelText(field)).toHaveValue("789");
  expect(screen.getByLabelText("操作 ID")).toHaveValue(newer.key);
  expect(screen.getByRole("button", { name: "提交采集" })).toBeDisabled();
  expect(screen.getByText(original.source, { exact: false })).toBeVisible();
  await userEvent.click(screen.getByRole("button", verifyButton));
  expect(calls.verify.mock.calls[0][0]).toEqual(original);
  expect(screen.getByLabelText(field)).toHaveValue("789");
  expect(screen.getByLabelText("操作 ID")).toHaveValue(newer.key);
  expect(calls.acquire).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "提交采集" }));
  expect(calls.acquire.mock.calls[0][0].source).toBe("https://detail.1688.com/offer/789.html");
});

it.each([false, true])("keeps original recovery separate from operation lookup and withdraws it after lookup denial (quota %s)", async quotaPaused => {
  const saved = JSON.stringify({ ...original, quotaPaused });
  localStorage.setItem(storageKey, saved);
  calls.read.mockRejectedValueOnce(new AcquisitionAPIError("ACQUISITION_NOT_FOUND", 404))
    .mockRejectedValueOnce(new AcquisitionAPIError("PERMISSION_DENIED", 403));
  mount();
  const button = quotaPaused ? {name: /补足额度/} : verifyButton;
  await userEvent.type(await screen.findByLabelText("操作 ID"), newer.key);
  await userEvent.click(screen.getByRole("button", { name: "读取" }));
  expect(screen.getByRole("button", button)).toBeEnabled();
  await userEvent.click(screen.getByRole("button", { name: "读取" }));
  expect(screen.queryByRole("button", button)).toBeNull();
  expect(screen.getByRole("button", { name: "重新确认采集权限" })).toBeEnabled();
  expect(localStorage.getItem(storageKey)).toBe(saved);
  expect(calls.verify).not.toHaveBeenCalled();
  expect(calls.acquire).not.toHaveBeenCalled();
});

it("restores quota intent after the entire shell remounts and resumes the same key", async () => {
  calls.acquire.mockRejectedValueOnce(new AcquisitionAPIError("DATA_QUOTA_INSUFFICIENT", 409));
  calls.acquire.mockResolvedValueOnce({ outcome: "acquiring", operationId });
  calls.acquire.mockResolvedValueOnce({ outcome: "published", operationId, productKey: "crawler:1688:123" });
  const first = mount(); await submit();
  await screen.findByRole("alert");
  const original = calls.acquire.mock.calls[0][0] as AcquisitionOperation;
  first.unmount(); const restored = mount();
  await userEvent.click(await screen.findByRole("button", { name: "补足额度后使用原 key 重试" }));
  await waitFor(() => expect(calls.acquire).toHaveBeenCalledTimes(2));
  expect(calls.acquire.mock.calls[1][0]).toMatchObject(original);
  expect(await screen.findByRole("status")).toHaveTextContent("正在采集");
  restored.unmount(); mount();
  await userEvent.click(await screen.findByRole("button", { name: "补足额度后使用原 key 重试" }));
  await waitFor(() => expect(calls.acquire).toHaveBeenCalledTimes(3));
  expect(calls.acquire.mock.calls[2][0]).toMatchObject(original);
  expect(calls.verify).not.toHaveBeenCalled();
  await waitFor(() => expect(localStorage.getItem(storageKey)).toBeNull());
});

it("restores unknown intent for explicit Verify without dispatching a new acquisition", async () => {
  calls.acquire.mockRejectedValueOnce(new AcquisitionAPIError("OUTCOME_UNKNOWN", 503));
  calls.verify.mockResolvedValueOnce({ outcome: "prepared", operationId });
  const first = mount(); await submit(); await screen.findByRole("alert");
  const original = calls.acquire.mock.calls[0][0] as AcquisitionOperation;
  first.unmount(); mount();
  await userEvent.click(await screen.findByRole("button", { name: "使用原 key 核实" }));
  await waitFor(() => expect(calls.verify).toHaveBeenCalledOnce());
  expect(calls.verify.mock.calls[0][0]).toMatchObject(original);
  expect(calls.acquire).toHaveBeenCalledOnce();
});

it("keeps the collector-capacity original across shell remount and explicitly continues it", async () => {
  calls.acquire.mockRejectedValueOnce(new AcquisitionAPIError("ACQUISITION_CAPACITY", 429));
  calls.acquire.mockResolvedValueOnce({ outcome: "published", operationId, productKey: "crawler:1688:123" });
  const first = mount(); await submit(); await screen.findByRole("alert");
  const original = calls.acquire.mock.calls[0][0] as AcquisitionOperation;
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toMatchObject(original);
  expect(screen.getByRole("button", { name: "提交采集" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "继续原请求" })).toBeEnabled();
  first.unmount(); mount();
  await userEvent.click(await screen.findByRole("button", { name: "继续原请求" }));
  await waitFor(() => expect(calls.acquire).toHaveBeenCalledTimes(2));
  expect(calls.acquire.mock.calls[1][0]).toMatchObject(original);
  expect(calls.verify).not.toHaveBeenCalled();
  await waitFor(() => expect(localStorage.getItem(storageKey)).toBeNull());
});

it("retains the original slot across another identity and organization then returning", async () => {
  calls.acquire.mockRejectedValueOnce(new AcquisitionAPIError("DATA_QUOTA_INSUFFICIENT", 409));
  calls.acquire.mockResolvedValueOnce({ outcome: "acquiring", operationId });
  const first = mount(); await submit(); await screen.findByRole("alert");
  const original = calls.acquire.mock.calls[0][0] as AcquisitionOperation;
  first.unmount();
  vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockResolvedValue(Response.json(context("actor-B", "organization-B"))));
  const foreign = mount();
  await screen.findByText(/另一个企业或身份下有尚未确认的采集请求/);
  expect(screen.getByRole("button", { name: "提交采集" })).toBeDisabled();
  expect(screen.getByLabelText("1688 商品页或 offer ID")).toHaveValue("");
  expect(calls.acquire).toHaveBeenCalledOnce();
  foreign.unmount();
  vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockResolvedValue(Response.json(context())));
  mount();
  await userEvent.click(await screen.findByRole("button", { name: "补足额度后使用原 key 重试" }));
  await waitFor(() => expect(calls.acquire).toHaveBeenCalledTimes(2));
  expect(calls.acquire.mock.calls[1][0]).toMatchObject(original);
});

it("does not dispatch when the original intent cannot be saved", async () => {
  mount(); await screen.findByLabelText("1688 商品页或 offer ID");
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("storage denied"); });
  await submit();
  expect(calls.acquire).not.toHaveBeenCalled();
  expect(await screen.findByRole("alert")).toHaveTextContent("无法保留原采集请求");
});

it("does not overwrite another submitted key written after hydration", async () => {
  mount(); await screen.findByLabelText("1688 商品页或 offer ID");
  const other = { userId: "actor-A", organizationId: "organization-A", key: operationId, source: "https://detail.1688.com/offer/456.html" };
  localStorage.setItem(storageKey, JSON.stringify(other));
  await submit();
  expect(calls.acquire).not.toHaveBeenCalled();
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(other);
});

it("keeps the original slot and blocks a new submission when terminal cleanup fails", async () => {
  let removal: ReturnType<typeof vi.spyOn>;
  calls.acquire.mockImplementationOnce(async () => {
    removal = vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => { throw new Error("storage denied"); });
    return { outcome: "failed", operationId };
  });
  mount(); await submit();
  expect(await screen.findByRole("alert")).toHaveTextContent("无法保留原采集请求");
  const original = calls.acquire.mock.calls[0][0] as AcquisitionOperation;
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toMatchObject(original);
  expect(screen.getByRole("button", { name: "提交采集" })).toBeDisabled();
  expect(calls.acquire).toHaveBeenCalledOnce();
  removal!.mockRestore();
  calls.verify.mockResolvedValueOnce({ outcome: "failed", operationId });
  await userEvent.click(screen.getByRole("button", { name: "使用原 key 核实" }));
  await waitFor(() => expect(localStorage.getItem(storageKey)).toBeNull());
  expect(calls.verify.mock.calls[0][0]).toMatchObject(original);
  expect(screen.getByRole("button", { name: "提交采集" })).toBeEnabled();
  expect(calls.acquire).toHaveBeenCalledOnce();
});

it.each(["not-json", JSON.stringify({ userId: "actor-A", organizationId: "organization-A", key: operationId, source: "https://evil.example/offer/123.html" }), "x".repeat(10000)])("does not discard an invalid stored intent to dispatch a new key (%#)", async raw => {
  localStorage.setItem(storageKey, raw);
  mount(); await submit();
  expect(calls.acquire).not.toHaveBeenCalled();
  expect(localStorage.getItem(storageKey)).toBe(raw);
  expect(await screen.findByRole("alert")).toHaveTextContent("无法保留原采集请求");
});

it("resumes the original request after quota metadata storage fails and the shell reloads", async () => {
  const originalSave = Storage.prototype.setItem;
  let writes = 0;
  const storage = vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, key: string, value: string) {
    if (++writes === 2) throw new Error("quota metadata write failed");
    originalSave.call(this, key, value);
  });
  calls.acquire.mockRejectedValueOnce(new AcquisitionAPIError("DATA_QUOTA_INSUFFICIENT", 409));
  calls.acquire.mockResolvedValueOnce({ outcome: "published", operationId, productKey: "crawler:1688:123" });
  const first = mount(); await submit();
  expect(await screen.findByRole("alert")).toHaveTextContent("无法保留原采集请求");
  const original = calls.acquire.mock.calls[0][0] as AcquisitionOperation;
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(original);
  storage.mockRestore(); first.unmount(); mount();
  await userEvent.click(await screen.findByRole("button", { name: "继续原请求" }));
  await waitFor(() => expect(calls.acquire).toHaveBeenCalledTimes(2));
  expect(calls.acquire.mock.calls[1][0]).toMatchObject(original);
  expect(calls.verify).not.toHaveBeenCalled();
});
