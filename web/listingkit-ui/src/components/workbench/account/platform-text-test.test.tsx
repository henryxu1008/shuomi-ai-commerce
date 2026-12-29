import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {act,cleanup,render,screen,waitFor,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {PlatformChannelConfiguration} from "./model-channel-configuration";
import {PlatformTextTest} from "./platform-text-test";
import {EnterpriseTextModels,ProviderSelectionAvailability} from "./enterprise-text-models";
import {abilitiesReply} from "@/lib/contracts/model-abilities";
import {textTestReply} from "@/lib/contracts/platform-text-test";

const scope={userId:"operator",organizationId:"org-a"},member="member";
const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",organizationId="platform-model-channel-owner";
const mini="gpt-5.4-mini-2026-03-17",credentialRevision="2";
const clients:QueryClient[]=[];

function singleModelHeader(model:string){
 const heading=screen.getByRole("heading",{name:model,level:2});
 expect(screen.queryByRole("button",{name:new RegExp(model)})).toBeNull();
 return heading.closest("header");
}
beforeEach(()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true;}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false;}});
 Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async(name:string,options:unknown,run:(lock:object)=>Promise<void>)=>run({name})}});
});
afterEach(()=>{
 cleanup();clients.splice(0).forEach(client=>client.clear());localStorage.clear();sessionStorage.clear();
 Reflect.deleteProperty(navigator,"locks");vi.unstubAllGlobals();
});

function setup(entry:"overview"|"account",model:string,bailian=false,canWrite=true){
 const template=bailian?"platform-bailian-text-setup-v1":"openai-mini-v1",modelVersion=model===mini?"channel-v1":"saved-v1";
 const registration={organizationId,connectionId,template,name:bailian?"百炼":"OpenAI",revision:"1"};
 const connection={organizationId,connectionId,account:"default",revision:credentialRevision,enabled:true,keyPresent:true,models:[],registration,
  ...bailian?{provider:"bailian",channel:template,region:"cn-beijing",baseUrl:"https://isolated.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}:
   {provider:"openai",channel:"openai-direct",region:"global",baseUrl:"https://api.openai.com/v1"}};
 const row={connection,revision:"channel-v1",...bailian?{bailianChatDrafts:{revision:modelVersion,canRegister:true,models:[{model,version:modelVersion,credentialRevision}]}}:
  model===mini?{}:{registeredText:{revision:modelVersion,models:[{model,version:modelVersion,priceId:"",publicationVersion:"p1",organizations:[]}]}}};
 const target={connectionId,model,modelVersion,credentialRevision};
 const offer={modelVersion,id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",
  quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()};
 const result={...target,status:"verified",currency:bailian?"CNY":"USD",usage:{input:17,output:2,total:19},costMicros:80,latencyMs:80};
 const reply=(value:object,key?:string)=>Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:member,requestKey:key,result:value});
 const post=vi.fn(async(key:string)=>reply(result,key));
 const prices=vi.fn(()=>Response.json({status:"UNCONFIGURED",preview:null,revision:null}));
 const list={organizationId:scope.organizationId,canWrite,textTestAvailable:true,channels:[row],organizations:["outside-scope"]};
 const publish=vi.fn<(key:string,body:unknown)=>Promise<Response>>().mockResolvedValue(Response.json({code:"INVALID"},{status:400}));
 const quote=vi.fn(async()=>reply({...target,status:"ready",offer}));
 const read=vi.fn(async(key:string)=>reply({...target,status:"unknown",reason:"not-recorded"},key));
 const calls:{key:string;method:string;model:string|null;body?:unknown;member:string|null}[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.includes("/text-test")){
   const params=new URL(url,"https://example.invalid").searchParams,headers=new Headers(init.headers);
   const key=headers.get("Idempotency-Key")??params.get("offerKey")??params.get("requestKey")??"";
   calls.push({key,method:init.method??"GET",model:params.get("model"),member:headers.get("X-Expected-Member-ID"),body:init.body?JSON.parse(String(init.body)):undefined});
   return init.method==="POST"?post(key):params.has("requestKey")?read(key):quote();
  }
  if(url.includes("/abilities?"))return Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:member,...target,
   modelVersion:"registeredText" in row?row.registeredText.models[0].version:target.modelVersion,revision:"NONE",text:true,abilities:[]});
  if(url.endsWith("/platform-prices"))return prices();
  if(url.endsWith("/platform-channels"))return Response.json(list);
  if(url.endsWith("/publish"))return publish(new Headers(init.headers).get("Idempotency-Key")!,JSON.parse(String(init.body)));
  return Response.json({code:"NOT_FOUND"},{status:404});
 });
 vi.stubGlobal("fetch",fetch);
 const mount=()=>{
  const client=new QueryClient();clients.push(client);
  return render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member={member} onSaved={async()=>{}}
   workspace {...(entry==="account"?{initialTextView:"channels" as const,providerRoute:{location:{step:"detail" as const,connectionId},go:vi.fn()}}:{})}/></QueryClientProvider>);
 };
 return {calls,fetch,reply,result,offer,target,post,quote,read,mount,prices,row,list,publish,user:userEvent.setup()};
}

const sol="gpt-6.2-sol";
const after=new Date(Date.now()-60000).toISOString();

it("remembers only the validated platform target and request key while reporting its actual reference cost",async()=>{
 const t=setup("account",sol);
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:new RegExp(sol)}));
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 expect(await screen.findByText(/测试成功.*输入 17、输出 2 token.*参考费 US\$0\.000080/)).toBeVisible();
 expect(sessionStorage.length).toBe(1);
 expect(JSON.parse(sessionStorage.getItem(sessionStorage.key(0)!)!)).toEqual([{...t.target,requestKey:t.calls[1].key}]);
 expect(localStorage.length).toBe(0);
});

it("keeps the successful receipt and pending lock semantics when tab storage is full",async()=>{
 const t=setup("account",sol);
 const write=Storage.prototype.setItem;
 const fail=vi.spyOn(Storage.prototype,"setItem").mockImplementation(function(this:Storage,k,v){
  if(this===sessionStorage)throw new DOMException();
  return write.call(this,k,v);
 });
 try{
  t.mount();
  await t.user.click(await screen.findByRole("button",{name:new RegExp(sol)}));
  await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
  expect(await screen.findByText(/测试成功.*参考费 US\$0\.000080/)).toBeVisible();
  expect(t.calls.map(c=>c.method)).toEqual(["GET","POST"]);
  expect(localStorage.length).toBe(0);
 }finally{fail.mockRestore()}
});

it("limits a new test time to original receipts with a confirmed refusal or an unpriced response",()=>{
 const receipt={connectionId,credentialRevision,model:sol,modelVersion:"v1",status:"unknown",reason:"probe_usage_unverified",newTestAfter:after};
 const accepts=(extra:object)=>textTestReply.safeParse({...imageScope,requestKey:crypto.randomUUID(),result:{...receipt,...extra}}).success;
 expect(accepts({})).toBe(true);
 expect(textTestReply.safeParse({...imageScope,result:receipt}).success).toBe(false);
 for(const ability of [undefined,"vision","generation","editing","commerce-action-v1"]){
  expect(accepts({ability})).toBe(true);
  expect(accepts({ability,reason:"probe_provider_error"})).toBe(true);
  for(const reason of ["probe_authentication","probe_permission","probe_model_not_accessible","probe_invalid_request","probe_rate_limit","probe_quota"]){
   expect(accepts({ability,status:"failed",reason})).toBe(true);
   expect(accepts({ability,status:"unknown",reason})).toBe(false);
  }
 }
 for(const invalid of [{ability:"generation",images:1},{reason:"probe_unknown"},{reason:"probe_usage_bound_exceeded"},{status:"failed"},{currency:"USD",costMicros:3},
  {status:"failed",reason:"probe_usage_bound_exceeded"},{status:"failed",reason:"probe_image_budget_exceeded",ability:"editing"},
  {status:"failed",reason:"probe_reply_unverified"},{status:"failed",reason:"probe_provider_error"},
  {usage:{input:2,output:1,total:3}},{newTestAfter:"soon"}])expect(accepts(invalid)).toBe(false);
});

it("uses the existing enterprise test for strict commerce actions, not the ordinary reply or a ready purpose",async()=>{
 const t=setup("account","future-business-model"),client=new QueryClient();clients.push(client);
 const ability="commerce-action-v2",target={...t.target,ability};
 t.quote.mockImplementation(async()=>t.reply({...target,status:"ready",offer:t.offer}));
 t.post.mockImplementation(async(key:string)=>t.reply({...t.result,ability},key));
 const connection={...t.row.connection,organizationId:scope.organizationId,
  registration:{...t.row.connection.registration,template:"openai-mini-v1" as const,organizationId:scope.organizationId}};
 const refresh=vi.fn(async()=>true);
 render(<QueryClientProvider client={client}><EnterpriseTextModels scope={scope} member={member} connection={connection} category="unknown"
  provider={{currency:"USD",maxCostMicros:10000,revision:t.target.modelVersion,canRegister:true,commerceActionTestOnly:true,commerceActionTestEnabled:true,
   models:[{model:t.target.model,version:t.target.modelVersion,credentialRevision,ready:false}]}}
  disabled={false} canSelect refresh={refresh} register={vi.fn()}/></QueryClientProvider>);
 const test=await screen.findByRole("button",{name:"测试模型"});
 expect(test).toHaveAccessibleDescription(/固定合成测试.*不执行任何业务工具/);
 expect(screen.queryByRole("link",{name:/业务选用/})).toBeNull();
 expect(t.calls).toHaveLength(0);
 await t.user.click(test);
 expect(await screen.findByText(/测试成功/)).toBeVisible();
 expect(t.calls).toHaveLength(2);expect(t.calls[1].body).toMatchObject({ability});
 expect(t.fetch.mock.calls.every(([url])=>url.includes("/managed-channels/"))).toBe(true);
 expect(screen.queryByRole("link",{name:/业务选用/})).toBeNull();
 expect(refresh).toHaveBeenCalledTimes(1);
 const ordinaryFetch=t.fetch.getMockImplementation()!;
 t.fetch.mockImplementation(async(url,init={})=>{
  if(url.endsWith("/text-directory"))return Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:member,connectionId,expectedRevision:credentialRevision,result:{status:"listed",checkedAt:new Date().toISOString(),models:[{model:"future-next-business-model"}]}});
  return ordinaryFetch(url,init);
 });
 await t.user.click(screen.getByRole("button",{name:"获取型号与参考价"}));
 await waitFor(()=>expect(t.fetch.mock.calls.filter(([url])=>url.endsWith("/text-directory"))).toHaveLength(1));
 const directoryCall=t.fetch.mock.calls.find(([url])=>url.endsWith("/text-directory"))!;
 expect(JSON.parse(String(directoryCall[1]?.body))).toEqual({expectedMemberId:member,expectedRevision:credentialRevision,ability});
 const scopeReply={organizationId:scope.organizationId,actorId:scope.userId,memberId:member,requestKey:crypto.randomUUID()};
 expect(textTestReply.safeParse({...scopeReply,result:{...target,...t.result,ability,status:"failed",reason:"probe_reply_unverified"}}).success).toBe(true);
 expect(textTestReply.safeParse({...scopeReply,result:{...target,status:"unknown",reason:"probe_usage_unverified",newTestAfter:after}}).success).toBe(true);
});

it("joins the reply and strict checks in one test only for the authorized account",async()=>{
 const t=setup("account","future-business-model"),client=new QueryClient();clients.push(client);
 const connection={...t.row.connection,organizationId:scope.organizationId,
  registration:{...t.row.connection.registration,template:"openai-mini-v1" as const,organizationId:scope.organizationId}};
 const row={model:t.target.model,version:t.target.modelVersion,credentialRevision,ready:false,abilities:["text" as const]};
 const view=(strict:boolean)=><QueryClientProvider client={client}><EnterpriseTextModels scope={scope} member={member} connection={connection} category="text"
  provider={{currency:"USD",maxCostMicros:10000,revision:t.target.modelVersion,canRegister:true,...(strict?{commerceActionTestEnabled:true as const}:{}),
   models:[{...row,...(strict?{commerceActionVerified:true as const}:{})}]}}
  disabled={false} canSelect refresh={vi.fn()} register={vi.fn()}/></QueryClientProvider>;
 const {rerender}=render(view(true));
 expect(await screen.findByRole("button",{name:"测试模型"})).toHaveAccessibleDescription(/固定合成测试/);
 expect(screen.queryByRole("button",{name:"测试经营动作协议"})).toBeNull();
 expect(screen.getByText(/已通过原经营动作测试，商品录入仍需测试/)).toBeVisible();
 expect(screen.queryByRole("link",{name:/业务选用/})).toBeNull();
 expect(t.calls).toHaveLength(0);
 rerender(view(false));
 expect(screen.queryByRole("button",{name:"测试经营动作协议"})).toBeNull();
 expect(screen.queryByText(/已通过原经营动作测试/)).toBeNull();
 expect(await screen.findByRole("button",{name:"测试模型"})).not.toHaveAccessibleDescription(/固定合成测试/);
 expect(t.calls).toHaveLength(0);
});

