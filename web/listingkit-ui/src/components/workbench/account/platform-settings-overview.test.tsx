import {beforeEach,describe,expect,it,vi} from "vitest";
import {act,render,screen,within,waitFor} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {PlatformServiceOverview,PlatformServiceTabs} from "./platform-service-types";
import {platformImageOverviewState} from "./platform-settings-overview";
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
 it("keeps only the two platform links and returns from an editor to its service",()=>{
  state.query="setup=product-images&serviceType=editing";
  render(<ModelSettingsSidebar platform label="平台设置导航" permissions={["listingkit.platform_admin"]}/>);
  const nav=within(screen.getByRole("navigation",{name:"平台设置导航"}));
  expect(nav.getAllByText("平台设置",{exact:true})).toHaveLength(1);
  expect(nav.queryByText("平台管理",{exact:true})).not.toBeInTheDocument();
  expect(nav.queryByText("服务设置")).not.toBeInTheDocument();
  expect(nav.getByRole("link",{name:"平台模型与服务"})).toHaveAttribute("href",base+"?serviceType=editing");
  expect(nav.getByRole("link",{name:"平台模型与服务"})).toHaveAttribute("aria-current","page");
  expect(nav.getByRole("link",{name:"提供方模型"})).toHaveAttribute("href",base+"?section=providers&serviceType=editing");
  expect(nav.getAllByRole("link")).toHaveLength(3);
 });
 it("provides five individually addressable service types without starting reads or writes",()=>{
  render(<PlatformServiceTabs kind="editing"/>);
  const nav=within(screen.getByRole("navigation",{name:"平台服务类型"}));
  expect(nav.getByRole("link",{name:"文本模型"})).toHaveAttribute("href",base);
  expect(nav.getByRole("link",{name:"看图理解"})).toHaveAttribute("href",base+"?serviceType=vision");
  expect(nav.getByRole("link",{name:"图片生成"})).toHaveAttribute("href",base+"?serviceType=generation");
  expect(nav.getByRole("link",{name:"图片编辑"})).toHaveAttribute("aria-current","page");
  expect(nav.getByRole("link",{name:"联网搜索"})).toHaveAttribute("href",base+"?serviceType=search");
  expect(state.request).not.toHaveBeenCalled();
 });
 function mountService(kind: "vision"|"generation"|"editing"|"search", q=new QueryClient(), member="operator-member"){
  return render(<QueryClientProvider client={q}><PlatformServiceOverview scope={scope} kind={kind} member={member} disabled={false}/></QueryClientProvider>);
 }
 const from="2020-01-01T00:00:00Z",until="2035-01-01T00:00:00Z";
 const imagePrice:PriceInput["prices"][number]={...price,model:"gpt-image-2.5-flare-2026-09-08",serviceType:"image-sync",
  usageVersion:"reference-images-totals-v1",effectiveFrom:from,effectiveUntil:until,
  image:{width:1024,height:1024,quality:"auto",referenceEstimate:{inputTokens:100,outputTokens:100,operationScope:"product-image-effects-v1",
   size:"1024x1024",quality:"auto",allowAutoSize:true,maximumPromptBytes:100,maximumReferenceImages:1,maximumReferenceBytes:100,maximumReferencePixels:100}}};
 const defaults={enabled:true,connectionId:row.connection.connectionId,priceId:imagePrice.id,deadlineSeconds:30};
 function readImage(_scope:unknown,path:string,options?:RequestInit){
  expect(options?.method).toBeUndefined();
  if(path==="/platform-channels")return Promise.resolve({organizationId:scope.organizationId,channels:[row]});
  if(path==="/platform-prices")return Promise.resolve({revision:{payload:{platformPrices:{prices:[imagePrice],fx:[{...fx[0],effectiveFrom:from,effectiveUntil:until}]}}}});
  if(path==="/platform-product-image-grsai")return Promise.reject(new ModelRouteError("FORBIDDEN",403));
  return Promise.resolve({organizationId:scope.organizationId,result:path==="/platform-product-image-default"?defaults:{enabled:false}});
 }
 it("shows confirmed generation and an unknown secondary account without lending readiness to editing",async()=>{
  state.request.mockImplementation(readImage);
  const generation=mountService("generation");
  const detail=within(screen.getByRole("article",{name:"图片生成详情"}));
  expect(await detail.findByText("已发布配置")).toBeVisible();
  expect(await screen.findByText("部分已发布配置；其余渠道待确认。")).toBeVisible();
  const destination=base+"?setup=product-images&providerChannel="+row.connection.connectionId;
  expect(detail.getByRole("link",{name:"查看使用条件"})).toHaveAttribute("href",destination+"&serviceType=generation");
  expect(detail.getByRole("link",{name:"查看所用连接"})).toHaveAttribute("href",base+"?section=providers&providerStep=detail&providerChannel="+row.connection.connectionId+"&serviceType=generation");
  generation.unmount();
  mountService("editing");
  const editing=within(screen.getByRole("article",{name:"图片编辑详情"}));
  expect(await editing.findByText(/gpt-image-2.5-flare-2026-09-08.*不代表编辑价格/)).toBeVisible();
  expect(editing.getByText(/不单独开通企业权限/)).toBeVisible();
  expect(editing.getByRole("link",{name:"查看共用生图设置"})).toHaveAttribute("href",destination+"&serviceType=editing");
  expect(editing.queryByText("已发布配置")).toBeNull();
 });
 it("rechecks the current price window and never borrows another membership's connected accounts",async()=>{
  state.request.mockImplementation(readImage);
  const q=new QueryClient();
  mountService("generation",q);
  const detail=within(screen.getByRole("article",{name:"图片生成详情"}));
  expect(await detail.findByText("已发布配置")).toBeVisible();
  const key=["model-services",scope,"prices","operator-member"];
  act(()=>{q.setQueryData(key,q.getQueryData(key),{updatedAt:Date.parse(until)});});
  expect(await detail.findByText("缺参考价")).toBeVisible();
  state.request.mockImplementation((_scope,path)=>path==="/platform-channels"?Promise.reject(new ModelRouteError("FORBIDDEN",403)):readImage(_scope,path));
  const other=mountService("vision",q,"other-member");
  const vision=within(screen.getByRole("article",{name:"看图理解详情"}));
  await waitFor(()=>expect(vision.getAllByText("状态待确认").length).toBeGreaterThan(0));
  expect(vision.queryByText("OpenAI")).toBeNull();
  other.unmount();q.clear();
 });
 it("keeps the search account and usage editor distinct and rejects another member's receipt",async()=>{
  state.request.mockImplementation((_scope,path)=>{
   if(path==="/search/platform")return Promise.resolve({organizationId:scope.organizationId,actorId:scope.userId,memberId:"former",result:{published:true}});
   return Promise.resolve({organizationId:scope.organizationId,actorId:scope.userId,memberId:"former",result:{enabled:true,keyPresent:true}});
  });
  mountService("search");
  const search=within(screen.getByRole("article",{name:"联网搜索详情"}));
  await waitFor(()=>expect(search.getAllByText("状态待确认").length).toBeGreaterThan(0));
  expect(search.queryByText("已发布配置")).toBeNull();
  expect(search.getByRole("link",{name:"查看搜索账号"})).toHaveAttribute("href",base+"?section=providers&providerStep=brave-search&serviceType=search");
  expect(search.getByRole("link",{name:"查看用量设置"})).toHaveAttribute("href",base+"?section=search&serviceType=search");
  expect(state.request.mock.calls.every(c=>c[3]?.method===undefined)).toBe(true);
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
