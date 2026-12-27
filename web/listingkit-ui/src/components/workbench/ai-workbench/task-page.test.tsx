import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { AIWorkbenchError } from "@/lib/api/ai-workbench";
import { parseAIWorkbenchResponse } from "@/lib/contracts/ai-workbench";

import { BusinessTaskPage } from "./task-page";

vi.mock("@/lib/api/product-title-review-client", async original => ({ ...await original<object>(), fetchProductTitleProposals: vi.fn().mockResolvedValue({schema_version:1,coverage:"product-title-proposals-only",items:[],next_cursor:null}) }));
vi.mock("@/lib/api/task-center-summary",()=>({fetchTaskCenterSummary:vi.fn().mockRejectedValue(new Error("unavailable"))}));

const fixture = vi.hoisted(() => ({
  request: vi.fn(),
  imagePanel: vi.fn(),
  context: { user: { id: "user-a" }, effectiveMemberId: "member-a", effectiveOrganization: { id: "org-a", capabilities: { "workbench.chat.use": true } }, roles: ["listingkit_operator"], permissions: ["product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.commercial.read"],
    aiWorkbenchAvailable: true, aiWorkbenchPlanningReadiness: "AVAILABLE", isLoading: false, isSwitching: false, selectionRequired: false, error: null, blockingError: null },
}));
vi.mock("@/lib/api/ai-workbench", async original => ({ ...await original<typeof import("@/lib/api/ai-workbench")>(), requestAIWorkbench: fixture.request }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => fixture.context }));
vi.mock("../acquisition/product-image-set-panel", () => ({ ProductImageSetPanel: (props: unknown) => {
 fixture.imagePanel(props);
 return <div>原图片审核界面</div>;
} }));


afterEach(() => { cleanup(); sessionStorage.clear(); fixture.request.mockReset(); fixture.context.aiWorkbenchAvailable = true; fixture.context.aiWorkbenchPlanningReadiness = "AVAILABLE"; fixture.context.effectiveOrganization.capabilities["workbench.chat.use"] = true; });
it("shows content review status in both the task list and its detail", async () => {
 const taskId="550e8400-e29b-41d4-a716-446655440000";
 const item={id:taskId,conversationId:taskId,proposalId:taskId,kind:"product.content.localize",title:"描述任务",goalSummary:"整理英文描述",createdAt:"2026-10-03T00:00:00Z",projectionAvailable:true,state:"WAITING_CONFIRMATION",reason:"HUMAN_REVIEW_REQUIRED",canStart:false,canReconcile:false,canResume:false,canReview:false,productDetailsAvailable:true};
 fixture.request.mockImplementation(async ({route})=>route==="task-read"?{task:item}:{tasks:[item],next:""});
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const list=render(<QueryClientProvider client={client}><BusinessTaskPage /></QueryClientProvider>);
 expect(await screen.findByText("需要人工审核内容建议")).toBeVisible();
 expect(screen.queryByText("需要人工审核标题建议")).not.toBeInTheDocument();
 list.unmount();
 render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
 expect(await screen.findByText("需要人工审核内容建议")).toBeVisible();
 expect(screen.queryByText("需要人工审核标题建议")).not.toBeInTheDocument();
 client.clear();
});
it("uses plain language for task usage and an unavailable task status", async () => {
 const taskId="550e8400-e29b-41d4-a716-446655440000";
 const item={id:taskId,conversationId:taskId,proposalId:taskId,title:"描述任务",goalSummary:"整理英文描述",createdAt:"2026-10-03T00:00:00Z",projectionAvailable:false,canStart:false,canReconcile:false,canResume:false,canReview:false,productDetailsAvailable:false,usageStatus:"observed",tokens:4503,estimatedCostMicros:31758,currency:"CNY"};
 fixture.request.mockResolvedValue({task:item});
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId}/></QueryClientProvider>);
 expect(await screen.findByText("暂时无法获取当前状态")).toBeVisible();
 fireEvent.click(screen.getByText("更多信息"));
 expect(screen.getByText("用量已记录")).toBeVisible();
 expect(screen.queryByText(/Owner|tokens|μCNY/)).not.toBeInTheDocument();
 client.clear();
});

