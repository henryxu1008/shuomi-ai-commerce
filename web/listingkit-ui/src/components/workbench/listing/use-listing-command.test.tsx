import {act,cleanup,render,renderHook,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {titleProposalFixture} from "@/test/product-title-review-fixture";
import {useListingCommand} from "./use-listing-command";
import {ListingCommandFeedback} from "./command-feedback";
import {loadSupplyIntent,saveSupplyIntent} from "@/lib/api/supply-intent";
import {SupplyAPIError,type SupplyIntent,type SupplyScope} from "@/lib/api/supply-chain";
import {colorSplitPlanFixture,unresolvedLocalTargetFixture,importIds} from "@/test/shein-import-fixture";

const f=vi.hoisted(()=>({context:{effectiveMemberId:undefined as string|undefined,retry:vi.fn(),deniedSupplyIntent:null as SupplyIntent|null,setDeniedSupplyIntent:vi.fn(),permissions:[] as string[],pendingSupplyIntent:null as SupplyIntent|null,supplyIntentReady:true,setPendingSupplyIntent:vi.fn<(v:SupplyIntent|null,expected:SupplyIntent|null)=>boolean>(),registerOrganizationSwitchGuard:()=>()=>{}},read:vi.fn(),preview:vi.fn(),write:vi.fn(),saved:vi.fn()}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>f.context}));
vi.mock("@/lib/api/supply-chain",async original=>({...await original<object>(),supplyCommand:f.write,readSupplyCommand:f.read,previewUploadPlan:f.preview}));
const actor={userId:"actor",organizationId:"org"};
beforeEach(()=>{
 f.context.effectiveMemberId=undefined;
 f.context.deniedSupplyIntent=null;f.context.setDeniedSupplyIntent.mockImplementation(intent=>{f.context.deniedSupplyIntent=intent});
 f.context.retry.mockReset();f.read.mockReset();
 vi.clearAllMocks();sessionStorage.clear();f.context.permissions=["workbench.supply.read","workbench.supply.manage"];f.write.mockReset();
 sessionStorage.setItem("listingkit.supply.intent",JSON.stringify(unresolvedLocalTargetFixture().intent));
 f.context.pendingSupplyIntent=loadSupplyIntent();
 f.context.setPendingSupplyIntent.mockImplementation((intent,expected)=>{if(!saveSupplyIntent(intent,expected))return false;f.context.pendingSupplyIntent=intent;return true});
 f.read.mockResolvedValue(unresolvedLocalTargetFixture().receipt);
});
afterEach(()=>{cleanup();sessionStorage.clear();vi.unstubAllGlobals()});

const storeId="33333333-3333-4333-8333-333333333333";
const recoveryPlan={plan:{id:importIds.saved,input:{storeId,preparationId:importIds.batch,publicationMode:"platform"},revision:3,count:1,cancelled:false},
 items:[],counts:{upload:1},count:1,actionable:1,hash:"b".repeat(64)};
