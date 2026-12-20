import {afterEach,expect,it,vi} from "vitest";
import {proxySkill} from "./skill-proxy";
afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs()});
const info={available:true,canCreate:true,canInstallOfficial:false,reason:""};
it("personal reads ignore selected organization and never forward browser authority",async()=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://service.test/api/v1");
 const fetch=vi.fn().mockResolvedValue(Response.json(info));vi.stubGlobal("fetch",fetch);
 const r=await proxySkill(new Request("http://app.test/api/workbench/skills/personal/info",{headers:{"X-Expected-User-ID":"alice","X-Expected-Organization-ID":"spoof","X-User-ID":"bob"}}),"token","alice");
 expect(r.status).toBe(200);const h=new Headers(fetch.mock.calls[0][1].headers);expect(h.has("X-Requested-Organization-ID")).toBe(false);expect(h.has("X-User-ID")).toBe(false);
});
it("blocks identity and organization changes before dispatch",async()=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 let r=await proxySkill(new Request("http://app.test/api/workbench/skills/personal/info",{headers:{"X-Expected-User-ID":"bob"}}),"token","alice");expect(r.status).toBe(409);
 r=await proxySkill(new Request("http://app.test/api/workbench/skills/organization/info",{headers:{"X-Expected-User-ID":"alice","X-Expected-Organization-ID":"org"}}),"token","alice");expect(r.status).toBe(409);expect(fetch).not.toHaveBeenCalled();
});
it("rejects owner injection and unsafe paths before dispatch",async()=>{

 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://app.test");
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const r=await proxySkill(new Request("http://app.test/api/workbench/skills/personal",{method:"POST",headers:{"X-Expected-User-ID":"alice",Origin:"http://app.test","Content-Type":"application/json","Idempotency-Key":"11111111-1111-4111-8111-111111111111"},body:JSON.stringify({files:[{path:"SKILL.md",text:"test"}],allowCopy:false,allowExport:false,owner:{id:"bob"}})}),"token","alice");expect(r.status).toBe(400);expect(fetch).not.toHaveBeenCalled();
});

it("forwards only the empty official install command and validates the server release receipt",async()=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://service.test/api/v1");vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://app.test");
 const fetch=vi.fn().mockResolvedValue(Response.json({installed:[],existing:[]}));vi.stubGlobal("fetch",fetch);
 const request=(body:unknown)=>new Request("http://app.test/api/workbench/skills/official/install",{method:"POST",headers:{"X-Expected-User-ID":"alice",Origin:"http://app.test","Content-Type":"application/json","Idempotency-Key":"11111111-1111-4111-8111-111111111111"},body:JSON.stringify(body)});
 const r=await proxySkill(request({}),"token","alice");expect(r.status).toBe(200);expect(fetch).toHaveBeenCalledTimes(1);
 expect((await proxySkill(request({files:[],owner:"PLATFORM"}),"token","alice")).status).toBe(400);expect(fetch).toHaveBeenCalledTimes(1);
});

it.each(["candidates","image-candidates"])("forwards only a complete, scoped %s selection and rejects mismatched metadata", async (path) => {
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://service.test/api/v1");
 const id="11111111-1111-4111-8111-111111111111",digest="c".repeat(64),time="2026-10-11T00:00:00Z";
 const item={skill:{id,owner:{kind:"PLATFORM",id:"official"},creator:"alice",headVersion:3,revision:3,createdAt:time,updatedAt:time},version:2,state:"ENABLED",visibility:"SHARED",allowCopy:false,allowExport:false,createdAt:time,
  package:{name:"method",description:"整理",target:path==="candidates"?"product-title":"product-image",digest,files:null}};
 const url="/workbench/skills/organization/"+path,query="?skillId="+id+"&version=2&digest="+digest;
 const get=(suffix:string)=>proxySkill(new Request("http://app.test/api"+url+suffix,{headers:{"X-Expected-User-ID":"alice","X-Expected-Organization-ID":"org-a",cookie:"shuomi_effective_organization=org-a"}}),"token","alice");
 const fetch=vi.fn().mockResolvedValueOnce(Response.json({items:[item]})).mockResolvedValueOnce(Response.json({items:[]}));vi.stubGlobal("fetch",fetch);
 for(const bad of ["?version=2","?skillId="+id+"&version=2",query+"&digest="+digest,query.replace("=2","=02"),query+"&owner=official",query.slice(0,-1)]){
  expect((await get(bad)).status).toBe(400);
 }
 expect(fetch).not.toHaveBeenCalled();
 expect((await get(query)).status).toBe(200);
 expect(fetch.mock.calls[0][0]).toBe("http://service.test/api/v1"+url+query);
 expect(new Headers(fetch.mock.calls[0][1].headers).get("X-Requested-Organization-ID")).toBe("org-a");
 expect((await get("")).status).toBe(200);
 for(const items of [[{...item,version:3}],[{...item,package:{...item.package,digest:"d".repeat(64)}}],[item,item],[{...item,visibility:"PRIVATE"}]]){
  fetch.mockResolvedValueOnce(Response.json({items}));
  expect((await get(query)).status).toBe(503);
 }
});
