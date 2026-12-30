import {afterEach,expect,it,vi} from "vitest";
import {useState} from "react";
import type {ProviderWorkspaceLocation} from "@/lib/contracts/provider-workspace-navigation";
import {act,cleanup,render,screen,waitFor,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {currentModelPurposes} from "@/lib/contracts/platform-model-channels";
import {EnterpriseConversation,EnterpriseRegisteredChat,EnterpriseModelPurposes,EnterpriseImagePurposeChoices,EnterpriseTextChoice,PlatformChannelConfiguration} from "./model-channel-configuration";
import {PurposeShortcut} from "./model-workspace";
import {BailianVerification} from "./bailian-verification";

function prepare() {
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true;}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false;}});
 return new QueryClient();
}
const scope={userId:"actor",organizationId:"org-a"};
function PlatformProviderWizard({onSaved}:{onSaved:()=>Promise<void>}){
 const [location,setLocation]=useState<ProviderWorkspaceLocation>({step:"list"});
 return <PlatformChannelConfiguration workspace initialTextView="channels" scope={scope} member="member" onSaved={onSaved}
  providerRoute={{location,go:setLocation}}/>;
}
const ref={id:"pm-official-a",version:"v1"};
const a={category:"text",reference:ref,channel:"openai-direct",channelName:"渠道甲",source:"platform",model:"gpt-5.4-mini-2026-03-17",ready:true,quote:"quote-a"};
const b={...a,reference:{...ref,id:"pm-official-b"},channelName:"渠道乙",quote:"quote-b"};

afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals();});

it.each([["标准调用","bailian-verification",""],["短任务模式","bailian-short-task-verification","short-task"]])(
 "binds %s recovery to the displayed receipt and invalidates a changed confirmation",async(label,endpoint,mode)=>{
 const client=prepare(),user=userEvent.setup();
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",path="/platform-channels/"+connectionId+"/"+endpoint;
 const result={connectionId,status:"checking",...(mode?{mode}:{}),recoveryAvailable:true,verificationRevision:"pending-normal"};
 const reply={organizationId:scope.organizationId,result};
 const sent:unknown[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  if(!url.endsWith(path))return Response.json({code:"NOT_FOUND"},{status:404});
  if(init.method==="POST"){
   sent.push(JSON.parse(String(init.body)));
   throw Error("lost");
  }
  return Response.json(reply);
 }));
 render(<QueryClientProvider client={client}><BailianVerification scope={scope} member="member" connectionId={connectionId} revision="1" canStart shortTaskAvailable/></QueryClientProvider>);
 const section=within(screen.getByRole("region",{name:label}));
 await user.click(await section.findByRole("button",{name:"恢复原核验回执"}));
 const cacheKey=["model-services",scope,path,"1"];
 act(()=>{client.setQueryData(cacheKey,{...reply,result:{...result,recoveryAvailable:undefined,continuation:"capped",verificationRevision:"after-normal"}});});
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(sent).toHaveLength(0);
 act(()=>{client.setQueryData(cacheKey,reply);});
 await user.click(await section.findByRole("button",{name:"恢复原核验回执"}));
 await user.click(screen.getByRole("button",{name:"确认恢复回执"}));
 await waitFor(()=>expect(sent).toEqual([{expectedMemberId:"member",credentialRevision:"1",intent:{action:"recover",revision:"pending-normal"}}]));
 await section.findByText("请重新读取本次验证结果。");
 expect(section.getByRole("button",{name:"恢复原核验回执"})).toBeDisabled();
 client.clear();
});


it("starts Bailian verification explicitly and rereads the original result after an uncertain response",async()=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"bailian-responses-v1",name:"百炼千问",revision:"1"};
 const connection={organizationId,connectionId,provider:"bailian",channel:"bailian-responses",region:"cn-beijing",
  account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"};
 const publication={connectionId,priceId:"",organizations:[],textModels:[{model:"qwen4-max",priceId:"beijing-qwen",organizations:[],version:"model-version",publicationVersion:"draft"}]};
 const effectiveFrom=new Date(Date.now()-60_000).toISOString(),effectiveUntil=new Date(Date.now()+3_600_000).toISOString();
 let submitted=false,shortTaskSubmitted=false,planningSubmitted=false;
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",preview:null,revision:{
   id:"prices",scope:{organizationId,capability:"ai.models.official-prices"},parent:"NONE",schemaVersion:1,
   digest:"digest",actorId:scope.userId,publishedAt:effectiveFrom,key:"prices",
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",fx:[],
    prices:[{id:"beijing-qwen",platformConnectionId:connectionId,version:"price-version",provider:"qwen",model:"qwen4-max",
     channel:"bailian-responses",region:"cn-beijing",currency:"CNY",serviceType:"standard-sync",usageVersion:"reference-text-totals-v1",
     sourceUrl:"https://help.aliyun.com/",verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil,
     rates:{inputText:2000000,outputText:8000000,cachedInputText:0,inputImage:0,cachedInputImage:0,outputImage:0}}]}}
  }});
  if(url.endsWith("/bailian-product-planning-verification")){
   const started=init.method==="POST";
   if(started){
    planningSubmitted=true;
    expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",credentialRevision:"1",intent:{action:"start"}});
   }
   const result={connectionId,mode:"product-planning",status:planningSubmitted?"verified":"not-started",
    ...(planningSubmitted?{evidence:{revision:"planning-revision",probeVersion:"qwen4-max-responses-product-planning-probe-v1",schemaSha256:"a".repeat(64)}}:{})};
   return Response.json({organizationId:scope.organizationId,result,...(started?{actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key")}:{})});
  }
  if(url.endsWith("/bailian-short-task-verification")){
   const started=init.method==="POST";
   if(started)shortTaskSubmitted=true;
   const result={connectionId,mode:"short-task",status:shortTaskSubmitted?"verified":"not-started"};
   return Response.json({organizationId:scope.organizationId,result,...(started?{actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key")}:{})});
  }
  if(url.endsWith("/bailian-verification")){
   if(init.method==="POST"){
    submitted=true;
    expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",credentialRevision:"1",intent:{action:"start"}});
    return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
   }
   const result=submitted?{connectionId,status:"unconfirmed",normal:{inputTokens:50,outputTokens:20,referenceCostMicros:1100}}:{connectionId,status:"not-started"};
   return Response.json({organizationId:scope.organizationId,result});
  }
  return Response.json({organizationId:scope.organizationId,canWrite:true,bailianResponsesRegistration:true,bailianVerificationAvailable:true,bailianShortTaskVerificationAvailable:true,channels:[{connection,publication,revision:"draft"}],organizations:["org-a"]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"qwen4-max · 百炼千问"}));
 const verify=await screen.findByRole("button",{name:"验证调用"});
 await waitFor(()=>expect(verify).toBeEnabled());
 await user.click(verify);
 expect(screen.queryByRole("dialog",{name:"验证千问调用"})).not.toBeInTheDocument();
 await user.click(await screen.findByRole("button",{name:"重新读取验证结果"}));
 expect(await screen.findByText("本次结果未能确认，请核对百炼用量记录。")).toBeVisible();
 expect(screen.getByText(/普通回复.*输入 50 Token/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"验证调用"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
 const shortTask=await screen.findByRole("button",{name:"验证短任务模式"});
 await user.click(shortTask);
 expect(await screen.findByText("短任务模式的回复和用量已核对。")).toBeVisible();
 await waitFor(()=>expect(fetch.mock.calls.filter(([url,init])=>url.endsWith("/bailian-short-task-verification")&&init?.method==="POST")).toHaveLength(1));
 expect(fetch.mock.calls.filter(([url,init])=>url.endsWith("/bailian-verification")&&init?.method==="POST")).toHaveLength(1);
 const planning=await screen.findByRole("button",{name:"验证商品规划格式"});
 await user.click(planning);
 expect(await screen.findByText(/planning-revision/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"验证商品规划格式"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([url,init])=>url.endsWith("/bailian-product-planning-verification")&&init?.method==="POST")).toHaveLength(1);
 client.clear();
});

it("retains both existing verification modes when the backend lacks the new route",async()=>{
 const client=prepare(),connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const fetch=vi.fn(async(url:string)=>{
  if(url.endsWith("/bailian-product-planning-verification"))return new Response("404 page not found",{status:404});
  if(url.includes("/bailian-selling-points-"))return Response.json({code:"NOT_FOUND"},{status:404});
  const result={connectionId,status:"not-started",...(url.endsWith("/bailian-short-task-verification")?{mode:"short-task"}:{})};
  return Response.json({organizationId:scope.organizationId,result});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><BailianVerification scope={scope} member="member" connectionId={connectionId} revision="1" canStart shortTaskAvailable/></QueryClientProvider>);
 expect(await screen.findByRole("button",{name:"验证调用"})).toBeEnabled();
 expect(await screen.findByRole("button",{name:"验证短任务模式"})).toBeEnabled();
 await waitFor(()=>expect(client.getQueryState(["model-services",scope,
  "/platform-channels/"+connectionId+"/bailian-product-planning-verification","1"])?.status).toBe("error"));
 expect(screen.queryByRole("region",{name:"商品规划格式"})).not.toBeInTheDocument();
 expect(screen.queryByText("暂时无法读取验证结果。")).not.toBeInTheDocument();
 client.clear();
});

it("confirms each selling-point format separately and only reads after an uncertain send",async()=>{
 const client=prepare(),user=userEvent.setup(),connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const prior="ai.models.platform-bailian-verification."+"a".repeat(64);
 const current="ai.models.platform-bailian-verification."+"b".repeat(64);
 const content="ai.models.platform-bailian-verification."+"c".repeat(64);
 let repriced=false;
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  const result=(data:object)=>Response.json({organizationId:scope.organizationId,result:{connectionId,...data}});
  if(!url.includes("/bailian-selling-points-")){
   if(url.endsWith("/bailian-product-planning-verification"))return Response.json({code:"NOT_FOUND"},{status:404});
   return result({status:"not-started"});
  }
  const planning=url.includes("/bailian-selling-points-plan-verification");
  const mode=planning?"project-selling-points-plan":"project-selling-points-content";
  if(init.method==="POST"){
   repriced=true;
   return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
  }
  const original=url.includes("?verificationReference=");
  return result({mode,status:original?"unconfirmed":"not-started",
   verificationReference:planning?(original||!repriced?prior:current):content,
   ...original?{}:{quote:{priceId:"price",priceVersion:repriced?"new":"old",
    maximumOutputTokens:planning?64:96,maximumReferenceCostMicros:planning?17280:18240}}});
 });
 vi.stubGlobal("fetch",fetch);
 const page=(cache:QueryClient)=><QueryClientProvider client={cache}><BailianVerification scope={scope} member="member" connectionId={connectionId} revision="1" canStart/></QueryClientProvider>;
 const initial=render(page(client));
 const plan=within(screen.getByRole("region",{name:"项目卖点规划格式"}));
 const generate=within(screen.getByRole("region",{name:"项目卖点生成格式"}));
 await user.click(await plan.findByRole("button",{name:"核验卖点规划格式"}));
 expect(screen.queryByRole("dialog",{name:"核验项目卖点规划格式"})).not.toBeInTheDocument();
 expect(await plan.findByText("本次结果未能确认，请核对百炼用量记录。")).toBeVisible();
 await user.click(plan.getByRole("button",{name:"读取原核验结果"}));
 await waitFor(()=>expect(fetch.mock.calls.some(([url,init])=>url.endsWith("?verificationReference="+prior)&&init?.method!=="POST")).toBe(true));
 expect(generate.getByRole("button",{name:"核验卖点生成格式"})).toBeEnabled();
 initial.unmount();
 const reloadedClient=new QueryClient();
 render(page(reloadedClient));
 const reloaded=within(screen.getByRole("region",{name:"项目卖点规划格式"}));
 expect(await reloaded.findByText("本次结果未能确认，请核对百炼用量记录。")).toBeVisible();
 await user.click(reloaded.getByRole("button",{name:"读取当前价目的核验"}));
 expect(await reloaded.findByRole("button",{name:"核验卖点规划格式"})).toBeEnabled();
 reloadedClient.clear();
 const sent=fetch.mock.calls.filter(([,init])=>init?.method==="POST");
 expect(sent).toHaveLength(1);
 expect(JSON.parse(sent[0][1]?.body as string)).toEqual({expectedMemberId:"member",credentialRevision:"1",intent:{action:"start"},verificationReference:prior});
 client.clear();
});

it("reads the same-price original and confirms the follow-up generation quote separately",async()=>{
 const client=prepare(),user=userEvent.setup(),connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const header="X-Project-Selling-Points-Verification-Version";
 const original="ai.models.platform-bailian-verification."+"a".repeat(64);
 const followUp="ai.models.platform-bailian-verification."+"b".repeat(64);
 const path="/platform-channels/"+connectionId+"/bailian-selling-points-content-verification";
 const quote={priceId:"price",priceVersion:"same-price",maximumOutputTokens:96,maximumReferenceCostMicros:18240};
 const previousAttempt={verificationReference:original,status:"unconfirmed"};
 const current={mode:"project-selling-points-content",status:"not-started",verificationReference:followUp,
  quote:{...quote,verificationVersion:2},previousAttempt};
 let supportsFollowUp=false;
 sessionStorage.setItem(["model-verification",scope.organizationId,scope.userId,path].join(":"),original);
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  const result=(data:object)=>Response.json({organizationId:scope.organizationId,result:{connectionId,...data}});
  if(!url.includes(path))return Response.json({code:"NOT_FOUND"},{status:404});
  const headers=new Headers(init.headers);
  expect(headers.get(header)).toBe("2");
  if(init.method==="POST")return Response.json({organizationId:scope.organizationId,actorId:scope.userId,
   requestKey:headers.get("Idempotency-Key"),result:{connectionId,...current,status:"verified",
    evidence:{revision:"receipt-v2",probeVersion:"qwen4-max-responses-project-selling-points-content-v2",schemaSha256:"1".repeat(64)}}});
  if(url.endsWith(original)||!supportsFollowUp)return result({mode:current.mode,status:"unconfirmed",verificationReference:original,quote});
  return result(current);
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><BailianVerification scope={scope} member="member" connectionId={connectionId} revision="1" canStart/></QueryClientProvider>);
 const generate=within(screen.getByRole("region",{name:"项目卖点生成格式"}));
 const sends=()=>fetch.mock.calls.filter(([,init])=>init?.method==="POST");
 expect(await generate.findByText(/本次结果未能确认/)).toBeVisible();
 expect(generate.queryByRole("button",{name:"另做一次生成核验"})).not.toBeInTheDocument();
 supportsFollowUp=true;
 await user.click(generate.getByRole("button",{name:"读取当前价目的核验"}));
 expect(await generate.findByText(/可单独发起新的核验/)).toBeVisible();
 await user.click(generate.getByRole("button",{name:"查看前次核验"}));
 expect(await generate.findByText(/本次结果未能确认/)).toBeVisible();
 await user.click(generate.getByRole("button",{name:"读取当前价目的核验"}));
 await user.click(await generate.findByRole("button",{name:"另做一次生成核验"}));
 const dialog=within(screen.getByRole("dialog",{name:"核验项目卖点生成格式"}));
 expect(dialog.getByText("前次结果待核实，这次会另发一条测试。")).toBeVisible();
 expect(dialog.queryByText(/参考费用|最多支付|¥/)).not.toBeInTheDocument();
 expect(sends()).toHaveLength(0);
 await user.click(dialog.getByRole("button",{name:"开始验证"}));
 await waitFor(()=>expect(sends()).toHaveLength(1));
 expect(JSON.parse(String(sends()[0][1]?.body))).toEqual({expectedMemberId:"member",credentialRevision:"1",intent:{action:"start"},verificationReference:followUp});
 client.clear();
});

it("shows only prices effective when the platform publication opens",async()=>{
 const client=prepare(),user=userEvent.setup();
 const now="2026-11-18T08:00:00Z";
 const clock=vi.spyOn(Date,"now").mockReturnValue(Date.parse(now));
 const connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const registration={organizationId:"platform-model-channel-owner",connectionId,template:"openai-mini-v1",name:"主渠道",revision:"1"};
 const connection={organizationId:registration.organizationId,connectionId,provider:"openai",channel:a.channel,region:"global",
  account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 const price={id:"mini-standard",version:"price-current",channel:a.channel,model:a.model,provider:"openai",region:"global",
  serviceType:"standard-sync",currency:"USD",usageVersion:"openai-text-v1",sourceUrl:"https://developers.openai.com/api/docs/pricing",
  verifiedAt:"2026-11-17T08:00:00Z",effectiveFrom:now,effectiveUntil:"2026-11-19T08:00:00Z",
  rates:{inputText:750000,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:4500000,outputImage:0}};
 const prices=[
  {...price,version:"price-expired",effectiveFrom:price.verifiedAt,effectiveUntil:now,rates:{...price.rates,inputText:990000}},
  price,
  {...price,version:"price-scheduled",effectiveFrom:price.effectiveUntil,effectiveUntil:"2026-11-20T08:00:00Z",rates:{...price.rates,inputText:1100000}},
  {...price,id:"different-channel",platformConnectionId:"uc-1391f667-31c8-506a-b559-5118d5958cf5"},
 ];
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>Response.json(url.endsWith("/platform-prices")?{
  status:"READY",preview:null,revision:{id:"prices",scope:{organizationId:"platform",capability:"ai.models.official-prices"},
   parent:"NONE",schemaVersion:1,digest:"digest",actorId:"actor",publishedAt:price.verifiedAt,key:"published-prices",
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices,fx:[]}}},
 }:{organizationId:scope.organizationId,canWrite:true,channels:[{connection,revision:"NONE",publication:{connectionId,priceId:price.id,organizations:[]}}],organizations:["org-a"]})));
 try {
  render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
  await user.click(await screen.findByRole("button",{name:a.model+" · 主渠道"}));
  expect(await screen.findByText(/USD.*缺少有效汇率/)).toBeVisible();
  expect(screen.getByRole("button",{name:"选择开放企业"})).toBeDisabled();
  await user.click(screen.getByRole("button",{name:"返回型号列表"}));
  await user.click(await screen.findByRole("button",{name:"管理渠道"}));
  await user.click(await screen.findByRole("button",{name:"主渠道"}));
  await user.click(screen.getByRole("button",{name:"设置开放企业与价目"}));
  const select=within(screen.getByRole("combobox",{name:"适用参考价"}));
  expect(await select.findByRole("option",{name:/mini-standard.*输入 0.75／输出 4.5/})).toBeVisible();
  expect(select.getAllByRole("option")).toHaveLength(2);
  expect(screen.getByRole("checkbox",{name:"企业编号 org-a"})).toBeDisabled();
 } finally {
  clock.mockRestore();
  client.clear();
 }
});

it("labels configured text channels without exposing internal identifiers",async()=>{
 const client=prepare(),user=userEvent.setup();
 const official={...a,source:undefined,channelName:undefined};
 const unnamed={...b,source:undefined,channelName:undefined,channel:"internal-channel-id"};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({
  organizationId:scope.organizationId,view:{revision:"prior",current:official,options:[official,unnamed]},
 })));
 render(<QueryClientProvider client={client}><EnterpriseTextChoice scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 expect(await screen.findByText("OpenAI 官方")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"切换"}));
 expect(screen.getByRole("radio",{name:/OpenAI 官方/})).toBeVisible();
 expect(screen.getByRole("radio",{name:/渠道名称未设置/})).toBeVisible();
 expect(screen.queryByText(/openai-direct|internal-channel-id/)).not.toBeInTheDocument();
 client.clear();
});

it("guides platform image setup from the official Key to the missing price", async () => {
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner";
 const connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"openai-mini-v1",name:"商品生图",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",
  account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 const originalId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d2";
 const original={...connection,connectionId:originalId,registration:{...registration,connectionId:originalId,name:"既有账号"}};
 let saved=false;
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  if(url.endsWith("/platform-product-image-default"))return Response.json({organizationId:scope.organizationId,revision:"NONE",result:{enabled:false}});
  if(url.endsWith("/platform-channels/create")){
   expect(JSON.parse(String(init.body))).toEqual({name:"商品生图",template:"openai-mini-v1",apiKey:"synthetic-image-key",expectedMemberId:"member"});
   saved=true;
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{registration,connection}});
  }
  return Response.json({organizationId:scope.organizationId,canWrite:true,channels:[{connection:original,revision:"NONE"},...(saved?[{connection,revision:"NONE"}]:[])],organizations:["org-a"]});
 });
 vi.stubGlobal("fetch",fetch);
 const managePrices=vi.fn();
 const image=<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}} imagePurpose="generation" onManageImagePrices={managePrices}/></QueryClientProvider>;
 const first=render(image);
 expect(await screen.findByRole("link",{name:"前往提供方管理账号"})).toHaveAttribute("href","/workbench/account/organization/platform-models?section=providers");
 expect(screen.queryByLabelText("服务密钥")).not.toBeInTheDocument();
 first.unmount();
 const provider=render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}
  workspace initialTextView="channels" providerRoute={{location:{step:"setup",template:"openai-mini-v1"},go:vi.fn()}}/></QueryClientProvider>);
 const label=await screen.findByLabelText("渠道名称");
 await user.clear(label);await user.type(label,"商品生图");
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-image-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 await waitFor(()=>expect(saved).toBe(true));
 provider.unmount();
 render(image);
 await user.click(await screen.findByRole("button",{name:"维护生图参考价"}));
 expect(managePrices).toHaveBeenCalledOnce();
 expect(screen.getByRole("button",{name:"设置生图模型"})).toBeDisabled();
 expect(fetch.mock.calls.filter(([,request])=>request?.method==="POST")).toHaveLength(1);
 expect(JSON.stringify({...sessionStorage})).not.toContain("synthetic-image-key");
 client.clear();
});

