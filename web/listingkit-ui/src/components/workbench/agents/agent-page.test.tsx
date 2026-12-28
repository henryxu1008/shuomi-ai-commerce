import { afterEach, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { AgentPage } from "./agent-page";
import { webcrypto } from "node:crypto";
import {installCreationLocks} from "../resources/creation-lock.fixture";
import {pendingPayloadDigest} from "../resources/pending-payload";
import {templateAuthority, templateReceiptSlot} from "./template-receipt-scope";
vi.mock("./product-selection-flow",()=>({SavedProductComparison:()=> <button>比较已保存商品</button>, ProductSelectionFlow:({nonce}:{nonce:number})=><p>业务流程刷新：{nonce}</p>}));
const scope = vi.hoisted(() => ({
  user: { id: "actor" },
  effectiveOrganization: { id: "org-a", name: "企业A" },
  roles: ["listingkit_admin"],
  effectiveMemberId: "member-a",
  permissions: [
    "listingkit.admin.read",
    "listingkit.admin.write",
    "product_sourcing.write",
    "local_agent.write",
    "listingkit.image_agent.read",
    "listingkit.image_agent.write",
    "workbench.agent.read",
    "workbench.agent.use",
    "workbench.agent.configure",
    "workbench.chat.read",
    "workbench.chat.use",
    "workbench.task.read",
    "workbench.knowledge.read",
    "workbench.knowledge.manage",
    "workbench.store.read",
    "workbench.store.create",
    "workbench.store.update",
    "workbench.store.lifecycle",
    "workbench.store.delete",
    "workbench.source_account.read",
    "workbench.source_account.manage",
    "workbench.organization_member.read",
    "workbench.organization_member.manage",
    "workbench.commercial.read",
    "workbench.commercial.purchase",
    "workbench.commercial.wallet_topup",
  ],
  isLoading: false,
  isSwitching: false,
  error: null,
  blockingError: null,
  selectionRequired: false,
  marketResearchAvailable: false,
  projectCenterAvailable: false,
  registerOrganizationSwitchGuard:()=>()=>{},
}));
vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => scope,
}));
vi.mock("next/link", () => ({
  default: ({ children, href, prefetch, ...props }: React.ComponentProps<"a"> & {prefetch?: boolean}) => {
    void prefetch;
    return <a href={href} {...props}>{children}</a>;
  },
}));
const item = {
  agent: {
    agentId: "product.title.agent",
    activation: "NOT_ENABLED",
    revision: "",
    activationEpoch: "",
    defaultTemplate: null,
    updatedAt: "0001-01-01T00:00:00Z",
  },
  name: "商品标题优化智能体",
  description: "生成标题建议",
  definitionVersion: "v1.0.0",
  parameterSchema: "title-config-v1",
  canConfigure: true,
  canUse: false,
  canReadRuns: false,
  capabilities: [],
};
const initialPermissions = [...scope.permissions];
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, "locks");
  scope.user.id = "actor";
  scope.effectiveMemberId = "member-a";
  scope.effectiveOrganization = { id: "org-a", name: "企业A" };
  scope.isSwitching = false;
  scope.permissions = [...initialPermissions];
  scope.marketResearchAvailable = false;
  scope.projectCenterAvailable = false;
});

it("keeps research workflows reachable when the agent catalog cannot be read", async () => {
  scope.marketResearchAvailable = true;
  scope.projectCenterAvailable = true;
  scope.permissions.push("workbench.project.read", "workbench.collection.read");
  vi.stubGlobal("fetch", vi.fn(async () => Response.json({code:"UNAVAILABLE"}, {status:503})));
  render(<AgentPage mode="market"/>);
  expect(screen.getByRole("link",{name:"市场调研"})).toHaveAttribute("href","/workbench/data/research");
  expect(screen.getByRole("link",{name:"智能选品"})).toHaveAttribute("href","/workbench/supply/selection");
  expect(await screen.findByText("智能体配置不可用")).toBeInTheDocument();
  expect(screen.getAllByText("状态待核实")).toHaveLength(2);
  expect(screen.queryByRole("link",{name:"智能体配置"})).toBeNull();
});

it("places the two business workflows in the agent grid and includes them in the selection category",async()=>{
 scope.marketResearchAvailable=true;
 scope.projectCenterAvailable=true;
 scope.permissions.push("workbench.project.read","workbench.collection.read");
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({items:marketEntries(),nextCursor:""})));
 render(<AgentPage mode="market"/>);
 await screen.findByRole("heading",{name:"智能体列表"});
 const list=screen.getByRole("region",{name:"智能体列表"});
 expect(within(list).getByRole("article",{name:"市场调研智能体"})).toBeVisible();
 expect(within(list).getByRole("article",{name:"智能选品智能体"})).toBeVisible();
 fireEvent.click(within(list).getByRole("button",{name:"商品"}));
 expect(within(list).queryByRole("article",{name:"市场调研智能体"})).toBeNull();
 fireEvent.click(within(list).getByRole("button",{name:"选品"}));
 expect(within(list).getByRole("article",{name:"市场调研智能体"})).toBeVisible();
 expect(within(list).getByRole("article",{name:"智能选品智能体"})).toBeVisible();
});

it("combines the market keyword and category, and resets to the permitted directory without another request", async () => {
  const fetch = vi.fn(async () => Response.json({ items: marketEntries(), nextCursor: "" }));
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode="market"/>);
  await screen.findByRole("article", { name: "商品内容与本地化" });
  const listing = within(screen.getByRole("region", { name: "智能体列表" }));

  fireEvent.click(listing.getByRole("button", { name: "商品" }));
  fireEvent.change(listing.getByRole("searchbox", { name: "搜索智能体" }), { target: { value: " 市场调研 " } });
  fireEvent.click(listing.getByRole("button", { name: "搜索" }));
  expect(listing.getByRole("heading", { name: "未找到匹配的智能体" })).toBeVisible();
  fireEvent.click(listing.getByRole("button", { name: "选品" }));
  expect(listing.getByRole("article", { name: "市场调研智能体" })).toBeVisible();
  expect(listing.queryByRole("article", { name: "智能选品智能体" })).not.toBeInTheDocument();
  fireEvent.click(listing.getByRole("button", { name: "重置" }));
  expect(listing.getByRole("searchbox", { name: "搜索智能体" })).toHaveValue("");
  expect(listing.getByRole("button", { name: "全部" })).toHaveAttribute("aria-pressed", "true");
  expect(listing.getByRole("article", { name: "智能选品智能体" })).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(1);
});

it("keeps access to other catalog pages when the current page has no matches", async () => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(
    url.includes("cursor=cursor-b") ? { items: [], nextCursor: "" } : { items: [item], nextCursor: "cursor-b" },
  )));
  render(<AgentPage mode="market"/>);
  await screen.findByRole("article", { name: "商品内容与本地化" });
  expect(screen.getByText("分类与搜索适用于当前页，可翻页查看更多智能体。")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "下一页" }));
  await waitFor(() => expect(screen.queryByRole("article", { name: "商品内容与本地化" })).not.toBeInTheDocument());
  expect(screen.getByRole("button", { name: "返回智能体首页" })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "返回智能体首页" }));
  expect(await screen.findByRole("article", { name: "商品内容与本地化" })).toBeVisible();
});

it("filters managed agents locally without hiding status or configuration on reset", async () => {
  const active = { ...item, agent: { ...item.agent, activation: "ENABLED", revision: "1", activationEpoch: "1" } };
  const fetch = vi.fn(async () => Response.json({ items: [active], nextCursor: "" }));
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode="mine"/>);
  const list = within(await screen.findByRole("region", { name: "企业智能体管理" }));
  expect(list.getByRole("article", { name: "商品内容与本地化" })).toBeVisible();
  fireEvent.change(list.getByRole("searchbox", { name: "搜索智能体" }), { target: { value: "无匹配" } });
  fireEvent.click(list.getByRole("button", { name: "搜索" }));
  expect(list.getByRole("heading", { name: "未找到匹配的智能体" })).toBeVisible();
  fireEvent.click(list.getByRole("button", { name: "重置" }));
  expect(list.getByRole("button", { name: "能力配置" })).toBeVisible();
  expect(fetch.mock.calls.length).toBeGreaterThan(0);
});

function modeFixture(agentId:string, canConfigure=true) {
  return {subject:{kind:"registered_agent",id:agentId},definition:{id:agentId,version:"v1.0.0"},mode:"default",revision:"0",policyVersion:"agent-execution-policy-v1",canConfigure,updatedAt:"2026-10-17T00:00:00Z",updatedBy:""};
}
it("opens saved own products from the content configuration use entry",async()=>{
 const entry={...marketEntries()[1],agent:{...marketEntries()[1].agent,activation:"ENABLED",revision:"1",activationEpoch:"1"},canUse:true};
 vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json(String(url).includes("execution-mode")?modeFixture("product.content.agent"):String(url).includes("/runs")?{items:[],nextCursor:""}:entry)));
 render(<AgentPage mode="mine" id="product.content.agent"/>);
 expect(await screen.findByRole("link",{name:"选择商品并进入使用 →"})).toHaveAttribute("href","/workbench/data/mine?view=own");
 expect(screen.getByText(/打开商品资料，选择“优化商品内容”/)).toBeInTheDocument();
});
it("keeps the title-only operation entry when content is unavailable",async()=>{
 const title={...item,agent:{...item.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"},canUse:true};
 vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json({items:String(url).includes("/agents/mine?")?[title]:[],nextCursor:""})));
 render(<AgentPage mode="mine"/>);
 const card=await screen.findByRole("article",{name:"商品内容与本地化"});
 expect(within(card).getByRole("link",{name:"进入使用"})).toHaveAttribute("href","/workbench/supply/acquisition?agent_kind=title");
 expect(within(card).queryByText(/打开商品资料，选择“优化商品内容”/)).toBeNull();
});
function installDialogMethods() {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", {configurable:true,value:function(this:HTMLDialogElement){this.open=true;}});
  Object.defineProperty(HTMLDialogElement.prototype, "close", {configurable:true,value:function(this:HTMLDialogElement){this.open=false;}});
}

it("opens a read-only capability dialog with fresh facts and keeps the original configuration routes", async () => {
  installDialogMethods();
  const entry = {...marketEntries()[1], canConfigure:false, agent:{...marketEntries()[1].agent,activation:"ENABLED",revision:"7",activationEpoch:"1"}};
  const current = {...entry,capabilities:[
    {id:"text.generate",support:"REQUIRED",readiness:"NEEDS_CONFIGURATION",reason:"本企业尚未配置文本路由，原配置保持不变",observedAt:"2026-10-17T00:00:00Z"},
    {id:"image.generate",support:"NOT_SUPPORTED",readiness:"AVAILABLE",reason:"本智能体不提供图片执行",observedAt:"2026-10-17T00:00:00Z"},
    {id:"knowledge.context",support:"OPTIONAL",readiness:"AVAILABLE",reason:"引用企业知识仍需在执行前明确选择",observedAt:"2026-10-17T00:00:00Z"},
    {id:"platform.write",support:"NOT_SUPPORTED",readiness:"UNAVAILABLE",reason:"不提供平台写入",observedAt:"2026-10-17T00:00:00Z"},
  ]};
  const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{void init;return Response.json(String(url).endsWith("/agents/product.content.agent")?current:{items:String(url).includes("/agents/market?")?[entry,item]:[entry],nextCursor:""});});
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="mine"/>);
  const card=await screen.findByRole("article",{name:"商品内容与本地化"});
  expect(fetch.mock.calls.some(([url])=>String(url).endsWith("/agents/product.content.agent"))).toBe(false);
  fireEvent.click(within(card).getByRole("button",{name:"能力配置"}));
  const dialog=screen.getByRole("dialog",{name:"智能体能力配置"});
  await within(dialog).findByText("本企业尚未配置文本路由，原配置保持不变");
  expect(within(dialog).getByText("需要配置")).toBeInTheDocument();
  const image=within(dialog).getByRole("region",{name:"图片生成 · 不支持"});
  expect(within(image).getByText("不支持")).toBeInTheDocument();
  expect(within(image).queryByText("可用")).toBeNull();
  expect(within(dialog).getByText("引用企业知识仍需在执行前明确选择")).toBeInTheDocument();
  expect(within(dialog).queryByText(/硕米官方模型|品牌与表达规范/)).toBeNull();
  expect(within(dialog).queryByRole("button",{name:/保存|启用|停用/})).toBeNull();
  expect(within(dialog).getByRole("link",{name:"查看权限与模板"})).toHaveAttribute("href","/workbench/agents/mine/product.content.agent");
  expect(within(dialog).getByRole("link",{name:"标题优化配置与历史"})).toHaveAttribute("href","/workbench/agents/mine/product.title.agent");
  fireEvent.click(within(dialog).getByRole("button",{name:"关闭能力配置"}));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(within(card).getByRole("button",{name:"能力配置"})).toHaveFocus();
  expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});

it("retries capability reads without changing saved configuration or issuing a command", async () => {
  installDialogMethods();
  const entry={...marketEntries()[4],agent:{...marketEntries()[4].agent,activation:"ENABLED",revision:"3",activationEpoch:"1"}};
  let reads=0;
  const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{void init;if(String(url).endsWith("/agents/pod.design.agent")){reads++;return reads===1?Response.json({code:"DEPENDENCY_UNAVAILABLE"},{status:503}):Response.json(entry);}return Response.json({items:String(url).includes("/agents/mine?")?[entry]:[],nextCursor:""});});
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="mine"/>);
  fireEvent.click(within(await screen.findByRole("article",{name:"POD设计智能体"})).getByRole("button",{name:"能力配置"}));
  const dialog=screen.getByRole("dialog",{name:"智能体能力配置"});
  await within(dialog).findByRole("alert");
  expect(within(dialog).queryByRole("link",{name:"管理权限与模板"})).toBeNull();
  fireEvent.click(within(dialog).getByRole("button",{name:"重新读取能力"}));
  expect(await within(dialog).findByRole("link",{name:"管理权限与模板"})).toHaveAttribute("href","/workbench/agents/mine/pod.design.agent");
  expect(reads).toBe(2);
  fireEvent(dialog,new Event("cancel",{cancelable:true}));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});

