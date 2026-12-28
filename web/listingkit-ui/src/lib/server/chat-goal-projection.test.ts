import {beforeEach,expect,it,vi} from "vitest";
import {plainReplyEventStream} from "@/lib/contracts/plain-reply-stream";
import {buildWorkbenchBrowserResponse,buildWorkbenchUpstreamRequest} from "./workbench-proxy";

const id="98000000-1111-4111-8111-000000000001",key="98000000-1111-4111-8111-000000000002";
const input={content:"用现有资料判断美国 Shopify 收纳用品还有哪些方向值得核实，并准备上架。",plainReply:"chat-plain-reply-v2"};
beforeEach(()=>vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost"));
it("keeps a natural-language goal on the ordinary message boundary without allowing browser-owned fields or dispatch tools",async()=>{
 const path=["chat","conversations",id,"messages"],send=(body:object)=>buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+path.join("/"),{
  method:"POST",headers:{cookie:"shuomi_effective_organization=org-a",Origin:"http://localhost","X-Expected-Organization-ID":"org-a","X-Expected-User-ID":"actor-a","Idempotency-Key":key,"Content-Type":"application/json",Accept:plainReplyEventStream},body:JSON.stringify(body)
 }),path,"service-token","actor-a");
 const approved={...input,commerceGoalApproval:"a".repeat(64)};const priced=await send(approved);expect(priced).not.toBeInstanceOf(Response);
 if(!(priced instanceof Response)){expect(JSON.parse(String(priced.init.body))).toEqual(approved);expect(new Headers(priced.init.headers).get("Accept")).not.toBe(plainReplyEventStream);}
 for(const patch of [{billingMode:"usage_only"},{model:"b"},{maxMicropoints:"1"},{commerceGoalApproval:"A".repeat(64)},{plainReply:"chat-plain-reply-v1"}])expect(await send({...approved,...patch})).toBeInstanceOf(Response);
 const configured={...input,commerceGoalRouteRevision:"b".repeat(64)};
 const current=await send(configured);expect(current).not.toBeInstanceOf(Response);
 if(!(current instanceof Response)){expect(JSON.parse(String(current.init.body))).toEqual(configured);expect(new Headers(current.init.headers).get("Accept")).not.toBe(plainReplyEventStream);}
 for(const extra of [{commerceGoalApproval:"a".repeat(64)},{commerceGoalRouteRevision:null},{commerceGoalRouteRevision:"A".repeat(64)},{plainReply:"chat-plain-reply-v1"},{maxMicropoints:"1"},{projectId:id}])expect(await send({...configured,...extra})).toBeInstanceOf(Response);
 const request=await send(input);expect(request).not.toBeInstanceOf(Response);
 if(!(request instanceof Response)){expect(JSON.parse(String(request.init.body))).toEqual(input);expect(new Headers(request.init.headers).get("Idempotency-Key")).toBe(key);}
 for(const extra of [{projectId:id},{itemId:id},{actorId:id},{organizationId:id},{memberId:id},{tool:"list_sources"},{evidence:[id]}])expect(await send({...input,...extra})).toBeInstanceOf(Response);
});

const stamp="2026-12-01T09:00:00Z",owner={OrganizationID:"org-a",ActorID:"actor-a"};
const conversation={ID:id,Scope:owner,Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:3,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"general"}};
const ref={ID:key,ConversationID:id,Sequence:2,Author:"ASSISTANT",CreatedAt:stamp,kind:"COMMERCE_GOAL_REF",Content:"此回复引用了经营资料。"};
const verified={...ref,commerceGoal:{text:"值得核实的方向；原始样本、反证与缺口。"}};
async function read(messages:object[],patch:object={}){
 const path=["chat","conversations",id];
 const req=await buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+path.join("/")+"?limit=50",{
  headers:{cookie:"shuomi_effective_organization=org-a","X-Expected-Organization-ID":"org-a","X-Expected-User-ID":"actor-a"}
 }),path,"service-token","actor-a");if(req instanceof Response)throw Error("unavailable route");
 return buildWorkbenchBrowserResponse(Response.json({conversation,messages,before:"",proposals:[],...patch}),req.responseContract,req.expectedStoreId);
}
it("allows only the server-rechecked source text or the same neutral receipt",async()=>{
 for(const msg of [verified,ref]){
  const r=await read([msg]);expect(r.status).toBe(200);expect((await r.json()).messages).toEqual([msg]);
 }
});
it.each([{Author:"USER"},{kind:"TEXT"},{Content:"旧权限读到的正文"},{turnKey:id},{listingSuggested:true},{ordinaryReply:true},{textSkillVersion:1},
 {commerceGoal:{text:""}},{commerceGoal:{text:"密".repeat(8193)}},{commerceGoal:{text:"可见",other:"不应透出"}},
 {rawToolTrace:[]},{ConversationID:key}])("rejects malformed, misbound or actionable goal refs %j",async patch=>{
 const r=await read([{...verified,...patch}]);expect(r.status).toBe(502);expect(await r.text()).not.toContain(verified.commerceGoal.text);
});
it.each([{scopeUnavailable:true},{conversation:{...conversation,ID:key}},{conversation:{...conversation,Scope:{...owner,ActorID:"other"}}},
 {conversation:{...conversation,Scope:{...owner,OrganizationID:"other"}}}])("never delivers protected evidence for a different root or unavailable scope",async patch=>{
 const r=await read([verified],patch);expect(r.status).toBe(502);expect(await r.text()).not.toContain(verified.commerceGoal.text);
});

