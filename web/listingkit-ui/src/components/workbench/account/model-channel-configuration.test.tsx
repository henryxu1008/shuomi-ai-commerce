import {afterEach,expect,it,vi} from "vitest";
import {act,cleanup,render,screen,waitFor,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {EnterpriseModelPurposes,EnterpriseImagePurposeChoices,EnterpriseTextChoice,PlatformChannelConfiguration} from "./model-channel-configuration";
import {BailianVerification} from "./bailian-verification";

function prepare() {
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true;}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false;}});
 return new QueryClient();
}
const scope={userId:"actor",organizationId:"org-a"};
const ref={id:"pm-official-a",version:"v1"};
const a={category:"text",reference:ref,channel:"openai-direct",channelName:"渠道甲",source:"platform",model:"gpt-5.4-mini-2026-03-17",ready:true,quote:"quote-a"};
const b={...a,reference:{...ref,id:"pm-official-b"},channelName:"渠道乙",quote:"quote-b"};

afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals();});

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
    expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",credentialRevision:"1"});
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
    expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",credentialRevision:"1"});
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
 expect(submitted).toBe(false);
 await user.click(within(screen.getByRole("dialog",{name:"验证千问调用"})).getByRole("button",{name:"开始验证"}));
 await user.click(await screen.findByRole("button",{name:"重新读取验证结果"}));
 expect(await screen.findByText("本次结果未能确认，请核对百炼用量记录。")).toBeVisible();
 expect(screen.getByText(/普通回复.*输入 50 Token/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"验证调用"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
 const shortTask=await screen.findByRole("button",{name:"验证短任务模式"});
 await user.click(shortTask);
 await user.click(within(screen.getByRole("dialog",{name:"验证千问短任务模式"})).getByRole("button",{name:"开始验证"}));
 expect(await screen.findByText("短任务模式的回复和用量已核对。")).toBeVisible();
 await waitFor(()=>expect(fetch.mock.calls.filter(([url,init])=>url.endsWith("/bailian-short-task-verification")&&init?.method==="POST")).toHaveLength(1));
 expect(fetch.mock.calls.filter(([url,init])=>url.endsWith("/bailian-verification")&&init?.method==="POST")).toHaveLength(1);
 const planning=await screen.findByRole("button",{name:"验证商品规划格式"});
 await user.click(planning);
 expect(planningSubmitted).toBe(false);
 const planningDialog=screen.getByRole("dialog",{name:"验证千问商品规划格式"});
 expect(within(planningDialog).getByText(/发送一条测试/)).toBeVisible();
 await user.click(within(planningDialog).getByRole("button",{name:"开始验证"}));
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
 const dialog=within(screen.getByRole("dialog",{name:"核验项目卖点规划格式"}));
 expect(dialog.getByText(/¥0\.01728/)).toBeVisible();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
 await user.click(dialog.getByRole("button",{name:"开始验证"}));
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
 expect(JSON.parse(sent[0][1]?.body as string)).toEqual({expectedMemberId:"member",credentialRevision:"1",verificationReference:prior});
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
 expect(await generate.findByText(/新的生成核验参考费用最多 ¥0\.01824/)).toBeVisible();
 await user.click(generate.getByRole("button",{name:"查看前次核验"}));
 expect(await generate.findByText(/本次结果未能确认/)).toBeVisible();
 await user.click(generate.getByRole("button",{name:"读取当前价目的核验"}));
 await user.click(await generate.findByRole("button",{name:"另做一次生成核验"}));
 const dialog=within(screen.getByRole("dialog",{name:"核验项目卖点生成格式"}));
 expect(dialog.getByText("前次结果待核实，这次会另发一条测试。")).toBeVisible();
 expect(dialog.getByText(/¥0\.01824/)).toBeVisible();
 expect(sends()).toHaveLength(0);
 await user.click(dialog.getByRole("button",{name:"开始验证"}));
 await waitFor(()=>expect(sends()).toHaveLength(1));
 expect(JSON.parse(String(sends()[0][1]?.body))).toEqual({expectedMemberId:"member",credentialRevision:"1",verificationReference:followUp});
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
  await user.click(screen.getByRole("button",{name:"返回文本型号"}));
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
 const renderPane=(providers:boolean)=>render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}
  imagePurpose={providers?undefined:"generation"} workspace={providers} providers={providers} initialTextView={providers?"channels":"models"}/></QueryClientProvider>);
 const old=renderPane(false);
 expect(await screen.findByRole("link",{name:"前往提供方管理账号"})).toHaveAttribute("href","/workbench/account/organization/platform-models?section=providers");
 expect(screen.queryByLabelText("服务密钥")).not.toBeInTheDocument();
 old.unmount();renderPane(true);
 await user.click(await screen.findByRole("button",{name:"添加平台渠道"}));
 await user.type(screen.getByLabelText("渠道名称"),"商品生图");
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-image-key");
 await user.click(screen.getByRole("button",{name:"保存"}));
 expect(await screen.findByRole("heading",{name:"商品生图",level:3})).toBeVisible();
 await user.click(await screen.findByRole("button",{name:"配置生图与图片编辑"}));
 expect(await screen.findByRole("link",{name:"维护适用参考价"})).toHaveAttribute("href","/workbench/account/organization/platform-models?section=prices");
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

