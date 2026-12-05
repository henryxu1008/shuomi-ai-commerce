import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,expect,it,vi} from "vitest";
import MineRoute from "@/app/workbench/services/mine/page";
import {ecoRequest} from "@/lib/api/ecoservices";
const context=vi.hoisted(()=>({user:{id:"actor"},effectiveOrganization:{id:"org"},permissions:["workbench.ecoservices.read","workbench.ecoservices.manage"]}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>context}));
vi.mock("@/lib/server/ecoservices-availability",()=>({isEcoservicesAvailable:()=>true,isEcoservicesNonPaymentOnly:()=>false}));
vi.mock("@/lib/api/ecoservices",async original=>({...await original<object>(),ecoRequest:vi.fn()}));
afterEach(()=>{cleanup();vi.clearAllMocks()});
it.each([["provider",true,"provider"],["provider",false,"buyer"],[undefined,true,"buyer"],["invalid",true,"buyer"]] as const)("resolves side=%s with management=%s to %s",async(side,manage,expected)=>{
 context.permissions=["workbench.ecoservices.read",...(manage?["workbench.ecoservices.manage"]:[])];vi.mocked(ecoRequest).mockResolvedValue({requests:[],total:"0"});
 const child=await MineRoute({searchParams:Promise.resolve({side})});const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 render(<QueryClientProvider client={client}>{child}</QueryClientProvider>);
 await waitFor(()=>expect(vi.mocked(ecoRequest).mock.calls.some(([,path])=>new URL(path,"https://test.invalid").searchParams.get("side")===expected)).toBe(true));
 expect(screen.getByLabelText("当前身份")).toHaveValue(expected);client.clear();
});

it("searches by service number while preserving the provider view", async () => {
 context.permissions=["workbench.ecoservices.read","workbench.ecoservices.manage"];
 vi.mocked(ecoRequest).mockResolvedValue({requests:[],total:"0"});
 const child=await MineRoute({searchParams:Promise.resolve({side:"provider"})});
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 render(<QueryClientProvider client={client}>{child}</QueryClientProvider>);
 const search=screen.getByRole("searchbox",{name:"服务名称或编号"});
 fireEvent.change(search,{target:{value:"商".repeat(67)}});
 expect(search).toHaveAccessibleDescription("搜索内容太长，请缩短后再试。");
 expect(screen.getByRole("button",{name:"查询"})).toBeDisabled();
 fireEvent.change(search,{target:{value:" SV-01 "}});
 expect(vi.mocked(ecoRequest).mock.calls.every(([,path])=>!path.includes("search="))).toBe(true);
 fireEvent.click(screen.getByRole("button",{name:"查询"}));
 await screen.findByRole("heading",{name:"暂无符合条件的服务"});
 expect(Object.fromEntries(new URL(vi.mocked(ecoRequest).mock.lastCall![1],"https://test.invalid").searchParams))
  .toEqual({page:"1",pageSize:"20",side:"provider",search:"SV-01"});
 fireEvent.click(screen.getByRole("button",{name:"重置筛选"}));
 expect(await screen.findByRole("heading",{name:"暂无服务记录"})).toBeVisible();
 expect(screen.getByLabelText("当前身份")).toHaveValue("provider");
 client.clear();
});
