import {beforeEach,afterEach,describe,it,expect,vi} from "vitest";
import {render,screen,waitFor,cleanup,fireEvent} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {PODArtworkFlow} from "./pod-artwork-flow";
import type {ArtworkRun} from "@/lib/contracts/pod-artwork";
import type {CatalogEntry} from "@/lib/contracts/agent-configuration";
const guard=vi.hoisted(()=>vi.fn(()=>()=>{}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({registerOrganizationSwitchGuard:guard})}));
const id="00000000-0000-4000-8000-000000000001",template="00000000-0000-4000-8000-000000000002",runId="00000000-0000-4000-8000-000000000003",itemId="00000000-0000-4000-8000-000000000004";
const scope={userId:"actor",organizationId:"org"};
const entry:CatalogEntry={agent:{agentId:"pod.design.agent",activation:"ENABLED",revision:"1",activationEpoch:"1",defaultTemplate:{templateId:template,revision:"1"},updatedAt:"2026-10-14T00:00:00Z"},name:"POD设计智能体",description:"原创图案",definitionVersion:"v1.0.0",parameterSchema:"pod-artwork-config-v1",canConfigure:true,canUse:true,canReadRuns:true,capabilities:[]};
let current:ArtworkRun;let post=vi.fn<(path:string,body:unknown,headers?:HeadersInit)=>void>();
beforeEach(()=>{localStorage.clear();post=vi.fn<(path:string,body:unknown,headers?:HeadersInit)=>void>();current={runId,requestKey:id,contextId:id,theme:"森林狐狸",requirements:"水彩风格",status:"awaiting_plan_approval",planRevision:1,planDigest:"a".repeat(64),quoteDigest:"b".repeat(64),unitVersion:"ai-micropoint-v1",points:"12000000",settledPoints:"0",candidates:[],resultDigest:"",confirmationActionId:"",generationAdmitted:false,generationAllowed:true,saveAvailable:false,saved:null,mode:"default",modeRevision:"0",template:{templateId:template,revision:"1"},block:null,pendingCommand:null,recoverableEffects:[]};
vi.stubGlobal("fetch",vi.fn(async(url,init)=>{const path=String(url);if(path.endsWith("/model-options"))return Response.json({defaultAvailable:true,options:[]});if(path.includes("execution-modes"))return Response.json({subject:{kind:"registered_agent",id:"pod.design.agent"},definition:{id:"pod.design.agent",version:"v1.0.0"},mode:"default",revision:"0",policyVersion:"agent-execution-policy-v1",canConfigure:true,updatedAt:"2026-10-14T00:00:00Z",updatedBy:""});if(path.includes("recent-runs"))return Response.json({items:[],nextCursor:""});if(init?.method==="POST"){post(path,JSON.parse(init.body),init.headers);if(path.endsWith("start")){const b=JSON.parse(init.body);current.contextId=b.contextId;current.requestKey=new Headers(init.headers).get("Idempotency-Key")!;current.status="awaiting_final_approval";current.confirmationActionId=new Headers(init.headers).get("Idempotency-Key")!;current.generationAdmitted=true;current.candidates=[{assetId:"artwork-asset",url:"https://cdn.example/artwork.png",width:1024,height:1024,hash:"c".repeat(64)}];current.resultDigest="d".repeat(64);current.saveAvailable=true}if(path.endsWith("save")){current.status="completed";current.saveAvailable=false;current.saved={operationId:id,batchId:id,itemId,productKey:"product",publicationId:id,sourceVersion:"1",artifactHash:"c".repeat(64)}}}return Response.json(structuredClone(current))}));});
afterEach(()=>{cleanup();vi.unstubAllGlobals()});

it("blocks a new artwork command when model lookup fails",async()=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith("/model-options")?Promise.resolve(Response.json({},{status:503})):base(url,init));
 mount();
 await screen.findByText(/暂时无法读取可选的生图模型/);
 expect(screen.getByRole("button",{name:"生成一张图案"})).toBeDisabled();
 expect(post).not.toHaveBeenCalled();
});