it("explains a server refusal on the dedicated setup page", async () => {
 const client=prepare();
 const fetch=vi.fn(async()=>Response.json({code:"FORBIDDEN"},{status:403}));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}} imagePurpose="generation"/></QueryClientProvider>);
 expect(await screen.findByRole("alert")).toHaveTextContent("当前账号或企业无法管理生图与图片编辑。");
 expect(screen.queryByRole("button",{name:"填写 OpenAI 服务密钥"})).not.toBeInTheDocument();
 expect(fetch.mock.calls).toHaveLength(1);
 client.clear();
});

it.each(["generation","planning","grsai-planning","bailian-planning","bailian-expiry"] as const)("checks the applicable price and original publication receipt for %s", async (purpose) => {
 const grsai=purpose==="grsai-planning",bailian=purpose.startsWith("bailian-"),planning=purpose!=="generation";
 const root=planning?"/platform-product-image-planning-default":"/platform-product-image-default";
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:bailian?"bailian-responses-v1":grsai?"grsai-responses-v1":"openai-mini-v1",name:bailian?"百炼":grsai?"GRSai 文本":"商品生图",revision:"1"};
 const connection={organizationId,connectionId,provider:bailian?"bailian":grsai?"grsai":"openai",channel:bailian?"bailian-responses":grsai?"grsai-responses":"openai-direct",region:bailian?"cn-beijing":"global",
  account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:bailian?"https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1":grsai?"https://grsaiapi.com/v1":"https://api.openai.com/v1"};
 const effectiveFrom=new Date(Date.now()-60_000).toISOString(),effectiveUntil=new Date(Date.now()+3_600_000).toISOString();
 const image={width:1024,height:1024,quality:"auto",referenceEstimate:{inputTokens:1000,outputTokens:1000,operationScope:"product-image-effects-v1",
  size:"1024x1024",quality:"auto",allowAutoSize:true,maximumPromptBytes:4096,maximumReferenceImages:1,maximumReferenceBytes:8_000_000,maximumReferencePixels:4_000_000}};
 const prices:Array<Record<string,unknown>&{rates:Record<string,number>}>=[{id:"flare",image,model:"gpt-image-2.5-flare-2026-09-08",provider:"openai",channel:"openai-direct",region:"global",serviceType:"image-sync",
  currency:"USD",usageVersion:"reference-images-totals-v1",sourceUrl:"https://developers.openai.com/api/docs/pricing",verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil,
  rates:{inputText:5000000,cachedInputText:0,inputImage:8000000,cachedInputImage:0,outputText:0,outputImage:30000000}}];
 if(grsai)prices.push({...prices[0],image:undefined,id:"gemini",model:"gemini-3.8-flash",provider:"grsai",
  channel:"grsai-gemini-product-vision",currency:"CNY",platformConnectionId:connectionId,serviceType:"standard-sync",
  sourceUrl:"https://grsai.ai/models",usageVersion:"reference-text-totals-v1",
  rates:{...prices[0].rates,inputText:600000,outputText:3500000,inputImage:0,outputImage:0}});
 else if(bailian)prices.push({...prices[0],image:undefined,id:"qwen-vision",model:"qwen3.8-flash",provider:"qwen",
  channel:"bailian-product-vision",region:"cn-beijing",currency:"CNY",platformConnectionId:connectionId,serviceType:"standard-sync",
  sourceUrl:"https://help.aliyun.com/zh/model-studio/qwen3-8-flash",usageVersion:"openai-text-v1",
  rates:{...prices[0].rates,inputText:800000,cachedInputText:100000,outputText:2700000,inputImage:0,outputImage:0}});
 if(planning)prices.push({...prices[0],image:undefined as never,id:"mini",model:"gpt-5.4-mini-2026-03-17",
  serviceType:"standard-sync",usageVersion:"openai-text-v1",rates:{...prices[0].rates,inputText:750000,outputText:4500000,inputImage:0,outputImage:0}});
 const result={enabled:true,connectionId,priceId:bailian?"qwen-vision":grsai?"gemini":planning?"mini":"flare",deadlineSeconds:planning?40:120};
 let requestKey="",confirmed=false;
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",preview:null,revision:{id:"prices",scope:{organizationId,capability:"ai.models.official-prices"},
   parent:"NONE",schemaVersion:1,digest:"digest",actorId:scope.userId,publishedAt:effectiveFrom,key:"price-key",
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices,fx:[]}}}});
  if(url.endsWith(root+"/publish")){
   requestKey=new Headers(init.headers).get("Idempotency-Key")!;
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",expectedRevision:"NONE",default:result});
   return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
  }
  if(url.endsWith(root+"/receipts/"+requestKey)){
   confirmed=true;
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey,revision:"saved",result});
  }
  if(url.endsWith(root))return Response.json({organizationId:scope.organizationId,
   revision:confirmed?"saved":"NONE",result:confirmed?result:{enabled:false}});
  if(url.endsWith("/platform-product-image-default"))return Response.json({organizationId:scope.organizationId,revision:"NONE",result:{enabled:false}});
  return Response.json({organizationId:scope.organizationId,canWrite:true,channels:[{connection,revision:"NONE"}],organizations:["org-a"]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}} imagePurpose={planning?"planning":"generation"}/></QueryClientProvider>);
 expect(await screen.findByRole("heading",{name:planning?"多模态理解":"生图与图片编辑"})).toBeVisible();
 if(bailian) {
  expect(await screen.findByText("已有保存密钥的候选渠道；仍需核对适用参考价和服务配置。")).toBeVisible();
  expect(screen.queryByText("已保存 OpenAI Key。")).not.toBeInTheDocument();
 }
 const configure=await screen.findByRole("button",{name:planning?"设置多图判断模型":"设置生图模型"});
 await waitFor(()=>expect(configure).toBeEnabled());
 await user.click(configure);
 const dialog=within(screen.getByRole("dialog",{name:planning?"设置多图判断模型":"设置商品生图模型"}));
 expect(dialog.getByRole("combobox",{name:"适用参考价"})).toHaveValue(result.priceId);
 if(grsai||bailian)expect(dialog.queryByRole("option",{name:"mini · USD"})).toBeNull();
 if(purpose==="bailian-expiry"){
  const clock=vi.spyOn(Date,"now").mockReturnValue(Date.parse(effectiveUntil));
  try{await user.click(dialog.getByRole("button",{name:"发布默认模型"}))}finally{clock.mockRestore()}
  expect(dialog.getByRole("button",{name:"发布默认模型"})).toBeDisabled();
  expect(dialog.getByRole("combobox",{name:"适用参考价"})).toHaveValue("");
  expect(fetch.mock.calls.some(([,request])=>request?.method==="POST")).toBe(false);
  client.clear();
  return;
 }
 if(!planning)await user.type(dialog.getByRole("spinbutton",{name:"每张图最长等待时间（秒）"}),"120");
 await user.click(dialog.getByRole("button",{name:"发布默认模型"}));
 expect(await dialog.findByText("结果暂未确认，请使用原请求查询结果。")).toBeVisible();
 expect(dialog.getByRole("button",{name:"发布默认模型"})).toBeDisabled();
 await user.click(dialog.getByRole("button",{name:"查询本次结果"}));
 expect(await screen.findByText(planning?"已发布配置，实际使用仍以企业资格及账户状态为准。":"已发布默认模型，生成费用由发起企业的 AI 点余额结算。")).toBeVisible();
 const expectedModel=bailian?"qwen3.8-flash":grsai?"gemini-3.8-flash":planning?"gpt-5.4-mini-2026-03-17":"gpt-image-2.5-flare-2026-09-08";
 expect(screen.getByText(`当前发布型号：${expectedModel}`)).toBeVisible();
 expect(fetch.mock.calls.filter(([,request])=>request?.method==="POST").map(([url])=>new URL(url,"http://fixture").pathname)).toEqual(["/api/model-route-pricing"+root+"/publish"]);
 expect(fetch.mock.calls.some(([url])=>url.endsWith(planning?"/platform-product-image-default":"/platform-product-image-planning-default"))).toBe(false);
 expect(fetch.mock.calls.some(([url])=>url.endsWith("/platform-product-image-grsai"))).toBe(false);
 client.clear();
});

it("registers an admitted Beijing Bailian account for vision through the provider workspace only",async()=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId=scope.organizationId;
 const createCommands:unknown[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-channels/create")){
   createCommands.push(JSON.parse(String(init.body)));
   return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
  }
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",preview:null,revision:null});
  if(url.endsWith("/platform-product-image-default")||url.endsWith("/platform-product-image-planning-default")){
   return Response.json({organizationId:scope.organizationId,revision:"NONE",result:{enabled:false}});
  }
  return Response.json({organizationId,canWrite:true,bailianResponsesRegistration:true,channels:[],organizations:[]});
 }));
 const previous=render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}} imagePurpose="planning"/></QueryClientProvider>);
 expect(await screen.findByRole("link",{name:"前往提供方管理账号"})).toBeVisible();
 expect(screen.queryByLabelText("服务密钥")).not.toBeInTheDocument();
 previous.unmount();
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}
  workspace initialTextView="channels" providerRoute={{location:{step:"setup",template:"bailian-responses-v1"},go:vi.fn()}}/></QueryClientProvider>);
 const label=await screen.findByLabelText("渠道名称");
 await user.clear(label);await user.type(label,"百炼北京多图");
 const workspace=screen.getByLabelText(/北京业务空间地址/);
 expect(workspace).toHaveAccessibleDescription(/完整 HTTPS 服务地址.*不要只填写空间 ID 或通用 DashScope API 地址/);
 await user.type(workspace,"https://fixture.cn-beijing.maas.aliyuncs.com");
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 await waitFor(()=>expect(createCommands).toEqual([{expectedMemberId:"member",name:"百炼北京多图",template:"bailian-responses-v1",
  baseUrl:"https://fixture.cn-beijing.maas.aliyuncs.com",apiKey:"synthetic-key"}]));
 client.clear();
});

it("switches only the chosen text option and reads the saved channel again",async()=>{
 const client=prepare(),user=userEvent.setup(),saved=vi.fn(async()=>{});
 let switched=false;
 vi.stubGlobal("fetch",vi.fn(async(_url:string,init:RequestInit)=>{
  if(init.method==="POST") {
   expect(JSON.parse(String(init.body))).toEqual({reference:b.reference,quote:"quote-b",expectedRevision:"prior",expectedMemberId:"member"});
   switched=true;
   return Response.json({...scope, userId:undefined,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"next",reference:b.reference});
  }
  return Response.json({organizationId:scope.organizationId,view:{revision:switched?"next":"prior",current:switched?b:{...a,ready:false,reason:"CHANNEL_DISABLED"},options:[b],purposes:["aiworkbench_chat_plan","product.content.decision"]}});
 }));
 render(<QueryClientProvider client={client}><EnterpriseTextChoice scope={scope} member="member" onSaved={saved}/></QueryClientProvider>);
 expect(await screen.findByText("当前渠道已停用，请切换。")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"切换"}));
 await user.click(screen.getByRole("radio",{name:/渠道乙/}));
 expect(screen.getByText(/跟随默认的用途会随之切换，单独指定的用途不变/)).toBeVisible();
 expect(screen.getByText(/只影响该业务/)).toBeVisible();
 await user.click(screen.getByText(/查看跟随默认的用途/));
 expect(screen.getByText(/Chat 任务规划、商品内容/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"确认切换"}));
 await waitFor(()=>expect(saved).toHaveBeenCalledOnce());
 expect(await screen.findByText("渠道乙")).toBeVisible();
 expect(screen.queryByRole("dialog")).toBeNull();
 client.clear();
});

it("opens the newly saved platform channel rather than a different channel that sorts first",async()=>{
 const client=prepare(),user=userEvent.setup(),saved=vi.fn(async()=>{});
 const organizationId="platform-model-channel-owner";
 const row=(name:string,id:string)=>{
  const connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d"+id;
  const registration={organizationId,connectionId,template:"openai-mini-v1",name,revision:"1"};
  return {connection:{organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",revision:"1",
   enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"},revision:"NONE"};
 };
 const first=row("原有渠道","1"),added=row("新渠道","2");
 let submitted=false;
 const fetch=vi.fn(async(url:string,init:RequestInit)=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  if(init.method==="POST"){
   expect(url).toMatch(/platform-channels\/create$/);
   submitted=true;
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),
    result:{registration:added.connection.registration,connection:added.connection}});
  }
  return Response.json({organizationId:scope.organizationId,canWrite:true,channels:submitted?[first,added]:[first],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformProviderWizard onSaved={saved}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加平台渠道"}));
 await user.click(screen.getByRole("button",{name:/OpenAI 官方/}));
 await user.clear(screen.getByLabelText("渠道名称"));
 await user.type(screen.getByLabelText("渠道名称"),"新渠道");
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 expect(await screen.findByRole("heading",{name:"新渠道"})).toBeVisible();
 const next=within(screen.getByRole("region",{name:"账号已保存"}));
 expect(next.getByText("gpt-5.4-mini-2026-03-17 · 已登记，未核验")).toBeVisible();
 expect(next.getByText("尚未向企业开放")).toBeVisible();
 expect(next.getByRole("button",{name:"设置参考价"})).toBeEnabled();
 await user.click(screen.getByRole("button",{name:/^新渠道$/}));
 expect(within(screen.getByRole("dialog",{name:"切换平台渠道"})).getByRole("button",{name:/原有渠道/})).toHaveAttribute("aria-pressed","false");
 expect(fetch.mock.calls.filter(([,call])=>call.method==="POST")).toHaveLength(1);
 client.clear();
});

it("clears the platform key and recovers a successful create after a lost reply",async()=>{
 const client=prepare(),user=userEvent.setup(),saved=vi.fn(async()=>{});
 const platformOwner="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1",template="openai-mini-v1";
 const registration={organizationId:platformOwner,connectionId,template,name:"主渠道",revision:"1"};
 const connection={organizationId:platformOwner,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 let key="";
 const fetch=vi.fn(async(url:string,init:RequestInit)=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  if(init.method==="POST"){
   key=new Headers(init.headers).get("Idempotency-Key")!;
   expect(JSON.parse(String(init.body))).toEqual({name:"主渠道",template,apiKey:"synthetic-platform-key",expectedMemberId:"member"});
   throw new Error("lost response");
  }
  if(url.endsWith("/receipts/"+key)){
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:key,result:{registration,connection}});
  }
  return Response.json({organizationId:scope.organizationId,canWrite:true,channels:key?[{connection,revision:"NONE"}]:[],organizations:["org-a"],bailianResponsesRegistration:true});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={saved}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"管理渠道"}));
 await user.click(await screen.findByRole("button",{name:"添加平台渠道"}));
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
 expect(screen.getByRole("button",{name:/OpenRouter/})).toBeDisabled();
 expect(screen.queryByRole("button",{name:/ToAPIs/})).not.toBeInTheDocument();
 await user.click(screen.getByRole("button",{name:/阿里云百炼/}));
 expect(screen.getByLabelText(/^北京业务空间地址/)).toHaveValue("");
 expect(screen.queryByLabelText("账号备注（选填）")).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([,call])=>call.method==="POST")).toHaveLength(0);
 await user.type(screen.getByLabelText("服务密钥"),"other-account");
 await user.click(screen.getByRole("button",{name:"重新选择提供方"}));
 await user.click(screen.getByRole("button",{name:/OpenAI 官方/}));
 expect(screen.getByLabelText("服务密钥")).toHaveValue("");
 await user.clear(screen.getByLabelText("渠道名称"));
 await user.type(screen.getByLabelText("渠道名称"),"主渠道");
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-platform-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 expect(screen.getByLabelText("服务密钥")).toHaveValue("");
 expect(JSON.stringify({...sessionStorage})).not.toContain("synthetic-platform-key");
 await user.click(screen.getByRole("button",{name:"取消"}));
 await user.click(await screen.findByRole("button",{name:"查询本次结果"}));
 await user.click(await screen.findByRole("button",{name:"主渠道"}));
 await user.click(screen.getByRole("button",{name:"停用渠道"}));
 expect(screen.getByRole("button",{name:"确认停用"})).toBeEnabled();
 await act(async()=>{
  client.setQueryData(["model-services",scope,"platform-channels"],{organizationId:scope.organizationId,canWrite:true,
   channels:[{connection:{...connection,revision:"2"},revision:"NONE"}],organizations:["org-a"]});
 });
 expect(await screen.findByText("此渠道已有更新，请关闭后重新打开。")).toBeVisible();
 expect(screen.getByRole("button",{name:"确认停用"})).toBeDisabled();
 expect(fetch.mock.calls.filter(([,call])=>call.method==="POST")).toHaveLength(1);
 client.clear();
});

it("blocks a text choice opened before another window saves a new revision",async()=>{
 const client=prepare(),user=userEvent.setup();
 const original={organizationId:scope.organizationId,view:{revision:"prior",current:a,options:[a,b]}};
 const fetch=vi.fn(async()=>Response.json(original));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseTextChoice scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"切换"}));
 await user.click(screen.getByRole("radio",{name:/渠道乙/}));
 expect(screen.getByRole("button",{name:"确认切换"})).toBeEnabled();
 await act(async()=>{
    client.setQueryData(["model-services",scope,"text-choice"],{...original,view:{...original.view,revision:"new-window"}});
 });
 expect(await screen.findByText("企业选择已更新，请重新打开后确认。")).toBeVisible();
 expect(screen.getByRole("button",{name:"确认切换"})).toBeDisabled();
 client.clear();
});

it.each(["platform","enterprise"] as const)("does not substitute another %s account after platform access is withdrawn during selection",async source=>{
 const client=prepare(),user=userEvent.setup(),saved=vi.fn();
 // The replacement has the same provider and model. It has its own reference,
 // payer and quote and must never inherit approval for the withdrawn account.
 const replacement=source==="platform"?b:{...b,source,billingMode:"usage_only",reference:{id:"um-owned",version:"v1"}};
 let withdrawn=false;
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  expect(url).toMatch(/enterprise\/text-choice$/);
  expect(init?.method??"GET").toBe("GET");
  return Response.json({organizationId:scope.organizationId,view:{
   revision:"prior",current:withdrawn?{...a,ready:false,reason:"PLATFORM_ACCESS_WITHDRAWN",quote:undefined}:a,
   options:withdrawn?[replacement]:[a,replacement],
  }});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseTextChoice workspace scope={scope} member="member" onSaved={saved}/></QueryClientProvider>);
 const choose=await screen.findByRole("button",{name:"选择文本模型"});
 await user.click(choose);
 const dialog=within(screen.getByRole("dialog"));
 await user.click(dialog.getByRole("radio",{name:/渠道甲/}));
 const confirm=dialog.getByRole("button",{name:"确认切换"});
 expect(confirm).toBeEnabled();
 withdrawn=true;
 await act(async()=>{await client.invalidateQueries({queryKey:["model-services",scope,"text-choice"]});});
 expect(await dialog.findByText(/可选渠道或报价已变化/)).toBeVisible();
 expect(confirm).toBeDisabled();
 expect(dialog.queryByRole("radio",{name:/渠道甲/})).toBeNull();
 expect(dialog.getByRole("radio",{name:/渠道乙/})).not.toBeChecked();
 await user.click(confirm);
 await user.click(dialog.getByRole("button",{name:"取消"}));
 expect(await screen.findByText(/已停止向本企业开放/)).toBeVisible();
 await user.click(choose);
 expect(screen.getByRole("radio",{name:/渠道乙/})).not.toBeChecked();
 expect(screen.queryByRole("button",{name:"确认切换"})).toBeNull();
 expect(saved).not.toHaveBeenCalled();
 expect(fetch.mock.calls.every(([url,init])=>url.endsWith("/enterprise/text-choice")&&(init?.method??"GET")==="GET")).toBe(true);
 client.clear();
});

it("admits a selectable enterprise-owned model without a reference price",async()=>{
 const client=prepare(),user=userEvent.setup();
 const owned={...b,source:"enterprise",billingMode:"usage_only",reference:{id:"um-owned",version:"v1"},channelName:"企业模型"};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({organizationId:scope.organizationId,view:{revision:"prior",current:a,options:[owned]}})));
 render(<QueryClientProvider client={client}><EnterpriseTextChoice scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"切换"}));
 await user.click(screen.getByRole("radio",{name:/企业模型/}));
 expect(screen.getByText("企业向服务商付费，不扣硕米点数")).toBeVisible();
 expect(screen.getByText((_,element)=>element?.tagName==="P"&&element.textContent==="企业自有 · 企业向服务商付费，不扣硕米点数。")).toBeVisible();
 expect(screen.getByRole("button",{name:"确认切换"})).toBeEnabled();
 client.clear();
});

