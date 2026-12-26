import {beforeEach,afterEach,describe,it,expect,vi} from "vitest";
import {act,render,screen,waitFor,cleanup,fireEvent,within} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {QueryProvider} from "@/components/providers/query-provider";
import {PODArtworkFlow} from "./pod-artwork-flow";
import type {ArtworkRun} from "@/lib/contracts/pod-artwork";
import type {CatalogEntry} from "@/lib/contracts/agent-configuration";
const guard=vi.hoisted(()=>vi.fn(()=>()=>{}));
const authority=vi.hoisted(()=>({effectiveMemberId:"member-a",roles:["listingkit_operator"],permissions:[] as string[]}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({...authority,registerOrganizationSwitchGuard:guard})}));
const id="00000000-0000-4000-8000-000000000001",template="00000000-0000-4000-8000-000000000002",runId="00000000-0000-4000-8000-000000000003",itemId="00000000-0000-4000-8000-000000000004";
const scope={userId:"actor",organizationId:"org"};
const entry:CatalogEntry={agent:{agentId:"pod.design.agent",activation:"ENABLED",revision:"1",activationEpoch:"1",defaultTemplate:{templateId:template,revision:"1"},updatedAt:"2026-10-14T00:00:00Z"},name:"POD设计智能体",description:"原创图案",definitionVersion:"v1.0.0",parameterSchema:"pod-artwork-config-v1",canConfigure:true,canUse:true,canReadRuns:true,capabilities:[]};
let current:ArtworkRun;let post=vi.fn<(path:string,body:unknown,headers?:HeadersInit)=>void>();
beforeEach(()=>{localStorage.clear();post=vi.fn<(path:string,body:unknown,headers?:HeadersInit)=>void>();current={runId,requestKey:id,contextId:id,theme:"森林狐狸",requirements:"水彩风格",status:"awaiting_plan_approval",planRevision:1,planDigest:"a".repeat(64),quoteDigest:"b".repeat(64),unitVersion:"ai-micropoint-v1",points:"12000000",settledPoints:"0",candidates:[],resultDigest:"",confirmationActionId:"",generationAdmitted:false,generationAllowed:true,saveAvailable:false,saved:null,mode:"default",modeRevision:"0",template:{templateId:template,revision:"1"},block:null,pendingCommand:null,recoverableEffects:[]};
vi.stubGlobal("fetch",vi.fn(async(url,init)=>{const path=String(url);if(path.endsWith("/model-options"))return Response.json({defaultAvailable:true,options:[]});if(path.includes("execution-modes"))return Response.json({subject:{kind:"registered_agent",id:"pod.design.agent"},definition:{id:"pod.design.agent",version:"v1.0.0"},mode:"default",revision:"0",policyVersion:"agent-execution-policy-v1",canConfigure:true,updatedAt:"2026-10-14T00:00:00Z",updatedBy:""});if(path.includes("recent-runs"))return Response.json({items:[],nextCursor:""});if(init?.method==="POST"){post(path,JSON.parse(init.body),init.headers);if(path.endsWith("start")){const b=JSON.parse(init.body);current.contextId=b.contextId;current.theme=b.theme;current.requirements=b.requirements;current.template=b.template??current.template;current.requestKey=new Headers(init.headers).get("Idempotency-Key")!;current.status="awaiting_final_approval";current.confirmationActionId=new Headers(init.headers).get("Idempotency-Key")!;current.generationAdmitted=true;current.candidates=[{assetId:"artwork-asset",url:"https://cdn.example/artwork.png",width:1024,height:1024,hash:"c".repeat(64)}];current.resultDigest="d".repeat(64);current.saveAvailable=true}if(path.endsWith("save")){current.status="completed";current.saveAvailable=false;current.saved={operationId:id,batchId:id,itemId,productKey:"product",publicationId:id,sourceVersion:"1",artifactHash:"c".repeat(64)}}}return Response.json(structuredClone(current))}));});
beforeEach(()=>{
 authority.effectiveMemberId="member-a";
 authority.permissions=["workbench.agent.use","listingkit.image_agent.read","listingkit.image_agent.write"];
 const held=new Set<string>();
 const request=vi.fn(async(name:string,_options:LockOptions,action:LockGrantedCallback<unknown>)=>{
  if(held.has(name))return action(null);
  held.add(name);
  try{return await action({name} as Lock)}finally{held.delete(name)}
 });
 Object.defineProperty(navigator,"locks",{configurable:true,value:{request}});
});
afterEach(()=>{cleanup();vi.unstubAllGlobals();Reflect.deleteProperty(navigator,"locks")});

