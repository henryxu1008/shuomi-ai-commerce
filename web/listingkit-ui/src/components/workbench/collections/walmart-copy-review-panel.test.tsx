import {cleanup,render,screen} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach,expect,it,vi} from "vitest";
import {WalmartCopyReviewPanel} from "./walmart-copy-review-panel";
import {SupplyAPIError} from "@/lib/api/supply-chain";

const api=vi.hoisted(()=>({options:vi.fn(),fields:vi.fn(),prepare:vi.fn(),confirm:vi.fn(),read:vi.fn(),ruleCommand:vi.fn(),capture:vi.fn()}));
vi.mock("@/lib/api/supply-chain",async importActual=>({
 ...await importActual<object>(),readWalmartReviewOptions:api.options,readWalmartReviewFields:api.fields,
 prepareWalmartReview:api.prepare,confirmWalmartReview:api.confirm,readWalmartDraft:api.read,readWalmartRuleCommand:api.ruleCommand,captureWalmartRule:api.capture,
}));
afterEach(()=>{cleanup();vi.resetAllMocks()});

it.each(["unknown","saved"])("keeps the first explicit confirmation and reads only after UNKNOWN (%s)",async mode=>{
 const user=userEvent.setup(),scope={organizationId:"org",userId:"actor"};
 const id="22222233-4455-4677-8899-aabbccddeeff",ruleId="55552233-4455-4677-8899-aabbccddeeff";
 const hash="a".repeat(64), time="2026-12-17T01:33:01.123Z";
 const rule={id:ruleId,hash,version:"v1",observedAt:time,productType:"Storage"};
 const input={draftId:id,expectedRevision:1,ruleRecordId:ruleId,sourceSKU:"fixture-sku",identifier:{productIdType:"GTIN",productId:"00012345678905"},
  condition:"New",price:"23.02",shippingWeight:"1.4",mainImageId:"approved-one",values:{},englishConfirmed:true as const};
 const saved={id,revision:1,receiptId:id,sourceVersion:"2",sourceLanguage:"en-US",outdated:false,state:"pending_completion" as const,
  content:{title:"Oak case",description:"Solid oak."},savedAt:time,localReview:{input,rule} } as React.ComponentProps<typeof WalmartCopyReviewPanel>["saved"];
 const accepted=vi.fn(), cancelled=vi.fn();
 const response={draft:saved};
 api.options.mockResolvedValue({draftId:id,revision:1,state:"ready",sourceSKU:input.sourceSKU,rules:[rule],images:[{id:input.mainImageId,name:"Fixture"}]});
 api.fields.mockResolvedValue({draftId:id,rule,conditionChoices:["New"],fields:[]});
 api.prepare.mockResolvedValue({digest:hash});
 if(mode==="unknown")api.confirm.mockRejectedValue(new SupplyAPIError("OUTCOME_UNKNOWN",503));else api.confirm.mockResolvedValue(response);
 api.read.mockRejectedValueOnce(new SupplyAPIError("NOT_FOUND",404)).mockRejectedValueOnce(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",502)).mockResolvedValueOnce(response);
 render(<WalmartCopyReviewPanel scope={scope} item="item" store="store" saved={saved} cancel={cancelled} accepted={accepted} permissionLost={vi.fn()}/>);
 await user.selectOptions(await screen.findByLabelText("Walmart 商品类目"),ruleId);
 await user.click(await screen.findByRole("checkbox"));
 await user.click(screen.getByRole("button",{name:"本地校验"}));
 await user.click(await screen.findByRole("button",{name:"确认本地审核"}));
 expect(api.confirm).toHaveBeenCalledTimes(1);
 if(mode==="saved"){expect(accepted).toHaveBeenCalledWith(response);return}
 const [, , , , key]=api.confirm.mock.calls[0];
 for(const message of [/尚未查到原审核结果/,/暂时无法确认原审核结果/]){
  await user.click(await screen.findByRole("button",{name:"查询本地审核结果"}));
  expect(await screen.findByText(message)).toBeVisible();
  expect(screen.queryByRole("button",{name:"按原资料再试"})).toBeNull();
  expect(screen.queryByRole("button",{name:"确认本地审核"})).toBeNull();
  expect(screen.getByRole("button",{name:"返回草稿"})).toBeDisabled();
  expect(screen.getByLabelText("商品编号")).toHaveValue(input.identifier.productId);
 }
 await user.click(screen.getByRole("button",{name:"查询本地审核结果"}));
 expect(api.read.mock.calls.map(call=>call[4])).toEqual([key,key,key]);
 expect(api.confirm).toHaveBeenCalledTimes(1);
 expect(accepted).toHaveBeenCalledWith(response);
});

it("keeps the original rule lookup readable while blocking cancel and further work",async()=>{
 const u=userEvent.setup(),id="22222233-4455-4677-8899-aabbccddeeff", key="33332233-4455-4677-8899-aabbccddeeff";
 const cancel=vi.fn();
 api.options.mockResolvedValue({draftId:id,revision:1,state:"rules_unavailable",ruleCaptureAvailable:true,pendingRule:{commandKey:key}});
 api.ruleCommand.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
 const saved={id,revision:1,content:{title:"Oak case"}} as React.ComponentProps<typeof WalmartCopyReviewPanel>["saved"];
 render(<WalmartCopyReviewPanel scope={{organizationId:"org",userId:"actor"}} item="item" store="store" saved={saved} cancel={cancel} accepted={vi.fn()} permissionLost={vi.fn()}/>);
 const lookup=await screen.findByRole("button",{name:"查询规则读取结果"});
 expect(screen.getByRole("button",{name:"返回草稿"})).toBeDisabled();
 expect(screen.getByRole("button",{name:"读取本店类目"})).toBeDisabled();
 await u.click(lookup);
 expect(await screen.findByRole("alert")).toBeVisible();
 expect(screen.getByRole("button",{name:"返回草稿"})).toBeDisabled();
 expect(api.ruleCommand).toHaveBeenCalledWith({organizationId:"org",userId:"actor"},"item","store",key,expect.any(AbortSignal));
 expect(api.capture).not.toHaveBeenCalled();
 expect(api.confirm).not.toHaveBeenCalled();
 expect(cancel).not.toHaveBeenCalled();
});
