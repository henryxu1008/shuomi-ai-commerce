import {afterEach, beforeEach, expect, it, vi} from "vitest";
import {act, cleanup, fireEvent, render, screen, waitFor} from "@testing-library/react";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {OwnProductOptimizePage} from "../collections/own-product-optimize-page";
import {ProductAgentPanel} from "./product-agent-panel";
import {AcquisitionPage} from "./acquisition-page";

const context = vi.hoisted(() => ({
  user: {id: "actor"}, effectiveMemberId: "member", effectiveOrganization: {id: "org", capabilities: {"workbench.chat.use": true}},
  acquisitionIntentReady: true, aiWorkbenchAvailable: true, aiWorkbenchPlanningReadiness: "AVAILABLE",
  roles: ["listingkit_operator"], permissions: [] as string[],
  registerOrganizationSwitchGuard: () => () => {},
}));
vi.mock("next/navigation", () => ({useSearchParams: () => params, useRouter: () => ({})}));
vi.mock("./product-image-set-panel", () => ({ProductImageSetPanel: () => <div>采集商品套图</div>}));
vi.mock("@/components/providers/workbench-context-provider", () => ({useWorkbenchContext: () => context}));
vi.mock("../agents/agent-configuration-hooks", () => ({useConfigurationRead: (_scope: unknown, path: string) => ({
  data: params.has("agent_key") ? undefined : {subject: {id: path.split("/").at(-1)}, mode: "default", revision: "0"},
})}));
vi.mock("@/lib/api/agent-configuration", async original => ({
  ...await original<typeof import("@/lib/api/agent-configuration")>(),
  configurationRequest: async (_scope: unknown, path: string) => path.includes("/templates")
    ? {items: [], nextCursor: ""} : {canUse: true, agent: {agentId: path}},
}));

const item = "11111111-1111-4111-8111-111111111111", key = "22222222-2222-4222-8222-222222222222";
const params = new URLSearchParams({agent_key: key, agent_actor: "actor", agent_org: "org"});
const permissions = ["workbench.collection.read", "workbench.agent.read", "workbench.agent.use",
  "local_agent.write", "product_sourcing.write", "workbench.knowledge.read"];
const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
beforeEach(() => {
  params.set("agent_key", key);
  context.effectiveMemberId = "member";
  context.permissions = [...permissions];
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
  client.clear();
});

function source(title: string) {
  return Response.json({itemId: item, productKey: "product", catalogVersion: "1", publicationId: "publication",
    originalVersion: 1, originalPublicationId: "publication", title});
}
function run(own: boolean, review: boolean, title = "旧运行的企业标题") {
  return Response.json({
    executionMode: "default", modeRevision: "0", modeSnapshotRef: {Kind: "agent-execution-mode-v1", ID: item, Digest: "a".repeat(64)},
    runId: item, requestKey: key, operationId: item, productKey: "product", catalogVersion: "1",
    publicationId: "publication", targetPlatform: own ? "product" : "shein",
    ...(own && {contextKind: "own_product", contentSelection: {targetLanguage: "zh-CN", title: true}}),
    phase: review ? "human_review_required" : "interrupted", revision: "2", humanReviewRequired: true,
    canSubmitReview: review, canResume: !review,
    candidate: {Changes: review ? [{Field: "title", Value: title, EvidenceIDs: ["source"]}] : [], Warnings: [], Rejections: []},
    confidence: [], unresolved: review ? [] : ["旧运行的未解决信息"], steps: [], tokens: 50, estimatedCostMicros: 30,
    currency: "CNY", usageStatus: "observed",
  });
}
function page(own: boolean) {
  return <QueryClientProvider client={client}>{own
    ? <OwnProductOptimizePage itemId={item} enabled/>
    : <ProductAgentPanel enabled operationId={item} catalogVersion="1" productKey="product"/>}</QueryClientProvider>;
}
function expectHidden() {
  expect(document.body.textContent).not.toMatch(/服务端原商品标题|旧运行的企业标题|旧运行的未解决信息/);
  expect(screen.queryByRole("button", {name: /提交人工审核|继续本次诊断|重试原启动/})).toBeNull();
  expect(screen.queryByRole("link", {name: /打开内容建议|打开标题审核/})).toBeNull();
}

