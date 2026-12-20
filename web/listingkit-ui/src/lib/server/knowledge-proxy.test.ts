import {afterEach,expect,it,vi} from "vitest";
import {proxyKnowledge} from "./knowledge-proxy";
import {WORKBENCH_COOKIE_NAME} from "./workbench-proxy";
afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs();});
const headers={"X-Expected-User-ID":"actor","X-Expected-Organization-ID":"org",cookie:WORKBENCH_COOKIE_NAME+"=org",Origin:"http://localhost:3000"};
const id="4841d296-ef14-4c16-8d25-a7667e534feb";
function configure(){vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://127.0.0.1:9000/api/v1");vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost:3000");}
it("rejects stale contexts, unknown paths, duplicate query, and cross-site writes before dispatch",async()=>{
 configure();const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 for(const [path,options,status] of [
 ["knowledge-bases?page=1&page=2",{},400],
 ["knowledge-bases?organizationId=other",{},400],
 ["knowledge-bases",{headers:{...headers,cookie:WORKBENCH_COOKIE_NAME+"=other"}},409],
 ["knowledge-bases",{headers:{...headers,cookie:headers.cookie+"; "+headers.cookie}},409],
 ["knowledge-bases/"+id+"/restore",{method:"POST",headers:{...headers}},400],
 ["knowledge-bases",{method:"POST",headers:{...headers,Origin:"http://foreign.test"}},403],
 ] as const){const request=new Request("http://localhost:3000/api/workbench/"+path,{headers,...options});expect((await proxyKnowledge(request,"server-token","actor")).status).toBe(status);}
 expect(fetch).not.toHaveBeenCalled();
});
it("rejects ambiguous JSON and validates CAS before a business mutation",async()=>{
 configure();const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 for(const [body,cas] of [[`{"name":"a","name":"b"}`,'"1"'],[`{"name":"a","organizationId":"other"}`,'"1"'],[`{"name":"a"}`,"1"],[`{"name":"a"}`,'"01"']]){
 const request=new Request("http://localhost:3000/api/workbench/knowledge-bases/"+id,{method:"PUT",headers:{...headers,"Content-Type":"application/json","Idempotency-Key":id,"If-Match":cas},body});
 expect((await proxyKnowledge(request,"server-token","actor")).status).toBe(400);}
 expect(fetch).not.toHaveBeenCalled();
});
it("uses the server credential and fresh selected organization, strips unapproved response data",async()=>{
 configure();const fetch=vi.fn().mockResolvedValue(Response.json({items:[],pagination:{page:1,pageSize:20,total:0}}));vi.stubGlobal("fetch",fetch);
 const request=new Request("http://localhost:3000/api/workbench/knowledge-bases",{headers:{...headers,Authorization:"Bearer browser-token","X-Requested-Organization-ID":"other"}});
 const response=await proxyKnowledge(request,"server-token","actor");
 expect(response.status).toBe(200);expect(response.headers.get("Cache-Control")).toBe("private, no-store");
 const forwarded=new Headers(fetch.mock.calls[0][1].headers);expect(forwarded.get("Authorization")).toBe("Bearer server-token");expect(forwarded.get("X-Requested-Organization-ID")).toBe("org");expect(forwarded.has("cookie")).toBe(false);
 fetch.mockResolvedValueOnce(Response.json({items:[],pagination:{page:1,pageSize:20,total:0},objectKey:"private"}));
 expect((await proxyKnowledge(new Request(request.url,{headers}),"server-token","actor")).status).toBe(502);
});
it("preserves the idempotency command on an ambiguous upstream mutation",async()=>{
 configure();const fetch=vi.fn().mockRejectedValue(new Error("transport failed"));vi.stubGlobal("fetch",fetch);
 const response=await proxyKnowledge(new Request("http://localhost:3000/api/workbench/knowledge-bases",{method:"POST",headers:{...headers,"Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify({name:"Brand"})}),"server-token","actor");
 expect((await response.json()).code).toBe("OUTCOME_UNKNOWN");expect(new Headers(fetch.mock.calls[0][1].headers).get("Idempotency-Key")).toBe(id);
});
it("admits only the confirmed original and binds continuation to the returned operation", async () => {
 configure();
 const revision = "d6c33a5b-95dd-4a3c-a420-652ec52b5f08";
 const operation = "f5dd72eb-e639-436e-b057-38c713d12ce9";
 const file = { sourceId:id, revisionId:revision, sourceVersion:3, revisionNumber:1, bytes:35, canDelete:false, operationId:operation, state:"DELETE_DISPATCHED" };
 const upstream = vi.fn(async () => Response.json(file,{status:202}));
 vi.stubGlobal("fetch",upstream);
 const path="http://localhost:3000/api/workbench/knowledge-sources/"+id+"/original-file/";
 const send=(suffix:string, extra:Record<string,string>, body?:string) => proxyKnowledge(new Request(path+suffix,{method:"POST",headers:{...headers,...extra},body}),"server-token","actor");
 expect((await send(revision+"/delete",{"Idempotency-Key":id})).status).toBe(400);
 expect((await send(operation+"/continue",{"Idempotency-Key":id})).status).toBe(400);
 expect((await send(revision+"/delete",{"Idempotency-Key":id,"If-Match":'"3"'},"{}")).status).toBe(400);
 expect(upstream).not.toHaveBeenCalled();
 expect((await send(revision+"/delete",{"Idempotency-Key":id,"If-Match":'"3"'})).status).toBe(202);
 expect((await send(operation+"/continue",{"Idempotency-Key":operation})).status).toBe(202);
 upstream.mockResolvedValueOnce(Response.json({...file,operationId:revision},{status:202}));
 const wrong = await send(operation+"/continue",{"Idempotency-Key":operation});
 expect(wrong.status).toBe(502);
 expect((await wrong.json()).code).toBe("OUTCOME_UNKNOWN");
 upstream.mockResolvedValueOnce(Response.json({...file,objectKey:"private"},{status:202}));
 expect((await send(operation+"/continue",{"Idempotency-Key":operation})).status).toBe(502);
});
it("treats post-admission database 503 as unknown so retry retains the original operation",async()=>{
 configure();const fetch=vi.fn().mockResolvedValue(Response.json({code:"KNOWLEDGE_UNAVAILABLE",message:"知识库请求未完成",requestId:"",fieldErrors:[]},{status:503}));vi.stubGlobal("fetch",fetch);
 const request=new Request("http://localhost:3000/api/workbench/knowledge-bases",{method:"POST",headers:{...headers,"Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify({name:"Brand"})});
 const response=await proxyKnowledge(request,"server-token","actor");
 expect((await response.json()).code).toBe("OUTCOME_UNKNOWN");
});

it("restricts the administrator recovery list to the requested base and page", async () => {
 configure();
 const sourceId = "1bddafe7-8df8-4e7a-b396-7eb026e36ab2";
 const file = {sourceId,sourceVersion:2,revisionId:id,revisionNumber:1,bytes:42,operationId:id,state:"FENCED"};
 const page = {knowledgeBaseId:id, items:[file], pagination:{page:2,pageSize:20,total:21}};
 const fetch = vi.fn(async () => Response.json(page));
 vi.stubGlobal("fetch",fetch);
 const request=(query="?page=2&pageSize=20", method="GET", extra={})=>proxyKnowledge(new Request(
  "http://localhost:3000/api/workbench/knowledge-bases/"+id+"/original-files"+query, {method,headers:{...headers,...extra}}),"server-token","actor");
 for(const query of ["?pageSize=101","?organizationId=other","?page=1&page=2"]) expect((await request(query)).status).toBe(400);
 expect((await request("","POST")).status).toBe(400);
 expect((await request("", "GET", {"X-Expected-Organization-ID":"other"})).status).toBe(409);
 expect(fetch).not.toHaveBeenCalled();
 const result=await request();
 expect(result.status).toBe(200);
 expect(await result.json()).toEqual(page);
 expect(result.headers.get("cache-control")).toContain("no-store");
 for(const bad of [{...page,knowledgeBaseId:sourceId},{...page,pagination:{...page.pagination,page:1}},
   {...page,items:[{...file,objectKey:"private"}]}, {...page,items:[{...file,operationId:undefined}]},
   {...page,items:[{...file,canDelete:true}]}]){
  fetch.mockImplementationOnce(async()=>Response.json(bad));
  expect((await request()).status).toBe(502);
 }
 fetch.mockImplementationOnce(async()=>Response.json({code:"PERMISSION_DENIED",message:"",requestId:"",fieldErrors:[]},{status:403}));
 expect((await request()).status).toBe(403);
});

it("binds an upload recovery receipt to the exact base, revision or command and expected actor",async()=>{
 configure();
 const sourceId="4016328f-353f-4ea3-89b2-2bee3b525db6",revisionId="0316328f-353f-4ea3-89b2-2bee3b525db6",key="5016328f-353f-4ea3-89b2-2bee3b525db6";
 const receipt={knowledgeBaseId:id,sourceId,revisionId,key,expectedVersion:3,canRestore:true,name:"资料"};
 const send=(lookup:string,user="actor")=>proxyKnowledge(new Request("http://localhost:3000/api/workbench/knowledge-bases/"+id+"/uploads/"+lookup,{headers}),"token",user);
 const fetch=vi.fn(async()=>Response.json(receipt));vi.stubGlobal("fetch",fetch);
 expect((await send("revision/"+revisionId,"other")).status).toBe(409);
 expect((await send("revision/"+revisionId+"?actor=other")).status).toBe(400);
 expect((await send("disable/"+key)).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 const current=await send("revision/"+revisionId);
 expect(current.status).toBe(200);
 expect(current.headers.get("Cache-Control")).toContain("no-store");
 expect(await current.json()).toEqual(receipt);
 expect((await send("revision_create/"+key)).status).toBe(200);
 for(const wrong of ["revision/"+sourceId,"source_create/"+key,"revision_create/"+sourceId]){
  expect((await send(wrong)).status).toBe(502);
 }
 for(const wrong of [{...receipt,knowledgeBaseId:sourceId},{...receipt,objectKey:"private"},{...receipt,canRestore:false}]){
  fetch.mockResolvedValueOnce(Response.json(wrong));
  expect((await send("revision/"+revisionId)).status).toBe(502);
 }
});
