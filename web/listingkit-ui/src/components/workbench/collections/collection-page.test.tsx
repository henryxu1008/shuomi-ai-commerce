import { act, cleanup, render as renderWithProviders, screen, waitFor } from "@testing-library/react";
import { AppRouterContext, type AppRouterInstance } from "next/dist/shared/lib/app-router-context.shared-runtime";
import type { ReactElement } from "react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { CollectionAPIError, type CollectionIntent } from "@/lib/api/product-collection";
import { CollectionPage } from "./collection-page";
import { SupplyAPIError,type SupplyIntent } from "@/lib/api/supply-chain";

const state = vi.hoisted(() => ({ context: {} as Record<string, unknown>, list: vi.fn(), items: vi.fn(), mutate: vi.fn(), read: vi.fn(),readItem:vi.fn(),supplyWrite:vi.fn(),supplyRead:vi.fn(),replace:vi.fn() }));
const router: AppRouterInstance = {
  back: vi.fn(), forward: vi.fn(), refresh: vi.fn(), push: vi.fn(),
  replace: state.replace, prefetch: vi.fn(), bfcacheId: "collection-test",
};
function render(element: ReactElement) {
  return renderWithProviders(element, {
    wrapper: ({ children }) => <AppRouterContext.Provider value={router}>{children}</AppRouterContext.Provider>,
  });
}
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => state.context }));
vi.mock("@/lib/api/product-collection", async original => ({ ...await original<object>(), listCollectionBatches: state.list, listCollectionItems:state.items, listOwnProducts:state.items, mutateCollection: state.mutate, readCollectionOperation: state.read,readCollectionItem:state.readItem }));
vi.mock("@/lib/api/supply-chain",async original=>({...await original<object>(),supplyCommand:state.supplyWrite,readSupplyCommand:state.supplyRead}));
beforeEach(() => {
  state.context = { user: { id: "actor-a" }, effectiveOrganization: { id: "org-a" }, permissions: ["workbench.collection.manage"],
    pendingCollectionIntent: null, collectionIntentReady: true, setPendingCollectionIntent: (intent: CollectionIntent | null) => { state.context.pendingCollectionIntent = intent; return true; }, registerOrganizationSwitchGuard: () => () => {} };
  state.list.mockReset().mockResolvedValue({ items: [], total: 0 }); state.mutate.mockReset(); state.read.mockReset();
  state.items.mockReset().mockResolvedValue({ items: [], total: 0 });
  state.readItem.mockReset();
  state.replace.mockReset();
  state.context.pendingSupplyIntent=null;state.context.supplyIntentReady=true;state.context.setPendingSupplyIntent=(intent:SupplyIntent|null)=>{state.context.pendingSupplyIntent=intent;return true};
  state.supplyWrite.mockReset();state.supplyRead.mockReset();
});
afterEach(cleanup);

it("shows source amounts with unknown currency and keeps raw price JSON out of product text",async()=>{
 const item="550e8400-e29b-41d4-a716-446655440002";
 state.context.permissions=["workbench.collection.read"];
 state.readItem.mockResolvedValue({item:{id:item,source:{kind:"acquisition",productKey:"source",version:"1",publicationId:item}},sourceQuotes:{state:"available",publicationId:item,version:"1",prices:[{amount:"27.00",currency:null,minQuantity:"2"}]},product:{title:"来源资料",variants:[{source_id:"blue",attributes:[{name:"颜色",value:"蓝色"},{name:"source.price.fact",value:'{"amount":"28.00","currency":null}'},{name:"source.price.amount",value:"28.00"}]}]}});
 render(<CollectionPage initialItemId={item}/>);
 expect(await screen.findByRole("region",{name:"来源报价（参考）"})).toHaveTextContent("27.00 · 币种待确认 · 起订数量 2");
 const variant=screen.getByRole("group",{name:"规格 blue"});expect(variant).toHaveTextContent("来源金额 28.00 · 币种待确认");expect(variant).not.toHaveTextContent("source.price");
 expect(state.mutate).not.toHaveBeenCalled();
});
it.each(["unavailable","empty"])("keeps known product when quotes are %s",async stateValue=>{
 const item="550e8400-e29b-41d4-a716-446655440002";
 state.context.permissions=["workbench.collection.read"];
 state.readItem.mockResolvedValue({item:{id:item,source:{kind:"acquisition",productKey:"source",version:"1",publicationId:item}},sourceQuotes:stateValue==="empty"?{state:"available",publicationId:item,version:"1",prices:[]}:{state:"unavailable"},product:{title:"已保存商品"}});
 render(<CollectionPage initialItemId={item}/>);expect(await screen.findByText("已保存商品")).toBeInTheDocument();expect(screen.getByText(stateValue==="empty"?"本次未记录商品级报价，规格报价见规格资料。":"来源报价暂未能读取。")).toBeInTheDocument();expect(state.mutate).not.toHaveBeenCalled();
});

