import { webcrypto } from "node:crypto";
import { installCreationLocks } from "../resources/creation-lock.fixture";
import {act,cleanup,fireEvent,render,screen,waitFor,within} from "@testing-library/react";
import {beforeEach,afterEach,it,expect,vi} from "vitest";
import {ProjectPage} from "./project-page";
import ProjectLanding from "@/app/workbench/ai/projects/page";
import ActiveProjectList from "@/app/workbench/ai/projects/active/page";
import RecentProjectList from "@/app/workbench/ai/projects/recent/page";
import ArchivedProjectList from "@/app/workbench/ai/projects/archived/page";
import ProjectDetail from "@/app/workbench/ai/projects/[projectId]/page";
import {ProjectError} from "@/lib/api/project-center";
const f=vi.hoisted(()=>({request:vi.fn(),research:vi.fn(),overview:vi.fn(),push:vi.fn(),context:{retry:vi.fn(),user:{id:"user-a"},effectiveOrganization:{id:"org-a"} as {id:string;capabilities?:{"workbench.chat.use":boolean}},aiWorkbenchAvailable:false,aiWorkbenchExecutionKind:undefined as "product.content.localize"|"product.title.optimize"|undefined,permissions:["workbench.project.read","workbench.project.manage"],projectCenterAvailable:true,isLoading:false,isSwitching:false,selectionRequired:false,error:null,blockingError:null,registerOrganizationSwitchGuard:()=>()=>{}}}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>f.context}));
vi.mock("@/lib/api/project-center",async original=>({...await original<typeof import("@/lib/api/project-center")>(),projectRequest:f.request,projectOverviewRequest:f.overview}));
vi.mock("next/navigation",()=>({useRouter:()=>({push:f.push})}));
vi.mock("@/lib/api/market-research",async original=>({...await original<object>(),researchRequest:f.research}));
vi.mock("./research-analysis-flow",async original=>({...await original<object>(),ResearchAnalysisFlow:()=>null}));
const id="550e8400-e29b-41d4-a716-446655440000";
const storageKey='project-center:intent:["user-a","org-a"]';
const p={id,title:"原企业项目",goal:"长期目标",kind:"OTHER",dueDate:"",revision:1,archived:false,createdAt:"2026-10-09T00:00:00Z",updatedAt:"2026-10-09T00:00:00Z",storeScope:false,references:[],taskTotal:0,taskCompleted:0,taskPending:0,taskSummaryAvailable:true};
const metrics={activeProjects:35,todayUpdatedProjects:4,storeProjects:20,generalProjects:15,waitingTasks:2,timeZone:"Asia/Singapore",today:"2026-10-11",stores:[{id:"store-a",name:"授权一号店"}],storesAvailable:true};
beforeEach(()=>{vi.stubGlobal("crypto",webcrypto);installCreationLocks();localStorage.clear();f.context.user={id:"user-a"};f.context.effectiveOrganization={id:"org-a",capabilities:undefined};f.context.aiWorkbenchAvailable=false;f.context.aiWorkbenchExecutionKind=undefined;f.context.isSwitching=false;f.context.projectCenterAvailable=true;f.context.permissions=["workbench.project.read","workbench.project.manage"];f.overview.mockReset();f.overview.mockResolvedValue(metrics);f.request.mockReset();f.research.mockReset().mockResolvedValue({items:[],incomplete:false});f.push.mockReset();sessionStorage.clear();f.request.mockResolvedValue({projects:[],next:""});HTMLDialogElement.prototype.showModal=vi.fn();HTMLDialogElement.prototype.close=vi.fn();});
afterEach(()=>{cleanup();sessionStorage.clear();localStorage.clear();Reflect.deleteProperty(navigator,"locks");vi.unstubAllGlobals();});
async function createProject(container:HTMLElement=document.body,goal="原项目目标"){
 const ui=within(container);
 const add=await ui.findByRole("button",{name:"＋ 新建项目"});
 await waitFor(()=>expect(add).toBeEnabled());
 fireEvent.click(add);
 const title=ui.getByLabelText("项目名称");
 fireEvent.change(title,{target:{value:"原项目名称"}});
 fireEvent.change(ui.getByLabelText("项目目标"),{target:{value:goal}});
 fireEvent.submit(title.closest("form")!);
}
const creates=()=>f.request.mock.calls.filter(c=>c[4]?.path==="").map(c=>c[4]);
const retryCreate=()=>screen.findByRole("button",{name:"重试原操作"});
const created={id,revision:1,replayed:false};

it.each(["OUTCOME_UNKNOWN","DEPENDENCY_UNAVAILABLE","wrong revision"])("reuses only the original unacknowledged create across tabs after %s",async failure=>{
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,intent)=>{
  if(!intent)return {projects:[],next:""};
  if(creates().length===1){
   if(failure==="wrong revision")return {...created,revision:2};
   throw new ProjectError(failure);
  }
  return {...created,replayed:intent.key===creates()[0].key};
 });
 const first=render(<ProjectPage/>);
 await createProject();await retryCreate();
 const original=creates()[0];
 const saved=sessionStorage.getItem(storageKey)!;
 const shared=JSON.stringify(localStorage);
 expect(shared).not.toMatch(/原项目目标|原项目名称/);
 first.unmount();sessionStorage.clear();
 const second=render(<ProjectPage/>);
 await createProject(document.body,"另一目标");await waitFor(()=>expect(f.push).toHaveBeenCalledTimes(1));
 expect(creates()[1].key).not.toBe(original.key);
 await createProject();await waitFor(()=>expect(f.push).toHaveBeenCalledTimes(2));
 expect(creates()[2]).toEqual(original);
 expect(shared).toContain(original.key);
 expect(localStorage.length).toBe(0);
 second.unmount();sessionStorage.setItem(storageKey,saved);
 render(<ProjectPage/>);
 // A restored tab with a complete original request can only replay that exact key.
 fireEvent.click(await retryCreate());
 await waitFor(()=>expect(f.push).toHaveBeenCalledTimes(3));
 expect(creates()[3]).toEqual(original);
 await createProject();await waitFor(()=>expect(f.push).toHaveBeenCalledTimes(4));
 expect(creates()[4].key).not.toEqual(original.key);
});

