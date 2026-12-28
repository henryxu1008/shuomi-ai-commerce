import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { CockpitPage } from "./cockpit-page";
const id = "123e4567-e89b-42d3-a456-426614174000";
const context = vi.hoisted(() => ({ effectiveMemberId:"member-a", user:{id:"actor-a"},effectiveOrganization:{id:"org-a"},operationsCockpitAvailable:true,permissions:["workbench.cockpit.alerts.read"],isLoading:false,isSwitching:false,selectionRequired:false,error:null,blockingError:null,retry:vi.fn(),registerOrganizationSwitchGuard:()=>()=>{} }));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>context}));
vi.mock("next/link",()=>({default:({href,children,...props}:React.AnchorHTMLAttributes<HTMLAnchorElement>)=><a href={href} {...props}>{children}</a>}));
const route = vi.hoisted(() => ({ search: "" }));
vi.mock("next/navigation", () => ({ useSearchParams: () => new URLSearchParams(route.search) }));
const caps={access:{goalsRead:true,goalsCreate:true,goalsManage:false,storesRead:true,factsWrite:false,alertsRead:true,adviceRead:true},today:"2026-10-10",stores:[{id,name:"真实店铺",platform:"shein",region:"US",status:"active"}]};
const rules={rules:[],total:61,summary:{total:61,critical:1,attention:25,data:35},page:1,capturedAt:"2026-10-10T01:00:00Z",goalUnavailable:false,observations:{state:"unavailable",exceptional:0,complete:false,sources:[],latest:[],actionPath:"/workbench/store-orders"}};
const period = { startDate: "2026-09-01", endDate: "2026-09-30" };
const goalRule = {
 id: "goal_assessment:example:1:2026-09-29",
 kind: "goal_assessment", level: "attention", title: "利润目标需关注", reason: "尚未达到利润进度阈值",
 advice: "核查目标和收入成本", actionPath: "/workbench/overview/goals", actionLabel: "查看目标依据",
 source: "manual", capturedAt: rules.capturedAt, period: { ...period, endDate: "2026-09-29" },
};
const storeRule = {
 ...goalRule, id: "data_missing:" + id, kind: "data_missing", level: "data", title: "店铺经营数据缺失",
 actionPath: "/workbench/overview/stores?" + new URLSearchParams({ storeId: id, ...period }), storeId: id, period,
};
const visibleRules = { ...rules, rules: [goalRule, storeRule], total: 2, summary: { total: 2, critical: 0, attention: 1, data: 1 } };
const totals={revenue:0,refunds:0,procurement:0,logistics:0,platform:0,advertising:0,other:0,netRevenue:0,netProfit:0,margin:null};
const matrix={rows:[{store:caps.stores[0],complete:false,state:"data_incomplete",totals,growth:null,gapCount:1,excludedCount:0,recordCount:0}],total:60,page:1,summary:totals,summaryComplete:false,states:{loss:10,break_even:10,recorded_complete:10,data_incomplete:30},capturedAt:rules.capturedAt};
const client=()=>new QueryClient({defaultOptions:{queries:{retry:false}}});
beforeEach(()=>{
 window.history.replaceState(null,"","/");route.search="";context.effectiveMemberId="member-a";context.effectiveOrganization={id:"org-a"};
 HTMLDialogElement.prototype.showModal = function () { this.open = true; this.querySelector("button")?.focus(); };
 HTMLDialogElement.prototype.close = function () { this.open = false; };
});
it("keeps selected stores across name searches, allows removal, and rechecks both stores for comparison",async()=>{
 const second={...caps.stores[0],id:"123e4567-e89b-42d3-a456-426614174001",name:"第二店"};
 const requests:URLSearchParams[]=[];
 context.permissions=["workbench.cockpit.stores.read"];
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
   if(url.endsWith("capabilities"))return Response.json({...caps,stores:[caps.stores[0],second]});
   const params=new URL(url,"https://app.test").searchParams;
   requests.push(params);
   const stores=params.get("search")?[second]:[caps.stores[0],second];
   return Response.json({...matrix,rows:stores.map(store=>({...matrix.rows[0],store}))});
 }));
 render(<QueryClientProvider client={client()}><CockpitPage mode="stores"/></QueryClientProvider>);
 fireEvent.click(await screen.findByLabelText("选择真实店铺"));
 fireEvent.change(screen.getByLabelText("搜索店铺"),{target:{value:"第二"}});
 await waitFor(()=>expect(screen.queryByLabelText("选择真实店铺")).toBeNull());
 fireEvent.click(await screen.findByLabelText("选择第二店"));
 const compare = screen.getByRole("button",{name:"开始对比"});
 expect(compare).toBeEnabled();
 expect(requests.at(-1)?.getAll("storeId")).toEqual([]);
 fireEvent.click(compare);
 await screen.findByText("已选店铺同周期比较");
 expect(requests.at(-1)?.getAll("storeId")).toEqual([id,second.id]);
 expect(requests.at(-1)?.get("search")).toBe("");
 fireEvent.click(screen.getByRole("button",{name:"移除真实店铺"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"开始对比"})).toBeDisabled());
 expect(screen.getByLabelText("选择第二店")).toBeChecked();
 fireEvent.click(screen.getByRole("button",{name:"重置"}));
 await waitFor(()=>expect(screen.getByLabelText("选择第二店")).not.toBeChecked());
});

