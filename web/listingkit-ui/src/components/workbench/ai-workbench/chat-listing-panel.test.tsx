import {createRef} from "react";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {ChatShopifyResult} from "./chat-shopify-result";
import {shopifyChannelResult} from "@/lib/contracts/shopify-channel";
import {ChatListingPanel} from "./chat-listing-panel";

const fixture = vi.hoisted(()=>{
  const id = (n:string)=>`983b4bfd-4541-4e71-bb2a-${n.padStart(12,"0")}`;
  const sourceId=id("1"), storeId=id("2"), itemId=id("3"), preparationId=id("4"), taskId=id("5"), reviewId=id("6"), receiptId=id("7"), conversationId=id("8");
  const original={kind:"own",productKey:"product-a",publicationId:id("9"),version:"1"};
  const source={id:sourceId,preparationId,collectionItemId:itemId,source:original};
  return {
    scope:{userId:"user",organizationId:"company"},source,sourceId,storeId,itemId,preparationId,taskId,reviewId,receiptId,conversationId,
    detail:{source,product:{title:"Thermos",variants:[]}},
    item:{id:itemId,batchId:id("12"),revision:2,title:"Thermos",source:original}, batch:vi.fn(),
    pending:false, canManage:true, sourceLookup:vi.fn(), afterTransfer:vi.fn(), navigate:vi.fn(), listingReference:vi.fn(), lookup:vi.fn(), confirm:vi.fn(), readDraft:vi.fn(), readDraftStatus:vi.fn(), readTarget:vi.fn(), readReview:vi.fn(), operation:vi.fn(), title:vi.fn(), subject:vi.fn(),
  };
});
vi.mock("next/navigation",()=>({useRouter:()=>({push:fixture.navigate})}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({
  effectiveMemberId:"member",permissions:fixture.canManage?["workbench.supply.manage","workbench.listing.submit"]:["workbench.supply.read"],roles:[],
})}));
vi.mock("@/lib/api/workbench-stores",()=>({getWorkbenchStore:()=>Promise.resolve({id:fixture.storeId,platform:"shopify",recordStatus:"active",connectionStatus:"connected"}),listWorkbenchStores:()=>Promise.resolve({items:[{id:fixture.storeId,platform:"shopify",name:"Shopify Test"}]})}));
vi.mock("@/lib/api/supply-chain",()=>({
  listSupplyPreparations:()=>Promise.resolve({items:[]}),
  listSupplySources:fixture.sourceLookup,
  readSupplySource:()=>Promise.resolve(fixture.detail),
  readSupplyPreparation:()=>Promise.resolve({id:fixture.preparationId,revision:1}),
  readSupplyPublication:fixture.readDraft,
  readSupplyPublicationStatus:fixture.readDraftStatus,
  readSupplySavedTarget:fixture.readTarget,
  readShopifyChannel:fixture.lookup,
  readShopifyDelivery:async()=>({enabled:false}),previewShopifyChannel:vi.fn(),confirmShopifyChannel:fixture.confirm,
}));
vi.mock("@/lib/api/product-title-review-client",()=>({fetchProductTitleProposal:fixture.readReview}));
vi.mock("@/lib/api/product-collection",()=>({readCollectionItem:()=>Promise.resolve({item:fixture.item}),readCollectionBatch:fixture.batch}));
vi.mock("@/lib/api/ai-workbench",()=>({requestAIWorkbench:(input:{route:string})=>
  input.route==="subject-read"?fixture.subject()??Promise.resolve({subject:{kind:"own_product",id:fixture.itemId,catalogVersion:"3",publicationId:fixture.item.source.publicationId}}):
  input.route.startsWith("listing-reference") ? fixture.listingReference(input) : Promise.resolve({task:{
    conversationId:fixture.conversationId,reviewId:fixture.reviewId,taskSelection:{subject:{id:fixture.itemId}},
  }})}));