it("closes capability details on organization change and rejects the late previous-scope response", async () => {
  installDialogMethods();
  const entry={...marketEntries()[1],agent:{...marketEntries()[1].agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  let finish!:(response:Response)=>void;
  const pending=new Promise<Response>(resolve=>{finish=resolve;});
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>String(url).endsWith("/agents/product.content.agent")?pending:Response.json({items:String(url).includes("/agents/mine?")?[entry]:[],nextCursor:""})));
  const view=render(<AgentPage mode="mine"/>);
  fireEvent.click(within(await screen.findByRole("article",{name:"商品内容与本地化"})).getByRole("button",{name:"能力配置"}));
  expect(screen.getByRole("dialog")).toBeInTheDocument();
  scope.effectiveOrganization={id:"org-b",name:"企业B"};
  view.rerender(<AgentPage mode="mine"/>);
  expect(screen.queryByRole("dialog")).toBeNull();
  await act(async()=>finish(Response.json({...entry,description:"旧企业的能力详情不得回流"})));
  expect(screen.queryByText("旧企业的能力详情不得回流")).toBeNull();
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("clears an open capability dialog after permissions change and keeps read-only access", async () => {
  installDialogMethods();
  const entry={...marketEntries()[4],canConfigure:false,agent:{...marketEntries()[4].agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json(String(url).endsWith("/agents/pod.design.agent")?entry:{items:String(url).includes("/agents/mine?")?[entry]:[],nextCursor:""})));
  const view=render(<AgentPage mode="mine"/>);
  fireEvent.click(within(await screen.findByRole("article",{name:"POD设计智能体"})).getByRole("button",{name:"能力配置"}));
  await screen.findByRole("link",{name:"查看权限与模板"});
  scope.permissions=scope.permissions.filter(permission=>permission!=="workbench.agent.configure");
  view.rerender(<AgentPage mode="mine"/>);
  expect(screen.queryByRole("dialog")).toBeNull();
  const card=await screen.findByRole("article",{name:"POD设计智能体"});
  expect(within(card).getByRole("button",{name:"能力配置"})).toBeEnabled();
  expect(screen.getByRole("button",{name:"启用智能体"})).toBeDisabled();
});

it("does not show a mismatched agent returned for a capability read", async () => {
  installDialogMethods();
  const entry={...marketEntries()[4],agent:{...marketEntries()[4].agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json(String(url).endsWith("/agents/pod.design.agent")?{...marketEntries()[1],name:"另一个智能体的详情"}:{items:String(url).includes("/agents/mine?")?[entry]:[],nextCursor:""})));
  render(<AgentPage mode="mine"/>);
  fireEvent.click(within(await screen.findByRole("article",{name:"POD设计智能体"})).getByRole("button",{name:"能力配置"}));
  const dialog=screen.getByRole("dialog",{name:"智能体能力配置"});
  await within(dialog).findByRole("alert");
  expect(within(dialog).queryByText("另一个智能体的详情")).toBeNull();
  expect(within(dialog).queryByRole("link",{name:/权限与模板/})).toBeNull();
});

it("labels paginated counts as current-page facts and keeps the existing cursor navigation", async () => {
  const pod = {...marketEntries()[4],agent:{...marketEntries()[4].agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  const materials = {...marketEntries()[2],agent:{...marketEntries()[2].agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  const fetch = vi.fn(async(url:unknown,init?:RequestInit)=>{
    void init;
    const path = String(url);
    return Response.json(!path.includes("/agents/mine?") ? {items:[],nextCursor:""} : path.includes("cursor=second") ? {items:[materials],nextCursor:""} : {items:[pod],nextCursor:"second"});
  });
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="mine"/>);
  await screen.findByRole("article",{name:"POD设计智能体"});
  expect(screen.getByText(/当前页已启用/)).toBeInTheDocument();
  expect(screen.queryByText(/当前企业已启用/)).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"下一页"}));
  await screen.findByRole("article",{name:"平台上架资料智能体"});
  expect(screen.getByText(/当前页已启用/)).toBeInTheDocument();
  expect(screen.queryByRole("article",{name:"POD设计智能体"})).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"返回智能体首页"}));
  await screen.findByRole("article",{name:"POD设计智能体"});
  expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});

it("organizes mine into responsibility cards with honest activation filters and a separate usage guide", async () => {
  const entries = marketEntries().filter(entry => ["product.title.agent","product.content.agent","listing.materials.agent","pod.design.agent"].includes(entry.agent.agentId)).map(entry => ({
    ...entry,
    agent:{...entry.agent,activation:["product.title.agent","pod.design.agent"].includes(entry.agent.agentId)?"DISABLED":"ENABLED",revision:"2",activationEpoch:"1"},
    canUse:entry.agent.agentId==="product.content.agent",
    capabilities:[{id:"text.generate",support:"REQUIRED",readiness:"NEEDS_CONFIGURATION",reason:"不应在管理卡片展开的模型路由长说明",observedAt:"2026-10-17T00:00:00Z"}],
  }));
  const fetch = vi.fn(async (_url:unknown,init?:RequestInit) => {void init;return Response.json({items:String(_url).includes("private")?[]:entries,nextCursor:""});});
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode="mine"/>);
  const content = await screen.findByRole("article",{name:"商品内容与本地化"});
  expect(within(content).getByText("部分已启用")).toBeInTheDocument();
  expect(within(content).getByRole("button",{name:"能力配置"})).toHaveAttribute("aria-haspopup","dialog");
  expect(within(content).getByRole("link",{name:"进入使用"})).toHaveAttribute("href","/workbench/data/mine?view=own");
  expect(within(content).getByText(/打开商品资料，选择“优化商品内容”/)).toBeInTheDocument();
  expect(screen.getByRole("complementary",{name:"使用流程"})).toBeInTheDocument();
  expect(screen.queryByText("不应在管理卡片展开的模型路由长说明")).toBeNull();
  const filters = within(screen.getByRole("group",{name:"企业智能体状态"}));
  expect(filters.getByRole("button",{name:"全部 3"})).toHaveAttribute("aria-pressed","true");
  fireEvent.click(filters.getByRole("button",{name:"已停用 1"}));
  expect(screen.queryByRole("article",{name:"商品内容与本地化"})).toBeNull();
  expect(screen.getByRole("article",{name:"POD设计智能体"})).toBeInTheDocument();
  fireEvent.click(filters.getByRole("button",{name:"已启用 2"}));
  expect(screen.getByRole("article",{name:"商品内容与本地化"})).toBeInTheDocument();
  expect(screen.queryByRole("article",{name:"POD设计智能体"})).toBeNull();
  expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
  expect(fetch.mock.calls.filter(([url])=>String(url).includes("/agents/mine?")).length).toBe(1);
});

it("loads the activation picker only when requested and navigates to the existing scoped detail without enabling", async () => {
  installDialogMethods();
  const fetch = vi.fn(async (url:unknown,init?:RequestInit)=>{void init;return Response.json({items:String(url).includes("/agents/market?")?marketEntries():[],nextCursor:""});});
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="mine"/>);
  await screen.findByText("当前企业尚未启用智能体");
  expect(fetch.mock.calls.some(([url])=>String(url).includes("/agents/market?"))).toBe(false);
  fireEvent.click(screen.getByRole("button",{name:"启用智能体"}));
  const picker = screen.getByRole("dialog",{name:"启用当前企业智能体"});
  expect(await within(picker).findByRole("article",{name:"POD设计智能体"})).toBeInTheDocument();
  expect(within(within(picker).getByRole("article",{name:"POD设计智能体"})).getByRole("link",{name:"前往启用"})).toHaveAttribute("href","/workbench/agents/mine/pod.design.agent");
  expect(within(picker).queryByRole("button",{name:"启用到当前企业"})).toBeNull();
  fireEvent.click(within(picker).getByRole("button",{name:"关闭"}));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});

it("closes the activation picker and discards its old organization response when context changes", async () => {
  installDialogMethods();
  let resolveCatalog!:(response:Response)=>void;
  const delayedCatalog = new Promise<Response>(resolve=>{resolveCatalog=resolve;});
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>String(url).includes("/agents/market?")?delayedCatalog:Response.json({items:[],nextCursor:""})));
  const view = render(<AgentPage mode="mine"/>);
  await screen.findByText("当前企业尚未启用智能体");
  fireEvent.click(screen.getByRole("button",{name:"启用智能体"}));
  expect(screen.getByRole("dialog")).toBeInTheDocument();
  scope.isSwitching=true;
  view.rerender(<AgentPage mode="mine"/>);
  expect(screen.queryByRole("dialog")).toBeNull();
  scope.effectiveOrganization={id:"org-b",name:"企业B"};
  scope.isSwitching=false;
  view.rerender(<AgentPage mode="mine"/>);
  await act(async()=>resolveCatalog(Response.json({items:[{...marketEntries()[4],name:"旧企业待启用智能体"}],nextCursor:""})));
  expect(screen.queryByText("旧企业待启用智能体")).toBeNull();
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("removes an open activation picker after configuration permission is revoked", async () => {
  installDialogMethods();
  vi.stubGlobal("fetch",vi.fn(async()=>Response.json({items:[],nextCursor:""})));
  const view=render(<AgentPage mode="mine"/>);
  await screen.findByText("当前企业尚未启用智能体");
  fireEvent.click(screen.getByRole("button",{name:"启用智能体"}));
  expect(screen.getByRole("dialog")).toBeInTheDocument();
  scope.permissions=scope.permissions.filter(permission=>permission!=="workbench.agent.configure");
  view.rerender(<AgentPage mode="mine"/>);
  await screen.findByText("当前企业尚未启用智能体");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.getByRole("button",{name:"启用智能体"})).toBeDisabled();
});

it.each([
  ["mine", "product.selection.agent", "product.selection.inspect", "product-selection-config-v1", "查看商品事实 →"],
  ["mine", "shop.operations-diagnosis.agent", "shop.operations-diagnosis.inspect", "shop-operations-diagnosis-config-v1", "查看经营事实 →"],
] as const)("exposes authorized facts from %s for %s before activation without enabling analysis", async (mode, agentId, capabilityId, parameterSchema, label) => {
  const fetch = vi.fn(async (_url: unknown, _init?: RequestInit) => { void _url; void _init; return Response.json({items: [{...item, parameterSchema, agent: {...item.agent, agentId}, capabilities: [{id: capabilityId, support: "REQUIRED", readiness: "AVAILABLE", reason: "", observedAt: "2026-10-14T00:00:00Z"}]}], nextCursor: ""}); });
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode={mode}/>);
  expect(await screen.findByRole("link", {name: label})).toHaveAttribute("href", `/workbench/agents/mine/${agentId}?view=use`);
  expect(screen.getByText(agentId === "product.selection.agent" ? "项目资料分析 · 独立商品对比 · 人工决定" : "经营事实诊断 · 有引用建议")).toBeInTheDocument();
  expect(screen.queryByText("标题优化 · 人工审核")).toBeNull();
  expect(screen.queryByRole("link", {name: "进入使用 →"})).toBeNull();
  expect(screen.getByText(agentId === "product.selection.agent" ? "部分状态待核实" : "尚未启用")).toBeInTheDocument();
  expect(fetch.mock.calls.every(([, init]) => !init?.method || init.method === "GET")).toBe(true);
});

it.each([
  ["product.selection.agent", "product.selection.inspect", "product-selection-config-v1", "查看商品事实 →"],
  ["shop.operations-diagnosis.agent", "shop.operations-diagnosis.inspect", "shop-operations-diagnosis-config-v1", "查看经营事实 →"],
])("does not expose %s inspection when its current capability denies access", async (agentId, capabilityId, parameterSchema, label) => {
  vi.stubGlobal("fetch", vi.fn(async () => Response.json({items: [{...item, parameterSchema, agent: {...item.agent, agentId}, capabilities: [{id: capabilityId, support: "REQUIRED", readiness: "REQUIRES_AUTHORIZATION", reason: "需要授权", observedAt: "2026-10-14T00:00:00Z"}]}], nextCursor: ""})));
  render(<AgentPage mode="mine"/>);
  await screen.findByText("需要授权");
  expect(screen.queryByRole("link", {name: label})).toBeNull();
});