it.each(["FORBIDDEN","NOT_FOUND"])("preserves another tab's unconfirmed creation on %s",async code=>{
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,intent)=>{
  if(!intent)return {projects:[],next:""};
  if(creates().length===1)throw new ProjectError("OUTCOME_UNKNOWN");
  if(creates().length===2)throw new ProjectError(code);
  return {...created,replayed:true};
 });
 for(let tab=0;tab<3;tab++){
  const view=render(<ProjectPage/>);
  await createProject();
  if(tab<2)await retryCreate();else await waitFor(()=>expect(f.push).toHaveBeenCalledOnce());
  view.unmount();sessionStorage.clear();
 }
 expect(creates()).toEqual([creates()[0],creates()[0],creates()[0]]);
 expect(localStorage.length).toBe(0);
});

it("does not let an old tab submit or erase a later unacknowledged creation",async()=>{
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,intent)=>{
  if(!intent)return {projects:[],next:""};
  if(creates().length===2)return {...created,replayed:true};
  throw new ProjectError("OUTCOME_UNKNOWN");
 });
 const view=render(<ProjectPage/>);
 await createProject();await retryCreate();
 const saved=sessionStorage.getItem(storageKey)!;
 view.unmount();sessionStorage.clear();
 const other=render(<ProjectPage/>);
 await createProject();await waitFor(()=>expect(f.push).toHaveBeenCalledOnce());
 await createProject();await retryCreate();
 const newer=creates()[2].key;
 expect(newer).not.toBe(creates()[0].key);
 other.unmount();sessionStorage.setItem(storageKey,saved);
 render(<ProjectPage/>);
 fireEvent.click(await retryCreate());
 await screen.findByText(/原创建记录已变化/);
 expect(creates()).toHaveLength(3);
 expect(JSON.stringify(localStorage)).toContain(newer);
 expect(sessionStorage.getItem(storageKey)).toBeNull();
});

it("does not queue simultaneous submissions behind the successful owner",async()=>{
 const held=Promise.withResolvers<typeof created>();
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,intent)=>intent?held.promise:{projects:[],next:""});
 const a=render(<ProjectPage/>), b=render(<ProjectPage/>);
 await createProject(a.container);await waitFor(()=>expect(creates()).toHaveLength(1));
 await createProject(b.container);
 await within(b.container).findByText(/另一页面正在提交/);
 await act(async()=>held.resolve(created));
 await waitFor(()=>expect(f.push).toHaveBeenCalledTimes(1));
 expect(creates()).toHaveLength(1);
 expect(localStorage.length).toBe(0);
});

it("retains the original request on A → B → A, ignores late success and blocks read-only replay",async()=>{
 const held=Promise.withResolvers<typeof created>();
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,intent)=>intent?(creates().length===1?held.promise:created):{projects:[],next:""});
 const view=render(<ProjectPage/>);
 await createProject();await waitFor(()=>expect(creates()).toHaveLength(1));
 f.context.user={id:"user-b"};view.rerender(<ProjectPage/>);
 await createProject();await waitFor(()=>expect(f.push).toHaveBeenCalledTimes(1));
 expect(creates()[1].key).not.toBe(creates()[0].key);
 f.context.user={id:"user-a"};f.context.permissions=["workbench.project.read"];view.rerender(<ProjectPage/>);
 await act(async()=>held.resolve(created));
 await screen.findByText(/恢复项目管理权限/);
 expect(screen.queryByText(/原项目目标/)).toBeNull();
 expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 expect(f.push).toHaveBeenCalledTimes(1);
 f.context.permissions.push("workbench.project.manage");view.rerender(<ProjectPage/>);
 const retry=await retryCreate();
 expect(screen.getByText(/原项目名称/)).toBeVisible();
 expect(screen.getByText(/原项目目标/)).toBeVisible();
 fireEvent.click(retry);await waitFor(()=>expect(f.push).toHaveBeenCalledTimes(2));
 expect(creates()[2]).toEqual(creates()[0]);
});

it("requires durable cross-tab recovery before sending a creation",async()=>{
 render(<ProjectPage/>);
 const original=Storage.prototype.setItem;
 const write=vi.spyOn(Storage.prototype,"setItem").mockImplementation(function(this: Storage,key,value){
  if(this===localStorage)throw Error("quota");
  original.call(this,key,value);
 });
 try{
  await createProject(document.body,"");
  await screen.findByText(/请填写项目名称/);
  const input=screen.getByLabelText("项目目标");
  fireEvent.change(input,{target:{value:"已修正的目标"}});
  fireEvent.submit(input.closest("form")!);
  await screen.findByText(/检查浏览器存储/);
  expect(creates()).toHaveLength(0);
  expect(sessionStorage.getItem(storageKey)).toBeNull();
 }finally{write.mockRestore();}
});

it.each(["copy","template"])("recovers %s creation with the original project and revision across tabs",async action=>{
 const path=action==="copy"?"/"+id+"/copy":"/templates";
 const writes=()=>f.request.mock.calls.filter(c=>c[4]?.path===path);
 f.request.mockImplementation(async(_scope,url)=>{
  if(url===path)throw new ProjectError("OUTCOME_UNKNOWN");
  return url.endsWith("visit")?created:{...p,execution:{status:"STOPPED",historical:false,steps:[],completed:0}};
 });
 for(let tab=0;tab<2;tab++){
  const view=render(<ProjectPage projectId={id}/>);
  const submit=await screen.findByRole("button",{name:action==="copy"?"复制项目":"保存为模板"});
  await waitFor(()=>expect(submit).toBeEnabled());
  if(action==="template")fireEvent.change(screen.getByLabelText("模板名称"),{target:{value:"测试名称"}});
  fireEvent.click(submit);
  await screen.findByRole("button",{name:/重新提交.*请求/});
  if(action==="template"){
   expect(screen.getByLabelText("模板名称")).toBeDisabled();
   expect(screen.getByText(/原模板名称.*测试名称/)).toBeVisible();
  }
  view.unmount();sessionStorage.clear();
 }
 expect(writes()).toHaveLength(2);
 expect(writes()[1][4]).toEqual(writes()[0][4]);
});


it("links the current authorized project to a content chat",async()=>{
 f.context.aiWorkbenchAvailable=true;f.context.aiWorkbenchExecutionKind="product.content.localize";f.context.effectiveOrganization.capabilities={"workbench.chat.use":true};
 f.request.mockImplementation(async(_scope,path)=>path.endsWith("visit")?{id,revision:1,replayed:false}:p);
 render(<ProjectPage projectId={id}/>);
 expect(await screen.findByRole("link",{name:"在硕米 Chat 中讨论"})).toHaveAttribute("href",`/workbench/ai/chat/new?projectId=${id}`);
});

