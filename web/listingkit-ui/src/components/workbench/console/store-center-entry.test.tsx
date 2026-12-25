import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { StoreCenterEntry } from "./store-center-entry";

const fixture = vi.hoisted(() => ({
  context: {
    user: { id: "user-a" },
    isLoading: false,
    isSwitching: false,
    selectionRequired: false,
    effectiveOrganization: { id: "org-a", permissions: [] as string[] },
    storeObservationsAvailable: true,
    error: null as unknown,
    blockingError: null as unknown,
    retry: vi.fn(),
  },
  fulfillment: { data: undefined as undefined | { available: boolean; addressConfigured?:boolean; realPlatformValidation?:"NOT_RUN" }, isFetching: false, isSuccess:false, isError:false,isFetchedAfterMount:false },
}));

vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => fixture.context }));
vi.mock("../fulfillment/fulfillment-navigation", () => ({
  useFulfillmentEntryCapability: () => fixture.fulfillment,
}));

beforeEach(() => {
  fixture.context.effectiveOrganization.permissions = ["workbench.store.read"];
  fixture.context.isSwitching = false;
  fixture.context.error = fixture.context.blockingError = null;
  fixture.context.retry.mockClear();
  fixture.fulfillment = { data: undefined, isFetching: false, isSuccess:false,isError:false,isFetchedAfterMount:false };
});
afterEach(cleanup);

function entryHrefs() {
  return within(screen.getByRole("region", { name: "核心业务入口" }))
    .getAllByRole("link").map(link => link.getAttribute("href"));
}

it("shows the available store entries in sidebar order", () => {
  fixture.context.effectiveOrganization.permissions.push(
    "workbench.supply.read", "workbench.store.products.read", "workbench.store.orders.read", "workbench.fulfillment.read",
  );
  fixture.fulfillment.data = { available: true };
  fixture.fulfillment.isSuccess=fixture.fulfillment.isFetchedAfterMount=true;
  render(<StoreCenterEntry listingAvailable />);
  expect(entryHrefs()).toEqual([
    "/workbench/stores",
    "/workbench/listing",
    "/workbench/store-products",
    "/workbench/store-orders",
    "/workbench/store-orders/fulfill?step=purchase",
  ]);
  expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
  expect(screen.getByRole("heading", { name: "店铺业务如何协同" })).toBeVisible();
  expect(screen.getByRole("heading", { name: "经营分析与 AI 任务" })).toBeVisible();
});

it("keeps the orders homepage for members who can view platform records", () => {
  fixture.context.effectiveOrganization.permissions.push("workbench.store.orders.read");
  fixture.fulfillment.data = { available: false };
  fixture.fulfillment.isSuccess=fixture.fulfillment.isFetchedAfterMount=true;
  render(<StoreCenterEntry listingAvailable />);
  expect(entryHrefs()).toEqual(["/workbench/stores", "/workbench/store-orders"]);
  expect(screen.getByText("查看平台订单、物流和异常。")).toBeVisible();
  expect(screen.queryByRole("link", { name: /采购管理/ })).not.toBeInTheDocument();
});

it("shows an authorized fulfillment entry without store observation permission", () => {
  fixture.context.effectiveOrganization.permissions = ["workbench.fulfillment.read"];
  fixture.fulfillment = { data: undefined, isFetching: true,isSuccess:false,isError:false,isFetchedAfterMount:false };
  const view = render(<StoreCenterEntry listingAvailable={false} />);
  expect(screen.getByRole("status")).toHaveTextContent("正在确认可用的业务入口");
  fixture.fulfillment = { data: { available: true }, isFetching: false,isSuccess:true,isError:false,isFetchedAfterMount:true };
  view.rerender(<StoreCenterEntry listingAvailable={false} />);
  expect(entryHrefs()).toEqual(["/workbench/store-orders", "/workbench/store-orders/fulfill?step=purchase"]);
  expect(screen.getByText("处理订单需求，跟进采购、装箱和发货准备。")).toBeVisible();
});

it("offers the listing entry alone and clears prior entries when the enterprise changes", () => {
  fixture.context.effectiveOrganization.permissions = ["workbench.supply.read"];
  const view = render(<StoreCenterEntry listingAvailable />);
  expect(entryHrefs()).toEqual(["/workbench/listing"]);
  fixture.context.isSwitching = true;
  view.rerender(<StoreCenterEntry listingAvailable />);
  expect(screen.queryByRole("link")).not.toBeInTheDocument();
  fixture.context.isSwitching = false;
  fixture.context.effectiveOrganization.permissions = [];
  view.rerender(<StoreCenterEntry listingAvailable />);
  expect(screen.getByRole("status")).toHaveTextContent("当前没有可用的店铺业务入口");
});

it.each(["error", "blockingError"] as const)("surfaces %s and allows context retry", key => {
  fixture.context[key] = new Error("context failed");
  render(<StoreCenterEntry listingAvailable={false} />);
  expect(screen.getByRole("alert")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "重试" }));
  expect(fixture.context.retry).toHaveBeenCalledOnce();
});

it("offers SHEIN draft preparation with only own-product read access", () => {
  fixture.context.effectiveOrganization.permissions = ["workbench.collection.read"];
  render(<StoreCenterEntry listingAvailable={false} productCollectionsAvailable />);
  expect(screen.getByRole("link", {name:"SHEIN 草稿准备"})).toHaveAttribute("href", "/workbench/listing/shein-drafts");
  expect(screen.queryByRole("link", {name:"进入刊登管理"})).not.toBeInTheDocument();
});

it("shows only the authorized preparation entry and does not expose purchase",()=>{
 fixture.context.effectiveOrganization.permissions=["workbench.fulfillment.read"];
 fixture.fulfillment={data:{available:false,addressConfigured:false,realPlatformValidation:"NOT_RUN"},isSuccess:true,isFetching:false,isError:false,isFetchedAfterMount:true};
 const view=render(<StoreCenterEntry listingAvailable={false}/>);
 expect(entryHrefs()).toEqual(["/workbench/store-orders"]);
 expect(screen.getByRole("heading",{name:"履约管理 · 待配置"})).toBeVisible();
 expect(screen.getByRole("link",{name:"查看履约配置要求"})).toBeVisible();
 expect(screen.queryByRole("link",{name:/采购管理/})).not.toBeInTheDocument();
 fixture.fulfillment.isError=true;fixture.fulfillment.isSuccess=false;
 view.rerender(<StoreCenterEntry listingAvailable={false}/>);
 expect(screen.queryByRole("link",{name:"查看履约配置要求"})).not.toBeInTheDocument();
});
