import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {act,cleanup,render,screen,waitFor,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {ManagedModelChannels} from "./managed-model-channels";
import {ProviderSelectionAvailability} from "./enterprise-text-models";
import {ModelRoutePricingPage} from "./model-route-pricing";
import {managedChannels} from "@/lib/contracts/managed-model-channels";

let contextError:{status:number}|null=null;
const retryContext=vi.fn();
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({
 permissions:["workbench.agent.configure","workbench.ai.credentials.manage","workbench.ai.channels.manage","workbench.ai.connection.test"],
 roles:[],user:{id:scope.userId},effectiveOrganization:{id:organizationId,name:"企业甲"},effectiveMemberId:memberId,
 registerOrganizationSwitchGuard:()=>()=>{},isLoading:false,isSwitching:false,error:contextError,retry:retryContext,blockingError:null,selectionRequired:false,
})}));

const scope={organizationId:"org-a",userId:"operator"},memberId="member";
const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",organizationId=scope.organizationId;
const registration={organizationId,connectionId,template:"openai-mini-v1",name:"OpenAI 官方",revision:"1"};
const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",
 revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://api.openai.com/v1",registration};
const model="gpt-4.1-2025-04-14",entry={model,version:"version-1",credentialRevision:"1",ready:false};
const provider={currency:"USD",maxCostMicros:10000,revision:entry.version,canRegister:true,models:[entry]};
const list={organizationId,channels:[connection],bindings:[],bindingTemplates:[],
 canSave:true,canRename:true,canAttach:true,modelQueryTargets:null,textProviders:{[connectionId]:provider}};
const clients:QueryClient[]=[];
beforeEach(()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true;}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false;}});
 Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async(name:string,options:unknown,run:(lock:object)=>Promise<void>)=>run({name})}});
});
afterEach(()=>{
 contextError=null;retryContext.mockReset();cleanup();clients.splice(0).forEach(client=>client.clear());localStorage.clear();sessionStorage.clear();
 Reflect.deleteProperty(navigator,"locks");vi.unstubAllGlobals();
});
it("keeps the draft version on rotation and uses current proof only on an enabled managed account",()=>{
 expect(managedChannels.safeParse(list).success).toBe(true);
 const rotated={...list,channels:[{...connection,revision:"2"}],textProviders:{[connectionId]:{...provider,models:[{...entry,ready:true}]}}};
 expect(managedChannels.safeParse(rotated).success).toBe(true);
 for(const invalid of [{...list,channels:[]},{...list,channels:[{...connection,registration:{...registration,template:"openai-compatible-mini-v1"}}]},
  ...[{...entry,credentialRevision:"2"},{...entry,model:"a b"}].map(item=>({...list,textProviders:{[connectionId]:{...provider,models:[item]}}})),
  {...rotated,channels:[{...connection,revision:"2",enabled:false}]}
 ])expect(managedChannels.safeParse(invalid).success).toBe(false);
});

it("refreshes an owned text rate and unopened image abilities serially without charging or changing selection",async()=>{
 const client=new QueryClient();clients.push(client);
 const unopened={...entry,model:"other/image",version:"v2",abilities:["generation","editing"]};
 const items=[{model,modelVersion:entry.version,abilities:["text"]},{model:unopened.model,modelVersion:"v2",abilities:unopened.abilities}];
 const refreshed:string[]=[],saved=vi.fn(),selected=vi.fn();
 const account={...provider,revision:"v2",models:[{...entry,ready:true,abilities:["text"]},unopened]};
 const visible=vi.spyOn(document,"visibilityState","get").mockReturnValue("hidden");
 const read=vi.fn(async(url:string,init?:RequestInit)=>{
  const params=new URL(url,"http://localhost").searchParams;
  const ability=params.get("recover");
  if(url.endsWith("/managed-channels")){
   const pendingAbilityPrices=items.map(item=>({...item,abilities:item.abilities.filter(a=>!refreshed.includes(a))})).filter(item=>item.abilities.length);
   return Response.json({...list,textProviders:{[connectionId]:{...account,pendingAbilityPrices}}});
  }
  const target={organizationId,actorId:scope.userId,memberId,connectionId,model:params.get("model"),credentialRevision:"1"};
  if(ability){
   expect(new Headers(init?.headers).get("X-Expected-Member-ID")).toBe(memberId);
   expect(params.get("credentialRevision")).toBe("1");
   expect(target.model).toBe(ability==="text"?model:unopened.model);
   expect(params.get("modelVersion")).toBe(ability==="text"?entry.version:unopened.version);
   refreshed.push(ability);
   return Response.json({...target,ability,modelVersion:params.get("modelVersion"),status:"current"});
  }
  if(target.model!==model)throw Error("Unexpected detail");
  return Response.json({...target,modelVersion:entry.version,revision:"NONE",text:true,abilities:[],...refreshed.includes("text")?
   {textRate:{currency:"USD",inputText:1500000,outputText:6000000,cachedInputText:750000}}:{textPricePending:true}});
 });
 vi.stubGlobal("fetch",read);
 try{
  const renderPanel=(allowed:boolean)=><QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId}
   testMemberId={allowed?memberId:undefined} providerWorkspace activeChannelId={connectionId}
   blocked={false} onSaved={saved} onCredentials={vi.fn()} onSelect={selected}/></QueryClientProvider>;
  const page=render(renderPanel(true));
  expect(await screen.findByText(/文字参考价待更新/)).toBeVisible();
  expect(screen.getByRole("button",{name:"测试模型"})).toBeDisabled();
  vi.useFakeTimers();
  await act(async()=>{await vi.advanceTimersByTimeAsync(500)});
  page.rerender(renderPanel(false));
  visible.mockReturnValue("visible");
  await act(async()=>{document.dispatchEvent(new Event("visibilitychange"));await vi.advanceTimersByTimeAsync(500)});
  expect(refreshed).toEqual([]);
  vi.useRealTimers();
  page.rerender(renderPanel(true));
  expect(await screen.findByText(/USD.*输入 1\.5.*输出 6.*缓存输入 0\.75/)).toBeVisible();
  await waitFor(()=>expect(refreshed).toEqual(["text","generation","editing"]),{timeout:3000});
  const queryKey=["model-services",scope,"managed-channels"];
  await waitFor(()=>expect(client.getQueryData(queryKey)).toMatchObject({textProviders:{[connectionId]:{pendingAbilityPrices:[]}}}));
  // A later expiry is a fresh recovery, even when no credential or model version changed.
  refreshed.shift();
  await act(async()=>{await client.invalidateQueries({queryKey,exact:true})});
  await waitFor(()=>expect(refreshed).toEqual(["generation","editing","text"]));
  expect(read.mock.calls.every(([url,init])=>init?.method!=="POST"&&!url.includes("/text-test"))).toBe(true);
  expect(read.mock.calls.some(([url])=>url.includes("other%2Fimage")&&!url.includes("recover="))).toBe(false);
  expect(saved).not.toHaveBeenCalled();expect(selected).not.toHaveBeenCalled();
 }finally{vi.useRealTimers();visible.mockRestore()}
});

