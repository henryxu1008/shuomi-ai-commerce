import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { StrictMode } from "react";
import { createRequire } from "node:module";
import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { MembersPage } from "./members-page";
import { QueryProvider } from "@/components/providers/query-provider";
import { WORKBENCH_CONTEXT_QUERY_KEY } from "@/lib/api/workbench-context";

// Reuse the axe engine already installed by the repository's browser test dependency.
const load = createRequire(import.meta.url);
const axe = load(load.resolve("axe-core", {paths:[load.resolve("@axe-core/playwright")]})) as {run:(node:HTMLElement,options:unknown)=>Promise<{violations:unknown[]}>};

const state = vi.hoisted(() => ({ switching: false, org: "org", counts:{total:1,active:1,administrators:0,inactive:0} }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => ({ user: { id: "actor" }, effectiveOrganization: { id: state.org, name: "当前企业" }, roles: ["listingkit_admin"], permissions:["workbench.organization_member.manage"], isSwitching: state.switching, isLoading: false, selectionRequired: false, error: null, blockingError: null }) }));
const roleDefinitions=[{id:"listingkit_admin",name:"管理员",modules:[],version:0,system:true},{id:"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01",name:"查看成员",modules:["members"],version:1,system:false},{id:"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02",name:"商品运营",modules:["acquisition"],version:1,system:false}];
const result = {roleDefinitions, schemaVersion: "membership-v1", userId: "actor", organizationId: "org", canManage: false, assignableRoles: [], total: 1, items: [{ id: "grant", userId: "member", projectId: "project", organizationId: "org", displayName: "成员甲", loginName: "a@example.com", roles: ["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"], state: "active", createdAt: "2026-09-12T00:00:00Z", changedAt: "2026-09-12T00:00:00Z", observedVersion: "a".repeat(64), canChangeRole: false, canRemove: false, permissions: [] }] };
function withAdditionalReads(original:(url:string,init?:RequestInit)=>Promise<Response>) { return vi.fn((url:RequestInfo|URL,init?:RequestInit)=>{const path=String(url);if(path==="/api/account/members/summary")return Promise.resolve(Response.json({schemaVersion:"membership-summary-v1",userId:"actor",organizationId:state.org,...state.counts,source:"zitadel_authorization_v2",readAt:"2026-09-28T00:00:00Z"}));if(path==="/api/account/member-invitations/summary")return Promise.resolve(Response.json({schemaVersion:"membership-invitation-summary-v1",userId:"actor",organizationId:state.org,pending:0}));if(path==="/api/account/member-invitations"&&init?.method==="GET")return Promise.resolve(Response.json({schemaVersion:"membership-invitations-v1",userId:"actor",organizationId:state.org,items:[],total:0,pending:0,canNotify:true}));return original(String(url),init);});}
const clients: QueryClient[] = [];
beforeAll(() => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value: function (this: HTMLDialogElement) { this.open = true; } });
  Object.defineProperty(HTMLDialogElement.prototype, "close", { configurable: true, value: function (this: HTMLDialogElement) { this.open = false; } });
});
afterEach(() => { cleanup(); clients.splice(0).forEach(client => client.clear()); vi.unstubAllGlobals(); vi.restoreAllMocks(); state.switching = false; state.org = "org";state.counts={total:1,active:1,administrators:0,inactive:0}; sessionStorage.clear(); });
function page(client = new QueryClient()) { vi.stubGlobal("fetch",withAdditionalReads(globalThis.fetch)); clients.push(client); return <QueryClientProvider client={client}><MembersPage expectedUserId="actor" /></QueryClientProvider>; }
it("explains native management for protected members without offering role writes",async()=>{
  const value={...result,canManage:true,items:[{...result.items[0],roles:["listingkit_admin","platform_admin"]}]};
  const calls=vi.fn((url:string)=>Promise.resolve(Response.json(url.includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : value)));
  vi.stubGlobal("fetch",calls);render(page());
  await userEvent.click(await screen.findByRole("button",{name:"查看详情"}));
  const dialog=await screen.findByRole("dialog",{name:"成员详情"});
  expect(within(dialog).getByText(/企业身份管理后台/)).toBeVisible();
  expect(within(dialog).queryByRole("button",{name:/确认追加|确认撤销|保存角色|确认移除/})).not.toBeInTheDocument();
  expect(calls.mock.calls.every(call=>!String(call[0]).includes("business-roles"))).toBe(true);
});
it.each(["pending", "unknown"])("reads a retained %s role receipt without offering continuation or sending POST",async status=>{
  const key="ea0390e6-6fd0-4834-8e9c-277caf59c122",role="sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_03";
  const retained=JSON.stringify([{key,kind:"business_role_grant",target:"grant",input:{role,expectedVersion:"a".repeat(64)}}]);
  sessionStorage.setItem('membership.pending:["actor","org"]',retained);
  const receipt={schemaVersion:"membership-operation-v1",userId:"actor",organizationId:"org",id:key,kind:"business_role_grant",step:"conditional_role",status,targetUserId:"member",authorizationId:"grant",userEvidence:"",userAcknowledgment:null,acknowledgment:null,observation:"unavailable",observed:null};
  const calls=vi.fn((url:string,_init?:RequestInit)=>Promise.resolve(Response.json(url.endsWith(key) ? receipt : url.includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true})));
  vi.stubGlobal("fetch",calls);render(page());
  const read=await screen.findByRole("button",{name:"读取原回执"});
  expect(screen.queryByRole("button",{name:/^继续(原邀请|调整角色|移除成员)$/})).not.toBeInTheDocument();
  await userEvent.click(read);
  await waitFor(()=>expect(read).toBeEnabled());
  expect(calls.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
  expect(calls.mock.calls.filter(([url])=>url.endsWith("/verify"))).toHaveLength(0);
  expect(sessionStorage.getItem('membership.pending:["actor","org"]')).toBe(retained);
});
it("refreshes current context when GET recovers an acknowledged business-role receipt without resending", async()=>{
  const key="ea0390e6-6fd0-4834-8e9c-277caf59c122", role="sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_03";
  const retained=JSON.stringify([{key,kind:"business_role_grant",target:"grant",input:{role,expectedVersion:"a".repeat(64)}}]);
  sessionStorage.setItem('membership.pending:["actor","org"]',retained);
  const proof={result:"APPLIED",instanceId:"instance",organizationId:"org",projectId:"project",projectGrantId:"enterprise-grant",authorizationId:"grant",userId:"member",expectedSequence:"7",nativeSequence:"8",roleKey:role,direction:"ADD",dispatchId:"attempt"};
  const receipt={schemaVersion:"membership-operation-v1",userId:"actor",organizationId:"org",id:key,kind:"business_role_grant",step:"conditional_role",status:"acknowledged",targetUserId:"member",authorizationId:"grant",userEvidence:"",userAcknowledgment:null,acknowledgment:{id:"grant",at:"2026-10-29T00:00:00Z",conditionalRole:proof},observation:"unavailable",observed:null};
  const calls=vi.fn((url:string, _init?:RequestInit)=>Promise.resolve(Response.json(url.endsWith(key) ? receipt : url.includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true})));
  vi.stubGlobal("fetch",calls); const client=new QueryClient(); const invalidations=vi.spyOn(client,"invalidateQueries");render(page(client));
  expect(await screen.findByRole("heading",{name:"操作已获服务确认"})).toBeVisible();
  await waitFor(()=>expect(invalidations).toHaveBeenCalledWith({queryKey:WORKBENCH_CONTEXT_QUERY_KEY}));
  expect(calls.mock.calls.every(([,init])=>!init || (init as RequestInit).method !== "POST")).toBe(true);
  expect(sessionStorage.getItem('membership.pending:["actor","org"]')).toBe(retained);
});
it("labels the authorization member ID separately from its user ID",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockImplementation(()=>Promise.resolve(Response.json(result))));render(page());
 await userEvent.click(await screen.findByRole("button",{name:"查看详情"}));
 const dialog=await screen.findByRole("dialog",{name:"成员详情"});
 expect(within(dialog).getByText("成员 ID").nextElementSibling).toHaveTextContent("grant");
});
it("opens directory search and both filters for read-only members",async()=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(result)));render(page());
  await screen.findByText("成员甲");
  expect(screen.getByRole("textbox",{name:"搜索成员"})).toBeEnabled();
  expect(screen.getByRole("combobox",{name:"角色筛选"})).toBeEnabled();
  expect(screen.getByRole("combobox",{name:"状态筛选"})).toBeEnabled();
});
it("searches beyond page one, combines filters, and keeps controls after zero matches",async()=>{
  const last={...result.items[0],id:"grant-last",userId:"member-last",displayName:"目录目标",roles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02"], permissions: []};
  const calls=vi.fn((path:string)=>{
    const url=new URL(path,"http://localhost");const q=url.searchParams.get("q");
    if(url.pathname.endsWith("/grant-last"))return Promise.resolve(Response.json({...result,items:[last]}));
    if(q==="missing")return Promise.resolve(Response.json({...result,total:0,items:[]}));
    if(q==="目标")return Promise.resolve(Response.json({...result,total:1,items:[last]}));
    return Promise.resolve(Response.json({...result,total:21,items:url.searchParams.get("offset")==="20"?[last]:result.items}));
  });
  vi.stubGlobal("fetch",calls);render(page());const user=userEvent.setup();
  await user.click(await screen.findByRole("button",{name:"下一页"}));
  expect(await screen.findByText("目录目标")).toBeVisible();
  await user.type(screen.getByRole("textbox",{name:"搜索成员"}),"目标");
  await user.click(screen.getByRole("button",{name:"搜索"}));
  await waitFor(()=>expect(screen.getByText("第 1 页")).toBeVisible());
  await user.selectOptions(screen.getByRole("combobox",{name:"角色筛选"}),"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02");
  await user.selectOptions(screen.getByRole("combobox",{name:"状态筛选"}),"active");
  await waitFor(()=>expect(calls.mock.calls.some(([path])=>{const p=new URL(path,"http://localhost").searchParams;return p.get("q")==="目标"&&p.get("role")==="sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02"&&p.get("state")==="active"&&p.get("offset")==="0";})).toBe(true));
  expect(await screen.findByText("筛选结果 · 1 位成员")).toBeVisible();
  await user.click(screen.getByRole("button",{name:"查看详情"}));
  await waitFor(()=>expect(calls.mock.calls.some(([path])=>path.endsWith("/grant-last"))).toBe(true));
  await user.clear(screen.getByRole("textbox",{name:"搜索成员"}));await user.type(screen.getByRole("textbox",{name:"搜索成员"}),"missing");await user.click(screen.getByRole("button",{name:"搜索"}));
  expect(await screen.findByRole("heading",{name:"没有匹配的成员"})).toBeVisible();
  expect(screen.queryByText("目录目标")).not.toBeInTheDocument();
  expect(screen.getByRole("combobox",{name:"角色筛选"})).toBeEnabled();
  await user.click(screen.getByRole("button",{name:"清除筛选"}));
  expect(await screen.findByText("成员甲")).toBeVisible();expect(screen.getByRole("textbox",{name:"搜索成员"})).toHaveValue("");
  expect(screen.getByRole("combobox",{name:"角色筛选"})).toHaveValue("");expect(screen.getByRole("combobox",{name:"状态筛选"})).toHaveValue("");
});
it("cancels old filter results and leaves controls usable after read failure",async()=>{
  let complete!:(response:Response)=>void;let oldSignal:AbortSignal|undefined;
  vi.stubGlobal("fetch",vi.fn((path:string,init?:RequestInit)=>{
    const q=new URL(path,"http://localhost").searchParams.get("q");
    if(q==="old"){oldSignal=init?.signal as AbortSignal;return new Promise<Response>(resolve=>{complete=resolve;});}
    if(q==="failed")return Promise.resolve(Response.json({code:"DEPENDENCY_UNAVAILABLE",message:"",requestId:"",fieldErrors:[]},{status:503}));
    if(q==="new")return Promise.resolve(Response.json({...result,items:[{...result.items[0],displayName:"新查询成员"}]}));
    return Promise.resolve(Response.json(result));
  }));
  render(page());const user=userEvent.setup();await screen.findByText("成员甲");
  const input=screen.getByRole("textbox",{name:"搜索成员"});
  await user.type(input,"old");await user.click(screen.getByRole("button",{name:"搜索"}));
  expect(screen.queryByText("成员甲")).not.toBeInTheDocument();
  await user.clear(input);await user.type(input,"new");await user.click(screen.getByRole("button",{name:"搜索"}));
  expect(await screen.findByText("新查询成员")).toBeVisible();expect(oldSignal?.aborted).toBe(true);
  await act(async()=>complete(Response.json({...result,items:[{...result.items[0],displayName:"旧查询成员"}]})));
  expect(screen.queryByText("旧查询成员")).not.toBeInTheDocument();
  await user.clear(input);await user.type(input,"failed");await user.click(screen.getByRole("button",{name:"搜索"}));
  expect(await screen.findByRole("heading",{name:"成员服务暂不可用"})).toBeVisible();
  expect(screen.queryByText("新查询成员")).not.toBeInTheDocument();expect(input).toBeEnabled();
  await user.click(screen.getByRole("button",{name:"清除筛选"}));expect(await screen.findByText("成员甲")).toBeVisible();
});
it("does not report an unread retained receipt as UNKNOWN after returning to the page", async () => {
  const unknown = "4841d296-ef14-4c16-8d25-a7667e534feb", completed = "ea0390e6-6fd0-4834-8e9c-277caf59c122";
  const retained = JSON.stringify([unknown, completed].map((key, index) => ({key, kind:"role", target:`grant-${index}`, input:{role:"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02",expectedVersion:"a".repeat(64)}})));
  sessionStorage.setItem('membership.pending:["actor","org"]', retained);
  const receipt = {schemaVersion:"membership-operation-v1",userId:"actor",organizationId:"org",id:unknown,kind:"role",step:"update_authorization",status:"unknown",targetUserId:"member",authorizationId:"grant",userEvidence:"",userAcknowledgment:null,acknowledgment:null,observation:"unavailable",observed:null};
  const calls = vi.fn().mockImplementation(url => Promise.resolve(Response.json(
    String(url).endsWith(completed) ? {...receipt,id:completed,status:"acknowledged",acknowledgment:{id:"grant",at:"2026-09-27T00:00:00Z"}} :
    String(url).endsWith(unknown) ? receipt :
    String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[receipt],next:""} :
    {...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]}
  )));
  vi.stubGlobal("fetch", withAdditionalReads(calls)); render(page());
  expect(await screen.findByRole("button",{name:new RegExp(`${unknown}.*待核实`)})).toBeVisible();
  const unread = screen.getByRole("button",{name:new RegExp(completed)});
  expect(unread).toHaveTextContent("尚未读取回执");
  expect(unread).not.toHaveTextContent("待核实");
  await userEvent.setup().click(unread);
  expect(await screen.findByRole("heading",{name:"操作已获服务确认"})).toBeVisible();
  expect(screen.getByRole("button",{name:new RegExp(completed)})).toHaveTextContent("已有终局回执");
  expect(screen.getByRole("button",{name:new RegExp(unknown)})).toHaveTextContent("待核实");
  expect(sessionStorage.getItem('membership.pending:["actor","org"]')).toBe(retained);
  expect(calls.mock.calls.every(([,init])=>init.method === "GET")).toBe(true);
});
it.each(["acknowledged", "rejected", "unknown", "unreadable"])("previews a role while loading a retained %s receipt and only unlocks writes for a terminal result", async status => {
  const first = "4841d296-ef14-4c16-8d25-a7667e534feb";
  const second = "ea0390e6-6fd0-4834-8e9c-277caf59c122";
  const roles = [roleDefinitions[1].id, roleDefinitions[0].id];
  const member = { ...result.items[0], canChangeRole: true, canRemove: true };
  const retained = JSON.stringify([first, second].map(key => ({
    key, kind: "role", target: member.id, input: { role: roles[0], expectedVersion: member.observedVersion },
  })));
  sessionStorage.setItem('membership.pending:["actor","org"]', retained);
  const acknowledged = { id: member.id, at: "2026-09-27T00:00:00Z" };
  const receipt = {
    schemaVersion: "membership-operation-v1", userId: "actor", organizationId: "org",
    id: first, kind: "role", step: "update_authorization", status: "acknowledged",
    targetUserId: member.userId, authorizationId: member.id, userEvidence: "",
    userAcknowledgment: null, acknowledgment: acknowledged, observation: "unavailable", observed: null,
  };
  let finishRead!: (response: Response) => void;
  const calls = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method !== "GET") return Promise.resolve(Response.json({}, { status: 405 }));
    if (url.endsWith(first)) return Promise.resolve(Response.json(receipt));
    if (url.endsWith(second)) return new Promise<Response>(resolve => { finishRead = resolve; });
    if (url.includes("member-operations")) return Promise.resolve(Response.json({
      schemaVersion: "membership-operations-v1", userId: "actor", organizationId: "org", items: [], next: "",
    }));
    return Promise.resolve(Response.json({ ...result, canManage: true, assignableRoles: roles, items: [member] }));
  });
  vi.stubGlobal("fetch", calls);
  render(page());
  const user = userEvent.setup();

  expect(await screen.findByRole("heading", { name: "操作已获服务确认" })).toBeVisible();
  expect(screen.getByText("尚未读取回执")).toBeVisible();
  expect(finishRead).toBeUndefined();
  await user.click(screen.getByRole("button", { name: "查看／调整" }));
  const dialog = await screen.findByRole("dialog", { name: "成员详情" });
  const select = within(dialog).getByRole("combobox", { name: "新的成员角色" });
  const save = within(dialog).getByRole("button", { name: "保存角色" });
  expect(select).toBeEnabled();
  await user.selectOptions(select, roles[1]);
  expect(within(dialog).getByText("包含企业管理员的系统权限。")).toBeVisible();
  expect(save).toBeDisabled();
  await user.click(within(dialog).getByText("移除成员", { selector: "summary" }));
  const removeConfirmation = within(dialog).getByRole("checkbox", { name: /确认移除该成员/ });
  expect(removeConfirmation).toBeDisabled();
  await waitFor(() => expect(finishRead).toBeTypeOf("function"));

  const nextReceipt = status === "unreadable"
    ? Response.json({ code: "MEMBER_NOT_FOUND", message: "", requestId: "", fieldErrors: [] }, { status: 404 })
    : Response.json({ ...receipt, id: second, status, acknowledgment: status === "acknowledged" ? acknowledged : null });
  await act(async () => finishRead(nextReceipt));
  const terminal = status === "acknowledged" || status === "rejected";
  const notice = "上一项成员操作尚未确认，暂不能保存角色。";
  if (terminal) {
    await waitFor(() => expect(save).toBeEnabled());
    expect(removeConfirmation).toBeEnabled();
    expect(within(dialog).queryByText(notice)).not.toBeInTheDocument();
  } else {
    if (status === "unknown") {
      expect(await screen.findByRole("button", { name: new RegExp(`${second}.*待核实`) })).toBeVisible();
    }
    expect(within(dialog).getByText(notice)).toBeVisible();
    expect(save).toBeDisabled();
    expect(removeConfirmation).toBeDisabled();
    fireEvent.submit(save.closest("form")!);
  }
  expect(select).toHaveValue(roles[1]);
  expect(sessionStorage.getItem('membership.pending:["actor","org"]')).toBe(retained);
  expect(calls.mock.calls.every(([,init]) => init?.method === "GET")).toBe(true);
});
it("recovers durable pending in a new tab and keeps unrelated invitation available", async () => {
  const id = "ea0390e6-6fd0-4834-8e9c-277caf59c122";
  const receipt = {schemaVersion:"membership-operation-v1",userId:"actor",organizationId:"org",id,kind:"invite",step:"create_user",status:"unknown",targetUserId:"original-target",authorizationId:"",userEvidence:"",userAcknowledgment:null,acknowledgment:null,observation:"unavailable",observed:null};
  const calls = vi.fn().mockImplementation((url) => Promise.resolve(Response.json(String(url).endsWith(id) || String(url).endsWith("/verify") ? receipt : String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[receipt],next:""} : {...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]})));
  vi.stubGlobal("fetch", withAdditionalReads(calls));
  render(page());
  expect((await screen.findAllByText(id))[0]).toBeVisible();
  await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());
  const user = userEvent.setup();
  const read = await screen.findByRole("button", { name: "查看原结果" });
  const url = `/api/account/member-operations/${id}`;
  await waitFor(() => expect(calls.mock.calls.filter(([path]) => path === url)).toHaveLength(1));
  await waitFor(() => expect(screen.getByRole("button",{name:"继续原邀请"})).toBeEnabled());
  await user.click(read);
  await waitFor(() => expect(calls.mock.calls.filter(([path]) => path === url)).toHaveLength(2));
  expect(calls.mock.calls.every(([,init])=>init.method === "GET")).toBe(true);
  const resume = screen.getByRole("button", { name: "继续原邀请" });
  expect(resume).toHaveAccessibleDescription(/original-target.*尚未发送/);
  await waitFor(() => expect(resume).toBeEnabled());
  await user.click(resume);
  expect(calls.mock.calls.filter(([,init]) => init.method === "POST").map(([path]) => path)).toEqual([url + "/verify"]);
});
it("retains an advanced GET receipt across selection and stale pending refetches, closing only its own record",async()=>{
  const first="4841d296-ef14-4c16-8d25-a7667e534feb", second="ea0390e6-6fd0-4834-8e9c-277caf59c122";
  sessionStorage.setItem('membership.pending:["actor","org"]',JSON.stringify({key:first,kind:"role",target:"grant",input:{role:"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02",expectedVersion:"a".repeat(64)}}));
  const receipt={schemaVersion:"membership-operation-v1",userId:"actor",organizationId:"org",id:first,kind:"role",step:"update_authorization",status:"unknown",targetUserId:"member",authorizationId:"grant",userEvidence:"",userAcknowledgment:null,acknowledgment:null,observation:"unavailable",observed:null};
  const other={...receipt,id:second,targetUserId:"other",authorizationId:"other-grant"};
  let reads=0;
  const calls=vi.fn().mockImplementation(url=>Promise.resolve(Response.json(String(url).endsWith(second) ? {...other,status:++reads===1 ? "rejected" : "unknown"} : String(url).endsWith(first) ? receipt : String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[receipt,other],next:""} : {...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]})));
  vi.stubGlobal("fetch", withAdditionalReads(calls));render(page());const user=userEvent.setup();
  await user.click(await screen.findByRole("button",{name:new RegExp(second)}));
  expect(await screen.findByRole("button",{name:"关闭回执"})).toBeEnabled();
  await user.click(screen.getByRole("button",{name:new RegExp(first)}));
  await user.click(screen.getByRole("button",{name:new RegExp(second)}));
  await waitFor(()=>expect(reads).toBe(2));
  expect(screen.getByRole("button",{name:"关闭回执"})).toBeEnabled();
  await user.click(screen.getByRole("button",{name:"关闭回执"}));
  await user.click(screen.getByRole("button",{name:"刷新待处理操作"}));
  await waitFor(()=>expect(screen.queryByRole("button",{name:new RegExp(second)})).not.toBeInTheDocument());
  expect(sessionStorage.getItem('membership.pending:["actor","org"]')).toContain(first);
  expect(screen.getByRole("button",{name:/^继续(原邀请|调整角色|移除成员)$/})).toBeEnabled();
});
it("does not send a new invitation when its local recovery record cannot be saved",async()=>{
  const calls=vi.fn().mockImplementation(url=>Promise.resolve(Response.json(String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]})));
  vi.stubGlobal("fetch", withAdditionalReads(calls));render(page());const user=userEvent.setup();
  await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());await user.click(screen.getByRole("button",{name:"邀请成员"}));
  await user.type(screen.getByRole("textbox",{name:"受邀邮箱"}),"new@example.com");
  vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new Error("storage unavailable");});
  await user.click(screen.getByRole("button",{name:"发送邀请邮件"}));
  expect(calls.mock.calls.every(([,init])=>init.method === "GET")).toBe(true);
  expect(screen.queryByRole("button",{name:/^继续(原邀请|调整角色|移除成员)$/})).not.toBeInTheDocument();
});
it("blocks a fresh invitation when its retained create key cannot be read", async () => {
  sessionStorage.setItem('invitation.create:["actor","org"]', "broken-json");
  vi.stubGlobal("fetch", withAdditionalReads(vi.fn(url => Promise.resolve(Response.json(String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]})))));
  render(page());
  await screen.findByText("成员甲");
  expect(await screen.findByRole("button", {name: "邀请成员"})).toBeDisabled();
});
it("uses backend capability instead of context role names", async () => {
  vi.stubGlobal("fetch", vi.fn().mockImplementation(() => Promise.resolve(Response.json(result))));
  render(page()); expect(await screen.findByText("成员甲")).toBeVisible();
  expect(screen.queryByRole("button", { name: "邀请成员" })).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "移除成员" })).not.toBeInTheDocument();
});
it("keeps the member totals and shows identity, status, and join time in the member table", async () => {
  state.counts={total:3,active:2,administrators:1,inactive:1};
  vi.stubGlobal("fetch", vi.fn().mockImplementation(() => Promise.resolve(Response.json({ ...result, total: 3, items: [
    { ...result.items[0], displayName: "管理员甲", roles: ["listingkit_admin"], permissions: ["listingkit.admin.read","listingkit.admin.write","product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.agent.configure","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.knowledge.manage","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.store.delete","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.organization_member.manage","workbench.commercial.read","workbench.commercial.purchase","workbench.commercial.wallet_topup"], state: "active", createdAt: "2026-09-12T00:00:00Z", changedAt: "2026-09-13T00:00:00Z" },
    { ...result.items[0], id: "grant-2", userId: "user-2", displayName: "成员乙", roles: ["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"], permissions: [], state: "active", createdAt: "2026-09-11T00:00:00Z", changedAt: "2026-09-13T00:00:00Z" },
    { ...result.items[0], id: "grant-3", userId: "user-3", displayName: "成员丙", roles: ["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"], permissions: [], state: "inactive", createdAt: "2026-09-10T00:00:00Z", changedAt: "2026-09-12T00:00:00Z" },
  ] }))));
  render(page());
  const summary = await screen.findByRole("region", { name: "成员目录摘要" });
  expect(within(summary).getByText("正式成员")).toBeVisible();
  expect(within(summary).getByText("管理员")).toBeVisible();
  expect(within(summary).getByText("邀请中")).toBeVisible();
  expect(within(summary).getByText("已停用")).toBeVisible();
  expect(await within(summary).findByText("2", { exact: true })).toBeVisible();
  expect(within(summary).getAllByText("1", { exact: true })).toHaveLength(2);
  expect(within(summary).getByText("0", { exact: true })).toBeVisible();
  const table = screen.getByRole("table", { name: "当前企业成员" });
  expect(within(table).getAllByRole("columnheader").map(header => header.textContent)).toEqual([
    "成员／登录账号", "角色", "状态", "加入时间", "操作",
  ]);
  const row = within(table).getByRole("row", { name: /管理员甲/ });
  const identity = within(row).getAllByRole("cell")[0];
  expect(identity).toHaveTextContent("管理员甲");
  expect(identity).toHaveTextContent("a@example.com");
  expect(row.querySelector("time")).toHaveAttribute("datetime", "2026-09-12T00:00:00Z");
  expect(within(row).getByText("有效")).toBeVisible();
  expect(within(table).getByText("已停用")).toBeVisible();
});
it("uses complete provider summary even when the directory page is incomplete", async () => {
  state.counts={total:21,active:20,administrators:3,inactive:1};
  vi.stubGlobal("fetch", vi.fn().mockImplementation(() => Promise.resolve(Response.json({
    ...result,
    total: 21,
    items: [{ ...result.items[0], roles: ["listingkit_admin"], permissions: ["listingkit.admin.read","listingkit.admin.write","product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.agent.configure","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.knowledge.manage","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.store.delete","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.organization_member.manage","workbench.commercial.read","workbench.commercial.purchase","workbench.commercial.wallet_topup"], state: "inactive" }],
  }))));
  render(page());
  const summary = await screen.findByRole("region", { name: "成员目录摘要" });
  expect(within(summary).queryByText("21", { exact: true })).not.toBeInTheDocument();
  expect(await within(summary).findByText("3", { exact: true })).toBeVisible();
  expect(within(summary).getByText("20", { exact: true })).toBeVisible();
});
it("starts a role edit with the member's current role", async () => {
  const data = {...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01","sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02"],items:[{...result.items[0],roles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02"], permissions: [],canChangeRole:true}]};
  vi.stubGlobal("fetch",vi.fn().mockImplementation(()=>Promise.resolve(Response.json(data))));
  render(page());
  await userEvent.setup().click(await screen.findByRole("button",{name:"查看／调整"}));
  const dialog = await screen.findByRole("dialog", { name: "成员详情" });
  const select = await within(dialog).findByRole("combobox", { name: "新的成员角色" });
  const current = within(dialog).getByText("当前角色", { selector: "dt" });
  expect(current.nextElementSibling).toHaveTextContent("商品运营");
  expect(select.closest("form")).toContainElement(current);
  expect(select).toHaveValue("sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02");
  expect(screen.getByRole("button", { name: "保存角色" })).toBeDisabled();
});
it("offers only details when a member has no different role to select", async () => {
  const member = { ...result.items[0], canChangeRole: true };
  const directory = { ...result, canManage: true, assignableRoles: [member.roles[0]], items: [member] };
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(Response.json(directory))));
  render(page());

  const view = await screen.findByRole("button", { name: "查看详情" });
  expect(screen.queryByRole("button", { name: "查看／调整" })).not.toBeInTheDocument();
  await userEvent.click(view);
  const dialog = screen.getByRole("dialog", { name: "成员详情" });
  expect(await within(dialog).findByText("当前没有其他可分配的角色。")).toBeVisible();
  expect(within(dialog).queryByRole("combobox", { name: "新的成员角色" })).not.toBeInTheDocument();
});
it("previews a replacement role with the enterprise's permission labels", async () => {
  const original = roleDefinitions[1];
  const target = { ...roleDefinitions[2], name: "渠道管理", modules: ["ai-channels", "members"] };
  const data = {
    ...result,
    roleDefinitions: [roleDefinitions[0], original, target],
    canManage: true,
    assignableRoles: [original.id, target.id],
    items: [{ ...result.items[0], canChangeRole: true }],
  };
  const catalog = {
    schemaVersion: "enterprise-roles-v1",
    userId: "actor",
    organizationId: "org",
    items: data.roleDefinitions,
    catalog: [
      { id: "members", group: "我的账户", label: "成员与权限（查看）", available: true, permissions: ["workbench.organization_member.read"] },
      { id: "ai-channels", group: "我的账户", label: "管理模型渠道", available: true, permissions: ["workbench.ai.channels.manage"] },
    ],
    canManage: true,
    canCreate: true,
    remainingSlots: 62,
  };
  vi.stubGlobal("fetch", vi.fn(url => Promise.resolve(Response.json(String(url).endsWith("/roles") ? catalog : data))));
  const user = userEvent.setup();
  render(page());
  await user.click(await screen.findByRole("button", { name: "查看／调整" }));
  const select = await screen.findByRole("combobox", { name: "新的成员角色" });
  await user.selectOptions(select, target.id);
  const preview = await screen.findByRole("list", { name: "角色包含的功能" });
  expect(within(preview).getByText("管理模型渠道")).toBeVisible();
  expect(within(preview).getByText("成员与权限（查看）")).toBeVisible();
  expect(select).toHaveAccessibleDescription("保存后，所选角色会替换当前角色。");
  expect(screen.getByRole("button", { name: "保存角色" })).toBeEnabled();
  await user.selectOptions(select, original.id);
  expect(screen.queryByRole("list", { name: "角色包含的功能" })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "保存角色" })).toBeDisabled();
});
const administratorGrants = [
  ["workbench.commercial.read", "查看套餐与权益"],
  ["workbench.commercial.purchase", "购买资源"],
  ["workbench.commercial.wallet_topup", "企业钱包充值"],
  ["workbench.organization_member.read", "查看成员"],
  ["workbench.organization_member.manage", "邀请成员", "管理自定义角色", "调整成员角色"],
];

