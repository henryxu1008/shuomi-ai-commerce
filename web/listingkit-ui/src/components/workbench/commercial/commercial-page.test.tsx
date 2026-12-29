import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { commercialOverviewFixture } from "@/test/fixtures/commercial-overview";
import { commercialResourcesFixture } from "@/test/fixtures/commercial-resources";
import { CommercialPage, type PageKind } from "./commercial-page";
vi.mock("./wallet-topup", () => ({ WalletTopUpEntry: () => <button disabled>充值钱包</button>, TopUpPaymentPanel: () => <section>充值订单</section> }));
const storage=vi.hoisted(()=>({getStorageSummary:vi.fn(),getStorageOffers:vi.fn()}));
const readOwnedModelUsage=vi.hoisted(()=>vi.fn());
vi.mock("@/lib/api/storage-capacity",async original=>({...await original<typeof import("@/lib/api/storage-capacity")>(),...storage}));

const state = vi.hoisted(() => ({ context: {} as Record<string, unknown>, read: vi.fn(), resources: vi.fn(), offers: vi.fn(), wallet: vi.fn(), entries: vi.fn(), orders: vi.fn(), summary: vi.fn(), detail: vi.fn(), events: vi.fn() }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => state.context }));
vi.mock("@/lib/api/commercial", async (original) => ({ ...await original<typeof import("@/lib/api/commercial")>(), getCommercialOverview: state.read }));
vi.mock("@/lib/api/commercial-billing", async (original) => ({ ...await original<typeof import("@/lib/api/commercial-billing")>(), getCommercialResources: state.resources, getCommercialWallet: state.wallet, getCommercialWalletEntries: state.entries, getCommercialOrders: state.orders, getCommercialOrderSummary: state.summary, getCommercialOrder: state.detail }));
vi.mock("@/lib/api/resource-purchase", async original => ({...await original<typeof import("@/lib/api/resource-purchase")>(),getResourceOffers:state.offers}));
vi.mock("@/lib/api/resource-events", async original => ({...await original<typeof import("@/lib/api/resource-events")>(),getResourceEvents:state.events,getOwnedModelUsage:readOwnedModelUsage}));
let client: QueryClient;
const tree = (page: PageKind = "entitlements", orderId?: string) => <QueryClientProvider client={client}><CommercialPage page={page} orderId={orderId} /></QueryClientProvider>;
function deferred<T>() { let resolve!: (v: T) => void; let reject!: (e: unknown) => void; const promise = new Promise<T>((r, j) => { resolve = r; reject = j; }); return { promise, resolve, reject }; }

