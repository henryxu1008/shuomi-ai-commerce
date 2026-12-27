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
import { ResearchComparison } from "../project-center/research-comparison";
import { ProductSelectionFlow, SavedProductComparison } from "./product-selection-flow";
import type { CatalogEntry } from "@/lib/contracts/agent-configuration";
const id = "11111111-1111-4111-8111-111111111111",
  other = "22222222-2222-4222-8222-222222222222";
const guard = vi.hoisted(() => vi.fn(() => () => {}));
vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => ({
    effectiveMemberId:"member-a", roles:["operator"], registerOrganizationSwitchGuard:guard,
    permissions:["workbench.agent.use","local_agent.write","workbench.collection.read"],
  }),
}));
vi.mock("../pod/collection-picker", () => ({
  CollectionPicker: ({ onSelect, isEligible }: { onSelect: (i: unknown) => void; isEligible?: (i: unknown) => boolean }) => (
    <>
      <button
        onClick={() =>
          onSelect({
            id,
            revision: 1,
            title: "商品A",
            source: {
              productKey: "a",
              publicationId: "source-a",
              version: "1",
            },
          })
        }
      >
        选择商品A
      </button>
      <button
        onClick={() =>
          onSelect({
            id: other,
            revision: 1,
            title: "商品B",
            source: {
              productKey: "b",
              publicationId: "source-b",
              version: "1",
            },
          })
        }
      >
        选择商品B
      </button>
      {isEligible?.({source:{kind:"shein_us_data"}})!==false?<button>选择 SHEIN 资料</button>:null}
    </>
  ),
}));
const scope = { userId: "actor", organizationId: "org" };
const entry: CatalogEntry = {
  agent: {
    agentId: "product.selection.agent",
    activation: "ENABLED",
    revision: "1",
    activationEpoch: "1",
    defaultTemplate: null,
    updatedAt: "2026-10-14T00:00:00Z",
  },
  name: "选品对比",
  description: "",
  definitionVersion: "v1.0.0",
  parameterSchema: "product-selection-config-v1",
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
    {id: "product.selection.inspect", support: "REQUIRED", readiness: "AVAILABLE", reason: "", observedAt: "2026-10-14T00:00:00Z"},
  ],
};
let writes: Array<{ path: string; key: string; body: unknown }>;
let currentModeRevision="0";
const pendingKey = "resource.pending:" + JSON.stringify([scope.userId, scope.organizationId, "product-selection"]);
beforeEach(() => {
  localStorage.clear();
  writes = [];
  let lastReceipt:Response|undefined;
  currentModeRevision="0";
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url, init) => {
      const path = String(url);
      if(path.includes("/preparations/") && lastReceipt)return lastReceipt.clone();
      if (path.includes("execution-modes"))
        return Response.json({
          subject: { kind: "registered_agent", id: "product.selection.agent" },
          definition: { id: "product.selection.agent", version: "v1.0.0" },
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
        if (path.endsWith("/prepare")){
          lastReceipt=Response.json({
            contextId: body.contextId,
            requestKey: key,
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
            input: body, billingMode:"platform_points", maximumTokens: 100,
            maximumCostMicros: 10000,
            maximumCallCostMicros: 10000,
            currency: "CNY",
          });
          return lastReceipt.clone();
        }
        if (path.endsWith("/inspect"))
          return Response.json({
            products: [
              {
                ref: {
                  ItemID: id,
                  ItemRevision: "1",
                  ProductKey: "a",
                  CatalogVersion: "1",
                  PublicationID: "source-a",
                },
                sourceKind: "own",
                facts: [
                  {
                    id: "fact:" + "a".repeat(64),
                    path: "title",
                    value: "商品A",
                  },
                  { id: "fact:"+"c".repeat(64), path:"variants.0.price", value:{amount:12.5,currency:"USD"} },
                  { id: "fact:"+"d".repeat(64), path:"variants.0.attributes", value:[["Color","Ink"]] },
                  { id: "fact:"+"e".repeat(64), path:"specifications", value:{weight:{value:0.23,unit:"kg"},package:{quantity:2}} },
                  { id: "fact:"+"f".repeat(64), path:"review", value:{needs_review:true,reasons:["需核实尺寸"]} },
                ],
                missing: ["sales", "landed_cost"],
              },
              {
                ref: {
                  ItemID: other,
                  ItemRevision: "1",
                  ProductKey: "b",
                  CatalogVersion: "1",
                  PublicationID: "source-b",
                },
                sourceKind: "own",
                facts: [
                  {
                    id: "fact:" + "b".repeat(64),
                    path: "title",
                    value: "商品B",
                  },
                ],
                missing: ["sales", "landed_cost"],
              },
            ],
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
  const mounted=render(
    <QueryClientProvider client={client}>
      <ProductSelectionFlow scope={scope} entry={value} nonce={0} />
    </QueryClientProvider>,
  );
  return {...mounted,refresh:(nonce:number)=>mounted.rerender(<QueryClientProvider client={client}><ProductSelectionFlow scope={scope} entry={value} nonce={nonce}/></QueryClientProvider>)};
}
it("excludes research-only SHEIN cards from standalone comparison", async () => {
  show();
  expect(await screen.findByRole("button", {name:"选择商品A"})).toBeEnabled();
  expect(screen.getByRole("button", {name:"选择商品B"})).toBeEnabled();
  expect(screen.queryByRole("button", {name:"选择 SHEIN 资料"})).not.toBeInTheDocument();
});
it("does not offer fact inspection when Agent-use authorization is missing", async () => {
  show({...entry, capabilities: entry.capabilities.map(c => c.id === "product.selection.inspect" ? {...c,readiness:"REQUIRES_AUTHORIZATION"} : c)});
  choose(); await act(async()=>{await new Promise(resolve=>setTimeout(resolve,50))});
  expect(screen.getByRole("button",{name:"读取事实对比"})).toBeDisabled();
  fireEvent.click(screen.getByRole("button",{name:"读取事实对比"}));
  expect(writes).toHaveLength(0);
});
function choose() {
  fireEvent.click(screen.getByText("选择商品A"));
  fireEvent.click(screen.getByText("选择商品B"));
}
it("can explicitly abandon only an uncertain free preparation and choose new facts", async () => {
  const baseFetch = fetch;
  let original = "";
  vi.stubGlobal("fetch", vi.fn((url, init) => {
    if (init?.method === "POST" && String(url).endsWith("/prepare")) {
      original = new Headers(init.headers).get("Idempotency-Key")!;
      return Promise.resolve(Response.json({code:"OUTCOME_UNKNOWN"}, {status:502}));
    }
    return baseFetch(url, init);
  }));
  show(); choose(); await viewFacts();
  await waitFor(() => expect(screen.getByRole("button", {name:"准备分析"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button", {name:"准备分析"}));
  fireEvent.click(await screen.findByRole("button", {name:"放弃本页准备"}));
  await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(original));
  expect(screen.queryByRole("button", {name:"核实原请求"})).toBeNull();
  expect(screen.queryByRole("heading", {name:"已保存原始事实"})).toBeNull();
  choose();
  expect(screen.getByRole("button", {name:"准备分析"})).toBeDisabled();
  expect(writes).toHaveLength(1);
});
it("reopens with GET only, keeps forbidden receipts and recovers the frozen owned preparation", async () => {
 const original=fetch;
 let attempts=0,reads=0,allowed=false,receipt:Record<string,unknown>={};
 vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
 if(init?.method==="POST"&&String(url).endsWith("/prepare")){
 attempts++;
 receipt=await (await original(url,init)).json();
 for(const key of ["maximumCostMicros","maximumCallCostMicros","currency"])delete receipt[key];
 receipt.billingMode="usage_only";
 return Response.json({code:"OUTCOME_UNKNOWN"},{status:502});
 }
 if(String(url).includes("/preparations/")){
 reads++;
 expect(init?.method??"GET").toBe("GET");
 expect(String(url)).toContain("/contexts/"+receipt.contextId+"/preparations/"+receipt.requestKey);
 return allowed?Response.json(receipt):Response.json({code:"PERMISSION_DENIED"},{status:403});
 }
 return original(url,init);
 }));
 const first=show();choose();await viewFacts();
 fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
 await screen.findByRole("button",{name:"核实原请求"});
 first.unmount();
 const before=reads;
 show();
 await waitFor(()=>expect(reads).toBeGreaterThan(before));
 allowed=true;
 fireEvent.click(await screen.findByRole("button",{name:"核实原请求"}));
 await screen.findByRole("heading",{name:"确认本次分析"});
 expect(screen.getByText(/候选 2 个/)).toBeVisible();
 expect(screen.queryByText(/不消耗硕米 AI 点数|处理上限.*tokens|费用估算上限/)).toBeNull();
 expect(screen.queryByText(/费用估算上限/)).toBeNull();
 expect(attempts).toBe(1);
 expect(writes.every(write=>!write.path.endsWith("/runs"))).toBe(true);
});
it.each(["REVISION_MISMATCH", "CONFIGURATION_CHANGED"])("refetches the current mode after known %s without automatically retrying analysis", async code => {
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
  show(); choose(); await viewFacts();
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
async function viewFacts(){fireEvent.click(screen.getByRole("button",{name:"读取事实对比"}));await screen.findByRole("heading",{name:"已保存原始事实"})}
it("requires a current candidate fact read before preparing analysis",async()=>{show();choose();await act(async()=>{await new Promise(resolve=>setTimeout(resolve,50))});expect(screen.getByRole("button",{name:"准备分析"})).toBeDisabled();expect(writes).toHaveLength(0);await viewFacts();expect(screen.getByRole("button",{name:"准备分析"})).toBeEnabled()});
it("requires an explicit comparison goal before preparing a paid analysis",async()=>{show();choose();await viewFacts();await waitFor(()=>expect(screen.getByRole("button",{name:"准备分析"})).toBeEnabled());fireEvent.change(screen.getByLabelText("本次比较目标"),{target:{value:""}});expect(screen.getByRole("button",{name:"准备分析"})).toBeDisabled();expect(writes).toHaveLength(1)});
it("checks the original UTF-8 goal limit and sends a trimmed goal", async () => {
  show(); choose(); await viewFacts();
  await waitFor(()=>expect(screen.getByRole("button",{name:"准备分析"})).toBeEnabled());
  for (const value of ["x".repeat(513), "中".repeat(171)]) {
    fireEvent.change(screen.getByLabelText("本次比较目标"),{target:{value}});
    expect(screen.getByRole("button",{name:"准备分析"})).toBeDisabled();
  }
  fireEvent.change(screen.getByLabelText("本次比较目标"),{target:{value:"  核对真实商品  "}});
  fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
  await screen.findByRole("heading",{name:"确认本次分析"});
  expect((writes[1].body as {goalSummary:string}).goalSummary).toBe("核对真实商品");
});
it("shows an unavailable history as an error instead of an empty result", async () => {
  const baseFetch = fetch;
  vi.stubGlobal("fetch", vi.fn((url, init) => String(url).includes("/recent-runs") ? Promise.resolve(Response.json({code:"DEPENDENCY_UNAVAILABLE"},{status:503})) : baseFetch(url, init)));
  show({...entry,canReadRuns:true});
  await screen.findByRole("alert");
  expect(screen.queryByText("暂无对比历史。")).toBeNull();
  expect(writes).toHaveLength(0);
});
it("allows factual comparison without model configuration and never starts analysis automatically", async () => {
  show({
    ...entry,
    capabilities: entry.capabilities.map(c => c.id === "text.generate" ? {...c, readiness: "NEEDS_CONFIGURATION"} : c),
  });
  choose();
  fireEvent.click(screen.getByRole("button", { name: "读取事实对比" }));
  await screen.findByRole("heading", { name: "已保存原始事实" });
  expect(screen.getAllByText(/完整到岸成本/).length).toBeGreaterThan(0);
  expect(writes).toHaveLength(1);
  expect(writes[0].path).toMatch(/inspect$/);
  expect(screen.getByRole("button", { name: "准备分析" })).toBeDisabled();
});
async function loseSelectionStart() {
  show();
  choose();
  await viewFacts();
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "准备分析" })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: "准备分析" }));
  await screen.findByRole("heading", { name: "确认本次分析" });
  expect(screen.getByText(/候选 2 个/)).toBeVisible();
  expect(screen.queryByText(/单次调用费用估算|本次费用估算上限|参考价版本/)).toBeNull();
  expect(writes).toHaveLength(2);
  expect((writes[1].body as { requestKey: string }).requestKey).toBe(
    writes[1].key,
  );
  await waitFor(()=>expect(screen.getByRole("button", { name: "确认生成建议" })).toBeEnabled());
  const originalFetch=fetch;
  let release!:()=>void;
  const held=new Promise<void>(resolve=>{release=resolve});
  vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
    if(init?.method==="POST"&&String(url).endsWith("/runs"))await held;
    return originalFetch(url,init);
  }));
  fireEvent.click(screen.getByRole("button", { name: "确认生成建议" }));
  try{
    await screen.findByText("正在处理原请求…");
    expect(screen.queryByText(/单次调用费用估算|本次费用估算上限|可能产生费用/)).toBeNull();
  }finally{release()}
  await screen.findByRole("button", { name: "核实原请求" });
  await waitFor(()=>expect(writes).toHaveLength(3));
  expect(writes[2].key).toBe(writes[1].key);
}