it("preserves every linked store in the matrix and never opens an arbitrary first-store detail",async()=>{
 const other="123e4567-e89b-42d3-a456-426614174001";
 route.search = `storeId=${id}&storeId=${other}&startDate=2026-09-01&endDate=2026-09-30`;
 context.permissions=["workbench.cockpit.stores.read"];
 const requests:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{requests.push(url);return Response.json(url.endsWith("capabilities")?caps:matrix);}));
 render(<QueryClientProvider client={client()}><CockpitPage mode="stores"/></QueryClientProvider>);
 await screen.findByLabelText("选择真实店铺");
 const matrixURL=requests.find(url=>url.includes("stores?"))!;
 expect(new URL(matrixURL,"https://app.test").searchParams.getAll("storeId")).toEqual([id,other]);
 expect(requests.some(url=>url.includes(`stores/${id}`))).toBe(false);
 fireEvent.click(screen.getByRole("button",{name:"重置"}));
 await waitFor(()=>expect(new URL(requests.at(-1)!,"https://app.test").searchParams.getAll("storeId")).toEqual([]));
});
afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks();});

it.each(["alerts","advice"] as const)("%s shows the full count and sends bounded search while resetting pagination",async mode=>{
 context.permissions=[`workbench.cockpit.${mode}.read`];
 const requests:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{requests.push(url);return Response.json(url.endsWith("capabilities")?caps:rules);}));
 render(<QueryClientProvider client={client()}><CockpitPage mode={mode}/></QueryClientProvider>);
 if (mode === "alerts") {
  for (const [label, count] of [["全部预警", "61"], ["目标异常", "1"], ["需关注", "25"], ["数据提醒", "35"]]) {
   const card = await screen.findByRole("group", {name: label});
   expect(within(card).getByText(count, {selector: "strong"})).toBeVisible();
  }
 } else {
  const queue = await screen.findByRole("region", {name: "建议队列"});
  expect(within(queue).getByText("61 条")).toBeVisible();
 }
 fireEvent.click(screen.getByRole("button",{name:"下一页"}));
 await waitFor(()=>expect(requests.at(-1)).toContain("page=2"));
 fireEvent.change(screen.getByLabelText(mode === "alerts" ? "搜索预警或店铺" : "搜索建议或店铺"),{target:{value:"真实"}});
 await waitFor(()=>{const q=new URL(requests.at(-1)!,"https://app.test").searchParams;expect(q.get("search")).toBe("真实");expect(q.get("page")).toBe("1");});
});

