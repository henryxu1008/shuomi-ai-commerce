import {beforeEach,describe,expect,it,vi} from "vitest";
import {buildWorkbenchBrowserResponse,buildWorkbenchUpstreamRequest} from "./workbench-proxy";
import {aiMessageBody} from "@/lib/contracts/ai-workbench";
import {messageListingBind} from "@/lib/contracts/chat-message-listing";
const id="550e8400-e29b-41d4-a716-446655440000",root="550e8400-e29b-41d4-a716-446655440001";
const headers={cookie:"shuomi_effective_organization=org-b","X-Expected-Organization-ID":"org-b","X-Expected-User-ID":"user-a"};
const path=["chat","conversations",id,"listing","goals",root,"selection"];
function call(method:string,parts=path,input?:unknown,key:string|null=id){
 const mutation=method!=="GET";
 return buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+parts.join("/"),{method,headers:{...headers,
   ...(mutation?{Origin:"http://localhost","Content-Type":"application/json",...(key?{"Idempotency-Key":key}:{})}:{})},
   ...(input!==undefined?{body:JSON.stringify(input)}:{})}),parts,"token","user-a");
}
describe("original listing goal BFF",()=>{
 beforeEach(()=>vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost"));
 it("passes exact scoped selection reads and explicit identity-only writes",async()=>{
  const target={itemId:id,storeId:root},get=await call("GET"),post=await call("POST",path,target);
  if(get instanceof Response||post instanceof Response)throw Error("route not forwarded");
  expect(get.url).toContain(path.join("/"));expect(get.init.body).toBeUndefined();
  expect(JSON.parse(String(post.init.body))).toEqual(target);expect(new Headers(post.init.headers).get("Idempotency-Key")).toBe(id);
  const selected={...target,selected:true,itemVersion:9,childMessageIds:[id],mainImageApproved:false,mainImageState:"missing"};
  expect((await buildWorkbenchBrowserResponse(Response.json(selected),get.responseContract)).status).toBe(200);
  for(const invalid of [{...selected,itemVersion:"9"},{...selected,mainImageApproved:true},{selected:false,itemId:id}])
    expect((await buildWorkbenchBrowserResponse(Response.json(invalid),get.responseContract)).status).not.toBe(200);
  for(const bad of [call("POST",path,{...target,goalItemVersion:9}),call("POST",path,target,null),call("GET",[...path,"extra"]),call("GET",path.map(v=>v===root?"wrong":v))])
    expect(await bad).toBeInstanceOf(Response);
 });
 it("only allows child lineage on a completeMissing single field request, not a generic plan",()=>{
  const valid={content:"补描述",listingGoalMessageId:root,completeMissing:true,taskSelection:{subject:{kind:"own_product",id,catalogVersion:"2",publicationId:"pub"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}}};
  expect(aiMessageBody.safeParse(valid).success).toBe(true);
  expect(aiMessageBody.safeParse({...valid,completeMissing:undefined}).success).toBe(false);
  expect(aiMessageBody.safeParse({...valid,listingGoalMessageId:"wrong"}).success).toBe(false);
  expect(aiMessageBody.safeParse({...valid,taskSelection:{...valid.taskSelection,parameters:{targetLanguage:"en-US",description:true,title:true}}}).success).toBe(false);
  expect(messageListingBind.safeParse({itemId:id,storeId:root,goalItemVersion:2}).success).toBe(true);
  expect(messageListingBind.safeParse({itemId:id,storeId:root,goalItemVersion:2,sourceId:id}).success).toBe(false);
 });
});