it.each([false,true])("edits a GRSai draft without replacing the first and checks evidence before granting access (%s)",async verified=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"grsai-responses-v1",name:"GRSai 文本渠道",revision:"1"};
 const connection={organizationId,connectionId,provider:"grsai",channel:"grsai-responses",region:"global",account:"default",
  revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://grsaiapi.com/v1"};
 const first={model:"gpt-6.2-sol",priceId:"price-sol-62",organizations:["org-a"],version:"first",publicationVersion:"first"};
 const second={model:"gpt-6.1-sol",priceId:"price-sol-61",organizations:["org-a"]};
 let publication={connectionId,priceId:"",organizations:[],textModels:[first,{...second,priceId:"",organizations:[],version:"first",publicationVersion:"first"}]},revision="first";
 const effectiveFrom=new Date(Date.now()-60_000).toISOString(),effectiveUntil=new Date(Date.now()+3_600_000).toISOString();
 const prices=[first,second].map(item=>({id:item.priceId,platformConnectionId:connectionId,version:item.priceId,channel:"grsai-responses",model:item.model,
  provider:"openai",region:"global",serviceType:"standard-sync",currency:"USD",usageVersion:"reference-text-totals-v1",sourceUrl:"https://developers.openai.com/api/docs/pricing",
  verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil,rates:{inputText:2000000,outputText:10000000,cachedInputText:0,inputImage:0,cachedInputImage:0,outputImage:0}}));
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",preview:null,revision:{id:"price-publication",
   scope:{organizationId,capability:"ai.models.official-prices"},parent:"NONE",schemaVersion:1,digest:"digest",actorId:scope.userId,publishedAt:effectiveFrom,key:"prices",
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices,fx:[
    {currency:"USD",version:"fx-1",rateDate:"2026-11-01",cnyMicrosPerCurrencyUnit:7000000,sourceUrl:"https://www.chinamoney.com.cn/",
     verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil}]}}}});
  if(url.endsWith("/"+connectionId+"/publish")){
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",expectedRevision:"first",channel:{connectionId,priceId:"",organizations:[]},textModel:second});
   revision="second";
   publication={...publication,textModels:[first,{...second,version:"second",publicationVersion:"second"}]};
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision,result:publication});
  }
  return Response.json({organizationId:scope.organizationId,canWrite:true,grsaiResponsesRegistration:true,channels:[{connection,revision,publication,verifiedTextModels:verified?[second.model]:[]}],organizations:["org-a"]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"管理渠道"}));
 await user.click(await screen.findByRole("button",{name:"GRSai 文本渠道"}));
 expect(screen.getByText(first.model)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"设置 "+second.model}));
 const dialog=within(screen.getByRole("dialog",{name:"设置文本型号"}));
 const price=dialog.getByRole("combobox",{name:"适用参考价"});
 expect(within(price).queryByRole("option",{name:/price-sol-62/})).not.toBeInTheDocument();
 await user.selectOptions(price,second.priceId);
 const grant=dialog.getByRole("checkbox",{name:"企业编号 org-a"});
 if(!verified){
  expect(grant).toBeDisabled();
  expect(dialog.getByRole("button",{name:"保存"})).toBeEnabled();
  expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
  client.clear();
  return;
 }
 await user.click(grant);
 await user.click(dialog.getByRole("button",{name:"保存"}));
 expect(await screen.findByRole("button",{name:"设置 "+second.model})).toBeVisible();
 expect(screen.getByRole("button",{name:"设置 "+first.model})).toBeVisible();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
 client.clear();
});

it.each([
 {model:"gpt-6.2-sol",template:"openai-responses-v1",provider:"openai",channel:"openai-direct",region:"global",currency:"USD",wrongCurrency:"CNY",
  sourceUrl:"https://developers.openai.com/api/docs/models/gpt-6.2-sol",baseUrl:"https://api.openai.com/v1",
  stock:{openAIResponsesRegistration:true,openAIResponsesOrganizations:["org-a"]}},
 {model:"qwen4-max",template:"bailian-responses-v1",provider:"bailian",channel:"bailian-responses",region:"cn-beijing",currency:"CNY",wrongCurrency:"USD",
  sourceUrl:"https://help.aliyun.com/zh/model-studio/qwen4-max",baseUrl:"https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
  stock:{bailianResponsesRegistration:true,bailianResponsesOrganizations:["org-a"]}},
])("keeps $model fixed and offers only its own reference price",async ({model,template,provider,channel,region,currency,wrongCurrency,sourceUrl,baseUrl,stock})=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template,name:"平台文本渠道",revision:"1"};
 const connection={organizationId,connectionId,provider,channel,region,account:"default",
  revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl};
 const effectiveFrom=new Date(Date.now()-60_000).toISOString(),effectiveUntil=new Date(Date.now()+3_600_000).toISOString();
 const exact={id:"official-price",platformConnectionId:connectionId,version:"price-version",channel,model,
  provider:provider==="bailian"?"qwen":provider,region,serviceType:"standard-sync",currency,usageVersion:"reference-text-totals-v1",
  sourceUrl,verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil,
  rates:{inputText:2000000,outputText:10000000,cachedInputText:0,inputImage:0,cachedInputImage:0,outputImage:0}};
 const publication={connectionId,priceId:"",organizations:[],textModels:[{model,priceId:exact.id,organizations:[],version:"second",publicationVersion:"second"}]};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",preview:null,revision:{id:"price-publication",
   scope:{organizationId,capability:"ai.models.official-prices"},parent:"NONE",schemaVersion:1,digest:"digest",actorId:scope.userId,publishedAt:effectiveFrom,key:"prices",
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",
    prices:[exact,{...exact,id:"wrong-currency",currency:wrongCurrency},{...exact,id:"general-price",platformConnectionId:undefined}],fx:[]}}}});
  if(url.endsWith("/"+connectionId+"/publish")){
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",expectedRevision:"first",channel:{connectionId,priceId:"",organizations:[]},
    textModel:{model,priceId:exact.id,organizations:[]}});
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"second",result:publication});
  }
  return Response.json({organizationId:scope.organizationId,canWrite:true,...stock,
   channels:[{connection,revision:"first",publication:{...publication,textModels:[{model,priceId:"",organizations:[],version:"first",publicationVersion:"first"}]}}],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"管理渠道"}));
 await user.click(await screen.findByRole("button",{name:"平台文本渠道"}));
 await user.click(screen.getByRole("button",{name:"设置 "+model}));
 const dialog=within(screen.getByRole("dialog",{name:"设置文本型号"}));
 expect(dialog.getByText("型号 "+model)).toBeVisible();
 expect(dialog.queryByRole("textbox",{name:"准确型号"})).not.toBeInTheDocument();
 expect(dialog.getByRole("checkbox",{name:"企业编号 org-a"})).toBeDisabled();
 const price=dialog.getByRole("combobox",{name:"适用参考价"});
 expect(await within(price).findByRole("option",{name:/official-price/})).toBeVisible();
 expect(within(price).queryByRole("option",{name:/wrong-currency|general-price/})).not.toBeInTheDocument();
 await user.selectOptions(price,exact.id);
 await user.click(dialog.getByRole("button",{name:"保存"}));
 await vi.waitFor(()=>expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1));
 client.clear();
});

it("chooses and clears one image purpose through its original receipt",async()=>{
 const client=prepare(),user=userEvent.setup();
 const option={reference:{id:"platform-product-image-planning-default",version:"vision-v1"},model:"qwen3.8-flash",channelName:"百炼"};
 const purpose="product.image.planning";
 let revision="NONE",selected=false;
 const output=(requestKey:string)=>Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey,revision,
  purpose,reference:selected?option.reference:null});
 const fetch=vi.fn(async (url:string,init:RequestInit={})=>{
  if(url.endsWith("/select")){
   const input=JSON.parse(String(init.body));
   expect(input).toEqual(selected
    ?{purpose,expectedRevision:"saved",reference:null,clear:true,expectedMemberId:"member"}
    :{purpose,expectedRevision:"NONE",reference:option.reference,qualification:"pair",expectedMemberId:"member"});
   selected=!selected;
   revision=selected?"saved":"cleared";
   return output(new Headers(init.headers).get("Idempotency-Key")!);
  }
  return Response.json({organizationId:scope.organizationId,view:{revision,choices:[
   {purpose,selected:selected?option:undefined,option,qualification:"pair",unavailable:false},
   {purpose:"product.image.single-fill",unavailable:true},
  ]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseImagePurposeChoices scope={scope} member="member" disabled={false} onSaved={async()=>{}}/></QueryClientProvider>);
 expect(await screen.findByText("此用途暂不可配置。")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"为本企业选用"}));
 expect(await screen.findByText("已为本企业选用。")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"恢复平台默认"}));
 expect(await screen.findByText("本企业跟随平台默认。")).toBeVisible();
 expect(fetch.mock.calls.filter(([,req])=>req?.method==="POST")).toHaveLength(2);
 client.clear();
});

it("continues the original capped probe after the payer is busy and requires a fresh confirmation",async()=>{
 const client=prepare(),user=userEvent.setup(), connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const organizationId="platform-model-channel-owner";
 const connection={organizationId,connectionId,provider:"bailian",channel:"bailian-responses",region:"cn-beijing",
  account:"default",revision:"1",enabled:true,keyPresent:true,models:[],
  registration:{organizationId,connectionId,template:"bailian-responses-v1",name:"百炼千问",revision:"1"},
  baseUrl:"https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"};
 const publication={connectionId,priceId:"",organizations:[],textModels:[{model:"qwen4-max",priceId:"beijing-qwen",organizations:[],version:"model-version",publicationVersion:"draft"}]};
 const normal={inputTokens:75,outputTokens:27,referenceCostMicros:1560};
 const capped={inputTokens:84,outputTokens:32,referenceCostMicros:1800};
 const effectiveFrom=new Date(Date.now()-60_000).toISOString(),effectiveUntil=new Date(Date.now()+3_600_000).toISOString();
 let submissions=0;
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",preview:null,revision:{
   id:"prices",scope:{organizationId,capability:"ai.models.official-prices"},parent:"NONE",schemaVersion:1,
   digest:"digest",actorId:scope.userId,publishedAt:effectiveFrom,key:"prices",
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",fx:[],
    prices:[{id:"beijing-qwen",platformConnectionId:connectionId,version:"price-version",provider:"qwen",model:"qwen4-max",
     channel:"bailian-responses",region:"cn-beijing",currency:"CNY",serviceType:"standard-sync",usageVersion:"reference-text-totals-v1",
     sourceUrl:"https://help.aliyun.com/",verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil,
     rates:{inputText:2000000,outputText:8000000,cachedInputText:0,inputImage:0,cachedInputImage:0,outputImage:0}}]}}
  }});
  if(url.endsWith("/platform-channels"))return Response.json({organizationId:scope.organizationId,canWrite:true,bailianVerificationAvailable:true,channels:[{connection,publication,revision:"draft"}],organizations:[]});
  if(!url.endsWith("/bailian-verification"))return Response.json({code:"NOT_FOUND"},{status:404});
  const submitted=init.method==="POST";
  if(submitted) {
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",credentialRevision:"1",intent:submissions?{action:"continue-capped",revision:"normal-finished"}:{action:"start"}});
   submissions++;
  }
  const result=submissions===0?{connectionId,status:"not-started"}:
   submissions===1?{connectionId,status:"checking",continuation:"capped",verificationRevision:"normal-finished",normal}:
    {connectionId,status:"verified",normal,capped};
  return Response.json({organizationId:scope.organizationId,result,
   ...(submitted?{actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key")}:{})});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"qwen4-max · 百炼千问"}));
 await user.click(await screen.findByRole("button",{name:"验证调用"}));
 await user.click(await screen.findByRole("button",{name:"继续核验"}));
 expect(screen.getByText("普通回复已核对，本次只发送一条输出上限测试。")).toBeVisible();
 expect(submissions).toBe(1);
 await user.click(screen.getByRole("button",{name:"确认继续核验"}));
 expect(await screen.findByText(/回复和用量已核对。开放前/)).toBeVisible();
 expect(submissions).toBe(2);
 client.clear();
});

it("filters enterprise options and refuses a quote that changed without a selection revision change",async()=>{
 const client=prepare(),user=userEvent.setup();
 const view={revision:"prior",current:a,options:[a,b],purposes:["aiworkbench_chat_intent","aiworkbench_skill_authoring","shop.operations-diagnosis.decision","product.title"]};
 const original={organizationId:scope.organizationId,view};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json(original)));
 render(<QueryClientProvider client={client}><EnterpriseTextChoice scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"切换"}));
 const dialog=within(screen.getByRole("dialog"));
 expect(dialog.getByText(/跟随默认的用途会随之切换，单独指定的用途不变/)).toBeVisible();
 await user.click(dialog.getByText(/查看跟随默认的用途/));
 expect(dialog.getByText(/Chat 意图判断、技能编写、店铺诊断、商品标题/)).toBeVisible();
 await user.type(dialog.getByRole("searchbox",{name:"搜索型号或渠道"}),"渠道乙");
 expect(dialog.queryByRole("radio",{name:/渠道甲/})).toBeNull();
 await user.click(dialog.getByRole("radio",{name:/渠道乙/}));
 expect(dialog.getByRole("button",{name:"确认切换"})).toBeEnabled();
 act(()=>{client.setQueryData(["model-services",scope,"text-choice"],{...original,view:{...view,options:[a,{...b,quote:"new-quote"}]}});});
 await waitFor(()=>expect(dialog.getByRole("button",{name:"确认切换"})).toBeDisabled());
 client.clear();
});

function prepareLikeNamedModels(firstEmpty=false) {
 const client=prepare(),user=userEvent.setup(),organizationId="platform-model-channel-owner";
 const channels=["渠道甲","渠道乙"].map((name,i)=>{
  const connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d"+i;
  const registration={organizationId,connectionId,template:"grsai-responses-v1",name,revision:"1"};
  const connection={organizationId,connectionId,provider:"grsai",channel:"grsai-responses",region:"global",account:"default",
   revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://grsaiapi.com/v1"};
  const model={model:"gpt-6.2-sol",priceId:"",organizations:i?["org-a"]:[],version:"first",publicationVersion:"first"};
  return {connection,revision:"first",publication:{connectionId,priceId:"",organizations:[],textModels:[model]},verifiedTextModels:i?[model.model]:[]};
 });
 const result={organizationId:scope.organizationId,canWrite:false,channels,organizations:["org-a"]};
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>url.endsWith("/platform-prices")?Response.json({status:"UNCONFIGURED",preview:null,revision:null}):
  Response.json(firstEmpty?{...result,channels:[{...channels[0],publication:undefined},channels[1]]}:result)));
 return {client,user,result};
}

it.each(["account","overview"])("shows only the selected account and model's purpose evidence in %s",async entry=>{
 const {client,user,result}=prepareLikeNamedModels();
 const [first,second]=result.channels,model=first.publication.textModels[0].model;
 const data={...result,channels:[
  {...first,plainChatVerificationAvailable:true,verifiedPurposes:[{model:"different",purposes:["product.content.title"]}]},
  {...second,verifiedPurposes:[{model,purposes:["aiworkbench_chat_plan","product.content.decision","product_agent_decision",...(entry==="account"?["product.content.title"]:[])],plainChatReady:true}],
   planningAvailable:[model],sellingPointsAvailable:["different"]},
 ]};
 const fetch=vi.fn(async(url:string)=>url.endsWith("/platform-prices")?Response.json({status:"UNCONFIGURED",preview:null,revision:null}):Response.json(data));
 vi.stubGlobal("fetch",fetch);
 const view=(connectionId:string)=><QueryClientProvider client={client}><PlatformChannelConfiguration workspace scope={scope} member="member" onSaved={async()=>{}}
  {...(entry==="account"?{initialTextView:"channels" as const,providerRoute:{location:{step:"detail" as const,connectionId},go:vi.fn()}}:{})}/></QueryClientProvider>;
 const {rerender}=render(view(first.connection.connectionId));
 const records=()=>screen.getByRole("region",{name:"用途核验"});
 expect(await screen.findByRole("region",{name:"用途核验"})).toHaveTextContent("暂无单独的用途核验记录");
 expect(records()).not.toHaveTextContent(/普通聊天|生成商品标题/);
 if(entry==="account")rerender(view(second.connection.connectionId));
 else await user.click(screen.getByRole("button",{name:model+" · 渠道乙"}));
 await waitFor(()=>expect(records()).toHaveTextContent("普通聊天"));
 expect(records()).toHaveTextContent(/Chat 任务规划.*商品内容.*商品规划/);
 if(entry==="account")expect(records()).toHaveTextContent("商品内容 · 商品标题 · 商品规划");
 else expect(records()).not.toHaveTextContent("商品内容 · 商品标题 · 商品规划");
 expect(records()).not.toHaveTextContent(/生成商品标题|卖点|已开放/);
 expect(fetch.mock.calls.every(([url])=>url.endsWith("/platform-prices")||url.endsWith("/platform-channels"))).toBe(true);
 client.clear();
});

it("filters multi-capability models by account and clears unrelated details without network probes",async()=>{
 const {client,result,user}=prepareLikeNamedModels();
 const [first,second]=result.channels,model=first.publication.textModels[0];
 const data={...result,channels:[
  {...first,publication:{...first.publication,textModels:[model,{...model,model:"new-unclassified"}]},
   modelAbilities:[{model:model.model,abilities:["generation","editing"]}]},
  {...second,modelAbilities:[{model:model.model,abilities:["text","vision"]}]},
 ]};
 const fetch=vi.fn(async(url:string)=>url.endsWith("/platform-prices")?Response.json({status:"UNCONFIGURED",preview:null,revision:null}):Response.json(data));
 vi.stubGlobal("fetch",fetch);
 const page=(category:"all"|"text"|"generation"|"editing"|"vision"|"unknown")=><QueryClientProvider client={client}>
  <PlatformChannelConfiguration category={category} workspace scope={scope} member="member" onSaved={async()=>{}}/>
 </QueryClientProvider>;
 const {rerender}=render(page("all"));
 const one=model.model+" · 渠道甲",two=model.model+" · 渠道乙";
 await user.click(await screen.findByRole("button",{name:two}));
 for(const [kind,visible,hidden] of [["generation",one,two],["editing",one,two],["text",two,one],["vision",two,one]] as const){
  rerender(page(kind));
  expect(screen.getByRole("button",{name:visible})).toHaveAttribute("aria-pressed","true");
  expect(screen.queryByRole("button",{name:hidden})).toBeNull();
  expect(screen.queryByRole("button",{name:/new-unclassified/})).toBeNull();
  if(kind!=="text")expect(screen.queryByRole("region",{name:"型号参考价"})).toBeNull();
 }
 rerender(page("unknown"));
 expect(screen.getByRole("heading",{name:"new-unclassified"})).toBeVisible();
 expect(screen.queryByRole("heading",{name:model.model})).toBeNull();
 await user.type(screen.getByRole("searchbox"),"missing");
 expect(screen.queryByRole("heading",{name:"new-unclassified"})).toBeNull();
 expect(fetch.mock.calls.every(([url])=>/\/(platform-prices|platform-channels)$/.test(url))).toBe(true);
 client.clear();
});

it.each([true,false])("keeps the implicit model's account across a provider refresh (original remains: %s)",async remains=>{
 const {client,user,result}=prepareLikeNamedModels(true);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration workspace scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 const model=(name:string)=>screen.getByRole("button",{name:"gpt-6.2-sol · 渠道"+name});
 await user.click(await screen.findByRole("button",{name:"配置与测试"}));
 expect(screen.getByRole("heading",{name:"渠道乙"})).toBeVisible();
 const [first,second]=result.channels;
 await act(async()=>{client.setQueryData(["model-services",scope,"platform-channels"],{
  ...result,channels:[first,remains?second:{...second,publication:undefined}],
 })});
 await user.click(screen.getByRole("button",{name:"返回型号列表"}));
 expect(model("甲")).toHaveAttribute("aria-pressed","false");
 if(remains){
  expect(model("乙")).toHaveAttribute("aria-pressed","true");
  expect(screen.getByRole("region",{name:"型号开放企业"})).toHaveTextContent("企业编号 org-a");
 }else{
  expect(screen.getByRole("alert")).toHaveTextContent("该型号已不在当前渠道中，请重新选择。");
  expect(screen.queryByRole("region",{name:"型号开放企业"})).toBeNull();
 }
 client.clear();
});

it("returns from either embedded provider entry to the filtered model and selected channel",async()=>{
 const {client,user}=prepareLikeNamedModels();
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration workspace scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 const filter=()=>screen.getByRole("searchbox",{name:"搜索型号或渠道"});
 const model=()=>screen.getByRole("button",{name:"gpt-6.2-sol · 渠道乙"});
 await screen.findByRole("searchbox",{name:"搜索型号或渠道"});
 await user.type(filter(),"渠道乙");
 await user.click(model());
 for(const name of ["配置与测试","查看平台服务账号"]) {
  await user.click(screen.getByRole("button",{name}));
  expect(screen.getByRole("heading",{name:name==="配置与测试"?"渠道乙":"渠道甲"})).toBeVisible();
  await user.click(screen.getByRole("button",{name:"返回型号列表"}));
  expect(filter()).toHaveValue("渠道乙");
  expect(model()).toHaveAttribute("aria-pressed","true");
  expect(screen.getByRole("region",{name:"型号开放企业"})).toHaveTextContent("企业编号 org-a");
 }
 client.clear();
});