function fixture(org="org-B"){const data=commercialOverviewFixture(org);if(data.store_services.state==="available")data.store_services.value.records=137;return data;}
beforeEach(()=>{sessionStorage.clear();state.context={user:{id:"reader"},effectiveOrganization:{id:"org-B",name:"企业乙"},roles:["listingkit_admin"], permissions: ["listingkit.admin.read","listingkit.admin.write","product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.agent.configure","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.knowledge.manage","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.store.delete","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.organization_member.manage","workbench.commercial.read","workbench.commercial.purchase","workbench.commercial.wallet_topup"],retry:vi.fn()};state.read.mockReset().mockResolvedValue(fixture());state.resources.mockReset().mockImplementation((_user,org)=>Promise.resolve(commercialResourcesFixture(org)));state.offers.mockReset().mockResolvedValue({organization_id:"org-B",items:[]});state.events.mockReset().mockResolvedValue({organization_id:"org-B",items:[],next_cursor:null});state.wallet.mockReset().mockResolvedValue({organization_id:"org-B",currency:"CNY",available_minor:"12000",reserved_minor:"0",debt_minor:"0",lifetime_topup_minor:"12000",lifetime_spend_minor:"0",version:"1",observed_at:"2026-09-23T10:00:00Z"});state.entries.mockReset().mockResolvedValue({organization_id:"org-B",items:[],next_cursor:""});state.orders.mockReset().mockResolvedValue({organization_id:"org-B",items:[],next_cursor:""});state.summary.mockReset().mockResolvedValue({organization_id:"org-B",currency:"CNY",from:"2026-08-24T10:00:00Z",until:"2026-09-23T10:00:00Z",spend_minor:"0",store_renewal_spend_minor:"0",ai_point_spend_minor:"0",data_row_spend_minor:"0",other_spend_minor:"0",observed_at:"2026-09-23T10:00:00Z"});client=new QueryClient({defaultOptions:{queries:{retry:false}}});});
beforeEach(()=>{storage.getStorageSummary.mockReset().mockImplementation(()=>new Promise(()=>{}));storage.getStorageOffers.mockReset();});
afterEach(()=>{cleanup();client.clear();sessionStorage.clear();});
it("labels owned model timestamps as UTC and uses the same time format as deductions",async()=>{
  const timestamp="2026-11-18T08:06:35.123456Z";
  readOwnedModelUsage.mockResolvedValueOnce({organization_id:"org-B",items:[{
    invocation_id:"owned-1",started_at:timestamp,purpose:"aiworkbench_chat_plan",model:"gpt-5.4-mini-2026-03-17",
    status:"observed",input_tokens:20,output_tokens:10,
  }]});
  const user=userEvent.setup();
  render(tree("usage"));
  const owned=within(await screen.findByRole("region",{name:"企业自有渠道用量"}));
  await user.click(owned.getByRole("button",{name:"查看自有渠道用量"}));
  const row=await owned.findByRole("row",{name:/输入 20 · 输出 10 Token/});
  expect(owned.getByRole("columnheader",{name:"时间（UTC）"})).toBeVisible();
  expect(within(row).getByText("2026-11-18 08:06:35")).toHaveAttribute("datetime",timestamp);
});
it("shows Chat and product vision purposes per owned invocation without guessing from the selected model", async () => {
  const call = { started_at: "2026-11-18T08:06:35Z", purpose: "aiworkbench_chat_plan", model: "same-model" };
  readOwnedModelUsage.mockResolvedValueOnce({
    organization_id: "org-B", next_cursor: null,
    items: [
      { ...call, invocation_id: "1", usage_purpose: "chat_reply", status: "observed", input_tokens: 0, output_tokens: 0 },
      { ...call, invocation_id: "2", usage_purpose: "chat_planning", status: "not_sent" },
      { ...call, invocation_id: "3", purpose: "commerce.goal.decision", usage_purpose: "commerce_goal", status: "unknown" },
      { ...call, invocation_id: "4", status: "unknown" },
      { ...call, invocation_id: "5", purpose: "commerce.goal.decision", usage_purpose: "chat_reply", status: "observed", input_tokens: 14, output_tokens: 7 },
      { ...call, invocation_id: "6", purpose: "commerce.goal.decision", status: "unknown" },
      { ...call, invocation_id: "7", purpose: "product.image.analysis", status: "observed", input_tokens: 250, output_tokens: 50 },
      { ...call, invocation_id: "8", purpose: "product.own.intake.generate", status: "unknown" },
    ],
  });
  const user = userEvent.setup();
  render(tree("usage"));
  const owned = within(await screen.findByRole("region", { name: "企业自有渠道用量" }));
  await user.click(owned.getByRole("button", { name: "查看自有渠道用量" }));
  const rows = within(await owned.findByRole("table")).getAllByRole("row");
  expect(rows[1]).toHaveTextContent("普通聊天same-model输入 0 · 输出 0 Token");
  expect(rows[2]).toHaveTextContent("聊天规划same-model未发送");
  expect(rows[3]).toHaveTextContent("经营任务same-model用量待核实");
  expect(within(rows[4]).getByRole("cell", { name: "聊天" })).toBeVisible();
  expect(rows[5]).toHaveTextContent("普通聊天same-model输入 14 · 输出 7 Token");
  expect(within(rows[6]).getByRole("cell", { name: "聊天" })).toBeVisible();
  expect(rows[7]).toHaveTextContent("商品图片分析same-model输入 250 · 输出 50 Token");
  expect(rows[8]).toHaveTextContent("自有商品录入same-model用量待核实");
});
it("applies usage categories and dates, tracks previous pages, and preserves filters on refresh", async () => {
  state.events.mockImplementation(async (_user, org, filters) => ({
    organization_id: org,
    items: [],
    next_cursor: !filters.cursor ? "second-page" : null,
  }));
  const user = userEvent.setup();
  render(tree("usage"));
  const deductions = await screen.findByRole("button", { name: "实际扣除" });
  expect(deductions).toHaveAttribute("aria-pressed", "true");
  await waitFor(() => expect(state.events).toHaveBeenLastCalledWith(
    "reader", "org-B", { deductionsOnly: true, cursor: undefined }, expect.any(AbortSignal),
  ));
  const ai = await screen.findByRole("button", { name: "AI 点数" });
  await user.click(ai);
  await waitFor(() => expect(state.events).toHaveBeenLastCalledWith("reader", "org-B", {
    deductionsOnly: true, resourceType: "ai_point", cursor: undefined,
  }, expect.any(AbortSignal)));
  expect(ai).toHaveAttribute("aria-pressed", "true");

  const start = screen.getByLabelText("开始日期（UTC）");
  await user.type(start, "2026-11-15");
  await user.click(screen.getByRole("button", { name: "筛选" }));
  const dates = { deductionsOnly: true, resourceType: "ai_point", from: "2026-11-15T00:00:00.000Z" };
  await waitFor(() => expect(state.events).toHaveBeenLastCalledWith(
    "reader", "org-B", { ...dates, cursor: undefined, until: undefined }, expect.any(AbortSignal),
  ));

  await user.click(await screen.findByRole("button", { name: "下一页" }));
  await waitFor(() => expect(state.events).toHaveBeenLastCalledWith(
    "reader", "org-B", { ...dates, cursor: "second-page", until: undefined }, expect.any(AbortSignal),
  ));
  await user.click(await screen.findByRole("button", { name: "上一页" }));
  await waitFor(() => expect(state.events).toHaveBeenLastCalledWith(
    "reader", "org-B", { ...dates, cursor: undefined, until: undefined }, expect.any(AbortSignal),
  ));
  const refreshed = deferred<unknown>();
  state.events.mockReturnValueOnce(refreshed.promise);
  await user.click(screen.getByRole("button", { name: "刷新数据" }));
  expect(await screen.findByRole("status")).toHaveTextContent("正在读取用量明细");
  expect(start).toHaveValue("2026-11-15");
  expect(ai).toHaveAttribute("aria-pressed", "true");
  await act(async () => refreshed.resolve({ organization_id: "org-B", items: [], next_cursor: null }));
  expect(await screen.findByText("暂无符合条件的扣除记录。")).toBeVisible();

  const all = screen.getByRole("button", { name: "全部变动" });
  await user.click(all);
  const allDates = { ...dates, deductionsOnly: false, until: undefined };
  await waitFor(() => expect(state.events).toHaveBeenLastCalledWith(
    "reader", "org-B", { ...allDates, cursor: undefined }, expect.any(AbortSignal),
  ));
  expect(all).toHaveAttribute("aria-pressed", "true");
  expect(start).toHaveValue("2026-11-15");
  expect(ai).toHaveAttribute("aria-pressed", "true");
  await user.click(await screen.findByRole("button", { name: "下一页" }));
  await waitFor(() => expect(state.events).toHaveBeenLastCalledWith(
    "reader", "org-B", { ...allDates, cursor: "second-page" }, expect.any(AbortSignal),
  ));
  await user.click(deductions);
  await waitFor(() => expect(state.events).toHaveBeenLastCalledWith(
    "reader", "org-B", { ...dates, cursor: undefined, until: undefined }, expect.any(AbortSignal),
  ));
});
it("preserves applied order fields after the normal pending remount",async()=>{
 const pending=deferred<unknown>();state.orders.mockResolvedValueOnce({organization_id:"org-B",items:[],next_cursor:""}).mockReturnValueOnce(pending.promise);
 render(tree("orders"));await userEvent.type(await screen.findByLabelText("搜索订单"),"AI");await userEvent.selectOptions(screen.getByLabelText("订单状态"),"FULFILLED");await userEvent.click(screen.getByRole("button",{name:"筛选"}));
 await act(async()=>pending.resolve({organization_id:"org-B",items:[],next_cursor:""}));
 expect(await screen.findByLabelText("搜索订单")).toHaveValue("AI");expect(screen.getByLabelText("订单状态")).toHaveValue("FULFILLED");
});
it("reuses the enterprise storage projection as a read-only entitlement",async()=>{
 state.context.storageCapacityAvailable=true;
 storage.getStorageSummary.mockResolvedValueOnce({organization_id:"org-B",summary:{more_lots:false,base_bytes:"5368709120",quota_bytes:"59055800320",occupied_bytes:"0",reserved_bytes:"0",remaining_bytes:"59055800320",overage_bytes:"0",categories:{},active_lots:[],observed_at:"2026-10-12T00:00:00Z"}});
 render(tree());const region=await screen.findByRole("region",{name:"企业存储容量"});expect(await within(region).findAllByText("55.00 GiB")).toHaveLength(2);expect(within(region).queryByRole("button",{name:"购买扩容包"})).not.toBeInTheDocument();expect(storage.getStorageSummary).toHaveBeenCalledWith("reader","org-B",expect.any(AbortSignal));expect(storage.getStorageOffers).not.toHaveBeenCalled();
});
it("shows only the current enterprise's read-only storage summary on the overview", async () => {
  state.context.storageCapacityAvailable = true;
  const previous = deferred<unknown>();
  storage.getStorageSummary.mockReturnValueOnce(previous.promise).mockResolvedValueOnce({
    organization_id: "org-C",
    summary: { quota_bytes: "5368709120", occupied_bytes: "1073741824", reserved_bytes: "1073741824", remaining_bytes: "3221225472", observed_at: "2026-12-01T09:30:00Z" },
  });
  const view = render(tree("overview"));
  await waitFor(() => expect(storage.getStorageSummary).toHaveBeenCalledTimes(1));
  const previousSignal = storage.getStorageSummary.mock.calls[0][2] as AbortSignal;

  state.context.effectiveOrganization = { id: "org-C", name: "企业丙" };
  state.read.mockResolvedValue(fixture("org-C"));
  view.rerender(tree("overview"));
  expect(await screen.findByText("3.00 GiB")).toBeVisible();
  expect(screen.getByText("总容量 5.00 GiB · 为上传、生成等操作暂留 1.00 GiB")).toBeVisible();
  expect(screen.getByRole("meter", { name: "企业存储占用比例" })).toHaveAttribute("value", "0.2");
  await act(async () => previous.resolve({
    organization_id: "org-B",
    summary: { quota_bytes: "59055800320", occupied_bytes: "0", reserved_bytes: "0", remaining_bytes: "59055800320" },
  }));
  expect(previousSignal.aborted).toBe(true);
  expect(storage.getStorageSummary).toHaveBeenLastCalledWith("reader", "org-C", expect.any(AbortSignal));
  expect(screen.queryByText("55.00 GiB", { exact: false })).not.toBeInTheDocument();
  expect(storage.getStorageOffers).not.toHaveBeenCalled();
  expect(state.wallet).not.toHaveBeenCalled();
});
it("separates an unavailable storage read from the overview's other resources", async () => {
  state.context.storageCapacityAvailable = true;
  storage.getStorageSummary.mockRejectedValueOnce({ code: "DEPENDENCY_UNAVAILABLE" });
  render(tree("overview"));
  expect(await screen.findByText("暂时无法读取存储容量")).toBeVisible();
  expect(screen.getByText("2 家生效中")).toBeVisible();
  expect(screen.queryByRole("meter")).not.toBeInTheDocument();
  expect(screen.queryByText("0.00 GiB")).not.toBeInTheDocument();
});
it.each([
  { enabled: false, permissions: ["workbench.commercial.read"] },
  { enabled: true, permissions: [] },
])("does not request storage without availability and CommercialRead (%j)", async ({ enabled, permissions }) => {
  state.context.storageCapacityAvailable = enabled;
  state.context.permissions = permissions;
  render(tree("overview"));
  expect(await screen.findByText("2 家生效中")).toBeVisible();
  expect(screen.queryByText("企业存储剩余容量")).not.toBeInTheDocument();
  expect(storage.getStorageSummary).not.toHaveBeenCalled();
});
it.each([false,undefined])("does not open storage entitlements when deployment availability is %s",async available=>{
 state.context.storageCapacityAvailable=available;render(tree());await screen.findByText("基础方案");
 expect(screen.queryByRole("region",{name:"企业存储容量"})).not.toBeInTheDocument();expect(screen.queryByText(/每企业默认 5 GiB/)).not.toBeInTheDocument();expect(storage.getStorageSummary).not.toHaveBeenCalled();
});
it("keeps resource reads independent of an unavailable store summary", async () => {
  state.read.mockRejectedValueOnce({ code: "DEPENDENCY_UNAVAILABLE" });
  render(tree());
  const points = await screen.findByRole("region", { name: "AI 点数余额" });
  expect(within(points).getByText("9,007,199,254.740993 点")).toBeVisible();
  expect(await screen.findByRole("alert")).toHaveTextContent("本次未取得基础方案");
  expect(screen.queryByText("AI Token 分配额度")).not.toBeInTheDocument();
});