it("summarizes covered order exceptions separately and links to the same store's exceptional orders", async () => {
 const source = { storeId: id, syncId: id, status: "completed", observedAt: "2026-10-10T01:00:00Z", start: "2026-09-10T00:00:00Z", end: "2026-10-10T00:00:00Z", errorCode: "" };
 const observations = { ...rules.observations, state: "latest_incomplete", exceptional: 3, sources: [source] };
 context.permissions = ["workbench.cockpit.alerts.read", "workbench.cockpit.advice.read"];
 route.search = new URLSearchParams({ storeId: id }).toString();
 vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.endsWith("capabilities?storeId="+id) ? caps : { ...visibleRules, observations })));
 const queryClient = client();
 const view = render(<QueryClientProvider client={queryClient}><CockpitPage mode="alerts" /></QueryClientProvider>);
 const summary = await screen.findByRole("region", { name: "订单履约异常" });
 expect(within(summary).getByText("3 笔")).toBeVisible();
 expect(within(summary).getByText(/仅统计已同步的 SHEIN 订单/)).toBeVisible();
 expect(within(summary).getByText(/最近同步未完成/)).toBeVisible();
 fireEvent.click(within(summary).getByText("查看店铺与统计范围"));
 expect(within(summary).getByText("真实店铺")).toBeVisible();
 const link = within(summary).getByRole("link", { name: "查看异常订单" });
 const destination = new URL(link.getAttribute("href")!, window.location.origin);
 expect(destination.pathname).toBe("/workbench/store-orders/records");
 expect(Object.fromEntries(destination.searchParams)).toEqual({ status: "exceptional", storeId: id });
 expect(within(screen.getByRole("group", { name: "全部预警" })).getByText("2")).toBeVisible();

 view.rerender(<QueryClientProvider client={queryClient}><CockpitPage mode="advice" /></QueryClientProvider>);
 expect(await screen.findByRole("region", { name: "建议队列" })).toBeVisible();
 expect(screen.queryByRole("region", { name: "订单履约异常" })).not.toBeInTheDocument();
 expect(screen.queryByText(/平台订单观察/)).not.toBeInTheDocument();
});

it("does not present an incomplete sync with no saved sources as zero abnormal orders", async () => {
 context.permissions = ["workbench.cockpit.alerts.read"];
 const observations = { ...rules.observations, state: "incomplete" };
 vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.endsWith("capabilities") ? caps : { ...rules, observations })));
 render(<QueryClientProvider client={client()}><CockpitPage mode="alerts" /></QueryClientProvider>);
 const summary = await screen.findByRole("region", { name: "订单履约异常" });
 expect(within(summary).getByText("暂无数据")).toBeVisible();
 expect(within(summary).queryByText("0 笔")).not.toBeInTheDocument();
});

it.each([goalRule, storeRule])("opens the original $kind alert with its query period", async rule => {
 context.permissions = ["workbench.cockpit.alerts.read", "workbench.cockpit.advice.read"];
 route.search = new URLSearchParams(period).toString();
 window.history.replaceState(null, "", "/workbench/overview/advice?" + route.search);
 const fetch = vi.fn(async (url: string) => Response.json(url.includes("/capabilities") ? caps : visibleRules));
 vi.stubGlobal("fetch", fetch);
 const queryClient = client();
 const renderMode = (mode: "advice" | "alerts") =>
  <QueryClientProvider client={queryClient}><CockpitPage mode={mode}/></QueryClientProvider>;
 const view = render(renderMode("advice"));
 fireEvent.click(await screen.findByRole("button", { name: new RegExp(rule.title) }));
 const link = screen.getByRole("link", { name: "查看原预警" });
 const expected = { ...period, kind: rule.kind, level: rule.level, ruleId: rule.id, ...("storeId" in rule ? { storeId: rule.storeId } : {}) };
 const target = new URL(link.getAttribute("href")!, window.location.origin);
 expect(target.pathname).toBe("/workbench/overview/alerts");
 expect(Object.fromEntries(target.searchParams)).toEqual(expected);

 // The App Router can render the destination before committing browser history.
 route.search = target.search;
 view.rerender(renderMode("alerts"));
 expect(await screen.findByRole("heading", { name: rule.title })).toBeVisible();
 const other = rule === goalRule ? storeRule : goalRule;
 expect(screen.queryByRole("heading", { name: other.title })).not.toBeInTheDocument();
 const alertRequest = fetch.mock.calls.find(([url]) => url.includes("/alerts?"))![0];
 const { ruleId, ...filters } = expected;
 expect(Object.fromEntries(new URL(alertRequest, window.location.origin).searchParams)).toMatchObject(filters);
 expect(new URL(alertRequest, window.location.origin).searchParams.has("ruleId")).toBe(false);
 expect(ruleId).toBe(rule.id);
});

it("shows no return link when the current member lacks alert read access", async () => {
 context.permissions = ["workbench.cockpit.advice.read"];
 const adviceOnly = { ...caps, access: { ...caps.access, alertsRead: false } };
 vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.endsWith("capabilities") ? adviceOnly : visibleRules)));
 render(<QueryClientProvider client={client()}><CockpitPage mode="advice"/></QueryClientProvider>);
 expect(await screen.findByRole("heading", { name: goalRule.title })).toBeVisible();
 expect(screen.queryByRole("link", { name: "查看原预警" })).not.toBeInTheDocument();
});