it("keeps like-named models separate, including when filtering and inspecting read-only access",async()=>{
 const {client,user}=prepareLikeNamedModels();
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 const filter=await screen.findByRole("searchbox",{name:"搜索型号或渠道"});
 await user.type(filter,"渠道乙");
 expect(screen.queryByRole("button",{name:/渠道甲/})).toBeNull();
 await user.click(screen.getByRole("button",{name:"gpt-6.2-sol · 渠道乙"}));
 expect(screen.getByRole("region",{name:"型号开放企业"})).toHaveTextContent("企业编号 org-a");
 expect(screen.getByRole("region",{name:"型号调用与用量"})).toHaveTextContent("已核对这个服务");
 expect(screen.queryByRole("button",{name:"调整开放企业"})).toBeNull();
 await user.clear(filter);
 await user.click(screen.getByRole("button",{name:"gpt-6.2-sol · 渠道甲"}));
 expect(screen.getByRole("region",{name:"型号开放企业"})).not.toHaveTextContent("企业编号 org-a");
 expect(screen.getByRole("region",{name:"型号调用与用量"})).toHaveTextContent("尚未确认这个服务能否用于当前任务");
 await user.type(filter,"渠道乙");
 expect(screen.queryByRole("region",{name:"型号开放企业"})).toBeNull();
 expect(screen.getByRole("button",{name:"gpt-6.2-sol · 渠道乙"})).toHaveAttribute("aria-pressed","false");
 client.clear();
});

it("withdraws all Mini access through the original channel when the price service is unavailable",async()=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"openai-mini-v1",name:"官方渠道",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:a.channel,region:"global",account:"default",
  revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 let publication={connectionId,priceId:"mini-price",organizations:["org-a"]};
 const submitted=vi.fn();
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({code:"UNAVAILABLE"},{status:503});
  if(url.endsWith("/"+connectionId+"/publish")){
   submitted(JSON.parse(String(init.body)));
   publication={...publication,organizations:[]};
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"next",result:publication});
  }
  return Response.json({organizationId:scope.organizationId,canWrite:true,channels:[{connection,revision:"prior",publication}],organizations:["org-b"]});
 }));
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:a.model+" · 官方渠道"}));
 expect(await screen.findByText("暂时无法读取参考价。")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"调整开放企业"}));
 expect(screen.getByRole("checkbox",{name:"企业编号 org-b"})).toBeDisabled();
 await user.click(screen.getByRole("checkbox",{name:"企业编号 org-a"}));
 expect(screen.getByText("新增 0 家 · 收回 1 家")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"保存开放范围"}));
 expect(await screen.findByText("未开放")).toBeVisible();
 expect(submitted).toHaveBeenCalledExactlyOnceWith({expectedMemberId:"member",expectedRevision:"prior",channel:publication});
 client.clear();
});

it("requires an explicit choice to resume combined copy with the enterprise default",async()=>{
 const client=prepare(),user=userEvent.setup(),purpose="product.content.default";
 let saved=false;
 const fetch=vi.fn(async(_url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   expect(JSON.parse(String(init.body))).toEqual({purpose,expectedMemberId:"member",expectedRevision:"r1",reference:null,clear:true,confirmCombined:true});
   saved=true;
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"r2",purpose,reference:null});
  }
  const row={purpose,category:"text",current:a,default:a,specified:false,combinedNeedsConfirmation:saved?undefined:true};
  return Response.json({organizationId:scope.organizationId,view:{revision:saved?"r2":"r1",rows:[row],options:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} onSaved={async()=>{}}/></QueryClientProvider>);
 expect(await screen.findByText(/多项文案生成已暂停/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"设置商品内容智能体默认模型"}));
 const dialog=within(screen.getByRole("dialog"));
 const follow=await dialog.findByRole("radio",{name:/跟随企业设置/});
 expect(follow).not.toBeChecked();
 expect(dialog.getByRole("button",{name:"保存选择"})).toBeDisabled();
 await user.click(follow);
 await user.click(dialog.getByRole("button",{name:"保存选择"}));
 await waitFor(()=>expect(screen.queryByText(/多项文案生成已暂停/)).toBeNull());
 expect(saved).toBe(true);
 client.clear();
});

it("pins the content agent model even when equal to the default, then restores the changed default",async()=>{
 const user=userEvent.setup(),client=prepare(),purpose="product.content.default";
 let pinned=false,revision="r1";
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   expect(JSON.parse(String(init.body))).toEqual({purpose,expectedMemberId:"member",expectedRevision:revision,
    ...(pinned?{clear:true,reference:null}:{reference:ref,quote:a.quote})});
   pinned=!pinned;revision=pinned?"r2":"r3";
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),
    revision,purpose,reference:pinned?ref:null});
  }
  const options=url.endsWith("/options/"+purpose);
  const currentDefault=revision==="r1"?a:b;
  const row={purpose,category:"text",current:pinned?a:currentDefault,default:currentDefault,specified:pinned};
  const child={...row,purpose:"product.content.title",specified:false,defaultFromAgent:pinned||undefined,default:row.current};
  return Response.json({organizationId:scope.organizationId,view:{revision,rows:options?[row]:[row,child],options:options?[a,b]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} onSaved={async()=>{}}/></QueryClientProvider>);
 const open=async()=>{const button=await screen.findByRole("button",{name:"设置商品内容智能体默认模型"});await waitFor(()=>expect(button).toBeEnabled());await user.click(button);return within(screen.getByRole("dialog"))};
 const dialog=await open();
 await user.click(await dialog.findByRole("radio",{name:/^渠道甲/}));
 await user.click(dialog.getByRole("button",{name:"保存选择"}));
 expect(await screen.findByText("单独指定")).toBeVisible();
 expect(screen.getByText("跟随智能体默认")).toBeVisible();
 const reset=await open();
 await user.click(await reset.findByRole("radio",{name:/跟随企业设置.*渠道乙/}));
 await user.click(reset.getByRole("button",{name:"保存选择"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(screen.getAllByText("跟随企业设置")).toHaveLength(2);
 expect(revision).toBe("r3");
});

it.each([["product.content.title","生成商品标题"],["product.title","商品标题"]])("retains a withdrawn %s binding and verifies a lost reset response against the original purpose",async(purpose,label)=>{
 const user=userEvent.setup(),client=prepare();
 const stale={...a,channel:"UNKNOWN",ready:false,reason:"PLATFORM_ACCESS_WITHDRAWN",quote:undefined};
 let key="",writes=0,checks=0;
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   key=new Headers(init.headers).get("Idempotency-Key")!;
   writes++;
   throw new TypeError("disconnected");
  }
  if(url.endsWith("/receipts/"+key)){
   checks++;
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:key,revision:"r2",
    purpose:checks===1?"product.content.description":purpose,reference:null});
  }
  const row={purpose,category:"text",current:checks===2?undefined:stale,specified:checks!==2};
  return Response.json({organizationId:scope.organizationId,view:{revision:checks===2?"r2":"r1",rows:[row],options:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 const mount=()=>render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} onSaved={async()=>{}}/></QueryClientProvider>);
 const page=mount();
 expect(await screen.findByText("渠道甲")).toBeVisible();
 if(purpose==="product.title")expect(screen.getByText(/两项标题业务尚未全部可用/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"设置"+label}));
 const dialog=within(screen.getByRole("dialog"));
 await user.click(await dialog.findByRole("radio",{name:/跟随企业设置/}));
 await user.click(dialog.getByRole("button",{name:"保存选择"}));
 await dialog.findByText(/结果暂未确认/);
 page.unmount();mount();
 expect(await screen.findByText(label+" · 恢复跟随的结果待核实。请先查询本次结果。")).toBeVisible();
 await user.click(await screen.findByRole("button",{name:"查询本次结果"}));
 await screen.findByText(/结果暂未确认/);
 await user.click(screen.getByRole("button",{name:"查询本次结果"}));
 expect(await screen.findByText("跟随企业设置")).toBeVisible();
 expect(checks).toBe(2);
 expect(writes).toBe(1);
});

it("keeps the single Responses template fixed even when directory reading is allowed",async()=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"openai-responses-v1",name:"固定模板",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",preview:null,revision:null});
  return Response.json({organizationId:scope.organizationId,canWrite:true,openAIResponsesRegistration:true,
   providerOperations:{directoryTemplates:[],directoryTarget:{connectionId,revision:"1"}},channels:[{connection,revision:"NONE"}],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration workspace initialTextView="channels"
  providerRoute={{location:{step:"detail",connectionId},go:vi.fn()}} scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加型号"}));
 const dialog=within(screen.getByRole("dialog",{name:"添加文本型号"}));
 expect(dialog.queryByRole("region",{name:"从提供方选型号"})).toBeNull();
 expect(dialog.getByText("型号 gpt-6.2-sol")).toBeVisible();
 expect(dialog.queryByRole("textbox")).toBeNull();
 expect(fetch.mock.calls.some(([url])=>url.includes("/model-directory"))).toBe(false);
 client.clear();
});

it.each([true,false,"expired"] as const)("stops on an expired selection or recovers a lost receipt with the original key (%s)",async committed=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"openai-mini-v1",name:"测试渠道",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 let revision="NONE";
 const textModels:{model:string;priceId:string;organizations:string[];version:string;publicationVersion:string}[]=[];
 const keys:string[]=[];
 let lostBody="";
 const publication={connectionId,priceId:"",organizations:[],textModels};
 const receipt=()=>Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:keys.at(-1),registeredText:true,credentialRevision:"1",revision,result:publication});
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"EMPTY",preview:null});
  if(url.endsWith("/model-directory"))return Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:"member",expectedRevision:"1",connectionId,
   result:{status:"listed",checkedAt:"2026-12-15T00:00:00Z",models:["gpt-4.1-2025-04-14","gpt-5.3-codex","gpt-5.4-nano-2026-03-17"]}});
  if(url.endsWith("/publish")){
   const key=new Headers(init.headers).get("Idempotency-Key")!;
   if(committed==="expired")return Response.json({code:"NEEDS_CONFIGURATION"},{status:409});
   if(keys.length===2){
    expect(key).toBe(keys[1]);expect(init.body).toBe(lostBody);
   }else{expect(keys).not.toContain(key);keys.push(key)}
   const body=JSON.parse(String(init.body));
   expect(body.expectedRevision).toBe(revision);expect(body.expectedConnectionRevision).toBe("1");
   expect(body.modelAction).toBe("register");expect(body.capabilityProfile).toBe("openai-responses-v1");expect(body.registeredText).toBe(true);
   expect(body.channel).toEqual({connectionId,priceId:"",organizations:[]});
   expect(body.expectedMemberId).toBe("member");
   expect(body.textModel).toEqual({model:keys.length===1?"gpt-4.1-2025-04-14":"gpt-5.3-codex",priceId:"",organizations:[]});
   if(keys.length===2&&!committed&&!lostBody){lostBody=String(init.body);throw Error("offline")}
   revision="rev-"+keys.length;
   textModels.push({...body.textModel,version:revision,publicationVersion:revision});
   if(keys.length===2&&committed)throw Error("lost");
   return receipt();
  }
  if(url.endsWith("/registered-text-receipts/"+keys.at(-1)))return committed?receipt():Response.json({code:"NOT_FOUND"},{status:404});
  return Response.json({organizationId:scope.organizationId,canWrite:true,openAIResponsesRegistration:true,providerOperations:{directoryTemplates:[],directoryTarget:{connectionId,revision:"1"}},channels:[{connection,revision:"NONE",registeredText:{revision,models:textModels}}],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 const mount=()=>render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 const first=mount();
 await user.click(await screen.findByRole("button",{name:"管理渠道"}));await user.click(await screen.findByRole("button",{name:"测试渠道"}));
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 const dialog=within(screen.getByRole("dialog",{name:"添加文本型号"}));
 for(const model of ["gpt-4.1-2025-04-14","gpt-5.3-codex","gpt-5.4-nano-2026-03-17"]){
  await user.click(await dialog.findByRole("button",{name:"选择型号 "+model}));
 }
 await user.click(dialog.getByRole("button",{name:"添加型号"}));
 if(committed==="expired"){
  expect(await dialog.findByText(/gpt-4.1-2025-04-14 · 添加失败，请重新获取型号列表后再选择/)).toBeVisible();
  expect(fetch.mock.calls.filter(([url])=>url.endsWith("/publish"))).toHaveLength(1);
  client.clear();return;
 }
 expect(await dialog.findByText(/gpt-5.3-codex · 结果待核实/)).toBeVisible();expect(dialog.getByText(/gpt-5.4-nano-2026-03-17 · 未处理/)).toBeVisible();
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/model-directory"))).toHaveLength(1);
 expect(keys).toHaveLength(2);first.unmount();mount();
 await user.click(await screen.findByRole("button",{name:"查询本次结果"}));
 await waitFor(()=>expect(fetch.mock.calls.some(([url])=>url.endsWith("/registered-text-receipts/"+keys[1]))).toBe(true));
 if(!committed)await user.click(await screen.findByRole("button",{name:"用原请求号重新提交"}));
 expect(await screen.findByText("已保存。")).toBeVisible();
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/publish"))).toHaveLength(committed?2:3);
 expect(keys).toHaveLength(2);
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST").every(([url])=>url.endsWith("/model-directory")||url.endsWith("/publish"))).toBe(true);
 client.clear();
});

const chatPlan="aiworkbench_chat_plan";
const sharedMini={...a,plainChatReady:true,billingMode:"platform_points",price:{
 unitVersion:"ai-micropoint-v1",priceVersion:"mini-v1",fxVersion:"fx-v1",currency:"USD",cnyMicrosPerCurrencyUnit:7000000,
 model:a.model,channel:a.channel,usageVersion:"openai-text-v1",
 rates:{inputText:750000,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:4500000,outputImage:0},
}};
const noDedicatedChat={revision:"NONE",channels:[],models:[]};

it("keeps a previous shared Chat planning pin visible and only lets an administrator remove it",async()=>{
 const client=prepare(), user=userEvent.setup(), writes:unknown[]=[];
 const pinned={...sharedMini,plainChatReady:undefined,model:"previous-planner",price:{...sharedMini.price,model:"previous-planner"}};
 const inherited={...b,model:"inherited",billingMode:"usage_only",source:"enterprise"};
 const chat={purpose:"commerce.goal.decision",category:"text",specified:false,current:inherited};
 const read=vi.fn(async(url:string,init?:RequestInit)=>{
  const organizationId=scope.organizationId;
  if(init?.method==="POST"){
   writes.push([url,JSON.parse(String(init.body))]);
   return Response.json({organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"r2",purpose:chatPlan,reference:null});
  }
  const plan={purpose:chatPlan,category:"text",specified:!writes.length,current:writes.length?inherited:pinned,default:inherited};
  const options=url.endsWith("/options/"+chatPlan);
  return Response.json({organizationId,view:{revision:writes.length?"r2":"r1",rows:options?[plan]:[chat,plan],options:options?[pinned,inherited]:[]}});
 });
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}>
  <PurposeShortcut scope={scope} text/>
  <EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" conversationRoute="SELECTED" onSaved={async()=>{}}/>
 </QueryClientProvider>);
 const legacy=within(await screen.findByRole("region",{name:"原任务规划设置"}));
 expect(legacy.getByText("previous-planner")).toBeVisible();
 expect(legacy.queryByRole("button",{name:/设置任务规划/})).toBeNull();
 expect(screen.queryByRole("button",{name:/Chat 专项设置/})).toBeNull();
 expect(screen.getByRole("button",{name:"单独指定 1"})).toBeVisible();
 await user.click(legacy.getByRole("button",{name:"取消原任务规划指定"}));
 const dialog=within(screen.getByRole("dialog"));
 const confirm=await dialog.findByRole("button",{name:"确认取消指定"});
 await waitFor(()=>expect(confirm).toBeEnabled());
 expect(dialog.queryByRole("radio")).toBeNull();
 expect(dialog.queryByRole("searchbox")).toBeNull();
 expect(writes).toHaveLength(0);
 await user.click(confirm);
 await waitFor(()=>expect(screen.queryByRole("region",{name:"原任务规划设置"})).toBeNull());
 expect(writes).toEqual([[expect.stringMatching(/model-purposes\/select$/),{expectedMemberId:"member",purpose:chatPlan,expectedRevision:"r1",reference:null,clear:true}]]);
 expect(screen.getByRole("link",{name:"按业务选模型"})).toHaveTextContent("1 项跟随默认 · 0 项单独指定");
 expect(screen.getByRole("button",{name:"全部 1"})).toBeVisible();
 client.clear();
});

it("keeps ordinary Chat selection available without an independent planning chooser before shared activation",async()=>{
 const client=prepare(),user=userEvent.setup(),chat={purpose:"commerce.goal.decision",category:"text",specified:false};
 const plan={purpose:chatPlan,category:"text",specified:false,current:sharedMini};
 const read=vi.fn(async(url:string)=>Response.json({organizationId:scope.organizationId,
  view:url.endsWith("/registered-chat")?noDedicatedChat:{revision:"r1",rows:[chat,plan],options:[]}}));
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}>
  <EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" conversationRoute="UNSELECTED" plainChat onSaved={async()=>{}}/>
 </QueryClientProvider>);
 const plain=within(await screen.findByRole("region",{name:"普通聊天"}));
 await waitFor(()=>expect(plain.getByText(sharedMini.model)).toBeVisible());
 expect(screen.queryByText(/普通聊天与任务规划/)).toBeNull();
 expect(screen.queryByRole("button",{name:/设置任务规划/})).toBeNull();
 await user.type(screen.getByRole("searchbox"),"任务规划");
 expect(screen.queryByRole("button",{name:/设置.*任务规划/})).toBeNull();
 client.clear();
});

it.each([["product.research.decision","市场调研"],["product.selection.decision","商品选品"]])(
 "shows qualified platform and owned models for %s with payer-specific labels",async(purpose,label)=>{
 const client=prepare(),user=userEvent.setup();
 const owned={...b,model:"qualified-owned",billingMode:"usage_only",source:"enterprise"};
 const platform={...sharedMini,plainChatReady:undefined,model:"qualified-platform",price:{...sharedMini.price,model:"qualified-platform"}};
 const current={...owned,model:"missing-purpose",ready:false,reason:"OPEN_CONSUMER_MISSING",quote:undefined,billingMode:undefined};
 const row={purpose,category:"text",specified:false,current,default:current};
 const read=vi.fn(async(url:string,init?:RequestInit)=>{
  expect(init?.method??"GET").toBe("GET");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows:[row],options:url.endsWith("/options/"+purpose)?[platform,owned]:[]}});
 });
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}>
  <EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/>
 </QueryClientProvider>);
 const business=within(await screen.findByRole("region",{name:label}));
 expect(business.getByText(/当前型号.*平台.*自有/)).toBeVisible();
 await user.click(business.getByRole("button",{name:"设置"+label}));
 const dialog=within(screen.getByRole("dialog"));
 expect(await dialog.findByRole("radio",{name:/qualified-owned.*企业向服务商付费/})).toBeEnabled();
 expect(dialog.getByRole("radio",{name:/qualified-platform.*硕米点数扣除/})).toBeEnabled();
 await user.click(dialog.getByRole("button",{name:"取消"}));
 client.clear();
});

it("keeps unconfigured purposes separate from invalid choices and exposes broken steps immediately",async()=>{
 const client=prepare(),user=userEvent.setup();
 const rows=[
  {purpose:"aiworkbench_chat_intent",category:"text",specified:false},
  {purpose:"aiworkbench_store_route",category:"text",specified:true,current:{...b,model:"旧设置",ready:false,quote:undefined,reason:"CHANNEL_DISABLED"}},
  {purpose:"product.content.description",category:"text",specified:false},
  {purpose:chatPlan,category:"text",specified:false,current:a},
 ];
 const fetch=vi.fn(async()=>Response.json({organizationId:scope.organizationId,view:{revision:"v1",rows,options:[]}}));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 expect(await screen.findByText(/原配置 · 旧设置/)).toBeVisible();
 expect(screen.getByRole("button",{name:"未配置 2"})).toBeVisible();
 expect(screen.queryByText("理解对话意图，判断下一步要做什么")).toBeNull();
 await user.click(screen.getByRole("button",{name:"待处理 1"}));
 expect(screen.getByText(/原配置 · 旧设置/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"未配置 2"}));
 expect(screen.queryByText(/原配置 · 旧设置/)).toBeNull();
 expect(screen.getByText("理解对话意图，判断下一步要做什么")).toBeVisible();
 expect(fetch).toHaveBeenCalledTimes(1);
});

it("shows the visible mismatch between intent and skill authoring without claiming runtime admission",async()=>{
 const client=prepare(),user=userEvent.setup();
 const rows=[{purpose:chatPlan,category:"text",specified:false,current:a},
  {purpose:"aiworkbench_chat_intent",category:"text",specified:true,current:a},
  {purpose:"aiworkbench_skill_authoring",category:"text",specified:true,current:{...b,model:"skill-model"}}];
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({organizationId:scope.organizationId,view:{revision:"v1",rows,options:[]}})));
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 expect(await screen.findByText(/意图判断与技能编写.*型号不同/)).toBeVisible();
 const advanced=screen.getByRole("button",{name:/Chat 专项设置/});
 expect(advanced).toHaveAttribute("aria-expanded","false");
 await user.click(advanced);
 expect(screen.getByText("skill-model")).toBeVisible();
 await user.click(advanced);
 await user.type(screen.getByRole("searchbox"),"skill-model");
 expect(screen.getByText("skill-model")).toBeVisible();
});

