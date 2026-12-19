import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {proxyModelRoutePricing} from "./model-route-pricing-proxy";
const id="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="gpt-5.4-mini-2026-03-17",k="d99ae8c4-4bdd-4a1e-8982-0fd533dee128";
const base="https://site.test/api/model-route-pricing/platform-channels/"+id+"/model-settings-draft";
const target={source:"fixed-mini",model},common={...target,originVersion:"ms-origin-514bb271-9a3c-8ac4-baea-23cc7e3008d0",settings:{vision:"deny"}};
const body={...common,expectedMemberId:"member",expectedRevision:"NONE"};
const result={...common,connectionId:id,revision:"route-r"},reply={result,organizationId:"org",actorId:"user",memberId:"member"};
const run=(extra="",payload?:unknown,headers?:Record<string,string>)=>proxyModelRoutePricing(new Request(base+extra,{method:payload?"POST":"GET",headers:{Cookie:"shuomi_effective_organization=org","X-Expected-User-ID":"user","X-Expected-Organization-ID":"org","X-Expected-Member-ID":"member","Content-Type":"application/json","Idempotency-Key":k,Origin:"https://site.test",...headers},body:payload?JSON.stringify(payload):undefined}),"token","user");
beforeEach(()=>{vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","https://site.test");vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:9000/api/v1")});afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs()});
it("uses exact origin/revision and rejects unbound identities, injected fields or misleading acknowledgments",async()=>{
 const f=vi.fn();vi.stubGlobal("fetch",f);
 const query="?"+new URLSearchParams({...target,generation:"fixed-mini-v1",registrationRevision:"1",credentialRevision:"1"});
 for(const [url,input] of [[query+"&model=other",undefined],[query.replace("registrationRevision=1","registrationRevision=0"),undefined],["?model=x",undefined],["/save",{...body,settings:{isVerified:true}}],["/save",{...body,settings:{contextWindow:0}}],["/save",{...body,settings:{reason:"deny",effort:"high"}}]] as const)expect((await run(url,input)).status).toBe(400);
 expect((await run("/save",body,{Origin:"https://wrong.test"})).status).toBe(403);expect((await run("/save",body,{"sec-purpose":"prefetch"})).status).toBe(403);expect(f).not.toHaveBeenCalled();
 f.mockResolvedValueOnce(Response.json(reply));expect(await (await run(query)).json()).toEqual(reply);
 expect(new Headers(f.mock.calls[0][1].headers).get("X-Expected-Member-ID")).toBe("member");
 for(const bad of [{...reply,result:{...result,revision:body.expectedRevision}},{...reply,memberId:"not-me"},{...reply,result:{...result,originVersion:"ms-origin-aaaaaaaa-bbbb-8ccc-9999-000000000000"}},{...reply,result:{...result,settings:{vision:"allow"}}},{...reply,result:{...result,source:"registered-text"}}]){
   f.mockResolvedValueOnce(Response.json({...bad,requestKey:k}));expect(await (await run("/save",body)).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 f.mockResolvedValueOnce(Response.json({...reply,requestKey:k}));expect((await run("/save",body)).status).toBe(200);
 f.mockResolvedValueOnce(Response.json({...reply,requestKey:k}));expect((await run("/receipts/"+k)).status).toBe(200);
 f.mockResolvedValueOnce(Response.json({...reply,requestKey:k,memberId:"wrong"}));expect((await run("/receipts/"+k)).status).toBe(502);
});
