import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { RolePermissions } from "./role-permissions";
import { MemberError } from "@/lib/api/members";
import type { EnterpriseRoles } from "@/lib/api/enterprise-roles";
const api = vi.hoisted(() => ({ read: vi.fn(), create: vi.fn(), save: vi.fn() }));
vi.mock("@/lib/api/enterprise-roles", async original => ({ ...(await original<typeof import("@/lib/api/enterprise-roles")>()), getEnterpriseRoles: api.read, createEnterpriseRole: api.create, saveEnterpriseRole: api.save }));
const key="sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01";
const role={id:key,name:"客服",modules:["members"],version:1,system:false};
const data: EnterpriseRoles={schemaVersion:"enterprise-roles-v1",userId:"actor",organizationId:"org",items:[{id:"listingkit_admin",name:"管理员",modules:["members"],version:0,system:true},role],catalog:[{id:"members",group:"我的账户",label:"成员与权限",available:true,permissions:[]},{id:"reports",group:"AI工作台",label:"我的报告",available:false,permissions:[]}],canManage:true,canCreate:true,remainingSlots:63};
beforeEach(()=>{Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});});
afterEach(()=>{cleanup();sessionStorage.clear();vi.clearAllMocks();});
function mount(value = data){api.read.mockResolvedValue(value);const client=new QueryClient({defaultOptions:{queries:{retry:false}}});return render(<QueryClientProvider client={client}><RolePermissions scope={{expectedUserId:"actor",expectedOrganizationId:"org"}} organizationName="试用企业" /></QueryClientProvider>);}
const browserModule={id:"store-browser",group:"店铺中心",label:"店铺浏览器使用",available:true,permissions:["workbench.store.read","workbench.store.browser.use"]};
it.each([true,false])("shows fixed system modules as read-only inclusion when canManage=%s",async canManage=>{
 mount({...data,canManage,canCreate:canManage,catalog:[...data.catalog,browserModule]});const user=userEvent.setup();
 await user.click(await screen.findByRole("button",{name:"查看权限：管理员"}));
 const editor=within(screen.getByRole("dialog",{name:"查看角色权限"})).getByRole("region",{name:"角色模块权限"});
 const list = within(editor).getByRole("region", { name: "模块权限列表" });
 expect(within(list).getAllByRole("heading", { level: 4 }).map(heading => heading.textContent)).toEqual(["我的账户", "AI工作台", "店铺中心"]);
 expect(list.querySelector("details")).toBeNull();
 expect(within(within(editor).getByText("成员与权限").parentElement!).getByText("暂无法确认操作权限")).toBeVisible();
 expect(within(screen.getByText("店铺浏览器使用").parentElement!).getByText("未包含")).toBeVisible();
 expect(within(screen.getByText("我的报告").parentElement!).getByText("尚未开放")).toBeVisible();
 expect(within(editor).queryByRole("button",{name:/添加|移除|保存/})).not.toBeInTheDocument();
 expect(within(editor).queryByText("展开一级菜单，添加或移除子菜单，完成后点击保存。")).not.toBeInTheDocument();
 expect(api.save).not.toHaveBeenCalled();expect(api.create).not.toHaveBeenCalled();
});
it("keeps the browser module explicitly selectable for custom roles",async()=>{
 api.save.mockResolvedValue({role:{...role,modules:["members","store-browser"],version:2}});
 mount({...data,catalog:[...data.catalog,browserModule]});const user=userEvent.setup();
 await user.click(await screen.findByRole("button",{name:"配置权限：客服"}));
 await user.click(screen.getByRole("button",{name:"添加店铺浏览器使用"}));
 expect(screen.getByRole("button",{name:"移除店铺浏览器使用"})).toBeEnabled();
 await user.click(screen.getByRole("button",{name:"保存"}));await waitFor(()=>expect(api.save).toHaveBeenCalledOnce());
 expect(api.save.mock.calls[0][2]).toBe(key);expect(api.save.mock.calls[0][3]).toEqual({modules:["members","store-browser"],expectedVersion:1});
});

