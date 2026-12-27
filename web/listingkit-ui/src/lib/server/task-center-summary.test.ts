import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {collectTaskSummary} from "./task-center-summary";
const mocks=vi.hoisted(()=>({config:vi.fn(),review:vi.fn()}));
vi.mock("./agent-configuration-proxy",()=>({proxyAgentConfiguration:mocks.config}));
vi.mock("./product-title-review-proxy",()=>({proxyProductTitleReview:mocks.review}));
vi.mock("./workbench-proxy",()=>({buildWorkbenchUpstreamRequest:async(req:Request)=>({url:req.url,init:{method:"GET"},responseContract:"context"}),buildWorkbenchBrowserResponse:async(response:Response)=>response}));
const id=(n:number)=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const time="2026-11-14T00:00:00Z";
const context=(permissions=["workbench.agent.use","workbench.agent.read","workbench.task.read","local_agent.write"])=>({user:{id:"actor"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,organizations:[{id:"org",name:"Org",roles:[],permissions}]});
const task=(n:number,state="WAITING_CONFIRMATION")=>({id:id(n),conversationId:id(100),proposalId:id(101),title:"Task",goalSummary:"Goal",createdAt:time,projectionAvailable:true,state,kind:"product.content.localize",agentRunId:id(n+1000),canStart:false,canReconcile:false,canResume:false,canReview:false,productDetailsAvailable:false});
const req=(query="scopeKind=all")=>new Request(`https://ui.test/api/workbench/task-center-summary?${query}`,{headers:{"X-Expected-User-ID":"actor","X-Expected-Organization-ID":"org",cookie:"shuomi_effective_organization=org"}});
const entry={agent:{agentId:"product.content.agent",activation:"DISABLED",revision:"1",activationEpoch:"1",defaultTemplate:null,updatedAt:time},name:"Content",description:"",definitionVersion:"1",parameterSchema:"content-config-v1",canUse:false,canConfigure:false,canReadRuns:true,capabilities:[]};
beforeEach(()=>{mocks.config.mockReset();mocks.review.mockReset();vi.stubGlobal("fetch",vi.fn(async(url:string)=>Response.json(new URL(url).pathname.endsWith("context")?context():{tasks:[task(1)],next:""})));});
afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs()});
it.each([["product.image.agent","image-config-v1"],["pod.design.agent","pod-artwork-config-v1"]])("does not publish exact totals for unreadable %s runs on later pages",async(agentId,parameterSchema)=>{
 const source={...entry,agent:{...entry.agent,agentId},parameterSchema};
 mocks.config.mockImplementation(async(request:Request)=>Response.json(request.url.includes("/market")?{items:[source],nextCursor:""}:
  request.url.includes("cursor=")?{items:[],nextCursor:"",unavailableCount:1}:{items:[],nextCursor:id(8)}));
 const out=await (await collectTaskSummary(req(),"token","actor",{tasks:true,native:true,reviews:false})).json();
 expect(mocks.config).toHaveBeenCalledTimes(3);
 expect(out).toMatchObject({status:"partial",counts:null,reasons:["unavailable"]});
});
it("counts an image failure with a confirmed release as a failure",async()=>{
 const source={...entry,agent:{...entry.agent,agentId:"product.image.agent"},parameterSchema:"image-config-v1"};
 const item={runId:id(5),contextKind:"supply",contextId:id(50),status:"failed",targetPlatform:"product",createdAt:time,releaseSummary:{unitVersion:"ai-micropoint-v1",releasedPoints:"1"}};
 mocks.config.mockImplementation(async(request:Request)=>Response.json(request.url.includes("/market")?{items:[source],nextCursor:""}:{items:[item],nextCursor:"",unavailableCount:0}));
 const out=await (await collectTaskSummary(req(),"token","actor",{tasks:true,native:true,reviews:false})).json();
 expect(out).toMatchObject({status:"complete",counts:{ERROR:1,COMPLETED:0}});
});
it("aggregates every authorized task page independently from the browser pagination",async()=>{
 vi.mocked(fetch).mockImplementation(async url=>{const u=new URL(String(url));return Response.json(u.pathname.endsWith("context")?context():u.searchParams.has("after")?{tasks:[task(2,"PAUSED")],next:""}:{tasks:[task(1)],next:id(1)})});
 const out=await (await collectTaskSummary(req(),"token","actor",{tasks:true,native:false,reviews:false})).json();
 expect(out.status).toBe("complete");expect(out.counts.WAITING_CONFIRMATION).toBe(1);expect(out.counts.PAUSED).toBe(1);expect(out.counts.ERROR).toBe(0);
 expect(vi.mocked(fetch).mock.calls.every(([,init])=>init?.method==="GET")).toBe(true);
});
it("keeps generated suggestions outside the five states without hiding known counts",async()=>{
 mocks.config.mockImplementation(async(request:Request)=>Response.json(request.url.includes("/market")?{items:[entry],nextCursor:""}:{items:[{runId:id(5),operationId:id(50),contextKind:"own_product",productKey:"shirt",targetPlatform:"product",phase:"human_review_required",revision:"1",requestKey:id(51),startedAt:time}],nextCursor:""}));
 const out=await (await collectTaskSummary(req(),"token","actor",{tasks:true,native:true,reviews:false})).json();
 expect(out.status).toBe("complete");expect(out.counts.WAITING_CONFIRMATION).toBe(1);expect(out.excluded).toBe(1);
});
it("discards counts after current permissions change",async()=>{
 let contexts=0;vi.mocked(fetch).mockImplementation(async url=>Response.json(String(url).endsWith("context")?context(++contexts===1?["workbench.agent.use"]:[]):{tasks:[task(1)],next:""}));
 const out=await (await collectTaskSummary(req(),"token","actor",{tasks:true,native:false,reviews:false})).json();expect(out.counts).toBeNull();expect(out.reasons).toContain("changed");
});
it("does not represent a failed later page as a precise count",async()=>{
 vi.mocked(fetch).mockImplementation(async url=>{const u=new URL(String(url));return u.pathname.endsWith("context")?Response.json(context()):u.searchParams.has("after")?Response.json({}, {status:403}):Response.json({tasks:[task(1)],next:id(1)})});
 const out=await (await collectTaskSummary(req(),"token","actor",{tasks:true,native:false,reviews:false})).json();expect(out.status).toBe("partial");expect(out.counts).toBeNull();
});
it("bounds repeated cursors and request exhaustion",async()=>{
 vi.mocked(fetch).mockImplementation(async url=>Response.json(String(url).endsWith("context")?context():{tasks:[],next:id(1)}));
 const out=await (await collectTaskSummary(req(),"token","actor",{tasks:true,native:false,reviews:false})).json();expect(out.reasons).toContain("limit");expect(fetch).toHaveBeenCalledTimes(3);
});
it("does not read unscoped sources for a project filter",async()=>{
 const out=await (await collectTaskSummary(req(`scopeKind=project&projectId=${id(20)}`),"token","actor",{tasks:true,native:true,reviews:true})).json();
 expect(out.status).toBe("complete");expect(mocks.config).not.toHaveBeenCalled();expect(mocks.review).not.toHaveBeenCalled();
 expect(String(vi.mocked(fetch).mock.calls[1][0])).toContain(`projectId=${id(20)}`);
});
it("rejects a mismatched identity before any source request",async()=>{
 const result=await collectTaskSummary(req(),"token","other");expect(result.status).toBe(409);expect(fetch).not.toHaveBeenCalled();
});
it("caps unique empty pages instead of scanning an unbounded history",async()=>{
 let page=0;vi.mocked(fetch).mockImplementation(async url=>Response.json(String(url).endsWith("context")?context():{tasks:[],next:id(++page)}));
 const out=await (await collectTaskSummary(req(),"token","actor",{tasks:true,native:false,reviews:false})).json();expect(out.counts).toBeNull();expect(out.reasons).toContain("limit");expect(fetch).toHaveBeenCalledTimes(100);
});
it("only reads sources permitted to a viewer using production capability gates",async()=>{
 vi.stubEnv("PRODUCT_REVIEW_API_ORIGIN","https://review.test");vi.stubEnv("LISTINGKIT_AGENT_CONFIGURATION_ENABLED","true");vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","https://service.test/api/v1");
 vi.mocked(fetch).mockImplementation(async url=>Response.json(String(url).endsWith("context")?context(["workbench.task.read"]):{tasks:[task(1)],next:""}));
 const out=await (await collectTaskSummary(req(),"token","actor")).json();expect(out.status).toBe("complete");expect(out.counts.WAITING_CONFIRMATION).toBe(1);expect(mocks.review).not.toHaveBeenCalled();expect(mocks.config).not.toHaveBeenCalled();
});