it.each(["exact","already","other","unquoted"])("offers the original default editor in provider detail only for the matching tested account and version (%s)",async state=>{
 const client=prepare(),user=userEvent.setup(),connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const origin={connectionId,model:a.model,version:"draft-1",commerce:false};
 const exact={...a,source:"enterprise",billingMode:"usage_only",reference:{id:"um-first",version:"owned-v1-"+connectionId+".draft-1"}};
 const other={...exact,channelName:"渠道乙",reference:{id:"um-other",version:exact.reference.version.replace("92ff","22ff")}};
 const fetch=vi.fn(async(_url:string,init?:RequestInit)=>{
  if(init?.method==="POST")throw Error("no automatic selection");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",current:state==="already"?exact:undefined,
   options:state==="other"?[other]:[other,state==="unquoted"?{...exact,quote:undefined}:exact]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseTextChoice scope={scope} member="member" disabled={false}
  inline workspace providerEntry={origin} onSaved={async()=>{}}/></QueryClientProvider>);
 if(state==="exact"){
  await user.click(await screen.findByRole("button",{name:"设为默认文本模型"}));
  const dialog=within(screen.getByRole("dialog"));
  expect(dialog.getByRole("radio",{name:/渠道甲.*与入口账号和型号相符/})).not.toBeChecked();
  expect(dialog.getByRole("radio",{name:/渠道乙/})).not.toBeChecked();
  expect(dialog.queryByRole("button",{name:"确认切换"})).toBeNull();
 }else{
  expect(await screen.findByText(state==="already"?"已是企业默认文本模型":/暂不能设为企业默认文本模型/)).toBeVisible();
  expect(screen.queryByRole("button",{name:"设为默认文本模型"})).toBeNull();
 }
 expect(screen.queryByRole("button",{name:"切换文本模型"})).toBeNull();
 expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
 client.clear();
});

it("distinguishes identical shared Chat labels by eligibility without exposing references or quotes",async()=>{
 const client=prepare(),user=userEvent.setup(),purpose="commerce.goal.decision";
 const current={...a,source:"enterprise",model:"gpt-6-luna",billingMode:"usage_only",configurationOnly:true};
 const textOnly={...current,reference:b.reference,ready:false,billingMode:undefined,configurationOnly:undefined,quote:undefined,reason:"OPEN_CONSUMER_MISSING"};
 const rows=[{purpose,category:"text",specified:true,current,default:current}];
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  expect(init?.method??"GET").toBe("GET");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows,options:url.endsWith("/options/"+purpose)?[textOnly,current]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false}
  presentation="workspace" conversationRoute="SELECTED" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:/设置Chat/}));
 const modal=screen.getByRole("dialog"),dialog=within(modal);
 await dialog.findByRole("radio",{name:/当前指定/});
 for(const filter of ["","luna"]){
  if(filter)await user.type(dialog.getByRole("searchbox",{name:"搜索型号或渠道"}),filter);
  expect(dialog.getByRole("radio",{name:/跟随企业文本模型.*渠道甲.*gpt-6-luna/})).not.toBeChecked();
  const [disabled,selected]=dialog.getAllByRole("radio",{name:/同名选项.*渠道甲.*gpt-6-luna/});
  expect(disabled).toBeDisabled();
  expect(disabled).toHaveAccessibleName(/同名选项 1 · 仅有文本资格/);
  expect(selected).toBeChecked();
  expect(selected).toHaveAccessibleName(/同名选项 2 · 可选.*当前指定/);
  expect(selected).toHaveAccessibleName(/发起任务时会核验/);
 }
 for(const hidden of [a.reference.id,b.reference.id,a.quote])expect(modal).not.toHaveTextContent(hidden);
 expect(fetch).toHaveBeenCalledTimes(2);
 client.clear();
});
it("separates clearing a stale shared Chat selection from picking a disabled model",async()=>{
 const user=userEvent.setup(),client=prepare(),purpose="commerce.goal.decision";
 const unavailable={...a,source:"enterprise",model:"stale-model",ready:false,quote:undefined,reason:"OPEN_CONSUMER_MISSING"};
 const ready={...b,source:"enterprise",billingMode:"usage_only",model:"new-model",configurationOnly:true};
 const rows=[{purpose,category:"text",specified:true,current:unavailable,default:unavailable}];
 const fetch=vi.fn<(url:string,init?:RequestInit)=>Promise<Response>>(async url=>Response.json({organizationId:scope.organizationId,
  view:{revision:"r1",rows,options:url.endsWith("/options/"+purpose)?[unavailable,ready]:[]}}));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false}
  presentation="workspace" conversationRoute="SELECTED" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:/设置Chat/}));
 const dialog=within(screen.getByRole("dialog"));
 expect(await dialog.findByRole("radio",{name:/当前指定/})).toBeDisabled();
 const clear=dialog.getByRole("radio",{name:/取消共用模型/});
 expect(clear).not.toHaveAccessibleName(/暂不可选|渠道甲/);
 await user.click(clear);
 expect(clear).toBeChecked();
 expect(dialog.getByText(/普通聊天恢复原设置，经营任务暂停/)).toBeVisible();
 expect(dialog.queryByText(/指定后，普通聊天和经营任务都使用/)).toBeNull();
 expect(dialog.getByRole("button",{name:"取消共用模型"})).toBeEnabled();
 await user.click(dialog.getByRole("radio",{name:/渠道乙/}));
 expect(dialog.queryByText(/经营任务暂停/)).toBeNull();
 expect(dialog.getByText(/普通聊天和经营任务都使用/)).toBeVisible();
 await user.click(dialog.getByRole("button",{name:"取消"}));
 await user.click(screen.getByRole("button",{name:/取消共用模型 · Chat/}));
 expect(await screen.findByRole("radio",{name:/取消共用模型/})).toBeChecked();
 expect(screen.getByText(/普通聊天恢复原设置，经营任务暂停/)).toBeVisible();
 expect(fetch.mock.calls.every(([,init])=>(init?.method??"GET")==="GET")).toBe(true);
 client.clear();
});

it("explains a missing shared Chat route without presenting it as a missing price",async()=>{
 const client=prepare(),user=userEvent.setup();
 const purpose="commerce.goal.decision";
 const unavailable={...a,ready:false,reason:"OPEN_CONSUMER_MISSING",quote:undefined};
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>Response.json({organizationId:scope.organizationId,view:{
  revision:"r1",rows:[{purpose,category:"text",specified:false}],options:url.endsWith("/options/"+purpose)?[unavailable]:[]}})));
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false}
  presentation="workspace" conversationRoute="SELECTED" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:/设置Chat/}));
 const dialog=within(screen.getByRole("dialog"));
 expect(await dialog.findByRole("radio",{name:/平台.*共用 Chat/})).toBeDisabled();
 expect(dialog.queryByText("费用待确认")).toBeNull();
 client.clear();
});

it.each(["regular","expired","commerce","content"])("locates the requested enterprise account without preselecting it, %s",async action=>{
 const client=prepare(),user=userEvent.setup();
 const commerce=action==="commerce",purpose=commerce?"commerce.goal.decision":action==="content"?"product.content.default":"product.content.description";
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",version="version-1";
 const origin={connectionId,model:a.model,version,commerce,content:action==="content"};
 const exact={...a,source:"enterprise",billingMode:"usage_only",reference:{id:"um-account-a",version:(commerce?"commerce-v1-":"owned-v1-")+connectionId+"."+version}};
 const other={...exact,channelName:"渠道乙",reference:{id:"um-account-b",version:exact.reference.version.replace("92ff","22ff")}};
 const row={purpose,category:"text",specified:false};
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method==="POST")throw new Error("must not select from a link");
  const options=url.endsWith("/options/"+purpose)?action==="expired"?[other]:[other,exact]:[];
  return Response.json({organizationId:scope.organizationId,view:{revision:"v1",rows:[row],options}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" originModel={origin} onSaved={async()=>{}}/></QueryClientProvider>);
 if(!commerce&&!origin.content)await user.click(await screen.findByRole("button",{name:/^设置/}));
 const dialog=within(await screen.findByRole("dialog"));
 const wrong=await dialog.findByRole("radio",{name:/渠道乙/});
 expect(wrong).not.toBeChecked();
 const firstOwned=dialog.getAllByRole("radio")[1];
 if(action==="expired"){
  expect(dialog.getByText(/没有匹配入口账号、型号和版本的候选/)).toBeVisible();
  expect(dialog.queryByText("与入口账号和型号相符")).toBeNull();
 }else{
  expect(firstOwned).toBe(dialog.getByRole("radio",{name:/渠道甲.*与入口账号和型号相符/}));
  expect(firstOwned).not.toBeChecked();
 }
 expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
 client.clear();
});

it.each([["generation","image.generation.default"],["editing","product.image.manual"],["vision","aiworkbench_chat_image_question"]] as const)(
 "opens only the requested %s chooser without inferring an account or making a selection",async(media,purpose)=>{
 const client=prepare(),user=userEvent.setup();
 const origin={connectionId:"uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model:a.model,version:"draft-1",commerce:false,media};
 const category=media==="vision"?"multimodal":"image-generation";
 const row={purpose,category,specified:false};
 const option={...a,category,source:"enterprise",billingMode:"usage_only"};
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method==="POST")throw Error("no automatic selection");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows:[row],options:url.endsWith("/options/"+purpose)?[option]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false}
  imageDefaults presentation="workspace" originModel={origin} onSaved={async()=>{}}/></QueryClientProvider>);
 const dialog=within(await screen.findByRole("dialog"));
 expect(await dialog.findByRole("radio",{name:/渠道甲/})).not.toBeChecked();
 expect(dialog.queryByText("与入口账号和型号相符")).toBeNull();
 await user.click(dialog.getByRole("button",{name:"取消"}));
 expect(screen.queryByRole("dialog")).toBeNull();
 expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
 client.clear();
});

it("does not advertise ordinary chat or request its settings in a planning-only workspace",async()=>{
 const client=prepare();
 const row={purpose:chatPlan,category:"text",current:sharedMini,specified:true};
 const fetch=vi.fn(async(url:string)=>{
  expect(url).not.toContain("/registered-chat");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows:[row],options:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 expect(await screen.findByRole("region",{name:"Chat 任务规划"})).toHaveTextContent(a.model);
 expect(fetch.mock.calls.some(([url])=>url.endsWith("/registered-chat"))).toBe(false);
});

it.each(["Mini","Bailian","Moonshot"])("chooses the platform %s once for ordinary Chat and planning through the purpose owner",async provider=>{
 const model=provider==="Moonshot"?"catalog-text-2":"qwen-future-47",channel=provider==="Moonshot"?"moonshot-cn-chat-v1":"platform-bailian-text-setup-v1";
 const chatOption=provider==="Mini"?sharedMini:{...sharedMini,model,channel,channelName:undefined,
  price:{...sharedMini.price,model,channel,currency:"CNY",cnyMicrosPerCurrencyUnit:1000000,usageVersion:"reference-text-totals-v1"}};
 const client=prepare(),user=userEvent.setup(),writes:unknown[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  const organizationId=scope.organizationId;
  if(init.method==="POST"){
   writes.push([url,JSON.parse(String(init.body))]);
   return Response.json({organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),
    revision:"r2",purpose:chatPlan,reference:ref});
  }
  if(url.endsWith("/registered-chat"))return Response.json({organizationId,view:noDedicatedChat});
  const row={purpose:chatPlan,category:"text",current:writes.length?chatOption:undefined,specified:!!writes.length};
  return Response.json({organizationId,view:{revision:writes.length?"r2":"r1",rows:[row],
   options:url.endsWith("/options/"+chatPlan)?[chatOption,{...b,billingMode:"platform_points",price:sharedMini.price}]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} plainChat presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const chat=within(await screen.findByRole("region",{name:/普通聊天与任务规划/}));
 await user.click(chat.getByRole("button",{name:/设置Chat/}));
 const dialog=within(screen.getByRole("dialog"));
 const mini=await dialog.findByRole("radio",{name:new RegExp((provider==="Mini"?"渠道甲":provider==="Moonshot"?"月之暗面":"百炼")+".*从企业的硕米点数扣除.*普通聊天")});
 expect(dialog.getByRole("radio",{name:/渠道乙.*仅任务规划/})).toBeEnabled();
 await user.click(mini);
 expect(dialog.getByText(/普通聊天和任务规划.*共用/)).toBeVisible();
 expect(writes).toHaveLength(0);
 await user.click(dialog.getByRole("button",{name:"确认指定"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(writes).toEqual([["/api/model-route-pricing/enterprise/model-purposes/select",
  {purpose:chatPlan,expectedMemberId:"member",expectedRevision:"r1",reference:ref,quote:a.quote}]]);
 await user.type(screen.getByRole("searchbox"),"普通聊天");
 const selected=within(screen.getByRole("region",{name:/普通聊天与任务规划/}));
 expect(selected.getByText(chatOption.model)).toBeVisible();
 expect(selected.getByText(/从企业的硕米点数扣除/)).toBeVisible();
 expect(selected.getByRole("button",{name:/设置Chat/})).toHaveTextContent("单独指定");
 expect(screen.queryByText("型号未确认")).toBeNull();
 client.clear();
});

it("keeps a Chat override accessible in the shared chooser without duplicating the default action",async()=>{
 const client=prepare(),user=userEvent.setup();
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  const view=url.endsWith("/registered-chat")?{...noDedicatedChat,channels:[{connectionId,label:"自有账号",protocol:"chat-completions",credentialRevision:"1"}]}:
   {revision:"r1",rows:[{purpose:chatPlan,category:"text",current:sharedMini,default:sharedMini,specified:false}],options:[]};
  return Response.json({organizationId:scope.organizationId,view});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} plainChat presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const chat=within(await screen.findByRole("region",{name:/普通聊天与任务规划/}));
 expect(chat.getAllByRole("button")).toHaveLength(1);
 await user.click(chat.getByRole("button",{name:/设置Chat/}));
 const chooser=within(screen.getByRole("dialog"));
 await user.click(await chooser.findByRole("button",{name:"选择普通聊天模型"}));
 expect(screen.getByRole("dialog",{name:"选择普通聊天模型"})).toHaveTextContent("单独指定自有账号");
 expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});

it("keeps an unavailable dedicated account separate until its owner explicitly restores shared Chat",async()=>{
 const client=prepare(),user=userEvent.setup(),writes:unknown[]=[];
 const current={connectionId:"uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model:"dedicated-v1",protocol:"chat-completions",ready:false};
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  const organizationId=scope.organizationId;
  if(init.method==="POST"){
   writes.push([url,JSON.parse(String(init.body))]);
   return Response.json({organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),
    memberId:"member",revision:"d2",result:{useDefault:true}});
  }
  if(url.endsWith("/registered-chat"))return Response.json({organizationId,view:{revision:writes.length?"d2":"d1",
   channels:[],models:[current],current:writes.length?undefined:current}});
  return Response.json({organizationId,view:{revision:"r1",rows:[{purpose:chatPlan,category:"text",current:sharedMini,specified:true}],options:[]}});
 }));
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} plainChat presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 await screen.findByText(/dedicated-v1/);
 const chat=within(screen.getByRole("region",{name:"普通聊天"}));
 expect(chat.getByText(/dedicated-v1/)).toBeVisible();
 expect(chat.queryByText(/从企业的硕米点数扣除/)).toBeNull();
 expect(await screen.findByRole("region",{name:"Chat 任务规划"})).toHaveTextContent(a.model);
 await user.click(chat.getByRole("button",{name:"恢复与任务规划共用"}));
 const dialog=within(screen.getByRole("dialog"));
 expect(dialog.getByRole("combobox",{name:"已保存型号"})).toHaveValue("default");
 expect(dialog.getByText(/从企业的硕米点数扣除/)).toBeVisible();
 expect(writes).toHaveLength(0);
 await user.click(dialog.getByRole("button",{name:"保存并选用"}));
 expect(await screen.findByRole("region",{name:/普通聊天与任务规划/})).toHaveTextContent(a.model);
 expect(writes).toEqual([["/api/model-route-pricing/enterprise/registered-chat/select",
  {expectedMemberId:"member",expectedRevision:"d1",useDefault:true}]]);
 client.clear();
});

it("filters and searches the dedicated purpose workspace without changing configuration",async()=>{
 const client=prepare(),user=userEvent.setup();
 const fetch=vi.fn(async(_url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  return Response.json({
  organizationId:scope.organizationId,view:{revision:"r1",rows:[
   {purpose:"product.content.default",category:"text",current:a,default:b,specified:true},
   {purpose:"product.content.title",category:"text",current:a,default:a,defaultFromAgent:true,specified:false},
  ],options:[]},
 });});
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const combined=await screen.findByRole("button",{name:/^设置商品内容智能体/});
 expect(combined).toBeVisible();
 expect(screen.queryByRole("button",{name:/设置组合生成商品文案/})).toBeNull();
 expect(screen.getByText(/多类文案.*单项未指定/)).toBeVisible();
 expect(screen.getByRole("button",{name:"设置生成商品标题"})).toHaveTextContent("跟随智能体默认");
 expect(screen.getByRole("button",{name:"跟随默认 1"})).toBeVisible();
 await user.click(screen.getByRole("button",{name:/^单独指定 1$/}));
 expect(screen.getByRole("button",{name:/^单独指定 1$/})).toHaveAttribute("aria-pressed","true");
 expect(combined).toBeVisible();
 const search=screen.getByRole("searchbox");
 await user.type(search,"no-such-model");
 expect(screen.queryByRole("button",{name:/^设置商品内容智能体/})).toBeNull();
 expect(screen.getByRole("status")).toHaveTextContent(/未找到/);
 await user.click(screen.getByRole("button",{name:"查看全部用途"}));
 expect(search).toHaveValue("");
 expect(screen.getByRole("button",{name:"全部 2"})).toHaveAttribute("aria-pressed","true");
 expect(screen.getByRole("button",{name:/^设置商品内容智能体/})).toBeVisible();
 await user.type(search,"文本模型");
 expect(screen.getByRole("button",{name:"设置生成商品标题"})).toBeVisible();
 await user.click(screen.getByRole("button",{name:"清空搜索"}));
 expect(search).toHaveValue("");
 expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});

it.each([false,true])("keeps an unregistered vision preset separate from the Chat choice (specified %s)",async specified=>{
 const client=prepare(),user=userEvent.setup(),purpose="aiworkbench_chat_image_question";
 const preset={category:"multimodal",channel:"openai-direct",model:a.model,reference:{id:"openai-mini",version:"approved-default-v1"},
  ready:false,reason:"VISION_CONSUMER_NOT_IMPLEMENTED"};
 const own={...b,category:"multimodal",source:"enterprise",billingMode:"usage_only"};
 const row={purpose,category:"multimodal",specified,default:preset,current:specified?own:preset};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows:[row],options:url.endsWith("/options/"+purpose)?[own]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}>
  <PurposeShortcut scope={scope} text/>
  <EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/>
 </QueryClientProvider>);
 const open=await screen.findByRole("button",{name:"设置Chat 图片提问"});
 const summary=screen.getByRole("link",{name:"按业务选模型"});
 expect(summary).toHaveTextContent(specified?"1 项单独指定":"1 项未配置");
 expect(summary).not.toHaveTextContent(/待处理|跟随默认/);
 expect(open).toHaveTextContent(specified?"单独指定":"未配置");
 expect(screen.queryByText(/来源待确认|原配置/)).toBeNull();
 if(specified)expect(screen.getByText(a.model)).toBeVisible();
 else expect(screen.queryByText(a.model)).toBeNull();
 await user.click(open);
 const follow=await screen.findByRole("radio",{name:/跟随企业图片理解模型/});
 expect(follow).toHaveAccessibleName(/尚无可用的默认模型/);
 expect(follow).not.toHaveAccessibleName(/来源待确认|gpt-5/);
 client.clear();
});

it("identifies the vision default for inherited business rows and leaves an explicit Chat choice untouched",async()=>{
 const client=prepare();
 const owned={...b,model:"team-vision",category:"multimodal",source:"enterprise",billingMode:"usage_only"};
 const platform={...a,category:"multimodal",billingMode:"platform_points",price:sharedMini.price};
 const rows=[
  {purpose:"aiworkbench_chat_image_question",category:"multimodal",specified:true,current:owned,default:platform},
  {purpose:"product.image.analysis",category:"multimodal",specified:false,current:platform,default:platform},
  {purpose:"product.own.intake.generate",category:"multimodal",specified:false,current:{...platform,ready:false,reason:"POINT_BUDGET_EXCEEDED"},default:platform},
 ];
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows,options:[]}})));
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const chat=await screen.findByRole("region",{name:"Chat 图片提问"});
 expect(chat).toHaveTextContent("单独指定");
 expect(chat).toHaveTextContent("team-vision");
 const analysis=screen.getByRole("region",{name:"分析商品图片"});
 expect(analysis).toHaveTextContent("跟随企业图片理解模型");
 expect(analysis).toHaveTextContent("从企业的硕米点数扣除");
 const intake=screen.getByRole("region",{name:"自有商品录入"});
 expect(intake).toHaveTextContent("超出当前点数上限");
 client.clear();
});

it.each([
 ["aiworkbench_chat_image_question","Chat 图片提问"],
 ["product.image.analysis","分析商品图片"],
 ["product.own.intake.generate","自有商品录入"],
])("labels both vision payment sources when selecting a model for %s",async(purpose,label)=>{
 const client=prepare(),user=userEvent.setup();
 const row={purpose,category:"multimodal",specified:false};
 const platform={...a,category:"multimodal",billingMode:"platform_points",price:sharedMini.price};
 const owned={...b,model:"next-model",category:"multimodal",source:"enterprise",billingMode:"usage_only"};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",
   rows:[row],options:url.endsWith("/options/"+purpose)?[platform,owned]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"设置"+label}));
 const dialog=within(screen.getByRole("dialog",{name:label+" · 选择模型"}));
 const direct=await dialog.findByRole("radio",{name:/next-model.*企业向服务商付费/});
 await user.click(direct);
 expect(direct).toBeChecked();
 await user.click(dialog.getByRole("radio",{name:/渠道甲.*从企业的硕米点数扣除.*看图参考价/}));
 expect(dialog.getByRole("button",{name:"确认指定"})).toBeEnabled();
 if(purpose==="aiworkbench_chat_image_question")expect(screen.getByText(/1 张.*百炼.*100 万像素/)).toBeVisible();
 client.clear();
});

