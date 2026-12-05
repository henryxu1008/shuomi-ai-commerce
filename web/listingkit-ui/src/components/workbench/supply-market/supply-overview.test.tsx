import {cleanup,render,screen,waitFor} from "@testing-library/react";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import ListingPage from "@/app/workbench/supply/page";

const fixture=vi.hoisted(()=>({redirect:vi.fn(),read:vi.fn(),context:{user:{id:"user-a"},effectiveOrganization:{id:"org-a"},permissions:[] as string[],isLoading:false,isSwitching:false,selectionRequired:false,error:null,blockingError:null}}));
vi.mock("next/navigation",()=>({redirect:fixture.redirect}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>fixture.context}));
vi.mock("@/lib/api/supply-market",async importOriginal=>({...await importOriginal<typeof import("@/lib/api/supply-market")>(),readApplicationOverview:fixture.read}));
beforeEach(()=>{
 fixture.redirect.mockReset().mockImplementation(()=>{throw new Error("unexpected supply redirect")});
 fixture.read.mockReset().mockResolvedValue({eligibleProducts:22,reviewing:7,supplementRequired:3,approved:9,products:[]});
 fixture.context.isSwitching=false;
 fixture.context.permissions=["workbench.supply-market.read","workbench.supply-market.apply","workbench.collection.read","workbench.collection.manage"];
 for(const flag of ["LISTINGKIT_PRODUCT_ACQUISITION_ENABLED","LISTINGKIT_SUPPLY_MARKET_ENABLED","LISTINGKIT_SUPPLY_CHAIN_ENABLED","LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED","LISTINGKIT_ACQUISITION_PLANS_ENABLED"])vi.stubEnv(flag,"true");
});
afterEach(()=>{cleanup();vi.unstubAllEnvs()});
function renderPage(){const client=new QueryClient({defaultOptions:{queries:{retry:false}}});return {...render(<QueryClientProvider client={client}><ListingPage/></QueryClientProvider>),client}}

it("opens the four sourcing paths from the Supply Market overview",()=>{
 renderPage();
 expect(fixture.redirect).not.toHaveBeenCalled();
 expect(screen.getByRole("heading",{level:1,name:"发现优质货源，连接多元供货渠道"})).toBeVisible();
 const guide=screen.getByRole("list",{name:"供应市场使用流程"});
 const destinations=screen.getByRole("navigation",{name:"供应市场入口"});
 expect(guide.compareDocumentPosition(destinations) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
 const steps=Array.from(guide.children);
 expect(steps.map(step=>step.querySelector("h2")?.textContent)).toEqual(["发现货源","筛选商品","货盘对接","优选合作"]);
 for(const [name,path] of [
  ["浏览硕米自营","official"],["浏览硕米优选","selected"],["查看货盘集成","catalogs"],["查看优选申请","applications"],
 ])expect(screen.getByRole("link",{name})).toHaveAttribute("href","/workbench/supply/"+path);
 expect(screen.queryByRole("heading",{name:"商品刊登"})).not.toBeInTheDocument();
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});
it("uses the existing application facts and keeps a verified zero visible",async()=>{
 fixture.read.mockResolvedValue({eligibleProducts:0,reviewing:7,supplementRequired:3,approved:9,products:[]});
 renderPage();
 await waitFor(()=>expect(screen.getByLabelText("审核中数量")).toHaveTextContent("7"));
 expect(screen.getByLabelText("可申请商品数量")).toHaveTextContent("0");
 expect(screen.getByLabelText("需补充资料数量")).toHaveTextContent("3");
 expect(screen.getByLabelText("已通过数量")).toHaveTextContent("9");
 for(const label of ["商品总数","待完善","可刊登","官方接入货盘","可选商品","待提交"])expect(screen.queryByLabelText(label+"数量")).not.toBeInTheDocument();
 expect(fixture.read).toHaveBeenCalledWith({userId:"user-a",organizationId:"org-a"},expect.any(AbortSignal));
});
it("retains the introduction while disconnected cards expose no fake usable links",()=>{
 for(const flag of ["LISTINGKIT_PRODUCT_ACQUISITION_ENABLED","LISTINGKIT_SUPPLY_MARKET_ENABLED","LISTINGKIT_SUPPLY_CHAIN_ENABLED","LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED","LISTINGKIT_ACQUISITION_PLANS_ENABLED"])vi.stubEnv(flag,"false");
 renderPage();
 expect(screen.getByRole("heading",{level:1,name:"发现优质货源，连接多元供货渠道"})).toBeVisible();
 expect(screen.getByText("供应市场暂未开放")).toBeVisible();
 expect(screen.queryByRole("link",{name:/浏览硕米|查看货盘集成|查看优选申请/})).not.toBeInTheDocument();
 expect(fixture.read).not.toHaveBeenCalled();
});
it("hides the old enterprise summary as soon as an enterprise switch begins",async()=>{
 const view=renderPage();await waitFor(()=>expect(screen.getByLabelText("审核中数量")).toHaveTextContent("7"));
 fixture.context.isSwitching=true;
 view.rerender(<QueryClientProvider client={view.client}><ListingPage/></QueryClientProvider>);
 expect(screen.getByText("正在确认当前企业")).toBeVisible();
 expect(screen.queryByLabelText("审核中数量")).not.toBeInTheDocument();
 expect(screen.queryByRole("link",{name:"浏览硕米自营"})).not.toBeInTheDocument();
});
it("does not show working browse links or read metrics without the current enterprise permission",()=>{
 fixture.context.permissions=[];
 renderPage();
 expect(screen.getByText("当前身份无权查看供应市场")).toBeVisible();
 expect(screen.queryByRole("link",{name:/浏览硕米|查看货盘集成|查看优选申请/})).not.toBeInTheDocument();
 expect(fixture.read).not.toHaveBeenCalled();
});
it.each(["workbench.supply-market.apply","workbench.collection.read","workbench.collection.manage"])(
 "opens application progress and skips the overview request without %s", permission=>{
  fixture.context.permissions=fixture.context.permissions.filter(value=>value!==permission);
  renderPage();
  expect(screen.getByRole("link",{name:"查看申请进度"})).toHaveAttribute("href","/workbench/supply/applications/progress");
  expect(screen.getByRole("link",{name:"浏览硕米自营"})).toBeVisible();
  expect(screen.queryByRole("heading",{name:"优选申请概况"})).not.toBeInTheDocument();
  expect(fixture.read).not.toHaveBeenCalled();
 }
);
it("shows a retryable error instead of inventing statistics",async()=>{
 fixture.read.mockRejectedValue(new Error("request failed"));
 renderPage();
 expect(await screen.findByRole("alert")).toHaveTextContent("供应市场暂时不可用");
 expect(screen.getByRole("button",{name:"重新读取"})).toBeVisible();
 expect(screen.queryByLabelText("审核中数量")).not.toBeInTheDocument();
 expect(screen.getByRole("link",{name:"查看优选申请"})).toBeVisible();
});
