import { deliveryPreviewSchema, deliveryConfirmSchema } from "@/lib/contracts/image-delivery";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { ComponentProps } from "react";
import { ImageSetError } from "@/lib/api/product-image-set";
import { afterEach, expect, it, vi } from "vitest";
import { ProductImageDelivery } from "./product-image-delivery";

const api = vi.hoisted(() => ({
  previewDeliveryImage: vi.fn(),
  planReusableDelivery: vi.fn(),
  startDeliveryTask: vi.fn(),
  readDeliveryTask: vi.fn(),
  advanceDeliveryTask: vi.fn(),
  confirmDeliveryTask: vi.fn(),
  confirmDelivery: vi.fn(),
  readDelivery: vi.fn(),
  downloadDelivery: vi.fn(),
  closeDelivery: vi.fn(),
}));
vi.mock("@/lib/api/image-delivery", () => api);
vi.mock("next/image", () => ({ default: ({ alt }: { alt: string }) => <span role="img" aria-label={alt} /> }));

afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

it("confirms after actual previews and reloads the exact operation after an uncertain response", async () => {
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL() { return "blob:isolated-delivery-preview"; }
    static revokeObjectURL() {}
  });
  const source = { publicationId: "published", originalVersion: "1", effectiveVersion: "1" };
  const onGeneration = vi.fn();
  const props = {
    scope: { kind: "supply" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" },
    source,
    spec: { spec: "product-image-square-png-v1" as const, width: 1024 as const, height: 1024 as const, maxBytes: 3145728 as const, writeEnabled: true, approved: [] },
    canWrite: true,
    materials: [{ id: "original", label: "原图", url: "https://example.test/photo.png", width: 1024, height: 1024, material: { sourceId: "original" } }],
    tasks: [],
    onGeneration,
  };
  const hashes = ["a".repeat(64), "b".repeat(64), "c".repeat(64)];
  api.previewDeliveryImage.mockImplementation(async (_scope, request) => ({ blob: new Blob(["fixture"]), digest: hashes[request.slot] }));
  api.confirmDelivery.mockRejectedValueOnce(new Error("acknowledgement lost"));
  api.readDelivery.mockImplementation(async (_scope, request) => ({ actionId: request.actionId, state: "ready" }));
  const first = render(<ProductImageDelivery {...props} />);
  for (const title of ["主图", "使用场景", "细节特写"]) {
    fireEvent.change(within(screen.getByRole("group", { name: title })).getByRole("combobox", { name: "素材" }), { target: { value: "original" } });
  }
  expect(screen.queryByRole("button", { name: "确认交付文件" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "准备所选图片" }));
  fireEvent.click(await screen.findByRole("button", { name: "确认交付文件" }));
  await waitFor(() => expect(api.confirmDelivery).toHaveBeenCalledTimes(1));
  const submitted = api.confirmDelivery.mock.calls[0][1];
  expect(submitted.previewDigests).toEqual(hashes);
  expect(onGeneration).not.toHaveBeenCalled();
  first.unmount();

  render(<ProductImageDelivery {...props} />);
  expect(await screen.findByRole("button", { name: "下载三张图片" })).toBeInTheDocument();
  expect(api.readDelivery.mock.calls[0][1]).toEqual(submitted);
  expect(api.confirmDelivery).toHaveBeenCalledTimes(1);
});

