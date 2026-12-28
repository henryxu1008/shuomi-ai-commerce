import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { StrictMode } from "react";
const context = vi.hoisted(() => ({
  user: { id: "actor-a" },
  effectiveMemberId: "member-a",
  effectiveOrganization: { id: "org-a", name: "企业 A" },
  permissions: [
    "workbench.store.products.read",
    "workbench.store.products.sync",
  ],
  isSwitching: false,
  storeObservationsAvailable: true,
  storeObservationsHistoryReadOnly: false,
  retry: vi.fn(),
}));
vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => context,
}));
vi.mock("@/lib/api/workbench-stores", async original => ({
  ...await original<typeof import("@/lib/api/workbench-stores")>(),
  getWorkbenchStore: vi.fn(),
  listWorkbenchStores: vi
    .fn()
    .mockResolvedValue({ items: [], pagination: { total: 0 } }),
}));
const route = vi.hoisted(() => ({ search: "" }));
vi.mock("next/navigation", () => ({ useSearchParams: () => new URLSearchParams(route.search) }));
import { ObservationPage } from "./observation-page";
import { getWorkbenchStore, listWorkbenchStores } from "@/lib/api/workbench-stores";
const id = "d6f6ca0a-27e2-4c4a-b1aa-4505110ae635";
const record = {
  storeId: id,
  syncId: id,
  id: "spu-a",
  observedAt: "2026-10-09T01:00:00Z",
  product: {
    id: "spu-a",
    skcs: [
      {
        id: "skc-a",
        sellerCode: "",
        title: "Sample Shoe",
        imageUrl: "",
        site: "shein-us",
        siteStatus: null,
        skus: [
          { id: "sku-a", sellerSku: "", prices: [], costs: [], inventory: [] },
        ],
      },
    ],
  },
};
afterEach(() => {
  vi.unstubAllGlobals();
  sessionStorage.clear();
});
beforeEach(() => {
  route.search = "";
  context.storeObservationsAvailable=true;
  context.storeObservationsHistoryReadOnly=false;
  context.permissions = [
    "workbench.store.products.read",
    "workbench.store.products.sync",
  ];
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", {
    configurable: true,
    value: function (this: HTMLDialogElement) {
      this.open = true;
    },
  });
  Object.defineProperty(HTMLDialogElement.prototype, "close", {
    configurable: true,
    value: function (this: HTMLDialogElement) {
      const wasOpen = this.open;
      this.open = false;
      if (wasOpen) queueMicrotask(() => this.dispatchEvent(new Event("close")));
    },
  });
});
it("explains missing runtime admission without requesting observations", async()=>{
 context.storeObservationsAvailable=false;
 const request=vi.fn();vi.stubGlobal("fetch",request);
 render(<QueryClientProvider client={new QueryClient()}><ObservationPage kind="products"/></QueryClientProvider>);
 expect(screen.getByText("店铺同步尚未配置")).toBeVisible();
 expect(request).not.toHaveBeenCalled();
 expect(screen.queryByRole("button",{name:"同步商品"})).not.toBeInTheDocument();
});
function renderPage(kind: "products" | "orders" = "products", strict = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const page = (
    <QueryClientProvider client={client}>
      <ObservationPage kind={kind} />
    </QueryClientProvider>
  );
  const view = render(strict ? <StrictMode>{page}</StrictMode> : page);
  return { ...view, client };
}

it("opens SHEIN order records with the linked exceptional filter already applied", async () => {
  context.permissions = ["workbench.store.orders.read"];
  route.search = "?status=exceptional";
  const request = vi.fn(async (path: string) => Response.json({
    organizationId: "org-a",
    userId: "actor-a",
    data: path.endsWith("/capabilities")
      ? { available: true, runtimeReady: true, providerConfigured: true, canSync: false, kind: "orders", site: "shein-us", platformUrl: "https://sellerhub.shein.com/" }
      : { items: [], next: "", summary: { total: 0, active: 0, offShelf: 0, today: 0, todayUnknown: 0, pending: 0, transit: 0, exceptional: 0, unknown: 0 }, syncs: [], latest: [], complete: true },
  }));
  vi.stubGlobal("fetch", request);
  renderPage("orders");
  expect(screen.getByLabelText("平台")).toHaveValue("shein");
  expect(screen.getByLabelText("状态")).toHaveValue("exceptional");
  await waitFor(() => expect(request.mock.calls.some(([url]) =>
    url.includes("/orders?") && new URL(url, window.location.origin).searchParams.get("status") === "exceptional"
  )).toBe(true));
});

