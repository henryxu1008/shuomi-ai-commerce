import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {render,screen,fireEvent,waitFor,cleanup,act,within} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {webcrypto} from "node:crypto";
import {ResearchAnalysisFlow} from "./research-analysis-flow";
import {ResearchPanel} from "./research-panel";
import {ConfigurationError} from "@/lib/api/agent-configuration";
import {MarketAPIError} from "@/lib/api/supply-market";
import type {ResearchCandidate} from "@/lib/contracts/market-research";
import {readResearchSample} from "@/lib/workbench/research-sample";
const mock=vi.hoisted(()=>({page:vi.fn(),inspect:vi.fn(),prepare:vi.fn(),execute:vi.fn(),preparation:vi.fn(),run:vi.fn(),recent:vi.fn(),config:vi.fn(),context:{effectiveMemberId:"member",permissions:["workbench.collection.read","workbench.project.manage"],registerOrganizationSwitchGuard:()=>()=>{}}}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>mock.context}));
vi.mock("@/lib/api/market-research",async original=>({...await original<object>(),researchRequest:mock.page}));
vi.mock("@/lib/api/research-analysis",()=>({inspectResearch:mock.inspect,prepareResearch:mock.prepare,executeResearch:mock.execute,readResearchPreparation:mock.preparation,readResearchRun:mock.run,recentResearchRuns:mock.recent}));
vi.mock("@/lib/api/agent-configuration",async original=>({...await original<object>(),configurationRequest:mock.config}));
const project="11111111-1111-4111-8111-111111111111",key="22222222-2222-4222-8222-222222222222",other="33333333-3333-4333-8333-333333333333",hash="a".repeat(64);
const selected=[key,other].map<ResearchCandidate>(id=>({id,revision:1,state:"TO_RESEARCH",selectedLinkId:id,evidenceDigest:hash,evidence:[],history:[],observation:{title:"Saved sample",site:"us",asin:"B000123456",batchId:project,sourceUrl:"https://www.amazon.com/dp/B000123456",capturedAt:"2026-11-02T00:00:00Z",parserVersion:"amazon-v1",missing:[],query:{mode:"keyword",keyword:"sample",asinCount:0,limit:2,fields:["title"]},ref:{selection:{itemId:id,revision:1,publicationId:id,version:"1"},source:{kind:"amazon_data",productKey:id,publicationId:id,operationId:id,version:"1"},jobId:id,checksum:hash},item:{id,batchId:project,revision:1,createdAt:"2026-11-02T00:00:00Z",source:{kind:"amazon_data",productKey:id,publicationId:id,operationId:id,version:"1"}}}}));
const facts={version:"market-research-inspection-v1",projectId:project,candidates:selected.map((c,n)=>({ref:{ItemID:c.id,ItemRevision:"1",ProductKey:c.id,PublicationID:c.id,CatalogVersion:"1"},research:{CandidateID:c.id,CandidateRevision:"1",SelectedLinkID:c.id,EvidenceDigest:hash},observation:{site:"us",asin:"B000123456",capturedAt:"2026-11-02T00:00:00Z",parserVersion:"amazon-v1",checksum:hash,query:{mode:"keyword",keyword:"sample",asinCount:0,limit:2,fields:["title"]}},facts:[{id:"fact:"+(n?"b":"a").repeat(64),path:"title",value:n?"Sample B":"Sample A"}],missing:["sales","landed_cost"],warnings:[]})),summary:{selected:2,unpriced:2,prices:[]}};
const prepared={billingMode:"platform_points",contextId:project,requestKey:key,configurationSnapshotRef:{Kind:"agent-configuration-v1",ID:key,Digest:hash},modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:key,Digest:hash},modeRevision:"0",maximumTokens:10000,maximumCostMicros:1000000,maximumCallCostMicros:500000,referencePriceVersion:"reference-v1",currency:"CNY"};
const result={billingMode:"platform_points",runId:other,contextId:project,requestKey:key,phase:"human_review_required",revision:"4",configurationSnapshotRef:prepared.configurationSnapshotRef,modeSnapshotRef:prepared.modeSnapshotRef,modeRevision:"0",executionMode:"default",goalSummary:"Saved goal",validated:true,inspection:facts,proposal:{overview:"Saved advisory overview",overviewEvidenceIds:[facts.candidates[0].facts[0].id],assessments:[{candidateId:key,recommendation:"RESEARCH_MORE",advice:"Verify complete costs",evidenceIds:[facts.candidates[0].facts[0].id]}]},unresolved:[],tokens:60,costMicros:30,currency:"CNY",usageStatus:"observed"};
let queries:QueryClient;
function open(items=selected,view:"research"|"selection"="selection"){queries=new QueryClient({defaultOptions:{queries:{retry:false}}});return render(<QueryClientProvider client={queries}><ResearchAnalysisFlow scope={{userId:"user",organizationId:"org"}} projectId={project} selected={items} archived={false} view={view}/></QueryClientProvider>);}
beforeEach(()=>{localStorage.clear();for(const f of [mock.inspect,mock.prepare,mock.execute,mock.preparation,mock.run,mock.recent,mock.config])f.mockReset();mock.config.mockImplementation(async(_s,path)=>path.startsWith("execution-modes")?{mode:"default",revision:"0"}:{agent:{activation:"ENABLED"},canUse:true,canReadRuns:true,capabilities:[{id:"text.generate",readiness:"AVAILABLE"}]});mock.inspect.mockResolvedValue(facts);mock.prepare.mockImplementation(async(_s,intent)=>({...prepared,requestKey:intent.key,input:intent.body}));mock.preparation.mockImplementation(async(_s,_p,k)=>({...prepared,requestKey:k,input:mock.prepare.mock.calls[0]?.[1].body}));mock.run.mockRejectedValue(new MarketAPIError("NOT_FOUND",404,true));mock.recent.mockResolvedValue({items:[],nextCursor:""});mock.execute.mockImplementation(async(_s,intent)=>({...result,requestKey:intent.key}));});
afterEach(()=>{cleanup();queries?.clear();localStorage.clear();vi.unstubAllGlobals();});
async function prepare(){fireEvent.click(screen.getByRole("button",{name:"查看所选商品比较"}));await waitFor(()=>expect(screen.getByRole("button",{name:"准备AI分析"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"准备AI分析"}));}

async function loseStartResponse() {
 mock.execute.mockRejectedValue(new MarketAPIError("OUTCOME_UNKNOWN",503,true));
 open();
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"核实原目标和成本"}});
 await prepare();
 await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"查询本次分析结果"})).toBeEnabled());
 cleanup();
 queries.clear();
 mock.inspect.mockClear();
 return mock.execute.mock.calls[0][1];
}