it.each([
  ["own", "local_agent.write", "review", false],
  ["own", "workbench.collection.read", "review", false],
  ["own", "workbench.agent.use", "resume", false],
  ["own", "local_agent.write", "resume", false],
  ["own", "local_agent.write", "review", true],
  ["own", "member", "review", false],
  ["sourcing", "workbench.agent.use", "review", false],
  ["sourcing", "local_agent.write", "resume", false],
  ["sourcing", "member", "review", true],
] as const)("withdraws %s results on %s change before %s, late=%s", async (entry, removed, action, late) => {
  const own = entry === "own", review = action === "review";
  const pending = Promise.withResolvers<Response>();
  const calls: string[] = [];
  let changed = false;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    calls.push((init?.method ?? "GET") + " " + url.split("/").pop());
    if (url.endsWith("/source")) return source(changed ? "重新读取的商品" : "服务端原商品标题");
    if (url.endsWith("/" + key)) return changed ? run(own, true, "重新读取的运行") : late ? pending.promise : run(own, review);
    throw Error("Unexpected action");
  }));
  const view = render(page(own));
  fireEvent.click(await screen.findByText("读取当前结果"));
  await waitFor(() => expect(calls).toContain("GET " + key));
  if (!late) {
    await screen.findByText(review ? /旧运行的企业标题/ : /旧运行的未解决信息/);
    if (!review) fireEvent.change(screen.getByLabelText("补充说明"), {target: {value: "原成员未提交的说明"}});
    expect(screen.getByText(review ? "提交人工审核" : "继续本次诊断")).toBeEnabled();
  }
  changed = true;
  if (removed === "member") context.effectiveMemberId = "member-b";
  else context.permissions = permissions.filter(permission => permission !== removed);
  view.rerender(page(own));
  expectHidden();
  if (own && removed !== "member") expect(calls.filter(call => call === "GET source")).toHaveLength(1);
  context.permissions = [...permissions];
  view.rerender(page(own));
  if (late) await act(async () => pending.resolve(run(own, review)));
  if (own) await screen.findByText("重新读取的商品");
  expectHidden();
  expect(calls.filter(call => call === "GET " + key)).toHaveLength(1);
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText(/重新读取的运行/);
  expect(calls.filter(call => call !== "GET source")).toEqual(["GET " + key, "GET " + key]);
});

it.each([
  ["own", 403, "FORBIDDEN"],
  ["own", 401, "AUTHENTICATION_REQUIRED"],
  ["own", 409, "IDENTITY_CONTEXT_CHANGED"],
  ["own", 409, "ORGANIZATION_CONTEXT_CHANGED"],
  ["sourcing", 409, "IDENTITY_CONTEXT_CHANGED"],
  ["sourcing", 401, "unreadable"],
] as const)("withdraws %s source and action after HTTP %i %s", async (entry, status, code) => {
  const own = entry === "own";
  let denied = false;
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (denied) return code === "unreadable" ? new Response("", {status}) : Response.json({code}, {status});
    return url.endsWith("/source") ? source("服务端原商品标题") : run(own, true);
  }));
  render(page(own));
  fireEvent.click(await screen.findByText("读取当前结果"));
  await screen.findByText(/旧运行的企业标题/);
  denied = true;
  fireEvent.click(screen.getByText(own ? "重新查看本次结果" : "读取当前结果"));
  await screen.findByRole("alert");
  expectHidden();
  denied = false;
  if (own) fireEvent.click(screen.getByText("重新读取商品来源"));
  fireEvent.click(await screen.findByText("读取当前结果"));
  await screen.findByText(/旧运行的企业标题/);
});