it.each([true, false])("shows only the administrator operations granted by the server (wallet grant: %s)", async (walletGrant) => {
  const plans = {
    id: "plans", group: "套餐与权益", label: "套餐与权益（查看）", available: true,
    permissions: ["workbench.commercial.read"],
  };
  const members = { ...data.catalog[0], label: "成员与权限（查看）" };
  const user = userEvent.setup();
  mount({
    ...data,
    items: [{ ...data.items[0], modules: ["plans", "members"] }, role],
    catalog: [plans, members],
    administratorPermissions: [
      "workbench.commercial.read", "workbench.commercial.purchase",
      "workbench.organization_member.read", "workbench.organization_member.manage",
      ...(walletGrant ? ["workbench.commercial.wallet_topup"] : []),
    ],
  });
  await user.click(await screen.findByRole("button", { name: "查看权限：管理员" }));
  const editor = within(screen.getByRole("dialog", { name: "查看角色权限" }));
  for (const label of ["查看套餐与权益", "购买资源", "查看成员", "邀请成员", "管理自定义角色", "调整成员角色"]) {
    expect(editor.getByText(label)).toBeVisible();
  }
  expect(!!editor.queryByText("企业钱包充值")).toBe(walletGrant);
  expect(editor.queryByText("成员与权限（查看）")).not.toBeInTheDocument();
  await user.click(editor.getByRole("button", { name: "关闭" }));
  await user.click(screen.getByRole("button", { name: "配置权限：客服" }));
  const custom = within(screen.getByRole("dialog", { name: "配置角色权限" }));
  expect(custom.getByText("套餐与权益（查看）")).toBeVisible();
  expect(custom.getByText("成员与权限（查看）")).toBeVisible();
  expect(custom.queryByText("购买资源")).not.toBeInTheDocument();
});
it("saves only available modules with the displayed role revision",async()=>{
 api.save.mockResolvedValue({role:{...role,modules:[],version:2}});mount();const user=userEvent.setup();
 await user.click(await screen.findByRole("button",{name:"配置权限：客服"}));await user.click(screen.getByRole("button",{name:"移除成员与权限"}));
 await user.click(screen.getByRole("button",{name:"保存"}));await waitFor(()=>expect(api.save).toHaveBeenCalledOnce());expect(api.save.mock.calls[0][2]).toBe(key);expect(api.save.mock.calls[0][3]).toEqual({modules:[],expectedVersion:1});
});
it("retains the exact creation key and payload after a lost response",async()=>{
 api.create.mockRejectedValueOnce(new Error("response lost")).mockResolvedValueOnce({role});mount();const user=userEvent.setup();
 await user.click(await screen.findByRole("button",{name:"新建角色"}));await user.type(screen.getByRole("textbox",{name:/角色名称/}),"客服");await user.click(screen.getByRole("button",{name:"创建"}));
 await screen.findByRole("button",{name:"按原请求保存角色"});expect(screen.queryByRole("dialog",{name:"新建角色"})).not.toBeInTheDocument();
 await user.click(screen.getByRole("button",{name:"按原请求保存角色"}));await waitFor(()=>expect(api.create).toHaveBeenCalledTimes(2));expect(api.create.mock.calls[1][1]).toBe(api.create.mock.calls[0][1]);expect(api.create.mock.calls[1][2]).toEqual(api.create.mock.calls[0][2]);expect(api.create.mock.calls[1][2]).toEqual({name:"客服",modules:[]});
});

