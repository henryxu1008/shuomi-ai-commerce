import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {cleanup,fireEvent,render,screen} from "@testing-library/react";
import {titleProposalFixture} from "@/test/product-title-review-fixture";
import {ProductTitleReviewError} from "@/lib/api/product-title-review-client";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {loadSupplyIntent,saveSupplyIntent} from "@/lib/api/supply-intent";
import {ListingReviewPanel} from "./review-panel";
import {useListingCommand,type ListingCommandState} from "./use-listing-command";

const calls=vi.hoisted(()=>({member:"m1",read:vi.fn(),record:vi.fn(),submit:vi.fn(),claim:vi.fn(),receipt:vi.fn()}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({
 effectiveMemberId:calls.member,supplyIntentReady:true,permissions:["listingkit.admin.write","workbench.supply.read"],
 pendingSupplyIntent:loadSupplyIntent(),setPendingSupplyIntent:calls.claim,registerOrganizationSwitchGuard:()=>()=>{},
})}));
vi.mock("@/lib/api/product-title-review-client",async original=>({...await original<object>(),fetchProductTitleProposal:calls.read,readProductReviewReceipt:calls.receipt}));
vi.mock("@/lib/api/supply-chain",async original=>({...await original<object>(),readSupplyRecord:calls.record,supplyCommand:calls.submit}));
beforeEach(()=>{vi.resetAllMocks();calls.claim.mockImplementation(saveSupplyIntent);calls.member="m1";localStorage.clear();sessionStorage.clear()});
afterEach(()=>{cleanup();vi.restoreAllMocks();localStorage.clear();sessionStorage.clear()});

it("retains the title draft while rereading a pinned listing review after a timeout",async()=>{
 const p=titleProposalFixture();
 const key=p.input.product_key;
 const command={ready:true,execute:vi.fn()} as unknown as ListingCommandState;
 calls.read.mockResolvedValue(p);
 calls.record.mockResolvedValue({id:"record",revision:1,source:{id:"source",source:{productKey:key}},
   effectiveVersion:p.input.base_version,merchant:{store_id:"store"}});
 const panel = () => <ListingReviewPanel scope={{organizationId:"one",userId:"owner"}} storeId="store"
   item={{sourceId:"source",recordId:"record",recordRevision:1,status:"review",resultReference:p.proposal_id}}
   roles={[]} permissions={["listingkit.admin.write"]} command={command} saved={0} onApplied={vi.fn()}/>;
 const page=render(panel());
 fireEvent.click(await screen.findByRole("button",{name:"编辑标题"}));
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"My pending title"}});
 calls.read.mockRejectedValueOnce(new ProductTitleReviewError(504,"deadline_exceeded",{error:"deadline_exceeded"},"rejected"));
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("请求超时");
 expect(screen.queryByDisplayValue("My pending title")).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 expect(await screen.findByDisplayValue("My pending title")).toBeVisible();
 calls.member="m2";
 page.rerender(panel());
 await screen.findByRole("button",{name:"编辑标题"});
 expect(screen.queryByDisplayValue("My pending title")).toBeNull();
 calls.member="m1";
 page.rerender(panel());
 expect(await screen.findByDisplayValue("My pending title")).toBeVisible();
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"Must stay hidden"}});
 calls.record.mockRejectedValueOnce(new SupplyAPIError("PERMISSION_DENIED",403));
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 await screen.findByRole("alert");
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 await screen.findByText("Original title");
 expect(screen.queryByDisplayValue("Must stay hidden")).toBeNull();
 expect(command.execute).not.toHaveBeenCalled();
});

it("restores a closed listing only after verifying both bindings, hiding edits while a command is pending",async()=>{
 const p=titleProposalFixture();
 const scope={organizationId:"one",userId:"owner"};
 const item={sourceId:"source",recordId:"record",recordRevision:1,status:"review" as const,resultReference:p.proposal_id};
 const command={ready:true,execute:vi.fn()} as unknown as ListingCommandState;
 const panel=(state=command)=><ListingReviewPanel scope={scope} storeId="store" item={item}
   roles={[]} permissions={["listingkit.admin.write"]} command={state} saved={0} onApplied={vi.fn()}/>;
 calls.read.mockResolvedValue(p);
 calls.record.mockResolvedValue({id:"record",revision:1,source:{id:"source",source:{productKey:p.input.product_key}},
   effectiveVersion:p.input.base_version,merchant:{store_id:"store"}});
 const first=render(panel());
 fireEvent.click(await screen.findByRole("button",{name:"编辑标题"}));
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"Local title"}});
 first.unmount();
 const page=render(panel({...command,pending:{...scope,key:"key",route:"review-decision",reviewMemberId:"m1",command:{proposalId:p.proposal_id}}}));
 await screen.findByText("Original title");
 expect(screen.queryByDisplayValue("Local title")).toBeNull();
 expect(screen.queryByRole("button",{name:"编辑标题"})).toBeNull();
 page.rerender(panel());
 expect(await screen.findByDisplayValue("Local title")).toBeVisible();
 expect(calls.record).toHaveBeenCalledTimes(2);
 expect(calls.read).toHaveBeenCalledTimes(2);
 expect(command.execute).not.toHaveBeenCalled();
});