it("rebuilds the original research disclosure and costs before replaying a lost start after remount", async () => {
 const original=await loseStartResponse();
 open([]);
 const retry=await screen.findByRole("button",{name:"按原内容重试分析"});
 await waitFor(()=>expect(retry).toBeEnabled());
 const disclosure=within(screen.getByRole("region",{name:"核对原分析内容"}));
 expect(disclosure.getByText(/Sample A/)).toHaveTextContent("样本版本 1");
 expect(disclosure.getByText(/Sample B/)).toHaveTextContent("资料版本 1");
 expect(disclosure.getByText(/核实原目标和成本/)).toBeVisible();
 expect(disclosure.getByText(/1.000000 CNY/)).toBeVisible();
 expect(disclosure.getByText(/可能启动/)).toBeVisible();
 expect(mock.inspect.mock.calls[0][1]).toBe(project);
 expect(mock.inspect.mock.calls[0][2]).toEqual({candidates:mock.prepare.mock.calls[0][1].body.candidates});
 expect(mock.execute).toHaveBeenCalledOnce();
 fireEvent.click(retry);
 await waitFor(()=>expect(mock.execute).toHaveBeenCalledTimes(2));
 expect(mock.execute.mock.calls[1][1]).toEqual(original);
});

it.each(["denied","snapshot","mode","sample","project","read-only","permission","started"])(
 "blocks research replay when the original target cannot be established (%s)",async scenario=>{
 const original=await loseStartResponse();
 if(scenario==="denied")mock.preparation.mockRejectedValue(new MarketAPIError("PERMISSION_DENIED",403,true));
 if(scenario==="snapshot")mock.preparation.mockResolvedValue({...prepared,requestKey:original.key,input:mock.prepare.mock.calls[0][1].body,configurationSnapshotRef:{...prepared.configurationSnapshotRef,Digest:"b".repeat(64)}});
 if(scenario==="sample")mock.inspect.mockResolvedValue({...facts,candidates:facts.candidates.map(c=>({...c,research:{...c.research,CandidateRevision:"2"}}))});
 if(scenario==="project")mock.inspect.mockResolvedValue({...facts,projectId:other});
 if(scenario==="mode"||scenario==="permission")mock.config.mockImplementation(async(_s,path)=>path.startsWith("execution-modes")?{mode:"default",revision:scenario==="mode"?"1":"0"}:{agent:{activation:"ENABLED"},canUse:scenario!=="permission",canReadRuns:true,capabilities:[{id:"text.generate",readiness:"AVAILABLE"}]});
 if(scenario==="started")mock.run.mockResolvedValue({...result,requestKey:original.key});
 open([],scenario==="read-only"?"research":"selection");
 const check=await screen.findByRole("button",{name:"查询本次分析结果"});
 await waitFor(()=>expect(queries.isFetching()).toBe(0));
 const retry=screen.queryByRole("button",{name:"按原内容重试分析"});
 if(retry)expect(retry).toBeDisabled();
 expect(screen.queryByRole("region",{name:"核对原分析内容"})).toBeNull();
 if(scenario==="denied")expect(screen.queryByText(/核实原目标和成本/)).toBeNull();
 expect(JSON.stringify(localStorage)).toContain(original.key);
 mock.run.mockResolvedValue({...result,requestKey:original.key});
 fireEvent.click(check);
 await waitFor(()=>expect(check).not.toBeInTheDocument());
 expect(mock.execute).toHaveBeenCalledOnce();
});

it("keeps a same-key preparation unresolved until every original field matches",async()=>{
 mock.prepare.mockRejectedValue(new MarketAPIError("OUTCOME_UNKNOWN",503,true));
 open();await prepare();
 const check=await screen.findByRole("button",{name:"查询本次分析结果"});
 const original=mock.prepare.mock.calls[0][1];
 mock.preparation.mockResolvedValueOnce({...prepared,requestKey:original.key,input:{...original.body,goalSummary:"另一次分析"}});
 fireEvent.click(check);
 await waitFor(()=>expect(mock.preparation).toHaveBeenCalledOnce());
 await waitFor(()=>expect(check).toBeEnabled());
 expect(screen.queryByText("另一次分析")).toBeNull();
 mock.preparation.mockResolvedValueOnce({...prepared,requestKey:original.key,input:{...original.body,candidates:[...original.body.candidates].reverse()}});
 fireEvent.click(check);
 await screen.findByRole("heading",{name:"确认本次AI分析"});
 expect(mock.prepare).toHaveBeenCalledOnce();
 expect(mock.execute).not.toHaveBeenCalled();
});

it("recovers a lost pointer only from the matching owner receipt and invalidates a failed recheck",async()=>{
 const original=await loseStartResponse();
 localStorage.removeItem(Object.keys(localStorage).find(k=>k.includes("prepared"))!);
 mock.preparation.mockRejectedValueOnce(new MarketAPIError("UNAVAILABLE",503,true));
 open([]);
 const retry=await screen.findByRole("button",{name:"按原内容重试分析"});
 fireEvent.click(await screen.findByRole("button",{name:"核实原准备"}));
 await waitFor(()=>expect(retry).toBeEnabled());
 mock.run.mockRejectedValueOnce(new MarketAPIError("UNAVAILABLE",503,true));
 const check=screen.getByRole("button",{name:"查询本次分析结果"});
 fireEvent.click(check);
 await waitFor(()=>expect(check).toBeEnabled());
 expect(retry).toBeDisabled();
 expect(screen.queryByText(/核实原目标和成本/)).toBeNull();
 fireEvent.click(check);
 await waitFor(()=>expect(retry).toBeEnabled());
 fireEvent.click(retry);
 await waitFor(()=>expect(mock.execute).toHaveBeenCalledTimes(2));
 expect(mock.execute.mock.calls[1][1]).toEqual(original);
});