it.each([undefined, "provider_usage", "pending"])(
  "does not infer a points reservation from an unresolved model call with feedback %s",
  async (pointsStatus) => {
    const taskId = "550e8400-e29b-41d4-a716-446655440000";
    const item = {
      id: taskId, conversationId: taskId, proposalId: taskId, kind: "product.content.localize",
      title: "英文卖点", goalSummary: "生成英文卖点", createdAt: "2026-12-12T00:00:00Z",
      projectionAvailable: true, productDetailsAvailable: true, state: "ERROR",
      reason: "EXECUTION_OUTCOME_UNKNOWN", agentPhase: "stopped", usageStatus: "unknown_reserved",
      canStart: false, canReconcile: false, canResume: false, canReview: false,
      ...(pointsStatus ? { failureFeedback: { reason: "outcome_pending", pointsStatus } } : {}),
    };
    fixture.request.mockResolvedValue(parseAIWorkbenchResponse("task-read", 200, {task: item}));
    const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
    render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
    fireEvent.click(await screen.findByText("更多信息"));
    expect(screen.getByText("本次用量尚待核实")).toBeVisible();
    expect(screen.queryByText(/预留|已扣除|已确认本次未扣点/)).not.toBeInTheDocument();
    if (pointsStatus === "provider_usage") expect(screen.getByText(/以供应商账单为准/)).toBeVisible();
    if (pointsStatus === "pending") expect(screen.getByText(/本次扣点仍待核实/)).toBeVisible();
    expect(fixture.request).toHaveBeenCalledTimes(1);
    client.clear();
  },
);

it("shows verified usage for the original title task while its result is still unknown", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const item = {id: taskId, conversationId: taskId, proposalId: taskId, kind: "product.content.localize",
    title: "英文标题", goalSummary: "生成英文标题", createdAt: "2026-12-12T00:00:00Z", projectionAvailable: true,
    state: "ERROR", reason: "EXECUTION_OUTCOME_UNKNOWN", usageStatus: "unknown", canStart: false,
    canReconcile: false, canResume: false, canReview: false, productDetailsAvailable: true,
    usageReceipts: [
      {invocationId: "original-1", usageKnown: true, settlementConfirmed: true, tokens: 30, notSent: false},
      {invocationId: "original-2", usageKnown: true, settlementConfirmed: true, tokens: 39, notSent: false},
    ]};
  fixture.request.mockResolvedValue(parseAIWorkbenchResponse("task-read", 200, {task: item}));
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  fireEvent.click(await screen.findByText("更多信息"));
  expect(screen.getByText("已核对 69 Token，任务结果尚待核实")).toBeVisible();
  expect(screen.queryByText(/预留额度仍在/)).not.toBeInTheDocument();
  client.clear();
});

it("shows how to complete the original product information without offering another generation", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const item = {id: taskId, conversationId: taskId, proposalId: taskId, kind: "product.content.localize", title: "英文卖点",
    goalSummary: "写五条英文卖点", createdAt: "2026-12-10T00:00:00Z", projectionAvailable: true, state: "PAUSED",
    reason: "CONTENT_EVIDENCE_MISSING", canStart: false, canReconcile: false, canResume: false, canReview: false,
    productDetailsAvailable: true, missingContentEvidence: ["再补充两项已确认的商品特征。"],
    estimatedUsage: {tokens: 225, chargedMicropoints: "315000"} };
  fixture.request.mockResolvedValue(parseAIWorkbenchResponse("task-read", 200, {task: item}));
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  expect(await screen.findByText("再补充两项已确认的商品特征。")).toBeVisible();
  expect(screen.getByText("已确认的商品资料不足，未生成满足要求的建议。")).toBeVisible();
  expect(screen.queryByRole("button", {name: /继续执行|提交建议供人工审核/})).not.toBeInTheDocument();
  fireEvent.click(screen.getByText("更多信息"));
  expect(screen.getByText("0.315 AI 点")).toBeVisible();
  client.clear();
});
it("stops displaying the original member's deduction when the membership changes", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const item = {id: taskId, conversationId: taskId, proposalId: taskId, kind: "product.content.localize",
    title: "英文卖点", goalSummary: "原需求", createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true,
    state: "ERROR", reason: "EXECUTION_OUTCOME_UNKNOWN", usageStatus: "unknown_reserved", canStart: false,
    canReconcile: false, canResume: false, canReview: false, productDetailsAvailable: true,
    failureFeedback: {reason: "outcome_pending", pointsStatus: "charged", micropoints: "315000"}};
  fixture.request.mockResolvedValueOnce({task: item}).mockImplementation(() => new Promise(() => {}));
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
  const tree = () => <QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>;
  const view = render(tree());
  try {
    expect(await screen.findByText(/已扣除 0\.315 AI 点/)).toBeInTheDocument();
    fireEvent.click(screen.getByText("更多信息"));
    expect(screen.getByText("已核对本次用量与扣点")).toBeInTheDocument();
    expect(screen.queryByText(/预留额度仍在/)).not.toBeInTheDocument();
    fixture.context.effectiveMemberId = "member-b";
    view.rerender(tree());
    expect(screen.queryByText(/已扣除 0\.315 AI 点/)).not.toBeInTheDocument();
    await waitFor(() => expect(fixture.request).toHaveBeenCalledTimes(2));
  } finally {
    fixture.context.effectiveMemberId = "member-a";
    client.clear();
  }
});

