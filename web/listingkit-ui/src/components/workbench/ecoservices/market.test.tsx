import {cleanup, fireEvent, render, screen, waitFor} from "@testing-library/react";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {afterEach, beforeEach, expect, it, vi} from "vitest";
import type {ReactNode} from "react";
import {ecoRequest, EcoservicesError, type EcoListing} from "@/lib/api/ecoservices";
import {EcoservicesMarket} from "./market";

const context = vi.hoisted(() => ({user:{id:"actor"},effectiveOrganization:{id:"org"},permissions:["workbench.ecoservices.read","workbench.ecoservices.purchase"],isLoading:false,isSwitching:false,error:null,blockingError:null,registerOrganizationSwitchGuard:vi.fn(()=>()=>undefined)}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>context}));
vi.mock("@/components/workbench/resources/resource-dialog",()=>({ResourceDialog:({title,children}:{title:string;children:ReactNode})=><div role="dialog" aria-label={title}>{children}</div>}));
vi.mock("@/lib/api/ecoservices",async original=>({...await original<typeof import("@/lib/api/ecoservices")>(),ecoRequest:vi.fn()}));
let client: QueryClient;
beforeEach(()=>{
  localStorage.clear();
  context.permissions=["workbench.ecoservices.read","workbench.ecoservices.purchase"];
  client=new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}});
});
afterEach(()=>{cleanup();client.clear();vi.resetAllMocks();localStorage.clear();});
function mount(nonPaymentOnly=false){render(<QueryClientProvider client={client}><EcoservicesMarket nonPaymentOnly={nonPaymentOnly}/></QueryClientProvider>);}
const empty={listings:[],total:"0",counts:{COMPANY_REGISTRATION:0,TRADEMARK_REGISTRATION:0,STORE_OPENING:0,STORE_OPERATION:0}};

it("keeps four informational categories for an empty catalog without invented availability",async()=>{
  vi.mocked(ecoRequest).mockResolvedValue(empty);mount();
  expect(await screen.findByRole("heading",{name:"公司注册"})).toBeVisible();
  for(const name of ["商标注册","店铺开通服务","店铺代运营"])expect(screen.getByRole("heading",{name})).toBeVisible();
  expect(screen.getAllByRole("button",{name:"暂无已发布服务"})).toHaveLength(4);
  for(const button of screen.getAllByRole("button",{name:"暂无已发布服务"}))expect(button).toBeDisabled();
  expect(screen.getByRole("button",{name:"全部服务 0"})).toHaveAttribute("aria-pressed","true");
  expect(screen.queryByRole("button",{name:/查看详情/})).not.toBeInTheDocument();
  expect(screen.queryByText(/¥/)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button",{name:"店铺服务 0"}));
  await waitFor(()=>expect(screen.getAllByRole("button",{name:"暂无已发布服务"})).toHaveLength(2));
  expect(screen.queryByRole("heading",{name:"公司注册"})).not.toBeInTheDocument();
  expect(vi.mocked(ecoRequest).mock.calls.every(call=>!call[3]?.method)).toBe(true);
});

it("keeps published listing facts and disables purchase in nonpayment mode",async()=>{
  const listing:EcoListing={id:"4841d296-ef14-4c16-8d25-a7667e534feb",providerName:"实际服务商",category:"COMPANY_REGISTRATION",title:"实际公司注册方案",description:"实际交付范围",items:["实际事项"],regions:["中国"],platforms:[],priceMinor:"12345",deliveryDays:7,state:"PUBLISHED",version:"1"};
  vi.mocked(ecoRequest).mockResolvedValue({...empty,listings:[listing],total:"1",counts:{...empty.counts,COMPANY_REGISTRATION:1}});mount(true);
  expect(await screen.findByRole("heading",{name:listing.title})).toBeVisible();
  expect(screen.getByText("实际服务商 · ¥123.45起")).toBeVisible();
  expect(screen.queryByText("服务类型介绍")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button",{name:/查看详情/}));
  expect(screen.getByRole("dialog",{name:listing.title})).toBeVisible();
  expect(screen.getByRole("button",{name:"提交需求"})).toBeDisabled();
});

it("does not present informational cards as a successful catalog read on errors or denial",async()=>{
  vi.mocked(ecoRequest).mockRejectedValue(new EcoservicesError("ECOSERVICES_UNAVAILABLE",503));mount();
  await screen.findByRole("alert");
  expect(screen.queryByRole("heading",{name:"公司注册"})).not.toBeInTheDocument();
  cleanup();client.clear();vi.mocked(ecoRequest).mockClear();context.permissions=[];mount();
  expect(screen.getByRole("heading",{name:"当前身份没有服务市场读取权限"})).toBeVisible();
  expect(vi.mocked(ecoRequest)).not.toHaveBeenCalled();
});

it("searches the published catalog through its read endpoint and distinguishes no matches from an empty catalog", async () => {
  vi.mocked(ecoRequest).mockResolvedValue(empty);
  mount();
  await screen.findByRole("heading", { name: "公司注册" });
  fireEvent.click(screen.getByRole("button", { name: "企业服务 0" }));
  fireEvent.change(screen.getByRole("searchbox", { name: "搜索服务名称" }), { target: { value: " 商标 " } });
  expect(vi.mocked(ecoRequest).mock.calls.every(([, path]) => !path.includes("search="))).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "搜索" }));
  expect(await screen.findByRole("heading", { name: "未找到符合条件的服务" })).toBeVisible();
  expect(screen.queryByText("服务类型介绍")).not.toBeInTheDocument();
  const path = new URL(vi.mocked(ecoRequest).mock.lastCall![1], "https://test.invalid");
  expect(Object.fromEntries(path.searchParams)).toEqual({ page: "1", pageSize: "20", group: "enterprise", search: "商标" });
  fireEvent.click(screen.getByRole("button", { name: "重置" }));
  expect(await screen.findByRole("heading", { name: "店铺代运营" })).toBeVisible();
  expect(screen.getByRole("searchbox", { name: "搜索服务名称" })).toHaveValue("");
});

