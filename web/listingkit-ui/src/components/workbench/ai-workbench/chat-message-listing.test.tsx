import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {parseAIWorkbenchResponse} from "@/lib/contracts/ai-workbench";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {listTargetIntents,saveTargetIntent} from "@/lib/api/chat-listing-intent";
import {ChatMessageListing,sameShopifyDraft} from "./chat-message-listing";

it("limits one creation to the exact shop, product, prices and ordered photos shown",()=>{
  const row={sku:"TRAY-01",price:"19.9",imageIndex:1};
  const draft={title:"Tray",description:"Small",currency:"USD",shopDomain:"shop.myshopify.com",
    variants:[row],images:[{url:"https://media.example.org/1.png"},{url:"https://media.example.org/2.png"}]};
  expect(sameShopifyDraft(draft,{...draft,variants:[{...row,price:"19.90"}]})).toBe(true);
  const stock={version:1 as const,location:{id:"gid://shopify/Location/1",name:"East"},rows:[{sourceId:"a",sku:row.sku,quantity:0}]};
  const confirmed={...draft,initialInventory:stock,initialInventoryHash:"1".repeat(64)};
  expect(sameShopifyDraft(confirmed,structuredClone(confirmed))).toBe(true);
  expect(sameShopifyDraft(confirmed,draft)).toBe(false);
  expect(sameShopifyDraft(confirmed,{...confirmed,initialInventoryHash:"2".repeat(64)})).toBe(false);
  expect(sameShopifyDraft(confirmed,{...confirmed,initialInventory:{...stock,rows:[{...stock.rows[0],quantity:1}]}})).toBe(false);
  for(const change of [{title:"Other"},{description:"Other"},{currency:"CAD"},{shopDomain:"other.myshopify.com"},
    {variants:[{...row,price:"19.9001"}]},{variants:[{...row,sku:"OTHER"}]},{variants:[{...row,imageIndex:2}]},
    {images:[...draft.images].reverse()},{initialInventoryHash:"a".repeat(64)}]){
    expect(sameShopifyDraft(draft,{...draft,...change})).toBe(false);
  }
});

const fixture = vi.hoisted(()=>{
  const id = (n:number)=>`983b4bfd-4541-4e71-bb2a-${String(n).padStart(12,"0")}`;
  return {
    scope:{userId:"operator",organizationId:"merchant"},
    conversation:id(1),first:id(2),second:id(3),itemId:id(4),storeId:id(5),sourceId:id(6),draftId:id(7),targetId:id(8),
    readSource:vi.fn(),record:vi.fn(),rules:vi.fn(),inventory:vi.fn(),request:vi.fn(),preview:vi.fn(),existing:vi.fn(),preparations:vi.fn(),sources:vi.fn(),readCommand:vi.fn(),status:vi.fn(),
    plan:vi.fn(),planPreview:vi.fn(),
  };
});

vi.mock("@/lib/api/ai-workbench",()=>({requestAIWorkbench:fixture.request,AIWorkbenchError:Error}));
vi.mock("@/lib/api/workbench-stores",()=>({
  listWorkbenchStores:()=>Promise.resolve({pagination:{total:1,pageSize:100,page:1},items:[{id:fixture.storeId,platform:"shopify",name:"Shopify Test"}]}),
}));
vi.mock("@/lib/api/supply-chain",()=>({
  listSupplyPreparations:fixture.preparations,listSupplySources:fixture.sources,previewUploadPlan:fixture.planPreview,readSupplyPreparation:vi.fn(),readUploadPlan:fixture.plan,
  readSupplyPublication:fixture.existing,readShopifyDelivery:async()=>({enabled:false}),previewShopifyChannel:fixture.preview,
  readSupplyCommand:fixture.readCommand,
  readSupplyPublicationStatus:fixture.status,
  readSupplyTargetRecord:fixture.record,shopifySupplyRules:fixture.rules,supplyInventory:fixture.inventory,
  readSupplySource:fixture.readSource,
  readSupplySavedTarget:()=>Promise.resolve({
    id:fixture.targetId,source:{id:fixture.sourceId},merchant:{store_id:fixture.storeId},shopify:{},
  }),
}));
vi.mock("../pod/collection-picker",()=>({CollectionPicker:()=>null}));
vi.mock("../listing/shopify-draft",async load=>{
  const actual=await load<typeof import("../listing/shopify-draft")>();
  return {
    ShopifyDraftEditor:(props:Parameters<typeof actual.ShopifyDraftEditor>[0])=>
      "previewOnly" in props && props.previewOnly ? <actual.ShopifyDraftEditor {...props}/> :
        <button onClick={()=>props.command?.execute("save-target",{sourceId:fixture.sourceId,storeId:fixture.storeId,expectedRevision:0,effectiveVersion:"7",shopify:{currency:"USD",prices:["12.50"]}})}>保存价格和图片</button>,
    ShopifyDraftResult:()=> <p>原 Shopify 草稿</p>,
  };
});
vi.mock("../listing/upload-plan-panel",()=>({ShopifyDraftDetails:()=>null}));

const {scope,conversation,first,second,itemId,storeId,sourceId,draftId,targetId} = fixture;
const firstProduct = {itemId,productKey:"tray",boundVersion:"7",currentVersion:"7",title:"保温托盘"};
const selection = {bound:true,itemId,storeId,sourceId,selectedProduct:firstProduct};
const secondProduct = {itemId:second,productKey:"grinder",boundVersion:"3",currentVersion:"3",title:"咖啡磨豆机"};
const draft = {
  sourceId,storeId,receiptId:draftId,recordId:targetId,
  shopify:{id:"gid://shopify/Product/55"},
};
const channel = {productId:draft.shopify.id,published:true,active:true};
const path = (id:string)=>`chat/conversations/${conversation}/listing/messages/${id}`;

function open(message:string,onClose=vi.fn()){
  return render(<ChatMessageListing scope={scope} conversation={conversation} message={message} manualAllowed memberId="member" authorizationKey="merchant/member"
    canManage canSubmit onClose={onClose} onChanged={vi.fn()}/>);
}

beforeEach(()=>{
  localStorage.clear();
  vi.clearAllMocks();
  fixture.readCommand.mockResolvedValue({record:{id:fixture.targetId}});
  fixture.request.mockReset();
  fixture.status.mockReset();
  fixture.plan.mockReset();
  fixture.planPreview.mockReset();
  fixture.preparations.mockResolvedValue({items:[]});
  fixture.sources.mockResolvedValue({items:[]});
  fixture.record.mockResolvedValue(undefined);
  fixture.readSource.mockResolvedValue({source:{id:fixture.sourceId,collectionItemId:fixture.itemId,source:{version:"1"}},product:{title:"Steel thermal tray"}});
  HTMLDialogElement.prototype.showModal = function(){this.setAttribute("open","");};
  HTMLDialogElement.prototype.close = function(){this.removeAttribute("open");};
});

it("confirms the original main image before letting the recheck save a new target",async()=>{
  const digest="a".repeat(64);
  const versionTwo={...selection,rechecked:true,selectedProduct:{...firstProduct,boundVersion:"2",currentVersion:"2"}};
  fixture.readSource.mockResolvedValue({source:{id:sourceId,collectionItemId:itemId,source:{version:"1"}},
    adopted:{version:"2",title:"新标题",description:"已采用的新描述"},product:{title:"旧标题"}});
  fixture.request.mockImplementation(async (input:{method:string})=>input.method==="GET"?
    {...versionTwo,recheckedMain:{url:"https://images.example/white.png",digest}}:
    {...versionTwo,recheckedMainId:"confirmed-main"});
  open(first);
  const confirm=await screen.findByRole("button",{name:"确认将这张主图用于版本 2"});
  expect(screen.getByText("已采用的新描述")).toBeVisible();
  expect(screen.queryByRole("button",{name:"保存价格和图片"})).not.toBeInTheDocument();
  expect(screen.queryByRole("button",{name:"核对 Shopify 草稿资料"})).not.toBeInTheDocument();
  expect(fixture.request.mock.calls.filter(([request])=>request.method==="POST")).toHaveLength(0);
  fireEvent.click(confirm);
  await screen.findByRole("button",{name:"保存价格和图片"});
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    method:"POST",path:path(first)+"/confirm-content-main",body:{digest},
  }));
  expect(screen.queryByRole("button",{name:"核对 Shopify 草稿资料"})).not.toBeInTheDocument();
});