it("does not present unread task counts as zero when the read fails", async () => {
 fixture.request.mockRejectedValue(new Error("unavailable"));
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 render(<QueryClientProvider client={client}><BusinessTaskPage mode="running"/></QueryClientProvider>);
 await screen.findByText("任务读取失败");
 expect(screen.queryAllByText("0")).toHaveLength(0);
  fireEvent.click(screen.getByText("任务统计和说明"));
  await waitFor(()=>expect(screen.getAllByText("暂不可用")).toHaveLength(5));
 client.clear();
});
it.each(["pending","completed"] as const)("does not advertise an unmounted secondary owner in %s", async mode => {
 fixture.request.mockResolvedValue({tasks:[],next:""});
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 render(<QueryClientProvider client={client}><BusinessTaskPage mode={mode}/></QueryClientProvider>);
 await screen.findByText("当前筛选无任务");
 expect(screen.queryByRole("link",{name:"打开标题审核"})).not.toBeInTheDocument();
 expect(screen.queryByRole("link",{name:"查看历史记录"})).not.toBeInTheDocument();
 client.clear();
});

it("shows freshly projected Knowledge and removes protected text after refresh", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const knowledge = { status: "available", originAgentRunId: taskId,
    citations: [{ id: taskId, sourceId: taskId, revisionId: taskId, name: "品牌用语", location: "document", excerpt: "受保护的品牌摘录", state: "PARTIAL" }] };
  const item = { id: taskId, conversationId: taskId, proposalId: taskId, title: "标题任务", goalSummary: "优化标题",
    createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true, state: "WAITING_CONFIRMATION",
    canStart: false, canReconcile: false, canResume: false, canReview: false, productDetailsAvailable: true, knowledge };
  fixture.request.mockResolvedValue(parseAIWorkbenchResponse("task-read", 200, { task: item }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  fireEvent.click(await screen.findByText("查看完整需求"));
  expect(screen.queryByText("受保护的品牌摘录")).toBeNull();
  fireEvent.click(await screen.findByRole("button", { name: "查看知识出处" }));
  expect(await screen.findByText("受保护的品牌摘录")).toBeVisible();
  expect(screen.getByText(/品牌用语/)).toBeInTheDocument();
  fixture.request.mockResolvedValue(parseAIWorkbenchResponse("task-read", 200, { task: { ...item,
    knowledge: { status: "unavailable", originAgentRunId: taskId, citations: [] } } }));
  fireEvent.click(screen.getByRole("button", { name: "刷新状态" }));
  await screen.findByText(/名称与摘录已隐藏/);
  expect(screen.queryByText("受保护的品牌摘录")).not.toBeInTheDocument();
  expect(screen.queryByText(/品牌用语/)).not.toBeInTheDocument();
  client.clear();
});

it("rechecks a completed task on first citation open after the base was disabled elsewhere", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const knowledge = { status: "available", originAgentRunId: taskId,
    citations: [{ id: taskId, sourceId: taskId, revisionId: taskId, name: "品牌用语", location: "document", excerpt: "受保护的品牌摘录", state: "PARTIAL" }] };
  const item = { id: taskId, conversationId: taskId, proposalId: taskId, title: "标题任务", goalSummary: "优化标题",
    createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true, state: "COMPLETED",
    canStart: false, canReconcile: false, canResume: false, canReview: false, productDetailsAvailable: true, knowledge };
  fixture.request.mockResolvedValue(parseAIWorkbenchResponse("task-read", 200, { task: item }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  fireEvent.click(await screen.findByText("查看完整需求"));
  expect(screen.queryByText("受保护的品牌摘录")).toBeNull();
  expect(screen.queryByText(/品牌用语/)).toBeNull();
  fixture.request.mockResolvedValue({task: {...item,knowledge:{...knowledge,status:"unavailable",citations:[]}}});
  fireEvent.click(await screen.findByRole("button",{name:"查看知识出处"}));
  await screen.findByText(/名称与摘录已隐藏/);
  expect(screen.queryByText("受保护的品牌摘录")).toBeNull();
  expect(fixture.request.mock.calls.map(([r])=>[r.method,r.path])).toEqual(Array(2).fill(["GET","tasks/"+taskId]));
  client.clear();
});

it("clears loaded tasks when permissions change without changing the native role", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const original = fixture.context.permissions;
  fixture.context.roles = ["sumi_role_0123456789abcdef0123456789abcdef_01"];
  fixture.context.permissions = ["workbench.task.read"];
  let reads = 0;
  fixture.request.mockImplementation((input) => input.route === "schedule-availability" ? Promise.resolve({enabled:false,ready:false}) : ++reads === 1 ? Promise.resolve({ tasks: [{ id: taskId, conversationId: taskId, proposalId: taskId, title: "已授权任务", goalSummary: "原任务内容", createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true, state: "COMPLETED", canStart: false, canReconcile: false, canResume: false, canReview: false, productDetailsAvailable: false }], next: "" }) : new Promise(() => {}));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = () => <QueryClientProvider client={client}><BusinessTaskPage /></QueryClientProvider>;
  const view = render(tree());
  try {
    await screen.findByText("已授权任务");
    fixture.context.permissions = [];
    view.rerender(tree());
    await waitFor(() => expect(screen.queryByText("已授权任务")).not.toBeInTheDocument());
    expect(reads).toBe(1);
    expect(screen.getByText("无权查看业务任务")).toBeVisible();
  } finally { fixture.context.permissions = original; fixture.context.roles = ["listingkit_operator"]; client.clear(); }
});

it("keeps the exact Task action key after an unknown response and page reload", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const item = { id: taskId, conversationId: taskId, proposalId: taskId, title: "标题任务", goalSummary: "优化标题",
    createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true, state: "PAUSED", reason: "START_NOT_CLAIMED",
    canStart: true, canReconcile: false, canResume: false, canReview: false, productDetailsAvailable: true };
  const sentKeys: string[] = [];
  fixture.request.mockImplementation(async ({ route, key }) => {
    if (route === "task-read") return { task: item };
    if (route !== "task-start") throw new Error("unexpected route");
    sentKeys.push(key);
    throw new AIWorkbenchError("TASK_OUTCOME_UNKNOWN");
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const first = render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button", { name: "启动原任务" }));
  await waitFor(() => expect(sentKeys).toHaveLength(1));
  expect(sentKeys[0]).toMatch(/^[0-9a-f-]{36}$/);
  await screen.findByText("操作结果待核实");
  first.unmount();
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button", { name: "核实原操作结果" }));
  await waitFor(() => expect(sentKeys).toHaveLength(2));
  expect(sentKeys[1]).toBe(sentKeys[0]);
  client.clear();
});

it.each(["FORBIDDEN","NOT_FOUND","mismatched","redacted"])("hides a saved Resume attempt during a %s read and shows the frozen input when access returns",async outcome=>{
  const id="550e8400-e29b-41d4-a716-446655440000", feedback="保持原商品事实\n保留规格";
  const item={id,conversationId:id,proposalId:id,title:"授权商品建议",goalSummary:"优化标题",createdAt:"2026-10-03T00:00:00Z",
    projectionAvailable:true,state:"PAUSED",reason:"AGENT_INTERRUPTED",agentRevision:"2",canStart:false,canReconcile:false,canResume:true,canReview:false,productDetailsAvailable:true};
  const sent: {path:string;key:string;body:unknown}[]=[];
  let read: "original"|"pending"|"updated"="original";
  let release!:()=>void;
  const loading=new Promise<void>(resolve=>{release=resolve;});
  fixture.request.mockImplementation(async ({route,path,body,key})=>{
    if(route==="task-read"){
      if(read==="original")return {task:item};
      if(read==="updated")return {task:{...item,agentRevision:"3",state:"RUNNING",canResume:false,reason:undefined}};
      await loading;
      if(outcome==="mismatched")return {task:{...item,id:"61616161-6161-4161-8161-616161616161"}};
      if(outcome==="redacted")return {task:{id,historyUnavailable:true,projectionAvailable:false}};
      throw new AIWorkbenchError(outcome);
    }
    if(route!=="task-resume")throw new Error("unexpected route");
    sent.push({path,key,body});
    throw new AIWorkbenchError("TASK_OUTCOME_UNKNOWN");
  });
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  const mount=()=>render(<QueryClientProvider client={client}><BusinessTaskPage taskId={id}/></QueryClientProvider>);
  const first=mount();
  fireEvent.change(await screen.findByLabelText("继续执行的反馈"),{target:{value:feedback}});
  fireEvent.click(screen.getByRole("button",{name:"继续原任务"}));
  await screen.findByRole("button",{name:"核实原操作结果"});
  first.unmount();
  read="pending";
  mount();
  const expectHidden=()=>{
    expect(screen.queryByRole("button",{name:"核实原操作结果"})).toBeNull();
    expect(screen.queryByLabelText("继续执行的反馈")).toBeNull();
    expect(document.body).not.toHaveTextContent(/保持原商品事实|授权商品建议/);
    expect(sent).toHaveLength(1);
  };
  await screen.findByText(/原请求已保留/);
  expectHidden();
  release();
  await screen.findByText(outcome==="redacted"?"相关商品当前不可访问":"任务不可用");
  expectHidden();
  read="updated";
  fireEvent.click(screen.getByRole("button",{name:"重新读取任务"}));
  const retry=await screen.findByRole("button",{name:"核实原操作结果"});
  const notice=retry.closest('[role="alert"]');
  expect(notice).toHaveTextContent(item.title);
  expect(notice).toHaveTextContent("原版本 2");
  expect(notice).toHaveTextContent("当前版本 3");
  expect(notice?.textContent).toContain(feedback);
  expect(screen.queryByRole("button",{name:"继续原任务"})).toBeNull();
  fireEvent.click(retry);
  await waitFor(()=>expect(sent).toHaveLength(2));
  expect(sent[1]).toEqual(sent[0]);
  expect(sent[1]).toMatchObject({path:"tasks/"+id+"/resume",body:{revision:"2",feedback}});
  client.clear();
});

it.each(["FORBIDDEN","NOT_FOUND"])("withdraws the previous projection after a %s verification response",async code=>{
  const id="550e8400-e29b-41d4-a716-446655440000", storageKey=`ai-workbench-task-action:user-a:org-a:${id}:resume`;
  const item={id,title:"授权商品建议",agentRevision:"3",state:"RUNNING",projectionAvailable:true,canResume:false};
  const original=JSON.stringify({key:id,revision:"2",feedback:"保留颜色信息"});
  sessionStorage.setItem(storageKey,original);
  fixture.request.mockImplementation(async ({route})=>{
    if(route==="task-read")return {task:item};
    throw new AIWorkbenchError(code);
  });
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={id}/></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button",{name:"核实原操作结果"}));
  await screen.findByText("任务不可用");
  expect(screen.queryByRole("button",{name:"核实原操作结果"})).toBeNull();
  expect(document.body).not.toHaveTextContent(/授权商品建议|保留颜色信息/);
  expect(sessionStorage.getItem(storageKey)).toBe(original);
  fireEvent.click(screen.getByRole("button",{name:"重新读取任务"}));
  expect(await screen.findByRole("button",{name:"核实原操作结果"})).toBeEnabled();
  expect(fixture.request.mock.calls.map(([input])=>input.route)).toEqual(["task-read","task-resume","task-read"]);
  client.clear();
});

it("bounds Resume feedback by UTF-8 bytes before creating an action receipt", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const item = { id: taskId, conversationId: taskId, proposalId: taskId, title: "标题任务", goalSummary: "优化标题",
    createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true, state: "PAUSED", reason: "HUMAN_REVIEW_REQUIRED",
    agentRevision: "2", canStart: false, canReconcile: false, canResume: true, canReview: false, productDetailsAvailable: true };
  fixture.request.mockResolvedValue({ task: item });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  const resume = await screen.findByRole("button", { name: "继续原任务" });
  fireEvent.change(screen.getByRole("textbox", { name: "继续执行的反馈" }), { target: { value: "中".repeat(2730) } });
  expect(resume).toBeEnabled();
  fireEvent.change(screen.getByRole("textbox", { name: "继续执行的反馈" }), { target: { value: "中".repeat(2731) } });
  expect(resume).toBeDisabled();
  expect(screen.getByText(/反馈不能超过 8 KiB/)).toBeVisible();
  expect(fixture.request).toHaveBeenCalledTimes(1);
  client.clear();
});

it("keeps Task reads without offering Chat creation when this organization's planning route is unready", async () => {
  fixture.context.aiWorkbenchPlanningReadiness = "NEEDS_CONFIGURATION";
  fixture.request.mockResolvedValue({ tasks: [], next: "" });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage /></QueryClientProvider>);
  expect(await screen.findByText("当前筛选无任务")).toBeVisible();
  expect(screen.queryByRole("link", { name: "向硕米发起任务" })).not.toBeInTheDocument();
  client.clear();
});