vi.mock("../listing/use-listing-command",()=>({useListingCommand:(_:unknown,done:typeof fixture.afterTransfer)=>{fixture.afterTransfer=done;return {ready:true,pending:fixture.pending,execute:fixture.operation}}}));
vi.mock("../listing/command-feedback",()=>({ListingCommandFeedback:()=>null}));
vi.mock("../listing/upload-plan-panel",()=>({UploadPlanPanel:({onOperation,onDraftConfirm,planId}:{
  onOperation:(id:string)=>void;onDraftConfirm?:(view:unknown)=>void;planId:string;
})=><>
  <button onClick={()=>onOperation(fixture.taskId)}>查看原操作</button>
  <button onClick={()=>{
    const hash="a".repeat(64);
    onDraftConfirm?.({plan:{id:planId,input:{storeId:fixture.storeId,preparationId:fixture.preparationId}},hash,
      items:[{item:{sourceId:fixture.sourceId},facts:{target:{recordId:fixture.reviewId}}}]});
    fixture.afterTransfer({planId,operationIds:[fixture.taskId],replayed:false},
      {route:"continue-upload-plan",command:{planId,previewHash:hash,expectedRevision:1}});
  }}>确认创建草稿</button>
</>}));
vi.mock("../listing/shopify-draft",()=>({
  ShopifyDraftEditor:({appliedProposal,imagesAvailable}:{appliedProposal?:{proposal_id:string};imagesAvailable?:boolean})=><div>{imagesAvailable&&<button>图片任务</button>}{appliedProposal?"采用过的标题":"原商品资料"}</div>,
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
  fixture.sourceLookup.mockResolvedValue({items:[fixture.source]});
  fixture.pending=false;fixture.canManage=true;
  localStorage.clear();
  fixture.listingReference.mockResolvedValue({reference:{},revision:0});
  fixture.readDraftStatus.mockReset();
  fixture.readDraft.mockResolvedValue({sourceId,storeId});
  fixture.readTarget.mockResolvedValue({id:fixture.reviewId,source:fixture.source,merchant:{store_id:storeId},shopify:{title:"Thermos",currency:"USD",variants:[{sku:"BLUE",price:"12.50"}]}});
  fixture.lookup.mockRejectedValue(new Error("no result yet"));
});
afterEach(cleanup);

it("requests title through the existing conversation and consumes an already adopted title",async()=>{
  remember();
  fixture.readReview.mockResolvedValue({proposal_id:fixture.reviewId,state:"applied",input:{product_key:"product-a"}});
  fixture.readTarget.mockResolvedValue({id:fixture.reviewId,source:fixture.source,merchant:{store_id:storeId},shopify:{title:"Thermos",currency:"USD",variants:[{sku:"BLUE",price:"12.50"}]},applyReceiptId:fixture.reviewId});
  open(true);
  expect(await screen.findByText("采用过的标题")).toBeInTheDocument();
  const control=await screen.findByRole("button",{name:"在对话中准备英文标题"});
  await act(async()=>fireEvent.click(control));
  expect(fixture.title).toHaveBeenCalledWith({kind:"own_product",id:itemId,catalogVersion:"3",publicationId:fixture.item.source.publicationId});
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
  fixture.readDraftStatus.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}});
  fixture.lookup.mockResolvedValue({sourceId,storeId,receiptId,productId,publicationId,published:true,active:true,observed:true});
  open();
  expect(await screen.findByText("已发布到在线商店")).toBeInTheDocument();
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
  const resume=await screen.findByRole("button",{name:"继续已确认的发布"});
  expect(screen.queryByText(/已启用/)).toBeNull();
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
  const resume=await screen.findByRole("button",{name:"继续发布到在线商店"});
  expect(screen.getByText(/已启用.*待发布/)).toBeVisible();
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
  const readback=await screen.findByRole("button",{name:"查看草稿状态"});
  await act(async()=>fireEvent.click(readback));
  const link=await screen.findByRole("link",{name:"打开刊登页面"});
  expect(link).toHaveAttribute("href",`/workbench/listing/waiting?preparation=${preparationId}&store=${storeId}`);
  fireEvent.click(screen.getByRole("button",{name:"查看原操作"}));
  expect(fixture.navigate).toHaveBeenCalledWith(`/workbench/listing/waiting?preparation=${preparationId}&store=${storeId}&operation=${fixture.taskId}&plan=${planId}`);
  expect(fixture.operation).not.toHaveBeenCalled();
  expect(fixture.confirm).not.toHaveBeenCalled();
});