const originalResult={...selection,targetId,draft,stages:["draft"]};
const observed={...draft,shopifyStatus:{id:draft.shopify.id,status:"ACTIVE",media:["READY"]}};
it.each(["NOT_FOUND","AUTHENTICATION_REQUIRED","PERMISSION_DENIED"])("does not bypass an independently denied original receipt (%s)",async code=>{
 fixture.request.mockRejectedValue(Object.assign(new Error(code),{code}));
 render(<ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
  canManage canSubmit draftOnlyGoal onClose={vi.fn()} onChanged={vi.fn()}/>);
 await screen.findByText("暂时无法读取这条消息的刊登资料。");
 expect(screen.queryByText("已创建 Shopify 草稿")).not.toBeInTheDocument();
 expect(fixture.request.mock.calls).toHaveLength(1);
 expect(fixture.request.mock.calls[0][0]).toMatchObject({method:"GET",route:"message-listing-read",path:path(first)});
});

it("keeps an independently authorized saved goal draft readable without replaying expired selection",async()=>{
 const owner={...scope,memberId:"member",conversation,message:first};
 const key=second,command={sourceId,storeId,expectedRevision:0,effectiveVersion:"7",shopify:{currency:"USD",prices:["12.50"]}};
 saveTargetIntent({version:1,...owner,key,command});
 fixture.request.mockImplementation(async(input:{route:string})=>{
  if(input.route==="listing-goal-read")throw Object.assign(new Error("NOT_FOUND"),{code:"NOT_FOUND"});
  return {...originalResult,draftCanContinue:true};
 });
 render(<ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
  canManage canSubmit draftOnlyGoal onClose={vi.fn()} onChanged={vi.fn()}/>);
 await screen.findByText("已创建 Shopify 草稿");
 expect(screen.getByText(/只读查看，不继续提交/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"继续保存原草稿"})).not.toBeInTheDocument();
 expect(fixture.request.mock.calls.every(([request])=>request.method==="GET")).toBe(true);
 expect(listTargetIntents(owner)).toHaveLength(1);
});
it.each([{draft:{...draft,storeId:second}},{draft:undefined},{selectedProduct:{...firstProduct,itemId:second}}])("does not disclose a mismatched or incomplete receipt when the original goal is unavailable",async patch=>{
 fixture.request.mockImplementation(async(input:{route:string})=>{
  if(input.route==="listing-goal-read")throw Object.assign(new Error("NOT_FOUND"),{code:"NOT_FOUND"});
  return {...originalResult,...patch};
 });
 render(<ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
  canManage canSubmit draftOnlyGoal onClose={vi.fn()} onChanged={vi.fn()}/>);
 await screen.findByText("暂时无法读取这条消息的刊登资料。");
 expect(screen.queryByText("已创建 Shopify 草稿")).not.toBeInTheDocument();
 expect(fixture.request.mock.calls.every(([request])=>request.method==="GET")).toBe(true);
});

it("queries Shopify only on an explicit refresh of the same message and receipt",async()=>{
  fixture.request.mockResolvedValue(originalResult);
  fixture.status.mockResolvedValue(observed);
  open(first);
  await screen.findByText("已创建 Shopify 草稿");
  expect(fixture.status).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByText("商品已启用，在线商店状态待确认")).toBeVisible();
  expect(fixture.status).toHaveBeenCalledTimes(1);
  expect(fixture.status).toHaveBeenCalledWith(expect.objectContaining(scope),sourceId,storeId,expect.any(AbortSignal),draftId);
  expect(fixture.request.mock.calls.every(([v])=>v.method==="GET"&&v.path===path(first))).toBe(true);
  expect(fixture.preview).not.toHaveBeenCalled();
});
it.each([["receipt",{receiptId:second}],["record",{recordId:second}],["product",{shopify:{id:"gid://shopify/Product/99"}}],
  ["unobserved",{shopifyStatus:undefined}],["source",{sourceId:second}],["store",{storeId:second}],
  ["observed product",{shopifyStatus:{...observed.shopifyStatus,id:"gid://shopify/Product/99"}}]] as const)
("does not treat a mismatched or unavailable %s as a current observation",async(_field,patch)=>{
  fixture.request.mockResolvedValue(originalResult);
  fixture.status.mockResolvedValue({...observed,...patch});
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByText(/未能核实这份草稿在 Shopify 的当前状态/)).toBeVisible();
  expect(screen.queryByText("商品已启用，在线商店状态待确认")).toBeNull();
});
it("drops the previous observation if a subsequent refresh times out",async()=>{
  fixture.request.mockResolvedValue(originalResult);
  fixture.status.mockResolvedValueOnce(observed).mockRejectedValueOnce(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502));
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"查看最新状态"}));
  await screen.findByText("商品已启用，在线商店状态待确认");
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  await screen.findByText(/未能核实这份草稿在 Shopify 的当前状态/);
  expect(screen.queryByText("商品已启用，在线商店状态待确认")).toBeNull();
  expect(fixture.status).toHaveBeenCalledTimes(2);
});
it("keeps the Shopify warning when the price lookup also fails",async()=>{
  fixture.request.mockResolvedValue(originalResult);
  fixture.status.mockRejectedValue(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502));
  fixture.record.mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("unavailable"));
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"查看最新状态"}));
  await waitFor(()=>expect(fixture.record).toHaveBeenCalledTimes(2));
  expect(screen.getByRole("alert")).toHaveTextContent("未能核实这份草稿在 Shopify 的当前状态");
});
it.each([
  {draft:{...draft,receiptId:second}},
  {draft:{...draft,recordId:second}},
  {draft:{...draft,shopify:{id:"gid://shopify/Product/99"}}},
  {targetId:second},
  {selectedProduct:{...firstProduct,boundVersion:"8"}},
  {itemId:second,selectedProduct:secondProduct},
  {bound:false},
])("does not follow a changed message binding on refresh",async patch=>{
  fixture.request.mockResolvedValueOnce(originalResult).mockResolvedValue({...originalResult,...patch});
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(fixture.status).not.toHaveBeenCalled();
});
it("refuses an internally inconsistent listing before asking Shopify",async()=>{
  fixture.request.mockResolvedValue({...originalResult,targetId:second});
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"查看最新状态"}));
  await screen.findByRole("alert");
  expect(fixture.status).not.toHaveBeenCalled();
});
it("shows the current DRAFT state separately from the original receipt",async()=>{
  fixture.request.mockResolvedValue(originalResult);
  fixture.status.mockResolvedValue({...draft,shopifyStatus:{id:draft.shopify.id,status:"DRAFT",media:["PROCESSING"]}});
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByText("已向 Shopify 核对，商品仍为草稿。")).toBeVisible();
  expect(screen.getByText("图片正在处理，请稍后查看。")).toBeVisible();
  expect(screen.queryByText("已发布到在线商店")).toBeNull();
});
it("hides prior details after store access is revoked during refresh",async()=>{
  fixture.request.mockResolvedValue(originalResult);
  fixture.status.mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"查看最新状态"}));
  await screen.findByRole("alert");
  expect(screen.queryByText("已创建 Shopify 草稿")).toBeNull();
  expect(screen.queryByText(firstProduct.title)).toBeNull();
});
it("keeps the inventory result and warns when the current product status is unavailable",async()=>{
  const inventory={location:{name:"测试仓"},checkedAt:"2026-12-15T00:00:00Z",rows:[],verified:true,anchored:true};
  const verified={...originalResult,draft:{...draft,shopifyInventory:inventory,shopifyStatus:{id:draft.shopify.id,status:"DRAFT",media:[]}}};
  fixture.request.mockResolvedValueOnce(verified)
    .mockResolvedValueOnce({...originalResult,draft:{...draft,shopifyInventory:inventory}})
    .mockResolvedValue(verified);
  open(first);
  expect(await screen.findByText("已向 Shopify 核对，商品仍为草稿。")).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByText(/未能核实这份草稿在 Shopify 的当前状态/)).toBeVisible();
  expect(screen.getByText(/测试仓 · 各规格库存核对一致/)).toBeVisible();
  expect(screen.queryByText("已向 Shopify 核对，商品仍为草稿。")).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByText("已向 Shopify 核对，商品仍为草稿。")).toBeVisible();
  expect(screen.queryByText(/未能核实这份草稿在 Shopify 的当前状态/)).toBeNull();
  expect(fixture.status).not.toHaveBeenCalled();
});
it("warns on opening when inventory is returned but the product status could not be read",async()=>{
  const inventory={location:{name:"测试仓"},checkedAt:"2026-12-15T00:00:00Z",rows:[],verified:true,anchored:true};
  fixture.request.mockResolvedValue({...originalResult,draft:{...draft,shopifyInventory:inventory}});
  open(first);
  expect(await screen.findByText(/未能核实这份草稿在 Shopify 的当前状态/)).toBeVisible();
  expect(screen.getByText(/测试仓 · 各规格库存核对一致/)).toBeVisible();
  expect(fixture.status).not.toHaveBeenCalled();
});
it("warns when product status is unavailable after delivery repair completes",async()=>{
  const inventory={location:{name:"测试仓"},checkedAt:"2026-12-15T00:00:00Z",rows:[],verified:true,anchored:true};
  fixture.request.mockResolvedValue({...originalResult,stages:["draft","delivery_repair"],
    repair:{state:"complete",destination:{marketId:"gid://shopify/Market/12",country:"US"}},
    draft:{...draft,shopifyInventory:inventory}});
  open(first);
  expect(await screen.findByText(/未能核实这份草稿在 Shopify 的当前状态/)).toBeVisible();
  expect(screen.getByText(/测试仓 · 各规格库存核对一致/)).toBeVisible();
});
it.each([{channel,stages:["publish"]},{stale:true},{draft:{...draft,shopifyInventory:{location:{name:"测试仓"},rows:[],verified:true,anchored:true}}}])
("leaves channel, stale and inventory refresh to their original owners",async patch=>{
  fixture.request.mockResolvedValue({...originalResult,...patch});
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"查看最新状态"}));
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(2));
  expect(fixture.status).not.toHaveBeenCalled();
});