it("does not revive a start another tab already cleared before the storage notification",async()=>{
 await loseStartResponse();
 open([]);
 const retry=await screen.findByRole("button",{name:"按原内容重试分析"});
 await waitFor(()=>expect(retry).toBeEnabled());
 const commandKey=Object.keys(localStorage).find(k=>!k.includes("prepared"))!;
 localStorage.removeItem(commandKey);
 fireEvent.click(retry);
 await waitFor(()=>expect(screen.queryByRole("button",{name:"按原内容重试分析"})).toBeNull());
 expect(localStorage.getItem(commandKey)).toBeNull();
 expect(mock.execute).toHaveBeenCalledOnce();
});

it("rechecks the original preparation target after proven absence and never silently starts",async()=>{
 mock.prepare.mockRejectedValueOnce(new MarketAPIError("OUTCOME_UNKNOWN",503,true));
 open();await prepare();
 await screen.findByRole("button",{name:"查询本次分析结果"});
 const intent=mock.prepare.mock.calls[0][1];
 cleanup();queries.clear();
 mock.preparation.mockRejectedValueOnce(new MarketAPIError("NOT_FOUND",404,false));
 open([]);
 const retry=await screen.findByRole("button",{name:"按原内容重新准备"});
 expect(retry).toBeDisabled();
 fireEvent.click(screen.getByRole("button",{name:"查询本次分析结果"}));
 await waitFor(()=>expect(retry).toBeEnabled());
 expect(screen.getByRole("region",{name:"核对原分析内容"})).toHaveTextContent(intent.body.goalSummary);
 fireEvent.click(retry);
 await screen.findByRole("heading",{name:"确认本次AI分析"});
 expect(mock.prepare.mock.calls[1][1]).toEqual(intent);
 expect(mock.execute).not.toHaveBeenCalled();
});

