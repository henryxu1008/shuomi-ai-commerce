import {afterEach,expect,it,vi} from "vitest";
import {act,cleanup,fireEvent,render,screen,waitFor,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {EnterpriseModelEditor,ModelRoutePricingPage,OfficialPriceEditor,ModelRoutePricingEntry} from "./model-route-pricing";
import {SearchServiceSettings} from "./search-service-settings";
import {PlatformAcquisitionTitleApproval,PlatformStoreRouteChoiceApproval} from "./model-channel-configuration";
import {withoutPublicationVersion} from "@/lib/contracts/model-route-pricing";
const state=vi.hoisted(()=>({context:{permissions:["workbench.agent.configure"],roles:[],user:{id:"maintainer"},effectiveOrganization:{id:"org-a",name:"企业甲"},effectiveMemberId:"member-a",registerOrganizationSwitchGuard:()=>()=>{},isLoading:false,isSwitching:false,error:null as {status:number}|null,blockingError:null,selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"NEEDS_CONFIGURATION",retry:vi.fn<()=>Promise<object|null>>(async()=>({}))}}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>state.context}));
const scope={userId:"maintainer",organizationId:"org-a"};
const enterpriseModelsURL="/api/model-route-pricing/enterprise";
const selection={schemaVersion:1,unitVersion:"ai-micropoint-v1",defaultChannel:"openai-direct",text:{id:"openai-mini",version:"approved-default-v1"},image:{id:"openai-flare",version:"approved-default-v1"},multimodal:{id:"openai-mini",version:"approved-default-v1"}};
const models=(ready=false)=>["text","image-generation","multimodal"].map(category=>({category,reference:category==="image-generation"?selection.image:selection.text,channel:"openai-direct",model:category==="image-generation"?"gpt-image-2.5-flare-2026-09-08":"gpt-5.4-mini-2026-03-17",ready,...ready?{}:{reason:category==="image-generation"?"PROTOCOL_AND_COST_BOUND_MISSING":"BINDING_NOT_ADMITTED"}}));
const clients:QueryClient[]=[];
const revision=(id:string,key="read-key")=>({
 id,key,scope:{organizationId:"org-a",capability:"ai.models.enterprise"},parent:"NONE",schemaVersion:1,
 payload:{bindingId:"",credentialVersion:"",rates:{},sharedModels:selection},digest:"digest",actorId:"maintainer",publishedAt:"2026-11-03T00:00:00Z",
});