it("keeps Task reads but hides the Chat creation link for a read-only actor", async () => {
  fixture.context.effectiveOrganization.capabilities["workbench.chat.use"] = false;
  fixture.request.mockResolvedValue({ tasks: [], next: "" });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage /></QueryClientProvider>);
  expect(await screen.findByText("当前筛选无任务")).toBeVisible();
  expect(screen.queryByRole("link", { name: "向硕米发起任务" })).not.toBeInTheDocument();
  client.clear();
});

it("does not request BusinessTask data when AI Workbench is not mounted", () => {
  fixture.context.aiWorkbenchAvailable = false;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage /></QueryClientProvider>);
  expect(screen.getByText("当前应用未启用硕米 Chat 与业务任务。")).toBeVisible();
  expect(fixture.request).not.toHaveBeenCalled();
  client.clear();
});

it("reads configured Review in Task Center and keeps the original history source without AI Workbench", async () => {
  fixture.context.aiWorkbenchAvailable = false;
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const all = render(<QueryClientProvider client={client}><BusinessTaskPage productReviewAvailable sheinRecordsAvailable /></QueryClientProvider>);
  expect(await screen.findByText("当前筛选无任务")).toBeVisible();
  expect(screen.queryByRole("link", { name: "打开标题审核" })).not.toBeInTheDocument();
  expect(screen.getByRole("link", { name: "查看历史记录" })).toHaveAttribute("href", "/workbench/ai/tasks/completed/history");
  expect(fixture.request).not.toHaveBeenCalled(); all.unmount();
  render(<QueryClientProvider client={client}><BusinessTaskPage mode="completed" sheinRecordsAvailable /></QueryClientProvider>);
  expect(screen.getByRole("link", { name: "查看历史记录" })).toBeVisible();
  expect(fixture.request).not.toHaveBeenCalled(); client.clear();
});