it.each([{area:1,label:"本土销售"},{area:2,label:"跨境销售"},{area:99,label:"未识别 (99)"},{area:undefined,label:"未知"}])("shows preserved sales area $label without inferring shop identity",async({area,label})=>{
 context.permissions=["workbench.store.orders.read"];
 const orderRecord={storeId:id,syncId:id,id:"order-a",observedAt:"2026-10-09T01:00:00Z",order:{id:"order-a",site:"shein-us",status:2,stockMode:null,salesArea:area,type:null,tag:null,reasons:[],items:[],packages:[],amount:null,supplyCost:null,createdAt:"",updatedAt:"",issuedAt:"",needDeliveryAt:"",handoverAt:"",expectedCollectAt:""}};
 vi.stubGlobal("fetch",vi.fn().mockImplementation((path:string)=>Promise.resolve(Response.json({organizationId:"org-a",userId:"actor-a",data:path.endsWith("/capabilities")?{available:true,runtimeReady:true,providerConfigured:true,canSync:false,kind:"orders",site:"shein-us",platformUrl:"https://sellerhub.shein.com/"}:path.includes("/records/")?orderRecord:{items:[orderRecord],next:"",summary:{total:1,active:0,offShelf:0,today:0,todayUnknown:1,pending:1,transit:0,exceptional:0,unknown:0},syncs:[],latest:[],complete:false}}))));
 renderPage("orders",true);await userEvent.click(await screen.findByRole("button",{name:"详情 / 物流"}));
 const term=await screen.findByText("销售范围");expect(term.nextElementSibling).toHaveTextContent(label);
 document.querySelector("dialog")!.close();
 await waitFor(()=>expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
});

it("opens native product facts with large IDs and separates raw review codes from sales",async()=>{
 const native={storeId:id,syncId:id,id:"9007199254740993",observedAt:"2026-10-12T01:00:00Z",temuProduct:{id:"9007199254740993",productId:"9007199254740993",entity:"local_goods",mode:"local",title:"Native Shoe",externalCode:"",imageUrl:"",saleState:"active",rawStatus:"Active",skus:[{id:"9007199254740994",externalCode:"",serialNumber:"platform-code",stock:"0",stockKind:"stock",specifications:[]}],sites:[],publishStatus:{status:"1",subStatus:"2"}}};
 const fetch=vi.fn(async(input:RequestInfo|URL)=>{const path=String(input);let data:unknown;
  if(path.includes("capabilities"))data={available:true,canSync:true,runtimeReady:true,providerConfigured:true,kind:"products",site:"store-native",platformUrl:""};
  else if(path.includes("/records/"))data=native;
  else data={items:[native],next:"",summary:{total:1,active:1,offShelf:0,today:0,todayUnknown:0,pending:0,transit:0,exceptional:0,unknown:0},syncs:[],latest:[],complete:true};
  return Response.json({organizationId:"org-a",userId:"actor-a",data});
 });vi.stubGlobal("fetch",fetch);renderPage();
 expect(await screen.findByText("Native Shoe")).toBeVisible();expect(screen.getByText(/商品 9007199254740993/)).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"查看详情"}));expect(await screen.findByText(/SKU 9007199254740994/)).toBeVisible();expect(screen.getByText("库存：0")).toBeVisible();expect(screen.getByText(/审核代码：1/)).toBeVisible();expect(screen.queryByText("审核通过")).not.toBeInTheDocument();
});
it.each(["products", "orders"] as const)("shows provider pending for %s after worker preparation without data reads", async(kind)=>{
 const request=vi.fn().mockResolvedValue(Response.json({organizationId:"org-a",userId:"actor-a",data:{available:false,canSync:false,runtimeReady:true,providerConfigured:false,kind,site:"shein-us",platformUrl:"https://sellerhub.shein.com/"}}));
 vi.stubGlobal("fetch",request);
 renderPage(kind);
 expect(await screen.findByText(kind==="products"?"店铺同步内部已就绪，平台待配置":"店铺同步内部已就绪，SHEIN 待配置")).toBeVisible();
 expect(screen.queryByRole("table")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:kind === "products"?"同步商品":"同步订单"})).not.toBeInTheDocument();
 expect(request).toHaveBeenCalledTimes(1);
 expect(request.mock.calls[0][0]).toContain("/capabilities");
});
it("provides the next preparation step while leaving missing platform facts unknown",async()=>{
 const request=vi.fn().mockResolvedValue(Response.json({organizationId:"org-a",userId:"actor-a",data:{available:false,canSync:false,runtimeReady:true,providerConfigured:false,kind:"products",site:"shein-us",platformUrl:"https://sellerhub.shein.com/"}}));
 vi.stubGlobal("fetch",request);renderPage();
 expect(await screen.findByText("平台读取：待配置")).toBeVisible();
 expect(screen.getByText(/请联系企业配置管理员/)).toBeVisible();
 expect(screen.queryByRole("table")).not.toBeInTheDocument();
 expect(request.mock.calls.every(([path])=>String(path).endsWith("/capabilities"))).toBe(true);
});
function baseFetch() {
  return vi.fn().mockImplementation((path: string, init?: RequestInit) => {
    if (path.endsWith("/capabilities"))
      return Promise.resolve(
        Response.json({
          organizationId: "org-a",
          userId: "actor-a",
          data: {
            available: true, runtimeReady: true, providerConfigured: true,
            canSync: true,
            kind: "products",
            site: "shein-us",
            platformUrl: "https://sellerhub.shein.com/",
          },
        }),
      );
    if (init?.method === "POST")
      return Promise.reject(new Error("lost response"));
    if (path.includes("/commands/"))
      return Promise.resolve(
        Response.json({ code: "NOT_FOUND" }, { status: 404 }),
      );
    return Promise.resolve(
      Response.json({
        organizationId: "org-a",
        userId: "actor-a",
        data: {
          items: [record],
          next: "",
          summary: {
            total: 1,
            active: 0,
            offShelf: 0,
            today: 0,
            todayUnknown: 0,
            pending: 0,
            transit: 0,
            exceptional: 0,
            unknown: 1,
          },
          syncs: [],
          latest: [],
          complete: false,
        },
      }),
    );
  });
}
it("shows readonly incomplete observations without invented stock or pending review counts", async () => {
  vi.stubGlobal("fetch", baseFetch());
  renderPage();
  expect(await screen.findByText("Sample Shoe")).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "店铺商品" })).toBeInTheDocument();
  expect(screen.getAllByText("平台未提供").length).toBeGreaterThan(0);
  expect(screen.getByText(/当前范围的商品同步结果尚不完整/)).toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "去发货" }),
  ).not.toBeInTheDocument();
});
it("shows the selected shop and actual product status counts in the read-only view", async () => {
  route.search = "?storeId=" + id;
  context.permissions = ["workbench.store.products.read"];
  vi.mocked(listWorkbenchStores).mockResolvedValueOnce({
    items: [{
      id, name: "北美鞋履店", platform: "shein", region: "US", externalStoreId: "",
      recordStatus: "active", serviceStatus: "active", connectionStatus: "connected", version: 1,
      serviceStartedAt: record.observedAt, serviceExpiresAt: "2026-11-01T01:00:00Z",
      createdAt: record.observedAt, updatedAt: record.observedAt,
    }],
    pagination: { page: 1, pageSize: 100, total: 1 },
  });
  const fetcher = baseFetch();
  const original = fetcher.getMockImplementation()!;
  fetcher.mockImplementation(async (path: string, init?: RequestInit) => {
    const response = await original(path, init);
    const body = await response.json();
    if (path.endsWith("/capabilities")) {
      body.data.canSync = false;
    } else {
      body.data.syncs = [{
        id, commandId: id, storeId: id, kind: "products", status: "completed",
        progress: { page: 1, windows: [], expectedTotal: null, seen: 1, pages: 1, incomplete: false, notes: [] },
        range: null, createdAt: record.observedAt, observedAt: record.observedAt, errorCode: "",
      }];
      body.data.complete = true;
    }
    return Response.json(body);
  });
  vi.stubGlobal("fetch", fetcher);
  renderPage();
  const sync = await screen.findByRole("region", { name: "选择店铺与同步商品" });
  expect(await within(sync).findByText("同步范围：北美鞋履店")).toBeVisible();
  expect(within(sync).getByRole("combobox", { name: "店铺" })).toHaveValue(id);
  expect(within(sync).getByRole("button", { name: "同步商品" })).toBeDisabled();
  const overview = screen.getByRole("region", { name: "商品概览" });
  await waitFor(()=>expect(within(overview).getByText("状态待核实").nextElementSibling).toHaveTextContent("1"));
  expect(within(overview).queryByText("审核中")).not.toBeInTheDocument();
  expect(fetcher.mock.calls.some(([path]) => path.includes("storeId=" + id))).toBe(true);
  expect(fetcher.mock.calls.some(([, init]) => init?.method === "POST")).toBe(false);
});

