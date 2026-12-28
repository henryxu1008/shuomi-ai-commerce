import { beforeEach, afterEach, it, expect, vi } from "vitest";
import {
  render,
  screen,
  fireEvent,
  waitFor,
  cleanup,
  act,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ShopDiagnosisFlow } from "./shop-diagnosis-flow";
import type { CatalogEntry } from "@/lib/contracts/agent-configuration";
const id = "11111111-1111-4111-8111-111111111111",
  other = "22222222-2222-4222-8222-222222222222";
const guard = vi.hoisted(() => vi.fn(() => () => {}));
vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => ({
    effectiveMemberId:"member-a", roles:["operator"], registerOrganizationSwitchGuard:guard,
    permissions:["workbench.agent.use","local_agent.write","workbench.cockpit.stores.read","workbench.cockpit.advice.read"],
  }),
}));
const scope = { userId: "actor", organizationId: "org" };
const entry: CatalogEntry = {
  agent: {
    agentId: "shop.operations-diagnosis.agent",
    activation: "ENABLED",
    revision: "1",
    activationEpoch: "1",
    defaultTemplate: null,
    updatedAt: "2026-10-14T00:00:00Z",
  },
  name: "店铺经营诊断",
  description: "",
  definitionVersion: "v1.0.0",
  parameterSchema: "shop-operations-diagnosis-config-v1",
  canConfigure: true,
  canUse: true,
  canReadRuns: false,
  capabilities: [
    {
      id: "text.generate",
      support: "REQUIRED",
      readiness: "AVAILABLE",
      reason: "",
      observedAt: "2026-10-14T00:00:00Z",
    },
    {id: "shop.operations-diagnosis.inspect", support: "REQUIRED", readiness: "AVAILABLE", reason: "", observedAt: "2026-10-14T00:00:00Z"},
  ],
};
let writes: Array<{ path: string; key: string; body: unknown }>;
let preparedDigest: string, inspectedDigest: string;
let currentModeRevision = "0";
let shopAvailable = true;
const pendingKey = "resource.pending:" + JSON.stringify([scope.userId, scope.organizationId, "shop-diagnosis"]);
const preparationKey = "shop.operations-diagnosis.prepared:" + JSON.stringify([scope.userId, scope.organizationId]);
beforeEach(() => {
  localStorage.clear();
  writes = [];
  shopAvailable = true;
  currentModeRevision = "0";
  preparedDigest = inspectedDigest = "c".repeat(64);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url, init) => {
      const path = String(url);
      if (path.includes("/operations-cockpit/capabilities?"))
        return Response.json({
          access: {
            goalsRead: false,
            goalsCreate: false,
            goalsManage: false,
            storesRead: true,
            factsWrite: false,
            alertsRead: false,
            adviceRead: true,
          },
          today: "2026-10-14",
          stores: shopAvailable ? [
            {
              id,
              name: "测试店铺",
              platform: "temu",
              region: "US",
              status: "active",
            },
          ] : [],
        });
      if (path.includes("execution-modes"))
        return Response.json({
          subject: {
            kind: "registered_agent",
            id: "shop.operations-diagnosis.agent",
          },
          definition: {
            id: "shop.operations-diagnosis.agent",
            version: "v1.0.0",
          },
          mode: "read_only",
          revision: currentModeRevision,
          policyVersion: "agent-execution-policy-v1",
          canConfigure: true,
          updatedAt: "2026-10-14T00:00:00Z",
          updatedBy: "",
        });
      if (init?.method === "POST") {
        const body = JSON.parse(init.body),
          key = new Headers(init.headers).get("Idempotency-Key")!;
        writes.push({ path, key, body });
        if (path.endsWith("/prepare"))
          return Response.json({
            contextId: body.contextId,
            requestKey: key,
            inspectionRef: {StoreID: body.storeId, StartDate: body.startDate, EndDate: body.endDate, EvidenceDigest: preparedDigest},
            configurationSnapshotRef: {
              Kind: "agent-configuration-v1",
              ID: id,
              Digest: "a".repeat(64),
            },
            modeSnapshotRef: {
              Kind: "agent-execution-mode-v1",
              ID: other,
              Digest: "b".repeat(64),
            },
            modeRevision: currentModeRevision,
            maximumTokens: 100,
            maximumCostMicros: 10000,
            maximumCallCostMicros: 10000,
            currency: "CNY",
          });
        if (path.endsWith("/inspect"))
          return Response.json({
            ref: {
              StoreID: id,
              StartDate: "2026-10-01",
              EndDate: "2026-10-07",
              EvidenceDigest: inspectedDigest,
            },
            facts: [
              {
                id: "fact:" + "a".repeat(64),
                path: "financial.revenue",
                value: "12345",
              },
              {
                id: "fact:" + "b".repeat(64),
                path: "financial.complete",
                value: "false",
              },
              {
                id: "fact:" + "c".repeat(64),
                path: "observations.orders.state",
                value: "offline_unavailable",
              },
            ],
            missing: ["financial.complete_coverage"],
          });
        throw new Error("analysis response lost");
      }
      return Response.json({ code: "NOT_FOUND" }, { status: 404 });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
function show(value = entry) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const mounted = render(
    <QueryClientProvider client={client}>
      <ShopDiagnosisFlow scope={scope} entry={value} nonce={0} />
    </QueryClientProvider>,
  );
  return {...mounted, refresh: (nonce: number) => mounted.rerender(
    <QueryClientProvider client={client}>
      <ShopDiagnosisFlow scope={scope} entry={value} nonce={nonce} />
    </QueryClientProvider>,
  )};
}
async function choose() {
  await screen.findByRole("option", { name: /测试店铺/ });
  fireEvent.change(screen.getByLabelText("店铺"), { target: { value: id } });
  fireEvent.change(screen.getByLabelText("开始日期"), {
    target: { value: "2026-10-01" },
  });
  fireEvent.change(screen.getByLabelText("结束日期"), {
    target: { value: "2026-10-07" },
  });
}
async function viewFacts() {
  fireEvent.click(screen.getByRole("button", {name: "读取经营事实"}));
  await screen.findByRole("heading", {name: "已保存经营事实"});
}
it("can explicitly abandon an uncertain free diagnosis preparation without starting a run", async () => {
  const baseFetch = fetch;
  let original = "";
  vi.stubGlobal("fetch", vi.fn((url, init) => {
    if (init?.method === "POST" && String(url).endsWith("/prepare")) {
      original = new Headers(init.headers).get("Idempotency-Key")!;
      return Promise.resolve(Response.json({code:"OUTCOME_UNKNOWN"}, {status:502}));
    }
    return baseFetch(url, init);
  }));
  show(); await choose(); await viewFacts();
  await waitFor(() => expect(screen.getByRole("button", {name:"准备分析"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button", {name:"准备分析"}));
  const abandon = await screen.findByRole("button", {name:"放弃本页准备"});
  await waitFor(() => expect(abandon).toBeEnabled());
  fireEvent.click(abandon);
  await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(original));
  expect(screen.queryByRole("button", {name:"核实原请求"})).toBeNull();
  expect(screen.queryByRole("heading", {name:"已保存经营事实"})).toBeNull();
  await choose();
  expect(screen.getByRole("button", {name:"准备分析"})).toBeDisabled();
  expect(writes).toHaveLength(1);
});
it("keeps original saved observation links scoped to the inspected store", async () => {
  show(); await choose(); await viewFacts();
  expect(screen.getByRole("link", {name:"查看保存商品"})).toHaveAttribute("href", `/workbench/store-products?storeId=${id}`);
  expect(screen.getByRole("link", {name:"查看保存订单"})).toHaveAttribute("href", `/workbench/store-orders/records?storeId=${id}`);
});
it("recovers an uncertain diagnosis prepare through its original receipt owner and retains its key while forbidden", async () => {
  const baseFetch = fetch;
  const attempts: Array<{key:string;body:string}> = [];
  vi.stubGlobal("fetch", vi.fn(async (url, init) => {
    if (init?.method === "POST" && String(url).endsWith("/prepare")) {
      attempts.push({key:new Headers(init.headers).get("Idempotency-Key")!,body:String(init.body)});
      if (attempts.length === 1) return Response.json({code:"OUTCOME_UNKNOWN"}, {status:502});
      if (attempts.length === 2) return Response.json({code:"FORBIDDEN"}, {status:403});
    }
    return baseFetch(url, init);
  }));
  show(); await choose(); await viewFacts();
  await waitFor(() => expect(screen.getByRole("button", {name:"准备分析"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button", {name:"准备分析"}));
  await screen.findByRole("button", { name: "重试原准备" });
  cleanup();
  show();
  const retry = await screen.findByRole("button", {name:"重试原准备"});
  await waitFor(() => expect(retry).toBeEnabled());
  expect(screen.queryByRole("button", {name:"核实原请求"})).toBeNull();
  expect(attempts).toHaveLength(1);
  expect(document.body).toHaveTextContent("测试店铺");
  expect(document.body).toHaveTextContent("2026-10-01 至 2026-10-07");
  expect(document.body).toHaveTextContent(JSON.parse(attempts[0].body).goalSummary);
  fireEvent.click(retry);
  await waitFor(() => expect(attempts).toHaveLength(2));
  expect(attempts[1]).toEqual(attempts[0]);
  await waitFor(() => expect(retry).toBeEnabled());
  fireEvent.click(retry);
  await screen.findByRole("heading", {name:"确认本次分析"});
  expect(attempts[2]).toEqual(attempts[0]);
  expect(writes.every(write => !write.path.endsWith("/runs"))).toBe(true);
});
it.each(["REVISION_MISMATCH", "CONFIGURATION_CHANGED"])("refetches the current diagnosis mode after known %s without automatically retrying analysis", async code => {
  const baseFetch = fetch;
  let reject = true;
  vi.stubGlobal("fetch", vi.fn((url, init) => {
    if (init?.method === "POST" && String(url).endsWith("/prepare") && reject) {
      reject = false;
      currentModeRevision = "1";
      return Promise.resolve(Response.json({code}, {status: 409}));
    }
    return baseFetch(url, init);
  }));
  show(); await choose(); await viewFacts();
  await waitFor(() => expect(screen.getByRole("button", {name: "准备分析"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button", {name: "准备分析"}));
  await screen.findByRole("alert");
  await waitFor(() => expect(vi.mocked(fetch).mock.calls.filter(([url]) => String(url).includes("execution-modes"))).toHaveLength(2));
  expect(writes).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", {name: "准备分析"}));
  await screen.findByRole("heading", {name: "确认本次分析"});
  expect((writes[1].body as {expectedModeRevision:string}).expectedModeRevision).toBe("1");
  expect(writes.every(write => !write.path.endsWith("/runs"))).toBe(true);
});
it("requires an explicit diagnosis goal before preparing a paid analysis",async()=>{show();await choose();await viewFacts();await waitFor(()=>expect(screen.getByRole("button",{name:"准备分析"})).toBeEnabled());fireEvent.change(screen.getByLabelText("本次诊断目标"),{target:{value:""}});expect(screen.getByRole("button",{name:"准备分析"})).toBeDisabled();expect(writes).toHaveLength(1);expect(writes[0].path).toMatch(/inspect$/)});
it("checks the original UTF-8 goal limit and sends a trimmed diagnosis goal", async () => {
  show(); await choose(); await viewFacts();
  await waitFor(()=>expect(screen.getByRole("button",{name:"准备分析"})).toBeEnabled());
  for (const value of ["x".repeat(513),"中".repeat(171)]) {
    fireEvent.change(screen.getByLabelText("本次诊断目标"),{target:{value}});
    expect(screen.getByRole("button",{name:"准备分析"})).toBeDisabled();
  }
  fireEvent.change(screen.getByLabelText("本次诊断目标"),{target:{value:"  核对已录入经营事实  "}});
  fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
  await screen.findByRole("heading",{name:"确认本次分析"});
  expect((writes[1].body as {goalSummary:string}).goalSummary).toBe("核对已录入经营事实");
});
it("does not offer fact inspection without Agent-use authorization", async () => {
  show({...entry,capabilities:entry.capabilities.map(c => c.id === "shop.operations-diagnosis.inspect" ? {...c,readiness:"REQUIRES_AUTHORIZATION"} : c)});
  await choose(); await act(async()=>{await new Promise(resolve=>setTimeout(resolve,50))});
  expect(screen.getByRole("button",{name:"读取经营事实"})).toBeDisabled();
  fireEvent.click(screen.getByRole("button",{name:"读取经营事实"}));
  expect(writes).toHaveLength(0);
});
it("allows factual comparison without model configuration and never starts analysis automatically", async () => {
  show({
    ...entry,
    capabilities: entry.capabilities.map(c => c.id === "text.generate" ? {...c,readiness:"NEEDS_CONFIGURATION"} : c),
  });
  await choose();
  fireEvent.click(screen.getByRole("button", { name: "读取经营事实" }));
  await screen.findByRole("heading", { name: "已保存经营事实" });
  expect(screen.getByText("¥123.45")).toBeInTheDocument();
  expect(screen.getByText(/人工财务数据不足/)).toBeInTheDocument();
  expect(screen.getByText(/暂不支持离线读取/)).toBeInTheDocument();
  expect(writes).toHaveLength(1);
  expect(writes[0].path).toMatch(/inspect$/);
  expect(screen.getByRole("button", { name: "准备分析" })).toBeDisabled();
});
async function loseStart() {
  show();
  await choose();
  await viewFacts();
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "准备分析" })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: "准备分析" }));
  await screen.findByRole("heading", { name: "确认本次分析" });
  expect(screen.getByText(/周期 2026-10-01 至 2026-10-07/)).toBeVisible();
  expect(screen.queryByText(/单次调用最多|本次总预算最多/)).toBeNull();
  expect(writes).toHaveLength(2);
  expect((writes[1].body as { requestKey: string }).requestKey).toBe(
    writes[1].key,
  );
  const start = screen.getByRole("button", { name: "确认生成建议" });
  await waitFor(() => expect(start).toBeEnabled());
  const originalFetch=fetch;
  let release!:()=>void;
  const held=new Promise<void>(resolve=>{release=resolve});
  vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
    if(init?.method==="POST"&&String(url).endsWith("/runs"))await held;
    return originalFetch(url,init);
  }));
  fireEvent.click(start);
  try{
    await screen.findByText("正在处理原请求…");
    expect(screen.queryByText(/单次调用最多|本次总预算最多|可能产生费用/)).toBeNull();
  }finally{release()}
  await screen.findByRole("button", { name: "核实原请求" });
  await waitFor(()=>expect(writes).toHaveLength(3));
  expect(writes[2].key).toBe(writes[1].key);
  cleanup();
}

it("withholds a saved diagnosis goal while the pending start is being authorized", async () => {
  await loseStart();
  const preparation = localStorage.getItem(preparationKey);
  const pending = localStorage.getItem(pendingKey);
  const goal = JSON.parse(preparation!).input.goalSummary;
  const base = fetch, delayed = Promise.withResolvers<Response>();
  vi.stubGlobal("fetch",vi.fn((url,init)=>String(url).includes("/runs/") ? delayed.promise : base(url,init)));
  show();
  await waitFor(()=>expect(vi.mocked(fetch).mock.calls.some(([url])=>String(url).includes("/runs/"))).toBe(true));
  await screen.findByRole("button",{name:"核实原请求"});
  expect(document.body).not.toHaveTextContent(goal);
  await act(async()=>delayed.resolve(Response.json({code:"PERMISSION_DENIED"},{status:403})));
  await waitFor(()=>expect(screen.getByRole("button",{name:/重试原/})).toBeDisabled());
  expect(document.body).not.toHaveTextContent(goal);
  expect(localStorage.getItem(pendingKey)).toBe(pending);
  expect(writes).toHaveLength(3);
});

it("rechecks the exact shop, period, facts and budget after reopening before retrying a lost paid start", async () => {
  await loseStart();
  show();
  const verify = await screen.findByRole("button", { name: "核实原请求" });
  fireEvent.click(verify);
  await waitFor(() => expect(verify).toBeEnabled());
  const retry = screen.getByRole("button", { name: /重试原/ });
  expect(retry).toBeDisabled();
  expect(writes).toHaveLength(3);
  expect(document.body).toHaveTextContent("测试店铺");
  expect(document.body).toHaveTextContent("2026-10-01 至 2026-10-07");
  expect(document.body).toHaveTextContent("本次总预算最多 0.010000 CNY");
  expect(document.body).toHaveTextContent("可能产生费用");
  const {contextId, storeId, startDate, endDate, goalSummary} = JSON.parse(localStorage.getItem(preparationKey)!).input;
  expect(document.body).toHaveTextContent(goalSummary);
  inspectedDigest = "d".repeat(64);
  const inspect = screen.getByRole("button", { name: "核对确认依据" });
  fireEvent.click(inspect);
  await waitFor(() => expect(inspect).toBeEnabled());
  expect(writes[3].body).toEqual({contextId, storeId, startDate, endDate});
  expect(retry).toBeDisabled();
  inspectedDigest = preparedDigest;
  fireEvent.click(inspect);
  await waitFor(() => expect(retry).toBeEnabled());
  expect(writes[4].body).toEqual(writes[3].body);
  fireEvent.click(retry);
  await waitFor(() => expect(writes).toHaveLength(6));
  expect(writes[5]).toEqual(writes[2]);
});

it("retries a lost resume only against the same resumable run, goal and revision", async () => {
  const base = fetch;
  const configurationSnapshotRef = {Kind:"agent-configuration-v1",ID:id,Digest:"a".repeat(64)};
  const goalSummary = "核实原店铺经营成本";
  const interrupted = {
    runId:id, contextId:id, requestKey:other, phase:"interrupted", canResume:true, revision:"1",
    configurationSnapshotRef, modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:other,Digest:"b".repeat(64)},
    executionMode:"read_only", modeRevision:"0", goalSummary, validated:false, unresolved:[],
    tokens:10, costMicros:10, currency:"CNY", usageStatus:"observed",
    inspection:{ref:{StoreID:id, StartDate:"2026-10-01", EndDate:"2026-10-07", EvidenceDigest:inspectedDigest}, facts:[], missing:[]},
  };
  const body = {configurationSnapshotRef, revision:"1", feedback:goalSummary};
  localStorage.setItem(pendingKey, JSON.stringify({kind:"resume", contextId:id, key:other, body}));
  let result: Omit<typeof interrupted, "inspection"> & {inspection?: typeof interrupted.inspection} = {...interrupted};
  vi.stubGlobal("fetch", vi.fn((url, init) => init?.method === "GET" && String(url).includes("/runs/") ?
    Promise.resolve(Response.json(result)) : base(url, init)));
  show();
  const retry = await screen.findByRole("button", {name:/重试原/});
  await waitFor(() => expect(retry).toBeEnabled());
  expect(document.body).toHaveTextContent("测试店铺");
  expect(document.body).toHaveTextContent("2026-10-01 至 2026-10-07");
  expect(document.body).toHaveTextContent(goalSummary);
  expect(document.body).toHaveTextContent("可能产生费用");
  expect(writes).toHaveLength(0);
  fireEvent.click(retry);
  await waitFor(() => expect(retry).toBeEnabled());
  expect(writes).toEqual([{path:expect.stringContaining("/runs/" + other + "/resume"), key:other, body}]);
  const verify = screen.getByRole("button", {name:"核实原请求"});
  for (const changed of [
    {canResume:false}, {usageStatus:"unknown_reserved"}, {modeRevision:"2"}, {goalSummary:"其他目标"},
    {inspection:undefined},
    {revision:"2", configurationSnapshotRef:{...configurationSnapshotRef, ID:other}},
  ]) {
    result = {...interrupted, ...changed};
    fireEvent.click(verify);
    await waitFor(() => expect(verify).toBeEnabled());
    expect(retry).toBeDisabled();
    expect(localStorage.getItem(pendingKey)).toContain(other);
  }
  result = {...interrupted, revision:"2"};
  fireEvent.click(verify);
  await waitFor(() => expect(localStorage.getItem(pendingKey)).toBeNull());
  expect(writes).toHaveLength(1);
});

it.each(["mode", "shop", "agent", "snapshot", "missing"])("keeps the pending paid diagnosis when %s no longer matches", async reason => {
  await loseStart();
  const original = localStorage.getItem(pendingKey);
  if (reason === "mode") currentModeRevision = "1";
  if (reason === "shop") shopAvailable = false;
  if (reason === "missing") localStorage.removeItem(preparationKey);
  if (reason === "snapshot") {
    const saved = JSON.parse(localStorage.getItem(preparationKey)!);
    saved.prepared.configurationSnapshotRef.Digest = "e".repeat(64);
    localStorage.setItem(preparationKey, JSON.stringify(saved));
  }
  show({...entry, canUse: reason !== "agent"});
  const verify = await screen.findByRole("button", { name: "核实原请求" });
  fireEvent.click(verify);
  await waitFor(() => expect(verify).toBeEnabled());
  const retry = screen.getByRole("button", { name: /重试原/ });
  expect(retry).toBeDisabled();
  fireEvent.click(retry);
  expect(writes).toHaveLength(3);
  expect(localStorage.getItem(pendingKey)).toEqual(original);
  if (reason === "shop" || reason === "snapshot") expect(document.body).not.toHaveTextContent("请根据本店");
});

it("does not use a previous absence after the run lookup loses authorization", async () => {
  await loseStart();
  show();
  const inspect = await screen.findByRole("button", {name:"核对确认依据"});
  await waitFor(() => expect(inspect).toBeEnabled());
  fireEvent.click(inspect);
  const retry = screen.getByRole("button", {name:/重试原/});
  await waitFor(() => expect(retry).toBeEnabled());
  const base = fetch;
  vi.stubGlobal("fetch", vi.fn((url, init) => String(url).includes("/runs/") ?
    Promise.resolve(Response.json({code:"PERMISSION_DENIED"}, {status:403})) : base(url, init)));
  const verify = screen.getByRole("button", {name:"核实原请求"});
  fireEvent.click(verify);
  await waitFor(() => expect(verify).toBeEnabled());
  expect(retry).toBeDisabled();
  expect(writes).toHaveLength(4);
  expect(localStorage.getItem(pendingKey)).toContain(writes[2].key);
});

it("never recreates an original request resolved in another tab before the storage event", async () => {
  await loseStart();
  show();
  const inspect = await screen.findByRole("button", {name:"核对确认依据"});
  await waitFor(() => expect(inspect).toBeEnabled());
  fireEvent.click(inspect);
  const retry = screen.getByRole("button", {name:/重试原/});
  await waitFor(() => expect(retry).toBeEnabled());
  localStorage.removeItem(pendingKey);
  fireEvent.click(retry);
  expect(writes).toHaveLength(4);
  expect(localStorage.getItem(pendingKey)).toBeNull();
});

it.each(["released", "cache", "replaced"])("ignores a late prepare after another tab changed the %s slot", async change => {
  const base = fetch;
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  let next = "";
  vi.stubGlobal("fetch", vi.fn(async (url, init) => {
    const response = await base(url, init);
    if (String(url).endsWith("/prepare")) {
      const prepared = await response.clone().json();
      const input = JSON.parse(String(init?.body));
      next = JSON.stringify({
        input:{...input, requestKey:other, goalSummary:"另一个标签页的诊断"},
        prepared:{...prepared, requestKey:other},
      });
      await held;
    }
    return response;
  }));
  show();
  await choose();
  await viewFacts();
  fireEvent.click(screen.getByRole("button", {name:"准备分析"}));
  await waitFor(() => expect(next).not.toBe(""));
  if (change === "released") localStorage.removeItem(pendingKey);
  if (change !== "released") localStorage.setItem(preparationKey, next);
  if (change === "replaced") {
    const {prepared} = JSON.parse(next);
    localStorage.setItem(pendingKey, JSON.stringify({kind:"start",key:other,contextId:prepared.contextId,
      body:{configurationSnapshotRef:prepared.configurationSnapshotRef}}));
  }
  const before = localStorage.getItem(pendingKey);
  await act(async () => { release(); await held; });
  await waitFor(() => expect(screen.queryByText("正在处理原请求…")).toBeNull());
  expect(localStorage.getItem(preparationKey)).toBe(change === "released" ? null : next);
  expect(localStorage.getItem(pendingKey)).toBe(before);
  expect(writes).toHaveLength(2);
});

it("can discard only an inactive shop preparation without revealing its details", async () => {
  show();
  await choose();
  await viewFacts();
  fireEvent.click(screen.getByRole("button", {name:"准备分析"}));
  await screen.findByRole("heading", {name:"确认本次分析"});
  cleanup();
  shopAvailable = false;
  show();
  const clear = await screen.findByRole("button", {name:"准备另一项诊断"});
  await waitFor(() => expect(clear).toBeEnabled());
  expect(document.body).not.toHaveTextContent("请根据本店");
  fireEvent.click(clear);
  expect(localStorage.getItem(preparationKey)).toBeNull();
  expect(writes).toHaveLength(2);
});

it("requires viewed facts before preparing an analysis", async () => {
  show();
  await choose();
  expect(screen.getByRole("button", {name: "准备分析"})).toBeDisabled();
  expect(writes).toHaveLength(0);
});

it("resumes historical analysis with its stored goal after reload", async () => {
  const baseFetch = fetch;
  vi.stubGlobal("fetch", vi.fn((url, init) => {
    const path = String(url);
    if(path.includes("/recent-runs")) return Promise.resolve(Response.json({items:[{runId:id,operationId:id,requestKey:other,contextKind:"shop-operations-diagnosis-v1",productKey:"",targetPlatform:"business",phase:"interrupted",revision:"1",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""}));
    if(init?.method === "GET" && path.endsWith(`/contexts/${id}/runs/${other}`)) return Promise.resolve(Response.json({runId:id,contextId:id,requestKey:other,phase:"interrupted",canResume:true,revision:"1",configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:id,Digest:"a".repeat(64)},modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:other,Digest:"b".repeat(64)},executionMode:"read_only",modeRevision:"0",goalSummary:"保留的自定义诊断目标",validated:false,unresolved:[],tokens:0,costMicros:0,currency:"CNY",usageStatus:"observed"}));
    return baseFetch(url,init);
  }));
  show({...entry,canReadRuns:true});
  fireEvent.click(await screen.findByRole("button",{name:new RegExp(`interrupted.*${id}`)}));
  fireEvent.click(await screen.findByRole("button",{name:"按原请求继续分析"}));
  await waitFor(()=>expect(writes).toHaveLength(1));
  expect((writes[0].body as {feedback:string}).feedback).toBe("保留的自定义诊断目标");
  expect(writes[0].key).toBe(other);
});

it("blocks a new paid start when prepared facts changed after viewing", async () => {
  show(); await choose(); await viewFacts();
  preparedDigest = "d".repeat(64);
  fireEvent.click(screen.getByRole("button", {name: "准备分析"}));
  await screen.findByRole("heading", {name: "确认本次分析"});
  expect(screen.getByRole("button", {name: "确认生成建议"})).toBeDisabled();
  fireEvent.click(screen.getByRole("button", {name: "确认生成建议"}));
  expect(writes).toHaveLength(2);
  inspectedDigest = preparedDigest;
  fireEvent.click(screen.getByRole("button", {name: "核对确认依据"}));
  await waitFor(() => expect(screen.getByRole("button", {name: "确认生成建议"})).toBeEnabled());
  expect((writes[2].body as {contextId: string}).contextId).toBe((writes[1].body as {contextId: string}).contextId);
  expect(writes.every(w => !w.path.endsWith("/runs"))).toBe(true);
});

it("requires a new preparation when the current mode no longer matches the frozen one", async () => {
  const mounted = show(); await choose(); await viewFacts();
  fireEvent.click(screen.getByRole("button", {name: "准备分析"}));
  await waitFor(() => expect(screen.getByRole("button", {name: "确认生成建议"})).toBeEnabled());
  const key = writes[1].key;
  currentModeRevision = "1"; mounted.refresh(1);
  await screen.findByText(/权限模式已变化或待核对/);
  expect(screen.getByRole("button", {name: "确认生成建议"})).toBeDisabled();
  expect(writes).toHaveLength(2);
  expect(JSON.stringify(localStorage)).toContain(key);
});

it("reloads preparation without inventing facts and rereads the original context", async () => {
  show(); await choose(); await viewFacts();
  fireEvent.click(screen.getByRole("button", {name: "准备分析"}));
  await screen.findByRole("heading", {name: "确认本次分析"});
  cleanup(); show();
  await screen.findByRole("heading", {name: "确认本次分析"});
  expect(screen.getByRole("button", {name: "确认生成建议"})).toBeDisabled();
  fireEvent.click(screen.getByRole("button", {name: "核对确认依据"}));
  await waitFor(() => expect(screen.getByRole("button", {name: "确认生成建议"})).toBeEnabled());
  expect(writes).toHaveLength(3);
  expect((writes[2].body as {contextId: string}).contextId).toBe((writes[1].body as {contextId: string}).contextId);
});

it("switches from viewed history to the newly prepared exact comparison", async () => {
  const oldContext = "33333333-3333-4333-8333-333333333333";
  const baseFetch = fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn((url, init) => {
      const path = String(url);
      if (path.includes("/recent-runs"))
        return Promise.resolve(
          Response.json({
            items: [
              {
                runId: id,
                operationId: oldContext,
                requestKey: other,
                contextKind: "shop-operations-diagnosis-v1", productKey: "",
                targetPlatform: "business",
                phase: "stopped",
                revision: "1",
                startedAt: "2026-10-14T00:00:00Z",
              },
            ],
            nextCursor: "",
          }),
        );
      if (path.endsWith("/contexts/" + oldContext + "/runs/" + other))
        return Promise.resolve(
          Response.json({
            runId: id,
            contextId: oldContext,
            requestKey: other,
            phase: "stopped",
            revision: "1",
            configurationSnapshotRef: {
              Kind: "agent-configuration-v1",
              ID: id,
              Digest: "a".repeat(64),
            },
            modeSnapshotRef: {
              Kind: "agent-execution-mode-v1",
              ID: other,
              Digest: "b".repeat(64),
            },
            executionMode: "read_only",
            modeRevision: "0",
            goalSummary: "旧比较目标",
            validated: false,
            unresolved: [],
            tokens: 0,
            costMicros: 0,
            currency: "CNY",
            usageStatus: "observed",
          }),
        );
      return baseFetch(url, init);
    }),
  );
  show({ ...entry, canReadRuns: true });
  await choose(); await viewFacts();
  fireEvent.click(await screen.findByRole("button", { name: /stopped/ }));
  await screen.findByText(/旧比较目标/);
  expect(screen.queryByRole("heading", {name: "已保存经营事实"})).toBeNull();
  await choose();
  await viewFacts();
  fireEvent.click(screen.getByRole("button", { name: "准备分析" }));
  await screen.findByRole("heading", { name: "确认本次分析" });
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "确认生成建议" })).toBeEnabled(),
  );
  expect(screen.queryByText(/旧比较目标/)).toBeNull();
  expect(writes).toHaveLength(3);
  expect(writes[2].path).toMatch(/prepare$/);
  const key = writes[2].key;
  fireEvent.click(screen.getByRole("button", {name:/stopped/}));
  await screen.findByText(/旧比较目标/);
  fireEvent.click(await screen.findByRole("button", {name:"返回待确认的诊断"}));
  await waitFor(()=>expect(screen.queryByText(/旧比较目标/)).toBeNull());
  const reread = screen.queryByRole("button", {name:"核对确认依据"});
  if(reread) fireEvent.click(reread);
  await waitFor(()=>expect(screen.getByRole("button", {name:"确认生成建议"})).toBeEnabled());
  expect(writes.every(w=>!w.path.endsWith("/runs"))).toBe(true);
  fireEvent.click(screen.getByRole("button", {name:"确认生成建议"}));
  await screen.findByRole("button", {name:"核实原请求"});
  expect(writes[writes.length-1].key).toBe(key);
});