it("offers reconciliation, without a restart claim, for an expired running execution", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const item = { id: taskId, conversationId: taskId, proposalId: taskId, title: "标题任务", goalSummary: "优化标题",
    createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true, state: "ERROR", reason: "EXECUTION_OUTCOME_UNKNOWN",
    canStart: false, canReconcile: true, canResume: false, canReview: false, productDetailsAvailable: false };
  fixture.request.mockImplementation(async ({ route }) => route === "task-read" ? { task: item } : {task:item,replay:false});
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  expect(await screen.findByRole("button", { name: "核实超期执行结果" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "启动原任务" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "核实超期执行结果" }));
  await waitFor(() => expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    route: "task-start", method: "POST", path: `tasks/${taskId}/start`,
  })));
  client.clear();
});

it("continues across unrelated Task pages before declaring a state view empty", async () => {
  const first = "550e8400-e29b-41d4-a716-446655440000";
  const second = "550e8400-e29b-41d4-a716-446655440001";
  const third = "550e8400-e29b-41d4-a716-446655440002";
  const task = (id: string, state: string, title: string) => ({ id, title, state, projectionAvailable: true,
    productDetailsAvailable: false, reason: "pending" });
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "task-list") throw new Error("unexpected route");
    if (path.includes(`after=${second}`)) return { tasks: [task(third, "WAITING_CONFIRMATION", "Older pending")], next: "" };
    if (path.includes(`after=${first}`)) return { tasks: [task(second, "COMPLETED", "Unrelated two")], next: second };
    return { tasks: [task(first, "COMPLETED", "Unrelated one")], next: first };
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage mode="pending" /></QueryClientProvider>);
  expect(await screen.findByRole("button", { name: /Older pending/ })).toBeVisible();
  expect(fixture.request.mock.calls.filter(([call])=>call.route==="task-list")).toHaveLength(3);
  expect(screen.queryByText("当前筛选无任务")).toBeNull();
  client.clear();
});