it("does not accept another window's target receipt as this request",async()=>{
  const preparationId="983b4bfd-4541-4e71-bb2a-000000000090";
  let posted=false,key="";
  fixture.request.mockImplementation(async (input:{method:string;path:string;key?:string})=>{
    if(input.path.endsWith("/target-check"))return {state:"complete",targetId};
    if(input.method==="POST") {posted=true;throw Object.assign(new Error("unknown"),{code:"OUTCOME_UNKNOWN"});}
    return {...selection,preparationId,...(posted?{targetId,stages:["target"],targetStage:{key,digest:"a".repeat(64),version:"7"}}:{})};
  });
  fixture.readCommand.mockResolvedValue({record:{id:second}});
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  key=fixture.request.mock.calls.find(([input])=>input.path.endsWith("/target"))?.[0].key ?? "";
  await screen.findByRole("alert");
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByText("价格和图片保存结果待核实。")).toBeVisible();
  expect(screen.queryByRole("button",{name:"核对 Shopify 草稿资料"})).toBeNull();
  expect(fixture.readCommand).toHaveBeenCalledWith(expect.objectContaining({route:"save-target",key:expect.any(String)}),expect.any(AbortSignal));
  expect(fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"))).toHaveLength(1);
});
afterEach(cleanup);

const adopted = {itemId, taskId:second, proposalId:first, version:"7", title:"保温托盘"};
function fromReview() {
  render(<ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
    canManage canSubmit appliedCopy={adopted} onClose={vi.fn()} onChanged={vi.fn()}/>);
}

it.each([
  {...selection,itemId:second,selectedProduct:secondProduct},
  {...selection,selectedProduct:{...firstProduct,itemId:second}},
  {...selection,selectedProduct:{...firstProduct,boundVersion:"6"}},
])("does not continue a different listing from the applied title (%#)",async result=>{
  fixture.request.mockResolvedValue(result);
  fromReview();
  expect(await screen.findByRole("alert")).toHaveTextContent("与这次采用的商品或版本不符");
  expect(screen.queryByText("所选商品")).toBeNull();
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
});

it("withdraws unbound manual selection when the original message is no longer eligible",async()=>{
  fixture.request.mockResolvedValue({bound:false});
  const component=(allowed:boolean)=><ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
    canManage canSubmit manualAllowed={allowed} onClose={vi.fn()} onChanged={vi.fn()}/>;
  const {rerender}=render(component(true));
  await screen.findByRole("option",{name:"Shopify Test"});
  fireEvent.change(screen.getByLabelText("目标店铺"),{target:{value:storeId}});
  rerender(component(false));
  expect(await screen.findByText(/无法核实这条消息可用于手动刊登/)).toBeVisible();
  expect(screen.queryByLabelText("目标店铺")).toBeNull();
  expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
});

it("offers only the applied item and checks the returned binding before continuing",async()=>{
  fixture.request.mockResolvedValueOnce({bound:false}).mockResolvedValueOnce({...selection,selectedProduct:secondProduct});
  fromReview();
  await screen.findByRole("option",{name:"Shopify Test"});
  expect(screen.getByText("保温托盘")).toBeVisible();
  expect(screen.queryByText("继续已有刊登或 Shopify 草稿")).toBeNull();
  fireEvent.change(screen.getByLabelText("目标店铺"),{target:{value:storeId}});
  expect(fixture.request).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button",{name:"使用此消息已采用的标题"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("与这次采用的商品或版本不符");
  expect(fixture.request.mock.calls[1][0]).toMatchObject({path:path(first),method:"POST"});
  expect(fixture.request.mock.calls[1][0].body).toEqual({itemId,storeId,taskId:second,proposalId:first});
  expect(screen.queryByText("咖啡磨豆机")).toBeNull();
});