it.each(["text","vision"])("rereads the open account's own %s detail after another account refreshed their shared public rate",async ability=>{
 const client=new QueryClient();clients.push(client);
 const first=connectionId.replace("92ff","12ff"),other={...connection,connectionId:first,
  registration:{...registration,connectionId:first,name:"OpenAI 另一账号"}};
 const lookups:string[]=[],details:string[]=[];
 function account(version:string){
  return {...provider,revision:version,models:[{...entry,version,ready:true,abilities:ability==="text"?["text"]:["text",ability]}],
   pendingAbilityPrices:lookups.length?undefined:[{model,modelVersion:version,abilities:[ability]}]};
 }
 const read=vi.fn(async(url:string,init?:RequestInit)=>{
  if(url.endsWith("/managed-channels"))return Response.json({...list,channels:[other,connection],
   textProviders:{[first]:account("first-version"),[connectionId]:account(entry.version)}});
  const params=new URL(url,"http://localhost").searchParams;
  const id=url.includes(first)?first:connectionId;
  const target={organizationId,actorId:scope.userId,memberId,model,connectionId:id,credentialRevision:"1",modelVersion:id===first?"first-version":entry.version};
  expect(new Headers(init?.headers).get("X-Expected-Member-ID")).toBe(memberId);
  if(params.has("recover")){
   lookups.push(id);
   expect(params.get("modelVersion")).toBe(target.modelVersion);
   return Response.json({...target,ability,status:"current"});
  }
  details.push(id);
  const rate={currency:"USD",inputText:1500000,outputText:6000000};
  return Response.json({...target,text:true,revision:"NONE",abilities:[],...ability==="text"?
   lookups.length?{textRate:rate}:{textPricePending:true}:
   {abilities:[{ability,organizations:[],...lookups.length?{verified:true,...rate}:{pricePending:true,verified:false,reason:"price-missing"}}]}});
 });
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
  providerWorkspace activeChannelId={connectionId} blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 await screen.findByText(/联网后会自动核对参考价/);
 await screen.findByText(/输入 (?:US\$)?1\.5.*输出 (?:US\$)?6/);
 expect(lookups).toEqual([first]);
 expect(details).toEqual([connectionId,connectionId]);
 expect(read.mock.calls.every(([url,init])=>init?.method!=="POST"&&!url.includes("/text-test"))).toBe(true);
});

it("keeps a reused Chat reply verified while retrying only the current owned text rate",async()=>{
 const client=new QueryClient();clients.push(client);
 const online=vi.spyOn(navigator,"onLine","get").mockReturnValue(false);
 const account={...provider,commerceActionTestEnabled:true,models:[{...entry,ready:true,textReplyReused:true,
  commerceActionVerified:true,commerceActionCurrent:true,commerceCapacityVerified:true,abilities:["text","vision"]}]};
 const target={organizationId,actorId:scope.userId,memberId,connectionId,model,modelVersion:entry.version,credentialRevision:"1"};
 const vision={ability:"vision",currency:"USD",inputText:100000,outputText:500000,verified:true,organizations:[]};
 const lookup=vi.fn().mockRejectedValueOnce(new TypeError("offline")).mockResolvedValue(
  Response.json({...target,ability:"text",status:"current"}));
 const saved=vi.fn();
 const read=vi.fn<(url:string,init?:RequestInit)=>Promise<Response>>(async url=>{
  const current=lookup.mock.calls.length===2;
  if(url.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...account,
   pendingAbilityPrices:current?[]:[{model,modelVersion:entry.version,abilities:["text"]}]}}});
  if(url.includes("recover=text"))return lookup();
  return Response.json({...target,text:true,revision:"NONE",abilities:[vision],...current?
   {textRate:{currency:"USD",inputText:2000000,outputText:8000000,cachedInputText:500000}}:{textPricePending:true}});
 });
 vi.stubGlobal("fetch",read);
 try{
  render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId}
   testMemberId={memberId} providerWorkspace activeChannelId={connectionId} blocked={false}
   onSaved={saved} onCredentials={vi.fn()}/></QueryClientProvider>);
  const text=within(await screen.findByRole("region",{name:"文本生成"}));
  expect(text.getByText(/已通过实际聊天验证文字回复/)).toBeVisible();
  expect(text.getByText("已验证")).toBeVisible();
  expect(text.getByText(/文字参考价待更新/)).toBeVisible();
  expect(screen.getByRole("button",{name:"测试模型"})).toBeDisabled();
  expect(lookup).not.toHaveBeenCalled();
  online.mockReturnValue(true);
  vi.useFakeTimers();
  await act(async()=>{window.dispatchEvent(new Event("online"));await vi.advanceTimersByTimeAsync(500)});
  expect(lookup).toHaveBeenCalledTimes(1);
  expect(text.getByText("已验证")).toBeVisible();
  expect(text.queryByText(/US[$]0[.]1/)).toBeNull();
  expect(screen.getByText(/联网后会自动核对参考价.*无需重复测试/)).toBeVisible();
  await act(async()=>{await vi.advanceTimersByTimeAsync(16000)});
  vi.useRealTimers();
  expect(await text.findByText(/文字参考价.*USD.*输入 2.*输出 8.*缓存输入 0[.]5/)).toBeVisible();
  expect(text.getByText("已验证")).toBeVisible();
  expect(screen.getByRole("button",{name:"测试模型"})).toBeDisabled();
  expect(lookup).toHaveBeenCalledTimes(2);
  expect(read.mock.calls.every(([url,init])=>(init?.method??"GET")==="GET"&&
   (url.endsWith("/managed-channels")||url.includes("/abilities?")))).toBe(true);
  expect(saved).not.toHaveBeenCalled();
 }finally{vi.useRealTimers();online.mockRestore()}
});

