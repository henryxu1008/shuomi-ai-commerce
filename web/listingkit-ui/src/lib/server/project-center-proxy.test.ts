import {beforeEach,afterEach,expect,it,vi} from "vitest";
import {proxyProjectCenter} from "./project-center-proxy";
import {WORKBENCH_COOKIE_NAME} from "./workbench-proxy";
const id="550e8400-e29b-41d4-a716-446655440000";
const fetcher=vi.fn();
beforeEach(()=>{vi.stubGlobal("fetch",fetcher);fetcher.mockReset();process.env.LISTINGKIT_PUBLIC_BASE_URL="https://app.example";process.env.LISTINGKIT_SERVICE_API_BASE="http://127.0.0.1:8080/api/v1";});afterEach(()=>{vi.unstubAllGlobals();});
function request(path="",body:unknown={title:"项目",goal:"目标",kind:"OTHER",dueDate:""},method="POST"){return new Request("https://app.example/api/workbench/projects"+path,{method,headers:{Origin:"https://app.example","Sec-Fetch-Site":"same-origin",Cookie:WORKBENCH_COOKIE_NAME+"=org-a","X-Expected-User-ID":"user-a","X-Expected-Organization-ID":"org-a","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify(body)});}
it("forwards the authenticated private scope and preserves the operation key",async()=>{fetcher.mockResolvedValue(Response.json({id,revision:1,replayed:false}));const result=await proxyProjectCenter(request(),"token","user-a");expect(result.status).toBe(200);const init=fetcher.mock.calls[0][1];expect(init.headers.get("X-Requested-Organization-ID")).toBe("org-a");expect(init.headers.get("Idempotency-Key")).toBe(id);expect(init.headers.get("Authorization")).toBe("Bearer token");expect(init.redirect).toBe("manual");});
it("rejects cross origin writes and stale actor or enterprise before dispatch",async()=>{const r=request();r.headers.set("Origin","https://other.example");expect((await proxyProjectCenter(r,"token","user-a")).status).toBe(403);expect((await proxyProjectCenter(request(),"token","user-b")).status).toBe(409);const b=request();b.headers.set("X-Expected-Organization-ID","org-b");expect((await proxyProjectCenter(b,"token","user-a")).status).toBe(409);expect(fetcher).not.toHaveBeenCalled();});
it("requires a revision for archive and preserves ambiguity after dispatch",async()=>{expect((await proxyProjectCenter(request("/"+id+"/archive",{}),"token","user-a")).status).toBe(400);const r=request("/"+id+"/archive",{});r.headers.set("If-Match","1");fetcher.mockRejectedValue(new Error("response lost"));const result=await proxyProjectCenter(r,"token","user-a");expect(await result.json()).toEqual({code:"OUTCOME_UNKNOWN"});expect(fetcher).toHaveBeenCalledTimes(1);});
it("rejects duplicate input keys and denied reference metadata",async()=>{const r=request();const duplicate=new Request(r,{body:'{"title":"one","title":"two","goal":"goal","kind":"OTHER","dueDate":""}'});expect((await proxyProjectCenter(duplicate,"token","user-a")).status).toBe(400);expect(fetcher).not.toHaveBeenCalled();});
const overview={activeProjects:35,todayUpdatedProjects:4,storeProjects:20,generalProjects:15,waitingTasks:null,timeZone:"Asia/Singapore",today:"2026-10-11",stores:[],storesAvailable:false};
function overviewRead(query="?mode=active&timeZone=Asia%2FSingapore"){return new Request("https://app.example/api/workbench/projects/overview"+query,{headers:{Cookie:WORKBENCH_COOKIE_NAME+"=org-a","X-Expected-User-ID":"user-a","X-Expected-Organization-ID":"org-a"}});}
it("forwards the scoped readonly overview and keeps unknown source counts distinct from zero",async()=>{
 fetcher.mockResolvedValue(Response.json(overview));const result=await proxyProjectCenter(overviewRead(),"token","user-a");expect(result.status).toBe(200);expect(await result.json()).toEqual(overview);expect(result.headers.get("Cache-Control")).toBe("private, no-store");expect(fetcher.mock.calls[0][0]).toContain("/api/v1/workbench/projects/overview?mode=active");expect(fetcher.mock.calls[0][1].headers.get("X-Requested-Organization-ID")).toBe("org-a");expect(fetcher.mock.calls[0][1].body).toBeUndefined();
});
it("rejects duplicate, unrelated, oversized and invalid timezone overview input before dispatch",async()=>{
 for(const query of ["?mode=active&mode=archived","?after=secret","?actorId=other","?timeZone=Local","?timeZone=NoSuchZone","?timeZone="+"x".repeat(129)])expect((await proxyProjectCenter(overviewRead(query),"token","user-a")).status).toBe(400);expect(fetcher).not.toHaveBeenCalled();
});
it("rejects incoherent overview facts and protected upstream fields",async()=>{
 for(const payload of [{...overview,activeProjects:1},{...overview,taskIds:[id]},{...overview,waitingTasks:201}]){fetcher.mockResolvedValueOnce(Response.json(payload));expect((await proxyProjectCenter(overviewRead(),"token","user-a")).status).toBe(502);}
});

it.each(["POST", "GET"] as const)("passes the new project ID through the scoped Chat receipt %s route", async method => {
  const conversation = "11111111-1111-4111-8111-111111111111";
  const draft = "22222222-2222-4222-8222-222222222222";
  const path = `/from-chat/${conversation}/${draft}`;
  const saved = { id, revision: 1, replayed: method === "GET" };
  const requestWithPlan = request(path, { title:"杯子选品", goal:"确认候选", kind:"PRODUCT_RESEARCH", dueDate:"",
    plan:{version:1, stages:[{title:"比较价格", description:"按容量对比"}]} });
  requestWithPlan.headers.set("Idempotency-Key", draft);
  const input = method === "POST" ? requestWithPlan : new Request(requestWithPlan.url, {
    headers: { Cookie:`${WORKBENCH_COOKIE_NAME}=org-a`, "X-Expected-User-ID":"user-a", "X-Expected-Organization-ID":"org-a" },
  });
  fetcher.mockResolvedValueOnce(Response.json(saved));
  const result = await proxyProjectCenter(input, "token", "user-a");
  expect(result.status).toBe(200);
  expect(await result.json()).toEqual(saved);
  expect(fetcher.mock.calls[0][0]).toBe(`http://127.0.0.1:8080/api/v1/workbench/projects${path}`);
  const forwarded = fetcher.mock.calls[0][1];
  expect(forwarded.method).toBe(method);
  expect(forwarded.headers.get("X-Requested-Organization-ID")).toBe("org-a");
  expect(forwarded.headers.get("Idempotency-Key")).toBe(method === "POST" ? draft : null);
});

it("rejects a different project's receipt on a project-addressed path", async () => {
  fetcher.mockResolvedValueOnce(Response.json({id:"11111111-1111-4111-8111-111111111111", revision:1, replayed:false}));
  const result = await proxyProjectCenter(request("/" + id + "/visit", {}), "token", "user-a");
  expect(result.status).toBe(502);
  expect(await result.json()).toEqual({code:"OUTCOME_UNKNOWN"});
});

it("passes through the new project on copy and on same-key readback", async () => {
  const copyId = "11111111-1111-4111-8111-111111111111";
  const path = `/${id}/copy`;
  for (const replayed of [false, true]) {
    const receipt = { id: copyId, revision: 1, replayed };
    fetcher.mockResolvedValueOnce(Response.json(receipt));
    const input = request(path, {});
    input.headers.set("If-Match", "2");
    const result = await proxyProjectCenter(input, "token", "user-a");
    expect(result.status).toBe(200);
    expect(await result.json()).toEqual(receipt);
  }
  for (const [url, init] of fetcher.mock.calls) {
    expect(url).toBe(`http://127.0.0.1:8080/api/v1/workbench/projects${path}`);
    expect(init.headers.get("Idempotency-Key")).toBe(id);
    expect(init.headers.get("If-Match")).toBe("2");
  }
});