it("refreshes the adjacent business flow after the mode sidebar saves its exact receipt",async()=>{
 localStorage.clear();let revision="0";
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 const subject={kind:"registered_agent",id:"product.selection.agent"},definition={id:subject.id,version:"v1.0.0"};
 const mode=()=>({subject,definition,mode:"read_only",revision,policyVersion:"agent-execution-policy-v1",canConfigure:true,updatedAt:"2026-10-14T00:00:00Z",updatedBy:"actor"});
 vi.stubGlobal("fetch",vi.fn(async(url,init)=>{
  const path=String(url);
  if(path.includes("execution-modes")){
   if(init?.method==="PUT"){const payload=JSON.parse(init.body),key=new Headers(init.headers).get("Idempotency-Key");revision="1";return Response.json({...mode(),receipt:{subject,requestKey:key,commandId:"11111111-1111-4111-8111-111111111111",operation:"set-execution-mode",mode:payload.mode,beforeRevision:payload.expectedRevision,revision,noop:false,committedAt:"2026-10-14T00:00:00Z",updatedBy:"actor",updatedAt:"2026-10-14T00:00:00Z"}})}
   return Response.json(mode());
  }
  if(path.endsWith("/agents/product.selection.agent"))return Response.json({...item,agent:{...item.agent,agentId:subject.id,activation:"ENABLED",revision:"1",activationEpoch:"1"},name:"选品对比",parameterSchema:"product-selection-config-v1",canUse:true});
  return Response.json({items:[],nextCursor:""});
 }));
 render(<AgentPage mode="mine" id="product.selection.agent"/>);await screen.findByText("业务流程刷新：0");fireEvent.click(await screen.findByRole("button",{name:"刷新权限状态"}));await screen.findByText("业务流程刷新：1");fireEvent.click(await screen.findByRole("button",{name:"配置权限"}));fireEvent.click(screen.getByRole("button",{name:"保存配置"}));await screen.findByText("业务流程刷新：2");localStorage.clear();
});
it("waits for a committed enable receipt and refetches the shared fact", async () => {
  let enabled = false;
  const fetch = vi.fn(async (_url: unknown, init?: RequestInit) => {
    if (init?.method === "POST") {
      enabled = true;
      return Response.json({
        commandId: "8fc227bb-b572-4138-8e2a-5f1a0be98617",
        operation: "enable",
        agentId: "product.title.agent",
        revision: "1",
        noop: false,
        committedAt: "2026-09-29T00:00:00Z",
      });
    }
    if (String(_url).includes("execution-modes")) return Response.json({
      subject:{kind:"registered_agent",id:"product.title.agent"},
      definition:{id:"product.title.agent",version:"v1.0.0"},
      mode:"default",revision:"0",policyVersion:"agent-execution-policy-v1",
      canConfigure:true,updatedAt:"2026-10-17T00:00:00Z",updatedBy:"",
    });
    if (String(_url).endsWith("/agents/product.title.agent")) return Response.json(enabled
      ? {...item,agent:{...item.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}}
      : item);
    return Response.json({items:[],nextCursor:""});
  });
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode="mine" id="product.title.agent" />);
  fireEvent.click(
    await screen.findByRole("button", { name: "启用到当前企业" }),
  );
  await waitFor(() => expect(screen.getByText(/^已启用 ·/)).toBeInTheDocument());
  const call = fetch.mock.calls.find(([, init]) => init?.method === "POST")!;
  expect(new Headers(call[1]?.headers).get("If-None-Match")).toBe("*");
});

it.each(["product.selection.agent","shop.operations-diagnosis.agent","pod.design.agent"])("opens the actual task on the usage link for %s",async agentId=>{
 scope.permissions.push("workbench.cockpit.stores.read","workbench.cockpit.advice.read","workbench.collection.read");
 const current=marketEntries().find(entry=>entry.agent.agentId===agentId)!;
 const entry={...current,agent:{...current.agent,activation:"ENABLED",revision:"2",activationEpoch:"1"},canUse:true,canConfigure:false};
 const fetch=vi.fn(async(input:unknown,init?:RequestInit)=>{
  if(init?.method&&init.method!=="GET")throw Error("unexpected write");
  const path=String(input);
  if(path.includes("mine?"))return Response.json({items:[entry],nextCursor:""});
  return Response.json(path.endsWith("/agents/"+agentId)?entry:{items:[],nextCursor:""});
 });
 vi.stubGlobal("fetch",fetch);
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const page=(id?:string)=><QueryClientProvider client={client}><AgentPage mode="mine" id={id} useView={!!id}/></QueryClientProvider>;
 const view=render(page());
 expect(await screen.findByRole("link",{name:"进入使用"})).toHaveAttribute("href","/workbench/agents/mine/"+agentId+"?view=use");
 view.rerender(page(agentId));
 await screen.findByText(agentId==="product.selection.agent"?"业务流程刷新：0":agentId==="shop.operations-diagnosis.agent"?"店铺经营诊断":"AI 生成新图案");
 expect(screen.getByRole("link",{name:"返回我的智能体"})).toHaveAttribute("href","/workbench/agents/mine");
 expect(screen.queryByRole("link",{name:"能力配置"})).toBeNull();
 expect(screen.queryByText(/智能体配置|本次分析参数|默认模板|版本化模板/)).toBeNull();
 expect(fetch.mock.calls.filter(([url])=>String(url).includes("/templates?"))).toHaveLength(agentId==="pod.design.agent"?1:0);
 expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});
it("leaves the original business permission check in force when opening the diagnosis directly",async()=>{
 const definition=marketEntries().find(entry=>entry.agent.agentId==="shop.operations-diagnosis.agent")!;
 const fetch=vi.fn(async()=>Response.json({...definition,canUse:true,canConfigure:false,agent:{...definition.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}}));
 vi.stubGlobal("fetch",fetch);
 render(<AgentPage mode="mine" id={definition.agent.agentId} useView/>);
 expect(await screen.findByText(/经营明细与经营建议读取权限/)).toBeVisible();
 expect(screen.queryByRole("link",{name:"能力配置"})).toBeNull();
 expect(fetch).toHaveBeenCalledTimes(1);
});
it("does not offer inspection using another operation's readiness",async()=>{
 const entry={...item,agent:{...item.agent,agentId:"product.selection.agent"},parameterSchema:"product-selection-config-v1",
  capabilities:[{id:"product.research.inspect",support:"REQUIRED",readiness:"AVAILABLE",reason:"",observedAt:"2026-10-14T00:00:00Z"}]};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({items:[entry],nextCursor:""})));
 render(<AgentPage mode="mine"/>);
 await screen.findByText("智能选品智能体");
 expect(screen.queryByRole("link",{name:"查看商品事实 →"})).toBeNull();
});

it("keeps fact inspection separate from enabling and configuring the comparison",async()=>{
 const entry={...item,name:"选品对比",agent:{...item.agent,agentId:"product.selection.agent"},parameterSchema:"product-selection-config-v1",
  capabilities:[{id:"product.selection.inspect",support:"REQUIRED",readiness:"AVAILABLE",reason:"",observedAt:"2026-10-14T00:00:00Z"}]};
 const fetch=vi.fn(async()=>Response.json(entry));
 vi.stubGlobal("fetch",fetch);
 render(<AgentPage mode="mine" id={entry.agent.agentId} useView/>);
 await screen.findByText("业务流程刷新：0");
 expect(screen.getByText(/尚未启用.*仅查看事实/)).toBeVisible();
 expect(screen.getByRole("link",{name:"能力配置"})).toHaveAttribute("href","/workbench/agents/mine/product.selection.agent");
 expect(screen.queryByRole("button",{name:"启用到当前企业"})).toBeNull();
 expect(fetch).toHaveBeenCalledTimes(1);
});

function marketEntries() {
  return [
    ["product.title.agent", "title-config-v1", "商品标题优化智能体"],
    ["product.content.agent", "content-config-v1", "商品内容完善与本地化智能体"],
    ["listing.materials.agent", "listing-materials-config-v1", "平台上架资料智能体"],
    ["product.image.agent", "image-config-v1", "商品图片智能体"],
    ["pod.design.agent", "pod-artwork-config-v1", "POD设计智能体"],
    ["product.selection.agent", "product-selection-config-v1", "选品对比智能体"],
    ["shop.operations-diagnosis.agent", "shop-operations-diagnosis-config-v1", "店铺经营诊断智能体"],
  ].map(([agentId, parameterSchema, name]) => ({...item, name, parameterSchema, agent: {...item.agent, agentId}}));
}

function podTemplatePage(archived = false) {
  Object.defineProperty(navigator, "locks", {configurable:true, value:{
    request:async (_key:string, _options:LockOptions, callback:LockGrantedCallback<unknown>) => callback({} as Lock),
  }});
  const agentId = "pod.design.agent";
  const raw = marketEntries().find(m => m.agent.agentId === agentId)!;
  function template(index: number, version = "1") {
    return {
      templateId: "45a227bb-b572-4138-8e2a-" + String(index).padStart(12, "0"),
      agentId, lifecycle: "ACTIVE", revision: version, version, schemaVersion: "pod-artwork-config-v1",
      name: "图案方案" + index, targetPlatform: "sds", createdAt: "2026-10-09T00:00:00Z",
      artwork: { schema: "pod-artwork-config-v1", style: "水彩", constraints: "" },
    };
  }
  const defaultTemplate = {templateId: template(1).templateId, revision: "1"};
  const detail = {...raw, canConfigure: true, canUse: true, canReadRuns: false,
    agent: {...raw.agent, activation: "ENABLED", activationEpoch: "1", revision: "1", defaultTemplate}};
  const writes: Array<{body: {template?: unknown}; key: string | null}> = [];
  let head = "1";
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const {pathname, searchParams} = new URL(url, "https://app.test");
    if (pathname === "/api/workbench/pod-artwork/start" && init?.method === "POST") {
      writes.push({body: JSON.parse(String(init.body)), key: new Headers(init.headers).get("Idempotency-Key")});
      return Response.json({code: "OUTCOME_UNKNOWN"}, {status: 503});
    }
    if (pathname.endsWith("/model-options")) return Response.json({defaultAvailable: true, options: []});
    if (pathname.includes("/execution-modes/")) return Response.json(modeFixture(agentId));
    if (pathname.endsWith("/templates")) {
      if (searchParams.has("cursor")) {
        head = "2";
        return Response.json({items: [template(101)], nextCursor: ""});
      }
      const size = Number(searchParams.get("pageSize"));
      const items = Array.from({length: size}, (_, i) => template(i + 1, i === 1 ? head : "1"));
      if (archived && head === "2") items[1].lifecycle = "ARCHIVED";
      return Response.json({items, nextCursor: items[size - 1].templateId});
    }
    if (pathname.includes("/revisions/")) return Response.json(template(1));
    return Response.json(detail);
  }));
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
  render(<QueryClientProvider client={client}><AgentPage mode="mine" id={agentId} podAvailable/></QueryClientProvider>);
  return {writes, chosen: template(2).templateId};
}

it("restores the exact POD design before a same-key retry after a lost reply", async () => {
  localStorage.clear();
  try {
    const first = podTemplatePage();
    const picker = await screen.findByLabelText("原创图案模板");
    const option = await within(picker).findByRole("option", {name: "图案方案2 · v1"});
    fireEvent.change(picker, {target: {value: (option as HTMLOptionElement).value}});
    fireEvent.change(screen.getByLabelText("图案主题"), {target: {value: "森林狐狸"}});
    fireEvent.change(screen.getByLabelText("设计要求"), {target: {value: "蓝色水彩，留白"}});
    const submit = screen.getByRole("button", {name: "生成一张图案"});
    await waitFor(() => expect(submit).toBeEnabled());
    fireEvent.click(submit);
    await waitFor(() => expect(first.writes).toHaveLength(1));
    cleanup();

    const second = podTemplatePage();
    const retry = await screen.findByRole("button", {name: "重试同一请求"});
    await waitFor(() => expect(retry).toBeEnabled());
    expect(screen.queryByLabelText("图案主题")).toBeNull();
    expect(screen.queryByLabelText("原创图案模板")).toBeNull();
    const details = screen.getByRole("region", {name: "待核实的图案操作"});
    expect(details).toHaveTextContent("森林狐狸");
    expect(details).toHaveTextContent("蓝色水彩，留白");
    expect(details).toHaveTextContent("图案方案2 · v1");
    expect(details).toHaveTextContent(first.chosen);
    expect(details).toHaveTextContent("企业默认模型");
    expect(details).toHaveTextContent("一张 1024 × 1024");
    expect(details).toHaveTextContent("计费");
    expect(second.writes).toHaveLength(0);
    fireEvent.click(retry);
    await waitFor(() => expect(second.writes).toEqual(first.writes));
  } finally {
    localStorage.clear();
  }
});

it.each(["another page", "new head", "explicit new head", "explicit default", "archived selection"])(
  "starts POD artwork with the exact chosen version after %s", async scenario => {
    localStorage.clear();
    try {
      const {writes, chosen} = podTemplatePage(scenario === "archived selection");
      const picker = await screen.findByLabelText("原创图案模板");
      const choose = (name: string) => {
        const option = within(picker).getByRole("option", {name}) as HTMLOptionElement;
        fireEvent.change(picker, {target: {value: option.value}});
      };
      await within(picker).findByRole("option", {name: "图案方案2 · v1"});
      choose("图案方案2 · v1");
      fireEvent.change(screen.getByLabelText("图案主题"), {target: {value: "森林狐狸"}});
      fireEvent.click(screen.getByRole("button", {name: "下一页模板"}));
      await within(picker).findByRole("option", {name: "图案方案101 · v1"});
      if (scenario === "archived selection") {
        fireEvent.click(screen.getByRole("button", {name: "回到模板首页"}));
        await within(picker).findByRole("option", {name: "图案方案1 · v1"});
        expect(screen.getByRole("button", {name: "生成一张图案"})).toBeDisabled();
        fireEvent.click(screen.getByRole("button", {name: "下一页模板"}));
        await within(picker).findByRole("option", {name: "图案方案101 · v1"});
        expect(picker).toHaveDisplayValue("原模板已归档，请重新选择");
        expect(screen.getByRole("button", {name: "生成一张图案"})).toBeDisabled();
        expect(writes).toHaveLength(0);
        choose("使用企业默认精确版本");
        expect(screen.getByRole("button", {name: "生成一张图案"})).toBeEnabled();
        return;
      }
      if (scenario === "new head" || scenario === "explicit new head") {
        fireEvent.click(screen.getByRole("button", {name: "回到模板首页"}));
        await within(picker).findByRole("option", {name: "图案方案2 · v2"});
        if (scenario === "explicit new head") choose("图案方案2 · v2");
      }
      if (scenario === "explicit default") choose("使用企业默认精确版本");
      const displayed = (picker as HTMLSelectElement).selectedOptions[0].text;
      expect(writes).toHaveLength(0);
      fireEvent.click(screen.getByRole("button", {name: "生成一张图案"}));
      await waitFor(() => expect(writes).toHaveLength(1));
      if (scenario === "explicit default") {
        expect(writes[0].body).not.toHaveProperty("template");
        expect(displayed).toBe("使用企业默认精确版本");
      } else {
        const revision = scenario === "explicit new head" ? "2" : "1";
        expect(writes[0].body.template).toEqual({templateId: chosen, revision});
        expect(displayed).toContain("图案方案2 · v" + revision);
      }
      if (scenario === "another page") {
        fireEvent.click(await screen.findByRole("button", {name: "重试同一请求"}));
        await waitFor(() => expect(writes).toHaveLength(2));
        expect(writes[0].key).toBeTruthy();
        expect(writes[1]).toEqual(writes[0]);
      }
    } finally {
      localStorage.clear();
    }
  },
);

