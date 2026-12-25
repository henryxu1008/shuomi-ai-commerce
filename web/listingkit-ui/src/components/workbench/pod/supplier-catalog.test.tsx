import {render,screen,cleanup,waitFor,act} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {PODSupplierSettings,PODSupplierCatalog} from "./supplier-catalog";
import {MarketAPIError} from "@/lib/api/supply-market";

const id="12752596-6056-4316-9f2f-380c97df9675";
const state=vi.hoisted(()=>({
 ctx:{user:{id:"user-a"},effectiveOrganization:{id:"org-a",capabilities:{"workbench.source_account.manage":true}},effectiveMemberId:"member-a",roles:["admin"],permissions:["workbench.supply-market.read","workbench.source_account.manage"],isLoading:false,isSwitching:false,error:null,blockingError:null,selectionRequired:false},
 metadata:vi.fn(),configure:vi.fn(),verify:vi.fn(),list:vi.fn(),detail:vi.fn(),categories:vi.fn(),batches:vi.fn(),items:vi.fn(),ownDetail:vi.fn()
}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>state.ctx}));
vi.mock("@/lib/api/pod-supplier",()=>({readSupplierBindings:state.metadata,configureSupplier:state.configure,verifySupplier:state.verify,listSupplierCatalog:state.list,readSupplierDetail:state.detail,readSupplierCategories:state.categories}));
vi.mock("@/lib/api/product-collection",()=>({listCollectionBatches:state.batches,listCollectionItems:state.items,readCollectionItem:state.ownDetail}));
const empty=(provider:"printify"|"printkk")=>({provider,accountId:"",revision:"0",configured:false,verified:false,testState:"unverified",testGeneration:"0"});
const saved={provider:"printify",accountId:id,revision:"1",configured:true,verified:false,testState:"unverified",testGeneration:"0"};
const proof={...saved,verified:true,testState:"verified",verifiedAt:"2026-12-25T00:00:00Z",testGeneration:"1"};
const connection={provider:"printify",accountId:id,revision:"1",organizationId:"org-a"};
const product={id:"6",name:"Tee",description:"",brand:"",model:"",categoryName:""};
function page(size:number){return {connection,page:1,size,total:1,items:[product],keyword:"",categoryId:"",productType:""}}
function mount(node:React.ReactNode){const qc=new QueryClient({defaultOptions:{queries:{retry:false}}});const view=render(<QueryClientProvider client={qc}>{node}</QueryClientProvider>);return {...view,rerender:(next:React.ReactNode)=>view.rerender(<QueryClientProvider client={qc}>{next}</QueryClientProvider>)} }
beforeEach(()=>{vi.resetAllMocks();state.ctx.user.id="user-a";state.ctx.effectiveOrganization.id="org-a";state.ctx.effectiveMemberId="member-a";state.ctx.isSwitching=false;state.ctx.permissions=["workbench.supply-market.read","workbench.source_account.manage"];state.ctx.effectiveOrganization.capabilities["workbench.source_account.manage"]=true;state.metadata.mockResolvedValue([empty("printify"),empty("printkk")])});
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

