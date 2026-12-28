import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { BusinessTaskPage } from "./task-page";
import { ConsoleNavigation } from "../console/console-navigation";
import { titleProposalFixture } from "@/test/product-title-review-fixture";
import { ProductTitleReviewError } from "@/lib/api/product-title-review-client";
import { AIWorkbenchError } from "@/lib/api/ai-workbench";

const calls = vi.hoisted(() => ({summary:vi.fn(), native:vi.fn(), tasks: vi.fn(), list: vi.fn(), get: vi.fn(), decide: vi.fn(), apply: vi.fn(), context: {} as Record<string, unknown> }));
vi.mock("@/lib/api/task-center-summary",()=>({fetchTaskCenterSummary:calls.summary}));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => calls.context }));
vi.mock("next/navigation", () => ({ useSearchParams: () => new URLSearchParams(window.location.search) }));
vi.mock("@/lib/api/ai-workbench", async original => ({ ...await original<object>(), requestAIWorkbench: calls.tasks }));
vi.mock("@/lib/api/agent-configuration",async original=>({...await original<object>(),configurationRequest:calls.native}));
vi.mock("@/lib/api/product-title-review-client", async original => ({ ...await original<object>(), fetchProductTitleProposals: calls.list, fetchProductTitleProposal: calls.get, decideProductTitleProposal: calls.decide, applyProductTitleProposal: calls.apply }));
const proposal = titleProposalFixture();
const task = { id: "550e8400-e29b-41d4-a716-446655440001", conversationId: "550e8400-e29b-41d4-a716-446655440002", proposalId: "550e8400-e29b-41d4-a716-446655440003",
  title: "蓝色水杯标题优化", goalSummary: "为商品生成可审核标题", createdAt: "2026-10-18T00:00:00Z", projectionAvailable: true, state: "WAITING_CONFIRMATION",
  canStart: false, canReconcile: false, canResume: false, canReview: false, productDetailsAvailable: true, productKey: "blue-cup", targetPlatform: "shein", reviewId: proposal.proposal_id, reviewState: "pending" };
let client: QueryClient;
const tree = () => <QueryClientProvider client={client}><BusinessTaskPage productReviewAvailable /></QueryClientProvider>;
beforeEach(() => {
  window.history.replaceState(null, "", "/workbench/ai/tasks");
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
 calls.summary.mockReset().mockResolvedValue({status:"partial",counts:null,excluded:0,capturedAt:"2026-11-14T00:00:00Z",reasons:["unavailable"]});
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  calls.context = { user: { id: "owner" }, effectiveOrganization: { id: "200" }, roles: [], permissions: ["listingkit.admin.read", "listingkit.admin.write", "workbench.task.read"], aiWorkbenchAvailable: false };
  calls.tasks.mockReset().mockImplementation(({route}) => Promise.resolve(route === "task-read" ? {task} : {tasks:[task],next:""}));
  calls.list.mockReset().mockResolvedValue({ schema_version: 1, coverage: "product-title-proposals-only", items: [{ proposal_id: proposal.proposal_id, product_key: "blue-cup", base_version: "1", proposal_revision: "1", state: "pending" }], next_cursor: null });
  calls.get.mockReset().mockResolvedValue(proposal); calls.decide.mockReset(); calls.apply.mockReset();
});
afterEach(() => { cleanup(); client.clear(); sessionStorage.clear(); });

it.each(["project", "store"] as const)("keeps scoped task %s on status navigation and Back, including an option outside the first page", async kind=>{
  calls.context.aiWorkbenchAvailable=true;
  const id=task.id, name=kind==="store"?"南岸店":"新品项目", label=kind==="store"?"店铺":"项目";
  const option={scope:{kind,[kind+"Id"]:id},[kind+"Name"]:name,confirmation:"c".repeat(64)};
  const query="scopeKind="+kind+"&"+kind+"Id="+id;
  let restored=false;
  calls.tasks.mockImplementation(async({route,path})=>{
    if(route==="task-scope-options"){
      const exact=path.includes(kind+"Id=");
      return {options:!restored||exact?[option]:[],next:"",incomplete:false};
    }
    if(route==="task-list")return {tasks:[{...task,state:"RUNNING",businessScope:option}],next:""};
    return {enabled:false};
  });
  const view=render(tree());
  await screen.findByText(task.title);
  fireEvent.change(screen.getByLabelText("工作范围筛选"),{target:{value:kind}});
  await screen.findByRole("option",{name});
  fireEvent.change(screen.getByRole("combobox",{name:label}),{target:{value:option.confirmation}});
  const path="/workbench/ai/tasks/running?"+query;
  await waitFor(()=>expect(screen.getByRole("link",{name:"进行中"})).toHaveAttribute("href",path));
  expect(location.search).toBe("?"+query);
  expect(location.href).not.toContain(option.confirmation);
  expect(await screen.findByText(task.title)).toBeVisible();
  restored=true;
  for(const [href,mode] of [[path,"running"],["/workbench/ai/tasks?"+query,"all"]] as const){
    calls.tasks.mockClear();calls.list.mockClear();calls.summary.mockClear();
    window.history.replaceState(null,"",href);
    view.rerender(<QueryClientProvider client={client}><BusinessTaskPage mode={mode} productReviewAvailable/></QueryClientProvider>);
    expect(await screen.findByText(task.title)).toBeVisible();
    expect(screen.getByRole("combobox",{name:label})).toHaveDisplayValue(name);
    expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list").map(([r])=>r.path)).toEqual(["tasks?limit=50&"+query]);
    expect(calls.list).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("任务统计和说明"));
    await waitFor(()=>expect(calls.summary).toHaveBeenCalledTimes(1));
    expect(calls.summary.mock.calls[0][1]).toBe(query);
  }
});