it("keeps an outstanding historical run from starting a new paid diagnosis", async () => {
  const oldContext = "33333333-3333-4333-8333-333333333333";
  const baseFetch = fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn((url, init) => {
      const path = String(url);
      if (path.includes("/recent-runs"))
        return Promise.resolve(
          Response.json({
            items: [
              {
                runId: id,
                operationId: oldContext,
                requestKey: other,
                contextKind: "shop-operations-diagnosis-v1", productKey: "",
                targetPlatform: "business",
                phase: "running",
                revision: "1",
                startedAt: "2026-10-14T00:00:00Z",
              },
            ],
            nextCursor: "",
          }),
        );
      if (path.endsWith("/contexts/" + oldContext + "/runs/" + other))
        return Promise.resolve(
          Response.json({
            runId: id,
            contextId: oldContext,
            requestKey: other,
            phase: "running",
            revision: "1",
            configurationSnapshotRef: {
              Kind: "agent-configuration-v1",
              ID: id,
              Digest: "a".repeat(64),
            },
            modeSnapshotRef: {
              Kind: "agent-execution-mode-v1",
              ID: other,
              Digest: "b".repeat(64),
            },
            executionMode: "read_only",
            modeRevision: "0",
            goalSummary: "旧比较目标",
            validated: false,
            unresolved: [],
            tokens: 0,
            costMicros: 0,
            currency: "CNY",
            usageStatus: "unknown_reserved",
          }),
        );
      return baseFetch(url, init);
    }),
  );
  show({ ...entry, canReadRuns: true });
  fireEvent.click(await screen.findByRole("button", { name: /running/ }));
  await screen.findByText(/旧比较目标/);
  await choose();
  expect(screen.getByRole("button", {name:"准备分析"})).toBeDisabled();
  expect(writes).toHaveLength(0);
});