const batchId="33333333-3333-4333-8333-333333333333", ownId="44444444-4444-4444-8444-444444444444";
const ownItem={id:ownId,batchId,revision:3,createdAt:"2026-12-25T00:00:00Z",title:"我的定制成品",source:{kind:"own",productKey:"user-owned-key",version:"4",publicationId:"55555555-5555-4555-8555-555555555555"}};
const factory={id:"7",name:"Fixture factory",country:"US",region:"",city:""};
const printifyVariant={id:"21",name:"Black M",options:[{name:"color",value:"Black"},{name:"size",value:"M"}],placements:[{code:"",name:"",position:"front",decorationMethod:"dtg",geometry:{width:2400,height:3000,unit:"px"}}],decorationMethods:["dtg"]};
const printkkVariant={id:"1234567890123456789",name:"原规格名称",options:[],placements:[],decorationMethods:[],originalPrice:{amount:"17.10",currency:""}};
const ownPermissions=["workbench.supply-market.read","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage"];
function fixtureOwn(){
 state.batches.mockResolvedValue({items:[{id:batchId,name:"我的自有商品",count:4}],total:1});
 state.items.mockResolvedValue({items:[ownItem,{...ownItem,id:"66666666-6666-4666-8666-666666666666",title:"市场样本",source:{...ownItem.source,kind:"market"}},{...ownItem,id:"77777777-7777-4777-8777-777777777777",title:"已归档",archivedAt:"2026-12-25T00:00:00Z"},{...ownItem,id:"88888888-8888-4888-8888-888888888888",title:"合成原件",source:{...ownItem.source,productKey:"research-fixture-v1-sample"}}],total:4});
 state.ownDetail.mockResolvedValue({item:ownItem,product:{title:ownItem.title,variants:[{sku:"MY-TEE"}]}});
}
function fixturePrintify(){
 state.metadata.mockResolvedValue([proof,empty("printkk")]);
 state.list.mockResolvedValue(page(10));
 state.detail.mockImplementation(async(_scope,_account,_id,factoryId)=>({connection,product,productId:"6",manufacturerId:factoryId||"",manufacturers:[factory],variants:factoryId?[printifyVariant]:[],variantFilter:factoryId?"available_subset":"",printGroups:[],missing:[]}));
}
async function selectPrintify(user:ReturnType<typeof userEvent.setup>){
 await user.click(await screen.findByRole("button",{name:"查询货盘"}));await user.click(await screen.findByRole("button",{name:"查看详情"}));
 await screen.findByLabelText("印刷工厂");
 expect(screen.queryByLabelText("准备参考规格")).not.toBeInTheDocument();
 await user.selectOptions(screen.getByLabelText("印刷工厂"),"7");await user.click(screen.getByRole("button",{name:"查看该工厂款式"}));
 await user.selectOptions(await screen.findByLabelText("准备参考规格"),"21");
}
it("hands off one selected catalog specification to an independently read existing own product without any supplier write or auto-import",async()=>{
 state.ctx.permissions=ownPermissions;fixturePrintify();fixtureOwn();
 mount(<PODSupplierCatalog ownProductsAvailable completionAvailable/>);const user=userEvent.setup();await selectPrintify(user);
 expect(screen.getByText("库存、运费与完整采购成本：未提供")).toBeVisible();
 expect(screen.getByText(/目录参考，不建立供货商品与自有成品的事实关联/)).toBeVisible();
 expect(screen.getByRole("link",{name:"录入自有成品资料"})).toHaveAttribute("href","/workbench/data/mine/own/new");
 expect(state.batches).not.toHaveBeenCalled();expect(state.ownDetail).not.toHaveBeenCalled();
 await user.click(screen.getByRole("button",{name:"选择已拥有的自有成品"}));
 await user.selectOptions(await screen.findByLabelText("我的数据批次"),batchId);
 expect(await screen.findByRole("button",{name:ownItem.title})).toBeVisible();
 expect(screen.queryByRole("button",{name:"市场样本"})).not.toBeInTheDocument();expect(screen.queryByRole("button",{name:"已归档"})).not.toBeInTheDocument();expect(screen.queryByRole("button",{name:"合成原件"})).not.toBeInTheDocument();
 await user.click(screen.getByRole("button",{name:ownItem.title}));
 const link=await screen.findByRole("link",{name:"确认自有成品，进入草稿准备"});
 expect(link).toHaveAttribute("href","/workbench/data/mine/own/"+ownId+"/prepare");
 expect(screen.getByText(/来源版本 V4/)).toBeVisible();expect(state.ownDetail).toHaveBeenCalledTimes(1);
 expect(state.verify).not.toHaveBeenCalled();expect(state.configure).not.toHaveBeenCalled();expect(state.list).toHaveBeenCalledTimes(1);expect(state.detail).toHaveBeenCalledTimes(2);
});
it("keeps PrintKK product-level print facts and original price separate from commercial readiness",async()=>{
 state.ctx.permissions=["workbench.supply-market.read"];
 const binding={...proof,provider:"printkk"},remote={...connection,provider:"printkk"};
 state.metadata.mockResolvedValue([empty("printify"),binding]);state.list.mockResolvedValue({...page(10),connection:remote});
 state.detail.mockResolvedValue({connection:remote,product,productId:"6",manufacturerId:"",manufacturers:[],variants:[printkkVariant],variantFilter:"",printGroups:[{whole:true,areas:[{code:"2",name:"整幅区域",position:"",decorationMethod:""}]}],missing:[]});
 mount(<PODSupplierCatalog ownProductsAvailable completionAvailable/>);const user=userEvent.setup();
 await user.selectOptions(await screen.findByRole("combobox",{name:"POD 供应商"}),"printkk");await user.click(await screen.findByRole("button",{name:"查询货盘"}));await user.click(await screen.findByRole("button",{name:"查看详情"}));
 await user.selectOptions(await screen.findByLabelText("准备参考规格"),printkkVariant.id);
 expect(screen.getByText(/规格对应的印刷区域与尺寸未提供/)).toBeVisible();expect(screen.getAllByText(/17.10（币种未提供）/).length).toBeGreaterThan(0);
 expect(screen.getByText("库存、运费与完整采购成本：未提供")).toBeVisible();
 expect(screen.queryByRole("button",{name:"选择已拥有的自有成品"})).not.toBeInTheDocument();expect(screen.queryByRole("link",{name:"录入自有成品资料"})).not.toBeInTheDocument();
 expect(state.batches).not.toHaveBeenCalled();expect(state.ownDetail).not.toHaveBeenCalled();
});
it("blocks stale own revisions and clears selected product/variant on organization changes",async()=>{
 state.ctx.permissions=ownPermissions;fixturePrintify();fixtureOwn();
 state.ownDetail.mockResolvedValueOnce({item:{...ownItem,revision:4},product:{title:ownItem.title}});
 const props={ownProductsAvailable:true,completionAvailable:true};const view=mount(<PODSupplierCatalog {...props}/>),user=userEvent.setup();await selectPrintify(user);
 await user.click(screen.getByRole("button",{name:"选择已拥有的自有成品"}));await user.selectOptions(await screen.findByLabelText("我的数据批次"),batchId);await user.click(await screen.findByRole("button",{name:ownItem.title}));
 expect(await screen.findByText(/所选商品的版本或状态已变化/)).toBeVisible();expect(screen.queryByRole("link",{name:"确认自有成品，进入草稿准备"})).not.toBeInTheDocument();
 state.ctx.effectiveOrganization.id="org-b";state.ctx.effectiveMemberId="member-b";state.metadata.mockResolvedValue([empty("printify"),empty("printkk")]);view.rerender(<PODSupplierCatalog {...props}/>);
 expect(screen.queryByLabelText("准备参考规格")).not.toBeInTheDocument();expect(screen.queryByText(ownItem.title)).not.toBeInTheDocument();
 expect(state.ownDetail).toHaveBeenCalledTimes(1);expect(state.detail).toHaveBeenCalledTimes(2);
});