it.each(["review", "resume"] as const)("ignores a late %s even after the same member returns", async action => {
  const pending = Promise.withResolvers<Response>();
  const calls: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    calls.push((init?.method ?? "GET") + " " + url.split("/").pop());
    return init?.method === "POST" ? pending.promise : run(false, action === "review");
  }));
  const view = render(page(false));
  fireEvent.click(screen.getByText("读取当前结果"));
  if (action === "resume") fireEvent.change(await screen.findByLabelText("补充说明"), {target: {value: "原成员未提交的说明"}});
  fireEvent.click(await screen.findByText(action === "review" ? "提交人工审核" : "继续本次诊断"));
  await waitFor(() => expect(calls).toContain("POST " + action));
  context.effectiveMemberId = "other";
  view.rerender(page(false));
  expectHidden();
  context.effectiveMemberId = "member";
  view.rerender(page(false));
  await act(async () => pending.resolve(action === "review"
    ? Response.json({operationId: item, requestKey: key, proposalId: item})
    : run(false, true)));
  expectHidden();
  expect(calls).toEqual(["GET " + key, "POST " + action]);
  expect(screen.getByText("读取当前结果")).toBeEnabled();
});

it("does not reuse a late source after member rotation", async () => {
  const old = Promise.withResolvers<Response>();
  const fresh = Promise.withResolvers<Response>();
  const fetch = vi.fn().mockReturnValueOnce(old.promise).mockReturnValueOnce(fresh.promise);
  vi.stubGlobal("fetch", fetch);
  const view = render(page(true));
  context.effectiveMemberId = "other";
  view.rerender(page(true));
  await act(async () => old.resolve(source("服务端原商品标题")));
  expectHidden();
  await act(async () => fresh.resolve(source("已重新核实的商品")));
  await screen.findByText("已重新核实的商品");
  expect(fetch).toHaveBeenCalledTimes(2);
});

it("withdraws the owning product as well as citations if the run read loses access", async () => {
  const result = await run(true, true).json();
  const knowledge = {status: "available", originAgentRunId: item, citations: [{
    id: item, sourceId: item, revisionId: item, name: "原知识", location: "text", excerpt: "摘录", state: "AVAILABLE",
  }]};
  const fetch = vi.fn().mockResolvedValueOnce(source("服务端原商品标题"))
    .mockResolvedValueOnce(Response.json({...result, knowledge}))
    .mockResolvedValueOnce(Response.json({code: "FORBIDDEN"}, {status: 403}));
  vi.stubGlobal("fetch", fetch);
  render(page(true));
  fireEvent.click(await screen.findByText("读取当前结果"));
  fireEvent.click(await screen.findByText("查看知识出处"));
  await screen.findByRole("alert");
  expectHidden();
  expect(fetch).toHaveBeenCalledTimes(3);
});

it("keeps the original run binding when rechecking after a downgrade", async () => {
  const other = await run(false, true, "另一运行的候选").json();
  const fetch = vi.fn().mockResolvedValueOnce(run(false, true))
    .mockResolvedValueOnce(Response.json({...other, runId: key}))
    .mockResolvedValueOnce(run(false, true, "原运行新结果"));
  vi.stubGlobal("fetch", fetch);
  const view = render(page(false));
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText(/旧运行的企业标题/);
  context.permissions = permissions.filter(p => p !== "workbench.agent.use");
  view.rerender(page(false));
  context.permissions = [...permissions];
  view.rerender(page(false));
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText(/运行状态已经变化/);
  expectHidden();
  expect(screen.queryByText(/另一运行的候选/)).toBeNull();
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText(/原运行新结果/);
  expect(fetch).toHaveBeenCalledTimes(3);
});