it("blocks a new artwork command when model lookup fails",async()=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith("/model-options")?Promise.resolve(Response.json({},{status:503})):base(url,init));
 mount();
 await screen.findByText(/暂时无法读取可选的生图模型/);
 expect(screen.getByRole("button",{name:"生成一张图案"})).toBeDisabled();
 expect(post).not.toHaveBeenCalled();
});

it.each([["openai","OpenAI",true],["openai","OpenAI",false],["google","Gemini",true],["zhipu","智谱",false]] as const)("shows the %s data destination and starts generation directly on the exact route",async(provider,label,owned)=>{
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
 expect(screen.getByText(new RegExp(label+".*主题和设计要求.*low"))).toBeVisible();expect(screen.queryByText(/预留|最多扣|计费|不扣点/)).toBeNull();
 expect(post).not.toHaveBeenCalled();
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"森林狐狸"}});
 fireEvent.click(screen.getByRole("button",{name:"生成一张图案"}));
 await screen.findByRole("button",{name:"确认并保存作品"});
 expect(post.mock.calls[0]?.[1]).toMatchObject({route});
 expect(post).toHaveBeenCalledTimes(1);
});

it.each([true,false])("uses only a chosen generation binding without a fee prompt, owned=%s",async owned=>{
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
 expect(screen.getByText(/百炼.*主题和设计要求/)).toBeVisible();expect(screen.queryByText(/每张.*点|企业直接.*不扣点/)).toBeNull();
 expect(post).not.toHaveBeenCalled();
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"森林狐狸"}});
 fireEvent.click(screen.getByRole("button",{name:"生成一张图案"}));
 await screen.findByRole("button",{name:"确认并保存作品"});
 expect(post.mock.calls[0]?.[1]).toMatchObject({route});
 expect(post.mock.calls[0]?.[1]).not.toHaveProperty("provider");
 expect(post).toHaveBeenCalledTimes(1);
 expect(screen.queryByText(/企业直接.*不扣点|点数上限/)).toBeNull();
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
 expect(screen.getByText(/百炼.*主题和设计要求/)).toBeVisible();expect(screen.queryByText(/企业直接.*不扣点/)).toBeNull();
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"林间小屋"}});
 const submit=screen.getByRole("button",{name:"生成一张图案"});
 await waitFor(()=>expect(submit).toBeEnabled());
 if(manual){
  fireEvent.change(selector,{target:{value:first.BindingID+"/"+first.RevisionID}});
  expect(screen.getByText(/百炼.*主题和设计要求/)).toBeVisible();expect(screen.queryByText(/每张.*点/)).toBeNull();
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
function mount(podAvailable=true,value=entry,staleTime=0){const client=new QueryClient({defaultOptions:{queries:{retry:false,staleTime}}});return render(<QueryClientProvider client={client}><PODArtworkFlow scope={scope} entry={value} templates={[]} nonce={0} podAvailable={podAvailable}/></QueryClientProvider>)}

const pendingKey=`resource.pending:${JSON.stringify([scope.userId,scope.organizationId,"pod-artwork-start-v1"])}`;
const pointer=`pod.artwork.last:${JSON.stringify([scope.userId,scope.organizationId])}`;
const start={kind:"start",key:id,body:{contextId:id,theme:"森林狐狸",requirements:"水彩风格",expectedModeRevision:"0"}};
const originalRoute={BindingID:"generation-11111111-1111-8111-8111-111111111111",RevisionID:"model-revision-v1"};

async function readyArtworkStart(){
 const view=mount();
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:start.body.theme}});
 const submit=screen.getByRole("button",{name:"生成一张图案"});
 await waitFor(()=>expect(submit).toBeEnabled());
 return {view,submit};
}