it.each(["scopeKind=store&storeId=denied","scopeKind=project&projectId=no-match",
  "scopeKind=store&storeId=wrong&storeId=other","scopeKind=general&storeId=other","scopeKind=invalid",
])("never widens an unavailable stored task scope %s",async query=>{
  calls.context.aiWorkbenchAvailable=true;
  window.history.replaceState(null,"","/workbench/ai/tasks?"+query);
  calls.tasks.mockImplementation(async({route,path})=>{
    if(route==="task-scope-options"){
      if(path.includes("denied"))throw new Error("revoked");
      return {options:[{scope:{kind:"project",projectId:"another"},projectName:"其他项目",confirmation:"c".repeat(64)}],next:"",incomplete:false};
    }
    return {tasks:[task],next:""};
  });
  render(tree());
  expect(await screen.findByText(/原工作范围.*重新选择/)).toBeVisible();
  fireEvent.click(screen.getByText("任务统计和说明"));
  expect(screen.queryByText(task.title)).toBeNull();
  expect(calls.tasks.mock.calls.some(([r])=>r.route==="task-list")).toBe(false);
  expect(calls.list).not.toHaveBeenCalled();
  expect(calls.summary).not.toHaveBeenCalled();
  fireEvent.change(screen.getByLabelText("工作范围筛选"),{target:{value:"all"}});
  expect(await screen.findByText(task.title)).toBeVisible();
  expect(location.search).toBe("");
});

it("scope navigation hides earlier rows and totals if the current store becomes unavailable", async()=>{
  calls.context.aiWorkbenchAvailable=true;
  const option={scope:{kind:"store",storeId:task.id},storeName:"北岸店",confirmation:"a".repeat(64)};
  window.history.replaceState(null,"","/workbench/ai/tasks?scopeKind=store&storeId="+task.id);
  let revoked=false;
  calls.tasks.mockImplementation(async({route,path})=>{
    if(route==="task-scope-options"){
      if(revoked && path.includes("storeId="))throw new Error("revoked");
      return {options:revoked?[]:[option],next:"",incomplete:false};
    }
    if(route==="task-list")return {tasks:[{...task,businessScope:option}],next:""};
    return {enabled:false};
  });
  calls.summary.mockResolvedValue({status:"complete",counts:{WAITING_CONFIRMATION:321,RUNNING:0,COMPLETED:0,ERROR:0,PAUSED:0},excluded:0});
  render(tree());
  await screen.findByText(task.title);
  fireEvent.click(screen.getByText("任务统计和说明"));
  expect(await screen.findByText("321")).toBeVisible();
  revoked=true;
  fireEvent.click(screen.getByRole("button",{name:"刷新状态"}));
  expect(await screen.findByText(/原工作范围.*重新选择/)).toBeVisible();
  expect(screen.queryByText(task.title)).toBeNull();
  expect(screen.queryByText("321")).toBeNull();
  expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list")).toHaveLength(1);
  expect(calls.summary).toHaveBeenCalledTimes(1);
});

it("reads full statistics only while expanded, tracks refresh and never retains the previous scope's total",async()=>{
 calls.context.aiWorkbenchAvailable=true;
 calls.summary.mockResolvedValueOnce({status:"complete",counts:{WAITING_CONFIRMATION:437,RUNNING:12,COMPLETED:84,ERROR:3,PAUSED:9},excluded:0});
 render(tree());
 await screen.findByText(task.title);
 expect(calls.summary).not.toHaveBeenCalled();
 const toggle=screen.getByText("任务统计和说明");
 fireEvent.click(toggle);
 expect(await screen.findByText("437")).toBeVisible();
 expect(calls.summary).toHaveBeenCalledTimes(1);
 fireEvent.click(toggle);
 await waitFor(()=>expect(screen.queryByText("437")).toBeNull());
 fireEvent.change(screen.getByLabelText("工作范围筛选"),{target:{value:"general"}});
 fireEvent.click(screen.getByRole("button",{name:"刷新状态"}));
 await waitFor(()=>expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list").length).toBeGreaterThan(1));
 expect(calls.summary).toHaveBeenCalledTimes(1);
 fireEvent.click(toggle);
 expect(await screen.findByText(/当前无法给出完整统计/)).toBeVisible();
 expect(screen.queryByText("437")).toBeNull();
 expect(calls.summary).toHaveBeenCalledTimes(2);
 expect(calls.summary.mock.calls.at(-1)?.[1]).toBe("scopeKind=general");
 fireEvent.click(screen.getByRole("button",{name:"刷新状态"}));
 await waitFor(()=>expect(calls.summary).toHaveBeenCalledTimes(3));
 fireEvent.change(screen.getByLabelText("工作范围筛选"),{target:{value:"store"}});
 expect(calls.summary).toHaveBeenCalledTimes(3);
});

it("only offers proposal pages when they can match the selected task status",async()=>{
 calls.context.aiWorkbenchAvailable=true;
 const cursor="550e8400-e29b-41d4-a716-446655440088";
 calls.list.mockImplementation(({cursor:next})=>Promise.resolve({items:[],next_cursor:next?null:cursor}));
 render(tree());await screen.findByText(task.title);
 const next=await screen.findByRole("button",{name:"下一页提案"});
 await waitFor(()=>expect(next).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"已暂停"}));
 expect(screen.queryByRole("button",{name:"下一页提案"})).toBeNull();
 expect(screen.queryByText(/还可继续查找.*提案/)).toBeNull();
 expect(await screen.findByText("当前筛选无任务")).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"已暂停"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"下一页提案"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"下一页提案"}));
 expect(await screen.findByText("提案第 2 页")).toBeVisible();
 expect(calls.list.mock.calls.at(-1)?.[0].cursor).toBe(cursor);
});
it("identifies unsearched task and review pages and reads each cursor only on request",async()=>{
 calls.context.aiWorkbenchAvailable=true;
 const cursor="550e8400-e29b-41d4-a716-446655440088";
 calls.tasks.mockImplementation(({route,path})=>Promise.resolve(route==="task-list"?
  path.includes("after=")?{tasks:[{...task,id:cursor,reviewId:undefined,title:"待查旧任务"}],next:""}:{tasks:[task],next:cursor}:{}));
 calls.list.mockImplementation(({cursor:next})=>Promise.resolve({items:next?[{proposal_id:cursor,product_key:"待查提案商品",base_version:"1",proposal_revision:"2",state:"pending"}]:[],next_cursor:next?null:cursor}));
 render(tree());await screen.findByText(task.title);
 const search=screen.getByRole("searchbox",{name:"搜索已加载记录"});
 expect(search).toHaveAttribute("placeholder",expect.stringContaining("已加载"));
 fireEvent.change(search,{target:{value:"待查"}});
 expect(await screen.findByText(/还可继续查找.*更早任务.*下一页提案/)).toBeVisible();
 expect(screen.queryByText("当前筛选无任务")).toBeNull();
 const pager=within(screen.getByRole("region",{name:"继续查找记录"}));
 expect(calls.list).toHaveBeenCalledTimes(1);
 fireEvent.click(pager.getByRole("button",{name:"下一页提案"}));
 expect(await screen.findByText(/待查提案商品/)).toBeVisible();
 expect(calls.list.mock.calls.at(-1)?.[0].cursor).toBe(cursor);
 expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list")).toHaveLength(1);
 fireEvent.click(pager.getByRole("button",{name:"加载更早任务"}));
 expect(await screen.findByText("待查旧任务")).toBeVisible();
 expect(screen.getByText(/待查提案商品/)).toBeVisible();
 fireEvent.click(pager.getByRole("button",{name:"上一页提案"}));
 await waitFor(()=>expect(screen.queryByText(/待查提案商品/)).toBeNull());
 expect(calls.summary).not.toHaveBeenCalled();
});
it("cancels a still pending cross-source summary when the panel closes",async()=>{
 calls.context.aiWorkbenchAvailable=true;
 calls.summary.mockImplementation(()=>new Promise(()=>{}));
 render(tree());await screen.findByText(task.title);
 const toggle=screen.getByText("任务统计和说明");
 fireEvent.click(toggle);
 await waitFor(()=>expect(calls.summary).toHaveBeenCalledOnce());
 const signal=calls.summary.mock.calls[0][2] as AbortSignal;
 expect(signal.aborted).toBe(false);
 fireEvent.click(toggle);
 await waitFor(()=>expect(signal.aborted).toBe(true));
});