it("orders a batch by keyboard controls and invalidates an earlier preview", async () => {
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL() { return "blob:isolated-batch-preview"; }
    static revokeObjectURL() {}
  });
  const batchSpec = "product-image-square-png-batch-v2";
  api.previewDeliveryImage.mockImplementation(async (_scope, request) =>
    ({ blob: new Blob(["fixture"]), digest: String(request.slot + 1).repeat(64) }));
  api.confirmDelivery.mockImplementation(async (_scope, request) => ({
    actionId: request.actionId, state: "ready", manifest: {spec: batchSpec, files: request.slots},
  }));
  render(<ProductImageDelivery
    scope={{kind: "supply", contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org"}}
    source={{publicationId: "published", originalVersion: "1", effectiveVersion: "1"}}
    spec={{spec: "product-image-square-png-v1", batchSpec, width: 1024, height: 1024, maxBytes: 3145728, writeEnabled: true, approved: []}}
    canWrite tasks={[]} onGeneration={vi.fn()}
    materials={["a", "b"].map((id) => ({id, label: id, url: "https://example.test/photo.png", width: 1024, height: 1024, material: {sourceId: id}}))}
  />);
  fireEvent.click(screen.getByRole("button", {name: "自选图片"}));
  expect(screen.getByRole("button", {name: "准备所选图片"})).toBeDisabled();
  fireEvent.change(within(screen.getByRole("group", {name: "第 1 张"})).getByRole("combobox", {name: "素材"}), {target: {value: "a"}});
  fireEvent.click(screen.getByRole("button", {name: "添加图片"}));
  fireEvent.change(within(screen.getByRole("group", {name: "第 2 张"})).getByRole("combobox", {name: "素材"}), {target: {value: "b"}});
  fireEvent.click(screen.getByRole("button", {name: "准备所选图片"}));
  await screen.findByRole("button", {name: "确认交付文件"});
  fireEvent.click(screen.getByRole("button", {name: "上移第 2 张"}));
  expect(screen.queryByRole("button", {name: "确认交付文件"})).toBeNull();
  fireEvent.click(screen.getByRole("button", {name: "准备所选图片"}));
  fireEvent.click(await screen.findByRole("button", {name: "确认交付文件"}));
  expect(await screen.findByRole("button", {name: "下载 2 张图片"})).toBeInTheDocument();
  expect(api.confirmDelivery.mock.calls[0][1]).toMatchObject({
    spec: batchSpec, slots: [{material: {sourceId: "b"}}, {material: {sourceId: "a"}}],
  });
});