it("shows the original execution task in the task tab without offering to remove it",async()=>{
 const taskId="550e8400-e29b-41d4-a716-446655440009", href="/workbench/ai/tasks/"+taskId;
 f.request.mockImplementation(async(_scope,path)=>path.endsWith("/visit")?{id,revision:1,replayed:false}:{
  ...p,taskTotal:1,taskCompleted:0,taskPending:1,tasks:[{slotId:"",kind:"BUSINESS_TASK",available:true,targetId:taskId,title:"英文标题",href,taskState:"WAITING_CONFIRMATION"}],
 });
 const page=render(<ProjectPage projectId={id}/>);
 expect(await screen.findByText("0 / 1 项关联任务已完成")).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"任务"}));
 expect(screen.getByRole("link",{name:"英文标题"})).toHaveAttribute("href",href);
 expect(screen.queryByRole("button",{name:"移除关联"})).not.toBeInTheDocument();
 page.unmount();
 render(<ProjectPage projectId={id}/>);
 expect(await screen.findByText("0 / 1 项关联任务已完成")).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"任务"}));
 expect(screen.getByRole("link",{name:"英文标题"})).toHaveAttribute("href",href);
});

it("evaluates the selected steps before confirming and opens the original Chat", async () => {
 const roundId="550e8400-e29b-41d4-a716-446655440001";
 const stepId="550e8400-e29b-41d4-a716-446655440002";
 const plan={version:1,stages:[{title:"整理描述",description:"整理商品描述"},{title:"核对卖点",description:"复核商品卖点"}]};
 let started=false;
 f.request.mockImplementation(async(_scope,path,_schema,_signal,intent)=>{
  if(path.endsWith("/visit")) return {id,revision:1,replayed:false};
  if(intent?.body?.action==="start") started=true;
  if(intent?.body?.action==="open") return {id,revision:2,replayed:false,href:"/workbench/ai/chat/"+roundId};
  if(intent) return {id,revision:started?2:1,replayed:false};
  return {...p,plan,revision:started?2:1,execution:started
   ? {roundId,status:"ACTIVE",currentStepId:stepId,completed:0,steps:[{...plan.stages[1],id:stepId,state:"CURRENT"}]}
   : {status:"READY",completed:0,steps:[]}};
 });
 render(<ProjectPage projectId={id}/>);
 fireEvent.click(await screen.findByRole("button",{name:"准备执行"}));
 expect(screen.getByRole("button",{name:"评估执行条件"})).toBeDisabled();
 fireEvent.click(screen.getByRole("checkbox",{name:"核对卖点"}));
 fireEvent.click(screen.getByRole("button",{name:"评估执行条件"}));
 expect(started).toBe(false);
 fireEvent.click(await screen.findByRole("button",{name:"确认执行方案"}));
 expect(f.request.mock.calls.find(call=>call[4]?.body?.action==="start")?.[4].body.stageIndexes).toEqual([1]);
 fireEvent.click(await screen.findByRole("button",{name:"进入当前步骤"}));
 await waitFor(()=>expect(f.push).toHaveBeenCalledWith("/workbench/ai/chat/"+roundId));
});
it("reopens only the failed current step in the same round", async () => {
 const roundId = "550e8400-e29b-41d4-a716-446655440001";
 const firstId = "550e8400-e29b-41d4-a716-446655440002";
 const secondId = "550e8400-e29b-41d4-a716-446655440003";
 const first = {id:firstId,title:"英文标题",description:"根据商品资料拟写",state:"COMPLETE",resultHref:"/workbench/ai/tasks/"+firstId};
 const second = {id:secondId,title:"英文卖点",description:"根据已采用的标题拟写",state:"CURRENT"};
 let retried = false;
 f.request.mockImplementation(async (_scope,path,_schema,_signal,intent) => {
  if (path.endsWith("/visit")) return {id,revision:1,replayed:false};
  if (intent?.body?.action === "retry") {
   retried = true;
   return {id,revision:2,replayed:false};
  }
  if (intent?.body?.action === "open") return {id,revision:2,replayed:false,href:"/workbench/ai/chat/"+secondId};
  return {...p,revision:retried?2:1,execution:{roundId,status:retried?"ACTIVE":"ISSUE",currentStepId:secondId,completed:1,
   steps:[first,retried?second:{...second,taskState:"ERROR",taskHref:"/workbench/ai/tasks/"+secondId,canRetry:true}]}};
 });
 render(<ProjectPage projectId={id}/>);
 fireEvent.click(await screen.findByRole("button",{name:"重新发起此步骤"}));
 const open = await screen.findByRole("button",{name:"进入当前步骤"});
 expect(f.request.mock.calls.find(call=>call[4]?.body?.action==="retry")?.[4]).toMatchObject({
  revision:1,body:{roundId,stepId:secondId},
 });
 expect(screen.getByText("1 / 2 个步骤已完成")).toBeVisible();
 expect(screen.getByRole("link",{name:"查看成果"})).toHaveAttribute("href",first.resultHref);
 expect(f.push).not.toHaveBeenCalled();
 fireEvent.click(open);
 await waitFor(()=>expect(f.push).toHaveBeenCalledWith("/workbench/ai/chat/"+secondId));
});

it("opens the guide at the bare project-center link without loading project records",async()=>{
 render(await ProjectLanding({searchParams:Promise.resolve({})}));
 expect(screen.getByRole("heading",{name:"一个项目，从目标到任务，再到最终成果"})).toBeVisible();
 const nav=screen.getByRole("navigation",{name:"项目中心分类"});
 expect(within(nav).getAllByRole("link").map(link=>link.textContent)).toEqual(["项目指南","项目模板","我的项目","已归档"]);
 expect(within(nav).getByRole("link",{name:"项目指南"})).toHaveAttribute("aria-current","page");
 expect(screen.getByRole("link",{name:"查看项目模板"})).toHaveAttribute("href","/workbench/ai/projects/templates");
 await act(async()=>{});
 expect(f.request).not.toHaveBeenCalled();
 expect(f.overview).not.toHaveBeenCalled();
});

it("keeps filtered project-center links on the project list",async()=>{
 render(await ProjectLanding({searchParams:Promise.resolve({search:"已保存的筛选"})}));
 expect(screen.getByRole("textbox",{name:"搜索项目"})).toHaveValue("已保存的筛选");
 await waitFor(()=>expect(f.request).toHaveBeenCalled());
 expect(new URLSearchParams(f.request.mock.lastCall![1].slice(1)).get("search")).toBe("已保存的筛选");
});