it.each(["busy","unsupported","rejected"])("does not submit or reserve another artwork while the scoped lock is %s",async reason=>{
 if(reason==="unsupported")Reflect.deleteProperty(navigator,"locks");
 else if(reason==="busy")vi.mocked(navigator.locks.request).mockImplementationOnce(async(_name,_options,action)=>action(null));
 else vi.mocked(navigator.locks.request).mockRejectedValueOnce(new Error("unavailable"));
 const {submit}=await readyArtworkStart();
 await act(async()=>fireEvent.click(submit));
 expect(post).not.toHaveBeenCalled();
 expect(localStorage.getItem(pendingKey)).toBeNull();
 expect(screen.getByRole("alert")).toBeVisible();
});

it.each(["森林狐狸","雪山"])("only dispatches the winner when two tabs submit before either marker is visible (%s)",async peerTheme=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation(async(url,init)=>{
  if(init?.method!=="POST")return base(url,init);
  post(String(url),JSON.parse(String(init.body)),init.headers);
  return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
 });
 let grant!:()=>void;
 vi.mocked(navigator.locks.request)
  .mockImplementationOnce(async(_name,_options,action)=>new Promise(resolve=>{grant=()=>resolve(action({} as Lock))}))
  .mockImplementationOnce(async(_name,_options,action)=>action(null));
 const first=await readyArtworkStart();
 const second=within(mount().container);
 fireEvent.change(second.getByLabelText("图案主题"),{target:{value:peerTheme}});
 const other=second.getByRole("button",{name:"生成一张图案"});
 await waitFor(()=>expect(other).toBeEnabled());
 fireEvent.click(first.submit);
 fireEvent.click(other);
 expect(post).not.toHaveBeenCalled();
 expect(localStorage.getItem(pendingKey)).toBeNull();
 await act(async()=>grant());
 expect(post).toHaveBeenCalledOnce();
 const [url,body,headers]=post.mock.calls[0];
 expect(url).toMatch(/\/pod-artwork\/start$/);
 expect(body).toMatchObject({theme:start.body.theme});
 expect(JSON.parse(localStorage.getItem(pendingKey)!)).toEqual({kind:"start",key:new Headers(headers).get("Idempotency-Key"),body});
 expect(second.getByRole("region",{name:"待核实的图案操作"})).toHaveTextContent(start.body.theme);
});

it.each(["retry","verify"])("holds the same scoped lock through the POST and excludes a peer's %s until the receipt is lost",async action=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const writes:{key:string|null;body:unknown}[]=[];
 let finish!:(result:Response)=>void;
 const response=new Promise<Response>(resolve=>{finish=resolve});
 vi.mocked(fetch).mockImplementation(async(url,init)=>{
  if(init?.method!=="POST")return base(url,init);
  writes.push({key:new Headers(init.headers).get("Idempotency-Key"),body:JSON.parse(String(init.body))});
  return response;
 });
 const {submit,view}=await readyArtworkStart();
 fireEvent.click(submit);
 await waitFor(()=>expect(writes).toHaveLength(1));
 const original=localStorage.getItem(pendingKey)!;
 expect(JSON.parse(original)).toMatchObject(writes[0]);
 const peer=mount();
 const retry=within(peer.container).getByRole("button",{name:"重试同一请求"});
 await waitFor(()=>expect(retry).toBeEnabled());
 const verify=within(peer.container).getByRole("button",{name:"核实原操作"});
 await act(async()=>fireEvent.click(action==="retry"?retry:verify));
 expect(writes).toHaveLength(1);
 expect(navigator.locks.request).toHaveBeenCalledTimes(2);
 for(const call of vi.mocked(navigator.locks.request).mock.calls){
  expect(call.slice(0,2)).toEqual([pendingKey,{ifAvailable:true}]);
 }
 expect(fetch).not.toHaveBeenCalledWith(expect.stringContaining("/by-key/"),expect.anything());
 expect(localStorage.getItem(pendingKey)).toBe(original);
 await act(async()=>finish(Response.json({code:"OUTCOME_UNKNOWN"},{status:503})));
 view.unmount();
 await waitFor(()=>expect(retry).toBeEnabled());
 fireEvent.click(retry);
 await waitFor(()=>expect(writes).toHaveLength(2));
 expect(writes[1]).toEqual(writes[0]);
 expect(localStorage.getItem(pendingKey)).toBe(original);
});

