import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { readCockpitMetrics } from "@/lib/api/cockpit-metrics";
import { listingMetrics, taskMetrics, submissionOverviewMetrics, publicationMetrics } from "@/lib/contracts/cockpit-metrics";
import { buildWorkbenchBrowserResponse, buildWorkbenchUpstreamRequest } from "./workbench-proxy";

const store = "550e8400-e29b-41d4-a716-446655440000";
const second = "550e8400-e29b-41d4-a716-446655440001";
const query = `?startDate=2026-10-01&endDate=2026-10-07&storeId=${store}`;
const scope = { cookie: "shuomi_effective_organization=org-a", "X-Expected-Organization-ID": "org-a", "X-Expected-User-ID": "user-a" };
const headers = {...scope, Origin:"http://localhost","Content-Type":"application/json"};
const filter = {startDate:"2026-10-01",endDate:"2026-10-07",storeIds:[store,second]};
const read = (url:string, body = JSON.stringify(filter), overrides:Record<string,string>={}) =>
  new Request(url,{method:"POST",headers:{...headers,...overrides},body});
const capturedAt = "2026-10-08T00:00:00Z";

afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs();});
beforeEach(() => vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost"));

it.each([
  ["supply-preparations", "supply-cockpit-metrics", { pending: 3, review: 1 }],
  ["tasks", "ai-task-cockpit-metrics", { RUNNING: 1, WAITING_CONFIRMATION: 0, COMPLETED: 0, ERROR: 2, PAUSED: 0, UNKNOWN: 0 }],
] as const)("forwards only the scoped %s aggregate POST", async (owner, contract, counts) => {
  const path = [owner, "cockpit-metrics"];
  const url = `http://localhost/api/workbench/${path.join("/")}`;
  const mapped = await buildWorkbenchUpstreamRequest(read(url), path, "server-token", "user-a");
  expect(mapped).not.toBeInstanceOf(Response);
  if (mapped instanceof Response) return;
  expect(mapped.url.endsWith(path.join("/"))).toBe(true);
  expect(mapped.init.method).toBe("POST");
  expect(JSON.parse(String(mapped.init.body))).toEqual(filter);
  expect(mapped.responseContract).toBe(contract);
  expect(mapped.sourceMutation).toBe(false);
  const complete = { status: "complete", capturedAt, counts };
  expect((await buildWorkbenchBrowserResponse(Response.json(complete), contract)).status).toBe(200);
  expect((await buildWorkbenchBrowserResponse(Response.json({ status: "limited", capturedAt }), contract)).status).toBe(200);
  expect((await buildWorkbenchBrowserResponse(Response.json({ ...complete, rawTask: "private" }), contract)).status).toBe(502);
  expect((await buildWorkbenchBrowserResponse(Response.json({ ...complete, status: "limited" }), contract)).status).toBe(502);
});

it("admits one store and only bounded counts for the Walmart Feed metric", async () => {
  const path = ["supply-preparations", "walmart-feed-metrics"];
  const url = "http://localhost/api/workbench/" + path.join("/");
  const mapped = await buildWorkbenchUpstreamRequest(new Request(url + query, { headers: scope }), path, "server-token", "user-a");
  expect(mapped).not.toBeInstanceOf(Response);
  if (mapped instanceof Response) return;
  expect(mapped.responseContract).toBe("supply-walmart-feed-metrics");
  expect(mapped.sourceMutation).toBe(false);
  const multiple = await buildWorkbenchUpstreamRequest(new Request(url + query + "&storeId=" + second, { headers: scope }), path, "server-token", "user-a");
  expect(multiple).toBeInstanceOf(Response);
  if (multiple instanceof Response) expect(multiple.status).toBe(400);
  const complete = { status: "complete", capturedAt, counts: { accepted: 0, rejected: 0, unknown: 1 } };
  expect((await buildWorkbenchBrowserResponse(Response.json(complete), mapped.responseContract)).status).toBe(200);
  expect((await buildWorkbenchBrowserResponse(Response.json({ ...complete, counts: { accepted: 250, rejected: 1, unknown: 0 } }), mapped.responseContract)).status).toBe(502);
  expect((await buildWorkbenchBrowserResponse(Response.json({ ...complete, attemptId: "private" }), mapped.responseContract)).status).toBe(502);
});
it("allows a bounded multi-store overview while keeping identity guards and incomplete totals", async () => {
 const path=["supply-preparations","submission-overview-metrics"];
 const url="http://localhost/api/workbench/"+path.join("/");
 const mapped=await buildWorkbenchUpstreamRequest(read(url),path,"server-token","user-a");
 expect(mapped).not.toBeInstanceOf(Response);
 if(mapped instanceof Response)return;
 expect(mapped.responseContract).toBe("supply-submission-overview-metrics");
 expect(mapped.sourceMutation).toBe(false);
 for(const suffix of [query+"&actor=other",query+"&storeId="+store]){
  const invalid=await buildWorkbenchUpstreamRequest(read(url+suffix),path,"server-token","user-a");
  expect(invalid).toBeInstanceOf(Response);if(invalid instanceof Response)expect(invalid.status).toBe(400);
 }
 const incomplete={status:"incomplete",capturedAt,excludedStores:0,rows:[
  {platform:"walmart",status:"empty",stores:0},{platform:"tiktokshop",status:"empty",stores:0},
  {platform:"shein",status:"empty",stores:0},{platform:"temu",status:"limited",stores:2},
 ]};
 expect((await buildWorkbenchBrowserResponse(Response.json(incomplete),mapped.responseContract)).status).toBe(200);
 expect((await buildWorkbenchBrowserResponse(Response.json({...incomplete,unknownTotal:0}),mapped.responseContract)).status).toBe(502);
});

it.each([
  ["tasks","cockpit-metrics"], ["supply-preparations","cockpit-metrics"], ["supply-preparations","submission-overview-metrics"],
])("keeps all 500 authorized IDs in %s/%s and rejects unsafe payloads before forwarding",async (resource,metric)=>{
  const path=[resource,metric];
  const url="http://localhost/api/workbench/"+path.join("/");
  const map=(r:Request)=>buildWorkbenchUpstreamRequest(r,path,"server-token","user-a");
  const ids=Array.from({length:501},(_,i)=>"550e8400-e29b-41d4-a716-"+String(i+1).padStart(12,"0"));
  for(const n of [1,354,355,500]){
    const stores=ids.slice(0,n);
    const request={...filter,storeIds:stores};
    const mapped=await map(read(url,JSON.stringify(request)));
    expect(mapped).not.toBeInstanceOf(Response);
    if(mapped instanceof Response)return;
    expect(mapped.init.method).toBe("POST");
    expect(mapped.url).not.toContain("?");
    expect(JSON.parse(String(mapped.init.body))).toEqual(request);
    expect(mapped.sourceMutation).toBe(false);
    expect(new Headers(mapped.init.headers).has("Idempotency-Key")).toBe(false);
    expect(new Headers(mapped.init.headers).get("Content-Type")).toBe("application/json");
  }
  const body=JSON.stringify(filter);
  const bad=[
    ...[[],ids,[store,store],[store.toUpperCase()],[""],["00000000-0000-0000-0000-000000000000"]].map(storeIds=>JSON.stringify({...filter,storeIds})),
    JSON.stringify({...filter,actorId:"other"}),JSON.stringify({...filter,startDate:"2026-10-08"}),
    JSON.stringify({...filter,startDate:"2026-09-07"}), JSON.stringify({...filter,startDate:"bad"}),
    body+body, body.slice(0,-1)+',"store\\u0049ds":["'+store+'"]}',
  ].map(b=>read(url,b));
  for(const request of [...bad, read(url+query),read(url,body,{"Content-Encoding":"gzip"}),read(url,body,{"Idempotency-Key":store}),read(url,body,{"Content-Type":"text/plain"})]){
    expect(await map(request)).toMatchObject({status:400});
  }
  expect(await map(read(url,body+" ".repeat(24*1024)))).toMatchObject({status:413});
  expect(await map(read(url,body,{Origin:"http://other.test"}))).toMatchObject({status:403});
  for (const [name,value] of [["X-Expected-User-ID","user-b"],["X-Expected-Organization-ID","org-b"]] as const)
    expect(await map(read(url,body,{[name]:value}))).toMatchObject({status:409});
  expect(await map(new Request(url+query,{headers:scope}))).toBeInstanceOf(Response);
});

it("keeps the exact range and cancellation signal from the browser and preserves single-store GETs",async()=>{
  const actor={organizationId:"org-a",userId:"user-a"};
  const signal=new AbortController().signal;
  const stores = Array.from({length:500},(_,i)=>"550e8400-e29b-41d4-a716-"+String(i+1).padStart(12,"0"));
  const all={...filter,storeIds:stores};
  const fetcher=vi.fn<typeof fetch>(async()=>Response.json({code:"FORBIDDEN"},{status:403}));
  vi.stubGlobal("fetch",fetcher);
  await readCockpitMetrics(actor,"tasks",all,taskMetrics,signal);
  await readCockpitMetrics(actor,"supply-preparations",all,listingMetrics,signal);
  await readCockpitMetrics(actor,"submission-overview",all,submissionOverviewMetrics,signal);
  for(const [path,init] of fetcher.mock.calls){
    expect(String(path)).not.toContain("?");
    expect(init?.signal).toBe(signal);
    expect(init?.method).toBe("POST");
    expect(JSON.parse(String(init?.body))).toEqual(all);
    const request=new Request("http://localhost"+path,init);
    request.headers.set("Origin","http://localhost");
    request.headers.set("Cookie",scope.cookie);
    const mapped=await buildWorkbenchUpstreamRequest(request,String(path).split("/").slice(3),"server-token","user-a");
    expect(mapped).not.toBeInstanceOf(Response);
    if(mapped instanceof Response)throw new Error("Rejected the complete scope");
    expect(JSON.parse(String(mapped.init.body))).toEqual(all);
    expect(mapped.sourceMutation).toBe(false);
  }
  await expect(readCockpitMetrics(actor,"shein-publish",all,publicationMetrics,signal)).rejects.toThrow();
  await readCockpitMetrics(actor,"shein-publish",{...filter,storeIds:[store]},publicationMetrics,signal);
  expect(fetcher).toHaveBeenCalledTimes(4);
  expect(fetcher.mock.calls[3][0]).toBe("/api/workbench/supply-preparations/shein-publish-metrics"+query);
  expect(fetcher.mock.calls[3][1]?.method).toBe("GET");
  expect(fetcher.mock.calls[3][1]?.body).toBeUndefined();
});