it("uses the existing lookup only after confirming a project-name search",async()=>{
 render(<ProjectPage/>);
 await screen.findByText("还没有项目");
 const search=screen.getByRole("textbox",{name:"搜索项目"});
 const previousReads=f.request.mock.calls.length;
 fireEvent.change(search,{target:{value:"商品资料"}});
 expect(f.request).toHaveBeenCalledTimes(previousReads);
 fireEvent.submit(search.closest("form")!);
 await waitFor(()=>expect(new URLSearchParams(f.request.mock.lastCall![1].slice(1)).get("search")).toBe("商品资料"));
 fireEvent.click(screen.getByRole("button",{name:"重置"}));
 expect(search).toHaveValue("");
 await waitFor(()=>expect(new URLSearchParams(f.request.mock.lastCall![1].slice(1)).get("search")).toBe(""));
});

it("shows that later pages may still match an execution status",async()=>{
 f.request.mockImplementation(async (_scope,path)=>{
  const query=new URLSearchParams(path.slice(1));
  return query.get("after")==="next-page"?{projects:[p],next:""}:{projects:[],next:"next-page"};
 });
 render(<ProjectPage initialFilters={{search:"",kind:"",workScope:"",storeId:"",status:"ACTIVE"}} />);
 expect(await screen.findByText("当前页没有符合条件的项目")).toBeVisible();
 expect(screen.getByText("可以加载更多项目，继续查找。")).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"加载更多"}));
 await screen.findByRole("link",{name:"查看详情 "+p.title});
});

it.each(["active","recent","templates","archived"] as const)("exposes all project views and marks %s as current",async mode=>{
 f.request.mockResolvedValue({projects:[],templates:[],next:""});
 render(<ProjectPage mode={mode}/>);
 const nav=screen.getByRole("navigation",{name:"项目中心分类"});
 for(const [label,path] of [["项目指南",""],["项目模板","/templates"],["我的项目","/active"],["已归档","/archived"]]){
  const link=within(nav).getByRole("link",{name:label});
  expect(link).toHaveAttribute("href",`/workbench/ai/projects${path}`);
  if(path===(mode==="recent"?"/active":"/"+mode)) expect(link).toHaveAttribute("aria-current","page");
  else expect(link).not.toHaveAttribute("aria-current");
 }
 if(mode==="active") expect(screen.getByRole("link",{name:"最近访问"})).toHaveAttribute("href","/workbench/ai/projects/recent");
 await waitFor(()=>expect(f.request).toHaveBeenCalled());
});

it.each([
  {view: "active", Page: ActiveProjectList, path: "/workbench/ai/projects/active", open: /查看详情/},
  {view: "recent", Page: RecentProjectList, path: "/workbench/ai/projects/recent", open: /继续项目/},
  {view: "archived", Page: ArchivedProjectList, path: "/workbench/ai/projects/archived", open: /查看归档/},
] as const)("returns from a $view project to its filtered list", async ({view, Page, path, open}) => {
  const filters = {search: "收纳 & 样本", kind: "OTHER", workScope: "store", storeId: "store-a"};
  f.request.mockImplementation(async (_scope, requestPath) => requestPath.endsWith("/visit")
    ? {id, revision: 1, replayed: false}
    : requestPath === "/" + id ? {...p, archived: view === "archived"} : {projects: [p], next: ""});
  const list = render(await Page({searchParams: Promise.resolve({})}));
  fireEvent.click(screen.getByText("更多筛选"));
  await screen.findByRole("option", {name: "授权一号店"});
  fireEvent.change(screen.getByRole("textbox", {name: "搜索项目"}), {target: {value: filters.search}});
  fireEvent.click(screen.getByRole("button", {name: "确定"}));
  fireEvent.change(screen.getByRole("combobox", {name: "项目类型"}), {target: {value: filters.kind}});
  fireEvent.change(screen.getByRole("combobox", {name: "关联店铺"}), {target: {value: "store:store-a"}});
  const details = new URL((await screen.findByRole("link", {name: open})).getAttribute("href")!, "https://workbench.invalid");
  expect(details.pathname).toBe("/workbench/ai/projects/" + id);
  expect(Object.fromEntries(details.searchParams)).toEqual({from: view, ...filters});
  list.unmount();

  const projectView = render(await ProjectDetail({params: Promise.resolve({projectId: id}), searchParams: Promise.resolve(Object.fromEntries(details.searchParams))}));
  await screen.findByRole("heading", {name: p.title});
  const breadcrumbs = within(screen.getByRole("navigation", {name: "面包屑"}));
  expect(breadcrumbs.getByRole("link", {name: "AI工作台"})).toHaveAttribute("href", "/workbench/ai");
  const returned = new URL(breadcrumbs.getByRole("link", {name: "项目中心"}).getAttribute("href")!, "https://workbench.invalid");
  expect(returned.pathname).toBe(path);
  expect(Object.fromEntries(returned.searchParams)).toEqual(filters);
  projectView.unmount();

  render(await Page({searchParams: Promise.resolve(Object.fromEntries(returned.searchParams))}));
  expect(screen.getByRole("textbox", {name: "搜索项目"})).toHaveValue(filters.search);
  expect(screen.getByRole("combobox", {name: "项目类型"})).toHaveValue(filters.kind);
  expect(screen.getByRole("combobox", {name: "关联店铺"})).toHaveValue("store:store-a");
  await waitFor(() => expect(Object.fromEntries(new URLSearchParams(f.request.mock.lastCall![1].slice(1)))).toEqual({
    mode: view, ...filters, after: "",
  }));
});

it.each([{}, {from: "https://elsewhere.invalid/projects", search: "原搜索"}, {from: ["archived", "recent"]}])(
  "keeps a direct or unsupported return on the default project list: %j", async searchParams => {
    f.request.mockImplementation(async (_scope, requestPath) => requestPath.endsWith("/visit")
      ? {id, revision: 1, replayed: false} : p);
    render(await ProjectDetail({params: Promise.resolve({projectId: id}), searchParams: Promise.resolve(searchParams)}));
    await screen.findByRole("heading", {name: p.title});
    const breadcrumbs = within(screen.getByRole("navigation", {name: "面包屑"}));
    expect(breadcrumbs.getByRole("link", {name: "AI工作台"})).toHaveAttribute("href", "/workbench/ai");
    expect(breadcrumbs.getByRole("link", {name: "项目中心"})).toHaveAttribute("href", "/workbench/ai/projects");
  },
);

