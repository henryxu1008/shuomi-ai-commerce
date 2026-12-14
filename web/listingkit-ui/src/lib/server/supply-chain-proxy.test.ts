import { beforeEach, describe, expect, it, vi } from "vitest";
import { buildWorkbenchUpstreamRequest, buildWorkbenchBrowserResponse } from "./workbench-proxy";
import {sheinImportFixture} from "@/test/shein-import-fixture";
const id="550e8400-e29b-41d4-a716-446655440000";
const scope={cookie:"shuomi_effective_organization=org-a","X-Expected-Organization-ID":"org-a","X-Expected-User-ID":"actor-a"};
it("keys a Shopify draft media confirmation and rejects any other receipt",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 const path=["supply-preparations","shopify-draft-media-confirm"];
 const body={sourceId:id,storeId:id,product:"12345",confirmationHash:"a".repeat(64)};
 const request=(origin:string,key?:string)=>new Request(`http://localhost/api/workbench/${path.join("/")}`,{
  method:"POST",headers:{...scope,Origin:origin,"Content-Type":"application/json",...key?{"Idempotency-Key":key}:{}},
  body:JSON.stringify(body),
 });
 const upstream=await buildWorkbenchUpstreamRequest(request("http://localhost",id),path,"server-token","actor-a");
 expect(upstream).not.toBeInstanceOf(Response);if(upstream instanceof Response)return;
 expect(upstream.sourceMutation).toBe(true);
 expect(upstream.expectedStoreId).toBe(id);
 expect(upstream.init.body).toBe(JSON.stringify(body));
 const receipt={operationId:id,status:"pending"};
 const respond=(value:unknown)=>buildWorkbenchBrowserResponse(Response.json(value),upstream.responseContract,
  upstream.expectedStoreId,{sourceMutation:upstream.sourceMutation});
 expect(await (await respond(receipt)).json()).toEqual(receipt);
 expect(await (await respond({...receipt,operationId:"550e8400-e29b-41d4-a716-446655440001"})).json())
  .toMatchObject({code:"OUTCOME_UNKNOWN"});
 for(const requestWithMissingBoundary of [request("http://localhost"),request("https://other.test",id)]){
  expect(await buildWorkbenchUpstreamRequest(requestWithMissingBoundary,path,"server-token","actor-a")).toBeInstanceOf(Response);
 }
});
it("binds the read-only sales mapping preview through the BFF without adding a command key",async()=>{
 const f=sheinImportFixture(),selection={dimensions:[{sourceName:"color",attributeId:12,main:true}],values:[{sourceName:"color",sourceValue:"blue",optionId:34}],rows:[{sourceIndex:0,skcIndex:0,skuIndex:0}],images:[]};
 const body={sourceId:f.request.sourceId,baseRecordId:f.request.baseRecordId,completionDraft:f.request.completionDraft,selection};
 const path=["supply-preparations","shein-sales-mapping-preview"],request=new Request(`http://localhost/api/workbench/${path.join("/")}`,{method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json"},body:JSON.stringify(body)});
 const upstream=await buildWorkbenchUpstreamRequest(request,path,"server-token","actor-a");expect(upstream).not.toBeInstanceOf(Response);if(upstream instanceof Response)throw Error("preview rejected");
 expect(upstream.expectedStoreId).toBe(JSON.stringify(body));
 const result={request:body,issues:[{field:"source.variants.0.color",code:"mapping_conflict",message:"请确认平台值"}]};
 expect((await buildWorkbenchBrowserResponse(Response.json(result),"supply-shein-sales-mapping-preview",upstream.expectedStoreId)).status).toBe(200);
 expect((await buildWorkbenchBrowserResponse(Response.json({...result,request:{...body,baseRecordId:f.request.sourceId}}),"supply-shein-sales-mapping-preview",upstream.expectedStoreId)).status).toBe(502);
});
describe("private supply chain proxy",()=>{
 it.each(["adapt","optimize","upload"] as const)("reads a plan-created %s operation through every original BFF recovery route",async action=>{
  const source="550e8400-e29b-41d4-a716-446655440001";
  const operation={id,input:{preparationId:id,expectedRevision:1,storeId:id,action,sourceIds:[source],planId:id,planCommandKey:id,planRequestHash:"a".repeat(64),...action!=="adapt"?{targetApprovals:[{sourceId:source,recordId:id,revision:2}]}:{},...action==="optimize"?{titleTemplateId:id,titleTemplateRevision:"1",titleQuoteHash:"b".repeat(64),titleModeRevision:"0"}:{}},count:1,completed:0,status:"pending",execution:"started",createdAt:"2026-11-03T00:00:00Z"};
  for(const [method,path,query,page] of [
   ["GET",["supply-preparations","operations",id],"",false],
   ["GET",["supply-preparations",id,"operations"],`?storeId=${id}`,true],
   ["GET",["supply-preparations","operations","by-key",id],"",false],
   ["POST",["supply-preparations","operations",id,"ensure"],"",false],
   ["POST",["supply-preparations","operations",id,"cancel"],"",false],
  ] as const){
   const request=new Request(`http://localhost/api/workbench/${path.join("/")}${query}`,{method,headers:{...scope,...method==="POST"?{Origin:"http://localhost"}:{}}});
   const upstream=await buildWorkbenchUpstreamRequest(request,[...path],"server-token","actor-a");
   expect(upstream).not.toBeInstanceOf(Response);if(upstream instanceof Response)continue;
   const payload=page?{items:[operation],total:1}:operation;
   const response=await buildWorkbenchBrowserResponse(Response.json(payload),upstream.responseContract,upstream.expectedStoreId,{sourceMutation:upstream.sourceMutation});
   expect(response.status,`${action} ${path.join("/")}`).toBe(200);
   expect(await response.json()).toEqual(payload);
  }
 });
 it("does not accept plan ownership or target approval fields from browser commands",async()=>{
  const input={preparationId:id,expectedRevision:1,storeId:id,action:"upload",sourceIds:[id]};
  for(const owned of [{planId:id},{planCommandKey:id},{planRequestHash:"a".repeat(64)},{targetApprovals:[{sourceId:id,recordId:id,revision:1}]}]){
   const request=new Request("http://localhost/api/workbench/supply-preparations/operations",{method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify({...input,...owned})});
   const response=await buildWorkbenchUpstreamRequest(request,["supply-preparations","operations"],"server-token","actor-a");
   expect(response).toBeInstanceOf(Response);if(response instanceof Response)expect(response.status).toBe(400);
  }
 });
 it("keeps SHEIN preview read-only and binds its entire selection echo",async()=>{
  const f=sheinImportFixture(),path=["supply-preparations","shein-completion-preview"],url=`http://localhost/api/workbench/${path.join("/")}`;
  const request=()=>new Request(url,{method:"POST",headers:{...scope,"content-type":"application/json"},body:JSON.stringify(f.request)});
  const upstream=await buildWorkbenchUpstreamRequest(request(),path,"server-token","actor-a");expect(upstream).not.toBeInstanceOf(Response);if(upstream instanceof Response)return;
  expect(upstream.sourceMutation).toBe(false);expect(upstream.expectedStoreId).toBe(JSON.stringify(f.request));
  expect((await buildWorkbenchBrowserResponse(Response.json(f.preview),"supply-shein-completion-preview",upstream.expectedStoreId)).status).toBe(200);
  expect((await buildWorkbenchBrowserResponse(Response.json({input:{...f.preview.input,sheinImport:{...f.preview.input.sheinImport,completionDraft:{recordId:id,revision:4}}}}),"supply-shein-completion-preview",upstream.expectedStoreId)).status).toBe(502);
 });
 beforeEach(()=>vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost"));
 it("binds history query bounds and exact saved revisions without command authority",async()=>{
  const path=["supply-preparations","sources",id,"completion-draft","history"],url=`http://localhost/api/workbench/${path.join("/")}`;
  const result=await buildWorkbenchUpstreamRequest(new Request(url+"?before=3&limit=2",{headers:scope}),path,"server-token","actor-a");
  expect(result).not.toBeInstanceOf(Response);if(result instanceof Response)return;
  expect(result.sourceMutation).toBe(false);expect(result.expectedStoreId).toBe(`${id}:3:2`);
  for(const query of ["?before=0","?before=01","?before=9007199254740992","?before=2&before=2","?after="+id,"?actor=other","?limit=101"]){const bad=await buildWorkbenchUpstreamRequest(new Request(url+query,{headers:scope}),path,"server-token","actor-a");expect(bad).toBeInstanceOf(Response);if(bad instanceof Response)expect(bad.status).toBe(400)}
  for(const suffix of [[],["1"]]){const bad=await buildWorkbenchUpstreamRequest(new Request(url+(suffix.length?"/1":""),{headers:{...scope,"Content-Encoding":"gzip"}}),[...path,...suffix],"server-token","actor-a");expect(bad).toBeInstanceOf(Response);if(bad instanceof Response)expect(bad.status).toBe(400)}
  const other="550e8400-e29b-41d4-a716-446655440001",record={id,draftId:id,revision:1,source:{id,preparationId:other,collectionItemId:id,collectionRevision:1,source:{productKey:"product",publicationId:id,version:"1",kind:"own"}},content:{title:"saved",description:""},status:"pending_completion",createdAt:"2026-10-12T00:00:00Z"};
  expect((await buildWorkbenchBrowserResponse(Response.json(record),"supply-completion-history-detail",`${id}:1`)).status).toBe(200);
  expect((await buildWorkbenchBrowserResponse(Response.json(record),"supply-completion-history-detail",`${id}:2`)).status).toBe(502);
  expect((await buildWorkbenchBrowserResponse(Response.json({source:record.source,draftId:id,currentRevision:1,items:[record]}),"supply-completion-history",`${other}:0:20`)).status).toBe(502);
 });
 it("bounds item draft discovery and validates the item echo and every fixed source",async()=>{
  const path=["supply-preparations","collection-items",id,"completion-drafts"],url=`http://localhost/api/workbench/${path.join("/")}`;
  const request=await buildWorkbenchUpstreamRequest(new Request(url+"?limit=20",{headers:scope}),path,"server-token","actor-a");expect(request).not.toBeInstanceOf(Response);if(request instanceof Response)return;expect(request.sourceMutation).toBe(false);expect(request.expectedStoreId).toBe(id);
  for(const query of ["?limit=101","?memberId=other","?preparation="+id,"?limit=20&limit=20"]){const bad=await buildWorkbenchUpstreamRequest(new Request(url+query,{headers:scope}),path,"server-token","actor-a");expect(bad).toBeInstanceOf(Response);if(bad instanceof Response)expect(bad.status).toBe(400)}
  const other="550e8400-e29b-41d4-a716-446655440001";
  const record={id,draftId:id,revision:2,source:{id,preparationId:other,collectionItemId:id,collectionRevision:1,source:{productKey:"product",publicationId:id,version:"1",kind:"own"}},content:{title:"saved",description:""},status:"pending_completion",createdAt:"2026-10-12T00:00:00Z"};
  const good=await buildWorkbenchBrowserResponse(Response.json({collectionItemId:id,items:[record],total:1}),"supply-item-completion-drafts",id);expect(good.status).toBe(200);
  for(const page of [{collectionItemId:other,items:[record],total:1},{collectionItemId:id,items:[{...record,source:{...record.source,collectionItemId:other}}],total:1},{collectionItemId:id,items:[{...record,source:{...record.source,source:{...record.source.source,kind:"acquisition"}}}],total:1}]){const bad=await buildWorkbenchBrowserResponse(Response.json(page),"supply-item-completion-drafts",id);expect(bad.status).toBe(502)}
 });
 it("keeps official status reads bound to source/store and accepts no browser product selector",async()=>{
  const path=["supply-preparations","sources",id,"publications",id,"status"],url=`http://localhost/api/workbench/${path.join("/")}`;
  const read=await buildWorkbenchUpstreamRequest(new Request(url,{headers:scope}),path,"server-token","actor-a");
  expect(read).not.toBeInstanceOf(Response);if(read instanceof Response)return;
  expect(read.sourceMutation).toBe(false);expect(read.expectedStoreId).toBe(`${id}:${id}`);
  expect(new Headers(read.init.headers).get("X-Requested-Organization-ID")).toBe("org-a");
  const selector=await buildWorkbenchUpstreamRequest(new Request(url+"?productId=other",{headers:scope}),path,"server-token","actor-a");expect(selector).toBeInstanceOf(Response);if(selector instanceof Response)expect(selector.status).toBe(400);
  const wrongActor=await buildWorkbenchUpstreamRequest(new Request(url,{headers:scope}),path,"server-token","other");expect(wrongActor).toBeInstanceOf(Response);if(wrongActor instanceof Response)expect(wrongActor.status).toBe(409);
 });
 it("binds unbound text saves to the same verified actor and forbids Store or authority fields",async()=>{
  const input={sourceId:id,expectedRevision:0,content:{title:"",description:"真实待补全内容"}};
  const path=["supply-preparations","completion-drafts"];
  const request=(body:string)=>new Request("http://localhost/api/workbench/supply-preparations/completion-drafts",{method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json","Idempotency-Key":id},body});
  const accepted=await buildWorkbenchUpstreamRequest(request(JSON.stringify(input)),path,"server-token","actor-a");expect(accepted).not.toBeInstanceOf(Response);if(accepted instanceof Response)return;expect(accepted.sourceMutation).toBe(true);expect(accepted.url).toMatch(/completion-drafts$/);
  for(const body of [JSON.stringify({...input,storeId:id}),JSON.stringify(input).replace('"title":""','"title":"","title":"other"'),JSON.stringify({...input,content:{title:"",description:"a".repeat(70*1024)}})]){
   const rejected=await buildWorkbenchUpstreamRequest(request(body),path,"server-token","actor-a");expect(rejected).toBeInstanceOf(Response);if(rejected instanceof Response)expect(rejected.status).toBeGreaterThanOrEqual(400);
  }
  const wrongActor=await buildWorkbenchUpstreamRequest(request(JSON.stringify(input)),path,"server-token","other");expect(wrongActor).toBeInstanceOf(Response);if(wrongActor instanceof Response)expect(wrongActor.status).toBe(409);
 });
 it("allows bounded draft lists and rejects records from another preparation",async()=>{
  const path=["supply-preparations",id,"completion-drafts"];
  const read=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${path.join("/")}?limit=20&keyword=test`,{headers:scope}),path,"server-token","actor-a");expect(read).not.toBeInstanceOf(Response);
  const other="550e8400-e29b-41d4-a716-446655440001";
  const record={id,draftId:id,revision:1,source:{id,preparationId:other,collectionItemId:id,collectionRevision:1,source:{productKey:"product",publicationId:id,version:"1",kind:"own"}},content:{title:"saved",description:""},status:"pending_completion",createdAt:"2026-10-12T00:00:00Z"};
  const rejected=await buildWorkbenchBrowserResponse(Response.json({items:[record],total:1}),"supply-completion-drafts",id);expect(rejected.status).toBe(502);
 });
 it("binds a full batch transfer to the verified original actor",async()=>{
  const request=new Request("http://localhost/api/workbench/supply-preparations/transfer",{method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify({batchId:id,expectedRevision:1})});
  const result=await buildWorkbenchUpstreamRequest(request,["supply-preparations","transfer"],"server-token","actor-a");
  expect(result).not.toBeInstanceOf(Response);if(result instanceof Response)return;
  expect(result.url).toMatch(/\/api\/v1\/workbench\/supply-preparations\/transfer$/);expect(result.sourceMutation).toBe(true);
  expect(new Headers(result.init.headers).get("X-Requested-Organization-ID")).toBe("org-a");
 });
 it("strips private material from a retained transfer receipt",async()=>{
  const upstream=Response.json({preparation:{id,sourceBatchId:id,sourceRevision:1,name:"测试批次",count:205,revision:1,createdAt:"2026-10-08T00:00:00Z",owner:"private",credential:"private"},replayed:true,credential:"private"});
  const response=await buildWorkbenchBrowserResponse(upstream,"supply-transfer",undefined,{sourceMutation:true});
  expect(response.status).toBe(200);expect(await response.text()).not.toContain("private");
 });
 it("rejects a different expected actor before any upload",async()=>{
  const request=new Request(`http://localhost/api/workbench/supply-preparations/operations/${id}/ensure`,{method:"POST",headers:{...scope,"X-Expected-User-ID":"other",Origin:"http://localhost"}});
  const result=await buildWorkbenchUpstreamRequest(request,["supply-preparations","operations",id,"ensure"],"server-token","actor-a");expect(result).toBeInstanceOf(Response);if(result instanceof Response)expect(result.status).toBe(409);
 });
 it("binds official resolution to the current actor and rejects browser evidence",async()=>{
  const path=["supply-preparations","uploads","resolve"];
  const input={recordId:id,attemptId:id,spu:"spu-a"};
  const request=(body:unknown,origin="http://localhost")=>new Request("http://localhost/api/workbench/supply-preparations/uploads/resolve",{method:"POST",headers:{...scope,Origin:origin,"Content-Type":"application/json"},body:JSON.stringify(body)});
  const safe=await buildWorkbenchUpstreamRequest(request(input),path,"server-token","actor-a");expect(safe).not.toBeInstanceOf(Response);if(safe instanceof Response)return;expect(safe.sourceMutation).toBe(true);expect(new Headers(safe.init.headers).get("Idempotency-Key")).toBeNull();
  for(const r of [request({...input,evidence:{outcome:"succeeded"}}),request(input,"https://another.example")]){const rejected=await buildWorkbenchUpstreamRequest(r,path,"server-token","actor-a");expect(rejected).toBeInstanceOf(Response);if(rejected instanceof Response)expect(rejected.status).toBeGreaterThanOrEqual(400)}
 });
 it("forwards only a bounded canonical source filter",async()=>{
  const path=["supply-preparations",id,"stages"];
  const result=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/supply-preparations/${id}/stages?storeId=${id}&stage=review&sourceKind=own`,{headers:scope}),path,"server-token","actor-a");expect(result).not.toBeInstanceOf(Response);if(!(result instanceof Response))expect(result.url).toContain("sourceKind=own");
  for(const filter of ["sourceKind=fake","sourceKind=own&sourceKind=acquisition"]){const rejected=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/supply-preparations/${id}/stages?storeId=${id}&stage=review&${filter}`,{headers:scope}),path,"server-token","actor-a");expect(rejected).toBeInstanceOf(Response);if(rejected instanceof Response)expect(rejected.status).toBe(400);}
 });
 it("bounds whole-batch stage queries before dispatch",async()=>{
  for(const query of [`storeId=${id}&stage=ready&stage=review`,`storeId=${id}&stage=fake`,`storeId=${id}&stage=ready&limit=101`]){
   const result=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/supply-preparations/${id}/stages?${query}`,{headers:scope}),["supply-preparations",id,"stages"],"server-token","actor-a");expect(result).toBeInstanceOf(Response);if(result instanceof Response)expect(result.status).toBe(400);
  }
 });
});

it("Walmart historical Feed reads and refresh preserve actor and organization boundaries",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 for(const path of [["supply-preparations","sources",id,"publications",id,"status",id],["stores",id,"connection","refresh"]]){
 const refresh=path[0]==="stores";const request=new Request(`http://localhost/api/workbench/${path.join("/")}`,{method:refresh?"POST":"GET",headers:{...scope,...refresh?{Origin:"http://localhost","Content-Type":"application/json"}:{}},...refresh?{body:JSON.stringify({operationId:id,generation:"1"})}:{}});
 const result=await buildWorkbenchUpstreamRequest(request,path,"server-private-token","actor-a");expect(result).not.toBeInstanceOf(Response);if(result instanceof Response)continue;expect(result.sourceMutation).toBe(refresh);expect(new Headers(result.init.headers).get("X-Requested-Organization-ID")).toBe("org-a");
 }
});

it("keeps plan preview read-only, continue keyed, and original-plan filters bounded",async()=>{
 const path=["supply-preparations","upload-plans",id,"preview"],url=`http://localhost/api/workbench/${path.join("/")}`;
 const request=(suffix:string,key?:string)=>new Request(url.replace("preview",suffix),{method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json",...key?{"Idempotency-Key":key}:{}},body:JSON.stringify({expectedRevision:1,...suffix==="continue"?{previewHash:"a".repeat(64)}:{}})});
 const preview=await buildWorkbenchUpstreamRequest(request("preview"),path,"token","actor-a");expect(preview).not.toBeInstanceOf(Response);if(preview instanceof Response)return;expect(preview.sourceMutation).toBe(false);expect(preview.expectedStoreId).toBe(id);
 const continuation=await buildWorkbenchUpstreamRequest(request("continue",id),[...path.slice(0,3),"continue"],"token","actor-a");expect(continuation).not.toBeInstanceOf(Response);if(continuation instanceof Response)return;expect(continuation.sourceMutation).toBe(true);
 const foreign=await buildWorkbenchUpstreamRequest(request("continue",id),[...path.slice(0,3),"continue"],"token","other");expect(foreign).toBeInstanceOf(Response);if(foreign instanceof Response)expect(foreign.status).toBe(409);
 const stages=["supply-preparations",id,"stages"],base=`http://localhost/api/workbench/${stages.join("/")}?storeId=${id}&stage=missing&planId=`;
 expect(await buildWorkbenchUpstreamRequest(new Request(base+id,{headers:scope}),stages,"token","actor-a")).not.toBeInstanceOf(Response);
 for(const value of ["other",`${id}&planId=${id}`]){const bad=await buildWorkbenchUpstreamRequest(new Request(base+value,{headers:scope}),stages,"token","actor-a");expect(bad).toBeInstanceOf(Response);}
});
it("requires the original key and checks the draft identity for a Shopify channel confirmation",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 const path=["supply-preparations","shopify-channel","confirm"];
 const body={sourceId:id,storeId:id,receiptId:id,previewHash:"a".repeat(64),expiresAt:"2026-12-08T12:00:00Z"};
 const request=(key?:string)=>new Request("http://localhost/api/workbench/"+path.join("/"),{
  method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json",...key?{"Idempotency-Key":key}:{}},
  body:JSON.stringify(body),
 });
 expect(await buildWorkbenchUpstreamRequest(request(),path,"server-token","actor-a")).toBeInstanceOf(Response);
 const upstream=await buildWorkbenchUpstreamRequest(request(id),path,"server-token","actor-a");
 expect(upstream).not.toBeInstanceOf(Response);if(upstream instanceof Response)throw Error("confirm rejected");
 expect(upstream.sourceMutation).toBe(true);
 expect(upstream.expectedStoreId).toBe(JSON.stringify(body));
 const result={sourceId:id,storeId:id,receiptId:id,productId:"gid://shopify/Product/55",publicationId:"gid://shopify/Publication/77",active:true,published:false,observed:true,canContinue:false};
 const browser=(value:unknown)=>buildWorkbenchBrowserResponse(Response.json(value),upstream.responseContract,upstream.expectedStoreId,{sourceMutation:true});
 expect((await browser(result)).status).toBe(200);
 expect(await (await browser({...result,receiptId:"550e8400-e29b-41d4-a716-446655440001"})).json()).toMatchObject({code:"OUTCOME_UNKNOWN"});
});

it("binds delivery checks and market choices to the exact draft without dispatch",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 for(const path of [["supply-preparations","shopify-channel","delivery"],["chat","conversations",id,"listing","messages",id,"delivery-check"]]){
 const base={sourceId:id,storeId:id,receiptId:id};
 const destination={marketId:"gid://shopify/Market/1",country:"US"};
 const markets=[{id:destination.marketId,name:"US",countries:["US"],shipping:"enabled"}];
 const check={destination,status:"blocked",rows:[{sku:"A",available:33,status:"blocked",reason:"collection_missing"}],checkout:"not_tested"};
 for(const [body,reply] of [[base,{...base,enabled:false}],[base,{...base,enabled:true,markets}],[{...base,destination},{...base,enabled:true,markets,check}]] as const){
 const request=new Request("http://localhost/api/workbench/"+path.join("/"),{
  method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json"},body:JSON.stringify(body)});
 const up=await buildWorkbenchUpstreamRequest(request,path,"server-token","actor-a");
 expect(up).not.toBeInstanceOf(Response);if(up instanceof Response)return;
 expect(up.sourceMutation).toBeFalsy();
 const send=(v:unknown)=>buildWorkbenchBrowserResponse(Response.json(v),up.responseContract,up.expectedStoreId);
 expect(await (await send(reply)).json()).toEqual(reply);
 expect((await send({...reply,receiptId:"550e8400-e29b-41d4-a716-446655440001"})).ok).toBe(false);
 expect((await send({...reply,check:{...check,destination:{...destination,country:"CA"}}})).ok).toBe(false);
 }
 }
});
