import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {ChatListingPanel} from "./chat-listing-panel";

const fixture = vi.hoisted(()=>{
  const id = (n:string)=>`983b4bfd-4541-4e71-bb2a-${n.padStart(12,"0")}`;
  const sourceId=id("1"), storeId=id("2"), itemId=id("3"), preparationId=id("4"), taskId=id("5"), reviewId=id("6"), receiptId=id("7"), conversationId=id("8");
  const original={kind:"own",productKey:"product-a",publicationId:id("9"),version:"1"};
  const source={id:sourceId,preparationId,collectionItemId:itemId,source:original};
  return {
    scope:{userId:"user",organizationId:"company"},source,sourceId,storeId,itemId,preparationId,taskId,reviewId,receiptId,conversationId,
    detail:{source,product:{title:"Thermos",variants:[]}},
    item:{id:itemId,title:"Thermos",source:original},
    navigate:vi.fn(), listingReference:vi.fn(), lookup:vi.fn(), confirm:vi.fn(), readDraft:vi.fn(), readDraftStatus:vi.fn(), readTarget:vi.fn(), readReview:vi.fn(), operation:vi.fn(), title:vi.fn(),
  };
});
vi.mock("next/navigation",()=>({useRouter:()=>({push:fixture.navigate})}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({
  effectiveMemberId:"member",permissions:["workbench.supply.manage","workbench.listing.submit"],roles:[],
})}));
vi.mock("@/lib/api/workbench-stores",()=>({listWorkbenchStores:()=>Promise.resolve({items:[{id:fixture.storeId,platform:"shopify",name:"Shopify Test"}]})}));
vi.mock("@/lib/api/supply-chain",()=>({
  listSupplyPreparations:()=>Promise.resolve({items:[]}),
  listSupplySources:()=>Promise.resolve({items:[fixture.source]}),
  readSupplySource:()=>Promise.resolve(fixture.detail),
  readSupplyPreparation:()=>Promise.resolve({id:fixture.preparationId,revision:1}),
  readSupplyPublication:fixture.readDraft,
  readSupplyPublicationStatus:fixture.readDraftStatus,
  readSupplySavedTarget:fixture.readTarget,
  readShopifyChannel:fixture.lookup,
  previewShopifyChannel:vi.fn(),confirmShopifyChannel:fixture.confirm,
}));
vi.mock("@/lib/api/product-title-review-client",()=>({fetchProductTitleProposal:fixture.readReview}));
vi.mock("@/lib/api/product-collection",()=>({readCollectionItem:()=>Promise.resolve({item:fixture.item})}));
vi.mock("@/lib/api/ai-workbench",()=>({requestAIWorkbench:(input:{route:string})=>
  input.route.startsWith("listing-reference") ? fixture.listingReference(input) : Promise.resolve({task:{
    conversationId:fixture.conversationId,reviewId:fixture.reviewId,taskSelection:{subject:{id:fixture.itemId}},
  }})}));
vi.mock("../listing/use-listing-command",()=>({useListingCommand:()=>({ready:true,execute:fixture.operation})}));
vi.mock("../listing/command-feedback",()=>({ListingCommandFeedback:()=>null}));
vi.mock("../listing/upload-plan-panel",()=>({UploadPlanPanel:({onOperation}:{onOperation:(id:string)=>void})=>
  <button onClick={()=>onOperation(fixture.taskId)}>查看原操作</button>}));
vi.mock("../listing/shopify-draft",()=>({
  ShopifyDraftEditor:({appliedProposal}:{appliedProposal?:{proposal_id:string}})=><div>{appliedProposal?"采用过的标题":"原商品资料"}</div>,
  ShopifyDraftResult:()=><div>原草稿</div>,
}));
vi.mock("../task-center/review-session",()=>({ProposalSession:()=><div>原标题审核</div>}));
vi.mock("../pod/collection-picker",()=>({CollectionPicker:({onSelect}:{onSelect:(value:unknown)=>void})=><button onClick={()=>onSelect(fixture.item)}>选择保温杯</button>}));

const {scope,conversationId,itemId,preparationId,sourceId,storeId,receiptId}=fixture;
const retained = {itemId,preparationId,sourceId,storeId};
function remember() {
  fixture.listingReference.mockResolvedValue({reference:retained,revision:1});
}
function open(withTitle=false) {
  render(<ChatListingPanel scope={scope} conversationId={conversationId} authorizationKey="authorization" enabled
    titleTasks={withTitle?[{id:fixture.taskId,itemId}]:[]} onPrepareTitle={fixture.title}/>);
}

beforeEach(()=>{
  vi.clearAllMocks();
  localStorage.clear();
  fixture.listingReference.mockResolvedValue({reference:{},revision:0});
  fixture.readDraft.mockResolvedValue({sourceId,storeId});
  fixture.readTarget.mockResolvedValue({id:fixture.reviewId,source:fixture.source,merchant:{store_id:storeId},shopify:{}});
  fixture.lookup.mockRejectedValue(new Error("no result yet"));
});
afterEach(cleanup);

it("requests title through the existing conversation and consumes an already adopted title",async()=>{
  remember();
  fixture.readReview.mockResolvedValue({proposal_id:fixture.reviewId,state:"applied",input:{product_key:"product-a"}});
  fixture.readTarget.mockResolvedValue({id:fixture.reviewId,source:fixture.source,merchant:{store_id:storeId},shopify:{},applyReceiptId:fixture.reviewId});
  open(true);
  expect(await screen.findByText("采用过的标题")).toBeInTheDocument();
  const control=await screen.findByRole("button",{name:"在对话中准备英文标题"});
  await act(async()=>fireEvent.click(control));
  expect(fixture.title).toHaveBeenCalledWith({kind:"own_product",id:itemId,catalogVersion:"1",publicationId:fixture.item.source.publicationId});
});

