import {render,screen,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
const state=vi.hoisted(()=>({push:vi.fn(),search:"",filters:vi.fn(),data:{items:[],pagination:{page:1,pageSize:20,total:0},metrics:{total:0,normal:0,attention:0,syncHealthy:0,unknown:0,complete:true,observedAt:"2026-10-11T00:00:00Z"},facets:{regions:["US"],applicationTypes:[] as ("self_operated"|"semi_managed"|"fully_managed")[],groups:[],canManageGroups:false}}}));
vi.mock("next/navigation",()=>({usePathname:()=>"/workbench/stores",useRouter:()=>({push:state.push}),useSearchParams:()=>new URLSearchParams(state.search)}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({user:{id:"actor"},effectiveOrganization:{id:"org-a",name:"A"},permissions:["workbench.store.read"],isSwitching:false})}));
vi.mock("@/lib/query/use-store-catalog",()=>({useStoreCatalog:(filters:unknown)=>{state.filters(filters);return {data:state.data,isPending:false,isError:false,refetch:vi.fn()}}}));
vi.mock("@tanstack/react-query",()=>({useQueryClient:()=>({invalidateQueries:vi.fn()}),useQuery:()=>({})}));
import {StoreListPage} from "./store-list-page";
beforeEach(() => {
 HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
 HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };
});
afterEach(()=>{state.push.mockClear();state.filters.mockClear();state.search="";state.data.facets.applicationTypes=[]});
it("orders the six store overviews like the prototype and applies search to the server query",async()=>{
 render(<StoreListPage/>);
 const overview = screen.getByRole("region", { name: "店铺运营概览" });
 expect(Array.from(overview.children, card => card.firstElementChild?.textContent)).toEqual([
   "已绑定店铺", "正常店铺", "即将到期", "已到期", "待处理", "已删除",
 ]);
 expect(overview.lastElementChild).toHaveTextContent("已删除暂无统计—");
 const user=userEvent.setup();await user.type(screen.getByRole("searchbox",{name:"搜索店铺"}),"名称 100%_");await user.click(screen.getByRole("button",{name:"确认"}));
 expect(state.push).toHaveBeenCalledWith("/workbench/stores?page=1&pageSize=20&q=%E5%90%8D%E7%A7%B0+100%25_");
 expect(screen.queryByRole("button",{name:"绑定新店铺"})).not.toBeInTheDocument();
});
it("offers only the application types provided by the current catalog",async()=>{
 state.data.facets.applicationTypes=["self_operated"];
 render(<StoreListPage/>);
 const select=screen.getByRole("combobox",{name:"店铺类型"});
 expect(within(select).getAllByRole("option").map(option=>option.getAttribute("value"))).toEqual(["","self_operated"]);
 await userEvent.setup().selectOptions(select,"self_operated");
 await userEvent.setup().click(screen.getByRole("button",{name:"确认"}));
 expect(state.push).toHaveBeenCalledWith("/workbench/stores?page=1&pageSize=20&applicationType=self_operated");
});
it("preserves TEMU when applying the platform filter",async()=>{
 render(<StoreListPage/>);
 const user=userEvent.setup();
 await user.selectOptions(screen.getByRole("combobox",{name:"平台"}),"temu");
 await user.click(screen.getByRole("button",{name:"确认"}));
 expect(state.push).toHaveBeenCalledWith("/workbench/stores?page=1&pageSize=20&platform=temu");
});
it("keeps an unavailable URL selection visible without offering other absent types",()=>{
 state.search="applicationType=semi_managed";
 render(<StoreListPage/>);
 const select=screen.getByRole("combobox",{name:"店铺类型"});
 expect(select).toHaveValue("semi_managed");
 expect(within(select).getByRole("option",{name:"半托管（当前不可用）"})).toBeDisabled();
 expect(within(select).queryByRole("option",{name:"自运营"})).not.toBeInTheDocument();
});

it("keeps group management with the page actions for store readers", async () => {
 render(<StoreListPage/>);
 const pageActions = screen.getByRole("group", { name: "页面操作" });
 await userEvent.setup().click(within(pageActions).getByRole("button", { name: "管理分组" }));
 const dialog = screen.getByRole("dialog", { name: "分组管理" });
 expect(dialog).toBeVisible();
 expect(within(dialog).queryByRole("button", { name: "新建分组" })).not.toBeInTheDocument();
});

it("applies the server attention filter after a complete summary", async () => {
 state.search="platform=shein&page=2";
 Object.assign(state.data.metrics, { total: 1, normal: 0, attention: 1, unknown: 0, complete: true });
 state.data.pagination.total = 1;
 try {
   render(<StoreListPage/>);
   expect(screen.getByText(/有 1 家店铺需要处理/)).toBeVisible();
   await userEvent.setup().click(screen.getByRole("button", { name: "查看待处理" }));
   expect(state.push).toHaveBeenCalledWith("/workbench/stores?page=1&pageSize=20&platform=shein&attention=attention");
 } finally {
   Object.assign(state.data.metrics, { total: 0, normal: 0, attention: 0, unknown: 0, complete: true });
   state.data.pagination.total = 0;
 }
});

it("uses the existing attention query when a factual overview is selected", async () => {
 state.search = "platform=shein&page=2";
 render(<StoreListPage />);
 const overview = within(screen.getByRole("region", { name: "店铺运营概览" }));
 const normal = overview.getByRole("button", { name: /正常店铺/ });
 expect(normal).toHaveAttribute("aria-pressed", "false");
 await userEvent.setup().click(normal);
 expect(state.push).toHaveBeenCalledWith("/workbench/stores?page=1&pageSize=20&platform=shein&attention=normal");
});

it("keeps group and status filters available in the compact toolbar",async()=>{
 render(<StoreListPage/>);
 const user = userEvent.setup();
 await user.click(screen.getByLabelText("更多筛选"));
 await user.selectOptions(screen.getByRole("combobox",{name:"分组"}),"ungrouped");
 await user.selectOptions(screen.getByRole("combobox",{name:"店铺状态"}),"unknown");
 await user.click(screen.getByRole("button",{name:"确认"}));
 expect(state.push).toHaveBeenCalledWith("/workbench/stores?page=1&pageSize=20&groupId=ungrouped&attention=unknown");
});
