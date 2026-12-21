import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {buildWorkbenchBrowserResponse,buildWorkbenchUpstreamRequest} from "./workbench-proxy";
import {deliveryArchiveLimitFor,deliveryBatchSpec,deliverySpecHeader,deliveryTemplateSpec} from "@/lib/contracts/image-delivery";
const context="11111111-1111-4111-8111-111111111111",run="22222222-2222-4222-8222-222222222222",action="33333333-3333-4333-8333-333333333333";
const path=["sourcing","1688","acquisitions",context,"images"];
const expected=JSON.stringify({kind:"acquisition",contextId:context,runId:run});

it("keeps exact private image delivery bytes and rejects untrusted binary response headers",async()=>{
 const binding=JSON.stringify({kind:"supply",contextId:context});
 const png=new Uint8Array([137,80,78,71,13,10,26,10]);
 const options={headers:{"Content-Type":"image/png","Content-Length":String(png.length),"X-Image-Delivery-SHA256":"a".repeat(64),"X-Image-Delivery-Preview":"b".repeat(64),"Cache-Control":"public","Set-Cookie":"secret=1"}};
 const preview=await buildWorkbenchBrowserResponse(new Response(png,options),"image-set-delivery-preview",binding);
 expect(preview.status).toBe(200);
 expect(new Uint8Array(await preview.arrayBuffer())).toEqual(png);
 expect(preview.headers.get("Cache-Control")).toBe("private, no-store");
 expect(preview.headers.has("Set-Cookie")).toBe(false);
 const wrong=await buildWorkbenchBrowserResponse(new Response(png,{headers:{...options.headers,"Content-Length":"9"}}),"image-set-delivery-preview",binding);
 expect(wrong.status).toBe(502);
 const archive=await buildWorkbenchBrowserResponse(new Response(png,{headers:{"Content-Type":"application/zip","Content-Length":String(png.length),"Content-Disposition":"attachment; filename=untrusted.exe"}}),"image-set-delivery-download",binding);
 expect(archive.headers.get("Content-Disposition")).toBe('attachment; filename="product-images.zip"');
});

it("only applies the larger download limit to the declared batch", async () => {
 const bytes = new Uint8Array(deliveryArchiveLimitFor(deliveryTemplateSpec) + 1);
 const zip = (spec?: string, length = bytes.byteLength) => new Response(bytes, {headers: {
   "Content-Type": "application/zip", "Content-Length": String(length),
   ...(spec ? {[deliverySpecHeader]: spec} : {}),
 }});
 const delivery = "image-set-delivery-download";
 expect((await buildWorkbenchBrowserResponse(zip(), delivery)).status).toBe(502);
 expect((await buildWorkbenchBrowserResponse(zip("unknown"), delivery)).status).toBe(502);
 expect((await buildWorkbenchBrowserResponse(zip(deliveryBatchSpec, deliveryArchiveLimitFor(deliveryBatchSpec) + 1), delivery)).status).toBe(502);
 const batch = await buildWorkbenchBrowserResponse(zip(deliveryBatchSpec), delivery);
 expect(batch.status).toBe(200);
 expect(batch.headers.get(deliverySpecHeader)).toBe(deliveryBatchSpec);
 expect((await batch.arrayBuffer()).byteLength).toBe(bytes.byteLength);
});
it("binds member model choices to the source context and rejects leaked maintenance fields",async()=>{
 const read=await buildWorkbenchUpstreamRequest(request("GET","/model-options"),[...path,"model-options"],"token","actor");expect(read).not.toBeInstanceOf(Response);
 const option={unitVersion:"ai-micropoint-v1",route:{BindingID:"image-vip",RevisionID:"route-vip"},model:"gpt-image-2-vip",quality:"medium",resolution:"1024x1024",points:"1000000"};
 const payload={contextKind:"acquisition",contextId:context,options:[option]};const binding=JSON.stringify({kind:"acquisition",contextId:context});
 expect((await buildWorkbenchBrowserResponse(Response.json(payload),"image-set-model-options",binding)).status).toBe(200);
 expect((await buildWorkbenchBrowserResponse(Response.json({...payload,contextId:run}),"image-set-model-options",binding)).status).toBe(502);
 expect((await buildWorkbenchBrowserResponse(Response.json({...payload,options:[{...option,credentialReference:"private"}]}),"image-set-model-options",binding)).status).toBe(502);
});
it.each(["prepare","regenerate"] as const)("preserves a definite review rejection for %s without changing UNKNOWN handling",async action=>{
 const response=await buildWorkbenchBrowserResponse(Response.json({code:"IMAGE_TEXT_REVIEW_CHANGED"},{status:409}),`image-set-${action}`,expected,{sourceMutation:true});
 expect(response.status).toBe(409);expect((await response.json()).code).toBe("IMAGE_TEXT_REVIEW_CHANGED");
 const uncertain=await buildWorkbenchBrowserResponse(Response.json({code:"OUTCOME_UNKNOWN"},{status:503}),`image-set-${action}`,expected,{sourceMutation:true});
 expect(uncertain.status).toBe(503);expect((await uncertain.json()).code).toBe("OUTCOME_UNKNOWN");
});