it.each(["closed","replaced","advanced","revoked"])("rechecks a delayed artwork start after the page or pending selection was %s",async reason=>{
 let grant!:()=>void;
 vi.mocked(navigator.locks.request).mockImplementationOnce(async(_name,_options,action)=>new Promise(resolve=>{
  grant=()=>resolve(action({} as Lock));
 }));
 const {submit,view}=await readyArtworkStart();
 fireEvent.click(submit);
 expect(post).not.toHaveBeenCalled();
 if(reason==="closed")view.unmount();
 if(reason==="revoked")view.rerender(<QueryClientProvider client={new QueryClient()}><PODArtworkFlow scope={scope} entry={{...entry,canUse:false}} templates={[]} nonce={0}/></QueryClientProvider>);
 if(reason==="replaced")localStorage.setItem(pendingKey,JSON.stringify({...start,body:{...start.body,theme:"另一件图案"}}));
 if(reason==="advanced")localStorage.setItem(pointer,runId);
 const before=localStorage.getItem(pendingKey);
 await act(async()=>grant());
 expect(post).not.toHaveBeenCalled();
 expect(localStorage.getItem(pendingKey)).toBe(before);
 expect(localStorage.getItem(pointer)).toBe(reason==="advanced"?runId:null);
});

it.each(["enterprise","manual","removed","unbound"])("keeps the original %s route after an enterprise default change",async scenario=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const next={BindingID:"generation-22222222-2222-8222-8222-222222222222",RevisionID:"version-b"};
 const option={ability:"generation",provider:"bailian",quality:"auto",resolution:"1024x1024",channelName:"百炼北京",unitVersion:"ai-micropoint-v1",points:"10000000"};
 const existing={...option,model:"original-image",route:originalRoute,unitVersion:"provider-image-count-v1",points:"0"};
 const replacement={...option,model:"other-image",route:next};
 let reopened=false;
 const writes:{key:string|null;body:unknown}[]=[];
 vi.mocked(fetch).mockImplementation(async(url,init)=>{
  if(String(url).endsWith("/model-options")){
   if(!reopened&&scenario==="unbound")return Response.json({defaultAvailable:true,options:[]});
   return Response.json({defaultAvailable:false,selectionSource:"enterprise",
    selected:reopened||scenario==="manual"?next:originalRoute,
    options:reopened&&scenario==="removed"?[replacement]:[replacement,existing]});
  }
  if(init?.method==="POST"){
   writes.push({key:new Headers(init.headers).get("Idempotency-Key"),body:JSON.parse(String(init.body))});
   return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
  }
  return base(url,init);
 });
 mount();
 fireEvent.change(screen.getByLabelText("图案主题"),{target:{value:"蓝色狐狸"}});
 const submit=screen.getByRole("button",{name:"生成一张图案"});
 await waitFor(()=>expect(submit).toBeEnabled());
 if(scenario==="manual")fireEvent.change(screen.getByLabelText("生图模型"),{target:{value:originalRoute.BindingID+"/"+originalRoute.RevisionID}});
 if(scenario==="unbound"){expect(screen.getByText(/图案主题和设计要求将发送给企业默认生图模型/)).toBeVisible();expect(screen.queryByText(/每张预留|计费说明|点数上限/)).toBeNull();}
 fireEvent.click(submit);
 await waitFor(()=>expect(writes).toHaveLength(1));
 expect(writes[0].key).toBeTruthy();
 if(scenario==="unbound")expect(writes[0].body).not.toHaveProperty("route");
 else expect(writes[0].body).toMatchObject({route:originalRoute});
 cleanup();
 reopened=true;
 mount();
 const details=await screen.findByRole("region",{name:"待核实的图案操作"});
 const retry=screen.getByRole("button",{name:"重试同一请求"});
 expect(screen.getByRole("button",{name:"核实原操作"})).toBeEnabled();
 if(scenario==="removed"||scenario==="unbound"){
  await screen.findByText(/不会改用当前企业默认模型/);
  expect(retry).toBeDisabled();
  fireEvent.click(retry);
  expect(writes).toHaveLength(1);
 }else{
  await waitFor(()=>expect(retry).toBeEnabled());
  expect(details).toHaveTextContent("original-image");
  expect(details).toHaveTextContent(/阿里云百炼.*发送主题和设计要求/);expect(details).not.toHaveTextContent("企业直接向服务商付费");
  fireEvent.click(retry);
  await waitFor(()=>expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual(writes[0]);
 }
 expect(details).not.toHaveTextContent("other-image");
});