it("shows an unsupported latest-only store attempt after the local receipt was cleared", async () => {
  context.permissions = [
    "workbench.store.orders.read",
    "workbench.store.orders.sync",
  ];
  const fetch = baseFetch();
  const original = fetch.getMockImplementation()!;
  fetch.mockImplementation(async (path: string, init?: RequestInit) => {
    const response = await original(path, init);
    if (path.includes("/commands/")) return response;
    const body = await response.json();
    if (path.endsWith("/capabilities")) {
      body.data.kind = "orders";
      return Response.json(body);
    }
    body.data.items = [];
    body.data.latest = [
      {
        id,
        commandId: id,
        storeId: id,
        kind: "orders",
        status: "suspended",
        progress: {
          page: 1,
          windows: [],
          expectedTotal: null,
          seen: 0,
          pages: 0,
          incomplete: false,
          notes: [],
        },
        range: null,
        createdAt: record.observedAt,
        observedAt: null,
        errorCode: "unsupported_application",
      },
    ];
    return Response.json(body);
  });
  vi.stubGlobal("fetch", fetch);
  renderPage("orders");
  expect(
    await screen.findByText(/全托管应用不支持消费者订单/),
  ).toBeInTheDocument();
  expect(screen.getByText(new RegExp(id))).toBeInTheDocument();
  expect(screen.queryByText("尚未同步平台数据")).not.toBeInTheDocument();
  expect(screen.getByText("最近同步未取得可显示的记录")).toBeInTheDocument();
});
it("reuses the captured sync key after a lost response", async () => {
  const fetch = baseFetch();
  vi.stubGlobal("fetch", fetch);
  renderPage();
  await userEvent.click(
    await screen.findByRole("button", { name: "同步商品" }),
  );
  await screen.findByRole("button", { name: "重试原同步" });
  expect(
    screen.queryByRole("button", { name: "清除此页同步记录" }),
  ).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "重试原同步" }));
  await waitFor(() =>
    expect(
      fetch.mock.calls.filter((c) => c[1]?.method === "POST"),
    ).toHaveLength(2),
  );
  const posts = fetch.mock.calls.filter((c) => c[1]?.method === "POST");
  expect(new Headers(posts[0][1].headers).get("Idempotency-Key")).toBe(
    new Headers(posts[1][1].headers).get("Idempotency-Key"),
  );
  expect(posts[0][1].body).toEqual(posts[1][1].body);
});
it.each([
  ["NOT_FOUND", 404],
  ["PERMISSION_DENIED", 403],
])("allows explicitly discarding an inaccessible saved receipt (%s)", async (code, status) => {
  const storageKey = "store-observations:org-a:actor-a:products";
  const saved = JSON.stringify({ key: id, input: { kind: "products", stores: [] } });
  sessionStorage.setItem(storageKey, saved);
  const fetch = baseFetch();
  const original = fetch.getMockImplementation()!;
  fetch.mockImplementation((path: string, init?: RequestInit) =>
    path.includes("/commands/")
      ? Promise.resolve(Response.json({ code }, { status }))
      : original(path, init),
  );
  vi.stubGlobal("fetch", fetch);
  renderPage();
  const discard = await screen.findByRole("button", { name: "清除此页同步记录" });
  expect(sessionStorage.getItem(storageKey)).toBe(saved);
  expect(screen.getByRole("button", { name: "同步商品" })).toBeDisabled();
  await userEvent.click(discard);
  expect(sessionStorage.getItem(storageKey)).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "同步商品" }));
  await waitFor(() => expect(fetch.mock.calls.filter((c) => c[1]?.method === "POST")).toHaveLength(1));
  const post = fetch.mock.calls.find((c) => c[1]?.method === "POST")!;
  expect(new Headers(post[1].headers).get("Idempotency-Key")).not.toBe(id);
  expect(JSON.parse(sessionStorage.getItem(storageKey)!).key).toBe(new Headers(post[1].headers).get("Idempotency-Key"));
});
it("keeps the saved key when receipt lookup has a transient dependency failure", async () => {
  const storageKey = "store-observations:org-a:actor-a:products";
  const saved = JSON.stringify({ key: id, input: { kind: "products", stores: [] } });
  sessionStorage.setItem(storageKey, saved);
  const fetch = baseFetch();
  const original = fetch.getMockImplementation()!;
  fetch.mockImplementation((path: string, init?: RequestInit) =>
    path.includes("/commands/")
      ? Promise.resolve(Response.json({ code: "DEPENDENCY_UNAVAILABLE" }, { status: 503 }))
      : original(path, init),
  );
  vi.stubGlobal("fetch", fetch);
  renderPage();
  await screen.findByRole("button", { name: "重试原同步" });
  expect(screen.queryByRole("button", { name: "清除此页同步记录" })).not.toBeInTheDocument();
  expect(sessionStorage.getItem(storageKey)).toBe(saved);
  await userEvent.click(screen.getByRole("button", { name: "重试原同步" }));
  await waitFor(() => expect(fetch.mock.calls.filter((c) => c[1]?.method === "POST")).toHaveLength(1));
  const post = fetch.mock.calls.find((c) => c[1]?.method === "POST")!;
  expect(new Headers(post[1].headers).get("Idempotency-Key")).toBe(id);
});
it.each([
  ["NOT_FOUND", 404],
  ["PERMISSION_DENIED", 403],
  ["DEPENDENCY_UNAVAILABLE", 503],
])("handles a failed refetch of an already cached pending receipt (%s)", async (code, status) => {
  const storageKey = "store-observations:org-a:actor-a:products";
  const saved = JSON.stringify({ key: id, input: { kind: "products", stores: [] } });
  sessionStorage.setItem(storageKey, saved);
  const receipt = {
    id,
    input: { kind: "products", stores: [id] },
    createdAt: "2026-10-09T01:00:00Z",
    syncs: [{
      id,
      commandId: id,
      storeId: id,
      kind: "products",
      status: "pending",
      progress: { page: 1, windows: [], expectedTotal: null, seen: 0, pages: 0, incomplete: false, notes: [] },
      range: null,
      createdAt: "2026-10-09T01:00:00Z",
      observedAt: null,
      errorCode: "",
    }],
  };
  let failed = false;
  const fetch = baseFetch();
  const original = fetch.getMockImplementation()!;
  fetch.mockImplementation((path: string, init?: RequestInit) =>
    path.includes("/commands/")
      ? Promise.resolve(failed
        ? Response.json({ code }, { status })
        : Response.json({ organizationId: "org-a", userId: "actor-a", data: receipt }))
      : original(path, init),
  );
  vi.stubGlobal("fetch", fetch);
  const view = renderPage();
  await screen.findByRole("button", { name: "继续同步" });
  failed = true;
  await view.client.refetchQueries({ queryKey: ["store-observations", "org-a", "actor-a", "products", "member-a", "command", id, context.permissions] });
  expect(view.client.getQueryData(["store-observations", "org-a", "actor-a", "products", "member-a", "command", id, context.permissions])).toEqual(receipt);
  if (status === 503) {
    expect(screen.getByRole("button", { name: "继续同步" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "清除此页同步记录" })).not.toBeInTheDocument();
    expect(sessionStorage.getItem(storageKey)).toBe(saved);
  } else {
    const discard = await screen.findByRole("button", { name: "清除此页同步记录" });
    expect(screen.queryByRole("button", { name: "继续同步" })).not.toBeInTheDocument();
    expect(sessionStorage.getItem(storageKey)).toBe(saved);
    await userEvent.click(discard);
    expect(screen.queryByRole("button", { name: "继续同步" })).not.toBeInTheDocument();
    expect(sessionStorage.getItem(storageKey)).toBeNull();
    expect(screen.getByRole("button", { name: "同步商品" })).toBeEnabled();
  }
});
it.each([
  { valid: false, stale: false },
  { valid: true, stale: false },
  { valid: true, stale: true },
])(
  "keeps order packages visible and tracks only fresh actual packages (valid=$valid, stale=$stale)",
  async ({ valid, stale }) => {
    context.permissions = [
      "workbench.store.orders.read",
      "workbench.store.orders.sync",
    ];
    const packages = [
      { id: "", waybill: "", carrier: "Carrier", label: "label-a" },
      ...(valid
        ? [{ id: "package-a", waybill: "", carrier: "Carrier", label: "" }]
        : []),
    ];
    const orderRecord = {
      storeId: id,
      syncId: id,
      id: "order-a",
      observedAt: "2026-10-09T01:00:00Z",
      order: {
        id: "order-a",
        site: "shein-us",
        status: 2,
        stockMode: null,
        type: null,
        tag: 1,
        reasons: [4],
        items: [],
        packages,
        amount: null,
        supplyCost: null,
        createdAt: "",
        updatedAt: "",
        issuedAt: "",
        needDeliveryAt: "",
        handoverAt: "",
        expectedCollectAt: "",
      },
    };
    let staleDetail = stale;
    const fetch = vi.fn().mockImplementation((path: string) => {
      const data = path.endsWith("/capabilities")
        ? {
            available: true, runtimeReady: true, providerConfigured: true,
            canSync: true,
            kind: "orders",
            site: "shein-us",
            platformUrl: "https://sellerhub.shein.com/",
          }
        : path.endsWith("/track")
          ? []
          : path.includes("/records/")
            ? { ...orderRecord, ...(staleDetail ? { stale: true } : {}) }
            : {
                items: [orderRecord],
                next: "",
                summary: {
                  total: 1,
                  active: 0,
                  offShelf: 0,
                  today: 0,
                  todayUnknown: 1,
                  pending: 1,
                  transit: 0,
                  exceptional: 1,
                  unknown: 0,
                },
                syncs: [],
                latest: [],
                complete: false,
              };
      return Promise.resolve(
        Response.json({ organizationId: "org-a", userId: "actor-a", data }),
      );
    });
    vi.stubGlobal("fetch", fetch);
    renderPage("orders");
    await userEvent.click(
      await screen.findByRole("button", { name: "详情 / 物流" }),
    );
    expect(await screen.findByText(/包裹号尚未提供/)).toBeInTheDocument();
    expect(screen.queryByText("正在查询物流…")).not.toBeInTheDocument();
    if (stale) {
      expect(
        await screen.findByText(/平台详情暂不可用，以下为上次保存的陈旧观察/),
      ).toBeInTheDocument();
      expect(screen.getByText(/2026.*10.*09/)).toBeInTheDocument();
      expect(fetch.mock.calls.some((c) => c[0].includes("/track"))).toBe(false);
      staleDetail = false;
      await userEvent.click(screen.getByRole("button", { name: "重试平台详情" }));
    }
    expect(
      await screen.findByText(/平台省略的状态和更新时间沿用同来源已保存观察/),
    ).toBeInTheDocument();
    if (valid) {
      expect(
        await screen.findByText("平台尚未提供物流轨迹。"),
      ).toBeInTheDocument();
      expect(screen.getByRole("combobox", { name: "选择包裹" })).toHaveValue(
        "package-a",
      );
      expect(
        fetch.mock.calls.some((c) =>
          c[0].includes("/packages/package-a/track"),
        ),
      ).toBe(true);
    } else {
      expect(
        screen.queryByRole("combobox", { name: "选择包裹" }),
      ).not.toBeInTheDocument();
      expect(fetch.mock.calls.some((c) => c[0].includes("/track"))).toBe(false);
    }
  },
);

