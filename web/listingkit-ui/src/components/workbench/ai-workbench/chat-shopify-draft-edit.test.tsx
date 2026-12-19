import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ChatListingPanel} from "./chat-listing-panel";

const api=vi.hoisted(()=>({
 readSupplyPublication:vi.fn(),readSupplyPublicationStatus:vi.fn(),readSupplySavedTarget:vi.fn(),readSupplySource:vi.fn(),
 readUploadPlan:vi.fn(),previewUploadPlan:vi.fn(),supplyInventory:vi.fn(),shopifySupplyRules:vi.fn(),
 listSupplyPreparations:async()=>({items:[]}),execute:vi.fn(),listing:vi.fn(),stores:vi.fn(),
}));
vi.mock("next/navigation",()=>({useRouter:()=>({})}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({
 effectiveMemberId:"member",permissions:["workbench.supply.manage","workbench.listing.submit"],roles:[],
})}));
vi.mock("@/lib/api/supply-chain",()=>api);
vi.mock("@/lib/api/workbench-stores",()=>({listWorkbenchStores:api.stores}));
vi.mock("@/lib/api/ai-workbench",()=>({requestAIWorkbench:api.listing}));
vi.mock("../listing/use-listing-command",()=>({useListingCommand:(_:unknown,done:typeof api.execute)=>({
 ready:true,busy:false,pending:null,execute:async(route:string,command:unknown)=>{
  const result=await api.execute(route,command);
  if(result)done(result,{route,command});
 },
})}));
vi.mock("../listing/command-feedback",()=>({ListingCommandFeedback:()=>null}));
vi.mock("../task-center/review-session",()=>({ProposalSession:()=>null}));
vi.mock("../pod/collection-picker",()=>({CollectionPicker:()=>null}));
vi.mock("../collections/collection-page",()=>({CollectionDialog:()=>null}));
vi.mock("../acquisition/product-image-set-panel",()=>({ProductImageSetPanel:()=>null}));

afterEach(()=>{cleanup();vi.resetAllMocks()});
const id=(n:number)=>"983b4bfd-4541-4e71-bb2a-"+String(n).padStart(12,"0");
const sourceId=id(1),storeId=id(2),itemId=id(3),preparationId=id(4),planId=id(5);
const scope={organizationId:"org",userId:"user"};
const variants=[34,33,33].map((stock,i)=>({sku:"SKU-"+i,source_id:"v"+i,own_stock_declared:true,stock,price:"9.90"}));
const assets=Array.from({length:8},(_,i)=>({id:"photo"+i,url:"https://example.test/"+i+".jpg",role:i?"gallery":"main"}));
const imageIds=assets.map(a=>a.id);
const location={id:"gid://shopify/Location/7",hash:"a".repeat(64),name:"Toronto"};
const publication={sourceId,storeId};
const source={id:sourceId,collectionItemId:itemId,preparationId,source:{kind:"own",version:"1",publicationId:id(6),productKey:"product"}};
const merchant={organization_id:"org",store_id:storeId,platform:"shopify",store_version:2};
const shopify={currency:"USD",title:"Slippers",variants,images:assets,shopDomain:"demo.myshopify.com"};
const input={sourceId,storeId,effectiveVersion:"1",expectedRevision:0,shopify:{currency:"USD",prices:variants.map(v=>v.price),imageIds,variantImageIds:["photo1","",""]}};
const target={id:id(7),revision:1,source,merchant,effectiveVersion:"1",input,shopify};
const plan={id:planId,count:1,revision:1,cancelled:false,input:{preparationId,storeId,sourceIds:[sourceId],publicationMode:"platform_draft",rule:"standard"}};
const row={item:{sourceId,sourceVersion:"1",revision:1},step:"upload",facts:{hasTarget:true,ready:true,publicationMode:"platform_draft",
 target:{sourceId,recordId:target.id,revision:1},shopifyConfirmation:shopify,uploadConfirmed:false}};
