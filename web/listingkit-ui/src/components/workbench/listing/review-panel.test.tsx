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
 await screen.findByRole("alert");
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