it("shows three published enterprise defaults above the purpose list with actual fee facts and distinct editor destinations",async()=>{
 const fetch=fixture(true),original=fetch.getMockImplementation()!;
 fetch.mockImplementation((url,init)=>url===enterpriseModelsURL
  ? Promise.resolve(Response.json({status:"READY",revision:revision("current"),modelPurposesEnabled:true,
     preview:{ready:true,models:models(true).map(model=>model.category==="text"?{...model,source:"enterprise",billingMode:"usage_only"}:model)}}))
  : original(url,init));
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" workspaceNavigation enterpriseSection="purposes"/></QueryClientProvider>);
 const defaults=within(await screen.findByRole("region",{name:"企业默认模型"}));
 expect(await defaults.findByRole("link",{name:"修改企业默认文本模型"})).toHaveTextContent("企业向服务商付费，不扣硕米点数");
 expect(defaults.getByRole("link",{name:"修改图片理解模型"})).toHaveAttribute("href",expect.stringMatching(/\?view=images#enterprise-default-multimodal$/));
 expect(defaults.getByRole("link",{name:"修改商品图片模型"})).toHaveAttribute("href",expect.stringMatching(/\?view=images#enterprise-default-image-generation$/));
 expect(defaults.getByRole("link",{name:"修改商品图片模型"})).toHaveTextContent("费用待确认");
});


it.each(["SELECTED", "UNAVAILABLE"])("shows one Chat model across the overview and settings when the shared route is %s",async route=>{
 Object.assign(state.context,{aiWorkbenchCommerceRouteState:route});
 const fetch=fixture(true),original=fetch.getMockImplementation()!;
 const planning={...models(true)[0],source:"enterprise",billingMode:"usage_only",plainChatReady:true};
 const conversation={...planning,plainChatReady:undefined,model:"shared-chat",configurationOnly:true};
 fetch.mockImplementation(async(url,init)=>{
  if(url===enterpriseModelsURL)return Response.json({status:"READY",revision:revision("current"),modelPurposesEnabled:true,registeredChatEnabled:true,preview:{ready:true,models:models(true)}});
  if(url.endsWith("/enterprise/model-purposes"))return Response.json({organizationId:"org-a",view:{revision:"current",rows:[
   {purpose:"aiworkbench_chat_plan",category:"text",specified:false,current:planning},
   {purpose:"commerce.goal.decision",category:"text",specified:true,current:conversation},
  ],options:[]}});
  if(url.endsWith("/enterprise/registered-chat"))return Response.json({organizationId:"org-a",view:{revision:"NONE",channels:[],models:[]}});
  return original(url,init);
 });
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 const page=(section?:"purposes")=><QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" workspaceNavigation enterpriseSection={section}/></QueryClientProvider>;
 const {rerender}=render(page());
 const row=await screen.findByRole("row",{name:/普通聊天与经营任务/});
 await waitFor(()=>expect(row).toHaveTextContent(route==="SELECTED"?"shared-chat":"待确认"));
 expect(row).not.toHaveTextContent(planning.model);
 expect(within(row).getByRole("link")).toHaveAttribute("href",expect.stringContaining("?view=purposes#chat"));
 rerender(page("purposes"));
 const chat=await screen.findByRole("region",{name:/普通聊天与经营任务/});
 expect(chat).toHaveAttribute("id","chat");
 expect(chat).toHaveTextContent("shared-chat");
 if(route==="UNAVAILABLE"){
  expect(chat).toHaveTextContent("暂时无法核实对话设置，请刷新后再确认");
  expect(chat).not.toHaveTextContent("日常问答和经营任务使用同一模型");
 }else expect(chat).toHaveTextContent("日常问答和经营任务使用同一模型");
 expect(screen.queryByRole("region",{name:"任务规划"})).toBeNull();
 expect(screen.queryByRole("button",{name:/Chat 专项设置/})).toBeNull();
 expect(screen.getByRole("button",{name:"全部 1"})).toBeVisible();
 expect(screen.getByRole("button",{name:"跟随企业 0"})).toBeVisible();
 fireEvent.change(screen.getByRole("searchbox",{name:"搜索业务用途或模型"}),{target:{value:planning.model}});
 expect(screen.queryByRole("button",{name:"设置任务规划"})).toBeNull();
 expect(screen.queryByRole("button",{name:"选择普通聊天模型"})).toBeNull();
 expect(screen.queryByText(/普通聊天与任务规划/)).toBeNull();
 expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

const fromVision={connectionId:"uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d2",model:"fixture-vlm",version:"source-1",media:"vision" as const,commerce:false};
const selfVision={...models(true)[2],model:fromVision.model,channelName:"企业账号",source:"enterprise",billingMode:"usage_only",sourceVersion:fromVision.version,
 reference:{id:"um-vision-own",version:"vision-v1-"+fromVision.connectionId+".media-1"},quote:"a".repeat(64)};
const sharedVision={...selfVision,channelName:"平台账号",source:"platform",billingMode:"platform_points",sourceVersion:undefined,
 reference:{id:"vision-shared",version:"vision-v1-uc-22ff6319-fdb7-5c55-9fa6-c7c16c0048d3.media-3"},quote:"b".repeat(64),
 price:{model:fromVision.model,channel:selfVision.channel,unitVersion:selection.unitVersion,priceVersion:"rates",usageVersion:"tokens",currency:"USD",fxVersion:"fx",cnyMicrosPerCurrencyUnit:7000000,
 rates:{inputText:10000,inputImage:10000,cachedInputImage:0,cachedInputText:0,outputText:20000,outputImage:0}}};

async function visionForm({hint=true,owned=selfVision,quoteChanged=false,previewVersion=false,saved=false}={}){
 const requests=fixture(),options=[sharedVision,{...selfVision,reference:{...sharedVision.reference,id:"um-vision-other"}},owned,...models(true)];
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 const bodies=(op:string)=>requests.mock.calls.filter(([url])=>url.endsWith("/"+op)).map(([,init])=>JSON.parse(String(init?.body)));
 requests.mockImplementation(async(url,init)=>{
  if(url===enterpriseModelsURL)return saved?Response.json({status:"READY",revision:{...revision("saved"),payload:{...revision("saved").payload,sharedModels:{...selection,multimodal:owned.reference}}},preview:{ready:true,models:[...models(true).slice(0,2),owned]}}):Response.json({status:"UNCONFIGURED",revision:null,preview:null});
  if(url.endsWith("/options"))return Response.json({organizationId:"org-a",channels:["openai-direct"],models:options});
  if(url.endsWith("/validate")){
   const {selection,expectedRevision}=JSON.parse(String(init?.body));
   const selected=options.find(o=>o.reference.id===selection.multimodal.id)!;
   return Response.json({selection,expectedRevision,preview:{ready:false,models:[quoteChanged?{...selected,quote:"c".repeat(64)}:previewVersion?{...selected,sourceVersion:"other-source"}:selected]}});
  }
  return Response.json({code:"CONFLICT"},{status:409});
 });
 render(<QueryClientProvider client={client}><EnterpriseModelEditor scope={scope} workspace imageOnly visionOrigin={hint?fromVision:undefined}/></QueryClientProvider>);
 const section=await screen.findByRole("region",{name:"图片理解"});
 return {section,bodies,client,options,user:userEvent.setup()};
}

it("preselects only the verified owned vision default and pins its quote through preview and explicit save",async()=>{
 const {section,bodies,user}=await visionForm();
 expect(within(section).getByRole("combobox")).toHaveValue(selfVision.reference.id+"/"+selfVision.reference.version);
 expect(section).toHaveTextContent("企业向服务商付费");
 expect(section).toHaveTextContent(/分析商品图片.*带图录入.*默认跟随/);
 expect(section).not.toHaveTextContent("仅支持平台扣点");
 expect(bodies("validate")).toHaveLength(0);
 await user.click(screen.getByText("检查并预览"));
 const confirm=await screen.findByRole("button",{name:"确认保存图片模型"});
 expect(bodies("validate")).toEqual([{expectedRevision:"NONE",selection:{unitVersion:selection.unitVersion,schemaVersion:2,multimodal:selfVision.reference},visionQuote:selfVision.quote}]);
 expect(bodies("publish")).toHaveLength(0);
 expect(screen.queryByText("暂无适用参考价或汇率。")).toBeNull();
 expect(screen.getByRole("heading",{name:/图片理解模型.*企业账号.*fixture-vlm/})).toBeVisible();
 await user.click(confirm);
 await waitFor(()=>expect(bodies("publish")).toEqual(bodies("validate")));
});

it.each([{sourceVersion:"source-2"},{ready:false},{quote:"unquoted"}])("never substitutes another vision default for a stale link (%o)",async override=>{
 const {section,bodies}=await visionForm({owned:{...selfVision,...override}});
 expect(section).toHaveTextContent("请重新选择");
 expect(screen.queryByText("检查并预览")).toBeNull();
 expect(bodies("validate")).toHaveLength(0);
});

it("blocks an enterprise preview that silently switches the registered version",async()=>{
 const {user,bodies}=await visionForm({previewVersion:true});
 await user.click(screen.getByText("检查并预览"));
 expect(await screen.findByRole("alert")).toHaveTextContent(/版本已有更新/);
 expect(screen.queryByText("确认保存图片模型")).toBeNull();
 expect(bodies("publish")).toHaveLength(0);
});

it("allows an opened platform vision default but blocks a preview with a different quote",async()=>{
 const {section,user,bodies}=await visionForm({hint:false,quoteChanged:true});
 await user.click(within(section).getByRole("button",{name:"调整图片理解"}));
 await user.selectOptions(within(section).getByRole("combobox"),sharedVision.reference.id+"/"+sharedVision.reference.version);
 expect(section).toHaveTextContent("平台账号");
 expect(section).toHaveTextContent("点数");
 await user.click(screen.getByText("检查并预览"));
 await screen.findByRole("alert");
 expect(bodies("validate")[0].visionQuote).toBe(sharedVision.quote);
 expect(screen.queryByText("确认保存图片模型")).toBeNull();
});

it("keeps a vision draft on refresh but requires a new choice when the quote changes",async()=>{
 const {client,options,user,section}=await visionForm();
 await user.click(screen.getByText("检查并预览"));
 await screen.findByText("确认保存图片模型");
 const repriced={...selfVision,quote:"c".repeat(64)};
 options[2]=repriced;
 await act(async()=>{await client.invalidateQueries()});
 await waitFor(()=>expect(screen.getByText("检查并预览")).toBeDisabled());
 expect(section).toHaveTextContent("报价");
 expect(screen.queryByText("确认保存图片模型")).toBeNull();
 await user.click(screen.getByText("取消更改"));
 expect(screen.queryByText("检查并预览")).toBeNull();
});

it("retains an existing vision default without requoting it when changing a different category",async()=>{
 const {user,bodies,section}=await visionForm({saved:true});
 expect(section).toHaveTextContent("已配置");
 expect(screen.queryByText("检查并预览")).toBeNull();
 await user.click(screen.getByRole("button",{name:"调整图片生成"}));
 await user.selectOptions(screen.getByRole("combobox"),selection.image.id+"/"+selection.image.version);
 await user.click(screen.getByText("检查并预览"));
 await screen.findByText("确认保存图片模型");
 expect(bodies("validate")[0]).not.toHaveProperty("visionQuote");
});

const visionPreset={...models()[2],reason:"VISION_CONSUMER_NOT_IMPLEMENTED"};
function workspaceFixture(view:"purposes"|"overview",revisionId="current",preset=false){
 const fetch=fixture(true),original=fetch.getMockImplementation()!;
 const own={...models(true)[0],source:"enterprise",billingMode:"usage_only"};
 fetch.mockImplementation(async(url,init)=>{
  if(url===enterpriseModelsURL)return Response.json({status:preset?"NEEDS_CONFIGURATION":"READY",revision:revision("current"),modelPurposesEnabled:true,textChoiceEnabled:true,
    preview:{ready:!preset,models:models(true).map(model=>preset&&model.category==="multimodal"?visionPreset:model)}});
  if(url.endsWith("/enterprise/text-choice"))return Response.json({organizationId:"org-a",view:{revision:revisionId,current:own,options:[own]}});
  if(url.endsWith("/enterprise/model-purposes"))return Response.json({organizationId:"org-a",view:{revision:"current",rows:[
   {purpose:"product.content.title",category:"text",specified:true,current:own},
   {purpose:"product.content.description",category:"text",specified:false},
  ],options:[]}});
  return original(url,init);
 });
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" workspaceNavigation enterpriseSection={view==="overview"?undefined:view}/></QueryClientProvider>);
 return fetch;
}

it("shows an unregistered vision preset without claiming a model, source or payer on the overview",async()=>{
 const fetch=workspaceFixture("overview","current",true);
 const row=await screen.findByRole("row",{name:/看图分析/});
 await waitFor(()=>expect(row).toHaveTextContent("尚未配置可用模型"));
 expect(row).not.toHaveTextContent(/gpt-5|原配置|来源待确认|费用待确认|改选/);
 expect(fetch.mock.calls.some(([url])=>url.endsWith("/enterprise/options"))).toBe(false);
});

it.each([true,false])("avoids empty controls when only a vision preset is listed without a saved choice (compact %s)",async compact=>{
 const requests=fixture();
 requests.mockImplementation(async url=>url===enterpriseModelsURL
  ?Response.json({status:"UNCONFIGURED",revision:null,preview:null})
  :Response.json({organizationId:"org-a",channels:["openai-direct"],models:[visionPreset]}));
 const client=new QueryClient();clients.push(client);
 render(<QueryClientProvider client={client}><EnterpriseModelEditor scope={scope} workspace imageOnly compactImage={compact?"multimodal":undefined}/></QueryClientProvider>);
 const vision=await screen.findByRole("region",{name:"图片理解"});
 expect(vision).toHaveTextContent("尚未选择模型");
 expect(vision).toHaveTextContent("请联系管理员");
 expect(within(vision).queryByRole("combobox")).toBeNull();
 expect(within(vision).queryByRole("button",{name:"调整图片理解"})).toBeNull();
});

it.each(["none","ready","error"])("distinguishes a vision preset from its alternatives (%s)",async state=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 const user=userEvent.setup(),requests=workspaceFixture("purposes","current",true),base=requests.getMockImplementation()!;
 const other={...models(true)[2],reference:{id:"registered-vision",version:"v2"},source:"enterprise",billingMode:"usage_only"};
 requests.mockImplementation(async(url,init)=>url.endsWith("/enterprise/options")
  ?state==="error"?Response.json({},{status:503}):Response.json({organizationId:"org-a",channels:["openai-direct"],models:state==="ready"?[visionPreset,other]:[visionPreset]})
  :base(url,init));
 const card=await waitFor(()=>{
  const trigger=screen.getByRole("button",{name:"修改图片理解模型"});
  expect(trigger).toBeEnabled();
  return trigger;
 });
 expect(card).toHaveTextContent("尚未配置可用模型");
 expect(card).not.toHaveTextContent(/gpt-5|来源待确认|改选/);
 expect(requests.mock.calls.some(([url])=>url.endsWith("/enterprise/options"))).toBe(false);
 await user.click(card);
 const dialog=await screen.findByRole("dialog",{name:"更换默认图片理解模型"});
 if(state==="error"){
  expect(await within(dialog).findByRole("alert")).toHaveTextContent("可选模型暂时无法读取");
  expect(dialog).not.toHaveTextContent("请联系");
 }else{
  await waitFor(()=>expect(dialog).toHaveTextContent("尚未配置可用模型"));
  expect(dialog).not.toHaveTextContent(/原配置|来源待确认|费用待确认|暂不能用于图片分析/);
  expect(within(dialog).queryByText("检查并预览")).toBeNull();
  if(state==="ready"){
   const select=within(dialog).getByRole("combobox");
   expect(select).not.toHaveValue("registered-vision/v2");
   await user.selectOptions(select,"registered-vision/v2");
   expect(dialog).toHaveTextContent("企业向服务商付费");
   expect(dialog).not.toHaveTextContent("尚未配置可用模型");
   expect(within(dialog).getByText("检查并预览")).toBeEnabled();
  }else{
   expect(dialog).toHaveTextContent("请联系管理员");
   expect(dialog).not.toHaveTextContent(/改选|openai-mini/);
  }
 }
 expect(requests.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});

it.each(["multimodal","image-generation","retry-image"])("retains the unsaved overview default across a reconnect (%s)",async scenario=>{
 const category=scenario==="retry-image"?"image-generation":scenario;
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 const user=userEvent.setup(),requests=workspaceFixture("overview"),base=requests.getMockImplementation()!;
 const next={...models(true).find(m=>m.category===category)!,reference:{id:"next",version:"v2"},source:"enterprise",billingMode:"usage_only"};
 const hold=Promise.withResolvers<void>();
 let reconnecting=false,waiting=false;
 requests.mockImplementation(async(url,init)=>{
  if(reconnecting&&url===enterpriseModelsURL){
   waiting=true;await hold.promise;
   if(scenario==="retry-image")return Response.json({code:"UNAVAILABLE"},{status:503});
  }
  if(url.endsWith("/enterprise/options"))return Response.json({organizationId:"org-a",channels:["openai-direct"],models:[...models(true),next]});
  return base(url,init);
 });
 try{
  const name=category==="multimodal"?"更换默认图片理解模型":"更换默认商品图片模型";
  await user.click(await screen.findByRole("button",{name}));
  const dialog=await screen.findByRole("dialog",{name});
  const select=await within(dialog).findByRole("combobox");
  await user.selectOptions(select,"next/v2");
  expect(select).toHaveValue("next/v2");
  await act(async()=>window.dispatchEvent(new Event("offline")));
  reconnecting=true;
  await act(async()=>window.dispatchEvent(new Event("online")));
  await waitFor(()=>expect(waiting).toBe(true));
  await waitFor(()=>expect(select).toBeDisabled());
  expect(dialog).toBeVisible();
  hold.resolve();
  if(scenario==="retry-image"){
   const retry=await within(dialog).findByRole("button",{name:"重新读取当前配置"});
   expect(screen.getByRole("button",{name:"重新读取状态"})).toBeEnabled();
   expect(retry).toBeEnabled();reconnecting=false;
   await user.click(retry);
  }else await waitFor(()=>expect(select).toBeEnabled());
  await within(dialog).findByRole("combobox");
  expect(within(dialog).getByRole("combobox")).toHaveValue("next/v2");
  expect(requests.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
 }finally{hold.resolve();window.dispatchEvent(new Event("online"))}
});

it("shows a scoped purpose summary without exposing owned accounts to a model-only editor",async()=>{
 const requests=workspaceFixture("overview");
 expect(await screen.findByRole("link",{name:"选用平台模型"})).toHaveAttribute("href",expect.stringContaining("?view=purposes#business-models"));
 const link=await screen.findByRole("link",{name:"按业务选模型"});
 await waitFor(()=>expect(link).toHaveTextContent("1 项单独指定 · 1 项未配置"));
 expect(link).not.toHaveTextContent("待处理");
 expect(link).toHaveAttribute("href",expect.stringContaining("?view=purposes"));
 expect(screen.queryByRole("link",{name:"管理提供方"})).not.toBeInTheDocument();
 expect(requests.mock.calls.some(([url])=>url.endsWith("/managed-channels"))).toBe(false);
});

it.each(["current","outdated"])("opens default editors in place and matches current billing facts only for revision %s",async(id)=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 const user=userEvent.setup(),requests=workspaceFixture("purposes",id);
 const cards=within(await screen.findByRole("region",{name:"企业默认模型"}));
 const text=await waitFor(()=>{
  const trigger=cards.getByRole("button",{name:"修改企业默认文本模型"});
  expect(trigger).toBeEnabled();
  return trigger;
 });
 expect(text).toHaveTextContent(id==="current"?"企业向服务商付费，不扣硕米点数":"费用待确认");
 await user.click(text);
 const dialog=await screen.findByRole("dialog",{name:"切换企业文本模型"});
 const chooser=within(dialog);
 expect(chooser.getByRole("region",{name:"平台已开放"})).toHaveTextContent("当前没有可设为企业默认的平台型号");
 const search=chooser.getByRole("searchbox",{name:"搜索型号或渠道"});
 await user.type(search,"absent");
 expect(chooser.getByText("未找到匹配的型号或渠道。")).toBeVisible();
 expect(chooser.queryByText(/当前没有可设为企业默认/)).toBeNull();
 await user.clear(search);
 expect(chooser.getByRole("region",{name:"平台已开放"})).toHaveTextContent("核对文字能力和企业开放范围");
 await user.click(within(dialog).getByRole("button",{name:"取消"}));
 await waitFor(()=>expect(text).toHaveFocus());
 await user.click(cards.getByRole("button",{name:"修改商品图片模型"}));
 expect(await screen.findByRole("dialog",{name:"更换默认商品图片模型"})).toBeVisible();
 expect(requests.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it("blocks the old text quote when a different published revision arrives before the options",async()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 const user=userEvent.setup(),requests=workspaceFixture("purposes"),base=requests.getMockImplementation()!;
 const button=await waitFor(()=>{
  const trigger=screen.getByRole("button",{name:"修改企业默认文本模型"});
  expect(trigger).toBeEnabled();
  return trigger;
 });
 const client=clients.at(-1)!;
 const option={...models(true)[0],source:"enterprise",billingMode:"usage_only",quote:"old-quote"};
 requests.mockImplementation(async(url,init)=>{
  if(url.endsWith("/enterprise/text-choice"))return Response.json({organizationId:"org-a",view:{revision:"current",options:[option]}});
  if(url===enterpriseModelsURL)return Response.json({status:"READY",revision:revision("new"),modelPurposesEnabled:true,textChoiceEnabled:true,preview:{ready:true,models:models(true)}});
  return base(url,init);
 });
 await act(async()=>client.invalidateQueries({queryKey:["model-services",scope,"text-choice"]}));
 await waitFor(()=>expect(button).toBeEnabled());
 await user.click(button);
 const dialog=within(await screen.findByRole("dialog"));
 await user.click(await dialog.findByRole("radio"));
 const confirm=dialog.getByRole("button",{name:"确认切换"});
 expect(confirm).toBeEnabled();
 await act(async()=>client.invalidateQueries({queryKey:["model-services",scope,"current"]}));
 expect(await dialog.findByRole("alert")).toHaveTextContent("企业选择已更新");
 expect(confirm).toBeDisabled();
 expect(requests.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it("keeps authorized credential settings reachable when enterprise model reads fail", async () => {
 state.context.permissions=["workbench.agent.configure","workbench.ai.credentials.manage"];
 const fetch=vi.fn(async(url:string)=>url.endsWith("/connections")
  ? Response.json({organizationId:"org-a",canManage:false,connections:[]})
  : Response.json({code:"UNAVAILABLE"},{status:503}));
 vi.stubGlobal("fetch",fetch);
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingEntry scope={scope}/><ModelRoutePricingPage expectedUserId="maintainer"/></QueryClientProvider>);
 expect(screen.getByRole("link",{name:"企业模型与服务"})).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"服务账号和密钥"}));
 expect(await screen.findByText("当前企业暂无已登记渠道，请联系系统维护人员。")).toBeVisible();
 expect(screen.queryByRole("button",{name:"填写密钥"})).not.toBeInTheDocument();
});

it("lets the administrator check models when only version history fails", async () => {
 const fetch=fixture(true),original=fetch.getMockImplementation()!;
 fetch.mockImplementation((url,init)=>url.endsWith("/history")
  ? Promise.resolve(Response.json({code:"UNAVAILABLE"},{status:503}))
  : original(url,init));
 mount(true);
 expect(await screen.findByRole("button",{name:"检查并预览"})).toBeEnabled();
 await userEvent.click(screen.getByRole("button",{name:"检查并预览"}));
 expect(await screen.findByRole("heading",{name:"确认企业模型配置"})).toBeVisible();
});

it("directs missing planning readiness to business models without asking for a planning override",async()=>{
 state.context.aiWorkbenchPlanningReadiness="NEEDS_CONFIGURATION";
 fixture(true);
 mount(true);
 expect(await screen.findByText("请核对企业默认文本模型和对应业务的模型设置。")).toBeVisible();
 expect(screen.queryByText("Chat 任务规划需要先选模型")).toBeNull();
});

it("uses the published qualification per image model and the workbench projection for Chat", async () => {
 state.context.aiWorkbenchPlanningReadiness="UNAVAILABLE";
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const published=models(true).map(model=>model.category==="image-generation"?{...model,ready:false,reason:"OFFICIAL_PRICE_MISSING"}:model);
 fetch.mockImplementation((url,init)=>url===enterpriseModelsURL
  ? Promise.resolve(Response.json({status:"NEEDS_CONFIGURATION",revision:revision("current"),preview:{ready:false,models:published}}))
  : original(url,init));
 mount(true);
 const analysis=screen.getByRole("region",{name:"图片理解模型"});
 const generation=await screen.findByRole("region",{name:"商品图片模型"});
 expect(await within(analysis).findByText("模型配置符合条件")).toBeVisible();
 expect(within(generation).getByText("缺少适用参考价")).toBeVisible();
 const chat=within(screen.getByRole("region",{name:/企业默认文本模型/}));
 expect(screen.getByText("Chat 任务规划暂不可用")).toBeVisible();
 expect(chat.queryByText("Chat 任务规划暂不可用")).toBeNull();
 expect(chat.getByText("gpt-5.4-mini-2026-03-17 · OpenAI 官方")).toBeVisible();
 expect(fetch.mock.calls.some(([url])=>url.endsWith("/connections"))).toBe(false);
});

it.each([true,false])("distinguishes same-name candidates by publication and model qualification (%s)",async readyIsPublished=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const textOption=models().find(model=>model.category==="text")!;
 const unready={...textOption,reason:"CREDENTIAL_NOT_ADMITTED"};
 const ready={...textOption,reference:{id:"registered-text",version:"configured-v1"},ready:true,reason:undefined};
 const current=revision("current");
 current.payload.sharedModels={...selection,text:readyIsPublished?ready.reference:unready.reference};
 const other={...textOption,reference:{id:"another-text",version:"configured-v1"},channel:"other"};
 fetch.mockImplementation((url,init)=>{
  if(url.endsWith("/options"))return Promise.resolve(Response.json({organizationId:"org-a",channels:["openai-direct","other"],models:[...models().filter(model=>model.category!=="text"),unready,ready,other]}));
  if(url===enterpriseModelsURL)return Promise.resolve(Response.json({status:"NEEDS_CONFIGURATION",revision:current,preview:{ready:false,models:models().map(model=>model.category==="text"?(readyIsPublished?ready:unready):model)}}));
  return original(url,init);
 });
 mount();
 const modelsField=await screen.findByRole("combobox",{name:"文本模型"});
 const options=within(modelsField);
 const currentOption=options.getByRole("option",{name:readyIsPublished?/当前已发布 · 模型配置符合条件/:/当前已发布 · 渠道暂不可用/});
 const alternative=options.getByRole("option",{name:readyIsPublished?/渠道暂不可用/:/模型配置符合条件/});
 expect(options.getAllByRole("option")).toHaveLength(3);
 expect(modelsField).toHaveValue((currentOption as HTMLOptionElement).value);
 await userEvent.selectOptions(modelsField,alternative);
 expect(modelsField).toHaveValue((alternative as HTMLOptionElement).value);
 expect(currentOption).toHaveTextContent("当前已发布");
 expect(options.getByRole("option",{name:/ · other/})).toBeInTheDocument();
});

it("limits a model's unavailability to its own option",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const unready=models().map(model=>model.category==="multimodal"?{...model,reason:"VISION_CONSUMER_NOT_IMPLEMENTED"}:model);
 const registered=models(true).filter(model=>model.category!=="image-generation").map(model=>({
  ...model,reference:{id:`registered-${model.category}`,version:"configured-v1"},
 }));
 fetch.mockImplementation((url,init)=>url.endsWith("/options")
  ? Promise.resolve(Response.json({organizationId:"org-a",channels:["openai-direct"],models:[...unready,...registered]}))
  : original(url,init));
 mount();
 const text=within(await screen.findByRole("combobox",{name:"文本模型"}));
 const vision=within(screen.getByRole("combobox",{name:"图片理解模型"}));
 expect(text.getByRole("option",{name:/当前企业暂不能使用此选项/})).toHaveTextContent("请改选已获准的型号");
 expect(vision.getByRole("option",{name:/系统预设.*未生效/})).toBeDisabled();
 expect(text.getByRole("option",{name:/模型配置符合条件/})).toBeInTheDocument();
 expect(vision.getByRole("option",{name:/模型配置符合条件/})).toBeInTheDocument();
});

it("shows the image generation reason and returns focus to that status after inspection",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 fetch.mockImplementation((url,init)=>url===enterpriseModelsURL
  ? Promise.resolve(Response.json({status:"NEEDS_CONFIGURATION",revision:revision("current"),preview:{ready:false,models:models()}}))
  : original(url,init));
 mount(true);
 const user=userEvent.setup();
 const generation=within(await screen.findByRole("region",{name:"商品图片模型"}));
 expect(await generation.findByText("还不能生成图片，请先设置图片服务")).toBeVisible();
 const view=await generation.findByRole("button",{name:"查看模型"});
 const field=await screen.findByRole("combobox",{name:"商品图片模型"});
 await user.click(view);
 expect(field).toHaveFocus();
 await user.click(screen.getByRole("button",{name:"返回模型配置"}));
 expect(generation.getByRole("heading",{name:"商品图片模型"})).toHaveFocus();
 const refresh=screen.getByRole("button",{name:"重新读取状态"});
 await user.click(refresh);
 await waitFor(()=>expect(refresh).toBeEnabled());
 expect(field).not.toHaveFocus();
});

it("does not use ready candidates when the current selection cannot be read",async()=>{
 const fetch=fixture(true),original=fetch.getMockImplementation()!;
 fetch.mockImplementation((url,init)=>url===enterpriseModelsURL
  ? Promise.resolve(Response.json({code:"NEEDS_CONFIGURATION"},{status:409}))
  : original(url,init));
 mount(true);
 const analysis=screen.getByRole("region",{name:"图片理解模型"});
 expect(await within(analysis).findByText("模型配置暂时无法确认")).toBeVisible();
 expect(within(analysis).queryByText("模型配置符合条件")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"检查并预览"})).not.toBeInTheDocument();
});

it.each([true,false])("locates a connection only for a unique exact model match (%s)",async unique=>{
 state.context.permissions=["workbench.agent.configure","workbench.ai.credentials.manage"];
 const fetch=fixture(true),original=fetch.getMockImplementation()!;
 const published=models(true).map(model=>model.category==="multimodal"?{...model,ready:false,reason:"CREDENTIAL_NOT_ADMITTED"}:model);
 const exactModel={...selection.multimodal,model:"vision",category:"multimodal"};
 const connection=(connectionId:string,provider:string,model:typeof exactModel)=>({
  organizationId:"org-a",connectionId,provider,channel:"openai-direct",region:"global",account:"",revision:"0",enabled:false,keyPresent:false,models:[model],
 });
 fetch.mockImplementation((url,init)=>{
  if(url===enterpriseModelsURL) return Promise.resolve(Response.json({status:"NEEDS_CONFIGURATION",revision:revision("current"),preview:{ready:false,models:published}}));
  if(url.endsWith("/connections")) return Promise.resolve(Response.json({organizationId:"org-a",canManage:true,connections:[
   connection("first","correct",exactModel), connection("second","other",unique?{...exactModel,category:"text"}:exactModel),
  ]}));
  return original(url,init);
 });
 mount(true);
 const analysis=screen.getByRole("region",{name:"图片理解模型"});
 await userEvent.click(await within(analysis).findByRole("button",{name:"查看渠道配置"}));
 const heading=await screen.findByRole("heading",{name:unique?"correct · openai-direct":"服务密钥"});
 await waitFor(()=>expect(heading).toHaveFocus());
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([url])=>url.includes("/connections")).map(([url])=>url)).toEqual(["/api/model-route-pricing/connections"]);
});