it.each([["openai","OpenAI",true],["openai","OpenAI",false],["google","Gemini",true],["zhipu","智谱",false]] as const)("explains the %s generation charge before submitting the exact route",async(provider,label,owned)=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const route={BindingID:"generation-11111111-1111-8111-8111-111111111111",RevisionID:"model-revision-v1"};
 const option={ability:"generation",route,model:"new-image-model",channelName:"官方账号",provider,quality:"low",
  resolution:"1024x1024",unitVersion:owned?"provider-image-count-v1":"ai-micropoint-v1",points:owned?"0":"70000000"};
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith("/model-options")?Promise.resolve(Response.json({defaultAvailable:false,options:[option]})):base(url,init));
 Object.assign(current,{unitVersion:option.unitVersion,points:option.points});
 mount();
 const selector=await screen.findByRole("combobox",{name:"生图模型"});
 expect(selector).toHaveValue("");
 fireEvent.change(selector,{target:{value:route.BindingID+"/"+route.RevisionID}});
 expect(screen.getByText(new RegExp(label+(owned?".*low.*企业.*不扣.*超.*企业":".*low.*预留 70 点.*最多扣 70 点.*超.*平台")))).toBeVisible();
 expect(post).not.toHaveBeenCalled();
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"森林狐狸"}});
 fireEvent.click(screen.getByRole("button",{name:"生成一张图案"}));
 await screen.findByRole("button",{name:"确认并保存作品"});
 expect(post.mock.calls[0]?.[1]).toMatchObject({route});
 expect(post).toHaveBeenCalledTimes(1);
});

it.each([true,false])("uses only a chosen generation binding and displays the payer, owned=%s",async owned=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const route={BindingID:"generation-11111111-1111-8111-8111-111111111111",RevisionID:"model-revision-v1"};
 const option={ability:"generation",route,model:"new-image-model",channelName:"百炼北京",provider:"bailian",quality:"auto",
  resolution:"1024x1024",unitVersion:owned?"provider-image-count-v1":"ai-micropoint-v1",points:owned?"0":"10000000"};
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith("/model-options")?Promise.resolve(Response.json({defaultAvailable:false,options:[option]})):base(url,init));
 if(owned)Object.assign(current,{unitVersion:option.unitVersion,points:"0"});
 mount();
 const selector=await screen.findByRole("combobox",{name:"生图模型"});
 expect(selector).toHaveValue("");
 expect(screen.getByRole("option",{name:"请选择生图模型"})).toBeVisible();
 expect(screen.queryByRole("option",{name:"使用企业默认模型"})).toBeNull();
 expect(screen.getByRole("button",{name:"生成一张图案"})).toBeDisabled();
 const opt=await screen.findByRole("option",{name:/百炼北京.*new-image-model/});
 fireEvent.change(selector,{target:{value:(opt as HTMLOptionElement).value}});
 expect(screen.getByText(owned?/企业直接.*不扣点/:/每张.*10.*点/)).toBeVisible();
 expect(post).not.toHaveBeenCalled();
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"森林狐狸"}});
 fireEvent.click(screen.getByRole("button",{name:"生成一张图案"}));
 await screen.findByRole("button",{name:"确认并保存作品"});
 expect(post.mock.calls[0]?.[1]).toMatchObject({route});
 expect(post.mock.calls[0]?.[1]).not.toHaveProperty("provider");
 expect(post).toHaveBeenCalledTimes(1);
 if(owned)expect(screen.getByText(/企业直接.*不扣点/)).toBeVisible();
});
it.each([false,true])("follows the precise generation default until a deliberate single task change (%s)",async manual=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const selected={BindingID:"generation-22222222-2222-8222-8222-222222222222",RevisionID:"version-b"};
 const first={BindingID:"generation-11111111-1111-8111-8111-111111111111",RevisionID:"version-a"};
 const option={ability:"generation",provider:"bailian",quality:"auto",resolution:"1024x1024",channelName:"百炼北京",unitVersion:"ai-micropoint-v1",points:"10000000"};
 const options=[{...option,model:"other",route:first},{...option,model:"chosen",route:selected,unitVersion:"provider-image-count-v1",points:"0"}];
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith("/model-options")?Promise.resolve(Response.json({defaultAvailable:false,selectionSource:"enterprise",selected,options})):base(url,init));
 mount(false);
 const selector=await screen.findByRole("combobox",{name:"生图模型"});
 expect(selector).toHaveValue(selected.BindingID+"/"+selected.RevisionID);
 expect(screen.getByText(/企业默认.*chosen/)).toBeVisible();
 expect(screen.getByText(/企业直接.*不扣点/)).toBeVisible();
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"林间小屋"}});
 const submit=screen.getByRole("button",{name:"生成一张图案"});
 await waitFor(()=>expect(submit).toBeEnabled());
 if(manual){
  fireEvent.change(selector,{target:{value:first.BindingID+"/"+first.RevisionID}});
  expect(screen.getByText(/每张.*10.*点/)).toBeVisible();
 }
 expect(post).not.toHaveBeenCalled();
 fireEvent.click(submit);
 await waitFor(()=>expect(post).toHaveBeenCalledTimes(1));
 expect(post.mock.calls[0][1]).toMatchObject({route:manual?first:selected});
});