it("keeps available storage visible and read-only when resource balances fail", async () => {
  state.context.storageCapacityAvailable = true;
  state.resources.mockRejectedValueOnce({ code: "DEPENDENCY_UNAVAILABLE" });
  storage.getStorageSummary.mockResolvedValueOnce({
    organization_id: "org-B",
    summary: {
      base_bytes: "5368709120", quota_bytes: "5368709120", occupied_bytes: "1073741824",
      reserved_bytes: "1073741824", remaining_bytes: "3221225472", overage_bytes: "0",
      categories: { product_media: "1073741824" }, active_lots: [], more_lots: false,
      observed_at: "2026-12-01T09:30:00Z",
    },
  });
  render(tree());
  const balances = within(screen.getByRole("region", { name: "企业资源余额" }));
  expect(await balances.findByRole("alert")).toHaveTextContent("资源服务暂不可用");
  const capacity = within(balances.getByRole("region", { name: "企业存储容量" }));
  expect(await capacity.findByText("3.00 GiB")).toBeVisible();
  expect(capacity.getByText("为上传、生成等操作暂留")).not.toBeVisible();
  await userEvent.setup().click(capacity.getByText("查看容量明细"));
  expect(capacity.getByText("为上传、生成等操作暂留")).toBeVisible();
  expect(capacity.getByText("3.00 GiB")).toBeVisible();
  expect(capacity.queryByRole("button", { name: "购买扩容包" })).not.toBeInTheDocument();
  expect(storage.getStorageOffers).not.toHaveBeenCalled();
});