it.each([true,false])("preserves the receipt and checks current configuration immediately after publish (%s)", async refreshed=>{
 let saved=false;
 const fetch=fixture(true,async init=>{
  saved=true;
  return Response.json({receipt:revision("saved",new Headers(init.headers).get("Idempotency-Key")!)});
 });
 const original=fetch.getMockImplementation()!;
 fetch.mockImplementation((url,init)=>saved&&url===enterpriseModelsURL
  ? Promise.resolve(refreshed?Response.json({status:"READY",revision:revision("saved"),preview:{ready:true,models:models(true)}}):Response.json({code:"UNAVAILABLE"},{status:503}))
  : original(url,init));
 mount(true);
 await userEvent.click(await screen.findByRole("button",{name:"检查并预览"}));
 await userEvent.click(await screen.findByRole("button",{name:"确认发布三类模型"}));
 expect(await screen.findByRole("heading",{name:"发布回执"})).toBeVisible();
 expect(await screen.findByText(refreshed?"当前版本：saved · 已发布":"本次已保存，当前状态暂时无法确认。")).toBeVisible();
 expect(state.context.retry).toHaveBeenCalledTimes(1);
 expect(fetch.mock.calls.filter(([url])=>url===enterpriseModelsURL)).toHaveLength(2);
});

it("keeps a save receipt and hides stale configuration when the workbench refresh fails",async()=>{
 state.context.retry.mockImplementation(async()=>{state.context.error={status:503};return null});
 const fetch=fixture(true,async init=>Response.json({receipt:revision("saved",new Headers(init.headers).get("Idempotency-Key")!)}));
 mount(true);
 await userEvent.click(await screen.findByRole("button",{name:"检查并预览"}));
 await userEvent.click(await screen.findByRole("button",{name:"确认发布三类模型"}));
 expect(await screen.findByText("本次已保存，当前状态暂时无法确认。")).toBeVisible();
 expect(screen.getByRole("heading",{name:"发布回执"})).toBeVisible();
 expect(screen.getByText("暂时无法确认 Chat 任务规划能否使用")).toBeVisible();
 expect(screen.queryByLabelText("文本模型")).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/publish"))).toHaveLength(1);
});

it("reads again after a publish receipt arrives during an earlier manual refresh",async()=>{
 let saved=false;
 let finishPublish:(response:Response)=>void=()=>{};
 let finishFirstRead:(context:object)=>void=()=>{};
 const firstRead=new Promise<object>(resolve=>{finishFirstRead=resolve});
 state.context.retry.mockImplementationOnce(()=>firstRead).mockImplementationOnce(async()=>{
  state.context.aiWorkbenchPlanningReadiness="AVAILABLE";
  return {};
 });
 const fetch=fixture(true,init=>new Promise<Response>(resolve=>{
  finishPublish=response=>{
   saved=true;
   resolve(response);
  };
  expect(new Headers(init.headers).get("Idempotency-Key")).toBeTruthy();
 }));
 const original=fetch.getMockImplementation()!;
 fetch.mockImplementation((url,init)=>saved&&url===enterpriseModelsURL
  ? Promise.resolve(Response.json({status:"READY",revision:revision("saved"),preview:{ready:true,models:models(true)}}))
  : original(url,init));
 mount(true);
 const user=userEvent.setup();
 await user.click(await screen.findByRole("button",{name:"检查并预览"}));
 await user.click(await screen.findByRole("button",{name:"确认发布三类模型"}));
 const write=fetch.mock.calls.find(([url])=>url.endsWith("/publish"));
 expect(write).toBeDefined();
 await user.click(screen.getByRole("button",{name:"重新读取状态"}));
 await waitFor(()=>expect(fetch.mock.calls.filter(([url])=>url===enterpriseModelsURL)).toHaveLength(2));
 await act(async()=>finishPublish(Response.json({receipt:revision("saved",new Headers(write?.[1]?.headers).get("Idempotency-Key")!)})));
 expect(await screen.findByRole("heading",{name:"发布回执"})).toBeVisible();
 await act(async()=>finishFirstRead({}));
 expect(await screen.findByText("Chat 任务规划可用")).toBeVisible();
 expect(screen.getByText("当前版本：saved · 已发布")).toBeVisible();
 expect(state.context.retry).toHaveBeenCalledTimes(2);
});

it("keeps the model choice across settings areas and clears the old business return on enterprise switch",async()=>{
 state.context.permissions=["workbench.agent.configure","workbench.ai.credentials.manage"];
 const fetch=fixture(true),original=fetch.getMockImplementation()!;
 fetch.mockImplementation((url,init)=>{
  if(url.endsWith("/connections")) return Promise.resolve(Response.json({organizationId:"org-a",canManage:true,connections:[]}));
  if(url.endsWith("/options")) return Promise.resolve(Response.json({organizationId:state.context.effectiveOrganization.id,channels:["openai-direct","other"],models:models(true)}));
  return original(url,init);
 });
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 const navigation={category:"text" as const,organizationId:"org-a",returnTo:"/workbench/ai/chat/new"};
 const page=<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" navigation={navigation}/></QueryClientProvider>;
 const view=render(page);
 const user=userEvent.setup();
 expect(screen.getByRole("link",{name:"返回原业务页面"})).toHaveAttribute("href",navigation.returnTo);
 await waitFor(()=>expect(screen.getByRole("combobox",{name:"文本模型"})).toHaveFocus());
 await user.click(screen.getByRole("button",{name:"返回模型配置"}));
 expect(screen.getByRole("heading",{name:/企业默认文本模型/})).toHaveFocus();
 await user.selectOptions(await screen.findByLabelText("默认渠道"),"other");
 await user.click(screen.getByRole("button",{name:"服务账号和密钥"}));
 await screen.findByText(/暂无已登记渠道/);
 await user.click(screen.getByRole("button",{name:"企业模型"}));
 expect(await screen.findByLabelText("默认渠道")).toHaveValue("other");
 state.context.effectiveOrganization={id:"org-b",name:"企业乙"};
 view.rerender(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" navigation={navigation}/></QueryClientProvider>);
 expect(screen.queryByRole("link",{name:"返回原业务页面"})).not.toBeInTheDocument();
 expect(await screen.findByLabelText("默认渠道")).toHaveValue("openai-direct");
});

it("opens the existing model settings entry for a credential-only manager without model configuration access",async()=>{
 state.context.permissions=["workbench.ai.credentials.manage"];
 const fetch=vi.fn(async()=>Response.json({organizationId:"org-a",canManage:true,connections:[]}));
 vi.stubGlobal("fetch",fetch);
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingEntry scope={scope}/></QueryClientProvider>);
 expect(await screen.findByRole("link",{name:"企业模型与服务"})).toBeVisible();
 expect(fetch.mock.calls).toHaveLength(0);
});

it("opens only credential management for its independent grant and drops the secret dialog on revocation",async()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 state.context.permissions=["workbench.ai.credentials.manage"];
 const fetch=vi.fn(async(url:string)=>{if(!url.endsWith("/connections"))throw new Error("unexpected model or price request");return Response.json({organizationId:"org-a",canManage:true,connections:[{organizationId:"org-a",connectionId:"shared",provider:"openai",channel:"openai-direct",region:"global",account:"",revision:"0",enabled:false,keyPresent:false,models:[]}]})});vi.stubGlobal("fetch",fetch);
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 const view=render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer"/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"填写密钥"}));await user.type(screen.getByLabelText("新的服务密钥"),"synthetic-not-sent");
 expect(fetch.mock.calls.every(([url])=>String(url).endsWith("/connections"))).toBe(true);
 state.context.permissions=[];view.rerender(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer"/></QueryClientProvider>);
 expect(screen.queryByLabelText("新的服务密钥")).not.toBeInTheDocument();expect(JSON.stringify({...sessionStorage})).not.toContain("synthetic-not-sent");
 expect(screen.getByText("无模型配置权限或当前企业不可用")).toBeVisible();
});
function mount(page=false,surface:"enterprise"|"platform"="enterprise",platformSection?:"prices"|"overview"){const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);return render(<QueryClientProvider client={client}>{page?<ModelRoutePricingPage expectedUserId="maintainer" surface={surface} platformSection={platformSection}/>:<EnterpriseModelEditor scope={scope}/>}</QueryClientProvider>)}
it.each([true,false])("does not load standalone approval targets on the platform overview (can publish: %s)",async canPublish=>{
 state.context.permissions=["listingkit.platform_admin",...(canPublish?["listingkit.admin.write"]:[])];
 const fetch=fixture();
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer"
  surface="platform" workspaceNavigation platformSection="overview"/></QueryClientProvider>);
 expect(await screen.findByRole("heading",{name:"模型管理"})).toBeVisible();
 expect(screen.getByRole("link",{name:"提供方模型"})).toHaveAttribute("href",expect.stringContaining("section=providers"));
 expect(screen.queryByRole("region",{name:"业务用途授权"})).toBeNull();
 expect(screen.queryByRole("link",{name:/店铺识别.*英文标题授权/})).toBeNull();
 expect(fetch.mock.calls.some(([url])=>/platform-(store-route-choice|acquisition-title)/.test(url))).toBe(false);
});

// Exercise each unchanged approval contract and receipt independently.
function mountApproval(kind:"store"|"title"){
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 const Approval=kind==="store"?PlatformStoreRouteChoiceApproval:PlatformAcquisitionTitleApproval;
 return render(<QueryClientProvider client={client}><Approval scope={scope} member={state.context.effectiveMemberId}
  organizationName={state.context.effectiveOrganization.name} canPublish={state.context.permissions.includes("listingkit.admin.write")} disabled={false}/></QueryClientProvider>);
}

