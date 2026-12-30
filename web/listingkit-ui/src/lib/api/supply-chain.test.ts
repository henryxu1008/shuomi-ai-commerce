import { afterEach,expect,it,vi } from "vitest";
import { supplyCommand,supplyInventory,readSupplyCommand,listSupplyOperationItems,type SupplyIntent } from "./supply-chain";
import { titleProposalFixture } from "@/test/product-title-review-fixture";
import {sheinImportFixture,unresolvedLocalTargetFixture} from "@/test/shein-import-fixture";
const id="11111111-1111-4111-8111-111111111111",other="22222222-2222-4222-8222-222222222222";
const intent:SupplyIntent={userId:"actor",organizationId:"org",key:id,route:"create-operation",command:{preparationId:id,expectedRevision:1,storeId:id,action:"adapt"}};
const operation={id,input:intent.command,count:205,completed:0,status:"pending",execution:"pending",createdAt:"2026-10-08T00:00:00Z"};
const reply=(v:unknown)=>new Response(JSON.stringify(v),{headers:{"Content-Type":"application/json"}});
afterEach(()=>vi.unstubAllGlobals());
it("requires an explicit purpose before sending or looking up an unresolved local save",async()=>{
 const old=unresolvedLocalTargetFixture().intent;
 const fetcher=vi.fn().mockRejectedValue(new Error("unexpected transport"));vi.stubGlobal("fetch",fetcher);
 await expect(supplyCommand(old)).rejects.toMatchObject({code:"INVALID_REQUEST"});
 await expect(readSupplyCommand(old)).rejects.toMatchObject({code:"INVALID_REQUEST"});
 expect(fetcher).not.toHaveBeenCalled();
});
it("looks up the chosen local purpose with the unchanged original key and full command",async()=>{
 const f=unresolvedLocalTargetFixture(),chosen={...f.intent,draftKind:"local" as const};
 const fetcher=vi.fn().mockResolvedValue(reply(f.receipt));vi.stubGlobal("fetch",fetcher);
 await expect(readSupplyCommand(chosen)).resolves.toMatchObject({record:{input:f.intent.command}});
 expect(fetcher).toHaveBeenCalledTimes(1);
 expect(fetcher.mock.calls[0][0]).toBe(`/api/workbench/local-platform-drafts/target-commands/${f.intent.key}`);
 expect(fetcher.mock.calls[0][1]).toMatchObject({method:"GET",body:undefined});
 expect(fetcher.mock.calls[0][1].headers.has("Idempotency-Key")).toBe(false);
});
it.each(["purpose","content","revision"])("rejects a local save receipt with mismatched %s before clearing UNKNOWN",async mismatch=>{
 const f=unresolvedLocalTargetFixture(),chosen={...f.intent,draftKind:"local" as const};
 const receipt=structuredClone(f.receipt);
 if(mismatch==="purpose"){Reflect.deleteProperty(receipt.record,"localTrial");Reflect.deleteProperty(receipt.record.input,"localTrial");Object.assign(receipt.record,{merchant:sheinImportFixture().base.merchant})}
 if(mismatch==="content")receipt.record.input.draft.product.multi_language_name_list[0].name="different saved title";
 if(mismatch==="revision")receipt.record.revision++;
 const fetcher=vi.fn().mockImplementation(()=>Promise.resolve(reply(receipt)));vi.stubGlobal("fetch",fetcher);
 await expect(readSupplyCommand(chosen)).rejects.toMatchObject({code:"DEPENDENCY_UNAVAILABLE"});
 await expect(supplyCommand(chosen)).rejects.toMatchObject({code:"OUTCOME_UNKNOWN"});
});

it("confirms once with the prepared SHEIN key and recovers through a read-only original result",async()=>{
 const input={sourceId:id,storeId:other,receiptId:id,skc:"skc",token:other};
 const prepared:SupplyIntent={...intent,route:"shein-shelf-confirm",command:input};
 const fetcher=vi.fn().mockImplementation(()=>Promise.resolve(reply({key:id,attemptId:id,sourceId:id,storeId:other,receiptId:id,skc:"skc",status:"outcome_unknown",message:"待核实"})));vi.stubGlobal("fetch",fetcher);
 await expect(supplyCommand(prepared)).resolves.toMatchObject({status:"outcome_unknown"});
 await expect(readSupplyCommand(prepared)).resolves.toMatchObject({status:"outcome_unknown"});
 expect(fetcher.mock.calls[0][0]).toMatch(/shein-publication\/confirm$/);
 expect(fetcher.mock.calls[0][1].headers.get("Idempotency-Key")).toBe(id);
 expect(fetcher.mock.calls[1][0]).toMatch(/shein-publication\/result$/);
 expect(fetcher.mock.calls[1][1].headers.get("Idempotency-Key")).toBeNull();
 expect(JSON.parse(fetcher.mock.calls[1][1].body)).toEqual({...input,key:id});
});