it("waits for a user test to finish before recovering the other owned ability and bounds retries",async()=>{
 const client=new QueryClient();clients.push(client);
 const row={...entry,abilities:["text","vision"]};
 const pendingAbilityPrices=[{model,modelVersion:entry.version,abilities:["vision"]}];
 const online=vi.spyOn(navigator,"onLine","get").mockReturnValue(false);
 const target={organizationId,actorId:scope.userId,memberId,connectionId,model,modelVersion:entry.version,credentialRevision:"1"};
 const pending=vi.fn(),offer=vi.fn();
 const result=Promise.withResolvers<Response>();
 const read=vi.fn(async(url:string)=>{
  if(url.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...provider,models:[row],pendingAbilityPrices}}});
  if(url.includes("/text-test?")){offer(url);return result.promise}
  if(url.includes("recover=vision")){pending();return Response.json({...target,ability:"vision",status:"pending"})}
  return Response.json({...target,revision:"NONE",text:true,
   abilities:[{ability:"vision",pricePending:true,verified:false,reason:"price-missing",organizations:[]}]});
 });
 vi.stubGlobal("fetch",read);
 try{
  render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId}
   testMemberId={memberId} providerWorkspace activeChannelId={connectionId} blocked={false}
   onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
  const button=await screen.findByRole("button",{name:"测试模型"});
  await waitFor(()=>expect(button).toBeEnabled());
  expect(button).toHaveAccessibleDescription(/回复 OK/);
  expect(button).not.toHaveAccessibleDescription(/识别 1 张/);
  online.mockReturnValue(true);
  await userEvent.setup().click(button);
  await waitFor(()=>expect(offer).toHaveBeenCalledTimes(1));
  vi.useFakeTimers();
  await act(async()=>{window.dispatchEvent(new Event("online"));await vi.advanceTimersByTimeAsync(500)});
  expect(pending).not.toHaveBeenCalled();
  vi.useRealTimers();
  result.resolve(Response.json({organizationId,actorId:scope.userId,memberId,result:{connectionId,model,modelVersion:entry.version,credentialRevision:"1",status:"unavailable",reason:"price-missing"}}));
  await waitFor(()=>expect(pending).toHaveBeenCalledTimes(1));
  vi.useFakeTimers();
  for(let i=0;i<5;i++)await act(async()=>{window.dispatchEvent(new Event("online"));await vi.advanceTimersByTimeAsync(500)});
  expect(pending).toHaveBeenCalledTimes(3);
  expect(offer).toHaveBeenCalledTimes(1);
 }finally{vi.useRealTimers();online.mockRestore()}
});

it("accepts the shared per-model abilities only once each, separately from readiness",()=>{
 const parse=(abilities:string[])=>managedChannels.safeParse({...list,textProviders:{[connectionId]:{
  ...provider,models:[{...entry,abilities}],
 }}}).success;
 expect(parse(["text","vision","generation","editing"])).toBe(true);
 expect(parse([])).toBe(true);
 expect(parse(["generation","generation"])).toBe(false);
 expect(parse(["search"])).toBe(false);
});

it.each([[true,true],[false,true],[true,false],[false,false]])("lists owned capabilities without a test target when unavailable (disabled %s, directory %s)",async(disabled,directory)=>{
 const client=new QueryClient();clients.push(client);
 const user=userEvent.setup();
 const inventory=[{model:"new-image",abilities:["generation","editing"]},{model:"unclassified",abilities:[]}];
 const unavailable={...list,channels:[{...connection,enabled:!disabled}],textProviders:undefined,modelInventory:{[connectionId]:inventory}};
 expect(managedChannels.safeParse(unavailable).success).toBe(true);
 for(const invalid of [{...list,modelInventory:unavailable.modelInventory},{...unavailable,channels:[]},
  {...unavailable,modelInventory:{[connectionId]:[{...inventory[0],ready:true}]}},
  {...unavailable,modelInventory:{[connectionId]:[inventory[0],inventory[0]]}}]){
  expect(managedChannels.safeParse(invalid).success).toBe(false);
 }
 const read=vi.fn(async()=>Response.json(unavailable));vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
  directoryOrganization={directory?"企业甲":undefined} providerWorkspace={!directory} activeChannelId={directory?undefined:connectionId}
  blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"图片编辑"}));
 if(directory)await user.click(screen.getByRole("button",{name:/OpenAI 官方/}));
 expect(screen.getByRole("article",{name:"new-image"})).toHaveTextContent("图片生成 · 图片编辑");
 expect(screen.queryByRole("article",{name:"unclassified"})).toBeNull();
 await user.click(screen.getByRole("button",{name:"类型待确认"}));
 expect(screen.getByRole("article",{name:"unclassified"})).toBeVisible();
 expect(screen.queryByRole("article",{name:"new-image"})).toBeNull();
 expect(screen.queryByRole("button",{name:/^测试模型|^测试图片|^去选用模型/})).toBeNull();
 expect(read).toHaveBeenCalledTimes(1);
});

it.each([false,true])("keeps independently allowed fixed Mini controls only in channel settings (bound %s)",async bound=>{
 const client=new QueryClient();clients.push(client);
 const user=userEvent.setup(),bindingId="um-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const bindings=bound?[{organizationId,connectionId,template:registration.template,bindingId,enabled:true}]:[];
 const read=vi.fn(async()=>Response.json({...list,textProviders:undefined,bindings,bindingTemplates:[registration.template],
  modelInventory:{[connectionId]:[{model:"new-image",abilities:["generation"]}]}}));
 vi.stubGlobal("fetch",read);
 const channel=(workspace:boolean)=><QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
  providerWorkspace={workspace} activeChannelId={connectionId} onSelect={vi.fn()} blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}
  providerRoute={workspace?undefined:{location:{step:"detail",connectionId},go:vi.fn()}}/></QueryClientProvider>;
 const view=render(channel(true));
 expect(await screen.findByRole("article",{name:"new-image"})).toBeVisible();
 expect(screen.queryByText(/固定 Mini 单独关联/)).toBeNull();
 expect(screen.getByRole("link",{name:"管理渠道与密钥"}).getAttribute("href")).toContain(connectionId);
 view.rerender(channel(false));
 await user.click(await screen.findByText(/固定 Mini 单独关联/));
 expect(screen.getByRole("button",{name:bound?"去选用模型":"关联文本模型"})).toBeEnabled();
 expect(screen.queryByRole("button",{name:/^测试/})).toBeNull();
 expect(read).toHaveBeenCalledTimes(1);
});

