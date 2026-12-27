import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { proxyCockpit } from "./operations-cockpit-proxy";
beforeEach(() => vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "https://app.test"));
afterEach(() => {vi.unstubAllGlobals();vi.unstubAllEnvs();});
const id = "123e4567-e89b-42d3-a456-426614174000";
const headers = { "X-Expected-User-ID": "actor-a", "X-Expected-Organization-ID": "org-a", Cookie: "shuomi_effective_organization=org-a", Origin: "https://app.test", "Content-Type": "application/json", "Idempotency-Key": id };
it.each([["",""],["shein","US"]])("dispatches single platform/site parameters only for the matrix (%s/%s)",async(platform,region)=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:8085/api/v1");
 const totals={revenue:0,refunds:0,procurement:0,logistics:0,platform:0,advertising:0,other:0,netRevenue:0,netProfit:0,margin:null};
 const fetcher=vi.fn<typeof fetch>(async()=>Response.json({rows:[],total:0,page:1,summary:totals,summaryComplete:false,states:{loss:0,break_even:0,recorded_complete:0,data_incomplete:0},capturedAt:"2026-10-10T01:00:00Z"}));vi.stubGlobal("fetch",fetcher);
 const query=new URLSearchParams({startDate:"2026-10-01",endDate:"2026-10-09",platform,region});
 const response=await proxyCockpit(new Request("https://app.test/api/operations-cockpit/stores?"+query,{headers}),"fixture-token","actor-a");
 expect(response.status).toBe(200);expect(fetcher).toHaveBeenCalledOnce();
 const forwarded=new URL(String(fetcher.mock.calls[0][0]));expect(forwarded.searchParams.get("platform")).toBe(platform);expect(forwarded.searchParams.get("region")).toBe(region);
 fetcher.mockClear();
 for(const path of ["alerts?"+query,"advice?"+query,"stores?"+query+"&platform=other","stores?"+query+"&region=CA"]){
  expect((await proxyCockpit(new Request("https://app.test/api/operations-cockpit/"+path,{headers}),"fixture-token","actor-a")).status).toBe(400);
 }
 expect(fetcher).not.toHaveBeenCalled();
});
it("rejects stale organization and incomplete cost facts before dispatch", async () => {
 const fetcher = vi.fn();vi.stubGlobal("fetch",fetcher);
 const stale = new Request("https://app.test/api/operations-cockpit/capabilities",{headers:{...headers,"X-Expected-Organization-ID":"org-b"}});
 expect((await proxyCockpit(stale,"private-fixture-token","actor-a")).status).toBe(409);
 const body = {id,storeId:id,expectedRevision:"0",fact:{period:{startDate:"2026-10-01",endDate:"2026-10-01"},amounts:{revenue:100},note:""}};
 const partial = new Request("https://app.test/api/operations-cockpit/facts",{method:"POST",headers,body:JSON.stringify(body)});
 expect((await proxyCockpit(partial,"private-fixture-token","actor-a")).status).toBe(400);
 expect(fetcher).not.toHaveBeenCalled();
});
it("keeps an ambiguous mutation unknown when its receipt is mismatched",async()=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:8085/api/v1");
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({commandId:id,operation:"fact_create",id:"123e4567-e89b-42d3-a456-426614174001",revision:"1",committedAt:"2026-10-10T01:00:00Z"})));
 const body={id,storeId:id,expectedRevision:"0",fact:{period:{startDate:"2026-10-01",endDate:"2026-10-01"},amounts:{revenue:100,refunds:0,procurement:0,logistics:0,platform:0,advertising:0,other:0},note:""}};
 const response=await proxyCockpit(new Request("https://app.test/api/operations-cockpit/facts",{method:"POST",headers,body:JSON.stringify(body)}),"private-fixture-token","actor-a");
 expect(await response.json()).toEqual({code:"OUTCOME_UNKNOWN"});
});
it.each([
 ["goal_update","9007199254740993",502],
 ["goal_restore","9007199254740992",502],
 ["goal_restore","9007199254740994",502],
 ["goal_restore","9007199254740993",200],
] as const)("requires the exact action and successor revision on a restore receipt: %s V%s",async(operation,revision,status)=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:8085/api/v1");
 const receipt={commandId:id,operation,id,revision,committedAt:"2026-10-10T01:00:00Z"};
 const fetcher=vi.fn(async()=>Response.json(receipt));
 vi.stubGlobal("fetch",fetcher);
 const body={id,expectedRevision:"9007199254740992",sourceRevision:"2"};
 const request=new Request("https://app.test/api/operations-cockpit/goals/restore",{method:"POST",headers,body:JSON.stringify(body)});
 const result=await proxyCockpit(request,"fixture-token","actor-a");
 expect(result.status).toBe(status);
 expect(await result.json()).toEqual(status===200?receipt:{code:"OUTCOME_UNKNOWN"});
 expect(fetcher).toHaveBeenCalledTimes(1);
});
it("rejects a different fact returned for a detail URL",async()=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:8085/api/v1");
 const wrong="123e4567-e89b-42d3-a456-426614174001";
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({id:wrong,storeId:id,revision:"1",period:{startDate:"2026-10-01",endDate:"2026-10-01"},amounts:{revenue:100,refunds:0,procurement:0,logistics:0,platform:0,advertising:0,other:0},note:"",updatedBy:"actor-a",updatedAt:"2026-10-10T01:00:00Z"})));
 const response=await proxyCockpit(new Request(`https://app.test/api/operations-cockpit/facts/${id}`,{headers}),"fixture-token","actor-a");expect(response.status).toBe(502);
});