it.each([true,false])("drops a one-task platform choice for the next artwork, default present=%s",async hasDefault=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const selected={BindingID:"generation-22222222-2222-8222-8222-222222222222",RevisionID:"version-b"};
 const first={BindingID:"generation-11111111-1111-8111-8111-111111111111",RevisionID:"version-a"};
 const option={ability:"generation",provider:"bailian",quality:"auto",resolution:"1024x1024",channelName:"百炼北京",unitVersion:"ai-micropoint-v1",points:"10000000"};
 const options=[{...option,model:"other",route:first},{...option,model:"chosen",route:selected,unitVersion:"provider-image-count-v1",points:"0"}];
 let reads=0;
 const saved=hasDefault?{selectionSource:"enterprise",selected}:{};
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith("/model-options")?Promise.resolve(Response.json({defaultAvailable:false,...(++reads>1?saved:{}),options})):base(url,init));
 mount(false,entry,30000);
 const selector=await screen.findByRole("combobox",{name:"生图模型"});
 fireEvent.change(selector,{target:{value:first.BindingID+"/"+first.RevisionID}});
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"林间小屋"}});
 const submit=screen.getByRole("button",{name:"生成一张图案"});
 await waitFor(()=>expect(submit).toBeEnabled());
 fireEvent.click(submit);
 fireEvent.click(await screen.findByRole("button",{name:"确认并保存作品"}));
 fireEvent.click(await screen.findByRole("button",{name:"创作另一个图案"}));
 const next=await screen.findByRole("combobox",{name:"生图模型"});
 await waitFor(()=>expect(next).toBeEnabled());
 expect(reads).toBe(2);
 expect(next).toHaveValue(hasDefault?selected.BindingID+"/"+selected.RevisionID:"");
 expect(post).toHaveBeenCalledTimes(2);
 if(!hasDefault)expect(screen.getByRole("button",{name:"生成一张图案"})).toBeDisabled();
});

it.each(["unavailable","changed"])("requires an explicit choice for %s defaults",async reason=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const route={BindingID:"generation-11111111-1111-8111-8111-111111111111",RevisionID:"current"};
 const option={ability:"generation",route,model:"other",channelName:"百炼北京",provider:"bailian",quality:"auto",resolution:"1024x1024",unitVersion:"ai-micropoint-v1",points:"10000000"};
 const selection=reason==="unavailable"?{selectionSource:"unavailable"}:{selectionSource:"enterprise",selected:{...route,RevisionID:"old"}};
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith("/model-options")?Promise.resolve(Response.json({defaultAvailable:false,...selection,options:[option]})):base(url,init));
 mount(false);
 const selector=await screen.findByRole("combobox",{name:"生图模型"});
 expect(selector).toHaveValue("");
 expect(screen.getByText(/已配置的生图模型当前不可用/)).toBeVisible();
 const submit=screen.getByRole("button",{name:"生成一张图案"});
 expect(submit).toBeDisabled();
 fireEvent.change(selector,{target:{value:route.BindingID+"/"+route.RevisionID}});
 await waitFor(()=>expect(submit).toBeEnabled());
 expect(post).not.toHaveBeenCalled();
});
function mount(podAvailable=true,value=entry,staleTime=0){const client=new QueryClient({defaultOptions:{queries:{retry:false,staleTime}}});render(<QueryClientProvider client={client}><PODArtworkFlow scope={scope} entry={value} templates={[]} nonce={0} podAvailable={podAvailable}/></QueryClientProvider>)}