it.each([
  { scenario: "all operations", permissions: administratorGrants.map(([permission]) => permission) },
  { scenario: "read permissions only", permissions: ["workbench.commercial.read", "workbench.organization_member.read"] },
  { scenario: "no permission details", permissions: undefined },
])("previews the administrator's actual grants with $scenario", async ({ permissions }) => {
  const administrator = { ...roleDefinitions[0], modules: ["plans", "members"] };
  const original = roleDefinitions[1];
  const data = {
    ...result,
    roleDefinitions: [administrator, original],
    canManage: true,
    assignableRoles: [administrator.id, original.id],
    items: [{ ...result.items[0], canChangeRole: true }],
  };
  const catalog = {
    schemaVersion: "enterprise-roles-v1",
    userId: "actor",
    organizationId: "org",
    items: data.roleDefinitions,
    catalog: [
      { id: "plans", group: "我的账户", label: "套餐与权益（查看）", available: true, permissions: ["workbench.commercial.read"] },
      { id: "members", group: "我的账户", label: "成员与权限（查看）", available: true, permissions: ["workbench.organization_member.read"] },
    ],
    canManage: true,
    canCreate: true,
    remainingSlots: 62,
  };
  const calls = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(url => {
    const roles = new URL(url, "http://localhost");
    if (roles.pathname !== "/api/account/roles") return Promise.resolve(Response.json(data));
    const includePermissions = roles.searchParams.get("include") === "administrator-permissions";
    return Promise.resolve(Response.json({ ...catalog, administratorPermissions: includePermissions ? permissions : undefined }));
  });
  vi.stubGlobal("fetch", calls);
  const user = userEvent.setup();
  render(page());
  await user.click(await screen.findByRole("button", { name: "查看／调整" }));
  const select = await screen.findByRole("combobox", { name: "新的成员角色" });
  await user.selectOptions(select, administrator.id);

  const preview = within(await screen.findByRole("list", { name: "角色包含的功能" }));
  expect(preview.getByText("套餐与权益")).toBeVisible();
  expect(preview.getByText("成员与权限")).toBeVisible();
  expect(preview.queryByText(/（查看）/)).not.toBeInTheDocument();
  for (const [permission, ...operations] of administratorGrants) {
    for (const operation of operations) {
      if (permissions?.includes(permission)) expect(preview.getByText(operation)).toBeVisible();
      else expect(preview.queryByText(operation)).not.toBeInTheDocument();
    }
  }
  expect(preview.queryAllByText("暂无法确认操作权限")).toHaveLength(permissions ? 0 : 2);
  await user.click(screen.getByRole("button", { name: "关闭成员详情" }));
  expect(screen.getByRole("row", { name: /成员甲.*查看成员/ })).toBeVisible();
  expect(calls.mock.calls.some(([url]) => url === "/api/account/roles?include=administrator-permissions")).toBe(true);
  expect(calls.mock.calls.every(([, init]) => init?.method === "GET")).toBe(true);
});
it.each([
  ["mutation",401,"AUTHENTICATION_REQUIRED"], ["mutation",403,"PERMISSION_DENIED"], ["mutation",409,"ORGANIZATION_CONTEXT_CHANGED"],
  ["receipt",401,"AUTHENTICATION_REQUIRED"], ["receipt",403,"PERMISSION_DENIED"], ["receipt",409,"ORGANIZATION_CONTEXT_CHANGED"],
  ["verify",401,"AUTHENTICATION_REQUIRED"], ["verify",403,"PERMISSION_DENIED"], ["verify",409,"ORGANIZATION_CONTEXT_CHANGED"],
])("quarantines stale directory after %s authority failure %s", async (route,status,code) => {
  const key="ea0390e6-6fd0-4834-8e9c-277caf59c122";
  let deny=false;
  const calls=vi.fn().mockImplementation((url,init)=> {
    const failure=()=>Response.json({code,message:"",requestId:"",fieldErrors:[]},{status:Number(status)});
    if(String(url).includes("member-operations")) {
      if(deny && (route==="receipt" || init.method==="POST")) return Promise.resolve(failure());
      return Promise.resolve(Response.json({code:"MEMBER_NOT_FOUND",message:"",requestId:"",fieldErrors:[]},{status:404}));
    }
    if(init.method==="POST") return Promise.resolve(failure());
    return Promise.resolve(Response.json({...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01","sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02"],items:[{...result.items[0],canChangeRole:true}]}));
  });
  vi.stubGlobal("fetch", withAdditionalReads(calls));render(page());const user=userEvent.setup();
  expect(await screen.findByText("成员甲")).toBeVisible();
  if(route==="mutation") {
    await user.click(screen.getByRole("button",{name:"查看／调整"}));
    await user.selectOptions(await screen.findByRole("combobox", { name: "新的成员角色" }), roleDefinitions[2].id);
    await user.click(await screen.findByRole("button",{name:"保存角色"}));
  } else {
    await act(async()=>{
      deny=route==="receipt";
      const retained = route === "verify"
        ? {key,kind:"invite",input:{email:"retained@example.test",firstName:"A",lastName:"B",role:roleDefinitions[2].id}}
        : {key,kind:"role",target:"grant",input:{role:roleDefinitions[2].id,expectedVersion:"a".repeat(64)}};
      sessionStorage.setItem('membership.pending:["actor","org"]', JSON.stringify(retained));
      window.dispatchEvent(new Event("membership-pending"));
    });
    if (route === "verify") {
      const resume = await screen.findByRole("button",{name:"继续原邀请"});
      await waitFor(() => expect(resume).toBeEnabled());
      deny = true;
      await user.click(resume);
      expect(calls.mock.calls.some(([url, init]) => String(url).endsWith(`/${key}/verify`) && init.method === "POST")).toBe(true);
    }
  }
  await waitFor(()=>expect(screen.queryByText("成员甲")).not.toBeInTheDocument());
  expect(screen.queryByRole("button",{name:"邀请成员"})).not.toBeInTheDocument();
  expect(screen.getByRole("button",{name:/^继续(原邀请|调整角色|移除成员)$/})).toBeDisabled();
  const retained=sessionStorage.getItem('membership.pending:["actor","org"]');expect(retained).not.toBeNull();
  const sends=calls.mock.calls.filter(([,init])=>init.method==="POST").length;
  deny=false;await user.click(screen.getByRole("button",{name:"刷新成员"}));
  expect(await screen.findByText("成员甲")).toBeVisible();
  expect(sessionStorage.getItem('membership.pending:["actor","org"]')).toBe(retained);
  expect(calls.mock.calls.filter(([,init])=>init.method==="POST")).toHaveLength(sends);
});
it("keeps a missing receipt pending until the original key yields a durable rejection", async () => {
  const key = "ea0390e6-6fd0-4834-8e9c-277caf59c122";
  sessionStorage.setItem('membership.pending:["actor","org"]',JSON.stringify({key,kind:"role",target:"grant",input:{role:"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02",expectedVersion:"a".repeat(64)}}));
  const calls = vi.fn().mockImplementation((url) => Promise.resolve(
    String(url).endsWith("/members/grant/role") ? Response.json({schemaVersion:"membership-operation-v1",userId:"actor",organizationId:"org",id:key,kind:"role",step:"update_authorization",status:"rejected",targetUserId:"member",authorizationId:"grant",userEvidence:"",userAcknowledgment:null,acknowledgment:null,observation:"unavailable",observed:null}) :
    String(url).includes("member-operations") ? Response.json({code:"MEMBER_NOT_FOUND",message:"",requestId:"",fieldErrors:[]},{status:404}) : Response.json({...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01","sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02"]})
  ));
  vi.stubGlobal("fetch", withAdditionalReads(calls)); render(page());
  await waitFor(()=>expect(screen.getByRole("button",{name:"查看原结果"})).toBeEnabled());
  const reads = () => calls.mock.calls.filter(([path]) => String(path).endsWith(key));
  await waitFor(() => expect(reads()).toHaveLength(1));
  await waitFor(() => expect(screen.getByRole("button",{name:"继续调整角色"})).toBeEnabled());
  await userEvent.click(screen.getByRole("button",{name:"查看原结果"}));
  await waitFor(() => expect(reads()).toHaveLength(2));
  expect(calls.mock.calls.every(([,init])=>init.method === "GET")).toBe(true);
  expect(screen.queryByRole("button",{name:"关闭回执"})).not.toBeInTheDocument();
  await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());
  await userEvent.setup().click(screen.getByRole("button",{name:"继续调整角色"}));
  await userEvent.setup().click(await screen.findByRole("button",{name:"关闭回执"}));
  await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());
  const writes = calls.mock.calls.filter(([,init])=>init.method==="POST");
  expect(writes.map(([url])=>String(url))).toEqual(["/api/account/members/grant/role"]);
  expect(writes[0][1].headers.get("Idempotency-Key")).toBe(key);
  expect(JSON.parse(writes[0][1].body)).toEqual({role:roleDefinitions[2].id, expectedVersion:"a".repeat(64)});
});
it.each([[401,"AUTHENTICATION_REQUIRED"],[403,"PERMISSION_DENIED"],[409,"ORGANIZATION_CONTEXT_CHANGED"]])("hides cached directory when detail authority fails %s", async(status,code)=> {
  vi.stubGlobal("fetch",vi.fn().mockImplementation(url=>Promise.resolve(String(url).endsWith("/grant") ? Response.json({code,message:"",requestId:"",fieldErrors:[]},{status:Number(status)}) : Response.json({...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]}))));
  render(page());const user=userEvent.setup();
  await user.click(await screen.findByRole("button",{name:"查看详情"}));
  await waitFor(()=>expect(screen.queryByText("成员甲")).not.toBeInTheDocument());
  expect(screen.queryByRole("button",{name:"邀请成员"})).not.toBeInTheDocument();
});
it("does not let a directory refresh started before authority failure restore stale capabilities", async()=> {
  const key="ea0390e6-6fd0-4834-8e9c-277caf59c122";
  let finishReceipt!:(response:Response)=>void;
  let finishDirectory!:(response:Response)=>void;
  let reads=0;
  const directory={...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]};
  vi.stubGlobal("fetch",vi.fn().mockImplementation(url=> {
    if(String(url).includes("member-operations")) return new Promise<Response>(resolve=>{finishReceipt=resolve;});
    if(++reads===2) return new Promise<Response>(resolve=>{finishDirectory=resolve;});
    return Promise.resolve(Response.json(directory));
  }));
  render(page());const user=userEvent.setup();expect(await screen.findByText("成员甲")).toBeVisible();
  await act(async()=>{sessionStorage.setItem('membership.pending:["actor","org"]',JSON.stringify({key,kind:"role",target:"grant",input:{role:"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01",expectedVersion:"a".repeat(64)}}));window.dispatchEvent(new Event("membership-pending"));});
  await waitFor(()=>expect(finishReceipt).toBeDefined());
  await user.click(screen.getByRole("button",{name:"刷新成员"}));
  await waitFor(()=>expect(finishDirectory).toBeDefined());
  await act(async()=>finishReceipt(Response.json({code:"PERMISSION_DENIED",message:"",requestId:"",fieldErrors:[]},{status:403})));
  await act(async()=>finishDirectory(Response.json(directory)));
  expect(screen.queryByText("成员甲")).not.toBeInTheDocument();
  expect(screen.getByRole("button",{name:/^继续(原邀请|调整角色|移除成员)$/})).toBeDisabled();
  await user.click(screen.getByRole("button",{name:"刷新成员"}));
  expect(await screen.findByText("成员甲")).toBeVisible();
});
it("clears the member directory immediately during an org switch", async () => {
  vi.stubGlobal("fetch", vi.fn().mockImplementation(() => Promise.resolve(Response.json(result))));
  const tree = page(); const view = render(tree); expect(await screen.findByText("成员甲")).toBeVisible();
  state.switching = true; view.rerender(page());
  expect(screen.queryByText("成员甲")).not.toBeInTheDocument();
});
it.each(["acknowledged", "forbidden"])("isolates a late %s member receipt read after an organization switch", async outcome => {
  const first = "4841d296-ef14-4c16-8d25-a7667e534feb";
  const late = "ea0390e6-6fd0-4834-8e9c-277caf59c122";
  const orgB = "other-org";
  const roles = [roleDefinitions[1].id, roleDefinitions[0].id];
  const member = { ...result.items[0], canChangeRole: true, canRemove: true };
  const storageA = 'membership.pending:["actor","org"]';
  const storageB = `membership.pending:["actor","${orgB}"]`;
  const retained = JSON.stringify([first, late].map(key => ({
    key, kind: "role", target: member.id, input: { role: roles[0], expectedVersion: member.observedVersion },
  })));
  sessionStorage.setItem(storageA, retained);
  const receipt = {
    schemaVersion: "membership-operation-v1", userId: "actor", organizationId: "org",
    id: first, kind: "role", step: "update_authorization", status: "acknowledged",
    targetUserId: member.userId, authorizationId: member.id, userEvidence: "",
    userAcknowledgment: null, acknowledgment: { id: member.id, at: "2026-09-27T00:00:00Z" },
    observation: "unavailable", observed: null,
  };
  let finishOldRead!: (response: Response) => void;
  let oldSignal: AbortSignal | null | undefined;
  const calls = vi.fn((url: string, init?: RequestInit) => {
    const organizationId = new Headers(init?.headers).get("X-Expected-Organization-ID");
    if (url.endsWith(late) && organizationId === "org") {
      oldSignal = init?.signal;
      return new Promise<Response>(resolve => { finishOldRead = resolve; });
    }
    if (url.endsWith(first) && organizationId === "org") return Promise.resolve(Response.json(receipt));
    if (url.includes("member-operations")) return Promise.resolve(Response.json({
      schemaVersion: "membership-operations-v1", userId: "actor", organizationId, items: [], next: "",
    }));
    return Promise.resolve(Response.json({
      ...result, organizationId, canManage: true, assignableRoles: roles,
      items: [{ ...member, organizationId, displayName: organizationId === orgB ? "新企业成员" : "成员甲" }],
    }));
  });
  vi.stubGlobal("fetch", calls);
  const client = new QueryClient();
  const view = render(page(client));
  const user = userEvent.setup();

  expect(await screen.findByRole("heading", { name: "操作已获服务确认" })).toBeVisible();
  await user.click(screen.getByRole("button", { name: "查看／调整" }));
  await waitFor(() => expect(oldSignal).toBeDefined());
  expect(await screen.findByText("上一项成员操作尚未确认，暂不能保存角色。")).toBeVisible();

  state.switching = true;
  view.rerender(<QueryClientProvider client={client}><MembersPage expectedUserId="actor" /></QueryClientProvider>);
  expect(screen.queryByRole("dialog", { name: "成员详情" })).not.toBeInTheDocument();
  expect(oldSignal?.aborted).toBe(true);
  state.org = orgB;
  state.switching = false;
  view.rerender(<QueryClientProvider client={client}><MembersPage expectedUserId="actor" /></QueryClientProvider>);
  await screen.findByText("新企业成员");
  await user.click(screen.getByRole("button", { name: "查看／调整" }));
  const dialog = await screen.findByRole("dialog", { name: "成员详情" });
  await user.selectOptions(within(dialog).getByRole("combobox", { name: "新的成员角色" }), roles[1]);

  const lateResponse = outcome === "acknowledged"
    ? Response.json({ ...receipt, id: late })
    : Response.json({ code: "PERMISSION_DENIED", message: "", requestId: "", fieldErrors: [] }, { status: 403 });
  await act(async () => finishOldRead(lateResponse));
  expect(within(dialog).getByRole("heading", { name: "新企业成员" })).toBeVisible();
  expect(within(dialog).getByRole("button", { name: "保存角色" })).toBeEnabled();
  await user.click(within(dialog).getByText("移除成员", { selector: "summary" }));
  expect(within(dialog).getByRole("checkbox", { name: /确认移除该成员/ })).toBeEnabled();
  expect(screen.queryByText(late, { exact: true })).not.toBeInTheDocument();
  expect(screen.queryByText("当前没有成员管理权限")).not.toBeInTheDocument();
  expect(sessionStorage.getItem(storageA)).toBe(retained);
  expect(sessionStorage.getItem(storageB)).toBeNull();
  expect(calls.mock.calls.filter(([url]) => url.endsWith(late)).map(([, init]) =>
    new Headers(init?.headers).get("X-Expected-Organization-ID"))).toEqual(["org"]);
  expect(calls.mock.calls.every(([, init]) => init?.method === "GET")).toBe(true);
});
it("resets applied filters and search draft when the enterprise changes", async () => {
  const calls=vi.fn((path:string,init?:RequestInit)=>Promise.resolve(Response.json({...result,organizationId:(init?.headers as Headers).get("X-Expected-Organization-ID"),items:[{...result.items[0],organizationId:(init?.headers as Headers).get("X-Expected-Organization-ID")}]})));
  vi.stubGlobal("fetch",calls);const client=new QueryClient();const view=render(page(client));const user=userEvent.setup();
  await screen.findByText("成员甲");await user.type(screen.getByRole("textbox",{name:"搜索成员"}),"成员");await user.click(screen.getByRole("button",{name:"搜索"}));
  await user.selectOptions(screen.getByRole("combobox",{name:"角色筛选"}),"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01");await user.selectOptions(screen.getByRole("combobox",{name:"状态筛选"}),"active");
  await screen.findByText("筛选结果 · 1 位成员");
  state.org="new-org";view.rerender(page(client));await screen.findByText("成员甲");
  expect(screen.getByRole("textbox",{name:"搜索成员"})).toHaveValue("");expect(screen.getByRole("combobox",{name:"角色筛选"})).toHaveValue("");expect(screen.getByRole("combobox",{name:"状态筛选"})).toHaveValue("");
  const requests=calls.mock.calls.filter(([,init])=>(init?.headers as Headers).get("X-Expected-Organization-ID")==="new-org");
  expect(requests.length).toBeGreaterThan(0);expect(requests[0][0]).toBe("/api/account/members?limit=20&offset=0");
});
it("keeps filter changes disabled during an existing member role mutation", async () => {
  let finish!:(response:Response)=>void;
  const directory={...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01","sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02"],items:[{...result.items[0],canChangeRole:true}]};
  vi.stubGlobal("fetch",withAdditionalReads(vi.fn((path:string,init?:RequestInit)=>{
    if(init?.method==="POST")return new Promise<Response>(resolve=>{finish=resolve;});
    if(path.includes("member-operations"))return Promise.resolve(Response.json({schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""}));
    return Promise.resolve(Response.json(directory));
  })));
  render(page());const user=userEvent.setup();await user.click(await screen.findByRole("button",{name:"查看／调整"}));
  await user.selectOptions(await screen.findByRole("combobox",{name:"新的成员角色"}),"sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_02");await user.click(screen.getByRole("button",{name:"保存角色"}));
  await waitFor(()=>expect(finish).toBeDefined());
  expect(screen.getByRole("textbox",{name:"搜索成员"})).toBeDisabled();expect(screen.getByRole("combobox",{name:"角色筛选"})).toBeDisabled();expect(screen.getByRole("combobox",{name:"状态筛选"})).toBeDisabled();expect(screen.getByRole("button",{name:"清除筛选"})).toBeDisabled();
  await act(async()=>finish(Response.json({code:"DEPENDENCY_UNAVAILABLE",message:"",requestId:"",fieldErrors:[]},{status:503})));
  await waitFor(()=>expect(screen.getByRole("textbox",{name:"搜索成员"})).toBeEnabled());
});
it("sends an invitation after StrictMode effect replay and keeps original-key recovery usable", async () => {
  const calls = vi.fn().mockImplementation((_url, init) => Promise.resolve(init.method === "POST" ? Response.json({code:"DEPENDENCY_UNAVAILABLE",message:"",requestId:"",fieldErrors:[]},{status:503}) : Response.json({...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]})));
  vi.stubGlobal("fetch", withAdditionalReads(calls));
  render(<StrictMode>{page()}</StrictMode>);
  const user = userEvent.setup();
  await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());await user.click(screen.getByRole("button",{name:"邀请成员"}));
  await user.type(screen.getByRole("textbox",{name:"受邀邮箱"}),"fixture@example.com");


  await user.click(screen.getByRole("button",{name:"发送邀请邮件"}));
  await waitFor(() => expect(calls.mock.calls.some(([,init]) => init.method === "POST")).toBe(true));
  expect(await screen.findByRole("button",{name:"按原请求发送邀请"})).toBeEnabled();
});
it.each([[409,"MEMBER_OPERATION_CONFLICT"],[400,"INVALID_REQUEST"]])("allows another invitation after a fresh explicit refusal %s without replaying the rejected request",async(status,code)=>{
  const role="sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01";
  let writes=0;
  const calls=vi.fn((url:RequestInfo|URL,init?:RequestInit)=>Promise.resolve(init?.method==="POST" ? ++writes===1 ? Response.json({code,message:"",requestId:"",fieldErrors:[]},{status}) : Response.json({schemaVersion:"membership-invitation-v1",userId:"actor",organizationId:"org",invitation:{id:new Headers(init.headers).get("Idempotency-Key"),organizationId:"org",organizationName:"当前企业",creatorId:"actor",contact:"other@example.test",role,permissions:[],state:"pending",revision:1,createdAt:"2026-10-22T00:00:00Z",expiresAt:"2026-10-29T00:00:00Z",recipientId:"",authorizationId:"",deliveryState:"mail_server_accepted",deliveryAttempts:1,deliveryUpdatedAt:"2026-10-22T00:00:00Z"}}) : Response.json(String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true,assignableRoles:[role]})));
  vi.stubGlobal("fetch",withAdditionalReads(calls));
  render(<QueryProvider><MembersPage expectedUserId="actor"/></QueryProvider>);
  const user=userEvent.setup();
  await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());
  await user.click(screen.getByRole("button",{name:"邀请成员"}));
  await user.type(screen.getByRole("textbox",{name:"受邀邮箱"}),"duplicate@example.test");
  await user.click(screen.getByRole("button",{name:"发送邀请邮件"}));
  await waitFor(()=>expect(calls.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1));
  await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());
  expect(screen.getByText(/本次邀请已被拒绝，未创建新邀请/)).toHaveAttribute("role","alert");
  expect(sessionStorage.getItem('invitation.create:["actor","org"]')).toBeNull();
  expect(screen.queryByRole("button",{name:"按原请求发送邀请"})).not.toBeInTheDocument();
  const original=calls.mock.calls.find(([,init])=>init?.method==="POST")![1]!;
  await user.click(screen.getByRole("button",{name:"邀请成员"}));
  await user.type(screen.getByRole("textbox",{name:"受邀邮箱"}),"other@example.test");
  await user.click(screen.getByRole("button",{name:"发送邀请邮件"}));
  await waitFor(()=>expect(calls.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(2));
  const next=calls.mock.calls.filter(([,init])=>init?.method==="POST")[1][1]!;
  expect(JSON.parse(next.body as string)).toEqual({email:"other@example.test",role});
  expect(new Headers(next.headers).get("Idempotency-Key")).not.toBe(new Headers(original.headers).get("Idempotency-Key"));
  expect(calls.mock.calls.filter(([,init])=>init?.method==="POST").map(([url])=>String(url))).toEqual(["/api/account/member-invitations","/api/account/member-invitations"]);
  await waitFor(()=>expect(sessionStorage.getItem('invitation.create:["actor","org"]')).toBeNull());
  expect(screen.queryByRole("button",{name:"按原请求发送邀请"})).not.toBeInTheDocument();
});
it.each([[400,"INVALID_REQUEST"],[409,"MEMBER_OPERATION_CONFLICT"],[404,"MEMBER_NOT_FOUND"]])("keeps a restored UNKNOWN invitation when its original-key replay returns %s",async(status,code)=>{
  const calls=vi.fn((url:RequestInfo|URL,init?:RequestInit)=>Promise.resolve(init?.method==="POST" ? Response.json({code,message:"",requestId:"",fieldErrors:[]},{status}) : Response.json(String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true,assignableRoles:[roleDefinitions[1].id]})));
  const key='invitation.create:["actor","org"]';
  const original=JSON.stringify({key:"4841d296-ef14-4c16-8d25-a7667e534feb",input:{email:"unknown@example.test",role:roleDefinitions[1].id}});
  sessionStorage.setItem(key,original);
  vi.stubGlobal("fetch",withAdditionalReads(calls));
  const view=render(<QueryProvider><MembersPage expectedUserId="actor"/></QueryProvider>);
  const user=userEvent.setup();
  await user.click(await screen.findByRole("button",{name:"按原请求发送邀请"}));
  await waitFor(()=>expect(screen.getByText(/本次结果未确认/)).toBeVisible());
  expect(sessionStorage.getItem(key)).toBe(original);
  expect(screen.getByRole("button",{name:"邀请成员"})).toBeDisabled();
  expect(calls.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
  const sent=calls.mock.calls.find(([,init])=>init?.method==="POST")![1]!;
  expect(new Headers(sent.headers).get("Idempotency-Key")).toBe(JSON.parse(original).key);
  expect(JSON.parse(sent.body as string)).toEqual(JSON.parse(original).input);
  view.unmount();render(<QueryProvider><MembersPage expectedUserId="actor"/></QueryProvider>);
  expect(await screen.findByRole("button",{name:"按原请求发送邀请"})).toBeEnabled();
  expect(sessionStorage.getItem(key)).toBe(original);
  expect(calls.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
});
it.each(["key","payload"])("does not clear a replaced invitation %s after a late first-submit refusal",async(change)=>{
  let finish!:(value:Response)=>void;
  const calls=vi.fn((url:RequestInfo|URL,init?:RequestInit)=>init?.method==="POST" ? new Promise<Response>(resolve=>{finish=resolve;}) : Promise.resolve(Response.json(String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true,assignableRoles:[roleDefinitions[1].id]})));
  vi.stubGlobal("fetch",withAdditionalReads(calls));render(<QueryProvider><MembersPage expectedUserId="actor"/></QueryProvider>);
  const user=userEvent.setup();await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());
  await user.click(screen.getByRole("button",{name:"邀请成员"}));await user.type(screen.getByRole("textbox",{name:"受邀邮箱"}),"first@example.test");await user.click(screen.getByRole("button",{name:"发送邀请邮件"}));
  await waitFor(()=>expect(finish).toBeDefined());
  const key='invitation.create:["actor","org"]',original=JSON.parse(sessionStorage.getItem(key)!);
  const replacement=JSON.stringify(change==="key"?{...original,key:"4841d296-ef14-4c16-8d25-a7667e534feb"}:{...original,input:{...original.input,email:"retained@example.test"}});
  await act(async()=>{sessionStorage.setItem(key,replacement);window.dispatchEvent(new Event("membership-pending"));finish(Response.json({code:"MEMBER_OPERATION_CONFLICT",message:"",requestId:"",fieldErrors:[]},{status:409}));});
  expect(await screen.findByText(/本次结果未确认/)).toBeVisible();
  expect(sessionStorage.getItem(key)).toBe(replacement);
  expect(screen.getByRole("button",{name:"邀请成员"})).toBeDisabled();
  expect(calls.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
});
it("keeps the first UNKNOWN key and payload when manual recovery later returns a conflict",async()=>{
  let writes=0;
  const calls=vi.fn((url:RequestInfo|URL,init?:RequestInit)=>Promise.resolve(init?.method==="POST" ? ++writes===1 ? Response.json({code:"DEPENDENCY_UNAVAILABLE",message:"",requestId:"",fieldErrors:[]},{status:503}) : Response.json({code:"MEMBER_OPERATION_CONFLICT",message:"",requestId:"",fieldErrors:[]},{status:409}) : Response.json(String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true,assignableRoles:[roleDefinitions[1].id]})));
  vi.stubGlobal("fetch",withAdditionalReads(calls));render(<QueryProvider><MembersPage expectedUserId="actor"/></QueryProvider>);
  const user=userEvent.setup();await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());await user.click(screen.getByRole("button",{name:"邀请成员"}));await user.type(screen.getByRole("textbox",{name:"受邀邮箱"}),"unknown@example.test");await user.click(screen.getByRole("button",{name:"发送邀请邮件"}));
  const recover=await screen.findByRole("button",{name:"按原请求发送邀请"});await waitFor(()=>expect(recover).toBeEnabled());
  const key='invitation.create:["actor","org"]',original=sessionStorage.getItem(key);
  expect(original).not.toBeNull();expect(writes).toBe(1);
  await user.click(recover);await waitFor(()=>expect(writes).toBe(2));await waitFor(()=>expect(recover).toBeEnabled());
  expect(sessionStorage.getItem(key)).toBe(original);
  expect(screen.getByRole("button",{name:"邀请成员"})).toBeDisabled();
  const sent=calls.mock.calls.filter(([,init])=>init?.method==="POST").map(([,init])=>init!);
  expect(sent[1].body).toBe(sent[0].body);
  expect(new Headers(sent[1].headers).get("Idempotency-Key")).toBe(new Headers(sent[0].headers).get("Idempotency-Key"));
});
it("does not clear either enterprise's retained invitation after an old enterprise's late refusal",async()=>{
  let finish!:(value:Response)=>void;
  const calls=vi.fn((url:RequestInfo|URL,init?:RequestInit)=>init?.method==="POST" ? new Promise<Response>(resolve=>{finish=resolve;}) : Promise.resolve(Response.json(String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:state.org,items:[],next:""} : {...result,organizationId:state.org,items:[{...result.items[0],organizationId:state.org}],canManage:true,assignableRoles:[roleDefinitions[1].id]})));
  vi.stubGlobal("fetch",withAdditionalReads(calls));const view=render(<QueryProvider><MembersPage expectedUserId="actor"/></QueryProvider>);
  const user=userEvent.setup();await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());await user.click(screen.getByRole("button",{name:"邀请成员"}));await user.type(screen.getByRole("textbox",{name:"受邀邮箱"}),"first@example.test");await user.click(screen.getByRole("button",{name:"发送邀请邮件"}));
  await waitFor(()=>expect(finish).toBeDefined());
  const oldKey='invitation.create:["actor","org"]',old=sessionStorage.getItem(oldKey),otherKey='invitation.create:["actor","other-org"]';
  const other=JSON.stringify({key:"4841d296-ef14-4c16-8d25-a7667e534feb",input:{email:"other@example.test",role:roleDefinitions[1].id}});
  sessionStorage.setItem(otherKey,other);state.org="other-org";view.rerender(<QueryProvider><MembersPage expectedUserId="actor"/></QueryProvider>);
  await screen.findByRole("button",{name:"按原请求发送邀请"});
  await act(async()=>finish(Response.json({code:"MEMBER_OPERATION_CONFLICT",message:"",requestId:"",fieldErrors:[]},{status:409})));
  expect(sessionStorage.getItem(oldKey)).toBe(old);expect(sessionStorage.getItem(otherKey)).toBe(other);
  expect(screen.getByRole("button",{name:"邀请成员"})).toBeDisabled();
  expect(calls.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
});
it("retains a first rejected invitation when browser storage cannot remove its recovery record",async()=>{
  const calls=vi.fn((url:RequestInfo|URL,init?:RequestInit)=>Promise.resolve(init?.method==="POST" ? Response.json({code:"MEMBER_OPERATION_CONFLICT",message:"",requestId:"",fieldErrors:[]},{status:409}) : Response.json(String(url).includes("member-operations") ? {schemaVersion:"membership-operations-v1",userId:"actor",organizationId:"org",items:[],next:""} : {...result,canManage:true,assignableRoles:[roleDefinitions[1].id]})));
  vi.stubGlobal("fetch",withAdditionalReads(calls));render(<QueryProvider><MembersPage expectedUserId="actor"/></QueryProvider>);
  const user=userEvent.setup();await waitFor(()=>expect(screen.getByRole("button",{name:"邀请成员"})).toBeEnabled());await user.click(screen.getByRole("button",{name:"邀请成员"}));await user.type(screen.getByRole("textbox",{name:"受邀邮箱"}),"first@example.test");
  vi.spyOn(Storage.prototype,"removeItem").mockImplementation(()=>{throw Error("storage unavailable");});
  await user.click(screen.getByRole("button",{name:"发送邀请邮件"}));
  expect(await screen.findByText(/本次结果未确认/)).toBeVisible();
  expect(sessionStorage.getItem('invitation.create:["actor","org"]')).not.toBeNull();
  expect(screen.getByRole("button",{name:"邀请成员"})).toBeDisabled();
  expect(screen.getByRole("button",{name:"按原请求发送邀请"})).toBeEnabled();
});
it("cancels and isolates an old response on the same query client across organizations", async () => {
  let finish!: (value: Response) => void;
  let oldSignal: AbortSignal | undefined;
  vi.stubGlobal("fetch",vi.fn().mockImplementation((_url,init) => {
    if(init.headers.get("X-Expected-Organization-ID") === "org") { oldSignal=init.signal; return new Promise<Response>(resolve => { finish=resolve; }); }
    return Promise.resolve(Response.json({...result,organizationId:"new-org",items:[{...result.items[0],organizationId:"new-org",displayName:"新企业成员"}]}));
  }));
  const client=new QueryClient(); const view=render(page(client));
  await waitFor(()=>expect(oldSignal).toBeDefined());
  state.org="new-org"; view.rerender(page(client));
  expect(await screen.findByText("新企业成员")).toBeVisible(); expect(oldSignal?.aborted).toBe(true);
  await act(async()=>finish(Response.json(result)));
  expect(screen.queryByText("成员甲")).not.toBeInTheDocument(); expect(screen.getByText("新企业成员")).toBeVisible();
});
it("has named, valid accessible controls in the member table and invitation form", async () => {
  vi.stubGlobal("fetch",vi.fn().mockImplementation(()=>Promise.resolve(Response.json({...result,canManage:true,assignableRoles:["sumi_role_e87cb45c05ad389dff6dea6e7bf581ee_01"]}))));
  render(<main>{page()}</main>);
  await userEvent.setup().click(await screen.findByRole("button",{name:"邀请成员"}));
  // jsdom has no rendered contrast/layout; those remain browser visual checks.
  const report=await axe.run(document.body,{rules:{"color-contrast":{enabled:false}}});
  expect(report.violations).toEqual([]);
});