it("withholds a saved selection goal while the pending start is being authorized", async () => {
  await loseSelectionStart();
  cleanup();
  const pending = localStorage.getItem(pendingKey);
  const goal = JSON.parse(localStorage.getItem("product.selection.prepared:"+JSON.stringify([scope.userId,scope.organizationId]))!).input.goalSummary;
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

it("prepares an exact original key and retains it through uncertain paid start", async () => {
  await loseSelectionStart();
  fireEvent.click(screen.getByRole("button", { name: "核实原请求" }));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "重试原请求" })).toBeEnabled(),
  );
  expect(writes).toHaveLength(3);
  fireEvent.click(screen.getByRole("button", { name: "重试原请求" }));
  await waitFor(() => expect(writes).toHaveLength(4));
  expect(writes[3].key).toBe(writes[1].key);
});

it.each(["original", "changedMode"])("rechecks a lost paid selection after reopening with %s", async scenario => {
  await loseSelectionStart();
  cleanup();
  if (scenario === "changedMode") currentModeRevision = "1";
  show();
  const verify = await screen.findByRole("button", {name:"核实原请求"});
  await screen.findByRole("heading", {name:"确认本次分析"});
  fireEvent.click(verify);
  await waitFor(() => expect(verify).toBeEnabled());
  const retry = screen.getByRole("button", {name:"重试原请求"});
  expect(screen.getByRole("button", {name:"确认生成建议"})).toBeDisabled();
  expect(retry).toBeDisabled();
  expect(writes).toHaveLength(3);
  const inspect = screen.getByRole("button", {name:"核对确认依据"});
  await waitFor(() => expect(inspect).toBeEnabled());
  fireEvent.click(inspect);
  await screen.findByRole("heading", {name:"已保存原始事实"});
  const original = writes[1].body as {contextId:string; candidates:unknown; goalSummary:string};
  expect(writes[3].body).toEqual({contextId:original.contextId, candidates:original.candidates});
  expect(document.body).toHaveTextContent(original.goalSummary);
  expect(document.body).toHaveTextContent("可能产生费用");
  if (scenario === "changedMode") {
    expect(retry).toBeDisabled();
    fireEvent.click(retry);
    expect(writes).toHaveLength(4);
    expect(localStorage.getItem(pendingKey)).toContain(writes[2].key);
    return;
  }
  await waitFor(() => expect(retry).toBeEnabled());
  fireEvent.click(retry);
  await waitFor(() => expect(writes).toHaveLength(5));
  expect(writes[4]).toEqual(writes[2]);
});