it("keeps the statistics panel visibly open when returning from schedules, and stops loading when closed",async()=>{
 calls.context.aiWorkbenchAvailable=true;
 calls.tasks.mockImplementation(({route})=>Promise.resolve(route==="schedule-availability"?{enabled:true,ready:true}:
  route==="task-list"?{tasks:[task],next:""}:{plans:[],next:""}));
 render(tree());
 const schedules=await screen.findByRole("button",{name:"定时任务"});
 fireEvent.click(screen.getByText("任务统计和说明"));
 await waitFor(()=>expect(calls.summary).toHaveBeenCalledOnce());
 fireEvent.click(schedules);
 fireEvent.click(await screen.findByRole("button",{name:"返回任务中心"}));
 const toggle=await screen.findByText("任务统计和说明");
 await waitFor(()=>expect(calls.summary).toHaveBeenCalledTimes(2));
 expect(toggle.closest("details")).toHaveAttribute("open");
 fireEvent.click(toggle);
 await waitFor(()=>expect(screen.queryByLabelText("当前范围任务统计")).toBeNull());
 fireEvent.click(screen.getByRole("button",{name:"刷新状态"}));
 await waitFor(()=>expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list").length).toBeGreaterThan(1));
 expect(calls.summary).toHaveBeenCalledTimes(2);
});

it("uses server totals independent of loaded rows and search",async()=>{
 calls.context.aiWorkbenchAvailable=true;
 calls.summary.mockResolvedValue({status:"complete",counts:{WAITING_CONFIRMATION:37,RUNNING:12,COMPLETED:84,ERROR:3,PAUSED:9},excluded:2,capturedAt:"2026-11-14T00:00:00Z",reasons:[]});
 render(tree());fireEvent.click(screen.getByText("任务统计和说明"));await screen.findByText("37");
 expect(screen.getByText("84")).toBeVisible();expect(screen.queryByRole("heading",{name:"当前企业"})).not.toBeInTheDocument();
 fireEvent.change(screen.getByRole("searchbox",{name:"搜索已加载记录"}),{target:{value:"no match"}});
 expect(screen.getByText("37")).toBeVisible();expect(calls.summary).toHaveBeenCalledTimes(1);
 expect(await screen.findByText(/另有 2 条/)).toBeVisible();
});
it("does not fetch tasks on a review-only page without task read permission",async()=>{
  calls.context.permissions=["local_agent.write"];
  calls.context.imageDeliveryTasksAvailable=true;
  render(tree());
  await screen.findByRole("button",{name:/调整标准商品标题.*blue-cup/});
  expect(calls.tasks).not.toHaveBeenCalled();
});
it("invalidates the active list and summary when the image task source is disabled",async()=>{
  calls.context.aiWorkbenchAvailable=true;
  calls.context.imageDeliveryTasksAvailable=true;
  calls.summary.mockResolvedValue({status:"complete",counts:{WAITING_CONFIRMATION:37,RUNNING:0,COMPLETED:0,ERROR:0,PAUSED:0},excluded:0,capturedAt:"2026-11-14T00:00:00Z",reasons:[]});
  const view=render(tree());
  fireEvent.click(screen.getByText("任务统计和说明"));
  await screen.findByText("37");
  calls.context.imageDeliveryTasksAvailable=false;
  calls.tasks.mockResolvedValue({tasks:[],next:""});
  calls.summary.mockResolvedValue({status:"partial",counts:null,excluded:0,capturedAt:"2026-11-14T00:00:00Z",reasons:["changed"]});
  view.rerender(tree());
  expect(screen.queryByText("37")).toBeNull();
  await waitFor(()=>expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list")).toHaveLength(2));
});
it("opens the picture task list without enabling Chat or schedules", async () => {
  calls.context.imageDeliveryTasksAvailable = true;
  calls.context.aiWorkbenchPlanningReadiness="AVAILABLE";
  calls.context.effectiveOrganization={id:"200",capabilities:{"workbench.chat.use":true}};
  calls.tasks.mockImplementation(({ route }) => Promise.resolve(route === "task-list" ?
    { tasks: [{ ...task, kind: "product.image.delivery", title: "准备商品图片", reviewId: undefined }], next: "" } : {}));
  render(tree());
  expect(await screen.findByRole("button", { name: /准备商品图片/ })).toBeVisible();
  expect(calls.tasks.mock.calls.every(([request]) => request.route === "task-list" && request.method === "GET")).toBe(true);
  expect(screen.queryByRole("link", { name: /新建任务/ })).not.toBeInTheDocument();
  expect(screen.queryByLabelText("工作范围筛选")).not.toBeInTheDocument();
  expect(screen.queryByText(/通过硕米 Chat 发起任务/)).toBeNull();
});

it("keeps paused tasks out of the error filter",async()=>{
 calls.context.aiWorkbenchAvailable=true;calls.tasks.mockImplementation(({route})=>Promise.resolve(route==="task-list"?{tasks:[{...task,id:"550e8400-e29b-41d4-a716-446655440011",title:"Paused task",state:"PAUSED"},{...task,title:"Failed task",state:"ERROR"}],next:""}:{}));
 render(<QueryClientProvider client={client}><BusinessTaskPage mode="errors"/></QueryClientProvider>);
 expect(await screen.findByRole("button",{name:/Failed task/})).toBeVisible();expect(screen.queryByRole("button",{name:/Paused task/})).not.toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"已暂停"}));expect(await screen.findByRole("button",{name:/Paused task/})).toBeVisible();
});
it("continues past a first page without paused tasks",async()=>{
 calls.context.aiWorkbenchAvailable=true;
 calls.tasks.mockImplementation(({route,path})=>Promise.resolve(route==="task-list"?(path.includes("after=")?{tasks:[{...task,title:"Later paused task",state:"PAUSED"}],next:""}:{tasks:[{...task,id:"550e8400-e29b-41d4-a716-446655440011",title:"Running task",state:"RUNNING"}],next:"550e8400-e29b-41d4-a716-446655440012"}):{}));
 render(tree());await screen.findByRole("button",{name:/Running task/});fireEvent.click(screen.getByRole("button",{name:"已暂停"}));
 expect(await screen.findByRole("button",{name:/Later paused task/})).toBeVisible();
 fireEvent.click(screen.getByRole("link",{name:"全部"}));expect(await screen.findByRole("button",{name:/Running task/})).toBeVisible();
});
it("reads Review directly in Task Center when Chat is unmounted", async () => {
  render(tree());
  const row = await screen.findByRole("button", {name:/调整标准商品标题.*blue-cup/});
  expect(screen.queryByRole("link",{name:"打开标题审核"})).not.toBeInTheDocument();
  expect(calls.tasks).not.toHaveBeenCalled();
  fireEvent.click(row);
  expect(await screen.findByText("Original title")).toBeVisible();
  expect(screen.getByRole("dialog",{name:"任务详情"})).toBeVisible();
  expect(calls.decide).not.toHaveBeenCalled(); expect(calls.apply).not.toHaveBeenCalled();
});
it("keeps the full requirement and execution records readable without dispatching an action",async()=>{
 calls.context.aiWorkbenchAvailable=true;
 calls.tasks.mockImplementation(({route})=>Promise.resolve(route==="task-read"?{task:{...task,providerId:"openai",modelId:"test-model"}}:{tasks:[task],next:""}));
 render(tree());
 const row=await screen.findByRole("button",{name:/蓝色水杯标题优化/});
 fireEvent.click(row);
 const model=await screen.findByText("openai / test-model");
 const requirement=within(screen.getByRole("dialog",{name:"任务详情"})).getByText(task.goalSummary);
 expect(requirement).not.toBeVisible();expect(model).not.toBeVisible();
 fireEvent.click(screen.getByText("查看完整需求"));expect(requirement).toBeVisible();
 fireEvent.click(screen.getByText("更多信息"));expect(model).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"返回列表"}));expect(row).toHaveFocus();
 expect(calls.tasks.mock.calls.every(([request])=>request.method==="GET")).toBe(true);
 expect(calls.decide).not.toHaveBeenCalled();expect(calls.apply).not.toHaveBeenCalled();
});
it("keeps linked Review once and opens its existing controls inside the selected task", async () => {
  calls.context.aiWorkbenchAvailable = true;
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  expect(await screen.findByText("Original title")).toBeVisible();
  expect(screen.queryByRole("button",{name:/调整标准商品标题.*blue-cup/})).not.toBeInTheDocument();
  expect(within(screen.getByRole("dialog",{name:"任务详情"})).getByRole("button",{name:"接受提案"})).toBeVisible();
});
it("names the next action from the actual linked Review and preserves the selected task through refresh", async () => {
  calls.context.aiWorkbenchAvailable = true;
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化.*审核结果/}));
  expect(await screen.findByText("Original title")).toBeVisible();
  const detail = within(screen.getByRole("dialog",{name:"任务详情"}));
  expect(detail.getByRole("heading",{name:"当前进展"})).toBeVisible();
  expect(detail.getByRole("heading",{name:"执行步骤"})).toBeVisible();
  expect(detail.getByText("审核商品建议 · 待审核")).toBeVisible();
  expect(detail.getByRole("heading",{name:"商品建议"})).toBeVisible();
  expect(detail.getByRole("link",{name:"查看原对话"})).toHaveAttribute("href",`/workbench/ai/chat/${task.conversationId}`);
  fireEvent.click(detail.getByRole("button",{name:"刷新详情"}));
  expect(await detail.findByText("Original title")).toBeVisible();
  expect(calls.get).toHaveBeenCalledWith(expect.objectContaining({proposalId:proposal.proposal_id}));
  expect(calls.tasks.mock.calls.every(([request])=>request.method==="GET")).toBe(true);
  expect(calls.decide).not.toHaveBeenCalled(); expect(calls.apply).not.toHaveBeenCalled();
});
it("uses the exact source message and cursor only on the task detail link", async () => {
  calls.context.aiWorkbenchAvailable = true;
  const messageId = "550e8400-e29b-41d4-a716-446655440004";
  calls.tasks.mockImplementation(({route}) => Promise.resolve(route === "task-read"
    ? {task:{...task,chatOrigin:{messageId,before:27}}} : {tasks:[task],next:""}));
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化.*审核结果/}));
  const original = await screen.findByRole("link",{name:"查看原消息"});
  expect(original).toHaveAttribute("href",`/workbench/ai/chat/${task.conversationId}?sourceMessage=${messageId}&beforeSource=27`);
  expect(screen.queryByRole("link",{name:"查看原对话"})).toBeNull();
});
it("keeps another task visible and shows no action for a protected history record", async () => {
  calls.context.aiWorkbenchAvailable = true;
  const hidden = {...task,id:"550e8400-e29b-41d4-a716-446655440009",title:"相关商品当前不可访问",
    kind:"product.content.localize",goalSummary:"",conversationId:"",proposalId:"",reviewId:undefined,reviewState:undefined,
    state:undefined,historyUnavailable:true,projectionAvailable:false,productDetailsAvailable:false,productKey:undefined};
  calls.tasks.mockImplementation(({route})=>Promise.resolve(route==="task-read"?{task:hidden}:{tasks:[task,hidden],next:""}));
  render(tree());
  const entry=await screen.findByRole("button",{name:/相关商品当前不可访问.*查看详情/});
  expect(screen.getByRole("button",{name:/蓝色水杯标题优化.*审核结果/})).toBeVisible();
  fireEvent.click(entry);
  const detail=within(screen.getByRole("dialog",{name:"任务详情"}));
  expect(await detail.findByRole("heading",{name:"相关商品当前不可访问"})).toBeVisible();
  expect(detail.queryByRole("link",{name:/查看原(对话|消息)/})).toBeNull();
  expect(detail.queryByRole("button",{name:/接受|继续|启动/})).toBeNull();
});
it("does not advertise approval for a completed or unprojectable task or a read-only reviewer", async () => {
  calls.context.aiWorkbenchAvailable = true;
  calls.context.permissions = ["listingkit.admin.read", "workbench.task.read"];
  const done={...task,id:"done",title:"已经应用",state:"COMPLETED",reviewState:"applied"};
  const hidden={...task,id:"hidden",title:"不可投影",projectionAvailable:false};
  calls.tasks.mockResolvedValue({tasks:[task,done,hidden],next:""});
  render(tree());
  expect(await screen.findByRole("button",{name:/蓝色水杯标题优化.*查看建议/})).toBeVisible();
  expect(screen.getByRole("button",{name:/已经应用.*查看成果/})).toBeVisible();
  expect(screen.getByRole("button",{name:/不可投影.*查看详情/})).toBeVisible();
  expect(screen.queryByRole("button",{name:/审核结果/})).not.toBeInTheDocument();
});
it("keeps selection locked after an uncertain Review write", async () => {
  calls.decide.mockRejectedValue(new ProductTitleReviewError(502,"RESULT_UNVERIFIED",{code:"RESULT_UNVERIFIED",message:"",requestId:"",fieldErrors:[]},"unknown"));
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/调整标准商品标题.*blue-cup/}));
  fireEvent.click(await screen.findByRole("button",{name:"接受提案"}));
  await screen.findByText("结果待核实");
  expect(screen.getByRole("searchbox",{name:"搜索已加载记录"})).toBeDisabled();
  expect(screen.getByRole("button",{name:"刷新状态"})).toBeDisabled();
  expect(screen.getByRole("button",{name:/调整标准商品标题.*blue-cup/})).toBeDisabled();
  expect(calls.decide).toHaveBeenCalledOnce(); expect(calls.apply).not.toHaveBeenCalled();
});
it("keeps native rows and source pagination locked while a Review result is unknown",async()=>{
 calls.context.permissions=["workbench.agent.read","workbench.agent.use","listingkit.admin.read","listingkit.admin.write"];
 calls.native.mockImplementation(async(_scope,path:string)=>path.startsWith("market")?{items:[{agent:{agentId:"product.content.agent"},name:"商品内容",parameterSchema:"content-config-v1",canReadRuns:true}],nextCursor:""}:{items:[{runId:task.id,operationId:task.id,requestKey:task.id,contextKind:"own_product",productKey:"自有杯子",targetPlatform:"product",phase:"running",startedAt:"2026-10-18T00:00:00Z"}],nextCursor:task.id});
 calls.decide.mockRejectedValue(new ProductTitleReviewError(502,"RESULT_UNVERIFIED",{code:"RESULT_UNVERIFIED",message:"",requestId:"",fieldErrors:[]},"unknown"));
 render(<QueryClientProvider client={client}><BusinessTaskPage productReviewAvailable nativeRunsAvailable/></QueryClientProvider>);
 const native=await screen.findByRole("button",{name:/商品内容.*自有杯子/});
 fireEvent.click(await screen.findByRole("button",{name:/调整标准商品标题.*blue-cup/}));
 fireEvent.click(await screen.findByRole("button",{name:"接受提案"}));await screen.findByText("结果待核实");
 expect(native).toBeDisabled();expect(screen.getByRole("button",{name:"加载更多商品内容"})).toBeDisabled();
 expect(screen.getByRole("link",{name:"进行中"})).toHaveAttribute("aria-disabled","true");
 expect(calls.decide).toHaveBeenCalledOnce();
});
it("clears the selected authorized result when enterprise changes", async () => {
  const view = render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/调整标准商品标题.*blue-cup/}));
  await screen.findByText("Original title");
  calls.context.effectiveOrganization = {id:"other"};
  calls.list.mockImplementation(() => new Promise(()=>{}));
  view.rerender(tree());
  expect(screen.queryByText("Original title")).not.toBeInTheDocument();
  expect(calls.apply).not.toHaveBeenCalled();
});
it("filters only loaded rows without dispatching an execution", async () => {
  render(tree());
  await screen.findByRole("button",{name:/调整标准商品标题.*blue-cup/});
  fireEvent.change(screen.getByRole("searchbox",{name:"搜索已加载记录"}),{target:{value:"没有匹配商品"}});
  expect(screen.queryByRole("button",{name:/调整标准商品标题.*blue-cup/})).not.toBeInTheDocument();
  expect(calls.decide).not.toHaveBeenCalled(); expect(calls.tasks).not.toHaveBeenCalled();
});
it("puts direct proposal navigation under Task Center pending instead of a parallel module", () => {
  render(<ConsoleNavigation pathname="/workbench/ai/tasks/pending/other" ariaLabel="主导航" productReviewAvailable permissions={["local_agent.write"]} />);
  expect(screen.queryByRole("link",{name:"标题审核"})).not.toBeInTheDocument();
  expect(screen.getByRole("link",{name:"任务中心"})).toHaveAttribute("aria-current","page");
  expect(screen.queryByRole("link",{name:"待确认"})).not.toBeInTheDocument();
});