function configuredContent(activation: "ENABLED" | "DISABLED") {
  const content = marketEntries()[1];
  return {...content, agent:{...content.agent, activation, revision:"2", activationEpoch:"1"}};
}

it("uses only visible operations for content status and configuration links without granting use", async () => {
  installDialogMethods();
  const content = configuredContent("ENABLED");
  const fetch = vi.fn(async (url: unknown, init?: RequestInit) => {
    void init;
    const path = String(url);
    if (path.endsWith("/agents/product.content.agent")) return Response.json(content);
    if (path.includes("execution-modes")) return Response.json(modeFixture("product.content.agent"));
    return Response.json({items: /\/agents\/(?:market|mine)\?/.test(path) ? [content] : [], nextCursor:""});
  });
  vi.stubGlobal("fetch", fetch);
  const view = render(<AgentPage mode="market"/>);
  const market = await screen.findByRole("article", {name:"商品内容与本地化"});
  expect(within(market).getByText("已启用")).toBeVisible();
  expect(within(market).queryByText(/标题优化/)).toBeNull();
  view.rerender(<AgentPage mode="mine"/>);
  const mine = await screen.findByRole("article", {name:"商品内容与本地化"});
  expect(await within(mine).findByText("已启用")).toBeVisible();
  expect(within(mine).getByRole("button", {name:"暂不可用"})).toBeDisabled();
  expect(within(mine).queryByRole("combobox")).toBeNull();
  fireEvent.click(within(mine).getByRole("button", {name:"能力配置"}));
  const dialog = within(screen.getByRole("dialog", {name:"智能体能力配置"}));
  await dialog.findByRole("link", {name:"管理权限与模板"});
  expect(dialog.queryByRole("link", {name:"标题优化配置与历史"})).toBeNull();
  view.rerender(<AgentPage mode="mine" id="product.content.agent"/>);
  await screen.findByRole("button", {name:"停用智能体"});
  expect(screen.queryByRole("link", {name:"标题优化配置与历史"})).toBeNull();
  expect(fetch.mock.calls.every(([url, init])=>!String(url).includes("product.title.agent") && (!init?.method || init.method==="GET"))).toBe(true);
});

it.each([false, true])("counts a stopped content operation with no active sibling (title listed %s)", async (listed) => {
  const stopped = configuredContent("DISABLED");
  vi.stubGlobal("fetch", vi.fn(async (url: unknown) => Response.json({
    items:listed && String(url).includes("/agents/market?") ? [item, stopped] : [stopped], nextCursor:"",
  })));
  render(<AgentPage mode="mine"/>);
  fireEvent.click(await screen.findByRole("button", {name:"已停用 1"}));
  const card = within(screen.getByRole("article", {name:"商品内容与本地化"}));
  expect(card.getByText("已停用")).toBeVisible();
  expect(card.queryByRole("link", {name:"进入使用"})).toBeNull();
});

it("keeps enabled siblings in picker status but targets only the unconfigured operation", async () => {
  installDialogMethods();
  const content = {...configuredContent("ENABLED"), canUse:true};
  const [research, selection] = selectionOperations();
  const activeResearch = {...research, agent:{...research.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  vi.stubGlobal("fetch", vi.fn(async (url: unknown) => Response.json({
    items:String(url).includes("/agents/market?") ? [item, content, activeResearch, selection] : [content, activeResearch],
    nextCursor:"",
  })));
  render(<AgentPage mode="mine"/>);
  const mine = await screen.findByRole("article", {name:"商品内容与本地化"});
  expect(await within(mine).findByText("部分已启用")).toBeVisible();
  expect(within(mine).getByRole("link", {name:"进入使用"})).toHaveAttribute("href","/workbench/data/mine?view=own");
  fireEvent.click(screen.getByRole("button", {name:"启用智能体"}));
  const picker = within(screen.getByRole("dialog", {name:"启用当前企业智能体"}));
  const card = within(await picker.findByRole("article", {name:"商品内容与本地化"}));
  expect(card.getByText("部分已启用")).toBeVisible();
  expect(card.getByRole("link", {name:"前往启用"})).toHaveAttribute("href","/workbench/agents/mine/product.title.agent");
  expect(picker.getByRole("link", {name:"独立商品对比"})).toHaveAttribute("href","/workbench/agents/mine/product.selection.agent");
  expect(picker.queryByRole("link", {name:"项目资料分析"})).toBeNull();
});

it.each(["market","mine"] as const)("keeps split %s operations unverified on both pages", async (mode) => {
  const title = {...item, agent:{...item.agent,activation:"DISABLED",revision:"2",activationEpoch:"1"}};
  vi.stubGlobal("fetch", vi.fn(async (url:unknown) => Response.json(String(url).includes("cursor=second")
    ? {items:[title],nextCursor:""} : {items:[configuredContent("ENABLED")],nextCursor:"second"})));
  render(<AgentPage mode={mode}/>);
  const first = await screen.findByRole("article", {name:"商品内容与本地化"});
  expect(within(first).getByText("部分状态待核实")).toBeVisible();
  fireEvent.click(screen.getByRole("button", {name:"下一页"}));
  await screen.findByRole("button", {name:"返回智能体首页"});
  const last = await screen.findByRole("article", {name:"商品内容与本地化"});
  expect(within(last).getByText("部分状态待核实")).toBeVisible();
});

it.each(["unavailable", "incomplete"] as const)("does not infer a hidden operation from an %s directory", async (failure) => {
  installDialogMethods();
  const stopped = configuredContent("DISABLED");
  const fetch = vi.fn(async (url: unknown) => {
    const path = String(url);
    if (path.endsWith("/agents/product.content.agent")) return Response.json(stopped);
    if (path.includes("/agents/market?")) return failure === "unavailable"
      ? Response.json({code:"UNAVAILABLE"}, {status:503})
      : Response.json({items:[stopped],nextCursor:"more"});
    return Response.json({items:[stopped],nextCursor:""});
  });
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="mine"/>);
  const card = within(await screen.findByRole("article", {name:"商品内容与本地化"}));
  fireEvent.click(card.getByRole("button", {name:"能力配置"}));
  await screen.findByRole("link", {name:"管理权限与模板"});
  expect(card.getByText("部分状态待核实")).toBeVisible();
  expect(screen.getByRole("button", {name:"已停用 0"})).toBeVisible();
  expect(screen.queryByRole("link", {name:"标题优化配置与历史"})).toBeNull();
});

it("discards a previous enterprise's delayed full catalog when verifying a missing operation", async () => {
  const content = configuredContent("ENABLED");
  let finish!:(response:Response)=>void;
  const delayed = new Promise<Response>(resolve=>{finish=resolve;});
  const fetch = vi.fn(async (url: unknown, init?: RequestInit) => {
    if (String(url).includes("/agents/market?") && new Headers(init?.headers).get("X-Expected-Organization-ID")==="org-a") return delayed;
    return Response.json({items:[content],nextCursor:""});
  });
  vi.stubGlobal("fetch", fetch);
  const view = render(<AgentPage mode="mine"/>);
  await screen.findByText("部分状态待核实");
  await waitFor(()=>expect(fetch.mock.calls.some(([url])=>String(url).includes("/agents/market?"))).toBe(true));
  scope.effectiveOrganization={id:"org-b",name:"企业B"};
  view.rerender(<AgentPage mode="mine"/>);
  const current = within(await screen.findByRole("article", {name:"商品内容与本地化"}));
  expect(await current.findByText("已启用")).toBeVisible();
  await act(async()=>finish(Response.json({items:[content,item],nextCursor:""})));
  expect(current.getByText("已启用")).toBeVisible();
  expect(current.queryByText("部分已启用")).toBeNull();
});

function selectionOperations() {
  const research={...item,name:"研究证据分析智能体",parameterSchema:"market-research-config-v1",agent:{...item.agent,agentId:"product.research.agent"},capabilities:[{id:"product.research.inspect",support:"REQUIRED",readiness:"AVAILABLE",reason:"",observedAt:"2026-11-03T00:00:00Z"}]};
  const comparison={...marketEntries()[5],capabilities:[{id:"product.selection.inspect",support:"REQUIRED",readiness:"AVAILABLE",reason:"",observedAt:"2026-11-03T00:00:00Z"}]};
  return [research,comparison];
}

it("displays the existing research and selection agents separately with their own status and workflow",async()=>{
  scope.marketResearchAvailable=true;scope.projectCenterAvailable=true;
  scope.permissions.push("workbench.project.read","workbench.collection.read");
  const [research,selection]=selectionOperations();
  const fetch=vi.fn(async(_url:unknown,init?:RequestInit)=>{void init;return Response.json({items:[{...research,agent:{...research.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}},selection],nextCursor:""});});
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="market"/>);
  const researchCard=await screen.findByRole("article",{name:"市场调研智能体"});
  const selectionCard=screen.getByRole("article",{name:"智能选品智能体"});
  await waitFor(()=>expect(within(researchCard).getByText("已启用")).toBeVisible());
  expect(within(selectionCard).getByText("尚未启用")).toBeVisible();
  expect(within(researchCard).getByRole("link",{name:"智能体配置"})).toHaveAttribute("href","/workbench/agents/mine/product.research.agent");
  expect(within(selectionCard).getByRole("link",{name:"智能体配置"})).toHaveAttribute("href","/workbench/agents/mine/product.selection.agent");
  expect(within(researchCard).getByRole("link",{name:"市场调研"})).toHaveAttribute("href","/workbench/data/research");
  expect(within(selectionCard).getByRole("link",{name:"智能选品"})).toHaveAttribute("href","/workbench/supply/selection");
  expect(screen.getAllByRole("article")).toHaveLength(2);
  expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});

it("keeps the chosen operation's activation, facts, configuration and use destination independent",async()=>{
  installDialogMethods();
  const [research,comparison]=selectionOperations();
  const enabled={...comparison,canUse:true,agent:{...comparison.agent,activation:"ENABLED",revision:"2",activationEpoch:"1"}};
  const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{
    void init;
    const path=String(url);
    if(path.endsWith("/agents/product.research.agent"))return Response.json(research);
    if(path.endsWith("/agents/product.selection.agent"))return Response.json(enabled);
    return Response.json({items:[research,enabled],nextCursor:""});
  });
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="mine"/>);
  const card=await screen.findByRole("article",{name:"智能选品智能体"});
  expect(within(card).getByText("部分已启用")).toBeInTheDocument();
  expect(within(card).getByRole("link",{name:"进入使用"})).toHaveAttribute("href","/workbench/agents/mine/product.selection.agent?view=use");
  fireEvent.click(within(card).getByRole("button",{name:"能力配置"}));
  const comparisonDialog=screen.getByRole("dialog",{name:"智能体能力配置"});
  expect(await within(comparisonDialog).findByRole("heading",{name:"候选商品事实读取与对比 · 必需"})).toBeInTheDocument();
  expect(within(comparisonDialog).getByRole("link",{name:"管理权限与模板"})).toHaveAttribute("href","/workbench/agents/mine/product.selection.agent");
  fireEvent.click(within(comparisonDialog).getByRole("button",{name:"关闭能力配置"}));
  fireEvent.change(within(card).getByRole("combobox",{name:"选择业务操作"}),{target:{value:"product.research.agent"}});
  expect(within(card).queryByRole("link",{name:"进入使用"})).toBeNull();
  expect(within(card).getByRole("link",{name:"查看研究事实 →"})).toHaveAttribute("href","/workbench/supply/selection?step=analysis");
  fireEvent.click(within(card).getByRole("button",{name:"能力配置"}));
  const dialog=screen.getByRole("dialog",{name:"智能体能力配置"});
  expect(await within(dialog).findByRole("link",{name:"管理权限与模板"})).toHaveAttribute("href","/workbench/agents/mine/product.research.agent");
  expect(within(dialog).getByRole("heading",{name:"研究事实读取 · 必需"})).toBeInTheDocument();
  expect(within(dialog).queryByRole("heading",{name:"候选商品事实读取与对比 · 必需"})).toBeNull();
  expect(within(dialog).getByRole("link",{name:"项目资料分析配置与历史"})).toHaveAttribute("href","/workbench/agents/mine/product.research.agent");
  expect(within(dialog).getByRole("link",{name:"独立商品对比配置与历史"})).toHaveAttribute("href","/workbench/agents/mine/product.selection.agent");
  expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});

