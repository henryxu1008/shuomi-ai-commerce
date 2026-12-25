import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {cleanup,render,screen} from "@testing-library/react";
import {PODPreparationPage} from "./catalog";

const state=vi.hoisted(()=>({context:{user:{id:"user"},effectiveOrganization:{id:"org"},permissions:["workbench.supply-market.read","workbench.collection.read"],isLoading:false,isSwitching:false,error:null,blockingError:null}}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>state.context}));
beforeEach(()=>{state.context.permissions=["workbench.supply-market.read","workbench.collection.read"];state.context.isLoading=false;state.context.isSwitching=false;});
afterEach(()=>{cleanup();vi.unstubAllGlobals();});
it.each([true,false])("retains only ordinary local preparation links, collections=%s",collectionsAvailable=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 render(<PODPreparationPage collectionsAvailable={collectionsAvailable}/>);
 expect(screen.getByRole("heading",{name:"SDS POD · 待配置"})).toBeVisible();
 expect(screen.getByText(/正式 SDS 商家账户 API 凭据/)).toBeVisible();
 expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:/模板|成品|创建|提交/})).not.toBeInTheDocument();
 if(collectionsAvailable){
  expect(screen.getByRole("link",{name:"查看自有商品"})).toHaveAttribute("href","/workbench/data/mine?view=own");
  expect(screen.getByRole("link",{name:"查看我的数据与图案"})).toHaveAttribute("href","/workbench/data/mine");
 }else expect(screen.queryByRole("link",{name:"查看自有商品"})).not.toBeInTheDocument();
 expect(fetch).not.toHaveBeenCalled();
});
it("refuses unknown member scope and missing permission without reading any POD or owned information",()=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 state.context.permissions=[];
 const view=render(<PODPreparationPage collectionsAvailable/>);
 expect(screen.getByText("当前成员没有查看供应市场的权限")).toBeVisible();
 expect(screen.queryByRole("heading",{name:"SDS POD · 待配置"})).not.toBeInTheDocument();
 state.context.permissions=["workbench.supply-market.read"];
 view.rerender(<PODPreparationPage collectionsAvailable/>);
 expect(screen.getByRole("heading",{name:"SDS POD · 待配置"})).toBeVisible();
 expect(screen.queryByRole("link",{name:"查看自己的商品"})).not.toBeInTheDocument();
 expect(screen.queryByRole("link",{name:"查看自有商品"})).not.toBeInTheDocument();
 state.context.isSwitching=true;
 view.rerender(<PODPreparationPage collectionsAvailable/>);
 expect(screen.queryByRole("heading",{name:"SDS POD · 待配置"})).not.toBeInTheDocument();
 expect(fetch).not.toHaveBeenCalled();
});
