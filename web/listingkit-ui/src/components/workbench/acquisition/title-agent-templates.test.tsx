import { afterEach, beforeEach, it, expect, vi } from "vitest";
import {
  act,
  cleanup,
  render,
  screen,
  fireEvent,
  waitFor,
} from "@testing-library/react";
import { TitleAgentTemplates } from "./title-agent-templates";
import { ProductAgentPanel } from "./product-agent-panel";
const panel = vi.hoisted(() => ({
  start: vi.fn(), params: new URLSearchParams(),
  context: { user: { id: "actor" }, effectiveOrganization: { id: "B" }, effectiveMemberId: "member-a",
    roles: ["listingkit_operator"], permissions: ["product_sourcing.write", "workbench.agent.use"],
    registerOrganizationSwitchGuard: () => () => {} },
}));
vi.mock("next/navigation", () => ({ useSearchParams: () => panel.params }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => panel.context }));
vi.mock("@/lib/api/product-agent", async (original) => ({
  ...await original<typeof import("@/lib/api/product-agent")>(), requestProductAgent: panel.start, previewProductAgent: async()=>({modelId:"text",billingMode:"usage_only",digest:"d".repeat(64)}),
}));
vi.mock("../agents/agent-configuration-hooks", () => ({ useConfigurationRead: () => ({
  data: { subject: { kind: "registered_agent", id: "product.title.agent" }, mode: "default", revision: "0" },
}) }));
const f = vi.hoisted(() => ({ read: vi.fn() }));
vi.mock("@/lib/api/agent-configuration", async (original) => ({
  ...(await original<typeof import("@/lib/api/agent-configuration")>()),
  configurationRequest: f.read,
}));
const id = "11111111-1111-4111-8111-111111111111",
  scope = { userId: "actor", organizationId: "B" };
const template = {
  agentId: "product.title.agent",
  templateId: id,
  version: "1",
  targetPlatform: "amazon",
  name: "旧默认",
  lifecycle: "ACTIVE",
};
beforeEach(() => {
  f.read.mockReset();
  panel.context.effectiveMemberId = "member-a";
  panel.context.permissions = ["product_sourcing.write","workbench.agent.use","local_agent.write"];
});
afterEach(cleanup);

it("can show the configured template without granting permission to start", async () => {
  panel.context.permissions = ["product_sourcing.write", "workbench.agent.use"];
  f.read.mockResolvedValueOnce({ canUse: true, agent: { agentId: template.agentId, defaultTemplate: { templateId: id, revision: "1" } } })
    .mockResolvedValueOnce({ items: [], nextCursor: "" }).mockResolvedValueOnce(template);
  render(<ProductAgentPanel enabled operationId={id} productKey="product" catalogVersion="1"/>);
  await waitFor(() => expect(screen.getByLabelText("素材查询平台")).toHaveValue("amazon"));
  expect(screen.getByText("生成标题建议")).toBeDisabled();
  expect(panel.start).not.toHaveBeenCalled();
});

it("requires fresh authorization and selection when the member changes during confirmation", async () => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value(this: HTMLDialogElement) { this.open = true; } });
  Object.defineProperty(HTMLDialogElement.prototype, "close", { configurable: true, value(this: HTMLDialogElement) { this.open = false; } });
  f.read.mockResolvedValueOnce({ canUse: true, agent: { agentId: template.agentId, defaultTemplate: { templateId: id, revision: "1" } } })
    .mockResolvedValueOnce({ items: [], nextCursor: "" }).mockResolvedValueOnce(template)
    .mockResolvedValueOnce({ canUse: false, agent: { agentId: template.agentId, activation: "DISABLED" } });
  const props = { enabled: true, operationId: id, productKey: "product", catalogVersion: "1" };
  const view = render(<ProductAgentPanel {...props}/>);
  await waitFor(() => expect(screen.getByText("生成标题建议")).toBeEnabled());
  fireEvent.click(screen.getByText("生成标题建议"));
  expect(screen.getByRole("dialog", { name: "确认标题优化" })).toHaveTextContent(template.name);
  panel.context.effectiveMemberId = "member-b";
  panel.context.permissions = ["product_sourcing.write"];
  view.rerender(<ProductAgentPanel {...props}/>);
  await screen.findByText(/当前企业智能体未启用/);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.queryByText(/旧默认/)).not.toBeInTheDocument();
  expect(screen.getByText("生成标题建议")).toBeDisabled();
  expect(panel.start).not.toHaveBeenCalled();
});

