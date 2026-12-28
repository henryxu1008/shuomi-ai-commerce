import { afterEach, describe, expect, it, vi } from "vitest";
import {commerceLongReplyContent,maximumConversationReadResponseBytes} from "@/lib/contracts/ai-workbench";
import {requestAIWorkbench} from "@/lib/api/ai-workbench";

import {
  buildWorkbenchBrowserResponse,
  buildWorkbenchUpstreamRequest,
  WORKBENCH_COOKIE_NAME,
} from "@/lib/server/workbench-proxy";

const contextPayload = {
  user: { id: "user-1" },
  homeOrganizationId: "org-a",
  effectiveOrganizationId: "org-b",
  selectionRequired: false,
  organizations: [{ id: "org-b", name: "Organization B", roles: [], permissions: [] }],
};

const storeId = "11111111-1111-4111-8111-11111111111a";
const operationKey = "22222222-2222-4222-8222-22222222222b";
it("keeps a proposal confirmation receipt separate from confirming and starting a task",async()=>{
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
  try{
    const path=["chat","conversations",storeId,"proposals",storeId,"confirm","receipt"];
    const url="http://localhost/api/workbench/"+path.join("/");
    const headers={cookie:WORKBENCH_COOKIE_NAME+"=org-b",Origin:"http://localhost","X-Expected-User-ID":"user-1",
      "X-Expected-Organization-ID":"org-b","X-Expected-Member-ID":"member-a"};
    const post=(key:string,body?:string)=>buildWorkbenchUpstreamRequest(new Request(url,{
      method:"POST",headers:{...headers,"Idempotency-Key":key},body}),path,"server-token","user-1");
    const original=await post(operationKey);
    expect(original).not.toBeInstanceOf(Response);
    if(!(original instanceof Response)){
      expect(new URL(original.url).pathname.endsWith("/"+path.join("/"))).toBe(true);
      expect(new Headers(original.init.headers).get("Idempotency-Key")).toBe(operationKey);
      expect(new Headers(original.init.headers).get("X-Expected-Member-ID")).toBe("member-a");
    }
    expect(await post("")).toBeInstanceOf(Response);
    expect(await post(operationKey,"{}")).toBeInstanceOf(Response);
    const check=(body:object,status=200)=>buildWorkbenchBrowserResponse(Response.json(body,{status}),"ai-confirm-receipt");
    expect(await (await check({task:null})).json()).toEqual({task:null});
    expect((await check({task:null},404)).ok).toBe(false);
    expect((await check({})).ok).toBe(false);
  }finally{vi.unstubAllEnvs()}
});

it("keeps a create receipt check read-only and rejects ambiguous missing receipts", async () => {
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
  try {
    const path=["chat","conversations"];
    const headers={cookie:WORKBENCH_COOKIE_NAME+"=org-b",Origin:"http://localhost","X-Expected-User-ID":"user-1",
      "X-Expected-Organization-ID":"org-b","Content-Type":"application/json","Idempotency-Key":operationKey,"X-Expected-Member-ID":"member-a"};
    const post=(body:object)=>buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+path.join("/"),{
      method:"POST",headers,body:JSON.stringify(body)}),path,"server-token","user-1");
    for(const body of [{receiptOnly:true},{receiptOnly:true,scopeSelection:{kind:"general"},scopeConfirmation:"b".repeat(64)}]){
      const result=await post(body);
      expect(result).not.toBeInstanceOf(Response);
      if(!(result instanceof Response)){
        expect(JSON.parse(String(result.init.body))).toEqual(body);
        expect(new Headers(result.init.headers).get("Idempotency-Key")).toBe(operationKey);
        expect(new Headers(result.init.headers).get("X-Expected-Member-ID")).toBe("member-a");
      }
    }
    for(const receiptOnly of [false,null,"true",0])expect(await post({receiptOnly})).toBeInstanceOf(Response);
    const check=(body:object,status=200)=>buildWorkbenchBrowserResponse(Response.json(body,{status}),"ai-conversation-create");
    const missing={receiptOnly:true,replay:false,conversation:null};
    expect(await (await check(missing)).json()).toEqual(missing);
    expect((await buildWorkbenchBrowserResponse(Response.json(missing),"ai-conversation-read")).status).toBe(502);
    expect((await check(missing,404)).ok).toBe(false);
    expect((await check({conversation:null,replay:false})).ok).toBe(false);
    expect((await check({...missing,replay:true})).ok).toBe(false);
  } finally {vi.unstubAllEnvs()}
});
it("checks ordered chat image identities without accepting uploads or treating missing receipts as rejection",async()=>{
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
  try{
    const path=["chat","conversations",storeId,"image-questions","receipt"];
    const url="http://localhost/api/workbench/"+path.join("/");
    const headers={cookie:WORKBENCH_COOKIE_NAME+"=org-b",Origin:"http://localhost","X-Expected-User-ID":"user-1",
      "X-Expected-Organization-ID":"org-b","Content-Type":"application/json"};
    const post=(body:object,key=operationKey)=>buildWorkbenchUpstreamRequest(new Request(url,{
      method:"POST",headers:{...headers,"Idempotency-Key":key},body:JSON.stringify(body)}),path,"server-token","user-1");
    const images=["b","a"].map(value=>({sha256:value.repeat(64),mime:"image/png",bytes:123,w:2,h:3}));
    const input={content:"说明两张图的区别",images};
    const result=await post(input);
    expect(result).not.toBeInstanceOf(Response);
    if (!(result instanceof Response)){
      expect(result.sourceMutation).toBe(false);
      expect(new URL(result.url).pathname).toMatch(new RegExp("/"+path.join("/")+"$"));
      expect(JSON.parse(String(result.init.body))).toEqual(input);
      expect(new Headers(result.init.headers).get("Idempotency-Key")).toBe(operationKey);
    }
    expect(await post(input,"")).toBeInstanceOf(Response);
    for(const bad of [[],["YWJj"],[{...images[0],data:"YWJj"}],[{...images[0],url:"https://invalid.invalid"}],
      [{...images[0],bytes:0}],[{...images[0],w:8193}],[{...images[0],w:4097,h:4096}],Array(5).fill(images[0])]){
      expect(await post({...input,images:bad})).toBeInstanceOf(Response);
    }
    const check=(payload:object,status=200)=>buildWorkbenchBrowserResponse(Response.json(payload,{status}),"ai-image-question-receipt");
    for(const value of [{state:"READY_TO_DISPATCH"},{state:"COMPLETE"},{state:"PLANNER_UNKNOWN"},{state:null,storage:"reserved"},{state:null,storage:"missing"},{state:null,storage:"aborted"}]){
      expect(await (await check(value)).json()).toEqual(value);
    }
    expect((await check({state:null})).ok).toBe(false);
    expect((await check({state:null,storage:"missing"},404)).ok).toBe(false);
    expect((await check({state:"COMPLETE",storage:"missing"})).ok).toBe(false);
  }finally{vi.unstubAllEnvs()}
});
it("checks a message receipt with its full original body and key, never translating an error to a missing receipt", async () => {
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost");
  try {
    const path = ["chat", "conversations", storeId, "messages", "receipt"];
    const url = "http://localhost/api/workbench/" + path.join("/");
    const headers = {cookie: WORKBENCH_COOKIE_NAME+"=org-b", Origin:"http://localhost", "X-Expected-User-ID":"user-1",
      "X-Expected-Organization-ID":"org-b", "Content-Type":"application/json"};
    const post = (body:object,key=operationKey) => buildWorkbenchUpstreamRequest(new Request(url, {
      method:"POST",headers:{...headers,"Idempotency-Key":key},body:JSON.stringify(body)}),path,"server-token","user-1");
    const body = {content:"润色",textSkill:{id:storeId,version:3,digest:"c".repeat(64)}};
    const result = await post(body);
    expect(result).not.toBeInstanceOf(Response);
    if (!(result instanceof Response)) {
      expect(new URL(result.url).pathname).toMatch(new RegExp("/"+path.join("/")+"$"));
      expect(result.sourceMutation).toBe(false);
      expect(JSON.parse(String(result.init.body))).toEqual(body);
      expect(new Headers(result.init.headers).get("Idempotency-Key")).toBe(operationKey);
    }
    expect(await post(body,"")).toBeInstanceOf(Response);
    expect(await post({content:body.content,plainReply:"chat-plain-reply-v2"})).toBeInstanceOf(Response);
    expect(await post({...body,extra:true})).toBeInstanceOf(Response);
    const check = (payload: object,status=200) => buildWorkbenchBrowserResponse(Response.json(payload,{status}),"ai-message-receipt");
    expect(await (await check({state:null})).json()).toEqual({state:null});
    expect(await (await check({state:"READY_TO_DISPATCH"})).json()).toEqual({state:"READY_TO_DISPATCH"});
    expect((await check({})).status).toBe(502);
    expect((await check({code:"NOT_FOUND"},404)).ok).toBe(false);
  } finally { vi.unstubAllEnvs(); }
});
it("keeps proposal claims scoped to their original member, card and key",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 try{
  const path=["chat","conversations",storeId,"own-product-intakes",operationKey,"proposal"];
  const url="http://localhost/api/workbench/"+path.join("/");
  const key=crypto.randomUUID();
  const headers={cookie:WORKBENCH_COOKIE_NAME+"=org-b",Origin:"http://localhost","X-Expected-User-ID":"user-1",
   "X-Expected-Organization-ID":"org-b","X-Expected-Member-ID":"member","Idempotency-Key":key,"Content-Type":"application/json"};
  const post=(body:object,member="member")=>buildWorkbenchUpstreamRequest(new Request(url,{method:"POST",headers:{...headers,"X-Expected-Member-ID":member},body:JSON.stringify(body)}),path,"server-token","user-1");
  const body={kind:"claim",expected:1};
  const result=await post(body);
  expect(result).not.toBeInstanceOf(Response);
  expect(await post(body,"")).toBeInstanceOf(Response);
  expect(await post({...body,provider:"forged"})).toBeInstanceOf(Response);
 }finally{vi.unstubAllEnvs()}
});
it("accepts a fully escaped project requirement and one scoped history cursor", async () => {
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost");
  try {
    const path = ["chat", "conversations", storeId, "project-plans"];
    const url = `http://localhost/api/workbench/${path.join("/")}`;
    const headers = { cookie: `${WORKBENCH_COOKIE_NAME}=org-b`, Origin: "http://localhost", "X-Expected-User-ID": "user-1",
      "X-Expected-Organization-ID": "org-b", "Content-Type": "application/json", "Idempotency-Key": operationKey };
    const escaped = (length: number) => `{"requirement":"${"\\u003c".repeat(length)}"}`;
    const post = (body: string) => buildWorkbenchUpstreamRequest(new Request(url, { method: "POST", headers, body }), path, "server-token", "user-1");
    const accepted = await post(escaped(8192));
    expect(accepted).not.toBeInstanceOf(Response);
    if (!(accepted instanceof Response)) expect(JSON.parse(String(accepted.init.body)).requirement).toBe("<".repeat(8192));
    expect((await post(escaped(8193)) as Response).status).toBe(400);
    const after = `?after=${operationKey}`;
    const read = (query: string) => buildWorkbenchUpstreamRequest(new Request(url + query, { headers }), path, "server-token", "user-1");
    const page = await read(after);
    expect(page).not.toBeInstanceOf(Response);
    if (!(page instanceof Response)) expect(new URL(page.url).search).toBe(after);
    expect((await read(`${after}&after=${storeId}`) as Response).status).toBe(400);
  } finally {
    vi.unstubAllEnvs();
  }
});