it("shows full private metrics, scopes store filters and clears them on reset",async()=>{
 render(<ProjectPage/>);fireEvent.click(screen.getByText("查看项目概况"));await screen.findByText("35");expect(screen.getByText("店铺 20 · 非店铺 15")).toBeVisible();expect(screen.getByRole("heading",{name:"项目中心",level:1})).toBeVisible();
 fireEvent.click(screen.getByText("更多筛选"));
 const store=screen.getByRole("combobox",{name:"关联店铺"});expect(store).toHaveValue("scope:all");fireEvent.change(store,{target:{value:"store:store-a"}});
 await waitFor(()=>expect(f.request.mock.calls.some(c=>{const q=new URLSearchParams(c[1].slice(1));return q.get("storeId")==="store-a" && q.get("workScope")==="store";})).toBe(true));fireEvent.change(store,{target:{value:"scope:general"}});await waitFor(()=>expect(f.request.mock.calls.some(c=>{const q=new URLSearchParams(c[1].slice(1));return q.get("workScope")==="general" && q.get("storeId")==="";})).toBe(true));fireEvent.click(screen.getByRole("button",{name:"重置"}));expect(store).toHaveValue("scope:all");
 await waitFor(()=>expect(new URLSearchParams(f.request.mock.lastCall![1].slice(1)).get("storeId")).toBe(""));expect(screen.getAllByRole("heading",{name:"项目中心",level:1})).toHaveLength(1);
});
it("shows current steps and actual start times in the project table, and filters by execution status",async()=>{
 const execution={status:"ACTIVE",roundId:id,currentStepId:id,startedAt:p.updatedAt,completed:1,
  steps:[{id:"finished",title:"已审核"},{id,title:"核对卖点"}]};
 const context=f.context as typeof f.context & {projectExecutionAvailable?:boolean};
 context.projectExecutionAvailable=true;
 try{
  const {currentStepId: _currentStepId,...withoutCurrent}=execution;
  f.request.mockResolvedValue({projects:[{...p,execution},{...p,id:id+"2",title:"还未执行"},{...p,id:id+"3",title:"暂停项目",execution:{...withoutCurrent,status:"PAUSED"}}],next:""});
  render(<ProjectPage/>);
  const table=await screen.findByRole("table",{name:"我的项目"});
  const paused=within(table).getByRole("row",{name:/原企业项目/});
  expect(within(paused).getByText("核对卖点")).toBeVisible();
  expect(within(paused).getByText("1 / 2")).toBeVisible();
  expect(paused.querySelector("time")).toHaveAttribute("datetime",p.updatedAt);
  expect(within(table).getByRole("row",{name:/还未执行/}).querySelector("time")).toBeNull();
  const pausedProject=within(table).getByRole("row",{name:/暂停项目/});
  expect(within(pausedProject).getByText("项目已暂停")).toBeVisible();
  expect(within(pausedProject).queryByText("尚未关联任务")).not.toBeInTheDocument();
  const status=within(screen.getByRole("group",{name:"执行状态"})).getByRole("button",{name:"已暂停"});
  fireEvent.click(status);
  expect(status).toHaveAttribute("aria-pressed","true");
  await waitFor(()=>expect(f.request).toHaveBeenLastCalledWith(expect.anything(),expect.stringContaining("status=PAUSED"),expect.anything(),expect.anything()));
 }finally{delete context.projectExecutionAvailable;}
});
it("keeps unknown metrics honest and does not reinstall stale overview after organization changes",async()=>{
 let finish!:(v:unknown)=>void;f.overview.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve}));f.overview.mockResolvedValue({...metrics,activeProjects:1,storeProjects:0,generalProjects:1,waitingTasks:null,stores:[],storesAvailable:false});
 const v=render(<ProjectPage/>);await waitFor(()=>expect(f.overview).toHaveBeenCalled());f.context.effectiveOrganization={id:"org-b"};v.rerender(<ProjectPage/>);await screen.findByText("关联任务状态暂不可用");f.context.effectiveOrganization={id:"org-a"};v.rerender(<ProjectPage/>);await act(async()=>finish(metrics));expect(screen.queryByText("35")).toBeNull();expect(screen.queryByRole("option",{name:"授权一号店"})).toBeNull();
});
it("clears old overview on failed refresh and offers an explicit retry",async()=>{
 render(<ProjectPage/>);fireEvent.click(screen.getByText("查看项目概况"));await screen.findByText("35");f.overview.mockRejectedValue(new ProjectError("DEPENDENCY_UNAVAILABLE"));fireEvent.click(screen.getByRole("button",{name:"刷新统计"}));await screen.findByText("项目统计暂不可用");expect(screen.queryByText("35")).toBeNull();expect(screen.getByRole("button",{name:"重试统计"})).toBeEnabled();
});
it("isolates pending private goals when colon-bearing identity and organization tuples would collide",async()=>{
 f.context.user={id:"a:b"};f.context.effectiveOrganization={id:"c"};
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,command)=>command?Promise.reject(new ProjectError("OUTCOME_UNKNOWN")):{projects:[],next:""});
 const view=render(<ProjectPage/>);await waitFor(()=>expect(screen.getByRole("button",{name:"＋ 新建项目"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"＋ 新建项目"}));fireEvent.change(screen.getByLabelText("项目名称"),{target:{value:"private title"}});fireEvent.change(screen.getByLabelText("项目目标"),{target:{value:"private goal"}});fireEvent.submit(screen.getByLabelText("项目名称").closest("form")!);await screen.findByRole("button",{name:"重试原操作"});
 f.context.user={id:"a"};f.context.effectiveOrganization={id:"b:c"};view.rerender(<ProjectPage/>);await screen.findByText("还没有项目");await waitFor(()=>expect(screen.getByRole("button",{name:"＋ 新建项目"})).toBeEnabled());expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
 expect(f.request.mock.calls.filter(c=>c[4]).every(c=>c[0].userId==="a:b" && c[0].organizationId==="c")).toBe(true);
 f.context.user={id:"a:b"};f.context.effectiveOrganization={id:"c"};view.rerender(<ProjectPage/>);await screen.findByRole("button",{name:"重试原操作"});
});
it("releases a recovered operation after definitive revision rejection so fresh editing is possible",async()=>{
 const intent={path:"/"+id+"/archive",method:"POST",body:{},key:id,revision:1};
 sessionStorage.setItem(storageKey,JSON.stringify(intent));
 f.request.mockImplementation(async(_scope,path,_schema,_signal,command)=>command && !path.endsWith("visit")?Promise.reject(new ProjectError("REVISION_MISMATCH")):path.endsWith("visit")?{id,revision:2,replayed:false}:{...p,revision:2});
 render(<ProjectPage projectId={id}/>);fireEvent.click(await screen.findByRole("button",{name:"重新提交归档请求"}));
 await screen.findByText("项目已更新，请刷新后重新操作。");await waitFor(()=>expect(sessionStorage.getItem(storageKey)).toBeNull());
 expect(screen.queryByRole("button",{name:"重新提交归档请求"})).toBeNull();expect(screen.getByRole("button",{name:"编辑项目"})).toBeEnabled();
});
it("requires restoration before saving a template from an archived project",async()=>{
 f.request.mockImplementation(async(_scope,path)=>path.endsWith("visit")?{id,revision:2,replayed:false}:{...p,revision:2,archived:true});render(<ProjectPage projectId={id}/>);await screen.findByRole("button",{name:"恢复项目"});expect(screen.queryByLabelText("模板名称")).toBeNull();
});
it("does not require AI Workbench or a model to create a personal project",async()=>{
 render(<ProjectPage/>);await screen.findByRole("button",{name:"＋ 新建项目"});await waitFor(()=>expect(screen.getByRole("button",{name:"＋ 新建项目"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"＋ 新建项目"}));fireEvent.change(screen.getByLabelText("项目名称"),{target:{value:"目标项目"}});fireEvent.change(screen.getByLabelText("项目目标"),{target:{value:"实际目标"}});
 f.request.mockResolvedValueOnce({id,revision:1,replayed:false});fireEvent.submit(screen.getByLabelText("项目名称").closest("form")!);await waitFor(()=>expect(f.push).toHaveBeenCalledWith("/workbench/ai/projects/"+id));const call=f.request.mock.calls.find(c=>c[4]?.method==="POST");expect(call?.[4].body).toEqual({title:"目标项目",goal:"实际目标",kind:"OTHER",dueDate:"",storeId:""});
});
it("offers archive recovery only on the original project and resends its exact request after a revision change",async()=>{
 const other="61616161-6161-4161-8161-616161616161";
 let current=p;
 const writes=()=>f.request.mock.calls.filter(c=>c[4]&&!c[1].endsWith("/visit")).map(c=>c[4]);
 f.request.mockImplementation(async(_scope,path,_schema,_signal,command)=>{
   if(path.endsWith("/visit"))return {id,revision:1,replayed:false};
   if(command)throw new ProjectError("OUTCOME_UNKNOWN");
   return path==="/"+other?{...p,id:other,title:"另一个项目"}:current;
 });
 const view=render(<ProjectPage projectId={id}/>);
 fireEvent.click(await screen.findByRole("button",{name:"归档项目"}));
 await screen.findByRole("button",{name:"重新提交归档请求"});
 const original=JSON.parse(sessionStorage.getItem(storageKey)!);
 expect(original).toMatchObject({path:"/"+id+"/archive",method:"POST",body:{},revision:1});
 view.rerender(<ProjectPage projectId={other}/>);
 await screen.findByRole("heading",{name:"另一个项目"});
 expect(screen.queryByRole("button",{name:/重试原操作|重新提交/})).toBeNull();
 expect(screen.getByRole("link",{name:"返回原项目"})).toHaveAttribute("href","/workbench/ai/projects/"+id);
 expect(screen.queryByText(p.title)).toBeNull();
 expect(writes()).toEqual([original]);

 current={...p,archived:true,revision:2};
 view.rerender(<ProjectPage projectId={id}/>);
 const retry=await screen.findByRole("button",{name:"重新提交归档请求"});
 const notice=retry.closest('[role="status"]');
 expect(notice).toHaveTextContent(p.title);
 expect(notice).toHaveTextContent("原版本 1");
 expect(notice).toHaveTextContent("当前版本 2");
 expect(notice).toHaveTextContent(/可能.*归档/);
 expect(writes()).toEqual([original]);
 f.request.mockResolvedValueOnce({id,revision:2,replayed:true});
 fireEvent.click(retry);
 await waitFor(()=>expect(sessionStorage.getItem(storageKey)).toBeNull());
 expect(writes()).toEqual([original,original]);
 expect(await screen.findByRole("button",{name:"恢复项目"})).toBeEnabled();
});

it.each(["before","after"])("retains an archive request without retrying while the original project is unreadable (access restored %s visit)",async timing=>{
 const original=JSON.stringify({path:"/"+id+"/archive",method:"POST",body:{},key:id,revision:1});
 sessionStorage.setItem(storageKey,original);
 // The visit is independent of the detail GET and can arrive after the error renders.
 let readable=false;
 const detailReads:boolean[]=[],visits:boolean[]=[];
 f.request.mockImplementation(async(_scope,path)=>{
   if(path==="/"+id+"/visit"){visits.push(readable);return {id,revision:1,replayed:false};}
   if(path!=="/"+id)throw new Error("unexpected project path");
   detailReads.push(readable);
   if(readable)return p;
   if(timing==="before")readable=true;
   throw new ProjectError("NOT_FOUND");
 });
 render(<ProjectPage projectId={id}/>);
 await screen.findByText("内容不存在或当前不可访问。");
 expect(screen.queryByRole("button",{name:/重试原操作|重新提交/})).toBeNull();
 expect(sessionStorage.getItem(storageKey)).toBe(original);
 if(timing==="after"){
   await waitFor(()=>expect(visits).toEqual([false]));
   readable=true;
 }
 fireEvent.click(screen.getByRole("button",{name:"刷新"}));
 expect(await screen.findByRole("button",{name:"重新提交归档请求"})).toBeEnabled();
 expect(detailReads).toEqual([false,true]);
 expect(visits).toEqual([timing==="before"]);
 expect(f.request.mock.calls.every(c=>!c[4] || c[1].endsWith("/visit"))).toBe(true);
});

it.each([
 {path:"/"+id+"/restore",body:{}},
 {path:"/"+id+"/copy",body:{}},
 {path:"/"+id,body:{title:"新名称",goal:p.goal,kind:p.kind,dueDate:""}},
 {path:"/"+id+"/execution",body:{action:"stop",roundId:id}},
 {path:"/"+id+"/references",body:{kind:"PRODUCT",targetId:id}},
 {path:"/"+id+"/references/"+id+"/remove",body:{}},
 {path:"/templates",body:{projectId:id,name:"个人模板"}},
])("routes a pending $path back to its project without dispatching it from the list",async({path,body})=>{
 const intent=JSON.stringify({path,method:path==="/"+id?"PATCH":"POST",body,key:id,revision:1});
 sessionStorage.setItem(storageKey,intent);
 render(<ProjectPage/>);
 await screen.findByText("还没有项目");
 expect(screen.queryByRole("button",{name:/重试原操作|重新提交/})).toBeNull();
 expect(screen.getByRole("link",{name:"返回原项目"})).toHaveAttribute("href","/workbench/ai/projects/"+id);
 expect(sessionStorage.getItem(storageKey)).toBe(intent);
 expect(f.request.mock.calls.every(c=>!c[4])).toBe(true);
});

it("never offers archive replay under read-only permissions or with a mismatched detail",async()=>{
 const intent=JSON.stringify({path:"/"+id+"/archive",method:"POST",body:{},key:id,revision:1});
 sessionStorage.setItem(storageKey,intent);
 f.context.permissions=["workbench.project.read"];
 f.request.mockResolvedValue(p);
 const view=render(<ProjectPage projectId={id}/>);
 await screen.findByRole("heading",{name:p.title});
 expect(screen.queryByRole("button",{name:/重试原操作|重新提交/})).toBeNull();
 f.context.permissions.push("workbench.project.manage");
 f.request.mockResolvedValue({...p,id:"61616161-6161-4161-8161-616161616161"});
 view.rerender(<ProjectPage projectId={id}/>);
 await screen.findByText("内容不存在或当前不可访问。");
 expect(screen.queryByRole("button",{name:/重试原操作|重新提交/})).toBeNull();
 expect(sessionStorage.getItem(storageKey)).toBe(intent);
});

it.each([
 {id:"61616161-6161-4161-8161-616161616161",revision:2,replayed:true},
 {id,revision:3,replayed:true},
])("keeps the original archive intent after a mismatched receipt for $id at revision $revision",async receipt=>{
 const original=JSON.stringify({path:"/"+id+"/archive",method:"POST",body:{},key:id,revision:1});
 sessionStorage.setItem(storageKey,original);
 f.request.mockImplementation(async(_scope,path)=>path.endsWith("/archive")?receipt:p);
 render(<ProjectPage projectId={id}/>);
 fireEvent.click(await screen.findByRole("button",{name:"重新提交归档请求"}));
 await act(async()=>{});
 expect(sessionStorage.getItem(storageKey)).toBe(original);
 expect(screen.getByRole("button",{name:"重新提交归档请求"})).toBeEnabled();
 f.request.mockRejectedValueOnce(new ProjectError("FORBIDDEN"));
 fireEvent.click(screen.getByRole("button",{name:"仅刷新项目"}));
 await screen.findByText("当前权限不可用，请重新确认企业。");
 expect(screen.queryByRole("button",{name:"重新提交归档请求"})).toBeNull();
 expect(screen.queryByRole("heading",{name:p.title})).toBeNull();
 expect(f.request.mock.calls.filter(c=>c[1].endsWith("/archive"))).toHaveLength(1);
 expect(sessionStorage.getItem(storageKey)).toBe(original);
});

it("requires fresh access and project reads after a denied archive verification",async()=>{
 const original=JSON.stringify({path:"/"+id+"/archive",method:"POST",body:{},key:id,revision:1});
 sessionStorage.setItem(storageKey,original);
 const retry=vi.fn().mockResolvedValue({user:f.context.user,effectiveOrganizationId:"org-a"});
 Object.assign(f.context,{retry});
 f.request.mockImplementation(async(_scope,path)=>{
   if(path.endsWith("/archive"))throw new ProjectError("FORBIDDEN");
   return p;
 });
 render(<ProjectPage projectId={id}/>);
 fireEvent.click(await screen.findByRole("button",{name:"重新提交归档请求"}));
 await screen.findByText("当前权限不可用，请重新确认企业。");
 expect(screen.queryByRole("button",{name:"重新提交归档请求"})).toBeNull();
 expect(screen.queryByRole("heading",{name:p.title})).toBeNull();
 expect(sessionStorage.getItem(storageKey)).toBe(original);
 fireEvent.click(screen.getByRole("button",{name:"刷新"}));
 expect(await screen.findByRole("button",{name:"重新提交归档请求"})).toBeEnabled();
 expect(retry).toHaveBeenCalledTimes(1);
 expect(f.request.mock.calls.filter(c=>c[1]==="/"+id)).toHaveLength(2);
 expect(f.request.mock.calls.filter(c=>c[1].endsWith("/archive"))).toHaveLength(1);
 expect(sessionStorage.getItem(storageKey)).toBe(original);
});
it("discards old reads across A to B to A without using a cached response",async()=>{
 let finish!:(v:unknown)=>void;f.request.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve;}));const v=render(<ProjectPage/>);await waitFor(()=>expect(f.request).toHaveBeenCalled());f.context.effectiveOrganization={id:"org-b"};v.rerender(<ProjectPage/>);await screen.findByText("还没有项目");f.context.effectiveOrganization={id:"org-a"};v.rerender(<ProjectPage/>);await act(async()=>finish({projects:[p],next:""}));expect(screen.queryByText("原企业项目")).toBeNull();expect(f.request.mock.calls.filter(c=>c[0].organizationId==="org-a")).toHaveLength(2);
});
it("does not expose protected reference fields or fabricated completion on unavailable tasks",async()=>{
 f.request.mockImplementation(async(_s,path)=>path.endsWith("visit")?{id,revision:1,replayed:false}:{...p,references:[{slotId:id,kind:"BUSINESS_TASK",available:false}],tasks:[{slotId:id,kind:"BUSINESS_TASK",available:false}],taskTotal:1,taskSummaryAvailable:false});render(<ProjectPage projectId={id}/>);await screen.findByText("任务状态暂不可用");fireEvent.click(screen.getByRole("button",{name:"任务"}));expect(screen.getByText("内容当前不可访问")).toBeVisible();expect(screen.queryByRole("progressbar")).toBeNull();expect(screen.getByRole("button",{name:"移除关联"})).toBeVisible();
});