it("does not discard a diagnosis with unresolved usage when viewing another store history result",async()=>{
 const base=fetch, past="33333333-3333-4333-8333-333333333333";
 const history={runId:id,contextId:past,requestKey:other,phase:"stopped",revision:"4",
   configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:other,Digest:"c".repeat(64)},
   modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:other,Digest:"b".repeat(64)},
   executionMode:"read_only",modeRevision:"0",goalSummary:"此前的诊断",validated:false,unresolved:[],
   tokens:60,costMicros:30,currency:"CNY",usageStatus:"observed"};
 let starts=0;
 vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
   const path=String(url);
   if(path.includes("/recent-runs"))return Response.json({items:[{
     runId:id,operationId:past,requestKey:other,contextKind:"shop-operations-diagnosis-v1",productKey:"",
     targetPlatform:"business",phase:"stopped",revision:"4",startedAt:"2026-10-14T00:00:00Z"
   }],nextCursor:""});
   if(path.endsWith("/contexts/"+past+"/runs/"+other))return Response.json(history);
   if(path.endsWith("/runs")&&init?.method==="POST"){
     starts++;
     const input=writes[1].body as {contextId:string;goalSummary:string};
     return Response.json({...history,runId:"44444444-4444-4444-8444-444444444444",requestKey:writes[1].key,
       contextId:input.contextId,goalSummary:input.goalSummary,usageStatus:"unknown_reserved",stopReason:"model_outcome_unknown",
       configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:id,Digest:"a".repeat(64)}});
   }
   return base(url,init);
 }));
 show({...entry,canReadRuns:true});
 await choose();
 await viewFacts();
 fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
 const start=()=>screen.getByRole("button",{name:"确认生成建议"});
 const clear=()=>screen.getByRole("button",{name:"准备另一项诊断"});
 await waitFor(()=>expect(start()).toBeEnabled());
 fireEvent.click(start());
 await screen.findByText(/原操作结果或费用待核实/);
 expect(screen.queryByText(/已观察 60 tokens/)).not.toBeInTheDocument();
 expect(clear()).toBeDisabled();
 fireEvent.click(screen.getByRole("button",{name:/stopped/}));
 await screen.findByText(/此前的诊断/);
 expect(screen.queryByText(/已观察 60 tokens|费用估算 0.000030 CNY/)).toBeNull();
 expect(clear()).toBeDisabled();
 expect(start()).toBeDisabled();
 expect(JSON.stringify(localStorage)).toContain(writes[1].key);
 expect(starts).toBe(1);
});