it("does not create a dead draft link without the real preparation gate, and changing the factory removes the previous choice",async()=>{
 state.ctx.permissions=ownPermissions;fixturePrintify();fixtureOwn();
 mount(<PODSupplierCatalog ownProductsAvailable completionAvailable={false}/>);const user=userEvent.setup();await selectPrintify(user);
 await user.click(screen.getByRole("button",{name:"选择已拥有的自有成品"}));await user.selectOptions(await screen.findByLabelText("我的数据批次"),batchId);await user.click(await screen.findByRole("button",{name:ownItem.title}));
 expect(await screen.findByRole("link",{name:"查看自有商品资料"})).toHaveAttribute("href","/workbench/data/mine/own/"+ownId);
 expect(screen.queryByRole("link",{name:"确认自有成品，进入草稿准备"})).not.toBeInTheDocument();
 await user.selectOptions(screen.getByLabelText("印刷工厂"),"");
 expect(screen.queryByRole("link",{name:"查看自有商品资料"})).not.toBeInTheDocument();expect(screen.queryByLabelText("准备参考规格")).not.toBeInTheDocument();
 await user.selectOptions(screen.getByLabelText("印刷工厂"),"7");
 expect(await screen.findByLabelText("准备参考规格")).toHaveValue("");expect(screen.queryByText(ownItem.title)).not.toBeInTheDocument();
 expect(state.detail).toHaveBeenCalledTimes(2);expect(state.ownDetail).toHaveBeenCalledTimes(1);
});
it("keeps own actions closed if the actual collection capability is off despite member grants",async()=>{
 state.ctx.permissions=ownPermissions;fixturePrintify();fixtureOwn();
 mount(<PODSupplierCatalog/>);const user=userEvent.setup();await selectPrintify(user);
 expect(screen.getByText("当前实例或成员未开放自有商品准备。")).toBeVisible();
 expect(screen.queryByRole("link",{name:"录入自有成品资料"})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"选择已拥有的自有成品"})).not.toBeInTheDocument();
 expect(state.batches).not.toHaveBeenCalled();expect(state.ownDetail).not.toHaveBeenCalled();
});

