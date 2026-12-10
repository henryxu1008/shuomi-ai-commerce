import {render,screen,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach,expect,it,vi} from "vitest";
const state=vi.hoisted(()=>({search:"",push:vi.fn(),retry:vi.fn(),switching:false,org:"org-a",permissions:["workbench.store.read"],query:{} as Record<string,unknown>,filters:vi.fn(),dialog:vi.fn()}));
vi.mock("next/navigation",()=>({usePathname:()=>"/workbench/stores",useRouter:()=>({push:state.push}),useSearchParams:()=>new URLSearchParams(state.search)}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({user:{id:"actor"},effectiveOrganization:{id:state.org,name:"A"},permissions:state.permissions,isSwitching:state.switching,retry:state.retry})}));
vi.mock("@/lib/query/use-store-catalog",()=>({useStoreCatalog:(filters:unknown,valid:boolean)=>{state.filters(filters,valid);return state.query}}));
vi.mock("@tanstack/react-query",()=>({useQueryClient:()=>({invalidateQueries:vi.fn()}),useQuery:()=>({})}));
vi.mock("./store-catalog-dialogs",()=>({StoreCatalogDialogs:({dialog,onClose}:{dialog:unknown;onClose:()=>void})=>{state.dialog(dialog);return <div role="dialog">归属设置<button onClick={onClose}>关闭设置</button></div>}}));
vi.mock("./store-lifecycle-actions",()=>({StoreLifecycleActions:()=>null}));
import {StoreListPage} from "./store-list-page";
const metric={value:null,unknown:0,complete:false,reason:"unavailable"};
const item={id:"11111111-1111-4111-8111-111111111111",name:"A 店铺",platform:"shein",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",connectionStatus:"disconnected",version:1,profile:{storeId:"11111111-1111-4111-8111-111111111111",groupId:null,responsibleMemberId:null,lowStockThreshold:null,profileVersion:0,updatedAt:null},attention:"attention",signals:{applicationType:"",products:metric,orders:metric,inventory:{...metric,reason:"threshold_not_set"},syncHealthy:false,productSync:"",orderSync:"",observedAt:null}};
const data={items:[item],pagination:{page:1,pageSize:20,total:1},metrics:{total:1,normal:null,attention:null,syncHealthy:null,unknown:1,complete:false},facets:{regions:["US"],groups:[],applicationTypes:[],canManageGroups:false}};
it("accepts the detail deletion notice without weakening business filters",()=>{
 state.search="notice=store-deleted";state.query={data:{...data,items:[]},isPending:false,isError:false};render(<StoreListPage/>);
 expect(state.filters).toHaveBeenLastCalledWith({page:1,pageSize:20},true);
 expect(screen.getByText("店铺已删除")).toBeInTheDocument();
 expect(screen.queryByText("筛选参数无效")).not.toBeInTheDocument();
});
it("offers Walmart and applies its existing filter",async()=>{
 state.query={data,isPending:false,isError:false};render(<StoreListPage/>);
 await userEvent.selectOptions(screen.getByRole("combobox",{name:"平台"}),"walmart");
 await userEvent.click(screen.getByRole("button",{name:"确认"}));
 expect(state.push.mock.lastCall![0]).toContain("platform=walmart");
});
afterEach(()=>{state.query={};state.search="";state.switching=false;state.org="org-a";state.permissions=["workbench.store.read"];state.push.mockReset();state.filters.mockReset();state.retry.mockReset()});
it("uses server count and shows unknown facts without fake zero or write controls",async()=>{
 state.query={data,isPending:false,isError:false};render(<StoreListPage/>);
 expect(screen.getByText("A 店铺")).toBeInTheDocument();expect(screen.getByText("第 1 页，共 1 家店铺")).toBeInTheDocument();expect(screen.getAllByText("未知").length).toBeGreaterThan(0);
 expect(screen.queryByRole("button",{name:"绑定新店铺"})).not.toBeInTheDocument();expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
 expect(screen.getByRole("link",{name:"管理店铺"})).toHaveAttribute("href",`/workbench/stores/${item.id}`);
 const operations = screen.getByText("查看运营数据");
 expect(operations.parentElement).not.toHaveAttribute("open");
 await userEvent.click(operations);
 expect(operations.parentElement).toHaveAttribute("open");
 expect(screen.getByRole("link",{name:/进入店铺/})).toHaveAttribute("href",`/workbench/store-products?storeId=${item.id}`);
 expect(screen.getByRole("button",{name:"上一页"})).toBeDisabled();expect(screen.getByRole("button",{name:"下一页"})).toBeDisabled();
});
it("opens the supported TEMU product sync from the catalog list",async()=>{
 const temu={...item,platform:"temu"};state.query={data:{...data,items:[temu]},isPending:false,isError:false};render(<StoreListPage/>);
 await userEvent.click(screen.getByText("查看运营数据"));
 const sync=screen.getByRole("button",{name:"立即同步"});expect(sync).toBeEnabled();
 expect(sync).not.toHaveAttribute("title","TEMU 商品和订单同步尚未开放。");
 await userEvent.click(sync);expect(state.dialog).toHaveBeenLastCalledWith({kind:"sync",item:temu,initialKind:"products"});
});
it.each(["ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_DENIED"])("hides stale rows and metrics and refreshes context for %s",async(code)=>{
 state.query={data,isPending:false,isError:true,error:{code},refetch:vi.fn()};render(<StoreListPage/>);
 expect(screen.getByRole("alert")).toHaveTextContent("当前企业访问已不可用");expect(screen.queryByText("A 店铺")).not.toBeInTheDocument();expect(screen.queryByText(/共 1 家/)).not.toBeInTheDocument();
 await userEvent.click(screen.getByRole("button",{name:"重试"}));expect(state.retry).toHaveBeenCalledOnce();
});
it("hides prior organization results while switching",()=>{state.query={data,isPending:false,isError:false};const view=render(<StoreListPage/>);expect(screen.getByText("A 店铺")).toBeInTheDocument();state.switching=true;view.rerender(<StoreListPage/>);expect(screen.queryByText("A 店铺")).not.toBeInTheDocument();expect(screen.getByRole("status")).toHaveTextContent("正在加载企业权限")});
it("rejects duplicate URL predicates instead of showing results for a weaker query",()=>{state.search="attention=normal&attention=attention";state.query={data,isPending:false,isError:false};render(<StoreListPage/>);expect(state.filters).toHaveBeenCalledWith({page:1,pageSize:20},false);expect(screen.getByRole("alert")).toHaveTextContent("筛选参数无效");expect(screen.queryByText("A 店铺")).not.toBeInTheDocument()});
it.each(["PERMISSION_DENIED","STORE_NOT_FOUND","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_ACCESS_DENIED","IDENTITY_CONTEXT_CHANGED","AUTHENTICATION_REQUIRED","ORGANIZATION_SUSPENDED"])("clears selected stores and their dialog when scope fails with %s",async(code)=>{
 state.permissions=["workbench.store.read","workbench.store.update"];state.query={data,isPending:false,isError:false};const view=render(<StoreListPage/>);
 await userEvent.click(screen.getByRole("checkbox",{name:"选择A 店铺"}));await userEvent.click(screen.getByRole("button",{name:"加入分组"}));expect(screen.getByRole("dialog")).toBeInTheDocument();
 state.query={data,isPending:false,isError:true,error:{code}};view.rerender(<StoreListPage/>);expect(screen.queryByRole("dialog")).not.toBeInTheDocument();expect(screen.queryByText("A 店铺")).not.toBeInTheDocument();
 state.query={data,isPending:false,isError:false};view.rerender(<StoreListPage/>);expect(screen.getByRole("checkbox",{name:"选择A 店铺"})).not.toBeChecked();
});

it.each(["选择A 店铺","选择本页"])("captures refreshed profile versions for a new grouping intent after %s",async(selection)=>{
 state.permissions=["workbench.store.read","workbench.store.update"];state.query={data,isPending:false,isError:false};const view=render(<StoreListPage/>);
 await userEvent.click(screen.getByRole("checkbox",{name:selection}));
 await userEvent.click(screen.getByRole("button",{name:"加入分组"}));
 const captured=state.dialog.mock.lastCall![0];
 const updated={...item,profile:{...item.profile,profileVersion:2,groupId:"22222222-2222-4222-8222-222222222222"}};
 state.query={data:{...data,items:[updated]},isPending:false,isError:false};view.rerender(<StoreListPage/>);
 // An open intent must remain frozen even while the directory advances.
 expect(state.dialog.mock.lastCall![0]).toBe(captured);
 expect(captured.items[0].profile.profileVersion).toBe(0);
 await userEvent.click(screen.getByRole("button",{name:"关闭设置"}));
 expect(screen.getByRole("checkbox",{name:"选择A 店铺"})).toBeChecked();
 await userEvent.click(screen.getByRole("button",{name:"加入分组"}));
 expect(state.dialog.mock.lastCall![0].items).toEqual([updated]);
});
it("clears missing selected stores and does not restore their selection on a later read",async()=>{
 state.permissions=["workbench.store.read","workbench.store.update"];state.query={data,isPending:false,isError:false};const view=render(<StoreListPage/>);
 await userEvent.click(screen.getByRole("checkbox",{name:"选择A 店铺"}));
 state.query={data:{...data,items:[]},isPending:false,isError:false};view.rerender(<StoreListPage/>);
 expect(screen.queryByRole("button",{name:"加入分组"})).not.toBeInTheDocument();
 state.query={data,isPending:false,isError:false};view.rerender(<StoreListPage/>);
 expect(screen.getByRole("checkbox",{name:"选择A 店铺"})).not.toBeChecked();
});

it("points to known issues on this page while the catalog summary is incomplete", () => {
 const unknownId = "22222222-2222-4222-8222-222222222222";
 const unknown = { ...item, id: unknownId, name: "状态待确认店铺", attention: "unknown", profile: { ...item.profile, storeId: unknownId } };
 state.query = { data: { ...data, items: [unknown, item], pagination: { ...data.pagination, total: 2 }, metrics: { ...data.metrics, total: 2 } }, isPending: false, isError: false };
 render(<StoreListPage />);
 const link = screen.getByRole("link", { name: "定位本页待处理店铺" });
 expect(link).toHaveAttribute("href", `#store-catalog-item-${item.id}`);
 expect(document.querySelector(link.getAttribute("href")!)).toHaveTextContent(item.name);
 expect(screen.getByText(/本页已确认 1 家店铺需要处理/)).toBeVisible();
 expect(screen.getByText(/1 家店铺状态尚未完整确认/)).toBeVisible();
 expect(screen.queryByRole("button", { name: "查看待处理" })).not.toBeInTheDocument();
});

it("counts real expiration dates only when the current results are complete", () => {
 const observedAt = "2026-10-11T00:00:00Z";
 const expiring = { ...item, serviceStatus: "active", serviceExpiresAt: "2026-10-18T00:00:00Z" };
 const expired = { ...item, id: "22222222-2222-4222-8222-222222222222", serviceStatus: "expired", serviceExpiresAt: "2026-10-10T00:00:00Z" };
 const later = { ...item, id: "33333333-3333-4333-8333-333333333333", serviceStatus: "active", serviceExpiresAt: "2026-10-18T00:00:01Z" };
 const results = { ...data, items: [expiring, expired, later], pagination: { ...data.pagination, total: 3 }, metrics: { ...data.metrics, total: 3, observedAt } };
 state.query = { data: results, isPending: false, isError: false };
 const view = render(<StoreListPage />);
 const overview = within(screen.getByRole("region", { name: "店铺运营概览" }));
 expect(overview.getByText("即将到期").parentElement).toHaveTextContent("未来 7 天1 家");
 expect(overview.getByText("已到期").parentElement).toHaveTextContent("服务期已过1 家");
 expect(screen.getByText(/剩余 7 天/)).toBeVisible();

 state.query = { ...state.query, data: { ...results, pagination: { ...results.pagination, total: 30 } } };
 view.rerender(<StoreListPage />);
 expect(overview.getByText("即将到期").parentElement).toHaveTextContent("暂无完整统计—");
 expect(overview.getByText("已到期").parentElement).toHaveTextContent("暂无完整统计—");
});