it("rechecks the original diagnosis on a failed lookup before allowing an unstarted preparation to be cleared",async()=>{
 const original=fetch;
 let failed=true;
 vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
   if(String(url).includes("/runs/")&&failed)return Response.json({code:"PERMISSION_DENIED"},{status:403});
   return original(url,init);
 }));
 show();
 await choose();
 await viewFacts();
 fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
 await screen.findByRole("alert");
 const start=screen.getByRole("button",{name:"确认生成建议"});
 const clear=screen.getByRole("button",{name:"准备另一项诊断"});
 expect(start).toBeDisabled();
 expect(clear).toBeDisabled();
 failed=false;
 fireEvent.click(screen.getByRole("button",{name:"核实本次诊断"}));
 await waitFor(()=>expect(start).toBeEnabled());
 expect(clear).toBeEnabled();
 fireEvent.click(clear);
 expect(JSON.stringify(localStorage)).not.toContain(writes[1].key);
 expect(writes).toHaveLength(2);
});

it("selects store 501 on page six and retains only the authorized selection when paging back", async () => {
  const original = fetch;
  const requests: string[] = [];
  vi.stubGlobal("fetch",vi.fn(async (url, init) => {
    const path = String(url);
    if (!path.includes("/operations-cockpit/capabilities")) return original(url, init);
    requests.push(path);
    const page = Number(new URL(path,"https://app.test").searchParams.get("storePage"));
    const result = await (await original("/operations-cockpit/capabilities?storePage=6")).json();
    if (!page || page === 6) return Response.json(result);
    return Response.json({...result,nextStorePage:page+1, stores:Array.from({length:100},(_,i)=>({
      ...result.stores[0], id:"88888888-8888-4888-8888-"+String(page*100+i).padStart(12,"0"), name:"其他店 "+i,
    }))});
  }));
  show();
  for(let page=1;page<=5;page++){
    const next = await screen.findByRole("button",{name:"下一页店铺"});
    await waitFor(()=>expect(next).toBeEnabled());
    fireEvent.click(next);
  }
  await screen.findByRole("option",{name:/测试店铺/});
  fireEvent.change(screen.getByLabelText("店铺"),{target:{value:id}});
  fireEvent.click(screen.getByRole("button",{name:"上一页店铺"}));
  await waitFor(()=>expect(requests.at(-1)).toContain("capabilities?storeId="+id));
  await waitFor(()=>expect(screen.getByLabelText("店铺")).toHaveValue(id));
  expect(requests.some(path=>path.endsWith("capabilities"))).toBe(false);
  expect(writes).toHaveLength(0);
});