it.each(["product.research.agent","product.selection.agent"])("enables only the explicitly chosen operation %s with the original precondition",async(agentId)=>{
  const original=selectionOperations().find(entry=>entry.agent.agentId===agentId)!;
  let enabled=false;
  const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{
    const path=String(url);
    if(init?.method==="POST"){
      expect(path).toMatch(new RegExp(`/agents/${agentId.replaceAll(".","\\.")}/enable$`));
      enabled=true;
      return Response.json({commandId:"8fc227bb-b572-4138-8e2a-5f1a0be98617",operation:"enable",agentId,revision:"1",noop:false,committedAt:"2026-11-03T00:00:00Z"});
    }
    if(path.includes("execution-modes"))return Response.json(modeFixture(agentId));
    if(path.includes("/agents/market?"))return Response.json({items:selectionOperations(),nextCursor:""});
    if(path.endsWith(`/agents/${agentId}`))return Response.json(enabled?{...original,agent:{...original.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}}:original);
    return Response.json({items:[],nextCursor:""});
  });
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="mine" id={agentId}/>);
  expect(await screen.findByRole("link",{name:"项目资料分析配置与历史"})).toHaveAttribute("href","/workbench/agents/mine/product.research.agent");
  expect(await screen.findByRole("link",{name:"独立商品对比配置与历史"})).toHaveAttribute("href","/workbench/agents/mine/product.selection.agent");
  fireEvent.click(screen.getByRole("button",{name:"启用到当前企业"}));
  await waitFor(()=>expect(screen.getByText(/^已启用 ·/)).toBeInTheDocument());
  const writes=fetch.mock.calls.filter(([,init])=>init?.method==="POST");
  expect(writes).toHaveLength(1);
  expect(new Headers(writes[0][1]?.headers).get("If-None-Match")).toBe("*");
  if(agentId==="product.research.agent")expect(screen.getByRole("link",{name:"打开项目资料分析"})).toHaveAttribute("href","/workbench/supply/selection?step=analysis");
  else expect(screen.getByText("业务流程刷新：1")).toBeInTheDocument();
});

it("does not borrow the other enabled operation's model readiness",async()=>{
  const entries=selectionOperations().map(entry=>({...entry,agent:{...entry.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"},canUse:entry.agent.agentId==="product.selection.agent",capabilities:[...entry.capabilities,{id:"text.generate",support:"REQUIRED",readiness:entry.agent.agentId==="product.research.agent"?"NEEDS_CONFIGURATION":"AVAILABLE",reason:"",observedAt:"2026-11-03T00:00:00Z"}]}));
  vi.stubGlobal("fetch",vi.fn(async()=>Response.json({items:entries,nextCursor:""})));
  render(<AgentPage mode="mine"/>);
  const card=await screen.findByRole("article",{name:"智能选品智能体"});
  expect(within(card).getByRole("link",{name:"进入使用"})).toHaveAttribute("href","/workbench/agents/mine/product.selection.agent?view=use");
  fireEvent.change(within(card).getByRole("combobox",{name:"选择业务操作"}),{target:{value:"product.research.agent"}});
  expect(within(card).queryByRole("link",{name:"进入使用"})).toBeNull();
  expect(within(card).getByText(/待配置/)).toBeInTheDocument();
  expect(within(card).getByRole("link",{name:"查看研究事实 →"})).toHaveAttribute("href","/workbench/supply/selection?step=analysis");
});

it("clears the chosen operation when switching enterprise context",async()=>{
  vi.stubGlobal("fetch",vi.fn(async()=>Response.json({items:selectionOperations().map(entry=>({...entry,agent:{...entry.agent,activation:entry.agent.agentId==="product.research.agent"?"ENABLED":"NOT_ENABLED",revision:"1",activationEpoch:"1"},canUse:entry.agent.agentId==="product.research.agent"})),nextCursor:""})));
  const view=render(<AgentPage mode="mine"/>);
  const card=await screen.findByRole("article",{name:"智能选品智能体"});
  fireEvent.change(within(card).getByRole("combobox",{name:"选择业务操作"}),{target:{value:"product.selection.agent"}});
  expect(within(card).queryByRole("link",{name:"进入使用"})).toBeNull();
  scope.effectiveOrganization={id:"org-b",name:"企业B"};
  view.rerender(<AgentPage mode="mine"/>);
  const current=await screen.findByRole("article",{name:"智能选品智能体"});
  expect(within(current).getByRole("combobox",{name:"选择业务操作"})).toHaveValue("product.research.agent");
  expect(within(current).getByRole("link",{name:"进入使用"})).toHaveAttribute("href","/workbench/supply/selection?step=analysis");
});

it("opens saved products from the image agent instead of online acquisition", async () => {
  const base = marketEntries().find(entry => entry.agent.agentId === "product.image.agent")!;
  const entry = {...base, canUse:true, agent:{...base.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  const fetch = vi.fn(async (_url:unknown, _init?:RequestInit) => { void _url; void _init; return Response.json({items:[entry],nextCursor:""}); });
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode="mine" />);
  const card = await screen.findByRole("article", {name:"商品图片智能体"});
  expect(within(card).getByRole("link", {name:"进入使用"})).toHaveAttribute("href", "/workbench/data/mine?view=own");
  expect(fetch.mock.calls.every(([, init]) => !init || !["POST","PUT","DELETE"].includes(init.method ?? "GET"))).toBe(true);
});

it("browses categories without inventing agents in empty categories", async () => {
  const fetch = vi.fn(async () => Response.json({items:marketEntries(),nextCursor:""}));
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode="market" />);
  await screen.findByRole("button", {name:"商品"});
  const categories = within(screen.getByRole("group", {name:"智能体业务分类"}));
  expect(categories.getAllByRole("button").map(button => button.textContent)).toEqual(["全部","商品","选品","运营","广告","客服","数据"]);
  expect(screen.getAllByRole("article")).toHaveLength(7);
  expect(screen.getAllByRole("heading",{name:"商品内容与本地化"})).toHaveLength(1);
  fireEvent.click(categories.getByRole("button",{name:"商品"}));
  expect(screen.getAllByRole("article")).toHaveLength(4);
  expect(screen.queryByRole("heading",{name:"智能选品智能体"})).toBeNull();
  fireEvent.click(categories.getByRole("button",{name:"选品"}));
  expect(screen.getAllByRole("article")).toHaveLength(2);
  expect(screen.getByRole("heading",{name:"智能选品智能体"})).toBeInTheDocument();
  fireEvent.click(categories.getByRole("button",{name:"运营"}));
  expect(screen.getByRole("heading",{name:"店铺经营诊断智能体"})).toBeInTheDocument();
  for (const name of ["广告","客服","数据"]) {
    fireEvent.click(categories.getByRole("button",{name}));
    expect(screen.queryByRole("article")).toBeNull();
    expect(screen.getByRole("heading",{name:"该分类暂无智能体"})).toBeInTheDocument();
  }
  fireEvent.click(categories.getByRole("button",{name:"全部"}));
  expect(screen.getAllByRole("article")).toHaveLength(7);
  expect(fetch).toHaveBeenCalledTimes(1);
});

it("keeps market browsing read-only and sends configuration and capability details to mine", async () => {
  const entries = marketEntries().map(entry => ({...entry,capabilities:[{id:"text.generate",support:"REQUIRED",readiness:"NEEDS_CONFIGURATION",reason:"需要独立模型路由与预算配置",observedAt:"2026-10-17T00:00:00Z"}]}));
  const fetch = vi.fn(async (_url: unknown, init?: RequestInit) => { void _url; void init; return Response.json({items:entries,nextCursor:""}); });
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode="market" />);
  const card = await screen.findByRole("article",{name:"平台上架资料智能体"});
  expect(within(card).getByRole("link",{name:"前往启用"})).toHaveAttribute("href","/workbench/agents/mine/listing.materials.agent");
  expect(screen.queryByText("需要独立模型路由与预算配置")).toBeNull();
  expect(within(card).queryByRole("link",{name:/配置|历史|查看商品事实|查看经营事实/})).toBeNull();
  expect(screen.queryByRole("button",{name:"启用到当前企业"})).toBeNull();
  expect(fetch.mock.calls.every(([, init]) => !init?.method || init.method === "GET")).toBe(true);
});

it("keeps mixed content activation honest and does not expose an enable action to a read-only viewer", async () => {
  const entries = marketEntries().slice(0,2).map((entry,index) => ({...entry,canConfigure:false,agent:{...entry.agent,...(index===1?{activation:"ENABLED",revision:"1",activationEpoch:"1"}:{})}}));
  vi.stubGlobal("fetch",vi.fn(async () => Response.json({items:entries,nextCursor:""})));
  render(<AgentPage mode="market" />);
  const card = await screen.findByRole("article",{name:"商品内容与本地化"});
  expect(within(card).getByText("部分已启用")).toBeInTheDocument();
  expect(within(card).getByRole("link",{name:"前往我的智能体"})).toHaveAttribute("href","/workbench/agents/mine");
  expect(screen.queryByRole("heading",{name:"标题优化"})).toBeNull();
});

it.each(["receipt", "conflict"])("recovers a lost public disable inside its dialog via the same request until %s", async result => {
  installDialogMethods();
  const id = "product.content.agent";
  const content = configuredContent("ENABLED");
  const writes: { url: string; key: string | null; revision: string | null; body: BodyInit | null | undefined }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") {
      const headers = new Headers(init.headers);
      writes.push({ url, key: headers.get("Idempotency-Key"), revision: headers.get("If-Match"), body: init.body });
      if (writes.length === 1) throw Error("lost response");
      if (writes.length === 2) return Response.json({ code: "FORBIDDEN" }, { status: 403 });
      if (writes.length === 3) return Response.json({ code: "DEPENDENCY_UNAVAILABLE" }, { status: 503 });
      if (result === "conflict") return Response.json({ code: "REVISION_MISMATCH" }, { status: 412 });
      return Response.json({ commandId: crypto.randomUUID(), operation: "disable", agentId: id, revision: "5", noop: false, committedAt: "2026-10-17T00:00:00Z" });
    }
    if (url.includes("execution-modes")) return Response.json(modeFixture(id));
    if (url.endsWith("/agents/" + id)) return Response.json(writes.length === 4 && result === "receipt" ? configuredContent("DISABLED") : content);
    return Response.json({ items: [], nextCursor: "" });
  }));
  render(<AgentPage mode="mine" id={id}/>);
  fireEvent.click(await screen.findByRole("button", { name: "停用智能体" }));
  const dialog = within(screen.getByRole("dialog", { name: "停用当前企业智能体" }));
  fireEvent.click(dialog.getByRole("button", { name: "确认停用" }));
  for (const text of [/操作结果尚未确认/, /当前身份没有操作权限/, /当前能力或依赖不可用/]) {
    await screen.findByText(text);
    expect(dialog.getByRole("alert")).toHaveTextContent(text);
    expect(dialog.getByRole("button", { name: "确认停用" })).toBeDisabled();
    const retry = dialog.getByRole("button", { name: "重试同一次操作" });
    expect(screen.getAllByRole("button", { name: "重试同一次操作" })).toHaveLength(1);
    fireEvent.click(retry);
  }
  await screen.findByText(result === "receipt" ? /操作已保存/ : /配置已被更新/);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.queryByRole("button", { name: "重试同一次操作" })).toBeNull();
  expect(writes[0]).toEqual({ url: "/api/workbench/agents/" + id + "/disable", key: expect.any(String), revision: '"' + content.agent.revision + '"', body: "{}" });
  expect(writes).toEqual(Array(4).fill(writes[0]));
});

it("reopens only the original enterprise and Agent's pending disable without reissuing or changing the observed revision", async () => {
  installDialogMethods();
  const id = "product.content.agent", other = "product.title.agent";
  const writes: { key: string | null; revision: string | null }[] = [];
  let authorized = true;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") {
      const headers = new Headers(init.headers);
      writes.push({ key: headers.get("Idempotency-Key"), revision: headers.get("If-Match") });
      if (writes.length === 1) throw Error("reply lost");
      return Response.json({ commandId: crypto.randomUUID(), operation: "disable", agentId: id, revision: "3", noop: false, committedAt: "2026-10-17T00:00:00Z" });
    }
    if (url.includes("execution-modes")) return Response.json(modeFixture(url.includes(id) ? id : other));
    if (url.endsWith("/agents/" + other)) return Response.json({ ...item, agent: { ...item.agent, activation: "ENABLED", revision: "2", activationEpoch: "1" } });
    if (url.endsWith("/agents/" + id)) {
      const entry = configuredContent("ENABLED");
      return Response.json({ ...entry, canConfigure: authorized, agent: { ...entry.agent, revision: writes.length ? "4" : "2" } });
    }
    return Response.json({ items: [], nextCursor: "" });
  }));
  localStorage.clear();
  const mount = (target = id) => render(<AgentPage mode="mine" id={target}/>);
  const page = mount();
  fireEvent.click(await screen.findByRole("button", { name: "停用智能体" }));
  fireEvent.click(screen.getByRole("button", { name: "确认停用" }));
  await screen.findByText(/操作结果尚未确认/);
  page.unmount();
  for (const [user, org, target] of [["other","org-a",id],["actor","org-b",id],["actor","org-a",other]]) {
    scope.user.id = user;
    scope.effectiveOrganization.id = org;
    const isolated = mount(target);
    expect(await screen.findByRole("button", { name: "停用智能体" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "重试同一次操作" })).toBeNull();
    isolated.unmount();
  }
  authorized = false;
  const denied = mount();
  await screen.findByText(/没有配置权限.*保留/);
  expect(screen.queryByRole("button", { name: "重试同一次操作" })).toBeNull();
  denied.unmount();
  authorized = true;
  mount();
  const retry = await screen.findByRole("button", { name: "重试同一次操作" });
  expect(screen.getByText(/停用请求.*版本 2/)).toBeVisible();
  expect(screen.getByRole("button", { name: "停用智能体" })).toBeDisabled();
  expect(writes).toHaveLength(1);
  expect(JSON.parse(localStorage.getItem(localStorage.key(0)!)!)).toEqual({ key: writes[0].key, revision: "2" });
  fireEvent.click(retry);
  await screen.findByText(/操作已保存/);
  expect(writes).toEqual([writes[0], writes[0]]);
  expect(localStorage.length).toBe(0);
});

