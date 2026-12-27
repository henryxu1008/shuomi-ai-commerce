import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  render,
  screen,
  within,
  waitFor,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, afterEach, it, expect, vi } from "vitest";
import { ResourcePurchasePanel } from "./resource-purchase-panel";
import type {ResourceOffer} from "@/lib/api/resource-purchase";
import { commercialResourcesFixture } from "@/test/fixtures/commercial-resources";
const api = vi.hoisted(() => ({
  quote: vi.fn(),
  order: vi.fn(),
  readOrder: vi.fn(),
  resources: vi.fn(),
  wallet: vi.fn(),
}));
vi.mock("@/lib/api/resource-purchase", async (original) => ({
  ...(await original<typeof import("@/lib/api/resource-purchase")>()),
  createResourceQuote: api.quote,
  createResourceOrder: api.order,
}));
vi.mock("@/lib/api/commercial-billing", async (original) => ({
  ...(await original<typeof import("@/lib/api/commercial-billing")>()),
  getCommercialOrder: api.readOrder,
  getCommercialResources: api.resources,
  getCommercialWallet: api.wallet,
}));
const offer = {
  offer_id: "offer-1",
  product_kind: "AI_POINT" as const,
  resource_type: "ai_point" as const,
  currency: "CNY" as const,
  unit_price_minor: "7",
  min_quantity: "1",
  max_quantity: "1000",
  pricing_version: "synthetic-v1",
};
const quote = {
  quote_id: "quote-1",
  organization_id: "org-B",
  offer_id: "offer-1",
  product_kind: "AI_POINT" as const,
  resource_type: "ai_point" as const,
  resource_quantity: "10",
  currency: "CNY" as const,
  total_minor: "70",
  pricing_version: "synthetic-v1",
  expires_at: "2099-09-29T01:00:00Z",
  fingerprint: "frozen",
  created_at: "2099-09-29T00:00:00Z",
  amount_minor: "73",
  unit_price_minor: "7",
  remainder_minor: "3",
};
const order = {
  order_id: "order-1",
  organization_id: "org-B",
  kind: "RESOURCE_PURCHASE" as const,
  description: "Synthetic points",
  quote_id: "quote-1",
  currency: "CNY" as const,
  total_minor: "70",
  status: "FULFILLED" as const,
  items: [],
  product_kind: "AI_POINT" as const,
  created_at: "2026-09-29T00:00:00Z",
  updated_at: "2026-09-29T00:00:00Z",
};
let client: QueryClient;
function tree(org = "org-B", items:ResourceOffer[] = [offer], roles = ["workbench.commercial.purchase"]) {
  return (
    <QueryClientProvider client={client}>
      <ResourcePurchasePanel
        userId="actor"
        organizationId={org}
        organizationName="企业乙"
        permissions={roles}
        offers={{ organization_id: org, items }}
      />
    </QueryClientProvider>
  );
}
beforeEach(() => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", {
    configurable: true, writable: true, value(this: HTMLDialogElement) { this.open = true; },
  });
  Object.defineProperty(HTMLDialogElement.prototype, "close", {
    configurable: true, writable: true, value(this: HTMLDialogElement) { this.open = false; },
  });
  sessionStorage.clear();
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  api.quote.mockReset().mockResolvedValue(quote);
  api.order.mockReset().mockResolvedValue(order);
  api.readOrder.mockReset().mockResolvedValue(order);
  api.resources
    .mockReset()
    .mockResolvedValue(commercialResourcesFixture("org-B"));
  api.wallet.mockReset().mockResolvedValue({
    organization_id: "org-B",
    currency: "CNY",
    available_minor: "1000",
    reserved_minor: "0",
    debt_minor: "0",
    lifetime_topup_minor: "1000",
    lifetime_spend_minor: "0",
    version: "1",
    observed_at: order.created_at,
  });
});
afterEach(() => {
  cleanup();
  client.clear();
  sessionStorage.clear();
  vi.restoreAllMocks();
});