const store = {id,name:"授权店铺",platform:"shein",region:"US",status:"active"};
const capabilities = {access:{goalsRead:false,goalsCreate:false,goalsManage:false,storesRead:true,factsWrite:false,alertsRead:false,adviceRead:true},today:"2026-10-10",stores:[store]};
const loadCapabilities = (query: string) => proxyCockpit(new Request("https://app.test/api/operations-cockpit/capabilities"+query,{headers}),"fixture-token","actor-a");
it.each(["?storeId="+id,"?storePage=6"])("reads an explicitly bounded shop directory %s",async query=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:8085/api/v1");
 const reply = query.includes("storePage")?{...capabilities,nextStorePage:7}:capabilities;
 const upstream=vi.fn<typeof fetch>(async()=>Response.json(reply));
 vi.stubGlobal("fetch",upstream);
 expect(await (await loadCapabilities(query)).json()).toEqual(reply);
 expect(String(upstream.mock.calls[0][0])).toMatch("capabilities"+query);
});
it.each(["?storeId=", "?storeId=x", "?storePage=0", "?storePage=01", "?storePage=10001", "?storePage=2&storePage=3", "?storeId="+id+"&storeId="+id, "?storeId="+id+"&storePage=1"])("rejects ambiguous scope %s",async query=>{
 vi.stubGlobal("fetch",vi.fn());
 expect((await loadCapabilities(query)).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
});
it.each([
 ["?storeId="+id,{...capabilities,stores:[]}],
 ["?storeId="+id,{...capabilities,stores:[{...store,id:"123e4567-e89b-42d3-a456-426614174001"}]}],
 ["?storeId="+id,{...capabilities,nextStorePage:2}],
 ["?storePage=1",{...capabilities,stores:[store,store]}],
 ["?storePage=1",{...capabilities,nextStorePage:1}],
 ["",{...capabilities,nextStorePage:2}],
] as const)("rejects wrong directory response %s",async(query,reply)=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:8085/api/v1");
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json(reply)));
 expect((await loadCapabilities(query)).status).toBe(502);
});

it("keeps single-store rule access distinct from store detail and paged picker access",async()=>{
 vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:8085/api/v1");
 const reply={...capabilities,access:{...capabilities.access,storesRead:false,adviceRead:true}};
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json(reply)));
 expect(await (await loadCapabilities("?storeId="+id)).json()).toEqual(reply);
 expect((await loadCapabilities("?storePage=1")).status).toBe(502);
});