it("explains an overlong Chinese search before requesting the catalog and clears the error on reset", async () => {
  vi.mocked(ecoRequest).mockResolvedValue(empty);
  mount();
  await screen.findByRole("heading", { name: "公司注册" });
  const input = screen.getByRole("searchbox", { name: "搜索服务名称" });
  const form = screen.getByRole("search", { name: "查找已发布服务" });
  fireEvent.change(input, { target: { value: "商".repeat(67) } });
  expect(input).toHaveAccessibleDescription("搜索内容太长，请缩短后再试。");
  fireEvent.submit(form);
  expect(vi.mocked(ecoRequest).mock.calls.every(([, path]) => !path.includes("search="))).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "重置" }));
  expect(input).not.toHaveAttribute("aria-invalid");
  expect(screen.getByRole("button", { name: "搜索" })).toBeEnabled();
});


const listing:EcoListing={id:"4841d296-ef14-4c16-8d25-a7667e534feb",providerName:"实际服务商",category:"COMPANY_REGISTRATION",title:"公司注册方案甲",description:"实际交付范围",items:["实际事项"],regions:["中国"],platforms:[],priceMinor:"12345",deliveryDays:7,state:"PUBLISHED",version:"1"};
const other={...listing,id:"22222222-2222-4222-8222-222222222222",title:"方案乙"};
async function loseRequest(){
  Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async(_name:string,_options:unknown,run:(lock:unknown)=>unknown)=>run({})}});
  vi.mocked(ecoRequest).mockImplementation(async(_scope,_path,_schema,init)=>{
    if(init?.method==="POST")throw new EcoservicesError("OUTCOME_UNKNOWN",503);
    return {...empty,listings:[listing,other],total:"2"};
  });
  mount();
  await screen.findByRole("heading",{name:listing.title});
  fireEvent.click(screen.getAllByRole("button",{name:/查看详情/})[0]);
  fireEvent.change(screen.getByLabelText("具体需求"),{target:{value:"只办理甲公司的登记"}});
  fireEvent.click(screen.getByRole("button",{name:"提交需求"}));
  await waitFor(()=>expect(vi.mocked(ecoRequest).mock.calls.filter(c=>c[3]?.method==="POST")).toHaveLength(1));
  cleanup();client.clear();
}
it("restores the original listing and exact request before retry, never from an unrelated service",async()=>{
  await loseRequest();mount();
  const retry=await screen.findByRole("button",{name:"重试原操作"});
  const notice=retry.closest('[role="status"]');
  expect(notice).toHaveTextContent(listing.title);
  expect(notice).toHaveTextContent("只办理甲公司的登记");
  expect(notice).toHaveTextContent(/可能.*提交/);
  fireEvent.click(screen.getAllByRole("button",{name:/查看详情/})[1]);
  expect(screen.getByRole("dialog",{name:"方案乙"})).not.toHaveTextContent("只办理甲公司的登记");
  expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
  cleanup();client.clear();mount();
  fireEvent.click(await screen.findByRole("button",{name:"重试原操作"}));
  const writes=()=>vi.mocked(ecoRequest).mock.calls.filter(c=>c[3]?.method==="POST");
  await waitFor(()=>expect(writes()).toHaveLength(2));
  const [first,second]=writes();
  expect(second[1]).toBe("catalog/"+listing.id+"/requests");
  expect(second[3]?.body).toBe(first[3]?.body);
  expect(new Headers(second[3]?.headers).get("Idempotency-Key")).toBe(new Headers(first[3]?.headers).get("Idempotency-Key"));
});
it.each(["permission","qualification only"])("keeps pending requests private under %s restrictions",async reason=>{
  await loseRequest();
  if(reason==="permission")context.permissions=["workbench.ecoservices.read"];
  mount(reason!=="permission");
  await screen.findByRole("heading",{name:listing.title});
  expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
  expect(document.body.textContent).not.toContain("只办理甲公司的登记");
  expect(localStorage.length).toBe(1);
});
it("does not recreate a settled request from a stale tab",async()=>{
  await loseRequest();mount();
  const retry=await screen.findByRole("button",{name:"重试原操作"});
  localStorage.clear();
  fireEvent.click(retry);
  await screen.findByText(/原操作记录已变化/);
  expect(vi.mocked(ecoRequest).mock.calls.filter(c=>c[3]?.method==="POST")).toHaveLength(1);
  expect(localStorage.length).toBe(0);
});