it.each(["original","changed route","read only","permission","mode revision","disabled"])("restores the original model and checks authority for %s",async scenario=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 const original={...start,body:{...start.body,template:{templateId:template,revision:"7"},route:originalRoute}};
 localStorage.setItem(pendingKey,JSON.stringify(original));
 localStorage.setItem(pointer,itemId);
 vi.mocked(fetch).mockImplementation(async(url,init)=>{
  const route=scenario==="changed route"?{...originalRoute,RevisionID:"model-revision-v2"}:originalRoute;
  if(String(url).endsWith("/model-options"))return Response.json({defaultAvailable:true,options:[{
   model:scenario==="changed route"?"other-image":"original-image",ability:"generation",channelName:"企业账号",provider:"openai",route,
   quality:"low",resolution:"1024x1024",unitVersion:"provider-image-count-v1",points:"0",
  }]});
  const response=await base(url,init);
  if(String(url).includes("execution-modes"))return Response.json({...await response.json(),mode:scenario==="read only"?"read_only":"default",revision:scenario==="mode revision"?"1":"0"});
  return response;
 });
 mount(true,{...entry,canUse:scenario!=="permission",agent:{...entry.agent,activation:scenario==="disabled"?"DISABLED":"ENABLED"}});
 const retry=await screen.findByRole("button",{name:"重试同一请求"});
 await screen.findByText("暂无当前企业及本人的图案运行。");
 expect(fetch).not.toHaveBeenCalledWith(expect.stringContaining("/runs/"+itemId),expect.anything());
 const details=screen.getByRole("region",{name:"待核实的图案操作"});
 expect(details).toHaveTextContent(template);
 expect(details).toHaveTextContent("v7");
 expect(details).toHaveTextContent(originalRoute.RevisionID);
 expect(details).not.toHaveTextContent("other-image");
 expect(screen.getByRole("button",{name:"核实原操作"})).toBeEnabled();
 if(scenario==="original"){
  await waitFor(()=>expect(retry).toBeEnabled());
  expect(details).toHaveTextContent("original-image");
  expect(details).toHaveTextContent(/OpenAI.*主题和设计要求/);expect(details).not.toHaveTextContent(/当前计费说明|不扣点/);
  fireEvent.click(retry);
  await waitFor(()=>expect(post).toHaveBeenCalledTimes(1));
  expect(post.mock.calls[0][1]).toEqual(original.body);
  expect(new Headers(post.mock.calls[0][2]).get("Idempotency-Key")).toBe(id);
 }else{
  expect(retry).toBeDisabled();
  fireEvent.click(retry);
  expect(post).not.toHaveBeenCalled();
  expect(localStorage.getItem(pendingKey)).toBe(JSON.stringify(original));
 }
});

it.each(["cleared","replaced"])("does not recreate a pending command %s by another tab",async scenario=>{
 localStorage.setItem(pendingKey,JSON.stringify(start));
 mount();
 const retry=await screen.findByRole("button",{name:"重试同一请求"});
 await waitFor(()=>expect(retry).toBeEnabled());
 const next=scenario==="cleared"?null:JSON.stringify({...start,key:itemId});
 if(next)localStorage.setItem(pendingKey,next);else localStorage.removeItem(pendingKey);
 fireEvent.click(retry);
 expect(post).not.toHaveBeenCalled();
 expect(localStorage.getItem(pendingKey)).toBe(next);
});

