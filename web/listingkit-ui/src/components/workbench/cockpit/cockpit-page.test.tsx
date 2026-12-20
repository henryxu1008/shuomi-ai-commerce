import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { CockpitPage } from "./cockpit-page";
const id = "123e4567-e89b-42d3-a456-426614174000";
const context = vi.hoisted(() => ({ user: { id: "actor-a" }, effectiveOrganization: { id: "org-a" }, operationsCockpitAvailable: true, permissions: ["workbench.cockpit.goals.read"], isLoading: false, isSwitching: false, selectionRequired: false, error: null, blockingError: null, retry: vi.fn(), registerOrganizationSwitchGuard: () => () => {} }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => context }));
vi.mock("next/link", () => ({ default: ({ href, children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => <a href={href} {...props}>{children}</a> }));
const capabilities = { access: { goalsRead: true, goalsCreate: true, goalsManage: false, storesRead: false, factsWrite: false, alertsRead: false, adviceRead: false }, today: "2026-10-10", stores: [{ id, name: "真实店铺", platform: "shein", region: "US", status: "active" }] };
const emptyGoal = { goal: null, evaluation: null, head: null, goalUnavailable: false, capturedAt: "2026-10-10T01:00:00Z", basis: [] };
function mount() { return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><CockpitPage mode="settings" /></QueryClientProvider>); }
beforeEach(() => {
 HTMLDialogElement.prototype.showModal = function () { this.open = true; };
 HTMLDialogElement.prototype.close = function () { this.open = false; };
 sessionStorage.clear(); window.history.replaceState(null,"","/"); context.effectiveOrganization = { id: "org-a" }; context.operationsCockpitAvailable = true;context.permissions=["workbench.cockpit.goals.read"]; });
afterEach(() => { cleanup(); vi.unstubAllGlobals();vi.restoreAllMocks(); });
it.each([
 ["critical", "异常"],
 ["attention", "需关注"],
 ["data", "数据不完整"],
])("preserves %s severity when selecting advice", async (level, label) => {
 context.permissions = ["workbench.cockpit.advice.read"];
 const rule = { id: "goal:1", kind: "goal_assessment", level, title: "目标进度偏低", reason: "按已完成期间核查经营目标", advice: "核查本期收入与成本", actionPath: "/workbench/overview/goals", actionLabel: "核查经营目标", source: "manual", capturedAt: "2026-10-10T01:00:00Z", period: { startDate: "2026-10-03", endDate: "2026-10-09" } };
 const rules = { rules: [rule], total: 1, summary: {total:1,critical:level==="critical"?1:0,attention:level==="attention"?1:0,data:level==="data"?1:0}, page: 1, capturedAt: rule.capturedAt, goalUnavailable: false, observations: { state: "unavailable", exceptional: 0, complete: false, sources: [], latest: [], actionPath: "/workbench/store-orders" } };
 vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.endsWith("capabilities") ? { ...capabilities, access: { ...capabilities.access, adviceRead: true } } : rules)));
 render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><CockpitPage mode="advice" /></QueryClientProvider>);
 const queuedAdvice = await screen.findByRole("button", { name: /目标进度偏低/ });
 expect(within(queuedAdvice).getByText(label)).toBeVisible();
 fireEvent.click(queuedAdvice);
 expect(screen.getByText(rule.reason)).toBeVisible();
 expect(screen.getByRole("link", { name: "核查经营目标 →" })).toHaveAttribute("href", rule.actionPath);
});
it("retains the identical original operation after an unknown save result", async () => {
 const writes: { body: string; key: string }[] = [];
 vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
  if (init.method === "POST") {
   writes.push({ body: String(init.body), key: new Headers(init.headers).get("Idempotency-Key")! });
   if (writes.length === 1) return Response.json({ code: "OUTCOME_UNKNOWN" }, { status: 502 });
   const body = JSON.parse(String(init.body)); return Response.json({ commandId: writes[0].key, operation: "goal_create", id: body.id, revision: "1", committedAt: "2026-10-10T01:00:00Z" });
  }
  return Response.json(url.endsWith("capabilities") ? capabilities : emptyGoal);
 }));
 mount();await screen.findByText("目标配置");fireEvent.click(screen.getByRole("checkbox", { name: /真实店铺/ }));fireEvent.change(screen.getByLabelText("目标净利润（人民币元）"), { target: { value: "100.25" } });
 await waitFor(() => expect(screen.getByRole("button", { name: "保存并启用" })).toBeEnabled());
 fireEvent.click(screen.getByRole("button", { name: "保存并启用" }));
 await screen.findByRole("button", { name: "重试原操作" });
 fireEvent.click(screen.getByRole("button", { name: "重试原操作" }));
 await screen.findByText("已保存，回执版本 V1。");
 expect(writes).toHaveLength(2);expect(writes[1]).toEqual(writes[0]);
 expect(JSON.parse(writes[0].body).goal.profit).toBe(10025);
 expect(sessionStorage.length).toBe(0);
});
const second = "123e4567-e89b-42d3-a456-426614174002";
const goalId = "123e4567-e89b-42d3-a456-426614174003";
const period = {startDate:"2026-10-05", endDate:"2026-10-11"};
const original = {storeIds:[id,second], frequency:"week", period, profit:10025, minimumMarginBps:0, normalBps:9134, attentionBps:7032};
const both = {...capabilities,stores:[...capabilities.stores,{...capabilities.stores[0],id:second,name:"另一店铺"}]};
const head = {goalId,revision:"8",scopeValid:true,canReconfigure:true};
const goal = {id:goalId,creatorId:"actor-a",revision:"8",updatedAt:emptyGoal.capturedAt,updatedBy:"actor-a",config:{...original,storeIds:[id],profit:22000}};
const current = {...emptyGoal,head,goal};
function pendingCommand(path:string, body:unknown, slot = path === "facts" ? "facts" : "goals") {
 const command = {path,key:crypto.randomUUID(),body:JSON.stringify(body)};
 const storageKey = "resource.pending:"+JSON.stringify(["actor-a","org-a","operations-cockpit",slot]);
 sessionStorage.setItem(storageKey,JSON.stringify(command));
 return command;
}
function replayFixture(get:(url:string)=>unknown) {
 const writes:{url:string;key:string|null;body:string}[] = [];
 vi.stubGlobal("fetch", vi.fn(async(url:string, init:RequestInit) => {
  if(init.method === "POST") {
   const key = new Headers(init.headers).get("Idempotency-Key");
   writes.push({url,key,body:String(init.body)});
   const body=JSON.parse(String(init.body));
   const operation=url.endsWith("restore")?"goal_restore":(url.endsWith("facts")?"fact":"goal")+(body.expectedRevision==="0"?"_create":"_update");
   return Response.json({commandId:key,operation,id:body.id,revision:(BigInt(body.expectedRevision)+BigInt(1)).toString(),committedAt:emptyGoal.capturedAt});
  }
  return Response.json(await get(url));
 }));
 return writes;
}
it("distinguishes a saved multi-store goal from the current version and gates it on all stores on remount", async()=>{
 const command = pendingCommand("goals",{id:goalId,expectedRevision:"5",goal:original});
 let visible = true;
 const writes = replayFixture(url=>url.endsWith("capabilities")?(visible?both:capabilities):current);
 const client=new QueryClient({defaultOptions:{queries:{staleTime:30000,retry:false}}});
 const edit=()=>render(<QueryClientProvider client={client}><CockpitPage mode="settings"/></QueryClientProvider>);
 const first=edit();
 await screen.findByText("目标配置");
 expect(document.body.textContent).toContain("¥100.25");
 const summary=await screen.findByRole("region",{name:"保存结果待确认"});
 for (const expected of ["修改经营目标","V5","真实店铺","另一店铺","周","2026-10-05","2026-10-11","¥100.25","0%","91.34%","70.32%",command.key]) expect(summary).toHaveTextContent(expected);
 expect(summary).not.toHaveTextContent("¥220.00");
 expect(screen.getByLabelText("目标净利润（人民币元）")).toHaveValue("220.00");
 first.unmount();
 visible=false;
 const restricted=edit();
 expect(screen.queryByText(/100\.25/)).toBeNull();
 await screen.findByText("目标配置");
 expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 expect(document.body.textContent).not.toContain(command.key);
 expect(document.body.textContent).not.toContain("另一店铺");
 expect(screen.queryByRole("button",{name:"保留原操作并维护当前版本"})).toBeNull();
 restricted.unmount();
 visible=true;
 edit();
 fireEvent.click(await screen.findByRole("button",{name:"重试原操作"}));
 await screen.findByText(/已保存/);
 expect(writes).toEqual([{url:"/api/operations-cockpit/goals",key:command.key,body:command.body}]);
 expect(sessionStorage.length).toBe(0);
});
it("separates current maintenance from a now inaccessible goal and keeps independent read-only pages safe", async()=>{
 const old = pendingCommand("goals",{id:goalId,expectedRevision:"5",goal:original});
 const maintenance = pendingCommand("goals",{id:goalId,expectedRevision:"8",goal:{...original,storeIds:[id],profit:12345}},"current-goal-maintenance");
 const writes = replayFixture(url=>url.endsWith("capabilities")?{...capabilities,access:{...capabilities.access,adviceRead:true}}:{...emptyGoal,goalUnavailable:true,head:{...head,scopeValid:false}});
 context.permissions.push("workbench.cockpit.advice.read");
 const advice=render(<QueryClientProvider client={new QueryClient()}><CockpitPage mode="advice"/></QueryClientProvider>);
 await screen.findByRole("button",{name:"刷新数据"});
 expect(screen.queryAllByRole("button",{name:/重试/})).toHaveLength(0);
 expect(await screen.findByRole("link",{name:/前往目标管理/})).toHaveAttribute("href","/workbench/overview/goals");
 expect(screen.queryByRole("button",{name:/重试/})).toBeNull();
 expect(document.body.textContent).not.toMatch(/100\.25|123\.45/);
 advice.unmount();
 mount();
 const summary = await screen.findByRole("region",{name:"当前目标维护结果待确认"});
 expect(summary).toHaveTextContent("¥123.45");
 expect(summary).toHaveTextContent("V8");
 expect(summary).toHaveTextContent(maintenance.key);
 expect(document.body.textContent).not.toContain(old.key);
 expect(document.body.textContent).not.toContain("100.25");
 expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 fireEvent.click(within(summary).getByRole("button",{name:"重试当前目标维护"}));
 await screen.findByText(/已保存/);
 expect(writes).toEqual([{url:"/api/operations-cockpit/goals",key:maintenance.key,body:maintenance.body}]);
 expect(sessionStorage.length).toBe(1);
 expect(sessionStorage.getItem(sessionStorage.key(0)!)).toContain(old.key);
 expect(await screen.findByRole("button",{name:"保留原操作并维护当前版本"})).toBeEnabled();
});
it("rechecks the exact restore revision and its complete store scope before retry, never using the current config", async()=>{
 const command=pendingCommand("goals/restore",{id:goalId,expectedRevision:"7",sourceRevision:"2"});
 const source={...goal,revision:"2",config:original};
 let versions=[{...source,revision:"1"}], visible=false;
 const writes=replayFixture(url=>url.endsWith("capabilities")?(visible?both:capabilities):url.endsWith("goals/history?beforeRevision=3")?versions:current);
 for(const returned of [[{...source,revision:"1"}],[source]]) {
  versions=returned;
  const view=mount();
  await screen.findByText("目标配置");
  expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
  await screen.findByText(/暂时无法核实/);
  expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
  expect(document.body.textContent).not.toContain(command.key);
  expect(document.body.textContent).not.toContain("100.25");
  view.unmount();
 }
 visible=true;
 mount();
 const retry=await screen.findByRole("button",{name:"重试原操作"});
 const summary=screen.getByRole("region",{name:"保存结果待确认"});
 for(const expected of ["恢复","V7","V2","¥100.25","另一店铺"])expect(summary).toHaveTextContent(expected);
 expect(summary).not.toHaveTextContent("¥220.00");
 fireEvent.click(retry);
 await screen.findByText(/已保存/);
 expect(writes).toEqual([{url:"/api/operations-cockpit/goals/restore",key:command.key,body:command.body}]);
});
it("keeps the editor locked when only the separate maintenance remains, and treats a replay as a receipt",async()=>{
 const command=pendingCommand("goals",{id:goalId,expectedRevision:"8",goal:original},"current-goal-maintenance");
 const writes=replayFixture(url=>url.endsWith("capabilities")?both:{...current,head:{...head,revision:"12"},goal:{...goal,revision:"12"}});
 mount();
 await screen.findByText("目标配置");
 expect(screen.getByRole("button",{name:"保存并启用"})).toBeDisabled();
 fireEvent.click(screen.getByRole("button",{name:"重试当前目标维护"}));
 expect(await screen.findByText(/已保存.*回执.*V9/)).not.toHaveTextContent("当前版本");
 expect(writes).toEqual([{url:"/api/operations-cockpit/goals",key:command.key,body:command.body}]);
 expect(screen.getByRole("button",{name:"保存并启用"})).toBeEnabled();
});
it("allows only the current authorized maintainer to replace an invalid scope without revealing or replaying the lost restore",async()=>{
 const restore=pendingCommand("goals/restore",{id:goalId,expectedRevision:"7",sourceRevision:"2"});
 let active={...head,scopeValid:false,canReconfigure:false};
 const writes=replayFixture(url=>url.endsWith("capabilities")?capabilities:{...emptyGoal,goalUnavailable:true,head:active});
 const maintain=()=>screen.queryByRole("button",{name:"保留原操作并维护当前版本"});
 for(const candidate of [active,{...active,canReconfigure:true,goalId:second},head]) {
  active=candidate;
  const denied=mount();
  await screen.findByText("目标配置");
  expect(maintain()).toBeNull();
  expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
  denied.unmount();
 }
 active={...head,scopeValid:false};
 mount();
 await screen.findByText("目标配置");
 expect(screen.getByRole("button",{name:"保存并启用"})).toBeDisabled();
 expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 expect(document.body.textContent).not.toContain(restore.key);
 expect(document.body.textContent).not.toContain("V2");
 expect(maintain()).toBeEnabled();
 fireEvent.click(maintain()!);
 fireEvent.click(screen.getByRole("checkbox",{name:/真实店铺/}));
 fireEvent.change(screen.getByLabelText("目标净利润（人民币元）"),{target:{value:"50.25"}});
 fireEvent.click(screen.getByRole("button",{name:"保存并启用"}));
 await screen.findByText(/已保存.*回执.*V9/);
 expect(writes).toHaveLength(1);
 expect(writes[0].url).toBe("/api/operations-cockpit/goals");
 expect(JSON.parse(writes[0].body)).toMatchObject({id:goalId,expectedRevision:"8",goal:{storeIds:[id],profit:5025}});
 expect(writes[0].key).not.toBe(restore.key);
 expect(sessionStorage.getItem(sessionStorage.key(0)!)).toEqual(JSON.stringify(restore));
});
it("shows each submitted fact amount and note only with the original store and write access",async()=>{
 context.permissions=["workbench.cockpit.stores.read"];
 const amounts={revenue:10025,refunds:300,procurement:1000,logistics:1200,platform:1300,advertising:1400,other:1500};
 const command=pendingCommand("facts",{id:goalId,storeId:second,expectedRevision:"4",fact:{period:{startDate:"2026-10-03",endDate:"2026-10-09"},amounts,note:"原录入备注"}});
 let stores=capabilities.stores,factsWrite=true;
 const writes=replayFixture(url=>url.endsWith("capabilities")?{...capabilities,stores,access:{...capabilities.access,storesRead:true,factsWrite}}:{});
 const matrix=()=>render(<QueryClientProvider client={new QueryClient()}><CockpitPage mode="stores"/></QueryClientProvider>);
 const hidden=matrix();
 await screen.findByRole("button",{name:"刷新数据"});
 expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 await screen.findByText(/暂时无法核实/);
 expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 expect(document.body.textContent).not.toContain("原录入备注");
 hidden.unmount();
 stores=both.stores;
 factsWrite=false;
 const read=matrix();
 await screen.findByRole("region",{name:"保存结果待确认"});
 expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 read.unmount();
 factsWrite=true;
 matrix();
 const summary=await screen.findByRole("region",{name:"保存结果待确认"});
 for(const value of ["修正经营记录","V4","另一店铺","2026-10-03","2026-10-09","原录入备注","¥100.25","¥3.00","¥10.00","¥12.00","¥13.00","¥14.00","¥15.00",command.key]) expect(summary).toHaveTextContent(value);
 fireEvent.click(within(summary).getByRole("button",{name:"重试原操作"}));
 await screen.findByText(/已保存/);
 expect(writes).toEqual([{url:"/api/operations-cockpit/facts",key:command.key,body:command.body}]);
});
it("counts complete loss stores across the entire matrix, including other pages", async () => {
 context.permissions = ["workbench.cockpit.stores.read"];
 const totals = { revenue: 10000, refunds: 0, procurement: 12000, logistics: 0, platform: 0, advertising: 0, other: 0, netRevenue: 10000, netProfit: -2000, margin: { numerator: "-1", denominator: "5" } };
 const matrix = { rows: [{ store: capabilities.stores[0], complete: true, state: "loss", totals, growth: null, gapCount: 0, excludedCount: 0, recordCount: 1 }], total: 60, page: 1, summary: totals, summaryComplete: false, states: { loss: 12, break_even: 6, recorded_complete: 18, data_incomplete: 24 }, capturedAt: "2026-10-10T01:00:00Z" };
 vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.endsWith("capabilities") ? { ...capabilities, access: { ...capabilities.access, storesRead: true } } : matrix)));
 render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><CockpitPage mode="stores" /></QueryClientProvider>);
 for (const [label, count] of [["当前授权店铺", "60"], ["录入完整", "36"], ["本期亏损", "12"], ["数据不完整", "24"]]) {
  const card = await screen.findByRole("group", { name: label });
  expect(within(card).getByText(count, { selector: "strong" })).toBeVisible();
 }
 expect(screen.getByText("亏损", { selector: "span" })).toBeVisible();
 expect(screen.getByRole("button", { name: "下一页" })).toBeEnabled();
});
it.each([
 { name: "no authorized stores", completeStores: 0, incompleteStores: 0, summary: "暂无可汇总数据" },
 { name: "only incomplete stores", completeStores: 0, incompleteStores: 2, summary: "暂无可汇总数据" },
 { name: "break-even stores outside the filtered list", completeStores: 1, incompleteStores: 0, summary: "¥0.00" },
])("reports the matrix profit correctly with $name", async ({ completeStores, incompleteStores, summary }) => {
 context.permissions = ["workbench.cockpit.stores.read"];
 const totals = { revenue: 0, refunds: 0, procurement: 0, logistics: 0, platform: 0, advertising: 0, other: 0, netRevenue: 0, netProfit: 0, margin: null };
 const matrix = {
  rows: [], total: 0, page: 1, summary: totals, summaryComplete: completeStores > 0,
  states: { loss: 0, break_even: completeStores, recorded_complete: 0, data_incomplete: incompleteStores },
  capturedAt: "2026-10-10T01:00:00Z",
 };
 vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.endsWith("capabilities")
  ? { ...capabilities, access: { ...capabilities.access, storesRead: true } }
  : matrix)));
 render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><CockpitPage mode="stores" /></QueryClientProvider>);
 const performance = await screen.findByRole("region", { name: "店铺经营表现" });
 expect(await within(performance).findByText(summary, { selector: "strong" })).toBeVisible();
});