it("registers a supported Bailian vision provider only from providers",async()=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner";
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
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}} workspace providers initialTextView="channels"/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加平台渠道"}));
 const dialog=within(screen.getByRole("dialog",{name:"添加平台渠道"}));
 await user.selectOptions(dialog.getByLabelText("提供方"),"bailian-responses-v1");
 await user.type(dialog.getByLabelText("渠道名称"),"百炼北京多图");
 const workspace=dialog.getByLabelText(/北京业务空间地址/);
 expect(workspace).toHaveAccessibleDescription(/完整 HTTPS 服务地址.*不要只填写空间 ID 或通用 DashScope API 地址/);
 await user.type(workspace,"https://fixture.cn-beijing.maas.aliyuncs.com");
 await user.type(dialog.getByLabelText("服务密钥"),"synthetic-key");
 await user.click(dialog.getByRole("button",{name:"保存"}));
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
 expect(screen.getByText("本次切换影响硕米 Chat、商品内容。")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"确认切换"}));
 await waitFor(()=>expect(saved).toHaveBeenCalledOnce());
 expect(await screen.findByText("渠道乙")).toBeVisible();
 expect(screen.queryByRole("dialog")).toBeNull();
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
 await user.click(screen.getByText("查看常用模型提供商"));
 await user.click(screen.getByRole("button",{name:/选用阿里云百炼/}));
 expect(screen.getByLabelText("提供方")).toHaveValue("bailian-responses-v1");
 expect(screen.getByLabelText(/^北京业务空间地址/)).toHaveValue("");
 expect(screen.getByRole("link",{name:"OpenRouter官方说明"}).closest("li")).toHaveTextContent("此处暂不可配置");
 expect(fetch.mock.calls.filter(([,call])=>call.method==="POST")).toHaveLength(0);
 await user.click(screen.getByRole("button",{name:"选用OpenAI模板"}));
 await user.type(screen.getByLabelText("渠道名称"),"主渠道");
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-platform-key");
 await user.click(screen.getByRole("button",{name:"保存"}));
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

it("admits a selectable enterprise-owned model without a reference price",async()=>{
 const client=prepare(),user=userEvent.setup();
 const owned={...b,source:"enterprise",billingMode:"usage_only",reference:{id:"um-owned",version:"v1"},channelName:"企业模型"};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({organizationId:scope.organizationId,view:{revision:"prior",current:a,options:[owned]}})));
 render(<QueryClientProvider client={client}><EnterpriseTextChoice scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"切换"}));
 await user.click(screen.getByRole("radio",{name:/企业模型/}));
 expect(screen.getByText("不消耗硕米 AI 点数")).toBeVisible();
 expect(screen.getByText("厂商向企业的厂商账号计费。硕米只记录用量。")).toBeVisible();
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
 expect(await screen.findByText("本企业使用平台默认。")).toBeVisible();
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
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member",credentialRevision:"1"});
   submissions++;
  }
  const result=submissions===0?{connectionId,status:"not-started"}:
   submissions===1?{connectionId,status:"checking",continuation:"capped",normal}:
    {connectionId,status:"verified",normal,capped};
  return Response.json({organizationId:scope.organizationId,result,
   ...(submitted?{actorId:scope.userId,requestKey:new Headers(init.headers).get("Idempotency-Key")}:{})});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"qwen4-max · 百炼千问"}));
 await user.click(await screen.findByRole("button",{name:"验证调用"}));
 await user.click(screen.getByRole("button",{name:"开始验证"}));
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
 const view={revision:"prior",current:a,options:[a,b],purposes:["aiworkbench_chat_intent","aiworkbench_skill_authoring","shop.operations-diagnosis.decision"]};
 const original={organizationId:scope.organizationId,view};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json(original)));
 render(<QueryClientProvider client={client}><EnterpriseTextChoice scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"切换"}));
 const dialog=within(screen.getByRole("dialog"));
 expect(dialog.getByText("本次切换影响Chat 意图判断、技能编写、店铺诊断。")).toBeVisible();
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
 await user.click(screen.getByRole("button",{name:"返回文本型号"}));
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
  await user.click(screen.getByRole("button",{name:"返回文本型号"}));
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