it("limits unreadable disable storage to that detail action, without locking templates or warning on lists", async () => {
  const get = Storage.prototype.getItem;
  const unavailable = vi.spyOn(Storage.prototype, "getItem").mockImplementation(function(this: Storage, key: string) {
    if (this === localStorage && key.includes('"agent-disable"')) throw new Error("unavailable");
    return get.call(this, key);
  });
  const entry = configuredContent("ENABLED");
  const id = entry.agent.agentId;
  const fetch = vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") throw Error("unexpected write");
    if (url.includes("execution-modes")) return Response.json(modeFixture(id));
    if (url.endsWith("/agents/" + id)) return Response.json(entry);
    return Response.json({ items: url.includes("/market?") ? [entry] : [], nextCursor: "" });
  });
  vi.stubGlobal("fetch", fetch);
  try {
    const detail = render(<AgentPage mode="mine" id={id}/>);
    expect(await screen.findByRole("button", { name: "停用智能体" })).toBeDisabled();
    expect(screen.getByText(/原停用请求无法读取/)).toBeVisible();
    expect(screen.getByRole("button", { name: "新建模板" })).toBeEnabled();
    detail.unmount();
    render(<AgentPage mode="market"/>);
    await screen.findByRole("article", { name: "商品内容与本地化" });
    expect(screen.queryByText(/原停用请求无法读取/)).toBeNull();
    expect(fetch.mock.calls.every(([, init]) => !init?.method || init.method === "GET")).toBe(true);
  } finally { unavailable.mockRestore(); }
});

it("uses the configured content operation's exact disable ID and revision", async () => {
  installDialogMethods();
  const content = {...marketEntries()[1],agent:{...marketEntries()[1].agent,activation:"ENABLED",revision:"4",activationEpoch:"1"}};
  const fetch = vi.fn(async (url:unknown,init?:RequestInit) => {
    if (init?.method === "POST") return Response.json({commandId:"8fc227bb-b572-4138-8e2a-5f1a0be98617",operation:"disable",agentId:"product.content.agent",revision:"5",noop:false,committedAt:"2026-10-17T00:00:00Z"});
    if (String(url).includes("execution-modes")) return Response.json(modeFixture("product.content.agent"));
    if (String(url).endsWith("/agents/product.content.agent")) return Response.json(content);
    return Response.json({items:[],nextCursor:""});
  });
  vi.stubGlobal("fetch",fetch);
  render(<AgentPage mode="mine" id="product.content.agent"/>);
  fireEvent.click(await screen.findByRole("button",{name:"停用智能体"}));
  fireEvent.click(screen.getByRole("button",{name:"确认停用"}));
  await waitFor(() => expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(true));
  const call=fetch.mock.calls.find(([,init])=>init?.method==="POST")!;
  expect(String(call[0])).toMatch(/\/agents\/product\.content\.agent\/disable$/);
  expect(new Headers(call[1]?.headers).get("If-Match")).toBe('"4"');
});
it("presents one content responsibility and uses only the actually available operation", async () => {
  const content = { ...item, name: "商品内容完善与本地化智能体", parameterSchema: "content-config-v1",
    agent: { ...item.agent, agentId: "product.content.agent", activation: "ENABLED", revision: "1", activationEpoch: "1" },
    canConfigure: false, canUse: true,
  };
  const fetch = vi.fn(async (url: unknown, init?: RequestInit) => { void init; return Response.json({ items: String(url).includes("/agents/mine?") ? [item, content] : [], nextCursor: "" }); });
  vi.stubGlobal("fetch", fetch);
  render(<AgentPage mode="mine" />);
  const card = await screen.findByRole("article", {name:"商品内容与本地化"});
  expect(screen.getAllByRole("heading", { name: "商品内容与本地化" })).toHaveLength(1);
  expect(within(card).getByText("部分已启用")).toBeInTheDocument();
  expect(within(card).getByRole("button", {name:"能力配置"})).toHaveAttribute("aria-haspopup","dialog");
  expect(within(card).getByRole("link", {name:"进入使用"})).toHaveAttribute("href","/workbench/data/mine?view=own");
  expect(within(card).queryByRole("button", {name:/停用|启用到当前企业/})).toBeNull();
  expect(fetch.mock.calls.every(call => !call[1]?.method || call[1]?.method === "GET")).toBe(true);
});

it("retains separate title and localization configuration and history routes in the existing detail", async () => {
  const content = {...marketEntries()[1],canConfigure:false,agent:{...marketEntries()[1].agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>{
    if(String(url).includes("execution-modes"))return Response.json(modeFixture("product.content.agent",false));
    if(String(url).includes("/agents/market?"))return Response.json({items:[content,item],nextCursor:""});
    return Response.json(String(url).endsWith("/agents/product.content.agent")?content:{items:[],nextCursor:""});
  }));
  render(<AgentPage mode="mine" id="product.content.agent"/>);
  const navigation = await screen.findByRole("navigation",{name:"商品内容操作配置"});
  expect(within(navigation).getByRole("link",{name:"标题优化配置与历史"})).toHaveAttribute("href","/workbench/agents/mine/product.title.agent");
  expect(within(navigation).getByRole("link",{name:"内容本地化配置与历史"})).toHaveAttribute("href","/workbench/agents/mine/product.content.agent");
  expect(screen.queryByRole("button",{name:"停用智能体"})).toBeNull();
});
it("configures platform materials with SHEIN only and never requests title knowledge",async()=>{
 installCreationLocks();
 vi.stubGlobal("crypto",webcrypto);
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 const materials={...item,name:"平台上架资料智能体",parameterSchema:"listing-materials-config-v1",agent:{...item.agent,agentId:"listing.materials.agent",activation:"ENABLED",revision:"1",activationEpoch:"1"}};
 const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{
  const path=String(url);
  if(init?.method==="POST")return Response.json({commandId:"8fc227bb-b572-4138-8e2a-5f1a0be98617",operation:"create-template",agentId:"listing.materials.agent",templateId:"85cf7a89-4979-411a-a58f-90fd61b7415a",revision:"1",version:"1",noop:false,committedAt:"2026-10-13T00:00:00Z"});
  if(path.includes("/execution-modes/"))return Response.json({subject:{kind:"registered_agent",id:"listing.materials.agent"},definition:{id:"listing.materials.agent",version:"v1.0.0"},mode:"default",revision:"0",policyVersion:"agent-execution-policy-v1",canConfigure:true,updatedAt:"2026-10-13T00:00:00Z",updatedBy:""});
  if(path.includes("/templates?"))return Response.json({items:[],nextCursor:""});
  return Response.json(materials);
 });
 vi.stubGlobal("fetch",fetch);
 render(<AgentPage mode="mine" id="listing.materials.agent"/>);
 fireEvent.click(await screen.findByRole("button",{name:"新建模板"}));
 await screen.findByRole("heading",{name:"保存平台资料模板"});
 expect(screen.queryByLabelText("默认企业知识")).toBeNull();
 expect(screen.queryByRole("option",{name:"TEMU"})).toBeNull();
 expect(screen.getByRole("option",{name:"SHEIN"})).toBeInTheDocument();
 fireEvent.change(screen.getByLabelText("模板名称"),{target:{value:"SHEIN 资料"}});
 fireEvent.click(screen.getByRole("button",{name:"保存模板"}));
 await waitFor(()=>expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(true));
 const call=fetch.mock.calls.find(([,init])=>init?.method==="POST")!;
 expect(JSON.parse(String(call[1]?.body))).toEqual({name:"SHEIN 资料",targetPlatform:"shein"});
 expect(fetch.mock.calls.some(([url])=>String(url).includes("knowledge-bases"))).toBe(false);
});
it("drops a late protected response after switching A to B to A", async () => {
  let resolve!: (r: Response) => void;
  const old = new Promise<Response>((r) => {
    resolve = r;
  });
  const fetch = vi
    .fn()
    .mockReturnValueOnce(old)
    .mockResolvedValue(Response.json({ items: [], nextCursor: "" }));
  vi.stubGlobal("fetch", fetch);
  const view = render(<AgentPage mode="mine" />);
  scope.isSwitching = true;
  view.rerender(<AgentPage mode="mine" />);
  scope.effectiveOrganization = { id: "org-b", name: "企业B" };
  scope.isSwitching = false;
  view.rerender(<AgentPage mode="mine" />);
  scope.isSwitching = true;
  view.rerender(<AgentPage mode="mine" />);
  scope.effectiveOrganization = { id: "org-a", name: "企业A" };
  scope.isSwitching = false;
  view.rerender(<AgentPage mode="mine" />);
  await act(async () =>
    resolve(
      Response.json({
        items: [{ ...item, name: "旧企业受保护内容" }],
        nextCursor: "",
      }),
    ),
  );
  expect(screen.queryByText("旧企业受保护内容")).toBeNull();
});

it("shows the required acquisition permission in configuration when title execution cannot use evidence", async () => {
  const detail = {...item,agent:{...item.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"},canConfigure:false,canUse:false,canReadRuns:true,capabilities:[
    {id:"text.generate",support:"REQUIRED",readiness:"AVAILABLE",reason:"模型已接入",observedAt:"2026-10-08T00:00:00Z"},
    {id:"product.source-evidence",support:"REQUIRED",readiness:"REQUIRES_AUTHORIZATION",reason:"标题执行需要1688采集模块权限",observedAt:"2026-10-08T00:00:00Z"},
    {id:"knowledge.context",support:"OPTIONAL",readiness:"UNAVAILABLE",reason:"未接入",observedAt:"2026-10-08T00:00:00Z"},
    {id:"image.generate",support:"NOT_SUPPORTED",readiness:"UNAVAILABLE",reason:"未提供",observedAt:"2026-10-08T00:00:00Z"},
    {id:"platform.write",support:"NOT_SUPPORTED",readiness:"UNAVAILABLE",reason:"未提供",observedAt:"2026-10-08T00:00:00Z"},
  ]};
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>{
    if(String(url).includes("execution-modes"))return Response.json(modeFixture("product.title.agent",false));
    return Response.json(String(url).endsWith("/agents/product.title.agent")?detail:{items:[],nextCursor:""});
  }));
  render(<AgentPage mode="mine" id="product.title.agent"/>);
  expect(await screen.findByText("标题执行需要1688采集模块权限")).toBeInTheDocument();
  expect(screen.getByRole("heading",{name:"采集证据读取 · 必需"})).toBeInTheDocument();
  expect(screen.queryByRole("link",{name:"选择商品并进入使用 →"})).toBeNull();
});

it("exposes unknown-context run references without inventing an acquisition destination",async()=>{
 const runId="550e8400-e29b-41d4-a716-446655440009";
 const entry={...marketEntries()[1],canReadRuns:true};
 vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json(String(url).includes("execution-mode")?modeFixture("product.content.agent"):String(url).includes("recent-runs")?{items:[{runId,operationId:runId,requestKey:runId,contextKind:"future_source",productKey:"test product",targetPlatform:"product",phase:"stopped",revision:"1",startedAt:"2026-10-18T00:00:00Z"}],nextCursor:""}:entry)));
 render(<AgentPage mode="mine" id="product.content.agent"/>);
 expect(await screen.findByText(runId,{exact:false})).toBeVisible();
 expect(screen.queryByRole("link",{name:"查看任务 →"})).toBeNull();
 expect(screen.getByText(/该上下文暂无详情入口/)).toBeVisible();
});
it("keeps readable history but removes direct task links when the destination is disabled",async()=>{
 const runId="550e8400-e29b-41d4-a716-446655440009";
 const entry={...marketEntries()[1],canReadRuns:true};
 vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json(String(url).includes("execution-mode")?modeFixture("product.content.agent"):String(url).includes("recent-runs")?{items:[{runId,operationId:runId,requestKey:runId,contextKind:"own_product",productKey:"test product",targetPlatform:"product",phase:"stopped",revision:"1",startedAt:"2026-10-18T00:00:00Z"}],nextCursor:""}:entry)));
 const view=render(<AgentPage mode="mine" id="product.content.agent" {...{nativeRunDestinations:{ownProduct:true}}}/>);
 expect(await screen.findByRole("link",{name:"查看任务 →"})).toHaveAttribute("href",expect.stringContaining("/optimize?"));
 view.rerender(<AgentPage mode="mine" id="product.content.agent" {...{nativeRunDestinations:{ownProduct:false}}}/>);
 expect(screen.queryByRole("link",{name:"查看任务 →"})).toBeNull();
 expect(screen.getByText(runId,{exact:false})).toBeVisible();
 expect(screen.getByText(/该上下文暂无详情入口/)).toBeVisible();
});

it("keeps saved comparison independent of catalog entries and scoped to both permissions",async()=>{
  vi.stubGlobal("fetch",vi.fn(async()=>Response.json({items:[],nextCursor:""})));
  const page=render(<AgentPage mode="mine" collectionsAvailable/>);
  const option=()=>screen.queryByRole("button",{name:"比较已保存商品"});
  expect(option()).toBeNull();
  scope.permissions.push("workbench.collection.read");
  page.rerender(<AgentPage mode="mine" collectionsAvailable/>);
  expect(option()).toBeVisible();
  page.rerender(<AgentPage mode="mine"/>);
  expect(option()).toBeNull();
  scope.permissions=scope.permissions.filter(p=>p!=="workbench.agent.use");
  page.rerender(<AgentPage mode="mine" collectionsAvailable/>);
  expect(option()).toBeNull();
});