it("shows prices without purchase controls and links directly to each wallet resource",async()=>{
  state.offers.mockResolvedValue({organization_id:"org-B",items:[{
    offer_id:"points",product_kind:"AI_POINT",resource_type:"ai_point",currency:"CNY",
    unit_price_minor:"7",min_quantity:"1",max_quantity:"1000",pricing_version:"v1",
  }]});
  render(tree("options"));
  expect(await screen.findByText("¥0.07 / 点")).toBeVisible();
  expect(screen.getByRole("link",{name:/AI 点数/})).toHaveAttribute("href","/workbench/plans/top-up#ai_point");
  expect(screen.getByRole("link",{name:/店铺服务/})).toHaveAttribute("href","/workbench/plans/top-up#store_renewal_period");
  expect(screen.getByRole("link",{name:/数据资源/})).toHaveAttribute("href","/workbench/plans/top-up#data_row");
  expect(screen.queryByRole("textbox",{name:"购买数量"})).not.toBeInTheDocument();
  expect(screen.queryByRole("link",{name:/企业存储/})).not.toBeInTheDocument();
  expect(state.offers).toHaveBeenCalledWith("reader","org-B",expect.any(AbortSignal));
  expect(state.wallet).not.toHaveBeenCalled();
  expect(state.read).not.toHaveBeenCalled();
});

