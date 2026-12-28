import {act,cleanup,render,renderHook,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {titleProposalFixture} from "@/test/product-title-review-fixture";
import {useListingCommand} from "./use-listing-command";
import {ListingCommandFeedback} from "./command-feedback";
import {loadSupplyIntent,saveSupplyIntent} from "@/lib/api/supply-intent";
import {SupplyAPIError,type SupplyIntent,type SupplyScope} from "@/lib/api/supply-chain";
import {colorSplitPlanFixture,unresolvedLocalTargetFixture,importIds} from "@/test/shein-import-fixture";

const f=vi.hoisted(()=>({context:{permissions:[] as string[],pendingSupplyIntent:null as SupplyIntent|null,supplyIntentReady:true,setPendingSupplyIntent:vi.fn<(v:SupplyIntent|null,expected:SupplyIntent|null)=>boolean>(),registerOrganizationSwitchGuard:()=>()=>{}},read:vi.fn(),write:vi.fn(),saved:vi.fn()}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>f.context}));
vi.mock("@/lib/api/supply-chain",async original=>({...await original<object>(),supplyCommand:f.write,readSupplyCommand:f.read}));
const actor={userId:"actor",organizationId:"org"};
beforeEach(()=>{
 vi.clearAllMocks();sessionStorage.clear();f.context.permissions=["workbench.supply.manage"];f.write.mockReset();
 sessionStorage.setItem("listingkit.supply.intent",JSON.stringify(unresolvedLocalTargetFixture().intent));
 f.context.pendingSupplyIntent=loadSupplyIntent();
 f.context.setPendingSupplyIntent.mockImplementation((intent,expected)=>{if(!saveSupplyIntent(intent,expected))return false;f.context.pendingSupplyIntent=intent;return true});
 f.read.mockResolvedValue(unresolvedLocalTargetFixture().receipt);
});
afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals()});

it("holds the original UNKNOWN through reload and blocks new writes before purpose selection",async()=>{
 const prior=unresolvedLocalTargetFixture().intent;
 const {result,rerender}=renderHook(({scope}:{scope:SupplyScope})=>useListingCommand(scope,f.saved),{initialProps:{scope:actor as SupplyScope}});
 expect(result.current.pending).toEqual(prior);expect(result.current.foreign).toBe(true);
 for(const scope of [actor,{...actor,draftKind:"official" as const,draftSourceId:importIds.source},{...actor,draftKind:"local" as const,draftSourceId:importIds.batch},{...actor,userId:"other",draftKind:"local" as const,draftSourceId:importIds.source},{...actor,organizationId:"other",draftKind:"local" as const,draftSourceId:importIds.source}]){
  rerender({scope});
  await act(async()=>{result.current.verify();result.current.retry();await result.current.execute("save-target",prior.command)});
 }
 expect(f.read).not.toHaveBeenCalled();expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toEqual(prior);
 rerender({scope:{...actor,draftKind:"local",draftSourceId:importIds.source}});
 expect(result.current.foreign).toBe(false);
 await act(async()=>{result.current.verify()});
 await waitFor(()=>expect(f.saved).toHaveBeenCalled());
 expect(f.read).toHaveBeenCalledWith({...prior,draftKind:"local"},expect.any(AbortSignal));
 expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toBeNull();
});
it("sends a source-bound color split once and recovers its original nested-source intent",async()=>{
 sessionStorage.clear();f.context.pendingSupplyIntent=null;
 const command=colorSplitPlanFixture();
 f.write.mockRejectedValue(new SupplyAPIError("OUTCOME_UNKNOWN",503));f.read.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
 const {result,rerender}=renderHook(({source}:{source:string})=>useListingCommand({...actor,draftKind:"official",draftSourceId:source},f.saved),{initialProps:{source:importIds.source}});
 await act(async()=>{await result.current.execute("create-color-split",command,importIds.saved)});
 expect(f.write).toHaveBeenCalledTimes(1);expect(loadSupplyIntent()).toMatchObject({key:importIds.saved,route:"create-color-split",command:{request:{sourceId:importIds.source}}});
 rerender({source:importIds.batch});await act(async()=>{result.current.verify()});expect(f.read).not.toHaveBeenCalled();
 rerender({source:importIds.source});await act(async()=>{result.current.verify()});await waitFor(()=>expect(result.current.error).toBe("NOT_FOUND"));
 expect(f.read).toHaveBeenCalledWith(loadSupplyIntent(),expect.any(AbortSignal));expect(f.write).toHaveBeenCalledTimes(1);
});