it("forwards a conversation-scoped project pilot and preserves its complete request key", async () => {
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost");
  try {
    const key = `qwen-project-plan:${operationKey}`;
    const readiness = ["chat", "conversations", "project-plans"];
    const generation = ["chat", "conversations", storeId, "project-plans"];
    const headers = { cookie: `${WORKBENCH_COOKIE_NAME}=org-b`, Origin: "http://localhost",
      "X-Expected-User-ID": "user-1", "X-Expected-Organization-ID": "org-b" };
    const get = (path: string[], query = "") => buildWorkbenchUpstreamRequest(
      new Request(`http://localhost/api/workbench/${path.join("/")}${query}`, { headers }), path, "server-token", "user-1");
    const ready = await get(readiness, `?conversationId=${storeId}`);
    expect(ready).not.toBeInstanceOf(Response);
    if (!(ready instanceof Response)) expect(new URL(ready.url).searchParams.get("conversationId")).toBe(storeId);
    for (const query of ["?conversationId=bad", `?conversationId=${storeId}&conversationId=${storeId}`]) {
      expect((await get(readiness, query) as Response).status).toBe(400);
    }
    const post = new Request(`http://localhost/api/workbench/${generation.join("/")}`, { method: "POST",
      headers: { ...headers, "Idempotency-Key": key, "Content-Type": "application/json" },
      body: JSON.stringify({ requirement: "规划美国市场杯子选品" }) });
    const sent = await buildWorkbenchUpstreamRequest(post, generation, "server-token", "user-1");
    expect(sent).not.toBeInstanceOf(Response);
    if (!(sent instanceof Response)) expect(new Headers(sent.init.headers).get("Idempotency-Key")).toBe(key);
    const recovered = await get([...generation, key]);
    expect(recovered).not.toBeInstanceOf(Response);
    if (!(recovered instanceof Response)) expect(decodeURIComponent(new URL(recovered.url).pathname.split("/").at(-1)!)).toBe(key);
    expect((await get([...generation, "qwen-project-plan:not-an-id"]) as Response).status).toBe(404);
  } finally {
    vi.unstubAllEnvs();
  }
});

it("binds Chat turns to the original actor and key, and keeps history and recovery body-free",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 try{
  const base=["chat","conversations",storeId,"turns"],headers={cookie:`${WORKBENCH_COOKIE_NAME}=org-b`,Origin:"http://localhost","X-Expected-User-ID":"user-1","X-Expected-Organization-ID":"org-b","Content-Type":"application/json","Idempotency-Key":operationKey};
  const input={content:"创建标题技能",skill:{version:2,digest:"a".repeat(64)},revision:{root:operationKey,baseRevision:operationKey,snapshot:{name:"title",displayName:"标题",description:"整理",instructions:"规".repeat(12000)}}};
  const accepted=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${base.join("/")}`,{method:"POST",headers,body:JSON.stringify(input)}),base,"server-token","user-1");
  expect(accepted).not.toBeInstanceOf(Response);
  if(!(accepted instanceof Response)){expect(accepted.responseContract).toBe("ai-chat-turn-submit");expect(new Headers(accepted.init.headers).get("Idempotency-Key")).toBe(operationKey);expect(JSON.parse(String(accepted.init.body))).toEqual(input);}
  for(const [method,path] of [["GET",[...base,operationKey]],["POST",[...base,operationKey,"recover"]]] as const){
   const request=new Request(`http://localhost/api/workbench/${path.join("/")}`,{method,headers});
   expect(await buildWorkbenchUpstreamRequest(request,[...path],"server-token","user-1")).not.toBeInstanceOf(Response);
   const body=new Request(`http://localhost/api/workbench/${path.join("/")}`,{method:"POST",headers,body:"{}"});
   if(method==="POST")expect((await buildWorkbenchUpstreamRequest(body,[...path],"server-token","user-1") as Response).status).toBe(400);
  }
  const foreign=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${base.join("/")}`,{method:"POST",headers,body:JSON.stringify(input)}),base,"server-token","other");
  expect((foreign as Response).status).toBe(409);
 }finally{vi.unstubAllEnvs();}
});
it("preserves unaccepted-message evidence only on the corresponding submit error contracts",async()=>{
 for(const contract of ["ai-message","ai-chat-turn-submit","ai-chat-turn-recover","ai-confirm"] as const){
  const response=await buildWorkbenchBrowserResponse(Response.json({code:"INVALID_REQUEST",messageAccepted:false},{status:400}),contract);
  expect((await response.json()).messageAccepted).toBe(contract==="ai-message"||contract==="ai-chat-turn-submit"?false:undefined);
 }
});

it.each([["PLAIN_REPLY_UNAVAILABLE",409],["INPUT_TOO_LARGE",413],["PROJECT_RECENT_HISTORY_AVAILABLE",413],["CONTENT_INPUT_TOO_LARGE",413],["CONTENT_EVIDENCE_TOO_LARGE",413],["PROJECT_STEP_NOT_AVAILABLE",409]] as const)("only preserves explicit %s rejection proof for a submitted message",async(code,status)=>{
 for(const contract of ["ai-message","ai-chat-turn-submit","ai-confirm"] as const){
  for(const proof of [false,undefined] as const){
   const upstream=Response.json({code,messageAccepted:proof},{status});
   const response=await buildWorkbenchBrowserResponse(upstream,contract);
   expect(response.status).toBe(status);
   const payload=await response.json();
   expect(payload.code).toBe(code);
   expect(payload.messageAccepted).toBe(contract==="ai-message"?proof:undefined);
  }
 }
});

it("returns the exact point shortage only for confirmation and a valid amount", async () => {
  const detail = { code:"CONTENT_POINTS_INSUFFICIENT", requiredMicropoints:"6447001", availableMicropoints:"0" };
  const valid = await buildWorkbenchBrowserResponse(Response.json(detail, {status:409}), "ai-confirm");
  expect(valid.status).toBe(409);
  const payload = await valid.json();
  expect(payload).toMatchObject({code:detail.code, requiredMicropoints:detail.requiredMicropoints});
  expect(payload).not.toHaveProperty("availableMicropoints");
  for (const [contract, status, amount] of [
    ["ai-message", 409, "6447001"], ["ai-confirm", 400, "6447001"],
    ["ai-confirm", 409, "0"], ["ai-confirm", 409, 6447001], ["ai-confirm", 409, "9223372036854775808"],
  ] as const) {
    const rejected = await buildWorkbenchBrowserResponse(Response.json({...detail, requiredMicropoints:amount}, {status}), contract);
    expect(rejected.status).toBe(502);
    expect(await rejected.json()).not.toHaveProperty("requiredMicropoints");
  }
});

it("routes a manual TEMU token only to the captured enterprise and original attempt",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 const path=["stores",storeId,"connection","token"];
 const request=(actor="user-1",organization="org-b",extra={})=>new Request(`http://localhost/api/workbench/${path.join("/")}`,{method:"POST",headers:{cookie:`${WORKBENCH_COOKIE_NAME}=org-b`,Origin:"http://localhost","X-Expected-User-ID":actor,"X-Expected-Organization-ID":organization,"Content-Type":"application/json"},body:JSON.stringify({attemptId:operationKey,accessToken:"synthetic-token",...extra})});
 const valid=await buildWorkbenchUpstreamRequest(request(),path,"server-session-token","user-1");
 expect(valid).not.toBeInstanceOf(Response);
 if(!(valid instanceof Response)) {
  expect(new URL(valid.url).pathname).toBe(`/api/v1/workbench/stores/${storeId}/connection/token`);
  expect(JSON.parse(String(valid.init.body))).toEqual({attemptId:operationKey,accessToken:"synthetic-token"});
 }
 for(const invalid of [request("other"),request("user-1","other"),request("user-1","org-b",{mallId:123}),request("user-1","org-b",{appId:"other"})]) {
  const result=await buildWorkbenchUpstreamRequest(invalid,path,"server-session-token","user-1");
  expect(result).toBeInstanceOf(Response);
  expect((result as Response).status).toBeGreaterThanOrEqual(400);
 }
 vi.unstubAllEnvs();
});

describe("acquisition plan scope and request boundary",()=>{
 afterEach(()=>vi.unstubAllEnvs());
 const headers={cookie:`${WORKBENCH_COOKIE_NAME}=org-cookie`,"X-Expected-Organization-ID":"org-cookie","X-Expected-User-ID":"actor","Sec-Fetch-Site":"same-origin",Origin:"http://localhost","Content-Type":"application/json","Idempotency-Key":operationKey};
 it("admits bounded multiline creation but rejects foreign actor and unknown rule authority",async()=>{
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
  const path=["sourcing","1688","plans"];
  const request=(user="actor",body:unknown={mode:"product",inputs:["123","456"],autoTransfer:false})=>new Request(`http://localhost/api/workbench/${path.join("/")}`,{method:"POST",headers:{...headers,"X-Expected-User-ID":user},body:JSON.stringify(body)});
  const accepted=await buildWorkbenchUpstreamRequest(request(),path,"server-token","actor");expect(accepted).not.toBeInstanceOf(Response);
  if(!(accepted instanceof Response)){expect(accepted.responseContract).toBe("product-acquisition-plan-create");expect(JSON.parse(String(accepted.init.body))).toEqual({mode:"product",inputs:["123","456"],autoTransfer:false});}
  const foreign=await buildWorkbenchUpstreamRequest(request("other"),path,"server-token","actor");expect(foreign).toBeInstanceOf(Response);expect((foreign as Response).status).toBe(409);
  const invented=await buildWorkbenchUpstreamRequest(request("actor",{mode:"product",inputs:["123"],autoTransfer:false,rule:{maxPrice:"5"}}),path,"server-token","actor");expect((invented as Response).status).toBe(400);
 });
 it("allows only one canonical history cursor and no query on mutations",async()=>{
  const path=["sourcing","1688","plans"];
  const good=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${path.join("/")}?after=${operationKey}`,{headers}),path,"token","actor");expect(good).not.toBeInstanceOf(Response);
  if (!(good instanceof Response)) expect(new URL(good.url).searchParams.get("after")).toBe(operationKey);
  for(const suffix of [`?after=${operationKey}&after=${operationKey}`,"?after=bad","?limit=1000"]){const bad=await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${path.join("/")}${suffix}`,{headers}),path,"token","actor");expect((bad as Response).status).toBe(400);}
 });
});
const storePayload = {
  id: storeId,
  name: "Store",
  platform: "shein",
  region: "SG",
  externalStoreId: "external-1",
  recordStatus: "active", serviceStatus: "pending_activation" as const, serviceStartedAt: null, serviceExpiresAt: null,
  connectionStatus: "connected",
  version: 2,
  createdAt: "2026-08-30T01:02:03Z",
  updatedAt: "2026-08-30T02:03:04Z",
};