it("does not ask for a manual inventory check while the channel is loading",async()=>{
  remember();
  const productId="gid://shopify/Product/55";
  fixture.readTarget.mockResolvedValue({id:fixture.reviewId,source:fixture.source,merchant:{store_id:storeId},
    shopify:{title:"Thermos",currency:"USD",variants:[{sku:"BLUE",price:"12.50"}],initialInventory:{location:{name:"Toronto"}}}});
  fixture.readDraft.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}});
  fixture.lookup.mockReturnValueOnce(new Promise(()=>{}));
  open();
  expect(await screen.findByText("正在查询发布状态…")).toBeVisible();
  expect(screen.getByRole("button",{name:"查看最新状态"})).toBeDisabled();
  expect(screen.queryByText(/请查看最新状态/)).toBeNull();
});

it.each([true,false])("only offers publication after reading first inventory on the exact draft, allowed=%s",async allowed=>{
  remember();
  const productId="gid://shopify/Product/55";
  const draft={sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}};
  fixture.readTarget.mockResolvedValue({id:fixture.reviewId,source:fixture.source,merchant:{store_id:storeId},
    shopify:{title:"Thermos",currency:"USD",variants:[{sku:"BLUE",price:"12.50"}],initialInventory:{location:{name:"Toronto"}}}});
  fixture.readDraft.mockResolvedValue(draft);
  fixture.lookup.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
  if(allowed)fixture.readDraftStatus.mockResolvedValue({...draft,shopifyInventory:{location:{name:"Toronto"},verified:true,anchored:true,
    rows:[{sku:"BLUE",expected:34,available:34,tracked:true,matches:true}],checkedAt:"2026-12-01T12:00:00Z"}});
  else fixture.readDraftStatus.mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
  open();
  if(allowed){
    expect(await screen.findByText(/Toronto.*核对一致/,{}, {timeout:2500})).toBeVisible();
    expect(await screen.findByRole("button",{name:"核对发布信息"})).toBeEnabled();
  }else{
    expect(await screen.findByRole("alert",{}, {timeout:2500})).toBeVisible();
    expect(screen.queryByRole("region",{name:"刊登结果"})).toBeNull();
    expect(screen.queryByRole("button",{name:"核对发布信息"})).toBeNull();
  }
  expect(fixture.readDraftStatus).toHaveBeenCalledExactlyOnceWith(scope,sourceId,storeId,expect.any(AbortSignal),receiptId);
  expect(fixture.operation).not.toHaveBeenCalled();
  expect(fixture.confirm).not.toHaveBeenCalled();
});

it("uses the published result instead of historical media progress and verifies the same receipt",async()=>{
  remember();
  const productId="gid://shopify/Product/55";
  const draft={sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId,media:["PROCESSING"]}};
  fixture.readDraft.mockResolvedValue(draft);
  fixture.lookup.mockResolvedValue({sourceId,storeId,receiptId,productId,published:true,active:true,observed:true});
  const url="https://demo.myshopify.com/admin/products/55";
  fixture.readDraftStatus.mockResolvedValue({...draft,shopifyStatus:{id:productId,status:"ACTIVE",media:["FAILED"]},shopifyAdminUrl:url});
  open();
  expect(await screen.findByText("已发布到在线商店")).toBeVisible();
  expect(screen.queryByText(/原草稿|已创建 Shopify 草稿|图片正在处理/)).toBeNull();
  expect(await screen.findByRole("link",{name:"查看 Shopify 后台"})).toHaveAttribute("href",url);
  expect(await screen.findByText(/目标市场.*配送/)).toBeVisible();
  expect(screen.getByText(/部分图片处理失败/)).toBeVisible();
  expect(fixture.readDraftStatus).toHaveBeenCalledWith(scope,sourceId,storeId,expect.any(AbortSignal),receiptId);
  expect(fixture.confirm).not.toHaveBeenCalled();
});