it.each([{ count: 2, expected: 2 }, { count: 5, expected: 4 }])(
  "starts a guided delivery for $count images and reviews the $expected available images once",
  async ({ count, expected }) => {
    vi.stubGlobal("URL", class extends URL {
      static createObjectURL() { return "blob:guided-delivery-preview"; }
      static revokeObjectURL() {}
    });
    const batchSpec = "product-image-square-png-batch-v2";
    const scope = { kind: "supply" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
    const source = { publicationId: "published", originalVersion: "2", effectiveVersion: "2" };
    const materials = ["a", "b", "c", "d"].map((id) => ({ id, label: id, url: "https://example.test/photo.png", material: { sourceId: id } }));
    const selected = materials.slice(0, expected).map(({ material }) => ({ material, edit: { operation: "pad" } }));
    api.planReusableDelivery.mockResolvedValue({ contextId: scope.contextId, requested: count, slots: selected });
    api.previewDeliveryImage.mockImplementation(async (_scope, { slot }) =>
      ({ blob: new Blob(["fixture"]), digest: String(slot + 1).repeat(64) }));
    api.confirmDelivery.mockImplementation(async (_scope, request) => ({
      actionId: request.actionId, state: "ready", manifest: { spec: batchSpec, files: request.slots },
    }));
    const onGeneration = vi.fn();
    render(<ProductImageDelivery
      scope={scope} source={source}
      spec={{ spec: "product-image-square-png-v1", batchSpec, width: 1024, height: 1024, maxBytes: 3145728, writeEnabled: true, approved: [] }}
      canWrite guidedReuse tasks={[]} materials={materials} onGeneration={onGeneration} />);
    expect(screen.queryByRole("combobox", { name: "素材" })).not.toBeInTheDocument();
    fireEvent.change(screen.getByRole("spinbutton", { name: "图片张数" }), { target: { value: String(count) } });
    fireEvent.click(screen.getByRole("button", { name: "同意并准备已有图片" }));
    const confirm = await screen.findByRole("button", { name: count === expected ? "确认并准备下载" : `确认仅交付这 ${expected} 张` });
    expect(screen.getByText(new RegExp(`目标 ${count} 张，${expected} 张可审核`))).toBeVisible();
    expect(screen.getAllByRole("img", { name: /交付预览/ })).toHaveLength(expected);
    expect(api.planReusableDelivery).toHaveBeenCalledExactlyOnceWith(scope, { source, basis: "originals", count }, expect.any(AbortSignal));
    expect(api.confirmDelivery).not.toHaveBeenCalled();
    fireEvent.click(confirm);
    expect(await screen.findByRole("button", { name: `下载 ${expected} 张图片` })).toBeVisible();
    expect(api.confirmDelivery).toHaveBeenCalledTimes(1);
    expect(api.confirmDelivery.mock.calls[0][1].slots).toEqual(selected);
    expect(onGeneration).not.toHaveBeenCalled();
  },
);


it("reopens the saved image review without browser storage or a second review", async () => {
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL() { return "blob:restored-image-review"; }
    static revokeObjectURL() {}
  });
  const taskId = "22222222-2222-4222-8222-222222222222";
  const scope = { kind: "supply" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  const source = { publicationId: "publication", originalVersion: "1", effectiveVersion: "1" };
  const batchSpec = "product-image-square-png-batch-v2";
  const material = { sourceId: "front" };
  const plan = { requested: 1, slots: [{ material, edit: { operation: "pad" } }] };
  const task = { taskId, source, contextId: scope.contextId, plan, reviewRecorded: false };
  const fileActionId = "44444444-4444-4444-8444-444444444444";
  const pending = { ...task, reviewRecorded: true, delivery: { actionId: fileActionId, state: "pending", manifest: { spec: batchSpec, files: plan.slots } } };
  const ready = { ...pending, delivery: { ...pending.delivery, state: "ready" } };
  api.startDeliveryTask.mockResolvedValue(task);
  api.readDeliveryTask.mockResolvedValue(pending);
  api.previewDeliveryImage.mockResolvedValue({ blob: new Blob(["fixture"]), digest: "a".repeat(64) });
  api.confirmDeliveryTask.mockRejectedValueOnce(new Error("response lost")).mockResolvedValueOnce(ready);
  const props = {
    scope, source, canWrite: true, guidedReuse: true, tasks: [], onGeneration: vi.fn(),
    spec: { spec: "product-image-square-png-v1", batchSpec, width: 1024, height: 1024, maxBytes: 3145728, writeEnabled: true, taskSupported: true, taskStartSupported: true, approved: [] } as const,
    materials: [{ id: "front", label: "原图", url: "https://example.test/photo.png", material }],
  };
  const first = render(<ProductImageDelivery {...props} spec={{...props.spec, approved: []}} />);
  fireEvent.change(screen.getByRole("spinbutton", { name: "图片张数" }), { target: { value: "1" } });
  fireEvent.click(screen.getByRole("button", { name: "同意并准备已有图片" }));
  fireEvent.click(await screen.findByRole("button", { name: "确认并准备下载" }));
  await screen.findByText("这次审核的文件准备结果待核实。");
  expect(api.confirmDeliveryTask).toHaveBeenCalledExactlyOnceWith(scope, taskId, source, expect.any(AbortSignal), ["a".repeat(64)]);
  first.unmount();
  localStorage.clear();

  render(<ProductImageDelivery {...props} spec={{...props.spec, batchSpec: undefined, taskStartSupported: undefined, approved: []}} initialImageTaskId={taskId} />);
  fireEvent.click(await screen.findByRole("button", { name: "继续准备原文件" }));
  expect(await screen.findByRole("button", { name: "下载 1 张图片" })).toBeVisible();
  expect(api.confirmDeliveryTask).toHaveBeenLastCalledWith(scope, taskId, source, expect.any(AbortSignal));
  expect(api.previewDeliveryImage).toHaveBeenCalledTimes(1);
  expect(api.confirmDelivery).not.toHaveBeenCalled();
  expect(api.startDeliveryTask).toHaveBeenCalledTimes(1);
  expect(props.onGeneration).not.toHaveBeenCalled();
});