it("estimates the quantity price locally and only submits after confirming the formal quote", async () => {
  const showModal = vi.spyOn(HTMLDialogElement.prototype, "showModal").mockImplementation(function (this: HTMLDialogElement) { this.open = true; });
  vi.spyOn(HTMLDialogElement.prototype, "close").mockImplementation(function (this: HTMLDialogElement) { this.open = false; });
  api.quote.mockResolvedValue({ ...quote, amount_minor: undefined, unit_price_minor: undefined, remainder_minor: undefined });
  const user = userEvent.setup();
  render(tree("org-B", [offer]));

  const card = within(screen.getByRole("region", { name: "AI 点数购买" }));
  const quantity = card.getByRole("textbox", { name: "购买数量" });
  await user.clear(quantity);
  await user.type(quantity, "10");
  expect(card.getByText("预计总价 ¥0.70")).toBeVisible();
  expect(api.quote).not.toHaveBeenCalled();
  const buy = card.getByRole("button", { name: "购买" });
  await user.click(buy);
  const dialog = within(await screen.findByRole("dialog", { name: "确认购买" }));
  expect(showModal).toHaveBeenCalledOnce();
  expect(dialog.getByText("¥0.70")).toBeVisible();
  expect(api.quote).toHaveBeenCalledWith("actor", "org-B", offer.offer_id, { quantity: "10" }, expect.any(AbortSignal));
  expect(api.order).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "取消" }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(quantity).toHaveValue("10");
  expect(api.order).not.toHaveBeenCalled();
  await user.click(buy);
  const second = within(await screen.findByRole("dialog", { name: "确认购买" }));
  await user.click(second.getByRole("button", { name: "确认购买" }));
  expect(api.order).toHaveBeenCalledOnce();
  expect(await screen.findByText(/资源已到账/)).toBeVisible();
});

it("estimates whole units for a budget and blocks a budget below one unit", async () => {
  const user = userEvent.setup();
  render(tree("org-B", [offer]));
  const card = within(screen.getByRole("region", { name: "AI 点数购买" }));
  await user.selectOptions(card.getByRole("combobox", { name: "购买方式" }), "amount");
  const budget = card.getByRole("textbox", { name: "金额（元）" });
  await user.clear(budget);
  await user.type(budget, "0.73");
  expect(card.getByText("预计总价 ¥0.70 · 预计到账 10 点")).toBeVisible();
  await user.clear(budget);
  await user.type(budget, "0.01");
  expect(card.getByRole("button", { name: "购买" })).toBeDisabled();
  expect(card.queryByText(/预计总价/)).not.toBeInTheDocument();
  expect(api.quote).not.toHaveBeenCalled();
});