it("withdraws a paid retry when the run can no longer be read and preserves the original intent", async () => {
  await loseSelectionStart();
  const original = localStorage.getItem(pendingKey);
  const retry = screen.getByRole("button", {name:"重试原请求"});
  await waitFor(() => expect(retry).toBeEnabled());
  const base = fetch;
  vi.stubGlobal("fetch", vi.fn((url, init) => String(url).includes("/runs/") ?
    Promise.resolve(Response.json({code:"PERMISSION_DENIED"}, {status:403})) : base(url, init)));
  const verify = screen.getByRole("button", {name:"核实原请求"});
  fireEvent.click(verify);
  await waitFor(() => expect(verify).toBeEnabled());
  expect(retry).toBeDisabled();
  expect(screen.queryByRole("heading", {name:"已保存原始事实"})).toBeNull();
  expect(writes).toHaveLength(3);
  expect(localStorage.getItem(pendingKey)).toBe(original);
});

it("keeps a changed mode out of the frozen preparation and requires a new intent",async()=>{const mounted=show();choose();await viewFacts();fireEvent.click(screen.getByRole("button",{name:"准备分析"}));await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成建议"})).toBeEnabled());const original=writes[1].key;currentModeRevision="1";mounted.refresh(1);await screen.findByText(/权限模式已变化或待核对/);expect(screen.getByRole("button",{name:"确认生成建议"})).toBeDisabled();expect(writes).toHaveLength(2);expect(localStorage.getItem("product.selection.prepared:"+JSON.stringify([scope.userId,scope.organizationId]))).toContain(original)});

it("rechecks the same prepared candidates after reload without creating a new preparation",async()=>{show();choose();await viewFacts();fireEvent.click(screen.getByRole("button",{name:"准备分析"}));await screen.findByRole("heading",{name:"确认本次分析"});const original=writes[1];cleanup();show();await screen.findByRole("button",{name:"核对确认依据"});expect(screen.getByRole("button",{name:"确认生成建议"})).toBeDisabled();fireEvent.click(screen.getByRole("button",{name:"核对确认依据"}));await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成建议"})).toBeEnabled());expect(writes).toHaveLength(3);expect(writes[2].path).toMatch(/inspect$/);expect(writes[2].body).toMatchObject({contextId:(original.body as {contextId:string}).contextId,candidates:(original.body as {candidates:unknown}).candidates})});

it("never shows standalone facts under a historical run that has no inspection",async()=>{
 const contextId="33333333-3333-4333-8333-333333333333",baseFetch=fetch;
 vi.stubGlobal("fetch",vi.fn((url,init)=>{const path=String(url);if(path.includes("/recent-runs"))return Promise.resolve(Response.json({items:[{runId:id,operationId:contextId,requestKey:other,contextKind:"product-selection-v1",productKey:"",targetPlatform:"product",phase:"stopped",revision:"1",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""}));if(path.endsWith(`/contexts/${contextId}/runs/${other}`))return Promise.resolve(Response.json({runId:id,contextId,requestKey:other,phase:"stopped",revision:"1",configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:id,Digest:"a".repeat(64)},modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:other,Digest:"b".repeat(64)},executionMode:"read_only",modeRevision:"0",goalSummary:"未读取事实的历史目标",validated:false,unresolved:[],tokens:0,costMicros:0,currency:"CNY",billingMode:"platform_points", usageStatus:"observed"}));return baseFetch(url,init)}));
 show({...entry,canReadRuns:true});choose();await viewFacts();fireEvent.click(await screen.findByRole("button",{name:new RegExp(`分析已停止.*${id}`)}));await screen.findByText(/未读取事实的历史目标/);expect(screen.queryByRole("heading",{name:"已保存原始事实"})).toBeNull();expect(writes).toHaveLength(1);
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
                contextKind: "product-selection-v1", productKey: "",
                targetPlatform: "product",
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
            inspection: {products:[{ref:{ItemID:id,ItemRevision:"1",ProductKey:"a",CatalogVersion:"1",PublicationID:"source-a"},sourceKind:"own",facts:[{id:"fact:"+"c".repeat(64),path:"title",value:"旧事实标题"}],missing:[]},{ref:{ItemID:other,ItemRevision:"1",ProductKey:"b",CatalogVersion:"1",PublicationID:"source-b"},sourceKind:"own",facts:[],missing:[]}]},
            validated: false,
            unresolved: [],
            tokens: 0,
            costMicros: 0,
            currency: "CNY",
            billingMode:"platform_points", usageStatus: "observed",
          }),
        );
      return baseFetch(url, init);
    }),
  );
  show({ ...entry, canReadRuns: true });
  fireEvent.click(await screen.findByRole("button", { name: /分析已停止/ }));
  await screen.findByText(/旧比较目标/);
  choose();
  fireEvent.click(screen.getByRole("button", { name: "读取事实对比" }));
  await waitFor(() => expect(screen.queryAllByText("旧事实标题")).toHaveLength(0));
  await screen.findByRole("heading", {name:"已保存原始事实"});
  fireEvent.click(screen.getByRole("button", { name: "准备分析" }));
  await screen.findByRole("heading", { name: "确认本次分析" });
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "确认生成建议" })).toBeEnabled(),
  );
  expect(screen.queryByText(/旧比较目标/)).toBeNull();
  expect(writes).toHaveLength(2);
  expect(writes[1].path).toMatch(/prepare$/);
  const preparedKey = writes[1].key;
  fireEvent.click(screen.getByRole("button", {name:/分析已停止/}));
  await screen.findByText(/旧比较目标/);
  fireEvent.click(await screen.findByRole("button", {name:"返回待确认的对比"}));
  await waitFor(()=>expect(screen.getByRole("button", {name:"确认生成建议"})).toBeEnabled());
  expect(writes).toHaveLength(2);
  fireEvent.click(screen.getByRole("button", {name:"确认生成建议"}));
  await waitFor(()=>expect(writes).toHaveLength(3));
  expect(writes[2].key).toBe(preparedKey);
});