it("keeps unavailable-only artwork history distinct from empty history",async()=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).includes("recent-runs")?Promise.resolve(Response.json({items:[],nextCursor:"",unavailableCount:2})):base(url,init));
 mount();
 expect(await screen.findByText(/本页有 2 个原任务/)).toHaveTextContent("记录已保留");
 expect(screen.queryByText("暂无当前企业及本人的图案运行。")).toBeNull();
 expect(post).not.toHaveBeenCalled();
});

it("keeps original history readable without offering to generate from an old plan",async()=>{
 localStorage.setItem(`pod.artwork.last:${JSON.stringify([scope.userId,scope.organizationId])}`,runId);
 mount(true,{...entry,canUse:false});
 await screen.findByText("尚未开始生成");
 expect(screen.queryByRole("button",{name:"生成一张图案"})).toBeNull();
 expect(post).not.toHaveBeenCalled();
 expect(screen.getByText(new RegExp(runId))).toBeInTheDocument();
});

it("preserves the read candidate but disables saving without the write capability",async()=>{current.status="awaiting_final_approval";current.generationAdmitted=true;current.saveAvailable=true;current.resultDigest="d".repeat(64);current.candidates=[{assetId:"artwork-asset",url:"https://cdn.example/artwork.png",width:1024,height:1024,hash:"c".repeat(64)}];localStorage.setItem(`pod.artwork.last:${JSON.stringify([scope.userId,scope.organizationId])}`,runId);mount(true,{...entry,canUse:false});await screen.findByRole("img",{name:"森林狐狸"});expect(screen.getByRole("button",{name:"确认并保存作品"})).toBeDisabled();fireEvent.click(screen.getByRole("button",{name:"确认并保存作品"}));expect(post).not.toHaveBeenCalled()});
describe("POD原创图案路径",()=>{
 it("一次启动生成，核对实际图案后另行保存",async()=>{
  mount();fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"森林狐狸"}});
  const generate=await screen.findByRole("button",{name:"生成一张图案"});
  await waitFor(()=>expect(generate).toBeEnabled());
  fireEvent.click(generate);
  await screen.findByRole("button",{name:"确认并保存作品"});
  expect(post).toHaveBeenCalledTimes(1);
  expect(post.mock.calls[0]?.[0]).toMatch(/\/start$/);
  expect(screen.queryByText("作品已保存到我的数据。")).toBeNull();
  expect(screen.getByRole("img",{name:"森林狐狸"})).toHaveAttribute("src","https://cdn.example/artwork.png");
  fireEvent.click(screen.getByRole("button",{name:"确认并保存作品"}));
  const link=await screen.findByRole("link",{name:"选择模板，进入布局与效果图 →"});
  expect(link).toHaveAttribute("href",`/workbench/supply/catalogs/sds/design?artwork=${itemId}`);
  expect(post).toHaveBeenCalledTimes(2);
 });
 it("刷新后先读回原键，必要时明确重试同一请求",async()=>{
  current.status="executing";current.generationAdmitted=true;current.confirmationActionId=id;
  const original={kind:"start",key:id,body:{contextId:id,theme:"森林狐狸",requirements:"水彩风格",expectedModeRevision:"0"}};
  const storageKey=`resource.pending:${JSON.stringify([scope.userId,scope.organizationId,"pod-artwork-start-v1"])}`;
  localStorage.setItem(storageKey,JSON.stringify(original));mount();
  fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
  await screen.findByText("原请求尚未核实，可再次读取或明确重试同一请求。");
  expect(fetch).toHaveBeenCalledWith(expect.stringContaining(`/by-key/${id}/${id}`),expect.anything());
  expect(post).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button",{name:"重试同一请求"}));
  await screen.findByRole("button",{name:"确认并保存作品"});
  expect(post).toHaveBeenCalledTimes(1);
  expect(new Headers(post.mock.calls[0]?.[2]).get("Idempotency-Key")).toBe(id);
  expect(post.mock.calls[0]?.[1]).toEqual(original.body);
 });
 it("只读或模式变化保留原候选并禁用新的保存",async()=>{current.status="awaiting_final_approval";current.generationAllowed=false;current.mode="read_only";current.candidates=[{assetId:"artwork-asset",url:"https://cdn.example/artwork.png",width:1024,height:1024,hash:"c".repeat(64)}];localStorage.setItem(`pod.artwork.last:${JSON.stringify([scope.userId,scope.organizationId])}`,runId);mount();await screen.findByRole("img",{name:"森林狐狸"});expect(screen.queryByRole("button",{name:"确认并保存作品"})).toBeNull();expect(post).not.toHaveBeenCalled()});
});