it("requires the original paused revision, goal and snapshot to retry a resume from history",async()=>{
 const paused={...result,phase:"interrupted",validated:false,proposal:undefined,canResume:true};
 mock.recent.mockResolvedValue({items:[{runId:other,requestKey:key,phase:"interrupted",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""});
 mock.run.mockResolvedValue(paused);
 mock.execute.mockRejectedValue(new MarketAPIError("OUTCOME_UNKNOWN",503,true));
 open();await prepare();
 const original=mock.prepare.mock.calls[0][1];
 const originalInput={...original.body,goalSummary:paused.goalSummary,requestKey:key};
 mock.preparation.mockResolvedValue({...prepared,input:originalInput});
 fireEvent.click(await screen.findByRole("button",{name:/查看分析进度/}));
 const resume=await screen.findByRole("button",{name:"继续本次分析"});
 await waitFor(()=>expect(resume).toBeEnabled());
 fireEvent.click(resume);
 await screen.findByRole("button",{name:"查询本次分析结果"});
 cleanup();queries.clear();
 mock.run.mockResolvedValue({...paused,revision:"5"});
 open([]);
 const retry=await screen.findByRole("button",{name:"按原内容重试分析"});
 await waitFor(()=>expect(queries.isFetching()).toBe(0));
 expect(retry).toBeDisabled();
 mock.run.mockResolvedValue({...paused,goalSummary:"另一目标"});
 const check=screen.getByRole("button",{name:"查询本次分析结果"});
 fireEvent.click(check);
 await waitFor(()=>expect(check).toBeEnabled());
 expect(retry).toBeDisabled();
 mock.run.mockResolvedValue(paused);
 fireEvent.click(check);
 await waitFor(()=>expect(retry).toBeEnabled());
 expect(screen.getByRole("region",{name:"核对原分析内容"})).toHaveTextContent(paused.goalSummary);
 fireEvent.click(retry);
 await waitFor(()=>expect(mock.execute).toHaveBeenCalledTimes(2));
 expect(mock.execute.mock.calls[1][1]).toEqual(mock.execute.mock.calls[0][1]);
});


it("hides a pending analysis while evidence access is lost and after switching members",async()=>{
 const original=await loseStartResponse();
 const view=open([]);
 const props={scope:{userId:"user",organizationId:"org"},projectId:project,selected:[],archived:false,view:"selection" as const};
 await screen.findByRole("region",{name:"核对原分析内容"});
 view.rerender(<QueryClientProvider client={queries}><ResearchAnalysisFlow {...props} evidenceReadable={false}/></QueryClientProvider>);
 expect(screen.queryByText(/核实原目标和成本/)).toBeNull();
 expect(screen.getByRole("button",{name:"按原内容重试分析"})).toBeDisabled();
 try{
  mock.context.effectiveMemberId="other member";
  view.rerender(<QueryClientProvider client={queries}><ResearchAnalysisFlow {...props}/></QueryClientProvider>);
  expect(screen.queryByText(/核实原目标和成本/)).toBeNull();
  expect(screen.queryByRole("button",{name:"查询本次分析结果"})).toBeNull();
  expect(JSON.stringify(localStorage)).toContain(original.key);
  expect(mock.execute).toHaveBeenCalledOnce();
 }finally{mock.context.effectiveMemberId="member";}
});


it.each(["post","verify"])("does not rebuild a prepared pointer after another tab clears the pending %s",async stage=>{
 let finish!: (value:unknown)=>void;
 const response=new Promise(resolve=>{finish=resolve});
 if(stage==="post")mock.prepare.mockReturnValueOnce(response);
 else{
  mock.prepare.mockRejectedValueOnce(new MarketAPIError("OUTCOME_UNKNOWN",503,true));
  mock.preparation.mockReturnValueOnce(response);
 }
 open();await prepare();
 if(stage==="verify"){
  fireEvent.click(await screen.findByRole("button",{name:"查询本次分析结果"}));
  await waitFor(()=>expect(mock.preparation).toHaveBeenCalled());
 }
 const intent=mock.prepare.mock.calls[0][1];
 const commandKey=Object.keys(localStorage).find(k=>!k.includes("prepared"))!;
 localStorage.removeItem(commandKey);
 await act(async()=>{finish({...prepared,requestKey:intent.key,input:intent.body});await response;});
 expect(localStorage.length).toBe(0);
 expect(screen.queryByRole("heading",{name:"确认本次AI分析"})).toBeNull();
 expect(mock.execute).not.toHaveBeenCalled();
});


it("shows market research comparison only on its own step and keeps the chosen products", async () => {
 vi.stubGlobal("crypto",webcrypto);
 mock.page.mockResolvedValue({items:selected,incomplete:false});
 queries=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const scope={userId:"user",organizationId:"org"};
 const panel=(step:string)=><QueryClientProvider client={queries}>
  <ResearchPanel scope={scope} projectId={project} archived={false} view="research" workflowStep={step}/>
 </QueryClientProvider>;
 const {rerender}=render(panel("projects"));
 await screen.findAllByRole("checkbox",{name:"Saved sample"});
 for (const step of ["projects","sources","evidence"]) {
  rerender(panel(step));
  expect(screen.queryByRole("heading",{name:"重点商品比较"})).not.toBeInTheDocument();
 }
 const checkboxes=screen.getAllByRole("checkbox",{name:"Saved sample"});
 fireEvent.click(checkboxes[0]);
 expect(screen.queryByRole("link",{name:"前往比较"})).not.toBeInTheDocument();
 fireEvent.click(checkboxes[1]);
 const compareLink=await screen.findByRole("link",{name:"前往比较"});
 const comparison=new URL((compareLink as HTMLAnchorElement).href);
 expect(comparison.pathname).toBe(`/workbench/data/research/${project}`);
 expect(comparison.searchParams.get("step")).toBe("summary");
 expect(readResearchSample(comparison.searchParams.get("sample")??"")?.ids).toEqual([key,other]);
 expect(mock.inspect).not.toHaveBeenCalled();
 rerender(panel("summary"));
 fireEvent.click(screen.getByRole("button",{name:"查看所选商品比较"}));
 expect(await screen.findByText("本次比较 2 件")).toBeVisible();
 rerender(panel("evidence"));
 expect(screen.queryByText("本次比较 2 件")).not.toBeInTheDocument();
 expect(screen.getAllByRole("checkbox",{name:"Saved sample",checked:true})).toHaveLength(2);
});

it("shows the bound saved image, original quote and distinct missing states", async () => {
 const thumbnailUrl="https://m.media-amazon.com/images/I/saved-lamp.jpg";
 const items=selected.map((candidate,index)=>index===0?{
  ...candidate,observation:{...candidate.observation!,item:{...candidate.observation!.item,thumbnailUrl}},
 }:candidate);
 const first=facts.candidates[0];
 mock.inspect.mockResolvedValue({
  ...facts,
  candidates:[{
   ...first,
   observation:{...first.observation,price:19.95,currency:"USD",priceBasis:"displayed_listing_offer"},
   missing:["observation.availability"],
   facts:[...first.facts,{id:"fact:"+"c".repeat(64),path:"observation.checksum",value:"hidden-internal-field"}],
  },facts.candidates[1]],
  summary:{selected:2,unpriced:1,prices:[{currency:"USD",basis:"displayed_listing_offer",count:1,minimum:19.95,maximum:19.95}]},
 });
 open(items,"research");
 fireEvent.click(screen.getByRole("button",{name:"查看所选商品比较"}));
 const rows=within(await screen.findByRole("list",{name:"所选商品报价"}));
 const image=rows.getByRole("img",{name:"Saved sample 主图"});
 const preview=new URL(image.getAttribute("src")!,window.location.href);
 expect(preview.origin).toBe(window.location.origin);
 expect(preview.pathname).toBe("/api/image-proxy");
 expect(preview.searchParams.get("url")).toBe(thumbnailUrl);
 expect(rows.getByText("USD 19.95")).toBeVisible();
 expect(rows.getByText("暂无可比报价")).toBeVisible();
 expect(rows.getByText("库存未知")).toBeVisible();
 expect(rows.getByText("暂无主图")).toBeVisible();
 expect(screen.queryByText("hidden-internal-field")).not.toBeInTheDocument();
 fireEvent.error(image);
 expect(rows.getByText("主图暂不可用")).toBeVisible();
});
it("requires a fact read, explicit preparation and a business start without a cost prompt",async()=>{
 open();await screen.findByRole("button",{name:"准备AI分析"});expect(mock.inspect).not.toHaveBeenCalled();expect(mock.prepare).not.toHaveBeenCalled();expect(mock.execute).not.toHaveBeenCalled();
 await prepare();await screen.findByRole("heading",{name:"确认本次AI分析"});expect(screen.getByText("所选 2 件商品")).toBeVisible();expect(screen.queryByText(/费用估算上限|参考价版本|处理用量上限/)).toBeNull();expect(mock.execute).not.toHaveBeenCalled();await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));await screen.findByText("Saved advisory overview");expect(mock.execute).toHaveBeenCalledOnce();expect(mock.execute.mock.calls[0][1].body).toEqual({configurationSnapshotRef:prepared.configurationSnapshotRef});expect(screen.getByText("建议进一步了解 · Sample A")).toBeInTheDocument();expect(screen.queryByText(/费用估算 0.000030 CNY|已记录处理用量/)).toBeNull();expect(screen.queryByRole("button",{name:"批准测试"})).toBeNull();
});
it("keeps unreadable preparation uncertainty and verifies the original receipt without preparing again",async()=>{
 mock.prepare.mockRejectedValue(new MarketAPIError("PERMISSION_DENIED",403,true));open();await prepare();await screen.findByRole("heading",{name:"查询本次分析结果"});const intent=mock.prepare.mock.calls[0][1];mock.preparation.mockRejectedValueOnce(new MarketAPIError("PERMISSION_DENIED",403,true));
 fireEvent.click(screen.getByRole("button",{name:"查询本次分析结果"}));await waitFor(()=>expect(mock.preparation).toHaveBeenCalledOnce());expect(mock.preparation.mock.calls[0][2]).toBe(intent.key);expect(mock.prepare).toHaveBeenCalledOnce();expect(screen.queryByRole("button",{name:"准备AI分析"})).toBeNull();
 expect(screen.queryByRole("button",{name:"取消本次准备并重新选择"})).toBeNull();
 mock.preparation.mockResolvedValue({...prepared,requestKey:intent.key,input:intent.body});fireEvent.click(screen.getByRole("button",{name:"查询本次分析结果"}));await screen.findByRole("heading",{name:"确认本次AI分析"});expect(mock.prepare).toHaveBeenCalledOnce();expect(mock.execute).not.toHaveBeenCalled();
});
it("invalidates an old no-receipt proof when a new lookup cannot establish absence",async()=>{
 mock.prepare.mockRejectedValue(new MarketAPIError("CONFLICT",409,false));open();await prepare();await screen.findByRole("heading",{name:"查询本次分析结果"});
 mock.preparation.mockRejectedValueOnce(new MarketAPIError("NOT_FOUND",404,false));fireEvent.click(screen.getByRole("button",{name:"查询本次分析结果"}));await screen.findByRole("button",{name:"取消本次准备并重新选择"});
 mock.preparation.mockRejectedValue(new MarketAPIError("PERMISSION_DENIED",403,true));fireEvent.click(screen.getByRole("button",{name:"查询本次分析结果"}));
 await waitFor(()=>expect(mock.preparation).toHaveBeenCalledTimes(2));expect(screen.queryByRole("button",{name:"取消本次准备并重新选择"})).toBeNull();
 expect(screen.queryByRole("button",{name:"准备AI分析"})).toBeNull();expect(mock.execute).not.toHaveBeenCalled();
});
it("never releases a pending model start through the unsubmitted preparation action",async()=>{
 mock.execute.mockRejectedValue(new MarketAPIError("OUTCOME_UNKNOWN",503,true));open();await prepare();await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));await screen.findByRole("heading",{name:"查询本次分析结果"});
 mock.run.mockRejectedValue(new MarketAPIError("NOT_FOUND",404,false));fireEvent.click(screen.getByRole("button",{name:"查询本次分析结果"}));await screen.findByText(/尚未查到这次操作记录/);
 expect(screen.queryByRole("button",{name:"取消本次准备并重新选择"})).toBeNull();expect(screen.getByRole("button",{name:"分析另一组商品"})).toBeDisabled();expect(mock.execute).toHaveBeenCalledOnce();
});
it("releases a rejected preparation only after original-key lookup proves no receipt exists",async()=>{
 mock.prepare.mockRejectedValue(new MarketAPIError("CONFLICT",409,false));open();await prepare();await screen.findByRole("heading",{name:"查询本次分析结果"});
 const intent=mock.prepare.mock.calls[0][1];expect(screen.queryByRole("button",{name:"取消本次准备并重新选择"})).toBeNull();
 mock.preparation.mockRejectedValue(new MarketAPIError("NOT_FOUND",404,false));fireEvent.click(screen.getByRole("button",{name:"查询本次分析结果"}));
 fireEvent.click(await screen.findByRole("button",{name:"取消本次准备并重新选择"}));expect(mock.preparation.mock.calls[0][2]).toBe(intent.key);expect(mock.execute).not.toHaveBeenCalled();
 expect(await screen.findByRole("button",{name:"准备AI分析"})).toBeDisabled();mock.prepare.mockImplementation(async(_s,next)=>({...prepared,requestKey:next.key,input:next.body}));
 await prepare();await screen.findByRole("heading",{name:"确认本次AI分析"});expect(mock.prepare.mock.calls[1][1].key).not.toBe(intent.key);expect(mock.execute).not.toHaveBeenCalled();
});
it("releases only a fresh start whose original response proves it did not claim a run",async()=>{
 let revision="0";
 mock.config.mockImplementation(async(_scope,path)=>path.startsWith("execution-modes")?{mode:"default",revision}:{agent:{activation:"ENABLED"},canUse:true,canReadRuns:true,capabilities:[{id:"text.generate",readiness:"AVAILABLE"}]});
 mock.execute.mockImplementationOnce(async()=>{
  revision="1";
  throw new MarketAPIError("CONFIGURATION_CHANGED",409,false);
 });
 open();await prepare();
 await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"查看所选商品比较"})).toBeEnabled());
 expect(screen.queryByRole("button",{name:"按原内容重试分析"})).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"查看所选商品比较"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"准备AI分析"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"准备AI分析"}));
 await waitFor(()=>expect(mock.prepare).toHaveBeenCalledTimes(2));
 expect(mock.prepare.mock.calls[0][1].key).not.toBe(mock.prepare.mock.calls[1][1].key);
 expect(mock.prepare.mock.calls[1][1].body.expectedModeRevision).toBe("1");
 expect(mock.execute).toHaveBeenCalledOnce();
});