it("keeps the purchase section available when wallet history cannot be read",async()=>{
  state.entries.mockRejectedValue({code:"DEPENDENCY_UNAVAILABLE"});
  render(tree("top-up"));
  expect(await screen.findByRole("region",{name:"AI 点数购买"})).toBeVisible();
  expect(await screen.findByRole("alert")).toHaveTextContent("账单服务暂不可用");
});
it("uses the storage offer on the price page and directs purchase to the wallet",async()=>{
  state.context.storageCapacityAvailable=true;
  storage.getStorageOffers.mockResolvedValue({organization_id:"org-B",items:[{unit_price_minor:"1990"}]});
  render(tree("options"));
  expect(await screen.findByText("¥19.90 / 扩容包")).toBeVisible();
  expect(screen.getByRole("link",{name:/企业存储/})).toHaveAttribute("href","/workbench/plans/top-up#enterprise-storage");
  expect(screen.queryByRole("button",{name:"购买扩容包"})).not.toBeInTheDocument();
  expect(storage.getStorageSummary).not.toHaveBeenCalled();
});

it("mounts the existing storage purchase at the wallet destination only when enabled",async()=>{
  state.context.storageCapacityAvailable=true;
  render(tree("top-up"));
  const purchase=await screen.findByRole("region",{name:"企业存储容量"});
  expect(purchase.closest("#enterprise-storage")).not.toBeNull();
  expect(within(purchase).getByRole("button",{name:"购买扩容包"})).toBeDisabled();
  expect(storage.getStorageSummary).toHaveBeenCalledWith("reader","org-B",expect.any(AbortSignal));
});
it("does not render late resource prices after an enterprise switch",async()=>{
  const late=deferred<{organization_id:string;items:[]}>();
  state.offers.mockReturnValueOnce(late.promise);
  const view=render(tree("options"));
  await waitFor(()=>expect(state.offers).toHaveBeenCalledTimes(1));
  const signal=state.offers.mock.calls[0][2] as AbortSignal;
  state.context.effectiveOrganization={id:"org-C",name:"企业丙"};
  state.offers.mockResolvedValue({organization_id:"org-C",items:[]});
  view.rerender(tree("options"));
  expect(await screen.findAllByText("价格未配置")).toHaveLength(3);
  await act(async()=>late.resolve({organization_id:"org-B",items:[]}));
  expect(signal.aborted).toBe(true);
  expect(state.offers).toHaveBeenLastCalledWith("reader","org-C",expect.any(AbortSignal));
  expect(screen.queryByText(/当前有效企业|企业乙（org-B）|企业丙（org-C）/)).not.toBeInTheDocument();
});
it.each([
  ["PERMISSION_DENIED", "无查看权限"], ["AUTHENTICATION_REQUIRED", "登录已失效"],
  ["ORGANIZATION_ACCESS_REVOKED", "企业访问已撤销"], ["ORGANIZATION_CONTEXT_CHANGED", "企业上下文已变化"],
  ["DEPENDENCY_UNAVAILABLE", "商业数据依赖暂不可用"], ["DEADLINE_EXCEEDED", "商业数据读取超时"],
  ["INVALID_UPSTREAM_RESPONSE", "商业数据响应无效"],
])("hides prior success on refresh and displays safe %s without fallback", async (code, label) => {
  state.read.mockResolvedValueOnce(fixture()).mockRejectedValue({ code, message: "private SQL/token" });
  render(tree()); await screen.findByText("137 家");
  await userEvent.click(screen.getByRole("button", { name: "刷新数据" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(label);
  expect(screen.queryByText("137 家")).not.toBeInTheDocument();
  expect(screen.queryByText("基础方案")).not.toBeInTheDocument();
  expect(screen.queryByText(/private SQL/)).not.toBeInTheDocument();
});

it.each(["organization", "subject", "roles", "logout", "switching", "contextError"])("clears successful sensitive state immediately on %s", async (change) => {
  const view = render(tree()); await screen.findByText("137 家");
  state.read.mockReturnValue(new Promise(() => {}));
  if (change === "organization") state.context.effectiveOrganization = { id: "org-C", name: "企业丙" };
  if (change === "subject") state.context.user = { id: "other" };
  if (change === "roles") state.context.roles = ["listingkit_viewer"]; state.context.permissions = ["workbench.task.read","workbench.store.read","workbench.source_account.read","workbench.organization_member.read","workbench.commercial.read"];
  if (change === "logout") state.context.user = null;
  if (change === "switching") state.context.isSwitching = true;
  if (change === "contextError") state.context.error = { code: "DEPENDENCY_UNAVAILABLE" };
  view.rerender(tree());
  expect(screen.queryByText("137 家")).not.toBeInTheDocument();
  expect(screen.queryByText("9,007,199,254.740993 点")).not.toBeInTheDocument();
});

it.each(["success", "error"])("aborts old scope and drops late %s through A→B→A", async outcome => {
  const late = deferred<ReturnType<typeof commercialOverviewFixture>>(); state.read.mockReturnValueOnce(late.promise);
  const view = render(tree()); await waitFor(() => expect(state.read).toHaveBeenCalledTimes(1));
  const signal = state.read.mock.calls[0][1] as AbortSignal;
  state.context.effectiveOrganization = { id: "org-C", name: "企业丙" };
  state.read.mockResolvedValue(commercialOverviewFixture("org-C"));
  view.rerender(tree()); await screen.findByText("基础方案"); expect(signal.aborted).toBe(true);
  await act(async () => { if (outcome === "success") late.resolve(fixture()); else late.reject({ code: "DEADLINE_EXCEEDED" }); });
  expect(screen.queryByText("137 家")).not.toBeInTheDocument(); expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  state.context.effectiveOrganization = { id: "org-B", name: "企业乙" };
  state.read.mockResolvedValue(commercialOverviewFixture()); view.rerender(tree());
  await waitFor(() => expect(state.read).toHaveBeenCalledTimes(3));
  expect(screen.queryByText("137 家")).not.toBeInTheDocument();
});

it("aborts pending request on unmount and refresh discards its late data", async () => {
  const late = deferred<ReturnType<typeof commercialOverviewFixture>>(); state.read.mockReturnValueOnce(late.promise);
  const view = render(tree()); await waitFor(() => expect(state.read).toHaveBeenCalledTimes(1));
  const firstSignal = state.read.mock.calls[0][1] as AbortSignal;
  state.read.mockResolvedValue(commercialOverviewFixture());
  await userEvent.click(screen.getByRole("button", { name: "刷新数据" }));
  expect(await screen.findByText("基础方案")).toBeVisible(); expect(firstSignal.aborted).toBe(true);
  await act(async () => late.resolve(fixture()));
  expect(screen.queryByText("137 家")).not.toBeInTheDocument();
  const pending = deferred<ReturnType<typeof commercialOverviewFixture>>(); state.read.mockReturnValue(pending.promise);
  await userEvent.click(screen.getByRole("button", { name: "刷新数据" }));
  const lastSignal = state.read.mock.calls.at(-1)![1] as AbortSignal; view.unmount(); expect(lastSignal.aborted).toBe(true);
  await act(async () => pending.resolve(fixture()));
});