function fixture(ready=false,publish?:(init:RequestInit)=>Promise<Response>){
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  if(url.startsWith("/api/model-route-pricing/search/"))return Response.json({code:"UNAVAILABLE"},{status:503});
  if(url.endsWith("/options"))return Response.json({organizationId:"org-a",channels:["openai-direct"],models:models(ready)});
  if(url.endsWith("/history"))return Response.json({revisions:[],nextCursor:""});
  if(url.endsWith("/validate")){
   const input=JSON.parse(String(init.body));
   return Response.json({...input,preview:{ready,models:models(ready)}});
  }
  if(url.endsWith("/publish"))return publish?publish(init):Response.json({code:"NEEDS_CONFIGURATION"},{status:409});
  return Response.json({status:"UNCONFIGURED",revision:null,preview:null});
 });
 vi.stubGlobal("fetch",fetch);
 return fetch;
}
afterEach(()=>{Reflect.deleteProperty(state.context,"aiWorkbenchCommerceRouteState");cleanup();for(const client of clients)client.clear();clients.length=0;sessionStorage.clear();vi.unstubAllGlobals();state.context.permissions=["workbench.agent.configure"];state.context.effectiveOrganization={id:"org-a",name:"企业甲"};state.context.aiWorkbenchAvailable=true;state.context.aiWorkbenchPlanningReadiness="NEEDS_CONFIGURATION";state.context.error=null;state.context.retry.mockReset();state.context.retry.mockResolvedValue({})});
it("keeps platform prices out of the enterprise page even for a dual-role account", async () => {
 state.context.permissions = ["workbench.agent.configure", "listingkit.platform_admin", "listingkit.admin.write"];
 const fetch=fixture();
 const enterprise=mount(true);
 expect(await screen.findByLabelText("文本模型")).toBeVisible();
 expect(screen.queryByRole("button",{name:"参考价格与汇率"})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"生图与图片编辑"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.every(([url])=>!url.includes("/platform"))).toBe(true);
 enterprise.unmount();
 fetch.mockClear();
 mount(true,"platform");
 expect(await screen.findByRole("heading",{name:"平台设置"})).toBeVisible();
 expect(screen.queryByLabelText("文本模型")).not.toBeInTheDocument();
 expect(screen.getByRole("button",{name:"文本模型",pressed:true})).toBeVisible();
 expect(screen.queryByRole("region",{name:"模型参考价"})).not.toBeInTheDocument();
 await userEvent.click(screen.getByRole("button",{name:"参考价格与汇率"}));
 expect(screen.getByRole("region", { name: "当前参考汇率" })).toBeVisible();
 await userEvent.click(screen.getByText("管理汇率",{exact:true}));
 expect(screen.getByRole("region", { name: "美元汇率自动更新" })).toBeVisible();
 expect(screen.getByRole("region", { name: "模型参考价" })).toBeVisible();
 expect(screen.getByRole("region", { name: "人民币汇率" })).toBeVisible();
 expect(fetch.mock.calls.every(([url])=>!url.includes("/enterprise")&&!url.includes("/connections"))).toBe(true);
});
it("publishes and links a text price, then keeps the enterprise selection through rejection and recovers a lost response", async () => {
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 state.context.permissions=["listingkit.platform_admin","listingkit.admin.write"];
 const connectionId="uc-00000000-0000-4000-8000-000000000001";
 const owner="platform-model-channel-owner";
 const interval={verifiedAt:"2026-11-01T00:00:00Z",effectiveFrom:"2026-11-01T00:00:00Z",effectiveUntil:"2027-01-01T00:00:00Z"};
 const snapshot={
  schemaVersion:1,unitVersion:"ai-micropoint-v1",
  prices:[{...interval,id:"other-text",version:"price-1",channel:"openai-direct",model:"another-model",provider:"openai",
   usageVersion:"openai-text-v1",serviceType:"standard-sync",currency:"USD",region:"global",sourceUrl:"https://openai.com/",
   rates:{inputText:1,outputText:2,cachedInputText:0,cachedInputImage:0,inputImage:0,outputImage:0}}],
  fx:[{...interval,version:"fx-1",currency:"USD",cnyMicrosPerCurrencyUnit:7000000,rateDate:"2026-11-01",
   sourceUrl:"https://www.chinamoney.com.cn/"}],
 };
 let priceRevision={...revision("prices-1"),scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},
  payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:snapshot}};
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const entered=vi.fn();
 const submitted=vi.fn();
 let channelRevision="NONE", textModel={model:"qwen4-max",priceId:"",organizations:[] as string[],version:"model-1",publicationVersion:"model-1"};
 const publication=()=>({connectionId,priceId:"",organizations:[],textModels:channelRevision==="NONE"?[]:[textModel]});
 let openingKey="";
 fetch.mockImplementation(async(url,init)=>{
  if(url.endsWith("/platform-channels"))return Response.json({organizationId:"org-a",canWrite:true,organizations:[],
   bailianResponsesRegistration:true,bailianResponsesOrganizations:["eligible","review-required"],
   channels:[{revision:channelRevision,verifiedTextModels:["qwen4-max"],connection:{organizationId:owner,connectionId,
    provider:"qwen",channel:"bailian-responses",region:"cn-beijing",account:"平台",revision:"1",enabled:true,keyPresent:true,models:[],
    registration:{organizationId:owner,connectionId,template:"bailian-responses-v1",name:"百炼试用",revision:"1"}},
    ...(channelRevision==="NONE"?{}:{publication:publication()})}]});
  if(url.endsWith(`/platform-channels/${connectionId}/publish`)){
   const input=JSON.parse(String(init?.body));
   submitted(input);
   if(input.textModel.organizations.includes("review-required"))return Response.json({code:"NEEDS_CONFIGURATION"},{status:409});
   const requestKey=new Headers(init?.headers).get("Idempotency-Key")!;
   channelRevision=input.textModel.organizations.length?"model-3":input.textModel.priceId?"model-2":"model-1";
   textModel={...textModel,...input.textModel,publicationVersion:channelRevision};
   if(textModel.organizations.length){openingKey=requestKey;return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});}
   return Response.json({organizationId:"org-a",actorId:"maintainer",requestKey,revision:channelRevision,result:publication()});
  }
  if(openingKey&&url.endsWith(`/platform-channels/${connectionId}/receipts/${openingKey}`)){
   return Response.json({organizationId:"org-a",actorId:"maintainer",requestKey:openingKey,revision:channelRevision,result:publication()});
  }
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",revision:priceRevision,preview:null});
  if(url.endsWith("/platform-prices/validate")||url.endsWith("/platform-prices/publish")){
   const input=JSON.parse(String(init?.body));
   const next={...snapshot,prices:input.prices.map((price:object)=>({...price,version:"price-2"})),
    fx:input.fx.map((fx:object)=>({...fx,version:"fx-1"}))};
   if(url.endsWith("/validate"))return Response.json({expectedRevision:input.expectedRevision,snapshot:next});
   entered(input);
   priceRevision={...priceRevision,id:"prices-2",payload:{...priceRevision.payload,platformPrices:next}};
   return Response.json({receipt:priceRevision});
  }
  return original(url,init);
 });
 mount(true,"platform");
 const user=userEvent.setup();
 await user.click(await screen.findByRole("button",{name:"添加型号"}));
 await user.click(screen.getByRole("button",{name:"百炼试用"}));
 const addModel=screen.getByRole("dialog",{name:"添加文本型号"});
 expect(within(addModel).queryByRole("textbox")).toBeNull();
 expect(within(addModel).getByText("型号 qwen4-max")).toBeVisible();
 await user.click(within(addModel).getByRole("button",{name:"添加型号"}));
 expect(submitted).toHaveBeenNthCalledWith(1,expect.objectContaining({expectedRevision:"NONE",
  textModel:{model:"qwen4-max",priceId:"",organizations:[]}}));
 await user.click(await screen.findByRole("button",{name:"补参考价"}));
 expect(screen.queryByText("价目标识")).not.toBeInTheDocument();
 expect(screen.queryByRole("region",{name:"人民币汇率"})).not.toBeInTheDocument();
 for(const [label,value] of [
  ["文字输入 / 百万计费单位","2"],["文字输出 / 百万计费单位","8"],
  ["参考价格来源","https://help.aliyun.com/"],
 ]) {
  const field=screen.getByLabelText(label,{exact:true});
  await user.clear(field);
  await user.type(field,value);
 }
 for(const [label,value] of [["核验时间","2026-11-01T00:00"],["生效时间","2026-11-01T00:00"],["失效时间","2099-01-01T00:00"]]){
  fireEvent.change(screen.getByLabelText(label,{exact:true}),{target:{value}});
 }
 await user.click(screen.getByRole("button",{name:"核对参考价"}));
 expect(await screen.findByRole("region",{name:"参考价发布确认"})).toHaveTextContent("qwen4-max · 百炼试用");
 await user.click(await screen.findByRole("button",{name:"确认发布参考价"}));
 expect(entered).toHaveBeenCalledWith({expectedRevision:"prices-1",
  prices:[withoutPublicationVersion(snapshot.prices[0]),expect.objectContaining({platformConnectionId:connectionId,model:"qwen4-max",provider:"qwen",
   currency:"CNY",region:"cn-beijing",usageVersion:"reference-text-totals-v1",rates:expect.objectContaining({inputText:2000000,outputText:8000000})})],
  fx:snapshot.fx.map(withoutPublicationVersion)});
 expect(await screen.findByRole("button",{name:"关联参考价"})).toBeVisible();
 expect(screen.getByRole("heading",{name:"qwen4-max"})).toBeVisible();
 await user.click(screen.getByRole("button",{name:"返回型号列表"}));
 await user.click(screen.getByRole("button",{name:"qwen4-max · 百炼试用"}));
 await user.click(screen.getByRole("button",{name:"关联参考价"}));
 expect(screen.getByRole("dialog")).toHaveTextContent("qwen4-max · 百炼试用");
 await user.click(screen.getByRole("button",{name:"确认关联参考价"}));
 const priceId=entered.mock.calls[0][0].prices[1].id;
 expect(submitted).toHaveBeenNthCalledWith(2,expect.objectContaining({expectedRevision:"model-1",expectedMemberId:"member-a",
  textModel:{model:"qwen4-max",priceId,organizations:[]}}));
 const open=await screen.findByRole("button",{name:"选择开放企业"});
 await waitFor(()=>expect(open).toBeEnabled());
 await user.click(open);
 expect(screen.getByRole("dialog")).toHaveTextContent("qwen4-max · 百炼试用");
 const good=screen.getByRole("checkbox",{name:"企业编号 eligible"}),bad=screen.getByRole("checkbox",{name:"企业编号 review-required"});
 await user.click(good);
 const filter=screen.getByRole("searchbox",{name:"搜索企业"});
 await user.type(filter,"review");
 expect(screen.queryByRole("checkbox",{name:"企业编号 eligible"})).toBeNull();
 await user.click(bad);
 expect(screen.getByText("新增 2 家 · 收回 0 家")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"保存开放范围"}));
 expect(await screen.findByText(/尚未满足所选企业的使用条件/)).toBeVisible();
 await user.clear(filter);
 expect(screen.getByRole("checkbox",{name:"企业编号 eligible"})).toBeChecked();expect(bad).toBeChecked();
 await user.click(bad);
 await user.click(screen.getByRole("button",{name:"保存开放范围"}));
 await user.click(await screen.findByRole("button",{name:"查询本次结果"}));
 expect(await screen.findByText("已向 1 家企业开放")).toBeVisible();
 expect(submitted).toHaveBeenCalledTimes(4);
 await user.click(screen.getByRole("button",{name:"调整开放企业"}));
 expect(within(screen.getByRole("dialog")).queryByText("已保存。")).toBeNull();
 const addition=screen.getByRole("checkbox",{name:"企业编号 review-required"});
 await user.click(addition);
 const client=clients.at(-1)!,key=["model-services",scope,"platform-channels"];
 const snapshotBefore=client.getQueryData<{channels:object[]}>(key)!;
 act(()=>{client.setQueryData(key,{...snapshotBefore,channels:[{...snapshotBefore.channels[0],verifiedTextModels:[]}]});});
 const save=screen.getByRole("button",{name:"保存开放范围"});
 await waitFor(()=>expect(save).toBeDisabled());
 expect(addition).toBeEnabled();
 await user.click(addition);
 await user.click(screen.getByRole("checkbox",{name:"企业编号 eligible"}));
 expect(save).toBeEnabled();
 await user.click(save);
 await waitFor(()=>expect(submitted).toHaveBeenNthCalledWith(5,expect.objectContaining({textModel:{model:"qwen4-max",priceId,organizations:[]}})));
},12000);
it("navigates between independent platform model areas only with platform access", async () => {
 state.context.permissions=["workbench.agent.configure","listingkit.platform_admin","listingkit.admin.write"];
 const fetch=fixture();
 const original=fetch.getMockImplementation()!;
 fetch.mockImplementation(async(url,init)=>{
  if(url.endsWith("/platform-channels"))return Response.json({organizationId:"org-a",canWrite:true,channels:[],organizations:[]});
  if(url.endsWith("/platform-product-image-default"))return Response.json({organizationId:"org-a",revision:"NONE",result:{enabled:false}});
  if(url.endsWith("/platform-product-image-planning-default"))return Response.json({organizationId:"org-a",revision:"NONE",result:{enabled:false}});
  return original(url,init);
 });
 const user=userEvent.setup();
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 const page=(section:"images"|"multimodal"|"overview"="images",workspaceNavigation=false)=><QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" surface="platform" platformSection={section} workspaceNavigation={workspaceNavigation}/></QueryClientProvider>;
 const base="/workbench/account/organization/platform-models";
 const view=render(page("images",true));
 expect(await screen.findByRole("heading",{level:1,name:"生图与图片编辑"})).toBeVisible();
 expect(await screen.findByRole("link",{name:"前往提供方管理账号"})).toHaveAttribute("href",base+"?section=providers&serviceType=generation");
 expect(screen.getByRole("link",{name:"返回平台模型与服务"})).toHaveAttribute("href",base+"?serviceType=generation");
 expect(screen.queryByLabelText("服务密钥")).not.toBeInTheDocument();
 expect(screen.queryByRole("region",{name:"模型参考价"})).not.toBeInTheDocument();
 expect(screen.queryByLabelText("图片模型用途")).not.toBeInTheDocument();
 expect(fetch.mock.calls.some(([url])=>url.endsWith("/platform-product-image-planning-default"))).toBe(false);
 view.rerender(page("multimodal",true));
 expect(await screen.findByRole("heading",{name:"多模态理解"})).toBeVisible();
 expect(await screen.findByRole("link",{name:"前往提供方管理账号"})).toHaveAttribute("href",base+"?section=providers&serviceType=vision");
 expect(screen.getByRole("link",{name:"返回平台模型与服务"})).toHaveAttribute("href",base+"?serviceType=vision");
 expect(await screen.findByRole("button",{name:"设置多图判断模型"})).toBeDisabled();
 expect(screen.queryByRole("button",{name:"设置生图模型"})).not.toBeInTheDocument();
 view.rerender(page("overview"));
 expect(await screen.findByRole("heading",{name:"型号列表"})).toBeVisible();
 expect(screen.queryByRole("button",{name:"设置多图判断模型"})).not.toBeInTheDocument();
 view.rerender(page("images"));
 await user.click(await screen.findByRole("button",{name:"维护生图参考价"}));
 expect(await screen.findByRole("region",{name:"模型参考价"})).toBeVisible();
 expect(screen.queryByRole("button",{name:"填写 OpenAI 服务密钥"})).not.toBeInTheDocument();

 state.context.permissions=["workbench.agent.configure"];
 view.rerender(page());
 expect(await screen.findByText("无平台模型配置权限或当前企业不可用")).toBeVisible();
 expect(screen.queryByLabelText("文本模型")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"生图与图片编辑"})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"多模态理解"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.some(([,request])=>request?.method==="POST")).toBe(false);
});
it("moves keyboard focus to the preview after checking the model selection", async () => {
 fixture();
 mount();
 await userEvent.click(await screen.findByRole("button", { name: "检查并预览" }));
 expect(await screen.findByRole("heading", { name: "确认企业模型配置" })).toHaveFocus();
});
it("uses enterprise configure permission and removes all editable retail point prices",async()=>{fixture();mount(true);expect(await screen.findByLabelText("文本模型")).toBeVisible();expect(screen.getByRole("combobox",{name:"商品图片模型"})).toBeVisible();expect(screen.getByRole("combobox",{name:"图片理解模型"})).toBeVisible();expect(screen.queryByText("每张图片 AI 点数")).not.toBeInTheDocument();expect(screen.queryByText("输入 AI 点数")).not.toBeInTheDocument();expect(screen.queryByRole("button",{name:"参考价格与汇率"})).not.toBeInTheDocument()});
it("saves complete model choices without presenting an unready category as executable",async()=>{const user=userEvent.setup(),fetch=fixture();mount();await user.click(await screen.findByRole("button",{name:"检查并预览"}));const publish=await screen.findByRole("button",{name:"确认发布三类模型"});expect(publish).toBeEnabled();expect(screen.getAllByText(/图片生成服务尚未配置/).length).toBeGreaterThan(0);expect(fetch.mock.calls.some(([url])=>url.endsWith("/publish"))).toBe(false);await user.click(publish);expect(fetch.mock.calls.filter(([url])=>url.endsWith("/publish"))).toHaveLength(1)});
it("publishes all categories in one original-key command after a ready preview",async()=>{const user=userEvent.setup(),fetch=fixture(true,async init=>Response.json({receipt:{id:"r1",scope:{organizationId:"org-a",capability:"ai.models.enterprise"},parent:"NONE",schemaVersion:1,payload:{bindingId:"",credentialVersion:"",rates:{},sharedModels:selection},digest:"digest",actorId:"maintainer",publishedAt:"2026-11-03T00:00:00Z",key:new Headers(init.headers).get("Idempotency-Key")}}));mount();await user.click(await screen.findByRole("button",{name:"检查并预览"}));await user.click(await screen.findByRole("button",{name:"确认发布三类模型"}));await screen.findByRole("heading",{name:"发布回执"});const calls=fetch.mock.calls.filter(([url])=>url.endsWith("/publish"));expect(calls).toHaveLength(1);expect(JSON.parse(String(calls[0][1]?.body))).toEqual({expectedRevision:"NONE",selection});expect(new Headers(calls[0][1]?.headers).get("Idempotency-Key")).toBeTruthy()});
it("preserves the original key after an uncertain publish and a missing receipt",async()=>{const user=userEvent.setup(),fetch=fixture(true,async()=>{throw new Error("ack lost")});mount();await user.click(await screen.findByRole("button",{name:"检查并预览"}));await user.click(await screen.findByRole("button",{name:"确认发布三类模型"}));await screen.findByRole("heading",{name:"发布结果待核实"});await user.click(screen.getByRole("button",{name:"查询本次发布结果"}));await screen.findByRole("heading",{name:"发布结果待核实"});expect(screen.getByRole("button",{name:"确认发布三类模型"})).toBeDisabled();expect(fetch.mock.calls.filter(([url])=>url.endsWith("/publish"))).toHaveLength(1)});
it("does not clear an uncertain original command for a receipt with different model choices",async()=>{const user=userEvent.setup(),fetch=fixture(true,async()=>{throw new Error("ack lost")}),original=fetch.getMockImplementation()!;fetch.mockImplementation(async(url,init={})=>url.includes("/receipts/")?Response.json({receipt:{id:"r1",scope:{organizationId:"org-a",capability:"ai.models.enterprise"},parent:"NONE",schemaVersion:1,payload:{bindingId:"",credentialVersion:"",rates:{},sharedModels:{...selection,image:{id:"different",version:"v1"}}},digest:"digest",actorId:"maintainer",publishedAt:"2026-11-03T00:00:00Z",key:url.split("/").at(-1)}}):original(url,init));mount();await user.click(await screen.findByRole("button",{name:"检查并预览"}));await user.click(await screen.findByRole("button",{name:"确认发布三类模型"}));await screen.findByRole("heading",{name:"发布结果待核实"});await user.click(screen.getByRole("button",{name:"查询本次发布结果"}));await screen.findByText("发布结果待核实，请使用原请求键查询回执。");expect(screen.queryByRole("heading",{name:"发布回执"})).not.toBeInTheDocument();expect(screen.getByRole("heading",{name:"发布结果待核实"})).toBeVisible();expect(fetch.mock.calls.filter(([url])=>url.endsWith("/publish"))).toHaveLength(1)});
it("permits a new initial command after a definite initial rejection",async()=>{const user=userEvent.setup(),fetch=fixture(true,async()=>Response.json({code:"PERMISSION_DENIED"},{status:403}));mount();await user.click(await screen.findByRole("button",{name:"检查并预览"}));const publish=await screen.findByRole("button",{name:"确认发布三类模型"});await user.click(publish);await screen.findByRole("alert");expect(screen.queryByRole("heading",{name:"发布结果待核实"})).not.toBeInTheDocument();expect(publish).toBeEnabled();await user.click(publish);const attempts=fetch.mock.calls.filter(([url])=>url.endsWith("/publish"));expect(attempts).toHaveLength(2);expect(new Headers(attempts[0][1]?.headers).get("Idempotency-Key")).not.toBe(new Headers(attempts[1][1]?.headers).get("Idempotency-Key"))});
it("keeps the original uncertain command when its receipt lookup is later denied",async()=>{const user=userEvent.setup(),fetch=fixture(true,async()=>{throw new Error("ack lost")}),original=fetch.getMockImplementation()!;fetch.mockImplementation(async(url,init={})=>url.includes("/receipts/")?Response.json({code:"PERMISSION_DENIED"},{status:403}):original(url,init));mount();await user.click(await screen.findByRole("button",{name:"检查并预览"}));await user.click(await screen.findByRole("button",{name:"确认发布三类模型"}));await screen.findByRole("heading",{name:"发布结果待核实"});await user.click(screen.getByRole("button",{name:"查询本次发布结果"}));await screen.findByRole("alert");expect(screen.getByRole("heading",{name:"发布结果待核实"})).toBeVisible();expect(screen.getByRole("button",{name:"确认发布三类模型"})).toBeDisabled();expect(fetch.mock.calls.filter(([url])=>url.endsWith("/publish"))).toHaveLength(1)});
it("blocks the page on organization switch or missing configure permission",()=>{state.context.permissions=[];fixture();mount(true);expect(screen.getByText("无模型配置权限或当前企业不可用")).toBeVisible();expect(screen.queryByRole("button",{name:"检查并预览"})).not.toBeInTheDocument()});
it("opens platform search for a maintainer whose enterprise is outside the Chat allowlist",async()=>{
 state.context.permissions=["workbench.agent.configure","listingkit.platform_admin","listingkit.admin.write"];
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const owner={organizationId:"org-a",actorId:"maintainer",memberId:state.context.effectiveMemberId,requestKey:""};
 fetch.mockImplementation(async(url,init)=>{
  if(url==="/api/model-route-pricing/search/platform"){
   return Response.json({...owner,canWrite:true,organizations:["org-b"],result:{
    revision:0,name:"",country:"",language:"",maxUsdMicros:0,totalLimit:0,tenantLimit:0,organizations:null,published:false,
   }});
  }
  if(url==="/api/model-route-pricing/search/enterprise"){
   return Response.json({code:"UNAVAILABLE"},{status:503});
  }
  return original(url,init);
 });
 mount(true,"platform");
 await userEvent.click(await screen.findByRole("button",{name:"搜索服务"}));
 expect(await screen.findByRole("heading",{name:"配置平台开放"})).toBeVisible();
 expect(fetch.mock.calls.every(([url])=>!url.endsWith("/search/enterprise"))).toBe(true);
});
it("recovers an original search command only on the page for that scope",async()=>{
 const key="ba3c2838-63fa-4d2b-a454-e4079a3dfb7f";
 sessionStorage.setItem('resource.pending:'+JSON.stringify(["maintainer","org-a","search-settings","member"]),JSON.stringify({key,action:"platform-key"}));
 const fetch=fixture();
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 const alternate="/workbench/account/organization/platform-models?section=providers&providerStep=brave-search";
 const enterprise=render(<QueryClientProvider client={client}><SearchServiceSettings scope={scope} member="member" configure owned={false} platform={false} canWrite={false} otherSearchHref={alternate}/></QueryClientProvider>);
 expect(await screen.findByRole("link",{name:"前往核对原操作"})).toHaveAttribute("href",alternate);
 expect(screen.queryByRole("button",{name:"核对原操作"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.every(([url])=>!url.includes("/search/platform"))).toBe(true);
 enterprise.unmount();
 const settings=render(<QueryClientProvider client={client}><SearchServiceSettings scope={scope} member="member" configure={false} owned={false} platform canWrite/></QueryClientProvider>);
 expect(await screen.findByRole("link",{name:"到提供方核对原操作"})).toHaveAttribute("href",alternate+"&serviceType=search");
 expect(screen.queryByRole("button",{name:"核对原操作"})).not.toBeInTheDocument();
 settings.unmount();
 render(<QueryClientProvider client={client}><SearchServiceSettings scope={scope} member="member" configure={false} owned={false} platform canWrite platformView="credential"/></QueryClientProvider>);
 await userEvent.click(await screen.findByRole("button",{name:"核对原操作"}));
 expect(fetch.mock.calls.some(([url,init])=>url.endsWith("/search/platform-key/receipts/"+key)&&init?.method!=="POST")).toBe(true);
 expect(fetch.mock.calls.some(([,request])=>request?.method==="POST")).toBe(false);
});
it("keeps the platform search tab reachable for an original request even if settings cannot load",async()=>{
 const key="ba3c2838-63fa-4d2b-a454-e4079a3dfb7f";
 const member="member";
 state.context.permissions=["listingkit.platform_admin","listingkit.admin.write"];
 Object.assign(state.context,{effectiveMemberId:member});
 sessionStorage.setItem("resource.pending:"+JSON.stringify(["maintainer","org-a","search-settings",member]),JSON.stringify({key,action:"platform"}));
 const fetch=fixture();
 try{
  mount(true,"platform");
  await userEvent.click(await screen.findByRole("button",{name:"搜索服务"}));
  await userEvent.click(await screen.findByRole("button",{name:"核对原操作"}));
  expect(fetch.mock.calls.some(([url,init])=>url.endsWith("/search/platform/receipts/"+key)&&init?.method!=="POST")).toBe(true);
  expect(fetch.mock.calls.some(([,request])=>request?.method==="POST")).toBe(false);
 }finally{
  Reflect.deleteProperty(state.context,"effectiveMemberId");
 }
});
it.each([true,false])("reports the platform save from its own readback when enterprise search is unavailable (%s)",async readbackAvailable=>{
 const user=userEvent.setup(),fetch=fixture(),original=fetch.getMockImplementation()!;
 const owner={organizationId:"org-a",actorId:"maintainer",memberId:"member",requestKey:""};
 const platformURL="/api/model-route-pricing/search/platform";
 const publication={revision:1,name:"原平台搜索",country:"US",language:"en",maxUsdMicros:5000,totalLimit:1,tenantLimit:1,organizations:["org-b"],published:true};
 let saved=false,readbacks=0;
 fetch.mockImplementation(async(url,init={})=>{
  if(url==="/api/model-route-pricing/search/enterprise"){
   return Response.json({code:"UNAVAILABLE"},{status:503});
  }
  if(url!==platformURL)return original(url,init);
  if(init.method==="POST"){
   saved=true;
   return Response.json({...owner,requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{...publication,revision:2,name:"已保存平台搜索"}});
  }
  if(saved)readbacks++;
  if(saved&&!readbackAvailable)return Response.json({code:"UNAVAILABLE"},{status:503});
  return Response.json({...owner,canWrite:true,organizations:["org-b"],result:saved?{...publication,revision:2,name:"已保存平台搜索"}:publication});
 });
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 render(<QueryClientProvider client={client}><SearchServiceSettings scope={scope} member="member" configure owned={false} platform canWrite/></QueryClientProvider>);
 expect(await screen.findByText("暂时无法读取搜索服务，请稍后重试。",{exact:true})).toBeVisible();
 const field=await screen.findByRole("textbox",{name:"显示名称"});
 await user.clear(field);
 await user.type(field,"已保存平台搜索");
 await user.click(screen.getByRole("button",{name:"保存并开放"}));
 const success="已保存，当前配置已重新读取。";
 const confirmed="操作已确认，当前配置暂时无法读取。";
 expect(await screen.findByText(readbackAvailable?success:confirmed,{exact:true})).toBeVisible();
 expect(screen.queryByText(readbackAvailable?confirmed:success,{exact:true})).not.toBeInTheDocument();
 if(readbackAvailable)expect(screen.getByRole("textbox",{name:"显示名称"})).toHaveValue("已保存平台搜索");
 expect(readbacks).toBe(1);
 expect(fetch.mock.calls.filter(([url,init])=>url===platformURL&&init?.method==="POST")).toHaveLength(1);
});
it("opens platform prices without conferring enterprise configuration permission",async()=>{state.context.permissions=["listingkit.platform_admin","listingkit.admin.write"];const fetch=fixture();mount(true,"platform","prices");expect(await screen.findByRole("heading",{name:"模型参考价与人民币汇率"})).toBeVisible();await waitFor(()=>expect(screen.getByRole("button",{name:"添加参考价目"})).toBeEnabled());expect(screen.queryByLabelText("文本模型")).not.toBeInTheDocument();expect(fetch.mock.calls.every(([url])=>!url.includes("/enterprise"))).toBe(true)});
it("keeps a platform reader without write authority read-only",async()=>{state.context.permissions=["listingkit.platform_admin"];fixture();mount(true,"platform","prices");expect(await screen.findByRole("heading",{name:"模型参考价与人民币汇率"})).toBeVisible();expect(screen.getByRole("button",{name:"添加参考价目"})).toBeDisabled();expect(screen.queryByLabelText("文本模型")).not.toBeInTheDocument()});
it("shows the platform maintenance entry without probing any configuration API",async()=>{state.context.permissions=["listingkit.platform_admin"];const fetch=fixture(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);render(<QueryClientProvider client={client}><ModelRoutePricingEntry scope={scope}/></QueryClientProvider>);expect(await screen.findByRole("link",{name:"平台设置"})).toBeVisible();expect(screen.queryByRole("link",{name:"企业模型与服务"})).not.toBeInTheDocument();expect(fetch).not.toHaveBeenCalled()});
it("summarizes active prices and their exchange rates while preserving the full snapshot",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const now=Date.now();
 const at=(hours:number)=>new Date(now+hours*3_600_000).toISOString();
 const rate=(currency:string,id:string,from:number,until:number,value:number)=>({
  currency,version:id,verifiedAt:at(-48),effectiveFrom:at(from),effectiveUntil:at(until),
  cnyMicrosPerCurrencyUnit:value,sourceUrl:"https://www.chinamoney.com.cn/",rateDate:"2026-12-01",
 });
 const fx=[rate("USD","expired", -24,-2,6_900_000),rate("USD","current",-2,2,7_000_000),
  rate("USD","scheduled",2,24,7_100_000),rate("EUR","euro-expired",-24,-1,8_000_000),rate("GBP","unused",-2,2,9_000_000)];
 const prices=[["USD","usd-model",-2,2],["EUR","euro-model",-2,2],["CNY","yuan-model",-2,2],["HKD","hkd-model",-2,2],
  ["CAD","future-model",2,24],["JPY","old-model",-24,-2],["CNY","image-model",-2,2],["CNY","usd-model",-2,2]].map(([currency,model,from,until],index)=>({
  currency,model,id:currency+"-"+model,channel:index===7?"openai-compatible":model==="image-model"?"bailian-beijing":"openai-direct",
  provider:model==="image-model"?"qwen":"openai",region:model==="image-model"?"cn-beijing":"global",serviceType:model==="image-model"?"image-sync":"standard-sync",
  usageVersion:model==="image-model"?"qwen-image-count-v1":"openai-text-v1",sourceUrl:model==="image-model"?"https://help.aliyun.com/":"https://openai.com/",
  ...model==="image-model"?{image:{width:1024,height:1024,quality:"auto"}}:{},
  verifiedAt:at(-48),effectiveFrom:at(Number(from)),effectiveUntil:at(Number(until)),
  rates:{inputText:model==="image-model"?0:1_000_000,cachedInputText:0,inputImage:0,cachedInputImage:0,
   outputText:model==="image-model"?0:2_000_000,outputImage:0,...model==="image-model"?{outputImagePerItem:3_000_000}:{}},
 }));
 prices.push({...prices[2],effectiveFrom:at(-24),effectiveUntil:at(-2)});
 const snapshot={schemaVersion:1,unitVersion:"ai-micropoint-v1",prices,fx};
 const validated=vi.fn();
 fetch.mockImplementation(async(url,init={})=>{
  if(url.endsWith("/automatic-fx"))return Response.json({state:"WAITING",checkedAt:at(-1),stopRequested:false});
  if(url.endsWith("/platform-prices/validate")){
   const input=JSON.parse(String(init.body));
   validated(input);
   return Response.json({expectedRevision:input.expectedRevision,snapshot});
  }
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",preview:null,revision:{
   ...revision("prices"),scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:snapshot},
  }});
  return original(url,init);
 });
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);
 const summary=within(await screen.findByRole("region",{name:"当前参考汇率"}));
 expect(await summary.findByText("1 美元 = 7 元人民币")).toBeVisible();
 expect(summary.getByText(/欧元参考汇率已过期.*euro-model/)).toBeVisible();
 expect(summary.getByText(/港元缺少生效的参考汇率.*hkd-model/)).toBeVisible();
 expect(summary.queryByText(/6\.9|7\.1|英镑|加元|日元|yuan-model/)).not.toBeInTheDocument();
 expect(summary.getByText(/等待下一次周更新/)).toBeVisible();

 const pricesRegion=within(screen.getByRole("region",{name:"模型参考价"}));
 const [openAIPrice,compatiblePrice]=pricesRegion.getAllByText("usd-model",{exact:true}).map(text=>text.closest("details")!);
 expect(within(openAIPrice).getByText("OpenAI 官方 · 通用价目")).toBeVisible();
 expect(within(compatiblePrice).getByText("OpenAI 兼容渠道 · 通用价目")).toBeVisible();
 expect(within(openAIPrice).getByText("文字输入 / 百万计费单位 · 1 USD")).toBeVisible();
 expect(pricesRegion.getByText("图片输出 / 张 · 3 CNY")).toBeVisible();
 expect(pricesRegion.getAllByText("缺少有效汇率")).toHaveLength(2);
 expect(pricesRegion.getByText("有 2 条价目已过期")).toBeVisible();
 expect(pricesRegion.queryByText("future-model",{exact:true})).not.toBeVisible();
 expect(openAIPrice).not.toHaveAttribute("open");
 await user.click(within(openAIPrice).getByText("usd-model",{exact:true}));
 expect(within(openAIPrice).getByLabelText("参考价格来源")).toBeVisible();
 await user.click(within(openAIPrice).getByText("usd-model",{exact:true}));
 expect(within(openAIPrice).getByLabelText("参考价格来源")).not.toBeVisible();
 await user.click(pricesRegion.getByRole("button",{name:"查看全部价目"}));
 expect(pricesRegion.getByText("future-model",{exact:true})).toBeVisible();
 expect(pricesRegion.getByText("待生效")).toBeVisible();
 expect(pricesRegion.getByText("old-model",{exact:true})).toBeVisible();
 expect(pricesRegion.getAllByText("已过期",{exact:true})).toHaveLength(2);
 await user.click(pricesRegion.getByRole("button",{name:"只看当前价目"}));
 const management=screen.getByText("管理汇率",{exact:true});
 expect(management.closest("details")).not.toHaveAttribute("open");
 await user.click(management);
 expect(screen.getAllByLabelText("1 单位原币兑人民币")).toHaveLength(5);
 await user.click(management);
 await user.click(screen.getByRole("button",{name:"校验参考价与汇率"}));
 expect(validated).toHaveBeenCalledWith({expectedRevision:"prices",prices,fx:fx.map(withoutPublicationVersion)});

 await user.click(pricesRegion.getByRole("button",{name:"查看全部价目"}));
 const futureLabel=pricesRegion.getByText("future-model",{exact:true});
 const futureRow=within(futureLabel.closest("details")!);
 await user.click(futureLabel);
 const source=futureRow.getByLabelText("参考价格来源");
 await user.clear(source);
 await user.type(source,"https://openai.com/api/pricing/");
 await user.click(futureLabel);
 await user.click(pricesRegion.getByRole("button",{name:"只看当前价目"}));
 expect(futureLabel).toBeVisible();
 expect(futureRow.getByText("未发布修改")).toBeVisible();
 expect(pricesRegion.getAllByText("未发布修改")).toHaveLength(1);
 expect(pricesRegion.getAllByText("yuan-model",{exact:true})[1]).not.toBeVisible();
 expect(source).not.toBeVisible();
 await user.click(futureLabel);
 expect(source).toBeVisible();
 expect(source).toHaveValue("https://openai.com/api/pricing/");
});
it.each([true,false])("shows registered channel names without moving a focused editor across revisions (canPublish=%s)",async(canPublish)=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const now=Date.now();
 const at=(hours:number)=>new Date(now+hours*3_600_000).toISOString();
 const connectionIds=["uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1","uc-acff6319-fdb7-5c55-9fa6-c7c16c0048d2"];
 const organizationId="platform-model-channel-owner";
 const channels=connectionIds.map(connectionId=>({revision:"NONE",connection:{
  organizationId,connectionId,channel:"openai-direct",provider:"openai",region:"global",account:"default",
  revision:"1",enabled:true,keyPresent:true,models:[],baseUrl:"https://api.openai.com/v1",
  registration:{organizationId,connectionId,template:"openai-mini-v1",name:"同名渠道",revision:"1"},
 }}));
 const prices=["first-model","second-model"].map((model,index)=>({platformConnectionId:connectionIds[index],
  version:"v1",
  id:model,model,channel:"openai-direct",provider:"openai",currency:"CNY",region:"global",serviceType:"standard-sync",
  usageVersion:"openai-text-v1",sourceUrl:"https://openai.com/",verifiedAt:at(-1),effectiveFrom:at(-1),effectiveUntil:at(1),
  rates:{inputText:1,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:2,outputImage:0},
 }));
 let refreshed=false;
 let namesAvailable=true;
 fetch.mockImplementation(async(url,init={})=>url.endsWith("/platform-channels")
  ?namesAvailable?Response.json({organizationId:scope.organizationId,canWrite:canPublish,organizations:[],channels})
   :Response.json({code:"FORBIDDEN"},{status:403})
  :url.endsWith("/platform-prices")?Response.json({
  status:"READY",preview:null,revision:{
   ...revision(refreshed?"prices-2":"prices-1"),
   scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{
    schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:refreshed?prices.slice(1):prices,fx:[],
    automatic:refreshed?[]:[{connectionId:connectionIds[0],model:"first-model",modelVersion:"old",credentialRevision:"1",
     priceId:"first-model",priceVersion:"v1",maxInput:4096,sourceDigest:"f".repeat(64)}],
   }},
  },
 }):original(url,init));
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish={canPublish}/></QueryClientProvider>);
 for(const connectionId of connectionIds){
  expect(await screen.findByText("同名渠道 · 渠道编号 "+connectionId)).toBeVisible();
 }
 const first=await screen.findByText("first-model",{exact:true});
 await user.click(first);
 expect(within(first.closest("details")!).getByText(/自动跟随官方参考价/)).toBeVisible();
 const source=within(first.closest("details")!).getByLabelText("参考价格来源");
 if(!canPublish){
  expect(source).toBeVisible();
  expect(source).toBeDisabled();
  expect(screen.getByRole("button",{name:"校验参考价与汇率"})).toBeDisabled();
  expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);

  namesAvailable=false;
  await act(async()=>{await client.refetchQueries({queryKey:["model-services",scope,"platform-channels"]})});
  await waitFor(()=>expect(screen.getAllByText("OpenAI 官方 · 指定渠道")).toHaveLength(2));
  expect(screen.queryByText(/渠道编号/)).not.toBeInTheDocument();
  return;
 }
 await user.click(source);
 expect(source).toHaveFocus();

 refreshed=true;
 await act(async()=>{await client.refetchQueries({queryKey:["model-services",scope,"prices"]})});
 await waitFor(()=>expect(first).not.toBeInTheDocument());
 expect(source).not.toBeInTheDocument();
 const second=screen.getByText("second-model",{exact:true}).closest("details")!;
 expect(second).not.toHaveAttribute("open");
 expect(within(second).getByLabelText("参考价格来源")).not.toBeVisible();
});