it("checks structured receipt values before confirming or recovering the original save",async()=>{
 const structured={attributes:[],variants:[{sourceIndex:0,price:{currency:"CNY",amount:0},stock:0}]};
 const content={title:"候选",description:"",structured};
 const saveIntent:SupplyIntent={...intent,route:"save-completion-draft",command:{sourceId:id,expectedRevision:2,content}};
 const record={id,draftId:other,revision:3,source:{id,preparationId:other,collectionItemId:other,collectionRevision:1,source:{kind:"own",productKey:"product",publicationId:other,version:"1"}},content,status:"pending_completion",createdAt:"2026-10-15T00:00:00Z"};
 const fetcher=vi.fn().mockImplementation(()=>Promise.resolve(reply({record,replayed:false})));vi.stubGlobal("fetch",fetcher);
 await expect(supplyCommand(saveIntent)).resolves.toMatchObject({record:{content}});
 fetcher.mockImplementation(()=>Promise.resolve(reply({record:{...record,content:{...content,structured:{...structured,variants:[{...structured.variants[0],stock:null}]}}},replayed:false})));
 await expect(supplyCommand(saveIntent)).rejects.toMatchObject({code:"OUTCOME_UNKNOWN"});
 await expect(readSupplyCommand(saveIntent)).rejects.toMatchObject({code:"DEPENDENCY_UNAVAILABLE"});
});

it("reads approved inventory for the exact signed-64-bit catalog version",async()=>{
 const version="9223372036854775807";
 const fetch=vi.fn().mockResolvedValue(reply({scope:{tenant_id:"org",product_key:"product",target_platform:"shein",source_snapshot_version:version},assets:[{id:"approved",role:"main",url:"https://images.test/approved.png"}]}));vi.stubGlobal("fetch",fetch);
 const result=await supplyInventory(intent,{itemId:id,originalPublicationId:id,originalSnapshotVersion:version,effectiveCatalogVersion:version,targetPlatform:"shein"});
 expect(result.scope.source_snapshot_version).toBe(version);
 expect(JSON.parse(String(fetch.mock.calls[0][1].body))).toMatchObject({originalSnapshotVersion:version,effectiveCatalogVersion:version});
 expect(result.assets[0].id).toBe("approved");
});
it("retains an uncertain write when a structurally valid result belongs to another store",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(reply({operation:{...operation,input:{...operation.input as object,storeId:other}},replayed:false})));
 await expect(supplyCommand(intent)).rejects.toMatchObject({code:"OUTCOME_UNKNOWN"});
});
it("checks the original full selection when recovering an operation",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(reply({...operation,input:{...operation.input as object,sourceIds:[other]}})));
 await expect(readSupplyCommand(intent)).rejects.toMatchObject({code:"DEPENDENCY_UNAVAILABLE"});
});
it("accepts a retained original operation with its canonical sorted source set",async()=>{
 const selected={...intent,command:{...intent.command as object,sourceIds:[other,id]}};
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(reply({...operation,input:{...operation.input as object,sourceIds:[id,other]}})));
 await expect(readSupplyCommand(selected)).resolves.toMatchObject({id});
});
it("rejects an approval receipt for a different original command key",async()=>{
 const approval:SupplyIntent={...intent,route:"approve",command:{selection:{itemId:id,originalPublicationId:id,originalSnapshotVersion:"1",effectiveCatalogVersion:"1",targetPlatform:"shein"},images:[{id,role:"main"}],approved:[]}};
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(reply({action_id:other,asset_ids:["source-image"]})));
 await expect(supplyCommand(approval)).rejects.toMatchObject({code:"OUTCOME_UNKNOWN"});
});
const originalReview = (apply=false):SupplyIntent=>({
 ...intent, route:apply?"review-apply":"review-decision",
 command:{proposalId:id,sourceId:id,recordId:other,productKey:"product",baseVersion:"1",input:apply?{expected_revision:"1"}:{action:"accept",expected_revision:"1"}},
});
const currentProposal={...titleProposalFixture(),proposal_id:id,owner:"actor",input:{product_key:"product",base_version:"1"}};