it("does not offer a new publication when channel lookup fails",async()=>{
  remember();
  fixture.readDraft.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:"gid://shopify/Product/55"}});
  open();
  expect(await screen.findByText("发布结果待确认")).toBeVisible();
  expect(screen.queryByRole("button",{name:/核对发布|确认发布/})).toBeNull();
  expect(screen.getByRole("button",{name:"查看最新状态"})).toBeEnabled();
});

it("keeps a draft with an unknown outcome read only even without a local plan",async()=>{
  remember();
  fixture.readDraft.mockResolvedValue({sourceId,storeId,shopifyAttemptStatus:"outcome_unknown"});
  open();
  await screen.findByText(/正在自动核对 Shopify 结果/);
  expect(screen.queryByRole("button",{name:"核对 Shopify 草稿资料"})).toBeNull();
  expect(screen.getByRole("button",{name:"查看草稿状态"})).toBeEnabled();
  expect(fixture.operation).not.toHaveBeenCalled();
});

it("previews the confirmed shop separately and keeping the draft does not publish",async()=>{
  remember();
  const productId="gid://shopify/Product/55";
  fixture.readDraft.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}});
  fixture.lookup.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
  const api=await import("@/lib/api/supply-chain");
  vi.mocked(api.previewShopifyChannel).mockResolvedValue({productId,sourceId,storeId,receiptId,
    title:"Thermos",shopDomain:"demo.myshopify.com",previewHash:"a".repeat(64),
    expiresAt:new Date(Date.now()+60_000).toISOString(),publicationId:"gid://shopify/Publication/77"});
  open();
  fireEvent.click(await screen.findByRole("button",{name:"核对发布信息"}));
  expect(await screen.findByRole("button",{name:"确认发布到在线商店"})).toBeEnabled();
  fireEvent.click(screen.getByRole("button",{name:"保留草稿"}));
  expect(screen.queryByRole("button",{name:"确认发布到在线商店"})).toBeNull();
  expect(fixture.confirm).not.toHaveBeenCalled();
});

it.each([true,false])("uses the channel result after the confirmation response is lost (published: %s)",async published=>{
  const productId="gid://shopify/Product/55", publicationId="gid://shopify/Publication/77";
  const request={sourceId,storeId,receiptId,previewHash:"a".repeat(64),expiresAt:new Date(Date.now()+60_000).toISOString()};
  fixture.listingReference.mockImplementation(async (input:{method:string;body:{reference:typeof retained}})=>
    input.method==="PATCH"?{reference:input.body.reference,revision:2}:{reference:retained,revision:1});
  fixture.readDraft.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}});
  let sent=false;
  fixture.lookup.mockImplementation(async ()=>{
    if (!sent) throw new SupplyAPIError("NOT_FOUND",404);
    if (!published) throw new Error("channel status unavailable");
    return {sourceId,storeId,receiptId,productId,publicationId,published:true,active:true,observed:true};
  });
  fixture.confirm.mockImplementation(async ()=>{
    sent=true;
    throw new SupplyAPIError("OUTCOME_UNKNOWN",502);
  });
  const api=await import("@/lib/api/supply-chain");
  vi.mocked(api.previewShopifyChannel).mockResolvedValue({...request,productId,publicationId,title:"Thermos",shopDomain:"demo.myshopify.com"});
  open();
  fireEvent.click(await screen.findByRole("button",{name:"核对发布信息"}));
  const confirm=await screen.findByRole("button",{name:"确认发布到在线商店"});
  await act(async()=>fireEvent.click(confirm));

  expect(await screen.findByText(published?"已发布到在线商店":"发布结果待确认")).toBeVisible();
  expect(screen.queryByText("结果待确认，请查看最新状态。")).not.toBeInTheDocument();
  expect(screen.queryByRole("button",{name:/核对发布|确认发布/})).not.toBeInTheDocument();
  expect(fixture.lookup).toHaveBeenCalledWith(scope,{sourceId,storeId,receiptId,publicationId},expect.any(AbortSignal));
  expect(fixture.confirm).toHaveBeenCalledExactlyOnceWith(scope,request,expect.any(String));
});