describe("TEMU Store request and response wiring", () => {
  const headers = {
    cookie: `${WORKBENCH_COOKIE_NAME}=org-b`,
    "X-Expected-Organization-ID": "org-b",
    "X-Expected-User-ID": "user-1",
    Origin: "http://localhost",
    "Content-Type": "application/json",
    "Idempotency-Key": operationKey,
  };
  afterEach(() => vi.unstubAllEnvs());

  it("forwards TEMU creation with its original platform and operation key", async () => {
    vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost");
    const input = { name: "TEMU trial", platform: "temu", region: "Unverified" };
    const result = await buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/stores", {
      method: "POST", headers, body: JSON.stringify(input),
    }), ["stores"], "server-token", "user-1");
    expect(result).not.toBeInstanceOf(Response);
    if (result instanceof Response) return;
    expect(JSON.parse(String(result.init.body))).toEqual(input);
    expect(new Headers(result.init.headers).get("Idempotency-Key")).toBe(operationKey);
    expect(new Headers(result.init.headers).get("X-Requested-Organization-ID")).toBe("org-b");
  });

  it("forwards the TEMU list filter", async () => {
    const result = await buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/stores?page=1&pageSize=20&platform=temu", {
      headers: { cookie: headers.cookie, "X-Expected-Organization-ID": "org-b", "X-Expected-User-ID": "user-1" },
    }), ["stores"], "server-token", "user-1");
    expect(result).not.toBeInstanceOf(Response);
    if (!(result instanceof Response)) expect(new URL(result.url).searchParams.get("platform")).toBe("temu");
  });

  it.each(["store-create", "store-item", "store-list"] as const)("accepts the current TEMU %s response", async (contract) => {
    const item = { ...storePayload, platform: "temu", connectionStatus: "disconnected" };
    const payload = contract === "store-list" ? { items: [item], pagination: { page: 1, pageSize: 20, total: 1 } } : item;
    const status = contract === "store-create" ? 201 : 200;
    const response = await buildWorkbenchBrowserResponse(Response.json(payload, { status }), contract);
    expect(response.status).toBe(status);
    expect(await response.json()).toEqual(payload);
  });

  it("keeps unsupported platforms outside the Store contract", async () => {
    vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost");
    const creation = await buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/stores", {
      method: "POST", headers, body: JSON.stringify({ name: "Invalid", platform: "other", region: "SG" }),
    }), ["stores"], "server-token", "user-1");
    expect((creation as Response).status).toBe(400);
    const response = await buildWorkbenchBrowserResponse(Response.json({ ...storePayload, platform: "other" }), "store-item");
    expect(response.status).toBe(502);
  });
});
const serviceLifecyclePayload = {
  storeId,
  recordStatus: "active",
  serviceStatus: "active",
  serviceStartedAt: "2026-09-05T01:02:03Z",
  serviceExpiresAt: "2026-10-05T01:02:03Z",
  version: 3,
  quantity: "1",
  resourceBalanceAfter: "2",
};

it("admits the official connection only for the captured user and same-origin write",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 const request=new Request(`http://localhost/api/workbench/stores/${storeId}/connection/query`,{method:"POST",headers:{cookie:`${WORKBENCH_COOKIE_NAME}=org-b`,Origin:"http://localhost","X-Expected-User-ID":"user-1","X-Expected-Organization-ID":"org-b","Content-Type":"application/json"},body:JSON.stringify({attemptId:operationKey})});
 const result=await buildWorkbenchUpstreamRequest(request,["stores",storeId,"connection","query"],"token","user-1");
 expect(result).not.toBeInstanceOf(Response);
});