it.each([[false,false,false],[true,false,false],[false,true,false],[true,true,false],[false,true,true],[true,true,true]] as const)("checks only missing enterprise proofs with reply %s, commerce %s and public refresh %s",async(ready,current,pending)=>{
 const t=setup("account","future-business-model"),client=new QueryClient();clients.push(client);
 const connection={...t.row.connection,organizationId:scope.organizationId,
  registration:{...t.row.connection.registration,template:"openai-mini-v1" as const,organizationId:scope.organizationId}};
 const refresh=vi.fn(async()=>true);
 const actions=[...ready?[]:[undefined],...current?[]:["commerce-action-v2"]];
 for(const ability of actions){
  t.quote.mockImplementationOnce(async()=>t.reply({...t.target,ability,status:"ready",offer:t.offer}));
  t.post.mockImplementationOnce(async key=>t.reply({...t.result,ability},key));
 }
 render(<QueryClientProvider client={client}><EnterpriseTextModels scope={scope} member={member} connection={connection} category="text"
  provider={{currency:"USD",maxCostMicros:10000,revision:t.target.modelVersion,canRegister:true,commerceActionTestEnabled:true,
   models:[{model:t.target.model,version:t.target.modelVersion,credentialRevision,ready,abilities:["text"],
    ...(current?{commerceActionVerified:true,commerceActionCurrent:true,...pending?{commerceDocumentsPending:true}:{commerceCapacityVerified:true}}:{})}]}}
  disabled={false} canSelect refresh={refresh} register={vi.fn()}/></QueryClientProvider>);
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(screen.queryByRole("button",{name:"测试经营动作协议"})).toBeNull();
 if(pending){
  expect(screen.getByText(/经营动作已验证.*自动核对规格和费率.*暂停使用.*无需重复测试/)).toBeVisible();
  expect(screen.queryByText(/不影响已通过的共用 Chat/)).toBeNull();
 }
 if(!actions.length){
  expect(button).toBeDisabled();
  expect(button).toHaveAccessibleDescription(/适用能力已全部通过/);
  expect(t.calls).toEqual([]);
  return;
 }
 if(ready)expect(button).not.toHaveAccessibleDescription(/回复 OK/);
 if(current)expect(button).not.toHaveAccessibleDescription(/固定合成测试/);
 await t.user.click(button);
 await waitFor(()=>expect(refresh).toHaveBeenCalledOnce());
 expect(t.calls.filter(c=>c.method==="POST").map(c=>(c.body as {ability?:string}).ability)).toEqual(actions);
 expect(t.calls).toHaveLength(actions.length*2);
});

it("recovers every pending v1 commerce receipt read-only before offering v2 on the same model",async()=>{
 const t=setup("account","future-business-model"),client=new QueryClient();clients.push(client);
 const target={...t.target,ability:"commerce-action-v1"},oldKey=crypto.randomUUID(),otherKey=crypto.randomUUID();
 const prefix=["enterprise-commerce-action-v1-test",scope.organizationId,scope.userId,member,connectionId,credentialRevision,t.target.model];
 const oldSlot=JSON.stringify([...prefix,"earlier"]),otherSlot=JSON.stringify([...prefix,t.target.modelVersion]);
 localStorage.setItem(oldSlot,oldKey);localStorage.setItem(otherSlot,otherKey);
 const foreignSlot=JSON.stringify([...prefix.slice(0,1),"another-org",...prefix.slice(2),"earlier"]);
 localStorage.setItem(foreignSlot,crypto.randomUUID());
 const v2Slot=JSON.stringify(["enterprise-commerce-action-v2-test",...prefix.slice(1),t.target.modelVersion]);
 const connection={...t.row.connection,organizationId:scope.organizationId,registration:{...t.row.connection.registration,template:"openai-mini-v1" as const,organizationId:scope.organizationId}};
 const mount=()=>render(<QueryClientProvider client={client}><EnterpriseTextModels scope={scope} member={member} connection={connection} category="unknown"
  provider={{currency:"USD",maxCostMicros:10000,revision:t.target.modelVersion,canRegister:true,commerceActionTestOnly:true,commerceActionTestEnabled:true,
   models:[{model:t.target.model,version:t.target.modelVersion,credentialRevision,ready:false}]}}
  disabled={false} canSelect refresh={async()=>true} register={vi.fn()}/></QueryClientProvider>);
 t.read.mockImplementation(async key=>t.reply({...target,modelVersion:key===oldKey?"earlier":t.target.modelVersion,status:"unknown",reason:"probe_usage_unverified",newTestAfter:after},key));
 let mounted=mount();
 const oldButton=()=>screen.getByRole("button",{name:"查看原经营动作测试结果"});
 expect(oldButton()).toBeVisible();expect(t.calls).toHaveLength(0);
 await t.user.click(oldButton());
 expect(await screen.findByText(/^原经营动作测试：/)).toBeVisible();
 expect(t.calls).toHaveLength(1);expect(t.calls[0]).toMatchObject({method:"GET",key:oldKey});
 expect(t.fetch.mock.calls[0][0]).toContain("ability=commerce-action-v1");
 expect(localStorage.getItem(oldSlot)).toBe(oldKey);expect(localStorage.getItem(otherSlot)).toBe(otherKey);
 expect(screen.queryByRole("button",{name:"重新测试经营动作协议"})).toBeNull();
 expect(screen.queryByRole("button",{name:"测试经营动作协议"})).toBeNull();
 mounted.unmount();mounted=mount(); // reopening preserves exact old UUID and prior model version.
 expect(oldButton()).toBeVisible();
 t.read.mockImplementation(async key=>t.reply({...t.result,ability:target.ability,modelVersion:key===oldKey?"earlier":t.target.modelVersion},key));
 await t.user.click(oldButton());
 await waitFor(()=>expect(localStorage.getItem(oldSlot)).toBeNull());
 expect(oldButton()).toBeVisible();
 await t.user.click(oldButton());
 await waitFor(()=>expect(localStorage.getItem(otherSlot)).toBeNull());
 expect(await screen.findByRole("button",{name:"测试模型"})).toBeVisible();
 expect(screen.getByText(/^原经营动作测试：/)).toBeVisible();
 expect(t.calls.map(c=>[c.method,c.key])).toEqual([["GET",oldKey],["GET",oldKey],["GET",otherKey]]);
 expect(t.fetch.mock.calls.slice(0,3).every(([url])=>url.includes("ability=commerce-action-v1")&&url.includes("requestKey="))).toBe(true);
 expect(t.post).toHaveBeenCalledTimes(0);expect(t.quote).toHaveBeenCalledTimes(0);
 expect(localStorage.getItem(v2Slot)).toBeNull();expect(localStorage.getItem(foreignSlot)).not.toBeNull();
 mounted.unmount();
});

it.each([[false,false,true],[false,true,true],[true,false,true],[true,true,true],[true,true,false]] as const)("separates configuration and document status for a test-only provider (current %s, pending %s, selectable %s)",async(current,pending,selectable)=>{
 const t=setup("account","future-capacity-model"),client=new QueryClient();clients.push(client);
 const connection={...t.row.connection,organizationId:scope.organizationId,registration:{...t.row.connection.registration,template:"openai-mini-v1" as const,organizationId:scope.organizationId}};
 render(<QueryClientProvider client={client}><ProviderSelectionAvailability value={{text:true,purposes:true}}>
  <EnterpriseTextModels scope={scope} member={member} connection={connection}
  provider={{currency:"USD",maxCostMicros:10000,revision:t.target.modelVersion,canRegister:true,commerceActionTestOnly:true,commerceActionTestEnabled:true,
   models:[{model:t.target.model,version:t.target.modelVersion,credentialRevision,ready:false,commerceActionVerified:true,
    ...(selectable?{commerceCapacityVerified:true as const}:{}),...(pending?{commerceDocumentsPending:true as const}:{}),...(current?{commerceActionCurrent:true as const}:{})}]}}
  disabled={false} canSelect refresh={vi.fn()} register={vi.fn()}/></ProviderSelectionAvailability></QueryClientProvider>);
 expect(screen.queryByText(/经营任务尚未启用/)).toBeNull();
 if(pending)expect(screen.getByText(current?/自动核对规格和费率.*无需重复测试/:/自动核对规格和费率.*商品录入仍需测试/)).toBeVisible();
 else expect(screen.getByText(current?"已通过经营动作测试（含商品录入）。":"已通过原经营动作测试，商品录入仍需测试。")).toBeVisible();
 const button=screen.getByRole("button",{name:"测试模型"});
 if(current)expect(button).toBeDisabled();
 else expect(button).toHaveAccessibleDescription(/固定合成测试/);
 if(!selectable){
  expect(screen.queryByRole("link",{name:"配置经营用途"})).toBeNull();
  expect(t.calls).toHaveLength(0);
  return;
 }
 expect(screen.getByRole("link",{name:"配置经营用途"})).toHaveAttribute("href",expect.stringContaining("view=purposes"));
 const params=new URL(screen.getByRole("link",{name:"配置经营用途"}).getAttribute("href")!,location.href).searchParams;
 expect(Object.fromEntries(params)).toMatchObject({org:scope.organizationId,providerChannel:connectionId,model:t.target.model,version:t.target.modelVersion,ability:"commerce"});
 expect(screen.queryByRole("link",{name:"业务选用"})).toBeNull();
 expect(t.calls).toHaveLength(0);
});

it.each([
 ["platform","vision","看图理解","probe_rate_limit",/限制了请求频率/],
 ["enterprise","editing","图片编辑","probe_permission",/无权使用/],
 ["platform","generation","图片生成","probe_provider_error",/暂时无法响应/],
 ["enterprise",undefined,"","probe_model_not_accessible",/无法使用这个型号/],
] as const)("keeps the %s %s receipt read-only through a priced manual retry",async(owner,ability,label,reason,cause)=>{
 const t=setup("account","future-model",true),old=crypto.randomUUID();
 const slots=[owner+"-"+(ability??"text")+"-test",scope.organizationId,scope.userId,member,connectionId,credentialRevision,t.target.model];
 const original=JSON.stringify([...slots,"earlier"]),current=JSON.stringify([...slots,t.target.modelVersion]);
 localStorage.setItem(original,old);
 const status=reason==="probe_provider_error"?"unknown":"failed";
 const target={...t.target,ability};
 t.read.mockImplementation(async key=>t.reply({...target,modelVersion:"earlier",status,reason,newTestAfter:after},key));
 t.quote.mockImplementation(async()=>t.reply({...target,status:"ready",offer:t.offer}));
 t.post.mockImplementation(async key=>t.reply({...target,status:"verified",costMicros:100,currency:"CNY",
  ...(ability==="editing"||ability==="generation"?{images:1}:{usage:t.result.usage})},key));
 const component=(unavailable?:string)=><PlatformTextTest scope={scope} member={member} owner={owner} connectionId={connectionId} revision={credentialRevision}
  model={t.target.model} modelVersion={t.target.modelVersion} steps={[{ability,terms:"测试合成内容",unavailable}]} disabled={false} onVerified={async()=>true}/>;
 const {rerender}=render(component(ability?"该账号已暂停测试。":undefined));
 const read=screen.getByRole("button",{name:"查看测试结果"});
 await t.user.click(read);
 const retry=await screen.findByRole("button",{name:"测试模型"});
 expect(retry).toHaveAccessibleDescription(cause);
 if(label)expect(retry).toHaveAccessibleDescription(new RegExp(label));
 expect(retry).toHaveAccessibleDescription(/测试合成内容/);
 if(status==="failed"){
  expect(retry).toHaveAccessibleDescription(/测试失败.*预留/);
  expect(retry).not.toHaveAccessibleDescription(/已计费/);
 }else expect(retry).toHaveAccessibleDescription(/用量未核实/);
 if(ability){
  expect(retry).toBeDisabled();
  await t.user.click(retry);
  expect(screen.getByText(/该账号已暂停测试/)).toBeVisible();
  rerender(component());
 }
 expect(localStorage.getItem(original)).toBe(old);
 expect(t.calls.map(c=>c.key)).toEqual([old]);
 await t.user.click(read);
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 await screen.findByText(/测试成功/);
 expect(t.calls.map(c=>c.method)).toEqual(["GET","GET","GET","POST"]);
 expect(t.calls[0].key).toBe(old);
 expect(t.calls[1].key).toBe(old);
 expect(t.calls[2].key).not.toBe(old);
 expect(t.calls[3].key).toBe(t.calls[2].key);
 expect(t.calls[3].body).toEqual(expect.objectContaining({modelVersion:t.target.modelVersion,...ability?{ability}:{}}));
 expect(localStorage.getItem(original)).toBeNull();
 expect(localStorage.getItem(current)).toBeNull();
});