it("preserves signed-64-bit catalog versions through image source reads and preparation bodies",async()=>{
 const version="9223372036854775807";
 const queried=await buildWorkbenchUpstreamRequest(request("GET",`/sources?effectiveCatalogVersion=${version}`),[...path,"sources"],"token","actor");
 expect(queried).not.toBeInstanceOf(Response);if(queried instanceof Response)return;
 expect(queried.url).toContain(`effectiveCatalogVersion=${version}`);
 const payload={contextKind:"acquisition",contextId:context,manualReplacementAvailable:false,source:{ContextKind:"acquisition",ProductID:"p",OperationID:context,OriginalPublicationID:"pub",OriginalVersion:"9007199254740993",EffectiveVersion:version},originals:[],evidence:{}};
 const response=await buildWorkbenchBrowserResponse(Response.json(payload),"image-set-sources",JSON.stringify({kind:"acquisition",contextId:context}));
 expect(response.status).toBe(200);expect(await response.json()).toEqual(payload);
 for(const suffix of ["/prepare",`/runs/${run}/regenerate`,"/requirements"]){
  const tail=suffix.slice(1).split("/");
  const body={target:{Platform:"product"},effectiveCatalogVersion:version,...suffix==="/requirements"?{}:{expectedModeRevision:"0"}};
  const prepared=await buildWorkbenchUpstreamRequest(request("POST",suffix,JSON.stringify(body),suffix==="/requirements"?{}:{"Idempotency-Key":action}),[...path,...tail],"token","actor");
  expect(prepared).not.toBeInstanceOf(Response);if(prepared instanceof Response)return;
  expect(JSON.parse(String(prepared.init.body)).effectiveCatalogVersion).toBe(version);
 }
 for(const invalid of ["01","0","+1","garbage","9223372036854775808",Number.MAX_SAFE_INTEGER+1]){
  expect(await buildWorkbenchUpstreamRequest(request("POST","/prepare",JSON.stringify({target:{Platform:"product"},effectiveCatalogVersion:invalid}),{"Idempotency-Key":action}),[...path,"prepare"],"token","actor")).toBeInstanceOf(Response);
 }
});
beforeEach(()=>vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost:3000"));
afterEach(()=>vi.unstubAllEnvs());
function request(method:string,suffix:string,body?:string,extra:Record<string,string>={}){
 return new Request(`http://localhost:3000/api/workbench/${path.join("/")}${suffix}`,{method,headers:{Origin:"http://localhost:3000","Sec-Fetch-Site":"same-origin",Cookie:"shuomi_effective_organization=B","X-Expected-Organization-ID":"B","X-Expected-User-ID":"actor",...body?{"Content-Type":"application/json"}:{},...extra},body});
}
it("binds the full image endpoints to the source owner, original run and same preparation key",async()=>{
 const read=await buildWorkbenchUpstreamRequest(request("GET",`/runs/${run}`),[...path,"runs",run],"token","actor");
 expect(read).not.toBeInstanceOf(Response);if(read instanceof Response)return;
 expect(read.expectedStoreId).toBe(expected);
 const body=JSON.stringify({expectedModeRevision:"0",target:{Platform:"product"},sharedOriginalIds:["original-1"],selectedTaskIds:["main-identity","detail-closeup"]});
 const prepared=await buildWorkbenchUpstreamRequest(request("POST","/prepare",body,{"Idempotency-Key":action}),[...path,"prepare"],"token","actor");
 expect(prepared).not.toBeInstanceOf(Response);if(prepared instanceof Response)return;
 expect(prepared.sourceMutation).toBe(true);expect(new Headers(prepared.init.headers).get("Idempotency-Key")).toBe(action);
 for(const invalid of [body.replace('"product"','"product","url":"https://evil.test/image"'),'{"target":{"Platform":"product"},"target":{"Platform":"shein"}}']){
  expect(await buildWorkbenchUpstreamRequest(request("POST","/prepare",invalid,{"Idempotency-Key":action}),[...path,"prepare"],"token","actor")).toBeInstanceOf(Response);
 }
});
it("rejects a different source owner and preserves uncertainty for a mismatched accepted run",async()=>{
 const source={contextKind:"supply",contextId:context,manualReplacementAvailable:false,source:{ContextKind:"supply",ProductID:"p",OperationID:context,OriginalPublicationID:"pub",OriginalVersion:"1",EffectiveVersion:"1"},originals:[],evidence:{}};
 const badSource=await buildWorkbenchBrowserResponse(Response.json(source),"image-set-sources",JSON.stringify({kind:"acquisition",contextId:context}));
 expect(badSource.status).toBe(502);
 const badRun=await buildWorkbenchBrowserResponse(Response.json({runId:context,status:"accepted"},{status:202}),"image-set-confirm",expected,{sourceMutation:true});
 expect(badRun.status).toBe(503);expect((await badRun.json()).code).toBe("OUTCOME_UNKNOWN");
 const good=await buildWorkbenchBrowserResponse(Response.json({runId:run,status:"accepted"},{status:202}),"image-set-confirm",expected,{sourceMutation:true});expect(good.status).toBe(202);
});
it("verifies the immutable approval action instead of inferring it from a current inventory",async()=>{
 const binding=JSON.stringify({kind:"acquisition",contextId:context,runId:run,approvalId:action});
 const payload={actionId:context,selectionDigest:"a".repeat(64),assets:[{id:"asset",role:"main",url:"https://images.test/1.png"}]};
 expect((await buildWorkbenchBrowserResponse(Response.json(payload),"image-set-approval",binding)).status).toBe(502);
 expect((await buildWorkbenchBrowserResponse(Response.json({...payload,actionId:action}),"image-set-approval",binding)).status).toBe(200);
});

it("binds failed-run restart to the original run and strict plan while retaining ambiguous acknowledgement",async()=>{
 const body=JSON.stringify({planRevision:1,planDigest:"a".repeat(64),quoteDigest:"b".repeat(64)});
 const upstream=await buildWorkbenchUpstreamRequest(request("POST",`/runs/${run}/restart`,body),[...path,"runs",run,"restart"],"token","actor");
 expect(upstream).not.toBeInstanceOf(Response);if(upstream instanceof Response)return;
 expect(upstream.sourceMutation).toBe(true);expect(upstream.expectedStoreId).toBe(expected);
 expect(await buildWorkbenchUpstreamRequest(request("POST",`/runs/${run}/restart`,body.slice(0,-1)+',"deadline":"later"}'),[...path,"runs",run,"restart"],"token","actor")).toBeInstanceOf(Response);
 const bad=await buildWorkbenchBrowserResponse(Response.json({runId:context,status:"accepted"},{status:202}),"image-set-restart",expected,{sourceMutation:true});
 expect(bad.status).toBe(503);expect((await bad.json()).code).toBe("OUTCOME_UNKNOWN");
 expect((await buildWorkbenchBrowserResponse(Response.json({runId:run,status:"accepted"},{status:202}),"image-set-restart",expected,{sourceMutation:true})).status).toBe(202);
});

it("limits picture settings to the listing source and binds the response to that source",async()=>{
 const listing=["supply-preparations","sources",context,"images"];
 const action="member-settings";
 const readRequest=new Request(`http://localhost:3000/api/workbench/${listing.join("/")}/${action}?effectiveCatalogVersion=1`,{headers:request("GET","/member-settings").headers});
 const read=await buildWorkbenchUpstreamRequest(readRequest,[...listing,action],"token","actor");
 expect(read).not.toBeInstanceOf(Response);
 const unrelated=await buildWorkbenchUpstreamRequest(request("GET","/member-settings"),[...path,action],"token","actor");
 expect(unrelated).toBeInstanceOf(Response);
 const binding=JSON.stringify({kind:"supply",contextId:context});
 const payload={contextKind:"supply",contextId:context,activation:"ENABLED",mode:{mode:"default",revision:"0"}};
 expect((await buildWorkbenchBrowserResponse(Response.json(payload),"image-set-member-settings",binding)).status).toBe(200);
 expect((await buildWorkbenchBrowserResponse(Response.json({...payload,contextId:run}),"image-set-member-settings",binding)).status).toBe(502);
});

it.each([["collections","items"],["supply-preparations","sources"]])("reads the exact %s delivery start receipt",async(root,owner)=>{
 const path=[root,owner,context,"images","delivery","starts",action];
 const source={publicationId:"p",originalVersion:"1",effectiveVersion:"1"};
 const req=new Request("http://localhost:3000/api/workbench/"+path.join("/")+"?"+new URLSearchParams(source),{headers:request("GET","").headers});
 const result=await buildWorkbenchUpstreamRequest(req,path,"token","actor");
 expect(result).not.toBeInstanceOf(Response);
 if(result instanceof Response)return;
 expect(result.sourceMutation).toBe(false);
 const receipt={taskId:run,contextId:context,request:{source,basis:"originals",count:2,taskKey:action}};
 const read=(value:unknown)=>buildWorkbenchBrowserResponse(Response.json(value),result.responseContract,result.expectedStoreId);
 expect((await read(receipt)).status).toBe(200);
 expect((await read({...receipt,request:{...receipt.request,taskKey:run}})).status).toBe(502);
});