it("does not advertise an unmounted cockpit or fetch its data", async () => {
 vi.stubGlobal("fetch", vi.fn(async () => Response.json(capabilities)));
 context.operationsCockpitAvailable = false;mount();
 expect(await screen.findByText("当前实例尚未开放运营驾驶舱")).toBeVisible();expect(fetch).not.toHaveBeenCalled();
});

it("discards the previous enterprise form draft when the organization changes",async()=>{
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>Response.json(url.endsWith("capabilities")?capabilities:emptyGoal)));
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const ui=()=> <QueryClientProvider client={client}><CockpitPage mode="settings" /></QueryClientProvider>;
 const view=render(ui());await screen.findByText("目标配置");fireEvent.change(screen.getByLabelText("目标净利润（人民币元）"),{target:{value:"999"}});
 context.effectiveOrganization={id:"org-b"};view.rerender(ui());await screen.findByText("目标配置");expect(screen.getByLabelText("目标净利润（人民币元）")).toHaveValue("");
});

it("starts a fresh record after retrying an unknown financial save",async()=>{
 context.permissions=["workbench.cockpit.stores.read"];
 const caps={...capabilities,access:{...capabilities.access,storesRead:true,factsWrite:true}}, totals={revenue:0,refunds:0,procurement:0,logistics:0,platform:0,advertising:0,other:0,netRevenue:0,netProfit:0,margin:null},period={startDate:"2026-10-03",endDate:"2026-10-09"},stamp="2026-10-10T01:00:00Z",writes:{body:string,key:string}[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  if(init.method==="POST") {writes.push({body:String(init.body),key:new Headers(init.headers).get("Idempotency-Key")!});if(writes.length===1)return Response.json({code:"OUTCOME_UNKNOWN"},{status:502});const body=JSON.parse(String(init.body));return Response.json({commandId:writes.at(-1)!.key,operation:"fact_create",id:body.id,revision:"1",committedAt:stamp});}
  if(url.endsWith("capabilities"))return Response.json(caps);
  if(url.includes("/facts?"))return Response.json([]);
  if(url.includes(`/stores/${id}?`))return Response.json({store:capabilities.stores[0],aggregate:{storeId:id,period,complete:false,totals,gaps:[period],records:[],excluded:[]},growth:null,capturedAt:stamp});
  return Response.json({rows:[{store:capabilities.stores[0],complete:false,state:"data_incomplete",totals,growth:null,gapCount:1,excludedCount:0,recordCount:0}],total:1,page:1,summary:totals,summaryComplete:false,states:{loss:0,break_even:0,recorded_complete:0,data_incomplete:1},capturedAt:stamp});
 }));
 render(<QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}><CockpitPage mode="stores" /></QueryClientProvider>);
 fireEvent.click(await screen.findByRole("button",{name:"查看分析"}));fireEvent.click(await screen.findByRole("button",{name:"录入经营数据"}));
 for(const label of ["销售收入（退款前）","退款","本期已销售商品采购成本","物流成本","平台费用","广告成本","其他成本"])fireEvent.change(screen.getByLabelText(label),{target:{value:"0"}});
 fireEvent.click(screen.getByRole("button",{name:"保存经营数据"}));fireEvent.click(await screen.findByRole("button",{name:"重试原操作"}));await screen.findByText("已保存，回执版本 V1。");
 expect(writes[1]).toEqual(writes[0]);expect(screen.queryByRole("button",{name:"保存经营数据"})).not.toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"录入经营数据"}));for(const label of ["销售收入（退款前）","退款","本期已销售商品采购成本","物流成本","平台费用","广告成本","其他成本"])fireEvent.change(screen.getByLabelText(label),{target:{value:"0"}});fireEvent.click(screen.getByRole("button",{name:"保存经营数据"}));await waitFor(()=>expect(writes).toHaveLength(3));expect(JSON.parse(writes[2].body).id).not.toBe(JSON.parse(writes[0].body).id);
});

