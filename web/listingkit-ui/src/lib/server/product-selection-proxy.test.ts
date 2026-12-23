import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { proxyPOD } from "./pod-proxy";
const id = "11111111-1111-4111-8111-111111111111",
  other = "22222222-2222-4222-8222-222222222222";
function request(path: string, body: unknown) {
  return new Request(
    "https://console.example/api/workbench/product-selection/" + path,
    {
      method: "POST",
      headers: {
        "X-Expected-User-ID": "user-a",
        "X-Expected-Organization-ID": "org-a",
        cookie: "shuomi_effective_organization=org-a",
        Origin: "https://console.example",
        "Content-Type": "application/json",
        "Idempotency-Key": id,
      },
      body: JSON.stringify(body),
    },
  );
}
beforeEach(() => {
  vi.stubEnv("LISTINGKIT_SERVICE_API_BASE", "https://api.example/api/v1");
  vi.stubEnv("LISTINGKIT_SDS_POD_ENABLED", "false");
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "https://console.example");
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
});
it("reads comparison facts without borrowing the SDS feature or forwarding arbitrary fields", async () => {
  const row = (item: string, key: string) => ({
    ref: {
      ItemID: item,
      ItemRevision: "1",
      ProductKey: key,
      CatalogVersion: "1",
      PublicationID: "source",
    },
    sourceKind: "own",
    facts: [],
    missing: ["sales"],
  });
  const facts = { products: [row(id, "a"), row(other, "b")] };
  const fetcher = vi.fn<
    (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
  >(async () => Response.json(facts));
  vi.stubGlobal("fetch", fetcher);
  const body = {
    contextId: id,
    candidates: [
      {
        itemId: id,
        expectedRevision: "1",
        originalPublicationId: "source",
        originalVersion: "1",
      },
      {
        itemId: other,
        expectedRevision: "1",
        originalPublicationId: "source",
        originalVersion: "1",
      },
    ],
  };
  const response = await proxyPOD(
    request("inspect", body),
    "private-token",
    "user-a",
  );
  expect(response.status).toBe(200);
  expect(fetcher).toHaveBeenCalledOnce();
  expect(fetcher.mock.calls[0][0]).toBe(
    "https://api.example/api/v1/workbench/product-selection/inspect",
  );
  const unsafe = await proxyPOD(
    request("inspect", { ...body, tenantId: "other" }),
    "private-token",
    "user-a",
  );
  expect(unsafe.status).toBe(400);
  expect(fetcher).toHaveBeenCalledOnce();
});
it("retains the original key when an analysis response is uncertain", async () => {
  const fetcher = vi.fn(async () => {
    throw new Error("lost response");
  });
  vi.stubGlobal("fetch", fetcher);
  const response = await proxyPOD(
    request("contexts/" + id + "/runs", {
      configurationSnapshotRef: {
        Kind: "agent-configuration-v1",
        ID: id,
        Digest: "a".repeat(64),
      },
    }),
    "private-token",
    "user-a",
  );
  expect(await response.json()).toEqual({ code: "OUTCOME_UNKNOWN" });
  expect(fetcher).toHaveBeenCalledOnce();
});

const advicePath="contexts/"+id+"/runs/"+other+"/listing-advice";
const evidence={path:"title",value:"Steel cup"},rec={itemId:id,title:"Steel cup",advice:"依据已存资料",evidence:[evidence]};
const projected={runId:other,contextId:id,requestKey:other,revision:"2",status:"selectable",overview:"需人工判断",recommendation:rec};
function getAdvice(path=advicePath,headers:Record<string,string>={}){
 return new Request("https://console.example/api/workbench/product-selection/"+path,{headers:{"X-Expected-User-ID":"user-a","X-Expected-Organization-ID":"org-a",cookie:"shuomi_effective_organization=org-a",...headers}});
}
it.each([["selectable",projected],["qualified source",{...projected,recommendation:{...rec,evidence:[{path:"variants.0.price",value:'{"amount":2,"currency":"USD"}',qualifier:"source_uncertain"}]}}],["historical",{...projected,status:"historical"}],["overview only",{...projected,status:"historical",recommendation:undefined}],
 ["no advice",{runId:other,contextId:id,requestKey:other,revision:"2",status:"no_advice"}]])("reads only the exact authorized listing advice (%s)",async(_,body)=>{
 const fetcher=vi.fn<(input:RequestInfo|URL,init?:RequestInit)=>Promise<Response>>(async()=>Response.json(body));vi.stubGlobal("fetch",fetcher);
 const response=await proxyPOD(getAdvice(),"secret","user-a");expect(response.status).toBe(200);expect(await response.json()).toEqual(JSON.parse(JSON.stringify(body)));
 expect(fetcher.mock.calls[0][0]).toBe("https://api.example/api/v1/workbench/product-selection/"+advicePath);
 const init=fetcher.mock.calls[0][1];expect(init?.method).toBe("GET");expect(init?.body).toBeUndefined();expect(new Headers(init?.headers).get("X-Requested-Organization-ID")).toBe("org-a");
});
it.each([{contextId:other},{requestKey:id},{revision:"0"},{recommendation:undefined},{recommendation:{...rec,evidence:[]}},{status:"no_advice"},{privateNotes:"secret"},...["known",null,false,{}].map(qualifier=>({recommendation:{...rec,evidence:[{path:"variants.0.price",value:"2",qualifier}]}})),{recommendation:{...rec,evidence:[{...evidence,qualifier:"source_uncertain"}]}}])
("fails closed on malformed or unbound advice %j",async patch=>{
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json({...projected,...patch})));
 const r=await proxyPOD(getAdvice(),"secret","user-a");expect(r.status).toBe(502);expect(await r.json()).toEqual({code:"DEPENDENCY_UNAVAILABLE"});
});
it("does not forward advice writes, unbound queries or mismatched scope; a 403 leaks no previous content",async()=>{
 const fetcher=vi.fn(async()=>Response.json({code:"FORBIDDEN",...projected},{status:403}));vi.stubGlobal("fetch",fetcher);
 for(const q of [request(advicePath,{}),getAdvice(advicePath+"?item=x"),getAdvice(advicePath,{"X-Expected-Organization-ID":"org-b"})]){
   expect((await proxyPOD(q,"secret","user-a")).status).toBeGreaterThanOrEqual(400);
 }
 expect(fetcher).not.toHaveBeenCalled();const denied=await proxyPOD(getAdvice(),"secret","user-a");expect(denied.status).toBe(403);expect(await denied.json()).toEqual({code:"FORBIDDEN"});
});