it("authorizes one shared image budget and reviews original and generated images together", async () => {
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL() { return "blob:autonomous-image"; }
    static revokeObjectURL() {}
  });
  const scope = { kind: "supply" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  const source = { publicationId: "publication", originalVersion: "1", effectiveVersion: "1" };
  const material = { sourceId: "front" };
  const taskId = "22222222-2222-4222-8222-222222222222";
  const fill = { candidate: { kind: "generated", run_id: "55555555-5555-4555-8555-555555555555", plan_revision: 1,
    slot_id: "structure", attempt: 1, asset_id: "new-image", result_digest: "c".repeat(64) } };
  const plan = { requested: 2, slots: [{ material, edit: { operation: "pad" } },
    { material: fill, edit: { operation: "direct" } }] };
  const task = { taskId, source, contextId: scope.contextId, plan, reviewRecorded: false };
  api.startDeliveryTask.mockResolvedValue({ ...task, progress: "generating", plan: { ...plan, slots: plan.slots.slice(0, 1) } });
  api.readDeliveryTask.mockResolvedValueOnce({ ...task, progress: "attention", plan: { ...plan, slots: plan.slots.slice(0, 1) } })
    .mockResolvedValueOnce({ ...task, progress: "ready" });
  const digests = ["a".repeat(64), "b".repeat(64)];
  api.previewDeliveryImage.mockImplementation(async (_scope, request) => ({ blob: new Blob(["png"]), digest: digests[request.slot] }));
  api.confirmDeliveryTask.mockResolvedValue({ ...task, progress: "reviewed", reviewRecorded: true,
    delivery: { actionId: "44444444-4444-4444-8444-444444444444", state: "ready", manifest: { spec: "product-image-square-png-batch-v2", files: plan.slots } } });
  const manual = vi.fn();
  const props: ComponentProps<typeof ProductImageDelivery> = {
    scope, source, guidedReuse: true, canWrite: true, tasks: [], onGeneration: manual,
    spec: { spec: "product-image-square-png-v1" as const, batchSpec: "product-image-square-png-batch-v2" as const,
      width: 1024 as const, height: 1024 as const, maxBytes: 3145728 as const, writeEnabled: true, approved: [],
      taskSupported: true, taskStartSupported: true, autonomousSupported: true, autonomousMaxImages: 5 },
    materials: [{ id: "front", label: "原图", url: "https://example.test/photo.png", material }],
  };
  const view = render(<ProductImageDelivery {...props} />);
  fireEvent.click(screen.getByRole("checkbox", { name: "检查原图，仅补缺图" }));
  fireEvent.change(screen.getByRole("spinbutton", { name: "图片张数" }), { target: { value: "2" } });
  expect(screen.queryByRole("spinbutton", { name: "AI 点数上限" })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "授权并准备图片" }));
  await screen.findByText("第 1 张 · 原图");
  expect(screen.queryByRole("button", { name: "确认仅交付这 1 张" })).not.toBeInTheDocument();
  expect(api.confirmDeliveryTask).not.toHaveBeenCalled();
  view.unmount();
  render(<ProductImageDelivery {...props} spec={{...props.spec, taskStartSupported: undefined,
    autonomousSupported: undefined, autonomousMaxImages: undefined}} initialImageTaskId={taskId} />);
  await screen.findByText("第 1 张 · 原图");
  fireEvent.click(screen.getByRole("button", { name: "手动选图" }));
  expect(screen.getByRole("button", { name: "自选图片" })).toBeVisible();
  expect(api.confirmDelivery).not.toHaveBeenCalled();
  expect(api.confirmDeliveryTask).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "返回原补图任务" }));
  await screen.findByText("第 2 张 · 补图");
  expect(screen.getByText("第 1 张 · 原图")).toBeVisible();
  expect(api.startDeliveryTask).toHaveBeenCalledExactlyOnceWith(scope, {
    source, basis: "originals", count: 2, taskKey: expect.any(String), consent: { useAvailablePoints: true },
  }, expect.any(AbortSignal));
  expect(api.previewDeliveryImage).toHaveBeenCalledTimes(4);
  fireEvent.click(screen.getByRole("button", { name: "审核通过并准备下载" }));
  expect(await screen.findByRole("button", { name: "下载 2 张图片" })).toBeVisible();
  expect(api.confirmDeliveryTask).toHaveBeenCalledExactlyOnceWith(scope, taskId, source, expect.any(AbortSignal), digests);
  expect(manual).not.toHaveBeenCalled();
});