it("can find a linked suggestion by its review title after its task is filtered out", async () => {
  calls.context.aiWorkbenchAvailable = true;
  render(tree());
  await screen.findByRole("button",{name:/蓝色水杯标题优化/});
  fireEvent.change(screen.getByRole("searchbox",{name:"搜索已加载记录"}),{target:{value:"调整标准商品标题"}});
  expect(await screen.findByRole("button",{name:/调整标准商品标题.*blue-cup/})).toBeVisible();
});
it("keeps loaded but unprojectable task counts unknown", async () => {
  calls.context.aiWorkbenchAvailable = true;
  calls.tasks.mockResolvedValue({tasks:[{...task,projectionAvailable:false,state:undefined}],next:""});
  calls.list.mockResolvedValue({items:[],next_cursor:null});
  render(tree());
  await screen.findByRole("button",{name:/蓝色水杯标题优化/});
  fireEvent.click(screen.getByText("任务统计和说明"));
  expect(await screen.findAllByText("暂不可用")).toHaveLength(5);
});

it("restores keyboard focus to the selected row when closing detail", async () => {
  render(tree());
  const row = await screen.findByRole("button",{name:/调整标准商品标题.*blue-cup/});
  fireEvent.click(row);
  expect(screen.getByRole("heading",{name:"任务详情"})).toHaveFocus();
  fireEvent.click(screen.getByRole("button",{name:"返回列表"}));
  expect(row).toHaveFocus();
});
it.each(["failed", "redacted"])("retains an uncertain Review session when its linked task read is %s", async outcome => {
  calls.context.aiWorkbenchAvailable = true;
  calls.decide.mockRejectedValue(new ProductTitleReviewError(502,"RESULT_UNVERIFIED",{code:"RESULT_UNVERIFIED",message:"",requestId:"",fieldErrors:[]},"unknown"));
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  fireEvent.click(await screen.findByRole("button",{name:"接受提案"}));
  await screen.findByText("结果待核实");
  calls.tasks.mockImplementation(({route})=>route==="task-read" ? outcome === "failed" ? Promise.reject(new Error("offline")) : Promise.resolve({task:{...task,projectionAvailable:false,reviewId:undefined}}) : Promise.resolve({tasks:[task],next:""}));
  await act(async()=>{await client.invalidateQueries({queryKey:["ai-task"]});});
  if(outcome === "failed") expect(await screen.findByText("任务不可用")).toBeVisible();
  else expect(await screen.findByText("暂时无法获取当前状态")).toBeVisible();
  expect(screen.getByText("结果待核实")).toBeVisible();
  expect(screen.getByRole("button",{name:"刷新状态"})).toBeDisabled();
  expect(calls.decide).toHaveBeenCalledOnce();
});