it("keeps automatic Beijing, preset and qualified OpenAI prices read-only while other reference prices stay editable",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const connectionId="uc-00000000-0000-4000-8000-000000000001";
 const prices=["platform-bailian-text-setup-v1","openai-direct","openai-direct","openrouter-chat-v1"].map((channel,i)=>({
  channel,id:"id-"+i,version:"v"+i,model:"text-"+i,provider:i===3?"openrouter":i?"openai":"qwen",currency:i?"USD":"CNY",region:i?"global":"cn-beijing",
  platformConnectionId:connectionId,serviceType:"standard-sync",usageVersion:i&&i!==3?"openai-text-v1":"reference-text-totals-v1",sourceUrl:i?"https://openai.com/":"https://help.aliyun.com/",
  verifiedAt:"2026-01-01T00:00:00Z",effectiveFrom:"2026-01-01T00:00:00Z",effectiveUntil:"2099-01-01T00:00:00Z",
  rates:{inputText:1,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:2,outputImage:0},
 }));
 fetch.mockImplementation(async(url,init={})=>url.endsWith("/platform-prices")?Response.json({status:"READY",preview:null,revision:{
  ...revision("r1"),scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},
  payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices,fx:[],automatic:[
   {connectionId,model:"text-2",modelVersion:"model-v2",credentialRevision:"2",maxInput:16384,sourceDigest:"a".repeat(64),
    priceId:"id-2",priceVersion:"v2",openAIProtocol:"platform-openai-responses-text-v1"},
   {connectionId,model:"text-3",modelVersion:"model-v3",credentialRevision:"2",maxInput:16384,sourceDigest:"b".repeat(64),
    priceId:"id-3",priceVersion:"v3",presetProtocol:"platform-text-preset-v1"}]}},
 }}):original(url,init));
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);
 for(const [index,price] of prices.entries()){
  const text=await screen.findByText(price.model,{exact:true});
  await user.click(text);
  const details=within(text.closest("details")!);
  const field=details.getByLabelText("参考价格来源");
  if(index!==1){
   expect(field).toBeDisabled();expect(details.getByRole("button",{name:"删除此价目"})).toBeDisabled();
  }else expect(field).toBeEnabled();
 }
});