it("reports that a linked alert is unavailable without opening another rule", async () => {
 context.permissions = ["workbench.cockpit.alerts.read"];
 route.search = "ruleId=obsolete";
 vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.includes("/capabilities") ? caps : visibleRules)));
 render(<QueryClientProvider client={client()}><CockpitPage mode="alerts"/></QueryClientProvider>);
 expect(await screen.findByText("当前结果中没有这条原预警。")).toBeVisible();
 expect(screen.queryByRole("heading", { name: goalRule.title })).not.toBeInTheDocument();
 expect(screen.queryByRole("heading", { name: storeRule.title })).not.toBeInTheDocument();
});

it("opens store analysis as a dialog and returns focus to the same filtered row", async () => {
 context.permissions = ["workbench.cockpit.stores.read"];
 vi.stubGlobal("fetch", vi.fn(async (url: string) => {
  if (url.endsWith("capabilities")) return Response.json(caps);
  if (url.includes("/facts?")) return Response.json([]);
  if (url.includes(`/stores/${id}?`)) {
   return Response.json({
    store: caps.stores[0], growth: null, capturedAt: rules.capturedAt,
    aggregate: { storeId: id, period: { startDate: "2026-10-03", endDate: "2026-10-09" }, complete: false, totals, gaps: [], records: [], excluded: [] },
   });
  }
  return Response.json(matrix);
 }));
 const user = userEvent.setup();
 render(<QueryClientProvider client={client()}><CockpitPage mode="stores" /></QueryClientProvider>);
 const search = await screen.findByLabelText("搜索店铺");
 await user.type(search, "真实");
 const trigger = await screen.findByRole("button", { name: "查看分析" });
 await user.click(trigger);
 const dialog = await screen.findByRole("dialog", { name: "真实店铺 · 经营分析" });
 expect(within(dialog).getByText(/SHEIN · US/)).toBeVisible();
 expect(await within(dialog).findByText("经营趋势")).toBeVisible();
 expect(within(dialog).getByRole("button", { name: "关闭经营分析" })).toHaveFocus();
 expect(within(dialog).queryByRole("button", { name: "录入经营数据" })).not.toBeInTheDocument();
 fireEvent(dialog, new Event("cancel", { cancelable: true }));
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
 expect(trigger).toHaveFocus();
 expect(search).toHaveValue("真实");
});

it("matrix platform and site selection uses capabilities, resets page and comparison",async()=>{
 context.permissions=["workbench.cockpit.stores.read"];
 const requests:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{requests.push(url);return Response.json(url.endsWith("capabilities")?caps:matrix);}));
 render(<QueryClientProvider client={client()}><CockpitPage mode="stores"/></QueryClientProvider>);
 fireEvent.click(await screen.findByLabelText("选择真实店铺"));
 fireEvent.click(screen.getByRole("button",{name:"下一页"}));
 await waitFor(()=>expect(requests.at(-1)).toContain("page=2"));
 fireEvent.change(screen.getByLabelText("平台"),{target:{value:"shein"}});
 fireEvent.change(screen.getByLabelText("站点"),{target:{value:"US"}});
 await waitFor(()=>{const q=new URL(requests.at(-1)!,"https://app.test").searchParams;expect(q.get("platform")).toBe("shein");expect(q.get("region")).toBe("US");expect(q.get("page")).toBe("1");});
 expect(screen.getByLabelText("选择真实店铺")).not.toBeChecked();
 expect(screen.getByRole("button",{name:"开始对比"})).toBeDisabled();
});

it("refresh failure and organization switch hide previous summary",async()=>{
 context.permissions=["workbench.cockpit.alerts.read"];
 let failed=false;
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>url.endsWith("capabilities")?Response.json(caps):failed?Response.json({code:"UNAVAILABLE"},{status:503}):Response.json(rules)));
 const queryClient=client(),ui=()=> <QueryClientProvider client={queryClient}><CockpitPage mode="alerts"/></QueryClientProvider>;
 const view=render(ui());await screen.findByText("61",{selector:"strong"});
 failed=true;fireEvent.click(screen.getByRole("button",{name:"刷新数据"}));
 await waitFor(()=>expect(screen.queryByText("61",{selector:"strong"})).not.toBeInTheDocument());
 context.effectiveOrganization={id:"org-b"};view.rerender(ui());
 await waitFor(()=>expect(screen.queryByText("61",{selector:"strong"})).not.toBeInTheDocument());
});