it("keeps an earlier uncertain start when its same-key retry is rejected before claim",async()=>{
 mock.execute.mockRejectedValueOnce(new MarketAPIError("OUTCOME_UNKNOWN",503));
 mock.execute.mockRejectedValueOnce(new MarketAPIError("CONFIGURATION_CHANGED",409,false));
 open();await prepare();
 await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));
 const retry=await screen.findByRole("button",{name:"按原内容重试分析"});
 await waitFor(()=>expect(retry).toBeEnabled());
 fireEvent.click(retry);
 await waitFor(()=>expect(mock.execute).toHaveBeenCalledTimes(2));
 expect(mock.execute.mock.calls[1][1].key).toBe(mock.execute.mock.calls[0][1].key);
 expect(screen.getByRole("button",{name:"查看所选商品比较"})).toBeDisabled();
 expect(screen.getByRole("button",{name:"查询本次分析结果"})).toBeVisible();
 expect(mock.prepare).toHaveBeenCalledOnce();
});

it("masks cached cross-candidate output immediately after a history authorization failure",async()=>{
 open();await prepare();await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));await screen.findByText("Saved advisory overview");mock.run.mockRejectedValue(new MarketAPIError("PERMISSION_DENIED",403,true));
 await act(async()=>{await queries.invalidateQueries({predicate:q=>q.queryKey.includes("run")});});
 await screen.findByText(/本次分析使用的部分资料现在无法查看/);expect(screen.queryByText("Saved advisory overview")).toBeNull();expect(screen.queryByRole("table")).toBeNull();expect(mock.execute).toHaveBeenCalledOnce();
});
it("keeps an UNKNOWN run from opening another analysis",async()=>{
 mock.execute.mockImplementation(async(_s,intent)=>({...result,requestKey:intent.key,phase:"stopped",validated:false,proposal:undefined,usageStatus:"unknown_reserved",stopReason:"usage_unknown"}));open();await prepare();await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));await screen.findByText("这次分析的结果或费用还未确认，请查询操作结果。");expect(screen.getByRole("button",{name:"分析另一组商品"})).toBeDisabled();expect(mock.prepare).toHaveBeenCalledOnce();expect(mock.execute).toHaveBeenCalledOnce();
});
it("masks cached analysis during a parent evidence refresh and reauthorizes the original key",async()=>{
 const screenView=open();await prepare();await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));await screen.findByText("Saved advisory overview");
 const original=mock.execute.mock.calls[0][1].key;mock.run.mockRejectedValue(new MarketAPIError("PERMISSION_DENIED",403,true));
 const props={scope:{userId:"user",organizationId:"org"},projectId:project,archived:false,view:"selection" as const};
 screenView.rerender(<QueryClientProvider client={queries}><ResearchAnalysisFlow {...props} selected={[]} evidenceReadKey="refresh-1" evidenceReadable={false}/></QueryClientProvider>);
 expect(screen.queryByText("Saved advisory overview")).toBeNull();expect(screen.queryByRole("table")).toBeNull();
 screenView.rerender(<QueryClientProvider client={queries}><ResearchAnalysisFlow {...props} selected={[]} evidenceReadKey="refresh-1" evidenceReadable/></QueryClientProvider>);
 await waitFor(()=>expect(mock.run.mock.calls.some(c=>c[2]===original)).toBe(true));await screen.findByText(/本次分析使用的部分资料现在无法查看/);expect(screen.queryByText("Saved advisory overview")).toBeNull();
 mock.run.mockResolvedValue({...result,requestKey:original});
 screenView.rerender(<QueryClientProvider client={queries}><ResearchAnalysisFlow {...props} selected={selected.map(c=>({...c,revision:2}))} evidenceReadKey="refresh-2" evidenceReadable/></QueryClientProvider>);
 await screen.findByText("Saved advisory overview");expect(mock.execute).toHaveBeenCalledOnce();
});