it.each(["NOT_FOUND","DEPENDENCY_UNAVAILABLE"])("keeps an unresolved original key read-only after %s",async code=>{
 const prior=unresolvedLocalTargetFixture().intent;
 f.read.mockRejectedValue(new SupplyAPIError(code,code==="NOT_FOUND"?404:503));
 const {result}=renderHook(()=>useListingCommand({...actor,draftKind:"local",draftSourceId:importIds.source},f.saved));
 await act(async()=>{result.current.verify()});
 await waitFor(()=>expect(result.current.error).toBe(code));
 expect(result.current.pending).toEqual(prior);expect(loadSupplyIntent()).toEqual(prior);
 await act(async()=>{result.current.retry();await result.current.execute("save-target",prior.command)});
 render(<ListingCommandFeedback state={result.current}/>);
 expect(screen.getByRole("button",{name:"核实原操作"})).toBeEnabled();
 expect(screen.queryByRole("button",{name:"重试原请求"})).not.toBeInTheDocument();
 expect(f.read).toHaveBeenCalledTimes(1);expect(f.write).not.toHaveBeenCalled();expect(f.saved).not.toHaveBeenCalled();
});
it("retains the original intent when the real GET returns a different saved payload",async()=>{
 const fixture=unresolvedLocalTargetFixture(),receipt=structuredClone(fixture.receipt);
 receipt.record.input.draft.product.multi_language_name_list[0].name="another payload";
 vi.stubGlobal("fetch",vi.fn().mockImplementation(()=>Promise.resolve(new Response(JSON.stringify(receipt),{headers:{"Content-Type":"application/json"}}))));
 const api=await vi.importActual<typeof import("@/lib/api/supply-chain")>("@/lib/api/supply-chain");
 f.read.mockImplementation(api.readSupplyCommand);
 const {result}=renderHook(()=>useListingCommand({...actor,draftKind:"local",draftSourceId:importIds.source},f.saved));
 await act(async()=>{result.current.verify()});
 await waitFor(()=>expect(result.current.error).toBe("DEPENDENCY_UNAVAILABLE"));
 expect(loadSupplyIntent()).toEqual(fixture.intent);expect(f.saved).not.toHaveBeenCalled();expect(f.write).not.toHaveBeenCalled();
});
it("keeps the existing explicitly scoped official retry on its original key",async()=>{
 const {localTrial:discarded,...command}=unresolvedLocalTargetFixture().intent.command;void discarded;
 const prior={...unresolvedLocalTargetFixture().intent,command,draftKind:"official" as const,draftSourceId:importIds.source};
 sessionStorage.setItem("listingkit.supply.intent",JSON.stringify(prior));f.context.pendingSupplyIntent=loadSupplyIntent();
 f.read.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));f.write.mockResolvedValue({replayed:true});
 const {result}=renderHook(()=>useListingCommand({...actor,draftKind:"official",draftSourceId:importIds.source},f.saved));
 await act(async()=>{result.current.verify()});await waitFor(()=>expect(result.current.error).toBe("NOT_FOUND"));
 await act(async()=>{result.current.retry()});await waitFor(()=>expect(f.saved).toHaveBeenCalled());
 expect(f.write).toHaveBeenCalledWith(prior,expect.any(AbortSignal));expect(loadSupplyIntent()).toBeNull();
});
it.each(["UPLOADED_ORIGINALS_CHANGED", "REVISION_CONFLICT", "DEPENDENCY_UNAVAILABLE", "PERMISSION_DENIED"])(
 "keeps only genuinely unresolved uploaded-original approvals after %s", async code=>{
  const prior={
   ...actor,key:importIds.saved,route:"approve" as const,
   command:{uploadedOriginals:true,selection:{itemId:importIds.source,originalPublicationId:importIds.source,
    originalSnapshotVersion:"1",effectiveCatalogVersion:"1",targetPlatform:"product"},
    images:[{id:importIds.source,role:"main"}],approved:[]},
  };
  sessionStorage.clear();
  expect(saveSupplyIntent(prior)).toBe(true);
  f.context.pendingSupplyIntent=loadSupplyIntent();
  const status=code==="PERMISSION_DENIED"?403:code==="DEPENDENCY_UNAVAILABLE"?503:409;
  f.write.mockRejectedValue(new SupplyAPIError(code,status));
  const ended=vi.fn();
  const {result}=renderHook(()=>useListingCommand(actor,f.saved,ended));
  await act(async()=>{result.current.verify()});
  await waitFor(()=>expect(result.current.error).toBe(code));
  expect(f.write).toHaveBeenCalledExactlyOnceWith(prior,expect.any(AbortSignal));
  expect(f.read).not.toHaveBeenCalled();
  expect(f.saved).not.toHaveBeenCalled();
  if(code==="UPLOADED_ORIGINALS_CHANGED"){
   expect(ended).toHaveBeenCalledExactlyOnceWith(prior);
   expect(loadSupplyIntent()).toBeNull();
  }else{
   expect(ended).not.toHaveBeenCalled();
   expect(loadSupplyIntent()).toEqual(prior);
  }
 },
);