it.each(["pin","restore"])("keeps the previous title settings until a single explicit %s",async action=>{
 const client=prepare(),user=userEvent.setup(),purpose="product.title";
 const next={...b,source:"enterprise",billingMode:"usage_only",model:"title-text"};
 const writes:unknown[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   writes.push(JSON.parse(String(init.body)));
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),
    revision:"r2",purpose,reference:action==="pin"?next.reference:null});
  }
  const row={purpose,category:"text",default:a,...(writes.length?{specified:action==="pin",current:action==="pin"?next:a}:
   {specified:true,separateTitleSettings:{optimization:{specified:true,current:next},generation:{specified:false,current:a}}})};
  return Response.json({organizationId:scope.organizationId,view:{revision:writes.length?"r2":"r1",rows:[row],options:url.endsWith("/options/"+purpose)?[next]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const title=within(await screen.findByRole("region",{name:"商品标题"}));
 expect(title.getByRole("button",{name:"设置商品标题"})).toHaveTextContent("分别设置");
 expect(title.getByText(/商品标题优化 · 单独指定 · title-text/)).toHaveTextContent("企业向服务商付费");
 expect(title.getByText(/生成商品标题 · 跟随企业设置 · gpt-5.4-mini/)).toBeVisible();
 expect(title.queryByText(/尚未设置|已失效/)).toBeNull();
 for(const term of ["title-text","商品标题优化","生成商品标题"]){
  const search=screen.getByRole("searchbox",{name:"搜索业务用途或模型"});
  await user.clear(search);await user.type(search,term);
  expect(screen.getByRole("button",{name:"设置商品标题"})).toBeVisible();
 }
 await user.click(screen.getByRole("button",{name:"设置商品标题"}));
 const dialog=within(screen.getByRole("dialog",{name:"商品标题 · 选择模型"}));
 expect(await dialog.findByText(/原有.*分别生效/)).toBeVisible();
 expect(dialog.getByText(/生成商品标题 · 跟随企业设置 · gpt-5.4-mini/)).toBeVisible();
 expect(dialog.getByText(/跟随商品内容智能体/)).toBeVisible();
 expect(dialog.queryByText(/已失效/)).toBeNull();
 expect(dialog.getByRole("button",{name:"确认选择"})).toBeDisabled();
 expect(dialog.queryByRole("radio",{checked:true})).toBeNull();
 await user.click(dialog.getByRole("radio",{name:action==="pin"?/title-text.*企业向服务商付费/:/跟随企业设置/}));
 expect(writes).toHaveLength(0);
 await user.click(dialog.getByRole("button",{name:action==="pin"?"确认指定":"恢复跟随企业设置"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(writes).toEqual([{purpose,expectedMemberId:"member",expectedRevision:"r1",...(action==="pin"?{reference:next.reference,quote:next.quote}:{reference:null,clear:true})}]);
 await waitFor(()=>expect(screen.getByRole("button",{name:"设置商品标题"})).toHaveTextContent(action==="pin"?"单独指定":"跟随企业设置"));
 expect(screen.getByRole("region",{name:"商品标题"})).toHaveTextContent(action==="pin"?next.model:a.model);
 client.clear();
});

it("shows the single optimization purpose's eligibility alongside an unrelated content selection",async()=>{
 const client=prepare(),user=userEvent.setup(),purpose="product_agent_decision";
 const current={...a,ready:false,reason:"COST_BOUND_MISSING"};
 const row={purpose,category:"text",current,default:current,specified:false};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  const selecting=url.includes("/options/");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",
   rows:selecting?[row]:[row,{purpose:"product.content.description",category:"text",current:b,default:b,specified:false}],
   options:selecting?[b]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const button=await screen.findByRole("button",{name:"设置商品标题优化"});
 expect(button).toHaveTextContent(/跟随/);
 expect(screen.getByText(/无法在当前费用上限内使用/)).toBeVisible();
 expect(screen.getByRole("button",{name:"设置生成商品描述"})).toBeVisible();
 expect(screen.queryByRole("button",{name:"设置商品标题"})).toBeNull();
 await user.click(button);
 const dialog=within(screen.getByRole("dialog",{name:"商品标题优化 · 选择模型"}));
 expect(await dialog.findByRole("radio",{name:/跟随企业设置/})).toBeChecked();
 expect(dialog.getByText(/无法在当前费用上限内使用/)).toBeVisible();
 expect(dialog.getByRole("radio",{name:/渠道乙/})).toBeEnabled();
 expect(dialog.getByRole("button",{name:"确认选择"})).toBeDisabled();
 client.clear();
});

it("restores the parent model and payer without posting a copied reference",async()=>{
 const client=prepare(),user=userEvent.setup(),purpose="product.content.description";
 const owner={...b,source:"enterprise",model:"company-text",billingMode:"usage_only"};
 let clear=false;
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   expect(JSON.parse(String(init.body))).toEqual({purpose,expectedMemberId:"member",expectedRevision:"r1",reference:null,clear:true});
   clear=true;
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"r2",purpose,reference:null});
  }
  const row={purpose,category:"text",current:clear?owner:a,default:owner,defaultFromAgent:true,specified:!clear};
  return Response.json({organizationId:scope.organizationId,view:{revision:clear?"r2":"r1",rows:[row],options:url.includes("/options/")?[a,owner]:[]}});
 }));
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"恢复跟随 · 生成商品描述"}));
 const dialog=within(screen.getByRole("dialog"));
 expect(await dialog.findByRole("radio",{name:/跟随智能体默认.*company-text.*企业向服务商付费/})).toBeChecked();
 expect(dialog.getByText(/保存后将跟随智能体默认.*company-text/)).toBeVisible();
 await user.click(dialog.getByRole("button",{name:"恢复跟随智能体默认"}));
 await waitFor(()=>expect(screen.getByRole("button",{name:"设置生成商品描述"})).toHaveTextContent("跟随智能体默认"));
 expect(clear).toBe(true);
 client.clear();
});

it("previews a restore, avoids re-saving the same pin, and distinguishes pinning the default",async()=>{
 const client=prepare(),user=userEvent.setup(),purpose="product.content.title";
 const row={purpose,category:"text",current:a,default:b,specified:true};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  return Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows:[row],options:url.includes("/options/")?[a,b]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"恢复跟随 · 生成商品标题"}));
 const dialog=within(screen.getByRole("dialog",{name:"生成商品标题 · 选择模型"}));
 expect(await dialog.findByRole("radio",{name:/跟随企业设置.*渠道乙/})).toBeChecked();
 expect(dialog.getByRole("button",{name:"恢复跟随企业设置"})).toBeEnabled();
 await user.click(dialog.getByRole("radio",{name:/渠道甲.*当前指定/}));
 expect(dialog.getByRole("button",{name:"确认选择"})).toBeDisabled();
 await user.click(dialog.getByRole("radio",{name:/^渠道乙/}));
 expect(dialog.getByText(/与企业默认相同.*不会随/)).toBeVisible();
 expect(dialog.getByRole("button",{name:"确认指定"})).toBeEnabled();
 expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});

it("counts real image choices, keeps platform defaults distinct and searches by selected model",async()=>{
 const client=prepare(),user=userEvent.setup();
 const option={reference:{id:"platform-product-image-planning-default",version:"v1"},model:"image-test",channelName:"百炼"};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  const view=url.endsWith("/image-purpose-choices")?{revision:"v1",choices:[
   {purpose:"product.image.planning",selected:option,unavailable:true},
   {purpose:"product.image.single-fill",option:{...option,model:"fill-test"},qualification:"pair",unavailable:false},
  ]}:{revision:"v1",rows:[{purpose:"product.content.title",category:"text",current:a,specified:false}],options:[]};
  return Response.json({organizationId:scope.organizationId,view});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} pictures presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 expect(await screen.findByRole("button",{name:"全部 3"})).toBeVisible();
 expect(screen.getByText("判断商品原图")).toBeVisible();
 expect(screen.getByText("补一张缺少的商品图")).toBeVisible();
 expect(screen.getByText(/跟随平台默认/)).toBeVisible();
 await user.click(screen.getByRole("button",{name:"跟随默认 2"}));
 expect(screen.getByText("补一张缺少的商品图")).toBeVisible();
 expect(screen.getByText("生成商品标题")).toBeVisible();
 expect(screen.queryByText("判断商品原图")).toBeNull();
 await user.click(screen.getByRole("button",{name:"待处理 1"}));
 expect(screen.getByText("判断商品原图")).toBeVisible();
 expect(screen.queryByText("补一张缺少的商品图")).toBeNull();
 await user.click(screen.getByRole("button",{name:"全部 3"}));
 await user.type(screen.getByRole("searchbox"),"fill-test");
 expect(screen.getByText("补一张缺少的商品图")).toBeVisible();
 expect(screen.queryByText("判断商品原图")).toBeNull();
 expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});

it.each([
 ["platform-bailian-text-setup-v1","阿里云百炼","bailian","cn-beijing","https://example-workspace.cn-beijing.maas.aliyuncs.com","https://example-workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"],
 ["platform-grsai-text-setup-v1","GRSai 文本","grsai","global",undefined,"https://grsaiapi.com/v1"],
] as const)("stores %s in the original platform wizard without enabling models",async(template,name,provider,region,baseUrl,canonical)=>{
 const client=prepare(),user=userEvent.setup(),saved=vi.fn(async()=>{});
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d2";
 const registration={template,organizationId,connectionId,name,revision:"1"};
 const connection={organizationId,connectionId,channel:template,provider,region,account:"default",revision:"1",
  enabled:true,keyPresent:true,models:[],registration,baseUrl:canonical};
 const openAIId="uc-12ff6319-fdb7-5c55-9fa6-c7c16c0048d2";
 const openAI={organizationId,connectionId:openAIId,channel:"openai-direct",provider:"openai",region:"global",account:"default",revision:"1",
  enabled:true,keyPresent:true,models:[],registration:{organizationId,connectionId:openAIId,template:"openai-mini-v1",name:"已有 OpenAI",revision:"1"},baseUrl:"https://api.openai.com/v1"};
 let submitted=false;
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  if(init.method==="POST"){
   expect(url).toMatch(/platform-channels\/create$/);
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",template,name,apiKey:"isolated-fixture-key",...(baseUrl?{baseUrl}:{})});
   submitted=true;
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),
    result:{registration,connection}});
  }
  return Response.json({organizationId:scope.organizationId,canWrite:true,
   platformTextSetupTemplates:[template],bailianVerificationAvailable:true,
   channels:[{connection:openAI,revision:"NONE"},...(submitted?[{connection,revision:"NONE"}]:[])],organizations:["org-a"]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformProviderWizard onSaved={saved}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加平台渠道"}));
 await user.click(screen.getByRole("button",{name:new RegExp(name)}));
 expect(screen.getByText(/自动读取型号和公开参考价/)).toBeVisible();
 expect(screen.getByText("查看渠道")).toBeVisible();
 expect(screen.queryByText("配置用途")).toBeNull();
 const key=screen.getByLabelText("服务密钥");
 await user.type(key,"isolated-fixture-key");
 if(baseUrl){
  const address=screen.getByLabelText(/^北京业务空间地址/);
  await user.type(address,"https://fixture.cn-shanghai.maas.aliyuncs.com");
  await user.click(screen.getByRole("button",{name:"保存并查看渠道"}));
  expect(screen.getByRole("alert")).toHaveTextContent("请填写百炼北京业务空间的服务地址。");
  expect(address).toHaveAttribute("aria-invalid","true");
  expect(address).toHaveFocus();
  expect(key).toHaveValue("isolated-fixture-key");
  expect(fetch.mock.calls.filter(([,call])=>call?.method==="POST")).toHaveLength(0);
  await user.clear(address);
  await user.type(address,baseUrl);
  expect(screen.queryByRole("alert")).toBeNull();
 }else expect(screen.getByLabelText("服务地址")).toHaveValue(canonical);
 await user.click(screen.getByRole("button",{name:"保存并查看渠道"}));
 const storageMessage=provider==="bailian"?"百炼账号已保存。当前尚未开放在此账号登记和测试型号，不需要重新填写密钥。":"此渠道只保存密钥，不能添加、测试或使用模型。";
 expect(await screen.findByText(storageMessage)).toBeVisible();
 expect(screen.getByRole("heading",{level:2,name})).toBeVisible();
 expect(screen.getByText((provider==="bailian"?"文本模型":"服务账号")+" · "+canonical.replace(/^https?:\/\//,""),{exact:true})).toBeVisible();
 if(provider==="bailian")expect(screen.getByText("尚未添加型号。",{exact:true})).toBeVisible();
 const next=within(screen.getByRole("region",{name:"账号已保存"}));
 expect(next.getByText("尚未添加型号")).toBeVisible();
 expect(next.getByText("尚未向企业开放")).toBeVisible();
 expect(next.queryByRole("button",{name:/添加型号|加载型号/})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"添加型号"})).toBeNull();
 expect(screen.queryByRole("button",{name:/验证.*调用/})).toBeNull();
 expect(screen.queryByRole("button",{name:"设置开放企业与价目"})).toBeNull();
 await user.click(screen.getByRole("button",{name:"管理账号"}));
 const settings=within(screen.getByRole("dialog",{name:"账号管理"}));
 expect(settings.getByRole("button",{name:"停用渠道"})).toBeEnabled();
 await user.click(settings.getByRole("button",{name:"关闭账号管理"}));
 expect(JSON.stringify({...sessionStorage})).not.toContain("isolated-fixture-key");
 await user.click(screen.getByTitle("切换平台渠道"));
 await user.click(within(screen.getByRole("dialog",{name:"切换平台渠道"})).getByRole("button",{name:"管理平台渠道"}));
 const list=await screen.findByRole("navigation",{name:"平台提供方账号"});
 expect(within(list).getByRole("button",{name:"查看 已有 OpenAI"})).toBeVisible();
 await user.click(within(list).getByRole("button",{name:"查看 "+name}));
 expect(await screen.findByText(storageMessage)).toBeVisible();
 expect(screen.getByRole("heading",{level:2,name})).toBeVisible();
 expect(fetch.mock.calls.filter(([,call])=>call?.method==="POST")).toHaveLength(1);
 client.clear();
});

it.each(["saved","drift","recovered","full","siliconflow"])("auto-loads a catalog only for this matching fresh Key save (%s)",async mode=>{
 const client=prepare(),user=userEvent.setup(),saved=vi.fn(async()=>{});
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d2";
 const silicon=mode==="siliconflow",template=silicon?"siliconflow-cn-chat-v1":"platform-grsai-text-setup-v1",model="catalog/Text-2",name=silicon?"硅基流动":"GRSai 文本";
 const restriction=silicon?/可查看.*参考价.*登记.*唯一.*上游.*不能测试或向企业开放/:/人民币.*上游.*不能测试或向企业开放/;
 const registration={template,organizationId,connectionId,name,revision:"1"};
 const connection={organizationId,connectionId,channel:template,provider:silicon?"siliconflow":"grsai",region:silicon?"cn":"global",account:"default",revision:"1",
  enabled:true,keyPresent:true,models:[],registration,baseUrl:silicon?"https://api.siliconflow.cn/v1":"https://grsaiapi.com/v1"};
 const row={connection,revision:"NONE",services:{text:"organizations"},textProvider:{currency:"CNY",maxCostMicros:70000},
  registeredText:{revision:"NONE",models:[] as unknown[],enterpriseOrganizations:[]}};
 const context={organizationId:scope.organizationId,actorId:scope.userId};
 let submitted=false,key="";
 const directory=vi.fn((revision:string)=>Response.json({...context,memberId:"member",connectionId,expectedRevision:revision,
  result:revision==="1"?{status:"partial",public:true,models:[{model,...silicon?{rate:{currency:"CNY",inputText:750000,outputText:4500000}}:{}},{model:"other"}],checkedAt:new Date().toISOString()}:
   mode==="full"?{status:"listed",models:[{model:"NewCandidate"}],checkedAt:new Date().toISOString()}:
    {status:"permission-denied",models:[],checkedAt:new Date().toISOString()}}));
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  const requestKey=new Headers(init.headers).get("Idempotency-Key");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  if(url.endsWith("/text-directory"))return directory(JSON.parse(String(init.body)).expectedRevision);
  if(url.endsWith("/create")||url.includes("/create/receipts/")){
   if(requestKey){key=requestKey;if(mode==="recovered")throw new Error("no response")}
   submitted=true;
   return Response.json({...context,requestKey:key,result:{registration,connection:{...connection,revision:"1"}}});
  }
  if(url.endsWith("/credentials")){
   connection.revision="2";
   if(mode==="full")Object.assign(row.registeredText,{revision:"v32",models:Array.from({length:32},(_,i)=>({
    model:"registered-"+i,version:"v"+(i+1),publicationVersion:"v"+(i+1),priceId:"",organizations:[]}))});
   return Response.json({...context,requestKey,result:{organizationId,actorId:scope.userId,requestKey,connectionId,action:"set-key",expectedRevision:"1",connection}});
  }
  if(url.endsWith("/publish")){
   const item={model,version:"v1",publicationVersion:"v1",priceId:"",organizations:[]};
   Object.assign(row.registeredText,{models:[item],revision:"v1"});
   return Response.json({...context,requestKey,registeredText:true,credentialRevision:"1",revision:"v1",result:{connectionId,priceId:"",organizations:[],textModels:[item]}});
  }
  if(url.includes("/abilities?"))return Response.json({...context,connectionId,memberId:"member",credentialRevision:connection.revision,model,modelVersion:"v1",text:true,abilities:[],revision:"NONE"});
  if(mode==="drift"&&submitted)connection.revision="2";
  return Response.json({organizationId:scope.organizationId,canWrite:true,textTestAvailable:true,
   ...silicon?{presetRegistrationTemplates:[{template,baseUrl:connection.baseUrl}]}:{platformTextSetupTemplates:[template]},
   channels:submitted?[row]:[],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformProviderWizard onSaved={saved}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加平台渠道"}));
 await user.click(screen.getByRole("button",{name:new RegExp(name)}));
 await user.type(screen.getByLabelText("服务密钥"),"isolated-key");
 await user.click(screen.getByRole("button",{name:"保存并查看渠道"}));
 if(mode==="recovered")await user.click(await screen.findByRole("button",{name:"查询本次结果"}));
 await waitFor(()=>expect(saved).toHaveBeenCalled());
 await screen.findByRole("heading",{name});
 if(mode==="drift"||mode==="recovered"){
  expect(screen.queryByRole("dialog")).toBeNull();expect(directory).not.toHaveBeenCalled();client.clear();return;
 }
 const picker=within(await screen.findByRole("dialog",{name:"添加型号"}));
 expect(picker.getByText(restriction)).toBeVisible();
 expect(picker.queryByText(/添加后点击「测试模型」/)).toBeNull();
 await user.click(await picker.findByRole("button",{name:"选择型号 "+model}));
 expect(picker.getByText(/含公开目录型号，能否使用以测试为准/)).toBeVisible();
 if(silicon)expect(picker.getByText(/CNY.*0\.75.*4\.5/)).toBeVisible();
 expect(picker.getAllByText(/暂无公开参考价/)).toHaveLength(silicon?1:2);
 expect(directory.mock.calls).toEqual([["1"]]);
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/text-directory")).map(([,init])=>JSON.parse(String(init?.body)))).toEqual([{expectedMemberId:"member",expectedRevision:"1"}]);
 await user.click(picker.getByRole("button",{name:"添加型号"}));
 await user.click(await picker.findByRole("button",{name:"完成"}));
 const publish=fetch.mock.calls.find(([url])=>url.endsWith("/publish"));
 expect(JSON.parse(String(publish?.[1]?.body))).toMatchObject({modelAction:"register",registeredText:true,capabilityProfile:"platform-text-preset-v1",
  expectedConnectionRevision:"1",textModel:{model,priceId:"",organizations:[]}});
 const test=await screen.findByRole("button",{name:"测试模型"});
 expect(test).toBeDisabled();
 expect(test).toHaveAccessibleDescription(restriction);
 expect(within(screen.getByRole("region",{name:"文本生成"})).getByText("测试受限")).toBeVisible();
 expect(screen.getByText("各项能力分别设置开放企业")).toBeVisible();
 expect(screen.queryByText(/当前仅可查看和登记文本型号|暂不可测试/)).toBeNull();
 await user.click(screen.getByRole("button",{name:"管理账号"}));
 await user.click(screen.getByRole("button",{name:"更换服务密钥"}));
 await user.type(screen.getByLabelText("服务密钥"),"new-isolated-key");
 await user.click(screen.getByRole("button",{name:"保存"}));
 const second=within(await screen.findByRole("dialog",{name:mode==="full"?"型号与参考价":"添加型号"}));
 if(mode==="full"){
  await second.findByText("NewCandidate");
  expect(second.queryByRole("button",{name:/添加型号|选择型号/})).toBeNull();
 }else await second.findByText(/无权读取/);
 expect(second.queryByText(/CNY.*0\.75/)).toBeNull();
 expect(directory.mock.calls).toEqual([["1"],["2"]]);
 expect(fetch.mock.calls.some(([url])=>url.includes("/text-test"))).toBe(false);
 client.clear();
});

it("groups same-name platform accounts by status and keeps disabled account management reachable",async()=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",name="同名 OpenAI";
 const makeAccount=(connectionId:string,enabled:boolean)=>({connection:{organizationId,connectionId,
  channel:"openai-direct",provider:"openai",region:"global",account:"default",revision:"1",enabled,keyPresent:true,
  models:[],registration:{organizationId,connectionId,template:"openai-mini-v1",name,revision:"1"},
  baseUrl:"https://api.openai.com/v1"},revision:"NONE"});
 const disabledId="uc-12ff6319-fdb7-5c55-9fa6-c7c16c0048d2";
 const enabledId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0038d1";
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method&&init.method!=="GET")throw new Error("This test should not change accounts");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  return Response.json({organizationId:scope.organizationId,canWrite:true,
   channels:[makeAccount(disabledId,false),makeAccount(enabledId,true)],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformProviderWizard onSaved={vi.fn(async()=>{})}/></QueryClientProvider>);
 const navigation=await screen.findByRole("navigation",{name:"平台提供方账号"});
 const groups=within(navigation).getAllByRole("region");
 expect(groups.map(group=>within(group).getByRole("heading").textContent)).toEqual(["已启用 1","已停用 1"]);
 expect(within(groups[0]).getByRole("button",{name:"查看 同名 OpenAI · 渠道尾号 0038d1"})).toHaveTextContent("密钥已保存");
 const disabled=within(groups[1]).getByRole("button",{name:"查看 同名 OpenAI · 渠道尾号 0048d2"});
 expect(navigation).not.toHaveTextContent(disabledId);
 expect(navigation.querySelector("[aria-current]")).toBeNull();
 await user.click(disabled);
 await user.click(screen.getByRole("button",{name:"管理账号"}));
 const management=within(screen.getByRole("dialog",{name:"账号管理"}));
 expect(management.getByRole("button",{name:"重新启用（需填写密钥）"})).toBeEnabled();
 await user.click(management.getByRole("button",{name:"关闭账号管理"}));
 await user.click(screen.getByTitle("切换平台渠道"));
 await user.click(within(screen.getByRole("dialog",{name:"切换平台渠道"})).getByRole("button",{name:"管理平台渠道"}));
 expect(await screen.findByRole("navigation",{name:"平台提供方账号"})).toBeVisible();
 client.clear();
});

it("keeps the full platform provider wizard available alongside storage-only setup",async()=>{
 const client=prepare(),user=userEvent.setup();
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method&&init.method!=="GET")throw new Error("This test should not send credentials");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  return Response.json({organizationId:scope.organizationId,canWrite:true,grsaiResponsesRegistration:true,bailianResponsesRegistration:true,
   platformTextSetupTemplates:["platform-grsai-text-setup-v1","platform-bailian-text-setup-v1"],channels:[],organizations:["org-a"]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformProviderWizard onSaved={vi.fn(async()=>{})}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加平台渠道"}));
 for(const name of ["GRSai 文本","阿里云百炼"]){
  await user.click(screen.getByRole("button",{name:new RegExp("^"+name+" (?!· 平台账号)")}));
  expect(screen.queryByText(/自动读取型号和公开参考价/)).toBeNull();
  expect(screen.getByLabelText("渠道名称")).toHaveValue(name);
  await user.click(screen.getByRole("button",{name:"重新选择提供方"}));
  await user.click(screen.getByRole("button",{name:new RegExp("^"+name+" · 平台账号")}));
  expect(screen.getByText(/自动读取型号和公开参考价/)).toBeVisible();
  expect(screen.getByLabelText("渠道名称")).toHaveValue(name);
  await user.click(screen.getByRole("button",{name:"重新选择提供方"}));
 }
 expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});

it.each(["account","overview"])("tests the selected fixed Mini in %s with one click without a directory or dialog",async entry=>{
 Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async(name:string,options:unknown,run:(lock:object)=>Promise<void>)=>run({name})}});
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"openai-mini-v1",name:"平台官方 OpenAI",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",
  account:"default",revision:"2",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 const result={connectionId,model:a.model,modelVersion:"mini-one",credentialRevision:"2",miniProtocol:"openai-platform-fixed-mini-responses-v2"};
 const offer={modelVersion:result.modelVersion,credentialRevision:"2",id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",worstCaseUsdMicros:240,
  quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+45000).toISOString()};
 const reply={organizationId:scope.organizationId,actorId:scope.userId,memberId:"member"};
 const tests=vi.fn();
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.includes("/openai-fixed-mini-diagnostic")){
   tests(url,init.method??"GET");
   if(init.method==="POST"){
    expect(JSON.parse(String(init.body))).toEqual({model:a.model,credentialRevision:"2",modelVersion:"mini-one",expectedMemberId:"member",offerId:offer.id,quoteToken:offer.quoteToken});
    return Response.json({...reply,requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{...result,status:"verified",response:"OK",usage:{input:31,output:1,total:32},checkedAt:new Date().toISOString()}});
   }
   return Response.json({...reply,result:{...result,status:"ready",offer}});
  }
  if(init.method==="POST")throw new Error("unexpected provider action");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",preview:null,revision:null});
  return Response.json({organizationId:scope.organizationId,canWrite:true,channels:[{connection,revision:"r1",publication:{connectionId,priceId:"price-1",organizations:[]},registeredText:{revision:"NONE",models:[]}}],
   organizations:[],providerOperations:{directoryTemplates:[],directoryTarget:{connectionId,revision:"2"}}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}
  workspace {...(entry==="account"?{initialTextView:"channels" as const,providerRoute:{location:{step:"detail" as const,connectionId},go:vi.fn()}}:{})}/></QueryClientProvider>);
 const trigger=await screen.findByRole("button",{name:"测试模型"});
 expect(trigger).toHaveAccessibleDescription(/回复 OK/);
 expect(tests).not.toHaveBeenCalled();
 await user.dblClick(trigger);
 expect(await screen.findByText(/测试成功.*OK/)).toBeVisible();
 expect(screen.queryByRole("dialog")).toBeNull();
 expect(tests.mock.calls.map(([,method])=>method)).toEqual(["GET","POST"]);
 expect(fetch.mock.calls.some(([url])=>url.includes("/model-directory"))).toBe(false);
 Reflect.deleteProperty(navigator,"locks");localStorage.clear();
 client.clear();
});