it("receives exactly three zero-price rows without requiring wallet balance",async()=>{
 const zero:ResourceOffer={...offer,offer_id:"zero-data",product_kind:"DATA_ROW",resource_type:"data_row",unit_price_minor:"0",settlement_mode:"ZERO_PRICE"};
 const zeroQuote={...quote,offer_id:zero.offer_id,product_kind:zero.product_kind,resource_type:zero.resource_type,resource_quantity:"3",total_minor:"0",settlement_mode:"ZERO_PRICE",amount_minor:undefined,unit_price_minor:undefined,remainder_minor:undefined};
 api.quote.mockResolvedValue(zeroQuote);api.order.mockResolvedValue({...order,product_kind:"DATA_ROW",total_minor:"0",settlement_mode:"ZERO_PRICE",items:[{order_item_id:"data-item",product_kind:"DATA_ROW",resource_type:"data_row",resource_quantity:"3",amount_minor:"0"}]});
 const balance=commercialResourcesFixture("org-B");api.resources.mockResolvedValue({...balance,resources:balance.resources.map(r=>r.resource_type==="data_row"?{...r,state:"recorded",available:"3",allocated:"0",reserved:"0",consumed:"0",debt:"0",updated_at:order.created_at}:r)});
 api.wallet.mockRejectedValue(new Error("wallet unavailable"));render(tree("org-B",[zero]));const user=userEvent.setup();const card=screen.getByRole("region",{name:"数据资源购买"});await user.clear(within(card).getByLabelText("购买数量"));await user.type(within(card).getByLabelText("购买数量"),"3");expect(within(card).queryByLabelText("购买方式")).toBeNull();await user.click(within(card).getByRole("button",{name:"领取"}));
 const confirmation=await screen.findByRole("dialog",{name:"确认领取"});await user.click(within(confirmation).getByRole("button",{name:"确认领取3条"}));expect(await screen.findByText(/资源已到账/)).toBeVisible();expect(api.order).toHaveBeenCalledOnce();
});
async function confirm() {
  const user = userEvent.setup();
  const region = await screen.findByRole("region", { name: "AI 点数购买" });
  await user.selectOptions(within(region).getByLabelText("购买方式"), "amount");
  await user.clear(within(region).getByLabelText("金额（元）"));
  await user.type(within(region).getByLabelText("金额（元）"), "0.73");
  await user.click(within(region).getByRole("button", { name: "购买" }));
  return {
    user,
    confirmation: await screen.findByRole("dialog", { name: "确认购买" }),
  };
}
it("reads the deducted wallet after fulfilled purchase and retains the order if wallet readback fails",async()=>{
 const wallet={organization_id:"org-B",currency:"CNY",available_minor:"930",reserved_minor:"0",debt_minor:"0",lifetime_topup_minor:"1000",lifetime_spend_minor:"70",version:"2",observed_at:order.created_at};
 api.wallet.mockResolvedValueOnce({...wallet,available_minor:"1000"}).mockRejectedValueOnce(new Error("read unavailable"));
 render(tree());const {user,confirmation}=await confirm();await user.click(within(confirmation).getByRole("button",{name:"确认购买"}));
 expect(await screen.findByText(/订单已完成，但余额回读尚未确认/)).toBeVisible();
 expect(api.order).toHaveBeenCalledOnce();expect(sessionStorage.length).toBeGreaterThan(0);
});
it("updates wallet cache with the deducted owner balance",async()=>{
 const previous=api.wallet.getMockImplementation()!;
 api.wallet.mockImplementation(async(...args)=>({...await previous(...args),available_minor:api.wallet.mock.calls.length===1?"1000":"930"}));
 render(tree());const {user,confirmation}=await confirm();await user.click(within(confirmation).getByRole("button",{name:"确认购买"}));
 await screen.findByText(/资源已到账/);
 expect(client.getQueryData<{available_minor:string}>(["workbench","org-B","commercial-wallet","actor","resource-purchase"])?.available_minor).toBe("930");
});
it("confirms exact server quantity, amount and remainder then reads resource balances", async () => {
  render(tree());
  const { user, confirmation } = await confirm();
  expect(within(confirmation).getByText("企业乙（org-B）")).toBeVisible();
  expect(within(confirmation).getByText("10 点")).toBeVisible();
  expect(within(confirmation).getByText("¥0.70")).toBeVisible();
  expect(within(confirmation).getByText(/¥0.03/)).toBeVisible();
  expect(api.quote).toHaveBeenCalledWith(
    "actor",
    "org-B",
    "offer-1",
    { amountMinor: "73" },
    expect.any(AbortSignal),
  );
  await user.click(
    within(confirmation).getByRole("button", { name: "确认购买" }),
  );
  expect(await screen.findByText(/资源已到账/)).toBeVisible();
  expect(api.resources).toHaveBeenCalledWith(
    "actor",
    "org-B",
    expect.any(AbortSignal),
  );
});
it("restores the original command after an unknown result without making another quote", async () => {
  api.order.mockRejectedValueOnce({ code: "DEADLINE_EXCEEDED" });
  const view = render(tree());
  const { user, confirmation } = await confirm();
  await user.click(
    within(confirmation).getByRole("button", { name: "确认购买" }),
  );
  expect(await screen.findByText(/结果尚未确认/)).toBeVisible();
  const key = api.order.mock.calls[0][3];
  expect(
    sessionStorage.getItem('resource-purchase.pending:["actor","org-B"]'),
  ).toContain(key);
  view.unmount();
  render(tree());
  const resume = await screen.findByRole("button", { name: "按原报价继续购买" });
  expect(resume).toHaveAccessibleDescription(/可能.*扣款/);
  expect(screen.queryByRole("button", { name: "查询原订单" })).toBeNull();
  await user.click(resume);
  expect(api.readOrder).not.toHaveBeenCalled();
  expect(await screen.findByText(/资源已到账/)).toBeVisible();
  expect(api.order.mock.calls[1][3]).toBe(key);
  expect(api.quote).toHaveBeenCalledTimes(1);
});
it("does not let a late old-enterprise response overwrite a persisted original operation", async () => {
  let complete: (v: typeof order) => void = () => {};
  api.order.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        complete = resolve;
      }),
  );
  const view = render(tree());
  const { user, confirmation } = await confirm();
  await user.click(
    within(confirmation).getByRole("button", { name: "确认购买" }),
  );
  await waitFor(() => expect(api.order).toHaveBeenCalledTimes(1));
  const original = sessionStorage.getItem(
    'resource-purchase.pending:["actor","org-B"]',
  );
  view.rerender(tree("org-C", []));
  complete(order);
  await waitFor(() =>
    expect((api.order.mock.calls[0][4] as AbortSignal).aborted).toBe(true),
  );
  expect(
    sessionStorage.getItem('resource-purchase.pending:["actor","org-B"]'),
  ).toBe(original);
  expect(api.resources).not.toHaveBeenCalled();
  expect(screen.queryByText(/资源已到账/)).not.toBeInTheDocument();
});
it("reads the returned resource order even when its number cannot be stored", async () => {
  const pendingKey = 'resource-purchase.pending:["actor","org-B"]';
  render(tree());
  const { user, confirmation } = await confirm();
  const save = Storage.prototype.setItem;
  const spy = vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, key, value) {
    if (key === pendingKey && JSON.parse(value).orderId) throw new DOMException("quota");
    save.call(this, key, value);
  });
  try {
    await user.click(within(confirmation).getByRole("button", { name: "确认购买" }));
    const query = await screen.findByRole("button", { name: "查询原订单" });
    expect(sessionStorage.getItem(pendingKey)).toContain("quote-1");
    expect(screen.queryByRole("button", { name: "按原报价继续购买" })).toBeNull();
    await user.click(query);
    expect(api.readOrder.mock.calls[0].slice(0,3)).toEqual(["actor","org-B","order-1"]);
    expect(api.order).toHaveBeenCalledTimes(1);
  } finally {
    spy.mockRestore();
  }
});

