import {beforeEach,describe,expect,it,vi} from "vitest";
import {act,render,screen,within,waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {PlatformSettingsOverview} from "./platform-settings-overview";
import {PlatformServiceWorkspace,platformImageServiceEntry} from "./platform-service-types";
import {accountImageServices} from "./platform-image-settings-entries";
import {ModelSettingsNavigation} from "./model-settings-navigation";
import {ModelRouteError} from "@/lib/api/model-route-pricing";
import {type z} from "zod";
import {platformChannelList} from "@/lib/contracts/platform-model-channels";
import {type PriceInput} from "@/lib/contracts/model-route-pricing";

const state=vi.hoisted(()=>({request:vi.fn(),query:""}));
vi.mock("next/navigation",()=>({useSearchParams:()=>new URLSearchParams(state.query)}));
vi.mock("@/lib/api/model-route-pricing",async orig=>({...await orig<object>(),modelRouteRequest:state.request}));
function workspace(kind:string,q=new QueryClient(),member="operator-member"){
 state.query="serviceType="+kind;
 return render(<QueryClientProvider client={q}><PlatformServiceWorkspace scope={scope} member={member} disabled={false}><p>文本列表</p></PlatformServiceWorkspace></QueryClientProvider>);
}
const scope={organizationId:"operator-org",userId:"operator"};
const row={
 revision:"NONE",connection:{organizationId:"platform-model-channel-owner",connectionId:"uc-00000000-0000-8000-8000-000000000001",
 channel:"openai-direct",provider:"openai",region:"global",account:"fixture",baseUrl:"https://api.openai.com/v1",
 revision:"1",enabled:true,keyPresent:true,models:[],registration:{organizationId:"platform-model-channel-owner",
 connectionId:"uc-00000000-0000-8000-8000-000000000001",template:"openai-mini-v1",name:"OpenAI",revision:"1"}},
} satisfies z.infer<typeof platformChannelList>["channels"][number];
it("narrows provider controls by both platform scope and the registered account identity",()=>{
 expect(accountImageServices(row)).toEqual(["planning","openai"]);
 expect(accountImageServices({...row,services:{}})).toEqual([]);
 expect(accountImageServices({...row,services:{text:"organizations",vision:"platform-default",images:"platform-option"}})).toEqual(["planning"]);
 expect(accountImageServices({...row,connection:{...row.connection,organizationId:"enterprise-a"},
   services:{vision:"platform-default",images:"platform-default"}})).toEqual([]);
});

const now=Date.parse("2026-12-17T00:00:00Z"), effectiveFrom="2026-12-16T00:00:00Z",effectiveUntil="2026-12-18T00:00:00Z";
const price:PriceInput["prices"][number]={id:"vision",provider:"openai",channel:"openai-direct",region:"global",
 model:"gpt-5.4-mini-2026-03-17",serviceType:"standard-sync",usageVersion:"openai-text-v1",currency:"USD",
 rates:{inputText:1,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:1,outputImage:0},
 sourceUrl:"https://developers.openai.com/api/docs/models/gpt-5.4-mini",verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil};
const fx:PriceInput["fx"]=[{currency:"USD",rateDate:"2026-12-16",cnyMicrosPerCurrencyUnit:7_000_000,
 sourceUrl:"https://example.com/test",verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil}];
const base="/workbench/account/organization/platform-models";
beforeEach(()=>{vi.resetAllMocks();state.query=""});
describe("one platform settings sidebar",()=>{
 it.each([
  ["","",false],["section=providers&serviceType=editing","?serviceType=editing",true],
  ["section=multimodal","?serviceType=vision",false],["setup=product-images","?serviceType=generation",false],
  ["section=prices&serviceType=vision","?serviceType=vision",false],["section=search","?serviceType=search",false],
  ["section=chat-features","?serviceType=text",false],["section=providers&serviceType=unknown","?serviceType=unknown",true],["serviceType=vision&serviceType=search","",false],
 ])("keeps two platform sidebar entries on %s and preserves the contextual return", (query,homeQuery,providers)=>{
  state.query=query;
  render(<ModelSettingsNavigation platform permissions={["listingkit.platform_admin"]}/>);
  const nav=within(screen.getByRole("navigation",{name:"平台模型配置分区"}));
  expect(nav.getAllByRole("link")).toHaveLength(3); // two main entries and the existing enterprise return.
  expect(nav.getByRole("button",{name:"配置帮助"})).toBeVisible();
  expect(nav.getByRole("link",{name:"平台模型与服务"})).toHaveAttribute("href",base+homeQuery);
  expect(nav.getByRole("link",{name:"提供方模型"})).toHaveAttribute("href",base+"?section=providers"+homeQuery.replace("?","&"));
  expect(nav.getByRole("link",{current:"page"})).toHaveAccessibleName(providers?"提供方模型":"平台模型与服务");
  expect(nav.queryByText("服务设置")).not.toBeInTheDocument();
  expect(nav.queryByRole("link",{name:"业务用途授权"})).not.toBeInTheDocument();
 });
 it("keeps one discoverable historical approval link in the text workspace",()=>{
  workspace("text");
  const region=within(screen.getByRole("region",{name:"文本模型业务用途"}));
  expect(region.getAllByRole("link")).toHaveLength(1);
  expect(region.getByRole("link",{name:/店铺识别.*英文标题授权/})).toHaveAttribute("href",base+"?section=chat-features");
  expect(state.request).not.toHaveBeenCalled();
 });
 it("only exposes the enterprise sections allowed by the current role",()=>{
  state.query="view=provider-models";
  const {rerender}=render(<ModelSettingsNavigation platform={false} permissions={["workbench.ai.channels.manage"]}/>);
  const nav=within(screen.getByRole("navigation",{name:"企业模型配置分区"}));
  expect(nav.getByRole("link",{current:"page"})).toHaveAccessibleName("提供方模型");
  expect(nav.queryByRole("link",{name:"变更记录"})).not.toBeInTheDocument();
  expect(nav.queryByRole("link",{name:"按业务选模型"})).not.toBeInTheDocument();
  state.query="view=history";
  rerender(<ModelSettingsNavigation platform={false} permissions={["workbench.agent.configure"]}/>);
  expect(nav.queryByRole("link",{name:"服务提供方"})).not.toBeInTheDocument();
  expect(nav.getByRole("link",{current:"page"})).toHaveAccessibleName("变更记录");
  expect(nav.getByRole("link",{name:"按业务选模型"})).toBeVisible();
 });
 it.each([
  ["vision","看图理解","默认型号与参考价","缺参考价","?section=multimodal"],
  ["generation","图片生成","默认型号与参考价","缺参考价","?setup=product-images"],
  ["editing","图片编辑","编辑能力与计费","编辑待核对","?setup=product-images"],
  ["search","联网搜索","搜索服务","未开通","?section=search"],
 ])("reads only the selected service without granting or publishing: %s",async(kind,name,line,status,query)=>{
  state.request.mockImplementation((_scope,path)=>{
   if(path==="/platform-channels")return Promise.resolve({organizationId:scope.organizationId,channels:[row]});
   if(path==="/platform-prices")return Promise.resolve({revision:null});
   if(path.startsWith("/platform-product-image"))return Promise.resolve({organizationId:scope.organizationId,result:{enabled:false}});
   if(path.startsWith("/search/"))return Promise.reject(new ModelRouteError("SEARCH_NOT_ENABLED",503));
   return Promise.reject(new ModelRouteError("FORBIDDEN",403));
  });
  workspace(kind);
  const tabs=within(screen.getByRole("group",{name:"平台服务类型"}));
  expect(tabs.getAllByRole("button")).toHaveLength(7);
  expect(tabs.getByRole("button",{name:"全部模型"})).toBeVisible();
  expect(tabs.getByRole("button",{name:"类型待确认"})).toBeVisible();
  if(kind!=="search")expect(screen.getByText("文本列表")).toBeVisible();
  expect(tabs.getByRole("button",{name,pressed:true})).toBeVisible();
  const service=within(screen.getByRole("article",{name:name+"详情"}));
  expect(await within(service.getByRole("region",{name:line})).findByText(status)).toBeVisible();
  if(kind==="vision"||kind==="generation")expect(service.getByRole("link",{name:"参考价格与汇率"})).toHaveAttribute("href",base+"?section=prices&serviceType="+kind);
  const target=base+query+(kind==="search"?"":"&providerChannel="+row.connection.connectionId)+"&serviceType="+kind;
  expect(service.getByRole("link",{name:"查看使用条件"})).toHaveAttribute("href",target);
  expect(state.request.mock.calls.every(c=>c[3]?.method===undefined)).toBe(true);
  expect(state.request.mock.calls.some(c=>/platform-store-route-choice|platform-acquisition-title/.test(c[1]))).toBe(false);
  expect(state.request.mock.calls.some(c=>c[1].startsWith("/search/"))).toBe(kind==="search");
 });
 it("does not reuse a previous membership's results or equate a reference price with FX",async()=>{
  const q=new QueryClient();
  q.setQueryData(["model-services",scope,"platform-channels"],{organizationId:scope.organizationId,channels:[row]});
  q.setQueryData(["model-services",scope,"platform-channels","prior-member"],{organizationId:scope.organizationId,channels:[row]});
  state.request.mockImplementation((_scope,path)=>{
   if(path==="/platform-prices")return Promise.resolve({revision:{payload:{platformPrices:{prices:[{...price,effectiveFrom:"2020-01-01T00:00:00Z",effectiveUntil:"2035-01-01T00:00:00Z"}],fx:[]}}}});
   return Promise.reject(new ModelRouteError("FORBIDDEN",403));
  });
  render(<QueryClientProvider client={q}><PlatformSettingsOverview scope={scope} member="new-member"/></QueryClientProvider>);
  const overview=within(screen.getByRole("region",{name:"平台文本用途记录"}));
  const chat=within(overview.getByRole("heading",{name:"普通聊天"}).closest("li")!);
  expect(await chat.findByText("状态待确认")).toBeVisible();
  expect(overview.queryByRole("heading",{name:"参考价格与汇率"})).not.toBeInTheDocument();
  expect(overview.queryByText("已发布配置")).not.toBeInTheDocument();
 });
 it("renders real approval slots without making their contents part of the settings link",async()=>{
  const model="qwen-fixture";
  const named={...row,registeredText:{revision:"1",models:[{model,priceId:"",organizations:[],version:"1",publicationVersion:"1"}]},
   verifiedPurposes:[{model,purposes:["product.content.title"]}]};
  const inactive={...named,connection:{...named.connection,enabled:false,registration:{...named.connection.registration,name:"停用账号"}}};
  const withoutKey={...named,connection:{...named.connection,keyPresent:false,registration:{...named.connection.registration,name:"无 Key 账号"}}};
  state.request.mockImplementation((_scope,path)=>path==="/platform-channels"?
   Promise.resolve({organizationId:scope.organizationId,channels:[inactive,withoutKey,named]}):Promise.reject(new ModelRouteError("FORBIDDEN",403)));
  render(<QueryClientProvider client={new QueryClient()}><PlatformSettingsOverview scope={scope} member="operator-member"
   storeApproval={<button>店铺批准</button>} titleApproval={<button>标题批准</button>}/></QueryClientProvider>);
  const chat=within(screen.getByRole("heading",{name:"普通聊天"}).closest("li")!);
  const tasks=within(screen.getByRole("heading",{name:"任务与文案"}).closest("li")!);
  expect(await chat.findByText("未能确认型号")).toBeVisible();
  expect(chat.queryByText(/qwen-fixture/)).not.toBeInTheDocument();
  expect(chat.getByRole("button",{name:"店铺批准"}).closest("a")).toBeNull();
  expect(tasks.getByRole("button",{name:"标题批准"}).closest("a")).toBeNull();
  expect(await tasks.findByText("已有用途核验")).toBeVisible();
  expect(tasks.getByText("OpenAI · qwen-fixture")).toBeVisible();
  expect(tasks.queryByText(/停用账号|无 Key 账号/)).not.toBeInTheDocument();
 });
 it("evaluates price periods at the latest price snapshot across refreshes",async()=>{
  const q=new QueryClient();
  const member="operator-member",key=["model-services",scope,"prices",member];
  const active={...price,effectiveFrom:"2020-01-01T00:00:00Z",effectiveUntil:"2100-01-01T00:00:00Z"};
  const result={revision:{payload:{platformPrices:{prices:[active],fx:[]}}}};
  state.request.mockImplementation((_scope,path)=>{
   if(path==="/platform-prices")return Promise.resolve(result);
   if(path==="/platform-channels")return Promise.resolve({organizationId:scope.organizationId,channels:[row]});
   if(path==="/platform-product-image-planning-default")return Promise.resolve({organizationId:scope.organizationId,result:{enabled:true,connectionId:row.connection.connectionId,priceId:price.id}});
   return Promise.reject(new ModelRouteError("FORBIDDEN",403));
  });
  workspace("vision",q,member);
  const vision=within(screen.getByRole("region",{name:"默认型号与参考价"}));
  expect(await vision.findByText("待补汇率")).toBeVisible();
  act(()=>{q.setQueryData(key,result,{updatedAt:Date.parse(active.effectiveUntil)});});
  expect(await vision.findByText(/缺参考价/)).toBeVisible();
 });
 function imageFixture(channels:object[]=[row]){
  const from="2020-01-01T00:00:00Z",until="2035-01-01T00:00:00Z";
  const imagePrice:PriceInput["prices"][number]={...price,model:"gpt-image-2.5-flare-2026-09-08",
   serviceType:"image-sync",usageVersion:"reference-images-totals-v1",effectiveFrom:from,effectiveUntil:until,
   image:{width:1024,height:1024,quality:"auto",referenceEstimate:{inputTokens:100,outputTokens:100,operationScope:"product-image-effects-v1",
    size:"1024x1024",quality:"auto",allowAutoSize:true,maximumPromptBytes:100,maximumReferenceImages:1,
    maximumReferenceBytes:100,maximumReferencePixels:100}}};
  state.request.mockImplementation((_scope,path)=>{
   if(path==="/platform-channels")return Promise.resolve({organizationId:scope.organizationId,channels});
   if(path==="/platform-prices")return Promise.resolve({revision:{payload:{platformPrices:{prices:[imagePrice],fx:[{...fx[0],effectiveFrom:from,effectiveUntil:until}]}}}});
   if(path==="/platform-product-image-grsai")return Promise.reject(new ModelRouteError("FORBIDDEN",403));
   if(path==="/platform-product-image-default")return Promise.resolve({organizationId:scope.organizationId,
    result:{enabled:true,connectionId:row.connection.connectionId,priceId:price.id,deadlineSeconds:30}});
   return Promise.resolve({organizationId:scope.organizationId,result:{enabled:false}});
  });
  return {until};
 }
 it("scopes image links to the filtered account, never to a hidden selection",async()=>{
  const user=userEvent.setup();
  const connectionId="uc-00000000-0000-8000-8000-000000000058";
  imageFixture([row,{...row,connection:{...row.connection,connectionId,registration:{...row.connection.registration,connectionId,name:"Studio"}}}]);
  workspace("generation");
  const search=screen.getByRole("searchbox",{name:"查找当前服务"});
  await user.click(await screen.findByRole("button",{name:/OpenAI/}));
  await user.type(search,"Studio");
  expect(screen.getByRole("button",{name:/Studio/,pressed:true})).toBeVisible();
  const detail=within(screen.getByRole("article",{name:"图片生成详情"}));
  expect(detail.getByRole("link",{name:"查看所用连接"})).toHaveAttribute("href",base+"?section=providers&providerStep=detail&providerChannel="+connectionId+"&serviceType=generation");
  expect(detail.getByRole("link",{name:"查看使用条件"})).toHaveAttribute("href",base+"?setup=product-images&providerChannel="+connectionId+"&serviceType=generation");
  await user.type(search,"Unknown");
  expect(detail.queryByRole("link",{name:"查看所用连接"})).toBeNull();
 });
 it("distinguishes confirmed generation and an unknown secondary account from editing",async()=>{
  imageFixture();
  const generation=workspace("generation");
  await waitFor(()=>expect(state.request.mock.calls.some(c=>c[1]==="/platform-product-image-grsai")).toBe(true));
  const images=within(screen.getByRole("article",{name:"图片生成详情"}));
  expect(await within(images.getByRole("region",{name:"业务状态"})).findByText("已发布配置")).toBeVisible();
  expect(images.getByText(/gpt-image-2.5-flare/)).toBeVisible();
  expect(screen.getByRole("status")).toHaveTextContent(/部分已发布配置.*其余渠道待确认/);
  const id=row.connection.connectionId;
  expect(images.getByRole("link",{name:"查看所用连接"})).toHaveAttribute("href",base+"?section=providers&providerStep=detail&providerChannel="+id+"&serviceType=generation");
  generation.unmount();
  workspace("editing");
  const editing=within(screen.getByRole("article",{name:"图片编辑详情"}));
  expect(await editing.findByText(/gpt-image-2.5-flare.*不代表编辑价格/)).toBeVisible();
  expect(editing.getByText(/不单独开通企业权限/)).toBeVisible();
  expect(editing.getByRole("link",{name:"查看共用生图设置"})).toHaveAttribute("href",base+"?setup=product-images&providerChannel="+id+"&serviceType=editing");
  expect(editing.queryByText("已发布配置")).toBeNull();
  expect(screen.getByRole("status")).toHaveTextContent("部分生图渠道的发布状态暂未确认");
 });
 it("expires the current generation tariff and does not reuse its account for another member",async()=>{
  const {until}=imageFixture();
  const q=new QueryClient();
  workspace("generation",q);
  const images=within(screen.getByRole("article",{name:"图片生成详情"}));
  expect(await images.findByText("已发布配置")).toBeVisible();
  const key=["model-services",scope,"prices","operator-member"];
  act(()=>{q.setQueryData(key,q.getQueryData(key),{updatedAt:Date.parse(until)});});
  expect(await images.findByText("缺参考价")).toBeVisible();
  expect(screen.getByRole("status")).toHaveTextContent("部分生图渠道的发布状态暂未确认");
  state.request.mockRejectedValue(new ModelRouteError("FORBIDDEN",403));
  workspace("vision",q,"other-member");
  const vision=within(screen.getByRole("article",{name:"看图理解详情"}));
  await waitFor(()=>expect(vision.getAllByText("状态待确认").length).toBeGreaterThan(0));
  expect(vision.queryByText("OpenAI")).toBeNull();
  expect(vision.queryByRole("link",{name:"查看所用连接"})).toBeNull();
 });
 it("checks the exact account for both a candidate and a published image analysis price",()=>{
  const connectionId="uc-00000000-0000-8000-8000-000000000002";
  const bailian={...row,connection:{...row.connection,connectionId,provider:"bailian",channel:"bailian-responses",region:"cn-beijing",
   baseUrl:"https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
   registration:{...row.connection.registration,connectionId,template:"bailian-responses-v1" as const,name:"百炼"}}};
  const grsai={...bailian,connection:{...bailian.connection,provider:"grsai",channel:"grsai-responses",region:"global",baseUrl:"https://grsaiapi.com/v1",
   registration:{...bailian.connection.registration,template:"grsai-responses-v1" as const,name:"GRSai"}}};
  const off={enabled:false as const},on={enabled:true as const,connectionId,priceId:price.id,deadlineSeconds:40};
  const stage=(account:typeof bailian|typeof grsai|typeof row,prices:PriceInput["prices"],policy:typeof off|typeof on,at=now)=>
   platformImageServiceEntry("vision","planning",account,{prices,fx:[]},policy,at).lines;
  for(const other of [bailian,grsai]){
   expect(stage(other,[price],off)[1].status).toBe("缺参考价");
   expect(stage(other,[{...price,platformConnectionId:connectionId}],on)[1].status).toBe("缺参考价");
  }
  const qwen:typeof price={...price,provider:"qwen",channel:"bailian-product-vision",region:"cn-beijing",currency:"CNY",
   model:"qwen3.8-flash",platformConnectionId:connectionId,rates:{...price.rates,cachedInputText:1}};
  expect(stage(bailian,[qwen],off)[1].status).toBe("未设默认");
  expect(stage(bailian,[qwen],on)[2].status).toBe("已发布配置");
  expect(stage(bailian,[{...qwen,platformConnectionId:row.connection.connectionId}],on)[1].status).toBe("缺参考价");
  expect(stage(bailian,[qwen],on,Date.parse(effectiveUntil))[1].status).toBe("缺参考价");
 });
 it("will not promote a different account, expired tariff, missing FX or generation policy to verified editing",()=>{
  const policy={enabled:true as const,connectionId:row.connection.connectionId,priceId:price.id,deadlineSeconds:30};
  const active=platformImageServiceEntry("vision","planning",row,{prices:[price],fx},policy,now);
  expect(active.lines[2].status).toBe("已发布配置");
  expect(active.lines[1].text).toContain("USD");
  for(const result of [
   platformImageServiceEntry("vision","planning",row,{prices:[price],fx:[]},policy,now),
   platformImageServiceEntry("vision","planning",row,{prices:[price],fx},policy,Date.parse(effectiveUntil)),
   platformImageServiceEntry("vision","planning",row,{prices:[price],fx},{...policy,connectionId:"another"},now),
  ])expect(result.lines[2].status).toBe("暂不可用");
  const edit=platformImageServiceEntry("editing","openai",row,{prices:[],fx},policy,now);
  expect(edit.lines[0].status).toBe("沿用生图连接");
  expect(edit.lines[1].status).toBe("编辑待核对");
  expect(edit.lines[2].status).not.toBe("已发布配置");
 });
 it("keeps a manual GRSai account out of the OpenAI default and never labels a generation tariff an edit price",()=>{
  const id="uc-00000000-0000-8000-8000-000000000054";
  const grsai={...row,connection:{...row.connection,connectionId:id,provider:"grsai",channel:"grsai-platform-product-image",region:"cn",
   baseUrl:"https://grsai.dakka.com.cn",registration:{...row.connection.registration,connectionId:id,name:"手动生图甲",template:"platform-grsai-product-image-v1" as const}}};
  const gener=platformImageServiceEntry("generation","grsai",grsai,{prices:[],fx:[]},{enabled:false},now);
  expect(gener.lines[1].title).toBe("可选型号与参考价");
  expect(gener.lines[2].action?.href).toBe(base+"?setup=product-images&providerChannel="+id+"&imageService=grsai&serviceType=generation");
  const valid={...price,model:"gpt-image-2.5-flare-2026-09-08",serviceType:"image-sync",usageVersion:"reference-images-totals-v1" as const,
   image:{width:1024 as const,height:1024 as const,quality:"auto" as const,referenceEstimate:{inputTokens:1,outputTokens:1,operationScope:"product-image-effects-v1" as const,
   size:"1024x1024" as const,quality:"auto" as const,allowAutoSize:true as const,maximumPromptBytes:5,maximumReferenceImages:1,maximumReferenceBytes:5,maximumReferencePixels:5}}};
  const policy={enabled:true as const,connectionId:row.connection.connectionId,priceId:valid.id,deadlineSeconds:20};
  const editor=platformImageServiceEntry("editing","openai",row,{prices:[valid],fx},policy,now);
  expect(editor.lines[1].text).toContain("不代表编辑价格");
  expect(editor.lines[1].status).toBe("编辑待核对");
  expect(editor.lines[2].status).not.toBe("已发布配置");
 });
 it.each([{actorId:"other"},{memberId:"former"},{organizationId:"other-org"}])("rejects mismatched search status %j and preserves distinct search destinations",async mismatch=>{
  state.request.mockImplementation((_s,path)=>Promise.resolve({organizationId:scope.organizationId,actorId:scope.userId,memberId:"operator-member",...mismatch,
   result:path.endsWith("-key")?{enabled:true,keyPresent:true}:{published:true,totalLimit:99}}));
  workspace("search");
  const search=within(screen.getByRole("region",{name:"搜索服务"}));
  expect(await search.findByText("状态待确认")).toBeVisible();
  expect(screen.queryByText("已发布配置")).not.toBeInTheDocument();
  expect(search.getByRole("link",{name:"查看搜索账号"})).toHaveAttribute("href",base+"?section=providers&providerStep=brave-search&serviceType=search");
  expect(screen.getByRole("link",{name:"查看用量设置"})).toHaveAttribute("href",base+"?section=search&serviceType=search");
  expect(state.request.mock.calls.every(c=>c[3]?.method===undefined)).toBe(true);
 });
});