it.each([
  {canResume: true, status: "observed"},
  {canResume: false, status: "observed"},
  {canResume: true, status: "not_sent"},
])("uses the recorded resume permission for an interrupted run ($canResume, $status)", async ({canResume, status}) => {
  const usage = status === "not_sent"
    ? {billingMode: "usage_only", usageStatus: "not_sent"}
    : {tokens: 0, costMicros: 0, currency: "CNY", billingMode: "platform_points", usageStatus: "observed"};
  const contextId = "33333333-3333-4333-8333-333333333333";
  const baseFetch = fetch;
  vi.stubGlobal("fetch", vi.fn((url, init) => {
    const path = String(url);
    if (path.includes("/recent-runs")) return Promise.resolve(Response.json({items: [{runId: id, operationId: contextId, requestKey: other, contextKind: "product-selection-v1", productKey: "", targetPlatform: "product", phase: "interrupted", revision: "3", startedAt: "2026-10-14T00:00:00Z"}], nextCursor: ""}));
    if (path.endsWith(`/contexts/${contextId}/runs/${other}`)) return Promise.resolve(Response.json({runId: id, contextId, requestKey: other, phase: "interrupted", canResume: canResume && writes.length === 0, revision: "3", configurationSnapshotRef: {Kind: "agent-configuration-v1", ID: id, Digest: "a".repeat(64)}, modeSnapshotRef: {Kind: "agent-execution-mode-v1", ID: other, Digest: "b".repeat(64)}, executionMode: "read_only", modeRevision: "0", goalSummary: "优先比较棉质候选的规格", validated: false, unresolved: [], ...usage}));
    return baseFetch(url, init);
  }));
  show({...entry, canReadRuns: true});
  fireEvent.click(await screen.findByRole("button", {name: /分析已暂停/}));
  await screen.findByText(/优先比较棉质候选的规格/);
  if (!canResume) {
    expect(await screen.findByRole("status", {name:"分析已暂停"})).toBeVisible();
    expect(screen.queryByRole("button", {name: "按原请求继续分析"})).toBeNull();
    expect(writes).toHaveLength(0);
    return;
  }
  if (status === "not_sent") expect(document.body).toHaveTextContent("未向厂商发送请求");
  const resume = await screen.findByRole("button", {name: "按原请求继续分析"});
  await waitFor(() => expect(resume).toBeEnabled());
  fireEvent.click(resume);
  await waitFor(() => expect(writes).toHaveLength(1));
  expect(writes[0].path).toMatch(/resume$/);
  expect(writes[0].key).toBe(other);
  expect(writes[0].body).toMatchObject({revision: "3", feedback: "优先比较棉质候选的规格"});
  fireEvent.click(await screen.findByRole("button", {name:"核实原请求"}));
  await screen.findByRole("status", {name:"分析已暂停"});
  expect(screen.getByRole("button", {name:"重试原请求"})).toBeDisabled();
  fireEvent.click(await screen.findByRole("button", {name:"保留记录并退出核实"}));
  await waitFor(() => expect(screen.queryByRole("button", {name:"核实原请求"})).toBeNull());
  expect(screen.getByRole("status", {name:"分析已暂停"})).toBeVisible();
  expect(writes).toHaveLength(1);
});

