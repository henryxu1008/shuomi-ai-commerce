import { describe, expect, test } from "vitest";
import {parseSupplyResponse,supplyMutates,supplyRequestSchema,supplyPath,supplyUsesKey,walmartCopyDraftSchema} from "./supply-chain";
import {walmartReviewInput,walmartReviewFields} from "./walmart-copy-review";

const item="00112233-4455-4677-8899-aabbccddeeff";
const store="11112233-4455-4677-8899-aabbccddeeff";
const draft="22222233-4455-4677-8899-aabbccddeeff";
const newDraft="33332233-4455-4677-8899-aabbccddeeff";
const key="44442233-4455-4677-8899-aabbccddeeff";
const ruleId="55552233-4455-4677-8899-aabbccddeeff";
const another="66662233-4455-4677-8899-aabbccddeeff";
const time="2026-12-17T01:33:01.123Z";
const hash="a".repeat(64);
const rule={id:ruleId,version:"verified-fixture",observedAt:time,hash,productType:"Storage"};
const input={draftId:draft,expectedRevision:1,ruleRecordId:ruleId,sourceSKU:"local-one",
 identifier:{productIdType:"GTIN",productId:"00012345678905"},condition:"New",price:"23.02",shippingWeight:"1.4",
 mainImageId:"approved-one",values:{"visible.material":"Oak","orderable.offerQuantity":"3"},englishConfirmed:true};
const confirm={...input,digest:hash};
const path=["supply-preparations","collection-items",item,"walmart-us-drafts",store,"review"];

describe("an isolated Walmart local review contract",()=>{
 test("provides local review routes; no trial or upload path can enter them",()=>{
  expect(supplyPath("GET",path)).toBe("walmart-copy-review-options");
  expect(supplyPath("GET",[...path,"rules",ruleId])).toBe("walmart-copy-review-fields");
  expect(supplyPath("POST",[...path,"prepare"])).toBe("prepare-walmart-copy-review");
  expect(supplyPath("POST",[...path,"confirm"])).toBe("confirm-walmart-copy-review");
  for(const p of [[...path,"rules","latest"],[...path,"upload"],[...path,"publish"],["private-draft-trial",...path.slice(1)],["controlled-local-draft",...path.slice(1)]]){
   expect(supplyPath("GET",p)).toBe(null);expect(supplyPath("POST",p)).toBe(null);
  }
  expect(supplyUsesKey("prepare-walmart-copy-review")).toBe(false);
  expect(supplyMutates("prepare-walmart-copy-review")).toBe(true); // same-origin handshake
  expect(supplyUsesKey("confirm-walmart-copy-review")).toBe(true);
 });
 test("keeps sensitive identities and version binding in the browser-to-API handshake",()=>{
  const prepared={itemId:item,storeId:store,draftId:draft,revision:1,rule,digest:hash};
  const bound=JSON.stringify([item,store,input]);
  expect(parseSupplyResponse("prepare-walmart-copy-review",prepared,bound)).toEqual(prepared);
  for(const patch of [{itemId:another},{storeId:another},{draftId:another},{revision:2},{rule:{...rule,id:another}}]){
   expect(parseSupplyResponse("prepare-walmart-copy-review",{...prepared,...patch},bound)).toBe(null);
  }
  expect(parseSupplyResponse("walmart-copy-review-fields",{itemId:item,storeId:store,draftId:draft,rule,fields:[]},
     JSON.stringify([item,store,another]))).toBe(null);
 });
 test("accepts a confirmation only for the exact command and reviewed form contents",()=>{
  const view={itemId:item,storeId:store,market:"walmart-us",language:"en-US",targetProof:hash,commandKey:key,
   draft:{id:newDraft,receiptId:another,revision:2,sourceVersion:"2",sourceLanguage:"en-US",state:"pending_completion",outdated:false,
    content:{title:"Oak case",description:"Solid oak."},savedAt:time,localReview:{state:"confirmed",input,rule,reviewedAt:time}}};
  const expected=JSON.stringify([item,store,confirm,key]);
  expect(parseSupplyResponse("confirm-walmart-copy-review",view,expected)).toEqual(view);
  for(const result of [{...view,commandKey:another},{...view,storeId:another},
    {...view,draft:{...view.draft,localReview:{...view.draft.localReview,input:{...input,price:"30"}}}},
    {...view,draft:{...view.draft,localReview:undefined}},{...view,draft:{...view.draft,revision:3}}]){
   expect(parseSupplyResponse("confirm-walmart-copy-review",result,expected)).toBe(null);
  }
  expect(walmartCopyDraftSchema.safeParse({...view,draft:{...view.draft,outdated:true}}).success).toBe(false);
 });
 test("rejects hidden authority and freeform image URL fields",()=>{
  expect(walmartReviewInput.safeParse(input).success).toBe(true);
  for(const patch of [{organizationId:"other"},{shopifySku:"foreign"},{publish:true},{price:"1e9"},{englishConfirmed:false}]){
    expect(walmartReviewInput.safeParse({...input,...patch}).success).toBe(false);
  }
  expect(walmartReviewFields.safeParse({itemId:item,storeId:store,draftId:draft,rule,fields:[
    {name:"fabric",section:"visible",label:"Fabric",kind:"string"},{name:"fabric",section:"visible",label:"Fabric",kind:"string"}]}).success).toBe(false);
 });
});