it("prepares a ready product without requesting a title or review",async()=>{
  remember();
  open();
  expect(await screen.findByText("原商品资料")).toBeInTheDocument();
  await act(async()=>fireEvent.click(screen.getByRole("button",{name:"核对 Shopify 草稿资料"})));
  expect(fixture.operation).toHaveBeenCalledWith("create-upload-plan",expect.objectContaining({sourceIds:[sourceId],storeId,publicationMode:"platform_draft"}));
  expect(fixture.title).not.toHaveBeenCalled();
  expect(fixture.readReview).not.toHaveBeenCalled();
});

it("reopens an existing draft and reads the original channel result without creating a draft",async()=>{
  remember();
  const productId="gid://shopify/Product/55", publicationId="gid://shopify/Publication/77";
  fixture.readDraft.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}});
  fixture.lookup.mockResolvedValue({productId,publicationId,published:true,active:true,observed:true});
  open();
  expect(await screen.findByText("已发布到 Online Store")).toBeInTheDocument();
  expect(screen.getByText("Shopify 商品编号 55")).toBeInTheDocument();
  cleanup();
  localStorage.clear();
  open();
  expect(await screen.findByText("Shopify 商品编号 55")).toBeInTheDocument();
  expect(fixture.operation).not.toHaveBeenCalled();
  expect(fixture.title).not.toHaveBeenCalled();
  await waitFor(()=>expect(fixture.lookup).toHaveBeenCalledWith(scope,expect.objectContaining({sourceId,storeId,receiptId}),expect.any(AbortSignal)));
});


it("reuses the original confirmation after it cannot be found on reload",async()=>{
  const productId="gid://shopify/Product/55", publicationId="gid://shopify/Publication/77";
  const key=fixture.taskId, expiresAt=new Date(Date.now()+60_000).toISOString();
  const request={sourceId,storeId,receiptId,previewHash:"b".repeat(64),expiresAt};
  fixture.listingReference.mockResolvedValue({reference:{...retained,release:{key,preview:{...request,productId,publicationId}}},revision:2});
  fixture.readDraft.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}});
  fixture.lookup.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
  fixture.confirm.mockResolvedValue({productId,publicationId,active:true,published:false,observed:true});
  open();
  const resume=await screen.findByRole("button",{name:"继续原发布确认"});
  expect(fixture.confirm).not.toHaveBeenCalled();
  await act(async()=>fireEvent.click(resume));
  expect(fixture.confirm).toHaveBeenCalledExactlyOnceWith(scope,request,key);
});

it("continues the server's original channel confirmation from a second conversation",async()=>{
  const productId="gid://shopify/Product/55", publicationId="gid://shopify/Publication/77";
  const originalKey=fixture.taskId, expiresAt=new Date(Date.now()+60_000).toISOString();
  const canonical={sourceId,storeId,receiptId,previewHash:"a".repeat(64),expiresAt};
  const second={...canonical,previewHash:"b".repeat(64),expiresAt:new Date(Date.now()+65_000).toISOString()};
  fixture.listingReference.mockResolvedValue({reference:{...retained,release:{key:originalKey,preview:{...second,productId,publicationId}}},revision:2});
  fixture.readDraft.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}});
  fixture.lookup.mockResolvedValue({sourceId,storeId,receiptId,productId,publicationId,active:true,published:false,observed:true,canContinue:true,continuation:canonical});
  fixture.confirm.mockResolvedValue({productId,publicationId,active:true,published:true,observed:true});
  open();
  const resume=await screen.findByRole("button",{name:"继续原渠道发布"});
  expect(fixture.confirm).not.toHaveBeenCalled();
  await act(async()=>fireEvent.click(resume));
  expect(fixture.confirm).toHaveBeenCalledExactlyOnceWith(scope,canonical,expect.any(String));
  const savedKey=fixture.confirm.mock.calls[0]?.[2];
  expect(savedKey).not.toBe(originalKey);
  expect(fixture.listingReference).toHaveBeenCalledWith(expect.objectContaining({method:"PATCH",body:{revision:2,reference:{
    ...retained,release:{key:savedKey,preview:{...canonical,productId,publicationId}},
  }}}));
});

it("opens the original operation and guides a definitively unsent draft to the existing Listing page",async()=>{
  const planId=fixture.reviewId;
  fixture.listingReference.mockResolvedValue({reference:{...retained,planId},revision:2});
  fixture.readDraftStatus.mockResolvedValue({sourceId,storeId,shopifyAttemptStatus:"not_sent"});
  open();
  const readback=await screen.findByRole("button",{name:"回查原草稿"});
  await act(async()=>fireEvent.click(readback));
  const link=await screen.findByRole("link",{name:"打开刊登页面"});
  expect(link).toHaveAttribute("href",`/workbench/listing/waiting?preparation=${preparationId}&store=${storeId}`);
  fireEvent.click(screen.getByRole("button",{name:"查看原操作"}));
  expect(fixture.navigate).toHaveBeenCalledWith(`/workbench/listing/waiting?preparation=${preparationId}&store=${storeId}&operation=${fixture.taskId}&plan=${planId}`);
  expect(fixture.operation).not.toHaveBeenCalled();
  expect(fixture.confirm).not.toHaveBeenCalled();
});