it("keeps an unknown create key through permission denial and later authentication denial until a receipt arrives",async()=>{
 const intent={path:"",method:"POST",body:{title:"目标",goal:"长期目标",kind:"OTHER",dueDate:"",storeId:""},key:id};
 sessionStorage.setItem(storageKey,JSON.stringify(intent));
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,command)=>{if(command)throw new ProjectError("FORBIDDEN");return {projects:[],next:""};});
 let view=render(<ProjectPage/>);await screen.findByRole("button",{name:"重试原操作"});fireEvent.click(screen.getByRole("button",{name:"重试原操作"}));await screen.findByText("当前权限不可用，请重新确认企业。");expect(JSON.parse(sessionStorage.getItem(storageKey)!).key).toBe(id);view.unmount();
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,command)=>{if(command)throw new ProjectError("AUTHENTICATION_REQUIRED");return {projects:[],next:""};});view=render(<ProjectPage/>);await screen.findByRole("button",{name:"重试原操作"});fireEvent.click(screen.getByRole("button",{name:"重试原操作"}));await waitFor(()=>expect(screen.getByRole("button",{name:"重试原操作"})).toBeEnabled());expect(sessionStorage.getItem(storageKey)).not.toBeNull();view.unmount();
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,command)=>command?{id,revision:1,replayed:true}:{projects:[],next:""});render(<ProjectPage/>);await screen.findByRole("button",{name:"重试原操作"});fireEvent.click(screen.getByRole("button",{name:"重试原操作"}));await waitFor(()=>expect(sessionStorage.getItem(storageKey)).toBeNull());expect(f.push).toHaveBeenCalledWith("/workbench/ai/projects/"+id);expect(f.request.mock.calls.filter(c=>c[4]).every(c=>c[4].key===id)).toBe(true);
});

