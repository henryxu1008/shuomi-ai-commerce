import {beforeEach,expect,it,vi} from "vitest";
import {buildWorkbenchBrowserResponse,buildWorkbenchUpstreamRequest} from "./workbench-proxy";

const id="98000000-1111-4111-8111-000000000001",key="98000000-1111-4111-8111-000000000002";
const input={content:"用现有资料判断美国 Shopify 收纳用品还有哪些方向值得核实，并准备上架。",plainReply:"chat-plain-reply-v2"};
beforeEach(()=>vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost"));
it("keeps a natural-language goal on the ordinary message boundary without allowing browser-owned fields or dispatch tools",async()=>{
 const path=["chat","conversations",id,"messages"],send=(body:object)=>buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+path.join("/"),{
  method:"POST",headers:{cookie:"shuomi_effective_organization=org-a",Origin:"http://localhost","X-Expected-Organization-ID":"org-a","X-Expected-User-ID":"actor-a","Idempotency-Key":key,"Content-Type":"application/json"},body:JSON.stringify(body)
 }),path,"service-token","actor-a");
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