it.each(["platform","enterprise"] as const)("only starts a fresh %s test on a separate click after reading an unverified receipt",async owner=>{
 const t=setup("overview",sol),old=crypto.randomUUID();
 const slot=JSON.stringify([owner+"-text-test",scope.organizationId,scope.userId,member,connectionId,credentialRevision,sol,t.target.modelVersion]);
 localStorage.setItem(slot,old);
 t.read.mockImplementation(async key=>t.reply({...t.target,status:"unknown",reason:"probe_usage_unverified",newTestAfter:after},key));
 render(<PlatformTextTest scope={scope} member={member} owner={owner} connectionId={connectionId} revision={credentialRevision} model={sol}
  modelVersion={t.target.modelVersion} disabled={false} steps={[{terms:"测试会请模型回复 OK。"}]} onVerified={async()=>true}/>);
 const review=screen.getByRole("button",{name:"查看测试结果"});
 expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
 await t.user.click(review);
 const retry=await screen.findByRole("button",{name:"测试模型"});
 expect(retry).toHaveAccessibleDescription(/用量未核实.*回复 OK/);
 await t.user.click(review);
 expect(t.calls.map(c=>c.key)).toEqual([old,old]);
 expect(t.post).not.toHaveBeenCalled();
 t.quote.mockImplementationOnce(async()=>t.reply({...t.target,status:"unavailable",reason:"price-missing"}));
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 expect(await screen.findByText(/价格.*未发送/)).toBeVisible();
 expect(localStorage.getItem(slot)).toBe(old);
 expect(t.post).not.toHaveBeenCalled();
 t.post.mockImplementationOnce(async key=>{
  expect(localStorage.getItem(slot)).toBe(key);
  return t.reply(t.result,key);
 });
 await t.user.dblClick(screen.getByRole("button",{name:"测试模型"}));
 await screen.findByText(/测试成功/);
 expect(t.post).toHaveBeenCalledTimes(1);
 expect(t.post.mock.calls[0][0]).not.toBe(old);
 expect(t.calls.at(-2)?.key).toEqual(t.post.mock.calls[0][0]);
 expect(localStorage.getItem(slot)).toBeNull();
 expect(screen.queryByRole("button",{name:"查看测试结果"})).toBeNull();
});

it("reads an older revision but quotes the current one and recovers only the new key if its reply is lost",async()=>{
 const t=setup("account",sol),old=crypto.randomUUID();
 const target=["platform-text-test",scope.organizationId,scope.userId,member,connectionId,credentialRevision,sol];
 const original=JSON.stringify([...target,"previous"]),current=JSON.stringify([...target,t.target.modelVersion]);
 localStorage.setItem(original,old);
 t.read.mockImplementationOnce(async key=>t.reply({...t.target,modelVersion:"previous",status:"unknown",reason:"probe_usage_unverified",newTestAfter:after},key));
 t.post.mockRejectedValueOnce(new Error("lost"));
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:new RegExp(sol)}));
 await t.user.click(screen.getByRole("button",{name:"查看测试结果"}));
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 await screen.findByText(/暂未查到原请求/);
 const next=t.post.mock.calls[0][0];
 expect(next).not.toBe(old);
 expect(localStorage.getItem(original)).toBeNull();
 expect(localStorage.getItem(current)).toBe(next);
 expect(t.calls[2].body).toMatchObject({modelVersion:t.target.modelVersion});
 await t.user.click(screen.getByRole("button",{name:"查看测试结果"}));
 expect(t.calls.map(c=>[c.method,c.key])).toEqual([["GET",old],["GET",next],["POST",next],["GET",next],["GET",next]]);
});

it("waits for the protected window and never posts when it elapses or on an ordinary unknown",async()=>{
 const t=setup("account",sol);
 t.post.mockImplementationOnce(async key=>t.reply({...t.target,status:"unknown",reason:"probe_usage_unverified",newTestAfter:new Date(Date.now()+750).toISOString()},key));
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:new RegExp(sol)}));
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 const retry=await screen.findByRole("button",{name:"测试模型"});
 expect(retry).toBeDisabled();
 expect(retry).toHaveAccessibleDescription(/\d+:\d+:\d+/);
 await waitFor(()=>expect(retry).toBeEnabled(),{timeout:2200});
 expect(t.post).toHaveBeenCalledTimes(1);
 t.read.mockImplementationOnce(async key=>t.reply({...t.target,status:"unknown",reason:"probe_usage_unverified"},key));
 await t.user.click(screen.getByRole("button",{name:"查看测试结果"}));
 await waitFor(()=>expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull());
 expect(t.post).toHaveBeenCalledTimes(1);
});

it("revalidates the receipt key after quoting before a new charge",async()=>{
 const t=setup("account",sol),other=crypto.randomUUID();
 t.post.mockImplementationOnce(async key=>t.reply({...t.target,status:"unknown",reason:"probe_usage_unverified",newTestAfter:after},key));
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:new RegExp(sol)}));
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 t.quote.mockImplementationOnce(async()=>{
  localStorage.setItem(localStorage.key(0)!,other);
  return t.reply({...t.target,status:"ready",offer:t.offer});
 });
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 await screen.findByText(/另一页面已更新测试/);
 expect(t.post).toHaveBeenCalledTimes(1);
 expect(localStorage.getItem(localStorage.key(0)!)).toBe(other);
});

const verifiedAt="2026-01-01T00:00:00Z",effectiveUntil="2099-01-08T00:00:00Z";
const automatic={sourceDigest:"b".repeat(64),maxInput:4096};
const draft={inputText:1500000,outputText:6000000,currency:"CNY",verifiedAt,effectiveUntil};
const tenant="org-target";

const imageTokens={textInput:1250000,imageInput:5000000,imageOutput:20000000};
const imageRate={currency:"USD",imageTokens};
const imageScope={organizationId:scope.organizationId,actorId:scope.userId,memberId:member};
it("rejects incomplete or conflicting image rates and inconsistent overspend receipts",()=>{
 const target={model:"some-image",modelVersion:"v1",connectionId,credentialRevision};
 const info={...imageScope,...target,revision:"NONE",text:false};
 const valid={ability:"editing",verified:false,organizations:[],...imageRate};
 expect(abilitiesReply.safeParse({...info,abilities:[valid]}).success).toBe(true);
 for(const invalid of [{ability:"vision"},{currency:"CNY"},{imageMicros:1000},{imageTokens:{...imageTokens,imageInput:0}},
  {imageTokens:{...imageTokens,textInput:undefined}},{outputText:1}]){
  expect(abilitiesReply.safeParse({...info,abilities:[{...valid,...invalid}]}).success).toBe(false);
 }
 const receipt={...target,status:"failed",ability:"generation",currency:"USD",costMicros:100001,reason:"probe_image_budget_exceeded"};
 const accepts=(extra:object)=>textTestReply.safeParse({...imageScope,requestKey:crypto.randomUUID(),result:{...receipt,...extra}}).success;
 expect(accepts({})).toBe(true);
 expect(accepts({currency:"CNY",costMicros:700001})).toBe(true);
 expect(accepts({currency:"CNY",costMicros:700000})).toBe(false);
 // Existing per-image providers may report a billed output even when the picture was unusable.
 expect(accepts({currency:"CNY",images:1,costMicros:120000,reason:"probe_reply_unverified"})).toBe(true);
 for(const invalid of [{status:"verified",reason:undefined,images:1},{costMicros:100000},{images:1},{ability:"vision"},{currency:"CNY"}]){
  expect(accepts(invalid)).toBe(false);
 }
});

it.each([false,true])("tests only missing platform commerce with existing text and no tool call (current %s)",async current=>{
 const t=enterpriseOpenAI("account");
 Object.assign(t.row,{textProvider:{currency:"USD",maxCostMicros:10000}});
 const old=t.fetch.getMockImplementation()!;
 const ability="commerce-action-v2";
 t.fetch.mockImplementation(async(url,init={})=>url.includes("/abilities?")&&url.includes(t.model)?
   Response.json({...imageScope,...t.target,revision:"NONE",text:true,textVerified:true,commerceActionTestEnabled:true,
     ...current?{commerceActionCurrent:true}:{},abilities:[]}):old(url,init));
 t.quote.mockImplementation(async()=>t.reply({...t.target,status:"ready",offer:t.offer,ability}));
 t.post.mockImplementation(async key=>t.reply({...t.result,ability},key));
 t.mount();await t.select();
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(button).not.toHaveAccessibleDescription(/回复 OK/);
 if(current){
  expect(button).toBeDisabled();
  expect(button).toHaveAccessibleDescription(/无需重复测试/);
  expect(t.calls).toEqual([]);
  return;
 }
 expect(button).toHaveAccessibleDescription(/平台承担测试费用.*经营动作.*不执行任何业务工具/);
 await t.user.click(button);
 await waitFor(()=>expect(t.calls.map(c=>c.method)).toEqual(["GET","POST"]));
 expect(t.calls[1].body).toMatchObject({ability});
});

it("skips current text across categories and checks only pending vision with the single platform button",async()=>{
 const t=enterpriseOpenAI("account");
 Object.assign(t.row,{textProvider:{currency:"USD",maxCostMicros:10000}});
 const old=t.fetch.getMockImplementation()!;
 t.fetch.mockImplementation(async(url,init={})=>{
  if(!url.includes("/abilities?")||!url.includes(t.model))return old(url,init);
  return Response.json({...imageScope,...t.target,revision:"NONE",text:true,textVerified:true,
   abilities:[{ability:"vision",verified:false,organizations:[],currency:"USD",inputText:1000000,outputText:4500000}]});
 });
 t.quote.mockImplementation(async()=>t.reply({...t.target,status:"ready",offer:t.offer,ability:"vision"}));
 t.post.mockImplementation(async key=>t.reply({...t.result,ability:"vision"},key));
 t.mount();await t.select();
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(button).toHaveAccessibleDescription(/识别 1 张测试图/);
 expect(screen.queryByRole("button",{name:/测试看图/})).toBeNull();
 await t.user.click(button);
 await waitFor(()=>expect(t.calls.map(c=>c.method)).toEqual(["GET","POST"]));
 expect(t.calls[1].body).toMatchObject({ability:"vision"});
});

it("opens verified vision for just the chosen enterprise without granting text or retesting",async()=>{
 const t=enterpriseOpenAI("account");
 Object.assign(t.row,{textProvider:{currency:"USD",maxCostMicros:10000}});
 const old=t.fetch.getMockImplementation()!;
 let published=false;
 const view=()=>Response.json({...imageScope,...t.target,availableOrganizations:[tenant],revision:published?"saved":"NONE",text:false,
  abilities:[{ability:"vision",verified:true,proof:"verified-vision",organizations:published?[tenant]:[],currency:"USD",inputText:1000000,outputText:4500000}]});
 t.fetch.mockImplementation(async(url,init={})=>{
  if(url.includes("/abilities?")&&url.includes(t.model))return view();
  if(url.endsWith("/abilities/publish")){
   expect(JSON.parse(String(init.body))).toEqual({ability:"vision",model:t.model,expectedMemberId:member,expectedRevision:"NONE",
    expectedProof:"verified-vision",expectedModelVersion:t.target.modelVersion,expectedCredentialRevision:t.target.credentialRevision,organizations:[tenant]});
   published=true;
   return view();
  }
  return old(url,init);
 });
 t.mount();await t.select();
 await t.user.click(await screen.findByRole("button",{name:/看图理解.*设置开放企业/}));
 await t.user.click(screen.getByRole("checkbox",{name:new RegExp(tenant)}));
 await t.user.click(screen.getByRole("button",{name:"保存开放范围"}));
 expect(await screen.findByRole("button",{name:/看图理解.*调整开放企业/})).toBeVisible();
 expect(await screen.findByText(/已开放的企业.*图片理解.*选用/)).toBeVisible();
 expect(t.calls).toEqual([]);
 expect(published).toBe(true);
});