it.each([
  ["start", "启动原任务", {canStart:true}],
  ["start", "核实超期执行结果", {canReconcile:true}],
  ["resume", "继续原任务", {canResume:true,agentRevision:"2"}],
  ["review", "提交建议供人工审核", {canReview:true}],
] as const)("locks browsing throughout %s (%s), including an unknown result", async (action, label, flags) => {
  calls.context.aiWorkbenchAvailable = true;
  const item = {...task,reviewId:undefined,...flags};
  let reject!: (error: Error) => void;
  calls.tasks.mockImplementation(({route}) => route === `task-${action}` ? new Promise((_, rejectWrite) => {reject = rejectWrite;}) : Promise.resolve(route === "task-read" ? {task:item} : {tasks:[item],next:"more"}));
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  const command = await screen.findByRole("button",{name:label});
  if(action === "resume") fireEvent.change(screen.getByRole("textbox",{name:"继续执行的反馈"}),{target:{value:"保持原商品事实"}});
  fireEvent.click(command);
  await waitFor(()=>expect(calls.tasks).toHaveBeenCalledWith(expect.objectContaining({route:`task-${action}`})));
  const expectLocked = () => {
    expect(screen.getByRole("searchbox",{name:"搜索已加载记录"})).toBeDisabled();
    expect(screen.getByRole("button",{name:/蓝色水杯标题优化/})).toBeDisabled();
    expect(screen.getByRole("button",{name:"返回列表"})).toBeDisabled();
    expect(fireEvent(screen.getByRole("dialog",{name:"任务详情"}),new Event("cancel",{cancelable:true}))).toBe(false);
    expect(screen.getByRole("dialog",{name:"任务详情"})).toBeVisible();
    expect(screen.getByRole("button",{name:"刷新状态"})).toBeDisabled();
    expect(screen.getByRole("button",{name:"加载更早任务"})).toBeDisabled();
    expect(screen.getByRole("link",{name:"进行中"})).toHaveAttribute("aria-disabled","true");
  };
  expectLocked();
  await act(async()=>reject(new AIWorkbenchError("TASK_OUTCOME_UNKNOWN")));
  await screen.findByText("操作结果待核实");
  expectLocked();
  expect(command).toBeDisabled();
  expect(screen.getByRole("button",{name:"核实原操作结果"})).toBeEnabled();
});