it("shows original images grouped by their exact saved source variant", async () => {
 const item="550e8400-e29b-41d4-a716-446655440002";
 state.context.permissions=["workbench.collection.read"];
 state.readItem.mockResolvedValue({item:{id:item,source:{kind:"acquisition",productKey:"source",version:"7",publicationId:"saved-publication"}},product:{title:"两规格商品",variants:[
  {source_id:"blue-s",attributes:[{name:"颜色",value:"蓝色"},{name:"尺码",value:"S"}],images:[{url:"https://cbu01.alicdn.com/blue.jpg",role:"source"}]},
  {source_id:"red-m",attributes:[{name:"颜色",value:"红色"}],images:[{url:"https://cbu01.alicdn.com/red.jpg",role:"source"}]},
  {source_id:"empty",attributes:[],images:[]},
 ]}});
 render(<CollectionPage initialItemId={item} />);
 const blue = await screen.findByRole("group",{name:/blue-s/});
 const red = screen.getByRole("group",{name:/red-m/});
 await userEvent.click(blue.querySelector('summary')!); await userEvent.click(red.querySelector('summary')!);
 expect(blue).toHaveTextContent("颜色：蓝色"); expect(blue).toHaveTextContent("尺码：S");
 expect(blue.querySelector('img')).toHaveAttribute("src",`/api/image-proxy?url=${encodeURIComponent("https://cbu01.alicdn.com/blue.jpg")}`);
 expect(red.querySelector('img')).toHaveAttribute("src",`/api/image-proxy?url=${encodeURIComponent("https://cbu01.alicdn.com/red.jpg")}`);
 const empty = screen.getByRole("group",{name:/empty/}); await userEvent.click(empty.querySelector('summary')!);
 await waitFor(()=>expect(empty).toHaveTextContent("未记录规格图片"));
 expect(state.mutate).not.toHaveBeenCalled();
});

it("shows the observed Amazon scope and explicit parent without claiming the complete family",async()=>{
 const item="550e8400-e29b-41d4-a716-446655440002";
 state.context.permissions=["workbench.collection.read"];
 state.readItem.mockResolvedValue({item:{id:item,source:{kind:"amazon_data",productKey:"amazon-private",version:"1",publicationId:item}},product:{title:"Amazon selected product",sources:[{platform:"amazon",source_id:"B012345678",metadata:{observation:JSON.stringify({scope:"partial_family",parentASIN:"B012345679"})}}]}});
 render(<CollectionPage initialItemId={item}/>);
 expect(await screen.findByText(/仅观察到部分规格/)).toBeInTheDocument();
 expect(screen.getByText(/来源父 ASIN：B012345679/)).toBeInTheDocument();
 expect(state.mutate).not.toHaveBeenCalled();
});
it.each([
 [JSON.stringify({scope:"selected_product",parentASIN:null}),"仅观察到当前已选商品，不代表完整规格族。"],
 [JSON.stringify({scope:"complete_family",parentASIN:null}),"来源观察范围无法识别，可下载原始资料查看。"],
 ["not JSON","来源观察范围无法识别，可下载原始资料查看。"],
])("limits the saved Amazon observation display for %s",async(observation,message)=>{
 const item="550e8400-e29b-41d4-a716-446655440002";
 state.context.permissions=["workbench.collection.read"];
 state.readItem.mockResolvedValue({item:{id:item,source:{kind:"amazon_data",productKey:"amazon-private",version:"1",publicationId:item}},product:{sources:[{platform:"amazon",source_id:"B012345678",metadata:{observation}}]}});
 render(<CollectionPage initialItemId={item}/>);
 expect(await screen.findByText(message)).toBeInTheDocument();
 expect(screen.queryByText(/来源父 ASIN/)).not.toBeInTheDocument();
 expect(state.mutate).not.toHaveBeenCalled();
});