it("rechecks a frozen comparison before resending an early owned resume with no inspection", async () => {
  const base = fetch;
  const configurationSnapshotRef = {Kind:"agent-configuration-v1", ID:id, Digest:"a".repeat(64)};
  const modeSnapshotRef = {Kind:"agent-execution-mode-v1", ID:other, Digest:"b".repeat(64)};
  const feedback = "比较首次中断前勾选的商品";
  const body = {configurationSnapshotRef, revision:"3", feedback};
  const candidates = [id,other].map((itemId,index) => ({
    itemId, expectedRevision:"1", originalVersion:"1", originalPublicationId:index ? "source-b" : "source-a",
  }));
  const frozen = {contextId:id, requestKey:other, configurationSnapshotRef, modeSnapshotRef,
    modeRevision:"0", billingMode:"usage_only"};
  const input = {contextId:id, requestKey:other, candidates, expectedModeRevision:"0", goalSummary:feedback};
  localStorage.setItem(pendingKey, JSON.stringify({kind:"resume", key:other, contextId:id, body}));
  let matching = false;
  vi.stubGlobal("fetch", vi.fn(async (url, init) => {
    if (String(url).endsWith("/contexts/"+id+"/runs/"+other))
      return Response.json({...frozen, runId:id, phase:"interrupted", revision:"3", canResume:true,
        executionMode:"read_only", goalSummary:feedback, validated:false, unresolved:[], usageStatus:"not_sent"});
    if (String(url).endsWith("/contexts/"+id+"/preparations/"+other))
      return Response.json({...frozen, input, maximumTokens:100, configurationSnapshotRef:matching ?
        configurationSnapshotRef : {...configurationSnapshotRef,ID:other}});
    return base(url, init);
  }));
  show();
  await screen.findByText(/未向厂商发送请求/);
  expect(screen.getByRole("button", {name:"重试原请求"})).toBeDisabled();
  expect(screen.queryByRole("button", {name:"核对原商品"})).toBeNull();
  cleanup();
  matching = true;
  show();
  const inspect = await screen.findByRole("button", {name:"核对原商品"});
  expect(writes).toHaveLength(0);
  fireEvent.click(inspect);
  const retry = screen.getByRole("button", {name:"重试原请求"});
  await waitFor(() => expect(retry).toBeEnabled());
  expect(writes[0].body).toEqual({contextId:id,candidates});
  expect(screen.getByRole("list", {name:"原请求商品"})).toHaveTextContent("商品B");
  fireEvent.click(retry);
  await waitFor(() => expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual({path:expect.stringContaining("/runs/"+other+"/resume"),key:other,body});
});

it("only resends a lost comparison resume for the original inspected products, goal, mode and version", async () => {
  const configurationSnapshotRef = {Kind:"agent-configuration-v1", ID:id, Digest:"a".repeat(64)};
  const feedback = "核对原选品候选";
  const body = {configurationSnapshotRef, revision:"3", feedback};
  localStorage.setItem(pendingKey, JSON.stringify({kind:"resume", key:other, contextId:id, body}));
  const interrupted = {
    runId:id, contextId:id, requestKey:other, phase:"interrupted", revision:"3", canResume:true,
    configurationSnapshotRef, modeSnapshotRef:{Kind:"agent-execution-mode-v1", ID:other, Digest:"b".repeat(64)},
    modeRevision:"0", executionMode:"read_only", goalSummary:feedback, validated:false, unresolved:[],
    billingMode:"usage_only", usageStatus:"observed", tokens:20,
    inspection:{products:[id, other].map((itemId,i) => ({
      ref:{ItemID:itemId, ItemRevision:"1", ProductKey:"product-"+i, CatalogVersion:"1", PublicationID:"source-"+i},
      facts:[], missing:[], sourceKind:"own",
    }))},
  };
  let result: Record<string,unknown> = interrupted;
  const base = fetch;
  vi.stubGlobal("fetch", vi.fn((url, init) => String(url).includes("/runs/") && init?.method === "GET" ?
    Promise.resolve(Response.json(result)) : base(url, init)));
  show();
  const retry = await screen.findByRole("button", {name:"重试原请求"});
  await waitFor(() => expect(retry).toBeEnabled());
  expect(document.body).toHaveTextContent("可能产生费用");
  fireEvent.click(retry);
  await waitFor(() => expect(retry).toBeEnabled());
  expect(writes).toEqual([{path:expect.stringContaining("/runs/"+other+"/resume"),key:other,body}]);
  const verify = screen.getByRole("button", {name:"核实原请求"});
  for (const changed of [{inspection:undefined}, {goalSummary:"其他分析目标"}, {usageStatus:"pending"},
    {canResume:false, usageStatus:"pending"},
    {canResume:false, usageStatus:"unknown_reserved", billingMode:"platform_points", costMicros:0, currency:"CNY"},
    {modeRevision:"1"}, {revision:"4",configurationSnapshotRef:{...configurationSnapshotRef,ID:other}}]) {
    result = {...interrupted, ...changed};
    fireEvent.click(verify);
    await waitFor(() => expect(verify).toBeEnabled());
    expect(retry).toBeDisabled();
    expect(screen.queryByRole("button", {name:"保留记录并退出核实"})).toBeNull();
    expect(localStorage.getItem(pendingKey)).toContain(other);
  }
  expect(writes).toHaveLength(1);
});

it("compares exact saved versions without an agent entry or AI requests", async () => {
  render(<SavedProductComparison scope={scope}/>);
  expect(fetch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button",{name:"比较已保存商品"}));
  const inspect = screen.getByRole("button",{name:"读取事实对比"});
  expect(inspect).toBeDisabled();
  choose();
  fireEvent.click(inspect);
  const table = await screen.findByRole("table");
  expect(table).toHaveTextContent("12.5 USD");
  expect(table).toHaveTextContent("Color：Ink");
  expect(table).toHaveTextContent("0.23 kg");
  expect(table).toHaveTextContent("包装数量 2");
  expect(table).toHaveTextContent("需核实尺寸");
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(writes[0].path).toBe("/api/workbench/product-selection/inspect");
  expect(writes[0].body).toMatchObject({candidates:[
    {itemId:id,expectedRevision:"1",originalPublicationId:"source-a",originalVersion:"1"},
    {itemId:other,expectedRevision:"1",originalPublicationId:"source-b",originalVersion:"1"},
  ]});
  fireEvent.click(screen.getAllByRole("button",{name:"移除候选"})[0]);
  expect(screen.queryByRole("table")).toBeNull();
  expect(inspect).toBeDisabled();
  fireEvent.click(screen.getByText("选择商品A"));
  vi.mocked(fetch).mockResolvedValueOnce(Response.json({code:"FORBIDDEN"},{status:403}));
  fireEvent.click(inspect);
  expect(await screen.findByRole("alert")).toHaveTextContent("权限");
  expect(screen.queryByRole("table")).toBeNull();
});

it("rejects an inspection for a different version and clears the selection on close", async () => {
  const original = fetch;
  vi.stubGlobal("fetch", vi.fn(async (url, init) => {
    const result = await (await original(url,init)).json();
    result.products[0].ref.CatalogVersion = "2";
    return Response.json(result);
  }));
  render(<SavedProductComparison scope={scope}/>);
  fireEvent.click(screen.getByRole("button",{name:"比较已保存商品"}));
  choose();
  fireEvent.click(screen.getByRole("button",{name:"读取事实对比"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("版本");
  expect(screen.queryByRole("table")).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"收起商品对比"}));
  fireEvent.click(screen.getByRole("button",{name:"比较已保存商品"}));
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getByRole("button",{name:"读取事实对比"})).toBeDisabled();
});

it("reopens an uncertain preparation inside a different research comparison and retries only the verified original products", async () => {
 const original=fetch;
 const inputs:string[]=[];
 let changed = true;
 vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
  if(String(url).endsWith("/agents/product.selection.agent")) return Response.json(entry);
  if(String(url).endsWith("/inspect") && inputs.length && changed) {
    const data = await (await original(url, init)).json();
    data.products[1].ref.CatalogVersion = "2";
    return Response.json(data);
  }
  if(init?.method==="POST"&&String(url).endsWith("/prepare")){
   inputs.push(String(init.body));
   if(inputs.length===1)return Response.json({code:"OUTCOME_UNKNOWN"},{status:502});
  }
  return original(url,init);
 }));
 show();choose();await viewFacts();
 fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
 await screen.findByText(/原请求可能仍在处理/);
 expect(inputs).toHaveLength(1);
 cleanup();
 const items = [id, other].map(itemId => ({
   id:itemId, batchId:id, revision:2, title:"当前项目不同版本", createdAt:"2026-10-14T00:00:00Z",
   source:{kind:"own" as const, productKey:"new-"+itemId, publicationId:"new", version:"2"},
 }));
 render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
   <ResearchComparison scope={scope} items={items}/>
 </QueryClientProvider>);
 await screen.findByText(/原请求可能仍在处理/);
 const retry = screen.getByRole("button", {name:"重试原准备"});
 expect(retry).toBeDisabled();
 expect(writes).toHaveLength(1);
 const inspect = screen.getByRole("button", {name:"核对原商品"});
 fireEvent.click(inspect);
 await waitFor(() => expect(writes).toHaveLength(2));
 await screen.findByText(/商品或版本与原请求不一致/);
 await waitFor(() => expect(screen.getByRole("button", {name:"核对原商品"})).toBeEnabled());
 expect(retry).toBeDisabled();
 expect(screen.queryByRole("heading",{name:"已保存原始事实"})).toBeNull();
 changed = false;
 fireEvent.click(screen.getByRole("button", {name:"核对原商品"}));
 await waitFor(() => expect(retry).toBeEnabled());
 const {contextId, candidates, goalSummary} = JSON.parse(inputs[0]);
 expect(writes[2].body).toEqual({contextId, candidates});
 expect(document.body).toHaveTextContent(goalSummary);
 const originals = screen.getByRole("list", {name:"原请求商品"});
 expect(originals).toHaveTextContent("商品A");
 expect(originals).toHaveTextContent("商品B");
 expect(originals).toHaveTextContent("商品修订 1 · 原资料版本 1");
 expect(document.body).not.toHaveTextContent("当前项目不同版本");
 fireEvent.click(retry);
 await screen.findByRole("heading",{name:"确认本次分析"});
 expect(inputs).toEqual([inputs[0],inputs[0]]);
 expect(writes.every(w=>!w.path.endsWith("/runs"))).toBe(true);
});