it("keeps newer Tasks visible when loading another page", async () => {
  const cursor = "550e8400-e29b-41d4-a716-446655440000";
  const newer = { id: cursor, title: "Newer Task", state: "RUNNING", projectionAvailable: true };
  const older = { id: "550e8400-e29b-41d4-a716-446655440001", title: "Older Task", state: "COMPLETED", projectionAvailable: true };
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "task-list") throw new Error("unexpected route");
    return path.includes(`after=${cursor}`) ? { tasks: [older], next: "" } : { tasks: [newer], next: cursor };
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage /></QueryClientProvider>);
  expect(await screen.findByRole("button", { name: /Newer Task/ })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "加载更早任务" }));
  expect(await screen.findByRole("button", { name: /Older Task/ })).toBeVisible();
  expect(screen.getByRole("button", { name: /Newer Task/ })).toBeVisible();
  client.clear();
});

it("shows an empty state only after every Task page has been checked", async () => {
  const cursor = "550e8400-e29b-41d4-a716-446655440000";
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "task-list") throw new Error("unexpected route");
    return path.includes(`after=${cursor}`) ? { tasks: [], next: "" }
      : { tasks: [{ id: cursor, title: "Unrelated", state: "COMPLETED" }], next: cursor };
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage mode="running" /></QueryClientProvider>);
  expect(await screen.findByText("当前筛选无任务")).toBeVisible();
  expect(fixture.request.mock.calls.filter(([call])=>call.route==="task-list")).toHaveLength(2);
  client.clear();
});