it.each(["ok","other store","other receipt","denied","unavailable"])("recovers published details once without writes (%s)",async outcome=>{
  remember();
  const productId="gid://shopify/Product/55";
  const draft={sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}};
  fixture.readDraft.mockResolvedValue(draft);
  fixture.lookup.mockResolvedValue({sourceId,storeId:outcome==="other store"?itemId:storeId,receiptId,productId,published:true,active:true,observed:true});
  if(outcome==="denied")fixture.readDraftStatus.mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
  else if(outcome==="unavailable")fixture.readDraftStatus.mockRejectedValue(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502));
  else fixture.readDraftStatus.mockResolvedValue({...draft,receiptId:outcome==="other receipt"?itemId:receiptId,
    shopifyAdminUrl:"https://demo.myshopify.com/admin/products/55",
    shopifyInventory:{location:{name:"Toronto"},verified:true,anchored:true,checkedAt:"2026-12-01T12:00:00Z",
      rows:[{sku:"BLUE",expected:34,available:34,tracked:true,matches:true}]}});
  open();
  if(outcome==="other store"){
    expect(await screen.findByText("发布结果待确认")).toBeVisible();
    expect(fixture.readDraftStatus).not.toHaveBeenCalled();
  }else{
    if(outcome==="ok"){
      expect(await screen.findByText(/Toronto.*核对一致/)).toBeVisible();
      expect(screen.getByRole("link",{name:"查看 Shopify 后台"})).toBeVisible();
    }else{
      expect(await screen.findByRole("alert")).toBeVisible();
      expect(screen.queryByRole("link",{name:"查看 Shopify 后台"})).toBeNull();
      expect(screen.queryByText(/Toronto/)).toBeNull();
      if(outcome==="denied")expect(screen.queryByRole("region",{name:"刊登结果"})).toBeNull();
    }
    expect(fixture.readDraftStatus).toHaveBeenCalledExactlyOnceWith(scope,sourceId,storeId,expect.any(AbortSignal),receiptId);
  }
  expect(fixture.lookup).toHaveBeenCalledOnce();
  expect(fixture.confirm).not.toHaveBeenCalled();
  expect(fixture.operation).not.toHaveBeenCalled();
});

it("clears product details and the admin link after read access is denied",async()=>{
  remember();
  const productId="gid://shopify/Product/55";
  const draft={sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:productId}};
  fixture.readDraft.mockResolvedValue(draft);
  fixture.lookup.mockResolvedValue({sourceId,storeId,receiptId,productId,published:true,active:true,observed:true});
  fixture.readDraftStatus.mockResolvedValueOnce({...draft,shopifyAdminUrl:"https://demo.myshopify.com/admin/products/55"})
    .mockRejectedValueOnce(new SupplyAPIError("PERMISSION_DENIED",403));
  open();
  await screen.findByText("已发布到在线商店");
  await screen.findByRole("link",{name:"查看 Shopify 后台"});
  const refresh=screen.getByRole("button",{name:"查看最新状态"});
  await waitFor(()=>expect(refresh).toBeEnabled());
  fireEvent.click(refresh);
  await screen.findByRole("alert");
  expect(screen.queryByRole("link",{name:"查看 Shopify 后台"})).toBeNull();
  expect(screen.queryByText("Thermos")).toBeNull();
  expect(screen.queryByText(/Shopify 商品编号/)).toBeNull();
});