const firstPageSamples = [
  {asin:"TPG0000006", price:24.99, checksum:"78d0044fc82e9ca70404418ef0f51e5849dec04b414df9cf22492f089686b44a"},
  {asin:"TPG0000028", price:28.99, checksum:"92f259a00e1b11e7336d4483ac29fa8ece77c8577a46168c0c62e43939a58618"},
];
const readableSamples = selected.map((sample,index) => {
  const original = firstPageSamples[index];
  return {
    ...sample,
    evidenceDigest:String(index+1).repeat(64),
    observation:{
      ...sample.observation!,
      ...original,
      currency:"USD",
      title:original.asin,
      ref:{...sample.observation!.ref,checksum:original.checksum},
    },
  };
});
const sampleInspection = {
  ...facts,
  candidates:facts.candidates.map((candidate,index) => ({
    ...candidate,
    research:{...candidate.research,EvidenceDigest:readableSamples[index].evidenceDigest!},
    observation:{...candidate.observation,...firstPageSamples[index],currency:"USD"},
    facts:[{...candidate.facts[0],value:firstPageSamples[index].asin}],
  })),
  summary:{selected:2,unpriced:0,prices:[{
    currency:"USD",basis:"synthetic_listing_offer",count:2,minimum:24.99,maximum:28.99,
  }]},
};

async function openIncompletePage(view:"research"|"selection"="research") {
  const unreadable = Array.from({length:48},(_,index) => ({
    ...selected[0],
    id:"44444444-4444-4444-8444-"+String(index).padStart(12,"0"),
    observation:undefined,
    evidenceDigest:undefined,
  }));
  mock.page.mockReset().mockResolvedValue({items:[...readableSamples,...unreadable],incomplete:true});
  const real = await vi.importActual<typeof import("@/lib/api/research-analysis")>("@/lib/api/research-analysis");
  mock.inspect.mockImplementation(real.inspectResearch);
  queries = new QueryClient({defaultOptions:{queries:{retry:false}}});
  render(<QueryClientProvider client={queries}>
    <ResearchPanel scope={{userId:"user",organizationId:"org"}} projectId={project} archived={false} view={view} workflowStep={view==="research"?"summary":undefined}/>
  </QueryClientProvider>);
  fireEvent.click(await screen.findByRole("checkbox",{name:"TPG0000006"}));
  fireEvent.click(screen.getByRole("checkbox",{name:"TPG0000028"}));
  return screen.getByRole("button",{name:"查看所选商品比较"});
}