it("unreadable existing goal is never presented as an unconfigured goal",async()=>{
 context.permissions=["workbench.cockpit.goals.read"];
 const unavailable={goal:null,evaluation:null,head:{goalId:id,revision:"2",scopeValid:false,canReconfigure:true},goalUnavailable:true,capturedAt:rules.capturedAt,basis:[]};
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>Response.json(url.endsWith("capabilities")?caps:unavailable)));
 render(<QueryClientProvider client={client()}><CockpitPage mode="goals"/></QueryClientProvider>);
 expect(await screen.findByText("当前目标关联店铺不可访问")).toBeVisible();
 expect(screen.getAllByText("无法读取",{selector:"strong"})).toHaveLength(3);
 expect(screen.queryByText("尚未设置")).not.toBeInTheDocument();
 expect(screen.queryByText("尚未选择经营范围")).not.toBeInTheDocument();
 expect(screen.getByText("版本记录不可读取，原目标仍保留。")).toBeVisible();
 expect(screen.getByRole("link",{name:"维护经营目标"})).toHaveAttribute("href","/workbench/overview/goals/settings");
});

it("opens the requested store even when the whole directory exceeds 500, and keeps its scope while searching", async () => {
 context.permissions = ["workbench.cockpit.stores.read"];
 route.search = `storeId=${id}`;
 const paths: string[] = [];
 vi.stubGlobal("fetch", vi.fn(async (url: string) => {
  paths.push(url);
  if (url.endsWith("capabilities")) return Response.json({code:"INVALID_REQUEST"}, {status:400});
  if (url.endsWith("capabilities?storeId=" + id)) return Response.json(caps);
  if (url.includes("/facts?")) return Response.json([]);
  if (url.includes(`/stores/${id}?`)) return Response.json({
   store: caps.stores[0], growth: null, capturedAt: rules.capturedAt,
   aggregate: { storeId:id, period:{startDate:"2026-10-03",endDate:"2026-10-09"}, complete:false, totals, gaps:[], records:[], excluded:[] },
  });
  return Response.json(matrix);
 }));
 render(<QueryClientProvider client={client()}><CockpitPage mode="stores" /></QueryClientProvider>);
 const dialog = await screen.findByRole("dialog", { name: "真实店铺 · 经营分析" });
 fireEvent(dialog, new Event("cancel", { cancelable: true }));
 fireEvent.change(screen.getByLabelText("搜索店铺"), {target:{value:"US"}});
 await waitFor(()=>expect(paths.some(path=>path.includes("search=US"))).toBe(true));
 expect(paths.filter(path=>path.includes("capabilities"))).toEqual(["/api/operations-cockpit/capabilities?storeId="+id]);
 expect(paths.filter(path=>path.includes("/stores?")).every(path=>new URL(path,"https://app.test").searchParams.get("storeId")===id)).toBe(true);
 expect(screen.getByRole("link",{name:"查看全部店铺"})).toHaveAttribute("href",expect.stringContaining("/workbench/overview/stores?startDate="));
});

it.each(["storeId=", "storeId=bad", `storeId=${id}&storeId=${id}`])("does not open all stores for a malformed link %s", async search => {
 context.permissions = ["workbench.cockpit.stores.read"];
 route.search = search;
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json(caps)));
 render(<QueryClientProvider client={client()}><CockpitPage mode="stores" /></QueryClientProvider>);
 expect(await screen.findByText(/店铺范围无效/)).toBeVisible();
 expect(fetch).not.toHaveBeenCalled();
});