it("ignores a late by-key response after another tab replaced the original request",async()=>{
 const base=vi.mocked(fetch).getMockImplementation()!;
 let respond!:(response:Response)=>void;
 const delayed=new Promise<Response>(resolve=>{respond=resolve});
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).includes("/by-key/")?delayed:base(url,init));
 localStorage.setItem(pendingKey,JSON.stringify(start));
 mount();
 fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 const next=JSON.stringify({...start,key:itemId,body:{...start.body,theme:"新图案"}});
 localStorage.setItem(pendingKey,next);
 localStorage.setItem(pointer,template);
 await act(async()=>respond(Response.json({...current,status:"failed",confirmationActionId:id,generationAdmitted:true})));
 await screen.findByText("新图案");
 expect(localStorage.getItem(pendingKey)).toBe(next);
 expect(localStorage.getItem(pointer)).toBe(template);
 expect(post).not.toHaveBeenCalled();
});

it("reads the original admitted result after permission loss without submitting again",async()=>{
 localStorage.setItem(pendingKey,JSON.stringify(start));
 Object.assign(current,{status:"awaiting_final_approval",confirmationActionId:id,generationAdmitted:true,generationAllowed:false,
  candidates:[{assetId:"artwork-asset",url:"https://cdn.example/artwork.png",width:1024,height:1024,hash:"c".repeat(64)}]});
 mount(true,{...entry,canUse:false});
 fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 await screen.findByRole("img",{name:"森林狐狸"});
 expect(localStorage.getItem(pendingKey)).toBeNull();
 expect(localStorage.getItem(pointer)).toBe(runId);
 expect(screen.queryByRole("button",{name:"确认并保存作品"})).toBeNull();
 expect(post).not.toHaveBeenCalled();
});

it("preserves the original start when a by-key result disagrees on the exact template version",async()=>{
 const original={...start,body:{...start.body,template:{templateId:template,revision:"2"}}};
 localStorage.setItem(pendingKey,JSON.stringify(original));
 Object.assign(current,{status:"failed",confirmationActionId:id,generationAdmitted:true});
 mount();
 fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 await screen.findByText(/读取的图案或计划与原操作不一致/);
 expect(screen.getByRole("button",{name:"重试同一请求"})).toBeDisabled();
 expect(localStorage.getItem(pendingKey)).toBe(JSON.stringify(original));
 expect(localStorage.getItem(pointer)).toBeNull();
 expect(post).not.toHaveBeenCalled();
});

it.each(["resume","save","recover","cancel"])("never targets another run or a changed %s command",async kind=>{
 const body={planRevision:1,...kind==="save"?{resultDigest:"c".repeat(64)}:kind==="recover"?{slotId:"artwork",attempt:1}:{}};
 const original={kind,key:id,runId,body};
 localStorage.setItem(pendingKey,JSON.stringify(original));
 localStorage.setItem(pointer,itemId);
 current.status="blocked";
 if(kind==="resume")current.pendingCommand={ActionID:template,Kind:"approve_results",Phase:"publication_started",PlanRevision:1};
 if(kind==="save"){
  current.status="awaiting_final_approval";current.saveAvailable=true;current.resultDigest="d".repeat(64);
  current.candidates=[{assetId:"artwork-asset",url:"https://cdn.example/artwork.png",width:1024,height:1024,hash:"c".repeat(64)}];
 }
 if(kind==="recover")current.recoverableEffects=[{SlotID:"artwork",Attempt:2,Code:"unknown"}];
 if(kind==="cancel")current.planRevision=2;
 mount();
 await screen.findByRole("heading",{name:"森林狐狸"});
 expect(fetch).toHaveBeenCalledWith(expect.stringContaining("/runs/"+runId),expect.anything());
 expect(fetch).not.toHaveBeenCalledWith(expect.stringContaining("/runs/"+itemId),expect.anything());
 const details=screen.getByRole("region",{name:"待核实的图案操作"});
 expect(details).toHaveTextContent(runId);
 expect(details).toHaveTextContent({resume:"继续保存",save:"保存作品",recover:"恢复",cancel:"取消"}[kind]!);
 const retry=screen.getByRole("button",{name:"重试同一请求"});
 expect(retry).toBeDisabled();
 fireEvent.click(retry);
 fireEvent.click(screen.getByRole("button",{name:"核实原操作"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"核实原操作"})).toBeEnabled());
 expect(localStorage.getItem(pendingKey)).toBe(JSON.stringify(original));
 expect(post).not.toHaveBeenCalled();
});