it("keeps the original pending command but stops offering it after an explicit refusal",async()=>{
  await loseRequest();mount();
  const retry=await screen.findByRole("button",{name:"重试原操作"});
  vi.mocked(ecoRequest).mockRejectedValueOnce(new EcoservicesError("ECOSERVICES_FORBIDDEN",403));
  fireEvent.click(retry);
  await screen.findByText(/当前身份没有这项操作权限/);
  expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
  expect(document.body.textContent).not.toContain("只办理甲公司的登记");
  expect(localStorage.length).toBe(1);
});
it("never offers a pending attachment to another listing or writes its contents to storage",async()=>{
  vi.mocked(ecoRequest).mockImplementation(async(_s,_p,_schema,init)=>{
    if(init?.method==="POST")throw new EcoservicesError("OUTCOME_UNKNOWN",503);
    return {...empty,listings:[listing,other],total:"2"};
  });
  mount();
  await screen.findByRole("heading",{name:listing.title});
  fireEvent.click(screen.getAllByRole("button",{name:/查看详情/})[0]);
  fireEvent.change(screen.getByLabelText(/私有材料/),{target:{files:[new File(["confidential"],"甲.txt")]}});
  expect((await screen.findByRole("button",{name:"重试原操作"})).closest('[role="status"]')).toHaveTextContent("甲.txt");
  cleanup();mount();
  await screen.findByRole("heading",{name:other.title});
  fireEvent.click(screen.getAllByRole("button",{name:/查看详情/})[1]);
  expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
  expect(document.body.textContent).not.toContain("甲.txt");
  expect(localStorage.length).toBe(0);
  cleanup();mount();
  fireEvent.click((await screen.findAllByRole("button",{name:/查看详情/}))[0]);
  fireEvent.click(await screen.findByRole("button",{name:"重试原操作"}));
  await waitFor(()=>expect(vi.mocked(ecoRequest).mock.calls.filter(c=>c[3]?.method==="POST")).toHaveLength(2));
});

it("finishes the same request on a successful retry instead of offering a second submission",async()=>{
  await loseRequest();mount();
  await screen.findByRole("button",{name:"重试原操作"});
  fireEvent.click(screen.getAllByRole("button",{name:/查看详情/})[0]);
  vi.mocked(ecoRequest).mockResolvedValueOnce({request:{id:other.id,listingId:listing.id,listingVersion:"1",title:listing.title,category:listing.category,description:"只办理甲公司的登记",fileIds:[],state:"REQUESTED",version:"1",acceptedDeliveryVersion:"0",financialHold:false,financialState:"",financialReason:"",createdAt:"2026-10-08T00:00:00Z",updatedAt:"2026-10-08T00:00:00Z",side:"buyer"}});
  fireEvent.click(screen.getByRole("button",{name:"重试原操作"}));
  await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
  expect(localStorage.length).toBe(0);
  expect(vi.mocked(ecoRequest).mock.calls.filter(c=>c[3]?.method==="POST")).toHaveLength(2);
});

it("does not reuse cached permission to offer a refused operation after reopening",async()=>{
  await loseRequest();mount();
  const retry=await screen.findByRole("button",{name:"重试原操作"});
  vi.mocked(ecoRequest).mockImplementation(async(_s,_p,_schema,init)=>{
    if(init?.method)throw new EcoservicesError("ECOSERVICES_FORBIDDEN",403);
    return new Promise<never>(()=>{});
  });
  fireEvent.click(retry);
  await screen.findByText(/当前身份没有这项操作权限/);
  cleanup();mount();
  expect(screen.queryByRole("button",{name:"重试原操作"})).toBeNull();
  expect(document.body.textContent).not.toContain("只办理甲公司的登记");
  expect(localStorage.length).toBe(1);
});