const imageTask=()=>({...task(1),kind:"product.image.delivery",conversationId:"",proposalId:"",operationId:id(2),agentRunId:undefined});
it.each([
 [false,true,true,1],
 [true,false,true,1],
 [true,true,true,1],
 [false,false,true,0],
 [false,true,false,0],
] as const)("reads the actual deployed task source once (chat %s, images %s, permitted %s)",async(chat,images,permitted,reads)=>{
 const actor={...context(permitted?["workbench.task.read"]:[]),aiWorkbenchAvailable:chat,imageDeliveryTasksAvailable:images};
 const item=images?imageTask():task(1);
 vi.mocked(fetch).mockImplementation(async url=>Response.json(String(url).endsWith("/context")?actor:{tasks:[item],next:""}));
 const out=await (await collectTaskSummary(req(),"token","actor")).json();
 expect(out).toMatchObject({status:"complete",counts:{WAITING_CONFIRMATION:reads}});
 expect(vi.mocked(fetch).mock.calls.filter(([url])=>String(url).includes("/tasks?"))).toHaveLength(reads);
});
it.each([false,true])("drops counts when image task availability changes during a read (chat %s)",async chat=>{
 let contexts=0;
 vi.mocked(fetch).mockImplementation(async url=>Response.json(String(url).endsWith("/context")?
   {...context(["workbench.task.read"]),aiWorkbenchAvailable:chat,imageDeliveryTasksAvailable:++contexts===1}:
   {tasks:[imageTask()],next:""}));
 const out=await (await collectTaskSummary(req("scopeKind=unrecorded"),"token","actor")).json();
 expect(out).toMatchObject({status:"partial",counts:null,reasons:["changed"]});
});
it("does not report an empty summary on an unreadable image-only source",async()=>{
 vi.mocked(fetch).mockImplementation(async url=>String(url).endsWith("/context")?Response.json({
  ...context(["workbench.task.read"]),aiWorkbenchAvailable:false,imageDeliveryTasksAvailable:true
 }):Response.json({}, {status:403}));
 const out=await (await collectTaskSummary(req(),"token","actor")).json();
 expect(out).toMatchObject({status:"partial",counts:null,reasons:["unavailable"]});
});

it("uses the same scope identifiers as the task owner, without accepting ambiguous or unbounded filters",async()=>{
 const response=await collectTaskSummary(req("scopeKind=store&storeId=shop-west"),"token","actor",{tasks:true,native:true,reviews:true});
 expect(response.status).toBe(200);
 expect(String(vi.mocked(fetch).mock.calls[1][0])).toContain("storeId=shop-west");
 expect(mocks.config).not.toHaveBeenCalled();expect(mocks.review).not.toHaveBeenCalled();
 vi.mocked(fetch).mockClear();
 for(const query of ["scopeKind=project","scopeKind=store&storeId=a&storeId=b","scopeKind=store&storeId=x&projectId=y","scopeKind=project&projectId=../","scopeKind=store&storeId="+"a".repeat(129)]){
  expect((await collectTaskSummary(req(query),"token","actor")).status).toBe(400);
 }
 expect(fetch).not.toHaveBeenCalled();
});
