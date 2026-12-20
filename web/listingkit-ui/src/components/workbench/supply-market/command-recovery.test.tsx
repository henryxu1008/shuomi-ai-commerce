import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MarketAPIError } from "@/lib/api/supply-market";
import { useMarketCommands } from "./shared";

const api = vi.hoisted(() => ({ permissions: [] as string[], write: vi.fn(), resolve: vi.fn(), read: vi.fn() }));
vi.mock("@/lib/api/supply-market", async original => ({
  ...await original<object>(), writeMarket: api.write, resolveMarket: api.resolve, readMarket: api.read,
}));
vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => ({ permissions: api.permissions, user: { id: "u" }, effectiveOrganization: { id: "o" }, registerOrganizationSwitchGuard: () => () => {} }),
}));
const scope = { userId: "u", organizationId: "o" };
const storageKey = 'resource.pending:["u","o","supply-market","member"]';
const id = "11111111-1111-4111-8111-111111111111";
const key = "22222222-2222-4222-8222-222222222222";
const command = { action: "select_release" as const, id, expectedRevision: 3 };
const intent = { key, command, admin: false };
const release = { id, revision: 3, active: true, added: false, product: { title: "原商品收纳箱" } };
const receipt = { operationId: crypto.randomUUID(), releaseId: id, revision: 3, replayed: true,
  collection: { operationId: crypto.randomUUID(), itemId: crypto.randomUUID(), revision: 1, replayed: false } };
function Panel() {
  const commands = useMarketCommands(scope);
  return <><h2>正在浏览其他商品</h2>{commands.notice}
    <button disabled={!!commands.locked} onClick={() => void commands.execute(command)}>提交选用</button></>;
}
function open() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}><Panel /></QueryClientProvider>);
}
beforeEach(() => {
  vi.stubGlobal("navigator", Object.create(navigator, { locks: { value: {
    request: async (_key: string, _options: unknown, fn: (lock: object) => unknown) => fn({}),
  } } }));
  api.permissions = ["workbench.supply-market.read", "workbench.supply-market.select", "workbench.collection.manage", "workbench.supply-market.apply"];
  api.read.mockResolvedValue(release);
  api.resolve.mockRejectedValue(new MarketAPIError("NOT_FOUND", 404));
  api.write.mockResolvedValue(receipt);
  localStorage.setItem(storageKey, JSON.stringify(intent));
});
afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.resetAllMocks();
  vi.unstubAllGlobals();
});

it("restores the original release after a lost response, verifies by GET, then retries only that selection", async () => {
  localStorage.clear();
  api.write.mockRejectedValueOnce(new MarketAPIError("OUTCOME_UNKNOWN", 503, true));
  const first = open();
  fireEvent.click(screen.getByRole("button", { name: "提交选用" }));
  await screen.findByText(/已保留原操作/);
  const retained = JSON.parse(localStorage.getItem(storageKey)!);
  first.unmount();
  open();
  const retry = await screen.findByRole("button", { name: "重试原操作" });
  await waitFor(() => expect(retry).toBeEnabled());
  expect(retry).toHaveAccessibleDescription(/加入我的数据.*原商品收纳箱.*版本 3/);
  expect(retry).toHaveAccessibleDescription(new RegExp(id));
  expect(retry).toHaveAccessibleDescription(/可能.*加入/);
  expect(api.write).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button", { name: "核实原操作" }));
  await waitFor(() => expect(api.resolve).toHaveBeenCalledWith(scope, retained, expect.any(AbortSignal)));
  await screen.findByText(/尚未查到原操作结果/);
  expect(api.write).toHaveBeenCalledTimes(1);
  const again = await screen.findByRole("button", { name: "重试原操作" });
  await waitFor(() => expect(again).toBeEnabled());
  fireEvent.click(again);
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(2));
  expect(api.write).toHaveBeenLastCalledWith(scope, retained, expect.any(AbortSignal));
  await waitFor(() => expect(localStorage.getItem(storageKey)).toBeNull());
});

it.each(["denied", "version", "other release", "revoked", "unknown eligibility", "already added"])(
  "keeps read-only receipt lookup when release access or eligibility changes (%s)", async reason => {
    if (reason === "denied") api.read.mockRejectedValue(new MarketAPIError("PERMISSION_DENIED", 403));
    else api.read.mockResolvedValue({ ...release,
      id: reason === "other release" ? key : id, revision: reason === "version" ? 4 : 3,
      active: reason !== "revoked", added: reason === "unknown eligibility" ? null : reason === "already added",
    });
    open();
    await screen.findByText(/仅可核实/);
    expect(screen.queryByText(/原商品收纳箱/)).toBeNull();
    expect(screen.queryByRole("button", { name: "重试原操作" })).toBeNull();
    api.resolve.mockResolvedValue(receipt);
    fireEvent.click(screen.getByRole("button", { name: "核实原操作" }));
    await waitFor(() => expect(localStorage.getItem(storageKey)).toBeNull());
    expect(api.write).not.toHaveBeenCalled();
  },
);