it("uses the reviewed description without sending its text and blocks the bind after losing eligibility",async()=>{
  fixture.request.mockResolvedValueOnce({bound:false}).mockResolvedValueOnce({...selection,selectedProduct:secondProduct});
  const adoptedDescription={itemId,taskId:second,proposalId:first,version:"7",description:"Approved description",reviewId:first,publicationId:"review:approved"};
  const component=(eligible:boolean)=><ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
    canManage canSubmit appliedCopy={adoptedDescription} adoptedEligible={eligible} onClose={vi.fn()} onChanged={vi.fn()}/>;
  const {rerender}=render(component(true));
  await screen.findByRole("option",{name:"Shopify Test"});
  expect(screen.getByText("Approved description")).toBeVisible();
  expect(screen.queryByText("继续已有刊登或 Shopify 草稿")).toBeNull();
  fireEvent.change(screen.getByLabelText("目标店铺"),{target:{value:storeId}});
  rerender(component(false));
  expect(screen.queryByText("Approved description")).toBeNull();
  expect(screen.getByRole("button",{name:"使用此消息已采用的描述"})).toBeDisabled();
  expect(fixture.request).toHaveBeenCalledTimes(1);
  rerender(component(true));
  fireEvent.click(screen.getByRole("button",{name:"使用此消息已采用的描述"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("与这次采用的商品或版本不符");
  expect(fixture.request.mock.calls[1][0].body).toEqual({itemId,storeId,taskId:second,proposalId:first});
});

it("reopens the editor after an explicit pre-write rejection and allows a new manual save", async () => {
  const owner = {...scope, memberId:"member", conversation, message:first};
  const otherOwner = {...owner, message:second};
  const otherIntent = {
    version:1 as const, ...otherOwner, key:"983b4bfd-4541-4e71-bb2a-000000000091",
    command:{sourceId,storeId,expectedRevision:0,effectiveVersion:"7",shopify:{currency:"USD",prices:["12.50"]}},
  };
  saveTargetIntent(otherIntent);
  fixture.request.mockImplementation(async (input:{method:string}) => {
    if(input.method==="POST") throw Object.assign(new Error("invalid"),{code:"INVALID_REQUEST",commandAccepted:false});
    return selection;
  });
  const workspace = open(first);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("价格和图片未保存。请按店铺当前币种核对售价后重新保存。");
  expect(screen.getByRole("button",{name:"保存价格和图片"})).toBeVisible();
  expect(listTargetIntents(owner)).toEqual([]);
  expect(listTargetIntents(otherOwner)).toEqual([otherIntent]);
  const writes = () => fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"));
  expect(writes()).toHaveLength(1);
  workspace.unmount();
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  expect(writes()).toHaveLength(1);
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  await screen.findByRole("alert");
  expect(writes()).toHaveLength(2);
  expect(writes()[0][0].key).not.toBe(writes()[1][0].key);
});

it("keeps an unproven invalid response pending on reopen", async () => {
  fixture.request.mockImplementation(async (input:{method:string;path:string}) => {
    if(input.path.endsWith("/target-check")) return {state:"pending"};
    if(input.method==="POST") throw Object.assign(new Error("invalid"),{code:"INVALID_REQUEST"});
    return selection;
  });
  const workspace = open(first);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  await screen.findByText("价格和图片保存结果待核实。");
  workspace.unmount();
  open(first);
  expect(await screen.findByText("价格和图片保存结果待核实。")).toBeVisible();
  expect(screen.queryByRole("button",{name:"保存价格和图片"})).toBeNull();
  expect(fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"))).toHaveLength(1);
});

it("sends the target key once even when saving is clicked again while the request is in flight", async () => {
  let rejectSave!: (reason: Error) => void;
  const pendingSave = new Promise((_,reject)=>{rejectSave=reject;});
  fixture.request.mockImplementation(async (input:{method:string}) => input.method==="POST" ? pendingSave : selection);
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  const save = await screen.findByRole("button",{name:"保存价格和图片"});
  fireEvent.click(save);
  fireEvent.click(save);
  expect(fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"))).toHaveLength(1);
  rejectSave(Object.assign(new Error("invalid"),{code:"INVALID_REQUEST",commandAccepted:false}));
  await screen.findByText(/价格和图片未保存/);
  expect(fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"))).toHaveLength(1);
});

it("does not send a price save if the recovery record cannot be stored",async()=>{
  fixture.request.mockResolvedValue(selection);
  const denied=vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new Error("storage unavailable")});
  try {
    open(first);
    fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
    fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
    await screen.findByRole("alert");
    expect(fixture.request.mock.calls.filter(([input])=>input.method==="POST")).toHaveLength(0);
    expect(screen.getByRole("button",{name:"保存价格和图片"})).toBeVisible();
  } finally {denied.mockRestore();}
});

it.each([false,true])("resolves only the losing window while preserving the other request (winner complete=%s)",async completed=>{
  const owner={...scope,memberId:"member",conversation,message:first};
  const key="983b4bfd-4541-4e71-bb2a-000000000091",winner="983b4bfd-4541-4e71-bb2a-000000000092";
  const command={sourceId,storeId,expectedRevision:0,effectiveVersion:"7",shopify:{currency:"USD",prices:["12.50"]}};
  saveTargetIntent({version:1,...owner,key,command});
  fixture.request.mockImplementation(async (input:{path:string})=> input.path.endsWith("/target-check")?
    {state:"superseded"}:{...selection,stages:["target"],targetStage:{key:winner,digest:"a".repeat(64),version:"7"},...(completed?{targetId}:{})});
  open(first);
  expect(await screen.findByText(/本次价格保存未生效/)).toBeVisible();
  expect(listTargetIntents(owner)).toEqual([]);
  if(!completed)expect(screen.getByText("价格和图片保存结果待核实。")).toBeVisible();
  expect(fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"))).toHaveLength(0);
});

it("keeps the original intake open for preview after its price and gallery are verified",async()=>{
  const onClose=vi.fn();
  let key="";
  fixture.request.mockImplementation(async(input:{method:string;path:string;key?:string})=>{
    if(input.path.endsWith("/target-check"))return {state:"complete",targetId};
    if(input.method==="POST")key=input.key??"";
    return {...selection,preparationId:second,...(key?{targetId,stages:["target"],targetStage:{key,digest:"a".repeat(64),version:"7"}}:{})};
  });
  render(<ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
    canManage canSubmit intakeProduct={{id:itemId}} onClose={onClose} onChanged={vi.fn()}/>);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  await waitFor(()=>expect(fixture.readCommand).toHaveBeenCalled());
  expect(await screen.findByRole("button",{name:"核对 Shopify 草稿资料"})).toBeEnabled();
  expect(onClose).not.toHaveBeenCalled();
});
it("will not offer another item's bound listing on the saved Chat card",async()=>{
  fixture.request.mockResolvedValue({...selection,itemId:second,selectedProduct:secondProduct});
  render(<ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
    canManage canSubmit intakeProduct={{id:itemId}} onClose={vi.fn()} onChanged={vi.fn()}/>);
  expect(await screen.findByText(/原消息的刊登记录与/)).toBeVisible();
  expect(screen.queryByText(secondProduct.title)).toBeNull();
});
it("keeps the original message open after an explicit price edit on a reopened listing",async()=>{
  const onClose=vi.fn();
  let key="";
  fixture.request.mockImplementation(async (input:{method:string;path:string;key?:string})=>{
    if(input.path.endsWith("/target-check"))return {state:"complete",targetId};
    if(input.method==="POST"){key=input.key??"";return {...selection,targetId,stages:["target"]};}
    return key?{...selection,targetId,stages:["target"],targetStage:{key,digest:"a".repeat(64),version:"7"}}:selection;
  });
  open(first,onClose);
  expect(await screen.findByRole("region",{name:"核对商品刊登"})).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
  const edit=await screen.findByRole("button",{name:"编辑价格和图片"});
  edit.focus();
  fireEvent.click(edit);
  fireEvent.click(screen.getByRole("button",{name:"返回原消息"}));
  expect(edit).toHaveFocus();
  fireEvent.click(edit);
  expect(screen.getByRole("dialog",{name:"编辑价格和图片"})).toBeVisible();
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  await waitFor(()=>expect(fixture.readCommand).toHaveBeenCalled());
  await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
  expect(onClose).not.toHaveBeenCalled();
  expect(screen.getByRole("region",{name:"核对商品刊登"})).toBeVisible();
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    method:"POST",path:path(first)+"/target",body:expect.objectContaining({effectiveVersion:"7",sourceId,storeId}),key:expect.any(String),
  }));
  expect(fixture.request).not.toHaveBeenCalledWith(expect.objectContaining({path:path(second)}));
});

it.each([true,false])("checks the original uncertain price save before continuing (confirmed=%s)",async confirmed=>{
  const preparationId="983b4bfd-4541-4e71-bb2a-000000000090";
  let postAttempted=false,key="";
  fixture.request.mockImplementation(async (input:{method:string;path:string;key?:string})=>{
    if(input.path.endsWith("/target-check"))return confirmed?{state:"complete",targetId}:{state:"pending"};
    if(input.method==="POST") {
      postAttempted=true;
      key=input.key??"";
      throw Object.assign(new Error("unknown"),{code:"OUTCOME_UNKNOWN"});
    }
    if(!postAttempted) return {...selection,preparationId};
    return {...selection,preparationId,stages:["target"],...(confirmed?{targetId,targetStage:{key,digest:"a".repeat(64),version:"7"}}:{})};
  });
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  await screen.findByRole("alert");
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  if(confirmed) {
    expect(await screen.findByRole("button",{name:"核对 Shopify 草稿资料"})).toBeEnabled();
  } else {
    expect(await screen.findByText("价格和图片保存结果待核实。")).toBeVisible();
    expect(screen.queryByRole("button",{name:"核对 Shopify 草稿资料"})).toBeNull();
  }
  expect(screen.queryByRole("button",{name:"保存价格和图片"})).toBeNull();
  expect(fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"))).toHaveLength(1);
});

it("keeps an unobserved price save pending when the listing has not recorded the stage",async()=>{
  let attempted=false;
  fixture.request.mockImplementation(async (input:{method:string;path:string})=>{
    if(input.path.endsWith("/target-check"))return {state:"pending"};
    if(input.method==="POST") {
      attempted=true;
      throw Object.assign(new Error("unknown"),{code:"OUTCOME_UNKNOWN"});
    }
    return selection;
  });
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  await screen.findByRole("alert");
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByText("价格和图片保存结果待核实。")).toBeVisible();
  expect(attempted).toBe(true);
  expect(screen.queryByRole("button",{name:"保存价格和图片"})).toBeNull();
  expect(fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"))).toHaveLength(1);
});

it("retains an uncertain price save after the message workspace is reopened",async()=>{
  fixture.request.mockImplementation(async (input:{method:string;path:string})=>{
    if(input.path.endsWith("/target-check"))return {state:"pending"};
    if(input.method==="POST") throw Object.assign(new Error("unknown"),{code:"OUTCOME_UNKNOWN"});
    return selection;
  });
  const workspace=open(first);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  await screen.findByRole("alert");
  workspace.unmount();
  open(first);
  expect(await screen.findByText("价格和图片保存结果待核实。")).toBeVisible();
  expect(screen.queryByRole("button",{name:"编辑价格和图片"})).toBeNull();
  expect(fixture.request.mock.calls.filter(([input])=>input.path.endsWith("/target"))).toHaveLength(1);
});

it("opens saved source and target data without transferring or requiring new prices",async()=>{
  const preparationId="983b4bfd-4541-4e71-bb2a-000000000090";
  fixture.preparations.mockResolvedValue({items:[{id:preparationId,name:"已有保温盘"}]});
  fixture.sources.mockResolvedValue({items:[{id:sourceId,source:{kind:"own"}}]});
  fixture.request.mockImplementation(async (input:{method:string})=> input.method==="POST"?
    {...selection,preparationId}:{bound:false});
  open(first);
  fireEvent.change(await screen.findByLabelText("目标店铺"),{target:{value:""}});
  await screen.findByRole("option",{name:"Shopify Test"});
  fireEvent.change(screen.getByLabelText("目标店铺"),{target:{value:storeId}});
  fireEvent.click(screen.getByText("继续已有刊登或 Shopify 草稿"));
  await screen.findByRole("option",{name:"已有保温盘"});
  fireEvent.change(screen.getByLabelText("已有刊登"),{target:{value:preparationId}});
  fireEvent.click(await screen.findByRole("button",{name:"核对已有资料"}));
  expect(await screen.findByRole("button",{name:"核对 Shopify 草稿资料"})).toBeEnabled();
  expect(screen.queryByRole("button",{name:"使用这件商品"})).not.toBeInTheDocument();
  expect(screen.queryByRole("button",{name:"保存价格和图片"})).not.toBeInTheDocument();
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    method:"POST",path:path(first),body:{itemId,storeId,sourceId},
  }));
});