it("groups only the member's actual permissions and summarizes names the directory cannot supply", async () => {
  const permissions = ["workbench.store.read", "catalog.special.read", "catalog.part.read", "other.authority"];
  const member = { ...result.items[0], permissions };
  const modules = [
    { id: "stores", label: "我的店铺", group: "店铺中心", available: true, permissions: ["workbench.store.read"] },
    { id: "special", label: "采购明细", group: "供应市场", available: true, permissions: ["catalog.special.read"] },
    { id: "partial", label: "合同完整管理", group: "供应市场", available: true, permissions: ["catalog.part.read", "catalog.part.manage"] },
    { id: "orders", label: "订单操作", group: "订单管理", available: true, permissions: ["orders.write"] },
  ];
  const fetcher = vi.fn(async (url: string) => url === "/api/account/roles"
    ? Response.json({ schemaVersion: "enterprise-roles-v1", userId: "actor", organizationId: "org", items: [roleDefinitions[0]], catalog: modules, canManage: false, canCreate: false, remainingSlots: 0 })
    : Response.json({ ...result, items: [member] }));
  vi.stubGlobal("fetch", fetcher);
  render(page());

  const user = userEvent.setup();
  const trigger = await screen.findByRole("button", { name: "查看详情" });
  await user.click(trigger);
  const dialog = await screen.findByRole("dialog", { name: "成员详情" });
  const summary = await within(dialog).findByText("已授予权限", { selector: "summary span:first-child" });
  expect(summary.closest("details")).not.toHaveAttribute("open");
  expect(within(dialog).getByText("共 4 项权限")).toBeVisible();
  await user.click(summary);
  const permissionList = await within(dialog).findByRole("region", { name: "权限明细" });
  expect(await within(permissionList).findByText("采购明细")).toBeVisible();
  expect(within(permissionList).getByText("查看店铺")).toBeVisible();
  expect(within(permissionList).getByText("另有 1 项权限")).toBeVisible();
  expect(within(permissionList).getByText("其他权限")).toBeVisible();
  expect(within(permissionList).queryByText("合同完整管理")).not.toBeInTheDocument();
  expect(within(permissionList).queryByText("订单操作")).not.toBeInTheDocument();
  expect(within(permissionList).queryByText("other.authority")).not.toBeInTheDocument();

  await user.click(within(dialog).getByRole("button", { name: "关闭" }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(trigger).toHaveFocus();
});

it("keeps the member detail closable while the directory response is pending", async () => {
  let signal: AbortSignal | undefined;
  vi.stubGlobal("fetch", vi.fn((url: string, init?: RequestInit) => {
    if (url.endsWith("/members/grant")) {
      signal = init?.signal ?? undefined;
      return new Promise<Response>(() => {});
    }
    return Promise.resolve(Response.json(result));
  }));
  render(page());
  const user = userEvent.setup();
  const trigger = await screen.findByRole("button", { name: "查看详情" });
  await user.click(trigger);
  const dialog = await screen.findByRole("dialog", { name: "成员详情" });
  expect(within(dialog).getByRole("heading", { name: "正在读取成员详情" })).toBeVisible();
  await user.click(within(dialog).getByRole("button", { name: "关闭成员详情" }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(trigger).toHaveFocus();
  expect(signal?.aborted).toBe(true);
});

it("continues showing member permissions when module labels are temporarily unavailable", async () => {
  const permissions = ["workbench.store.read", "member.example.other"];
  const fetcher = vi.fn(async (url: string) => url === "/api/account/roles"
    ? Response.json({ code: "DEPENDENCY_UNAVAILABLE", message: "", requestId: "", fieldErrors: [] }, { status: 503 })
    : Response.json({ ...result, items: [{ ...result.items[0], permissions }] }));
  vi.stubGlobal("fetch", fetcher);
  render(page());

  await userEvent.click(await screen.findByRole("button", { name: "查看详情" }));
  const dialog = await screen.findByRole("dialog", { name: "成员详情" });
  expect(await within(dialog).findByText("共 2 项权限")).toBeVisible();
  await userEvent.click(within(dialog).getByText("已授予权限", { selector: "summary span:first-child" }));
  const permissionList = await within(dialog).findByRole("region", { name: "权限明细" });
  expect(await within(permissionList).findByText("暂时无法按模块分类。")).toBeVisible();
  expect(within(permissionList).getByText("查看店铺")).toBeVisible();
  expect(within(permissionList).getByText("另有 1 项权限")).toBeVisible();
});