it("replays the original Resume key and frozen inputs after the task revision advances", async () => {
  calls.context.aiWorkbenchAvailable = true;
  let item = {...task,reviewId:undefined,canResume:true,agentRevision:"2"};
  let writes = 0;
  calls.tasks.mockImplementation(({route}) => route === "task-resume" ? ++writes === 1 ? Promise.reject(new AIWorkbenchError("OUTCOME_UNKNOWN")) : Promise.resolve({task:item,replay:true}) : Promise.resolve(route === "task-read" ? {task:item} : {tasks:[item],next:""}));
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  await screen.findByRole("button",{name:"继续原任务"});
  fireEvent.change(screen.getByRole("textbox",{name:"继续执行的反馈"}),{target:{value:"保持原商品事实"}});
  fireEvent.click(screen.getByRole("button",{name:"继续原任务"}));
  await screen.findByText("操作结果待核实");
  item = {...item,agentRevision:"3",canResume:false};
  await act(async()=>{await client.invalidateQueries({queryKey:["ai-task"]});});
  fireEvent.click(screen.getByRole("button",{name:"核实原操作结果"}));
  await waitFor(()=>expect(screen.getByRole("button",{name:"刷新状态"})).toBeEnabled());
  const sent = calls.tasks.mock.calls.map(([input])=>input).filter(input=>input.route === "task-resume");
  expect(sent).toHaveLength(2);
  expect(sent[1].key).toBe(sent[0].key);
  expect(sent[1].body).toEqual({revision:"2",feedback:"保持原商品事实"});
});

it("recovers a saved Resume intent after reload with a newer task revision", async () => {
  calls.context.aiWorkbenchAvailable = true;
  let item = {...task,reviewId:undefined,canResume:true,agentRevision:"2"};
  const sent: {key:string;body:unknown}[] = [];
  calls.tasks.mockImplementation(({route,key,body}) => {
    if(route === "task-resume") {sent.push({key,body});return sent.length === 1 ? Promise.reject(new AIWorkbenchError("OUTCOME_UNKNOWN")) : Promise.resolve({task:item,replay:true});}
    return Promise.resolve(route === "task-read" ? {task:item} : {tasks:[item],next:""});
  });
  const first = render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  await screen.findByRole("button",{name:"继续原任务"});
  fireEvent.change(screen.getByRole("textbox",{name:"继续执行的反馈"}),{target:{value:"原反馈"}});
  fireEvent.click(screen.getByRole("button",{name:"继续原任务"}));
  await screen.findByText("操作结果待核实"); first.unmount();
  item = {...item,agentRevision:"3"};
  client.clear(); render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  fireEvent.click(await screen.findByRole("button",{name:"继续原任务"}));
  expect(sent).toHaveLength(1);
  fireEvent.click(await screen.findByRole("button",{name:"核实原操作结果"}));
  await waitFor(()=>expect(sent).toHaveLength(2));
  expect(sent[1]).toEqual(sent[0]);
});