function artworkPage(value=entry){
 // AgentPage remounts the detail on an authority change. The actual QueryProvider survives.
 return <QueryProvider><PODArtworkFlow key={JSON.stringify(authority)} scope={scope} entry={value} templates={[]} nonce={0}/></QueryProvider>;
}

function retainedCandidate(){
 localStorage.setItem(pointer,runId);
 Object.assign(current,{status:"awaiting_final_approval",generationAdmitted:true,saveAvailable:true,resultDigest:"d".repeat(64),
  candidates:[{assetId:"artwork-asset",url:"https://cdn.example/artwork.png",width:1024,height:1024,hash:"c".repeat(64)}]});
}

it.each(["read","member"])("withdraws artwork, stops reads and retains the pointer on loss of %s",async lost=>{
 retainedCandidate();
 const view=render(artworkPage());
 await screen.findByRole("img",{name:current.theme});
 if(lost==="read")authority.permissions=[];
 else authority.effectiveMemberId="";
 vi.mocked(fetch).mockClear();
 view.rerender(artworkPage({...entry,canUse:false,canReadRuns:false}));
 expect(screen.queryByRole("img")).toBeNull();
 expect(screen.queryByText(current.theme)).toBeNull();
 expect(screen.queryByText(current.requirements)).toBeNull();
 expect(screen.queryByText(new RegExp(runId))).toBeNull();
 expect(localStorage.getItem(pointer)).toBe(runId);
 expect(fetch).not.toHaveBeenCalled();
});

it("requires fresh artwork after a member change, even when both members can read",async()=>{
 retainedCandidate();
 const view=render(artworkPage());
 await screen.findByRole("img",{name:current.theme});
 const delayed=Promise.withResolvers<Response>(),base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith(runId)?delayed.promise:base(url,init));
 authority.effectiveMemberId="member-b";
 view.rerender(artworkPage());
 expect(screen.queryByRole("img")).toBeNull();
 expect(screen.queryByText(current.requirements)).toBeNull();
 expect(screen.queryByRole("button",{name:"确认并保存作品"})).toBeNull();
 await act(async()=>delayed.resolve(Response.json({code:"FORBIDDEN"},{status:403})));
 await screen.findByText(/没有.*权限/);
 expect(screen.queryByText(current.theme)).toBeNull();
 expect(screen.queryByRole("img")).toBeNull();
 expect(localStorage.getItem(pointer)).toBe(runId);
 expect(post).not.toHaveBeenCalled();
});

it("rechecks the pointer for a read-only member without requiring access to the history list",async()=>{
 retainedCandidate();
 const view=render(artworkPage());
 await screen.findByRole("img",{name:current.theme});
 authority.permissions=["listingkit.image_agent.read"];
 current.requirements="新核实的设计要求";
 view.rerender(artworkPage({...entry,canReadRuns:false,canUse:false}));
 await screen.findByText(current.requirements);
 expect(screen.getByRole("img",{name:current.theme})).toBeVisible();
 expect(screen.queryByText("图案运行历史")).toBeNull();
 expect(screen.getByRole("button",{name:"确认并保存作品"})).toBeDisabled();
 expect(screen.getByRole("button",{name:"取消原运行"})).toBeDisabled();
 expect(post).not.toHaveBeenCalled();
});

it("keeps a pending request private and aborts its read on revocation without losing the original key",async()=>{
 const raw=JSON.stringify(start);
 localStorage.setItem(pendingKey,raw);
 const delayed=Promise.withResolvers<Response>(),base=vi.mocked(fetch).getMockImplementation()!;
 let signal:AbortSignal|null|undefined;
 vi.mocked(fetch).mockImplementation((url,init)=>{
  if(!String(url).includes("/by-key/"))return base(url,init);
  signal=init?.signal;
  return delayed.promise;
 });
 const view=render(artworkPage());
 fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 await waitFor(()=>expect(signal?.aborted).toBe(false));
 authority.permissions=[];
 view.rerender(artworkPage({...entry,canUse:false,canReadRuns:false}));
 expect(signal?.aborted).toBe(true);
 await act(async()=>delayed.resolve(Response.json(current)));
 expect(screen.queryByText(start.body.requirements)).toBeNull();
 expect(screen.queryByRole("button",{name:"核实原操作"})).toBeNull();
 expect(screen.queryByRole("button",{name:"重试同一请求"})).toBeNull();
 expect(localStorage.getItem(pendingKey)).toBe(raw);
 expect(localStorage.getItem(pointer)).toBeNull();
 expect(post).not.toHaveBeenCalled();
});