it("allows an explicit image test with missing platform FX, but stops both abilities after a billed overrun",async()=>{
 const t=enterpriseOpenAI("account");
 Object.assign(t.row,{textProvider:{currency:"USD",maxCostMicros:10000}});
 const old=t.fetch.getMockImplementation()!;
 let stopped=false;
 t.fetch.mockImplementation(async(url,init={})=>{
  if(!url.includes("/abilities?")||!url.includes(t.model))return old(url,init);
  return Response.json({...imageScope,...t.target,availableOrganizations:[tenant],revision:"NONE",text:false,
   abilities:["generation","editing"].map(ability=>({ability,...imageRate,organizations:[],verified:!stopped&&ability==="generation",proof:stopped||ability!=="generation"?undefined:"proof-"+ability,
    publicationBlocked:true,reason:stopped?"image-spend-stopped":"image-fx-unavailable"}))});
 });
 t.quote.mockImplementation(async()=>t.reply({...t.target,status:"ready",offer:t.offer,ability:"editing"}));
 t.post.mockImplementation(async key=>{
  stopped=true;
  return t.reply({...t.target,ability:"editing",costMicros:100001,currency:"USD",status:"failed",reason:"probe_image_budget_exceeded"},key);
 });
 t.mount();await t.select();
 const edit=await screen.findByRole("button",{name:"测试模型"});
 expect(edit).toBeEnabled();
 expect(edit).toHaveAccessibleDescription(/1024×1024.*low/);
 expect(screen.getAllByText(/每百万 token.*文字输入 US\$1\.25.*图片输入 US\$5.*图片输出 US\$20/)).toHaveLength(2);
 expect(screen.getAllByText(/汇率.*70 点/)).toHaveLength(2);
 expect(screen.queryByRole("button",{name:/开放企业/})).toBeNull();
 expect(t.calls).toHaveLength(0);
 await t.user.click(edit);
 expect(await screen.findByText(/测试失败.*超.*US\$0\.100001/)).toBeVisible();
 await waitFor(()=>expect(screen.getAllByText(/该账号.*暂停/).length).toBeGreaterThanOrEqual(2));
 expect(edit).toBeDisabled();
 expect(edit).toHaveAccessibleDescription(/图片生成.*暂停.*图片编辑.*暂停/);
 expect(t.calls.map(c=>c.method)).toEqual(["GET","POST"]);
 expect(t.publish).not.toHaveBeenCalled();
});

it("preserves a reference cost on a failed media result without a budget overrun",async()=>{
 const t=enterpriseOpenAI("account");
 Object.assign(t.row,{textProvider:{currency:"USD",maxCostMicros:10000}});
 const old=t.fetch.getMockImplementation()!;
 const stopped=false;
 t.fetch.mockImplementation(async(url,init={})=>{
  if(!url.includes("/abilities?")||!url.includes(t.model))return old(url,init);
  return Response.json({...imageScope,...t.target,availableOrganizations:[tenant],revision:"NONE",text:false,
   abilities:["generation","editing"].map(ability=>({ability,...imageRate,organizations:[],verified:!stopped&&ability==="generation",proof:stopped||ability!=="generation"?undefined:"proof-"+ability,
    publicationBlocked:true,reason:stopped?"image-spend-stopped":"image-fx-unavailable"}))});
 });
 t.quote.mockImplementation(async()=>t.reply({...t.target,status:"ready",offer:t.offer,ability:"editing"}));
 t.post.mockImplementation(async key=>{

  return t.reply({...t.target,ability:"editing",costMicros:12000,currency:"USD",status:"failed",reason:"probe_reply_unverified"},key);
 });
 t.mount();await t.select();
 const edit=await screen.findByRole("button",{name:"测试模型"});
 expect(edit).toBeEnabled();
 expect(edit).toHaveAccessibleDescription(/1024×1024.*low/);
 expect(screen.getAllByText(/每百万 token.*文字输入 US\$1\.25.*图片输入 US\$5.*图片输出 US\$20/)).toHaveLength(2);
 expect(screen.getAllByText(/汇率.*70 点/)).toHaveLength(2);
 expect(screen.queryByRole("button",{name:/开放企业/})).toBeNull();
 expect(t.calls).toHaveLength(0);
 await t.user.click(edit);
 expect(await screen.findByText(/测试失败.*参考费 US\$0\.012000/)).toBeVisible();
 expect(t.calls.map(c=>c.method)).toEqual(["GET","POST"]);
 expect(t.publish).not.toHaveBeenCalled();
});

it("tests an enterprise image ability with its own key and exposes only the corresponding manual choice",async()=>{
 const t=setup("account","official-image");
 const client=new QueryClient();clients.push(client);
 const old=t.fetch.getMockImplementation()!;
 let verified=false;
 t.fetch.mockImplementation(async(url,init={})=>url.includes("/abilities?")?
  Response.json({...imageScope,...t.target,revision:"NONE",text:false,abilities:[{ability:"generation",verified,organizations:[],...imageRate}]}):old(url,init));
 t.quote.mockImplementation(async()=>t.reply({...t.target,status:"ready",offer:t.offer,ability:"generation"}));
 t.post.mockImplementation(async key=>{
  verified=true;
  return t.reply({...t.target,ability:"generation",images:1,costMicros:10250,currency:"USD",status:"verified"},key);
 });
 const connection={...t.row.connection,organizationId:scope.organizationId,
  registration:{...t.row.connection.registration,template:"openai-mini-v1" as const,organizationId:scope.organizationId}};
 render(<QueryClientProvider client={client}><EnterpriseTextModels scope={scope} member={member} connection={connection}
  provider={{currency:"USD",maxCostMicros:10000,revision:"v1",canRegister:true,
   models:[{model:t.target.model,version:t.target.modelVersion,credentialRevision,ready:false}]}}
  disabled={false} canSelect refresh={vi.fn()} register={vi.fn()}/></QueryClientProvider>);
 const test=await screen.findByRole("button",{name:"测试模型"});
 expect(test).toHaveAccessibleDescription(/1024×1024.*low/);
 expect(t.calls).toHaveLength(0);
 await t.user.click(test);
 const success=await screen.findByText(/测试成功.*图片生成已通过/);
 expect(success).toBeVisible();
 expect(sessionStorage.length).toBe(0);
 expect(success).not.toHaveTextContent(/参考费|费用|支付|US\$|¥|0\.010250/);
 expect(await screen.findByText(/本企业.*原创图案.*选用/)).toBeVisible();
 expect(screen.queryByRole("button",{name:/开放企业/})).toBeNull();
 expect(t.calls[1].body).toMatchObject({ability:"generation"});
 expect(t.fetch.mock.calls.every(([url])=>url.includes("/managed-channels/"))).toBe(true);
});

it("keeps generation and editing tests and grants separate for a non-text model",async()=>{
 const t=setupEnterpriseBailian("account");
 Object.assign(t.row,{textProvider:{currency:"CNY",maxCostMicros:70000}});
 const old=t.fetch.getMockImplementation()!;
 const context={organizationId:scope.organizationId,actorId:scope.userId,memberId:member};
 let verified=false,published=false;
 const view=()=>Response.json({...context,...t.target,availableOrganizations:[tenant],revision:published?"rev1":"NONE",text:false,
  abilities:[{ability:"generation",verified:true,organizations:[],imageMicros:120000,currency:"CNY"},
   {ability:"editing",verified,organizations:published?[tenant]:[],imageMicros:120000,currency:"CNY",proof:verified?"proof-edit":undefined}]});
 t.fetch.mockImplementation(async(url,init={})=>{
  if(url.includes("/abilities?"))return view();
  if(url.endsWith("/abilities/publish")){
   const data=JSON.parse(String(init.body));
   expect(data).toEqual({ability:"editing",model:t.model,expectedMemberId:member,expectedRevision:"NONE",expectedProof:"proof-edit",
    expectedModelVersion:t.target.modelVersion,expectedCredentialRevision:"2",organizations:[tenant]});
   published=true;
   return view();
  }
  return old(url,init);
 });
 t.quote.mockImplementation(async()=>t.reply({...t.target,status:"ready",offer:t.offer,ability:"editing"}));
 t.post.mockImplementation(async key=>{
  verified=true;
  return t.reply({...t.target,ability:"editing",images:1,costMicros:120000,currency:"CNY",status:"verified"},key);
 });
 t.mount();
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(button).toHaveAccessibleDescription(/编辑 1 张测试图/);
 expect(button).not.toHaveAccessibleDescription(/回复 OK/);
 expect(screen.queryByRole("button",{name:/开放企业/})).toBeNull();
 expect(t.calls).toHaveLength(0);
 await t.user.click(button);
 expect(await screen.findByText(/测试成功.*编辑/)).toBeVisible();
 expect(t.calls).toHaveLength(2);
 expect(t.calls[1].body).toMatchObject({ability:"editing"});
 expect(t.fetch.mock.calls.some(([url])=>url.includes("ability=editing"))).toBe(true);
 await t.user.click(await screen.findByRole("button",{name:/图片编辑.*设置开放企业/}));
 await t.user.click(screen.getByRole("checkbox",{name:new RegExp(tenant)}));
 await t.user.click(screen.getByRole("button",{name:"保存开放范围"}));
 expect(await screen.findByRole("button",{name:/图片编辑.*调整开放企业/})).toBeVisible();
 expect(screen.queryByRole("button",{name:/图片生成.*开放企业/})).toBeNull();
 expect(published).toBe(true);
 expect(singleModelHeader(t.model)).not.toHaveTextContent("待测试");
 expect(screen.getByText(/商品图.*选用/)).toBeVisible();
});
it.each(["blocked","withdraw","renew"])("prevents an out-of-date image grant from being shown as live: %s",async action=>{
 const t=setupEnterpriseBailian("account");
 Object.assign(t.row,{textProvider:{currency:"CNY",maxCostMicros:70000}});
 const old=t.fetch.getMockImplementation()!,blocked=action!=="renew";
 let saved=false;
 const view=()=>Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:member,...t.target,
  availableOrganizations:[tenant],revision:saved?"new":"old",text:false,
  abilities:[{ability:"generation",verified:true,imageMicros:120000,currency:"CNY",proof:"updated-proof",
   publicationBlocked:blocked||undefined,stale:!saved&&action!=="blocked"||undefined,
   organizations:action==="blocked"||saved&&action==="withdraw"?[]:[tenant]}]});
 t.fetch.mockImplementation(async(url,init={})=>{
  if(url.includes("/abilities?"))return view();
  if(url.endsWith("/abilities/publish")){
   const input=JSON.parse(String(init.body));
   expect(input).toMatchObject({expectedRevision:"old",ability:"generation",expectedProof:"updated-proof",organizations:blocked?[]:[tenant]});
   saved=true;
   return view();
  }
  return old(url,init);
 });
 t.mount();
 expect(await screen.findByRole("button",{name:"测试模型"})).toBeDisabled();
 if(blocked)expect(screen.getByText(/尚未设置.*业务.*上限/)).toBeVisible();
 expect(screen.queryByText(/已设置开放 1 家/)).toBeNull();
 if(action==="blocked"){
  expect(screen.queryByRole("button",{name:/开放企业/})).toBeNull();
  return;
 }
 expect(screen.getByText(/开放范围已失效/)).toBeVisible();
 await t.user.click(screen.getByRole("button",{name:/调整开放企业/}));
 const save=screen.getByRole("button",{name:"保存开放范围"});
 if(blocked){
  expect(save).toBeDisabled();
  await t.user.click(screen.getByRole("checkbox",{name:new RegExp(tenant)}));
 }
 expect(save).toBeEnabled();
 await t.user.click(save);
 expect(await screen.findByText(/开放范围已保存/)).toBeVisible();
 expect(saved).toBe(true);
 if(!blocked)expect(await screen.findByText(/已设置开放 1 家/)).toBeVisible();
 expect(screen.queryByText(/开放范围已失效/)).toBeNull();
 expect(t.calls).toHaveLength(0);
});