const view={plan,count:1,actionable:1,counts:{upload:1},hash:"a".repeat(64),items:[row]};
const button=(name:string)=>screen.findByRole("button",{name});
async function open(){
 api.stores.mockResolvedValue({items:[{id:storeId,name:"Demo",platform:"shopify"}]});
 api.listing.mockResolvedValue({reference:{sourceId,storeId,itemId,preparationId,planId},revision:1});
 api.readSupplySource.mockResolvedValue({source,images:[],product:{title:shopify.title,variants}});
 api.readSupplySavedTarget.mockResolvedValue(target);
 api.readSupplyPublication.mockResolvedValue(publication);
 api.readUploadPlan.mockResolvedValue(plan);
 api.previewUploadPlan.mockResolvedValue(view);
 api.supplyInventory.mockResolvedValue({scope:{tenant_id:"org",product_key:"product",target_platform:"product",source_snapshot_version:"1"},assets:[...assets].reverse()});
 api.shopifySupplyRules.mockImplementation(async(_,cmd)=>({merchant,shopify:{currency:"USD",productCheck:{priceCount:3},
  ...(cmd.shopify.inventoryLocations?{locations:[{...location,id:"gid://shopify/Location/6",name:"Main"},location],
   stock:variants.map(v=>({sourceId:v.source_id,sku:v.sku,declared:v.stock}))}:{})}}));
 render(<ChatListingPanel scope={scope} authorizationKey="auth" conversationId={id(10)} enabled titleTasks={[]}/>);
 fireEvent.click(await button("预览草稿"));
 await button("确认创建草稿");
}
async function edit(){
 await open();
 fireEvent.click(await button("返回修改"));
 expect(screen.queryByRole("button",{name:"确认创建草稿"})).toBeNull();
 fireEvent.click(await screen.findByRole("radio",{name:/选择发货地点/}));
 const select=await screen.findByRole("combobox",{name:"库存地点"});
 expect(select).toHaveValue("");
 const save=await button("保存价格、图片和首次库存");
 expect(save).toBeDisabled();
 fireEvent.change(select,{target:{value:location.id}});
 await waitFor(()=>expect(save).toBeEnabled());
 return save;
}
it("reuses the 8-photo plan, rechecks before save, keeps SKU images and requires a fresh preview",async()=>{
 const save=await edit();
 const rows=variants.map(v=>({sourceId:v.source_id,quantity:v.stock}));
 const inventory={version:1,locationId:location.id,locationHash:location.hash,rows};
 const updated={...input,expectedRevision:1,shopify:{...input.shopify,initialInventory:inventory}};
 const next={...target,id:id(8),revision:2,input:updated};
 api.execute.mockImplementation(async()=>{
  api.readSupplySavedTarget.mockResolvedValue(next);
  api.previewUploadPlan.mockResolvedValue({...view,hash:"c".repeat(64),items:[{...row,facts:{...row.facts,
   target:{sourceId,recordId:next.id,revision:2},shopifyConfirmation:{...shopify,initialInventory:{location,rows}}}}]});
  return next;
 });
 fireEvent.click(save);
 await waitFor(()=>expect(api.execute).toHaveBeenCalledExactlyOnceWith("save-target",updated));
 expect(api.previewUploadPlan).toHaveBeenCalledTimes(2);
 expect(screen.queryByRole("button",{name:/确认创建/})).toBeNull();
 fireEvent.click(await button("预览草稿"));
 expect(await screen.findByText(/首次库存 · Toronto/)).toBeVisible();
 expect(screen.getAllByRole("link",{name:/查看图片/}).map(a=>a.getAttribute("href"))).toEqual(assets.map(a=>a.url));
 expect(api.previewUploadPlan.mock.calls.map(c=>c[1])).toEqual([planId,planId,planId]);
 expect(api.listing).toHaveBeenCalledTimes(1);
 expect(api.execute).toHaveBeenCalledOnce();
});
it.each(["hash","bound","attempt","target","error"])("does not save stale or unverified changes (%s)",async mode=>{
 const save=await edit();
 if(mode==="hash")api.previewUploadPlan.mockResolvedValue({...view,hash:"b".repeat(64)});
 if(mode==="bound")api.previewUploadPlan.mockResolvedValue({...view,items:[{...row,item:{...row.item,uploadOperationId:id(20)}}]});
 if(mode==="attempt")api.readSupplyPublication.mockResolvedValue({...publication,shopifyAttemptStatus:"not_sent",shopifyAttemptId:id(11)});
 if(mode==="target")api.previewUploadPlan.mockResolvedValue({...view,items:[{...row,facts:{...row.facts,target:{...row.facts.target,revision:2}}}]});
 if(mode==="error")api.readSupplyPublication.mockRejectedValue(new Error());
 fireEvent.click(save);
 expect(await screen.findByText(/无法确认原刊登资料/)).toBeVisible();
 expect(api.execute).not.toHaveBeenCalled();
 expect(screen.queryByRole("button",{name:/确认创建/})).toBeNull();
});
it("discards edits without saving or retaining a confirmation",async()=>{
 await edit();
 fireEvent.click(await button("放弃修改"));
 expect(await button("预览草稿")).toBeVisible();
 expect(api.execute).not.toHaveBeenCalled();
 expect(api.previewUploadPlan).toHaveBeenCalledOnce();
});