it.each(["batches", "own", "batch-items"])("completes empty and repeated keyword searches in %s without mutations", async view => {
  const batch = "550e8400-e29b-41d4-a716-446655440000";
  const entry = { id: batch, name: "可读取的批次", kind: "manual", revision: 1, count: 1, createdAt: "2026-10-08T00:00:00Z" };
  state.list.mockResolvedValue({ items: [entry], total: 1 });
  state.items.mockResolvedValue({ items: [{ id: "550e8400-e29b-41d4-a716-446655440001", batchId: batch, title: "可读取的商品", source: { kind: "own" }, revision: 1, createdAt: entry.createdAt }], total: 1 });
  const read = view === "batches" ? state.list : state.items;
  const title = view === "batches" ? entry.name : "可读取的商品";
  render(<CollectionPage initialView={view === "own" ? "own" : "batches"} initialBatchId={view === "batch-items" ? batch : undefined} />);
  await screen.findByText(title);
  await userEvent.click(screen.getByRole("button", { name: "搜索" }));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
  await screen.findByText(title);
  const input = screen.getByRole("textbox", { name: view === "batches" ? "搜索批次名称" : "搜索商品名称或标识" });
  await userEvent.type(input, "测试");
  await userEvent.click(screen.getByRole("button", { name: "搜索" }));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(3));
  await screen.findByText(title);
  await userEvent.click(screen.getByRole("button", { name: "搜索" }));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(4));
  await screen.findByText(title);
  expect(screen.queryByText("正在读取商品资料…")).not.toBeInTheDocument();
  expect(state.mutate).not.toHaveBeenCalled(); expect(state.supplyWrite).not.toHaveBeenCalled();
});

it("keeps the own product count hidden while switching lists", async () => {
  state.list.mockResolvedValue({ items: [], total: 3 });
  state.items.mockImplementation(() => new Promise(() => {}));
  render(<CollectionPage />);
  await screen.findByText("共 3 个批次");
  await userEvent.click(screen.getByRole("tab", { name: "自有商品库" }));
  expect(screen.getByRole("status")).toHaveTextContent("正在读取商品资料");
  expect(screen.queryByText(/共 \d+ 件商品/)).not.toBeInTheDocument();
});

it.each(["batches", "batch-items"])("distinguishes no matches and resets the current %s list", async view => {
  const batchId = "550e8400-e29b-41d4-a716-446655440000";
  const lookup = view === "batches" ? state.list : state.items;
  const rows = view === "batches"
    ? [{ id: batchId, name: "已保存批次", kind: "manual", revision: 1, count: 1, createdAt: "2026-10-08T00:00:00Z" }]
    : [{ id: "550e8400-e29b-41d4-a716-446655440001", batchId, title: "已保存商品", source: { kind: "acquisition" }, revision: 1, createdAt: "2026-10-08T00:00:00Z" }];
  lookup.mockImplementation((...args: unknown[]) => {
    const query = args[view === "batches" ? 1 : 2] as { keyword: string };
    return Promise.resolve(query.keyword ? { items: [], total: 0 } : { items: rows, total: 1 });
  });
  render(<CollectionPage initialBatchId={view === "batch-items" ? batchId : undefined} />);
  const original = view === "batches" ? "已保存批次" : "已保存商品";
  await screen.findByText(original);
  const input = screen.getByRole("textbox", { name: view === "batches" ? "搜索批次名称" : "搜索商品名称或标识" });
  await userEvent.type(input, "   ");
  await userEvent.click(screen.getByRole("button", { name: "搜索" }));
  await waitFor(() => expect(lookup).toHaveBeenCalledTimes(2));
  expect(await screen.findByText(original)).toBeVisible();
  await userEvent.clear(input);
  await userEvent.type(input, "无匹配");
  await userEvent.click(screen.getByRole("button", { name: "搜索" }));
  expect(await screen.findByText(view === "batches" ? "没有符合搜索条件的采集批次。" : "该批次没有符合搜索条件的商品。")).toBeVisible();
  await userEvent.click(screen.getByRole("button", { name: "重置筛选" }));
  expect(await screen.findByText(original)).toBeVisible();
  expect(input).toHaveValue("");
  if (view === "batch-items") expect(lookup.mock.lastCall?.[1]).toBe(batchId);
  expect(state.mutate).not.toHaveBeenCalled();
});