it("keeps publication history collapsed and loads the whole selected snapshot as a draft",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const publishedAt="2026-12-04T15:40:10.123456Z";
 const priorPublishedAt="2026-12-04T15:40:10.1199Z";
 const interval={verifiedAt:"2026-11-29T00:00:00Z",effectiveFrom:"2026-12-01T00:00:00Z",effectiveUntil:"2027-02-01T00:00:00Z"};
 const price={
  ...interval,id:"text-price",model:"text-model",provider:"openai",channel:"openai-direct",region:"global",
  currency:"USD",serviceType:"standard-sync",usageVersion:"openai-text-v1",sourceUrl:"https://openai.com/",
  rates:{inputText:2_000_000,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:4_000_000,outputImage:0},
 };
 const fx={...interval,currency:"USD",rateDate:"2026-11-28",sourceUrl:"https://www.chinamoney.com.cn/",
  cnyMicrosPerCurrencyUnit:7_000_000};
 const current={schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:[price],fx:[fx]};
 const previous={...current,prices:[{...price,rates:{...price.rates,inputText:1_000_000}}],fx:[{...fx,cnyMicrosPerCurrencyUnit:6_900_000}],
  automatic:[{connectionId:"uc-00000000-0000-4000-8000-000000000001",model:"saved",credentialRevision:"1",modelVersion:"s1",
   sourceDigest:"a".repeat(64),maxInput:4096,draft:{inputText:1_000_000,outputText:4_000_000,currency:"USD",verifiedAt:interval.verifiedAt,effectiveUntil:interval.effectiveUntil}}]};
 const releases=[
  {id:"current-price-release",publishedAt,snapshot:current},
  {id:"older-price-release",publishedAt:priorPublishedAt,snapshot:previous},
  {id:"tied-price-release",publishedAt:priorPublishedAt,snapshot:current},
 ]
  .map(release=>({...revision(release.id),publishedAt:release.publishedAt,
   scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:release.snapshot},
  }));
 const validate=vi.fn();
 fetch.mockImplementation(async(url,init={})=>{
  if(url.endsWith("/platform-prices/history"))return Response.json({revisions:releases,nextCursor:""});
  if(url.endsWith("/platform-prices"))return Response.json({status:"READY",preview:null,revision:releases[0]});
  if(url.endsWith("/platform-prices/validate")){
   validate(JSON.parse(String(init.body)));
   return Response.json({expectedRevision:releases[0].id,snapshot:previous});
  }
  return original(url,init);
 });
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);

 const history=await screen.findByText("发布历史",{exact:true});
 const disclosure=history.closest("details")!;
 expect(disclosure).not.toHaveAttribute("open");
 expect(await within(disclosure).findByText(/当前版本发布于/)).toBeVisible();
 expect(screen.queryByText(/current-price-release|older-price-release/)).not.toBeInTheDocument();
 for(const action of await within(disclosure).findAllByText("载入为草稿",{exact:true})){
  expect(action).not.toBeVisible();
 }
 await user.click(history);
 expect(disclosure).toHaveAttribute("open");
 expect(await within(disclosure).findByText(/全部参考价和汇率/)).toBeVisible();
 const drafts=within(disclosure).getAllByRole("button",{name:"载入为草稿"});
 expect(drafts).toHaveLength(3);
 expect(drafts[0]).toHaveAccessibleDescription(/23:40:10\.123456.*当前版本/);
 expect(drafts[1]).toHaveAccessibleDescription(/23:40:10\.1199.*同一时刻第 1 条/);
 expect(drafts[2]).toHaveAccessibleDescription(/23:40:10\.1199.*同一时刻第 2 条/);
 await user.click(drafts[1]);
 expect(screen.getByText("未发布修改")).toBeVisible();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
 await user.click(screen.getByRole("button",{name:"校验参考价与汇率"}));
 await waitFor(()=>expect(validate).toHaveBeenCalledWith({expectedRevision:releases[0].id,prices:previous.prices,fx:previous.fx}));
});

it("shows an automatic USD conflict as stopped and needing review",async()=>{const fetch=fixture(),original=fetch.getMockImplementation()!;fetch.mockImplementation(async(url,init={})=>url.endsWith("/automatic-fx")?Response.json({state:"USD_CONFLICT",checkedAt:"2026-11-12T00:00:00Z",stopRequested:false}):original(url,init));const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);expect(await screen.findByText(/人工美元汇率发生冲突，已停止自动发布并需核对/)).toBeVisible()});
it("explains the weekly reference rate and its waiting state in rate management",async()=>{const fetch=fixture(),original=fetch.getMockImplementation()!;fetch.mockImplementation(async(url,init={})=>url.endsWith("/automatic-fx")?Response.json({state:"WAITING",checkedAt:"2026-11-12T00:00:00Z",stopRequested:false}):original(url,init));const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);await userEvent.click(screen.getByText("管理汇率",{exact:true}));expect(await screen.findByText(/等待下一次周更新/)).toBeVisible();expect(screen.getByText(/美元自动汇率每周更新一次/)).toBeVisible()});
it("enables only a server-confirmed prepared schedule and keeps an unknown start from being retried",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 fetch.mockImplementation(async(url,init={})=>url.endsWith("/automatic-fx/start")?Promise.reject(new Error("ack lost")):url.endsWith("/automatic-fx")?Response.json({state:"PREPARED",checkedAt:"2026-11-12T00:00:00Z",stopRequested:false}):original(url,init));
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);
 await user.click(screen.getByText("管理汇率",{exact:true}));
 await user.click(await screen.findByRole("button",{name:"启用每周自动更新"}));
 expect(await screen.findByText(/启用结果待核实/)).toBeVisible();expect(screen.queryByRole("button",{name:"启用每周自动更新"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/automatic-fx/start"))).toHaveLength(1);
});
it("rechecks the current status before starting from a stale browser",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;let reads=0;
 fetch.mockImplementation(async(url,init={})=>url.endsWith("/automatic-fx")?Response.json({state:++reads===1?"PREPARED":"CHECKED",checkedAt:"2026-11-12T00:00:00Z",stopRequested:false}):original(url,init));
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);
 await user.click(screen.getByText("管理汇率",{exact:true}));
 await user.click(await screen.findByRole("button",{name:"启用每周自动更新"}));expect(await screen.findByText(/启用结果待核实/)).toBeVisible();
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/automatic-fx/start"))).toHaveLength(0);
});
it("never rebases an edited price draft onto a newly published revision",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;let updated=false;
 fetch.mockImplementation(async(url,init={})=>updated&&url.endsWith("/platform-prices")?Response.json({status:"READY",preview:null,revision:{id:"new-revision",scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},parent:"NONE",schemaVersion:1,payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:[],fx:[]}},digest:"digest",actorId:"admin",publishedAt:"2026-11-12T00:00:00Z",key:"key"}}):original(url,init));
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);
 await user.click(screen.getByText("管理汇率",{exact:true}));
 await user.click(await screen.findByRole("button",{name:"添加汇率"}));updated=true;await user.click(screen.getByRole("button",{name:"重新读取参考价与汇率"}));
 expect(await screen.findByText(/草稿基于旧版本/)).toBeVisible();expect(screen.getByRole("button",{name:"校验参考价与汇率"})).toBeDisabled();expect(fetch.mock.calls.some(([url])=>url.endsWith("/validate"))).toBe(false);
 await user.click(screen.getByRole("button",{name:"放弃草稿并载入当前版本"}));expect(screen.getByRole("button",{name:"校验参考价与汇率"})).toBeEnabled();
});
it("keeps displayed official amounts bound to the surviving price after deleting an earlier row",async()=>{fixture();const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);const add=await screen.findByRole("button",{name:"添加参考价目"});await user.click(add);await user.click(add);const rates=screen.getAllByLabelText("文字输入 / 百万计费单位（参考原币）");await user.clear(rates[0]);await user.type(rates[0],"1.25");await user.clear(rates[1]);await user.type(rates[1],"2.5");await user.click(screen.getAllByRole("button",{name:"删除此价目"})[0]);expect(screen.getByLabelText("文字输入 / 百万计费单位（参考原币）")).toHaveValue("2.5")});

