import {beforeEach,describe,expect,it,vi} from "vitest";
import {buildWorkbenchBrowserResponse,buildWorkbenchUpstreamRequest} from "./workbench-proxy";
import {aiMessageBody} from "@/lib/contracts/ai-workbench";
import {messageListingBind} from "@/lib/contracts/chat-message-listing";
import managedOriginals from "../../../e2e/fixtures/listing-goal-managed-originals.json";
import managedChoose from "../../../e2e/fixtures/listing-goal-managed-choose.json";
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
 it("forwards only the four original-root image operations, not source/store/price overrides",async()=>{
  const image=[...path.slice(0,-1),"image"],hash="0".repeat(64);
  const prep={itemVersion:2,originalId:"front",optionId:hash};
  const confirm={itemVersion:2,runId:id,planRevision:1,planDigest:hash,quoteDigest:hash};
  const approve={itemVersion:2,runId:id,planRevision:1,resultDigest:hash,assetId:"asset",slotId:"slot",attempt:1,
    actionId:root,expectedHead:{action_id:"",payload_hash:""},selectionDigest:hash};
  const status=await call("GET",[...image,"status"]);
  if(status instanceof Response)throw Error("read not forwarded");
  expect(status.init.method).toBe("GET");expect(status.init.body).toBeUndefined();
  for(const [action,body,key] of [["prepare",prep,id],["confirm",confirm,id],["approve",approve,root]] as const){
    const sent=await call("POST",[...image,action],body,key);
    if(sent instanceof Response)throw Error("not forwarded: "+action);
    expect(JSON.parse(String(sent.init.body))).toEqual(body);expect(new Headers(sent.init.headers).get("Idempotency-Key")).toBe(key);
    for(const bad of [call("GET",[...image,action]),call("POST",[...image,action],body,null),call("POST",[...image,action],{...body,sourceId:id})])
      expect(await bad).toBeInstanceOf(Response);
  }
  for(const bad of [call("POST",[...image,"status"],{}),call("POST",[...image,"approve"],approve,id),
    call("POST",[...image,"approve"],{...approve,url:"https://images.invalid/fake"},root),call("POST",[...image,"confirm"],{...confirm,maxPoints:0}),
    call("GET",[...image,"status","extra"]),call("POST",[...image,"generate"],prep)])
    expect(await bad).toBeInstanceOf(Response);
  const quote={...confirm,maxPoints:1250000,unit:"ai-micropoint-v1",images:1,providerLabel:"编辑模型"};
  const {itemVersion,...snapshot}=quote;const valid={itemVersion,state:"quote",quote:snapshot};
  expect((await buildWorkbenchBrowserResponse(Response.json(valid),status.responseContract)).status).toBe(200);
  for(const invalid of [{...valid,quote:{...snapshot,images:4}},{...valid,quote:{...snapshot,unit:"unknown"}},{state:"review",itemVersion},{state:"approved",itemVersion,sourceId:id}]){
    expect((await buildWorkbenchBrowserResponse(Response.json(invalid),status.responseContract)).status).not.toBe(200);
  }
 });
 it("allows original adoption without a model and refuses extra fields or an unmatched operation",async()=>{
  const image=[...path.slice(0,-1),"image"],data=managedOriginals;
  const {selectionDigest:hash,...source}=data.originals[0]!;
  const get=await call("GET",[...image,"originals"]);
  if(get instanceof Response)throw Error("originals GET not forwarded");
  expect(get.init.body).toBeUndefined();
  const forward=(v:unknown)=>buildWorkbenchBrowserResponse(Response.json(v),get.responseContract);
  expect(await (await forward(data)).json()).toEqual(data);
  for(const bad of [managedChoose,{...data,originals:[source]},{...data,originals:[{...source,selectionDigest:hash,storageKey:"private"}]}])
    expect((await forward(bad)).status).not.toBe(200);
  const adopt=[...image,"adopt-original"],body={itemVersion:data.itemVersion,originalId:source.id,expectedSelectionDigest:hash},post=await call("POST",adopt,body);
  if(post instanceof Response)throw Error("adopt-original POST not forwarded");
  expect(JSON.parse(String(post.init.body))).toEqual(body);expect(new Headers(post.init.headers).get("Idempotency-Key")).toBe(id);
  expect((await buildWorkbenchBrowserResponse(Response.json({state:"approved",itemVersion:2,requestKey:id}),post.responseContract)).status).toBe(200);
  expect((await buildWorkbenchBrowserResponse(Response.json(data),post.responseContract)).status).not.toBe(200);
  for(const bad of [call("GET",adopt),call("POST",[...image,"originals"],body),call("POST",adopt,body,null),
    ...["sourceId","storeId","url","actorId","maxPoints"].map(field=>call("POST",adopt,{...body,[field]:id})),
    call("POST",adopt,{...body,expectedSelectionDigest:"bad"})])expect(await bad).toBeInstanceOf(Response);
 });
 it("preserves only the exact pre-claim refusal for this original adoption request",async()=>{
  const image=[...path.slice(0,-1),"image"],out=await call("POST",[...image,"adopt-original"],{itemVersion:1,originalId:"front",expectedSelectionDigest:"1".repeat(64)}),
    get=await call("GET",[...image,"originals"]);
  if(out instanceof Response||get instanceof Response)throw Error("route not forwarded");
  expect(out.expectedStoreId).toBe(id);
  const proof={code:"ORIGINAL_SELECTION_STALE",commandAccepted:false,requestKey:id};
  const send=(data:unknown,status=409,contract=out.responseContract,key=out.expectedStoreId)=>
    buildWorkbenchBrowserResponse(Response.json(data,{status}),contract,key,{sourceMutation:true});
  const valid=await send(proof);expect(valid.status).toBe(409);expect(await valid.json()).toEqual(proof);
  for(const fail of [send({...proof,requestKey:root}),send({...proof,extra:true}),send({...proof,commandAccepted:true}),
    send({code:proof.code,requestKey:id}),send(proof,400),send(proof,409,get.responseContract)])
   expect(await (await fail).json()).not.toHaveProperty("commandAccepted");
 });
 it("forwards the actual managed-upload choose projection without repairing missing or unsafe fields",async()=>{
  const get=await call("GET",[...path.slice(0,-1),"image","status"]);
  if(get instanceof Response)throw Error("status not forwarded");
  const forward=(body:unknown)=>buildWorkbenchBrowserResponse(Response.json(body),get.responseContract);
  const out=await forward(managedChoose);
  expect(out.status).toBe(200);expect(await out.json()).toEqual(managedChoose);
  const original=managedChoose.originals[0];
  for(const wrong of [{...original,label:""},{...original,url:"/admin/image"},{...original,privateStorageKey:"not-public"}])
    expect((await forward({...managedChoose,originals:[wrong]})).status).not.toBe(200);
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