it("keeps unknown old-scope evidence while explicitly reconfiguring the current goal",async()=>{
 const writes:{body:string,key:string}[]=[];let lost=false;const newStore="123e4567-e89b-42d3-a456-426614174002";
 const head={goalId:id,revision:"1",scopeValid:false,canReconfigure:true};
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit)=>{
  if(init.method==="POST"){
   writes.push({body:String(init.body),key:new Headers(init.headers).get("Idempotency-Key")!});
   if(writes.length===1){lost=true;return Response.json({code:"OUTCOME_UNKNOWN"},{status:502});}
   if(writes.length===2)return Response.json({code:"FORBIDDEN"},{status:403});
   const body=JSON.parse(String(init.body));return Response.json({commandId:writes[2].key,operation:"goal_update",id:body.id,revision:"2",committedAt:"2026-10-10T01:00:00Z"});
  }
  if(url.endsWith("capabilities"))return Response.json(lost?{...capabilities,stores:[{...capabilities.stores[0],id:newStore,name:"现授权店铺"}]}:capabilities);
  return Response.json(lost?{...emptyGoal,goalUnavailable:true,head}:emptyGoal);
 }));
 // Fix the goal ID so the authoritative head can identify the original unknown request.
 const random=vi.spyOn(crypto,"randomUUID").mockReturnValue(id);
 mount();await screen.findByText("目标配置");fireEvent.click(screen.getByRole("checkbox",{name:/真实店铺/}));fireEvent.change(screen.getByLabelText("目标净利润（人民币元）"),{target:{value:"100"}});await waitFor(()=>expect(screen.getByRole("button",{name:"保存并启用"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"保存并启用"}));
 fireEvent.click(await screen.findByRole("button",{name:"重试原操作"}));
 fireEvent.click(await screen.findByRole("button",{name:"保留原操作并维护当前版本"}));
 fireEvent.click(await screen.findByRole("checkbox",{name:/现授权店铺/}));fireEvent.change(screen.getByLabelText("目标净利润（人民币元）"),{target:{value:"200"}});random.mockRestore();fireEvent.click(screen.getByRole("button",{name:"保存并启用"}));
 await screen.findByText("已保存，回执版本 V2。");expect(writes[1]).toEqual(writes[0]);expect(JSON.parse(writes[2].body)).toMatchObject({id,expectedRevision:"1",goal:{profit:20000,storeIds:[newStore]}});expect(writes[2].key).not.toBe(writes[0].key);expect(sessionStorage.length).toBe(1);expect(sessionStorage.getItem(sessionStorage.key(0)!)).toContain(writes[0].key);
});