it("waits for the refreshed first page before following its old cursor", async () => {
  const cursor = "550e8400-e29b-41d4-a716-446655440000";
  const task = (id: string, state: string, title: string) => ({ id, title, state, projectionAvailable: true });
  let resolveRefresh!: (page: unknown) => void;
  let firstReads = 0;
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "task-list") throw new Error("unexpected route");
    if (path.includes(`after=${cursor}`)) return { tasks: [task(cursor, "WAITING_CONFIRMATION", "Older pending")], next: "" };
    firstReads++;
    if (firstReads === 1) return { tasks: [task(cursor, "COMPLETED", "Unrelated")], next: cursor };
    return new Promise(resolve => { resolveRefresh = resolve; });
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage mode="pending" /></QueryClientProvider>);
  expect(await screen.findByRole("button", { name: /Older pending/ })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "刷新状态" }));
  await waitFor(() => expect(firstReads).toBe(2));
  expect(screen.getByText("正在查找符合筛选的任务")).toBeVisible();
  resolveRefresh({ tasks: [task(cursor, "WAITING_CONFIRMATION", "New pending")], next: cursor });
  expect(await screen.findByRole("button", { name: /New pending/ })).toBeVisible();
  expect(screen.queryByRole("button", { name: /Older pending/ })).toBeNull();
  client.clear();
});


it("opens an image-only task from the same list and detail as existing business tasks", async () => {
 const id="550e8400-e29b-41d4-a716-446655440000",sourceId="550e8400-e29b-41d4-a716-446655440001";
 const base={title:"整理商品图片",goalSummary:"整理 2 张已有图片",createdAt:"2026-12-10T00:00:00Z",
   projectionAvailable:true,state:"WAITING_CONFIRMATION",canStart:false,canReconcile:false,canResume:false,canReview:false};
 const item={...base,id,conversationId:"",proposalId:"",kind:"product.image.delivery",operationId:sourceId,productDetailsAvailable:true,
   imageSource:{publicationId:"original",originalVersion:"2",effectiveVersion:"2"}};
 const text={...base,id:sourceId,conversationId:sourceId,proposalId:sourceId,kind:"product.content.localize",title:"原内容任务",productDetailsAvailable:false};
 fixture.request.mockImplementation(async ({route})=>route==="task-read"
  ?parseAIWorkbenchResponse("task-read",200,{task:item})
  :parseAIWorkbenchResponse("task-list",200,{tasks:[item,text],next:""}));
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const list=render(<QueryClientProvider client={client}><BusinessTaskPage /></QueryClientProvider>);
 expect(await screen.findByText("整理商品图片")).toBeVisible();
 expect(screen.getByText("原内容任务")).toBeVisible();
 list.unmount();
 render(<QueryClientProvider client={client}><BusinessTaskPage taskId={id}/></QueryClientProvider>);
 expect(await screen.findByText("原图片审核界面")).toBeVisible();
 expect(fixture.imagePanel).toHaveBeenLastCalledWith({kind:"supply",contextId:sourceId,ownProduct:true,guidedReuse:true,
   initialImageTaskId:id,effectiveVersion:"2",applyReceiptId:undefined});
 client.clear();
});