it.each([
  {platform: "shopify", label: "Shopify", orderID: "17", number: "#1001", status: "部分发货"},
  {platform: "amazon", label: "Amazon 美国站", orderID: "111-1111111-1111111", number: "111-1111111-1111111", status: "平台未提供"},
] as const)("selects a $label store, syncs and opens saved order lines", async ({ platform, label, orderID, number, status }) => {
  const shopify = platform === "shopify";
  const shopName = `合成 ${label} 店铺`;
  context.permissions = ["workbench.store.orders.read", "workbench.store.orders.sync"];
  vi.mocked(listWorkbenchStores)
    .mockResolvedValueOnce({items: [], pagination: {page: 1, pageSize: 100, total: 0}})
    .mockResolvedValueOnce({
      items: [{
        id, name: shopName, platform, region: "US", externalStoreId: "",
        recordStatus: "active", serviceStatus: "active", connectionStatus: "connected", version: 2,
        serviceStartedAt: "2026-10-01T01:00:00Z", serviceExpiresAt: "2026-11-01T01:00:00Z",
        createdAt: "2026-10-01T01:00:00Z", updatedAt: "2026-10-01T01:00:00Z",
      }],
      pagination: {page: 1, pageSize: 100, total: 1},
    });
  const order = { id: orderID, createdAt: "2026-10-20T01:00:00Z", updatedAt: "2026-10-22T01:00:00Z",
    items: [{id: shopify ? "gid://shopify/LineItem/51" : "51", title: "Fixture order item", sku: "", quantity: 2}] };
  const shopRecord = { storeId: id, syncId: id, id: orderID, observedAt: "2026-10-31T01:00:00Z",
    ...(shopify ? {shopifyOrder: {...order, number, status: "PARTIALLY_FULFILLED", cancelled: false}} :
      {amazonOrder: {...order, status: ""}}) };
  const saved = { id, commandId: id, storeId: id, kind: "orders", status: "completed",
    progress: {[shopify ? "shopifyOrders" : "amazonOrders"]:{ complete:true },page: 1, windows: [], expectedTotal: null, seen: 1, pages: 1, incomplete: false, notes: []},
    range:{start:"2026-10-01T01:00:00Z",end:"2026-10-31T01:00:00Z"},
    createdAt:"2026-10-31T01:00:00Z",observedAt:"2026-10-31T01:00:00Z",errorCode:""};
  const summary = {total: 1, active: 0, offShelf: 0, today: 0, todayUnknown: 0, pending: 0, transit: 0, exceptional: 0, unknown: 0};
  let submitted = false;
  const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    let data: unknown;
    if (path.endsWith("/capabilities")) data = {kind: "orders", available: true, canSync: true, runtimeReady: true, providerConfigured:true, [shopify ? "shopifyOrders" : "amazonOrders"]: true, site: "shein-us", platformUrl: "https://sellerhub.shein.com/"};
    else if (path.endsWith("/syncs")) {
      expect(JSON.parse(init?.body as string)).toEqual({ kind: "orders", stores: [id] });
      submitted = true;
      data = { id, input: {kind:"orders",stores:[id]}, syncs:[saved], createdAt:saved.createdAt };
    } else if (path.includes("/commands/")) data = { id, input: {kind:"orders",stores:[id]}, syncs:[saved], createdAt:saved.createdAt };
    else if (path.endsWith(`/records/${orderID}`)) data = shopRecord;
    else if (path.includes(`platform=${platform}`)) {
      expect(path).toContain("storeId="+id);
      data = { items: submitted ? [shopRecord] : [], next: "", summary, syncs: submitted ? [saved] : [], latest: [], complete: submitted };
    } else data = {items:[],next:"",summary,syncs:[],latest:[],complete:false};
    return Response.json({organizationId:"org-a",userId:"actor-a",data});
  });
  vi.stubGlobal("fetch", fetcher);
  renderPage("orders");
  await userEvent.selectOptions(screen.getByRole("combobox", {name: "平台"}), await screen.findByRole("option", {name: label}));
  expect(screen.getByRole("button", {name:"同步订单"})).toBeDisabled();
  await userEvent.selectOptions(screen.getByRole("combobox", {name: "店铺"}), await screen.findByRole("option", {name: shopName}));
  await userEvent.click(screen.getByRole("button", {name:"同步订单"}));
  expect(await screen.findByText(number)).toBeVisible();
  expect(screen.getByRole("cell", { name: status })).toBeVisible();
  expect(screen.queryByText("订单金额")).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", {name:"查看详情"}));
  expect(await screen.findByText("Fixture order item")).toBeVisible();
  expect(within(screen.getByRole("dialog")).getByRole("cell", { name: "平台未提供" })).toBeVisible();
  expect(screen.getByRole("cell", {name:"2"})).toBeVisible();
  expect(fetcher.mock.calls.some(([path]) => String(path).includes("/packages/"))).toBe(false);
});