it.each([false,true])("merges enabled fixed text evidence with the same unverified registration (vision %s)",async vision=>{
 const client=new QueryClient();clients.push(client);
 const user=userEvent.setup(),mini="gpt-5.4-mini-2026-03-17";
 const models=[{...entry,model:mini,abilities:vision?["vision"]:undefined}];
 const bindings=[{organizationId,connectionId,template:registration.template,bindingId:"um-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",enabled:true}];
 const read=vi.fn(async(url:string)=>url.endsWith("/managed-channels")?
  Response.json({...list,bindings,textProviders:{[connectionId]:{...provider,models}}}):
  Response.json({organizationId,actorId:scope.userId,memberId,connectionId,model:mini,modelVersion:entry.version,
   credentialRevision:"1",revision:"NONE",text:true,abilities:[]}));
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
  directoryOrganization="企业甲" blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 expect(await screen.findByRole("button",{name:"全部模型"})).toHaveTextContent("全部模型1");
 expect(screen.getByRole("button",{name:"类型待确认"})).toHaveTextContent("类型待确认0");
 expect(screen.getByRole("button",{name:"看图理解"})).toHaveTextContent(vision?"看图理解1":"看图理解0");
 await user.click(screen.getByRole("button",{name:"文本模型"}));
 await user.click(screen.getByRole("button",{name:/OpenAI 官方/}));
 expect(await screen.findByRole("article",{name:mini})).toBeVisible();
 expect(screen.getByRole("button",{name:"文本模型"})).toHaveTextContent("文本模型1");
});

it("defers automatic price reads while confirming and submitting the owned text default",async()=>{
 const client=new QueryClient();clients.push(client);
 const online=vi.spyOn(navigator,"onLine","get").mockReturnValue(false),user=userEvent.setup();
 const option={model,category:"text",source:"enterprise",billingMode:"usage_only",channel:"openai-direct",channelName:"官方账号",
  reference:{id:"um-a",version:"owned-v1-"+connectionId+"."+entry.version},ready:true,quote:"quote-a"};
 const selection=Promise.withResolvers<Response>(),recover=vi.fn(),submit=vi.fn();
 const pendingAbilityPrices=[{model,modelVersion:entry.version,abilities:["text"]}];
 const read=vi.fn(async(url:string,init?:RequestInit)=>{
  if(url.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...provider,
   models:[{...entry,ready:true,abilities:["text"]}],pendingAbilityPrices}}});
  if(url.endsWith("/enterprise/text-choice"))return Response.json({organizationId,view:{revision:"rev",options:[option]}});
  if(url.endsWith("/enterprise/text-choice/select")){submit(init);return selection.promise}
  const target={organizationId,actorId:scope.userId,memberId,connectionId,model,modelVersion:entry.version,credentialRevision:"1"};
  if(url.includes("recover=text")){recover();return Response.json({...target,ability:"text",status:"pending"})}
  return Response.json({...target,revision:"NONE",text:true,textPricePending:true,abilities:[]});
 });
 vi.stubGlobal("fetch",read);
 const reconnect=async()=>{
  vi.useFakeTimers();
  online.mockReturnValue(true);
  await act(async()=>{window.dispatchEvent(new Event("online"));await vi.advanceTimersByTimeAsync(500)});
  vi.useRealTimers();
  expect(recover).not.toHaveBeenCalled();
 };
 try{
  render(<QueryClientProvider client={client}><ProviderSelectionAvailability value={{text:true,purposes:true}}>
   <ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId} blocked={false} providerWorkspace activeChannelId={connectionId}
    onSelect={vi.fn()} onSaved={vi.fn()} onCredentials={vi.fn()}/></ProviderSelectionAvailability></QueryClientProvider>);
  await user.click(await screen.findByRole("button",{name:"设为默认文本模型"}));
  await user.click(await screen.findByRole("radio"));
  await reconnect();
  await user.click(screen.getByRole("button",{name:"确认切换"}));
  await waitFor(()=>expect(submit).toHaveBeenCalledTimes(1));
  await user.click(screen.getByRole("button",{name:"取消"}));
  await reconnect();
  const input=submit.mock.calls[0][0] as RequestInit;
  expect(input.signal?.aborted).toBe(false);
  selection.resolve(Response.json({actorId:scope.userId,organizationId,requestKey:new Headers(input.headers).get("Idempotency-Key"),
   revision:"saved",reference:option.reference}));
  await waitFor(()=>expect(recover).toHaveBeenCalledTimes(1));
  expect(submit).toHaveBeenCalledTimes(1);
 }finally{vi.useRealTimers();online.mockRestore()}
});