it("withdraws retry after a later receipt check fails and never writes during review lookup", async () => {
  const taskId = "550e8400-e29b-41d4-a716-446655440000";
  const item = { id: taskId, conversationId: taskId, proposalId: taskId, kind: "product.content.localize", title: "描述任务",
    goalSummary: "整理英文描述", createdAt: "2026-10-03T00:00:00Z", projectionAvailable: true, state: "WAITING_CONFIRMATION",
    reason: "HUMAN_REVIEW_REQUIRED", canReview: true, productDetailsAvailable: true };
  const writes: string[] = [], reads: string[] = [];
  fixture.request.mockImplementation(async ({ route, key }) => {
    if (route === "task-review") {
      writes.push(key);
      if (writes.length === 1) throw new Error("lost");
    }
    if (route === "task-review-receipt") {
      reads.push(key);
      if (reads.length === 2) throw new Error("unavailable");
      return { taskId, missing: true };
    }
    return { task: writes.length > 1 ? { ...item, canReview: false, reviewId: taskId, reviewState: "pending" } : item };
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId} /></QueryClientProvider>);
  const press = async (name: string) => {
    const button = await screen.findByRole("button", { name });
    await waitFor(() => expect(button).toBeEnabled());
    fireEvent.click(button);
  };
  await press("提交建议供人工审核");
  await press("核实原操作结果");
  await screen.findByRole("button", { name: "重试原送审" });
  await press("核实原操作结果");
  await waitFor(() => expect(reads).toHaveLength(2));
  expect(screen.queryByRole("button", { name: "重试原送审" })).toBeNull();
  await press("核实原操作结果");
  expect(writes).toHaveLength(1);
  await press("重试原送审");
  await waitFor(() => expect(screen.queryByRole("button", { name: "核实原操作结果" })).toBeNull());
  expect(writes).toEqual([expect.any(String), writes[0]]);
  expect(reads).toEqual(Array(3).fill(writes[0]));
  client.clear();
});

it("keeps the submission locked until the updated task is read",async()=>{
  const taskId="550e8400-e29b-41d4-a716-446655440000";
  const item={id:taskId,conversationId:taskId,proposalId:taskId,kind:"product.content.localize",title:"描述任务",
    goalSummary:"整理英文描述",createdAt:"2026-10-03T00:00:00Z",projectionAvailable:true,state:"WAITING_CONFIRMATION",
    reason:"HUMAN_REVIEW_REQUIRED",canStart:false,canReconcile:false,canResume:false,canReview:true,productDetailsAvailable:true};
  const updated={task:{...item,canReview:false,reviewId:taskId,reviewState:"pending"}};
  let posts=0,refreshing=false;
  const delayed=Promise.withResolvers<typeof updated>();
  fixture.request.mockImplementation(async({route})=>{
    if(route==="task-review"){posts++;return updated}
    if(route==="task-read"&&posts){refreshing=true;return delayed.promise}
    return route==="task-read"?{task:item}:{tasks:[item],next:""};
  });
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  render(<QueryClientProvider client={client}><BusinessTaskPage taskId={taskId}/></QueryClientProvider>);
  const button=await screen.findByRole("button",{name:"提交建议供人工审核"});
  await waitFor(()=>expect(button).toBeEnabled());
  fireEvent.click(button);
  await waitFor(()=>expect(refreshing).toBe(true));
  expect(button).toBeDisabled();
  fireEvent.click(button);
  expect(posts).toBe(1);
  delayed.resolve(updated);
  await waitFor(()=>expect(button).not.toBeInTheDocument());
  client.clear();
});