it("compares the two readable originals through the existing endpoint when the other 48 time out",async()=>{
  const fetcher = vi.fn<(path:string,init:RequestInit)=>Promise<Response>>(async () => Response.json(sampleInspection));
  vi.stubGlobal("fetch",fetcher);
  const comparison = await openIncompletePage("selection");
  expect(screen.getByText("部分商品资料暂时无法确认，请刷新后再查看。")).toBeVisible();
  expect(screen.getAllByRole("checkbox",{name:"这份资料暂时无法查看"})).toHaveLength(48);
  expect(comparison).toBeEnabled();
  fireEvent.click(comparison);
  expect(await screen.findByText("本次比较 2 件")).toBeVisible();
  expect(screen.getByText("USD 24.99–28.99",{exact:true})).toBeVisible();
  expect(fetcher).toHaveBeenCalledOnce();
  const [path,init] = fetcher.mock.calls[0];
  expect(path).toBe("/api/workbench/research/projects/"+project+"/analysis/inspect");
  expect(init.method).toBe("POST");
  expect(JSON.parse(String(init.body)).candidates).toEqual(readableSamples.map(sample => ({
    candidateId:sample.id,expectedRevision:"1",linkId:sample.selectedLinkId,evidenceDigest:sample.evidenceDigest,
    selection:{itemId:sample.id,expectedRevision:"1",originalPublicationId:sample.id,originalVersion:"1"},
  })));
  expect(screen.getByRole("button",{name:"准备AI分析"})).toBeDisabled();
  expect(mock.prepare).not.toHaveBeenCalled();
  expect(mock.execute).not.toHaveBeenCalled();
});

it.each([
  ["version changed",409,"AGENT_CONFLICT"],
  ["digest changed",409,"AGENT_CONFLICT"],
  ["permission revoked",403,"PERMISSION_DENIED"],
] as const)("hides the existing comparison when the endpoint reports %s for a selected original",async (_reason,status,code)=>{
  const fetcher = vi.fn()
    .mockResolvedValueOnce(Response.json(sampleInspection))
    .mockResolvedValueOnce(Response.json({code},{status}));
  vi.stubGlobal("fetch",fetcher);
  const comparison = await openIncompletePage();
  fireEvent.click(comparison);
  await screen.findByText("本次比较 2 件");
  fireEvent.click(comparison);
  await screen.findByText("部分商品资料暂时无法确认，请刷新后重新选择。");
  expect(screen.queryByText("本次比较 2 件")).not.toBeInTheDocument();
  expect(screen.queryByRole("table")).not.toBeInTheDocument();
  expect(fetcher).toHaveBeenCalledTimes(2);
});
it.each(["version","digest"] as const)("rejects a successful response with the wrong selected original %s",async changed=>{
  const [first,second] = sampleInspection.candidates;
  const inconsistent = changed==="version"
    ? {...first,ref:{...first.ref,CatalogVersion:"2"}}
    : {...first,research:{...first.research,EvidenceDigest:"f".repeat(64)}};
  const fetcher = vi.fn().mockResolvedValue(Response.json({...sampleInspection,candidates:[inconsistent,second]}));
  vi.stubGlobal("fetch",fetcher);
  fireEvent.click(await openIncompletePage());
  expect(await screen.findByText("所选商品资料已变化，请刷新后重新选择。")).toBeVisible();
  expect(screen.queryByText("本次比较 2 件")).not.toBeInTheDocument();
  expect(screen.queryByRole("table")).not.toBeInTheDocument();
  expect(fetcher).toHaveBeenCalledOnce();
});

it("keeps confirmed owned usage separate from the unresolved second call",async()=>{
 const owned=JSON.parse(JSON.stringify({...prepared,billingMode:"usage_only",referencePriceVersion:undefined,maximumCostMicros:undefined,maximumCallCostMicros:undefined,currency:undefined}));
 mock.prepare.mockImplementation(async(_s,intent)=>({...owned,requestKey:intent.key,input:intent.body}));
 mock.execute.mockImplementation(async(_s,intent)=>({...result,requestKey:intent.key,billingMode:"usage_only",currency:undefined,costMicros:undefined,tokens:30,phase:"stopped",validated:false,proposal:undefined,usageStatus:"pending"}));
 open();
 await prepare();
 await screen.findByText("所选 2 件商品");
 expect(screen.queryByText(/不消耗硕米 AI 点数|处理用量上限/)).toBeNull();
 expect(screen.queryByText(/费用估算上限/)).toBeNull();
 expect(mock.execute).not.toHaveBeenCalled();
 await waitFor(()=>expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"确认生成AI建议"}));
 await screen.findByText(/已确认 30 tokens。仍有用量待核实/);
 expect(screen.getByRole("button",{name:"分析另一组商品"})).toBeDisabled();
 expect(mock.execute).toHaveBeenCalledOnce();
});