it.each(["products","orders"] as const)("reads only saved %s and retains the original command without probing it", async kind => {
  context.permissions = [`workbench.store.${kind}.read`, `workbench.store.${kind}.sync`];
  const key = `store-observations:org-a:actor-a:${kind}`;
  const previous = JSON.stringify({ key:id, input:{kind, stores:[id]} });
  sessionStorage.setItem(key, previous);
  const product = {...record,product:{...record.product,skcs:[{...record.product.skcs[0],imageUrl:"https://example.org/image.jpg"}]}};
  const order = {storeId:id,syncId:id,id:"order-a",observedAt:record.observedAt,order:{id:"order-a",site:"shein-us",status:2,stockMode:null,type:null,tag:null,reasons:[],items:[],packages:[],amount:null,supplyCost:null,createdAt:"",updatedAt:"",issuedAt:"",needDeliveryAt:"",handoverAt:"",expectedCollectAt:""}};
  const request = vi.fn(async (path:string) => Response.json({
    organizationId:"org-a", userId:"actor-a",
    data: path.endsWith("/capabilities")
      ? { historyReadOnly:true,available:true,runtimeReady:false,providerConfigured:false,canSync:false,kind,site:kind==="products"?"store-native":"shein-us",platformUrl:kind==="products"?"":"https://sellerhub.shein.com/" }
      : { items:[kind==="products"?product:order],next:"",summary:{total:1,active:0,offShelf:0,today:0,todayUnknown:0,pending:0,transit:0,exceptional:0,unknown:0},syncs:[],latest:[],complete:false },
  }));
  vi.stubGlobal("fetch",request);
  const {container} = renderPage(kind);
  expect(await screen.findByText(kind==="products"?"Sample Shoe":"order-a")).toBeVisible();
  expect(screen.getByText(/仅查看已保存/)).toBeVisible();
  expect(screen.getByLabelText("平台")).toHaveValue("shein");
  expect(screen.getByLabelText("平台")).toBeDisabled();
  expect(vi.mocked(listWorkbenchStores)).toHaveBeenLastCalledWith(expect.objectContaining({platform:"shein"}),"org-a",expect.anything());
  if (kind==="orders") expect(screen.getByText(/Shopify 商品授权/)).toBeVisible();
  expect(screen.queryByRole("button",{name:/同步|回执|物流/})).not.toBeInTheDocument();
  if (kind==="products") {
    await userEvent.click(screen.getByRole("button",{name:"查看已保存规格"}));
    expect(await screen.findByText("SKU sku-a")).toBeVisible();
  }
  expect(container.querySelector("img, a[href^='https://']")).toBeNull();
  expect(request.mock.calls.map(([path])=>path)).toEqual([`/api/workbench/store-observations/${kind}/capabilities`,`/api/workbench/store-observations/${kind}?limit=20`]);
  expect(sessionStorage.getItem(key)).toBe(previous);
});

