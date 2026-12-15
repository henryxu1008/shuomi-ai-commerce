import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { SheinDraftPreparationPage } from "./shein-draft-preparation-page";

const mock = vi.hoisted(() => ({
  context: { user: { id: "actor" }, effectiveOrganization: { id: "org" }, permissions: ["workbench.collection.read"] },
  list: vi.fn(),
  detail: vi.fn(),
  preview: vi.fn(),
  draft: vi.fn(),
}));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => mock.context }));
vi.mock("@/lib/api/product-collection", async original => ({
  ...await original<object>(),
  listOwnProducts: mock.list,
  readCollectionItem: mock.detail,
  readAdoptedSheinPreview: mock.preview,
  accessAdoptedSheinDraft: mock.draft,
}));

const itemId = "550e8400-e29b-41d4-a716-446655440000";
const item = { id: itemId, title: "保温杯", source: { kind: "own", version: "8" } };
const detail = { item, product: { title: "保温杯当前资料" }, adoptedSheinPreviewAvailable: true };
const scope = { userId: "actor", organizationId: "org" };
let client: QueryClient;

beforeEach(() => {
  client = new QueryClient();
  mock.context = { user: { id: scope.userId }, effectiveOrganization: { id: scope.organizationId }, permissions: ["workbench.collection.read"] };
  mock.list.mockReset().mockResolvedValue({ items: [item], total: 1 });
  mock.detail.mockReset().mockResolvedValue(detail);
  mock.preview.mockReset();
  mock.draft.mockReset();
});
afterEach(() => {
  cleanup();
  client.clear();
});

function tree(props: { itemId?: string; version?: string } = {}) {
  return <QueryClientProvider client={client}><SheinDraftPreparationPage {...props} /></QueryClientProvider>;
}

it("finds an own product without a store and reopens the original older draft using its known version", async () => {
  const savedCopy = { itemId, version: "7", title: "Version seven", sellingPoints: [], skus: [] };
  mock.preview.mockResolvedValue({ ...savedCopy, canOpenDraft: true });
  mock.draft.mockResolvedValue({ draftId: "first-local-draft", preview: savedCopy });
  const view = render(tree());

  expect(await screen.findByRole("link", { name: "保温杯" })).toHaveAttribute("href", `/workbench/listing/shein-drafts?item=${itemId}`);
  view.rerender(tree({ itemId }));
  await screen.findByText("保温杯当前资料");
  expect(mock.preview).not.toHaveBeenCalled();
  fireEvent.change(screen.getByLabelText("已采用的商品版本号"), { target: { value: "7" } });
  fireEvent.click(screen.getByRole("button", { name: "查看预览" }));
  fireEvent.click(await screen.findByRole("button", { name: "打开已保存草稿" }));

  await screen.findByText("已保存本地草稿 · first-local-draft");
  expect(mock.draft).toHaveBeenCalledExactlyOnceWith(scope, itemId, "7", expect.any(AbortSignal), undefined);
});

it("starts the review-selected version only if the current own item supports preview", async () => {
  mock.detail.mockResolvedValue({ ...detail, adoptedSheinPreviewAvailable: undefined });
  render(tree({ itemId, version: "7" }));

  await screen.findByRole("heading", { name: "当前环境暂未开放已采用版本的 SHEIN 草稿预览" });
  expect(mock.preview).not.toHaveBeenCalled();
});

it("removes a preview on enterprise switch and checks the original item with the new scope", async () => {
  mock.detail.mockResolvedValueOnce(detail).mockRejectedValueOnce(new Error("unavailable"));
  mock.preview.mockResolvedValue({ itemId, version: "7", title: "Previous enterprise title", sellingPoints: [], skus: [] });
  const view = render(tree({ itemId, version: "7" }));
  await screen.findByText("Previous enterprise title");

  mock.context.effectiveOrganization = { id: "other-enterprise" };
  view.rerender(tree({ itemId, version: "7" }));

  expect(screen.queryByText("Previous enterprise title")).not.toBeInTheDocument();
  await screen.findByRole("heading", { name: "暂时无法读取所选商品" });
  expect(mock.detail).toHaveBeenLastCalledWith({ ...scope, organizationId: "other-enterprise" }, itemId, expect.any(AbortSignal));
  expect(mock.preview).toHaveBeenCalledTimes(1);
});