it("authorizes one named scene within the existing image task", async () => {
  const scope = { kind: "own_product" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  const source = { publicationId: "publication", originalVersion: "2", effectiveVersion: "2" };
  const taskId = "22222222-2222-4222-8222-222222222222";
  api.startDeliveryTask.mockResolvedValue({ taskId, source, contextId: scope.contextId, plan: { requested: 4, slots: [] }, reviewRecorded: false, progress: "attention" });

  render(<ProductImageDelivery scope={scope} source={source} guidedReuse canWrite
    materials={[]} tasks={[]} onGeneration={vi.fn()} spec={{
      spec: "product-image-square-png-v1", batchSpec: "product-image-square-png-batch-v2",
      width: 1024, height: 1024, maxBytes: 3145728, writeEnabled: true, approved: [],
      taskSupported: true, taskStartSupported: true, autonomousSupported: true, autonomousMaxImages: 5, singleFillSupported: true,
    }} />);

  fireEvent.click(screen.getByRole("checkbox", { name: "检查原图，仅补缺图" }));
  fireEvent.change(screen.getByRole("spinbutton", { name: "图片张数" }), { target: { value: "4" } });
  fireEvent.click(screen.getByRole("checkbox", { name: "只补指定的一张" }));
  const submit = screen.getByRole("button", { name: "授权并准备图片" });
  expect(submit).toBeDisabled();
  fireEvent.change(screen.getByRole("textbox", { name: "要补的场景" }), { target: { value: " 展示花盆摆在窗边。 " } });
  fireEvent.click(submit);
  await waitFor(() => expect(api.startDeliveryTask).toHaveBeenCalledExactlyOnceWith(scope, {
    source, basis: "originals", count: 4, taskKey: expect.any(String),
    consent: { useAvailablePoints: true, singleFill: true, brief: "展示花盆摆在窗边。" },
  }, expect.any(AbortSignal)));
});

it("only requests a planning continuation after the customer explicitly continues the same task", async () => {
  const scope = { kind: "own_product" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  const source = { publicationId: "publication", originalVersion: "2", effectiveVersion: "2" };
  const taskId = "22222222-2222-4222-8222-222222222222";
  const task = { taskId, source, contextId: scope.contextId, plan: { requested: 4, slots: [] }, reviewRecorded: false };
  api.readDeliveryTask.mockResolvedValue({ ...task, progress: "retry_ready" });
  api.advanceDeliveryTask.mockResolvedValue({ ...task, progress: "attention" });

  render(<ProductImageDelivery scope={scope} source={source} initialImageTaskId={taskId} guidedReuse canWrite
    materials={[]} tasks={[]} onGeneration={vi.fn()} spec={{
      spec: "product-image-square-png-v1", batchSpec: "product-image-square-png-batch-v2",
      width: 1024, height: 1024, maxBytes: 3145728, writeEnabled: true, approved: [],
      taskSupported: true, taskStartSupported: true, autonomousSupported: true, autonomousMaxImages: 4,
    }} />);

  const retry = await screen.findByRole("button", { name: "继续检查原图" });
  expect(api.advanceDeliveryTask).not.toHaveBeenCalled();
  fireEvent.click(retry);
  await waitFor(() => expect(api.advanceDeliveryTask).toHaveBeenCalledExactlyOnceWith(scope, taskId, source, expect.any(AbortSignal), true));
  expect(api.startDeliveryTask).not.toHaveBeenCalled();
});

it("opens whole set generation without starting the automatic fill task", () => {
  const onGeneration = vi.fn();
  render(<ProductImageDelivery guidedReuse canWrite materials={[]} tasks={[]} onGeneration={onGeneration}
    scope={{kind:"supply",contextId:"11111111-1111-4111-8111-111111111111",userId:"actor",organizationId:"org"}}
    source={{publicationId:"pub",originalVersion:"1",effectiveVersion:"1"}}
    spec={{spec:"product-image-square-png-v1",batchSpec:"product-image-square-png-batch-v2",width:1024,height:1024,maxBytes:3145728,
      writeEnabled:true,approved:[],taskStartSupported:true,autonomousSupported:true,autonomousMaxImages:4}} />);
  fireEvent.click(screen.getByRole("checkbox",{name:"检查原图，仅补缺图"}));
  fireEvent.click(screen.getByRole("button",{name:"整套重做图片"}));
  expect(onGeneration).toHaveBeenCalledExactlyOnceWith([], "whole-set");
  expect(api.startDeliveryTask).not.toHaveBeenCalled();
  expect(api.confirmDeliveryTask).not.toHaveBeenCalled();
});

it("previews and approves the same task's existing fill with the retained original once", async () => {
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL() { return "blob:existing-fill"; }
    static revokeObjectURL() {}
  });
  const scope = { kind: "own_product" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  const source = { publicationId: "publication", originalVersion: "1", effectiveVersion: "1" };
  const spec = "product-image-square-png-batch-v2";
  const taskId = "22222222-2222-4222-8222-222222222222";
  const slots = [{ material: { sourceId: "front" }, edit: { operation: "pad" } },
    { material: { existingTaskId: taskId }, edit: { operation: "direct" } }];
  const task = { taskId, source, contextId: scope.contextId, plan: { requested: 2, slots }, reviewRecorded: false, progress: "ready" };
  const digests = ["a".repeat(64), "b".repeat(64)];
  api.startDeliveryTask.mockResolvedValue(task);
  api.previewDeliveryImage.mockImplementation(async (_scope, request) => {
    expect(deliveryPreviewSchema.safeParse(request).success).toBe(true);
    expect(request.existingTaskId).toBe(taskId);
    return { blob: new Blob(["png"]), digest: digests[request.slot] };
  });
  const actionId = "44444444-4444-4444-8444-444444444444";
  api.confirmDeliveryTask.mockResolvedValue({ ...task, progress: "reviewed", reviewRecorded: true,
    delivery: { actionId, state: "ready", manifest: { spec, files: slots } } });
  const onGeneration = vi.fn();
  render(<ProductImageDelivery scope={scope} source={source} guidedReuse canWrite
    tasks={[]} onGeneration={onGeneration}
    materials={[{ id: "front", label: "原图", url: "https://example.test/photo.png", material: { sourceId: "front" } }]}
    spec={{ spec: "product-image-square-png-v1", batchSpec: spec, width: 1024, height: 1024,
      maxBytes: 3145728, writeEnabled: true, approved: [], taskSupported: true, taskStartSupported: true,
      autonomousSupported: true, autonomousMaxImages: 2, fixedTrialGoal: true, existingFillTrial: true }} />);
  fireEvent.click(screen.getByRole("checkbox", { name: "检查原图，复用已有成图" }));
  expect(screen.queryByRole("spinbutton", { name: "AI 点数上限" })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "授权并准备图片" }));
  expect(await screen.findByText("第 2 张 · 已有成图")).toBeVisible();
  expect(screen.getByText("第 1 张 · 原图")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "审核通过并准备下载" }));
  expect(await screen.findByRole("button", { name: "下载 2 张图片" })).toBeVisible();
  expect(api.startDeliveryTask).toHaveBeenCalledExactlyOnceWith(scope, {
    source, basis: "originals", count: 2, taskKey: expect.any(String), consent: { useAvailablePoints: true },
  }, expect.any(AbortSignal));
  expect(api.confirmDeliveryTask).toHaveBeenCalledExactlyOnceWith(scope, taskId, source, expect.any(AbortSignal), digests);
  expect(api.confirmDelivery).not.toHaveBeenCalled();
  expect(onGeneration).not.toHaveBeenCalled();
  expect(deliveryPreviewSchema.safeParse({ source, spec, slots, slot: 0 }).success).toBe(false);
  expect(deliveryConfirmSchema.safeParse({ source, spec, slots, actionId, previewDigests: digests }).success).toBe(false);
});