it.each([
 ["/by-key/",403,"FORBIDDEN"],["/by-key/",409,"IDENTITY_CONTEXT_CHANGED"],
 ["/model-options",403,"FORBIDDEN"],["/model-options",409,"ORGANIZATION_CONTEXT_CHANGED"],
 ["execution-modes",409,"IDENTITY_CONTEXT_CHANGED"],["recent-runs",409,"ORGANIZATION_CONTEXT_CHANGED"],
 ["/start",409,"ORGANIZATION_CONTEXT_CHANGED"],
] as const)("withdraws pending input after %s returns %i %s",async (path,status,code)=>{
 const raw=JSON.stringify(start);
 localStorage.setItem(pendingKey,raw);
 const base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).includes(path)?Promise.resolve(Response.json({code},{status})):base(url,init));
 render(artworkPage());
 if(path==="/by-key/")fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 if(path==="/start"){
  const retry=await screen.findByRole("button",{name:"重试同一请求"});
  await waitFor(()=>expect(retry).toBeEnabled());
  fireEvent.click(retry);
 }
 await screen.findByText(/没有.*权限/);
 expect(screen.queryByText(start.body.requirements)).toBeNull();
 expect(screen.queryByRole("button",{name:"重试同一请求"})).toBeNull();
 expect(localStorage.getItem(pendingKey)).toBe(raw);
 expect(vi.mocked(fetch).mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(path==="/start"?1:0);
 expect(post).not.toHaveBeenCalled();
});

it("stops polling the original run when another tab switches organizations",async()=>{
 localStorage.setItem(pointer,runId);
 current.status="executing";
 let reads=0;
 const base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).endsWith(runId)&&++reads>1?
  Promise.resolve(Response.json({code:"ORGANIZATION_CONTEXT_CHANGED"},{status:409})):base(url,init));
 vi.useFakeTimers({toFake:["setInterval","clearInterval"]});
 try{
  const view=render(artworkPage());
  await screen.findByText(current.requirements);
  await act(async()=>{await vi.advanceTimersByTimeAsync(3001)});
  await screen.findByText(/没有.*权限/);
  expect(screen.queryByText(current.requirements)).toBeNull();
  await act(async()=>{await vi.advanceTimersByTimeAsync(9000)});
  expect(reads).toBe(2);
  expect(localStorage.getItem(pointer)).toBe(runId);
  expect(post).not.toHaveBeenCalled();
  view.unmount();
 }finally{vi.useRealTimers()}
});

it("keeps the owner-authorized artwork when only history access is forbidden",async()=>{
 retainedCandidate();
 const base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).includes("recent-runs")?
  Promise.resolve(Response.json({code:"FORBIDDEN"},{status:403})):base(url,init));
 mount();
 await screen.findByText("当前身份没有操作权限。");
 expect(await screen.findByRole("img",{name:current.theme})).toBeVisible();
 expect(screen.getByText(current.requirements)).toBeVisible();
});

it("preserves a business conflict for verification without treating it as a change of identity",async()=>{
 localStorage.setItem(pendingKey,JSON.stringify(start));
 const base=vi.mocked(fetch).getMockImplementation()!;
 vi.mocked(fetch).mockImplementation((url,init)=>String(url).includes("/by-key/")?
  Promise.resolve(Response.json({code:"IDEMPOTENCY_CONFLICT"},{status:409})):base(url,init));
 mount();
 fireEvent.click(await screen.findByRole("button",{name:"核实原操作"}));
 await screen.findByRole("alert");
 expect(screen.getByText(start.body.requirements)).toBeVisible();
 expect(screen.getByRole("button",{name:"核实原操作"})).toBeEnabled();
 expect(screen.getByRole("button",{name:"重试同一请求"})).toBeDisabled();
 expect(localStorage.getItem(pendingKey)).toBe(JSON.stringify(start));
 expect(post).not.toHaveBeenCalled();
});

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