it("reuses project creation for research centers with a fixed research kind and no global metrics",async()=>{
 Object.assign(f.context,{marketResearchAvailable:true});
 render(<ProjectPage center="research"/>);
 await screen.findByRole("heading",{name:"市场调研",level:1});
 await waitFor(()=>expect(new URLSearchParams(f.request.mock.lastCall![1].slice(1)).get("kind")).toBe("PRODUCT_RESEARCH"));
 expect(f.overview).not.toHaveBeenCalled();expect(screen.queryByText("35")).toBeNull();
 fireEvent.click(await screen.findByRole("button",{name:"＋ 新建调研项目"}));
 fireEvent.change(screen.getByLabelText("项目名称"),{target:{value:"美国站收纳研究"}});fireEvent.change(screen.getByLabelText("项目目标"),{target:{value:"核对美国站收纳盒的保存样本"}});
 fireEvent.submit(screen.getByLabelText("项目名称").closest("form")!);
 await waitFor(()=>expect(f.request.mock.calls.some(c=>c[4]?.body?.kind==="PRODUCT_RESEARCH")).toBe(true));
});

it("asks for a project before a workflow function and preserves its step through selection and creation",async()=>{
 Object.assign(f.context,{marketResearchAvailable:true});
 f.request.mockImplementation(async(_scope,_path,_schema,_signal,command)=>command?{id,revision:1,replayed:false}:{projects:[{...p,kind:"PRODUCT_RESEARCH"}],next:""});
 render(<ProjectPage center="research" workflowStep="sources" initialSearch="收纳"/>);
 await screen.findByText("当前步骤：收集与整理资料。选择或新建调研项目后继续。");
 const href=new URL((await screen.findByRole("link",{name:"查看调研"})).getAttribute("href")!,"https://test.invalid");
 expect(href.pathname).toBe("/workbench/data/research/"+id);
 expect(Object.fromEntries(href.searchParams)).toEqual({mode:"active",search:"收纳",step:"sources"});
 expect(new URL(screen.getByRole("link",{name:"已归档"}).getAttribute("href")!,"https://test.invalid").searchParams.get("step")).toBe("sources");
 fireEvent.click(screen.getByRole("button",{name:"＋ 新建调研项目"}));
 fireEvent.change(screen.getByLabelText("项目名称"),{target:{value:"新研究"}});fireEvent.change(screen.getByLabelText("项目目标"),{target:{value:"核对资料"}});
 fireEvent.submit(screen.getByLabelText("项目名称").closest("form")!);
 await waitFor(()=>expect(f.push).toHaveBeenCalled());
 const created=new URL(f.push.mock.lastCall![0],"https://test.invalid");
 expect(created.pathname).toBe(href.pathname);expect(Object.fromEntries(created.searchParams)).toEqual(Object.fromEntries(href.searchParams));
});