it.each([
  [["workbench.data-market.use", "workbench.collection.manage"], "/workbench/supply/acquisition/amazon"],
  [["product_sourcing.write"], "/workbench/supply/acquisition"],
])("opens the available acquisition platform from the empty collection for %j", async (permissions, href) => {
  state.context.permissions = ["workbench.collection.read", ...permissions];
  render(<CollectionPage acquisitionCapabilities={{dataServicesAvailable: true, productAcquisitionAvailable: true}} />);
  expect(await screen.findByRole("link", { name: "去采集商品" })).toHaveAttribute("href", href);
});

it("distinguishes no matching own products from an empty library", async () => {
  const item = { id: "550e8400-e29b-41d4-a716-446655440001", title: "测试毛衣", source: { kind: "own", productKey: "SKU-1" }, createdAt: "2026-11-07T00:00:00Z" };
  state.items.mockImplementation((_scope, { keyword }) => Promise.resolve(
    !keyword || item.title.includes(keyword) || item.source.productKey.includes(keyword)
      ? { items: [item], total: 1 }
      : { items: [], total: 0 },
  ));
  const keyboard = userEvent.setup();
  render(<CollectionPage initialView="own" />);
  await screen.findByText(item.title);
  const search = screen.getByRole("textbox", { name: "搜索商品名称或标识" });
  await keyboard.type(search, "SKU-1{Enter}");
  await waitFor(() => expect(state.items).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ keyword: "SKU-1" }), expect.anything()));
  expect(await screen.findByText(item.title)).toBeInTheDocument();
  await keyboard.clear(search);
  await keyboard.type(search, "not-a-match{Enter}");
  expect(await screen.findByText("没有符合搜索条件的自有商品。")).toBeInTheDocument();
  expect(screen.queryByText(/还没有自有商品/)).not.toBeInTheDocument();
  await keyboard.clear(search);
  await keyboard.type(search, "{Enter}");
  expect(await screen.findByText(item.title)).toBeInTheDocument();
  expect(state.mutate).not.toHaveBeenCalled();
});

it("does not show a zero-match result when the own product search fails", async () => {
  render(<CollectionPage initialView="own" />);
  await screen.findByText(/还没有自有商品/);
  state.items.mockRejectedValueOnce(new CollectionAPIError("DEPENDENCY_UNAVAILABLE", 502));
  await userEvent.type(screen.getByRole("textbox", { name: "搜索商品名称或标识" }), "测试{Enter}");
  expect(await screen.findByRole("alert")).toHaveTextContent("暂时无法完成请求");
  expect(screen.queryByText("没有符合搜索条件的自有商品。")).not.toBeInTheDocument();
  expect(screen.queryByText("共 0 件商品")).not.toBeInTheDocument();
});

it.each(["batches", "own"] as const)("rereads the already selected %s tab instead of leaving loading stuck", async view => {
  render(<CollectionPage initialView={view} />);
  const read = view === "own" ? state.items : state.list;
  await waitFor(() => expect(read).toHaveBeenCalledOnce());
  await userEvent.click(screen.getByRole("tab", { name: view === "own" ? "自有商品库" : "采集批次" }));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(screen.queryByText("正在读取商品资料…")).not.toBeInTheDocument());
  expect(state.mutate).not.toHaveBeenCalled(); expect(state.supplyWrite).not.toHaveBeenCalled();
});

it("opens content processing from the exact saved acquisition without mutating the original data", async () => {
 const item="550e8400-e29b-41d4-a716-446655440002", batch="550e8400-e29b-41d4-a716-446655440000", operation="550e8400-e29b-41d4-a716-446655440003";
 state.context.permissions=["workbench.collection.read","workbench.agent.use","local_agent.write"];
 state.readItem.mockResolvedValue({item:{id:item,batchId:batch,source:{kind:"acquisition",operationId:operation,productKey:"source",version:"1"}},product:{title:"Saved acquisition"}});
 render(<CollectionPage initialItemId={item} agentAvailable />);
 expect(await screen.findByRole("link",{name:"商品内容完善与本地化"})).toHaveAttribute("href",`/workbench/supply/acquisition/operation/${operation}?agent_kind=content`);
 expect(state.mutate).not.toHaveBeenCalled();
});