it.each(["default","content","already","stale","forbidden"])("shows verified model actions in provider detail only for the current candidate (%s)",async state=>{
 const client=new QueryClient();clients.push(client);
 const option={model,category:"text",source:"enterprise",billingMode:"usage_only",channel:"openai-direct",channelName:"官方账号",
  reference:{id:"um-a",version:"owned-v1-"+connectionId+"."+entry.version},ready:true,quote:"quote-a"};
 const other={...option,reference:{id:"um-other",version:option.reference.version.replace("92ff","12ff")}};
 const read=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method==="POST")throw Error("unexpected write");
  if(url.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...provider,models:[{...entry,ready:true,abilities:["text"]}]}}});
  if(url.endsWith("/enterprise/text-choice"))return Response.json({organizationId,view:{revision:"rev",options:state==="default"?[other,option]:[other]}});
  if(url.endsWith("/options/product.content.default"))return Response.json({organizationId,view:{revision:"rev",
   rows:[{category:"text",purpose:"product.content.default",specified:state==="already",current:state==="already"?option:undefined}],
   options:state==="stale"?[other]:[option]}});
  return Response.json({organizationId,actorId:scope.userId,memberId,connectionId,model,modelVersion:entry.version,credentialRevision:"1",revision:"NONE",text:true,abilities:[]});
 });
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}><ProviderSelectionAvailability value={state==="forbidden"?undefined:{text:true,purposes:true}}>
  <ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId} blocked={false} providerWorkspace activeChannelId={connectionId}
   onSelect={vi.fn()} onSaved={vi.fn()} onCredentials={vi.fn()}/></ProviderSelectionAvailability></QueryClientProvider>);
 await screen.findByText(/文字回复测试通过/);
 if(state==="default")expect(await screen.findByRole("button",{name:"设为默认文本模型"})).toBeEnabled();
 else if(state==="forbidden"){
  expect(read.mock.calls.some(([url])=>url.includes("/enterprise/"))).toBe(false);
  expect(screen.queryByRole("link",{name:"按业务选用"})).toBeNull();
 }else{
  expect(await screen.findByText(/暂不能设为企业默认/)).toBeVisible();
  expect(screen.queryByRole("button",{name:"设为默认文本模型"})).toBeNull();
  if(state==="content"){
   const link=await screen.findByRole("link",{name:"设为商品内容默认"});
   expect(new URL(link.getAttribute("href")!,location.href).searchParams.get("ability")).toBe("content");
  }else{
   if(state==="already")expect(await screen.findByText(/已是商品内容默认/)).toBeVisible();
   expect(screen.queryByRole("link",{name:"设为商品内容默认"})).toBeNull();
  }
 }
 expect(read.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it("uses the same ability counts and list on commerce accounts, narrows search and links only verified abilities",async()=>{
 const client=new QueryClient();clients.push(client);
 const user=userEvent.setup();
 const models=[{...entry,abilities:["text"]},{...entry,model:"image-alone",version:"v2",abilities:["generation","editing"]},
  {...entry,model:"unknown",version:"v3"}];
 const read=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method==="POST")throw Error("unexpected write");
  if(url.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...provider,revision:"v3",commerceActionTestEnabled:true,models}}});
  const name=new URL(url,"https://example.invalid").searchParams.get("model");
  return Response.json({organizationId,actorId:scope.userId,memberId,connectionId,model:name,
   modelVersion:models.find(m=>m.model===name)?.version,credentialRevision:"1",revision:"NONE",text:name===model,
   abilities:name==="image-alone"?["generation","editing"].map(ability=>({ability,verified:ability==="generation",organizations:[],imageMicros:120000,currency:"CNY"})):[]});
 });
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}><ProviderSelectionAvailability value={{text:true,purposes:true}}>
  <ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
   providerWorkspace activeChannelId={connectionId} onSelect={vi.fn()} blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/>
 </ProviderSelectionAvailability></QueryClientProvider>);
 const text=await screen.findByRole("button",{name:"文本模型"});
 const picker=within(screen.getByRole("group",{name:"已添加的型号"}));
 expect(picker.getAllByRole("button")).toHaveLength(3);
 expect(screen.getAllByRole("article")).toHaveLength(1);
 await user.click(picker.getByRole("button",{name:/image-alone/}));
 expect(screen.getByRole("article",{name:"image-alone"})).toBeVisible();
 expect(screen.queryByRole("article",{name:model})).toBeNull();
 await user.click(picker.getByRole("button",{name:new RegExp(model)}));
 await user.click(text);
 expect(text).toHaveTextContent("文本模型1");
 expect(screen.queryByRole("article",{name:"image-alone"})).toBeNull();
 expect(screen.queryByRole("article",{name:"unknown"})).toBeNull();
 expect(await screen.findByText(/共用 Chat/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"全部模型"}));
 const search=screen.getByRole("searchbox",{name:"查找已添加模型"});
 await user.type(search,"IMAGE");
 expect(screen.queryByRole("article",{name:model})).toBeNull();
 expect(screen.queryByRole("button",{name:"测试经营动作协议"})).toBeNull();
 const link=await screen.findByRole("link",{name:"设置图片生成"});
 expect(new URL(link.getAttribute("href")!,location.href).searchParams.get("ability")).toBe("generation");
 expect(screen.queryByRole("link",{name:"设置图片编辑"})).toBeNull();
 await user.type(search,"-none");
 expect(screen.getByText("没有匹配的型号。")).toBeVisible();
 await user.clear(search);
 expect(screen.getByRole("article",{name:model})).toBeVisible();
 expect(read.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it.each([true,false])("filters the enterprise detail cards while keeping the complete model test plan (directory %s)",async directory=>{
 const client=new QueryClient();clients.push(client);
 const user=userEvent.setup(),next="future-mixed",unknown="future-other",version="version-3";
 const models=[{...entry,abilities:["text"]},{...entry,model:unknown,version:"version-2",abilities:[]},
  {...entry,model:next,version,abilities:["text","generation","editing"]}];
 const read=vi.fn<(url:string,init?:RequestInit)=>Promise<Response>>(async url=>{
  if(url.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...provider,revision:version,models}}});
  const name=new URL(url,"https://example.invalid").searchParams.get("model");
  return Response.json({organizationId,actorId:scope.userId,memberId,connectionId,model:name,
   modelVersion:models.find(m=>m.model===name)?.version,credentialRevision:"1",revision:"NONE",text:true,
   abilities:name===next?["generation","editing"].map(ability=>({ability,verified:false,organizations:[],imageMicros:120000,currency:"CNY"})):[]});
 });
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
  directoryOrganization={directory?"企业甲":undefined} providerWorkspace={!directory} activeChannelId={directory?undefined:connectionId}
  blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:/^图片编辑/}));
 if(directory)await user.click(screen.getByRole("button",{name:/OpenAI 官方/}));
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(button).toHaveAccessibleDescription(/回复 OK.*生成 1 张测试图.*编辑 1 张测试图/);
 expect(screen.getByRole("region",{name:"图片编辑"})).toBeVisible();
 expect(screen.queryByRole("region",{name:"图片生成"})).toBeNull();
 expect(screen.queryByRole("article",{name:model})).toBeNull();
 expect(screen.queryByRole("article",{name:unknown})).toBeNull();
 await user.click(screen.getByRole("button",{name:/^图片生成/}));
 expect(await screen.findByRole("button",{name:"测试模型"})).toHaveAccessibleDescription(/回复 OK.*生成 1 张测试图.*编辑 1 张测试图/);
 expect(screen.getByRole("region",{name:"图片生成"})).toBeVisible();
 expect(screen.queryByRole("region",{name:"图片编辑"})).toBeNull();
 await user.click(screen.getByRole("button",{name:/^类型待确认/}));
 expect(await screen.findByRole("article",{name:unknown})).toBeVisible();
 expect(await screen.findByRole("button",{name:"测试模型"})).toBeVisible();
 expect(screen.queryByRole("article",{name:next})).toBeNull();
 expect(read.mock.calls.every(([url,init])=>(init?.method??"GET")==="GET"&&(/managed-channels$/.test(url)||url.includes("/abilities?")))).toBe(true);
});