it("does not advertise order synchronization before its capability is known", () => {
  context.permissions = ["workbench.store.orders.read"];
  vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>(() => {})));
  renderPage("orders", true);
  expect(screen.queryByRole("button", {name: "同步订单"})).not.toBeInTheDocument();
  expect(screen.queryByText(/同步最近 30 天/)).not.toBeInTheDocument();
});

it("isolates historical reads from prior full-mode capabilities, data and commands", async () => {
  context.storeObservationsHistoryReadOnly = true;
  const client = new QueryClient({defaultOptions:{queries:{retry:false,staleTime:Infinity}}});
  const prefix = ["store-observations","org-a","actor-a","products","member-a"];
  const fullCaps = { available:true,runtimeReady:true,providerConfigured:true,canSync:true,kind:"products",site:"store-native",platformUrl:"" };
  const summary = {total:1,active:0,offShelf:0,today:0,todayUnknown:0,pending:0,transit:0,exceptional:0,unknown:0};
  const old = {...record,product:{...record.product,skcs:[{...record.product.skcs[0],title:"FULL cache only"}]}};
  client.setQueryData([...prefix,"capabilities",context.permissions],fullCaps);
  client.setQueryData([...prefix,"list","limit=20",context.permissions],{items:[old],next:"",summary,syncs:[],latest:[],complete:true});
  const saved = JSON.stringify({key:id,input:{kind:"products",stores:[id]}});
  sessionStorage.setItem("store-observations:org-a:actor-a:products",saved);
  const reads=vi.fn(async(path:string)=>{
    const data = path.endsWith("/capabilities")
      ? {...fullCaps,historyReadOnly:true,runtimeReady:false,providerConfigured:false,canSync:false}
      : {items:[record],next:"",summary,syncs:[],latest:[],complete:false};
    if(!path.endsWith("/capabilities") && !path.endsWith("/products?limit=20")) throw Error("unexpected read");
    return Response.json({organizationId:"org-a",userId:"actor-a",data});
  });
  vi.stubGlobal("fetch",reads);
  render(<QueryClientProvider client={client}><ObservationPage kind="products"/></QueryClientProvider>);
  expect(screen.queryByText("FULL cache only")).not.toBeInTheDocument();
  expect(screen.queryByRole("button",{name:"同步商品"})).not.toBeInTheDocument();
  expect(await screen.findByText("Sample Shoe")).toBeVisible();
  expect(screen.getByText(/仅查看已保存/)).toBeVisible();
  expect(screen.queryByRole("button",{name:/同步|回执|物流/})).not.toBeInTheDocument();
  expect(reads.mock.calls.map(([path])=>path)).toEqual(["/api/workbench/store-observations/products/capabilities","/api/workbench/store-observations/products?limit=20"]);
  expect(sessionStorage.getItem("store-observations:org-a:actor-a:products")).toBe(saved);
});