it.each(["RETRY","ADVANCED","OUTCOME_UNKNOWN","PERMISSION_DENIED","REVISION_CONFLICT","UNSENT","MARK_FAILED","AUTHENTICATION_REQUIRED","IDENTITY_CONTEXT_CHANGED"])("protects the original edit after a listing request returns %s",async scenario=>{
 const error=["RETRY","ADVANCED"].includes(scenario)?"OUTCOME_UNKNOWN":scenario;
 const p=titleProposalFixture();
 const scope={organizationId:"one",userId:"owner"};
 const item={sourceId:"33333333-3333-4333-8333-333333333333",recordId:"22222222-2222-4222-8222-222222222222",recordRevision:1,status:"review" as const,resultReference:p.proposal_id};
 if(error==="UNSENT")calls.claim.mockReturnValueOnce(false);
 else if(error!=="MARK_FAILED"){
   const status=error==="PERMISSION_DENIED"?403:error==="AUTHENTICATION_REQUIRED"?401:error==="OUTCOME_UNKNOWN"?503:409;
   calls.submit.mockRejectedValueOnce(new SupplyAPIError(error,status));
 }
 calls.read.mockResolvedValue(p);
 calls.record.mockResolvedValue({id:item.recordId,revision:1,source:{id:item.sourceId,source:{productKey:p.input.product_key}},
   effectiveVersion:p.input.base_version,merchant:{store_id:"store"}});
 function Panel(){
  const command=useListingCommand(scope,vi.fn());
  return <ListingReviewPanel scope={scope} storeId="store" item={item} roles={[]}
    permissions={["listingkit.admin.write"]} command={command} saved={0} onApplied={vi.fn()}/>;
 }
 const page=render(<Panel/>);
 fireEvent.click(await screen.findByRole("button",{name:"编辑标题"}));
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"My private edit"}});
 if(error==="MARK_FAILED"){
   const write=Storage.prototype.setItem;
   vi.spyOn(Storage.prototype,"setItem").mockImplementation(function(this:Storage,key,value){
    if(this===localStorage)throw new Error("Storage full");
    write.call(this,key,value);
   });
 }
 fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
 if(error==="MARK_FAILED"){
   await screen.findByText(/浏览器.*存储/);
   expect(loadSupplyIntent()).toBeNull();
   expect(calls.submit).not.toHaveBeenCalled();
   fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
   expect(await screen.findByDisplayValue("My private edit")).toBeVisible();
   return;
 }
 await screen.findByText(/请刷新原提案/);
 expect(screen.queryByDisplayValue("My private edit")).toBeNull();
 expect(screen.queryByText("Original title")).toBeNull();
 const original=loadSupplyIntent();
 expect(!!original).toBe(error==="OUTCOME_UNKNOWN");
 page.unmount();
 sessionStorage.clear(); // A new tab no longer has the original listing command.
 render(<Panel/>);
 await screen.findByText("Original title");
 if(error==="OUTCOME_UNKNOWN"||error==="PERMISSION_DENIED"){
   expect(screen.queryByDisplayValue("My private edit")).toBeNull();
   if(error==="OUTCOME_UNKNOWN"){
     const verify=await screen.findByRole("button",{name:"核实原刊登审核操作"});
     expect(screen.queryByRole("button",{name:"编辑标题"})).toBeNull();
     expect(calls.receipt).not.toHaveBeenCalled();
     calls.receipt.mockResolvedValueOnce({found:false}).mockResolvedValue({found:true});
     if(scenario==="ADVANCED")calls.read.mockResolvedValueOnce({...p,revision:"2"});
     fireEvent.click(verify);
     if(scenario==="ADVANCED"){
       await screen.findByText(/修订已变化/);
       expect(screen.queryByRole("button",{name:"重新提交原编辑"})).toBeNull();
       expect(calls.submit).toHaveBeenCalledOnce();
       return;
     }
     await screen.findByText(/可能仍在处理/);
     if(scenario==="RETRY"){
       const retry=await screen.findByRole("button",{name:"重新提交原编辑"});
       expect(calls.submit).toHaveBeenCalledOnce();
       expect(screen.getByText(/My private edit/)).toBeVisible();
       calls.submit.mockRejectedValueOnce(new SupplyAPIError("OUTCOME_UNKNOWN",503));
       fireEvent.click(retry);
       await screen.findByText(/请刷新原提案/);
       expect(calls.submit).toHaveBeenCalledTimes(2);
       expect(calls.submit.mock.calls[1][0]).toEqual(original);
       expect(loadSupplyIntent()).toEqual(original);
       return;
     }
     expect(calls.receipt).toHaveBeenCalledWith(expect.objectContaining({...scope,proposalId:p.proposal_id,idempotencyKey:original!.key,
       input:{action:"edit",title:"My private edit",expected_revision:"1"}}));
     expect(screen.queryByRole("button",{name:"编辑标题"})).toBeNull();
     fireEvent.click(verify);
     await screen.findByText(/修订尚未更新/);
     expect(screen.queryByRole("button",{name:"编辑标题"})).toBeNull();
     calls.read.mockResolvedValue({...p,revision:"2"});
     fireEvent.click(verify);
     expect(await screen.findByRole("button",{name:"编辑标题"})).toBeEnabled();
     expect(screen.queryByDisplayValue("My private edit")).toBeNull();
     expect(calls.receipt).toHaveBeenCalledTimes(3);
   }
   else expect(await screen.findByRole("button",{name:"编辑标题"})).toBeEnabled();
 }else expect(await screen.findByDisplayValue("My private edit")).toBeVisible();
 expect(calls.submit).toHaveBeenCalledTimes(error==="UNSENT"?0:1);
});