it.each([false,true])("reads only the exact receipt and current proposal, even for an unsent review (apply=%s)",async apply=>{
 const review=originalReview(apply);
 const fetcher=vi.fn()
  .mockResolvedValueOnce(reply({proposal_id:id,found:false}))
  .mockResolvedValueOnce(reply({...currentProposal,state:apply?"accepted":"pending"}));
 vi.stubGlobal("fetch",fetcher);
 await expect(readSupplyCommand(review)).resolves.toMatchObject({found:false,proposal:{proposal_id:id,revision:"1"}});
 const path=`/api/product/text-proposals/${id}`;
 expect(fetcher.mock.calls.map(([url,opts])=>[url,opts.method??"GET"])).toEqual([
  [path+(apply?"/apply/receipt":"/decisions/receipt"),"POST"],[path,"GET"],
 ]);
 expect(fetcher.mock.calls[0][1].headers["Idempotency-Key"]).toBe(id);
 expect(JSON.parse(fetcher.mock.calls[0][1].body)).toEqual((review.command as {input:unknown}).input);
});

it("keeps the write separate and reads current facts when a later revision exists",async()=>{
 const review=originalReview();
 const approved={...currentProposal,state:"accepted",revision:"2"};
 const fetcher=vi.fn().mockResolvedValueOnce(reply(approved))
  .mockResolvedValueOnce(reply({proposal_id:id,found:true}))
  .mockResolvedValueOnce(reply({...currentProposal,revision:"3"}));
 vi.stubGlobal("fetch",fetcher);
 await expect(supplyCommand(review)).resolves.toMatchObject({proposal_id:id,state:"accepted"});
 await expect(readSupplyCommand(review)).resolves.toMatchObject({found:true,proposal:{state:"pending",revision:"3"}});
 const path=`/api/product/text-proposals/${id}`;
 expect(fetcher.mock.calls.map(([url])=>url)).toEqual([path+"/decisions",path+"/decisions/receipt",path]);
});

it.each(["foreign","wrong-product","wrong-version","unavailable","missing-detail","old-detail","wrong-receipt"])("does not offer to retry on a %s result",async reason=>{
 const fetcher=vi.fn().mockResolvedValueOnce(reply({proposal_id:reason==="wrong-receipt"?other:id,found:reason==="old-detail"}))
  .mockResolvedValueOnce(["unavailable","missing-detail"].includes(reason)?new Response("{}",{status:reason==="missing-detail"?404:503}):reply({
   ...currentProposal,owner:reason==="foreign"?"other":"actor",input:{product_key:reason==="wrong-product"?"different":"product",base_version:reason==="wrong-version"?"2":"1"},
  }));
 vi.stubGlobal("fetch",fetcher);
 await expect(readSupplyCommand(originalReview())).rejects.toMatchObject({code:expect.not.stringMatching(/^NOT_FOUND$/)});
 expect(fetcher.mock.calls[0][0]).toMatch(/decisions\/receipt$/);
 expect(fetcher.mock.calls.length).toBe(reason==="wrong-receipt"?1:2);
});

it("never dispatches image adoption or upload resolution from a receipt read",async()=>{
 const fetcher=vi.fn();vi.stubGlobal("fetch",fetcher);
 const approval:SupplyIntent={...intent,route:"approve",command:{selection:{itemId:id,originalPublicationId:id,originalSnapshotVersion:"1",effectiveCatalogVersion:"1",targetPlatform:"shein"},images:[{id,role:"main"}],approved:[]}};
 await expect(readSupplyCommand(approval)).rejects.toMatchObject({code:"INVALID_REQUEST"});
 await expect(readSupplyCommand({...intent,route:"resolve-upload",command:{recordId:id,attemptId:other,spu:"spu-a"}})).rejects.toMatchObject({code:"INVALID_REQUEST"});
 expect(fetcher).not.toHaveBeenCalled();
});
it("preserves an uncertain review result when the owner or baseline does not match",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(reply({...titleProposalFixture(),proposal_id:id,owner:"another",state:"accepted",revision:"2",input:{product_key:"product",base_version:"1"}})));
 const review={...intent,route:"review-decision",command:{proposalId:id,sourceId:id,recordId:id,productKey:"product",baseVersion:"1",input:{action:"accept",expected_revision:"1"}}} as SupplyIntent;
 await expect(supplyCommand(review)).rejects.toMatchObject({code:"OUTCOME_UNKNOWN"});
});