const offer={revision:"e".repeat(64),model:"Model One",billingMode:"platform_points",maxMicropoints:"2000000",maxModelCalls:5};
const usage={billingMode:"platform_points",maxMicropoints:"2000000",settledMicropoints:"10000",modelCalls:3,state:"settled"};
const user={...ref,Author:"USER",kind:"TEXT",Content:"原经营问题",commerceGoalUsage:usage};
it("retains the validated server quote and original task amounts (the ordinary route is independent)",async()=>{
 for(const ordinary of [false,true]){
  const response=await read([user],{plainReplyAvailable:ordinary,commerceGoalOffer:offer});expect(response.status).toBe(200);
  const body=await response.json();expect(body.commerceGoalOffer).toEqual(offer);expect(body.messages[0].commerceGoalUsage).toEqual(usage);
 }
 const response=await read([],{plainReplyAvailable:true,commerceGoalUnavailable:true});expect((await response.json()).commerceGoalUnavailable).toBe(true);
});
it("preserves explicit current-text-only scope for an owned goal when ordinary replies are unavailable",async()=>{
 const owned={...offer,billingMode:"usage_only",maxMicropoints:"0",textOnly:true,routeRevision:"b".repeat(64)};
 const response=await read([],{plainReplyAvailable:false,commerceGoalOffer:owned});expect(response.status).toBe(200);
 expect((await response.json()).commerceGoalOffer).toEqual(owned);
 const paid={...offer,textOnly:true,routeRevision:owned.routeRevision,maxModelCalls:4};
 const current=await read([],{plainReplyAvailable:false,commerceGoalOffer:paid});
 expect(current.status).toBe(200);
 expect((await current.json()).commerceGoalOffer).toEqual(paid);
 for(const change of [{maxMicropoints:"0"},{routeRevision:undefined},{maxModelCalls:5}]){
  expect((await read([],{plainReplyAvailable:false,commerceGoalOffer:{...paid,...change}})).status).toBe(502);
 }
 expect((await read([],{plainReplyAvailable:true,commerceGoalOffer:owned})).status).toBe(502);
 expect((await read([],{plainReplyAvailable:false,commerceGoalOffer:{...owned,routeRevision:owned.revision}})).status).toBe(502);
 expect((await read([],{plainReplyAvailable:false,commerceGoalOffer:{...owned,textOnly:undefined}})).status).toBe(502);
});
it.each([{revision:"y".repeat(64)},{maxModelCalls:9},{maxMicropoints:"9223372036854775808"},{billingMode:"usage_only"},{providerKey:"private"},{textOnly:true}])("rejects invalid / mixed goal offer %j",async patch=>{expect((await read([],{commerceGoalOffer:{...offer,...patch}})).status).toBe(502)});
it.each([{heldMicropoints:"1"},{heldMicropoints:"0"},{state:"not_sent",modelCalls:0},{settledMicropoints:"2000001"},{settledMicropoints:""},{billingMode:"usage_only"},{state:"assumed"},{modelCalls:9}])("rejects malformed original goal amount %j",async patch=>{expect((await read([{...user,commerceGoalUsage:{...usage,...patch}}])).status).toBe(502)});
it("rejects mixed, cross-scope, or misattributed goal budget",async()=>{
 for(const [messages,patch] of [[[],{commerceGoalOffer:offer,commerceGoalUnavailable:true}],[[],{commerceGoalOffer:offer,scopeUnavailable:true}],[[],{commerceGoalOffer:offer,conversation:{...conversation,Scope:{...owner,ActorID:"other"}}}],[[{...user,Author:"ASSISTANT"}],{}],[[{...user,ConversationID:key}],{}]] as const)
  expect((await read([...messages],patch)).status).toBe(502);
});