it.each(["disabled", "missing use permission", "unbound source"])("does not invent a content processing entry for %s", async variant => {
 const item="550e8400-e29b-41d4-a716-446655440002", batch="550e8400-e29b-41d4-a716-446655440000";
 state.context.permissions=variant==="missing use permission"?["workbench.collection.read"]:["workbench.collection.read","workbench.agent.use","local_agent.write"];
 state.readItem.mockResolvedValue({item:{id:item,batchId:batch,source:{kind:variant==="unbound source"?"manual":"acquisition",operationId:variant==="unbound source"?undefined:batch,productKey:"source",version:"1"}},product:{title:"Saved product"}});
 render(<CollectionPage initialItemId={item} agentAvailable={variant!=="disabled"} />);
 await screen.findByText("Saved product");
 expect(screen.queryByRole("link",{name:"商品内容完善与本地化"})).toBeNull();
});

it("routes authorized own-product deep links to the standalone detail without showing a modal",async()=>{
 const item="550e8400-e29b-41d4-a716-446655440002";
 state.readItem.mockResolvedValue({item:{id:item,source:{kind:"own"}},product:{title:"own product"}});
 render(<CollectionPage initialItemId={item}/>);
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
 await waitFor(()=>expect(state.replace).toHaveBeenCalledWith(`/workbench/data/mine/own/${item}`));
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
 expect(state.readItem).toHaveBeenCalledWith({userId:"actor-a",organizationId:"org-a"},item,expect.any(AbortSignal));
});

it("opens the exact saved source through the existing scoped item read",async()=>{
 const item="550e8400-e29b-41d4-a716-446655440002",batch="550e8400-e29b-41d4-a716-446655440000";
 state.readItem.mockResolvedValue({item:{id:item,batchId:batch,source:{productKey:"source",version:1}},product:{title:"Selected saved product"}});
 render(<CollectionPage initialItemId={item}/>);
 expect(await screen.findByText("Selected saved product")).toBeInTheDocument();
 expect(state.readItem).toHaveBeenCalledWith({userId:"actor-a",organizationId:"org-a"},item,expect.any(AbortSignal));
 await waitFor(()=>expect(state.items).toHaveBeenCalledWith(expect.anything(),batch,expect.anything(),expect.any(AbortSignal)));
 expect(state.mutate).not.toHaveBeenCalled();
});

it("aborts a linked item read when its scope unmounts",async()=>{
 const item="550e8400-e29b-41d4-a716-446655440002";
 let resolve!:(value:unknown)=>void;state.readItem.mockReturnValue(new Promise(ok=>{resolve=ok}));
 const view=render(<CollectionPage initialItemId={item}/>);
 await waitFor(()=>expect(state.readItem).toHaveBeenCalledOnce());
 const signal=state.readItem.mock.calls[0][2] as AbortSignal;
 view.unmount();expect(signal.aborted).toBe(true);
 await act(async()=>resolve({item:{id:item},product:{title:"late old scope"}}));
 expect(screen.queryByText("late old scope")).not.toBeInTheDocument();
});

it("shows a scoped linked-item failure without permanent loading",async()=>{
 state.readItem.mockRejectedValue(new CollectionAPIError("NOT_FOUND",404));
 render(<CollectionPage initialItemId="550e8400-e29b-41d4-a716-446655440002"/>);
 expect(await screen.findByRole("alert")).toHaveTextContent("未找到当前身份下的记录。");
 expect(screen.queryByText("正在读取原始资料…")).not.toBeInTheDocument();
 expect(state.mutate).not.toHaveBeenCalled();
});

it("keeps blank SDS template batches out of finished Supply Chain transfer",async()=>{
 state.context.permissions=["workbench.collection.read","workbench.supply.manage"];
 state.list.mockResolvedValue({items:[{id:"550e8400-e29b-41d4-a716-446655440000",name:"模板批次",kind:"sds_template",supplyTransferSupported:false,revision:1,count:1,createdAt:"2026-10-08T00:00:00Z"}],total:1});
 render(<CollectionPage supplyAvailable />);
 expect(await screen.findByRole("button",{name:"转入待上传"})).toBeDisabled();
 expect(screen.getByRole("button",{name:"转入待上传"})).toHaveAttribute("title","SDS 模板须先定制成品，再转入待上传");
 expect(state.supplyWrite).not.toHaveBeenCalled();
});