it("offers Anthropic in the existing reference price form", async () => {
 fixture();
 const user=userEvent.setup(), client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加参考价目"}));
 await user.selectOptions(screen.getByLabelText("模型厂商"),"anthropic");
 expect(screen.getByLabelText("模型厂商")).toHaveValue("anthropic");
 expect(screen.getAllByText("参考价目 1")).toHaveLength(1);
});

it("clears the previous model's prices and provenance when choosing official Sol",async()=>{
 const fetch=fixture(),original=fetch.getMockImplementation()!;
 const organizationId="platform-model-channel-owner";
 const channels=[
  {connectionId:"uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1",template:"openai-mini-v1",name:"Mini 渠道"},
  {connectionId:"uc-acff6319-fdb7-5c55-9fa6-c7c16c0048d2",template:"openai-responses-v1",name:"Sol 渠道"},
 ].map(({connectionId,template,name})=>({revision:"NONE",connection:{organizationId,connectionId,channel:"openai-direct",
  provider:"openai",region:"global",account:"default",revision:"1",enabled:true,keyPresent:true,models:[],
  registration:{organizationId,connectionId,template,name,revision:"1"},baseUrl:"https://api.openai.com/v1"}}));
 fetch.mockImplementation(async(url,init={})=>url.endsWith("/platform-channels")
  ?Response.json({organizationId:scope.organizationId,canWrite:true,organizations:[],channels})
  :original(url,init));
 const user=userEvent.setup(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加参考价目"}));
 const connection=await screen.findByRole("combobox",{name:"仅用于指定平台渠道"});
 await user.selectOptions(connection,channels[0].connection.connectionId);
 const input=screen.getByLabelText("文字输入 / 百万计费单位（参考原币）");
 const source=screen.getByLabelText("参考价格来源");
 await user.clear(input);
 await user.type(input,"1.25");
 await user.type(source,"https://openai.com/api/pricing/");
 await user.selectOptions(connection,channels[1].connection.connectionId);
 expect(screen.getByLabelText("准确模型版本")).toHaveValue("gpt-6.2-sol");
 expect(screen.getByLabelText("官网币种")).toHaveValue("USD");
 expect(input).toHaveValue("0");
 expect(source).toHaveValue("");
});

it("starts a System One draft for the selected Beijing connection without carrying over text rates", async () => {
 const fetch=fixture(), original=fetch.getMockImplementation()!;
 const organizationId="platform-model-channel-owner";
 const connectionId="uc-acff6319-fdb7-5c55-9fa6-c7c16c0048d2";
 const connection={organizationId,connectionId,channel:"bailian-responses",provider:"bailian",region:"cn-beijing",
  account:"default",revision:"1",enabled:true,keyPresent:true,models:[],
  registration:{organizationId,connectionId,template:"bailian-responses-v1",name:"北京百炼",revision:"1"}};
 const validate=vi.fn();
 fetch.mockImplementation(async(url,init={})=>{
  if(url.endsWith("/platform-channels")) {
   return Response.json({organizationId:scope.organizationId,canWrite:true,organizations:[],channels:[{revision:"NONE",connection}]});
  }
  if(url.endsWith("/platform-prices/validate")) {
   const draft=JSON.parse(String(init.body));
   validate(draft);
   return Response.json({expectedRevision:draft.expectedRevision,
    snapshot:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:draft.prices,fx:draft.fx}});
  }
  return original(url,init);
 });
 const user=userEvent.setup(), client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 clients.push(client);
 render(<QueryClientProvider client={client}><OfficialPriceEditor scope={scope} canPublish/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加参考价目"}));
 const picker=await screen.findByRole("combobox",{name:"仅用于指定平台渠道"});
 await user.selectOptions(picker,connectionId);
 const input=screen.getByLabelText("文字输入 / 百万计费单位（参考原币）");
 const output=screen.getByLabelText("文字输出 / 百万计费单位（参考原币）");
 await user.clear(output);
 await user.type(output,"8");
 await user.selectOptions(picker,screen.getByRole("option",{name:"北京百炼 · 决策模型"}));
 expect(picker).toHaveDisplayValue("北京百炼 · 决策模型");
 expect(screen.getByLabelText("模型厂商")).toHaveValue("bailian");
 expect(screen.getByLabelText("准确模型版本")).toHaveValue("decision-model");
 expect(screen.getByLabelText("准确渠道")).toHaveValue("bailian-systemone");
 expect(screen.getByLabelText("服务商的用量统计方式")).toHaveValue("bailian-systemone-input-v1");
 expect(screen.getByLabelText("官网币种")).toHaveValue("CNY");
 expect(input).toHaveValue("0");
 expect(output).toHaveValue("0");
 fireEvent.change(screen.getByLabelText("价目标识"),{target:{value:"beijing-decision"}});
 fireEvent.change(screen.getByLabelText("核验时间（含时区）"),{target:{value:"2026-11-04T00:00:00Z"}});
 fireEvent.change(screen.getByLabelText("生效时间（含时区）"),{target:{value:"2026-11-04T00:00:00Z"}});
 fireEvent.change(screen.getByLabelText("失效时间（含时区）"),{target:{value:"2026-11-05T00:00:00Z"}});
 await user.clear(input);
 await user.type(input,"0.3");
 await user.click(screen.getByRole("button",{name:"校验参考价与汇率"}));
 expect(await screen.findByRole("heading",{name:"确认发布参考价与汇率"})).toBeVisible();
 expect(validate).toHaveBeenCalledWith({expectedRevision:"NONE",fx:[],prices:[expect.objectContaining({
  platformConnectionId:connectionId,model:"decision-model",rates:expect.objectContaining({inputText:300000,outputText:0}),
 })]});
 expect(fetch.mock.calls.some(([url])=>url.endsWith("/platform-prices/publish"))).toBe(false);
});

it("publishes the confirmed Chat purpose as a platform administrator and recovers its original receipt", async () => {
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 state.context.permissions=["listingkit.platform_admin","listingkit.admin.write"];
 state.context.effectiveMemberId="member-a";
 const fetch=fixture(), fallback=fetch.getMockImplementation()!;
 const path="/api/model-route-pricing/platform-store-route-choice";
 const approval={
  enabled:true,organizationId:"org-a",operation:"aiworkbench_store_route",capability:"decision",model:"decision-model",
  region:"cn-beijing",adapter:"bailian-systemone",usageVersion:"bailian-systemone-input-v1",
  connectionId:"uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",credentialVersion:"credential-reference",
  account:"beijing-payer",endpointDigest:"a".repeat(64),priceId:"beijing-systemone",priceVersion:"price-v1",validUntil:"2027-01-01T00:00:00Z",
 };
 const target={version:"b".repeat(64),approval};
 let key="", published=false, receiptMatches=false;
 fetch.mockImplementation(async(url,init={})=>{
  if(url===path) return Response.json({organizationId:"org-a",revision:published?"approval-v1":"NONE",
   result:published?approval:{enabled:false,validUntil:"0001-01-01T00:00:00Z"},
   target:published?{version:"d".repeat(64),approval:{...approval,priceVersion:"price-v2"}}:target});
  if(url===path+"/publish"){
   key=new Headers(init.headers).get("Idempotency-Key")!;
   expect(key).not.toBe("");
   expect(JSON.parse(String(init.body))).toEqual({expectedRevision:"NONE",expectedMemberId:"member-a",expectedTargetVersion:target.version,enabled:true});
   published=true;
   return Promise.reject(new Error("lost response after commit"));
  }
  if(url===path+"/receipts/"+key) return Response.json({organizationId:"org-a",actorId:"maintainer",requestKey:key,
   revision:"approval-v1",targetVersion:receiptMatches?target.version:"c".repeat(64),result:approval});
  return fallback(url,init);
 });
 const user=userEvent.setup();
 const first=mountApproval("store");
 await user.click(await screen.findByRole("button",{name:"允许 Chat 识别店铺"}));
 const dialog=await screen.findByRole("dialog",{name:"确认允许 Chat 识别店铺"});
 expect(within(dialog).getByText("企业甲")).toBeVisible();
 expect(within(dialog).getByText("price-v1")).toBeVisible();
 const confirm=within(dialog).getByRole("button",{name:"确认发布"});
 expect(confirm).toBeEnabled();
 await user.click(confirm);
 expect(await screen.findByText(/结果暂未确认/)).toBeVisible();

 first.unmount();
 mountApproval("store");
 await user.click(await screen.findByRole("button",{name:"查询本次发布结果"}));
 expect(await screen.findByText(/结果暂未确认/)).toBeVisible();
 expect(screen.queryByText("发布回执")).not.toBeInTheDocument();
 receiptMatches=true;
 await user.click(screen.getByRole("button",{name:"查询本次发布结果"}));
 expect(await screen.findByText("发布回执")).toBeVisible();
 expect(screen.getByText("approval-v1")).toBeVisible();
 expect(fetch.mock.calls.filter(([url])=>url===path+"/publish")).toHaveLength(1);
 expect(fetch.mock.calls.some(([url,init])=>url===path+"/receipts/"+key&&!init?.method)).toBe(true);
});

it("withdraws an existing Chat approval without a current target and recovers the original receipt", async () => {
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 state.context.effectiveMemberId="member-a";
 state.context.permissions=["listingkit.platform_admin"];
 const fetch=fixture(), fallback=fetch.getMockImplementation()!;
 const path="/api/model-route-pricing/platform-store-route-choice";
 const approval={enabled:true,organizationId:"org-a",operation:"aiworkbench_store_route",capability:"decision",model:"decision-model",
  region:"cn-beijing",adapter:"bailian-systemone",usageVersion:"bailian-systemone-input-v1",
  connectionId:"uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",credentialVersion:"credential-reference",account:"beijing-payer",
  endpointDigest:"a".repeat(64),priceId:"beijing-systemone",priceVersion:"expired-price",validUntil:"2025-01-01T00:00:00Z"};
 let key="", withdrawn=false, receiptMatches=false;
 fetch.mockImplementation(async(url,init={})=>{
  if(url===path)return Response.json({organizationId:"org-a",revision:withdrawn?"withdrawal-v1":"approval-v1",
   result:withdrawn?{enabled:false}:approval,target:null});
  if(url===path+"/publish"){
   key=new Headers(init.headers).get("Idempotency-Key")!;
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:"member-a",expectedRevision:"approval-v1",enabled:false});
   withdrawn=true;
   throw new Error("lost withdrawal response");
  }
  if(url===path+"/receipts/"+key)return Response.json({organizationId:"org-a",actorId:"maintainer",requestKey:key,
   revision:"withdrawal-v1",parentRevision:receiptMatches?"approval-v1":"another-approval",result:{enabled:false}});
  return fallback(url,init);
 });
 const user=userEvent.setup();
 const reader=mountApproval("store");
 await screen.findByText(/当前批准适用企业/);
 expect(screen.queryByRole("button",{name:"取消识别店铺许可"})).not.toBeInTheDocument();
 reader.unmount();
 state.context.permissions=["listingkit.platform_admin","listingkit.admin.write"];
 const admin=mountApproval("store");
 await user.click(await screen.findByRole("button",{name:"取消识别店铺许可"}));
 const dialog=await screen.findByRole("dialog",{name:"确认取消识别店铺许可"});
 expect(within(dialog).getByText("expired-price")).toBeVisible();
 await user.click(within(dialog).getByRole("button",{name:"确认撤回"}));
 expect(await screen.findByText(/结果暂未确认/)).toBeVisible();
 admin.unmount();

 mountApproval("store");
 await user.click(await screen.findByRole("button",{name:"查询本次撤回结果"}));
 expect(await screen.findByText(/结果暂未确认/)).toBeVisible();
 expect(screen.queryByText("撤回回执")).not.toBeInTheDocument();
 receiptMatches=true;
 await user.click(screen.getByRole("button",{name:"查询本次撤回结果"}));
 expect(await screen.findByText("撤回回执")).toBeVisible();
 expect(screen.getByText("withdrawal-v1")).toBeVisible();
 expect(fetch.mock.calls.filter(([url])=>url===path+"/publish")).toHaveLength(1);
 expect(fetch.mock.calls.filter(([url,init])=>url===path+"/receipts/"+key&&!init?.method)).toHaveLength(2);
});

it("keeps title approval recovery on its own key, then withdraws on the same page after a definite refusal",async()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 state.context.effectiveMemberId="member-a";
 state.context.permissions=["listingkit.platform_admin","listingkit.admin.write"];
 const fetch=fixture(),fallback=fetch.getMockImplementation()!;
 const path="/api/model-route-pricing/platform-acquisition-title";
 const approval={enabled:true,organizationId:"org-a",priceVersion:"title-price",validUntil:"2027-01-01T00:00:00Z"};
 const target={version:"a".repeat(64),approval};
 let revision="NONE",key="",match=false,replacement=false;
 fetch.mockImplementation(async(url,init={})=>{
  if(url===path)return Response.json({organizationId:"org-a",revision,
   result:revision==="title-v1"?approval:{enabled:false,organizationId:revision==="NONE"?"":"org-a"},
   target:revision==="NONE"?target:replacement?{...target,version:"c".repeat(64)}:null});
  if(url===path+"/publish"){
   const command=JSON.parse(String(init.body));
   expect(command.expectedMemberId).toBe("member-a");
   if(command.enabled&&revision==="NONE"){
    expect(command).toEqual({enabled:true,expectedMemberId:"member-a",expectedRevision:"NONE",expectedTargetVersion:target.version});
    key=new Headers(init.headers).get("Idempotency-Key")!;
    revision="title-v1";
    throw new Error("lost response after commit");
   }
   if(command.enabled)return Response.json({code:"NEEDS_CONFIGURATION"},{status:409});
   expect(command).toEqual({enabled:false,expectedMemberId:"member-a",expectedRevision:"title-v1"});
   revision="title-v2";
   return Response.json({organizationId:"org-a",actorId:"maintainer",requestKey:new Headers(init.headers).get("Idempotency-Key"),
    revision,parentRevision:"title-v1",result:{enabled:false,organizationId:"org-a"}});
  }
  if(url===path+"/receipts/"+key)return Response.json({organizationId:"org-a",actorId:"maintainer",requestKey:key,
   revision:"title-v1",targetVersion:match?target.version:"b".repeat(64),result:approval});
  return fallback(url,init);
 });
 const user=userEvent.setup();
 const first=mountApproval("title");
 await user.click(await screen.findByRole("button",{name:"发布标题批准"}));
 const dialog=await screen.findByRole("dialog",{name:"确认发布标题批准"});
 expect(within(dialog).getByText("title-price")).toBeVisible();
 await user.click(within(dialog).getByRole("button",{name:"确认发布标题批准"}));
 expect(await screen.findByText(/结果暂未确认/)).toBeVisible();
 first.unmount();

 replacement=true;
 mountApproval("title");
 await user.click(await screen.findByRole("button",{name:"查询本次标题批准结果"}));
 expect(await screen.findByText(/结果暂未确认/)).toBeVisible();
 expect(screen.queryByText("标题批准发布回执")).not.toBeInTheDocument();
 match=true;
 await user.click(screen.getByRole("button",{name:"查询本次标题批准结果"}));
 expect(await screen.findByText("标题批准发布回执")).toBeVisible();
 expect(fetch.mock.calls.filter(([url])=>url===path+"/publish")).toHaveLength(1);
 expect(fetch.mock.calls.filter(([url,init])=>url===path+"/receipts/"+key&&!init?.method)).toHaveLength(2);

 await user.click(await screen.findByRole("button",{name:"发布标题批准"}));
 await user.click(within(await screen.findByRole("dialog",{name:"确认发布标题批准"})).getByRole("button",{name:"确认发布标题批准"}));
 expect(await screen.findByText("标题批准条件已变化，请重新读取。")).toBeVisible();
 replacement=false;
 await user.click(screen.getByRole("button",{name:"重新读取标题开通状态"}));
 expect(await screen.findByText("暂不能开通：平台还没有设置可用的标题生成服务。")).toBeVisible();
 await user.click(screen.getByRole("button",{name:"撤回标题批准"}));
 await user.click(within(await screen.findByRole("dialog",{name:"确认撤回标题批准"})).getByRole("button",{name:"确认撤回标题批准"}));
 expect(await screen.findByText("标题批准撤回回执")).toBeVisible();
 expect(await screen.findByText("当前标题批准已撤回。")).toBeVisible();
});