it("does not infer activation from permission to continue",async()=>{
  const continuation={sourceId,storeId,receiptId:draftId,previewHash:"a".repeat(64),expiresAt:"2026-12-09T23:50:00Z"};
  fixture.request.mockResolvedValue({...selection,draft,stages:["publish"],channel:{
    ...channel,published:false,active:false,observed:false,canContinue:true,continuation,
  }});
  open(first);
  expect(await screen.findByRole("button",{name:"继续发布到在线商店"})).toBeVisible();
  expect(screen.queryByText(/已启用/)).toBeNull();
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
});

it("only continues a confirmed unsent stage after an explicit click",async()=>{
  const continuation={sourceId,storeId,receiptId:draftId,previewHash:"a".repeat(64),expiresAt:"2026-12-09T23:50:00Z"};
  fixture.request.mockResolvedValue({...selection,draft,stages:["publish"],channel:{
    ...channel,published:false,observed:true,canContinue:true,continuation,activation:"succeeded",
  }});
  open(first);
  const action=await screen.findByRole("button",{name:"继续发布到在线商店"});
  expect(screen.getByText(/已启用.*待发布/)).toBeVisible();
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
  fireEvent.click(action);
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    method:"POST",path:path(first)+"/continue-publication",
  })));
  expect(fixture.request).not.toHaveBeenCalledWith(expect.objectContaining({method:"POST",path:path(first)+"/publish"}));
});

it("confirms only the unsent Online Store phase and reads back the original message",async()=>{
  const confirmation={previewHash:"b".repeat(64),expiresAt:"2026-12-09T23:50:00Z"};
  const target={...channel,receiptId:draftId,publicationId:"gid://shopify/Publication/77",activation:"succeeded"};
  const delivery={marketId:"gid://shopify/Market/10",country:"US",digest:"d".repeat(64),version:2};
  const deliveryCheck={groups:[{id:"standard",option:"Standard - Toronto",rates:[{currency:"USD",price:"8",min:"0"}],freeOver:"70"}]};
  let published=false;
  fixture.request.mockImplementation(async (input:{route:string})=>{
    if (input.route==="message-listing-recovery-preview") return {
      sourceId,storeId,receiptId:draftId,productId:target.productId,publicationId:target.publicationId,
      title:"Steel thermal tray",shopDomain:"test.myshopify.com",delivery,deliveryCheck,...confirmation,
    };
    if (input.route==="message-listing-recovery-confirm") published=true;
    return {...selection,draft,stages:["publish"],channel:{...target,published,
      publication:published?"succeeded":"not_sent",recoveryAvailable:!published}};
  });
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"核对发布信息"}));
  expect(await screen.findByText(/Standard - Toronto.*USD 8.*70.*免邮/)).toBeVisible();
  expect(fixture.request).not.toHaveBeenCalledWith(expect.objectContaining({path:path(first)+"/resume-publication"}));
  fireEvent.click(await screen.findByRole("button",{name:/^确认发布到在线商店$/}));
  expect(await screen.findByText(/已发布到在线商店/)).toBeInTheDocument();
  expect(fixture.request.mock.calls.filter(([request])=>request.method==="POST").map(([request])=>request.path))
    .toEqual([path(first)+"/resume-publication-preview",path(first)+"/resume-publication"]);
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({path:path(first)+"/resume-publication",body:confirmation}));
});

it("reuses the stored confirmation on reopen before the successor has acquired a send attempt",async()=>{
  const recoveryContinuation={key:second,previewHash:"c".repeat(64),expiresAt:"2026-12-09T23:50:00Z"};
  fixture.request.mockResolvedValue({...selection,draft,stages:["publish"],channel:{
    ...channel,published:false,activation:"succeeded",publication:"not_sent",recoveryContinuation,
  }});
  open(first);
  const action=await screen.findByRole("button",{name:"继续已确认的发布"});
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
  fireEvent.click(action);
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    method:"POST",path:path(first)+"/resume-publication",key:second,
    body:{previewHash:recoveryContinuation.previewHash,expiresAt:recoveryContinuation.expiresAt},
  })));
});