it("blocks actions and hides the draft when the listing citation lookup cannot verify access",async()=>{
 const p=titleProposalFixture();
 const command={ready:true,execute:vi.fn()} as unknown as ListingCommandState;
 calls.read.mockResolvedValue({...p,knowledge:{status:"available",originAgentRunId:p.proposal_id,citations:[]}});
 calls.record.mockResolvedValue({id:"record",revision:1,source:{id:"source",source:{productKey:p.input.product_key}},
   effectiveVersion:p.input.base_version,merchant:{store_id:"store"}});
 render(<ListingReviewPanel scope={{organizationId:"one",userId:"owner"}} storeId="store"
   item={{sourceId:"source",recordId:"record",recordRevision:1,status:"review",resultReference:p.proposal_id}}
   roles={[]} permissions={["listingkit.admin.write"]} command={command} saved={0} onApplied={vi.fn()}/>);
 fireEvent.click(await screen.findByRole("button",{name:"编辑标题"}));
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"My private edit"}});
 calls.read.mockRejectedValueOnce(new ProductTitleReviewError(503,"unavailable",{error:"unavailable"},"rejected"));
 fireEvent.click(screen.getByRole("button",{name:"查看知识出处"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("审核服务暂不可用");
 expect(screen.queryByText("Original title")).toBeNull();
 expect(screen.queryByDisplayValue("My private edit")).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 expect(await screen.findByDisplayValue("My private edit")).toBeVisible();
 expect(command.execute).not.toHaveBeenCalled();
});

it.each(["source", "citation"])("gives a definitive denial priority over a simultaneous temporary failure on %s",async origin=>{
 const p=titleProposalFixture();
 const command={ready:true,execute:vi.fn()} as unknown as ListingCommandState;
 calls.read.mockResolvedValue({...p,knowledge:{status:"available",originAgentRunId:p.proposal_id,citations:[]}});
 calls.record.mockResolvedValue({id:"record",revision:1,source:{id:"source",source:{productKey:p.input.product_key}},
   effectiveVersion:p.input.base_version,merchant:{store_id:"store"}});
 render(<ListingReviewPanel scope={{organizationId:"one",userId:"owner"}} storeId="store"
   item={{sourceId:"source",recordId:"record",recordRevision:1,status:"review",resultReference:p.proposal_id}}
   roles={[]} permissions={["listingkit.admin.write"]} command={command} saved={0} onApplied={vi.fn()}/>);
 fireEvent.click(await screen.findByRole("button",{name:"编辑标题"}));
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"Lost access"}});
 if(origin==="source"){
   calls.record.mockImplementationOnce(async()=>{await Promise.resolve();throw new SupplyAPIError("PERMISSION_DENIED",403)});
   calls.read.mockRejectedValueOnce(new ProductTitleReviewError(503,"unavailable",{error:"unavailable"},"rejected"));
 }else{
   calls.record.mockRejectedValueOnce(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",503));
   calls.read.mockImplementationOnce(async()=>{await Promise.resolve();throw new ProductTitleReviewError(404,"not_found",{error:"not_found"},"rejected")});
 }
 fireEvent.click(screen.getByRole("button",{name:origin==="source"?"刷新原提案":"查看知识出处"}));
 expect(await screen.findByRole("alert")).not.toHaveTextContent("暂不可用");
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 await screen.findByText("Original title");
 expect(screen.queryByDisplayValue("Lost access")).toBeNull();
 expect(command.execute).not.toHaveBeenCalled();
});
