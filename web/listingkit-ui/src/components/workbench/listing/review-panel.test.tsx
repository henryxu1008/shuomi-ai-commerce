import {afterEach,expect,it,vi} from "vitest";
import {cleanup,fireEvent,render,screen} from "@testing-library/react";
import {titleProposalFixture} from "@/test/product-title-review-fixture";
import {ProductTitleReviewError} from "@/lib/api/product-title-review-client";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {ListingReviewPanel} from "./review-panel";
import type {ListingCommandState} from "./use-listing-command";

const calls=vi.hoisted(()=>({member:"m1",read:vi.fn(),record:vi.fn()}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({effectiveMemberId:calls.member})}));
vi.mock("@/lib/api/product-title-review-client",async original=>({...await original<object>(),fetchProductTitleProposal:calls.read}));
vi.mock("@/lib/api/supply-chain",async original=>({...await original<object>(),readSupplyRecord:calls.record}));
afterEach(cleanup);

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
 await screen.findByText("Original title");
 expect(screen.queryByDisplayValue("My pending title")).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"编辑标题"}));
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"Must stay hidden"}});
 calls.record.mockRejectedValueOnce(new SupplyAPIError("PERMISSION_DENIED",403));
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 await screen.findByRole("alert");
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 await screen.findByText("Original title");
 expect(screen.queryByDisplayValue("Must stay hidden")).toBeNull();
 expect(command.execute).not.toHaveBeenCalled();
});

it.each(["OUTCOME_UNKNOWN","PERMISSION_DENIED"])("requires a fresh detail after a listing edit returns %s",async error=>{
 const p=titleProposalFixture();
 const command={ready:true,error,execute:vi.fn().mockResolvedValue(undefined)} as unknown as ListingCommandState;
 calls.read.mockResolvedValue(p);
 calls.record.mockResolvedValue({id:"record",revision:1,source:{id:"source",source:{productKey:p.input.product_key}},
   effectiveVersion:p.input.base_version,merchant:{store_id:"store"}});
 render(<ListingReviewPanel scope={{organizationId:"one",userId:"owner"}} storeId="store"
   item={{sourceId:"source",recordId:"record",recordRevision:1,status:"review",resultReference:p.proposal_id}}
   roles={[]} permissions={["listingkit.admin.write"]} command={command} saved={0} onApplied={vi.fn()}/>);
 fireEvent.click(await screen.findByRole("button",{name:"编辑标题"}));
 fireEvent.change(screen.getByRole("textbox"),{target:{value:"My private edit"}});
 fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
 await screen.findByText(/请刷新原提案/);
 expect(screen.queryByDisplayValue("My private edit")).toBeNull();
 expect(screen.queryByText("Original title")).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"刷新原提案"}));
 await screen.findByText("Original title");
 if(error==="PERMISSION_DENIED")expect(screen.queryByDisplayValue("My private edit")).toBeNull();
 else expect(screen.getByDisplayValue("My private edit")).toBeVisible();
 expect(command.execute).toHaveBeenCalledOnce();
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