it("returns focus to the chosen role after cancelling without saving", async () => {
  mount();
  const user = userEvent.setup();
  const button = await screen.findByRole("button", { name: "配置权限：客服" });
  await user.click(button);
  const dialog = screen.getByRole("dialog", { name: "配置角色权限" });
  await user.click(within(dialog).getByRole("button", { name: "移除成员与权限" }));
  await user.click(within(dialog).getByRole("button", { name: "取消" }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(button).toHaveFocus();
  expect(api.save).not.toHaveBeenCalled();
});

it("explains why role creation is unavailable", async () => {
  mount({ ...data, canCreate: false, remainingSlots: 0 });
  expect(await screen.findByRole("button", { name: "新建角色" })).toBeDisabled();
  expect(screen.getByText("当前企业没有可用的角色名额")).toBeVisible();
});

it("hides previously loaded roles when a save detects that authority has changed", async () => {
  api.save.mockRejectedValue(new MemberError(403, "PERMISSION_DENIED"));
  mount();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "配置权限：客服" }));
  const dialog = screen.getByRole("dialog", { name: "配置角色权限" });
  await user.click(within(dialog).getByRole("button", { name: "移除成员与权限" }));
  await user.click(within(dialog).getByRole("button", { name: "保存" }));
  expect(await screen.findByRole("heading", { name: "角色权限暂不可用" })).toBeVisible();
  expect(screen.queryByRole("region", { name: "企业角色" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "新建角色" })).not.toBeInTheDocument();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

const pendingRoleKey = 'enterprise-role.intent:["actor","org"]';
const operation = "4841d296-ef14-4c16-8d25-a7667e534feb";
const pendingSave = { key: operation, id: key, input: { modules: ["store-browser"], expectedVersion: 1 } };
const allRoles = { ...data, catalog: [...data.catalog, browserModule] };

it("explains the original removal after reopening and retries exactly the save that clears all modules", async () => {
  api.save.mockRejectedValueOnce(new Error("response lost")).mockResolvedValueOnce({ role: { ...role, modules: [], version: 2 } });
  const first = mount();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "配置权限：客服" }));
  await user.click(screen.getByRole("button", { name: "移除成员与权限" }));
  await user.click(screen.getByRole("button", { name: "保存" }));
  await screen.findByRole("button", { name: "按原请求保存角色" });
  first.unmount();
  mount();

  const recovery = await screen.findByRole("region", { name: "待核实的角色保存" });
  expect(screen.getByRole("row", { name: /客服/ })).toHaveTextContent("成员与权限");
  expect(recovery).toHaveTextContent("试用企业");
  expect(recovery).toHaveTextContent("客服");
  expect(recovery).toHaveTextContent("原版本 1");
  expect(recovery).toHaveTextContent(/移除.*成员与权限/);
  expect(recovery).toHaveTextContent("清空全部模块权限");
  expect(recovery).toHaveTextContent(api.save.mock.calls[0][1]);
  expect(api.save).toHaveBeenCalledOnce();

  const retry = within(recovery).getByRole("button", { name: "按原请求保存角色" });
  expect(retry).toHaveAccessibleDescription(/可能.*保存/);
  await user.click(retry);
  await waitFor(() => expect(api.save).toHaveBeenCalledTimes(2));
  expect(api.save.mock.calls[1].slice(1)).toEqual(api.save.mock.calls[0].slice(1));
  expect(api.save.mock.calls[1].slice(2)).toEqual([key, { modules: [], expectedVersion: 1 }]);
  await waitFor(() => expect(sessionStorage.getItem(pendingRoleKey)).toBeNull());
});

it("shows the actual modules to add and remove for the retained role", async () => {
  sessionStorage.setItem(pendingRoleKey, JSON.stringify(pendingSave));
  mount(allRoles);
  const recovery = await screen.findByRole("region", { name: "待核实的角色保存" });
  expect(recovery).toHaveTextContent(/新增.*店铺浏览器使用/);
  expect(recovery).toHaveTextContent(/移除.*成员与权限/);
  expect(recovery).not.toHaveTextContent("清空");
  expect(recovery).not.toHaveTextContent("我的报告");
  expect(api.save).not.toHaveBeenCalled();
});

it.each<[string, EnterpriseRoles]>([
  ["missing role", { ...allRoles, items: [data.items[0]] }],
  ["missing module", data],
  ["unavailable module", { ...data, catalog: [...data.catalog, { ...browserModule, available: false }] }],
  ["no management permission", { ...allRoles, canManage: false, canCreate: false }],
])("retains the original request without a blind retry for %s", async (_, current) => {
  const raw = JSON.stringify(pendingSave);
  sessionStorage.setItem(pendingRoleKey, raw);
  mount(current);
  const recovery = await screen.findByRole("region", { name: "待核实的角色保存" });
  expect(recovery).toHaveTextContent(operation);
  expect(recovery).toHaveTextContent(/无法|暂不能/);
  const retry = within(recovery).getByRole("button", { name: "按原请求保存角色" });
  expect(retry).toBeDisabled();
  await userEvent.click(retry);
  expect(api.save).not.toHaveBeenCalled();
  expect(sessionStorage.getItem(pendingRoleKey)).toBe(raw);
});

it("keeps the original version and avoids presenting newer modules as the original diff", async () => {
  sessionStorage.setItem(pendingRoleKey, JSON.stringify(pendingSave));
  api.save.mockResolvedValueOnce({ role: { ...role, modules: pendingSave.input.modules, version: 2 } });
  mount({ ...allRoles, items: [{ ...role, version: 3 }] });

  const recovery = await screen.findByRole("region", { name: "待核实的角色保存" });
  expect(recovery).toHaveTextContent("原版本 1");
  expect(recovery).toHaveTextContent("当前版本 3");
  expect(recovery).toHaveTextContent("店铺浏览器使用");
  expect(recovery).not.toHaveTextContent(/移除.*成员与权限/);
  await userEvent.click(within(recovery).getByRole("button", { name: "按原请求保存角色" }));
  expect(api.save).toHaveBeenCalledWith(expect.objectContaining({ expectedUserId: "actor", expectedOrganizationId: "org" }), operation, key, pendingSave.input);
  await waitFor(() => expect(sessionStorage.getItem(pendingRoleKey)).toBeNull());
});