it("keeps a pending editing receipt bound to its own ability and account across category and account switches",async()=>{
 const client=new QueryClient();clients.push(client);
 const user=userEvent.setup(),other="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d2";
 const image="future-art",abilities=["generation","editing"];
 const images={...provider,models:[{...entry,model:image,abilities}]};
 const second={...connection,connectionId:other,registration:{...registration,connectionId:other,name:"第二账号"}};
 const key=crypto.randomUUID(),slot=JSON.stringify(["enterprise-editing-test",organizationId,scope.userId,memberId,connectionId,"1",image,entry.version]);
 localStorage.setItem(slot,key);
 const requests:string[]=[];
 vi.stubGlobal("fetch",async(url:string,init?:RequestInit)=>{
  requests.push((init?.method??"GET")+" "+url);
  if(url.endsWith("/managed-channels"))return Response.json({...list,channels:[connection,second],textProviders:{[connectionId]:images,[other]:images}});
  const target={organizationId,actorId:scope.userId,memberId,connectionId:url.includes(other)?other:connectionId,model:image,modelVersion:entry.version,credentialRevision:"1"};
  if(url.includes("/abilities?"))return Response.json({...target,revision:"NONE",text:false,
   abilities:abilities.map(ability=>({ability,verified:false,organizations:[],imageMicros:120000,currency:"CNY"}))});
  return Response.json({organizationId,actorId:scope.userId,memberId,requestKey:key,result:{connectionId,model:image,
   modelVersion:entry.version,credentialRevision:"1",ability:"editing",status:"unknown",reason:"not-recorded"}});
 });
 const initial=window.location.href;
 try{
  render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
   providerWorkspace activeChannelId={connectionId} blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
  await user.click(await screen.findByRole("button",{name:"图片生成"}));
  expect(await screen.findByRole("button",{name:"查看测试结果"})).toBeVisible();
  expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
  await user.click(screen.getByRole("button",{name:"图片编辑"}));
  expect(await screen.findByRole("button",{name:"查看测试结果"})).toBeVisible();
  const selector=screen.getByRole("combobox",{name:"选择企业渠道"});
  await user.selectOptions(selector,other);
  expect(await screen.findByRole("button",{name:"测试模型"})).toBeVisible();
  expect(screen.queryByRole("button",{name:"查看测试结果"})).toBeNull();
  await user.selectOptions(selector,connectionId);
  const recover=await screen.findByRole("button",{name:"查看测试结果"});
  expect(requests.filter(url=>url.includes("text-test"))).toEqual([]);
  await user.click(recover);
  expect(await screen.findByText(/暂未查到原请求/)).toBeVisible();
  expect(requests.filter(url=>url.includes("text-test"))).toEqual([
   "GET /api/model-route-pricing/managed-channels/"+connectionId+"/text-test?model="+image+"&requestKey="+key+"&ability=editing",
  ]);
  expect(localStorage.getItem(slot)).toBe(key);
 }finally{window.history.replaceState(null,"",initial)}
});

function setup({create=false,permitted=true,unknown=false,vision=false}={}){
 const client=new QueryClient();clients.push(client);
 let saved=!create,added=!create,ready=false;
 const context={organizationId,actorId:scope.userId,memberId};
 const path="/api/model-route-pricing/managed-channels",base=path+"/"+connectionId;
 const calls:string[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  const requestKey=new Headers(init.headers).get("Idempotency-Key")??undefined;
  const body=init.body?JSON.parse(String(init.body)):undefined;
  if(url===path)return Response.json(saved?{...list,textProviders:{[connectionId]:{...provider,
   commerceActionTestEnabled:!added||undefined,revision:added?entry.version:"NONE",models:added?[{...entry,ready}]:[]}}}:{...list,channels:[],textProviders:undefined});
  if(url===base+"/abilities?model="+model){
   expect(init.method??"GET").toBe("GET");
   expect(new Headers(init.headers).get("X-Expected-Member-ID")).toBe(memberId);
   return Response.json({...context,connectionId,model,modelVersion:entry.version,credentialRevision:"1",revision:"NONE",text:!vision,
    abilities:vision?[{ability:"vision",verified:ready,organizations:[],currency:"USD",inputText:800000,outputText:1200000}]:[]});
  }
  if(url.endsWith("/enterprise/text-choice"))return Response.json({organizationId,view:{revision:"rev",options:[]}});
  if(url.endsWith("/options/product.content.default"))return Response.json({organizationId,view:{revision:"rev",options:[],rows:[{purpose:"product.content.default",category:"text",specified:false}]}});
  calls.push(url);
  if(url===path+"/create"){
   saved=true;return Response.json({...context,requestKey,result:{registration,connection}});
  }
  if(url===base+"/text-directory"){
   expect(body).toEqual({expectedMemberId:memberId,expectedRevision:"1"});
   return Response.json({...context,connectionId,expectedRevision:"1",result:{status:"listed",checkedAt:new Date().toISOString(),
    models:[{model,rate:{currency:"USD",inputText:1000000,outputText:4000000}}]}});
  }
  if(url===base+"/text-drafts"){
   expect(body).toEqual({model,expectedMemberId:memberId,expectedCredentialRevision:"1",expectedRevision:"NONE"});
   added=true;return Response.json({...context,requestKey,result:{connectionId,model,version:entry.version,credentialRevision:"1"}});
  }
  if(!url.startsWith(base+"/text-test"))throw new Error("unexpected request");
  const target={...(vision?{ability:"vision"}:{}),model,connectionId,modelVersion:entry.version,credentialRevision:"1"};
  const query=new URL(url,"https://example.invalid").searchParams;
  if(vision)expect(body?.ability??query.get("ability")).toBe("vision");
  if(query.has("offerKey"))return Response.json({...context,result:{...target,status:"ready",offer:{modelVersion:entry.version,
   id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()}}});
  if(unknown&&requestKey)return Response.json({...context,requestKey,result:{...target,status:"unknown"}});
  ready=true;
  return Response.json({...context,requestKey:requestKey??query.get("requestKey"),result:{...target,status:"verified",currency:"USD",costMicros:20,usage:{input:12,output:2,total:14}}});
 });
 vi.stubGlobal("fetch",fetch);
 const user=userEvent.setup();
 render(<QueryClientProvider client={client}><ProviderSelectionAvailability value={{text:true,purposes:true}}>
  <ManagedModelChannels scope={scope} memberId={memberId} testMemberId={permitted?memberId:undefined}
   blocked={false} onSaved={()=>client.invalidateQueries({queryKey:["model-services"]})} onSelect={vi.fn()} onCredentials={vi.fn()}/>
 </ProviderSelectionAvailability></QueryClientProvider>);
 return {user,calls,client,base};
}
it("reads rates only once after the original save, then registers without auto testing or selecting",async()=>{
 const {user,calls,client,base}=setup({create:true});
 await user.click(await screen.findByRole("button",{name:"添加提供方"}));
 await user.click(screen.getByRole("button",{name:/OpenAI 官方/}));
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-private-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 await user.click(await screen.findByRole("button",{name:"选择型号 "+model}));
 expect(screen.getByText(/USD \/ 百万 token/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"测试模型"})).toBeEnabled());
 await client.invalidateQueries({queryKey:["model-services"]});
 expect(calls.slice(1)).toEqual([base+"/text-directory",base+"/text-drafts"]);
 expect(screen.queryByRole("link",{name:"按业务选用"})).toBeNull();
 await user.click(screen.getByRole("button",{name:"测试模型"}));
 expect(await screen.findByText(/测试成功/)).toBeVisible();
 expect(await screen.findByRole("link",{name:"按业务选用"})).toHaveAttribute("href",expect.stringContaining("view=purposes"));
 const params=new URL(screen.getByRole("link",{name:"按业务选用"}).getAttribute("href")!,location.href).searchParams;
 expect(Object.fromEntries(params)).toMatchObject({org:organizationId,providerChannel:connectionId,model,version:entry.version,ability:"text"});
 expect(calls.at(-1)).toBe(base+"/text-test");
 expect(calls).toHaveLength(5);
});
it("recovers an enterprise test by its own UUID without reading another owner's receipt or re-sending",async()=>{
 const {user,calls,base}=setup({unknown:true});
 const other=JSON.stringify(["platform-text-test",scope.organizationId,scope.userId,memberId,connectionId,"1",model,entry.version]);
 localStorage.setItem(other,crypto.randomUUID());
 await user.click(await screen.findByRole("button",{name:"OpenAI 官方"}));
 expect(calls).toHaveLength(0);
 await user.click(await screen.findByRole("button",{name:"测试模型"}));
 await user.click(await screen.findByRole("button",{name:"查看测试结果"}));
 expect(await screen.findByText(/测试成功/)).toBeVisible();
 expect(calls.filter(url=>url===base+"/text-test")).toHaveLength(1);
 expect(calls.at(-1)).toContain("requestKey=");
 expect(localStorage.getItem(other)).not.toBeNull();
});
it("does not offer enterprise paid testing to an operator without the connection test permission",async()=>{
 const {user,calls}=setup({permitted:false});
 await user.click(await screen.findByRole("button",{name:"OpenAI 官方"}));
 expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
 expect(calls).toHaveLength(0);
});
it("uses a dedicated vision receipt on the enterprise account, without any platform grant",async()=>{
 const {user,calls,base}=setup({vision:true,unknown:true});
 await user.click(await screen.findByRole("button",{name:"OpenAI 官方"}));
 const test=await screen.findByRole("button",{name:"测试模型"});
 expect(test).toHaveAccessibleDescription(/识别 1 张测试图/);
 expect(test).not.toHaveAccessibleDescription(/回复 OK/);
 await user.click(test);
 await user.click(await screen.findByRole("button",{name:"查看测试结果"}));
 expect(await screen.findByText(/测试成功.*看图理解/)).toBeVisible();
 expect(screen.queryByRole("button",{name:/开放企业/})).toBeNull();
 expect(calls.filter(url=>url===base+"/text-test")).toHaveLength(1);
 expect(calls.at(-1)).toContain("ability=vision");
 const link=await screen.findByRole("link",{name:"设为默认图片理解模型"});
 const destination=new URL(link.getAttribute("href")!,"https://test.invalid");
 expect(Object.fromEntries(destination.searchParams)).toEqual({view:"images",ability:"vision",providerChannel:connectionId,model,version:entry.version,org:organizationId});
});