it("keeps batch transfer disabled without the existing supply management permission",async()=>{
 state.context.permissions=["workbench.collection.read"];
 state.list.mockResolvedValue({items:[{id:"550e8400-e29b-41d4-a716-446655440000",name:"已保存的商品批次",kind:"manual",supplyTransferSupported:true,revision:1,count:1,createdAt:"2026-10-08T00:00:00Z"}],total:1});
 render(<CollectionPage supplyAvailable />);
 expect(await screen.findByRole("button",{name:"转入待上传"})).toBeDisabled();
 expect(state.supplyWrite).not.toHaveBeenCalled();
});

it("allows current eligible products moved into a former SDS template batch",async()=>{
 state.context.permissions=["workbench.collection.read","workbench.supply.manage"];
 state.list.mockResolvedValue({items:[{id:"550e8400-e29b-41d4-a716-446655440000",name:"现有成品",kind:"sds_template",supplyTransferSupported:true,revision:2,count:1,createdAt:"2026-10-08T00:00:00Z"}],total:1});
 render(<CollectionPage supplyAvailable />);
 expect(await screen.findByRole("button",{name:"转入待上传"})).toBeEnabled();
 expect(screen.getByRole("button",{name:"转入待上传"})).not.toHaveAttribute("title");
});

it.each([true,false])("loads paged move targets for a deep link or own-product view (deep=%s)",async deep=>{
 const source="550e8400-e29b-41d4-a716-446655440000",target="550e8400-e29b-41d4-a716-446655440001",item="550e8400-e29b-41d4-a716-446655440002";
 const batch=(id:string,name:string)=>({id,name,kind:"manual",revision:1,count:1,supplyTransferSupported:false,createdAt:"2026-10-10T00:00:00Z"});
 state.items.mockResolvedValue({items:[{id:item,batchId:source,revision:2,title:"saved fixture",source:{kind:"amazon_data",productKey:"fixture"},createdAt:"2026-10-10T00:00:00Z"}],total:1});
 state.list.mockImplementation(async (_scope,query)=>query.after?{items:[batch(target,"目标批次")],total:2}:{items:[batch(source,"原批次")],nextCursor:source,total:2});
 state.mutate.mockResolvedValue({operationId:item,revision:3,replayed:false});
 render(<CollectionPage initialBatchId={deep?source:undefined}/>);
 if(!deep)await userEvent.click(screen.getByRole("tab",{name:"自有商品库"}));
 await userEvent.click(await screen.findByRole("button",{name:"移动批次"}));
 await userEvent.click(await screen.findByRole("button",{name:"下一页批次"}));
 await screen.findByRole("option",{name:"目标批次"});
 await userEvent.selectOptions(screen.getByLabelText("目标批次"),target);
 await userEvent.click(screen.getByRole("button",{name:"确认移动"}));
 await waitFor(()=>expect(state.mutate).toHaveBeenCalledOnce());
 expect(state.mutate.mock.calls[0][0]).toMatchObject({userId:"actor-a",organizationId:"org-a",command:{action:"move_item",itemId:item,targetBatchId:target,expectedRevision:2}});
 expect(state.list.mock.calls.some(([scope,query,signal])=>scope.organizationId==="org-a"&&query.after===source&&signal instanceof AbortSignal)).toBe(true);
});

it("does not dispatch a command when its original recovery intent cannot be retained", async () => {
  state.context.setPendingCollectionIntent = () => false;
  render(<CollectionPage />);
  await userEvent.click(screen.getByRole("button", { name: "管理批次" }));
  await userEvent.type(screen.getByLabelText("新批次名称"), "运营资料");
  await userEvent.click(screen.getByRole("button", { name: "新建批次" }));
  expect(state.mutate).not.toHaveBeenCalled();
});