async function withDeferredRead() {
  f.read.mockResolvedValueOnce({ canUse: true, agent: { agentId: template.agentId, defaultTemplate: { templateId: id, revision: "1" } } })
    .mockResolvedValueOnce({ items: [], nextCursor: "page2" }).mockResolvedValueOnce(template);
  const choose = vi.fn(), ready = vi.fn();
  const tree = (userId: string) => <TitleAgentTemplates scope={{ ...scope, userId }} onChoose={choose} onReady={ready}/>;
  const view = render(tree(scope.userId));
  await waitFor(() => expect(choose).toHaveBeenCalledWith(template));
  let finish!: (value: unknown) => void;
  f.read.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
  return { choose, ready, view, tree, finish: (value: unknown) => act(async () => finish(value)),
    version: screen.getByLabelText("采用精确版本") };
}

it("invalidates an in-flight exact read as soon as the version changes again", async () => {
  const { choose, ready, version, finish } = await withDeferredRead();
  fireEvent.change(version, { target: { value: "2" } });
  fireEvent.blur(version);
  fireEvent.change(version, { target: { value: "3" } });
  await finish({ ...template, version: "2" });
  expect(version).toHaveValue("3");
  expect(ready).toHaveBeenLastCalledWith(false);
  expect(choose).toHaveBeenCalledTimes(1);
  f.read.mockResolvedValueOnce({ ...template, version: "3" });
  fireEvent.blur(version);
  await waitFor(() => expect(choose).toHaveBeenLastCalledWith({ ...template, version: "3" }));
  expect(ready).toHaveBeenLastCalledWith(true);
});

it("keeps explicit opt-out available after invalid input interrupts pagination", async () => {
  const { choose, ready, version, finish } = await withDeferredRead();
  fireEvent.click(screen.getByRole("button", { name: "读取更多模板" }));
  fireEvent.change(version, { target: { value: "" } });
  fireEvent.blur(version);
  await finish({ items: [{ ...template, version: "3" }], nextCursor: "" });
  expect(ready).toHaveBeenLastCalledWith(false);
  expect(screen.getByLabelText("标题模板")).toBeEnabled();
  expect(screen.getByRole("button", { name: "读取更多模板" })).toBeEnabled();
  fireEvent.change(screen.getByLabelText("标题模板"), { target: { value: "" } });
  expect(choose).toHaveBeenLastCalledWith(null);
  expect(ready).toHaveBeenLastCalledWith(true);
});

it("drops late pages when the active user changes", async () => {
  const { choose, ready, tree, view, finish } = await withDeferredRead();
  f.read.mockResolvedValueOnce({ canUse: false, agent: { agentId: template.agentId, activation: "DISABLED" } });
  fireEvent.click(screen.getByRole("button", { name: "读取更多模板" }));
  view.rerender(tree("new-user"));
  await screen.findByRole("alert");
  await finish({ items: [{ ...template, name: "原账号", version: "3" }], nextCursor: "" });
  expect(screen.queryByRole("option", { name: /原账号/ })).not.toBeInTheDocument();
  expect(ready).toHaveBeenLastCalledWith(false);
  expect(choose).toHaveBeenCalledTimes(1);
});
it.each([
  ["product.title.agent", "标题模板", 1],
  ["product.title.agent", "标题模板", 100],
  ["product.content.agent", "内容模板", 1],
  ["product.content.agent", "内容模板", 100],
] as const)("distinguishes the pinned default from a later head for %s (%s, %i rows)", async (agentId, label, count) => {
  const pinned = { ...template, agentId };
  const head = { ...pinned, name: "当前名称", version: "3" };
  const items = Array.from({ length: count }, (_, i) => ({
    ...pinned, templateId: crypto.randomUUID(), name: "其他模板" + i,
  }));
  f.read.mockResolvedValueOnce({ canUse: true, agent: {agentId, defaultTemplate: { templateId: id, revision: "1" }} })
    .mockResolvedValueOnce({ items, nextCursor: "opaque_cursor" })
    .mockResolvedValueOnce(pinned)
    .mockRejectedValueOnce(new Error("connection lost"))
    .mockResolvedValueOnce({ items: [head], nextCursor: "" })
    .mockResolvedValueOnce(head);
  const choose = vi.fn(), ready = vi.fn();
  render(<TitleAgentTemplates scope={scope} agentId={agentId} onChoose={choose} onReady={ready}/>);
  await waitFor(()=>expect(choose).toHaveBeenCalledWith(pinned));
  const more = screen.getByRole("button", { name: "读取更多模板" });
  fireEvent.click(more);
  expect(await screen.findByRole("alert")).toHaveTextContent("后续模板读取失败");
  fireEvent.click(more);
  await waitFor(()=>expect(more).not.toBeInTheDocument());
  expect(f.read.mock.calls[4][1]).toBe(`${agentId}/templates?lifecycle=ACTIVE&pageSize=100&cursor=opaque_cursor`);
  expect(choose).toHaveBeenCalledTimes(1);
  expect(screen.getByLabelText("采用精确版本")).toHaveValue("1");
  expect(screen.getByLabelText(label)).toHaveDisplayValue("旧默认 · 企业默认 v1");
  expect(screen.getByRole("option", {name: "当前名称 · 当前 v3"})).toBeVisible();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText(label),{ target: {value: ""} });
  fireEvent.change(screen.getByLabelText(label),{ target: {value:id} });
  await waitFor(()=>expect(choose).toHaveBeenLastCalledWith(head));
  expect(f.read.mock.calls[5][1]).toBe(`${agentId}/templates/${id}/revisions/3`);
  expect(screen.getByLabelText("采用精确版本")).toHaveValue("3");
});