it("distinguishes search that was not enabled from a failed read, with no unusable key form",async()=>{
 const fetch=vi.fn(async()=>Response.json({code:"SEARCH_NOT_ENABLED"},{status:503}));
 vi.stubGlobal("fetch",fetch);
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 const {rerender}=render(<QueryClientProvider client={client}><SearchServiceSettings scope={scope} member="member" configure owned platform={false} canWrite={false}/></QueryClientProvider>);
 await waitFor(()=>expect(screen.getByText("当前环境还没开通联网搜索。聊天仍可正常使用，但不会查网页。")).toBeVisible());
 expect(screen.queryByLabelText(/Brave 搜索密钥/)).toBeNull();
 fetch.mockImplementation(async()=>Response.json({code:"UNAVAILABLE"},{status:503}));
 rerender(<QueryClientProvider client={client}><SearchServiceSettings scope={scope} member="other-member" configure={false} owned={false} platform canWrite/></QueryClientProvider>);
 expect(await screen.findByRole("alert")).toHaveTextContent(/暂时无法读取/);
 expect(screen.getByRole("button",{name:"重新读取"})).toBeEnabled();
});

function imageDefaultsFixture(view:"purposes"|"overview"|"images",fails=false,stale=false,hasOriginal=true){
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
 const requests=fixture(true),base=requests.getMockImplementation()!;
 const own={...models(true)[1],source:"enterprise",billingMode:"usage_only",channelName:"企业账号"};
 const old={...own,model:"original-editor",reference:{id:"edit",version:"v1"}};
 const edit={...own,ready:!stale,...(stale?{reason:"CREDENTIAL_NOT_ADMITTED"}:{}),model:"chosen-editor",reference:{id:"edit",version:"v2"}};
 const next={...own,model:"new-editor",reference:{id:"new",version:"v1"},quote:"locked-quote"};
 const generate={...own,model:"chosen-generator",reference:{id:"gen",version:"v2"}};
 const rows=[{purpose:"image.generation.default",category:"image-generation",specified:true,current:generate},
  {purpose:"product.image.manual",category:"image-generation",specified:true,current:edit,...(hasOriginal?{default:old}:{})}];
 requests.mockImplementation(async(url,init={})=>{
  if(url===enterpriseModelsURL)return Response.json({status:"READY",revision:revision("current"),modelPurposesEnabled:true,textChoiceEnabled:true,imageDefaultsEnabled:true,preview:{ready:true,models:models(true)}});
  if(url.endsWith("/enterprise/text-choice"))return Response.json({organizationId:"org-a",view:{revision:"current",options:[]}});
  if(url.endsWith("/enterprise/model-purposes"))return fails?Response.json({},{status:503}):Response.json({organizationId:"org-a",view:{revision:"current",rows,options:[]}});
  if(url.endsWith("/enterprise/model-purposes/options/product.image.manual"))return Response.json({organizationId:"org-a",view:{revision:"current",rows:[rows[1]],options:[next]}});
  if(url.endsWith("/enterprise/model-purposes/select"))return Response.json({code:"CONFLICT"},{status:409});
  return base(url,init);
 });
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" workspaceNavigation enterpriseSection={view==="overview"?undefined:view}/></QueryClientProvider>);
 return requests;
}
it.each(["purposes","overview","images"] as const)("uses the effective enterprise image defaults in %s",async view=>{
 const requests=imageDefaultsFixture(view),user=userEvent.setup();
 const edit=await screen.findByRole("region",{name:"图片编辑"});
 expect(edit).toHaveTextContent("chosen-editor");
 expect(edit).not.toHaveTextContent("跟随企业设置");
 expect(screen.getByRole("region",{name:"图片生成"})).toHaveTextContent("chosen-generator");
 expect(screen.queryByText("企业默认 · 商品图片")).toBeNull();
 expect(screen.queryByRole("button",{name:/修改商品图片模型|更换默认商品图片模型/})).toBeNull();
 expect(screen.queryByRole("region",{name:"商品图片模型"})).toBeNull();
 await user.click(within(edit).getByRole("button",{name:"设置图片编辑"}));
 const dialog=within(await screen.findByRole("dialog"));
 expect(await dialog.findByRole("radio",{name:/original-editor/})).toHaveAccessibleName(/不扣/);
 expect(dialog.queryByText("跟随企业设置")).toBeNull();
 await user.click(dialog.getByRole("radio",{name:/new-editor/}));
 await user.click(dialog.getByRole("button",{name:"保存图片编辑默认模型"}));
 await waitFor(()=>expect(requests.mock.calls.some(([url])=>url.endsWith("/model-purposes/select"))).toBe(true));
 const calls=requests.mock.calls.filter(([,init])=>init?.method==="POST");
 expect(calls).toHaveLength(1);
 expect(JSON.parse(String(calls[0][1]?.body))).toEqual({expectedMemberId:"member-a",expectedRevision:"current",purpose:"product.image.manual",reference:{id:"new",version:"v1"},quote:"locked-quote"});
});
it("does not fall back to editing the shared image when its defaults cannot load",async()=>{
 imageDefaultsFixture("images",true);
 await screen.findByRole("alert");
 expect(screen.queryByRole("region",{name:"商品图片模型"})).toBeNull();
 expect(screen.queryByRole("button",{name:"设置图片编辑"})).toBeNull();
});

it.each(["","/model-purposes","/model-purposes/options/product.image.manual"])("holds an editing draft through temporary read failure of enterprise%s",async path=>{
 const requests=imageDefaultsFixture("purposes"),user=userEvent.setup(),base=requests.getMockImplementation()!;
 const edit=await screen.findByRole("region",{name:"图片编辑"});
 await user.click(within(edit).getByRole("button",{name:"设置图片编辑"}));
 const dialog=within(await screen.findByRole("dialog"));
 await user.click(await dialog.findByRole("radio",{name:/new-editor/}));
 const save=dialog.getByRole("button",{name:"保存图片编辑默认模型"});
 expect(save).toBeEnabled();
 requests.mockImplementation(async(url,init)=>url===enterpriseModelsURL+path?Response.json({code:"UNAVAILABLE"},{status:503}):base(url,init));
 await act(async()=>clients.at(-1)!.invalidateQueries({queryKey:["model-services",scope]}));
 const retry=await dialog.findByRole("button",{name:"重新核对"});
 expect(save).toBeDisabled();
 requests.mockImplementation(base);
 await user.click(retry);
 await waitFor(()=>expect(save).toBeEnabled());
 expect(dialog.getByRole("radio",{name:/new-editor/})).toBeChecked();
 expect(requests.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it("blocks an image default if only the published enterprise revision changes",async()=>{
 const requests=imageDefaultsFixture("purposes"),user=userEvent.setup(),base=requests.getMockImplementation()!;
 const edit=await screen.findByRole("region",{name:"图片编辑"});
 await user.click(within(edit).getByRole("button",{name:"设置图片编辑"}));
 const dialog=within(await screen.findByRole("dialog"));
 await user.click(await dialog.findByRole("radio",{name:/new-editor/}));
 const save=dialog.getByRole("button",{name:"保存图片编辑默认模型"});
 expect(save).toBeEnabled();
 requests.mockImplementation(async(url,init)=>url===enterpriseModelsURL?
  Response.json({status:"READY",revision:revision("new"),modelPurposesEnabled:true,textChoiceEnabled:true,imageDefaultsEnabled:true,preview:{ready:true,models:models(true)}}):base(url,init));
 await act(async()=>clients.at(-1)!.invalidateQueries({queryKey:["model-services",scope,"current"]}));
 expect(await dialog.findByRole("alert")).toHaveTextContent("配置或报价可能已变化");
 expect(save).toBeDisabled();
 expect(requests.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it("keeps an unavailable editing selection separate until explicitly restored, preserving the previous payer",async()=>{
 const requests=imageDefaultsFixture("images",false,true),user=userEvent.setup();
 const edit=await screen.findByRole("region",{name:"图片编辑"});
 expect(edit).toHaveTextContent("原型号暂不可用");
 expect(edit).toHaveTextContent("chosen-editor");
 expect(edit).not.toHaveTextContent(/不扣点|直付|点数扣除/);
 expect(edit).not.toHaveTextContent("original-editor");
 await user.click(within(edit).getByRole("button",{name:"设置图片编辑"}));
 const dialog=within(await screen.findByRole("dialog"));
 const previous=await dialog.findByRole("radio",{name:/original-editor/});
 expect(previous).not.toBeChecked();
 const save=dialog.getByRole("button",{name:"保存图片编辑默认模型"});
 expect(save).toBeDisabled();
 await user.click(previous);
 expect(dialog.getByText(/保存后将沿用 original-editor/)).toHaveTextContent("不扣");
 expect(requests.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
 await user.click(save);
 await waitFor(()=>expect(requests.mock.calls.some(([url])=>url.endsWith("/model-purposes/select"))).toBe(true));
 const calls=requests.mock.calls.filter(([,init])=>init?.method==="POST");
 expect(calls).toHaveLength(1);
 expect(JSON.parse(String(calls[0][1]?.body))).toEqual({expectedMemberId:"member-a",expectedRevision:"current",purpose:"product.image.manual",reference:null,clear:true});
});

it("shows the absence of a preselection when clearing an edit choice with no original",async()=>{
 const requests=imageDefaultsFixture("images",false,false,false),user=userEvent.setup();
 await user.click(await screen.findByRole("button",{name:"设置图片编辑"}));
 const dialog=within(await screen.findByRole("dialog"));
 await user.click(await dialog.findByRole("radio",{name:/不预选图片编辑模型/}));
 expect(dialog.getByText(/保存后将不再为新计划预选图片编辑模型/)).toBeVisible();
 expect(dialog.queryByText(/默认使用此模型/)).toBeNull();
 await user.click(dialog.getByRole("button",{name:"取消"}));
 expect(requests.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
});

it("recovers an unconfirmed workspace without navigating or writing a selection",async()=>{
 state.context.error={status:503};
 const request=fixture(),client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" workspaceNavigation enterpriseSection="purposes"/></QueryClientProvider>);
 await userEvent.setup().click(await screen.findByRole("button",{name:"重新读取企业状态"}));
 await waitFor(()=>expect(state.context.retry).toHaveBeenCalledTimes(1));
 expect(request.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});
it("keeps business exceptions and history inside defaults, without credential management rights",async()=>{
 const requests=workspaceFixture("purposes");
 const nav=within(await screen.findByRole("navigation",{name:"默认模型设置"}));
 expect(nav.getByRole("link",{name:"变更记录"})).toHaveAttribute("href",expect.stringContaining("?view=history"));
 expect(nav.getByRole("link",{name:"联网搜索"})).toHaveAttribute("href",expect.stringContaining("?view=search"));
 expect(nav.queryByRole("link",{name:"管理账号"})).toBeNull();
 await screen.findByRole("region",{name:"企业默认模型"});
 expect(requests.mock.calls.filter(([url])=>url.includes("/search/"))).toHaveLength(0);
});

it.each([false,true])("reads each permitted setting once on the dedicated search page (owned account access %s)",async owned=>{
 if(owned)state.context.permissions.push("workbench.ai.credentials.manage","workbench.ai.channels.manage");
 const requests=fixture(),original=requests.getMockImplementation()!;
 const search="/api/model-route-pricing/search/";
 requests.mockImplementation((url,init)=>url.startsWith(search)
  ?Promise.resolve(Response.json({code:"SEARCH_NOT_ENABLED"},{status:503})):original(url,init));
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" workspaceNavigation enterpriseSection="search"/></QueryClientProvider>);
 expect(await screen.findByText(/当前环境还没开通联网搜索。聊天/)).toBeVisible();
 const reads=requests.mock.calls.map(([url])=>url).filter(url=>url.startsWith(search));
 expect(reads.sort()).toEqual(owned?[search+"enterprise",search+"owned-key"]:[search+"enterprise"]);
});

it.each([true,false])("keeps platform usage scoped to writable channels (%s) without automatic test calls",async canWrite=>{
 state.context.permissions=["listingkit.platform_admin","listingkit.admin.write"];
 const request=fixture(),original=request.getMockImplementation()!;
 request.mockImplementation((url,init)=>url.endsWith("/platform-channels")
  ?Promise.resolve(Response.json({organizationId:"org-a",canWrite,channels:[],organizations:[]}))
  :original(url,init));
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" surface="platform" platformSection="prices" workspaceNavigation/></QueryClientProvider>);
 await waitFor(()=>expect(client.getQueryState(["model-services",scope,"platform-channels"])?.status).toBe("success"));
 if(canWrite)expect(await screen.findByRole("region",{name:"平台测试用量"})).toHaveTextContent("本标签页");
 else expect(screen.queryByRole("region",{name:"平台测试用量"})).toBeNull();
 expect(request.mock.calls.some(([url,init])=>url.includes("/text-test")||init?.method==="POST")).toBe(false);
});

it("rejects the wrong workspace before exposing platform test usage",async()=>{
 state.context.permissions=["listingkit.platform_admin","listingkit.admin.write"];
 const request=fixture(),original=request.getMockImplementation()!;
 request.mockImplementation((url,init)=>url.endsWith("/platform-channels")
  ?Promise.resolve(Response.json({organizationId:"org-b",canWrite:true,channels:[],organizations:[]}))
  :original(url,init));
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" surface="platform" platformSection="prices" workspaceNavigation/></QueryClientProvider>);
 expect(await screen.findByRole("button",{name:"重新读取账号"})).toBeEnabled();
 expect(screen.queryByRole("region",{name:"平台测试用量"})).toBeNull();
});

it.each([true,false])("explains unavailable defaults inside provider management (configure %s)",async configure=>{
 state.context.permissions=["workbench.ai.channels.manage",...(configure?["workbench.agent.configure"]:[])];
 const request=fixture(),original=request.getMockImplementation()!;
 request.mockImplementation((url,init)=>url===enterpriseModelsURL?Promise.resolve(Response.json({},{status:503})):original(url,init));
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});clients.push(client);
 render(<QueryClientProvider client={client}><ModelRoutePricingPage expectedUserId="maintainer" workspaceNavigation enterpriseSection="provider-models"/></QueryClientProvider>);
 if(configure){
  const retry=await screen.findByRole("button",{name:"重新读取默认设置"});
  await userEvent.setup().click(retry);
  await waitFor(()=>expect(request.mock.calls.filter(([url])=>url===enterpriseModelsURL).length).toBeGreaterThan(1));
 }else{
  expect(await screen.findByText(/请有模型设置权限的管理员选择默认型号/)).toBeVisible();
  expect(request.mock.calls.some(([url])=>url===enterpriseModelsURL)).toBe(false);
 }
 expect(request.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});