const recoveryPermissions=["workbench.supply.read","workbench.supply.manage","listingkit.admin.write"];
function startReview(){
 sessionStorage.clear();
 const pending:SupplyIntent={...actor,key:importIds.saved,route:"review-decision",command:{
  proposalId:importIds.source,sourceId:importIds.source,recordId:importIds.saved,
  productKey:"product",baseVersion:"1",input:{action:"accept",expected_revision:"1"},
 }};
 expect(saveSupplyIntent(pending)).toBe(true);
 f.context.pendingSupplyIntent=loadSupplyIntent();
 f.context.permissions=[...recoveryPermissions];
 const proposal={...titleProposalFixture(),proposal_id:importIds.source,owner:actor.userId};
 f.read.mockResolvedValue({found:false,proposal});
 return {pending,proposal};
}
it("allows an explicit same-key review retry only after confirming absence for this review",async()=>{
 const {pending,proposal}=startReview();
 f.write.mockResolvedValue(proposal);
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.retry()});
 expect(f.write).not.toHaveBeenCalled();
 await act(async()=>{result.current.verify()});
 expect(f.read).toHaveBeenCalledExactlyOnceWith(pending,expect.any(AbortSignal));
 expect(loadSupplyIntent()).toEqual(pending);
 expect(f.saved).not.toHaveBeenCalled();
 const view=render(<ListingCommandFeedback state={result.current}/>);
 expect(screen.getByRole("button",{name:"查看审核回执"})).toBeEnabled();
 expect(screen.getByRole("button",{name:"按原请求接受提案"})).toBeEnabled();
 f.context.permissions=["workbench.supply.read"];rerender();
 view.rerender(<ListingCommandFeedback state={result.current}/>);
 expect(screen.queryByRole("button",{name:/按原请求/})).toBeNull();
 await act(async()=>{result.current.retry()});expect(f.write).not.toHaveBeenCalled();
 f.context.permissions=[...recoveryPermissions];rerender();
 await act(async()=>{result.current.retry()});expect(f.write).not.toHaveBeenCalled();
 await act(async()=>{result.current.verify()});
 await act(async()=>{result.current.retry()});
 expect(f.write).toHaveBeenCalledExactlyOnceWith(pending,expect.any(AbortSignal));
 expect(loadSupplyIntent()).toBeNull();
});
it("never uses absence of another receipt to offer a retry for a different original",async()=>{
 sessionStorage.clear();
 const pending:SupplyIntent={...actor,key:importIds.saved,route:"transfer",command:{batchId:importIds.batch,expectedRevision:1}};
 expect(saveSupplyIntent(pending)).toBe(true);
 f.context.pendingSupplyIntent=loadSupplyIntent();
 f.read.mockRejectedValueOnce(new SupplyAPIError("NOT_FOUND",404));
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(result.current.canRetry).toBe(true);
 f.context.pendingSupplyIntent={...pending,key:importIds.batch};rerender();
 await act(async()=>{result.current.retry()});
 expect(f.write).not.toHaveBeenCalled();
 expect(result.current.canRetry).toBe(false);
});
it.each(["failed","new-key","readonly","no-admin","replaced-while-reading"])("does not release or submit the original review on %s",async reason=>{
 const {pending,proposal}=startReview();
 let finish:(value:unknown)=>void=()=>{};
 if(reason==="replaced-while-reading")f.read.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve}));
 if(reason==="failed")f.read.mockRejectedValueOnce(new SupplyAPIError("NOT_FOUND",404));
 if(reason==="readonly")f.read.mockResolvedValueOnce({found:false,proposal:{...proposal,execution_mode:{mode:"read_only"}}});
 if(reason==="no-admin")f.context.permissions=["workbench.supply.read"];
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 if(reason==="new-key"||reason==="replaced-while-reading"){
  const other={...pending,key:importIds.batch};sessionStorage.setItem("listingkit.supply.intent",JSON.stringify(other));f.context.pendingSupplyIntent=loadSupplyIntent();rerender();
  await act(async()=>finish({found:true,proposal:{...proposal,revision:"2",state:"accepted"}}));
 }
 await act(async()=>{result.current.retry()});
 expect(f.write).not.toHaveBeenCalled();
 expect(f.saved).not.toHaveBeenCalled();
 expect(loadSupplyIntent()).toEqual(f.context.pendingSupplyIntent);
 expect(loadSupplyIntent()).not.toBeNull();
 render(<ListingCommandFeedback state={result.current}/>);
 expect(screen.queryByRole("button",{name:/按原请求|重试原请求/})).toBeNull();
});
it.each([false,true])("refreshes after an advanced revision without claiming a missing review succeeded (found=%s)",async found=>{
 const {proposal}=startReview();
 f.read.mockResolvedValueOnce({found,proposal:{...proposal,revision:"3"}});
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(loadSupplyIntent()).toBeNull();
 expect(f.write).not.toHaveBeenCalled();
 if(found)expect(f.saved).toHaveBeenCalledWith(expect.objectContaining({revision:"3"}),expect.anything());
 else{expect(f.saved).not.toHaveBeenCalled();expect(result.current.error).toBe("REVIEW_ADVANCED")}
});
it.each(["approve","resolve-upload"] as const)("describes the actual effect of continuing %s and never labels it as viewing a receipt",async route=>{
 const intent={...actor,key:importIds.saved,route,command:route==="approve"?{images:[]}:{spu:"sku"}};
 f.context.pendingSupplyIntent=intent;f.context.permissions=[...recoveryPermissions];
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 render(<ListingCommandFeedback state={result.current} chat/>);
 expect(screen.queryByRole("button",{name:/查看|核实原操作/})).toBeNull();
 expect(screen.getByRole("button",{name:route==="approve"?"按原请求确认图片":"继续查询并记录上传结果"})).toBeEnabled();
});