it.each([
 {center:"research",step:"evidence",label:"查看商品资料"},
 {center:"selection",step:"analysis",label:"AI建议与记录"},
] as const)("offers a market return path and center breadcrumbs for $center",async({center,step,label})=>{
 Object.assign(f.context,{marketResearchAvailable:true});
 render(<ProjectPage center={center} workflowStep={step}/>);
 const trail=within(screen.getByRole("navigation",{name:"面包屑"}));
 expect(trail.getAllByRole("listitem")).toHaveLength(3);
 expect(trail.getByRole("link",{name:"智能体市场"})).toHaveAttribute("href","/workbench/agents/market");
 expect(trail.getAllByRole("listitem")[2]).toHaveTextContent(label);
 await waitFor(()=>expect(f.request).toHaveBeenCalled());
});

it("keeps the live project panel, selected candidates and draft reasons when only the workflow step changes",async()=>{
 Object.assign(f.context,{marketResearchAvailable:true,permissions:["workbench.project.read","workbench.project.manage","workbench.collection.read"]});
 let projectReads=0;
 f.request.mockImplementation(async(_scope,path,_schema,_signal,command)=>{
  if(command)return {id,revision:1,replayed:false};
  if(path==="/"+id){projectReads++;return projectReads===1?{...p,kind:"PRODUCT_RESEARCH"}:new Promise(()=>{});}
  return {projects:[],next:""};
 });
 f.research.mockResolvedValue({items:[{id,revision:1,state:"PENDING_CONFIRMATION",selectedLinkId:id,evidenceDigest:"a".repeat(64),observation:{title:"已保存候选",site:"us",asin:"B000123456",sourceUrl:"https://www.amazon.com/dp/B000123456",capturedAt:p.createdAt,parserVersion:"amazon-v1",missing:[],ref:{checksum:"original",selection:{itemId:id,revision:1,publicationId:id,version:"1"}},item:{id,revision:1,source:{kind:"amazon_data",version:"1",publicationId:id}}},evidence:[],history:[]}],incomplete:false});
 const view=render(<ProjectPage center="selection" projectId={id} workflowStep="decisions"/>);
 fireEvent.click(await screen.findByRole("checkbox"));
 fireEvent.change(screen.getByLabelText("选择理由"),{target:{value:"仍在核对成本"}});
 await waitFor(()=>expect(f.request.mock.calls.filter(c=>c[4]?.path.endsWith("/visit"))).toHaveLength(1));
 view.rerender(<ProjectPage center="selection" projectId={id} workflowStep="transfer"/>);
 await waitFor(()=>expect(document.getElementById("research-transfer")).toHaveFocus());
 expect(screen.getByRole("checkbox")).toBeChecked();expect(screen.getByLabelText("选择理由")).toHaveValue("仍在核对成本");
 expect(projectReads).toBe(1);expect(f.research).toHaveBeenCalledTimes(1);
 expect(f.request.mock.calls.filter(c=>c[4]?.path.endsWith("/visit"))).toHaveLength(1);
 expect(f.research.mock.calls.every(c=>!c[4]?.intent)).toBe(true);
});