it.each(["POST", "GET"])("keeps another tab's saved selection when the original %s returns late", async method => {
  const base = fetch;
  const cacheKey = "product.selection.prepared:" + JSON.stringify([scope.userId, scope.organizationId]);
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  let intercepted = false;
  vi.stubGlobal("fetch", vi.fn(async (url, init) => {
    const response = await base(url, init);
    if (method === "GET" && String(url).endsWith("/prepare"))
      return Response.json({code:"OUTCOME_UNKNOWN"}, {status:502});
    if (method === "GET" ? String(url).includes("/preparations/") : String(url).endsWith("/prepare")) {
      intercepted = true;
      await held;
    }
    return response;
  }));
  show();
  choose();
  await viewFacts();
  fireEvent.click(screen.getByRole("button", {name:"准备分析"}));
  await waitFor(() => expect(intercepted).toBe(true));
  const before = localStorage.getItem(pendingKey)!;
  const next = JSON.stringify({input:{...JSON.parse(before).body, requestKey:other, goalSummary:"另一个标签页的选品"}});
  localStorage.setItem(cacheKey, next);
  await act(async () => { release(); await held; });
  await waitFor(() => expect(screen.queryByText("正在处理原请求…")).toBeNull());
  expect(localStorage.getItem(cacheKey)).toBe(next);
  expect(localStorage.getItem(pendingKey)).toBe(before);
  expect(writes).toHaveLength(2);
});