it("keeps existing Mini settings while adding another text model under the same OpenAI account",async()=>{
 const client=prepare(),user=userEvent.setup(),go=vi.fn();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"openai-mini-v1",name:"平台官方 OpenAI",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",
  account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",preview:null,revision:null});
  return Response.json({organizationId:scope.organizationId,canWrite:true,channels:[{connection,revision:"NONE",registeredText:{revision:"NONE",models:[]}}],organizations:[],providerOperations:{directoryTemplates:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}
  workspace initialTextView="channels" providerRoute={{location:{step:"detail",connectionId},go}}/></QueryClientProvider>);
 await screen.findByRole("heading",{name:"提供方模型",level:1});
 expect(screen.getByRole("heading",{name:"平台官方 OpenAI"})).toBeVisible();
 expect(await screen.findByRole("heading",{name:"gpt-5.4-mini-2026-03-17"})).toBeVisible();
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 const drawer=within(screen.getByRole("dialog",{name:"添加文本型号"}));
 expect(drawer.getByRole("button",{name:"从提供方加载"})).toBeVisible();
 expect(drawer.getByText(/当前渠道尚未开放型号查询/)).toBeVisible();
 expect(drawer.queryByRole("textbox",{name:"准确型号"})).toBeNull();
 expect(drawer.getByRole("button",{name:"添加型号"})).toBeDisabled();
 await user.click(drawer.getByRole("button",{name:"取消"}));
 const settings=screen.getByRole("button",{name:"管理账号"});
 expect(screen.queryByRole("dialog",{name:"账号管理"})).toBeNull();
 await user.click(settings);
 const account=within(screen.getByRole("dialog",{name:"账号管理"}));
 expect(account.getByRole("button",{name:"更换服务密钥"})).toBeVisible();
 await user.click(account.getByRole("button",{name:"关闭账号管理"}));
 expect(screen.getAllByRole("button",{name:"价格与企业开放"})).toHaveLength(1);
 await user.click(screen.getByRole("button",{name:"价格与企业开放"}));
 expect(screen.getByRole("dialog",{name:"设置开放企业与价目"})).toBeVisible();
 expect(go).not.toHaveBeenCalled();client.clear();
});

it("returns from the overview's model picker without making another account setup entry",async()=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"openai-mini-v1",name:"原 OpenAI 账号",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"fixture",
  baseUrl:"https://api.openai.com/v1",revision:"1",enabled:true,keyPresent:true,models:[],registration};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",preview:null,revision:null});
  return Response.json({organizationId:scope.organizationId,canWrite:true,platformGRSaiImageRegistration:true,
   channels:[{connection,revision:"NONE",registeredText:{revision:"NONE",models:[]}}],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration workspace scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 for(const button of ["取消","关闭添加文本型号"]){
  await user.click(await screen.findByRole("button",{name:/^添加型号$/}));
  await user.click(await screen.findByRole("button",{name:/^原 OpenAI 账号$/}));
  const dialog=await screen.findByRole("dialog",{name:"添加文本型号"});
  await user.click(within(dialog).getByRole("button",{name:button}));
  expect(await screen.findByRole("heading",{name:/全部模型/})).toBeVisible();
  expect(screen.queryByRole("button",{name:"添加平台渠道"})).not.toBeInTheDocument();
  expect(screen.queryByRole("button",{name:"更换服务密钥"})).not.toBeInTheDocument();
  expect(screen.queryByLabelText("服务密钥")).not.toBeInTheDocument();
 }
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
 client.clear();
});

it("keeps the second model in its own editor without a shortcut to the first price",async()=>{
 const client=prepare(),user=userEvent.setup(),go=vi.fn();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"grsai-responses-v1",name:"多型号渠道",revision:"1"};
 const connection={organizationId,connectionId,provider:"grsai",channel:"grsai-responses",region:"global",
  account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://grsaiapi.com/v1"};
 const publication={connectionId,priceId:"",organizations:[],textModels:["模型一","模型二"].map(model=>({model,priceId:"",organizations:[],version:"first",publicationVersion:"first"}))};
 let canWrite=true;
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",preview:null,revision:null});
  return Response.json({organizationId:scope.organizationId,canWrite,channels:[{connection,publication,revision:"first"}],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 const mount=()=>render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}
  workspace initialTextView="channels" providerRoute={{location:{step:"detail",connectionId},go}}/></QueryClientProvider>);
 const initial=mount();
 await user.click(await screen.findByRole("button",{name:/模型二/}));
 expect(screen.queryByRole("button",{name:"添加型号"})).toBeNull();
 await user.click(screen.getByRole("button",{name:"价格与企业开放"}));
 const dialog=within(screen.getByRole("dialog",{name:"设置文本型号"}));
 expect(dialog.getByText("型号 模型二")).toBeVisible();
 expect(dialog.queryByRole("link",{name:"补充参考价"})).not.toBeInTheDocument();
 expect(dialog.getByText(/请在型号列表中选择该型号/)).toBeVisible();
 initial.unmount();client.clear();
 const inline=render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}
  workspace initialTextView="channels" providerRoute={{location:{step:"detail",connectionId},go}}
  renderTextPrice={(target,_saved,close)=>target?<button onClick={close}>{target.platformConnectionId+" / "+target.model}</button>:null}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:/模型二/}));
 await user.click(screen.getByRole("button",{name:"价格与企业开放"}));
 await user.click(within(screen.getByRole("dialog",{name:"设置文本型号"})).getByRole("button",{name:"补充参考价"}));
 await user.click(await screen.findByRole("button",{name:connectionId+" / 模型二"}));
 expect(screen.getByRole("heading",{name:"模型二"})).toBeVisible();
 expect(go).not.toHaveBeenCalled();
 inline.unmount();client.clear();canWrite=false;mount();
 await user.click(await screen.findByRole("button",{name:/模型二/}));
 expect(screen.getByRole("heading",{name:"模型二"})).toBeVisible();
 expect(screen.queryByRole("link",{name:"查看价格与开放范围"})).not.toBeInTheDocument();
 expect(go).not.toHaveBeenCalled();client.clear();
});

it.each([
 [true,true,true,"更换服务密钥",true,""],
 [false,true,true,"重新启用（需填写密钥）",false,"原有型号和企业开放范围会保留"],
 [true,true,false,"",true,"当前账号未开放密钥更新"],
 [true,false,true,"",false,"当前只能查看账号"],
] as const)("exposes only supported provider actions in the original account dialog (enabled %s, write %s, eligible %s)",async(enabled,canWrite,allowed,rotate,canDisable,hint)=>{
 const client=prepare(),user=userEvent.setup(),go=vi.fn();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const template="platform-bailian-text-setup-v1",name="已有百炼";
 const registration={organizationId,connectionId,template,name,revision:"1"};
 const connection={organizationId,connectionId,provider:"bailian",channel:template,region:"cn-beijing",
  account:"default",revision:"2",enabled,keyPresent:true,models:[],registration,baseUrl:"https://isolated.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"};
 const read=vi.fn(async(url:string,input:RequestInit={})=>{
  expect(input.method??"GET").toBe("GET");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",preview:null,revision:null});
  return Response.json({organizationId:scope.organizationId,canWrite,channels:[{connection,revision:"NONE"}],
   ...(allowed?{platformTextSetupTemplates:[template]}:{}),organizations:[]});
 });
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" workspace initialTextView="channels"
  providerRoute={{location:{step:"detail",connectionId},go}} onSaved={async()=>{}}/></QueryClientProvider>);
 const trigger=await screen.findByRole("button",{name:"管理账号"});
 await user.click(trigger);
 const management=within(screen.getByRole("dialog",{name:"账号管理"}));
 expect(management.getByText(name)).toBeVisible();
 expect(management.getByText(enabled?"已启用":"已停用")).toBeVisible();
 expect(management.getByText("已保存")).toBeVisible();
 if(hint)expect(management.getByText(new RegExp(hint))).toBeVisible();
 if(canDisable)expect(management.getByRole("button",{name:"停用渠道"})).toBeEnabled();
 else expect(management.queryByRole("button",{name:"停用渠道"})).toBeNull();
 if(rotate){
  await user.click(management.getByRole("button",{name:rotate}));
  const form=within(screen.getByRole("dialog",{name:enabled?"保存新密钥":"重新启用账号"}));
  expect(form.getByLabelText("服务密钥")).toHaveAttribute("type","password");
  expect(screen.queryByRole("dialog",{name:"账号管理"})).toBeNull();
  await user.click(form.getByRole("button",{name:"取消"}));
 }else {
  expect(management.queryByRole("button",{name:/更换服务密钥|重新启用/})).toBeNull();
  await user.click(management.getByRole("button",{name:"关闭账号管理"}));
 }
 expect(go).not.toHaveBeenCalled();
 expect(read.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});


it("permits reading the OpenAI test state but prevents sending while editing a price",async()=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const model="gpt-6.2-sol",template="openai-responses-v1",modelVersion="draft",credentialRevision="1";
 const registration={organizationId,connectionId,template,name:"平台 OpenAI",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",
  account:"default",revision:credentialRevision,enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://api.openai.com/v1"};
 const publication={connectionId,priceId:"",organizations:[],textModels:[{model,priceId:"",organizations:[],version:modelVersion,publicationVersion:"draft"}]};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  if(url.includes("/openai-text-probe?"))return Response.json({organizationId:scope.organizationId,actorId:scope.userId,
   memberId:"member",result:{connectionId,model,modelVersion,credentialRevision,status:"ready",originalReceipt:true,
    offer:{id:"oaip-offer-01234567-0123-8123-8123-0123456789ab",modelVersion,credentialRevision,worstCaseUsdMicros:100}}});
  return Response.json({organizationId:scope.organizationId,canWrite:true,channels:[{connection,publication,revision:"draft"}],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration workspace scope={scope} member="member" onSaved={async()=>{}}
  renderTextPrice={(target,_saved,close)=>target?<button onClick={close}>关闭参考价测试编辑器</button>:null}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:model+" · 平台 OpenAI"}));
 await user.click(screen.getByRole("button",{name:"核对用量"}));
 await user.click(await screen.findByRole("button",{name:"测试能否使用"}));
 expect(screen.getByRole("button",{name:"确认并测试"})).toBeVisible();
 await user.click(screen.getByRole("button",{name:"补参考价"}));
 expect(screen.getByRole("button",{name:"收起用量核对"})).toBeDisabled();
 expect(screen.queryByRole("button",{name:"确认并测试"})).toBeNull();
 expect(screen.queryByRole("button",{name:"测试能否使用"})).toBeNull();
 expect(client.getQueryData(["openai-text-probe",scope,"member",connectionId,model,modelVersion,credentialRevision])).toMatchObject({status:"ready"});
 await user.click(screen.getByRole("button",{name:"关闭参考价测试编辑器"}));
 expect(screen.getByRole("button",{name:"确认并测试"})).toBeEnabled();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
 client.clear();
});