it("pins a combined copy model even when equal to the default, then restores the changed default",async()=>{
 const user=userEvent.setup(),client=prepare(),purpose="product.content.combined";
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
  return Response.json({organizationId:scope.organizationId,view:{revision,rows:options?[row]:[row,{...row,purpose:"product.content.title",specified:false,current:currentDefault}],options:options?[a,b]:[]}});
 });
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} onSaved={async()=>{}}/></QueryClientProvider>);
 const open=async()=>{const button=await screen.findByRole("button",{name:"设置组合生成商品文案"});await waitFor(()=>expect(button).toBeEnabled());await user.click(button);return within(screen.getByRole("dialog"))};
 const dialog=await open();
 await user.click(await dialog.findByRole("radio",{name:/^渠道甲/}));
 await user.click(dialog.getByRole("button",{name:"保存选择"}));
 expect(await screen.findByText("单独指定")).toBeVisible();
 const reset=await open();
 await user.click(await reset.findByRole("radio",{name:/跟随企业设置.*渠道乙/}));
 await user.click(reset.getByRole("button",{name:"保存选择"}));
 await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
 expect(screen.getAllByText("跟随企业设置")).toHaveLength(2);
 expect(revision).toBe("r3");
});

it("retains the withdrawn binding and verifies a lost reset response against the original purpose",async()=>{
 const user=userEvent.setup(),client=prepare(),purpose="product.content.title";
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
 await user.click(screen.getByRole("button",{name:"设置生成商品标题"}));
 const dialog=within(screen.getByRole("dialog"));
 await user.click(await dialog.findByRole("radio",{name:/跟随企业设置/}));
 await user.click(dialog.getByRole("button",{name:"保存选择"}));
 await dialog.findByText(/结果暂未确认/);
 page.unmount();mount();
 await user.click(await screen.findByRole("button",{name:"查询本次结果"}));
 await screen.findByText(/结果暂未确认/);
 await user.click(screen.getByRole("button",{name:"查询本次结果"}));
 expect(await screen.findByText("跟随企业设置")).toBeVisible();
 expect(checks).toBe(2);
 expect(writes).toBe(1);
});

