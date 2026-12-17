import {beforeEach,describe,expect,it,vi} from "vitest";
import {act,render,screen,within,waitFor} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {PlatformSettingsOverview,platformImageOverviewState} from "./platform-settings-overview";
import {ModelSettingsSidebar} from "./model-settings-sidebar";
import {ModelRouteError} from "@/lib/api/model-route-pricing";
import {type z} from "zod";
import {platformChannelList} from "@/lib/contracts/platform-model-channels";
import {type PriceInput} from "@/lib/contracts/model-route-pricing";

const state=vi.hoisted(()=>({request:vi.fn(),query:""}));
vi.mock("next/navigation",()=>({useSearchParams:()=>new URLSearchParams(state.query)}));
vi.mock("@/lib/api/model-route-pricing",async orig=>({...await orig<object>(),modelRouteRequest:state.request}));
const scope={organizationId:"operator-org",userId:"operator"};
const row={
 revision:"NONE",connection:{organizationId:"platform-model-channel-owner",connectionId:"uc-00000000-0000-8000-8000-000000000001",
 channel:"openai-direct",provider:"openai",region:"global",account:"fixture",baseUrl:"https://api.openai.com/v1",
 revision:"1",enabled:true,keyPresent:true,models:[],registration:{organizationId:"platform-model-channel-owner",
 connectionId:"uc-00000000-0000-8000-8000-000000000001",template:"openai-mini-v1",name:"OpenAI",revision:"1"}},
} satisfies z.infer<typeof platformChannelList>["channels"][number];
const now=Date.parse("2026-12-17T00:00:00Z"), effectiveFrom="2026-12-16T00:00:00Z",effectiveUntil="2026-12-18T00:00:00Z";
const price:PriceInput["prices"][number]={id:"vision",provider:"openai",channel:"openai-direct",region:"global",
 model:"gpt-5.4-mini-2026-03-17",serviceType:"standard-sync",usageVersion:"openai-text-v1",currency:"USD",
 rates:{inputText:1,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:1,outputImage:0},
 sourceUrl:"https://developers.openai.com/api/docs/models/gpt-5.4-mini",verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil};
const fx:PriceInput["fx"]=[{currency:"USD",rateDate:"2026-12-16",cnyMicrosPerCurrencyUnit:7_000_000,
 sourceUrl:"https://example.com/test",verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil}];