const batchB="22222222-2222-4222-8222-222222222222", ownB={...ownItem,id:"99999999-9999-4999-8999-999999999999",batchId:batchB,title:"另一批自有商品"};
function fixtureTwoOwnBatches(){
 fixtureOwn();
 const batchA={id:batchId,name:"我的自有商品",count:1},otherBatch={id:batchB,name:"另一批自有商品",count:1};
 state.batches.mockImplementation(async(_scope,input)=>input.after?{items:[otherBatch],total:2}:{items:[batchA,otherBatch],total:2,nextCursor:batchB});
 state.items.mockImplementation(async(_scope,batch)=>({items:batch===batchId?[ownItem]:[ownB,{...ownItem,title:"不属于当前批次的商品"}],total:1}));
 state.ownDetail.mockImplementation(async(_scope,id)=>{const item=id===ownId?ownItem:ownB;return {item,product:{title:item.title}}});
}
const prepareLink=()=>screen.queryByRole("link",{name:"确认自有成品，进入草稿准备"});
it.each(["clear","switch","next page"])("clears the own preparation choice on batch %s, requiring a new product selection",async(change)=>{
 state.ctx.permissions=ownPermissions;fixturePrintify();fixtureTwoOwnBatches();
 mount(<PODSupplierCatalog ownProductsAvailable completionAvailable/>);const user=userEvent.setup();await selectPrintify(user);
 await user.click(screen.getByRole("button",{name:"选择已拥有的自有成品"}));await user.selectOptions(await screen.findByLabelText("我的数据批次"),batchId);await user.click(await screen.findByRole("button",{name:ownItem.title}));
 expect(await screen.findByRole("link",{name:"确认自有成品，进入草稿准备"})).toHaveAttribute("href","/workbench/data/mine/own/"+ownId+"/prepare");
 if(change==="next page")await user.click(screen.getByRole("button",{name:"下一页批次"}));
 else await user.selectOptions(screen.getByLabelText("我的数据批次"),change==="clear"?"":batchB);
 expect(prepareLink()).not.toBeInTheDocument();
 if(change==="next page"||change==="clear"){await screen.findByRole("option",{name:"另一批自有商品（1 项）"});await user.selectOptions(screen.getByLabelText("我的数据批次"),batchB)}
 const other=await screen.findByRole("button",{name:ownB.title});
 expect(prepareLink()).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"不属于当前批次的商品"})).not.toBeInTheDocument();
 await user.click(other);
 expect(await screen.findByRole("link",{name:"确认自有成品，进入草稿准备"})).toHaveAttribute("href","/workbench/data/mine/own/"+ownB.id+"/prepare");
 expect(state.ownDetail).toHaveBeenCalledTimes(2);
});
it("never revives a previous batch choice from a late own detail response, or after permission revocation",async()=>{
 state.ctx.permissions=ownPermissions;fixturePrintify();fixtureTwoOwnBatches();
 let release!: (value:unknown)=>void;
 state.ownDetail.mockImplementationOnce(()=>new Promise(resolve=>{release=resolve}));
 const view=mount(<PODSupplierCatalog ownProductsAvailable completionAvailable/>),user=userEvent.setup();await selectPrintify(user);
 await user.click(screen.getByRole("button",{name:"选择已拥有的自有成品"}));await user.selectOptions(await screen.findByLabelText("我的数据批次"),batchId);
 await user.click(await screen.findByRole("button",{name:ownItem.title}));await waitFor(()=>expect(state.ownDetail).toHaveBeenCalledTimes(1));
 await user.selectOptions(screen.getByLabelText("我的数据批次"),batchB);
 await screen.findByRole("button",{name:ownB.title});
 await act(async()=>{release({item:ownItem,product:{title:ownItem.title}})});
 expect(screen.queryByText(ownItem.title)).not.toBeInTheDocument();expect(prepareLink()).not.toBeInTheDocument();
 await user.click(screen.getByRole("button",{name:ownB.title}));
 expect(await screen.findByRole("link",{name:"确认自有成品，进入草稿准备"})).toHaveAttribute("href","/workbench/data/mine/own/"+ownB.id+"/prepare");
 state.ctx.permissions=["workbench.supply-market.read"];
 view.rerender(<PODSupplierCatalog ownProductsAvailable completionAvailable/>);
 expect(prepareLink()).not.toBeInTheDocument();expect(screen.queryByRole("button",{name:"选择已拥有的自有成品"})).not.toBeInTheDocument();
 expect(state.ownDetail).toHaveBeenCalledTimes(2);
});

it("does not restore a previous batch choice when the collection capability is disabled then restored",async()=>{
 state.ctx.permissions=ownPermissions;fixturePrintify();fixtureOwn();
 const props={ownProductsAvailable:true,completionAvailable:true},view=mount(<PODSupplierCatalog {...props}/>),user=userEvent.setup();await selectPrintify(user);
 await user.click(screen.getByRole("button",{name:"选择已拥有的自有成品"}));await user.selectOptions(await screen.findByLabelText("我的数据批次"),batchId);await user.click(await screen.findByRole("button",{name:ownItem.title}));
 await screen.findByRole("link",{name:"确认自有成品，进入草稿准备"});
 view.rerender(<PODSupplierCatalog {...props} ownProductsAvailable={false}/>);expect(prepareLink()).not.toBeInTheDocument();
 view.rerender(<PODSupplierCatalog {...props}/>);expect(prepareLink()).not.toBeInTheDocument();
 await user.click(screen.getByRole("button",{name:"选择已拥有的自有成品"}));
 expect(await screen.findByLabelText("我的数据批次")).toHaveValue("");expect(prepareLink()).not.toBeInTheDocument();expect(state.ownDetail).toHaveBeenCalledTimes(1);
});