it("retains a passed platform image test and withdrawal while its reference price is pending, then rechecks only that ability",async()=>{
 const t=setupEnterpriseBailian("account");
 Object.assign(t.row,{textProvider:{currency:"CNY",maxCostMicros:70000},pendingAbilityPrices:[{model:t.model,modelVersion:t.target.modelVersion,abilities:["generation"]}]});
 const old=t.fetch.getMockImplementation()!;
 const online=vi.spyOn(navigator,"onLine","get").mockReturnValue(false);
 const recover=vi.fn();
 t.fetch.mockImplementation(async(url,init={})=>{
  if(!url.includes("/abilities?"))return old(url,init);
  const query=new URL(url,"http://localhost").searchParams;
  if(query.has("recover")){
   recover(query.get("recover"),init.method);
   Object.assign(t.row,{pendingAbilityPrices:undefined});
   return Response.json({...imageScope,...t.target,ability:"generation",status:"current"});
  }
  return Response.json({...imageScope,...t.target,revision:"v1",text:false,availableOrganizations:[tenant],
   abilities:[{ability:"generation",organizations:[tenant],...recover.mock.calls.length?
    {verified:true,proof:"proof",imageMicros:120000,currency:"CNY"}:{verified:false,stale:true,pricePending:true,reason:"price-missing"}}]});
 });
 try{
  t.mount();
  expect(await screen.findByText(/测试通过.*待.*参考价/)).toBeVisible();
  expect(screen.getByText(/已保留 1 家企业的开放范围/)).toBeVisible();
  expect(screen.getByRole("button",{name:"测试模型"})).toBeDisabled();
  const edit=screen.getByRole("button",{name:/调整开放企业/});
  await waitFor(()=>expect(edit).toBeEnabled());
  await t.user.click(edit);
  expect(screen.getByText(/仅可收回/)).toBeVisible();
  vi.useFakeTimers();
  online.mockReturnValue(true);
  await act(async()=>{window.dispatchEvent(new Event("online"));await vi.advanceTimersByTimeAsync(500)});
  expect(recover).not.toHaveBeenCalled();
  vi.useRealTimers();
  await t.user.click(within(screen.getByRole("dialog")).getByRole("button",{name:/关闭/}));
  expect(await screen.findByText(/¥0\.12 \/ 张/)).toBeVisible();
  expect(recover.mock.calls).toEqual([["generation","GET"]]);
  expect(t.calls).toHaveLength(0);expect(t.publish).not.toHaveBeenCalled();
 }finally{vi.useRealTimers();online.mockRestore()}
});

it("checks only the original image receipt when the result is unknown and live pricing disappears",async()=>{
 const t=setupEnterpriseBailian("account");
 Object.assign(t.row,{textProvider:{currency:"CNY",maxCostMicros:70000}});
 const old=t.fetch.getMockImplementation()!;
 let unavailable=false;
 t.fetch.mockImplementation(async(url,init={})=>{
  if(!url.includes("/abilities?"))return old(url,init);
  return Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:member,...t.target,revision:"NONE",text:false,
   abilities:[{ability:"generation",verified:false,organizations:[],...unavailable?{reason:"price-missing"}:{imageMicros:120000,currency:"CNY"}}]});
 });
 t.quote.mockImplementation(async()=>t.reply({...t.target,status:"ready",offer:t.offer,ability:"generation"}));
 t.post.mockImplementation(async key=>{
  unavailable=true;
  return t.reply({...t.target,ability:"generation",status:"unknown"},key);
 });
 t.read.mockImplementation(async key=>t.reply({...t.target,ability:"generation",status:"verified",images:1,currency:"CNY",costMicros:120000},key));
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 expect(await screen.findByText("暂不可测试")).toBeVisible();
 const check=await screen.findByRole("button",{name:"查看测试结果"});
 await waitFor(()=>expect(check).toBeEnabled());
 await t.user.click(check);
 expect(await screen.findByText(/测试成功.*图片生成/)).toBeVisible();
 expect(t.calls.map(call=>call.method)).toEqual(["GET","POST","GET"]);
 expect(t.calls[2].key).toBe(t.calls[1].key);
 expect(screen.getByRole("button",{name:"测试模型"})).toBeDisabled();
});
function setupEnterpriseBailian(entry:"overview"|"account",canWrite=true){
 const model="qwen-future-47",t=setup(entry,model,true,canWrite);
 Object.assign(t.list,{bailianEnterpriseOrganizations:[tenant]});
 Object.assign(t.row,{bailianEnterpriseText:true});
 if(!("bailianChatDrafts" in t.row))throw Error("Missing test model");
 if(!canWrite)t.row.bailianChatDrafts.canRegister=false;
 const price={platformConnectionId:connectionId,region:"cn-beijing",serviceType:"standard-sync",id:"price-id",version:"v2",provider:"qwen",
  channel:"platform-bailian-text-setup-v1",model,currency:"CNY",usageVersion:"reference-text-totals-v1",sourceUrl:"https://help.aliyun.com/",
  verifiedAt,effectiveFrom:verifiedAt,effectiveUntil,rates:{inputText:1500000,outputText:6000000,cachedInputText:0,inputImage:0,outputImage:0,cachedInputImage:0}};
 function link(orgs:string[]=[],verified=true){
  const publication={connectionId,priceId:"",organizations:[],textModels:[
   {model,version:"publication-model-v2",publicationVersion:"pub-v3",priceId:price.id,organizations:orgs}]};
  Object.assign(t.row,{revision:"pub-v3",publication,verifiedTextModels:verified?[model]:[]});
  t.prices.mockImplementation(()=>currentPrice({...t.target,...automatic,priceId:price.id,priceVersion:price.version},[price]));
  return publication;
 }
 t.post.mockImplementation(async key=>{
  link();
  return t.reply({...t.result,response:"OK",enterprisePrice:"automatic"},key);
 });
 t.publish.mockImplementation(async(key,body)=>{
  const orgs=(body as {textModel:{organizations:string[]}}).textModel.organizations;
  return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:key,revision:"pub-v4",result:link(orgs)});
 });
 return {...t,model,link,price,registry:t.row.bailianChatDrafts};
}

it.each(["overview","account"] as const)("links a tested Beijing model and grants access only with an explicit selection on %s",async entry=>{
 const t=setupEnterpriseBailian(entry);
 t.mount();
 const test=await screen.findByRole("button",{name:"测试模型"});
 expect(test).toHaveAccessibleDescription(/回复 OK/);
 expect(test).toHaveAccessibleDescription(/平台承担测试费用.*单次预算 ¥0\.07/);
 expect(screen.queryByText(/完成型号登记后再设置价格/)).toBeNull();
 expect(screen.queryByRole("button",{name:"设置开放企业"})).toBeNull();
 await t.user.click(test);
 const open=await screen.findByRole("button",{name:"设置开放企业"});
 expect(screen.getByText(/测试成功/)).toBeVisible();
 expect(screen.queryByRole("link",{name:"价格与企业开放"})).toBeNull();
 if(entry==="account")expect(screen.queryByText("连接未测试")).toBeNull();
 if(entry==="account")expect(singleModelHeader(t.model)).toBeVisible();
 else expect(screen.getAllByRole("button",{name:new RegExp(t.model)})).toHaveLength(1);
 expect(t.publish).not.toHaveBeenCalled();
 await t.user.click(open);
 expect(screen.queryByRole("checkbox",{name:/outside-scope/})).toBeNull();
 await t.user.click(screen.getByRole("checkbox",{name:/org-target/}));
 await t.user.click(screen.getByRole("button",{name:"保存开放范围"}));
 await waitFor(()=>expect(t.publish).toHaveBeenCalledTimes(1));
 expect(t.publish.mock.calls[0][1]).toEqual({expectedMemberId:member,expectedRevision:"pub-v3",expectedConnectionRevision:credentialRevision,
  channel:{connectionId,priceId:"",organizations:[]},textModel:{model:t.model,priceId:t.price.id,organizations:[tenant]}});
 await screen.findByRole("button",{name:"调整开放企业"});
 // This account has no capability metadata. The quote must still prevent a duplicate charge.
 t.quote.mockImplementationOnce(async()=>t.reply({...t.target,status:"unavailable",reason:"already-verified"}));
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 expect(await screen.findByText(/仍有效.*已跳过/)).toBeVisible();
 expect(t.post).toHaveBeenCalledOnce();
 expect(t.calls.map(c=>c.method)).toEqual(["GET","POST","GET"]);
});

it("can withdraw access to a Beijing model after expiry without re-testing or changing its price",async()=>{
 const t=setupEnterpriseBailian("account");
 t.link([tenant],false);
 t.price.effectiveUntil="2026-01-02T00:00:00Z";
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:"调整开放企业"}));
 await t.user.click(screen.getByRole("checkbox",{name:/org-target/}));
 await t.user.click(screen.getByRole("button",{name:"保存开放范围"}));
 await waitFor(()=>expect(t.publish).toHaveBeenCalledTimes(1));
 expect(t.publish.mock.calls[0][1]).toMatchObject({textModel:{priceId:t.price.id,organizations:[]}});
 expect(t.calls).toHaveLength(0);
});

it.each(["overview","account"] as const)("retests a unified Beijing registration after rotation without carrying over the prior key on %s",async entry=>{
 const t=setupEnterpriseBailian(entry),key=crypto.randomUUID();
 Object.assign(t.row,{textProvider:{currency:"CNY",maxCostMicros:70000}});
 t.registry.models[0].credentialRevision="1";
 t.link([],false);
 t.prices.mockImplementation(()=>currentPrice({...t.target,...automatic,credentialRevision:"1",priceId:t.price.id,priceVersion:t.price.version},[t.price]));
 const previous=JSON.stringify(["platform-text-test",scope.organizationId,scope.userId,member,connectionId,"1",t.model,t.target.modelVersion]);
 localStorage.setItem(previous,key);
 t.mount();
 const test=await screen.findByRole("button",{name:"测试模型"});
 expect(test).toBeEnabled();
 expect(screen.getByRole("button",{name:"设置开放企业"})).toBeDisabled();
 expect(t.calls).toHaveLength(0);
 await t.user.click(test);
 await waitFor(()=>expect(screen.getByRole("button",{name:"设置开放企业"})).toBeEnabled());
 expect(t.calls.map(c=>c.method)).toEqual(["GET","POST"]);
 expect(t.calls[1].body).toMatchObject({model:t.model,modelVersion:t.target.modelVersion,credentialRevision});
 expect(t.calls[1].key).not.toBe(key);
 expect(localStorage.getItem(previous)).toBe(key);
 expect(t.publish).not.toHaveBeenCalled();
});

it.each(["stale","read-only","untested","wrong-price"] as const)("never grants a Beijing account from a %s row",async state=>{
 const t=setupEnterpriseBailian("overview",state!=="read-only");
 t.link([],state!=="untested");
 if(state==="stale")t.registry.models[0].credentialRevision="1";
 if(state==="wrong-price")t.prices.mockImplementation(()=>currentPrice({...t.target,...automatic,priceId:t.price.id,priceVersion:"stale"},[t.price]));
 t.mount();
 await screen.findByRole("heading",{name:t.model});
 const access=screen.queryByRole("button",{name:"设置开放企业"});
 if(access)expect(access).toBeDisabled();
 expect(screen.queryByRole("button",{name:"补参考价"})).toBeNull();
 expect(t.publish).not.toHaveBeenCalled();
});
function currentPrice(source:object|undefined,prices:object[]=[],fx:object[]=[]){
 return Response.json({status:"READY",preview:null,revision:{id:"r2",scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},
  parent:"r1",schemaVersion:1,digest:"digest",actorId:"admin",publishedAt:verifiedAt,key:"key",
  payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices,fx,automatic:source?[source]:[]}}}});
}