it("refreshes owned category counts from the server after learning public capabilities, without a test",async()=>{
 const client=new QueryClient();clients.push(client);
 let reads=0,details=0;
 const requests:string[]=[];
 vi.stubGlobal("fetch",async(url:string,init?:RequestInit)=>{
  requests.push((init?.method??"GET")+" "+url);
  if(url.endsWith("/managed-channels")){
   reads++;
   return Response.json({...list,textProviders:{[connectionId]:{...provider,models:[{...entry,abilities:details?["text","vision"]:[]}]}}});
  }
  if(url.includes("/abilities?")){
   details++;
   return Response.json({organizationId,actorId:scope.userId,memberId,connectionId,model,modelVersion:entry.version,credentialRevision:"1",revision:"NONE",
    text:true,abilities:[{ability:"vision",inputText:300000,outputText:900000,currency:"USD",verified:false,organizations:[]}]});
  }
  return Response.json({code:"NOT_FOUND"},{status:404});
 });
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
  providerWorkspace activeChannelId={connectionId} blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 await waitFor(()=>expect(screen.getByRole("button",{name:"看图理解"})).toHaveTextContent("看图理解1"));
 expect(screen.getByRole("button",{name:"文本模型"})).toHaveTextContent("文本模型1");
 expect(screen.getByRole("button",{name:"类型待确认"})).toHaveTextContent("类型待确认0");
 expect([reads,details]).toEqual([2,1]);
 expect(requests.every(x=>x.startsWith("GET ")&&!x.includes("text-test"))).toBe(true);
});

it.each(["before","during","after"])("refreshes learned categories when leaving unknown %s a detail read without inspecting the next model",async timing=>{
 const client=new QueryClient();clients.push(client);
 const user=userEvent.setup(),other="another-official-model";
 const details:string[]=[];
 let learned=false;
 let release!:()=>void;
 const pending=new Promise<void>(resolve=>{release=resolve});
 vi.stubGlobal("fetch",async(url:string,init?:RequestInit)=>{
  expect(init?.method??"GET").toBe("GET");
  if(url.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...provider,models:[
   {...entry,abilities:learned?["text"]:[]},{...entry,model:other,abilities:[]},
  ]}}});
  if(url.includes("/abilities?")){
   const id=new URL(url,"http://localhost").searchParams.get("model")!;
   details.push(id);
   if(learned)await pending;
   return Response.json({organizationId,actorId:scope.userId,memberId,connectionId,model:id,modelVersion:entry.version,
    credentialRevision:"1",revision:"NONE",text:learned,abilities:[]});
  }
  return Response.json({code:"NOT_FOUND"},{status:404});
 });
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
  providerWorkspace activeChannelId={connectionId} blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 await screen.findByRole("button",{name:"重新读取参考价"});
 const select=(name:string)=>user.click(screen.getByRole("button",{name}));
 if(timing!=="before")await select("类型待确认");
 learned=true;
 await select("重新读取参考价");
 await waitFor(()=>expect(details).toHaveLength(2));
 if(timing==="during")await select("全部模型");
 if(timing==="before")await select("类型待确认");
 release();
 await screen.findByRole("button",{name:"测试模型"});
 expect(details).toEqual([model,model]);
 if(timing==="during")await waitFor(()=>expect(screen.getByRole("button",{name:"文本模型"})).toHaveTextContent("文本模型1"));
 await select("文本模型");
 await waitFor(()=>expect(screen.getByRole("button",{name:"文本模型"})).toHaveTextContent("文本模型1"));
 expect(screen.getByRole("button",{name:"类型待确认"})).toHaveTextContent("类型待确认1");
 expect(details).not.toContain(other);
});