it.each([true,false])("stops after a lost receipt and recovers the original key (committed %s)",async committed=>{
 const client=prepare(),user=userEvent.setup();
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const registration={organizationId,connectionId,template:"grsai-responses-v1",name:"测试渠道",revision:"1"};
 const connection={organizationId,connectionId,provider:"grsai",channel:"grsai-responses",region:"global",account:"default",revision:"1",enabled:true,keyPresent:true,models:[],registration,baseUrl:"https://grsaiapi.com/v1"};
 let revision="NONE";
 const textModels:{model:string;priceId:string;organizations:string[];version:string;publicationVersion:string}[]=[];
 const keys:string[]=[];
 let lostBody="";
 const publication={connectionId,priceId:"",organizations:[],textModels};
 const receipt=()=>Response.json({organizationId:scope.organizationId,actorId:scope.userId,requestKey:keys.at(-1),revision,result:publication});
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.endsWith("/platform-prices"))return Response.json({status:"EMPTY",preview:null});
  if(url.endsWith("/publish")){
   const key=new Headers(init.headers).get("Idempotency-Key")!;
   if(keys.length===2){
    expect(key).toBe(keys[1]);expect(init.body).toBe(lostBody);
   }else{expect(keys).not.toContain(key);keys.push(key)}
   const body=JSON.parse(String(init.body));
   expect(body.expectedRevision).toBe(revision);expect(body.expectedConnectionRevision).toBe("1");
   expect(body.modelAction).toBe("register");expect(body.capabilityProfile).toBe(registration.template);
   expect(body.textModel).toEqual({model:keys.length===1?"Test.A":"Test.a",priceId:"",organizations:[]});
   if(keys.length===2&&!committed&&!lostBody){lostBody=String(init.body);throw Error("offline")}
   revision="rev-"+keys.length;
   textModels.push({...body.textModel,version:revision,publicationVersion:revision});
   if(keys.length===2&&committed)throw Error("lost");
   return receipt();
  }
  if(url.endsWith("/receipts/"+keys.at(-1)))return committed?receipt():Response.json({code:"NOT_FOUND"},{status:404});
  return Response.json({organizationId:scope.organizationId,canWrite:true,grsaiResponsesRegistration:true,channels:[{connection,revision,publication}],organizations:[]});
 });
 vi.stubGlobal("fetch",fetch);
 const mount=()=>render(<QueryClientProvider client={client}><PlatformChannelConfiguration scope={scope} member="member" onSaved={async()=>{}}/></QueryClientProvider>);
 const first=mount();
 await user.click(await screen.findByRole("button",{name:"管理渠道"}));await user.click(await screen.findByRole("button",{name:"测试渠道"}));
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 const dialog=within(screen.getByRole("dialog",{name:"添加文本型号"}));
 await user.type(dialog.getByRole("textbox",{name:"准确型号"}),"Test.A{Enter}Test.A{Enter}Test.a{Enter}Later");
 await user.click(dialog.getByRole("button",{name:"添加为草稿"}));
 expect(await dialog.findByText(/Test.a · 结果待核实/)).toBeVisible();expect(dialog.getByText(/Later · 未处理/)).toBeVisible();
 expect(keys).toHaveLength(2);first.unmount();mount();
 await user.click(await screen.findByRole("button",{name:"查询本次结果"}));
 await waitFor(()=>expect(fetch.mock.calls.some(([url])=>url.endsWith("/receipts/"+keys[1]))).toBe(true));
 if(!committed)await user.click(await screen.findByRole("button",{name:"用原请求号重新提交"}));
 expect(await screen.findByText("已保存。")).toBeVisible();
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/publish"))).toHaveLength(committed?2:3);
 expect(keys).toHaveLength(2);client.clear();
});

it("filters and searches the dedicated purpose workspace without changing configuration",async()=>{
 const client=prepare(),user=userEvent.setup();
 const fetch=vi.fn(async(_url:string,init:RequestInit={})=>{
  expect(init.method??"GET").toBe("GET");
  return Response.json({
  organizationId:scope.organizationId,view:{revision:"r1",rows:[
   {purpose:"product.content.combined",category:"text",current:a,default:b,specified:true},
   {purpose:"product.content.title",category:"text",current:b,default:b,specified:false},
  ],options:[]},
 });});
 vi.stubGlobal("fetch",fetch);
 render(<QueryClientProvider client={client}><EnterpriseModelPurposes scope={scope} member="member" disabled={false} presentation="workspace" onSaved={async()=>{}}/></QueryClientProvider>);
 const combined=await screen.findByRole("button",{name:/^设置组合/});
 expect(combined).toBeVisible();
 await user.click(screen.getByRole("button",{name:/^单独指定 1$/}));
 expect(screen.getByRole("button",{name:/^单独指定 1$/})).toHaveAttribute("aria-pressed","true");
 expect(combined).toBeVisible();
 const search=screen.getByRole("searchbox");
 await user.type(search,"no-such-model");
 expect(screen.queryByRole("button",{name:/^设置组合/})).toBeNull();
 expect(screen.getByRole("status")).toHaveTextContent(/未找到/);
 await user.clear(search);
 expect(screen.getByRole("button",{name:/^设置组合/})).toBeVisible();
 expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
 client.clear();
});
