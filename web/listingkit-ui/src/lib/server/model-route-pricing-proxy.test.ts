import {readFileSync} from "node:fs";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {proxyModelRoutePricing} from "./model-route-pricing-proxy";

it("reads automatic FX status through the authenticated platform path",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({state:"CHECKED",checkedAt:"2026-11-12T00:00:00Z",stopRequested:false})));
 const result=await proxyModelRoutePricing(request(undefined,{},"/platform-prices/automatic-fx","GET"),"token","maintainer");
 expect(result.status).toBe(200);
 expect((await result.json()).state).toBe("CHECKED");
});
it("forwards the one-time FX start through the authorized same-origin path",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json({state:"STARTED"}));vi.stubGlobal("fetch",fetch);
 const result=await proxyModelRoutePricing(request({}, {},"/platform-prices/automatic-fx/start"),"token","maintainer");
 expect(result.status).toBe(200);expect(fetch).toHaveBeenCalledTimes(1);
 expect(fetch.mock.calls[0][0]).toBe("http://localhost:9000/api/v1/model-route-pricing/platform-prices/automatic-fx/start");
 expect(new Headers(fetch.mock.calls[0][1].headers).get("Authorization")).toBe("Bearer token");
});
it("forwards FX preparation through the authorized platform path",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json({state:"PREPARED"}));vi.stubGlobal("fetch",fetch);
 const result=await proxyModelRoutePricing(request({}, {},"/platform-prices/automatic-fx/prepare"),"token","maintainer");
 expect(result.status).toBe(200);expect(fetch).toHaveBeenCalledTimes(1);
 expect(fetch.mock.calls[0][0]).toBe("http://localhost:9000/api/v1/model-route-pricing/platform-prices/automatic-fx/prepare");
});
it("rejects unsafe FX start input and reports a lost response as unknown",async()=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 expect((await proxyModelRoutePricing(request({url:"https://other.test"},{},"/platform-prices/automatic-fx/start"),"token","maintainer")).status).toBe(400);
 expect((await proxyModelRoutePricing(request({},{Origin:"https://other.test"},"/platform-prices/automatic-fx/start"),"token","maintainer")).status).toBe(403);
 expect(fetch).not.toHaveBeenCalled();fetch.mockRejectedValue(new Error("lost response"));
 expect(await (await proxyModelRoutePricing(request({}, {},"/platform-prices/automatic-fx/start"),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
});
const base="https://console.test/api/model-route-pricing";
const selection={schemaVersion:1,unitVersion:"ai-micropoint-v1",defaultChannel:"openai-direct",text:{id:"mini",version:"v1"},image:{id:"image",version:"v1"},multimodal:{id:"mini",version:"v1"}};
const input={expectedRevision:"NONE",selection};
function request(body:unknown=input,extra:Record<string,string>={},path="/enterprise/publish",method="POST"){return new Request(base+path,{method,headers:{"Content-Type":"application/json","Origin":"https://console.test","Cookie":"shuomi_effective_organization=org-a","X-Expected-User-ID":"maintainer","X-Expected-Organization-ID":"org-a","Idempotency-Key":"original",...extra},...method==="POST"?{body:JSON.stringify(body)}:{}})}
const receipt=()=>({receipt:{id:"r1",scope:{organizationId:"org-a",capability:"ai.models.enterprise"},parent:"NONE",schemaVersion:1,payload:{bindingId:"",credentialVersion:"",rates:{},sharedModels:selection},digest:"digest",actorId:"maintainer",publishedAt:"2026-11-03T00:00:00Z",key:"original"}});
beforeEach(()=>{vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","https://console.test");vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:9000/api/v1")});
afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs()});

it("only proxies a confirmed and exact OpenAI platform text verification; reads never send or accept a foreign result",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/openai-text-probe";
 const input={model:"isolated-model-openai",modelVersion:"mv-isolated",credentialRevision:"2",
  expectedMemberId:"maintainer-member",offerId:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1"};
 const exact={connectionId,model:input.model,modelVersion:input.modelVersion,credentialRevision:input.credentialRevision};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:input.expectedMemberId,
  result:{...exact,status:"verified",response:"OK",usage:{input:24,output:2,total:26},checkedAt:"2026-12-16T15:20:00Z"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");
 const get=(query:string)=>request(undefined,{},path+query,"GET");
 expect((await proxy(get("?model="+input.model+"&model="+input.model))).status).toBe(400);
 expect((await proxy(get("?model="+input.model+"&probe=again"))).status).toBe(400);
 expect((await proxy(request(input,{origin:"https://foreign.test"},path))).status).toBe(403);
 expect((await proxy(request(input,{"sec-purpose":"prefetch"},path))).status).toBe(403);
 expect((await proxy(request({...input,prompt:"not accepted"},{},path))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json({...reply,result:{...reply.result,model:"other-model"}}));
 expect((await proxy(get("?model="+input.model))).status).not.toBe(200);
 fetch.mockResolvedValueOnce(Response.json(reply));
 const read=await proxy(get("?model="+input.model));
 expect(read.status).toBe(200);
 expect(read.headers.get("Cache-Control")).toBe("private, no-store");
 expect(fetch.mock.calls.at(-1)?.[1].method).toBe("GET");
 for(const invalid of [{...reply,memberId:"wrong-member",requestKey:"original"},
  {...reply,requestKey:"original",result:{...reply.result,credentialRevision:"3"}},
  {...reply,requestKey:"original",result:{...reply.result,usage:{input:24,output:2,total:24}}}]){
  fetch.mockResolvedValueOnce(Response.json(invalid));
  expect(await (await proxy(request(input,{},path))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValueOnce(Response.json({...reply,requestKey:"original"}));
 const good=await proxy(request(input,{},path));
 expect(good.status).toBe(200);
 const last=fetch.mock.calls.at(-1);
 expect(last?.[0]).toBe("http://localhost:9000/api/v1/model-route-pricing"+path);
 expect(JSON.parse(last?.[1].body)).toEqual(input);
 expect(new Headers(last?.[1].headers).get("Idempotency-Key")).toBe("original");
});


it.each([["short-task","bailian-short-task-verification"],["product-planning","bailian-product-planning-verification"]])(
 "keeps tentative or mismatched %s verification from being confirmed",async(mode,operation)=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/"+operation;
 const input={expectedMemberId:"member",credentialRevision:"1"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const prefetch=await proxyModelRoutePricing(request(input,{purpose:"prefetch"},path),"token","maintainer");
 expect(prefetch.status).toBe(403);
 const injection=await proxyModelRoutePricing(request({...input,mode:"medium"},{},path),"token","maintainer");
 expect(injection.status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();

 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",result:{connectionId,status:"verified"}};
 fetch.mockResolvedValueOnce(Response.json(receipt));
 const uncertain=await proxyModelRoutePricing(request(input,{},path),"token","maintainer");
 expect(await uncertain.json()).toEqual({code:"OUTCOME_UNKNOWN"});

 fetch.mockResolvedValueOnce(Response.json({...receipt,result:{...receipt.result,mode}}));
 const admitted=await proxyModelRoutePricing(request(input,{},path),"token","maintainer");
 expect(admitted.status).toBe(200);
 expect(fetch.mock.calls[1][0]).toBe("http://localhost:9000/api/v1/model-route-pricing"+path);
});

it("binds project selling-point verification to the confirmed stage and price reference",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/bailian-selling-points-plan-verification";
 const mode="project-selling-points-plan",verificationReference="ai.models.platform-bailian-verification."+"a".repeat(64);
 const query="?verificationReference="+verificationReference;
 const identity={expectedMemberId:"member",credentialRevision:"1"};
 const input={...identity,verificationReference};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");

 expect((await proxy(request(input,{purpose:"prefetch"},path))).status).toBe(403);
 expect((await proxy(request(identity,{},path))).status).toBe(400);
 expect((await proxy(request(input,{},path+query))).status).toBe(400);
 for(const invalid of [query+"&mode=other",query+"&verificationReference="+verificationReference,"?verificationReference=old"]){
  expect((await proxy(request(undefined,{},path+invalid,"GET"))).status).toBe(400);
 }
 expect(fetch).not.toHaveBeenCalled();

 fetch.mockResolvedValueOnce(new Response("404 page not found",{status:404}));
 expect(await (await proxy(request(undefined,{},path,"GET"))).json()).toEqual({code:"NOT_FOUND"});
 const result={connectionId,mode,verificationReference,status:"unconfirmed"};
 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",result}));
 expect((await proxy(request(undefined,{},path+query,"GET"))).status).toBe(200);
 expect(fetch.mock.calls.at(-1)?.[0]).toBe("http://localhost:9000/api/v1/model-route-pricing"+path+query);

 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",result};
 for(const invalid of [{mode:"project-selling-points-content"},{verificationReference:verificationReference.replace(/a$/,"b")}]){
  fetch.mockResolvedValueOnce(Response.json({...receipt,result:{...result,...invalid}}));
  expect(await (await proxy(request(input,{},path))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 const verified={...result,status:"verified",evidence:{revision:"verified-plan-fixture",
  probeVersion:"qwen4-max-responses-project-selling-points-plan-v4",schemaSha256:"1".repeat(64)}};
 fetch.mockResolvedValueOnce(Response.json({...receipt,result:verified}));
 expect((await proxy(request(input,{},path))).status).toBe(200);
 expect(JSON.parse(fetch.mock.calls.at(-1)?.[1].body)).toEqual(input);
});

const credentialResult=()=>({receipt:{organizationId:"org-a",actorId:"maintainer",requestKey:"original",connectionId:"shared",expectedRevision:"0",action:"set-key",connection:{organizationId:"org-a",connectionId:"shared",provider:"openai",channel:"openai-direct",region:"global",account:"account",revision:"1",enabled:true,keyPresent:true,models:[]}}});
it("forwards a bounded credential command through the original trusted BFF without echoing its Key",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json(credentialResult()));vi.stubGlobal("fetch",fetch);
 const body={action:"set-key",expectedRevision:"0",account:"account",apiKey:"synthetic-only-key"};
 const result=await proxyModelRoutePricing(request(body,{},"/connections/shared/commands"),"token","maintainer");
 expect(result.status).toBe(200);expect(await result.text()).not.toContain(body.apiKey);
 expect(fetch).toHaveBeenCalledTimes(1);expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual(body);
 expect(new Headers(fetch.mock.calls[0][1].headers).get("Idempotency-Key")).toBe("original");
});
it("rejects credential identity injection and keeps malformed or mismatched post-send replies unknown",async()=>{
 const body={action:"set-key",expectedRevision:"0",account:"account",apiKey:"synthetic-only-key"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 for(const input of [{...body,writerDatabase:{}},{...body,organizationId:"org-b"},{...body,baseURL:"https://other.test"}])expect((await proxyModelRoutePricing(request(input,{},"/connections/shared/commands"),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 for(const change of [(r:ReturnType<typeof credentialResult>)=>{r.receipt.actorId="other"},(r:ReturnType<typeof credentialResult>)=>{r.receipt.connectionId="other"},(r:ReturnType<typeof credentialResult>)=>{r.receipt.connection.account="different"}]){
  const value=credentialResult();change(value);fetch.mockResolvedValue(Response.json(value));
  expect(await(await proxyModelRoutePricing(request(body,{},"/connections/shared/commands"),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValue(Response.json({...credentialResult(),apiKey:body.apiKey}));
 expect(await(await proxyModelRoutePricing(request(body,{},"/connections/shared/commands"),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
});
it("reads an original credential receipt without retransmitting a secret and binds its target",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json(credentialResult()));vi.stubGlobal("fetch",fetch);
 const response=await proxyModelRoutePricing(request(undefined,{},"/connections/shared/receipts/original","GET"),"token","maintainer");
 expect(response.status).toBe(200);expect(fetch.mock.calls[0][1].body).toBeUndefined();
 const value=credentialResult();value.receipt.connection.organizationId="org-b";fetch.mockResolvedValue(Response.json(value));
 expect((await proxyModelRoutePricing(request(undefined,{},"/connections/shared/receipts/original","GET"),"token","maintainer")).status).toBe(502);
});

it.each(["publish","history","validate","options","commands","receipts"])("keeps original receipt reads independent of the valid connection identifier %s",async id=>{
 const value=credentialResult();value.receipt.connectionId=id;value.receipt.connection.connectionId=id;
 const fetch=vi.fn().mockResolvedValue(Response.json(value));vi.stubGlobal("fetch",fetch);
 const response=await proxyModelRoutePricing(request(undefined,{},"/connections/"+id+"/receipts/original","GET"),"token","maintainer");
 expect(response.status).toBe(200);expect(await response.json()).toEqual(value);
 expect(fetch).toHaveBeenCalledTimes(1);expect(fetch.mock.calls[0][1].method).toBe("GET");expect(fetch.mock.calls[0][1].body).toBeUndefined();
});
it("retires both independent point tariffs and every old per-purpose write URL",async()=>{const fetch=vi.fn();vi.stubGlobal("fetch",fetch);for(const body of [{...input,pointsPerImage:"10"},{...input,inputPoints:"2"},{...input,selection:{...selection,price:{rate:1}}}])expect((await proxyModelRoutePricing(request(body),"token","maintainer")).status).toBe(400);expect((await proxyModelRoutePricing(request(input,{},"/image/imageagent.generation/publish"),"token","maintainer")).status).toBe(400);expect(fetch).not.toHaveBeenCalled()});
it("rejects changed user, organization, cross-origin and duplicate JSON before forwarding",async()=>{const fetch=vi.fn();vi.stubGlobal("fetch",fetch);for(const extra of [{"X-Expected-User-ID":"other"},{"X-Expected-Organization-ID":"other"}] as Record<string,string>[])expect((await proxyModelRoutePricing(request(input,extra),"token","maintainer")).status).toBe(409);expect((await proxyModelRoutePricing(request(input,{Origin:"https://other.test"}),"token","maintainer")).status).toBe(403);const duplicate=new Request(request(),{body:JSON.stringify(input).replace('"expectedRevision":"NONE"','"expectedRevision":"NONE","expectedRevision":"NONE"')});expect((await proxyModelRoutePricing(duplicate,"token","maintainer")).status).toBe(400);expect(fetch).not.toHaveBeenCalled()});
it("forwards the complete enterprise selection with its original key and verified organization",async()=>{const fetch=vi.fn().mockResolvedValue(Response.json(receipt()));vi.stubGlobal("fetch",fetch);const result=await proxyModelRoutePricing(request(),"token","maintainer");expect(result.status).toBe(200);expect(fetch.mock.calls[0][0]).toBe("http://localhost:9000/api/v1/model-route-pricing/enterprise/publish");const headers=new Headers(fetch.mock.calls[0][1].headers);expect(headers.get("Authorization")).toBe("Bearer token");expect(headers.get("Idempotency-Key")).toBe("original");expect(headers.get("X-Requested-Organization-ID")).toBe("org-a");expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual(input)});
it("does not confirm a receipt for another organization, actor, key, parent or model choice",async()=>{for(const change of [r=>{r.receipt.scope.organizationId="other"},r=>{r.receipt.actorId="other"},r=>{r.receipt.key="other"},r=>{r.receipt.parent="other"},r=>{r.receipt.payload.sharedModels={...selection,image:{id:"different",version:"v1"}}}] as ((r:ReturnType<typeof receipt>)=>void)[]){const value=receipt();change(value);vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(value)));const response=await proxyModelRoutePricing(request(),"token","maintainer");expect(await response.json()).toEqual({code:"OUTCOME_UNKNOWN"})}});
it("keeps dispatch failures uncertain and preserves a definite pre-dispatch rejection",async()=>{vi.stubGlobal("fetch",vi.fn().mockRejectedValue(new Error("ack lost")));expect(await(await proxyModelRoutePricing(request(),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code:"NEEDS_CONFIGURATION"},{status:409})));expect((await proxyModelRoutePricing(request(),"token","maintainer")).status).toBe(409)});
it.each([[401,"AUTHENTICATION_REQUIRED"],[403,"PERMISSION_DENIED"],[403,"ORGANIZATION_ACCESS_REVOKED"],[409,"ORGANIZATION_SELECTION_REQUIRED"]] as const)("preserves a proved initial middleware rejection %s/%s without leaking metadata",async(status,code)=>{vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code,message:"private diagnostic",requestId:"private-request",fieldErrors:[]},{status})));const response=await proxyModelRoutePricing(request(),"token","maintainer");expect(response.status).toBe(status);expect(await response.json()).toEqual({code})});
it("keeps mismatched or malformed denials and every server failure uncertain",async()=>{for(const[status,payload]of [[401,{code:"PERMISSION_DENIED",message:"mismatch",requestId:"r",fieldErrors:[]}],[403,{code:"PERMISSION_DENIED",message:"missing fields"}],[403,{code:"ARBITRARY_REJECTION"}],[503,{code:"PERMISSION_DENIED",message:"wrong status",requestId:"r",fieldErrors:[]}]] as const){vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(payload,{status})));expect(await(await proxyModelRoutePricing(request(),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"})}});
it("rejects mixed-unit selections without querying the backend",async()=>{const fetch=vi.fn();vi.stubGlobal("fetch",fetch);expect((await proxyModelRoutePricing(request({...input,selection:{...selection,unitVersion:"whole-point"}}),"token","maintainer")).status).toBe(400);expect(fetch).not.toHaveBeenCalled()});

it("verifies official price receipts after exact timestamp normalization without losing fractions",async()=>{
 const price={id:"mini",region:"global",serviceType:"standard-sync",provider:"openai",channel:"openai-direct",model:"synthetic-mini",currency:"CNY",usageVersion:"openai-text-v1",rates:{inputText:1,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:1,outputImage:0,outputImagePerItem:0},sourceUrl:"https://developers.openai.com/api/docs/pricing",verifiedAt:"2026-11-03T08:00:00.000+08:00",effectiveFrom:"2026-11-03T08:00:00.123456789+08:00",effectiveUntil:"2026-11-04T08:00:00+08:00"};
 const body={expectedRevision:"NONE",prices:[price],fx:[]};const value=receipt();const stored={...price,version:"price-version",verifiedAt:"2026-11-03T00:00:00Z",effectiveFrom:"2026-11-03T00:00:00.123456789Z",effectiveUntil:"2026-11-04T00:00:00Z",rates:{...price.rates,outputImagePerItem:undefined}};
 const result={receipt:{...value.receipt,scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:[stored],fx:[]}}}};
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(result)));expect((await proxyModelRoutePricing(request(body,{},"/platform-prices/publish"),"token","maintainer")).status).toBe(200);
 result.receipt.payload.platformPrices.prices[0].rates.outputText=2;vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(result)));expect(await(await proxyModelRoutePricing(request(body,{},"/platform-prices/publish"),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
});
it("rejects price timestamps beyond persisted nanosecond precision before forwarding",async()=>{const price={id:"mini",region:"global",serviceType:"standard-sync",provider:"openai",channel:"openai-direct",model:"synthetic-mini",currency:"CNY",usageVersion:"openai-text-v1",rates:{inputText:1,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:1,outputImage:0},sourceUrl:"https://developers.openai.com/api/docs/pricing",verifiedAt:"2026-11-03T00:00:00Z",effectiveFrom:"2026-11-03T00:00:00Z",effectiveUntil:"2026-11-04T00:00:00Z"};for(const field of ["verifiedAt","effectiveFrom","effectiveUntil"]){const fetch=vi.fn();vi.stubGlobal("fetch",fetch);const input={expectedRevision:"NONE",prices:[{...price,[field]:"2026-11-03T00:00:00.1234567891Z"}],fx:[]};expect((await proxyModelRoutePricing(request(input,{},"/platform-prices/publish"),"token","maintainer")).status).toBe(400);expect(fetch).not.toHaveBeenCalled()}});

const queryPath="/connections/shared/model-query";
const queryInput={expectedMemberId:"member-a",expectedRevision:"2",reference:{id:"mini",version:"v1"}};
const queryResult={organizationId:"org-a",actorId:"maintainer",memberId:"member-a",connectionId:"shared",expectedRevision:"2",reference:queryInput.reference,result:{model:"gpt-5.4-mini-2026-03-17",status:"found",checkedAt:"2026-11-17T00:00:00Z"}};
it("forwards only an explicit same-origin model query and rejects forged inputs and stale replies",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json(queryResult));vi.stubGlobal("fetch",fetch);
 for(const method of ["GET","HEAD"])expect((await proxyModelRoutePricing(request(undefined,{},queryPath,method),"token","maintainer")).status).toBe(400);
 expect((await proxyModelRoutePricing(request(queryInput,{Origin:"https://other.test"},queryPath),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request(queryInput,{"sec-fetch-site":"cross-site"},queryPath),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request(queryInput,{purpose:"prefetch"},queryPath),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request({...queryInput,project:"other"},{},queryPath),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 const response=await proxyModelRoutePricing(request(queryInput,{"OpenAI-Project":"forged"},queryPath),"token","maintainer");
 expect(response.status).toBe(200);
 expect(response.headers.get("Cache-Control")).toContain("no-store");
 expect(fetch).toHaveBeenCalledTimes(1);
 const [upstream,init]=fetch.mock.calls[0];
 expect(upstream).toBe("http://localhost:9000/api/v1/model-route-pricing"+queryPath);
 expect(new Headers(init.headers).has("OpenAI-Project")).toBe(false);
 expect(JSON.parse(init.body)).toEqual(queryInput);
 for(const change of [{memberId:"other"},{expectedRevision:"3"},{result:{...queryResult.result,body:"unsafe vendor response"}}]){
  fetch.mockResolvedValue(Response.json({...queryResult,...change}));
  const stale=await proxyModelRoutePricing(request(queryInput,{},queryPath),"token","maintainer");
  expect(stale.status).toBe(502);expect(await stale.json()).toEqual({code:"UNAVAILABLE"});
 }
});

it("forwards only an explicit same-origin public search and binds its reply to the original request", async () => {
 const conversationId="00000000-0000-4000-8000-000000000003", key="00000000-0000-4000-8000-000000000004";
 const path="/search/chat/"+conversationId;
 const input={query:"public policy",preview:"a".repeat(64),expectedMemberId:"member"};
 const fetch=vi.fn();
 vi.stubGlobal("fetch",fetch);
 expect((await proxyModelRoutePricing(request(input,{origin:"https://other.test"},path),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request(input,{"Sec-Purpose":"prefetch"},path),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request({...input,history:["private"]},{},path),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 const receipt={key,query:input.query,source:"platform",status:"complete",startedAt:"2026-11-19T00:00:00Z",usage:1};
 const envelope={organizationId:"org-a",actorId:"maintainer",memberId:"member",conversationId};
 const response={...envelope,result:{receipt,results:[{title:"Rule",url:"https://example.org/rule",snippet:"snippet"}]}};
 fetch.mockResolvedValueOnce(Response.json(response));
 const result=await proxyModelRoutePricing(request(input,{"Idempotency-Key":key},path),"token","maintainer");
 expect(result.status).toBe(200);
 expect(result.headers.get("Cache-Control")).toContain("no-store");
 expect(fetch.mock.calls[0][0]).toBe("http://localhost:9000/api/v1/workbench/chat/conversations/"+conversationId+"/public-search");
 fetch.mockResolvedValueOnce(Response.json({...response,organizationId:"org-b"}));
 expect(await (await proxyModelRoutePricing(request(input,{"Idempotency-Key":key},path),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json({...envelope,result:receipt}));
 const read=await proxyModelRoutePricing(request(undefined,{},path+"/"+key,"GET"),"token","maintainer");
 expect(read.status).toBe(200);
 expect(fetch.mock.calls[2][1].body).toBeUndefined();
 expect(await read.text()).not.toContain("snippet");
});

it("negotiates the follow-up generation quote only for opted-in content requests",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/bailian-selling-points-content-verification";
 const header="X-Project-Selling-Points-Verification-Version";
 const verificationReference="ai.models.platform-bailian-verification."+"b".repeat(64);
 const previousReference="ai.models.platform-bailian-verification."+"a".repeat(64);
 const current={connectionId,mode:"project-selling-points-content",verificationReference,status:"not-started",
  quote:{priceId:"price",priceVersion:"version",maximumOutputTokens:96,maximumReferenceCostMicros:18240}};
 const followUp={...current,quote:{...current.quote,verificationVersion:2},
  previousAttempt:{verificationReference:previousReference,status:"unconfirmed"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");

 for(const invalid of ["","1","2, 2"]){
  expect((await proxy(request(undefined,{[header]:invalid},path,"GET"))).status).toBe(400);
 }
 expect((await proxy(request(undefined,{[header]:"2"},path.replace("content","plan"),"GET"))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();

 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",result:followUp}));
 expect((await proxy(request(undefined,{},path,"GET"))).status).toBe(502);
 expect(new Headers(fetch.mock.calls.at(-1)?.[1].headers).has(header)).toBe(false);
 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",result:followUp}));
 const newer=await proxy(request(undefined,{[header]:"2"},path,"GET"));
 expect(newer.status).toBe(200);
 expect((await newer.json()).result).toEqual(followUp);
 expect(new Headers(fetch.mock.calls.at(-1)?.[1].headers).get(header)).toBe("2");

 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",result:current}));
 const older=await proxy(request(undefined,{[header]:"2"},path,"GET"));
 expect(older.status).toBe(200);
 expect((await older.json()).result.quote.verificationVersion).toBeUndefined();

 const body={expectedMemberId:"member",credentialRevision:"1",verificationReference};
 const result={...followUp,status:"verified",evidence:{revision:"receipt-v2",
  probeVersion:"qwen4-max-responses-project-selling-points-content-v2",schemaSha256:"1".repeat(64)}};
 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",actorId:"maintainer",requestKey:"original",result}));
 const confirmed=await proxy(request(body,{[header]:"2"},path));
 expect(confirmed.status).toBe(200);
 expect((await confirmed.json()).result).toEqual(result);
 expect(new Headers(fetch.mock.calls.at(-1)?.[1].headers).get(header)).toBe("2");
});

it("requires an explicit reset and validates the returned image purpose",async()=>{
 const path="/enterprise/image-purpose-choices/select";
 const purpose="product.image.planning";
 const command={purpose,expectedRevision:"r1",reference:null,clear:true,expectedMemberId:"member"};
 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"r2",purpose,reference:null};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 expect((await proxyModelRoutePricing(request({...command,clear:undefined},{},path),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json({...receipt,purpose:"product.image.single-fill"}));
 expect(await (await proxyModelRoutePricing(request(command,{},path),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect((await proxyModelRoutePricing(request(command,{},path),"token","maintainer")).status).toBe(200);
});

const purposeApproval = {
 enabled: true, organizationId: "org-a", operation: "aiworkbench_store_route", capability: "decision",
 model: "decision-model", region: "cn-beijing", adapter: "bailian-systemone", usageVersion: "bailian-systemone-input-v1",
 connectionId: "uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1", credentialVersion: "channel-credential-v1:"+"a".repeat(64),
 endpointDigest: "b".repeat(64), account: "beijing-payer", priceId: "beijing-systemone", priceVersion: "published-price-v1",
 validUntil: "2027-01-01T00:00:00Z",
};
const purposePath = "/platform-store-route-choice";
const purposeVersion = "c".repeat(64);

it("forwards the original authenticated purpose approval, then verifies the original receipt key", async () => {
 const fetch = vi.fn();
 vi.stubGlobal("fetch", fetch);
 const input = {expectedRevision:"NONE",expectedMemberId:"member",expectedTargetVersion:purposeVersion,enabled:true};
 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",revision:"NONE",result:{enabled:false,validUntil:"0001-01-01T00:00:00Z"},
  target:{version:purposeVersion,approval:purposeApproval}}));
 const current = await proxyModelRoutePricing(request(undefined,{},purposePath,"GET"),"token","maintainer");
 expect(current.status).toBe(200);
 expect((await current.json()).target.approval.organizationId).toBe("org-a");

 const response = {organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"approval-v1",targetVersion:purposeVersion,result:purposeApproval};
 fetch.mockResolvedValueOnce(Response.json({...response,targetVersion:"d".repeat(64)}));
 const mismatched = await proxyModelRoutePricing(request(input,{},purposePath+"/publish"),"token","maintainer");
 expect(await mismatched.json()).toEqual({code:"OUTCOME_UNKNOWN"});

 fetch.mockResolvedValueOnce(Response.json(response));
 const published = await proxyModelRoutePricing(request(input,{},purposePath+"/publish"),"token","maintainer");
 expect(published.status).toBe(200);
 expect(fetch.mock.calls[2][0]).toBe("http://localhost:9000/api/v1/model-route-pricing"+purposePath+"/publish");
 expect(new Headers(fetch.mock.calls[2][1].headers).get("Authorization")).toBe("Bearer token");
 expect(new Headers(fetch.mock.calls[2][1].headers).get("Idempotency-Key")).toBe("original");
 expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual(input);

 fetch.mockResolvedValueOnce(Response.json({...response,actorId:"wrong-actor"}));
 expect((await proxyModelRoutePricing(request(undefined,{},purposePath+"/receipts/original","GET"),"token","maintainer")).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json(response));
 const receipt = await proxyModelRoutePricing(request(undefined,{},purposePath+"/receipts/original","GET"),"token","maintainer");
 expect(await receipt.json()).toEqual(response);
});

it("rejects untrusted purpose approval writes before they reach the native owner", async () => {
 const fetch = vi.fn();
 vi.stubGlobal("fetch", fetch);
 const post = purposePath+"/publish";
 const input = {expectedRevision:"NONE",expectedMemberId:"member",expectedTargetVersion:purposeVersion,enabled:true};
 expect((await proxyModelRoutePricing(request(input,{Origin:"https://other.test"},post),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request(input,{purpose:"prefetch"},post),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request({...input,organizationId:"other-org"},{},post),"token","maintainer")).status).toBe(400);
 expect((await proxyModelRoutePricing(request({...input,expectedTargetVersion:undefined},{},post),"token","maintainer")).status).toBe(400);
 expect((await proxyModelRoutePricing(request({...input,enabled:false},{},post),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
});

it("withdraws only the confirmed approval and reads the original withdrawal receipt", async () => {
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const post=purposePath+"/publish";
 const input={expectedRevision:"approval-v1",expectedMemberId:"member",enabled:false};
 const response={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"withdrawal-v1",
  parentRevision:input.expectedRevision,result:{enabled:false,validUntil:"0001-01-01T00:00:00Z"}};
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");
 expect((await proxy(request(input,{Origin:"https://other.test"},post))).status).toBe(403);
 expect((await proxy(request(input,{purpose:"prefetch"},post))).status).toBe(403);
 expect((await proxy(request({...input,expectedRevision:"NONE"},{},post))).status).toBe(400);
 expect((await proxy(request({...input,expectedTargetVersion:purposeVersion},{},post))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json({...response,parentRevision:"another-approval"}));
 expect(await (await proxy(request(input,{},post))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json({organizationId:response.organizationId,actorId:response.actorId,
  requestKey:response.requestKey,revision:"approval-v2",targetVersion:purposeVersion,result:purposeApproval}));
 expect(await (await proxy(request(input,{},post))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(response));
 expect((await proxy(request(input,{},post))).status).toBe(200);
 expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual(input);
 expect(new Headers(fetch.mock.calls[2][1].headers).get("Idempotency-Key")).toBe("original");
 fetch.mockResolvedValueOnce(Response.json(response));
 expect(await (await proxy(request(undefined,{},purposePath+"/receipts/original","GET"))).json()).toEqual(response);
});

it("projects and binds acquisition title approval receipts without exposing credentials or payment policy", async () => {
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const path="/platform-acquisition-title",version="a".repeat(64);
 const nativeApproval={
  enabled:true,organizationId:"approved-enterprise",operation:"product.content.decision",contextKind:"acquisition",
  targetLanguage:"en-US",titleOnly:true,validUntil:"2027-01-01T00:00:00Z",
  profile:{ProviderID:"bailian",ModelID:"qwen4-max",AdapterPolicyVersion:"bailian-responses-native-title-v1",
   CredentialVersion:"unused-credential",EndpointIdentityDigest:"unused-endpoint",OfficialTariff:{priceVersion:"title-price"}},
  sendPolicy:{account:"unused-payer"},
 };
 const summary={enabled:true,organizationId:nativeApproval.organizationId,validUntil:nativeApproval.validUntil,priceVersion:"title-price"};
 const inactive={enabled:false,organizationId:""};
 const confirmed={expectedRevision:"NONE",expectedMemberId:"member",enabled:true,expectedTargetVersion:version};
 const origin={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"title-revision"};
 const receipt={...origin,targetVersion:version,result:nativeApproval};
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");

 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",revision:"NONE",
  result:{...inactive,profile:{},sendPolicy:{}},target:{version,approval:nativeApproval}}));
 expect(await (await proxy(request(undefined,{},path,"GET"))).json()).toEqual({
  organizationId:"org-a",revision:"NONE",result:inactive,target:{version,approval:summary},
 });
 expect((await proxy(request(confirmed,{Origin:"https://other.test"},path+"/publish"))).status).toBe(403);
 expect((await proxy(request(confirmed,{purpose:"prefetch"},path+"/publish"))).status).toBe(403);
 expect((await proxy(request({...confirmed,profile:nativeApproval}, {},path+"/publish"))).status).toBe(400);
 expect(fetch).toHaveBeenCalledTimes(1);

 fetch.mockResolvedValueOnce(Response.json({code:"NEEDS_CONFIGURATION"},{status:409}));
 const refused=await proxy(request(confirmed,{},path+"/publish"));
 expect(refused.status).toBe(409);
 expect(await refused.json()).toEqual({code:"NEEDS_CONFIGURATION"});
 fetch.mockResolvedValueOnce(Response.json({...receipt,targetVersion:"b".repeat(64)}));
 expect(await (await proxy(request(confirmed,{},path+"/publish"))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await proxy(request(confirmed,{},path+"/publish"))).json()).toEqual({...receipt,result:summary});

 fetch.mockResolvedValueOnce(Response.json({...receipt,actorId:"another-actor"}));
 expect((await proxy(request(undefined,{},path+"/receipts/original","GET"))).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json({...receipt,requestKey:"another-key"}));
 expect((await proxy(request(undefined,{},path+"/receipts/original","GET"))).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json({...receipt,organizationId:"other-org"}));
 expect((await proxy(request(undefined,{},path+"/receipts/original","GET"))).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await proxy(request(undefined,{},path+"/receipts/original","GET"))).json()).toEqual({...receipt,result:summary});

 const withdrawal={expectedRevision:"title-revision",expectedMemberId:"member",enabled:false};
 const withdrawn={...origin,revision:"title-withdrawn",parentRevision:"title-revision",result:{enabled:false,organizationId:"approved-enterprise"}};
 fetch.mockResolvedValueOnce(Response.json({...withdrawn,parentRevision:"different-title"}));
 expect(await (await proxy(request(withdrawal,{},path+"/publish"))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(withdrawn));
 expect(await (await proxy(request(withdrawal,{},path+"/publish"))).json()).toEqual(withdrawn);
});

it("binds a model choice receipt to its purpose and reference",async()=>{
 const path="/enterprise/model-purposes/select",purpose="product.content.combined";
 const reference={id:"model",version:"v1"};
 const input={expectedMemberId:"member",expectedRevision:"r1",purpose,reference,quote:"quote"};
 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"r2",purpose,reference};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const submit=(body:unknown)=>proxyModelRoutePricing(request(body,{},path),"token","maintainer");
 for(const bad of [{...input,purpose:"product.content.decision"},{...input,quote:undefined},{...input,reference:null}])
  expect((await submit(bad)).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 for(const mismatch of [{purpose:"product.content.title"},{reference:null},{organizationId:"org-b"},{actorId:"another"}]){
  fetch.mockResolvedValueOnce(Response.json({...receipt,...mismatch}));
  expect(await (await submit(input)).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect((await submit(input)).status).toBe(200);
});

it.each(["managed-channels","platform-channels"])("restricts %s provider reads to the same session, member and saved connection",async family=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",path="/"+family+"/"+connectionId+"/model-directory";
 const input={expectedMemberId:"member",expectedRevision:"3"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const read=(extra={},headers={})=>proxyModelRoutePricing(request({...input,...extra},headers,path),"token","maintainer");
 expect((await read({apiKey:"no"})).status).toBe(400);
 expect((await read({},{Origin:"https://untrusted.test"})).status).toBe(403);
 expect((await read({},{purpose:"prefetch"})).status).toBe(403);
 expect(fetch).not.toHaveBeenCalled();
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:"member",connectionId,expectedRevision:"3",
  result:{status:"listed",models:["Model.A","Model.a"],checkedAt:new Date().toISOString()}};
 for(const bad of [{...reply,memberId:"other"},{...reply,expectedRevision:"4"},{...reply,result:{...reply.result,models:["<unsafe>"]}}]){
  fetch.mockResolvedValueOnce(Response.json(bad));expect((await read()).ok).toBe(false);
 }
 fetch.mockResolvedValueOnce(Response.json(reply));expect(await (await read()).json()).toEqual(reply);
 expect(fetch).toHaveBeenCalledTimes(4);
 expect(new Headers(fetch.mock.calls[3][1].headers).has("Idempotency-Key")).toBe(false);
});

it("preserves the stopped search message only on current settings reads",async()=>{
 const fetch=vi.fn().mockImplementation(async()=>Response.json({code:"SEARCH_NOT_ENABLED"},{status:503}));
 vi.stubGlobal("fetch",fetch);
 const run=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");
 for(const path of ["/search/enterprise","/search/owned-key","/search/platform","/search/platform-key"]){
  const disabled=await run(request(undefined,{},path,"GET"));
  expect(disabled.status).toBe(503);
  expect(await disabled.json()).toEqual({code:"SEARCH_NOT_ENABLED"});
 }
 expect(await (await run(request(undefined,{},"/enterprise","GET"))).json()).toEqual({code:"UNAVAILABLE"});
 const original=await run(request(undefined,{},"/search/enterprise/receipts/ba3c2838-63fa-4d2b-a454-e4079a3dfb7f","GET"));
 expect(await original.json()).toEqual({code:"UNAVAILABLE"});
 const write=await run(request({revision:0,source:"owned",expectedMemberId:"member"},{},"/search/enterprise"));
 expect(await write.json()).toEqual({code:"OUTCOME_UNKNOWN"});
});

it("keeps the platform list readable with the backend rename handler installed",async()=>{
 const list=JSON.parse(readFileSync("../../internal/app/httpapi/testdata/platform-channels-maintainer.json","utf8"));
 const get=async(payload:unknown)=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(payload)));
  return proxyModelRoutePricing(request(undefined,{"X-Expected-Organization-ID":list.organizationId,Cookie:"shuomi_effective_organization="+list.organizationId},"/platform-channels","GET"),"token","maintainer");
 };
 for(const payload of [list,{...list,canWrite:false}]){
  const reply=await get(payload);
  expect(reply.status).toBe(200);
  expect(await reply.json()).toEqual(payload);
 }
 expect((await get({...list,unexpected:true})).status).toBe(502);
});

it("keeps the enterprise directory reply separate from platform probe and generic mutation replies",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/managed-channels/"+connectionId+"/bailian-model-directory";
 const input={expectedMemberId:"member-a",expectedRevision:"2",page:1};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:input.expectedMemberId,connectionId,expectedRevision:"2",
  result:{status:"listed",page:1,hasMore:false,models:["synthetic-text-draft"]}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=()=>proxyModelRoutePricing(request(input,{},path),"token","maintainer");
 fetch.mockResolvedValueOnce(Response.json(reply));
 const res=await proxy();
 expect(res.status).toBe(200);expect(await res.json()).toEqual(reply);
 expect(new Headers(fetch.mock.calls[0][1].headers).has("Idempotency-Key")).toBe(false);
 for(const mismatch of [{memberId:"other"},{expectedRevision:"3"},{result:{...reply.result,page:2}}]){
  fetch.mockResolvedValueOnce(Response.json({...reply,...mismatch}));
  expect((await proxy()).status).toBe(502);
 }
});