it("drops an obsolete category after a successful empty detail response",async()=>{
 const client=new QueryClient();clients.push(client);
 let confirmed=true;
 vi.stubGlobal("fetch",async(url:string)=>{
  if(url.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...provider,
   models:[{...entry,abilities:confirmed?["generation"]:[]}],
  }}});
  if(url.includes("/abilities?")){
   confirmed=false;
   return Response.json({organizationId,actorId:scope.userId,memberId,connectionId,model,modelVersion:entry.version,
    credentialRevision:"1",revision:"NONE",text:false,abilities:[]});
  }
  throw new Error("unexpected request");
 });
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={scope} memberId={memberId} testMemberId={memberId}
  providerWorkspace activeChannelId={connectionId} blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 await waitFor(()=>expect(screen.getByRole("button",{name:"类型待确认"})).toHaveTextContent("类型待确认1"));
 expect(screen.getByRole("button",{name:"图片生成"})).toHaveTextContent("图片生成0");
 expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
});

it.each(["/managed-channels","/connections","/enterprise","/enterprise/text-choice","/abilities","retry-list","retry-choice","retry-accounts","retry-settings","retry-abilities","retry-context","revoke","revoke-choice","new-price"])("keeps the owned default draft during stale reconnect reads of %s",async slow=>{
 const client=new QueryClient({defaultOptions:{queries:{staleTime:30_000,retry:false}}});clients.push(client);
 const user=userEvent.setup(),hold=Promise.withResolvers<void>();
 const option={model,category:"text",source:"enterprise",billingMode:"usage_only",channel:"openai-direct",channelName:"官方账号",
  reference:{id:"um-a",version:"owned-v1-"+connectionId+"."+entry.version},ready:true,quote:"quote-a"};
 let reconnecting=false,waiting=false;
 const delayed:Record<string,string>={"retry-list":"/managed-channels","retry-choice":"/enterprise/text-choice","retry-accounts":"/connections","retry-settings":"/enterprise","revoke":"/connections","retry-abilities":"/abilities","retry-context":"/enterprise","revoke-choice":"/enterprise/text-choice","new-price":"/enterprise/text-choice"};
 const writes=vi.fn();
 let fail=slow.startsWith("retry-");
 const read=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method&&init.method!=="GET"){writes(url);throw Error("Unrequested write")}
  const path=url.split("?")[0];
  if(reconnecting&&path.endsWith(delayed[slow]??slow)){
   waiting=true;await hold.promise;
   if(fail&&slow!=="retry-context")return Response.json({code:"UNAVAILABLE"},{status:503});
   if(slow.startsWith("revoke"))return Response.json({code:"FORBIDDEN"},{status:403});
   if(slow==="new-price")return Response.json({organizationId,view:{revision:"NONE",options:[{...option,quote:"new-price"}]}});
  }
  if(path.endsWith("/enterprise"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null,textChoiceEnabled:true});
  if(path.endsWith("/connections"))return Response.json({organizationId,canManage:true,connections:[connection]});
  if(path.endsWith("/managed-channels"))return Response.json({...list,textProviders:{[connectionId]:{...provider,
   models:[{...entry,ready:true,abilities:["text"]}]}}});
  if(path.endsWith("/enterprise/text-choice"))return Response.json({organizationId,view:{revision:"NONE",options:[option]}});
  if(path.endsWith("/abilities"))return Response.json({organizationId,actorId:scope.userId,memberId,connectionId,
   model,modelVersion:entry.version,credentialRevision:"1",revision:"NONE",text:true,abilities:[]});
  return Response.json({code:"SEARCH_NOT_ENABLED"},{status:503});
 });
 vi.stubGlobal("fetch",read);
 try{
  const page=()=><QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId={scope.userId} workspaceNavigation enterpriseSection="provider-models"/></QueryClientProvider>;
  const root=render(page());
  await user.click(await screen.findByRole("button",{name:"设为默认文本模型"},{timeout:4000}));
  const dialog=await screen.findByRole("dialog",{name:"切换企业文本模型"});
  const search=within(dialog).getByRole("searchbox");
  await user.type(search,"gpt");
  await user.click(within(dialog).getByRole("radio"));
  const confirm=within(dialog).getByRole("button",{name:"确认切换"});
  expect(confirm).toBeEnabled();
  await act(async()=>window.dispatchEvent(new Event("offline")));
  expect(confirm).toBeDisabled();
  // Expire the production 30s cache before the actual offline -> online transition.
  await act(async()=>{
   for(const q of client.getQueryCache().getAll())q.setState({dataUpdatedAt:Date.now()-31_000});
   reconnecting=true;window.dispatchEvent(new Event("online"));
   // Ability detail uses explicit invalidation, not automatic reconnect.
   if(slow.endsWith("abilities"))void client.invalidateQueries({queryKey:["model-abilities"]});
  });
  await waitFor(()=>expect(waiting).toBe(true));
  await waitFor(()=>expect(client.isFetching()).toBe(1));
  expect(dialog).toBeVisible();
  await waitFor(()=>expect(confirm).toBeDisabled());
  expect(within(dialog).getByRole("radio")).toBeChecked();
  if(slow==="retry-context"){
   contextError={status:503};root.rerender(page());
   retryContext.mockImplementation(()=>{contextError=null;root.rerender(page())});
  }
  hold.resolve();
  if(slow.startsWith("revoke")){
   await waitFor(()=>expect(dialog).not.toBeInTheDocument());
   expect(writes).not.toHaveBeenCalled();
   return;
  }
  if(slow==="new-price"){
   expect(await within(dialog).findByRole("alert")).toHaveTextContent("报价已变化");
   expect(within(dialog).getByRole("radio")).not.toBeChecked();
   expect(confirm).toBeDisabled();
   expect(writes).not.toHaveBeenCalled();
   return;
  }
  if(fail){
   const retry=await within(dialog).findByRole("button",{name:"重新核对"});
   expect(confirm).toBeDisabled();
   fail=false;
   await user.click(retry);
  }
  await waitFor(()=>expect(confirm).toBeEnabled());
  expect(dialog).toBeVisible();
  expect(search).toHaveValue("gpt");
  expect(within(dialog).getByRole("radio")).toBeChecked();
  expect(writes).not.toHaveBeenCalled();
  await user.click(within(dialog).getByRole("button",{name:"取消"}));
  expect(dialog).not.toBeInTheDocument();
 }finally{hold.resolve();window.dispatchEvent(new Event("online"))}
});