it.each([
 ["settings/01234567-0123-4123-a123-0123456789ab","已选用模型，名称待确认"],
 ["openai/gpt-5.4-mini","openai/gpt-5.4-mini"],
])("shows a truthful label for ordinary Chat's selected model (%s)",async(model,display)=>{
 const client=prepare(),connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const current={connectionId,model,protocol:"chat-completions",ready:true};
 const fetch=vi.fn(async(_url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  return Response.json({organizationId:scope.organizationId,view:{revision:"active",current,
   models:[current,{...current,model:"other-recognized-model"}],
   channels:[{connectionId,label:"原服务提供方",protocol:"chat-completions",credentialRevision:"1"}]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseRegisteredChat scope={scope} member="member" inline inPurpose onSaved={async()=>{}}/></QueryClientProvider>);
 const row=within(screen.getByRole("region",{name:"普通聊天"}));
 await row.findByText(display,{selector:"strong"});
 expect(row.getByText("原服务提供方",{selector:"small"})).toBeVisible();
 expect(row.getByText(/企业向服务商付费，不扣硕米点数/)).toBeVisible();
 expect(row.queryByText("other-recognized-model")).toBeNull();
 if(model!==display)expect(row.queryByText(model)).toBeNull();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
 client.clear();
});


it.each(["listed","unsupported","empty","denied","timeout","unconfirmed","throttled","unavailable","stale"])("registered Chat directory limits new compatible choices after %s",async(status)=>{
 const client=prepare(),user=userEvent.setup(),connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const official="uc-82ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const channel={connectionId,label:"兼容测试",protocol:"chat-completions",credentialRevision:"1",compatibleOpenAI:true};
 const channels=[channel,{connectionId:official,protocol:"chat-completions",label:"官方测试",credentialRevision:"1",officialOpenAI:true,responsesModels:["official-v1"]}];
 const requests:string[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   requests.push(url);
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",expectedRevision:"1"});
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:"member",connectionId,
    expectedRevision:status==="stale"?"2":"1",result:{status:status==="stale"?"empty":status,checkedAt:new Date().toISOString(),models:status==="listed"?["vendor/Test-1"]:undefined}});
  }
  return Response.json({organizationId:scope.organizationId,view:{revision:"NONE",models:[],channels}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseRegisteredChat scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 const account=await screen.findByRole("combobox",{name:"服务账号"});
 await user.selectOptions(account,connectionId);
 const save=screen.getByRole("button",{name:"保存并选用"});
 expect(save).toBeDisabled();expect(screen.queryByRole("textbox")).toBeNull();expect(requests).toHaveLength(0);
 await user.click(screen.getByRole("button",{name:"获取模型列表"}));
 expect(requests).toEqual(["/api/model-route-pricing/managed-channels/"+connectionId+"/compatible-model-directory"]);
 if(status==="listed"){
  await user.selectOptions(await screen.findByRole("combobox",{name:"型号 ID"}),"vendor/Test-1");
  expect(save).toBeEnabled();expect(screen.queryByRole("textbox")).toBeNull();
 }else if(status==="unsupported"||status==="empty"){
  await user.type(await screen.findByRole("textbox",{name:"型号 ID"}),"vendor/Manual-1");
  expect(save).toBeEnabled();
 }else{
  await screen.findByRole("button",{name:"重新获取"});
  expect(screen.queryByRole("textbox")).toBeNull();expect(save).toBeDisabled();
 }
 await user.selectOptions(account,official);
 expect(screen.queryByRole("textbox")).toBeNull();expect(save).toBeDisabled();
 await user.selectOptions(screen.getByRole("combobox",{name:"型号 ID"}),"official-v1");
 expect(save).toBeEnabled();expect(screen.getByText(/接口：Responses/)).toBeVisible();
 await user.selectOptions(account,connectionId);
 expect(screen.queryByRole("textbox")).toBeNull();expect(save).toBeDisabled();
 expect(requests).toHaveLength(1);
 client.clear();
});

it.each(["listed","unsupported","empty"])("registered Chat directory never offers manual entry to official accounts with %s",async status=>{
 const client=prepare(),user=userEvent.setup(),connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const channel={connectionId,label:"官方目录",protocol:"chat-completions",credentialRevision:"1",officialOpenAI:true,officialDirectory:true};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   expect(url).toBe("/api/model-route-pricing/managed-channels/"+connectionId+"/model-directory");
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,memberId:"member",connectionId,
    expectedRevision:"1",result:{status,checkedAt:new Date().toISOString(),models:status==="listed"?["gpt-5.4-mini","gpt-image-2.6-flare"]:undefined}});
  }
  return Response.json({organizationId:scope.organizationId,view:{revision:"NONE",models:[],channels:[channel]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseRegisteredChat scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.selectOptions(await screen.findByRole("combobox",{name:"服务账号"}),connectionId);
 await user.click(screen.getByRole("button",{name:"获取模型列表"}));
 await screen.findByRole("button",{name:"重新获取"});
 expect(screen.queryByRole("textbox")).toBeNull();
 const save=screen.getByRole("button",{name:"保存并选用"});
 expect(save).toBeDisabled();
 if(status==="listed"){
  expect(screen.queryByRole("option",{name:"gpt-image-2.6-flare"})).toBeNull();
  await user.selectOptions(await screen.findByRole("combobox",{name:"型号 ID"}),"gpt-5.4-mini");
  expect(save).toBeEnabled();expect(screen.getByText(/接口：Chat Completions/)).toBeVisible();
 }
 client.clear();
});

it.each(["bailian","openai","google","siliconflow"])("shows the automatic generation default, prices %s images and clears only that selection",async provider=>{
 const client=prepare(),user=userEvent.setup(),writes:unknown[]=[];
 const openAI=provider==="openai",google=provider==="google",silicon=provider==="siliconflow",purpose="image.generation.default";
 const model=openAI?"example-image":google||silicon?"new-image":"qwen-image-2.0",channel=openAI?"openai-direct":google?"google-gemini-content-v1":silicon?"siliconflow-cn-chat-v1":"platform-bailian-text-setup-v1";
 const owned={category:"image-generation",source:"enterprise",billingMode:"usage_only",model,channelName:"企业文生图账号",channel:provider==="bailian"?"bailian":channel,ready:true,
  reference:{id:"generation-owned",version:"v1"},quote:"owned-proof"};
 const platform={...owned,source:"platform",billingMode:"platform_points",channelName:"平台文生图账号",channel,
  reference:{id:"generation-platform",version:"v2"},quote:"platform-proof",
  price:google?{...sharedMini.price,model,channel,usageVersion:"preset-image-tokens-v1",rates:{...sharedMini.price.rates,inputText:500000,inputImage:500000,outputText:3000000,outputImage:60000000}}:
   openAI?{...sharedMini.price,model,wireModel:model+"-2026-12-09",channel,usageVersion:"openai-image-low-tokens-v1",
   rates:{...sharedMini.price.rates,inputText:1250000,inputImage:5000000,outputText:0,outputImage:20000000}}:
   {...sharedMini.price,model,channel,currency:"CNY",cnyMicrosPerCurrencyUnit:1000000,usageVersion:silicon?"preset-image-items-v1":"qwen-image-count-v1",
   rates:{...sharedMini.price.rates,inputText:0,outputText:0,outputImagePerItem:200000}}};
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  const organizationId=scope.organizationId;
  if(init.method==="POST"){
   const body=JSON.parse(String(init.body));
   writes.push([url,body]);
   return Response.json({organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),
    revision:"r"+(writes.length+1),purpose:body.purpose,reference:body.reference});
  }
  const specified=writes.length===1,current=specified?platform:owned;
  const row={purpose,category:owned.category,current,default:owned,specified};
  const rows=[row,
   {purpose:"product.image.manual",category:owned.category,specified:false}];
  const options=url.endsWith("/options/"+purpose);
  return Response.json({organizationId,view:{revision:"r"+(writes.length+1),rows:options?[row]:rows,options:options?[owned,platform]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const defaults=within(await screen.findByRole("region",{name:"图片生成"}));
 expect(defaults.getByRole("button",{name:"设置图片生成"})).toHaveTextContent("自动选用");
 expect(defaults.getByText(openAI?/企业直接向 OpenAI 付费/:google||silicon?/企业.*付费.*超额由企业/:/企业向服务商付费/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"设置POD 原创图案"})).toBeNull();
 expect(screen.getByRole("region",{name:"图片编辑"})).not.toHaveTextContent(model);
 await user.click(defaults.getByRole("button",{name:"设置图片生成"}));
 const dialog=within(screen.getByRole("dialog"));
 const billed=await dialog.findByRole("radio",{name:google?/平台文生图账号.*文字输入 US\$0\.5.*图片输出 US\$60/:silicon?/平台文生图账号.*¥0\.2.*张/:openAI?/平台文生图账号.*文字输入 US\$1\.25.*图片输入 US\$5.*图片输出 US\$20/:/平台文生图账号.*每张 0.2 CNY/});
 if(openAI||google||silicon){
  expect(billed).toHaveAccessibleName(/最多扣 70 点/);
  expect(dialog.getByRole("radio",{name:/单独|企业文生图账号/,checked:false})).toHaveAccessibleName(/企业.*不扣.*超.*企业/);
 }
 expect(dialog.queryByText(/文字参考价|跟随企业设置/)).toBeNull();
 await user.click(billed);
 expect(writes).toHaveLength(0);
 await user.click(dialog.getByRole("button",{name:"确认指定"}));
 await user.click(await screen.findByRole("button",{name:"清除指定 · 图片生成"}));
 await user.click(await within(screen.getByRole("dialog")).findByRole("button",{name:"清除指定"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 const endpoint="/api/model-route-pricing/enterprise/model-purposes/select";
 expect(writes).toEqual([[endpoint,{purpose,expectedMemberId:"member",expectedRevision:"r1",reference:platform.reference,quote:platform.quote}],
  [endpoint,{purpose,expectedMemberId:"member",expectedRevision:"r2",reference:null,clear:true}]]);
 client.clear();
});

it("confirms replacing a former POD choice only on an explicit generation save",async()=>{
 const client=prepare(),user=userEvent.setup();
 const purpose="image.generation.default";
 const writes:unknown[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   writes.push(JSON.parse(String(init.body)));
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"r2",purpose,reference:null});
  }
  const rows=[{purpose,category:"image-generation",specified:false,artworkNeedsConfirmation:writes.length?undefined:true}];
  return Response.json({organizationId:scope.organizationId,view:{revision:writes.length?"r2":"r1",rows,options:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const button=await screen.findByRole("button",{name:"设置图片生成"});
 expect(screen.queryByRole("button",{name:"设置POD 原创图案"})).toBeNull();
 await user.click(button);
 const dialog=within(screen.getByRole("dialog"));
 expect(await dialog.findByText(/解除原图案指定/)).toBeVisible();
 const automatic=dialog.getByRole("radio",{name:/自动选用/});
 expect(automatic).not.toBeChecked();
 expect(writes).toHaveLength(0);
 await user.click(automatic);
 await user.click(dialog.getByRole("button",{name:"确认使用图片生成设置"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(writes).toEqual([{purpose,expectedMemberId:"member",expectedRevision:"r1",clear:true,reference:null,confirmArtwork:true}]);
 client.clear();
});

it("keeps two qualified goal models selectable and explains why the third cannot be used",async()=>{
 const user=userEvent.setup(),client=prepare(),purpose="commerce.goal.decision";
 const first={...a,model:"Synthetic-A",source:"enterprise",billingMode:"usage_only"},second={...b,model:"Synthetic-B",source:"enterprise",billingMode:"usage_only"};
 const row={purpose,category:"text",specified:false,current:{...first,quote:undefined},default:{...first,quote:undefined}};
 const unqualified={...b,reference:{id:"pm-no-proof",version:"v1"},model:"Synthetic-C",quote:undefined,ready:false,reason:"MODEL_EVIDENCE_MISSING"};
 const fetch=vi.fn(async(url:string)=>Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows:[row],options:url.endsWith("/options/"+purpose)?[first,second,unqualified]:[]}}));
 vi.stubGlobal("fetch",fetch);render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"设置经营任务"}));const dialog=within(screen.getByRole("dialog"));
 expect(await dialog.findByRole("radio",{name:/^渠道甲.*Synthetic-A/})).toBeEnabled();expect(dialog.getByRole("radio",{name:/Synthetic-B/})).toBeEnabled();
 const third=dialog.getByRole("radio",{name:/Synthetic-C/});expect(third).toBeDisabled();expect(dialog.getByText("该型号尚未核实能按经营目标选择工具。")).toBeVisible();
 await user.click(third);expect(dialog.getByRole("button",{name:"保存选择"})).toBeDisabled();client.clear();
});

it("saves the commerce model and distinguishes the selection from execution readiness",async()=>{
 const user=userEvent.setup(),client=prepare(),purpose="commerce.goal.decision";
 const first={...a,model:"official-snapshot-a",source:"enterprise",billingMode:"usage_only",configurationOnly:true},second={...b,model:"official-snapshot-b",source:"enterprise",billingMode:"usage_only",configurationOnly:true};
 const missing={...b,reference:{id:"um-commerce-pending",version:"v1"},model:"unverified-capacity",quote:undefined,ready:false,reason:"MODEL_CAPACITY_MISSING"};
 let selected=false;const writes:unknown[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   writes.push(JSON.parse(String(init.body)));selected=true;
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"r2",purpose,reference:second.reference});
  }
  return Response.json({organizationId:scope.organizationId,view:{revision:selected?"r2":"r1",rows:[{purpose,category:"text",specified:selected,...selected?{current:{...second,quote:undefined}}:{}}],options:url.endsWith("/options/"+purpose)?[first,second,missing]:[]}});
 }));
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"设置经营任务"}));
 const dialog=within(screen.getByRole("dialog"));
 const choice=await dialog.findByRole("radio",{name:/official-snapshot-b/});expect(choice).toBeEnabled();
 expect(dialog.getAllByText("发起任务时会核验模型是否可用")).toHaveLength(2);
 expect(dialog.getByRole("radio",{name:/unverified-capacity/})).toBeDisabled();
 expect(writes).toHaveLength(0);
 await user.click(choice);await user.click(dialog.getByRole("button",{name:"保存选择"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(writes).toEqual([{purpose,expectedRevision:"r1",reference:second.reference,quote:second.quote,expectedMemberId:"member"}]);
 const saved=within(screen.getByRole("region",{name:"经营任务"}));
 expect(await saved.findByText(second.model)).toBeVisible();
 expect(saved.getByText(/发起任务时会核验模型是否可用/)).toBeVisible();
 expect(saved.queryByText(/经营任务尚未启用/)).toBeNull();
 client.clear();
});


it.each([
 {specified:false,ready:false,status:"未配置",group:"未配置"},
 {specified:true,ready:false,status:"单独指定",group:"待处理"},
 {specified:false,ready:true,status:"跟随企业设置",group:"跟随企业"},
])("distinguishes an ineligible general text default from a commerce choice ($status)",async({specified,ready,status,group})=>{
 const client=prepare(),user=userEvent.setup();
 const model={...a,source:"enterprise",model:"企业文本型号",quote:undefined,ready,
  ...(ready?{billingMode:"usage_only"}:{reason:"OPEN_CONSUMER_MISSING"})};
 const rows=[{purpose:"commerce.goal.decision",category:"text",specified,current:model,default:model}];
 const fetch=vi.fn(async()=>Response.json({organizationId:scope.organizationId,view:{revision:"r1",rows,options:[]}}));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}>
  <PurposeShortcut scope={scope} text/>
  <EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/>
 </QueryClientProvider>);
 expect(await screen.findByRole("button",{name:"设置经营任务"})).toHaveTextContent(status);
 const summary=screen.getByRole("link",{name:"按业务选模型"});
 expect(summary).toHaveTextContent(ready?"1 项跟随默认":"1 项"+group);
 if(!ready){
  expect(summary).not.toHaveTextContent("跟随默认");
  expect(screen.getByText(/此渠道暂不支持该用途/)).toBeVisible();
  expect(screen.getByText(/企业文本型号/)).toHaveTextContent(specified?"原配置":"企业默认");
 }
 if(!specified)expect(summary).not.toHaveTextContent("待处理");
 await user.click(screen.getByRole("button",{name:group+" 1"}));
 expect(screen.getByRole("button",{name:"设置经营任务"})).toBeVisible();
 expect(fetch).toHaveBeenCalledTimes(1);
 client.clear();
});

it("shows no phantom default or candidate for an empty enterprise commerce purpose",async()=>{
 const user=userEvent.setup(),client=prepare(),purpose="commerce.goal.decision";
 const fetch=vi.fn(async(_url:string,_init?:RequestInit)=>Response.json({organizationId:scope.organizationId,view:{revision:"NONE",rows:[{purpose,category:"text",specified:false}],options:[]}}));
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" conversationRoute="UNSELECTED" onSaved={async()=>{}}/></QueryClientProvider>);
 const settings=await screen.findByRole("button",{name:"设置经营任务"});expect(settings).toHaveTextContent("未配置");
 expect(screen.getByText(/尚未配置经营用途型号/)).toBeVisible();
 expect(screen.getByText(/普通聊天沿用原设置/)).toBeVisible();
 await user.click(settings);
 const dialog=within(screen.getByRole("dialog"));
 expect(await dialog.findByText(/暂无已登记的经营用途候选/)).toBeVisible();
 expect(dialog.getByText(/指定后，普通聊天和经营任务都使用这个模型/)).toBeVisible();
 expect(dialog.getAllByRole("radio")).toHaveLength(1);
 expect(dialog.getByRole("radio",{name:/不单独指定/})).toBeChecked();
 expect(dialog.queryByText(/gpt-5\.4-mini/i)).toBeNull();
 expect(fetch.mock.calls.filter(([,init])=>(init as RequestInit|undefined)?.method==="POST")).toHaveLength(0);
 client.clear();
});

it("recovers only pending verified platform prices on a writable page and refreshes both reads without testing",async()=>{
 const {client,result}=prepareLikeNamedModels();
 const [first,second]=result.channels,model=second.publication.textModels[0].model;
 const target={model,modelVersion:"first"},connectionId=second.connection.connectionId;
 let linked=false;
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"UNCONFIGURED",preview:null,revision:null});
  if(url.endsWith("/platform-channels"))return Response.json({...result,canWrite:true,textTestAvailable:true,channels:[first,
   {...second,pendingTextPrices:linked?undefined:[target]}]});
  if(!url.endsWith("/"+connectionId+"/recover-text-price"))throw Error("unexpected request");
  linked=true;
  return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init?.headers).get("Idempotency-Key"),
   result:{connectionId,...target,credentialRevision:"1",status:"linked"}});
 });
 vi.stubGlobal("fetch",fetch);
 const page=(disabled:boolean,invalid=false)=><QueryClientProvider client={client}><PlatformChannelConfiguration workspace disabled={disabled} scope={scope} member="member"
  providerRoute={invalid?{location:{step:"unavailable"},go:vi.fn()}:undefined} onSaved={async()=>{}}/></QueryClientProvider>;
 const {rerender}=render(page(true));
 await screen.findByRole("button",{name:model+" · 渠道乙"});
 vi.useFakeTimers();
 try{
  await act(async()=>{await vi.advanceTimersByTimeAsync(500)});
  rerender(page(false,true));
  expect(screen.getByText(/服务不在当前范围内/)).toBeVisible();
  await act(async()=>{await vi.advanceTimersByTimeAsync(500)});
 }finally{vi.useRealTimers()}
 expect(fetch.mock.calls.every(([url])=>url.endsWith("/platform-prices")||url.endsWith("/platform-channels"))).toBe(true);
 rerender(page(false));
 await waitFor(()=>expect(fetch.mock.calls.filter(([url])=>url.endsWith("/platform-channels"))).toHaveLength(2));
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/platform-prices"))).toHaveLength(2);
 const writes=fetch.mock.calls.filter(([url])=>!url.endsWith("/platform-prices")&&!url.endsWith("/platform-channels"));
 expect(writes).toHaveLength(1);
 const [url,init]=writes[0];
 expect(url).toMatch("/platform-channels/"+connectionId+"/recover-text-price");
 expect(init?.method).toBe("POST");
 expect(new Headers(init?.headers).get("X-Expected-Member-ID")).toBe("member");
 expect(JSON.parse(String(init?.body))).toEqual({...target,credentialRevision:"1",expectedMemberId:"member"});
 client.clear();
});

it.each(["enterprise","platform"])("shows inherited Chat from the active %s default and restores it without a new model test",async source=>{
 const client=prepare(),user=userEvent.setup(),purpose="commerce.goal.decision";
 const owned={...a,source:"enterprise",billingMode:"usage_only",model:"test-luna",configurationOnly:true};
 const inherited=source==="enterprise"?owned:{...sharedMini,plainChatReady:undefined};
 const pinned={...owned,reference:b.reference,model:"explicit-other",quote:b.quote};
 const writes:unknown[]=[];
 const read=vi.fn(async(url:string,init:RequestInit={})=>{
  const organizationId=scope.organizationId;
  if(init.method==="POST"){
   const body=JSON.parse(String(init.body));
   writes.push([url,body]);
   return Response.json({organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"r2",purpose,reference:null});
  }
  const specified=!writes.length;
  const row={purpose,category:"text",specified,current:specified?pinned:inherited,default:inherited};
  return Response.json({organizationId,view:{revision:specified?"r1":"r2",rows:[row],options:url.endsWith("/options/"+purpose)?[inherited,pinned]:[]}});
 });
 vi.stubGlobal("fetch",read);
 render(<QueryClientProvider client={client}>
  <table><tbody><EnterpriseConversation scope={scope} disabled={false}/></tbody></table>
  <EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" conversationRoute="SELECTED" onSaved={async()=>{}}/>
 </QueryClientProvider>);
 const overview=within(screen.getByRole("row"));
 expect(await overview.findByText("explicit-other")).toBeVisible();
 await user.click(await screen.findByRole("button",{name:/恢复跟随 · Chat/}));
 const dialog=within(screen.getByRole("dialog"));
 const restore=await dialog.findByRole("radio",{name:/跟随企业文本模型/});
 expect(restore).toBeChecked();
 expect(restore).toHaveAccessibleName(new RegExp(inherited.model));
 expect(restore).toHaveAccessibleName(source==="enterprise"?/不扣硕米点数/:/硕米点数扣除/);
 expect(dialog.queryByText(/经营任务暂停|不开启经营任务/)).toBeNull();
 await user.click(dialog.getByRole("button",{name:"恢复跟随企业文本模型"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(writes).toEqual([[expect.stringMatching(/\/model-purposes\/select$/),{expectedMemberId:"member",purpose,reference:null,clear:true,expectedRevision:"r1"}]]);
 expect(await overview.findByText(inherited.model)).toBeVisible();
 expect(overview.getByText(/跟随企业/)).toBeVisible();
 expect(screen.queryByRole("button",{name:/恢复跟随 · Chat/})).toBeNull();
 client.clear();
});

it("keeps per-original-image charges in image editing only and confirms the selected payer",async()=>{
 const client=prepare(),user=userEvent.setup(),purpose="product.image.manual",channel="ark-beijing-chat-v1",model="synthetic-editor";
 const owned={category:"image-generation",source:"enterprise",billingMode:"usage_only",model,channelName:"企业编辑账号",channel,ready:true,
  reference:{id:"editing-owned",version:"v1"},quote:"owned-proof"};
 const platform={...owned,source:"platform",billingMode:"platform_points",channelName:"平台编辑账号",reference:{id:"editing-platform",version:"v2"},quote:"platform-proof",
  price:{...sharedMini.price,model,channel,currency:"CNY",cnyMicrosPerCurrencyUnit:1000000,usageVersion:"preset-image-items-v1",
   rates:{...sharedMini.price.rates,inputText:0,outputText:0,inputImage:50000,outputImagePerItem:200000}}};
 const row={purpose,category:owned.category,current:owned,specified:true};
 const options={organizationId:scope.organizationId,view:{revision:"r1",rows:[row],options:[owned,platform]}};
 expect(currentModelPurposes.safeParse(options).success).toBe(true);
 expect(currentModelPurposes.safeParse({...options,view:{...options.view,rows:[{...row,purpose:"image.generation.default"}]}}).success).toBe(false);
 expect(currentModelPurposes.safeParse({...options,view:{...options.view,options:[{...platform,channel:"other",price:{...platform.price,channel:"other"}}]}}).success).toBe(false);
 const writes:unknown[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init:RequestInit={})=>{
  if(init.method==="POST"){
   writes.push(JSON.parse(String(init.body)));
   return Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key"),revision:"r2",purpose,reference:platform.reference});
  }
  if(url.endsWith("/options/"+purpose))return Response.json(options);
  return Response.json({organizationId:scope.organizationId,view:{revision:writes.length?"r2":"r1",rows:[{...row,current:writes.length?platform:owned}],options:[]}});
 }));
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} imageDefaults presentation="images" onSaved={async()=>{}}/></QueryClientProvider>);
 const button=await screen.findByRole("button",{name:"设置图片编辑"});
 expect(button).toHaveTextContent(/企业.*不扣/);
 await user.click(button);
 const dialog=within(screen.getByRole("dialog"));
 await user.click(await dialog.findByRole("radio",{name:/平台编辑账号.*最多扣 70 点.*¥0\.2.*原图 ¥0\.05/}));
 expect(writes).toHaveLength(0);
 await user.click(dialog.getByRole("button",{name:"保存图片编辑默认模型"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(writes).toEqual([{purpose,reference:platform.reference,quote:platform.quote,expectedRevision:"r1",expectedMemberId:"member"}]);
 expect(button).toHaveTextContent(/平台编辑账号.*最多扣 70 点/);
 client.clear();
});