it("waits for a submitted draft before checking an initially empty publication",async()=>{
  vi.useFakeTimers();
  try{
    fixture.listingReference.mockResolvedValue({reference:{...retained,planId:fixture.taskId},revision:1});
    fixture.lookup.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
    fixture.readDraftStatus.mockResolvedValueOnce({sourceId,storeId,shopifyAttemptStatus:"not_started"})
      .mockResolvedValue({sourceId,storeId,shopifyAttemptStatus:"claimed"});
    const advance=async(ms:number)=>act(async()=>{await vi.advanceTimersByTimeAsync(ms);});
    open();
    await advance(0);
    await advance(10000);
    expect(fixture.readDraftStatus).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button",{name:"确认创建草稿"}));
    await advance(0);
    await advance(8200);
    expect(fixture.readDraftStatus).toHaveBeenCalled();
    expect(screen.queryByRole("button",{name:"确认创建草稿"})).toBeNull();
    fixture.readDraftStatus.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:"gid://shopify/Product/55"}});
    await advance(4000);
    expect(screen.getByText("已创建 Shopify 草稿")).toBeVisible();
    const checks=fixture.readDraftStatus.mock.calls.length;
    await advance(90000);
    expect(fixture.readDraftStatus).toHaveBeenCalledTimes(checks);
    expect(fixture.operation).not.toHaveBeenCalled();
    expect(fixture.confirm).not.toHaveBeenCalled();
  }finally{vi.useRealTimers();}
});

it.each(["early","late","initial","other target"])("only follows the confirmed target despite a competing publication read (%s)",async order=>{
  vi.useFakeTimers();
  try{
    const shopify={id:"gid://shopify/Product/55"};
    const original={sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify};
    const verified={...original,shopifyStatus:{...shopify,status:"DRAFT",media:["READY"]}};
    fixture.listingReference.mockResolvedValue({reference:{...retained,planId:fixture.taskId},revision:1});
    fixture.lookup.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
    fixture.readDraftStatus.mockResolvedValue(order==="other target"?{...verified,recordId:fixture.taskId}:verified);
    const late=Promise.withResolvers<typeof original>();
    if(order==="initial")fixture.readDraft.mockResolvedValueOnce(late.promise);
    open();
    await act(async()=>{await vi.advanceTimersByTimeAsync(0);});
    expect(fixture.readDraft).toHaveBeenCalledOnce();
    fixture.readDraft.mockResolvedValue(order==="early"?original:late.promise);
    fireEvent.click(screen.getByRole("button",{name:"确认创建草稿"}));
    await act(async()=>{await vi.advanceTimersByTimeAsync(0);});
    await act(async()=>{await vi.advanceTimersByTimeAsync(1000);});
    await act(async()=>{late.resolve(original);});
    await act(async()=>{await vi.advanceTimersByTimeAsync(70000);});
    expect(fixture.readDraftStatus).toHaveBeenCalledOnce();
    if(order==="other target"){
      expect(screen.getByRole("alert")).toBeVisible();
      expect(screen.queryByText("已创建 Shopify 草稿")).toBeNull();
    }else expect(screen.getByText("已向 Shopify 核对，商品仍为草稿。")).toBeVisible();
    expect(fixture.confirm).not.toHaveBeenCalled();
  }finally{vi.useRealTimers();}
});

it("reads an unresolved draft automatically without starting an operation",async()=>{
  remember();
  fixture.readDraft.mockResolvedValue({sourceId,storeId,shopifyAttemptStatus:"outcome_unknown"});
  fixture.readDraftStatus.mockResolvedValue({sourceId,storeId,receiptId,recordId:fixture.reviewId,shopify:{id:"gid://shopify/Product/55"}});
  fixture.lookup.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
  open();
  await screen.findByText("已创建 Shopify 草稿",{}, {timeout:3500});
  expect(fixture.readDraftStatus).toHaveBeenCalledOnce();
  expect(fixture.operation).not.toHaveBeenCalled();
  expect(fixture.confirm).not.toHaveBeenCalled();
});