describe("buildWorkbenchUpstreamRequest", () => {
  it("fails closed before reading a Store body when the captured Organization differs from the selection cookie", async () => {
    const request = new Request("http://localhost/api/workbench/stores", {
      method: "POST",
      headers: {
        cookie: "shuomi_effective_organization=org-cookie",
        "X-Expected-Organization-ID": "org-captured",
      },
      body: "{}",
    });

    const response = await buildWorkbenchUpstreamRequest(
      request,
      ["stores"],
      "token",
    );

    expect(response).toBeInstanceOf(Response);
    expect((response as Response).status).toBe(409);
    await expect((response as Response).json()).resolves.toMatchObject({
      code: "ORGANIZATION_CONTEXT_CHANGED",
    });
    expect(request.bodyUsed).toBe(false);
  });

  it.each([
    ["missing", undefined],
    ["empty", ""],
    ["comma-collapsed duplicate", "org-cookie, org-cookie"],
    ["unsafe", "org cookie"],
    ["oversized", `o${"x".repeat(128)}`],
  ])("rejects a %s Store expected Organization assertion", async (_name, expected) => {
    const headers = new Headers({ cookie: "shuomi_effective_organization=org-cookie" });
    if (expected !== undefined) headers.set("X-Expected-Organization-ID", expected);
    const response = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/stores?page=1", { method: "GET", headers }),
      ["stores"],
      "token",
    );
    expect(response).toBeInstanceOf(Response);
    expect((response as Response).status).toBe(409);
    await expect((response as Response).json()).resolves.toMatchObject({
      code: "ORGANIZATION_CONTEXT_CHANGED",
    });
  });

  it.each([
    ["list", "GET", ["stores"], "http://localhost/api/workbench/stores?page=1", {}, undefined],
    ["create", "POST", ["stores"], "http://localhost/api/workbench/stores", { "Idempotency-Key": operationKey }, JSON.stringify({ name: "Store", platform: "shein", region: "SG" })],
    ["get", "GET", ["stores", storeId], `http://localhost/api/workbench/stores/${storeId}`, {}, undefined],
    ["update", "PUT", ["stores", storeId], `http://localhost/api/workbench/stores/${storeId}`, { "If-Match": '"2"' }, JSON.stringify({ name: "Store", region: "SG" })],
    ["delete", "DELETE", ["stores", storeId], `http://localhost/api/workbench/stores/${storeId}`, { "Idempotency-Key": operationKey, "If-Match": '"2"' }, undefined],
    ["enable", "POST", ["stores", storeId, "enable"], `http://localhost/api/workbench/stores/${storeId}/enable`, { "If-Match": '"2"' }, undefined],
    ["disable", "POST", ["stores", storeId, "disable"], `http://localhost/api/workbench/stores/${storeId}/disable`, { "If-Match": '"2"' }, undefined],
  ] as const)("binds %s to match/mismatch/no-cookie Organization assertions", async (_name, method, path, url, routeHeaders, body) => {
    for (const [mode, headers] of [
      ["match", { cookie: `${WORKBENCH_COOKIE_NAME}=org-cookie`, "X-Expected-Organization-ID": "org-cookie", ...routeHeaders }],
      ["mismatch", { cookie: `${WORKBENCH_COOKIE_NAME}=org-cookie`, "X-Expected-Organization-ID": "org-other", ...routeHeaders }],
      ["no-cookie", { "X-Expected-Organization-ID": "org-cookie", ...routeHeaders }],
    ] as const) {
      const request = new Request(url, { method, headers, body });
      const result = await buildWorkbenchUpstreamRequest(request, [...path], "token");
      if (mode === "match") {
        expect(result).not.toBeInstanceOf(Response);
        if (!(result instanceof Response)) {
          expect(new Headers(result.init.headers).get("X-Requested-Organization-ID")).toBe("org-cookie");
          expect(new Headers(result.init.headers).get("X-Expected-Organization-ID")).toBeNull();
        }
      } else {
        expect(result).toBeInstanceOf(Response);
        expect((result as Response).status).toBe(409);
        expect(request.bodyUsed).toBe(false);
      }
    }
  });

  it("rejects actual duplicate and differently-cased expected Organization headers", async () => {
    const headers = new Headers([
      ["cookie", `${WORKBENCH_COOKIE_NAME}=org-cookie`],
      ["X-Expected-Organization-ID", "org-cookie"],
      ["x-expected-organization-id", "org-cookie"],
    ]);
    const result = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/stores?page=1", { method: "GET", headers }),
      ["stores"],
      "token",
    );
    expect(result).toBeInstanceOf(Response);
    expect((result as Response).status).toBe(409);
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.useRealTimers();
  });

  it("uses the trusted selection cookie and strips every browser-supplied identity header", async () => {
    vi.stubEnv(
      "LISTINGKIT_SERVICE_API_BASE",
      "https://service.example/api/v1/",
    );
    const request = new Request(
      "https://browser.example/api/workbench/context?redirect=https://attacker.example",
      {
        headers: {
          accept: "text/html",
          authorization: "Bearer browser-token",
          cookie: `${WORKBENCH_COOKIE_NAME}=org-cookie; other=value`,
          host: "attacker.example",
          "x-forwarded-host": "attacker.example",
          "x-requested-organization-id": "org-forged",
          "x-tenant-id": "tenant-forged",
          "x-user-id": "user-forged",
          "x-user-roles": "admin",
        },
      },
    );

    const result = await buildWorkbenchUpstreamRequest(
      request,
      ["context"],
      "server-token",
    );

    expect(result).not.toBeInstanceOf(Response);
    if (result instanceof Response) return;
    expect(result.url).toBe("https://service.example/api/v1/workbench/context");
    expect(result.init.method).toBe("GET");
    expect(result.init.body).toBeUndefined();
    const headers = new Headers(result.init.headers);
    expect(headers.get("X-Request-ID")).toMatch(/^[A-Za-z0-9][A-Za-z0-9._:/-]*$/);
    headers.delete("X-Request-ID");
    expect(Object.fromEntries(headers.entries())).toEqual({
      accept: "application/json",
      authorization: "Bearer server-token",
      "x-requested-organization-id": "org-cookie",
    });
  });

  it.each([
    ["preserves", "request-123/worker", "request-123/worker"],
    ["trims", " request-123 ", "request-123"],
    ["replaces unsafe", "request id", null],
    ["replaces oversized", "r" + "x".repeat(128), null],
  ])("%s a bounded request ID for the upstream", async (_name, incoming, expected) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/context", {
        headers: { "X-Request-ID": incoming },
      }),
      ["context"],
      "server-token",
    );
    expect(result).not.toBeInstanceOf(Response);
    if (result instanceof Response) return;
    const requestId = new Headers(result.init.headers).get("X-Request-ID");
    expect(requestId).toBeTruthy();
    if (expected) expect(requestId).toBe(expected);
    else expect(requestId).not.toBe(incoming);
    expect(new TextEncoder().encode(requestId ?? "").byteLength).toBeLessThanOrEqual(128);
  });

  it("canonicalizes the validated PUT body and uses the same organization for its trusted header", async () => {
    const request = new Request(
      "http://localhost/api/workbench/context/effective-organization",
      {
        method: "PUT",
        headers: {
          "content-type": "application/json",
          "x-requested-organization-id": "org-forged",
        },
        body: '{ "organizationId" : "  org-body  " }',
      },
    );

    const result = await buildWorkbenchUpstreamRequest(
      request,
      ["context", "effective-organization"],
      "server-token",
    );

    expect(result).not.toBeInstanceOf(Response);
    if (result instanceof Response) return;
    expect(result.url).toBe(
      "http://localhost:8085/api/v1/workbench/context/effective-organization",
    );
    expect(result.init.body).toBe('{"organizationId":"org-body"}');
    const headers = new Headers(result.init.headers);
    expect(headers.get("Content-Type")).toBe("application/json");
    expect(headers.get("X-Requested-Organization-ID")).toBe("org-body");
  });

  it.each([
    ["unknown field", '{"organizationId":"org-a","extra":true}'],
    ["case-variant field", '{"OrganizationId":"org-a"}'],
    ["duplicate field", '{"organizationId":"org-a","organizationId":"org-b"}'],
    ["blank field", '{"organizationId":"   "}'],
    ["trailing JSON", '{"organizationId":"org-a"} {}'],
  ])("rejects a PUT body with a %s", async (_name, body) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request(
        "http://localhost/api/workbench/context/effective-organization",
        { method: "PUT", body },
      ),
      ["context", "effective-organization"],
      "server-token",
    );

    expect(result).toBeInstanceOf(Response);
    if (!(result instanceof Response)) return;
    expect(result.status).toBe(400);
    await expect(result.json()).resolves.toMatchObject({
      code: "INVALID_REQUEST",
    });
  });

  it.each([
    ["non-breaking space", '\u00a0{"organizationId":"org-a"}'],
    ["line separator", '\u2028{"organizationId":"org-a"}'],
  ])("rejects JSON surrounded by %s", async (_name, body) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request(
        "http://localhost/api/workbench/context/effective-organization",
        { method: "PUT", body },
      ),
      ["context", "effective-organization"],
      "server-token",
    );

    expect(result).toBeInstanceOf(Response);
    if (!(result instanceof Response)) return;
    expect(result.status).toBe(400);
    await expect(result.json()).resolves.toMatchObject({
      code: "INVALID_REQUEST",
    });
  });

  it.each([
    ["carriage return", '{"organizationId":"org\\u000dvalue"}'],
    ["NUL", '{"organizationId":"org\\u0000value"}'],
    [
      "overlong value",
      JSON.stringify({ organizationId: `o${"r".repeat(128)}` }),
    ],
  ])(
    "returns stable JSON for a %s in the PUT organization ID",
    async (_name, body) => {
      const result = await buildWorkbenchUpstreamRequest(
        new Request(
          "http://localhost/api/workbench/context/effective-organization",
          { method: "PUT", body },
        ),
        ["context", "effective-organization"],
        "server-token",
      );

      expect(result).toBeInstanceOf(Response);
      if (!(result instanceof Response)) return;
      expect(result.status).toBe(400);
      expect((await result.text()).length).toBeLessThan(256);
    },
  );

  it("returns stable JSON for an unsafe percent-decoded selection cookie", async () => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/context", {
        headers: {
          cookie: `${WORKBENCH_COOKIE_NAME}=org%0Dvalue`,
        },
      }),
      ["context"],
      "server-token",
    );

    expect(result).toBeInstanceOf(Response);
    if (!(result instanceof Response)) return;
    expect(result.status).toBe(400);
    await expect(result.json()).resolves.toMatchObject({
      code: "INVALID_REQUEST",
    });
  });

  it("returns stable JSON for a malformed percent-encoded selection cookie", async () => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/context", {
        headers: {
          cookie: `${WORKBENCH_COOKIE_NAME}=org%ZZvalue`,
        },
      }),
      ["context"],
      "server-token",
    );

    expect(result).toBeInstanceOf(Response);
    if (!(result instanceof Response)) return;
    expect(result.status).toBe(400);
    await expect(result.json()).resolves.toMatchObject({
      code: "INVALID_REQUEST",
    });
  });

  it("rejects a client body larger than 4 KiB before constructing an upstream request", async () => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request(
        "http://localhost/api/workbench/context/effective-organization",
        {
          method: "PUT",
          body: JSON.stringify({ organizationId: "x".repeat(4097) }),
        },
      ),
      ["context", "effective-organization"],
      "server-token",
    );

    expect(result).toBeInstanceOf(Response);
    if (!(result instanceof Response)) return;
    expect(result.status).toBe(413);
  });

  it("cancels a client body rejected by its oversized Content-Length", async () => {
    const cancel = vi.fn();
    const result = await buildWorkbenchUpstreamRequest(
      {
        method: "PUT",
        headers: new Headers({ "content-length": "4097" }),
        body: new ReadableStream<Uint8Array>({ cancel }),
      } as Request,
      ["context", "effective-organization"],
      "server-token",
    );

    expect(result).toBeInstanceOf(Response);
    if (!(result instanceof Response)) return;
    expect(result.status).toBe(413);
    expect(cancel).toHaveBeenCalledOnce();
  });

  it("times out and cancels a client body that never finishes", async () => {
    vi.useFakeTimers();
    const cancel = vi.fn();
    let streamController:
      ReadableStreamDefaultController<Uint8Array> | undefined;
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        streamController = controller;
        controller.enqueue(
          new TextEncoder().encode('{"organizationId":"org-a"}'),
        );
      },
      cancel,
    });
    const pending = buildWorkbenchUpstreamRequest(
      {
        method: "PUT",
        headers: new Headers(),
        body,
      } as Request,
      ["context", "effective-organization"],
      "server-token",
    );
    let result: Awaited<typeof pending> | undefined;
    void pending.then((value) => {
      result = value;
    });

    await vi.advanceTimersByTimeAsync(15_000);
    await Promise.resolve();
    try {
      expect(result).toBeInstanceOf(Response);
      if (!(result instanceof Response)) return;
      expect(result.status).toBe(408);
      await expect(result.json()).resolves.toMatchObject({
        code: "INVALID_REQUEST",
      });
      expect(cancel).toHaveBeenCalledOnce();
    } finally {
      if (!result) {
        streamController?.close();
        await pending;
      }
    }
  });

  it("returns at the body deadline even when stream cancellation cleanup stalls", async () => {
    vi.useFakeTimers();
    const cancel = vi.fn(() => new Promise<void>(() => undefined));
    const body = new ReadableStream<Uint8Array>({ cancel });
    const pending = buildWorkbenchUpstreamRequest(
      {
        method: "PUT",
        headers: new Headers(),
        body,
      } as Request,
      ["context", "effective-organization"],
      "server-token",
    );
    let result: Awaited<typeof pending> | undefined;
    void pending.then((value) => {
      result = value;
    });

    await vi.advanceTimersByTimeAsync(15_000);
    await Promise.resolve();

    expect(cancel).toHaveBeenCalledOnce();
    expect(result).toBeInstanceOf(Response);
  });

  it.each([
    ["GET", ["context", "effective-organization"]],
    ["PUT", ["context"]],
    ["GET", ["context", ".."]],
    ["GET", ["https:%2F%2Fattacker.example"]],
  ])("rejects non-allowlisted %s path %j", async (method, path) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/anything", { method }),
      path,
      "server-token",
    );

    expect(result).toBeInstanceOf(Response);
    if (!(result instanceof Response)) return;
    expect(result.status).toBe(404);
  });
});