it("only projects an eligible research continuation on the original USER turn",async()=>{
 const source="98000000-1111-4111-8111-000000000003";
 const original={...ref,ID:source,Sequence:1,Author:"USER",kind:"TEXT",Content:"原经营目标",listingResearchSuggested:true};
 const answer={...verified,commerceGoal:{...verified.commerceGoal,draftSourceMessageId:source}};
 const cap={listingGoalAvailable:true,messageListingAvailable:true};
 expect((await read([original,answer],cap)).status).toBe(200);
 expect((await read([answer],cap)).status).toBe(200); // original USER on an older page
 for(const bad of [
  [original,{...answer,commerceGoal:{...answer.commerceGoal,draftSourceMessageId:answer.ID}}],
  [{...original,listingManualAllowed:true},answer],
  [{...original,listingResearchSuggested:undefined},answer],
  [{...original,Sequence:3},answer],
  [{...original,Author:"ASSISTANT"},answer]
 ])expect((await read(bad,cap)).status).toBe(502);
 expect((await read([original,answer],{...cap,scopeUnavailable:true})).status).toBe(502);
 expect((await read([original,answer],{...cap,conversation:{...conversation,Archived:true}})).status).toBe(502);
 expect((await read([original,answer])).status).toBe(502);
});


it("preserves model-document refresh and input-count disclosure without inventing generation",async()=>{
 const cold=await read([],{plainReplyAvailable:false,commerceGoalUnavailable:true,commerceGoalNeedsModelRefresh:true});expect(cold.status).toBe(200);
 expect((await cold.json()).commerceGoalNeedsModelRefresh).toBe(true);
 expect((await read([],{commerceGoalNeedsModelRefresh:true})).status).toBe(502);
 const counted={billingMode:"usage_only",maxMicropoints:"0",settledMicropoints:"0",modelCalls:0,state:"not_sent",inputCountState:"sent"};
 const response=await read([{...user,commerceGoalUsage:counted}]);expect(response.status).toBe(200);
 expect((await response.json()).messages[0].commerceGoalUsage).toEqual(counted);
 const paid={...counted,billingMode:"platform_points",maxMicropoints:"1000000"};
 expect((await read([{...user,commerceGoalUsage:paid}])).status).toBe(200);
 expect((await read([{...user,commerceGoalUsage:{...usage,inputCountState:"sent"}}])).status).toBe(200);
 expect((await read([{...user,commerceGoalUsage:{...usage,inputCountState:"sent",modelCalls:4}}])).status).toBe(502);
 expect((await read([{...user,commerceGoalUsage:{...paid,settledMicropoints:"1"}}])).status).toBe(502);
});

it("projects only the exact saved native product and original USER for draft preparation",async()=>{
 const source="98000000-1111-4111-8111-000000000003",item="98000000-1111-4111-8111-000000000004";
 const original={...ref,ID:source,Sequence:1,Author:"USER",kind:"TEXT",Content:"保存自有商品",listingSavedOwn:{itemId:item,title:"已保存托盘"}};
 const ownPreparation={state:"saved",messageId:ref.ID,itemId:item,title:"已保存托盘"};
 const answer={...verified,commerceGoal:{text:"自有商品资料",ownPreparation,draftSourceMessageId:source}};
 const cap={listingGoalAvailable:true,messageListingAvailable:true};
 expect((await read([original,answer],cap)).status).toBe(200);
 expect((await read([answer],cap)).status).toBe(200);
 for(const bad of [
  [original,{...answer,commerceGoal:{...answer.commerceGoal,ownPreparation:{state:"native_pending",messageId:ref.ID}}}],
  [{...original,listingSavedOwn:{...original.listingSavedOwn,itemId:key}},answer],
  [{...original,listingResearchSuggested:true},answer],
  [{...original,listingManualAllowed:true},answer],
  [{...original,listingSavedOwn:undefined},answer],
  [original,{...answer,commerceGoal:{...answer.commerceGoal,ownPreparation:{...ownPreparation,messageId:source}}}],
  [{...original,Sequence:3},answer],
  [original,{...answer,commerceGoal:{...answer.commerceGoal,draftSourceMessageId:ref.ID}}],
 ])expect((await read(bad,cap)).status).toBe(502);
 expect((await read([original,answer],{...cap,scopeUnavailable:true})).status).toBe(502);
 expect((await read([original,answer],{...cap,conversation:{...conversation,Archived:true}})).status).toBe(502);
});