it("uses each message's saved receipt on reopen without issuing another publication",async()=>{
  fixture.request.mockImplementation(async (input:{path:string})=> input.path===path(first)?
    {...selection,selectedProduct:firstProduct,draft,channel,stages:["publish"]}:
    {...selection,itemId:second,selectedProduct:secondProduct,stages:["publish"]});
  const firstView=open(first);
  expect(await screen.findByText(firstProduct.title)).toBeVisible();
  expect(await screen.findByText(/已发布到在线商店/)).toBeInTheDocument();
  expect(screen.getByText(/Shopify 商品编号 55/)).toBeInTheDocument();
  firstView.unmount();
  open(second);
  expect(await screen.findByText(secondProduct.title)).toBeVisible();
  expect(screen.queryByText(firstProduct.title)).not.toBeInTheDocument();
  expect(await screen.findByText(/发布结果待确认/)).toBeInTheDocument();
  expect(screen.queryByText(/Shopify 商品编号 55/)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(3));
  expect(fixture.request.mock.calls.map(([input])=>[input.method,input.path]))
    .toEqual([["GET",path(first)],["GET",path(second)],["GET",path(second)]]);
});

it("accepts titles at the Review adoption byte limit on every listing view response",()=>{
  const adoptedTitle="款".repeat(1000)+"x".repeat(1096);
  const overLimit="款".repeat(1366);
  const selectedProduct={...firstProduct,title:adoptedTitle};
  const view={...selection,selectedProduct};
  for (const route of ["message-listing-read","message-listing-bind","message-listing-action","message-listing-continue","message-listing-recovery-confirm"] as const) {
    const parsed=parseAIWorkbenchResponse(route,200,view);
    expect(parsed).not.toBeNull();
    expect(parsed).toEqual(view);
    expect(parseAIWorkbenchResponse(route,200,{...view,selectedProduct:{...selectedProduct,title:overLimit}})).toBeNull();
    expect(parseAIWorkbenchResponse(route,200,{...view,selectedProduct:{...selectedProduct,boundVersion:7}})).toBeNull();
  }
});

it("shows the selected product and next action before any listing materials exist",async()=>{
  fixture.request.mockResolvedValue({...selection,sourceId:undefined,storeName:"Shopify Test"});
  open(first);
  expect(await screen.findByText(firstProduct.title)).toBeVisible();
  expect(screen.getByText("Shopify Test")).toBeVisible();
  expect(screen.getByText("请确认要刊登的商品。")).toBeVisible();
  expect(screen.getByRole("button",{name:"使用这件商品"})).toBeEnabled();
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
});

it("keeps a selection with an unknown current version read-only",async()=>{
  fixture.request.mockResolvedValue({bound:true,itemId,storeId,storeName:"Shopify Test",stale:true,
    selectedProduct:{itemId,productKey:"tray",boundVersion:"7"}});
  open(first);
  expect(await screen.findByText("已选商品")).toBeVisible();
  expect(screen.getByText(/暂时无法核对最新商品资料/)).toBeVisible();
  expect(screen.getByRole("button",{name:"使用这件商品"})).toBeDisabled();
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
});

it("hides the selected product when rechecking the original listing is denied",async()=>{
  fixture.request.mockResolvedValueOnce({...selection,selectedProduct:firstProduct}).mockRejectedValueOnce(new Error("NOT_FOUND"));
  open(first);
  expect(await screen.findByText(firstProduct.title)).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(screen.queryByText(firstProduct.title)).not.toBeInTheDocument();
  expect(screen.queryByRole("button",{name:"编辑价格和图片"})).not.toBeInTheDocument();
});

it("guides a stale pre-draft selection back to the same conversation without rebinding",async()=>{
  fixture.request.mockResolvedValue({...selection,stale:true});
  render(<ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
    canManage canSubmit canPrepareInChat onClose={vi.fn()} onChanged={vi.fn()}/>);
  expect(await screen.findByText(/商品刊登.*自有商品库/)).toBeVisible();
  expect(screen.queryByRole("list",{name:"刊登进度"})).toBeNull();
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
});

it("keeps the old draft readable while disabling confirmation for a stale selection",async()=>{
  fixture.request.mockResolvedValue({...selection,draft,stale:true,selectedProduct:{...firstProduct,currentVersion:"8"}});
  open(first);
  expect(await screen.findByText("已创建 Shopify 草稿")).toBeInTheDocument();
  expect(screen.queryByRole("dialog")).toBeNull();
  fireEvent.click(screen.getByText("商品资料记录"));
  expect(screen.getByRole("dialog",{name:"商品资料记录"})).toBeVisible();
  expect(screen.getByText("所选商品版本")).toBeVisible();
  expect(screen.getByText("7")).toBeVisible();
  expect(screen.getByText("当前商品版本")).toBeVisible();
  expect(screen.getByText("8")).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"返回原消息"}));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(fixture.request).toHaveBeenCalledTimes(1);
  expect(screen.getByRole("button",{name:"核对发布信息"})).toBeDisabled();
  expect(fixture.preview).not.toHaveBeenCalled();
});


it.each(["USD","CAD"])("checks the original tray prices before binding and after reopening with current shop currency %s",async currency=>{
  const preparationId="983b4bfd-4541-4e71-bb2a-000000000090";
  const title="[SHUOMI QA #1846] Harbor Desk Tray — Synthetic Preview";
  const variants=[{sku:"QA-1846-INK",price:"12.50"},{sku:"QA-1846-SAND",price:"14.50"}];
  const source={id:sourceId,collectionItemId:itemId,source:{kind:"own",version:"1",publicationId:sourceId,productKey:"tray"}};
  const product={title,variants:variants.map((variant,index)=>({sku:variant.sku,attributes:[{name:"Color",value:index===0?"Ink":"Sand"}]}))};
  fixture.preparations.mockResolvedValue({items:[{id:preparationId,name:"原托盘刊登"}]});
  fixture.sources.mockResolvedValue({items:[source]});
  fixture.existing.mockResolvedValue({...draft,shopify:{id:"gid://shopify/Product/10963516719269"}});
  fixture.record.mockResolvedValue({id:targetId,source,merchant:{store_id:storeId},revision:1,effectiveVersion:"1",
    input:{shopify:{prices:variants.map(variant=>variant.price)}},shopify:{title,currency:"USD",variants}});
  fixture.rules.mockResolvedValue({merchant:{store_id:storeId},shopify:{currency,productCheck:{priceCount:2}}});
  const supply=await import("@/lib/api/supply-chain");
  const readSource=vi.spyOn(supply,"readSupplySource").mockResolvedValue({source,product,images:[]} as unknown as Awaited<ReturnType<typeof supply.readSupplySource>>);
  let bound=false;
  fixture.request.mockImplementation(async (request:{method:string})=>{
    if(request.method==="POST") bound=true;
    return bound?{...selection,draft:{...draft,shopify:{id:"gid://shopify/Product/10963516719269"}}}:{bound:false};
  });

  const original=open(first);
  await screen.findByRole("option",{name:"Shopify Test"});
  fireEvent.change(screen.getByLabelText("目标店铺"),{target:{value:storeId}});
  fireEvent.click(screen.getByText("继续已有刊登或 Shopify 草稿"));
  await screen.findByRole("option",{name:"原托盘刊登"});
  fireEvent.change(screen.getByLabelText("已有刊登"),{target:{value:preparationId}});
  fireEvent.click(await screen.findByRole("button",{name:"查询已有草稿"}));
  const sand=await screen.findByRole("textbox",{name:/QA-1846-SAND/});
  expect(screen.getByRole("textbox",{name:/QA-1846-INK/})).toHaveValue("12.50");
  expect(sand).toHaveValue("14.50");
  fireEvent.change(sand,{target:{value:""}});
  expect(screen.getByText("请补充售价（USD）：QA-1846-SAND。")).toBeVisible();
  expect(screen.queryByRole("button",{name:"保存待上传资料"})).not.toBeInTheDocument();
  expect(fixture.rules).toHaveBeenCalledWith(expect.anything(),expect.objectContaining({sourceId,storeId,effectiveVersion:"1"}),expect.any(AbortSignal));
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
  expect(fixture.inventory).not.toHaveBeenCalled();

  fireEvent.click(screen.getByRole("button",{name:"核对这份原 Shopify 草稿"}));
  await screen.findByText("已创建 Shopify 草稿");
  original.unmount();
  open(first);
  expect(await screen.findByText(/刊登资料 · 2 个规格/)).toBeVisible();
  expect(screen.getByText(/QA-1846-INK/).closest("li")).toHaveTextContent("USD 12.50");
  expect(screen.getByText(/QA-1846-SAND/).closest("li")).toHaveTextContent("USD 14.50");
  expect(fixture.record).toHaveBeenCalledWith(expect.anything(),targetId,expect.any(AbortSignal));
  expect(fixture.request.mock.calls.map(([r])=>[r.method,r.path,r.body])).toEqual([
    ["GET",path(first),undefined],
    ["POST",path(first),{itemId,storeId,sourceId,draftReceiptId:draftId}],
    ["GET",path(first),undefined],
  ]);
  readSource.mockRestore();
});

