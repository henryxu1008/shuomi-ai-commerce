import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { commercialOverviewFixture } from "@/test/fixtures/commercial-overview";
import { commercialResourcesFixture } from "@/test/fixtures/commercial-resources";
import { ResourcesPage } from "./resources-page";

const state = vi.hoisted(() => ({ context: {} as Record<string, unknown>, read: vi.fn(), resources: vi.fn(), stores: vi.fn(), pointLimits: vi.fn(), directory: vi.fn(), save: vi.fn() }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => state.context }));
vi.mock("@/lib/api/commercial", async original => ({ ...await original<typeof import("@/lib/api/commercial")>(), getCommercialOverview: state.read }));
vi.mock("@/lib/api/commercial-billing", async original => ({ ...await original<typeof import("@/lib/api/commercial-billing")>(), getCommercialResources: state.resources }));
vi.mock("@/lib/api/member-ai-point-limits", async original => ({ ...await original<typeof import("@/lib/api/member-ai-point-limits")>(), getMemberAIPointLimits: state.pointLimits, setMemberAIPointLimit: state.save }));
vi.mock("@/lib/api/workbench-stores", async original => ({ ...await original<typeof import("@/lib/api/workbench-stores")>(), listWorkbenchStores: state.stores }));
vi.mock("@/lib/api/storage-capacity", async original => ({ ...await original<typeof import("@/lib/api/storage-capacity")>(), getStorageSummary: vi.fn().mockImplementation((_user,org)=>Promise.resolve({organization_id:org,summary:{more_lots:false,base_bytes:"5368709120",quota_bytes:"5368709120",occupied_bytes:"0",reserved_bytes:"0",remaining_bytes:"5368709120",overage_bytes:"0",categories:{},active_lots:[],observed_at:"2026-10-12T00:00:00Z"}})),getStorageOffers:vi.fn().mockImplementation((_user,org)=>Promise.resolve({organization_id:org,items:[]})) }));
vi.mock("@/lib/api/member-resources",async original=>({...await original<typeof import("@/lib/api/member-resources")>(),getMemberResources:state.directory}));
let client: QueryClient;
const tree = () => <QueryClientProvider client={client}><ResourcesPage /></QueryClientProvider>;
beforeEach(() => {
  state.context = { user: { id: "actor" }, effectiveOrganization: { id: "org-B", name: "企业乙" }, roles: ["listingkit_operator"], permissions: ["product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.commercial.read"], retry: vi.fn() };
  state.read.mockReset().mockResolvedValue(commercialOverviewFixture());
  state.resources.mockReset().mockImplementation((_user, org) => Promise.resolve(commercialResourcesFixture(org)));
  state.stores.mockReset().mockResolvedValue({ items: [], pagination: { total: 37, page: 1, pageSize: 1 } });
  state.directory.mockReset().mockImplementation((scope:{expectedOrganizationId:string})=>Promise.resolve({schemaVersion:"member-resource-directory-v1",organizationId:scope.expectedOrganizationId,observedAt:"2026-09-29T00:00:00Z",members:[]}));
  state.save.mockReset();
  state.pointLimits.mockReset().mockImplementation((scope: { expectedOrganizationId: string }) => ({ schemaVersion: "member-ai-point-monthly-limit-v1", organizationId: scope.expectedOrganizationId, resourceType: "ai_point", timezone: "UTC", members: [] }));
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(() => { cleanup(); client.clear(); vi.unstubAllGlobals(); });

it("groups enterprise balances, member allowances and store tools with working entry links", async () => {
  render(tree());
  const overview = screen.getByRole("region", { name: "企业资源余额" });
  const members = screen.getByRole("region", { name: "成员资源与额度" });
  const tools = screen.getByRole("region", { name: "店铺服务与源账号" });
  expect(await within(overview).findByText("9007199254.740993 点")).toBeVisible();
  expect(screen.queryByRole("heading", { name: "企业资源概览" })).not.toBeInTheDocument();
  expect(within(overview).queryByText("企业乙")).not.toBeInTheDocument();
  expect(within(overview).queryByText(/资源观察时间/)).not.toBeInTheDocument();
  expect(within(screen.getByRole("group", { name: "页面操作" })).getByRole("button", { name: "刷新资源" })).toBeVisible();
  const memberLink = within(overview).getByRole("link", { name: "查看成员额度" });
  expect(memberLink).toHaveAttribute("href", "#member-allowances");
  expect(within(members).getByRole("heading", { name: "成员资源与额度" })).toHaveAttribute("id", "member-allowances");
  expect(within(members).getByRole("region", { name: "成员资源目录" })).toBeVisible();
  expect(within(overview).getByRole("link", { name: "钱包与充值" })).toHaveAttribute("href", "/workbench/plans/top-up");
  expect(await within(tools).findByRole("region", { name: "店铺服务权益" })).toBeVisible();
  expect(within(tools).getByRole("link", { name: "管理店铺" })).toHaveAttribute("href", "/workbench/stores");
  expect(within(tools).getByRole("link", { name: "管理源账号" })).toHaveAttribute("href", "/workbench/account/organization/resources/source-accounts");
  expect(screen.queryByRole("link", { name: "管理资源与额度" })).not.toBeInTheDocument();
  expect(screen.queryByRole("link", { name: "管理店铺服务" })).not.toBeInTheDocument();
});
function membersWithSameName() {
  const position = {free:"5",reserved:"1",consumed:"3",version:"1",recorded:true};
  const members = ["first","second","inactive"].map(account=>({
    memberId:`identity-${account}-7`, userId:`user-${account}`, displayName:"张琳", loginName:`${account}@example.test`, roles:["listingkit_operator"],
    state:account==="inactive"?"disabled":"active", storeCount:"1", periods:position, dataRows:position,
  }));
  state.directory.mockResolvedValue({schemaVersion:"member-resource-directory-v1",observedAt:"2026-10-10T00:00:00Z",organizationId:"org-B",members});
  state.pointLimits.mockResolvedValue({organizationId:"org-B", members:members.slice(0,2).reverse().map((m,i)=>({
    ...m,configured:i===0,monthlyLimit:i?"0":"25",reserved:i?"0":"2",consumed:i?"0":"3",remaining:i?"0":"20",
    version:i?"0":"9",monthStart:"2026-10-01T00:00:00Z",monthEnd:"2026-11-01T00:00:00Z",
  }))});
}
it("filters balances and limits once by account or id and keeps exact saves and drafts separate",async()=>{
 membersWithSameName();
 state.context.permissions=["workbench.organization_member.read","workbench.organization_member.manage","workbench.commercial.read"];
 const view=render(tree());
 const limits=within(screen.getByRole("region",{name:"成员 AI 点数月度上限"}));
 const resources=within(screen.getByRole("region",{name:"成员资源目录"}));
 const search=screen.getByRole("textbox",{name:"搜索成员"});
 await limits.findByText("25 / 月");
 await userEvent.type(search,"SECOND@");
 expect(resources.getAllByRole("row")).toHaveLength(2);
 expect(limits.getAllByRole("row")).toHaveLength(2);
 expect(limits.getByText(/已消费 3 · 预留 2/)).toBeVisible();
 const target=limits.getByRole("textbox",{name:/second@example.test/});
 await userEvent.clear(target);await userEvent.type(target,"40");
 await userEvent.clear(search);await userEvent.type(search,"identity-first-7");
 expect(limits.getByText("未分配，不能消费")).toBeVisible();
 expect(limits.getByRole("textbox",{name:/first@example.test/})).toHaveValue("");
 await userEvent.clear(search);await userEvent.type(search,"second@");
 expect(limits.getByRole("textbox")).toHaveValue("40");
 expect(state.directory).toHaveBeenCalledOnce();expect(state.pointLimits).toHaveBeenCalledOnce();
 expect(state.save).not.toHaveBeenCalled();
 await userEvent.click(limits.getByRole("button",{name:"保存上限"}));
 expect(state.save).toHaveBeenCalledWith({expectedUserId:"actor",expectedOrganizationId:"org-B"},"identity-second-7","40","9",expect.any(String));
 expect(state.directory).toHaveBeenCalledOnce();
 await waitFor(()=>expect(state.pointLimits).toHaveBeenCalledTimes(2));
 state.context.permissions=["workbench.organization_member.read"];view.rerender(tree());
 expect(screen.getByRole("textbox",{name:"搜索成员"})).toHaveValue("");
 const readOnly=within(screen.getByRole("region",{name:"成员 AI 点数月度上限"}));
 expect(await readOnly.findByText("25 / 月")).toBeVisible();
 expect(readOnly.queryByRole("textbox")).toBeNull();
});
it("respects the active-only limits service and keeps an independent read when balances fail",async()=>{
 membersWithSameName();
 render(tree());
 const limits=within(screen.getByRole("region",{name:"成员 AI 点数月度上限"}));
 await limits.findByText("25 / 月");
 await userEvent.selectOptions(screen.getByLabelText("成员状态"),"inactive");
 expect(screen.getByText("inactive@example.test")).toBeVisible();
 expect(limits.queryByText("25 / 月")).toBeNull();
 expect(limits.getByText(/仅有效成员/)).toBeVisible();
 await userEvent.selectOptions(screen.getByLabelText("成员状态"),"active");
 await userEvent.type(screen.getByLabelText("搜索成员"),"inactive@");
 expect(limits.getByText(/没有匹配/)).toBeVisible();
 state.directory.mockRejectedValue(new Error("unavailable"));
 await userEvent.click(screen.getByRole("button",{name:"刷新成员资源"}));
 await userEvent.clear(screen.getByLabelText("搜索成员"));
 expect(limits.getByText("25 / 月")).toBeVisible();
 expect(limits.queryByRole("button",{name:"保存上限"})).toBeNull();
 expect(state.save).not.toHaveBeenCalled();
});
it("uses effective member management permission for a configured administrator",async()=>{
 state.context.roles=["configured-protected-admin"];state.context.permissions=["workbench.organization_member.read","workbench.organization_member.manage","workbench.commercial.read"];
 state.pointLimits.mockResolvedValue({organizationId:"org-B",members:[{unitVersion:"ai-micropoint-v1",memberId:"grant",displayName:"成员甲",loginName:"admin@example.test",roles:[],configured:true,monthlyLimit:"25",consumed:"3",reserved:"2",remaining:"20",version:"1",monthStart:"2026-10-01T00:00:00Z",monthEnd:"2026-11-01T00:00:00Z"}]});
 const view=render(tree());expect(await screen.findByLabelText("成员甲 · admin@example.test AI 点数月度上限")).toBeEnabled();
 state.context.permissions=["workbench.organization_member.read"];view.rerender(tree());
 expect(screen.queryByLabelText("成员甲 · admin@example.test AI 点数月度上限")).not.toBeInTheDocument();
});

it.each([false,undefined])("hides storage when the deployment does not advertise availability (%s)",async available=>{
 state.context.storageCapacityAvailable=available;render(tree());await screen.findByText("基础方案");
 expect(screen.queryByRole("region",{name:"企业存储容量"})).not.toBeInTheDocument();
 expect(screen.queryByText(/每企业默认 5 GiB/)).not.toBeInTheDocument();
});
it("shows storage only when deployment availability is explicitly true",async()=>{
 state.context.storageCapacityAvailable=true;render(tree());await waitFor(()=>expect(screen.getByRole("region",{name:"企业存储容量"})).toBeVisible());
});

it("hides the previous store total on refresh failure rather than projecting a zero", async () => {
  render(tree());
  const panel = screen.getByRole("region", { name: "店铺资源" });
  expect(await within(panel).findByText("37 家")).toBeVisible();
  state.stores.mockRejectedValue(new Error("private store detail"));
  await userEvent.click(screen.getByRole("button", { name: "刷新资源" }));
  expect(await within(panel).findByRole("alert")).toHaveTextContent("本次未取得店铺记录数");
  expect(within(panel).queryByText("37 家")).not.toBeInTheDocument();
  expect(within(panel).queryByText("0 家")).not.toBeInTheDocument();
  expect(within(panel).queryByText(/private store detail/)).not.toBeInTheDocument();
});

it("ignores a previous organization's late store count", async () => {
  let finish!: (value: unknown) => void;
  state.stores.mockReturnValueOnce(new Promise(resolve => { finish = resolve; })).mockResolvedValue({ items: [], pagination: { total: 2, page: 1, pageSize: 1 } });
  const view = render(tree());
  state.context.effectiveOrganization = { id: "org-C", name: "企业丙" };
  view.rerender(tree());
  expect(await screen.findByText("2 家")).toBeVisible();
  await act(async () => finish({ items: [], pagination: { total: 999, page: 1, pageSize: 1 } }));
  expect(screen.queryByText("999 家")).not.toBeInTheDocument();
});

it("uses prepaid resource balances and monthly point limits without calling retired Token allocations",async()=>{const fetcher=vi.fn();vi.stubGlobal("fetch",fetcher);render(tree());expect(await screen.findByText("基础方案")).toBeVisible();expect(screen.getByRole("region",{name:"成员 AI 点数月度上限"})).toBeVisible();expect(screen.queryByText("成员 AI Token 分配")).not.toBeInTheDocument();expect(fetcher).not.toHaveBeenCalled();expect(await within(screen.getByRole("region",{name:"店铺资源"})).findByText("37 家")).toBeVisible();expect(screen.getByRole("link",{name:"管理源账号"})).toBeVisible();});

it.each(["PERMISSION_DENIED", "DEPENDENCY_UNAVAILABLE", "AUTHENTICATION_REQUIRED", "ORGANIZATION_ACCESS_REVOKED"])("hides stale facts on %s and preserves separate SourceAccount entry", async code => {
  state.read.mockResolvedValueOnce(commercialOverviewFixture()).mockRejectedValue({ code, message: "private token" });
  render(tree()); await screen.findByText("基础方案");
  await userEvent.click(screen.getByRole("button", { name: "刷新资源" }));
  expect(await screen.findByText(/本次未取得店铺服务与权益/)).toBeVisible();
  const fallbackMetrics = screen.getByRole("region", { name: "企业资源余额" });
  expect(within(fallbackMetrics).getAllByRole("heading", { level: 3 })).toHaveLength(3);
  expect(await within(fallbackMetrics).findByText("9007199254.740993 点")).toBeVisible();
  expect(screen.queryByText("基础方案")).not.toBeInTheDocument();
  expect(screen.queryByText("无订阅")).not.toBeInTheDocument();
  expect(screen.queryByText(/private token/)).not.toBeInTheDocument();
  expect(screen.getByRole("link", { name: "管理源账号" })).toBeVisible();
});

it.each(["organization", "actor", "roles", "permissions", "switching", "logout", "revoke"])("clears facts immediately on %s", async kind => {
  const view = render(tree()); await screen.findByText("基础方案");
  state.read.mockReturnValue(new Promise(() => {}));
  if (kind === "organization") state.context.effectiveOrganization = { id: "org-C", name: "企业丙" };
  if (kind === "actor") state.context.user = { id: "other" };
  if (kind === "permissions") state.context.permissions = [];
  if (kind === "roles") state.context.roles = ["listingkit_viewer"]; state.context.permissions = ["workbench.task.read","workbench.store.read","workbench.source_account.read","workbench.organization_member.read","workbench.commercial.read"];
  if (kind === "switching") state.context.isSwitching = true;
  if (kind === "logout") state.context.user = null;
  if (kind === "revoke") state.context.blockingError = { code: "ORGANIZATION_ACCESS_REVOKED" };
  view.rerender(tree());
  expect(screen.queryByText("基础方案")).not.toBeInTheDocument();
});

it("ignores late results after switching organizations", async () => {
  let finish!: (value: ReturnType<typeof commercialOverviewFixture>) => void;
  state.read.mockReturnValueOnce(new Promise(resolve => { finish = resolve; })).mockResolvedValue(commercialOverviewFixture("org-C"));
  const view = render(tree());
  state.context.effectiveOrganization = { id: "org-C", name: "企业丙" }; view.rerender(tree());
  await screen.findByText("基础方案");
  const stale = commercialOverviewFixture(); if(stale.store_services.state==="available")stale.store_services.value.records=999;
  await act(async () => finish(stale));
  expect(screen.queryByText("999 家")).not.toBeInTheDocument();
});
