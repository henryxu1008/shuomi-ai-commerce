import {cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {ChatMessageListing} from "./chat-message-listing";

const fixture = vi.hoisted(()=>{
  const id = (n:number)=>`983b4bfd-4541-4e71-bb2a-${String(n).padStart(12,"0")}`;
  return {
    scope:{userId:"operator",organizationId:"merchant"},
    conversation:id(1),first:id(2),second:id(3),itemId:id(4),storeId:id(5),sourceId:id(6),draftId:id(7),targetId:id(8),
    request:vi.fn(),preview:vi.fn(),existing:vi.fn(),preparations:vi.fn(),sources:vi.fn(),
  };
});

vi.mock("@/lib/api/ai-workbench",()=>({requestAIWorkbench:fixture.request,AIWorkbenchError:Error}));
vi.mock("@/lib/api/workbench-stores",()=>({
  listWorkbenchStores:()=>Promise.resolve({items:[{id:fixture.storeId,platform:"shopify",name:"Shopify Test"}]}),
}));
vi.mock("@/lib/api/supply-chain",()=>({
  listSupplyPreparations:fixture.preparations,listSupplySources:fixture.sources,previewUploadPlan:vi.fn(),readSupplyPreparation:vi.fn(),readUploadPlan:vi.fn(),
  readSupplyPublication:fixture.existing,previewShopifyChannel:fixture.preview,
  readSupplySource:()=>Promise.resolve({source:{id:fixture.sourceId,collectionItemId:fixture.itemId},product:{title:"Steel thermal tray"}}),
  readSupplySavedTarget:()=>Promise.resolve({
    id:fixture.targetId,source:{id:fixture.sourceId},merchant:{store_id:fixture.storeId},shopify:{},
  }),
}));
vi.mock("../pod/collection-picker",()=>({CollectionPicker:()=>null}));
vi.mock("../listing/shopify-draft",()=>({
  ShopifyDraftEditor:({command}:{command:{execute:(route:string,body:object)=>void}})=>
    <button onClick={()=>command.execute("save-target",{effectiveVersion:"7"})}>保存价格和图片</button>,
  ShopifyDraftResult:()=> <p>原 Shopify 草稿</p>,
}));
vi.mock("../listing/upload-plan-panel",()=>({ShopifyDraftDetails:()=>null}));

const {scope,conversation,first,second,itemId,storeId,sourceId,draftId,targetId} = fixture;
const selection = {bound:true,itemId,storeId,sourceId};
const draft = {
  sourceId,storeId,receiptId:draftId,recordId:targetId,
  shopify:{id:"gid://shopify/Product/55"},
};
const channel = {productId:draft.shopify.id,published:true,active:true};
const path = (id:string)=>`chat/conversations/${conversation}/listing/messages/${id}`;

function open(message:string,onClose=vi.fn()){
  return render(<ChatMessageListing scope={scope} conversation={conversation} message={message} authorizationKey="merchant/member"
    canManage canSubmit onClose={onClose} onChanged={vi.fn()}/>);
}

beforeEach(()=>{
  vi.clearAllMocks();
  fixture.preparations.mockResolvedValue({items:[]});
  fixture.sources.mockResolvedValue({items:[]});
  HTMLDialogElement.prototype.showModal = function(){this.setAttribute("open","");};
  HTMLDialogElement.prototype.close = function(){this.removeAttribute("open");};
});
afterEach(cleanup);

it("saves the price and images for the selected message and returns to that message",async()=>{
  const onClose=vi.fn();
  fixture.request.mockImplementation(async (input:{method:string})=> input.method==="POST"?
    {...selection,targetId,stages:["target"]}:selection);
  open(first,onClose);
  fireEvent.click(await screen.findByRole("button",{name:"编辑价格和图片"}));
  fireEvent.click(await screen.findByRole("button",{name:"保存价格和图片"}));
  await waitFor(()=>expect(onClose).toHaveBeenCalledOnce());
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    method:"POST",path:path(first)+"/target",body:{effectiveVersion:"7"},key:expect.any(String),
  }));
  expect(fixture.request).not.toHaveBeenCalledWith(expect.objectContaining({path:path(second)}));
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
  expect(screen.queryByRole("button",{name:"确认商品资料来源"})).not.toBeInTheDocument();
  expect(screen.queryByRole("button",{name:"保存价格和图片"})).not.toBeInTheDocument();
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    method:"POST",path:path(first),body:{itemId,storeId,sourceId},
  }));
});

it("only continues a confirmed unsent stage after an explicit click",async()=>{
  const continuation={sourceId,storeId,receiptId:draftId,previewHash:"a".repeat(64),expiresAt:"2026-12-09T23:50:00Z"};
  fixture.request.mockResolvedValue({...selection,draft,stages:["publish"],channel:{
    ...channel,published:false,canContinue:true,continuation,activation:"succeeded",
  }});
  open(first);
  const action=await screen.findByRole("button",{name:"继续原渠道发布"});
  expect(fixture.request.mock.calls.map(([request])=>request.method)).toEqual(["GET"]);
  fireEvent.click(action);
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    method:"POST",path:path(first)+"/continue-publication",
  })));
  expect(fixture.request).not.toHaveBeenCalledWith(expect.objectContaining({method:"POST",path:path(first)+"/publish"}));
});

it("uses each message's saved receipt on reopen without issuing another publication",async()=>{
  fixture.request.mockImplementation(async (input:{path:string})=> input.path===path(first)?
    {...selection,draft,channel,stages:["publish"]}:{...selection,stages:["publish"]});
  const firstView=open(first);
  expect(await screen.findByText(/已发布到 Online Store/)).toBeInTheDocument();
  expect(screen.getByText(/Shopify 商品编号 55/)).toBeInTheDocument();
  firstView.unmount();
  open(second);
  expect(await screen.findByText(/原发布结果待核实/)).toBeInTheDocument();
  expect(screen.queryByText(/Shopify 商品编号 55/)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button",{name:"回查原刊登"}));
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(3));
  expect(fixture.request.mock.calls.map(([input])=>[input.method,input.path]))
    .toEqual([["GET",path(first)],["GET",path(second)],["GET",path(second)]]);
});

it("keeps the old draft readable while disabling confirmation for a stale selection",async()=>{
  fixture.request.mockResolvedValue({...selection,draft,stale:true});
  open(first);
  expect(await screen.findByText("原 Shopify 草稿")).toBeInTheDocument();
  expect(screen.getByRole("button",{name:"核对发布到 Online Store"})).toBeDisabled();
  expect(fixture.preview).not.toHaveBeenCalled();
});