it("requires a read after an ambiguous publication response before offering any more actions",async()=>{
  fixture.request.mockImplementation(async input=>{
    if(input.method==="POST") throw Object.assign(new Error("unknown"),{code:"OUTCOME_UNKNOWN"});
    return {...selection,draft};
  });
  fixture.preview.mockResolvedValue({productId:draft.shopify.id,title:"Tray",shopDomain:"demo.myshopify.com"});
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"核对发布信息"}));
  fireEvent.click(await screen.findByRole("button",{name:"确认发布到在线商店"}));
  await screen.findByRole("alert");
  expect(screen.queryByRole("button",{name:"核对发布信息"})).toBeNull();
  expect(screen.getByRole("button",{name:"查看最新状态"})).toBeEnabled();
  expect(fixture.request.mock.calls.filter(([input])=>input.method==="POST")).toHaveLength(1);
});

it("automatically reconciles the original publication once after a lost response without another send",async()=>{
 let sent=false;
 fixture.request.mockImplementation(async input=>{
  if(input.method==="POST"){sent=true;throw Object.assign(new Error("unknown"),{code:"OUTCOME_UNKNOWN"});}
  return sent?{...selection,draft,stages:["draft","publish"],channel}:{...selection,draft};
 });
 fixture.preview.mockResolvedValue({productId:draft.shopify.id,title:"Tray",shopDomain:"demo.myshopify.com"});
 open(first);
 fireEvent.click(await screen.findByRole("button",{name:"核对发布信息"}));
 fireEvent.click(await screen.findByRole("button",{name:"确认发布到在线商店"}));
 await screen.findByText("已发布到在线商店",{}, {timeout:3500});
 expect(fixture.request.mock.calls.filter(([i])=>i.method==="POST")).toHaveLength(1);
 expect(fixture.request.mock.calls.at(-1)?.[0]).toMatchObject({method:"GET",route:"message-listing-read"});
});

it("does not unlock draft creation on an inconclusive automatic read",async()=>{
 fixture.request.mockResolvedValue({...selection,stages:["draft"],draft:{sourceId,storeId,shopifyAttemptStatus:"outcome_unknown"}});
 open(first);
 await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(2),{timeout:3000});
 expect(fixture.request.mock.calls.every(([input])=>input.method==="GET")).toBe(true);
 expect(screen.queryByRole("button",{name:"确认创建草稿"})).toBeNull();
 cleanup();
});

const tick=async(ms:number)=>act(async()=>{await vi.advanceTimersByTimeAsync(ms);});
const pendingDraft={...selection,planId:second,targetId,stages:["draft"],draft:{sourceId,storeId,shopifyAttemptStatus:"claimed"}};
const readyDraft={...originalResult,planId:second};
const verifiedDraft={...draft,shopifyStatus:{id:draft.shopify.id,status:"DRAFT",media:["READY"]}};

function openDraftPlan() {
  const plan={id:second,revision:1,input:{storeId,publicationMode:"platform_draft"}};
  const view={...selection,planId:plan.id,targetId,stages:["target","plan"]};
  const preview={plan,hash:"a".repeat(64),items:[{item:{sourceId},step:"upload",facts:{
    target:{recordId:targetId},shopifyConfirmation:{
      shopDomain:"test.myshopify.com",title:"Tray",description:"Tray",currency:"USD",
      variants:[{sku:"TRAY-01",price:"9.90"}],images:[{url:"https://images.example/white.png"}],
    },
  }}]};
  fixture.plan.mockResolvedValue(plan);
  fixture.request.mockResolvedValue(view);
  return {plan,preview};
}

it("retries a temporarily unavailable preview on the same plan without creating a draft",async()=>{
  const {plan,preview}=openDraftPlan();
  fixture.planPreview.mockRejectedValueOnce(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",503)).mockResolvedValueOnce(preview);
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"预览草稿"}));
  expect(await screen.findByRole("button",{name:"确认创建草稿"})).toBeEnabled();
  expect(fixture.planPreview).toHaveBeenCalledTimes(2);
  for(const call of fixture.planPreview.mock.calls)expect(call).toEqual([scope,plan.id,{expectedRevision:1,sourceIds:[sourceId]},expect.any(AbortSignal)]);
  expect(fixture.request.mock.calls.every(([input])=>input.method==="GET")).toBe(true);
});