it("a manual receipt lookup cannot replace a different tab's saved selection", async () => {
  const base = fetch;
  const cacheKey = "product.selection.prepared:" + JSON.stringify([scope.userId, scope.organizationId]);
  let found = false;
  vi.stubGlobal("fetch", vi.fn(async (url, init) => {
    const response = await base(url, init);
    if (String(url).endsWith("/prepare"))
      return Response.json({code:"OUTCOME_UNKNOWN"}, {status:502});
    if (String(url).includes("/preparations/") && !found)
      return Response.json({code:"NOT_FOUND"}, {status:404});
    return response;
  }));
  show(); choose(); await viewFacts();
  fireEvent.click(screen.getByRole("button", {name:"准备分析"}));
  await screen.findByText(/原请求可能仍在处理/);
  const before = localStorage.getItem(pendingKey)!;
  const next = JSON.stringify({input:{...JSON.parse(before).body, requestKey:other}});
  localStorage.setItem(cacheKey, next);
  cleanup();
  found = true;
  show();
  const verify = await screen.findByRole("button", {name:"核实原请求"});
  expect(verify).toBeDisabled();
  expect(document.body).toHaveTextContent("不能覆盖");
  await act(async () => {fireEvent.click(verify);});
  expect(localStorage.getItem(cacheKey)).toBe(next);
  expect(localStorage.getItem(pendingKey)).toBe(before);
});

it("uses only the original intent from a cached preparation and requires current permission",async()=>{
 const original=fetch;
 let allowed=true;
 vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
  if(String(url).includes("/preparations/")&&!allowed)return Response.json({code:"PERMISSION_DENIED"},{status:403});
  return original(url,init);
 }));
 show();choose();await viewFacts();
 fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
 await screen.findByRole("heading",{name:"确认本次分析"});
 cleanup();
 const storageKey="product.selection.prepared:"+JSON.stringify([scope.userId,scope.organizationId]);
 const previous=JSON.parse(localStorage.getItem(storageKey)!);
 previous.prepared={...previous.prepared,currency:"FAKE"};
 delete previous.prepared.input;
 delete previous.prepared.billingMode;
 localStorage.setItem(storageKey,JSON.stringify(previous));
 allowed=false;
 show();
 await screen.findByText(/暂时无法核实原准备/);
 expect(screen.queryByText(previous.input.goalSummary)).toBeNull();
 allowed=true;
 fireEvent.click(screen.getByRole("button",{name:"核实原准备"}));
 await screen.findByRole("heading",{name:"确认本次分析"});
 expect(screen.queryByText(/FAKE/)).toBeNull();
 expect(writes).toHaveLength(2);
});