it("authorizes only the missing image while retaining the previous judgment", async () => {
  const scope = { kind: "own_product" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  const source = { publicationId: "publication", originalVersion: "1", effectiveVersion: "1" };
  api.startDeliveryTask.mockRejectedValueOnce(new ImageSetError("IMAGE_DELIVERY_POINTS_INSUFFICIENT", 409));
  render(<ProductImageDelivery scope={scope} source={source} guidedReuse canWrite tasks={[]} materials={[]} onGeneration={vi.fn()}
    spec={{ spec: "product-image-square-png-v1", batchSpec: "product-image-square-png-batch-v2", width: 1024, height: 1024,
      maxBytes: 3145728, writeEnabled: true, approved: [], taskStartSupported: true,
      autonomousSupported: true, autonomousMaxImages: 4, fixedTrialGoal: true, planningContinuationTrial: true }} />);
  fireEvent.click(screen.getByRole("checkbox", { name: "沿用上次判断，只补缺图" }));
  expect(screen.getByText("本次只按补图的实际用量扣点。原图与补图一起审核。")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "授权补图" }));
  expect(await screen.findByText("可用 AI 点数不足，请补充点数或联系管理员检查成员额度。")).toBeVisible();
  expect(api.startDeliveryTask).toHaveBeenCalledExactlyOnceWith(scope, {
    source, basis: "originals", count: 4, taskKey: expect.any(String), consent: { useAvailablePoints: true, reusePriorPlanning: true },
  }, expect.any(AbortSignal));
});