const savedTemplateId = "85cf7a89-4979-411a-a58f-90fd61b7415a";
function templateSaveFixture() {
  installCreationLocks();
  vi.stubGlobal("crypto",webcrypto);
  installDialogMethods();
  sessionStorage.clear();
  localStorage.clear();
  const state = { auth: "2026-12-20T01:00:00Z" as string | null, revision:"1", status:503, missing:false, hideKnowledge:false, defaultBase:"", refresh:undefined as Promise<void>|undefined };
  const agentId = item.agent.agentId;
  const writes: {key:string|null; match:string|null; body:string}[] = [];
  const lookups: typeof writes = [];
  vi.stubGlobal("fetch",vi.fn(async (url:unknown, init?: RequestInit) => {
    const path=String(url);
    if(path==="/api/zitadel-auth/session")return Response.json({ok:true,identity:{userId:scope.user.id},authenticatedAt:state.auth});
    if(init?.method==="POST" || init?.method==="PUT"){
      const headers=new Headers(init.headers);
      const lookup=path.endsWith("/receipt");
      (lookup ? lookups : writes).push({key:headers.get("Idempotency-Key"),match:headers.get("If-Match"),body:String(init.body)});
      if(state.status!==200)return Response.json({code:state.status===403?"FORBIDDEN":state.status===412?"REVISION_MISMATCH":"OUTCOME_UNKNOWN"},{status:state.status});
      const update=!!headers.get("If-Match");
      const receipt={commandId:"8fc227bb-b572-4138-8e2a-5f1a0be98617",operation:update?"update-template":"create-template",
        agentId,templateId:savedTemplateId,...(update?{beforeRevision:state.revision}:{}),revision:update?"2":"1",version:update?"2":"1",noop:false,committedAt:"2026-12-20T01:30:00Z"};
      return Response.json(lookup ? {requestKey:headers.get("Idempotency-Key"),receipt:state.missing ? null : receipt} : receipt);
    }
    if(state.refresh)await state.refresh;
    if(state.hideKnowledge && path.includes("knowledge-bases?"))return Response.json({items:[],pagination:{page:1,pageSize:100,total:0}});
    if(path.includes("knowledge-bases?"))return Response.json({items:[{id:"c9bf8bf1-802b-473c-a485-ad63b348fd16",name:"保密品牌规范",state:"ACTIVE",version:1,createdAt:state.auth??"2026-12-20T01:00:00Z",updatedAt:"2026-12-20T01:00:00Z",createdBy:"actor",updatedBy:"actor"}],pagination:{page:1,pageSize:100,total:1}});
    if(path.includes("/templates?"))return Response.json({items:[{templateId:savedTemplateId,agentId,name:"现有标题模板",...(state.defaultBase?{defaultKnowledgeBaseId:state.defaultBase}:{}),lifecycle:"ACTIVE",schemaVersion:"title-config-v1",version:state.revision,revision:state.revision,createdAt:"2026-12-20T00:00:00Z",targetPlatform:"shein"}],nextCursor:""});
    if(path.includes("execution-modes"))return Response.json(modeFixture(agentId));
    return Response.json({...item,agent:{...item.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}});
  }));
  const page=()=> <AgentPage mode="mine" id={agentId}/>;
  async function submit(name="保密写作模板", edit=false){
    fireEvent.click(await screen.findByRole("button",{name:edit?"编辑":"新建模板"}));
    const dialog=within(screen.getByRole("dialog"));
    const option=await dialog.findByRole("option",{name:"保密品牌规范"}) as HTMLOptionElement;
    fireEvent.change(dialog.getByLabelText("默认企业知识"),{target:{value:option.value}});
    fireEvent.change(dialog.getByLabelText("模板名称"),{target:{value:name}});
    fireEvent.click(dialog.getByRole("button",{name:"保存模板"}));
    return dialog;
  }
  return {state,writes,lookups,page,submit};
}

it("blocks the first save when the previous default knowledge is hidden and allows an explicit removal",async()=>{
  const {state,writes,page}=templateSaveFixture();
  state.defaultBase="c9bf8bf1-802b-473c-a485-ad63b348fd16";
  state.hideKnowledge=true;
  render(page());
  fireEvent.click(await screen.findByRole("button",{name:"编辑"}));
  const dialog=within(screen.getByRole("dialog"));
  await dialog.findByText(/原知识库当前不可见/);
  const save=dialog.getByRole("button",{name:"保存模板"});
  expect(save).toBeDisabled();
  fireEvent.submit(save.closest("form")!);
  expect(writes).toHaveLength(0);
  fireEvent.change(dialog.getByLabelText("默认企业知识"),{target:{value:""}});
  expect(save).toBeEnabled();
  fireEvent.click(save);
  await dialog.findByRole("button",{name:"核实原保存操作"});
  expect(JSON.parse(writes[0].body).defaultKnowledgeBaseId).toBeNull();
});

it("rechecks an image template receipt after a membership change before allowing retry",async()=>{
  installCreationLocks();
  localStorage.clear();
  const agentId="product.image.agent";
  const entry={...marketEntries().find(e=>e.agent.agentId===agentId)!,canConfigure:true};
  const paths:string[]=[];
  vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
    if(init?.method==="POST"){
      paths.push(url);
      if(url.endsWith("/receipt"))return Response.json({requestKey:new Headers(init.headers).get("Idempotency-Key"),receipt:null});
      return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
    }
    if(url.includes("/templates?"))return Response.json({items:[],nextCursor:""});
    return Response.json(url.includes("execution-mode")?modeFixture(agentId):{...entry,agent:{...entry.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}});
  }));
  const view=render(<AgentPage mode="mine" id={agentId}/>);
  fireEvent.click(await screen.findByRole("button",{name:"新建图片模板"}));
  fireEvent.change(screen.getByLabelText("模板名称"),{target:{value:"图片模板甲"}});
  fireEvent.click(screen.getByRole("button",{name:"保存图片模板"}));
  fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
  await screen.findByRole("button",{name:"确认重试原保存"});
  scope.effectiveMemberId="member-b";
  view.rerender(<AgentPage mode="mine" id={agentId}/>);
  await screen.findByRole("button",{name:"核实原操作"});
  expect(screen.queryByRole("button",{name:"确认重试原保存"})).toBeNull();
  expect(paths).toEqual([paths[0],paths[0]+"/receipt"]);
  localStorage.clear();
});

it.each([false,true])("only reads receipts after closing the template editor, update=%s", async(edit)=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  render(page());
  const dialog=await submit(undefined,edit);
  await dialog.findByRole("button",{name:"核实原保存操作"});
  fireEvent.click(dialog.getByRole("button",{name:"关闭"}));
  expect(screen.queryByLabelText("模板名称")).toBeNull();
  state.status=200;
  state.missing=true;
  fireEvent.click(screen.getByRole("button",{name:"核实原保存操作"}));
  await waitFor(()=>expect(lookups).toEqual([writes[0]]));
  await screen.findByText(/暂未查到原保存回执/);
  expect(screen.queryByRole("button",{name:"确认重试原保存"})).toBeNull();
  expect(writes).toHaveLength(1);
  state.hideKnowledge=true;
  fireEvent.click(screen.getByRole("button",{name:"查看原配置"}));
  const reopened = within(screen.getByRole("dialog"));
  expect(reopened.getByLabelText("模板名称")).toHaveValue("保密写作模板");
  await reopened.findByText(/原知识库当前不可见/);
  expect(reopened.queryByRole("button",{name:"确认重试原保存"})).toBeNull();
  expect(JSON.stringify(edit ? sessionStorage : localStorage)).toContain(writes[0].key);
  state.missing=false;
  fireEvent.click(reopened.getByRole("button",{name:"核实原保存操作"}));
  await screen.findByText(/操作已保存/);
  expect(writes).toHaveLength(1);
  expect(lookups).toEqual([writes[0],writes[0]]);
});

it.each([false,true])("only retries an absent template receipt explicitly with visible matching inputs, update=%s",async(edit)=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  render(page());
  const dialog=await submit(undefined,edit);
  const check=await dialog.findByRole("button",{name:"核实原保存操作"});
  state.status=200;
  state.missing=true;
  fireEvent.click(check);
  const retry=await dialog.findByRole("button",{name:"确认重试原保存"});
  expect(writes).toHaveLength(1);
  expect(lookups).toEqual([writes[0]]);
  expect(dialog.getByLabelText("模板名称")).toHaveValue("保密写作模板");
  expect(dialog.getByLabelText("默认企业知识")).toHaveDisplayValue("保密品牌规范");
  fireEvent.click(retry);
  await screen.findByText(/操作已保存/);
  expect(writes).toEqual([writes[0],writes[0]]);
});

it("does not reissue hidden knowledge after an access denial and a later missing receipt",async()=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  render(page());
  const dialog=await submit();
  const check=await dialog.findByRole("button",{name:"核实原保存操作"});
  state.status=403;
  fireEvent.click(check);
  await dialog.findByText(/当前身份没有操作权限/);
  state.status=200;
  state.missing=true;
  fireEvent.click(dialog.getByRole("button",{name:"核实原保存操作"}));
  await dialog.findByText(/暂未查到原保存回执/);
  expect(dialog.queryByLabelText("默认企业知识")).toBeNull();
  expect(dialog.queryByRole("button",{name:"确认重试原保存"})).toBeNull();
  expect(lookups).toEqual([writes[0],writes[0]]);
  expect(writes).toHaveLength(1);
  expect(JSON.stringify(localStorage)).toContain(writes[0].key);
});

it("verifies a template receipt inside the modal with the exact request after a denied check", async()=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  render(page());
  const dialog=await submit(undefined,true);
  const retry=await dialog.findByRole("button",{name:"核实原保存操作"});
  expect(dialog.getByLabelText("模板名称")).toBeDisabled();
  expect(dialog.getByLabelText("默认企业知识")).toBeDisabled();
  expect(writes[0].match).toBe('"1"');
  expect(writes[0].key).toBeTruthy();
  state.status=403;
  fireEvent.click(retry);
  await dialog.findByText(/当前身份没有操作权限/);
  expect(dialog.queryByText("保密品牌规范")).not.toBeInTheDocument();
  expect(dialog.getByRole("button",{name:"保存模板"})).toBeDisabled();
  state.status=503;
  fireEvent.click(dialog.getByRole("button",{name:"核实原保存操作"}));
  await dialog.findByText(/操作结果尚未确认/);
  expect(dialog.queryByText("保密品牌规范")).not.toBeInTheDocument();
  state.status=200;
  fireEvent.click(dialog.getByRole("button",{name:"核实原保存操作"}));
  await screen.findByText(/操作已保存/);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(writes).toHaveLength(1);
  expect(lookups).toEqual([writes[0],writes[0],writes[0]]);
});

// Model the exact persisted record written by the previous shipping client.
async function seedPriorTemplateCreate(auth: string) {
  const authority=templateAuthority(scope.user.id,scope.effectiveOrganization.id,scope.effectiveMemberId,scope.roles,scope.permissions);
  const login=await pendingPayloadDigest(JSON.stringify([authority,auth]));
  const path=item.agent.agentId+"/templates";
  const payload={name:"保密写作模板",targetPlatform:"shein",defaultKnowledgeBaseId:"c9bf8bf1-802b-473c-a485-ad63b348fd16"};
  const hash=await pendingPayloadDigest(JSON.stringify([login,path,"POST",undefined,payload]));
  const key=crypto.randomUUID();
  const record=JSON.stringify({authority:await pendingPayloadDigest(authority),scope:login,keys:{[hash]:key}});
  sessionStorage.setItem(templateReceiptSlot,record);
  const slot=templateReceiptSlot+":"+await pendingPayloadDigest(JSON.stringify([authority,path,"POST",payload]));
  return {key,record,slot,login};
}

it("looks up a pre-upgrade create by its exact key before allowing an intentional new create",async()=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  const {key}=await seedPriorTemplateCreate(state.auth!);
  state.status=200;
  state.missing=true;
  render(page());
  const dialog=await submit();
  await dialog.findByText(/暂未查到原保存回执/);
  expect(lookups.map(x=>x.key)).toEqual([key]);
  expect(writes).toEqual([]);
  expect(sessionStorage.getItem(templateReceiptSlot)).toContain(key);
  state.missing=false;
  fireEvent.click(dialog.getByRole("button",{name:"核实原保存操作"}));
  await screen.findByText(/操作已保存/);
  expect(lookups.map(x=>x.key)).toEqual([key,key]);
  expect(writes).toEqual([]);
  expect(sessionStorage.getItem(templateReceiptSlot)).toBeNull();
  await submit();
  await waitFor(()=>expect(writes).toHaveLength(1));
  expect(writes[0].key).not.toBe(key);
});

it.each(["unknown-login","different-key"])("preserves unproven pre-upgrade keys without dispatch: %s",async reason=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  const {record,slot,login}=await seedPriorTemplateCreate(state.auth!);
  const replacement=JSON.stringify({[login]:crypto.randomUUID()});
  if(reason==="unknown-login")state.auth=null;
  else localStorage.setItem(slot,replacement);
  render(page());
  await submit();
  await screen.findByText(/暂时无法核对原保存记录/);
  expect(writes).toEqual([]);expect(lookups).toEqual([]);
  expect(sessionStorage.getItem(templateReceiptSlot)).toBe(record);
  expect(localStorage.getItem(slot)).toBe(reason==="different-key"?replacement:null);
});

it("recovers a matching creation from a second tab and permits a new one only after confirmation", async()=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  const first=render(page());
  await submit(" 保密写作模板 ");
  await screen.findByText(/操作结果尚未确认/);
  first.unmount();
  sessionStorage.clear();
  expect(JSON.stringify(localStorage)).not.toMatch(/保密|c9bf8bf1|shein|actor|org-a|member-a|2026-12/);
  state.status=200;
  render(page());
  await submit();
  await screen.findByText(/操作已保存/);
  expect(lookups).toEqual([writes[0]]);
  expect(writes).toHaveLength(1);
  await submit();
  await waitFor(()=>expect(writes).toHaveLength(2));
  expect(writes[1].key).not.toBe(writes[0].key);
  expect(writes[1].body).toBe(writes[0].body);
});

it.each(["login","member"])("isolates another %s without deleting the first pending creation",async change=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  const original=state.auth;
  const first=render(page());
  await submit();
  await screen.findByText(/操作结果尚未确认/);
  first.unmount();
  sessionStorage.clear();
  if(change==="login")state.auth="2026-12-20T03:00:00Z";
  else scope.effectiveMemberId="member-b";
  state.status=200;
  const other=render(page());
  await submit();
  await screen.findByText(/操作已保存/);
  expect(writes).toHaveLength(2);
  expect(writes[1].key).not.toBe(writes[0].key);
  other.unmount();
  state.auth=original;
  scope.effectiveMemberId="member-a";
  sessionStorage.clear();
  render(page());
  await submit();
  await screen.findByText(/操作已保存/);
  expect(lookups).toEqual([writes[0]]);
  expect(writes).toHaveLength(2);
});