it("reads authorized history without exposing a new dispatch when the agent is unavailable",async()=>{
 const base=fetch;
 vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
 const path=String(url);
 if(path.includes("/recent-runs"))return Response.json({items:[{runId:id,operationId:id,requestKey:other,contextKind:"product-selection-v1",productKey:"",targetPlatform:"product",phase:"stopped",revision:"1",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""});
 if(path.endsWith("/contexts/"+id+"/runs/"+other))return Response.json({runId:id,contextId:id,requestKey:other,phase:"stopped",revision:"1",configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:id,Digest:"a".repeat(64)},modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:other,Digest:"b".repeat(64)},executionMode:"read_only",modeRevision:"0",goalSummary:"原目标",validated:false,unresolved:[],tokens:30,billingMode:"usage_only",usageStatus:"pending"});
 return base(url,init);
 }));
 render(<QueryClientProvider client={new QueryClient()}><SavedProductComparison scope={scope}/></QueryClientProvider>);
 fireEvent.click(screen.getByRole("button",{name:"查看选品历史"}));
 fireEvent.click(await screen.findByRole("button",{name:new RegExp(id)}));
 await screen.findByText(/已确认 30 tokens/);
 expect(screen.queryByText("准备分析")).toBeNull();
 expect(writes).toHaveLength(0);
});

it("keeps the pending selection when a different history item is opened and the original later returns 404", async () => {
 const originalFetch=fetch, historyContext="33333333-3333-4333-8333-333333333333";
 const history={runId:id,contextId:historyContext,requestKey:other,phase:"stopped",revision:"4",
   configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:other,Digest:"c".repeat(64)},
   modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:other,Digest:"b".repeat(64)},
   executionMode:"read_only",modeRevision:"0",goalSummary:"已结束的历史对比",validated:false,unresolved:[],
   tokens:60,billingMode:"usage_only",usageStatus:"observed"};
 let starts=0, originalReads=0;
 vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
   const path=String(url);
   if(path.includes("/recent-runs"))return Response.json({items:[{
     runId:id,operationId:historyContext,requestKey:other,contextKind:"product-selection-v1",productKey:"",
     targetPlatform:"product",phase:"stopped",revision:"4",startedAt:"2026-10-14T00:00:00Z"
   }],nextCursor:""});
   if(path.endsWith("/contexts/"+historyContext+"/runs/"+other))return Response.json(history);
   if(path.endsWith("/prepare")){
     const data=await (await originalFetch(url,init)).json();
     return Response.json({...data,billingMode:"usage_only",currency:undefined,maximumCallCostMicros:undefined,maximumCostMicros:undefined});
   }
   if(path.endsWith("/runs")&&init?.method==="POST"){
     starts++;
     const input=writes[1].body as {contextId:string;goalSummary:string};
     return Response.json({...history,runId:"44444444-4444-4444-8444-444444444444",requestKey:writes[1].key,
       contextId:input.contextId,goalSummary:input.goalSummary,tokens:30,usageStatus:"pending",stopReason:"model_outcome_unknown",
       configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:id,Digest:"a".repeat(64)}});
   }
   if(path.endsWith("/runs/"+writes[1]?.key))originalReads++;
   return originalFetch(url,init);
 }));
 show({...entry,canReadRuns:true});
 choose();
 await viewFacts();
 fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
 const start=()=>screen.getByRole("button",{name:"确认生成建议"});
 const clear=()=>screen.getByRole("button",{name:"准备另一组对比"});
 await waitFor(()=>expect(start()).toBeEnabled());
 fireEvent.click(start());
 await screen.findByText(/已确认 30 tokens。仍有用量待核实/);
 expect(clear()).toBeDisabled();
 fireEvent.click(await screen.findByRole("button",{name:new RegExp("分析已停止.*"+id)}));
 await screen.findByText(/已结束的历史对比/);
 expect(clear()).toBeDisabled();
 fireEvent.click(screen.getByRole("button",{name:"返回待确认的对比"}));
 await waitFor(()=>expect(originalReads).toBe(2));
 await screen.findByText(/暂时无法核实本次运行/);
 expect(clear()).toBeDisabled();
 expect(start()).toBeDisabled();
 expect(JSON.stringify(localStorage)).toContain(writes[1].key);
 expect(starts).toBe(1);
});

it.each([403,503])("blocks changing the selection while the run lookup is pending or fails with %i",async status=>{
 const original=fetch;
 let resolve!: (response:Response)=>void;
 const lookup=new Promise<Response>(done=>{resolve=done});
 vi.stubGlobal("fetch",vi.fn((url,init)=>String(url).includes("/runs/")?lookup:original(url,init)));
 show();
 choose();
 await viewFacts();
 fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
 const clear=await screen.findByRole("button",{name:"准备另一组对比"});
 expect(clear).toBeDisabled();
 resolve(Response.json({code:status===403?"PERMISSION_DENIED":"DEPENDENCY_UNAVAILABLE"},{status}));
 await screen.findByRole("alert");
 expect(clear).toBeDisabled();
 expect(JSON.stringify(localStorage)).toContain(writes[1].key);
 expect(writes).toHaveLength(2);
});

it("preserves a newer cached selection even before the storage event reaches this tab", async () => {
 show();
 choose();
 await viewFacts();
 fireEvent.click(screen.getByRole("button",{name:"准备分析"}));
 const clear=()=>screen.getByRole("button",{name:"准备另一组对比"});
 await waitFor(()=>expect(clear()).toBeEnabled());
 const storageKey="product.selection.prepared:"+JSON.stringify([scope.userId,scope.organizationId]);
 const next=JSON.parse(localStorage.getItem(storageKey)!);
 next.input.contextId=other;
 next.input.requestKey=id;
 localStorage.setItem(storageKey,JSON.stringify(next));
 fireEvent.click(clear());
 expect(localStorage.getItem(storageKey)).toBe(JSON.stringify(next));
 fireEvent.click(screen.getByRole("button",{name:"确认生成建议"}));
 expect(writes).toHaveLength(2);
});