describe("explicit rules for the same Walmart copy draft",()=>{
 const inb={draftId:draft,expectedRevision:1,productType:"Storage",version:rule.version};
 const state={itemId:item,storeId:store,draftId:draft,revision:1,productType:"Storage",commandKey:key,state:"stored",rule};
 test("only the explicitly keyed POST may retain a rule; catalog and command reads do not mutate",()=>{
  expect(supplyPath("GET",[...path,"rule-catalog"])).toBe("walmart-rule-catalog");
  expect(supplyPath("GET",[...path,"rule-evidence","commands",key])).toBe("walmart-rule-command");
  expect(supplyPath("POST",[...path,"rule-evidence"])).toBe("capture-walmart-rule");
  expect(supplyUsesKey("capture-walmart-rule")).toBe(true);
  expect(supplyMutates("walmart-rule-catalog")).toBe(false);
  expect(supplyMutates("walmart-rule-command")).toBe(false);
  for(const [method,p] of [["POST",[...path,"rule-evidence","commands",key]],["GET",[...path,"rule-evidence"]],["POST",[...path,"publish"]]] as const){
   expect(supplyPath(method,[...p])).toBe(null);
  }
  for(const patch of [{merchantId:another},{schema:{}},{grantVersion:1},{baseUrl:"https://untrusted.invalid"},{storeId:another}]){
   expect(supplyRequestSchema("capture-walmart-rule")?.safeParse({...inb,...patch}).success).toBe(false);
  }
 });
 test("scope, original request, evidence reference and explicit outcome agree",()=>{
  const post=JSON.stringify([item,store,inb,key]), get=JSON.stringify([item,store,key]);
  expect(parseSupplyResponse("capture-walmart-rule",state,post)).toEqual(state);
  expect(parseSupplyResponse("walmart-rule-command",state,get)).toEqual(state);
  for(const extra of [{draftId:another},{revision:2},{itemId:another},{storeId:another},{commandKey:another},
                      {schema:{}},{rule:{...rule,version:"newVersion"}},{rule:{...rule,productType:"Apparel"}},{state:"pending"}]){
   expect(parseSupplyResponse("capture-walmart-rule",{...state,...extra},post)).toBe(null);
  }
  const notSaved={...state,state:"not_saved",rule:undefined};
  expect(parseSupplyResponse("walmart-rule-command",notSaved,get)).toEqual(notSaved);
  expect(parseSupplyResponse("walmart-rule-command",{...notSaved,commandKey:another},get)).toBe(null);
  const options={itemId:item,storeId:store,draftId:draft,revision:1,state:"rules_unavailable",rules:[],images:[],ruleCaptureAvailable:true,pendingRule:{...state,state:"pending",rule:undefined}};
  expect(parseSupplyResponse("walmart-copy-review-options",options,JSON.stringify([item,store]))).toEqual(options);
  expect(parseSupplyResponse("walmart-copy-review-options",{...options,pendingRule:{...options.pendingRule,draftId:another}},JSON.stringify([item,store]))).toBe(null);
 });
});
