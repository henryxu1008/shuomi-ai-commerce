import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {proxyPOD} from "./pod-proxy";
const id="12752596-6056-4316-9f2f-380c97df9675";
const other="b99c0426-fc19-4375-87f7-460d4b8180be";
const binding={provider:"printify",accountId:id,revision:"1",configured:true,verified:false,testState:"unverified",testGeneration:"0",configOperationId:other};
const empty={provider:"printkk",accountId:"",revision:"0",configured:false,verified:false,testState:"unverified",testGeneration:"0"};
function request(path:string,init:RequestInit={}){return new Request("https://console.example/api/workbench/pod/"+path,{...init,headers:{"X-Expected-User-ID":"user-a","X-Expected-Organization-ID":"org-a",cookie:"shuomi_effective_organization=org-a",...init.headers}})}
beforeEach(()=>{vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","https://api.example/api/v1");vi.stubEnv("LISTINGKIT_SUPPLY_MARKET_ENABLED","true");vi.stubEnv("LISTINGKIT_SDS_POD_ENABLED","false");vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","https://console.example")})
afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs()})
it("separates the supplier catalog from SDS and only returns closed binding metadata",async()=>{
 const fetcher=vi.fn(async()=>Response.json([binding,empty]));vi.stubGlobal("fetch",fetcher);
 let r=await proxyPOD(request("supplier-accounts"),"session-token","user-a");expect(r.status).toBe(200);expect(await r.json()).toEqual([binding,empty]);
 expect(fetcher).toHaveBeenCalledTimes(1);
 r=await proxyPOD(request("templates"),"session-token","user-a");expect(r.status).toBe(503);expect(fetcher).toHaveBeenCalledTimes(1);
 expect((await proxyPOD(request("supplier-catalog/list?provider=printify&provider=printkk"),"session-token","user-a")).status).toBe(400);
 expect((await proxyPOD(request("supplier-accounts",{headers:{"X-Expected-Organization-ID":"org-b"}}),"session-token","user-a")).status).toBe(409);
 expect(fetcher).toHaveBeenCalledTimes(1);
});
it("strictly scopes configure and does not return secret fields or retry unknown writes",async()=>{
 const input={provider:"printify",accountId:"",expectedRevision:"0",operationId:other,action:"save",token:"fixture-secret"};
 const cmd=(key:string)=>request("supplier-accounts/configure",{method:"POST",headers:{Origin:"https://console.example","Content-Type":"application/json","Idempotency-Key":key},body:JSON.stringify(input)});
 const fetcher=vi.fn(async()=>Response.json({...binding,token:"fixture-secret"}));vi.stubGlobal("fetch",fetcher);
 expect((await proxyPOD(cmd(id),"session-token","user-a")).status).toBe(400);expect(fetcher).not.toHaveBeenCalled();
 const r=await proxyPOD(cmd(other),"session-token","user-a");expect(await r.json()).toEqual({code:"OUTCOME_UNKNOWN"});expect(fetcher).toHaveBeenCalledTimes(1);
 fetcher.mockResolvedValueOnce(Response.json(binding));
 expect(await (await proxyPOD(cmd(other),"session-token","user-a")).json()).toEqual(binding);
});
it("matches original provider, revision, enterprise, query and test generation",async()=>{
 const body={connection:{provider:"printify",accountId:id,revision:"1",organizationId:"org-a"},page:1,size:10,total:1,items:[{id:"6",name:"Tee",description:"",brand:"",model:"",categoryName:""}],keyword:"",categoryId:"",productType:""};
 const q="supplier-catalog/list?provider=printify&accountId="+id+"&revision=1&page=1&size=10";
 const fetcher=vi.fn(async()=>Response.json({...body,connection:{...body.connection,organizationId:"org-b"}}));vi.stubGlobal("fetch",fetcher);
 expect((await proxyPOD(request(q),"session-token","user-a")).status).toBe(502);
 fetcher.mockResolvedValueOnce(Response.json(body));expect(await (await proxyPOD(request(q),"session-token","user-a")).json()).toEqual(body);
 const command={provider:"printify",accountId:id,revision:"1",operationId:other,testGeneration:"0"};
 const verified={...binding,verified:true,verifiedAt:"2026-12-25T00:00:00Z",testState:"verified",testOperationId:other,testGeneration:"2"};
 fetcher.mockResolvedValueOnce(Response.json({binding:verified}));
 const r=await proxyPOD(request("supplier-accounts/verify",{method:"POST",headers:{Origin:"https://console.example","Content-Type":"application/json","Idempotency-Key":other},body:JSON.stringify(command)}),"session-token","user-a");
 expect(await r.json()).toEqual({code:"OUTCOME_UNKNOWN"});
});
