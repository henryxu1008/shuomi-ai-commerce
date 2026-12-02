import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { ProductImageDelivery } from "./product-image-delivery";

const api = vi.hoisted(() => ({
  previewDeliveryImage: vi.fn(),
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