it.each(["different release", "different revision", "missing collection", "no item"])(
  "retains the pending selection on incomplete or unrelated receipts (%s)", async reason => {
    api.resolve.mockResolvedValue({ ...receipt, releaseId: reason === "different release" ? key : id,
      revision: reason === "different revision" ? 4 : 3,
      collection: reason === "missing collection" ? undefined : reason === "no item" ? {} : receipt.collection });
    open();
    fireEvent.click(await screen.findByRole("button", { name: "核实原操作" }));
    await screen.findByText(/已保留原操作/);
    expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(intent);
    expect(api.write).not.toHaveBeenCalled();
  },
);

it.each(["version", "permission", "other tab"])("rechecks the exact release and current intent before retry (%s)", async reason => {
  open();
  const button = await screen.findByRole("button", { name: "重试原操作" });
  await waitFor(() => expect(button).toBeEnabled());
  const replacement = { ...intent, key: crypto.randomUUID(), command: { ...command, id: crypto.randomUUID() } };
  api.read.mockImplementation(async (_scope, releaseId) => {
    if (releaseId === replacement.command.id) return { ...release, id: releaseId, product: { title: "替换后的商品" } };
    if (reason === "permission") throw new MarketAPIError("PERMISSION_DENIED", 403);
    if (reason === "other tab") localStorage.setItem(storageKey, JSON.stringify(replacement));
    return { ...release, revision: reason === "version" ? 4 : 3 };
  });
  fireEvent.click(button);
  if (reason === "other tab") {
    await screen.findByText(/替换后的商品/);
    expect(api.read.mock.calls.map(call => call[1])).toEqual([id, id, replacement.command.id]);
  } else {
    await waitFor(() => expect(api.read).toHaveBeenCalledTimes(2));
  }
  await screen.findByText(reason === "other tab" ? /原操作已在其他页面更新/ : /仅可核实/);
  expect(api.write).not.toHaveBeenCalled();
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(reason === "other tab" ? replacement : intent);
});

it("identifies the original application and revision without showing private attachments on a different page", async () => {
  const command = { action: "supplement", id, expectedRevision: 7, note: "原申请的详细备注", fileIds: [crypto.randomUUID()] };
  localStorage.setItem(storageKey, JSON.stringify({ ...intent, command }));
  open();
  const retry = screen.getByRole("button", { name: "重试原操作" });
  expect(retry).toHaveAccessibleDescription(new RegExp("补充资料.*" + id + ".*版本 7"));
  expect(document.body).not.toHaveTextContent(command.fileIds[0]);
  expect(document.body).not.toHaveTextContent(command.note);
  expect(api.read).not.toHaveBeenCalled();
  expect(api.write).not.toHaveBeenCalled();
});

it("rejects a successful write response for another release without dropping the original request", async () => {
  api.write.mockResolvedValue({ ...receipt, releaseId: key });
  open();
  const retry = await screen.findByRole("button", { name: "重试原操作" });
  fireEvent.click(retry);
  await screen.findByText(/已保留原操作/);
  expect(api.write).toHaveBeenCalledTimes(1);
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(intent);
});

it.each(["workbench.supply-market.select", "workbench.collection.manage"])(
  "offers only the original receipt when still readable but missing %s", async permission => {
    api.permissions = api.permissions.filter(p => p !== permission);
    open();
    await screen.findByText(/仅可核实/);
    expect(screen.queryByRole("button", {name: "重试原操作"})).toBeNull();
    api.resolve.mockResolvedValue(receipt);
    fireEvent.click(screen.getByRole("button", {name: "核实原操作"}));
    await waitFor(() => expect(localStorage.getItem(storageKey)).toBeNull());
    expect(api.write).not.toHaveBeenCalled();
  },
);

it("rechecks write permission under the browser lock after the release read", async () => {
  open();
  const retry = await screen.findByRole("button", {name: "重试原操作"});
  api.read.mockImplementationOnce(async () => {
    api.permissions.splice(api.permissions.indexOf("workbench.collection.manage"), 1);
    return release;
  });
  fireEvent.click(retry);
  await screen.findByText(/仅可核实/);
  expect(api.write).not.toHaveBeenCalled();
  expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(intent);
});

it("blocks a fresh selection after access was withdrawn without creating a pending write", async () => {
  api.permissions = ["workbench.supply-market.read"];
  localStorage.clear();
  open();
  fireEvent.click(screen.getByRole("button", {name: "提交选用"}));
  await screen.findByText(/没有这项权限/);
  expect(api.write).not.toHaveBeenCalled();
  expect(localStorage.getItem(storageKey)).toBeNull();
});