function enterpriseOpenAI(entry:"account"|"overview"){
 const model="future-text-2028",t=setup(entry,model);
 if(!("registeredText" in t.row))throw Error("Expected a registered text model");
 const registry={...t.row.registeredText,enterpriseOrganizations:[tenant]};
 Object.assign(t.list,{openAIResponsesOrganizations:["outside-scope"]});
 Object.assign(t.row,{registeredText:registry,publication:{connectionId,priceId:"fixed-mini",organizations:["fixed-organization"]}});
 const price={platformConnectionId:connectionId,region:"global",serviceType:"standard-sync",id:"auto-openai",version:"price-v2",provider:"openai",
  channel:"openai-direct",model,currency:"USD",usageVersion:"openai-text-v1",sourceUrl:"https://developers.openai.com/api/docs/pricing.md",
  verifiedAt,effectiveFrom:verifiedAt,effectiveUntil,rates:{inputText:1000000,outputText:4500000,cachedInputText:75000,inputImage:0,outputImage:0,cachedInputImage:0}};
 const fx=[{currency:"USD",version:"fx-v1",cnyMicrosPerCurrencyUnit:7000000,rateDate:"2026-01-01",verifiedAt,effectiveFrom:verifiedAt,effectiveUntil,
  sourceUrl:"https://example.invalid/fx"}];
 const source={...t.target,...automatic,modelVersion:"linked-v2",priceId:price.id,priceVersion:price.version,
  openAIProtocol:"platform-openai-responses-text-v1",openAISnapshot:model+"-2028-01-02"};
 function link(organizations:string[]=[],verified=true){
  registry.revision="registered-head";
  Object.assign(registry.models[0],{priceId:price.id,version:source.modelVersion,organizations});
  Object.assign(t.row,{verifiedTextModels:verified?[model]:[]});
  t.prices.mockImplementation(()=>currentPrice(source,[price],fx));
 }
 t.post.mockImplementation(async key=>{link();return t.reply({...t.result,response:"OK",enterprisePrice:"automatic"},key)});
 t.publish.mockImplementation(async(key,body)=>{
  link((body as {textModel:{organizations:string[]}}).textModel.organizations);
  return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:key,revision:"next-head",registeredText:true,credentialRevision,
   result:{connectionId,organizations:[],priceId:"",textModels:registry.models}});
 });
 const select=()=>screen.findByRole("button",{name:new RegExp(model)}).then(button=>t.user.click(button));
 return {...t,registry,model,source,price,fx,select,link};
}

function enterprisePreset(entry:"overview"|"account"){
 const t=enterpriseOpenAI(entry);
 const template="moonshot-cn-chat-v1";
 Object.assign(t.row.connection,{baseUrl:"https://api.moonshot.cn/v1",provider:"moonshot",channel:template,region:"cn"});
 Object.assign(t.row.connection.registration,{template,name:"Kimi"});
 Reflect.deleteProperty(t.row,"publication");
 Object.assign(t.row,{textProvider:{currency:"CNY",maxCostMicros:70000},services:{text:"organizations"}});
 Object.assign(t.price,{provider:"moonshot",region:"cn",currency:"CNY",channel:template,usageVersion:"reference-text-totals-v1"});
 Reflect.deleteProperty(t.source,"openAIProtocol");Reflect.deleteProperty(t.source,"openAISnapshot");
 Object.assign(t.source,{presetProtocol:"platform-text-preset-v1"});
 Object.assign(t.result,{currency:"CNY"});
 return t;
}

it("permits withdrawal without reopening the directory when preset access expires",async()=>{
 const t=enterprisePreset("account");
 t.link([tenant],false);Reflect.deleteProperty(t.row,"textProvider");
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:"调整开放企业"}));
 expect(screen.getByRole("checkbox",{name:/org-target/})).toBeChecked();
 await t.user.click(screen.getByRole("checkbox",{name:/org-target/}));
 await t.user.click(screen.getByRole("button",{name:"保存开放范围"}));
 await waitFor(()=>expect(t.publish).toHaveBeenCalledOnce());
 expect(t.fetch.mock.calls.some(([url])=>url.includes("directory")||url.includes("/text-test"))).toBe(false);
});

it.each(["overview","account"] as const)("tests a catalog preset manually, then grants only the selected enterprise on %s",async entry=>{
 const t=enterprisePreset(entry);
 t.mount();
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(t.calls).toEqual([]);
 expect(button).toHaveAccessibleDescription(/回复 OK/);
 expect(button).not.toHaveAccessibleDescription(/JSON|reply/);
 const selection=()=>entry==="account"?singleModelHeader(t.model):
  screen.getByRole("button",{pressed:true,name:new RegExp(t.model)});
 expect(selection()).toHaveTextContent("待测试");
 await t.user.click(button);
 const grant=await screen.findByRole("button",{name:"设置开放企业"});
 expect(selection()).toHaveTextContent("已通过测试");
 expect(screen.getByText(/测试成功/)).toBeVisible();
 expect(screen.getByText(/自动跟随官方参考价/)).toBeVisible();
 expect(t.publish).not.toHaveBeenCalled();
 await t.user.click(grant);
 expect(screen.queryByRole("checkbox",{name:/outside-scope/})).toBeNull();
 await t.user.click(screen.getByRole("checkbox",{name:/org-target/}));
 await t.user.click(screen.getByRole("button",{name:"保存开放范围"}));
 await screen.findByRole("button",{name:"调整开放企业"});
 expect(t.publish.mock.calls[0][1]).toEqual({expectedMemberId:member,expectedRevision:"registered-head",expectedConnectionRevision:credentialRevision,
  registeredText:true,channel:{connectionId,priceId:"",organizations:[]},textModel:{model:t.model,priceId:t.price.id,organizations:[tenant]}});
 expect(t.post).toHaveBeenCalledTimes(1);
});

it.each(["overview","account"] as const)("tests a registered OpenAI model once and grants only its verified scope on %s",async entry=>{
 const t=enterpriseOpenAI(entry);
 t.mount();await t.select();
 const test=screen.getByRole("button",{name:"测试模型"});
 expect(test).toHaveAccessibleDescription(/回复 OK/);
 expect(test).toHaveAccessibleDescription(/平台承担测试费用.*单次预算 US\$0\.01/);
 expect(screen.queryByRole("button",{name:/补参考价|核对用量|价格与企业开放/})).toBeNull();
 await t.user.click(test);
 const grant=await screen.findByRole("button",{name:"设置开放企业"});
 expect(screen.getByText(/测试成功/)).toBeVisible();
 expect(screen.getByText(/缓存输入.*0\.075/)).toBeVisible();
 expect(screen.getByText(/开放后.*设为默认文本模型.*按业务选用.*实际用量扣点/)).toBeVisible();
 expect(t.publish).not.toHaveBeenCalled();
 await t.user.click(grant);
 expect(screen.queryByRole("checkbox",{name:/outside-scope|fixed-organization/})).toBeNull();
 await t.user.click(screen.getByRole("checkbox",{name:/org-target/}));
 await t.user.click(screen.getByRole("button",{name:"保存开放范围"}));
 await screen.findByRole("button",{name:"调整开放企业"});
 expect(t.publish.mock.calls[0][1]).toEqual({expectedMemberId:member,expectedRevision:"registered-head",expectedConnectionRevision:credentialRevision,
  registeredText:true,channel:{connectionId,priceId:"",organizations:[]},textModel:{model:t.model,priceId:t.price.id,organizations:[tenant]}});
 expect(t.post).toHaveBeenCalledTimes(1);
 await t.user.click(screen.getByRole("button",{name:new RegExp(mini)}));
 expect(screen.getByRole("button",{name:"测试模型"})).toHaveAccessibleDescription(/回复 OK/);
 expect(screen.queryByText(/自动参考价未生效/)).toBeNull();
});

it.each(["overview","account"] as const)("explains a missing rate and never suggests retesting or silently granting from %s",async entry=>{
 const t=enterpriseOpenAI(entry);
 t.link();t.fx.length=0;
 t.mount();await t.select();
 const open=await screen.findByRole("button",{name:"设置开放企业"});
 expect(open).toBeDisabled();
 expect(screen.getByText(/缺少有效汇率.*核对后再开放/)).toBeVisible();
 expect(screen.getByRole("link",{name:"查看结算汇率"})).toHaveAttribute("href","/workbench/account/organization/platform-models?section=prices");
 expect(t.publish).not.toHaveBeenCalled();
 expect(t.calls).toHaveLength(0);
});

it.each(["unverified","legacy-price","no-fx","stale-model","no-tenant","channel-deactivated"])("allows only withdrawal of an existing OpenAI enterprise grant when %s",async issue=>{
 const t=enterpriseOpenAI("account");t.link([tenant],issue!=="unverified");
 if(issue==="no-tenant")t.registry.enterpriseOrganizations=[];
 if(issue==="channel-deactivated")Reflect.deleteProperty(t.registry,"enterpriseOrganizations");
 if(issue==="no-fx")t.fx.length=0;
 if(issue==="stale-model")t.source.modelVersion="prior";
 if(issue==="legacy-price"){
  t.price.usageVersion="reference-text-totals-v1";
  Object.assign(t.source,{openAIProtocol:undefined,openAISnapshot:undefined});
 }
 t.mount();await t.select();
 if(issue==="stale-model")expect(screen.getByRole("button",{pressed:true,name:new RegExp(t.model)})).toHaveTextContent("待重新测试");
 await t.user.click(screen.getByRole("button",{name:"调整开放企业"}));
 const save=screen.getByRole("button",{name:"保存开放范围"});
 expect(save).toBeDisabled();
 await t.user.click(screen.getByRole("checkbox",{name:/org-target/}));
 await t.user.click(save);
 await waitFor(()=>expect(t.publish).toHaveBeenCalledTimes(1));
 expect(t.publish.mock.calls[0][1]).toMatchObject({registeredText:true,textModel:{priceId:t.price.id,organizations:[]}});
 expect(t.post).not.toHaveBeenCalled();
});

it("keeps the text receipt visible when a vision-capable model gets a new price revision",async()=>{
 const t=enterpriseOpenAI("account");
 Object.assign(t.row,{textProvider:{currency:"USD",maxCostMicros:10000}});
 const base=t.fetch.getMockImplementation()!;
 t.fetch.mockImplementation(async(url,init={})=>{
  if(!url.includes("/abilities?"))return base(url,init);
  const model=new URL(url,"https://example.invalid").searchParams.get("model");
  return Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:member,connectionId,model,
   modelVersion:model===mini?"channel-v1":t.registry.models[0].version,credentialRevision,revision:"NONE",text:true,
   abilities:[{ability:"vision",verified:false,organizations:[],currency:"USD",inputText:1000000,outputText:4500000}]});
 });
 t.mount();await t.select();
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 await screen.findByRole("button",{name:"设置开放企业"});
 await waitFor(()=>expect(screen.getByRole("button",{name:"测试模型"})).toBeEnabled());
 expect(screen.getByText(/测试成功/)).toBeVisible();
 expect(t.post).toHaveBeenCalledOnce();
});

it("recovers the original registered OpenAI test after the automatic price advanced the model version",async()=>{
 const t=enterpriseOpenAI("overview"),key=crypto.randomUUID();
 t.link();
 Object.assign(t.source,{openAISnapshot:undefined});
 localStorage.setItem(JSON.stringify(["platform-text-test",scope.organizationId,scope.userId,member,connectionId,credentialRevision,t.model,t.target.modelVersion]),key);
 t.read.mockImplementation(async k=>t.reply({...t.result,response:"OK"},k));
 t.mount();await t.select();
 await t.user.click(screen.getByRole("button",{name:"查看测试结果"}));
 await screen.findByText(/测试成功.*OK/);
 await waitFor(()=>expect(screen.getByRole("button",{name:"设置开放企业"})).toBeEnabled());
 expect(t.read).toHaveBeenCalledWith(key);expect(t.post).not.toHaveBeenCalled();
});

it("keeps the previous manual price workflow for registered OpenAI models",async()=>{
 const t=enterpriseOpenAI("overview");t.link([],false);
 t.price.usageVersion="reference-text-totals-v1";
 t.prices.mockImplementation(()=>currentPrice(undefined,[t.price],t.fx));t.mount();await t.select();
 expect(await screen.findByRole("button",{name:"核对用量"})).toBeVisible();
 expect(screen.getByRole("button",{name:"选择开放企业"})).toBeDisabled();
 expect(screen.queryByRole("button",{name:"设置开放企业"})).toBeNull();
});