it("drops old matrix counts and requests fresh store detail and facts on a member switch",async()=>{
 context.permissions=["workbench.cockpit.stores.read"];
 route.search="storeId="+id;
 const reads:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async (url:string)=>{
   if(url.includes("capabilities?"))return Response.json(caps);
   reads.push(url);
   if(context.effectiveMemberId==="member-b")return Response.json({code:"FORBIDDEN"},{status:403});
   if(url.includes("/facts?"))return Response.json([]);
   if(url.includes("/stores/"+id+"?"))return Response.json({
    store:caps.stores[0],growth:null,capturedAt:rules.capturedAt,
    aggregate:{storeId:id,period:{startDate:"2026-10-03",endDate:"2026-10-09"},complete:false,totals,gaps:[],records:[],excluded:[]},
   });
   return Response.json(matrix);
 }));
 const cache=new QueryClient({defaultOptions:{queries:{retry:false,staleTime:30000}}});
 const renderStores=()=> <QueryClientProvider client={cache}><CockpitPage mode="stores"/></QueryClientProvider>;
 const view=render(renderStores());
 await screen.findByText("经营趋势");
 await screen.findByText("当前授权店铺");
 reads.length=0;
 context.effectiveMemberId="member-b";
 view.rerender(renderStores());
 await waitFor(()=>expect(reads.some(url=>url.includes("/stores?"))).toBe(true));
 await waitFor(()=>expect(reads.some(url=>url.includes("/stores/"+id+"?"))).toBe(true));
 expect(reads.some(url=>url.includes("/facts?"))).toBe(true);
 expect(screen.queryByText("经营趋势")).not.toBeInTheDocument();
 expect(screen.queryByText("当前授权店铺")).not.toBeInTheDocument();
});

it.each(["alerts","advice"] as const)("opens a single-store %s link without requiring financial detail access or all stores",async mode=>{
 context.permissions=["workbench.cockpit."+mode+".read"];
 route.search="storeId="+id;
 const reads:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async (path:string)=>{
   reads.push(path);
   if(path.endsWith("capabilities"))return Response.json({code:"INVALID_REQUEST"},{status:400});
   if(path.includes("capabilities?"))return Response.json({...caps,access:{...caps.access,storesRead:false,alertsRead:mode==="alerts",adviceRead:mode==="advice"}});
   return Response.json(visibleRules);
 }));
 render(<QueryClientProvider client={client()}><CockpitPage mode={mode}/></QueryClientProvider>);
 await waitFor(()=>expect(reads.some(path=>path.includes("/"+mode+"?"))).toBe(true));
 expect(reads.every(path=>path.includes("storeId="+id))).toBe(true);
 expect(screen.getByRole("link",{name:"查看全部店铺"})).toHaveAttribute("href",expect.stringContaining("/overview/"+mode+"?startDate="));
});

it("does not resurrect the previous store and totals when clearing a denied search within the cache lifetime",async()=>{
 context.permissions=["workbench.cockpit.stores.read"];
 route.search="storeId="+id;
 const paths:string[]=[];
 let denied=false;
 let release!:()=>void;
 const hold=new Promise<void>(resolve=>{release=resolve;});
 vi.stubGlobal("fetch",vi.fn(async (url:string)=>{
   if(url.includes("capabilities?"))return Response.json(caps);
   if(url.includes("/facts?"))return Response.json([]);
   if(url.includes("/stores/"+id+"?"))return Response.json({
    store:caps.stores[0],growth:null,capturedAt:rules.capturedAt,
    aggregate:{storeId:id,period:{startDate:"2026-10-03",endDate:"2026-10-09"},complete:false,totals,gaps:[],records:[],excluded:[]},
   });
   if(url.includes("/stores?"))paths.push(url);
   if(!denied)return Response.json(matrix);
   if(!url.includes("search=x"))await hold;
   return Response.json({code:"FORBIDDEN"},{status:403});
 }));
 const cache=new QueryClient({defaultOptions:{queries:{retry:false,staleTime:30000}}});
 render(<QueryClientProvider client={cache}><CockpitPage mode="stores"/></QueryClientProvider>);
 const dialog=await screen.findByRole("dialog");
 fireEvent(dialog,new Event("cancel",{cancelable:true}));
 await screen.findByText("当前授权店铺");
 denied=true;
 const search=screen.getByLabelText("搜索店铺");
 fireEvent.change(search,{target:{value:"x"}});
 await screen.findByText(/当前成员、模块或店铺权限已不可用/);
 expect(screen.queryByText("当前授权店铺")).not.toBeInTheDocument();
 fireEvent.change(search,{target:{value:""}});
 try{
   expect(screen.queryByText("当前授权店铺")).not.toBeInTheDocument();
   expect(screen.queryByRole("button",{name:"查看分析"})).not.toBeInTheDocument();
   await waitFor(()=>expect(paths.filter(p=>p===paths[0])).toHaveLength(2));
 }finally{release();}
 await screen.findByText(/当前成员、模块或店铺权限已不可用/);
 expect(screen.queryByText("当前授权店铺")).not.toBeInTheDocument();
});