it("retries a failed listing reference read from the shortcut without a write",async()=>{
  fixture.listingReference.mockRejectedValueOnce(new Error("offline"));
  const reveal={current:null as (()=>void)|null};
  render(<ChatListingPanel scope={scope} conversationId={conversationId} authorizationKey="authorization"
    externalTrigger reveal={reveal} enabled titleTasks={[]}/>);
  await act(async()=>{reveal.current?.()});
  fireEvent.click(await screen.findByRole("button",{name:"重新读取刊登资料"}));
  await screen.findByRole("combobox",{name:"目标店铺"});
  expect(fixture.listingReference.mock.calls.map(([request])=>request.method)).toEqual(["GET","GET"]);
  expect(fixture.operation).not.toHaveBeenCalled();
});

it.each(["fresh","existing","different","busy","conflict","wrong product","wrong store"])("continues a saved Chat item without a second transfer (%s)",async scenario=>{
  const reveal=createRef<(saved?:{itemId:string;storeId?:string})=>void>();
  const reference=scenario==="existing"?retained:scenario==="different"?{itemId:fixture.taskId}:
    scenario==="busy"?{preparationId}:scenario==="wrong store"?{storeId:fixture.taskId}:{};
  fixture.listingReference.mockImplementation(async input=>{
    if(input.method==="GET")return {reference,revision:7};
    if(scenario==="conflict")throw new Error("revision");
    return {reference:input.body.reference,revision:8};
  });
  const panel=<ChatListingPanel reveal={reveal} scope={scope} conversationId={conversationId} authorizationKey="authorization" enabled titleTasks={[]}/>;
  const screenState=render(panel);
  await act(async()=>{});
  act(()=>reveal.current?.({itemId:scenario==="wrong product"?fixture.taskId:itemId,storeId}));
  if(scenario==="fresh"){
    expect(await screen.findByText("Thermos")).toBeVisible();
    expect(fixture.listingReference).toHaveBeenCalledWith(expect.objectContaining({method:"PATCH",body:{revision:7,reference:{itemId,storeId}}}));
    expect(screen.getByRole("button",{name:"使用这件商品"})).toBeEnabled();
    screenState.unmount();
    fixture.listingReference.mockResolvedValue({reference:{itemId,storeId},revision:8});
    render(panel);
    expect(await screen.findByText("Thermos")).toBeVisible();
    expect(screen.getByRole("button",{name:"使用这件商品"})).toBeEnabled();
  }else if(scenario==="existing")await screen.findByText("原商品资料");
  else expect(await screen.findByRole("alert")).toBeVisible();
  expect(fixture.listingReference.mock.calls.filter(([v])=>v.method==="PATCH")).toHaveLength(["fresh","conflict"].includes(scenario)?1:0);
  expect(fixture.operation).not.toHaveBeenCalled();
});

it.each(["ready","archived","revoke","pending"])("uses the writable listing scope for image editing (%s)",async scenario=>{
  remember();
  fixture.pending=scenario==="pending";
  fixture.canManage=scenario!=="revoke";
  render(<ChatListingPanel scope={scope} conversationId={conversationId} authorizationKey="authorization" enabled={scenario!=="archived"} imagesAvailable titleTasks={[]}/>);
  await screen.findByText("原商品资料");
  expect(!!screen.queryByRole("button",{name:"图片任务"})).toBe(scenario==="ready");
});

it("uses just the selected own product in a batch containing a template",async()=>{
  const batchId=fixture.item.batchId;
  fixture.listingReference.mockResolvedValue({reference:{itemId,storeId},revision:1});
  fixture.batch.mockResolvedValue({id:batchId,count:2,revision:6,supplyTransferSupported:false,selectableSourceKinds:["own"]});
  open();
  await screen.findByText("Thermos");
  fireEvent.click(await screen.findByRole("button",{name:"使用这件商品"}));
  await waitFor(()=>expect(fixture.operation).toHaveBeenCalledExactlyOnceWith("transfer",{batchId,expectedRevision:6,itemIds:[itemId]}));
});