it.each([[403, "PERMISSION_DENIED"], [409, "ORGANIZATION_CONTEXT_CHANGED"], [409, "MEMBER_OPERATION_CONFLICT"], [400, "INVALID_REQUEST"]] as const)(
  "never treats %s %s after a lost save as proof it did not run",
  async (status, code) => {
    const raw = JSON.stringify(pendingSave);
    sessionStorage.setItem(pendingRoleKey, raw);
    api.save.mockRejectedValueOnce(new MemberError(status, code));
    mount(allRoles);
    await userEvent.click(await screen.findByRole("button", { name: "按原请求保存角色" }));
    expect(api.save).toHaveBeenCalledOnce();
    expect(sessionStorage.getItem(pendingRoleKey)).toBe(raw);
    if (code === "PERMISSION_DENIED" || code === "ORGANIZATION_CONTEXT_CHANGED") {
      expect(await screen.findByRole("heading", { name: "角色权限暂不可用" })).toBeVisible();
      expect(screen.queryByRole("button", { name: "按原请求保存角色" })).not.toBeInTheDocument();
    } else {
      expect(await screen.findByRole("alert")).toHaveTextContent(/尚未|未确认/);
      expect(screen.getByRole("button", { name: "新建角色" })).toBeDisabled();
    }
  },
);

it("shows the original name and selected modules when creating a role", async () => {
  const input = { name: "商品运营", modules: ["store-browser"] };
  sessionStorage.setItem(pendingRoleKey, JSON.stringify({ key: operation, id: "", input }));
  mount(allRoles);
  const recovery = await screen.findByRole("region", { name: "待核实的角色保存" });
  expect(recovery).toHaveTextContent(/新建.*商品运营/);
  expect(recovery).toHaveTextContent("店铺浏览器使用");
  expect(recovery).not.toHaveTextContent(/原版本|移除|清空/);
  expect(api.create).not.toHaveBeenCalled();
});

it.each(["before retry", "before receipt"])("does not overwrite a request replaced %s", async timing => {
  sessionStorage.setItem(pendingRoleKey, JSON.stringify(pendingSave));
  const replacement = JSON.stringify({ ...pendingSave, input: { modules: [], expectedVersion: 1 } });
  api.save.mockImplementationOnce(async () => {
    sessionStorage.setItem(pendingRoleKey, replacement);
    return { role: { ...role, modules: pendingSave.input.modules, version: 2 } };
  });
  mount(allRoles);
  const retry = await screen.findByRole("button", { name: "按原请求保存角色" });
  if (timing === "before retry") sessionStorage.setItem(pendingRoleKey, replacement);
  await userEvent.click(retry);
  expect(api.save).toHaveBeenCalledTimes(timing === "before retry" ? 0 : 1);
  expect(sessionStorage.getItem(pendingRoleKey)).toBe(replacement);
  expect(await screen.findByRole("alert")).toHaveTextContent(/重新打开/);
  api.save.mockReset();
});

it("allows a fresh read to resolve the original role without writing", async () => {
  sessionStorage.setItem(pendingRoleKey, JSON.stringify(pendingSave));
  mount({ ...allRoles, items: [data.items[0]] });
  expect(await screen.findByRole("button", { name: "按原请求保存角色" })).toBeDisabled();
  api.read.mockResolvedValue(allRoles);
  await userEvent.click(screen.getByRole("button", { name: "重新读取角色" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "按原请求保存角色" })).toBeEnabled());
  expect(api.save).not.toHaveBeenCalled();
});

it("retains the original save if the response belongs to another enterprise", async () => {
  api.save.mockRejectedValueOnce(new MemberError(409, "ORGANIZATION_CONTEXT_CHANGED"));
  mount();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "配置权限：客服" }));
  await user.click(screen.getByRole("button", { name: "移除成员与权限" }));
  await user.click(screen.getByRole("button", { name: "保存" }));
  expect(await screen.findByRole("heading", { name: "角色权限暂不可用" })).toBeVisible();
  expect(JSON.parse(sessionStorage.getItem(pendingRoleKey)!)).toEqual({
    key: api.save.mock.calls[0][1], id: key, input: { modules: [], expectedVersion: 1 },
  });
});