it("transfers all 205 batch members and recovers an uncertain original key",async()=>{
 const id="550e8400-e29b-41d4-a716-446655440000";
 state.context.permissions=["workbench.collection.read","workbench.supply.read","workbench.supply.manage"];
 state.list.mockResolvedValue({items:[{id,name:"供应测试批次",kind:"manual",revision:1,count:205,supplyTransferSupported:true,createdAt:"2026-10-08T00:00:00Z"}],total:1});
 state.supplyWrite.mockRejectedValue(new SupplyAPIError("OUTCOME_UNKNOWN",503));
 render(<CollectionPage supplyAvailable />);
 await userEvent.click(await screen.findByRole("button",{name:"转入待上传"}));
 await userEvent.click(screen.getByRole("button",{name:"确认加入"}));
 await screen.findByText("结果待核实");
 const intent=state.supplyWrite.mock.calls[0][0] as SupplyIntent;
 expect(intent.command).toEqual({batchId:id,expectedRevision:1});expect(intent.route).toBe("transfer");
 state.supplyRead.mockResolvedValue({preparation:{id,sourceBatchId:id,sourceRevision:1,name:"供应测试批次",count:205,revision:1,createdAt:"2026-10-08T00:00:00Z"},replayed:true});
 await userEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 await screen.findByRole("link",{name:"查看待上传"});
 expect(state.supplyRead).toHaveBeenCalledWith(intent,expect.any(AbortSignal));expect(state.supplyWrite).toHaveBeenCalledOnce();
});

it.each(["amazon_data", "custom_dataset", "manual"])("hides supply transfer for unsupported sources in a %s batch", async kind => {
 state.context.permissions=["workbench.collection.read","workbench.supply.manage"];
 state.list.mockResolvedValue({items:[{id:"550e8400-e29b-41d4-a716-446655440000",name:"待查看数据",kind,revision:2,count:2,supplyTransferSupported:false,createdAt:"2026-10-08T00:00:00Z"}],total:1});
 render(<CollectionPage supplyAvailable />);
 await screen.findByText("待查看数据");
 expect(screen.queryByRole("button",{name:"转入待上传"})).not.toBeInTheDocument();
 expect(screen.getByRole("button",{name:"查看商品"})).toBeEnabled();
 expect(state.supplyWrite).not.toHaveBeenCalled();
});

it("keeps an uncertain batch command and verifies the original key without another write", async () => {
  state.mutate.mockRejectedValue(new CollectionAPIError("OUTCOME_UNKNOWN", 503));
  render(<CollectionPage />);
  await userEvent.click(screen.getByRole("button", { name: "管理批次" }));
  await userEvent.type(screen.getByLabelText("新批次名称"), "运营资料");
  await userEvent.click(screen.getByRole("button", { name: "新建批次" }));
  await screen.findByText("结果待核实");
  const intent = state.mutate.mock.calls[0][0] as CollectionIntent;
  expect(intent).toMatchObject({ userId: "actor-a", organizationId: "org-a", command: { action: "create_batch", name: "运营资料" } });
  state.read.mockResolvedValue({ operationId: "550e8400-e29b-41d4-a716-446655440000", revision: 1, replayed: true });
  await userEvent.click(screen.getByRole("button", { name: "核实原操作" }));
  await waitFor(() => expect(state.read).toHaveBeenCalledWith(intent, expect.any(AbortSignal)));
  expect(state.mutate).toHaveBeenCalledOnce();
});