it("ignores the previous transfer lookup after the item is removed",async()=>{
  fixture.listingReference.mockImplementation(async input=>input.method==="GET"?{reference:{itemId,storeId},revision:2}:{reference:input.body.reference,revision:3});
  let resolve!:(page:unknown)=>void;
  fixture.sourceLookup.mockReturnValueOnce(new Promise(ok=>{resolve=ok}));
  open();
  const change=await screen.findByRole("button",{name:"更换商品"});
  act(()=>fixture.afterTransfer({preparation:{id:preparationId,sourceBatchId:itemId,sourceRevision:1,name:"Product",count:1,revision:1,createdAt:"2026-12-07T00:00:00Z"},replayed:false},{route:"transfer",command:{itemIds:[itemId]}}));
  expect(fixture.sourceLookup).toHaveBeenCalled();
  await act(async()=>fireEvent.click(change));
  await act(async()=>resolve({total:1,items:[fixture.source]}));
  expect(fixture.listingReference.mock.calls.filter(([v])=>v.method==="PATCH").map(([v])=>v.body.reference)).toEqual([{storeId}]);
});

it("ignores a late listing title after another intake selection",async()=>{
  remember();
  let finish!:(subject:unknown)=>void;
  fixture.subject.mockReturnValueOnce(new Promise(resolve=>{finish=resolve}));
  let current=true;
  render(<ChatListingPanel scope={scope} conversationId={conversationId} authorizationKey="authorization" enabled
    titleTasks={[]} beginSelection={()=>()=>current} onPrepareTitle={fixture.title}/>);
  fireEvent.click(await screen.findByRole("button",{name:"在对话中准备英文标题"}));
  await waitFor(()=>expect(fixture.subject).toHaveBeenCalled());
  current=false;
  await act(async()=>finish({subject:{kind:"own_product",id:itemId,catalogVersion:"3",publicationId:fixture.item.source.publicationId}}));
  expect(fixture.title).not.toHaveBeenCalled();
});

it.each([
  [true,true,"not_sent","已发布到在线商店","原渠道发布请求未发送。"],
  [true,false,"succeeded","当前未发布到在线商店","原渠道发布请求已成功。"],
  [false,false,"not_sent","店铺当前状态待核实","原渠道发布请求未发送。"],
] as const)("separates observation and original publication receipt (%s, %s, %s)",(observed,published,publication,status,receipt)=>{
  const channel=shopifyChannelResult.parse({sourceId,storeId,receiptId,productId:"gid://shopify/Product/55",
    publicationId:"gid://shopify/Publication/77",activation:"succeeded",publication,observed,active:observed,published,canContinue:false});
  const refresh=vi.fn();
  render(<ChatShopifyResult channel={channel} awaitingPublish={false} busy={false} refresh={refresh}/>);
  expect(screen.getByRole("status")).toHaveTextContent(status);
  expect(screen.getByText(receipt)).toBeVisible();
  expect(screen.queryByRole("button",{name:/继续发布|确认发布/})).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"查看最新状态"}));
  expect(refresh).toHaveBeenCalledTimes(1);
});

it.each([
  [true, "not_sent", "已发布到在线商店", "原商品启用请求未发送。"],
  [true, "failed_definitive", "已发布到在线商店", "原商品启用请求失败。"],
  [false, "not_sent", "店铺当前状态待核实", "原商品启用请求未发送。"],
] as const)("retains the original activation receipt when publication never started (%s, %s)",(observed,activation,status,receipt)=>{
  const channel=shopifyChannelResult.parse({sourceId,storeId,receiptId,productId:"gid://shopify/Product/55",
    publicationId:"gid://shopify/Publication/77",activation,observed,active:observed,published:observed,canContinue:false});
  render(<ChatShopifyResult channel={channel} awaitingPublish={false} busy={false} refresh={vi.fn()}/>);
  expect(screen.getByRole("status")).toHaveTextContent(status);
  expect(screen.getByText(receipt)).toBeVisible();
  expect(screen.queryByText(/原渠道发布请求/)).toBeNull();
});