it.each(["overview","account"] as const)("refreshes linked prices on %s without losing success when publication changes the channel revision",async entry=>{
 const t=setup(entry,mini);
 const price={platformConnectionId:connectionId,region:"global",serviceType:"standard-sync",id:"p1",version:"v2",provider:"openai",
  channel:"openai-direct",model:mini,currency:"USD",usageVersion:"openai-text-v1",sourceUrl:"https://developers.openai.com/api/docs/pricing.md",
  verifiedAt,effectiveFrom:verifiedAt,effectiveUntil,rates:{inputText:750000,outputText:4500000,cachedInputText:75000,inputImage:0,outputImage:0,cachedInputImage:0}};
 t.post.mockImplementationOnce(async key=>{
  Object.assign(t.row,{revision:"channel-v2",publication:{connectionId,priceId:price.id,organizations:[]}});
  t.prices.mockImplementation(()=>currentPrice({...t.target,...automatic,priceId:price.id,priceVersion:price.version},[price]));
  return t.reply({...t.result,enterprisePrice:"automatic"},key);
 });
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 await screen.findByText(/输入 0\.75.*输出 4\.5/);
 expect(screen.getByText(/测试成功/)).toBeVisible();
 expect(screen.getAllByText(/自动跟随/).length).toBeGreaterThan(0);
 expect(t.post).toHaveBeenCalledTimes(1);expect(t.read).not.toHaveBeenCalled();
 expect(t.prices).toHaveBeenCalledTimes(2);
 expect(t.fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
});

it.each(["overview","account"] as const)("shows recovered draft prices only for the exact unapproved model on %s",async entry=>{
 const t=setup(entry,"qwen-draft",true);
 t.post.mockRejectedValueOnce(new Error("lost"));
 t.read.mockImplementationOnce(async key=>{
  t.prices.mockImplementation(()=>currentPrice({...t.target,...automatic,draft}));
  return t.reply(t.result,key);
 });
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 expect(await screen.findByText(/参考价草稿.*输入 1\.5.*输出 6/)).toBeVisible();
 expect(screen.getByText(/测试成功/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"选择开放企业"})).toBeNull();
 expect(t.post).toHaveBeenCalledTimes(1);
});

it.each([{credentialRevision:"1"},{modelVersion:"stale"},{draft:{...draft,effectiveUntil:"2026-01-02T00:00:00Z"}}])("hides expired or stale draft amounts %j",async mismatch=>{
 const t=setup("overview","qwen-draft",true);
 t.prices.mockImplementation(()=>currentPrice({...t.target,...automatic,draft,...mismatch}));t.mount();
 await screen.findByText(/草稿已失效|草稿已过期/);
 expect(screen.queryByText(/输入 1\.5/)).toBeNull();
 expect(t.post).not.toHaveBeenCalled();
});

it("does not offer a manual price when the Beijing automatic price is pending",async()=>{
 const t=setupEnterpriseBailian("account");
 t.post.mockImplementationOnce(async key=>t.reply({...t.result,response:"OK",enterprisePrice:"pending"},key));
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 expect(await screen.findByText(/测试成功/)).toBeVisible();
 expect(screen.queryByText(/手动补/)).toBeNull();
 expect(screen.queryByRole("button",{name:"设置开放企业"})).toBeNull();
});

it("keeps the successful reply and manual option when automatic pricing is pending",async()=>{
 const t=setup("overview",mini);
 t.post.mockImplementationOnce(async key=>t.reply({...t.result,enterprisePrice:"pending"},key));
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 await screen.findByText(/测试成功/);
 expect(screen.getByText(/参考价.*手动补/)).toBeVisible();
 expect(screen.getByRole("button",{name:"补参考价"})).toBeEnabled();
 expect(t.post).toHaveBeenCalledTimes(1);
});

it.each(["overview","account"] as const)("tests a saved Beijing draft on %s without enterprise pricing or a second confirmation",async entry=>{
 const model="qwen-future-47",t=setup(entry,model,true);t.mount();
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(button).toHaveAccessibleDescription(/回复 OK/);
 expect(t.calls).toHaveLength(0);
 await t.user.dblClick(button);
 expect(await screen.findByText(/测试成功/)).toHaveTextContent("收到");
 expect(screen.queryByRole("dialog")).toBeNull();
 const key=t.calls[0].key;
 expect(key).toMatch(/^[a-f0-9-]{36}$/);
 expect(t.calls).toEqual([{method:"GET",key,member,model},{method:"POST",key,member,model:null,body:{model,modelVersion:"saved-v1",
  credentialRevision,expectedMemberId:member,offerId:t.offer.id,quoteToken:t.offer.quoteToken}}]);
 await t.user.click(button);
 await waitFor(()=>expect(t.post).toHaveBeenCalledTimes(2));
 expect(t.calls[2].key).not.toBe(key);
});

it("keeps a lost text-test receipt across remounts and never repeats an uncertain POST",async()=>{
 const t=setup("overview",mini);
 t.post.mockRejectedValueOnce(new Error("lost"));
 const page=t.mount();
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(button).toHaveAccessibleDescription(/回复 OK/);
 await t.user.click(button);
 await screen.findByText(/待核实/);
 page.unmount();t.mount();
 const review=await screen.findByRole("button",{name:/查看测试结果/});
 t.read.mockImplementationOnce(async key=>t.reply({...t.result,response:"OK"},key));
 await t.user.click(review);
 expect(await screen.findByText(/测试成功.*OK/)).toBeVisible();
 expect(t.post).toHaveBeenCalledTimes(1);
 expect(t.quote).toHaveBeenCalledTimes(1);
 expect(new Set(t.calls.map(c=>c.key)).size).toBe(1);
});

it("recovers only the original receipt after a price association changes the Mini revision across reloads",async()=>{
 const t=setup("overview",mini);
 t.post.mockRejectedValueOnce(new Error("lost"));
 const page=t.mount();
 await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
 await screen.findByText(/待核实/);
 page.unmount();
 const other=[scope.organizationId,scope.userId,member,connectionId,credentialRevision,mini].map((_,index,identity)=>{
  const fields=[...identity];fields[index]+="-different";
  return JSON.stringify(["platform-text-test",...fields,t.target.modelVersion]);
 });
 for(const slot of other)localStorage.setItem(slot,crypto.randomUUID());
 t.row.revision="channel-v2";
 t.read.mockImplementationOnce(async key=>t.reply({...t.result,response:"OK"},key));
 t.mount();
 const button=await screen.findByRole("button",{name:"查看测试结果"});
 await t.user.click(button);
 await screen.findByText(/测试成功.*OK/);
 await waitFor(()=>expect(screen.getByRole("button",{name:"测试模型"})).toBeEnabled());
 expect(t.post).toHaveBeenCalledTimes(1);
 expect(t.quote).toHaveBeenCalledTimes(1);
 expect(new Set(t.calls.map(c=>c.key)).size).toBe(1);
 expect(localStorage.length).toBe(other.length);
 for(const slot of other)expect(localStorage.getItem(slot)).not.toBeNull();
});

it("only reads old Mini history; a new intentional test uses the separate universal route",async()=>{
 const old=crypto.randomUUID(),t=setup("account",mini);
 localStorage.setItem(JSON.stringify(["mini-test",scope.organizationId,scope.userId,member,connectionId,credentialRevision,mini]),old);
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:/查看.*历史.*结果/}));
 expect(t.calls).toHaveLength(0);
 const legacy=t.fetch.mock.calls.filter(([url])=>url.includes("/openai-fixed-mini-diagnostic"));
 expect(legacy).toHaveLength(1);expect(legacy[0][0]).toContain("requestKey="+old);
 expect(legacy[0][1]?.method??"GET").toBe("GET");
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 await screen.findByText(/测试成功/);
 expect(t.post).toHaveBeenCalledTimes(1);
});

it("rejects a changed model version and a missing price without posting or redisplaying raw provider data",async()=>{
 const model="future/model-v2",t=setup("account",model);t.mount();
 await t.user.click(await screen.findByRole("button",{name:new RegExp(model)}));
 const button=screen.getByRole("button",{name:"测试模型"});
 t.quote.mockImplementationOnce(async()=>t.reply({...t.target,status:"ready",modelVersion:"other",offer:{...t.offer,modelVersion:"other"}}));
 await t.user.click(button);
 await screen.findByText(/已变化.*未发送/);
 t.quote.mockImplementationOnce(async()=>t.reply({...t.target,status:"unavailable",reason:"price-missing"}));
 await t.user.click(button);
 await screen.findByText(/官方.*价格.*未发送/);
 t.quote.mockImplementationOnce(async()=>t.reply({...t.target,status:"unavailable",reason:"price-unavailable"}));
 await t.user.click(button);
 await screen.findByText(/暂时无法获取官方价格.*未发送/);
 expect(t.post).not.toHaveBeenCalled();
});

it("shows the same test cap for the Mini alias and does not send when the rate expires",async()=>{
 const model="gpt-5.4-mini",t=setup("account",model);t.mount();
 await t.user.click(await screen.findByRole("button",{name:/^gpt-5\.4-mini\s/}));
 const button=screen.getByRole("button",{name:"测试模型"});
 expect(button).toHaveAccessibleDescription(/回复 OK/);
 t.quote.mockImplementationOnce(async()=>t.reply({...t.target,status:"unavailable",reason:"price-expired"}));
 await t.user.click(button);
 await screen.findByText(/报价已失效.*未发送/);
 expect(t.post).not.toHaveBeenCalled();
});

it("does not submit an offer after a different account model is selected",async()=>{
 const model="fresh-v3",t=setup("account",model);
 let release!:(reply:Response)=>void;
 t.quote.mockImplementationOnce(()=>new Promise(resolve=>{release=resolve}));
 t.mount();
 await t.user.click(await screen.findByRole("button",{name:new RegExp(model)}));
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 await waitFor(()=>expect(t.quote).toHaveBeenCalledTimes(1));
 await t.user.click(screen.getByRole("button",{name:new RegExp(mini)}));
 release(t.reply({...t.target,status:"ready",offer:t.offer}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"测试模型"})).toHaveAccessibleDescription(/回复 OK/));
 expect(t.post).not.toHaveBeenCalled();
});

it("rejects a quote when the user has left the text tab, before writing an intent",async()=>{
 const t=setup("overview",mini);
 t.quote.mockImplementationOnce(async()=>{
  window.history.pushState(null,"","?serviceType=images");
  return t.reply({...t.target,status:"ready",offer:t.offer});
 });
 const before=window.location.href;
 try{
  t.mount();
  await t.user.click(await screen.findByRole("button",{name:"测试模型"}));
  await waitFor(()=>expect(screen.getByRole("button",{name:"测试模型"})).toBeEnabled());
  expect(t.post).not.toHaveBeenCalled();
  expect(localStorage.length).toBe(0);
 }finally{window.history.replaceState(null,"",before)}
});

it("does not offer test dispatch to a read-only operator",async()=>{
 const t=setup("overview",mini,false,false);t.mount();
 expect(await screen.findByRole("button",{name:"测试模型"})).toBeDisabled();
 expect(t.calls).toHaveLength(0);
});

it("accepts only the selected operation's preset and tariff dimensions",()=>{
 const base={...imageScope,model:"image-v1",modelVersion:"v1",connectionId,credentialRevision,revision:"NONE",text:false};
 const presetPrice={ability:"editing",currency:"USD",inputText:500000,inputImage:500000,outputText:3000000,outputImage:60000000};
 const valid={ability:"editing",verified:false,organizations:[],currency:"USD",presetPrice};
 const accepts=(extra:object)=>abilitiesReply.safeParse({...base,abilities:[{...valid,...extra}]}).success;
 expect(accepts({})).toBe(true);
 expect(accepts({presetPrice:{ability:"editing",currency:"USD",imageMicros:14000,inputImage:4000}})).toBe(true);
 for(const invalid of [{ability:"generation"},{ability:"vision"},{currency:"CNY"},{imageMicros:1},{imageTokens},
  {presetPrice:{...presetPrice,outputImage:undefined}},{presetPrice:{...presetPrice,imageMicros:1}}]){
  expect(accepts(invalid)).toBe(false);
 }
});