function product(title: string) {
  return Response.json({
    schemaVersion: 1, operationId: item, productKey: "crawler:1688:123", catalogVersion: "1",
    publicationId: "source-run:acquisition:" + item, title,
    sources: [{url: "https://supplier.invalid/offer/123"}], images: [{url: "https://cdn.invalid/123.jpg"}],
    specifications: [{name: "款式", value: "采集规格"}], warnings: [], missingFacts: [],
  });
}
it.each([
  [true, 403, "FORBIDDEN", true], [true, 403, "unreadable", true],
  [true, 503, "DEPENDENCY_UNAVAILABLE", false],
  [false, 401, "unreadable", true], [false, 409, "IDENTITY_CONTEXT_CHANGED", true],
  [false, 409, "ORGANIZATION_CONTEXT_CHANGED", true], [false, 403, "ORGANIZATION_ACCESS_REVOKED", true],
  [false, 403, "PERMISSION_DENIED", false],
] as const)("rechecks the outer source on model preview, own=%s HTTP %i %s", async (own, status, code, withdraw) => {
  params.delete("agent_key");
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: {configurable: true, value(this: HTMLDialogElement) { this.open = true; }},
    close: {configurable: true, value(this: HTMLDialogElement) { this.open = false; }},
  });
  const title = own ? "服务端原商品标题" : "撤权前采集原文";
  const calls: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    calls.push((init?.method ?? "GET") + " " + url.split("/").pop());
    if (url.endsWith("/source")) return source(title);
    if (url.endsWith("/product")) return product(title);
    if (!url.endsWith("/model-preview")) throw Error("Unexpected operation");
    return code === "unreadable" ? new Response("", {status}) : Response.json({code}, {status});
  }));
  render(own ? page(true) : <AcquisitionPage operationId={item} agentEnabled/>);
  await screen.findByText(title);
  if (!own) fireEvent.change(await screen.findByLabelText("素材查询平台"), {target: {value: "shein"}});
  const start = await screen.findByText(own ? "生成内容建议" : "生成标题建议");
  await waitFor(() => expect(start).toBeEnabled());
  fireEvent.click(start);
  if (withdraw) {
    await screen.findByText(own ? "重新读取商品来源" : "重新读取采集商品");
    if (own) expectHidden();
    else expectProductHidden();
    expect(screen.queryByText("确认生成")).toBeNull();
  } else {
    await screen.findByRole("alert");
    expect(screen.getByText(title)).toBeVisible();
    expect(screen.getByText("确认生成")).toBeDisabled();
  }
  expect(calls).toEqual([own ? "GET source" : "GET product", "POST model-preview"]);
});

function expectProductHidden() {
  expectHidden();
  expect(document.body.textContent).not.toMatch(/撤权前采集原文|采集规格|采集商品套图|读取当前结果/);
  expect(document.body.textContent).not.toContain(item);
  expect(screen.queryByRole("link", {name: /讨论标题|图片候选|supplier.invalid/})).toBeNull();
}
it.each(["revoke", "late", "member", "no access"])("rechecks the acquisition product before showing its panels after %s", async scenario => {
  const old = Promise.withResolvers<Response>();
  const calls: string[] = [];
  const revoked = permissions.filter(p => p !== "product_sourcing.write");
  if (scenario === "no access") context.permissions = revoked;
  let changed = false;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    calls.push((init?.method ?? "GET") + " " + url.split("/").pop());
    if (url.endsWith("/product")) {
      if (!context.permissions.includes("product_sourcing.write")) return Response.json({code:"FORBIDDEN"}, {status:403});
      return changed ? product("重新读取的采集商品") : scenario === "late" ? old.promise : product("撤权前采集原文");
    }
    if (!url.endsWith("/" + key)) throw Error("Unexpected operation");
    const result = await run(false, true, changed ? "原编号新候选" : "旧运行的企业标题").json();
    return Response.json({...result, productKey: "crawler:1688:123"});
  }));
  const detail = () => <AcquisitionPage operationId={item} agentEnabled/>;
  const view = render(detail());
  if (scenario === "no access") {
    expectProductHidden();
    expect(calls).toEqual([]);
  } else {
    if (scenario !== "late") {
      await screen.findByText("撤权前采集原文");
      expect(screen.getByRole("link", {name: /讨论标题/})).toBeVisible();
      fireEvent.click(screen.getByText("读取当前结果"));
      await screen.findByText(/旧运行的企业标题/);
    }
    if (scenario === "member") context.effectiveMemberId = "other";
    else context.permissions = revoked;
    changed = true;
    view.rerender(detail());
    expectProductHidden();
  }
  changed = true;
  context.permissions = [...permissions];
  view.rerender(detail());
  await screen.findByText("重新读取的采集商品");
  if (scenario === "late") await act(async () => old.resolve(product("撤权前采集原文")));
  expect(screen.queryByText("撤权前采集原文")).toBeNull();
  expectHidden();
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText(/原编号新候选/);
  const expected = scenario === "no access" ? [] : scenario === "late" ? ["GET product"] : ["GET product", "GET " + key];
  expect(calls).toEqual([...expected, "GET product", "GET " + key]);
});