it("aborts an old enterprise read and ignores its late batch data", async () => {
  let resolve!: (value: unknown) => void;
  state.list.mockReturnValueOnce(new Promise(ok => { resolve = ok; }));
  const view = render(<CollectionPage />);
  await waitFor(() => expect(state.list).toHaveBeenCalledOnce());
  const signal = state.list.mock.calls[0][2] as AbortSignal;
  state.context = { ...state.context, user: { id: "actor-b" }, effectiveOrganization: { id: "org-b" } };
  view.rerender(<CollectionPage />);
  expect(signal.aborted).toBe(true);
  await act(async () => resolve({ items: [{ id: "550e8400-e29b-41d4-a716-446655440000", name: "旧企业私有批次", kind: "manual", revision: 1, count: 1, supplyTransferSupported:true, createdAt: "2026-10-08T00:00:00Z" }], total: 1 }));
  expect(screen.queryByText("旧企业私有批次")).not.toBeInTheDocument();
});
it("opens saved-only detail without rendering remote media or mounting list and action flows",async()=>{
 const id="550e8400-e29b-41d4-a716-446655440002";
 const src="https://image.invalid/mock.png";
 state.readItem.mockResolvedValue({item:{id,batchId:id,source:{kind:"acquisition",productKey:"original:key",version:"7",publicationId:"saved-source"}},product:{title:"隔离样本",description:'<img src="'+src+'">',description_format:"html",sources:[{url:src}],images:[{url:src}],variants:[{sku:"blue",images:[{url:src}]}]}});
 const {container}=render(<CollectionPage initialItemId={id} initialBatchId={id} savedOnly/>);
 expect(await screen.findByText("隔离样本")).toBeInTheDocument();
 expect(screen.getByText(/原始版本 7/)).toBeInTheDocument();
 expect(screen.getByText("保存记录：saved-source")).toBeInTheDocument();
 expect(screen.getByRole("button",{name:"下载原始资料"})).toBeInTheDocument();
 expect(container.querySelector('img,picture,iframe,video,a[href^="https:"],a[href*="image-proxy"]')).toBeNull();
 expect(state.list).not.toHaveBeenCalled();
 expect(state.items).not.toHaveBeenCalled();
 expect(state.mutate).not.toHaveBeenCalled();
 expect(state.supplyWrite).not.toHaveBeenCalled();
 expect(state.readItem).toHaveBeenCalledWith({userId:"actor-a",organizationId:"org-a"},id,expect.any(AbortSignal));
});
it("does not render data when the saved item is denied for the active organization",async()=>{
 const id="550e8400-e29b-41d4-a716-446655440002";
 state.readItem.mockRejectedValue(new CollectionAPIError("FORBIDDEN",403));
 render(<CollectionPage initialItemId={id} savedOnly/>);
 expect(await screen.findByText("未能读取已保存的资料")).toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"下载原始资料"})).not.toBeInTheDocument();
 expect(state.list).not.toHaveBeenCalled();
});
it("enters the no-media chooser from the ordinary batch index before viewing any product",async()=>{
 const id="550e8400-e29b-41d4-a716-446655440002";
 state.list.mockResolvedValue({items:[{id,name:"合成采集批次",kind:"acquisition",count:1,createdAt:"2026-01-01"}]});
 state.items.mockResolvedValue({items:[{id,batchId:id,title:"已有采集资料",thumbnailUrl:"https://image.invalid/thumb.png",source:{kind:"acquisition"}}]});
 const {container,rerender}=render(<CollectionPage/>);
 expect((await screen.findByRole("link",{name:"只看已保存资料"})).getAttribute("href")).toBe("/workbench/data/mine?saved=1");
 expect(container.querySelector('img,[src*="image-proxy"]')).toBeNull();
 expect(state.readItem).not.toHaveBeenCalled();
 rerender(<CollectionPage savedOnly initialBatchId={id}/>);
 expect(await screen.findByRole("link",{name:"已有采集资料"})).toHaveAttribute("href","/workbench/data/mine?saved=1&batchId="+id+"&item="+id);
 expect(container.querySelector('img,[src*="image-proxy"]')).toBeNull();
 expect(state.readItem).not.toHaveBeenCalled();
});
it("reaches saved batches and collected items after the first page without mounting any thumbnails",async()=>{
 const id="550e8400-e29b-41d4-a716-446655440002";
 const batch={id,name:"第二页批次",kind:"acquisition",count:51,createdAt:"2026-01-01"};
 const item={id,batchId:id,title:"第 51 条已保存资料",thumbnailUrl:"https://image.invalid/thumb.png",source:{kind:"acquisition"}};
 state.list.mockImplementation(async (_scope,query)=>query.after==="batch-cursor"
  ?{items:[batch]}:{items:[{...batch,name:"第一页批次"}],nextCursor:"batch-cursor"});
 state.items.mockImplementation(async (_scope,_batch,query)=>query.after==="item-cursor"
  ?{items:[item]}:{items:Array.from({length:50},(_,index)=>({...item,id:String(index),source:{kind:"own"}})),nextCursor:"item-cursor"});
 const {rerender,container}=render(<CollectionPage savedOnly/>);
 await screen.findByText("第一页批次");
 await userEvent.click(screen.getByRole("button",{name:"下一页"}));
 expect(await screen.findByRole("link",{name:"第二页批次"})).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"上一页"}));
 expect(await screen.findByRole("link",{name:"第一页批次"})).toBeVisible();
 rerender(<CollectionPage savedOnly initialBatchId={id}/>);
 expect(await screen.findByText("本页没有已保存的采集资料。")).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"下一页"}));
 expect(await screen.findByRole("link",{name:"第 51 条已保存资料"})).toBeVisible();
 expect(container.querySelector('img,[src*="image-proxy"]')).toBeNull();
});