it("keeps the original order while readback is unavailable and fails closed on invalid recovery storage", async () => {
  api.resources.mockRejectedValue({ code: "DEPENDENCY_UNAVAILABLE" });
  const view = render(tree());
  const { user, confirmation } = await confirm();
  await user.click(
    within(confirmation).getByRole("button", { name: "确认购买" }),
  );
  expect(await screen.findByText(/余额回读尚未确认/)).toBeVisible();
  expect(
    sessionStorage.getItem('resource-purchase.pending:["actor","org-B"]'),
  ).toContain("order-1");
  expect(screen.queryByRole("button", { name: "按原报价继续购买" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "查询原订单" }));
  await waitFor(() => expect(api.readOrder).toHaveBeenCalledTimes(1));
  expect(api.readOrder.mock.calls[0].slice(0,3)).toEqual(["actor","org-B","order-1"]);
  expect(api.order).toHaveBeenCalledTimes(1);
  view.unmount();
  sessionStorage.setItem('resource-purchase.pending:["actor","org-B"]', "{bad");
  render(tree());
  expect(await screen.findByText(/原订单恢复信息无效/)).toBeVisible();
  expect(
    screen
      .getAllByRole("button", { name: "购买" })
      .every((button) => (button as HTMLButtonElement).disabled),
  ).toBe(true);
});
it("shows no configured price or purchase action for an empty catalog", async () => {
  render(tree("org-B", []));
  expect(screen.getAllByText("价格未配置")).toHaveLength(3);
  expect(api.quote).not.toHaveBeenCalled();
  expect(api.wallet).not.toHaveBeenCalled();
});

it("clears a cancelled 409 order through the actual client so a later purchase is possible", async () => {
  const actual = await vi.importActual<
    typeof import("@/lib/api/resource-purchase")
  >("@/lib/api/resource-purchase");
  api.order.mockImplementation(actual.createResourceOrder);
  const fetcher = vi
    .fn()
    .mockResolvedValue(
      Response.json(
        { ...order, status: "CANCELLED", failure_code: "INSUFFICIENT_FUNDS" },
        { status: 409 },
      ),
    );
  vi.stubGlobal("fetch", fetcher);
  try {
    render(tree());
    const { user, confirmation } = await confirm();
    await user.click(
      within(confirmation).getByRole("button", { name: "确认购买" }),
    );
    expect(await screen.findByText("企业钱包余额不足。")).toBeVisible();
    expect(
      sessionStorage.getItem('resource-purchase.pending:["actor","org-B"]'),
    ).toBeNull();
    expect(api.resources).not.toHaveBeenCalled();
    const region = screen.getByRole("region", { name: "AI 点数购买" });
    await user.click(within(region).getByRole("button", { name: "购买" }));
    expect(
      await screen.findByRole("dialog", { name: "确认购买" }),
    ).toBeVisible();
    expect(api.quote).toHaveBeenCalledTimes(2);
    expect(fetcher).toHaveBeenCalledTimes(1);
  } finally {
    vi.unstubAllGlobals();
  }
});
it("persists the original 409 reconciliation order through the actual client", async () => {
  const actual = await vi.importActual<
    typeof import("@/lib/api/resource-purchase")
  >("@/lib/api/resource-purchase");
  api.order.mockImplementation(actual.createResourceOrder);
  vi.stubGlobal(
    "fetch",
    vi
      .fn()
      .mockResolvedValue(
        Response.json(
          { ...order, status: "RECONCILIATION_REQUIRED" },
          { status: 409 },
        ),
      ),
  );
  try {
    render(tree());
    const { user, confirmation } = await confirm();
    await user.click(
      within(confirmation).getByRole("button", { name: "确认购买" }),
    );
    expect(
      await screen.findByText("正在核对原订单，请勿重新购买。"),
    ).toBeVisible();
    expect(
      sessionStorage.getItem('resource-purchase.pending:["actor","org-B"]'),
    ).toContain("order-1");
    expect(api.resources).not.toHaveBeenCalled();
    expect(api.quote).toHaveBeenCalledTimes(1);
  } finally {
    vi.unstubAllGlobals();
  }
});