it("resolves the original upload with a readback request and preserves uncertain results",async()=>{
 const resolve:SupplyIntent={...intent,route:"resolve-upload",command:{recordId:id,attemptId:other,spu:"spu-a"}};
 const fetcher=vi.fn().mockImplementation(()=>Promise.resolve(reply({recordId:id,attemptId:other,status:"outcome_unknown",message:"待核实"})));vi.stubGlobal("fetch",fetcher);
 await expect(supplyCommand(resolve)).resolves.toMatchObject({status:"outcome_unknown"});
 expect(fetcher.mock.calls[0][0]).toMatch(/uploads\/resolve$/);expect(fetcher.mock.calls[0][1].headers["Idempotency-Key"]).toBeUndefined();expect(JSON.parse(fetcher.mock.calls[0][1].body)).toEqual(resolve.command);
});
it("rejects a readback response for a different original attempt",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(reply({recordId:id,attemptId:id,status:"outcome_unknown"})));
 await expect(supplyCommand({...intent,route:"resolve-upload",command:{recordId:id,attemptId:other,spu:"spu-a"}})).rejects.toMatchObject({code:"OUTCOME_UNKNOWN"});
});

it("reads original UNKNOWN history with confirmed provider facts and rejects success claims without an original attempt",async()=>{
 const item={sourceId:id,recordId:id,recordRevision:1,status:"unknown",resultReference:other,confirmedProduct:{spu_name:"spu-a",skc_list:[{skc_name:"skc-a",sku_list:[{sku_code:"sku-a",supplier_sku:"original-sku"}]}]}};
 const fetcher=vi.fn().mockImplementation(()=>Promise.resolve(reply({items:[item],total:1})));vi.stubGlobal("fetch",fetcher);
 await expect(listSupplyOperationItems({userId:"actor",organizationId:"org"},id,{limit:100})).resolves.toMatchObject({items:[item]});
 fetcher.mockImplementation(()=>Promise.resolve(reply({items:[{...item,resultReference:"not-an-attempt"}],total:1})));
 await expect(listSupplyOperationItems({userId:"actor",organizationId:"org"},id,{limit:100})).rejects.toMatchObject({code:"DEPENDENCY_UNAVAILABLE"});
});

it("recovers a plan continuation by its original read key without another start or platform command",async()=>{
 const pending:SupplyIntent={...intent,route:"continue-upload-plan",command:{planId:other,expectedRevision:2,previewHash:"a".repeat(64)}};
 const fetcher=vi.fn().mockImplementation(async()=>reply({planId:other,operationIds:[id],replayed:false}));vi.stubGlobal("fetch",fetcher);
 await supplyCommand(pending);await readSupplyCommand(pending);
 expect(fetcher.mock.calls[0][0]).toMatch(new RegExp(`upload-plans/${other}/continue$`));
 expect(JSON.parse(fetcher.mock.calls[0][1].body)).toEqual({expectedRevision:2,previewHash:"a".repeat(64)});
 expect(fetcher.mock.calls[0][1].headers.get("Idempotency-Key")).toBe(id);
 expect(fetcher.mock.calls[1][0]).toMatch(new RegExp(`upload-plans/${other}/commands/${id}$`));expect(fetcher.mock.calls[1][1].method).toBe("GET");
 fetcher.mockResolvedValue(reply({planId:id,operationIds:[id],replayed:true}));await expect(readSupplyCommand(pending)).rejects.toMatchObject({code:"DEPENDENCY_UNAVAILABLE"});
});

it.each(["NOT_FOUND","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_SELECTION_REQUIRED"])("preserves explicit review access loss %s without treating it as a version conflict", async code=>{
 const absent=code==="NOT_FOUND";
 vi.stubGlobal("fetch",vi.fn().mockImplementation(()=>Promise.resolve(new Response(JSON.stringify(absent?{error:"not_found"}:{code,message:"changed",requestId:"",fieldErrors:[],outcome:"not_sent"}),{status:absent?404:409,headers:{"Content-Type":"application/json"}}))));
 await expect(supplyCommand(originalReview())).rejects.toMatchObject({code});
});