it.each(["denied","disabled"])("hides the original completed advice and facts when off-page access is %s",async reason=>{
 const base=fetch;
 const fact={id:"fact:"+"d".repeat(64),path:"financial.revenue",value:"12345"};
 const past = {
   runId:id,contextId:id,requestKey:other,phase:"human_review_required",revision:"2",
   configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:id,Digest:"a".repeat(64)},
   modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:other,Digest:"b".repeat(64)},
   executionMode:"read_only",modeRevision:"0",goalSummary:"原店铺的诊断目标",validated:true,unresolved:[],
   tokens:10,costMicros:10,currency:"CNY",usageStatus:"observed",
   inspection:{ref:{StoreID:id, StartDate:"2026-10-01", EndDate:"2026-10-07",EvidenceDigest:inspectedDigest},facts:[fact],missing:[]},
   proposal:{overview:"原店铺建议",recommendations:[{advice:"核对原店铺收入",evidenceIds:[fact.id]}]},
 };
 vi.stubGlobal("fetch",vi.fn(async (url,init)=>{
   const path=String(url);
   if(path.includes("/recent-runs"))return Response.json({items:[{runId:id,operationId:id,requestKey:other,
     contextKind:"shop-operations-diagnosis-v1",productKey:"",targetPlatform:"business",phase:past.phase,revision:"2",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""});
   if(path.endsWith("/contexts/"+id+"/runs/"+other))return Response.json(past);
   if(!path.includes("capabilities?"))return base(url,init);
   const caps=await (await base(url,init)).json();
   if(path.endsWith("storePage=1"))return Response.json({...caps,nextStorePage:2});
   if(path.endsWith("storePage=2"))return Response.json({...caps,stores:[{...caps.stores[0],id:other}]});
   return reason==="denied"?Response.json({code:"FORBIDDEN"},{status:403}):Response.json({...caps,stores:[{...caps.stores[0],status:"disabled"}]});
 }));
 show({...entry,canReadRuns:true});
 fireEvent.click(await screen.findByRole("button",{name:new RegExp(id)}));
 await screen.findByText("核对原店铺收入");
 fireEvent.click(screen.getByRole("button",{name:"下一页店铺"}));
 await waitFor(()=>expect(vi.mocked(fetch).mock.calls.some(([url])=>String(url).endsWith("capabilities?storeId="+id))).toBe(true));
 await waitFor(()=>expect(screen.queryByText("核对原店铺收入")).not.toBeInTheDocument());
 expect(screen.queryByText(/原店铺的诊断目标|原店铺建议/)).not.toBeInTheDocument();
 expect(screen.queryByRole("link",{name:"查看保存商品"})).not.toBeInTheDocument();
 expect(writes).toHaveLength(0);
});