it.each(["busy","unavailable","storage"])("blocks a creation before dispatch on %s without queuing",async failure=>{
  const {writes,lookups,page,submit}=templateSaveFixture();
  if(failure==="busy")Object.defineProperty(navigator,"locks",{configurable:true,value:{
    request:vi.fn(async (_slot:string, options:LockOptions, run:(lock:null)=>Promise<void>)=>{
      expect(options.ifAvailable).toBe(true);
      return run(null);
    }),
  }});
  if(failure==="unavailable")Reflect.deleteProperty(navigator,"locks");
  if(failure==="storage"){
    const save=Storage.prototype.setItem;
    vi.spyOn(Storage.prototype,"setItem").mockImplementation(function(this:Storage,key,value){
      if(this===localStorage)throw Error("unavailable");
      save.call(this,key,value);
    });
  }
  try{
    render(page());
    const dialog=await submit();
    await dialog.findByRole("alert");
    expect(writes).toEqual([]);
    expect(lookups).toEqual([]);
    if(failure!=="storage")expect(vi.mocked(fetch).mock.calls.some(([url])=>url==="/api/zitadel-auth/session")).toBe(false);
  }finally{vi.restoreAllMocks()}
});

it("reuses a template key only on manual matching input after refresh without storing template or knowledge data", async()=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  const first=render(page());
  await submit("  保密写作模板 ");
  await screen.findByText(/操作结果尚未确认/);
  first.unmount();
  expect(JSON.stringify(localStorage)).toContain(writes[0].key);
  for(const storage of [sessionStorage,localStorage]){
    expect(JSON.stringify(storage)).not.toMatch(/保密|c9bf8bf1|shein/);
  }
  render(page());
  await screen.findByRole("button",{name:"新建模板"});
  expect(writes).toHaveLength(1);
  state.status=200;
  await submit("另一份模板");
  await screen.findByText(/操作已保存/);
  expect(writes[1].key).not.toBe(writes[0].key);
  await submit();
  await waitFor(()=>expect(lookups).toEqual([writes[0]]));
  expect(writes).toHaveLength(2);
  await waitFor(()=>expect(JSON.stringify(localStorage)).not.toContain(writes[0].key));
});

it("keeps a pending marker when identity cannot yet be verified on refresh", async()=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  const first=render(page());
  await submit();
  await screen.findByText(/操作结果尚未确认/);
  first.unmount();
  const auth=state.auth;
  state.auth=null;
  render(page());
  const dialog=await submit();
  await dialog.findByText(/暂时无法核对原保存记录/);
  expect(writes).toHaveLength(1);
  expect(JSON.stringify(localStorage)).toContain(writes[0].key);
  state.auth=auth;
  state.status=200;
  fireEvent.click(dialog.getByRole("button",{name:"保存模板"}));
  await screen.findByText(/操作已保存/);
  expect(writes).toHaveLength(1);
  expect(lookups).toEqual([writes[0]]);
});

it.each(["version","login"])("never misapplies a pending template after changed %s",async(change)=>{
  const {state,writes,page,submit}=templateSaveFixture();
  const first=render(page());
  await submit(undefined,true);
  await screen.findByText(/操作结果尚未确认/);
  if(change==="version")state.revision="2";
  if(change==="login")state.auth="2026-12-20T02:00:00Z";
  first.unmount();render(page());
  state.status=200;
  await submit(undefined,true);
  await screen.findByText(/操作已保存/);
  expect(writes[1].key).not.toBe(writes[0].key);
});

it.each([false,true])("allows only a receipt read across tabs when the first creation had no login time, restored=%s",async restored=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  const auth=state.auth;
  state.auth=null;
  const first=render(page());
  await submit();
  await screen.findByText(/操作结果尚未确认/);
  first.unmount();
  sessionStorage.clear();
  state.auth=restored?auth:null;
  state.status=200;
  state.missing=true;
  render(page());
  const dialog=await submit();
  await waitFor(()=>expect(writes.length+lookups.length).toBe(2));
  expect(writes).toHaveLength(1);
  expect(lookups).toEqual([writes[0]]);
  await dialog.findByText(/暂未查到原保存回执/);
  expect(dialog.queryByRole("button",{name:"确认重试原保存"})).toBeNull();
  expect(JSON.stringify(localStorage)).not.toMatch(/保密|c9bf8bf1|shein|actor|org-a|member-a|2026-12/);
  state.missing=false;
  fireEvent.click(dialog.getByRole("button",{name:"核实原保存操作"}));
  await screen.findByText(/操作已保存/);
  expect(lookups).toEqual([writes[0],writes[0]]);
  expect(writes).toHaveLength(1);
  expect(localStorage.length).toBe(0);
});

it("preserves a replacement while an old creation receipt is returning",async()=>{
  const {state,writes,page,submit}=templateSaveFixture();
  render(page());
  const dialog=await submit();
  const check=await dialog.findByRole("button",{name:"核实原保存操作"});
  state.status=200;
  let release!:()=>void;
  const held=new Promise<void>(resolve=>{release=resolve});
  const request=vi.mocked(fetch).getMockImplementation()!;
  vi.mocked(fetch).mockImplementation(async(input,init)=>{
    const response=await request(input,init);
    if(String(input).endsWith("/receipt"))await held;
    return response;
  });
  fireEvent.click(check);
  await waitFor(()=>expect(vi.mocked(fetch).mock.calls.some(([path])=>String(path).endsWith("/receipt"))).toBe(true));
  const slot=localStorage.key(0)!;
  const replacement=localStorage.getItem(slot)!.replace(writes[0].key!,crypto.randomUUID());
  localStorage.setItem(slot,replacement);
  release();
  await screen.findByText(/操作已保存/);
  expect(localStorage.getItem(slot)).toBe(replacement);
});

it("warns about reload and keeps an in-page check when the authentication time is unavailable",async()=>{
  const {state,writes,lookups,page,submit}=templateSaveFixture();
  state.auth=null;
  render(page());
  const dialog=await submit();
  await dialog.findByText(/刷新.*无法/);
  expect(JSON.stringify(sessionStorage)).not.toContain(writes[0].key);
  expect(JSON.stringify(localStorage)).toContain(writes[0].key);
  state.status=200;
  fireEvent.click(dialog.getByRole("button",{name:"核实原保存操作"}));
  await screen.findByText(/操作已保存/);
  expect(writes).toHaveLength(1);
  expect(lookups).toEqual([writes[0]]);
});

it("finishes clearing a definitively rejected create before the next page can enter",async()=>{
  const {state,writes,page,submit}=templateSaveFixture();
  state.status=403;
  const released:string[]=[];
  Object.defineProperty(navigator,"locks",{configurable:true,value:{
    async request(name:string, _options:LockOptions, run:(lock:{name:string})=>Promise<void>){
      try {await run({name});} finally {released.push(JSON.stringify(localStorage));}
    },
  }});
  render(page());
  await submit();
  await waitFor(()=>expect(released).toHaveLength(1));
  expect(writes).toHaveLength(1);
  expect(released[0]).not.toContain(writes[0].key);
});

it("unlocks a rejected first template save and does not retain its key",async()=>{
  const {state,writes,page,submit}=templateSaveFixture();
  state.status=412;
  render(page());
  const dialog=await submit(undefined,true);
  await dialog.findByText(/配置已被更新/);
  expect(dialog.queryByRole("button",{name:"核实原保存操作"})).toBeNull();
  expect(dialog.getByRole("button",{name:"保存模板"})).toBeEnabled();
  expect(JSON.stringify(sessionStorage)).not.toContain(writes[0].key);
});

it("releases a stale update when the same-key check definitively rejects the revision",async()=>{
  const {state,writes,page,submit}=templateSaveFixture();
  render(page());
  const dialog=await submit(undefined,true);
  const check=await dialog.findByRole("button",{name:"核实原保存操作"});
  state.status=200;
  state.missing=true;
  fireEvent.click(check);
  const retry=await dialog.findByRole("button",{name:"确认重试原保存"});
  state.revision="2";
  let release!:()=>void;
  state.refresh=new Promise<void>(resolve=>{release=resolve});
  state.status=412;
  fireEvent.click(retry);
  await dialog.findByText(/配置已被更新/);
  expect(writes).toEqual([writes[0],writes[0]]);
  expect(dialog.queryByRole("button",{name:"核实原保存操作"})).toBeNull();
  expect(JSON.stringify(sessionStorage)).not.toContain(writes[0].key);
  fireEvent.click(dialog.getByRole("button",{name:"取消"}));
  expect(screen.queryByRole("button",{name:"新建模板"})).toBeNull();
  release();
  await waitFor(()=>expect(screen.getByRole("button",{name:"新建模板"})).toBeEnabled());
});

it("does not let a denied save submit a hidden knowledge selection",async()=>{
  const {state,writes,page,submit}=templateSaveFixture();
  state.status=403;
  render(page());
  const dialog=await submit();
  await dialog.findByText(/当前身份没有操作权限/);
  expect(dialog.queryByText("保密品牌规范")).not.toBeInTheDocument();
  expect(dialog.getByRole("button",{name:"保存模板"})).toBeDisabled();
  expect(JSON.stringify([sessionStorage,localStorage])).not.toContain(writes[0].key);
});

it("does not revive a cleared key on a late in-page check",async()=>{
  const {state,writes,page,submit}=templateSaveFixture();
  render(page());
  const dialog=await submit();
  const check=await dialog.findByRole("button",{name:"核实原保存操作"});
  localStorage.clear();
  state.status=200;
  fireEvent.click(check);
  await dialog.findByText(/暂时无法核对原保存记录/);
  expect(writes).toHaveLength(1);
  expect(JSON.stringify(localStorage)).not.toContain(writes[0].key);
});

it("navigates from grouped market to only the matching visible operation without activation",async()=>{
 const [title,content]=marketEntries();
 const fetcher=vi.fn(async(url:unknown,init?:RequestInit)=>{
  if(init?.method==="POST")throw new Error("unexpected write");
  const s=String(url);
  if(s.endsWith("/agents/product.content.agent"))return Response.json(content);
  if(s.includes("execution-mode"))return Response.json(modeFixture("product.content.agent"));
  return Response.json({items:s.includes("/agents/market?")?[title,content]:[],nextCursor:""});
 });
 vi.stubGlobal("fetch",fetcher);
 render(<AgentPage mode="market"/>);
 await screen.findByRole("article",{name:"商品内容与本地化"});
 const list=within(screen.getByRole("region",{name:"智能体列表"}));
 const search=(value:string)=>{
  fireEvent.change(list.getByRole("searchbox",{name:"搜索智能体"}),{target:{value}});
  fireEvent.click(list.getByRole("button",{name:"搜索"}));
 };
 for(const query of ["商品标题优化智能体","标题优化"]){
  search(query);
  expect(list.getByRole("link",{name:/商品标题优化智能体.*前往启用/})).toHaveAttribute("href","/workbench/agents/mine/product.title.agent");
  expect(list.queryByRole("link",{name:/商品内容完善/})).toBeNull();
 }
 search(content.name);
 expect(list.getByRole("link",{name:/商品内容完善与本地化智能体.*前往启用/})).toHaveAttribute("href","/workbench/agents/mine/product.content.agent");
 fireEvent.click(list.getByRole("button",{name:"重置"}));
 expect(list.getByRole("link",{name:/商品标题优化智能体/})).toBeVisible();
 expect(list.getByRole("link",{name:/商品内容完善与本地化智能体/})).toBeVisible();
 expect(fetcher.mock.calls.filter(c=>c[1]?.method==="POST")).toHaveLength(0);
});
it("keeps a read-only title match on the visible operation and omits unseen operations",async()=>{
 const [title]=marketEntries();
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({items:[{...title,canConfigure:false}],nextCursor:""})));
 render(<AgentPage mode="market"/>);
 await screen.findByRole("article",{name:"商品内容与本地化"});
 const list=within(screen.getByRole("region",{name:"智能体列表"}));
 const search=(value:string)=>{
  fireEvent.change(list.getByRole("searchbox",{name:"搜索智能体"}),{target:{value}});
  fireEvent.click(list.getByRole("button",{name:"搜索"}));
 };
 search(title.name);
 expect(list.getByRole("link",{name:/商品标题优化智能体.*查看智能体/})).toHaveAttribute("href","/workbench/agents/mine/product.title.agent");
 search("商品内容完善与本地化智能体");
 expect(list.getByRole("heading",{name:"未找到匹配的智能体"})).toBeVisible();
});

it("does not send a title search to its content sibling in the activation picker",async()=>{
  installDialogMethods();
  const [title,content]=marketEntries();
  const enabled={...title,agent:{...title.agent,activation:"ENABLED",revision:"1",activationEpoch:"1"}};
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json({
    items:String(url).includes("/agents/market?")?[enabled,content]:[enabled],nextCursor:""
  })));
  render(<AgentPage mode="mine"/>);
  await screen.findByRole("article",{name:"商品内容与本地化"});
  fireEvent.click(screen.getByRole("button",{name:"启用智能体"}));
  const picker=within(screen.getByRole("dialog",{name:"启用当前企业智能体"}));
  await picker.findByRole("article",{name:"商品内容与本地化"});
  fireEvent.change(picker.getByRole("searchbox"),{target:{value:"标题优化"}});
  fireEvent.click(picker.getByRole("button",{name:"搜索"}));
  expect(picker.getByRole("heading",{name:"未找到匹配的智能体"})).toBeVisible();
  expect(picker.queryByRole("link")).toBeNull();
});