it.each([
  [401, "AUTHENTICATION_REQUIRED"], [401, "unreadable"],
  [409, "IDENTITY_CONTEXT_CHANGED"], [409, "ORGANIZATION_CONTEXT_CHANGED"],
  [403, "ORGANIZATION_ACCESS_REVOKED"], [403, "FORBIDDEN"], [403, "PERMISSION_DENIED"],
] as const)("withdraws only the affected projections when a run returns HTTP %i %s before context refresh", async (status, code) => {
  const agentOnly = code === "FORBIDDEN" || code === "PERMISSION_DENIED";
  const calls: string[] = [];
  let denied = false;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    calls.push((init?.method ?? "GET") + " " + url.split("/").pop());
    if (url.endsWith("/product")) return product(calls.length === 1 ? "撤权前采集原文" : "重新读取的采集商品");
    if (!url.endsWith("/" + key)) throw Error("Unexpected operation");
    if (denied) return code === "unreadable" ? new Response("", {status}) : Response.json({code}, {status});
    const result = await run(false, true, calls.length === 2 ? "旧运行的企业标题" : "原编号新候选").json();
    return Response.json({...result, productKey: "crawler:1688:123"});
  }));
  render(<AcquisitionPage operationId={item} agentEnabled/>);
  await screen.findByText("撤权前采集原文");
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText(/旧运行的企业标题/);
  denied = true;
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByRole("alert");
  expect(calls).toEqual(["GET product", "GET " + key, "GET " + key]);
  denied = false;
  if (agentOnly) {
    expectHidden();
    expect(screen.getByText("撤权前采集原文")).toBeVisible();
  } else {
    expectProductHidden();
    fireEvent.click(screen.getByText("重新读取采集商品"));
    await screen.findByText("重新读取的采集商品");
  }
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText(/原编号新候选/);
  expect(calls.slice(3)).toEqual(agentOnly ? ["GET " + key] : ["GET product", "GET " + key]);
});

it("keeps a product retry after a second authorization denial without reopening the old panels", async () => {
  const fetch = vi.fn().mockResolvedValueOnce(product("撤权前采集原文"))
    .mockResolvedValueOnce(Response.json({code: "IDENTITY_CONTEXT_CHANGED"}, {status:409}))
    .mockResolvedValueOnce(Response.json({code: "AUTHENTICATION_REQUIRED"}, {status:401}))
    .mockResolvedValueOnce(product("当前登录重新读取的商品"));
  vi.stubGlobal("fetch", fetch);
  render(<AcquisitionPage operationId={item} agentEnabled/>);
  fireEvent.click(await screen.findByText("读取当前结果"));
  fireEvent.click(await screen.findByText("重新读取采集商品"));
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  const retry = await screen.findByText("重新读取采集商品");
  expectProductHidden();
  fireEvent.click(retry);
  await screen.findByText("当前登录重新读取的商品");
  expect(fetch.mock.calls.map(([url, init]) => [init.method, url.split("/").pop()])).toEqual([
    ["GET", "product"], ["GET", key], ["GET", "product"], ["GET", "product"],
  ]);
});