it("keeps authorized project history readable with the agent absent from the catalog",async()=>{
 mock.config.mockRejectedValue(new ConfigurationError("NOT_FOUND",404));
 mock.recent.mockResolvedValue({items:[{runId:other,requestKey:key,phase:"human_review_required",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""});
 mock.run.mockResolvedValue(result);
 open();
 fireEvent.click(await screen.findByRole("button",{name:/查看建议/}));
 await screen.findByText("Saved advisory overview");
 expect(screen.getByRole("button",{name:"准备AI分析"})).toBeDisabled();
 expect(mock.prepare).not.toHaveBeenCalled();
 expect(mock.execute).not.toHaveBeenCalled();
});

it("uses the server's frozen goal and candidates on reopen and keeps unrelated history accessible",async()=>{
 open();await prepare();await screen.findByRole("heading",{name:"确认本次AI分析"});
 const original=mock.prepare.mock.calls[0][1];
 cleanup();
 const storageKey=Object.keys(localStorage).find(k=>k.includes("research-analysis")&&k.includes("prepared"))!;
 const cache=JSON.parse(localStorage.getItem(storageKey)!);
 cache.input={...original.body,goalSummary:"缓存中的其他目标",candidates:original.body.candidates.map((c:{linkId:string})=>({...c,linkId:project}))};
 localStorage.setItem(storageKey,JSON.stringify(cache));
 mock.preparation.mockResolvedValue({...prepared,requestKey:original.key,input:original.body});
 open();
 await screen.findByRole("heading",{name:"确认本次AI分析"});
 expect(screen.queryByText("缓存中的其他目标")).toBeNull();
 expect(screen.getByText(original.body.goalSummary)).toBeTruthy();
 expect(mock.prepare).toHaveBeenCalledOnce();
 expect(mock.execute).not.toHaveBeenCalled();
 cleanup();
 mock.preparation.mockRejectedValue(new MarketAPIError("PERMISSION_DENIED",403,true));
 mock.recent.mockResolvedValue({items:[{runId:other,requestKey:key,phase:"human_review_required",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""});
 mock.run.mockResolvedValue(result);
 open();
 await screen.findByText(/暂时无法核实原准备/);
 fireEvent.click(await screen.findByRole("button",{name:/查看建议/}));
 await screen.findByText("Saved advisory overview");
 expect(screen.queryByText(original.body.goalSummary)).toBeNull();
});

it.each([true,false])("respects resume eligibility for saved project analysis (%s)",async canResume=>{
 mock.recent.mockResolvedValue({items:[{runId:other,requestKey:key,phase:"interrupted",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""});
 mock.run.mockResolvedValue({...result,phase:"interrupted",validated:false,proposal:undefined,canResume,unresolved:["核对库存"]});
 open();
 fireEvent.click(await screen.findByRole("button",{name:/查看分析进度/}));
 await screen.findByText(/核对库存/);
 expect(!!screen.queryByRole("button",{name:"继续本次分析"})).toBe(canResume);
 expect(!!screen.queryByRole("status",{name:"分析已暂停"})).toBe(!canResume);
 expect(mock.execute).not.toHaveBeenCalled();
});

it("rechecks a paused project resume before leaving local verification without another send", async () => {
 const paused = {...result,phase:"interrupted",validated:false,proposal:undefined,canResume:false};
 mock.recent.mockResolvedValue({items:[{runId:other,requestKey:key,phase:"interrupted",startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""});
 mock.run.mockResolvedValue({...paused,canResume:true});
 mock.execute.mockRejectedValue(new MarketAPIError("OUTCOME_UNKNOWN",503,true));
 open();
 fireEvent.click(await screen.findByRole("button",{name:/查看分析进度/}));
 fireEvent.click(await screen.findByRole("button",{name:"继续本次分析"}));
 const check = await screen.findByRole("button",{name:"查询本次分析结果"});
 mock.run.mockResolvedValue({...paused,usageStatus:"unknown_reserved"});
 fireEvent.click(check);
 await screen.findByRole("status",{name:"分析已暂停"});
 const leave = () => screen.queryByRole("button",{name:"保留记录并退出核实"});
 expect(leave()).toBeNull();
 expect(screen.getByRole("button",{name:"按原内容重试分析"})).toBeDisabled();
 mock.run.mockResolvedValue(paused);
 fireEvent.click(check);
 await waitFor(()=>expect(leave()).toBeEnabled());
 mock.run.mockResolvedValue({...paused,configurationSnapshotRef:{...prepared.configurationSnapshotRef,Digest:"b".repeat(64)}});
 fireEvent.click(leave()!);
 await waitFor(()=>expect(check).toBeEnabled());
 expect(check).toBeInTheDocument();
 mock.run.mockResolvedValue(paused);
 fireEvent.click(check);
 await waitFor(()=>expect(leave()).toBeEnabled());
 fireEvent.click(leave()!);
 await waitFor(()=>expect(check).not.toBeInTheDocument());
 expect(screen.getByRole("status",{name:"分析已暂停"})).toBeVisible();
 expect(mock.execute).toHaveBeenCalledOnce();
 expect(mock.prepare).not.toHaveBeenCalled();
});

it("keeps the original research key while reading another result and rechecks it on return",async()=>{
 const pending={...result,runId:"44444444-4444-4444-8444-444444444444",phase:"stopped",validated:false,proposal:undefined,billingMode:"usage_only",currency:undefined,costMicros:undefined,tokens:30,usageStatus:"pending"};
 const history={...result,configurationSnapshotRef:{...result.configurationSnapshotRef,ID:other}};
 mock.recent.mockResolvedValue({items:[{...history,startedAt:"2026-10-14T00:00:00Z"}],nextCursor:""});
 mock.execute.mockImplementation(async(_scope,intent)=>({...pending,requestKey:intent.key}));
 open();
 await prepare();
 const start=()=>screen.getByRole("button",{name:"确认生成AI建议"});
 const clear=()=>screen.getByRole("button",{name:"分析另一组商品"});
 await waitFor(()=>expect(start()).toBeEnabled());
 fireEvent.click(start());
 await screen.findByText(/已确认 30 tokens。仍有用量待核实/);
 const original=mock.execute.mock.calls[0][1].key;
 expect(clear()).toBeDisabled();
 mock.run.mockImplementation(async(_scope,_project,k)=>k===key?history:{...pending,requestKey:original});
 fireEvent.click(await screen.findByRole("button",{name:/查看建议/}));
 await screen.findByText("Saved advisory overview");
 expect(clear()).toBeDisabled();
 expect(start()).toBeDisabled();
 expect(JSON.stringify(localStorage)).toContain(original);
 fireEvent.click(screen.getByRole("button",{name:"返回本次分析"}));
 await screen.findByText(/已确认 30 tokens。仍有用量待核实/);
 expect(clear()).toBeDisabled();
 mock.run.mockResolvedValue({...result,requestKey:original,runId:pending.runId});
 fireEvent.click(screen.getByRole("button",{name:"核实本次分析"}));
 await waitFor(()=>expect(clear()).toBeEnabled());
 fireEvent.click(clear());
 expect(JSON.stringify(localStorage)).not.toContain(original);
 expect(mock.execute).toHaveBeenCalledOnce();
});

it("does not clear a preparation using a result for a different snapshot",async()=>{
 mock.run.mockImplementation(async(_scope,_project,requestKey)=>({...result,requestKey,configurationSnapshotRef:{...result.configurationSnapshotRef,Digest:"b".repeat(64)}}));
 open();
 await prepare();
 await waitFor(()=>expect(mock.run).toHaveBeenCalledOnce());
 await waitFor(()=>expect(queries.isFetching()).toBe(0));
 expect(screen.getByRole("button",{name:"分析另一组商品"})).toBeDisabled();
 expect(screen.getByRole("button",{name:"确认生成AI建议"})).toBeDisabled();
 expect(mock.execute).not.toHaveBeenCalled();
});