it.each(["start", "resume", "review"] as const)("restores %s verification only after reading the task again, even if new actions are unavailable", async action => {
  calls.context.aiWorkbenchAvailable = true;
  const key = "550e8400-e29b-41d4-a716-446655440099";
  const original = {key,revision:action === "resume" ? "2" : "",feedback:action === "resume" ? "原反馈" : ""};
  sessionStorage.setItem(`ai-workbench-task-action:owner:200:${task.id}:${action}`,JSON.stringify(original));
  let unreadable = false;
  const lookup = action === "review" ? "task-review-receipt" : `task-${action}`;
  calls.tasks.mockImplementation(({route}) => route === lookup ? Promise.resolve({task,replay:true}) : route === "task-read" && unreadable ? Promise.reject(new Error("offline")) : Promise.resolve(route === "task-read" ? {task:{...task,reviewId:undefined}} : {tasks:[{...task,reviewId:undefined}],next:""}));
  const first = render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  expect(await screen.findByRole("button",{name:"核实原操作结果"})).toBeEnabled();
  expect(calls.tasks.mock.calls.some(([input])=>input.method === "POST")).toBe(false);
  first.unmount(); client.clear(); unreadable = true;
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  await screen.findByText("任务不可用");
  expect(screen.getByRole("button",{name:"刷新状态"})).toBeDisabled();
  expect(screen.queryByRole("button",{name:"核实原操作结果"})).toBeNull();
  expect(screen.getByText(/原请求已保留/)).toBeVisible();
  expect(sessionStorage.getItem(`ai-workbench-task-action:owner:200:${task.id}:${action}`)).toBe(JSON.stringify(original));
  unreadable = false;
  fireEvent.click(screen.getByRole("button",{name:"重新读取任务"}));
  fireEvent.click(await screen.findByRole("button",{name:"核实原操作结果"}));
  await waitFor(()=>expect(screen.getByRole("button",{name:"刷新状态"})).toBeEnabled());
  const sent = calls.tasks.mock.calls.map(([input])=>input).filter(input=>input.method === "POST");
  expect(sent).toHaveLength(1);
  expect(sent[0]).toMatchObject({route:lookup,key,...(action === "resume" ? {body:{revision:"2",feedback:"原反馈"}} : {})});
  if (action === "review") expect(sent[0].path).toBe(`tasks/${task.id}/review-receipt`);
  expect(sessionStorage.getItem(`ai-workbench-task-action:owner:200:${task.id}:${action}`)).toBeNull();
});

it("closes the task dialog with Escape without resetting the filtered list or making writes", async () => {
  calls.context.aiWorkbenchAvailable = true;
  render(tree());
  const search = screen.getByRole("searchbox",{name:"搜索已加载记录"});
  fireEvent.change(search,{target:{value:"蓝色水杯"}});
  const row = await screen.findByRole("button",{name:/蓝色水杯标题优化/});
  const list = screen.getByRole("region",{name:"任务列表"});
  list.scrollLeft = 83;
  fireEvent.click(row);
  const dialog = screen.getByRole("dialog",{name:"任务详情"});
  expect(dialog).toBeVisible();
  expect(await within(dialog).findByRole("heading",{name:task.title})).toBeVisible();
  expect(calls.tasks.mock.calls.some(([request])=>request.path==="tasks/"+task.id)).toBe(true);
  expect(fireEvent(dialog,new Event("cancel",{cancelable:true}))).toBe(false);
  expect(screen.queryByRole("dialog",{name:"任务详情"})).toBeNull();
  expect(row).toHaveFocus();
  expect(search).toHaveValue("蓝色水杯");
  expect(list.scrollLeft).toBe(83);
  expect(calls.tasks.mock.calls.every(([request])=>request.method==="GET")).toBe(true);
});

it("keeps the read-only link separate from the authorized title revision",async()=>{
  calls.context.aiWorkbenchAvailable=true;
  const messageId = "550e8400-e29b-41d4-a716-446655440004";
  const taskSelection={subject:{kind:"own_product",id:messageId,publicationId:"published",catalogVersion:"3"},
    parameters:{targetLanguage:"en-US",title:true},capability:"product.content.localize"};
  calls.tasks.mockImplementation(({route})=>Promise.resolve(route==="task-read" ?
    {task:{...task,kind:"product.content.localize",taskSelection,chatOrigin:{messageId,before:27,resumeOwnTitle:true}}}:
    {tasks:[task],next:""}));
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化.*审核结果/}));
  const href="/workbench/ai/chat/"+task.conversationId+"?sourceMessage="+messageId+"&beforeSource=27";
  expect(await screen.findByRole("link",{name:"查看原消息"})).toHaveAttribute("href",href);
  expect(screen.getByRole("link",{name:"回到会话继续改标题"})).toHaveAttribute("href",href+"&resumeTitle="+task.id);
  expect(calls.tasks.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
});