it("keeps the saved plan and explains when the draft preview remains unavailable",async()=>{
  openDraftPlan();
  fixture.planPreview.mockRejectedValue(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",503));
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"预览草稿"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("商品资料已保存。暂时无法读取草稿预览，本次尚未提交 Shopify 草稿。");
  expect(screen.getByRole("button",{name:"预览草稿"})).toBeEnabled();
  expect(screen.queryByRole("button",{name:"确认创建草稿"})).toBeNull();
  expect(fixture.planPreview).toHaveBeenCalledTimes(2);
  expect(fixture.request.mock.calls.every(([input])=>input.method==="GET")).toBe(true);
});

it("does not retry a preview that lost store access",async()=>{
  openDraftPlan();
  fixture.planPreview.mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"预览草稿"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("当前账号无权");
  expect(fixture.planPreview).toHaveBeenCalledOnce();
  expect(fixture.request.mock.calls.every(([input])=>input.method==="GET")).toBe(true);
});

it("refreshes a definitively rejected preview and requires a new confirmation",async()=>{
  const {preview}=openDraftPlan();
  const updated={...preview,hash:"b".repeat(64)};
  fixture.planPreview.mockResolvedValueOnce(preview).mockResolvedValueOnce(updated);
  fixture.request.mockImplementation(async input=>{
    if(input.method==="POST")throw Object.assign(new Error(),{code:"PROPOSAL_STALE",commandAccepted:false});
    return {...selection,planId:second,targetId,stages:["target","plan"]};
  });
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"预览草稿"}));
  fireEvent.click(await screen.findByRole("button",{name:"确认创建草稿"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("本次没有提交 Shopify 草稿，请确认最新预览");
  expect(await screen.findByRole("button",{name:"确认创建草稿"})).toBeEnabled();
  expect(fixture.planPreview).toHaveBeenCalledTimes(2);
  expect(fixture.request.mock.calls.filter(([input])=>input.method==="POST")).toHaveLength(1);
});

it("looks up the original draft after an ambiguous confirmation without repeating the preview or write",async()=>{
  const {preview}=openDraftPlan();
  fixture.planPreview.mockResolvedValueOnce(preview);
  fixture.status.mockResolvedValue(verifiedDraft);
  let sent=false;
  fixture.request.mockImplementation(async input=>{
    if(input.method==="POST"){
      sent=true;
      throw Object.assign(new Error(),{code:"OUTCOME_UNKNOWN"});
    }
    return sent ? readyDraft : {...selection,planId:second,targetId,stages:["target","plan"]};
  });
  open(first);
  fireEvent.click(await screen.findByRole("button",{name:"预览草稿"}));
  fireEvent.click(await screen.findByRole("button",{name:"确认创建草稿"}));
  expect(await screen.findByText("已向 Shopify 核对，商品仍为草稿。",{}, {timeout:3000})).toBeVisible();
  expect(fixture.planPreview).toHaveBeenCalledOnce();
  expect(fixture.request.mock.calls.filter(([input])=>input.method==="POST")).toHaveLength(1);
});

it.each([7375,8249,23500,59900])("automatically verifies a draft receipt arriving after %i ms without resubmission",async latency=>{
  vi.useFakeTimers();
  try{
    const start=Date.now();
    fixture.request.mockResolvedValueOnce({...pendingDraft,draft:undefined,draftCanContinue:true})
      .mockImplementation(async()=>Date.now()-start>=latency ? readyDraft : pendingDraft);
    fixture.status.mockResolvedValue(verifiedDraft);
    open(first);
    await tick(0);
    fireEvent.click(screen.getByRole("button",{name:"继续保存原草稿"}));
    await tick(0);
    // Flush React between reads so the receipt can cancel subsequent checks.
    for(let ms=0;ms<(latency<10000?12000:70000);ms+=1000)await tick(1000);
    expect(screen.queryByText("已向 Shopify 核对，商品仍为草稿。")).toBeInTheDocument();
    expect(fixture.status).toHaveBeenCalledExactlyOnceWith(scope,sourceId,storeId,expect.any(AbortSignal),draftId);
    const calls=fixture.request.mock.calls.map(([input])=>input);
    expect(calls.filter(input=>input.method!=="GET")).toEqual([expect.objectContaining({method:"POST",path:path(first)+"/continue-draft"})]);
    expect(calls.filter(input=>input.method==="GET").every(input=>input.path===path(first))).toBe(true);
    await tick(120000);
    expect(fixture.request).toHaveBeenCalledTimes(calls.length);
  }finally{vi.useRealTimers();}
});

it("keeps draft checks bounded and offers a manual refresh only as fallback",async()=>{
  vi.useFakeTimers();
  try{
    fixture.request.mockResolvedValue(pendingDraft);
    open(first);
    await tick(0);
    expect(screen.getByText(/正在自动核对 Shopify 草稿/)).toBeVisible();
    expect(screen.queryByText(/草稿创建结果待确认，请查看最新状态/)).toBeNull();
    await tick(120000);
    expect(screen.getByText(/草稿创建结果待确认，请查看最新状态/)).toBeVisible();
    const attempts=fixture.request.mock.calls.length;
    expect(attempts).toBeLessThanOrEqual(11);
    await tick(120000);
    expect(fixture.request).toHaveBeenCalledTimes(attempts);
    fixture.request.mockResolvedValue(readyDraft);
    fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
    await tick(0);
    expect(screen.getByText("已创建 Shopify 草稿")).toBeVisible();
    expect(fixture.request.mock.calls.every(([input])=>input.method==="GET")).toBe(true);
  }finally{vi.useRealTimers();}
});

it("resumes a hidden draft without spending its checks or reading after unmount",async()=>{
  vi.useFakeTimers();
  const visibility=vi.spyOn(document,"visibilityState","get").mockReturnValue("hidden");
  try{
    fixture.request.mockResolvedValue(pendingDraft);
    const panel=open(first);
    await tick(0);
    await tick(90000);
    expect(fixture.request).toHaveBeenCalledOnce();
    visibility.mockReturnValue("visible");
    fireEvent(document,new Event("visibilitychange"));
    await tick(900);
    expect(fixture.request).toHaveBeenCalledTimes(2);
    panel.unmount();
    await tick(120000);
    expect(fixture.request).toHaveBeenCalledTimes(2);
  }finally{visibility.mockRestore();vi.useRealTimers();}
});

it("does not overlap a slow manual read or spend the draft budget while busy",async()=>{
  vi.useFakeTimers();
  try{
    const pending=Promise.withResolvers<typeof pendingDraft>();
    fixture.request.mockResolvedValueOnce(pendingDraft).mockReturnValueOnce(pending.promise).mockResolvedValue(readyDraft);
    open(first);
    await tick(0);
    fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
    await tick(70000);
    expect(fixture.request).toHaveBeenCalledTimes(2);
    await act(async()=>{pending.resolve(pendingDraft);});
    await tick(1000);
    expect(screen.getByText("已创建 Shopify 草稿")).toBeVisible();
    expect(fixture.request).toHaveBeenCalledTimes(3);
  }finally{vi.useRealTimers();}
});

it("keeps checking the original draft after one unavailable read but stops on revocation",async()=>{
  vi.useFakeTimers();
  try{
    const unavailable=Object.assign(new Error(),{code:"DEPENDENCY_UNAVAILABLE"});
    const denied=Object.assign(new Error(),{code:"PERMISSION_DENIED"});
    fixture.request.mockResolvedValueOnce(pendingDraft).mockRejectedValueOnce(unavailable).mockRejectedValue(denied);
    open(first);
    await tick(0);
    await tick(800);
    await tick(2000);
    expect(screen.getByRole("alert")).toHaveTextContent("当前账号无权进行这项操作");
    await tick(120000);
    expect(fixture.request).toHaveBeenCalledTimes(3);
    expect(fixture.request.mock.calls.every(([input])=>input.method==="GET")).toBe(true);
    expect(fixture.status).not.toHaveBeenCalled();
  }finally{vi.useRealTimers();}
});

it("stops checking after three reads, retaining a manual check and never replaying",async()=>{
 vi.useFakeTimers();
 try{
  fixture.request.mockResolvedValue({...selection,draft,stages:["draft","publish"]});
  open(first);
  await act(async()=>{await vi.advanceTimersByTimeAsync(0);});
  for(const delay of [800,1800,3500,60000])await act(async()=>{await vi.advanceTimersByTimeAsync(delay);});
  expect(fixture.request.mock.calls.map(([i])=>i.method)).toEqual(["GET","GET","GET","GET"]);
  expect(screen.getByRole("button",{name:"查看最新状态"})).toBeEnabled();
  expect(screen.queryByRole("button",{name:"确认发布到在线商店"})).toBeNull();
 }finally{vi.useRealTimers();}
});


it("keeps the selected authorized shop and offers the current version outside the frozen intake when the original is stale",async()=>{
 const current=vi.fn();
 fixture.request.mockImplementation(async input=>{
  if(input.method==="GET")return {bound:false};
  throw Object.assign(new Error("stale"),{code:"PROPOSAL_STALE"});
 });
 render(<ChatMessageListing scope={scope} conversation={conversation} message={first} memberId="member" authorizationKey="merchant/member"
  canManage canSubmit intakeProduct={{id:itemId,title:"New item"}} suggestedStoreId={storeId} onCurrentVersion={current} onClose={vi.fn()} onChanged={vi.fn()}/>);
 fireEvent.click(await screen.findByRole("button",{name:"核对刚保存的商品"}));
 expect(current).not.toHaveBeenCalled();
 fireEvent.click(await screen.findByRole("button",{name:"核对当前版本"}));
 expect(current).toHaveBeenCalledWith(itemId,storeId);
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(1);
});