type Continuation="shein-shelf-confirm"|"continue-upload-plan"|"approve"|"resolve-upload";
function continuing(route:Continuation){
 const command=route==="shein-shelf-confirm"?{sourceId:importIds.source,storeId,receiptId:importIds.batch,skc:"BLUE-XL",token:importIds.saved}
  :route==="continue-upload-plan"?{planId:importIds.saved,expectedRevision:3,previewHash:recoveryPlan.hash,sourceIds:[importIds.source]}
  :route==="resolve-upload"?{recordId:importIds.source,attemptId:importIds.saved,spu:"SPU-129"}
  :{selection:{itemId:importIds.source,originalPublicationId:"item-a",originalSnapshotVersion:"1",effectiveCatalogVersion:"1",targetPlatform:"product"},
    approved:[],uploadedOriginals:true,images:[{id:importIds.saved,role:"main"}]};
 const intent={...actor,route,key:importIds.batch,command};
 sessionStorage.clear();expect(saveSupplyIntent(intent)).toBe(true);
 f.context.pendingSupplyIntent=loadSupplyIntent();
 f.context.permissions=[...recoveryPermissions,"workbench.listing.submit"];
 f.read.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
 f.preview.mockReset().mockResolvedValue(recoveryPlan);
 return f.context.pendingSupplyIntent!;
}
it.each(["shein-shelf-confirm","continue-upload-plan","approve","resolve-upload"] as const)("shows the frozen target and effect for %s in a blank Chat",async route=>{
 const original=continuing(route);
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 const view=render(<ListingCommandFeedback state={result.current} chat/>);
 expect(view.container).toHaveTextContent(importIds.source);
 if(route==="approve"){
   expect(view.container).toHaveTextContent(importIds.saved);
   expect(view.container).toHaveTextContent("主图");
 }else if(route==="resolve-upload"){
   expect(view.container).toHaveTextContent("SPU-129");
   expect(view.container).toHaveTextContent(importIds.saved);
 }else if(route==="shein-shelf-confirm"){
   expect(view.container).toHaveTextContent(storeId);
   expect(view.container).toHaveTextContent("BLUE-XL");
   expect(view.container).toHaveTextContent(importIds.batch);
   expect(view.container).not.toHaveTextContent(importIds.saved);
 }else{
   expect(view.container).toHaveTextContent(importIds.saved);
   await act(async()=>{result.current.verify()});
   view.rerender(<ListingCommandFeedback state={result.current} chat/>);
   expect(view.container).toHaveTextContent(storeId);
   expect(view.container).toHaveTextContent(/上传.*1/);
   expect(view.container).not.toHaveTextContent(recoveryPlan.hash);
 }
 expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toEqual(original);
});

it.each(["shein-shelf-confirm","continue-upload-plan"] as const)("cannot resume %s when only lookup is authorized",async route=>{
 const original=continuing(route);
 f.context.permissions=["workbench.supply.read"];
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(f.read).toHaveBeenCalledExactlyOnceWith(original,expect.any(AbortSignal));
 expect(f.preview).not.toHaveBeenCalled();
 expect(result.current.canRetry).toBe(false);
 await act(async()=>{result.current.retry()});
 f.context.permissions=[...recoveryPermissions,"workbench.listing.submit"];rerender();
 await act(async()=>{result.current.retry()});
 expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toEqual(original);
});

it.each(["shein-shelf-confirm","continue-upload-plan"] as const)("retains %s through a denied retry, and looks up the original key again",async route=>{
 const original=continuing(route);
 f.write.mockRejectedValue(new SupplyAPIError("PERMISSION_DENIED",403));
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(result.current.canRetry).toBe(true);
 await act(async()=>{result.current.retry()});
 expect(f.write).toHaveBeenCalledExactlyOnceWith(original,expect.any(AbortSignal));
 expect(loadSupplyIntent()).toEqual(original);
 rerender();expect(result.current.canRetry).toBe(false);
 f.read.mockResolvedValueOnce({replayed:true});
 await act(async()=>{result.current.verify()});
 expect(f.read).toHaveBeenLastCalledWith(original,expect.any(AbortSignal));
 expect(loadSupplyIntent()).toBeNull();expect(f.write).toHaveBeenCalledTimes(1);
});

