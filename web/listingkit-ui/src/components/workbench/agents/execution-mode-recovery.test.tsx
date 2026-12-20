import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ExecutionModeSettings } from "./execution-mode-settings";
import type { ModeSubject } from "@/lib/contracts/execution-mode";

const registerOrganizationSwitchGuard = vi.hoisted(() => vi.fn(() => () => {}));
vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => ({ registerOrganizationSwitchGuard }),
}));
const scope = { userId: "actor", organizationId: "org" };
const image = { kind: "registered_agent", id: "product.image.agent" } as const;
const targets: ModeSubject[] = [
  image,
  { kind: "registered_agent", id: "product.content.agent" },
  { kind: "private_delivery", id: "33f645f6-a896-4eac-84fe-8f2bf9210993" },
];
beforeEach(() => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value() { this.open = true } });
  Object.defineProperty(HTMLDialogElement.prototype, "close", { configurable: true, value() { this.open = false } });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  localStorage.clear();
});

function fixture(subject: ModeSubject = image) {
  const writes: { key: string; body: string; url: string }[] = [];
  const view = {
    subject, definition: { id: subject.kind === "registered_agent" ? subject.id : "draft.quality", version: "v1.0.0" },
    mode: "default", revision: "2", policyVersion: "agent-execution-policy-v1", canConfigure: true,
    updatedAt: "2026-10-12T00:00:00Z", updatedBy: "actor",
  };
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    if (init.method !== "PUT") return Response.json(view);
    const key = new Headers(init.headers).get("Idempotency-Key")!;
    writes.push({ key, body: String(init.body), url });
    if (writes.length === 1) throw Error("lost before acceptance");
    const { mode, expectedRevision } = JSON.parse(String(init.body));
    Object.assign(view, { mode, revision: "3" });
    return Response.json({ ...view, receipt: {
      subject, commandId: crypto.randomUUID(), requestKey: key, operation: "set-execution-mode",
      mode, beforeRevision: expectedRevision, revision: view.revision, noop: false,
      committedAt: view.updatedAt, updatedAt: view.updatedAt, updatedBy: view.updatedBy,
    } });
  }));
  const page = () => render(<ExecutionModeSettings subject={subject} scope={scope}/>);
  async function loseSave() {
    const first = page();
    fireEvent.click(await screen.findByRole("button", { name: "配置权限" }));
    fireEvent.click(screen.getByRole("radio", { name: /^完全访问/ }));
    fireEvent.click(screen.getByRole("button", { name: "保存配置" }));
    await screen.findByText(/操作结果尚未确认/);
    first.unmount();
    const key = localStorage.key(0)!;
    return { key, value: localStorage.getItem(key)! };
  }
  return { writes, view, page, loseSave };
}

it.each(targets)("shows the exact pending mode and potential first write after reopening $id", async subject => {
  const { writes, page, loseSave } = fixture(subject);
  await loseSave();
  page();
  await screen.findByText(/默认权限 · 配置版本 2/);
  const retry = screen.getByRole("button", { name: "核实原保存操作" });
  expect(retry).toHaveAccessibleDescription(/完全访问.*版本 2.*重新提交.*可能.*生效/);
  expect(writes).toHaveLength(1);
  fireEvent.click(retry);
  await screen.findByText(/完全访问 · 配置版本 3/);
  expect(writes).toEqual([writes[0], writes[0]]);
  expect(localStorage.length).toBe(0);
});

it("binds an open dialog to the other tab's command, then restores the local selection when it clears", async () => {
  const { page, writes, loseSave } = fixture();
  const { key, value } = await loseSave();
  localStorage.clear();
  page();
  fireEvent.click(await screen.findByRole("button", { name: "配置权限" }));
  const dialog = within(screen.getByRole("dialog"));
  const readOnly = dialog.getByRole("radio", { name: /^只读/ });
  fireEvent.click(readOnly);
  function update(raw: string | null) {
    act(() => {
      if (raw === null) localStorage.removeItem(key);
      else localStorage.setItem(key, raw);
      window.dispatchEvent(new StorageEvent("storage", { key, newValue: raw, storageArea: localStorage }));
    });
  }
  update(value);
  expect(dialog.getByRole("radio", { name: /^完全访问/ })).toBeChecked();
  expect(readOnly).not.toBeChecked();
  expect(dialog.getByRole("button", { name: "保存配置" })).toBeDisabled();
  expect(dialog.getByRole("button", { name: "核实原保存操作" })).toHaveAccessibleDescription(/完全访问.*重新提交/);
  update(null);
  expect(readOnly).toBeChecked();
  expect(writes).toHaveLength(1);
  update(value);
  fireEvent.click(dialog.getByRole("button", { name: "核实原保存操作" }));
  await screen.findByText(/完全访问 · 配置版本 3/);
  expect(writes).toEqual([writes[0], writes[0]]);
});

it("keeps a lost command without offering PUT until current configure permission returns", async () => {
  const { page, writes, loseSave, view } = fixture();
  const { key, value } = await loseSave();
  view.canConfigure = false;
  page();
  await screen.findByText(/默认权限 · 配置版本 2/);
  expect(screen.queryByRole("button", { name: "核实原保存操作" })).not.toBeInTheDocument();
  expect(screen.getByText(/没有配置权限/)).toBeInTheDocument();
  expect(localStorage.getItem(key)).toBe(value);
  expect(writes).toHaveLength(1);
  view.canConfigure = true;
  fireEvent.click(screen.getByRole("button", { name: "刷新权限状态" }));
  fireEvent.click(await screen.findByRole("button", { name: "核实原保存操作" }));
  await screen.findByText(/完全访问 · 配置版本 3/);
  expect(writes).toEqual([writes[0], writes[0]]);
});

it("does not resurrect an operation just cleared in a different tab before the storage event", async () => {
  const { page, writes, loseSave } = fixture();
  const { key } = await loseSave();
  page();
  await screen.findByText(/默认权限 · 配置版本 2/);
  const retry = screen.getByRole("button", { name: "核实原保存操作" });
  localStorage.removeItem(key);
  await act(async () => { fireEvent.click(retry) });
  expect(writes).toHaveLength(1);
  expect(localStorage.getItem(key)).toBeNull();
});
