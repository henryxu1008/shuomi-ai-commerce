import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {proxyPOD} from "./pod-proxy";
const id="12752596-6056-4316-9f2f-380c97df9675";

it("requires the exact start context and request key when receiving a usage-only generation receipt",async()=>{
 const route={BindingID:"generation-11111111-1111-8111-8111-111111111111",RevisionID:"v1"};
 const body={theme:"原创图案",requirements:"水彩",contextId:id,expectedModeRevision:"0",route};
 const start=()=>proxyPOD(request("start",{method:"POST",headers:{Origin:"https://console.example","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify(body)}),"private-token","user-a");
 const runId="00000000-0000-4000-8000-000000000003";
 const receipt={runId,requestKey:id,contextId:id,theme:body.theme,requirements:body.requirements,status:"awaiting_plan_approval",planRevision:1,
  planDigest:"a".repeat(64),quoteDigest:"b".repeat(64),unitVersion:"provider-image-count-v1",points:"0",settledPoints:"0",candidates:[],
  resultDigest:"",confirmationActionId:"",generationAdmitted:false,generationAllowed:true,saveAvailable:false,saved:null,mode:"default",
  modeRevision:"0",template:{templateId:id,revision:"1"},block:null,pendingCommand:null,recoverableEffects:[]};
 const fetcher=vi.fn();vi.stubGlobal("fetch",fetcher);
 fetcher.mockResolvedValueOnce(Response.json(receipt));
 expect((await start()).status).toBe(200);
 for(const wrong of [{contextId:runId},{requestKey:runId},{points:"1"}]){
  fetcher.mockResolvedValueOnce(Response.json({...receipt,...wrong}));
  expect(await (await start()).json()).toMatchObject({code:"OUTCOME_UNKNOWN"});
 }
});

it("rejects editing bindings at the artwork endpoint",async()=>{
 const route={BindingID:"generation-11111111-1111-8111-8111-111111111111",RevisionID:"v1"};
 const option={model:"future",channelName:"百炼",ability:"generation",provider:"bailian",quality:"auto",resolution:"1024x1024",
  points:"0",unitVersion:"provider-image-count-v1",route};
 const fetcher=vi.fn();vi.stubGlobal("fetch",fetcher);
 const read=()=>proxyPOD(request("model-options"),"private-token","user-a");
 fetcher.mockResolvedValueOnce(Response.json({defaultAvailable:false,options:[option]}));
 expect((await read()).status).toBe(200);
 for(const bad of [{ability:"editing"},{credential:"secret"},{points:"1"},{route:{...route,BindingID:route.BindingID.replace("generation","editing")}}]){
  fetcher.mockResolvedValueOnce(Response.json({defaultAvailable:false,options:[{...option,...bad}]}));
  expect((await read()).status).toBe(502);
 }
 const body={theme:"原创图案",requirements:"水彩",contextId:id,expectedModeRevision:"0",route:{...route,BindingID:route.BindingID.replace("generation","editing")}};
 const r=await proxyPOD(request("start",{method:"POST",headers:{Origin:"https://console.example","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify(body)}),"private-token","user-a");
 expect(r.status).toBe(400);
 expect(fetcher).toHaveBeenCalledTimes(5);
});
function request(path:string,init:RequestInit={}){return new Request("https://console.example/api/workbench/pod-artwork/"+path,{...init,headers:{"X-Expected-User-ID":"user-a","X-Expected-Organization-ID":"org-a",cookie:"shuomi_effective_organization=org-a",...init.headers}})}
beforeEach(()=>{vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","https://api.example/api/v1");vi.stubEnv("LISTINGKIT_SDS_POD_ENABLED","false");vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","https://console.example")});afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs()});
it("creative generation has its own start path and is not blocked by absent SDS; tenant drift and provider fields are rejected",async()=>{
 const fetcher=vi.fn(async(_url:RequestInfo|URL,_init?:RequestInit)=>Response.json({code:"IMAGE_AGENT_DISABLED"},{status:409}));vi.stubGlobal("fetch",fetcher);
 const body={theme:"原创狐狸",requirements:"水彩",contextId:id,expectedModeRevision:"0"};const write={method:"POST",headers:{Origin:"https://console.example","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify(body)};
 expect((await proxyPOD(request("start",write),"private-token","user-a")).status).toBe(409);expect(fetcher.mock.calls[0]?.[0]).toBe("https://api.example/api/v1/workbench/pod-artwork/start");
 fetcher.mockClear();expect((await proxyPOD(request("start",{...write,body:JSON.stringify({...body,provider:"other"})}),"private-token","user-a")).status).toBe(400);expect((await proxyPOD(request("runs/"+id,{headers:{"X-Expected-Organization-ID":"other"}}),"private-token","user-a")).status).toBe(409);expect(fetcher).not.toHaveBeenCalled();
});
it("rejects the retired confirmation route",async()=>{const fetcher=vi.fn();vi.stubGlobal("fetch",fetcher);const r=await proxyPOD(request("runs/"+id+"/confirm",{method:"POST",headers:{Origin:"https://console.example","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify({planRevision:1})}),"private-token","user-a");expect(r.status).toBe(400);expect(fetcher).not.toHaveBeenCalled()});