it.each(["shein-shelf-confirm","continue-upload-plan","approve","resolve-upload"] as const)("hides %s after losing access to the original operation even if an unrelated grant remains",async route=>{
 const intent=continuing(route);
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 const view=render(<ListingCommandFeedback state={result.current} chat/>);
 expect(view.container).toHaveTextContent(importIds.source);
 f.context.permissions=route==="approve"||route==="resolve-upload"?["workbench.listing.submit"]:["workbench.supply.manage","workbench.listing.submit"];
 rerender();view.rerender(<ListingCommandFeedback state={result.current} chat/>);
 expect(view.container).not.toHaveTextContent(importIds.source);
 await act(async()=>{result.current.verify();result.current.retry()});
 expect(f.read).not.toHaveBeenCalled();expect(f.write).not.toHaveBeenCalled();
 expect(loadSupplyIntent()).toEqual(intent);
});
it.each(["cancel-upload-plan","create-operation"] as const)("does not treat a missing plan or missing upload permission as consent to reissue %s",async route=>{
 const command=route==="cancel-upload-plan"?{planId:importIds.saved,expectedRevision:3}:
  {preparationId:importIds.saved,expectedRevision:3,action:"upload",storeId,sourceIds:[importIds.source]};
 sessionStorage.clear();expect(saveSupplyIntent({...actor,route,key:importIds.batch,command})).toBe(true);
 const original=f.context.pendingSupplyIntent=loadSupplyIntent();
 f.context.permissions=[...recoveryPermissions];
 f.read.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(f.read).toHaveBeenCalledExactlyOnceWith(original,expect.any(AbortSignal));
 expect(result.current.canRetry).toBe(false);
 await act(async()=>{result.current.retry()});
 expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toEqual(original);
});
it.each(["approve","resolve-upload","shein-shelf-confirm","continue-upload-plan"] as const)("keeps the rejected %s hidden across hook remounts until fresh authorized checks",async route=>{
 const original=continuing(route);const denial=new SupplyAPIError("PERMISSION_DENIED",403);
 const direct=route==="approve"||route==="resolve-upload";
 f.read.mockRejectedValueOnce(denial);f.write.mockRejectedValueOnce(denial);
 const first=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{first.result.current.verify()});
 expect(first.result.current.visible).toBe(false);
 first.unmount();
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 const view=render(<ListingCommandFeedback state={result.current} chat/>);
 expect(view.container).not.toHaveTextContent(importIds.source);expect(loadSupplyIntent()).toEqual(original);
 if(direct){
  expect(result.current.recoveryAllowed).toBe(false);
  await act(async()=>{result.current.verify()});expect(f.write).toHaveBeenCalledTimes(1);
  const fresh={user:{id:actor.userId},effectiveOrganizationId:actor.organizationId,organizations:[{id:actor.organizationId,permissions:f.context.permissions}]};
  f.context.retry.mockResolvedValueOnce({...fresh,effectiveMemberId:"another"}).mockResolvedValueOnce(fresh);
  await act(async()=>{await result.current.recheckAccess()});expect(result.current.visible).toBe(false);
  await act(async()=>{await result.current.recheckAccess()});expect(result.current.visible).toBe(true);
  expect(f.write).toHaveBeenCalledTimes(1);expect(f.read).not.toHaveBeenCalled();
  f.write.mockResolvedValueOnce({replayed:true});
  await act(async()=>{result.current.verify()});expect(f.write).toHaveBeenLastCalledWith(original,expect.any(AbortSignal));
 }else{
  expect(result.current.recoveryAllowed).toBe(true);
  f.read.mockResolvedValueOnce({replayed:true});
  await act(async()=>{result.current.verify()});expect(f.write).not.toHaveBeenCalled();
 }
 expect(loadSupplyIntent()).toBeNull();
});
it.each(["PERMISSION_DENIED","REVISION_CONFLICT"] as const)("retains the original plan when preview reports %s",async code=>{
 const original=continuing("continue-upload-plan");
 f.preview.mockRejectedValueOnce(new SupplyAPIError(code,code==="PERMISSION_DENIED"?403:409));
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(result.current.error).toBe(code==="PERMISSION_DENIED"?code:"PLAN_CHANGED");
 expect(result.current.visible).toBe(code!=="PERMISSION_DENIED");
 expect(result.current.canRetry).toBe(false);expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toEqual(original);
});
it("releases a SHEIN request only after its original confirmation is definitively refused before execution",async()=>{
 const original=continuing("shein-shelf-confirm");
 f.write.mockRejectedValueOnce(new SupplyAPIError("NOT_READY",409));
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(loadSupplyIntent()).toEqual(original);
 await act(async()=>{result.current.retry()});
 expect(f.write).toHaveBeenCalledExactlyOnceWith(original,expect.any(AbortSignal));
 expect(result.current.error).toBe("NOT_READY");
 expect(loadSupplyIntent()).toBeNull();expect(f.saved).not.toHaveBeenCalled();
});
it("does not reissue a collection transfer without access to the original receipt",async()=>{
 sessionStorage.clear();
 expect(saveSupplyIntent({...actor,route:"transfer",key:importIds.saved,command:{batchId:importIds.batch,expectedRevision:1}})).toBe(true);
 const pending=f.context.pendingSupplyIntent=loadSupplyIntent();
 f.context.permissions=["workbench.collection.read","workbench.supply.manage"];
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify();result.current.retry()});
 expect(f.read).not.toHaveBeenCalled();expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toEqual(pending);
});
it.each(["hash","revision","missing-plan","no-submit","no-action","cancelled","unrelated-404","wrong-status"])("requires the original live plan and exact readback before a retry on %s",async change=>{
 const original=continuing("continue-upload-plan");
 if(change==="hash")f.preview.mockResolvedValue({...recoveryPlan,hash:"a".repeat(64)});
 if(change==="revision")f.preview.mockResolvedValue({...recoveryPlan,plan:{...recoveryPlan.plan,revision:4}});
 if(change==="cancelled")f.preview.mockResolvedValue({...recoveryPlan,plan:{...recoveryPlan.plan,cancelled:true}});
 if(change==="missing-plan")f.preview.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
 if(change==="no-submit")f.context.permissions=[...recoveryPermissions];
 if(change==="no-action")f.preview.mockResolvedValue({...recoveryPlan,actionable:0,counts:{unknown:1}});
 if(change==="unrelated-404")f.read.mockRejectedValue(new SupplyAPIError("DEPENDENCY_UNAVAILABLE",404));
 if(change==="wrong-status")f.read.mockRejectedValue(new SupplyAPIError("NOT_FOUND",503));
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 await act(async()=>{result.current.retry()});
 expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toEqual(original);
});
it("allows the authorized non-upload step while discarding a plan preview replaced during lookup",async()=>{
 const original=continuing("continue-upload-plan");f.context.permissions=[...recoveryPermissions];
 const hold=Promise.withResolvers<typeof recoveryPlan>();f.preview.mockReturnValueOnce(hold.promise);
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(f.preview).toHaveBeenCalledWith(expect.objectContaining(actor),importIds.saved,
   {expectedRevision:3,sourceIds:[importIds.source]},expect.any(AbortSignal));
 const next={...original,key:storeId};expect(saveSupplyIntent(null,original)).toBe(true);expect(saveSupplyIntent(next)).toBe(true);
 f.context.pendingSupplyIntent=loadSupplyIntent();rerender();
 await act(async()=>{hold.resolve(recoveryPlan)});
 expect(result.current.canRetry).toBe(false);expect(loadSupplyIntent()).toEqual(next);
 f.preview.mockResolvedValue({...recoveryPlan,counts:{adapt:1}});
 await act(async()=>{result.current.verify()});
 f.write.mockResolvedValue({replayed:true});
 await act(async()=>{result.current.retry()});
 expect(f.write).toHaveBeenCalledExactlyOnceWith(next,expect.any(AbortSignal));
});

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
it("keeps a Shopify target and its details withheld when a hidden projection and a missing command share the same response",async()=>{
 const command={sourceId:importIds.source,storeId,expectedRevision:0,effectiveVersion:"7",shopify:{currency:"USD",prices:["12.50"]}};
 const prior={...actor,route:"save-target" as const,key:importIds.saved,command};
 sessionStorage.setItem("listingkit.supply.intent",JSON.stringify(prior));f.context.pendingSupplyIntent=loadSupplyIntent();
 f.read.mockRejectedValue(new SupplyAPIError("NOT_FOUND",404));
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(result.current.canRetry).toBe(false);expect(result.current.visible).toBe(false);
 await act(async()=>{result.current.retry()});
 expect(f.write).not.toHaveBeenCalled();expect(loadSupplyIntent()).toEqual(prior);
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
 f.context.effectiveMemberId="original-member";
 sessionStorage.clear();
 const pending:SupplyIntent={...actor,key:importIds.saved,route:"review-decision",reviewMemberId:"original-member",command:{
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
it("shows the original edited title before an explicit repeat, only after checking the proposal",async()=>{
 const {pending}=startReview();
 const title="旧页提交的完整标题";
 const command={...pending.command as object,input:{action:"edit",expected_revision:"1",title}};
 expect(saveSupplyIntent(null,pending)).toBe(true);expect(saveSupplyIntent({...pending,command})).toBe(true);f.context.pendingSupplyIntent=loadSupplyIntent();
 const {result,rerender}=renderHook(()=>useListingCommand(actor,f.saved));
 const view=render(<ListingCommandFeedback state={result.current} chat/>);
 expect(view.container).not.toHaveTextContent(title);
 await act(async()=>{result.current.verify()});
 view.rerender(<ListingCommandFeedback state={result.current} chat/>);
 expect(screen.getByRole("button",{name:"按原请求保存编辑"})).toBeEnabled();
 expect(view.container).toHaveTextContent(title);
 expect(f.write).not.toHaveBeenCalled();
 f.context.permissions=["workbench.supply.read"];rerender();
 view.rerender(<ListingCommandFeedback state={result.current} chat/>);
 expect(view.container).not.toHaveTextContent(title);
});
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
 continuing(route);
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

it("scopes a new unresolved review to its originating member across remounts",async()=>{
 const {pending}=startReview();
 sessionStorage.clear();f.context.pendingSupplyIntent=null;
 f.write.mockRejectedValueOnce(new SupplyAPIError("OUTCOME_UNKNOWN",503));
 const first=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{await first.result.current.execute("review-decision",pending.command,pending.key)});
 first.unmount();
 expect(loadSupplyIntent()).toEqual(pending);
 f.context.pendingSupplyIntent=loadSupplyIntent();
 f.context.effectiveMemberId="replacement-member";
 const second=renderHook(()=>useListingCommand(actor,f.saved));
 expect(second.result.current.visible).toBe(false);
 expect(second.result.current.foreign).toBe(true);
 await act(async()=>{second.result.current.verify();second.result.current.retry()});
 expect(f.read).not.toHaveBeenCalled();
 expect(f.write).toHaveBeenCalledTimes(1);
 expect(loadSupplyIntent()).toEqual(pending);
});
it("cannot repeat a stored review missing its original member after receipt absence",async()=>{
 const {pending}=startReview();
 sessionStorage.clear();
 expect(saveSupplyIntent({...pending,reviewMemberId:undefined})).toBe(true);
 f.context.pendingSupplyIntent=loadSupplyIntent();
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{result.current.verify()});
 expect(result.current.canRetry).toBe(false);
 expect(result.current.edit).toBeUndefined();
 await act(async()=>{result.current.retry()});
 expect(f.write).not.toHaveBeenCalled();
 expect(loadSupplyIntent()).not.toBeNull();
});

it("does not start an unbound product review when the member is missing",async()=>{
 const {pending}=startReview();
 sessionStorage.clear();f.context.pendingSupplyIntent=null;
 f.context.effectiveMemberId=undefined;
 const {result}=renderHook(()=>useListingCommand(actor,f.saved));
 await act(async()=>{await result.current.execute("review-decision",pending.command,pending.key)});
 expect(f.write).not.toHaveBeenCalled();
 expect(loadSupplyIntent()).toBeNull();
 expect(result.current.error).toEqual("IDENTITY_CONTEXT_CHANGED");
});

it.each(["cleared","other-command","other-member"])("limits the next bulk review to the successful original release (%s)",async variant=>{
 const {pending,proposal}=startReview();
 sessionStorage.clear();f.context.pendingSupplyIntent=null;
 const hold=Promise.withResolvers<typeof proposal>();
 f.write.mockReturnValueOnce(hold.promise).mockResolvedValueOnce(proposal);
 const panel=renderHook(()=>useListingCommand(actor,f.saved));
 const execute=panel.result.current.execute;
 let first:ReturnType<typeof execute>;
 act(()=>{first=execute("review-decision",pending.command,pending.key)});
 panel.rerender();
 expect(panel.result.current.pending).toEqual(pending);
 if(variant==="other-member"){
  f.context.effectiveMemberId="different";
  panel.rerender();
 }
 await act(async()=>{
  hold.resolve(proposal);
  const response=await first;
  if(variant==="other-command"){
   const competing={...pending,key:importIds.batch};
   expect(saveSupplyIntent(competing)).toBe(true);
  }
  // The bulk panel continues inside the same promise, before React commits
  // the provider's pending=null render.
  if(response)await execute("review-decision",{...pending.command as object,proposalId:importIds.batch},importIds.source);
 });
 expect(f.write).toHaveBeenCalledTimes(variant==="cleared"?2:1);
 expect(loadSupplyIntent()?.key).toBe(variant==="cleared"?undefined:variant==="other-command"?importIds.batch:pending.key);
});