it.each([["siliconflow-cn-chat-v1",true],["grsai-product-image-v1",true],["grsai-product-image-v1",false]] as const)("tests the selected enterprise %s picture without offering a text test (rated=%s)",async(template,rated)=>{
 const t=setup("account","provider-image");
 const client=new QueryClient();clients.push(client);
 const old=t.fetch.getMockImplementation()!;
 const presetPrice={ability:"editing",currency:"CNY",imageMicros:180000};
 t.fetch.mockImplementation(async(url,init={})=>url.includes("/abilities?")?
  Response.json({...imageScope,...t.target,revision:"NONE",text:false,abilities:rated?[{ability:"editing",verified:false,organizations:[],currency:"CNY",presetPrice}]:[]}):old(url,init));
 const connection={...t.row.connection,organizationId:scope.organizationId,channel:template==="grsai-product-image-v1"?"grsai-product-image":template,
  provider:template==="grsai-product-image-v1"?"grsai":"siliconflow",registration:{...t.row.connection.registration,template,organizationId:scope.organizationId}};
 render(<QueryClientProvider client={client}><EnterpriseTextModels scope={scope} member={member} connection={connection}
  provider={{currency:"CNY",maxCostMicros:70000,revision:"v1",canRegister:true,
   models:[{model:t.target.model,version:t.target.modelVersion,credentialRevision,ready:false}]}}
  disabled={false} canSelect refresh={vi.fn()} register={vi.fn()}/></QueryClientProvider>);
 if(!rated){
  expect(await screen.findByText(/暂未确认可测试的能力/)).toBeVisible();
  expect(screen.queryByRole("button",{name:/^测试/})).toBeNull();
  expect(t.calls).toHaveLength(0);
  return;
 }
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(screen.getByText(/业务使用.*超过 ¥0\.70/)).toBeVisible();
 expect(button).toHaveAccessibleDescription(/编辑 1 张测试图/);
 expect(screen.getByText(/¥0\.18.*张/)).toBeVisible();
 if(template==="grsai-product-image-v1")expect(screen.getByText(/2 万积分.*1 元/)).toBeVisible();
 expect(button).not.toHaveAccessibleDescription(/回复 OK/);
 expect(t.calls).toHaveLength(0);
});

it("keeps an unclassified model off the text test path and refreshes categories from trusted detail evidence",async()=>{
 const t=enterpriseOpenAI("account");
 Object.assign(t.row,{textProvider:{currency:"USD",maxCostMicros:10000}});
 const old=t.fetch.getMockImplementation()!;
 let available=false,details=0;
 t.fetch.mockImplementation(async(url,init={})=>{
  if(!url.includes("/abilities?")||!url.includes(t.model))return old(url,init);
  details++;
  if(available)Object.assign(t.row,{modelAbilities:[{model:t.model,abilities:["generation","editing"]}]});
  return Response.json({...imageScope,...t.target,revision:"NONE",text:false,priceUnavailable:!available||undefined,
   abilities:available?["generation","editing"].map(ability=>({ability,verified:false,organizations:[],...imageRate})):[]});
 });
 t.mount();await t.select();
 expect(await screen.findByText(/暂时无法读取.*公开.*资料/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
 available=true;
 await t.user.click(screen.getByRole("button",{name:"重新读取参考价"}));
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(button).toBeEnabled();
 expect(button).toHaveAccessibleDescription(/生成 1 张测试图.*编辑 1 张测试图/);
 await waitFor(()=>expect(screen.getByRole("button",{name:"图片生成"})).toHaveTextContent("图片生成1"));
 expect(button).not.toHaveAccessibleDescription(/回复 OK/);
 expect(details).toEqual(2);
 expect(t.calls).toHaveLength(0);
});

it("recovers a pending generation despite a missing price sheet and keeps the result visible",async()=>{
 const t=enterpriseOpenAI("account"),key=crypto.randomUUID();
 Object.assign(t.row,{textProvider:{currency:"USD",maxCostMicros:10000}});
 localStorage.setItem(JSON.stringify(["platform-generation-test",scope.organizationId,scope.userId,member,connectionId,credentialRevision,t.model,t.target.modelVersion]),key);
 const old=t.fetch.getMockImplementation()!;
 t.fetch.mockImplementation(async(url,init={})=>url.includes("/abilities?")&&url.includes(t.model)?
  Response.json({...imageScope,...t.target,revision:"NONE",text:false,priceUnavailable:true,abilities:[]}):old(url,init));
 t.read.mockImplementation(async id=>t.reply({...t.target,ability:"generation",images:1,costMicros:10250,currency:"USD",status:"verified"},id));
 t.mount();await t.select();
 await t.user.click(await screen.findByRole("button",{name:"查看测试结果"}));
 expect(await screen.findByText(/测试成功.*图片生成已通过/)).toBeVisible();
 expect(t.calls.map(c=>[c.method,c.key])).toEqual([["GET",key]]);
 expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
 expect(localStorage.length).toBe(0);
});

it.each([false,true])("uses a confirmed reply for text and asks only for missing vision on the same enterprise model (pending %s)",async pending=>{
 const t=setup("account","future-chat-model"),client=new QueryClient();clients.push(client);
 const old=t.fetch.getMockImplementation()!;
 t.fetch.mockImplementation(async(url,init={})=>url.includes("/abilities?")?
  Response.json({...imageScope,...t.target,revision:"NONE",text:true,
   abilities:[{ability:"vision",verified:false,organizations:[],currency:"USD",inputText:1000000,outputText:4500000}]}):old(url,init));
 const connection={...t.row.connection,organizationId:scope.organizationId,
  registration:{...t.row.connection.registration,template:"openai-mini-v1" as const,organizationId:scope.organizationId}};
 render(<QueryClientProvider client={client}><EnterpriseTextModels scope={scope} member={member} connection={connection}
  provider={{currency:"USD",maxCostMicros:10000,revision:"v1",canRegister:true,commerceActionTestEnabled:true,
   models:[{model:t.target.model,version:t.target.modelVersion,credentialRevision,ready:true,textReplyReused:true,
    ...pending?{commerceDocumentsPending:true}:{commerceCapacityVerified:true},commerceActionVerified:true,commerceActionCurrent:true,abilities:["text","vision"]}]}}
  disabled={false} canSelect refresh={vi.fn()} register={vi.fn()}/></QueryClientProvider>);
 const button=await screen.findByRole("button",{name:"测试模型"});
 expect(screen.getByText(/已通过实际聊天验证文字回复/)).toBeVisible();
 if(pending)expect(screen.getByText(/自动核对规格和费率/)).toBeVisible();
 expect(button).toHaveAccessibleDescription(/看图理解/);
 expect(button).not.toHaveAccessibleDescription(/回复 OK|经营动作/);
 expect(t.calls).toEqual([]);
});

it.each(["overview","account"] as const)("continues a completed text test on %s with a price-only request before offering enterprise access",async entry=>{
 const t=enterpriseOpenAI(entry);
 t.post.mockImplementationOnce(async key=>{
  Object.assign(t.row,{pendingTextPrices:[{model:t.model,modelVersion:t.target.modelVersion}]});
  return t.reply({...t.result,enterprisePrice:"pending"},key);
 });
 const recover=vi.fn((init:RequestInit)=>{
  t.link();
  Object.assign(t.row,{pendingTextPrices:undefined});
  return Response.json({organizationId:scope.organizationId,actorId:scope.userId,
   requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{...t.target,status:"linked"}});
 });
 vi.stubGlobal("fetch",(url:string,init:RequestInit)=>url.endsWith("/recover-text-price")?recover(init):t.fetch(url,init));
 t.mount();await t.select();
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 expect(await screen.findByRole("button",{name:"设置开放企业"})).toBeEnabled();
 expect(recover).toHaveBeenCalledTimes(1);
 expect(t.post).toHaveBeenCalledTimes(1);
 expect(t.quote).toHaveBeenCalledTimes(1);
 expect(t.publish).not.toHaveBeenCalled();
});

it("reconciles a concurrent first link even when another tab wins the publication",async()=>{
 const t=enterpriseOpenAI("overview");
 Object.assign(t.row,{pendingTextPrices:[{model:t.model,modelVersion:t.target.modelVersion}]});
 const recover=vi.fn((init:RequestInit)=>{
  t.link();
  Object.assign(t.row,{pendingTextPrices:undefined});
  return Response.json({organizationId:scope.organizationId,actorId:scope.userId,
   requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{...t.target,status:"conflict"}});
 });
 vi.stubGlobal("fetch",(url:string,init:RequestInit)=>url.endsWith("/recover-text-price")?recover(init):t.fetch(url,init));
 t.mount();await t.select();
 expect(await screen.findByRole("button",{name:"设置开放企业"})).toBeEnabled();
 expect(recover).toHaveBeenCalledTimes(1);
 expect(t.calls).toHaveLength(0);
});

it("permits manual verification after an explicitly changed snapshot",async()=>{
 const t=enterpriseOpenAI("overview");
 Object.assign(t.row,{pendingTextPrices:[{model:t.model,modelVersion:t.target.modelVersion}]});
 t.post.mockImplementationOnce(async key=>t.reply({...t.result,enterprisePrice:"pending"},key));
 const recover=vi.fn((init:RequestInit)=>{
  const changed=t.post.mock.calls.length===0;
  if(!changed){
   t.link();
   Object.assign(t.row,{pendingTextPrices:undefined});
  }
  return Response.json({organizationId:scope.organizationId,actorId:scope.userId,
   requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{...t.target,status:changed?"changed":"linked"}});
 });
 vi.stubGlobal("fetch",(url:string,init:RequestInit)=>url.endsWith("/recover-text-price")?recover(init):t.fetch(url,init));
 t.mount();await t.select();
 await waitFor(()=>expect(recover).toHaveBeenCalledTimes(1));
 await waitFor(()=>expect(screen.getByRole("button",{name:"测试模型"})).toBeEnabled());
 expect(t.calls).toHaveLength(0);
 await t.user.click(screen.getByRole("button",{name:"测试模型"}));
 expect(await screen.findByRole("button",{name:"设置开放企业"})).toBeEnabled();
 expect(t.post).toHaveBeenCalledTimes(1);
 expect(recover).toHaveBeenCalledTimes(2);
});

it("preserves verification when recovery cannot confirm the original snapshot",async()=>{
 const t=enterpriseOpenAI("overview");
 Object.assign(t.row,{pendingTextPrices:[{model:t.model,modelVersion:t.target.modelVersion}]});
 const recover=vi.fn((init:RequestInit)=>Response.json({organizationId:scope.organizationId,actorId:scope.userId,
   requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{...t.target,status:"unconfirmed"}}));
 vi.stubGlobal("fetch",(url:string,init:RequestInit)=>url.endsWith("/recover-text-price")?recover(init):t.fetch(url,init));
 t.mount();await t.select();
 expect(await screen.findByText(/无法核实原报价/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"设置开放企业"})).toBeNull();
 expect(screen.queryByRole("button",{name:"测试模型"})).not.toBeEnabled();
 expect(recover).toHaveBeenCalledTimes(1);
 expect(t.calls).toHaveLength(0);
});

it("resumes on reconnect without replacing an unsaved capability draft, then bounds pending retries",async()=>{
 const t=enterpriseOpenAI("account"),network=vi.spyOn(navigator,"onLine","get").mockReturnValue(false);
 Object.assign(t.row,{pendingTextPrices:[{model:t.model,modelVersion:t.target.modelVersion}]});
 const context={organizationId:scope.organizationId,actorId:scope.userId};
 const recover=vi.fn((init:RequestInit)=>Response.json({...context,requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{...t.target,status:"pending"}}));
 vi.stubGlobal("fetch",(url:string,init:RequestInit)=>{
  if(url.includes("/model-settings-draft?"))return Response.json({...context,memberId:member,result:{connectionId,model:t.model,source:"registered-text",
   revision:"NONE",settings:{},originVersion:"ms-origin-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1"}});
  return url.endsWith("/recover-text-price")?recover(init):t.fetch(url,init);
 });
 try{
  t.mount();await t.select();
  const tools=within(await screen.findByRole("group",{name:"工具调用"}));
  await waitFor(()=>expect(tools.getByRole("button",{name:"支持"})).toBeEnabled());
  await t.user.click(tools.getByRole("button",{name:"支持"}));
  vi.useFakeTimers();
  network.mockReturnValue(true);
  await act(async()=>{window.dispatchEvent(new Event("online"));await vi.advanceTimersByTimeAsync(500)});
  expect(recover).not.toHaveBeenCalled();
  expect(screen.getByText("配置尚未保存")).toBeVisible();
  vi.useRealTimers();
  await t.user.click(tools.getByRole("button",{name:"自动"}));
  await waitFor(()=>expect(recover).toHaveBeenCalledTimes(1));
  await screen.findByText(/参考价暂未关联/);
  vi.useFakeTimers();
  for(let i=0;i<5;i++){
   await act(async()=>{window.dispatchEvent(new Event("online"));await vi.advanceTimersByTimeAsync(500)});
   await act(async()=>{await vi.advanceTimersByTimeAsync(100)});
  }
  expect(recover).toHaveBeenCalledTimes(3);
  expect(t.calls).toHaveLength(0);
 }finally{vi.useRealTimers();network.mockRestore()}
});