it("explains insufficient points without asking for an amount or issuing another start", async () => {
  const scope = { kind: "own_product" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  api.startDeliveryTask.mockRejectedValueOnce(new ImageSetError("IMAGE_DELIVERY_POINTS_INSUFFICIENT", 409));
  render(<ProductImageDelivery scope={scope} source={{ publicationId: "publication", originalVersion: "1", effectiveVersion: "1" }}
    guidedReuse canWrite tasks={[]} materials={[]} onGeneration={vi.fn()}
    spec={{ spec: "product-image-square-png-v1", batchSpec: "product-image-square-png-batch-v2", width: 1024, height: 1024,
      maxBytes: 3145728, writeEnabled: true, approved: [], taskStartSupported: true,
      autonomousSupported: true, autonomousMaxImages: 2, fixedTrialGoal: true }} />);
  fireEvent.click(screen.getByRole("checkbox", { name: "检查原图，仅补缺图" }));
  fireEvent.click(screen.getByRole("button", { name: "授权并准备图片" }));
  expect(await screen.findByText("可用 AI 点数不足，请补充点数或联系管理员检查成员额度。")).toBeVisible();
  expect(screen.queryByRole("spinbutton", { name: "AI 点数上限" })).not.toBeInTheDocument();
  expect(api.startDeliveryTask).toHaveBeenCalledTimes(1);
  expect(api.advanceDeliveryTask).not.toHaveBeenCalled();
  expect(api.confirmDeliveryTask).not.toHaveBeenCalled();
});

it("shows points exhaustion from the original queued fill without resubmitting", async () => {
  const scope = { kind: "own_product" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  const source = { publicationId: "publication", originalVersion: "1", effectiveVersion: "1" };
  const taskId = "22222222-2222-4222-8222-222222222222";
  const reason = "第 2 张 · 核心使用场景图：可用 AI 点数不足，请补充点数或联系管理员检查成员额度。";
  api.readDeliveryTask.mockResolvedValue({
    taskId, source, contextId: scope.contextId, plan: { requested: 2, slots: [] },
    reviewRecorded: false, progress: "attention", needsAttention: [reason],
  });
  render(<ProductImageDelivery scope={scope} source={source} initialImageTaskId={taskId} guidedReuse canWrite
    tasks={[]} materials={[]} onGeneration={vi.fn()} spec={{
      spec: "product-image-square-png-v1", batchSpec: "product-image-square-png-batch-v2",
      width: 1024, height: 1024, maxBytes: 3145728, writeEnabled: true, approved: [],
      taskSupported: true, taskStartSupported: true, autonomousSupported: true, autonomousMaxImages: 4,
    }} />);
  expect(await screen.findByText(reason)).toBeVisible();
  expect(api.startDeliveryTask).not.toHaveBeenCalled();
  expect(api.advanceDeliveryTask).not.toHaveBeenCalled();
  expect(screen.queryByRole("button", { name: "审核通过并准备下载" })).not.toBeInTheDocument();
});

it("can review an existing-image task after returning from a completed automatic task", async () => {
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL() { return "blob:second-image-review"; }
    static revokeObjectURL() {}
  });
  const scope = { kind: "supply" as const, contextId: "11111111-1111-4111-8111-111111111111", userId: "actor", organizationId: "org" };
  const source = { publicationId: "publication", originalVersion: "1", effectiveVersion: "1" };
  const material = { sourceId: "front" };
  const batchSpec = "product-image-square-png-batch-v2";
  const plan = { requested: 1, slots: [{ material, edit: { operation: "pad" } }] };
  const task = { taskId: "22222222-2222-4222-8222-222222222222", source, contextId: scope.contextId, plan, reviewRecorded: false };
  const reused = { ...task, taskId: "33333333-3333-4333-8333-333333333333" };
  const automaticDigest = "a".repeat(64);
  const reusedDigest = "b".repeat(64);
  const automaticFile = "44444444-4444-4444-8444-444444444444";
  const reusedFile = "55555555-5555-4555-8555-555555555555";
  api.startDeliveryTask.mockResolvedValueOnce({ ...task, progress: "ready" }).mockResolvedValueOnce(reused);
  api.previewDeliveryImage
    .mockResolvedValueOnce({ blob: new Blob(["automatic preview"]), digest: automaticDigest })
    .mockResolvedValueOnce({ blob: new Blob(["reused preview"]), digest: reusedDigest });
  api.confirmDeliveryTask.mockResolvedValueOnce({
    ...task, progress: "reviewed", reviewRecorded: true,
    delivery: { actionId: automaticFile, state: "ready", manifest: { spec: batchSpec, files: plan.slots } },
  }).mockResolvedValueOnce({
    ...reused, reviewRecorded: true,
    delivery: { actionId: reusedFile, state: "ready", manifest: { spec: batchSpec, files: plan.slots } },
  });
  const onGeneration = vi.fn();
  render(<ProductImageDelivery
    scope={scope} source={source} canWrite guidedReuse tasks={[]} onGeneration={onGeneration}
    spec={{ spec: "product-image-square-png-v1", batchSpec, width: 1024, height: 1024, maxBytes: 3145728,
      writeEnabled: true, approved: [], taskSupported: true, taskStartSupported: true, autonomousSupported: true, autonomousMaxImages: 5 }}
    materials={[{ id: "front", label: "原图", url: "https://example.test/photo.png", material }]}
  />);

  fireEvent.change(screen.getByRole("spinbutton", { name: "图片张数" }), { target: { value: "1" } });
  fireEvent.click(screen.getByRole("checkbox", { name: "检查原图，仅补缺图" }));
  fireEvent.click(screen.getByRole("button", { name: "授权并准备图片" }));
  fireEvent.click(await screen.findByRole("button", { name: "审核通过并准备下载" }));
  expect(await screen.findByText(automaticFile, { exact: false })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "返回选材" }));

  fireEvent.click(screen.getByRole("checkbox", { name: "检查原图，仅补缺图" }));
  fireEvent.click(screen.getByRole("button", { name: "同意并准备已有图片" }));
  fireEvent.click(await screen.findByRole("button", { name: "确认并准备下载" }));
  expect(await screen.findByText(reusedFile, { exact: false })).toBeVisible();
  expect(screen.getByRole("button", { name: "下载 1 张图片" })).toBeVisible();
  expect(screen.queryByText(automaticFile, { exact: false })).not.toBeInTheDocument();
  expect(api.confirmDeliveryTask).toHaveBeenCalledTimes(2);
  expect(api.confirmDeliveryTask).toHaveBeenNthCalledWith(1, scope, task.taskId, source, expect.any(AbortSignal), [automaticDigest]);
  expect(api.confirmDeliveryTask).toHaveBeenNthCalledWith(2, scope, reused.taskId, source, expect.any(AbortSignal), [reusedDigest]);
  expect(api.startDeliveryTask).toHaveBeenNthCalledWith(2, scope, {
    source, count: 1, basis: "originals", taskKey: expect.any(String),
  }, expect.any(AbortSignal));
  expect(onGeneration).not.toHaveBeenCalled();
});
