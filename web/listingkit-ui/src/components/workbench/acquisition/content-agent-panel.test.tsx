import { useEffect } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ProductAgentPanel } from "./product-agent-panel";
import { ProductAgentError } from "@/lib/api/product-agent";

const f = vi.hoisted(() => ({ request: vi.fn(), params: new URLSearchParams(), context: { user: { id: "actor" }, effectiveOrganization: { id: "org", name: "企业" }, roles: [], permissions: ["local_agent.write","workbench.agent.use"], registerOrganizationSwitchGuard: () => () => {} } }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => f.context }));
vi.mock("next/navigation", () => ({ useSearchParams: () => f.params }));
vi.mock("@/lib/api/product-agent", async original => ({ ...await original<typeof import("@/lib/api/product-agent")>(), requestProductAgent: f.request,previewProductAgent: async()=>({modelId:"text-combined",billingMode:"platform_points",digest:"c".repeat(64)}) }));
vi.mock("../agents/agent-configuration-hooks", () => ({ useConfigurationRead: (_scope: unknown, path: string) => ({ data: { subject: { kind: "registered_agent", id: path.split("/").at(-1) }, definition: { id: path.split("/").at(-1), version: "v1.0.0" }, mode: "default", revision: "0", policyVersion: "agent-execution-policy-v1", canConfigure: false, updatedAt: "2026-10-12T00:00:00Z", updatedBy: "" } }) }));
vi.mock("./title-agent-templates", () => ({ TitleAgentTemplates: ({ onReady, onChoose }: { onReady: (ready: boolean) => void; onChoose: (value: null) => void }) => { useEffect(() => { onReady(true); onChoose(null); }, [onReady, onChoose]); return null; } }));
const props = { enabled: true, operationId: "11111111-1111-4111-8111-111111111111", productKey: "product", catalogVersion: "1" };
beforeEach(()=>{
  localStorage.clear();
  Object.defineProperty(navigator,"locks",{configurable:true,value:{
    request: async (_name:string,_options:unknown,callback:(lock:object)=>unknown)=>callback({}),
  }});
});
afterEach(()=>{localStorage.clear();Reflect.deleteProperty(navigator,"locks")});
beforeEach(() => {
  f.request.mockReset(); f.params = new URLSearchParams(); window.history.replaceState(null, "", "/");
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value: function (this: HTMLDialogElement) { this.open = true; } });
  Object.defineProperty(HTMLDialogElement.prototype, "close", { configurable: true, value: function (this: HTMLDialogElement) { this.open = false; } });
});
afterEach(cleanup);

it.each([
  { kind: "title", platform: "shein" },
  ...["product", "shein", "temu", "amazon"].map(platform => ({ kind: "content", platform })),
])("reads the frozen $kind/$platform history at catalog head 2 without a complete start intent", async ({ kind, platform }) => {
  const key = "22222222-2222-4222-8222-222222222222";
  f.params = new URLSearchParams({ agent_kind: kind, agent_key: key, agent_platform: platform });
  const payload = { runId: "33333333-3333-4333-8333-333333333333", requestKey: key, operationId: props.operationId,
    productKey: props.productKey, catalogVersion: "2", publicationId: "new-head", targetPlatform: platform,
    revision: "1", phase: "human_review_required", humanReviewRequired: true, canSubmitReview: false,
    executionMode: "default", modeRevision: "0", candidate: { Changes: [{ Field: "title", Value: "Current version suggestion", EvidenceIDs: ["source"] }], Warnings: [], Rejections: [] },
    confidence: [], unresolved: [], steps: [], tokens: 10, estimatedCostMicros: 0, currency: "USD", usageStatus: "observed",
    ...(kind === "content" ? { contentSelection: { targetLanguage: "en-US", title: true } } : {}),
  };
  f.request.mockResolvedValue(payload);
  render(<ProductAgentPanel {...props} />);
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText(/Current version suggestion/);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(f.request.mock.calls[0].slice(0, 3)).toEqual(["read", props.operationId, key]);
  f.request.mockResolvedValue({ ...payload, publicationId: "unrelated-head", catalogVersion: "3" });
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByRole("alert");
  expect(screen.getByRole("alert")).toHaveTextContent("运行状态已经变化");
});

it("confirms exact content fields and locale, and retains the same namespace and intent after an unknown outcome", async () => {
  f.request.mockRejectedValue(new ProductAgentError("OUTCOME_UNKNOWN"));
  render(<ProductAgentPanel {...props} />);
  fireEvent.change(screen.getByLabelText("处理内容"), { target: { value: "content" } });
  expect(screen.getByText("生成内容建议")).toBeDisabled();
  fireEvent.change(screen.getByLabelText("目标语言"), { target: { value: "en-US" } });
  fireEvent.click(screen.getByLabelText("SEO关键词"));
  fireEvent.click(screen.getByText("生成内容建议"));
  expect(screen.getByRole("dialog", { name: "确认内容完善与本地化" })).toHaveTextContent("en-US · 标题、描述、卖点");
  await screen.findByText(/text-combined/);
  expect(screen.getByRole("dialog")).toHaveTextContent(/平台模型.*当前企业.*AI 点数/);
  fireEvent.click(screen.getByText("确认生成"));
  await screen.findByRole("alert");
  const first = f.request.mock.calls[0];
  expect(first[5].start.targetPlatform).toBe("product");
  expect(first[5].start.expectedModelDigest).toBe("c".repeat(64));
  expect(first[5].start.contentSelection).toEqual({ targetLanguage: "en-US", title: true, description: true, sellingPoints: true });
  expect(first[5].kind).toBe("content");
  expect(screen.getByLabelText("处理内容")).toBeDisabled();
  const saved = new URLSearchParams(window.location.search);
  expect(saved.get("agent_kind")).toBe("content");
  cleanup(); f.params = saved;
  render(<ProductAgentPanel {...props} />);
  expect(f.request).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText("读取当前结果"));
  await waitFor(() => expect(f.request).toHaveBeenCalledTimes(2));
  expect(f.request.mock.calls[1].slice(0, 3)).toEqual(["read",first[1],first[2]]);
  expect(f.request.mock.calls[1][5].start.contentSelection).toEqual(first[5].start.contentSelection);
  expect(f.request.mock.calls[1][5].kind).toBe("content");
});
