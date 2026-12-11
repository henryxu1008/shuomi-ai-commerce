import { beforeEach, describe, expect, it, vi } from "vitest";
import { buildWorkbenchBrowserResponse, buildWorkbenchUpstreamRequest } from "./workbench-proxy";

const id = "550e8400-e29b-41d4-a716-446655440000";
const scope = { cookie: "shuomi_effective_organization=org-a", "X-Expected-Organization-ID": "org-a", "X-Expected-User-ID": "actor-a" };
const request = (body: string, extra: Record<string, string> = {}) => new Request("http://localhost/api/workbench/collections/commands", {
  method: "POST", headers: { ...scope, Origin: "http://localhost", "Content-Type": "application/json", "Idempotency-Key": id, ...extra }, body,
});

describe("private product collection proxy", () => {
  it("retains a legal near-limit history snapshot with wrapper only on the exact history-detail route",async()=>{
    const product={title:"Near limit",attributes:Array.from({length:256},(_,i)=>({name:String(i),value:"x"}))};
    let remaining=2*1024*1024-32-JSON.stringify(product).length;
    for(const attr of product.attributes){const added=Math.min(remaining,8191);attr.value+="x".repeat(added);remaining-=added}
    expect(remaining).toBe(0);expect(JSON.stringify(product).length).toBeLessThan(2*1024*1024);
    const detail={item:{id,batchId:id,source:{productKey:"own-product",publicationId:id,version:"1",kind:"own"},revision:1,createdAt:"2026-10-14T00:00:00Z"},version:{version:"1",publicationId:id,savedAt:"2026-10-14T00:00:00Z",title:product.title},product};
    expect(JSON.stringify(detail).length).toBeGreaterThan(2*1024*1024);
    const response=await buildWorkbenchBrowserResponse(Response.json(detail),"collection-history-detail",`${id}:1`);
    expect(response.status).toBe(200);expect(await response.json()).toEqual(detail);
    expect((await buildWorkbenchBrowserResponse(Response.json(detail),"collection-history-detail",`${id}:2`)).status).toBe(502);
    expect((await buildWorkbenchBrowserResponse(new Response(" ".repeat(3*1024*1024+1)),"collection-history-detail",`${id}:1`)).status).toBe(502);
    expect((await buildWorkbenchBrowserResponse(new Response(" ".repeat(2*1024*1024+1)),"collection-history",id)).status).toBe(502);
  });
  it("retains known detail and supplementary quotes above the old response boundary only for detail",async()=>{
    const detail={item:{id,batchId:id,source:{productKey:"product",publicationId:id,version:"1",kind:"acquisition"},revision:1,createdAt:"2026-10-14T00:00:00Z"},product:{description:"x".repeat(1024*1024),attributes:Array.from({length:128},(_,i)=>({name:String(i),value:"x".repeat(8192)}))},sourceQuotes:{state:"available",publicationId:id,version:"1",prices:[{amount:"27.00",currency:null,minQuantity:null}]}};
    expect(new TextEncoder().encode(JSON.stringify(detail)).length).toBeGreaterThan(2*1024*1024);
    const response=await buildWorkbenchBrowserResponse(Response.json(detail),"collection-detail",id);
    expect(response.status).toBe(200);expect(await response.json()).toEqual(detail);
    const over=await buildWorkbenchBrowserResponse(new Response(" ".repeat(3*1024*1024+1)),"collection-detail",id);expect(over.status).toBe(502);
    const other=await buildWorkbenchBrowserResponse(Response.json(detail),"collection-command");expect(other.status).not.toBe(200);
  });
  beforeEach(() => vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost"));
  it("reads the exact owner batch revision without accepting query or mutation inputs",async()=>{
    const path=["collections","batches",id];
    const mapped=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${path.join("/")}`,{headers:scope}),path,"server-token","actor-a");
    expect(mapped).not.toBeInstanceOf(Response);if(mapped instanceof Response)return;
    expect(mapped.sourceMutation).toBe(false);expect(mapped.expectedStoreId).toBe(id);
    const batch={id,name:"自有商品库",kind:"own",revision:3,count:2,supplyTransferSupported:true,createdAt:"2026-10-14T00:00:00Z"};
    const result=await buildWorkbenchBrowserResponse(Response.json(batch),mapped.responseContract,mapped.expectedStoreId);
    expect(result.status).toBe(200);expect(await result.json()).toEqual(batch);
    const wrong=await buildWorkbenchBrowserResponse(Response.json({...batch,id:"550e8400-e29b-41d4-a716-446655440001"}),mapped.responseContract,mapped.expectedStoreId);
    expect(wrong.status).toBe(502);
    for(const extra of ["?expectedRevision=3","?limit=1"]){const rejected=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${path.join("/")}${extra}`,{headers:scope}),path,"server-token","actor-a");expect(rejected).toBeInstanceOf(Response);if(rejected instanceof Response)expect(rejected.status).toBe(400)}
  });
  it("binds read-only history routes and rejects extra, duplicate, oversized and mutation inputs",async()=>{
    for(const [path,query] of [["history","limit=20&before=9007199254740993"],["history/1",""]]){
      const parts=["collections","items",id,...path.split("/")];
      const mapped=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${parts.join("/")}?${query}`,{headers:scope}),parts,"server-token","actor-a");
      expect(mapped).not.toBeInstanceOf(Response);if(mapped instanceof Response)continue;
      expect(mapped.sourceMutation).toBe(false);expect(mapped.expectedStoreId).toBe(path==="history"?id:`${id}:1`);
    }
    for(const query of ["limit=21","limit=01","before=all","before=9223372036854775808","before=1&before=2","publicationId=foreign"]){
      const result=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/collections/items/${id}/history?${query}`,{headers:scope}),["collections","items",id,"history"],"server-token","actor-a");
      expect(result).toBeInstanceOf(Response);if(result instanceof Response)expect(result.status).toBe(400);
    }
    const mutation=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/collections/items/${id}/history`,{headers:{...scope,"Idempotency-Key":id}}),["collections","items",id,"history"],"server-token","actor-a");
    expect(mutation).toBeInstanceOf(Response);if(mutation instanceof Response)expect(mutation.status).toBe(400);
  });

  it("binds a read-only SHEIN preview to the exact item and adopted version", async () => {
    const path = ["collections", "items", id, "adopted", "7", "shein-preview"];
    const url = `http://localhost/api/workbench/${path.join("/")}`;
    const mapped = await buildWorkbenchUpstreamRequest(new Request(url, {headers: scope}), path, "server-token", "actor-a");
    expect(mapped).not.toBeInstanceOf(Response);
    if (mapped instanceof Response) return;
    expect(mapped.sourceMutation).toBe(false);
    expect(mapped.expectedStoreId).toBe(`${id}:7`);
    const preview = {itemId: id, version: "7", title: "Saved title", sellingPoints: ["Saved point"], skus: [{}]};
    const accepted = await buildWorkbenchBrowserResponse(Response.json(preview), mapped.responseContract, mapped.expectedStoreId);
    expect(accepted.status).toBe(200);
    expect(await accepted.json()).toEqual(preview);
    const adoptedCopy = {...preview, title: "a".repeat(4096), sellingPoints: Array.from({length: 300}, (_, i) => `Point ${i}`)};
    const full = await buildWorkbenchBrowserResponse(Response.json(adoptedCopy), mapped.responseContract, mapped.expectedStoreId);
    expect(full.status).toBe(200);
    expect(await full.json()).toEqual(adoptedCopy);
    for (const wrong of [{...preview, version: "8"}, {...preview, publicationId: id}, {...preview, skus: [{packaging:{lengthCm:0}}]}]) {
      const rejected = await buildWorkbenchBrowserResponse(Response.json(wrong), mapped.responseContract, mapped.expectedStoreId);
      expect(rejected.status).toBe(502);
    }
    for (const bad of [
      new Request(url + "?publicationId=foreign", {headers: scope}),
      new Request(url, {headers: {...scope, "Idempotency-Key": id}}),
      new Request(url, {headers: {...scope, "Content-Encoding": "identity"}}),
    ]) {
      const rejected = await buildWorkbenchUpstreamRequest(bad, path, "server-token", "actor-a");
      expect(rejected).toBeInstanceOf(Response);
      if (rejected instanceof Response) expect(rejected.status).toBe(400);
    }
  });  it("uses the same item and version for saving and reopening an adopted SHEIN draft", async () => {
    const route = ["collections", "items", id, "adopted", "7", "shein-preview", "draft"];
    const url = `http://localhost/api/workbench/${route.join("/")}`;
    const facts = {itemId: id, version: "7", title: "Saved copy", sellingPoints: ["A saved fact"], skus: [{}]};
    const expectedDigest = "a".repeat(64);
    const writeHeaders = {...scope, Origin:"http://localhost", "Content-Type":"application/json"};
    const save = (body: unknown, headers = writeHeaders) => new Request(url, {method:"POST", headers, body:JSON.stringify(body)});
    const saved = await buildWorkbenchUpstreamRequest(save({expectedDigest}), route, "token", "actor-a");
    const open = await buildWorkbenchUpstreamRequest(new Request(url,{headers:scope}), route,"token","actor-a");
    expect(saved).not.toBeInstanceOf(Response);
    expect(open).not.toBeInstanceOf(Response);
    if (saved instanceof Response || open instanceof Response) return;
    expect(saved.sourceMutation).toBe(true);
    expect(open.sourceMutation).toBe(false);
    for (const request of [saved, open]) {
      expect(request.expectedStoreId).toBe(`${id}:7`);
      const result = await buildWorkbenchBrowserResponse(Response.json({draftId:id,preview:facts}),request.responseContract,request.expectedStoreId);
      expect(result.status).toBe(200);
      const badVersion = await buildWorkbenchBrowserResponse(Response.json({draftId:id,preview:{...facts,version:"8"}}),request.responseContract,request.expectedStoreId);
      expect(badVersion.status).toBe(502);
    }
    const wrong = await buildWorkbenchUpstreamRequest(save({expectedDigest,title:"client supplied"}),route,"token","actor-a");
    const external = await buildWorkbenchUpstreamRequest(save({expectedDigest},{...writeHeaders,Origin:"https://wrong.invalid"}),route,"token","actor-a");
    expect(wrong).toBeInstanceOf(Response);
    expect(external).toBeInstanceOf(Response);
  });
  it("binds writes to the verified actor and current enterprise", async () => {
    const mapped = await buildWorkbenchUpstreamRequest(request('{"action":"create_batch","name":"批次"}'), ["collections", "commands"], "server-token", "actor-a");
    expect(mapped).not.toBeInstanceOf(Response);
    if (mapped instanceof Response) return;
    expect(mapped.sourceMutation).toBe(true);
    expect(mapped.url).toMatch(/\/api\/v1\/workbench\/collections\/commands$/);
    expect(new Headers(mapped.init.headers).get("X-Requested-Organization-ID")).toBe("org-a");
    const assertions: Record<string, string>[] = [{ "X-Expected-Organization-ID": "org-b" }, { "X-Expected-User-ID": "actor-b" }];
    for (const assertion of assertions) {
      const rejected = await buildWorkbenchUpstreamRequest(request('{"action":"create_batch","name":"批次"}', assertion), ["collections", "commands"], "server-token", "actor-a");
      expect(rejected).toBeInstanceOf(Response);
      if (rejected instanceof Response) expect(rejected.status).toBe(409);
    }
  });
  it("rejects duplicate and out-of-action fields before dispatch", async () => {
    for (const body of ['{"action":"create_batch","name":"a","name":"b"}', '{"action":"create_batch","name":"批次","organizationId":"victim"}', `{"action":"archive_batch","batchId":"${id}","expectedRevision":1,"product":{"title":"unexpected"}}`]) {
      const result = await buildWorkbenchUpstreamRequest(request(body), ["collections", "commands"], "server-token", "actor-a");
      expect(result).toBeInstanceOf(Response);
      if (result instanceof Response) expect(result.status).toBe(400);
    }
  });
  it("rejects extra and repeated list query fields", async () => {
    for (const query of ["keyword=a&keyword=b", "organizationId=victim", "limit=101"]) {
      const result = await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/collections/batches?${query}`, { headers: scope }), ["collections", "batches"], "server-token", "actor-a");
      expect(result).toBeInstanceOf(Response);
      if (result instanceof Response) expect(result.status).toBe(400);
    }
  });
  it("projects only public batch fields and preserves an uncertain write", async () => {
    const batch = { id, name: "批次", kind: "manual", revision: 1, count: 0, supplyTransferSupported:true, createdAt: "2026-10-08T00:00:00Z", credential: "never expose" };
    const response = await buildWorkbenchBrowserResponse(Response.json({ items: [batch], total: 1 }), "collection-batches");
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({ items: [{ id, name: batch.name, kind: batch.kind, revision: 1, count: 0, supplyTransferSupported:true, createdAt: batch.createdAt }], total: 1 });
    const unknown = await buildWorkbenchBrowserResponse(Response.json({ success: true }), "collection-command", undefined, { sourceMutation: true });
    expect(unknown.status).toBe(503);
    expect(await unknown.json()).toMatchObject({ code: "OUTCOME_UNKNOWN" });
  });
  it("forwards bounded file bytes with the current actor and rejects an account switch",async()=>{
    const bytes=new Uint8Array([80,75,3,4]);
    for(const [suffix,type,hash] of [["imports/preview","application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",undefined],["media","application/octet-stream","a".repeat(64)]] as const){
      const headers={...scope,Origin:"http://localhost","Content-Type":type,...hash?{"X-Content-SHA256":hash}:{}};
      const result=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/collections/${suffix}`,{method:"POST",headers,body:bytes}),["collections",...suffix.split("/")],"server-token","actor-a");
      expect(result).not.toBeInstanceOf(Response);if(result instanceof Response)continue;
      expect(result.init.body).toBeInstanceOf(Blob);expect(Array.from(new Uint8Array(await (result.init.body as Blob).arrayBuffer()))).toEqual([...bytes]);
      expect(result.sourceMutation).toBe(!!hash);
      const stale=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/collections/${suffix}`,{method:"POST",headers:{...headers,"X-Expected-User-ID":"old"},body:bytes}),["collections",...suffix.split("/")],"server-token","actor-a");
      expect(stale).toBeInstanceOf(Response);if(stale instanceof Response)expect(stale.status).toBe(409);
    }
    const over=await buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/collections/media",{method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/octet-stream","X-Content-SHA256":"a".repeat(64)},body:new Uint8Array(3*1024*1024+1)}),["collections","media"],"server-token","actor-a");
    expect(over).toBeInstanceOf(Response);if(over instanceof Response)expect(over.status).toBe(413);
  });
  it("preserves a definitive capacity rejection for a source-media upload",async()=>{
    const bytes=new Uint8Array([255,216,255,217]);
    const mapped=await buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/collections/media",{
      method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/octet-stream","X-Content-SHA256":"a".repeat(64)},body:bytes,
    }),["collections","media"],"server-token","actor-a");
    expect(mapped).not.toBeInstanceOf(Response);if(mapped instanceof Response)return;
    const options={sourceMutation:mapped.sourceMutation};
    const response=await buildWorkbenchBrowserResponse(Response.json({code:"STORAGE_LIMIT_EXCEEDED"},{status:409}),mapped.responseContract,mapped.expectedStoreId,options);
    expect(response.status).toBe(409);
    expect(await response.json()).toMatchObject({code:"STORAGE_LIMIT_EXCEEDED"});
    for(const status of [400,403,503]){
      const invalid=await buildWorkbenchBrowserResponse(Response.json({code:"STORAGE_LIMIT_EXCEEDED"},{status}),mapped.responseContract,mapped.expectedStoreId,options);
      expect(invalid.status).toBe(503);
      expect(await invalid.json()).toMatchObject({code:"OUTCOME_UNKNOWN"});
    }
  });
  it("preserves the original media hash and byte count through upload and refresh verification",async()=>{
    const hash="a".repeat(64),bytes=new Uint8Array([255,216,255,217]);
    const image={hash,bytes:bytes.length,url:"https://images.example.org/product.jpg",mediaType:"image/jpeg",width:900,height:900};
    for(const method of ["POST","GET"]){
      const path=method==="POST"?["collections","media"]:["collections","media",hash];
      const suffix=method==="POST"?"media":`media/${hash}?bytes=${bytes.length}`;
      const headers=method==="POST"?{...scope,Origin:"http://localhost","Content-Type":"application/octet-stream","X-Content-SHA256":hash}:scope;
      const mapped=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/collections/${suffix}`,{method,headers,...method==="POST"?{body:bytes}:{}}),path,"server-token","actor-a");
      expect(mapped).not.toBeInstanceOf(Response);if(mapped instanceof Response)continue;
      expect(mapped.expectedStoreId).toBe(`${hash}:${bytes.length}`);
      const result=await buildWorkbenchBrowserResponse(Response.json(image),mapped.responseContract,mapped.expectedStoreId,{sourceMutation:mapped.sourceMutation});
      expect(result.status).toBe(200);expect(await result.json()).toEqual(image);
      const wrong=await buildWorkbenchBrowserResponse(Response.json({...image,bytes:bytes.length+1}),mapped.responseContract,mapped.expectedStoreId,{sourceMutation:mapped.sourceMutation});
      expect(wrong.status).toBe(method==="POST"?503:502);
    }
  });
});