describe("buildWorkbenchBrowserResponse", () => {
  it.each([true, false])("forwards the validated Store service funding projection %s without exposing upstream headers", async allowed => {
    const payload = { ...contextPayload, organizations: contextPayload.organizations.map(org => ({ ...org, capabilities: { "workbench.source_account.manage": false, "workbench.chat.use": false, storeServiceEnterpriseFunding: allowed } })) };
    const response = await buildWorkbenchBrowserResponse(Response.json(payload, { headers: { "set-cookie": "private=value" } }));
    expect(response.status).toBe(200);
    await expect(response.json()).resolves.toEqual(payload);
    expect(response.headers.get("set-cookie")).not.toContain("private=value");
  });
  it("preserves a validated error status and body while forcing safe response headers", async () => {
    const payload = {
      code: "ORGANIZATION_SUSPENDED",
      message: "Organization is suspended",
      requestId: "req-body",
      fieldErrors: [],
    };
    const upstream = Response.json(payload, {
      status: 403,
      headers: {
        "cache-control": "no-store",
        etag: '"context-1"',
        location: "https://attacker.example",
        "set-cookie": "upstream-secret=value",
        "x-request-id": "req-header",
        connection: "close",
      },
    });

    const response = await buildWorkbenchBrowserResponse(upstream);

    expect(response.status).toBe(403);
    await expect(response.json()).resolves.toEqual(payload);
    expect(response.headers.get("Content-Type")).toBe("application/json");
    expect(response.headers.get("Cache-Control")).toBe("private, no-store");
    expect(response.headers.get("X-Content-Type-Options")).toBe("nosniff");
    expect(response.headers.get("ETag")).toBeNull();
    expect(response.headers.get("X-Request-ID")).toBeNull();
    expect(response.headers.get("Location")).toBeNull();
    expect(response.headers.get("Connection")).toBeNull();
    expect(response.headers.get("Set-Cookie")).toBeNull();
  });

  it.each([
    ["partial context", { effectiveOrganizationId: "org-b" }],
    [
      "sole-Organization context without its required effective selection",
      {
        ...contextPayload,
        effectiveOrganizationId: null,
        selectionRequired: false,
      },
    ],
    ["unknown success field", { ...contextPayload, accessToken: "unsafe" }],
    [
      "duplicate organization",
      {
        ...contextPayload,
        organizations: [
          contextPayload.organizations[0],
          contextPayload.organizations[0],
        ],
      },
    ],
  ])(
    "maps an invalid %s success envelope to stable 502 JSON",
    async (_name, payload) => {
      const response = await buildWorkbenchBrowserResponse(
        Response.json(payload),
      );

      expect(response.status).toBe(502);
      expect(response.headers.get("Content-Type")).toBe("application/json");
      expect(response.headers.get("Cache-Control")).toBe("private, no-store");
      expect(response.headers.get("X-Content-Type-Options")).toBe("nosniff");
      await expect(response.json()).resolves.toEqual({
        code: "DEPENDENCY_UNAVAILABLE",
        message: "Workbench upstream response is invalid",
        requestId: "",
        fieldErrors: [],
      });
    },
  );

  it.each([
    [
      "unknown error field",
      {
        code: "PERMISSION_DENIED",
        message: "Denied",
        requestId: "req-1",
        fieldErrors: [],
        token: "unsafe",
      },
    ],
    [
      "malformed field errors",
      {
        code: "PERMISSION_DENIED",
        message: "Denied",
        requestId: "req-1",
        fieldErrors: ["unsafe"],
      },
    ],
  ])(
    "maps an invalid %s envelope to stable 502 JSON",
    async (_name, payload) => {
      const response = await buildWorkbenchBrowserResponse(
        Response.json(payload, { status: 403 }),
      );

      expect(response.status).toBe(502);
      await expect(response.json()).resolves.toMatchObject({
        code: "DEPENDENCY_UNAVAILABLE",
      });
    },
  );

  it.each([
    [
      "duplicate context success key",
      new Response(
        '{"user":{"id":"user-1"},"homeOrganizationId":"org-a","effectiveOrganizationId":"org-a","effectiveOrganizationId":"org-b","selectionRequired":false,"organizations":[{"id":"org-a","name":"Organization A","roles":[]},{"id":"org-b","name":"Organization B","roles":[]}]}',
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    ],
    [
      "duplicate context error key",
      new Response(
        '{"code":"ORGANIZATION_ACCESS_DENIED","code":"DEPENDENCY_UNAVAILABLE","message":"Denied","requestId":"req-duplicate","fieldErrors":[]}',
        { status: 403, headers: { "Content-Type": "application/json" } },
      ),
    ],
  ])(
    "rejects %s before accepting the parsed payload",
    async (_name, upstream) => {
      const response = await buildWorkbenchBrowserResponse(upstream);

      expect(response.status).toBe(502);
      await expect(response.json()).resolves.toMatchObject({
        code: "DEPENDENCY_UNAVAILABLE",
      });
    },
  );

  it.each([
    [
      "success status carrying an error",
      Response.json({
        code: "PERMISSION_DENIED",
        message: "Denied",
        requestId: "",
        fieldErrors: [],
      }),
    ],
    [
      "error status carrying a context",
      Response.json(contextPayload, { status: 403 }),
    ],
    [
      "unexpected success status",
      Response.json(contextPayload, { status: 201 }),
    ],
  ])("rejects a body/status mismatch: %s", async (_name, upstream) => {
    const response = await buildWorkbenchBrowserResponse(upstream);
    expect(response.status).toBe(502);
    await expect(response.json()).resolves.toMatchObject({
      code: "DEPENDENCY_UNAVAILABLE",
    });
  });

  it.each([
    ["permission denied", "PERMISSION_DENIED", 404],
    ["Store not found", "STORE_NOT_FOUND", 503],
    ["dependency unavailable", "DEPENDENCY_UNAVAILABLE", 500],
  ])("maps a known error/status mismatch to stable 502: %s", async (_name, code, status) => {
    const response = await buildWorkbenchBrowserResponse(
      Response.json(
        { code, message: "mismatched", requestId: "req-1", fieldErrors: [] },
        { status },
      ),
    );

    expect(response.status).toBe(502);
    await expect(response.json()).resolves.toMatchObject({
      code: "DEPENDENCY_UNAVAILABLE",
    });
  });

  it("rejects invalid UTF-8 before JSON parsing", async () => {
    const response = await buildWorkbenchBrowserResponse(
      new Response(new Uint8Array([0xff, 0xfe]), { status: 200 }),
    );

    expect(response.status).toBe(502);
    await expect(response.json()).resolves.toMatchObject({
      code: "DEPENDENCY_UNAVAILABLE",
    });
  });

  it("sets the HttpOnly session cookie from Go's successful effective organization", async () => {
    vi.stubEnv("NODE_ENV", "production");
    const response = await buildWorkbenchBrowserResponse(
      Response.json(contextPayload),
    );

    const cookie = response.headers.get("Set-Cookie");
    expect(cookie).toContain(`${WORKBENCH_COOKIE_NAME}=org-b`);
    expect(cookie).toContain("Path=/");
    expect(cookie).toContain("HttpOnly");
    expect(cookie).toContain("Secure");
    expect(cookie).toContain("SameSite=lax");
    expect(cookie).not.toContain("Domain=");
  });

  it("does not change the cookie after an ordinary failed switch", async () => {
    const response = await buildWorkbenchBrowserResponse(
      Response.json(
        {
          code: "ORGANIZATION_SUSPENDED",
          message: "Organization is suspended",
          requestId: "req-1",
          fieldErrors: [],
        },
        { status: 403 },
      ),
      "context-switch",
    );

    expect(response.headers.get("Set-Cookie")).toBeNull();
  });

  it.each([
    ["context", "context", "ORGANIZATION_ACCESS_REVOKED"],
    ["context", "context", "ORGANIZATION_ACCESS_DENIED"],
    ["Store list", "store-list", "ORGANIZATION_ACCESS_REVOKED"],
    ["Store list", "store-list", "ORGANIZATION_ACCESS_DENIED"],
    ["Store item", "store-item", "ORGANIZATION_ACCESS_REVOKED"],
    ["Store item", "store-item", "ORGANIZATION_ACCESS_DENIED"],
    ["Store delete", "store-delete", "ORGANIZATION_ACCESS_REVOKED"],
    ["Store delete", "store-delete", "ORGANIZATION_ACCESS_DENIED"],
  ] as const)(
    "clears a stale selection when %s returns %s",
    async (_name, contract, code) => {
      const response = await buildWorkbenchBrowserResponse(
        Response.json(
          {
            code,
            message: "Access lost",
            requestId: "req-1",
            fieldErrors: [],
          },
          { status: 403 },
        ),
        contract,
      );

      expect(response.headers.get("Set-Cookie")).toContain(
        `${WORKBENCH_COOKIE_NAME}=;`,
      );
      expect(response.headers.get("Set-Cookie")).toContain("Max-Age=0");
      expect(response.headers.get("Set-Cookie")).toContain("HttpOnly");
    },
  );

  it("clears a stale selection when a zero-Organization context has no effective organization", async () => {
    const response = await buildWorkbenchBrowserResponse(
      Response.json({
        ...contextPayload,
        effectiveOrganizationId: null,
        organizations: [],
      }),
    );

    expect(response.headers.get("Set-Cookie")).toContain(
      `${WORKBENCH_COOKIE_NAME}=;`,
    );
    expect(response.headers.get("Set-Cookie")).toContain("Max-Age=0");
  });

  it("maps a response larger than 1 MiB to a bounded 502 error", async () => {
    const upstream = new Response("x".repeat(1024 * 1024 + 1), {
      status: 200,
      headers: { "content-type": "application/json" },
    });

    const response = await buildWorkbenchBrowserResponse(upstream);
    const text = await response.text();

    expect(response.status).toBe(502);
    expect(text.length).toBeLessThan(1024);
    expect(JSON.parse(text)).toMatchObject({ code: "DEPENDENCY_UNAVAILABLE" });
  });

  it("cancels an upstream body rejected by its oversized Content-Length", async () => {
    const cancel = vi.fn();
    const upstream = new Response(new ReadableStream<Uint8Array>({ cancel }), {
      status: 200,
      headers: {
        "content-length": String(1024 * 1024 + 1),
        "content-type": "application/json",
      },
    });

    const response = await buildWorkbenchBrowserResponse(upstream);

    expect(response.status).toBe(502);
    expect(cancel).toHaveBeenCalledOnce();
  });

  it("maps an unsafe effective organization from upstream to a bounded 502", async () => {
    const response = await buildWorkbenchBrowserResponse(
      Response.json({
        ...contextPayload,
        effectiveOrganizationId: "org\rvalue",
      }),
    );
    const text = await response.text();

    expect(response.status).toBe(502);
    expect(response.headers.get("Set-Cookie")).toBeNull();
    expect(text.length).toBeLessThan(256);
    expect(JSON.parse(text)).toMatchObject({ code: "DEPENDENCY_UNAVAILABLE" });
  });
});

describe("strict Store Center request boundary", () => {
  const storeHeaders = (headers: HeadersInit = {}) => ({
    cookie: `${WORKBENCH_COOKIE_NAME}=org-cookie`,
    "X-Expected-Organization-ID": "org-cookie",
    ...headers,
  });
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it.each([
    {
      name: "list",
      method: "GET",
      path: ["stores"],
      url: "http://localhost/api/workbench/stores?page=2&pageSize=50&platform=shein&status=active",
      headers: {},
      body: undefined,
      wantURL:
        "http://localhost:8085/api/v1/workbench/stores?page=2&pageSize=50&platform=shein&status=active",
      contract: "store-list",
    },
    {
      name: "create",
      method: "POST",
      path: ["stores"],
      url: "http://localhost/api/workbench/stores",
      headers: { "Idempotency-Key": operationKey },
      body: JSON.stringify({
        name: " Store ",
        platform: "shein",
        region: " SG ",
        externalStoreId: " external-1 ",
      }),
      wantURL: "http://localhost:8085/api/v1/workbench/stores",
      contract: "store-create",
    },
    {
      name: "get",
      method: "GET",
      path: ["stores", storeId],
      url: `http://localhost/api/workbench/stores/${storeId}`,
      headers: {},
      body: undefined,
      wantURL: `http://localhost:8085/api/v1/workbench/stores/${storeId}`,
      contract: "store-item",
    },
    {
      name: "update",
      method: "PUT",
      path: ["stores", storeId],
      url: `http://localhost/api/workbench/stores/${storeId}`,
      headers: { "If-Match": '"2"' },
      body: JSON.stringify({ name: " Store ", region: " SG " }),
      wantURL: `http://localhost:8085/api/v1/workbench/stores/${storeId}`,
      contract: "store-item",
    },
    {
      name: "delete",
      method: "DELETE",
      path: ["stores", storeId],
      url: `http://localhost/api/workbench/stores/${storeId}`,
      headers: {
        "Idempotency-Key": operationKey,
        "If-Match": '"2"',
      },
      body: undefined,
      wantURL: `http://localhost:8085/api/v1/workbench/stores/${storeId}`,
      contract: "store-delete",
    },
    ...["enable", "disable"].map((action) => ({
      name: action,
      method: "POST",
      path: ["stores", storeId, action],
      url: `http://localhost/api/workbench/stores/${storeId}/${action}`,
      headers: { "If-Match": '"2"' },
      body: undefined,
      wantURL: `http://localhost:8085/api/v1/workbench/stores/${storeId}/${action}`,
      contract: "store-item",
    })),
  ])("maps the exact $name route through one typed descriptor", async (testCase) => {
    const requestHeaders = new Headers({
      cookie: `${WORKBENCH_COOKIE_NAME}=org-cookie`,
      "X-Expected-Organization-ID": "org-cookie",
      authorization: "Bearer browser-secret",
      "x-requested-organization-id": "org-forged",
      "x-tenant-id": "tenant-forged",
      "x-subject-id": "subject-forged",
      "x-forwarded-for": "127.0.0.1",
    });
    for (const [name, value] of Object.entries(testCase.headers)) {
      if (value !== undefined) requestHeaders.set(name, value);
    }
    const request = new Request(testCase.url, {
      method: testCase.method,
      headers: requestHeaders,
      body: testCase.body,
    });

    const result = await buildWorkbenchUpstreamRequest(
      request,
      testCase.path,
      "server-token",
    );

    expect(result).not.toBeInstanceOf(Response);
    if (result instanceof Response) return;
    expect(result.url).toBe(testCase.wantURL);
    expect(result.init.method).toBe(testCase.method);
    expect(result.responseContract).toBe(testCase.contract);
    const headers = new Headers(result.init.headers);
    expect(headers.get("Authorization")).toBe("Bearer server-token");
    expect(headers.get("X-Requested-Organization-ID")).toBe("org-cookie");
    expect(headers.get("X-Expected-Organization-ID")).toBeNull();
    expect(headers.get("Cookie")).toBeNull();
    expect(headers.get("X-Tenant-ID")).toBeNull();
    expect(headers.get("X-Subject-ID")).toBeNull();
    expect(headers.get("X-Forwarded-For")).toBeNull();
    expect(headers.get("Idempotency-Key")).toBe(
      testCase.name === "create" || testCase.name === "delete"
        ? operationKey
        : null,
    );
    expect(headers.get("If-Match")).toBe(
      ["update", "delete", "enable", "disable"].includes(testCase.name)
        ? '"2"'
        : null,
    );
    if (testCase.name === "create") {
      expect(result.init.body).toBe(
        JSON.stringify({
          name: "Store",
          platform: "shein",
          region: "SG",
          externalStoreId: "external-1",
        }),
      );
    }
    if (testCase.name === "update") {
      expect(result.init.body).toBe(
        JSON.stringify({ name: "Store", region: "SG" }),
      );
    }
  });

  it.each([
    ["uppercase UUID", ["stores", storeId.toUpperCase()]],
    ["nil UUID", ["stores", "00000000-0000-0000-0000-000000000000"]],
    ["invalid version", ["stores", "11111111-1111-6111-8111-111111111111"]],
    ["invalid variant", ["stores", "11111111-1111-4111-7111-111111111111"]],
    ["encoded slash", ["stores", "%2f"]],
    ["decoded slash", ["stores", `prefix/${storeId}`]],
    ["decoded backslash", ["stores", `prefix\\${storeId}`]],
    ["dot segment", ["stores", ".."]],
    ["empty segment", ["stores", ""]],
    ["trailing segment", ["stores", storeId, "extra"]],
    ["repeated stores segment", ["stores", "stores", storeId]],
  ])("rejects the %s path before fetch", async (_name, path) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/stores", { method: "GET" }),
      path,
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(404);
  });

  it("rejects an alternate percent-encoding of an otherwise canonical Store UUID", async () => {
    const encodedStoreId = `%31${storeId.slice(1)}`;
    const result = await buildWorkbenchUpstreamRequest(
      new Request(`http://localhost/api/workbench/stores/${encodedStoreId}`, {
        method: "GET", headers: storeHeaders(),
      }),
      ["stores", storeId],
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(404);
  });

  it.each([
    ["PUT collection", "PUT", ["stores"]],
    ["DELETE collection", "DELETE", ["stores"]],
    ["POST item", "POST", ["stores", storeId]],
    ["GET action", "GET", ["stores", storeId, "enable"]],
    ["PUT action", "PUT", ["stores", storeId, "disable"]],
    ["unknown action", "POST", ["stores", storeId, "archive"]],
  ])("rejects non-allowlisted Store method/path: %s", async (_name, method, path) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/stores", { method }),
      path,
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(404);
  });

  it.each([
    "page=0",
    "page=01",
    "page=+1",
    "page=9007199254740992",
    "pageSize=0",
    "pageSize=101",
    "pageSize=01",
    "platform=amazon",
    "status=unknown",
    "page=1&page=2",
    "organizationId=org-forged",
    "organization_id=org-forged",
    "tenantId=tenant-forged",
    "unknown=value",
  ])("rejects invalid Store list query %s", async (query) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request(`http://localhost/api/workbench/stores?${query}`, {
        method: "GET",
        headers: storeHeaders(),
      }),
      ["stores"],
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(400);
  });

  it("rejects a rebuilt Store query larger than 2 KiB", async () => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request(
        `http://localhost/api/workbench/stores?platform=${"s".repeat(2100)}`,
        { method: "GET", headers: storeHeaders() },
      ),
      ["stores"],
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(400);
  });

  it.each([
    ["create", "POST", ["stores"], { "Idempotency-Key": operationKey }, JSON.stringify({ name: "A", platform: "shein", region: "SG" })],
    ["item", "GET", ["stores", storeId], {}, undefined],
    ["update", "PUT", ["stores", storeId], { "If-Match": '"2"' }, JSON.stringify({ name: "A", region: "SG" })],
    ["delete", "DELETE", ["stores", storeId], { "Idempotency-Key": operationKey, "If-Match": '"2"' }, undefined],
    ["action", "POST", ["stores", storeId, "enable"], { "If-Match": '"2"' }, undefined],
  ] as const)("rejects query input on Store %s", async (_name, method, path, headers, body) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request(
        `http://localhost/api/workbench/${path.join("/")}?organizationId=org-forged`,
        { method, headers: storeHeaders(headers), body },
      ),
      [...path],
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(400);
  });

  it.each([
    ["duplicate create key", `{"name":"A","name":"B","platform":"shein","region":"SG"}`],
    ["unknown create key", `{"name":"A","platform":"shein","region":"SG","organizationId":"org-forged"}`],
    ["case variant", `{"Name":"A","platform":"shein","region":"SG"}`],
    ["missing required", `{"name":"A","platform":"shein"}`],
    ["non-string", `{"name":1,"platform":"shein","region":"SG"}`],
    ["trailing JSON", `{"name":"A","platform":"shein","region":"SG"}{}`],
    ["comment", `{"name":"A","platform":"shein","region":"SG"/*x*/}`],
    ["trailing comma", `{"name":"A","platform":"shein","region":"SG",}`],
    ["blank", `{"name":"  ","platform":"shein","region":"SG"}`],
    ["control", `{"name":"A\\u0000","platform":"shein","region":"SG"}`],
    ["name too long", JSON.stringify({ name: "界".repeat(121), platform: "shein", region: "SG" })],
    ["region too long", JSON.stringify({ name: "A", platform: "shein", region: "界".repeat(65) })],
    ["external id too long", JSON.stringify({ name: "A", platform: "shein", region: "SG", externalStoreId: "界".repeat(129) })],
  ])("rejects invalid create body: %s", async (_name, body) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/stores", {
        method: "POST",
        headers: storeHeaders({ "Idempotency-Key": operationKey }),
        body,
      }),
      ["stores"],
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(400);
  });

  it.each([
    ["duplicate key", `{"name":"A","name":"B","region":"SG"}`],
    ["unknown key", `{"name":"A","region":"SG","platform":"shein"}`],
    ["missing key", `{"name":"A"}`],
    ["non-string", `{"name":"A","region":1}`],
    ["blank", `{"name":"A","region":"  "}`],
  ])("rejects invalid update body: %s", async (_name, body) => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request(`http://localhost/api/workbench/stores/${storeId}`, {
        method: "PUT",
        headers: storeHeaders({ "If-Match": '"2"' }),
        body,
      }),
      ["stores", storeId],
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(400);
  });

  it("rejects invalid UTF-8 and oversized Store bodies", async () => {
    const invalidUTF8 = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/stores", {
        method: "POST",
        headers: storeHeaders({ "Idempotency-Key": operationKey }),
        body: new Uint8Array([0xff]),
      }),
      ["stores"],
      "server-token",
    );
    expect(invalidUTF8).toBeInstanceOf(Response);
    if (invalidUTF8 instanceof Response) expect(invalidUTF8.status).toBe(400);

    const oversized = await buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/stores", {
        method: "POST",
        headers: storeHeaders({ "Idempotency-Key": operationKey }),
        body: "x".repeat(16 * 1024 + 1),
      }),
      ["stores"],
      "server-token",
    );
    expect(oversized).toBeInstanceOf(Response);
    if (oversized instanceof Response) expect(oversized.status).toBe(413);
  });

  it.each([
    ["create missing idempotency", "POST", ["stores"], {}],
    ["create malformed idempotency", "POST", ["stores"], { "Idempotency-Key": storeId.toUpperCase() }],
    ["create repeated idempotency", "POST", ["stores"], { "Idempotency-Key": `${operationKey}, ${operationKey}` }],
    ["create nil idempotency", "POST", ["stores"], { "Idempotency-Key": "00000000-0000-0000-0000-000000000000" }],
    ["update missing If-Match", "PUT", ["stores", storeId], {}],
    ["update weak If-Match", "PUT", ["stores", storeId], { "If-Match": 'W/"2"' }],
    ["update list If-Match", "PUT", ["stores", storeId], { "If-Match": '"2", "3"' }],
    ["update leading-zero If-Match", "PUT", ["stores", storeId], { "If-Match": '"02"' }],
    ["update unsafe If-Match", "PUT", ["stores", storeId], { "If-Match": '"9007199254740992"' }],
    ["delete missing idempotency", "DELETE", ["stores", storeId], { "If-Match": '"2"' }],
    ["delete missing If-Match", "DELETE", ["stores", storeId], { "Idempotency-Key": operationKey }],
  ])("rejects required Store header contract: %s", async (_name, method, path, headers) => {
    const body = method === "POST" ? JSON.stringify({ name: "A", platform: "shein", region: "SG" }) : method === "PUT" ? JSON.stringify({ name: "A", region: "SG" }) : undefined;
    const result = await buildWorkbenchUpstreamRequest(
      new Request(`http://localhost/api/workbench/${path.join("/")}`, {
        method,
        headers: storeHeaders(headers),
        body,
      }),
      path as string[],
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(400);
  });

  it.each(["enable", "disable"])(
    "rejects any body on the %s action",
    async (action) => {
      const result = await buildWorkbenchUpstreamRequest(
        new Request(`http://localhost/api/workbench/stores/${storeId}/${action}`, {
          method: "POST",
          headers: storeHeaders({ "If-Match": '"2"' }),
          body: "{}",
        }),
        ["stores", storeId, action],
        "server-token",
      );
      expect(result).toBeInstanceOf(Response);
      if (result instanceof Response) expect(result.status).toBe(400);
    },
  );

  it("rejects any body on delete", async () => {
    const result = await buildWorkbenchUpstreamRequest(
      new Request(`http://localhost/api/workbench/stores/${storeId}`, {
        method: "DELETE",
        headers: storeHeaders({
          "Idempotency-Key": operationKey,
          "If-Match": '"2"',
        }),
        body: "x",
      }),
      ["stores", storeId],
      "server-token",
    );
    expect(result).toBeInstanceOf(Response);
    if (result instanceof Response) expect(result.status).toBe(400);
  });

  it.each(["activate", "renew", "reactivate"])("admits %s service actions with captured user, original key and version", async (action) => {
    vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
    const result = await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/stores/${storeId}/${action}`, { method: "POST", headers: storeHeaders({Origin:"http://localhost","X-Expected-User-ID":"user-1","Idempotency-Key":operationKey,"If-Match":'"2"',"Content-Type":"application/json"}), body: action === "activate" ? "{}":'{"periods":1}' }), ["stores", storeId, action], "server-token","user-1");
    expect(result).not.toBeInstanceOf(Response);
    if (!(result instanceof Response)) expect((result.init.headers as Headers).get("Idempotency-Key")).toBe(operationKey);
  });

});

describe("strict Store Center response boundary", () => {
  const rawStore = JSON.stringify(storePayload);
  const rawList = JSON.stringify({
    items: [storePayload],
    pagination: { page: 1, pageSize: 20, total: 1 },
  });

  it("accepts only the exact service lifecycle success projection for the requested Store", async () => {
    const accepted = await buildWorkbenchBrowserResponse(
      Response.json(serviceLifecyclePayload),
      "store-service-lifecycle",
      storeId,
    );
    expect(accepted.status).toBe(200);
    await expect(accepted.json()).resolves.toEqual(serviceLifecyclePayload);

    for (const payload of [
      { ...serviceLifecyclePayload, storeId: operationKey },
      { ...serviceLifecyclePayload, recordStatus: "deleted" },
      { ...serviceLifecyclePayload, serviceStatus: "expired" },
      { ...serviceLifecyclePayload, quantity: "01" },
      { ...serviceLifecyclePayload, quantity: "13" },
      { ...serviceLifecyclePayload, resourceBalanceAfter: "-1" },
      {
        ...serviceLifecyclePayload,
        resourceBalanceAfter: "9223372036854775808",
      },
      { ...serviceLifecyclePayload, serviceStartedAt: null },
      { ...serviceLifecyclePayload, secret: "credential" },
    ]) {
      const rejected = await buildWorkbenchBrowserResponse(
        Response.json(payload),
        "store-service-lifecycle",
        storeId,
      );
      expect(rejected.status).toBe(502);
    }
  });

  it.each([
    ["STORE_SERVICE_STATE_CORRUPT", 409],
    ["STORE_CONNECTION_UNAVAILABLE", 503],
    ["SHOPIFY_SERVICE_CHARGE_REJECTED", 422],
    ["STORE_CONNECTION_NOT_CONNECTED", 422],
    ["RESOURCE_QUANTITY_INVALID", 422],
    ["RESOURCE_INSUFFICIENT_BALANCE", 409],
    ["IDEMPOTENCY_KEY_CONFLICT", 409],
    ["RESOURCE_CONCURRENCY_RETRY", 503],
  ] as const)(
    "preserves %s only with its documented HTTP status",
    async (code, status) => {
      const payload = { code, message: "safe", requestId: "req-1", fieldErrors: [] };
      const accepted = await buildWorkbenchBrowserResponse(
        Response.json(payload, { status }),
        "store-service-lifecycle",
        storeId,
      );
      expect(accepted.status).toBe(status);
      await expect(accepted.json()).resolves.toEqual(payload);

      const rejected = await buildWorkbenchBrowserResponse(
        Response.json(payload, { status: status === 503 ? 409 : 503 }),
        "store-service-lifecycle",
        storeId,
      );
      expect(rejected.status).toBe(502);
      await expect(rejected.json()).resolves.toMatchObject({
        code: "DEPENDENCY_UNAVAILABLE",
      });
    },
  );

  it.each(["array", "object"] as const)(
    "maps a Store success DTO with a 4000-level unknown %s to bounded 502 without rejecting",
    async (kind) => {
      const depth = 4_000;
      const nested =
        kind === "array"
          ? `${"[".repeat(depth)}0${"]".repeat(depth)}`
          : `${'{"value":'.repeat(depth)}0${"}".repeat(depth)}`;
      const raw = `${rawStore.slice(0, -1)},"unknown":${nested}}`;

      const response = await buildWorkbenchBrowserResponse(
        new Response(raw),
        "store-item",
      );
      const text = await response.text();

      expect(response.status).toBe(502);
      expect(text.length).toBeLessThan(1024);
      expect(JSON.parse(text)).toMatchObject({
        code: "DEPENDENCY_UNAVAILABLE",
      });
    },
  );

  it.each([
    [
      "Store item version",
      "store-item",
      200,
      rawStore.replace('"version":2', '"version":2.00000000000000001'),
    ],
    [
      "duplicate Store item version using a lossy last token",
      "store-item",
      200,
      rawStore.replace(
        '"version":2',
        '"version":2,"version":2.00000000000000001',
      ),
    ],
    [
      "escaped duplicate Store item version",
      "store-item",
      200,
      rawStore.replace(
        '"version":2',
        '"version":2,"\\u0076ersion":2.00000000000000001',
      ),
    ],
    [
      "Store list item version",
      "store-list",
      200,
      rawList.replace('"version":2', '"version":2.00000000000000001'),
    ],
    [
      "delete version",
      "store-delete",
      200,
      `{"id":"${storeId}","deleted":true,"version":9007199254740991.1}`,
    ],
    [
      "pagination page",
      "store-list",
      200,
      rawList.replace('"page":1', '"page":1.00000000000000001'),
    ],
    [
      "pagination pageSize",
      "store-list",
      200,
      rawList.replace('"pageSize":20', '"pageSize":20.000000000000001'),
    ],
    [
      "pagination total",
      "store-list",
      200,
      rawList.replace('"total":1', '"total":1.00000000000000001'),
    ],
  ] as const)(
    "rejects a lossy fractional JSON number token for %s",
    async (_name, contract, status, raw) => {
      const response = await buildWorkbenchBrowserResponse(
        new Response(raw, {
          status,
          headers: { "content-type": "application/json" },
        }),
        contract,
      );

      expect(response.status).toBe(502);
      await expect(response.json()).resolves.toMatchObject({
        code: "DEPENDENCY_UNAVAILABLE",
      });
    },
  );

  it("accepts canonical integer tokens, empty native records, and numeric text in strings", async () => {
    const store = await buildWorkbenchBrowserResponse(
      new Response(
        rawStore
          .replace('"name":"Store"', '"name":"Store 2.00000000000000001"')
          .replace('"version":2', '"version":9007199254740991'),
      ),
      "store-item",
    );
    expect(store.status).toBe(200);
    await expect(store.json()).resolves.toMatchObject({
      name: "Store 2.00000000000000001",
      version: Number.MAX_SAFE_INTEGER,
    });

    const list = await buildWorkbenchBrowserResponse(
      new Response(
        JSON.stringify({
          items: [],
          pagination: { page: 1, pageSize: 20, total: 0 },
        }),
      ),
      "store-list",
    );
    expect(list.status).toBe(200);
    await expect(list.json()).resolves.toMatchObject({
      pagination: { total: 0 },
    });
  });

  it.each([
    [
      "exponent Store version",
      "store-item",
      rawStore.replace('"version":2', '"version":2e0'),
    ],
    [
      "negative-zero pagination count",
      "store-list",
      rawList.replace('"total":1', '"total":-0'),
    ],
    [
      "decimal pagination integer",
      "store-list",
      rawList.replace('"page":1', '"page":1.0'),
    ],
    [
      "lossy version in a later Store list item",
      "store-list",
      JSON.stringify({
        items: [
          storePayload,
          {
            ...storePayload,
            id: "33333333-3333-4333-8333-33333333333c",
            version: 3,
          },
        ],
        pagination: { page: 1, pageSize: 20, total: 2 },
      }).replace('"version":3', '"version":3.00000000000000001'),
    ],
  ] as const)("rejects a noncanonical raw integer representation: %s", async (_name, contract, raw) => {
    const response = await buildWorkbenchBrowserResponse(
      new Response(raw),
      contract,
    );
    expect(response.status).toBe(502);
  });

  it.each([
    ["store-create", 201],
    ["store-item", 200],
  ] as const)("accepts the exact %s success DTO", async (contract, status) => {
    const response = await buildWorkbenchBrowserResponse(
      Response.json(storePayload, { status }),
      contract,
    );
    expect(response.status).toBe(status);
    await expect(response.json()).resolves.toEqual(storePayload);
    expect(response.headers.get("Set-Cookie")).toBeNull();
  });

  it("accepts a valid UTC RFC3339Nano Store timestamp", async () => {
    const payload = { ...storePayload, updatedAt: "2026-08-30T02:03:04.123456789Z" };
    const response = await buildWorkbenchBrowserResponse(
      Response.json(payload),
      "store-item",
    );
    expect(response.status).toBe(200);
    await expect(response.json()).resolves.toEqual(payload);
  });

  it("accepts the exact list and delete DTOs", async () => {
    const listPayload = {
      items: [storePayload],
      pagination: { page: 1, pageSize: 20, total: 1 },
    };
    const list = await buildWorkbenchBrowserResponse(
      Response.json(listPayload),
      "store-list",
    );
    expect(list.status).toBe(200);
    await expect(list.json()).resolves.toEqual(listPayload);

    const deletePayload = { id: storeId, deleted: true, version: 3 };
    const deleted = await buildWorkbenchBrowserResponse(
      Response.json(deletePayload),
      "store-delete",
    );
    expect(deleted.status).toBe(200);
    await expect(deleted.json()).resolves.toEqual(deletePayload);
  });

  it.each(["store-item", "store-delete"] as const)(
    "rejects a successful %s payload for a different Store ID",
    async (contract) => {
      const otherStoreId = "33333333-3333-4333-8333-33333333333c";
      const payload =
        contract === "store-item"
          ? { ...storePayload, id: otherStoreId }
          : { id: otherStoreId, deleted: true, version: 3 };
      const response = await buildWorkbenchBrowserResponse(
        Response.json(payload),
        contract,
        storeId,
      );

      expect(response.status).toBe(502);
      await expect(response.json()).resolves.toMatchObject({
        code: "DEPENDENCY_UNAVAILABLE",
      });
    },
  );

  it.each([
    ["unknown field", { ...storePayload, organizationId: "org-secret" }],
    ["credential field", { ...storePayload, token: "secret" }],
    ["connection reference", { ...storePayload, connectionRef: "private" }],
    ["nil UUID", { ...storePayload, id: "00000000-0000-0000-0000-000000000000" }],
    ["unsafe version", { ...storePayload, version: Number.MAX_SAFE_INTEGER + 1 }],
    ["invalid lifecycle", { ...storePayload, recordStatus: "deleted", serviceStatus: null, serviceStartedAt: null, serviceExpiresAt: null }],
    ["invalid connection", { ...storePayload, connectionStatus: "unknown" }],
    ["offset timestamp", { ...storePayload, createdAt: "2026-08-30T09:02:03+08:00" }],
    ["impossible timestamp", { ...storePayload, updatedAt: "2026-02-30T02:03:04Z" }],
  ])("maps invalid Store %s to bounded 502", async (_name, payload) => {
    const response = await buildWorkbenchBrowserResponse(
      Response.json(payload),
      "store-item",
    );
    expect(response.status).toBe(502);
    await expect(response.json()).resolves.toMatchObject({
      code: "DEPENDENCY_UNAVAILABLE",
    });
  });

  it.each([
    ["create wrong status", "store-create", 200, storePayload],
    ["item wrong status", "store-item", 201, storePayload],
    ["delete wrong status", "store-delete", 204, null],
    ["list wrong shape", "store-list", 200, storePayload],
    ["too many items", "store-list", 200, { items: Array.from({ length: 101 }, () => storePayload), pagination: { page: 1, pageSize: 100, total: 101 } }],
    ["negative count", "store-list", 200, { items: [], pagination: { page: 1, pageSize: 20, total: -1 } }],
  ] as const)("rejects Store status/body mismatch: %s", async (_name, contract, status, payload) => {
    const response = await buildWorkbenchBrowserResponse(
      payload === null ? new Response(null, { status }) : Response.json(payload, { status }),
      contract,
    );
    expect(response.status).toBe(502);
  });

  it.each([
    ["invalid JSON", new Response("{"), "store-item"],
    ["invalid UTF-8", new Response(new Uint8Array([0xff]), { status: 200 }), "store-item"],
    ["success carrying error", Response.json({ code: "STORE_NOT_FOUND", message: "Missing", requestId: "", fieldErrors: [] }), "store-item"],
    ["error carrying success", Response.json(storePayload, { status: 404 }), "store-item"],
    ["redirect", new Response(null, { status: 302, headers: { location: "https://attacker.example" } }), "store-item"],
  ] as const)("rejects Store transport mismatch: %s", async (_name, upstream, contract) => {
    const response = await buildWorkbenchBrowserResponse(upstream, contract);
    expect(response.status).toBe(502);
    expect(response.headers.get("Location")).toBeNull();
  });

  it("preserves a strict Store error without mutating the selection cookie", async () => {
    const payload = {
      code: "STORE_VERSION_CONFLICT",
      message: "Store version conflict",
      requestId: "req-1",
      fieldErrors: [],
    };
    const response = await buildWorkbenchBrowserResponse(
      Response.json(payload, {
        status: 409,
        headers: {
          location: "https://attacker.example",
          "set-cookie": "secret=value",
          etag: '"3"',
        },
      }),
      "store-item",
    );
    expect(response.status).toBe(409);
    await expect(response.json()).resolves.toEqual(payload);
    expect(response.headers.get("Location")).toBeNull();
    expect(response.headers.get("Set-Cookie")).toBeNull();
    expect(response.headers.get("ETag")).toBeNull();
  });

  it("allows only an operation-bound acquisition Catalog read", async () => {
    const headers = { cookie: `${WORKBENCH_COOKIE_NAME}=org-cookie`, "X-Expected-Organization-ID": "org-cookie", "X-Expected-User-ID": "actor" };
    const path = ["sourcing", "1688", "acquisitions", operationKey, "product"];
    const upstream = await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${path.join("/")}`, { headers }), path, "server-token", "actor");
    expect(upstream).not.toBeInstanceOf(Response);
    if (upstream instanceof Response) return;
    expect(upstream.url).toBe(`http://localhost:8085/api/v1/workbench/sourcing/1688/acquisitions/${operationKey}/product`);
    expect(upstream.responseContract).toBe("product-acquisition-product");
    const product = { schemaVersion: 1, operationId: operationKey, productKey: "crawler:1688:981645030344", publicationId: `source-run:acquisition:${operationKey}`, catalogVersion: "1", title: "Catalog fact", sources: [], images: [], specifications: [], warnings: [], missingFacts: [] };
    const browser = await buildWorkbenchBrowserResponse(Response.json(product), upstream.responseContract, operationKey);
    expect(browser.status).toBe(200);
    await expect(browser.json()).resolves.toEqual(product);
    const rejected = await buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/sourcing/1688/acquisitions/${operationKey}/product/other`, { headers }), [...path, "other"], "server-token", "actor");
    expect(rejected).toBeInstanceOf(Response);
    expect((rejected as Response).status).toBe(404);
  });
});
it("forwards a proven storage rejection only for the image question submit route",async()=>{
  for(const contract of ["ai-image-question-submit","ai-message","ai-chat-turn-submit"] as const){
    for(const proof of [false,undefined]){
      const upstream=Response.json({code:"STORAGE_LIMIT_EXCEEDED",messageAccepted:proof},{status:409});
      const response=await buildWorkbenchBrowserResponse(upstream,contract);
      expect(response.status).toBe(409);
      expect((await response.json()).messageAccepted).toBe(contract==="ai-image-question-submit"?proof:undefined);
    }
  }
});

it("preserves proof that a picture question exceeded the available model budget", async () => {
  for (const contract of ["ai-image-question-submit", "ai-chat-turn-submit"] as const) {
    for (const proof of [false, undefined]) {
      const response = await buildWorkbenchBrowserResponse(
        Response.json({code:"CONTENT_QUOTE_LIMIT", messageAccepted:proof}, {status:409}), contract);
      expect(response.status).toBe(409);
      expect((await response.json()).messageAccepted).toBe(contract === "ai-image-question-submit" ? proof : undefined);
    }
  }
});

it("forwards a recent product-history window only with the message-specific rejection proof", async () => {
  const valid = {code:"PRODUCT_RECENT_HISTORY_AVAILABLE", messageAccepted:false,
    recentProductHistory:{startSequence:3, sourceSequence:5}};
  const response = await buildWorkbenchBrowserResponse(Response.json(valid,{status:413}), "ai-message");
  expect(response.status).toBe(413);
  expect(await response.json()).toMatchObject(valid);

  for (const invalid of [
    {...valid, messageAccepted:undefined},
    {...valid, recentProductHistory:{startSequence:3, sourceSequence:3}},
  ]) {
    const rejected = await buildWorkbenchBrowserResponse(Response.json(invalid,{status:413}), "ai-message");
    expect((await rejected.json()).recentProductHistory).toBeUndefined();
  }
  const wrongRoute = await buildWorkbenchBrowserResponse(Response.json(valid,{status:413}), "ai-chat-turn-submit");
  expect((await wrongRoute.json()).recentProductHistory).toBeUndefined();
});

it("forwards uploaded original approval and inventory at the exact adopted version", async () => {
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost");
  const selection = {itemId: storeId, originalPublicationId: "catalog:original", originalSnapshotVersion: "1", effectiveCatalogVersion: "2", applyReceiptId: operationKey, targetPlatform:"product"};
  async function post(action: "approve" | "inventory", body: unknown) {
    const path = ["supply-preparations", "images", action];
    const headers = {cookie: `${WORKBENCH_COOKIE_NAME}=org-b`, Origin:"http://localhost", "X-Expected-User-ID":"user-1",
      "X-Expected-Organization-ID":"org-b", "Content-Type":"application/json", ...(action === "approve" ? {"Idempotency-Key":operationKey} : {})};
    return buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${path.join("/")}`,
      {method:"POST", headers, body:JSON.stringify(body)}), path, "server-token", "user-1");
  }
  const approval = {selection, uploadedOriginals:true, images:[{id:storeId,role:"gallery"}], approved:[]};
  const command = await post("approve", approval);
  expect(command).not.toBeInstanceOf(Response);
  if (!(command instanceof Response)) {
    expect(JSON.parse(String(command.init.body))).toEqual(approval);
    expect(new Headers(command.init.headers).get("Idempotency-Key")).toBe(operationKey);
  }
  const inventory = await post("inventory", selection);
  expect(inventory).not.toBeInstanceOf(Response);
  if (!(inventory instanceof Response)) expect(JSON.parse(String(inventory.init.body))).toEqual(selection);

  expect(await post("approve", {...approval, uploadedOriginals:undefined})).toHaveProperty("status",400);
  expect(await post("inventory", {...selection, applyReceiptId:undefined})).toHaveProperty("status",400);
  expect(await post("approve", {...approval, images:[{id:storeId,role:"gallery",url:"https://untrusted.example/photo.jpg"}]})).toHaveProperty("status",400);
});