it.each([
 {...view,items:[{...row,item:{...row.item,uploadOperationId:id(11)}}]},
 {...view,items:[{...row,item:{...row.item,sourceVersion:"2"}}]},
 {...view,items:[{...row,facts:{...row.facts,uploadConfirmed:true}}]},
 {...view,plan:{...plan,input:{...plan.input,storeId:id(12)}}},
 {...view,plan:{...plan,input:{...plan.input,sourceIds:[sourceId,id(22)]}}},
])("keeps a bound or mismatched plan out of the editor (%#)",async preview=>{
 api.previewUploadPlan.mockResolvedValueOnce(preview);
 await open();
 expect(screen.queryByRole("button",{name:"返回修改"})).toBeNull();
 expect(api.execute).not.toHaveBeenCalled();
});
it("cancels an outstanding read on exit and allows only one preflight",async()=>{
 const save=await edit();
 let finish!:(next:typeof view)=>void;
 const waiting=new Promise<typeof view>(resolve=>{finish=resolve});
 api.previewUploadPlan.mockReturnValueOnce(waiting);
 fireEvent.click(save);
 fireEvent.click(save);
 expect(api.previewUploadPlan).toHaveBeenCalledTimes(2);
 const signal=api.previewUploadPlan.mock.calls[1][3];
 expect(signal.aborted).toBe(false);
 cleanup();
 expect(signal.aborted).toBe(true);
 finish(view);
 await waiting;
 expect(api.execute).not.toHaveBeenCalled();
});

it.each([
 [{shopifyAttemptStatus:"not_started"},true],
 [{shopifyAttemptStatus:"not_started",shopifyAttemptId:id(30)},false],
 [{shopifyAttemptStatus:"not_sent",shopifyAttemptId:id(30)},false],
] as const)("allows editing after a manual check only with no attempt (%#)",async(status,allowed)=>{
 await open();
 api.readSupplyPublicationStatus.mockResolvedValue({...publication,...status});
 fireEvent.click(await button("查看草稿状态"));
 const inspect=await button("预览草稿");
 await waitFor(()=>expect(inspect).toBeEnabled());
 fireEvent.click(inspect);
 await button("确认创建草稿");
 expect(!!screen.queryByRole("button",{name:"返回修改"})).toBe(allowed);
 expect(api.execute).not.toHaveBeenCalled();
});