it.each(["other key","changed subset","same key"])("protects the first unresolved selection from a second Chat panel (%s)",async mode=>{
 sessionStorage.clear();f.context.pendingSupplyIntent=null;
 const command={batchId:importIds.batch,expectedRevision:2,itemIds:[importIds.source]};
 const a=renderHook(()=>useListingCommand(actor,f.saved));
 const b=renderHook(()=>useListingCommand(actor,f.saved));
 // The second panel started rereading the original before the first claimed the slot.
 const delayed=b.result.current.execute;
 const first={...actor,key:importIds.saved,route:"transfer",command};
 f.write.mockRejectedValue(new SupplyAPIError("OUTCOME_UNKNOWN",503));
 await act(async()=>{await a.result.current.execute("transfer",command,importIds.saved)});
 expect(loadSupplyIntent()).toEqual(first);
 await act(async()=>{await delayed("transfer",mode==="changed subset"?{...command,itemIds:[importIds.batch]}:command,mode==="other key"?importIds.source:importIds.saved)});
 expect(f.write).toHaveBeenCalledExactlyOnceWith(first,expect.any(AbortSignal));
 expect(b.result.current.error).toBe("PENDING_CHANGED");
 expect(loadSupplyIntent()).toEqual(first);
});

it.each(["success","rejected"])("a late transfer %s cannot release a new selection with the same key",async mode=>{
 sessionStorage.clear();f.context.pendingSupplyIntent=null;
 const command={batchId:importIds.batch,expectedRevision:2,itemIds:[importIds.source]};
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 let finish!:()=>void;
 f.write.mockImplementationOnce(()=>new Promise((resolve,reject)=>{finish=()=>mode==="success"?resolve({replayed:false}):reject(new SupplyAPIError("REVISION_CONFLICT",409))}));
 let request:unknown;
 act(()=>{request=result.current.execute("transfer",command,importIds.saved)});
 const other={...actor,key:importIds.saved,route:"transfer",command:{...command,expectedRevision:3}};
 sessionStorage.setItem("listingkit.supply.intent",JSON.stringify(other));
 await act(async()=>{finish();await request});
 expect(loadSupplyIntent()).toEqual(other);
 expect(f.saved).not.toHaveBeenCalled();
});

it("an old selection check cannot start after member access changes",async()=>{
 sessionStorage.clear();f.context.pendingSupplyIntent=null;
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 const delayed=result.current.execute;
 f.context.permissions=[];rerender();
 await act(async()=>{await delayed("transfer",{batchId:importIds.batch,expectedRevision:2,itemIds:[importIds.source]},importIds.saved)});
 expect(f.write).not.toHaveBeenCalled();
 expect(loadSupplyIntent()).toBeNull();
});