const lastShop = {
  id, name: "最后一家店", platform: "shein", region: "US", externalStoreId: "",
  recordStatus: "active", serviceStatus: "active", connectionStatus: "connected", version: 1,
  serviceStartedAt: record.observedAt, serviceExpiresAt: "2026-11-01T01:00:00Z",
  createdAt: record.observedAt, updatedAt: record.observedAt,
} as const;
function directoryPage(page: number, total = 501) {
  const items = Array.from({length: Math.min(100,total-(page-1)*100)}, (_,index) => page===6 ? lastShop : {
    ...lastShop, name: "第一批 "+index, id: "88888888-8888-4888-8888-"+String(page*100+index).padStart(12,"0"),
  });
  return {items, pagination:{total, page, pageSize:100}};
}
it("never syncs an oversized directory or a visible page as the full selection; sends only store 501",async()=>{
  for(let page=1;page<=6;page++) vi.mocked(listWorkbenchStores).mockResolvedValueOnce(directoryPage(page));
  const fetcher = baseFetch();
  vi.stubGlobal("fetch",fetcher);
  const user=userEvent.setup();
  renderPage();
  const sync = await screen.findByRole("button",{name:"同步商品"});
  await screen.findByText(/超过 500 家/);
  expect(sync).toBeDisabled();
  await user.selectOptions(screen.getByLabelText("平台"),"shein");
  for(let page=1;page<=5;page++) {
    const next=await screen.findByRole("button",{name:"下一页店铺"});
    await waitFor(()=>expect(next).toBeEnabled());
    expect(sync).toBeDisabled();
    await user.click(next);
  }
  await screen.findByRole("option",{name:lastShop.name});
  expect(sync).toBeDisabled();
  expect(fetcher.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
  await user.selectOptions(screen.getByLabelText("店铺"),id);
  await waitFor(()=>expect(sync).toBeEnabled());
  await user.click(sync);
  const writes=()=>fetcher.mock.calls.filter(([,init])=>init?.method==="POST");
  await waitFor(()=>expect(writes()).toHaveLength(1));
  expect(JSON.parse(writes()[0][1].body).stores).toEqual([id]);
});
it.each(["?storeId=", "?storeId=bad", "?storeId="+id+"&storeId="+id])("does not widen an invalid single-store link %s",async search=>{
  route.search=search;
  vi.stubGlobal("fetch",baseFetch());
  renderPage("orders");
  expect(await screen.findByText(/店铺范围无效/)).toBeVisible();
  expect(fetch).not.toHaveBeenCalled();
});
it.each(["active","disabled"] as const)("checks the selected shop off-page before enabling sync (%s)",async recordStatus=>{
  route.search="?storeId="+id;
  vi.mocked(listWorkbenchStores).mockResolvedValueOnce(directoryPage(1));
  vi.mocked(getWorkbenchStore).mockResolvedValueOnce({...lastShop, recordStatus});
  const fetcher = baseFetch();
  vi.stubGlobal("fetch",fetcher);
  renderPage();
  await waitFor(()=>expect(getWorkbenchStore).toHaveBeenCalledWith(id,"org-a",expect.anything()));
  const button = await screen.findByRole("button",{name:"同步商品"});
  if(recordStatus==="active"){
    expect(await screen.findByRole("option",{name:lastShop.name})).toBeInTheDocument();
    expect(screen.getByLabelText("店铺")).toHaveValue(id);
    expect(button).toBeEnabled();
  }else{
    await screen.findByText(/指定店铺暂不可用/);
    expect(button).toBeDisabled();
  }
  expect(fetcher.mock.calls.some(([path])=>path.includes("/products?")&&!path.includes("storeId="+id))).toBe(false);
  expect(fetcher.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it("uses all five authorized pages for a bounded platform sync, not just the first or last page",async()=>{
  const pages = [1,2,3,4,5].map(page=>directoryPage(page,500));
  for(const page of pages) vi.mocked(listWorkbenchStores).mockResolvedValueOnce(page);
  const fetcher = baseFetch();
  vi.stubGlobal("fetch",fetcher);
  const user=userEvent.setup();
  renderPage();
  await user.selectOptions(await screen.findByLabelText("平台"),"shein");
  const sync = await screen.findByRole("button",{name:"同步商品"});
  await waitFor(()=>expect(sync).toBeEnabled());
  await user.click(sync);
  const calls = ()=>fetcher.mock.calls.filter(([,init])=>init?.method==="POST");
  await waitFor(()=>expect(calls()).toHaveLength(1));
  expect(JSON.parse(calls()[0][1].body).stores).toEqual(pages.flatMap(page=>page.items.map(shop=>shop.id)));
});
it("blocks a platform-wide sync if the five-page directory changes during enumeration",async()=>{
  vi.mocked(listWorkbenchStores).mockResolvedValueOnce(directoryPage(1,500)).mockResolvedValueOnce(directoryPage(2,499));
  vi.stubGlobal("fetch",baseFetch());
  renderPage();
  await screen.findByText(/店铺列表暂不可用/);
  expect(screen.getByRole("button",{name:"同步商品"})).toBeDisabled();
});

it("drops the previous list and open detail after an off-page store recheck fails",async()=>{
  const first=directoryPage(1);
  first.items[0]=lastShop;
  vi.mocked(listWorkbenchStores).mockResolvedValueOnce(first).mockResolvedValueOnce(directoryPage(2));
  vi.mocked(getWorkbenchStore).mockRejectedValueOnce(new Error("forbidden"));
  const fetcher=baseFetch(), original=fetcher.getMockImplementation()!;
  fetcher.mockImplementation((path:string,init?:RequestInit)=>path.includes("/records/")?
    Promise.resolve(Response.json({organizationId:"org-a",userId:"actor-a",data:record})):original(path,init));
  vi.stubGlobal("fetch",fetcher);
  const user=userEvent.setup();
  renderPage();
  await screen.findByRole("option",{name:lastShop.name});
  await user.selectOptions(screen.getByLabelText("店铺"),id);
  await user.click(await screen.findByRole("button",{name:"查看详情"}));
  await screen.findByRole("dialog");
  await user.click(screen.getByRole("button",{name:"下一页店铺"}));
  await screen.findByText(/指定店铺暂不可用/);
  expect(screen.queryAllByText("Sample Shoe")).toHaveLength(0);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.getByRole("button",{name:"同步商品"})).toBeDisabled();
  expect(fetcher.mock.calls.some(([path])=>path.includes("/products?")&&!path.includes("storeId="+id))).toBe(false);
});