it.each([
  ["标题",{title:true},"planned",undefined],
  ["描述",{description:true},"native",undefined],
  ["卖点",{sellingPoints:true},"native",5],
  ["组合文案",{title:true,description:true,sellingPoints:true},"direct",3],
] as const)("links the applied %s only to its own fresh revision action",async(label,fields,route,sellingPointsCount)=>{
  calls.context.aiWorkbenchAvailable=true;
  const messageId="550e8400-e29b-41d4-a716-446655440004";
  const subject={kind:"own_product",id:messageId,publicationId:"original",catalogVersion:"1"};
  const appliedTitleSubject={...subject,publicationId:"review:approved",catalogVersion:"2"};
  const taskSelection={subject,parameters:{targetLanguage:"en-US",...fields},capability:"product.content.localize"};
  const applied={...task,state:"COMPLETED",reviewState:"applied",kind:"product.content.localize",taskSelection,
    chatOrigin:{messageId,before:27,appliedContent:{subject:appliedTitleSubject,route,sellingPointsCount}}};
  calls.tasks.mockImplementation(({route})=>Promise.resolve(route==="task-read"?{task:applied}:{tasks:[task],next:""}));
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  const href="/workbench/ai/chat/"+task.conversationId+"?sourceMessage="+messageId+"&beforeSource=27";
  expect(await screen.findByRole("link",{name:"查看原消息"})).toHaveAttribute("href",href);
  expect(screen.getByRole("link",{name:"按已采用版本继续改"+label})).toHaveAttribute("href",href+"&resumeAppliedContent="+task.id);
  expect(screen.queryByRole("link",{name:"回到会话继续改标题"})).toBeNull();
  expect(calls.tasks.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
});

it("does not open an unscoped review when restoring a store link after a member change", async()=>{
  const option={scope:{kind:"store",storeId:task.id},storeName:"南港店",confirmation:"b".repeat(64)};
  calls.context.aiWorkbenchAvailable=true;
  calls.context.effectiveMemberId="member-A";
  window.history.replaceState(null,"","/workbench/ai/tasks?scopeKind=store&storeId="+task.id+"&proposal_id="+proposal.proposal_id);
  calls.tasks.mockImplementation(async({route,path})=>{
    if(route==="task-scope-options"){
      if(calls.context.effectiveMemberId!=="member-A" && path.includes("storeId="))throw new Error("unavailable");
      return {options:calls.context.effectiveMemberId==="member-A"?[option]:[],incomplete:false,next:""};
    }
    return route==="task-list"?{tasks:[{...task,businessScope:option}],next:""}:{enabled:false};
  });
  const screenForMember=()=> <QueryClientProvider client={client}><BusinessTaskPage productReviewAvailable initialProposalId={proposal.proposal_id}/></QueryClientProvider>;
  const view=render(screenForMember());
  expect(await screen.findByText(task.title)).toBeVisible();
  expect(calls.get).not.toHaveBeenCalled();
  calls.context.effectiveMemberId="member-B";
  view.rerender(screenForMember());
  expect(screen.queryByText(task.title)).toBeNull();
  expect(await screen.findByText(/原工作范围.*重新选择/)).toBeVisible();
  expect(calls.get).not.toHaveBeenCalled();
  expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list")).toHaveLength(1);
});

it("rechecks the current grant on an immediate status change inside the app's 30 second cache lifetime",async()=>{
  calls.context.aiWorkbenchAvailable=true;
  client.setDefaultOptions({queries:{staleTime:30_000,retry:false}});
  const option={scope:{kind:"store",storeId:task.id},storeName:"北港店",confirmation:"c".repeat(64)};
  window.history.replaceState(null,"","/workbench/ai/tasks?scopeKind=store&storeId="+task.id);
  let revoked=false;
  calls.tasks.mockImplementation(async({route,path})=>{
    if(route==="task-scope-options"){
      if(revoked && path.includes("storeId="))throw new AIWorkbenchError("FORBIDDEN");
      return {options:revoked?[]:[option],next:"",incomplete:false};
    }
    if(route==="task-list")return {tasks:[{...task,businessScope:option,state:"ERROR"}],next:""};
    return {enabled:false};
  });
  const view=render(tree());
  await screen.findByText(task.title);
  revoked=true;
  view.rerender(<QueryClientProvider client={client}><BusinessTaskPage mode="errors" productReviewAvailable/></QueryClientProvider>);
  expect(await screen.findByText(/原工作范围.*重新选择/)).toBeVisible();
  expect(screen.queryByText(task.title)).toBeNull();
  expect(screen.queryByText("北港店")).toBeNull();
  expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list")).toHaveLength(1);
});

it.each(["FORBIDDEN","NOT_FOUND"])("hides the summary when a selected store loses access on pagination (%s)",async code=>{
  calls.context.aiWorkbenchAvailable=true;
  const option={scope:{kind:"store",storeId:task.id},storeName:"东港店",confirmation:"c".repeat(64)};
  window.history.replaceState(null,"","/workbench/ai/tasks?scopeKind=store&storeId="+task.id);
  let revoked=false;
  calls.tasks.mockImplementation(async({route,path})=>{
    if(route==="task-scope-options")return {options:revoked?[]:[option],next:"",incomplete:false};
    if(route==="task-list" && path.includes("after="))throw new AIWorkbenchError(code);
    if(route==="task-list")return {tasks:[{...task,businessScope:option}],next:"more"};
    return {enabled:false};
  });
  calls.summary.mockResolvedValue({status:"complete",counts:{WAITING_CONFIRMATION:412,RUNNING:0,COMPLETED:0,ERROR:0,PAUSED:0},excluded:0});
  render(tree());await screen.findByText(task.title);
  fireEvent.click(screen.getByText("任务统计和说明"));
  expect(await screen.findByText("412")).toBeVisible();
  revoked=true;
  fireEvent.click(screen.getByRole("button",{name:"加载更早任务"}));
  await waitFor(()=>expect(screen.queryByText(task.title)).toBeNull());
  expect(screen.queryByText("412")).toBeNull();
  expect(await screen.findByText(/原工作范围.*重新选择/)).toBeVisible();
  expect(screen.queryByText("东港店")).toBeNull();
  expect(screen.queryByRole("button",{name:"加载更早任务"})).toBeNull();
  expect(calls.summary).toHaveBeenCalledTimes(1);
});

it("does not fetch unrelated reviews after a scoped task command",async()=>{
  calls.context.aiWorkbenchAvailable=true;
  const option={scope:{kind:"project",projectId:task.id},projectName:"新项目",confirmation:"c".repeat(64)};
  window.history.replaceState(null,"","/workbench/ai/tasks?scopeKind=project&projectId="+task.id);
  const item={...task,businessScope:option,reviewId:undefined,canStart:true};
  calls.tasks.mockImplementation(async({route})=>{
    if(route==="task-scope-options")return {options:[option],next:"",incomplete:false};
    if(route==="task-list")return {tasks:[item],next:""};
    return route==="task-start"?{task:item,replay:false}:{task:item};
  });
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:/蓝色水杯标题优化/}));
  fireEvent.click(await screen.findByRole("button",{name:"启动原任务"}));
  await waitFor(()=>expect(calls.tasks.mock.calls.filter(([r])=>r.route==="task-list")).toHaveLength(2));
  expect(calls.list).not.toHaveBeenCalled();
});