it("keeps saved artwork usable without a broken SDS continuation",async()=>{current.status="completed";current.generationAdmitted=true;current.candidates=[{assetId:"artwork-asset",url:"https://cdn.example/artwork.png",width:1024,height:1024,hash:"c".repeat(64)}];current.saved={operationId:id,batchId:id,itemId,productKey:"product",publicationId:id,sourceVersion:"1",artifactHash:"c".repeat(64)};localStorage.setItem(`pod.artwork.last:${JSON.stringify([scope.userId,scope.organizationId])}`,runId);mount(false);await screen.findByText("作品已保存到我的数据。");expect(screen.queryByRole("link",{name:"选择模板，进入布局与效果图 →"})).toBeNull();expect(screen.getByRole("link",{name:"查看我的数据"})).toBeInTheDocument();expect(post).not.toHaveBeenCalled()});

it("recovers the original pending save while still awaiting approval",async()=>{current.status="awaiting_final_approval";current.generationAdmitted=true;current.pendingCommand={ActionID:id,Kind:"approve_results",Phase:"publication_started",PlanRevision:1};localStorage.setItem(`pod.artwork.last:${JSON.stringify([scope.userId,scope.organizationId])}`,runId);mount();fireEvent.click(await screen.findByRole("button",{name:"继续核实原保存操作"}));await waitFor(()=>expect(post).toHaveBeenCalledTimes(1));expect(new Headers(post.mock.calls[0]?.[2]).get("Idempotency-Key")).toBe(id);expect(post.mock.calls[0]?.[0]).toMatch(/resume$/)});

it("identifies and opens the original artwork by its full run reference without a write",async()=>{
 const original=fetch;
 vi.stubGlobal("fetch",vi.fn((url,init)=>String(url).includes("recent-runs")?Promise.resolve(Response.json({items:[{runId,contextId:id,contextKind:"pod-artwork-v1",status:"awaiting_plan_approval",targetPlatform:"sds",createdAt:"2026-10-18T00:00:00Z"}],nextCursor:""})):original(url,init)));
 mount();fireEvent.click(await screen.findByRole("button",{name:new RegExp(runId)}));
 await screen.findByText("尚未开始生成");
 expect(fetch).toHaveBeenCalledWith(expect.stringContaining(`/runs/${runId}`),expect.anything());expect(post).not.toHaveBeenCalled();
});


it("allows a new start after an old fee-only command was left in the browser",async()=>{
 const old={kind:"prepare",key:id,body:{contextId:id,theme:"旧图案",requirements:"水彩风格",expectedModeRevision:"0"}};
 localStorage.setItem(`resource.pending:${JSON.stringify([scope.userId,scope.organizationId,"pod-artwork"])}`,JSON.stringify(old));
 mount();
 const generate=await screen.findByRole("button",{name:"生成一张图案"});
 await waitFor(()=>expect(generate).toBeEnabled());
 expect(screen.queryByRole("button",{name:"重试同一请求"})).toBeNull();
 expect(post).not.toHaveBeenCalled();
});