it("rejects a mismatched version returned for the pinned default", async () => {
  f.read.mockResolvedValueOnce({ canUse: true, agent: {agentId: template.agentId, defaultTemplate: { templateId: id, revision: "1" }} })
    .mockResolvedValueOnce({ items: [], nextCursor: "" })
    .mockResolvedValueOnce({ ...template, version: "3" });
  const choose = vi.fn(), ready = vi.fn();
  render(<TitleAgentTemplates scope={scope} onChoose={choose} onReady={ready}/>);
  await waitFor(()=>expect(f.read).toHaveBeenCalledTimes(3));
  expect(choose).not.toHaveBeenCalled();
  expect(ready).toHaveBeenLastCalledWith(false);
  expect(await screen.findByRole("alert")).toHaveTextContent("默认精确版本当前不可用");
});
it("loads exact default instead of moving to template head, and preserves explicit none", async () => {
  f.read
    .mockResolvedValueOnce({
      canUse: true,
      agent: { agentId: "product.title.agent", defaultTemplate: { templateId: id, revision: "1" } },
    })
    .mockResolvedValueOnce({
      items: [{ ...template, version: "2", name: "新版本" }],
      nextCursor: "",
    })
    .mockResolvedValueOnce(template);
  const choose = vi.fn(),
    ready = vi.fn();
  render(
    <TitleAgentTemplates scope={scope} onChoose={choose} onReady={ready} />,
  );
  await waitFor(() => expect(choose).toHaveBeenCalledWith(template));
  expect(f.read.mock.calls[2][1]).toBe(
    `product.title.agent/templates/${id}/revisions/1`,
  );
  expect(screen.getByLabelText("采用精确版本")).toHaveValue("1");
  fireEvent.change(screen.getByLabelText("标题模板"), {
    target: { value: "" },
  });
  expect(choose).toHaveBeenLastCalledWith(null);
  expect(ready).toHaveBeenLastCalledWith(true);
  expect(f.read).toHaveBeenCalledTimes(3);
});
it("requires explicit choice when the default version is unavailable", async () => {
  f.read
    .mockResolvedValueOnce({
      canUse: true,
      agent: { agentId: "product.title.agent", defaultTemplate: { templateId: id, revision: "1" } },
    })
    .mockResolvedValueOnce({ items: [], nextCursor: "" })
    .mockRejectedValueOnce(Error());
  const choose = vi.fn(),
    ready = vi.fn();
  render(
    <TitleAgentTemplates scope={scope} onChoose={choose} onReady={ready} />,
  );
  await screen.findByRole("alert");
  expect(choose).not.toHaveBeenCalled();
  expect(ready).toHaveBeenLastCalledWith(false);
  fireEvent.change(screen.getByLabelText("标题模板"), {
    target: { value: "" },
  });
  expect(choose).toHaveBeenLastCalledWith(null);
});

it("distinguishes missing title model admission from disabled enterprise settings", async () => {
  f.read.mockResolvedValueOnce({
    canUse: false,
    agent: { agentId: "product.title.agent", activation: "ENABLED" },
    capabilities: [{ id: "text.generate", readiness: "NEEDS_CONFIGURATION" }],
  });
  const choose = vi.fn(), ready = vi.fn();
  render(<TitleAgentTemplates scope={scope} onChoose={choose} onReady={ready} />);
  expect(await screen.findByRole("alert")).toHaveTextContent(/按业务选模型.*商品标题.*企业默认.*单独指定/);
  expect(ready).toHaveBeenLastCalledWith(false);
  expect(f.read).toHaveBeenCalledTimes(1);
});
