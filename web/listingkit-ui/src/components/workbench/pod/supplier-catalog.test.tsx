import {render,screen,cleanup,waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {PODSupplierSettings,PODSupplierCatalog} from "./supplier-catalog";
import {MarketAPIError} from "@/lib/api/supply-market";

const id="12752596-6056-4316-9f2f-380c97df9675";
const state=vi.hoisted(()=>({
 ctx:{user:{id:"user-a"},effectiveOrganization:{id:"org-a",capabilities:{"workbench.source_account.manage":true}},effectiveMemberId:"member-a",roles:["admin"],permissions:["workbench.supply-market.read","workbench.source_account.manage"],isLoading:false,isSwitching:false,error:null,blockingError:null,selectionRequired:false},
 metadata:vi.fn(),configure:vi.fn(),verify:vi.fn(),list:vi.fn(),detail:vi.fn(),categories:vi.fn()
}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>state.ctx}));
vi.mock("@/lib/api/pod-supplier",()=>({readSupplierBindings:state.metadata,configureSupplier:state.configure,verifySupplier:state.verify,listSupplierCatalog:state.list,readSupplierDetail:state.detail,readSupplierCategories:state.categories}));
const empty=(provider:"printify"|"printkk")=>({provider,accountId:"",revision:"0",configured:false,verified:false,testState:"unverified",testGeneration:"0"});
const saved={provider:"printify",accountId:id,revision:"1",configured:true,verified:false,testState:"unverified",testGeneration:"0"};
const proof={...saved,verified:true,testState:"verified",verifiedAt:"2026-12-25T00:00:00Z",testGeneration:"1"};
const connection={provider:"printify",accountId:id,revision:"1",organizationId:"org-a"};
const product={id:"6",name:"Tee",description:"",brand:"",model:"",categoryName:""};
function page(size:number){return {connection,page:1,size,total:1,items:[product],keyword:"",categoryId:"",productType:""}}
function mount(node:React.ReactNode){const qc=new QueryClient({defaultOptions:{queries:{retry:false}}});return render(<QueryClientProvider client={qc}>{node}</QueryClientProvider>)}
beforeEach(()=>{vi.resetAllMocks();state.ctx.user.id="user-a";state.ctx.effectiveOrganization.id="org-a";state.ctx.effectiveMemberId="member-a";state.ctx.permissions=["workbench.supply-market.read","workbench.source_account.manage"];state.ctx.effectiveOrganization.capabilities["workbench.source_account.manage"]=true;state.metadata.mockResolvedValue([empty("printify"),empty("printkk")])});
afterEach(cleanup);
it("saves local credentials without testing or exposing them in the resulting page",async()=>{
 state.configure.mockImplementation(async(_s,input)=>({...saved,configOperationId:input.operationId}))
 mount(<PODSupplierSettings/>);const user=userEvent.setup();
 await user.type(await screen.findByLabelText("API Token"),"fixture-printify-secret");
 await user.click(screen.getByRole("button",{name:"保存凭据"}));
 await screen.findByText(/凭据已保存，尚未试读/);
 expect(state.configure).toHaveBeenCalledTimes(1);expect(state.verify).not.toHaveBeenCalled();expect(state.list).not.toHaveBeenCalled();
 expect(screen.getByLabelText("API Token")).toHaveValue("");
 expect(screen.queryByText("fixture-printify-secret")).not.toBeInTheDocument();
});
it("one deliberate trial and shared product/factory browsing, never on mount",async()=>{
 state.metadata.mockResolvedValue([saved,empty("printkk")]);
 state.verify.mockImplementation(async(_s,input)=>({binding:{...proof,testOperationId:input.operationId},page:page(1)}));
 state.list.mockResolvedValue(page(10));
 state.detail.mockResolvedValue({connection,product,productId:"6",manufacturerId:"",manufacturers:[{id:"7",name:"Factory",country:"US",region:"",city:""}],variants:[],variantFilter:"",printGroups:[],missing:[]});
 mount(<PODSupplierCatalog/>);const user=userEvent.setup();
 const test=await screen.findByRole("button",{name:"试读目录"});expect(state.verify).not.toHaveBeenCalled();expect(state.list).not.toHaveBeenCalled();
 await user.click(test);
 await screen.findByText(/目录试读成功，可以继续浏览/);expect(state.verify).toHaveBeenCalledTimes(1);
 await user.click(screen.getByRole("button",{name:"查询货盘"}));await screen.findByText("第 1 页，共 1 项");expect(state.list).toHaveBeenCalledTimes(1);
 await user.click(screen.getByRole("button",{name:"查看详情"}));await screen.findByLabelText("印刷工厂");expect(state.detail).toHaveBeenCalledTimes(1);
 await user.selectOptions(screen.getByLabelText("印刷工厂"),"7");expect(state.detail).toHaveBeenCalledTimes(1);
 await user.click(screen.getByRole("button",{name:"查看该工厂款式"}));await waitFor(()=>expect(state.detail).toHaveBeenCalledTimes(2));
});
it("a read-only member cannot verify, and pending test readback never sends another test",async()=>{
 state.metadata.mockResolvedValue([saved,empty("printkk")]);state.ctx.permissions=["workbench.supply-market.read"];state.ctx.effectiveOrganization.capabilities["workbench.source_account.manage"]=false;
 const view=mount(<PODSupplierCatalog/>);await screen.findByText("请企业账号管理员先完成一次目录试读。");expect(screen.queryByRole("button",{name:"试读目录"})).not.toBeInTheDocument();expect(state.verify).not.toHaveBeenCalled();view.unmount();
 state.ctx.permissions=["workbench.supply-market.read","workbench.source_account.manage"];state.ctx.effectiveOrganization.capabilities["workbench.source_account.manage"]=true;
 state.verify.mockImplementation(async(_s,input)=>{state.metadata.mockResolvedValue([{...saved,testState:"checking",testGeneration:"1",testOperationId:input.operationId},empty("printkk")]);throw new MarketAPIError("OUTCOME_UNKNOWN",409)});
 mount(<PODSupplierCatalog/>);const user=userEvent.setup();await user.click(await screen.findByRole("button",{name:"试读目录"}));
 await screen.findByText(/结果尚未确认/);await user.click(screen.getByRole("button",{name:"重新读取原试读状态"}));
 expect(state.verify).toHaveBeenCalledTimes(1);expect(state.list).not.toHaveBeenCalled();
});