const base="/workbench/account/organization/platform-models";
beforeEach(()=>{vi.resetAllMocks();state.query=""});
describe("one platform settings",()=>{
 it("keeps one navigation group, canonical link and directly reachable service areas",()=>{
  state.query="setup=product-images";
  render(<ModelSettingsSidebar platform label="平台设置导航" permissions={["listingkit.platform_admin"]}/>);
  const nav=within(screen.getByRole("navigation",{name:"平台设置导航"}));
  expect(nav.getAllByText("平台设置")).toHaveLength(1);
  expect(nav.queryByText("平台管理")).not.toBeInTheDocument();
  expect(nav.getByRole("link",{name:"服务总览"})).toHaveAttribute("href",base);
  expect(nav.getByRole("link",{name:"生图与图片编辑"})).toHaveAttribute("aria-current","page");
  expect(nav.getByRole("link",{name:"提供方模型"})).toHaveAttribute("href",base+"?section=providers");
  expect(nav.getByRole("link",{name:"返回企业视角"})).toHaveAttribute("href","/workbench/account/organization/model-route-pricing");
 });
 it("selects the overview for the retired area and exposes no duplicate approval navigation",()=>{
  state.query="section=chat-features";
  render(<ModelSettingsSidebar platform label="平台设置导航" permissions={["listingkit.platform_admin"]}/>);
  const nav=within(screen.getByRole("navigation",{name:"平台设置导航"}));
  expect(nav.getByRole("link",{name:"服务总览"})).toHaveAttribute("aria-current","page");
  expect(nav.queryByRole("link",{name:"Chat 专项能力开通"})).not.toBeInTheDocument();
  expect(nav.getByRole("link",{name:"提供方模型"})).toBeVisible();
 });
 it("only calls read APIs and distinguishes connected missing prices, unavailable, and search not enabled",async()=>{
  state.request.mockImplementation((_scope,path)=>{
   if(path==="/platform-channels")return Promise.resolve({organizationId:scope.organizationId,channels:[row]});
   if(path==="/platform-prices")return Promise.resolve({revision:null});
   if(path.startsWith("/platform-product-image"))return Promise.resolve({organizationId:scope.organizationId,result:{enabled:false}});
   if(path.startsWith("/search/"))return Promise.reject(new ModelRouteError("SEARCH_NOT_ENABLED",503));
   return Promise.reject(new ModelRouteError("FORBIDDEN",403));
  });
  const q=new QueryClient();
  render(<QueryClientProvider client={q}><PlatformSettingsOverview scope={scope} member="operator-member"/></QueryClientProvider>);
  const overview=within(screen.getByRole("region",{name:"平台服务总览"}));
  expect(await overview.findByRole("link",{name:/看图分析.*缺参考价/})).toHaveAttribute("href",base+"?section=multimodal");
  expect(await overview.findByRole("link",{name:/生图与图片编辑.*缺参考价/})).toHaveAttribute("href",base+"?setup=product-images");
  expect(await overview.findByRole("link",{name:/联网搜索.*未开通/})).toBeVisible();
  expect(overview.queryByRole("link",{name:/Chat 专项能力开通/})).not.toBeInTheDocument();
  expect(state.request.mock.calls.some(c=>/platform-store-route-choice|platform-acquisition-title/.test(c[1]))).toBe(false);
  expect(state.request.mock.calls.every(c=>c[3]?.method===undefined)).toBe(true);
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
  const overview=within(screen.getByRole("region",{name:"平台服务总览"}));
  expect(overview.queryByRole("link",{name:/提供方模型.*个渠道/})).not.toBeInTheDocument();
  expect(await overview.findByRole("link",{name:/参考价格与汇率.*有参考价 · 待补汇率/})).toBeVisible();
  expect(await overview.findByRole("link",{name:/提供方模型.*状态待确认/})).toBeVisible();
  expect(overview.queryByText("已配置")).not.toBeInTheDocument();
 });
 it("evaluates price periods at the latest price snapshot across refreshes",async()=>{
  const q=new QueryClient();
  const member="operator-member",key=["model-services",scope,"prices",member];
  const active={...price,effectiveFrom:"2020-01-01T00:00:00Z",effectiveUntil:"2100-01-01T00:00:00Z"};
  const result={revision:{payload:{platformPrices:{prices:[active],fx:[]}}}};
  state.request.mockImplementation((_scope,path)=>path==="/platform-prices"?Promise.resolve(result):
   Promise.reject(new ModelRouteError("FORBIDDEN",403)));
  render(<QueryClientProvider client={q}><PlatformSettingsOverview scope={scope} member={member}/></QueryClientProvider>);
  const overview=within(screen.getByRole("region",{name:"平台服务总览"}));
  expect(await overview.findByRole("link",{name:/参考价格与汇率.*有参考价 · 待补汇率/})).toBeVisible();
  act(()=>{q.setQueryData(key,result,{updatedAt:Date.parse(active.effectiveUntil)});});
  expect(await overview.findByRole("link",{name:/参考价格与汇率.*未配置/})).toBeVisible();
 });
 it("keeps unknown when another image service failed to load",async()=>{
  const q=new QueryClient();
  const from="2020-01-01T00:00:00Z",until="2035-01-01T00:00:00Z";
  const imagePrice:PriceInput["prices"][number]={...price,model:"gpt-image-2.5-flare-2026-09-08",
   serviceType:"image-sync",usageVersion:"reference-images-totals-v1",effectiveFrom:from,effectiveUntil:until,
   image:{width:1024,height:1024,quality:"auto",referenceEstimate:{inputTokens:100,outputTokens:100,operationScope:"product-image-effects-v1",
    size:"1024x1024",quality:"auto",allowAutoSize:true,maximumPromptBytes:100,maximumReferenceImages:1,
    maximumReferenceBytes:100,maximumReferencePixels:100}}};
  state.request.mockImplementation((_scope,path)=>{
   if(path==="/platform-channels")return Promise.resolve({organizationId:scope.organizationId,channels:[row]});
   if(path==="/platform-prices")return Promise.resolve({revision:{payload:{platformPrices:{prices:[imagePrice],fx:[{...fx[0],effectiveFrom:from,effectiveUntil:until}]}}}});
   if(path==="/platform-product-image-grsai")return Promise.reject(new ModelRouteError("FORBIDDEN",403));
   if(path==="/platform-product-image-default")return Promise.resolve({organizationId:scope.organizationId,
    result:{enabled:true,connectionId:row.connection.connectionId,priceId:price.id,deadlineSeconds:30}});
   return Promise.resolve({organizationId:scope.organizationId,result:{enabled:false}});
  });
  render(<QueryClientProvider client={q}><PlatformSettingsOverview scope={scope} member="operator-member"/></QueryClientProvider>);
  const overview=within(screen.getByRole("region",{name:"平台服务总览"}));
  await waitFor(()=>expect(state.request.mock.calls.some(c=>c[1]==="/platform-product-image-grsai")).toBe(true));
  expect(await overview.findByRole("link",{name:/生图与图片编辑.*部分已发布 · 状态待确认/})).toBeVisible();
 });
 it("checks the exact account for both a candidate and a published image analysis price",()=>{
  const connectionId="uc-00000000-0000-8000-8000-000000000002";
  const bailian={...row,connection:{...row.connection,connectionId,provider:"bailian",channel:"bailian-responses",region:"cn-beijing",
   baseUrl:"https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
   registration:{...row.connection.registration,connectionId,template:"bailian-responses-v1" as const,name:"百炼"}}};
  const grsai={...bailian,connection:{...bailian.connection,provider:"grsai",channel:"grsai-responses",region:"global",baseUrl:"https://grsaiapi.com/v1",
   registration:{...bailian.connection.registration,template:"grsai-responses-v1" as const,name:"GRSai"}}};
  const off={policy:{enabled:false as const},mode:"planning" as const};
  const on={policy:{enabled:true as const,connectionId,priceId:price.id,deadlineSeconds:40},mode:"planning" as const};
  for(const other of [bailian,grsai]){
   expect(platformImageOverviewState([other],[price],fx,now,[off]).label).toBe("已配连接 · 缺参考价");
   expect(platformImageOverviewState([other],[{...price,platformConnectionId:connectionId}],fx,now,[off]).label).toBe("已配连接 · 缺参考价");
   expect(platformImageOverviewState([row,other],[price],fx,now,[on]).label).toBe("已配连接 · 缺参考价");
  }
  const qwen:typeof price={...price,provider:"qwen",channel:"bailian-product-vision",region:"cn-beijing",currency:"CNY",
   model:"qwen3.8-flash",platformConnectionId:connectionId,rates:{...price.rates,cachedInputText:1}};
  expect(platformImageOverviewState([bailian],[qwen],[],now,[off]).label).toBe("已配连接 · 未设默认");
  expect(platformImageOverviewState([row,bailian],[qwen],[],now,[on]).label).toBe("已发布配置");
  expect(platformImageOverviewState([bailian],[{...qwen,platformConnectionId:row.connection.connectionId}],[],now,[off]).label).toBe("已配连接 · 缺参考价");
  expect(platformImageOverviewState([bailian],[qwen],[],Date.parse(effectiveUntil),[on]).label).toBe("已配连接 · 缺参考价");
 });
 it("does not equate a key, expired tariff or saved default with enabled",()=>{
  const off={policy:{enabled:false as const},mode:"planning" as const};
  const on={policy:{enabled:true as const,connectionId:row.connection.connectionId,priceId:price.id,deadlineSeconds:30},mode:"planning" as const};
  expect(platformImageOverviewState([row],[],[],now,[off]).label).toBe("已配连接 · 缺参考价");
  expect(platformImageOverviewState([row],[price],fx,now,[off]).label).toBe("已配连接 · 未设默认");
  expect(platformImageOverviewState([row],[price],[],now,[on]).label).toBe("已配连接 · 待补汇率");
  expect(platformImageOverviewState([row],[price],fx,now,[on]).label).toBe("已发布配置");
  expect(platformImageOverviewState([row],[price],fx,Date.parse(effectiveUntil),[on]).label).toBe("已配连接 · 缺参考价");
 });
});