it("preserves the definitive uploaded-original conflict only on the approval route", async () => {
  const response = () => Response.json({code:"UPLOADED_ORIGINALS_CHANGED"},{status:409});
  const approval = await buildWorkbenchBrowserResponse(response(),"supply-approve",undefined,{sourceMutation:true});
  expect(approval.status).toBe(409);
  await expect(approval.json()).resolves.toMatchObject({code:"UPLOADED_ORIGINALS_CHANGED"});
  const inventory = await buildWorkbenchBrowserResponse(response(),"supply-inventory");
  expect(inventory.status).toBe(502);
  await expect(inventory.json()).resolves.toMatchObject({code:"DEPENDENCY_UNAVAILABLE"});
});


it("preserves the whole authorized 50-message long history across BFF and browser, with a bounded page",async()=>{
 const id=storeId,stamp="2026-10-03T00:00:00Z",owner={OrganizationID:"org-b",ActorID:"user-1"};
 const conversation={ID:id,Scope:owner,Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:51,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const messages=Array.from({length:50},(_,index)=>{const identity={ID:crypto.randomUUID(),ConversationID:id,Sequence:index+1,CreatedAt:stamp};
  return index%2===0?{...identity,Author:"USER",Content:"Original request "+index,kind:"TEXT"}:{...identity,Author:"ASSISTANT",Content:commerceLongReplyContent,kind:"COMMERCE_GOAL_REF",ordinaryReply:true,commerceGoal:{text:"Long reply "+index+"\n"+"<escaped> ".repeat(2000),markdown:true}};
 });
 const page={conversation,messages,before:"1",proposals:[]};
 const wire=JSON.stringify(page).replaceAll("<","\\u003c").replaceAll(">","\\u003e");
 expect(new TextEncoder().encode(wire).length).toBeGreaterThan(256*1024);
 const bound=JSON.stringify([id,owner.OrganizationID,owner.ActorID]);
 const upstream=(body:string)=>new Response(body,{headers:{"content-type":"application/json"}});
 const mapped=await buildWorkbenchBrowserResponse(upstream(wire),"ai-conversation-read",bound);expect(mapped.status).toBe(200);
 const request=()=>requestAIWorkbench({route:"conversation-read",method:"GET",path:`chat/conversations/${id}?limit=50`,scope:{organizationId:owner.OrganizationID,userId:owner.ActorID}});
 try{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(mapped));await expect(request()).resolves.toMatchObject(page);
  const tooLarge=wire+" ".repeat(maximumConversationReadResponseBytes);
  expect((await buildWorkbenchBrowserResponse(upstream(tooLarge),"ai-conversation-read",bound)).status).toBe(502);
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(upstream(tooLarge)));await expect(request()).rejects.toMatchObject({code:"DEPENDENCY_UNAVAILABLE"});
  expect((await buildWorkbenchBrowserResponse(Response.json({...page,messages:[...messages,messages[0]]}),"ai-conversation-read",bound)).status).toBe(502);
  expect((await buildWorkbenchBrowserResponse(upstream(wire),"ai-conversation-read",JSON.stringify([id,"wrong-org",owner.ActorID]))).status).toBe(502);
  const receipt=JSON.stringify({state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:1,userMessageId:messages[0].ID,assistantMessageId:messages[1].ID});
  expect((await buildWorkbenchBrowserResponse(upstream(receipt),"ai-message")).status).toBe(200);
  expect((await buildWorkbenchBrowserResponse(upstream(receipt+" ".repeat(256*1024)),"ai-message")).status).toBe(502);
 }finally{vi.unstubAllGlobals()}
});
