import { beforeEach, describe, expect, it, vi } from "vitest";
import { buildWorkbenchBrowserResponse, buildWorkbenchUpstreamRequest } from "./workbench-proxy";

const id = "550e8400-e29b-41d4-a716-446655440000";
const scope = { cookie: "shuomi_effective_organization=org-b", "X-Expected-Organization-ID": "org-b", "X-Expected-User-ID": "user-a" };

describe("AI Workbench BFF boundary", () => {
  beforeEach(() => vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "http://localhost"));
  it("accepts only exact explicit latest-conversation send preparation", async()=>{
    const base=["chat","conversations",id];
    const send=(parts:string[],query:string)=>buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+parts.join("/")+"?"+query,{headers:scope}),parts,"server-token","user-a");
    const prepared=await send(base,"limit=50&prepare=send");
    expect(prepared).not.toBeInstanceOf(Response);
    if(!(prepared instanceof Response)){
      expect(prepared.url).toContain("limit=50&prepare=send");
      expect(prepared.init.cache).toBe("no-store");
      expect(prepared.init.body).toBeUndefined();
    }
    const ordinary=await send(base,"limit=50");
    expect(ordinary).not.toBeInstanceOf(Response);
    if(!(ordinary instanceof Response))expect(ordinary.url).not.toContain("prepare=");
    for(const query of ["prepare=", "prepare=read", "prepare=send&before=2","prepare=send&prepare=send","prepare=send&model=other","prepare=send&key="+id]){
      expect(await send(base,query)).toBeInstanceOf(Response);
    }
    expect(await send([...base,"plain-replies",id],"prepare=send")).toBeInstanceOf(Response);
  });
  it("pins the title receipt lookup to one member, one explicit shop, one original task and GET only",async()=>{
    const params="storeId="+id+"&scopeConfirmation="+"a".repeat(64)+"&connectionVersion=3";
    const base=["chat","conversations",id,"title-receipts"];
    const send=(query:string,parts=base,member="member-a",headers={},method="GET")=>
      buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+parts.join("/")+"?"+query,{
        method,headers:{...scope,"X-Expected-Member-ID":member,...headers},
      }),parts,"server-token","user-a");
    const receipt={taskId:id,createdAt:"2026-12-16T21:00:00Z",status:"unknown"};
    const list=await send(params);
    expect(list).not.toBeInstanceOf(Response);
    if(!(list instanceof Response)){
      expect(list.url).toContain(base.join("/")+"?"+params);
      expect(new Headers(list.init.headers).get("X-Expected-Member-ID")).toBe("member-a");
      expect(list.init.body).toBeUndefined();
      expect(list.init.cache).toBe("no-store");
      expect((await buildWorkbenchBrowserResponse(Response.json({receipts:[receipt]}),list.responseContract)).status).toBe(200);
      for(const receipts of [[{...receipt,canStart:true}],[{...receipt,status:"success"}],[receipt,receipt],Array(7).fill(receipt)]){
        expect((await buildWorkbenchBrowserResponse(Response.json({receipts}),list.responseContract)).status).toBe(502);
      }
    }
    const lookup=await send(params,[...base,id]);
    expect(lookup).not.toBeInstanceOf(Response);
    if(!(lookup instanceof Response)){
      const read=(row:object)=>buildWorkbenchBrowserResponse(Response.json({receipt:row}),lookup.responseContract,lookup.expectedStoreId);
      expect((await read(receipt)).status).toBe(200);
      expect((await read({...receipt,taskId:id.slice(0,-1)+"2"})).status).toBe(502);
      expect((await read({...receipt,candidate:"private"})).status).toBe(502);
    }
    for(const invalid of ["",params+"&cursor=other",params+"&storeId="+id,params+"e2",params.slice(0,-1)+"03",params.replace("aa","zz")]){
      expect(await send(invalid)).toBeInstanceOf(Response);
    }
    expect(await send(params,base,"")).toBeInstanceOf(Response);
    expect(await send(params,base,"member-a",{"X-Expected-Organization-ID":"other"})).toBeInstanceOf(Response);
    expect(await send(params,base,"member-a",{"Idempotency-Key":id})).toBeInstanceOf(Response);
    expect(await send(params,base,"member-a",{},"POST")).toBeInstanceOf(Response);
    expect(await send(params,[...base,id,"start"])).toBeInstanceOf(Response);
  });

  it("binds a schedule receipt read to its complete original command, key and response",async()=>{
    const parts=["schedules","receipt"];
    const send=(body:object,key=id)=>buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/schedules/receipt",{
      method:"POST",headers:{...scope,Origin:"http://localhost","Idempotency-Key":key,"Content-Type":"application/json"},body:JSON.stringify(body),
    }),parts,"server-token","user-a");
    const lookup={action:"delete",planId:id,control:{expectedRevision:"2"}};
    const read=await send(lookup);
    expect(read).not.toBeInstanceOf(Response);
    if(!(read instanceof Response)){
      expect(read.url).toContain("/schedules/receipt");
      expect(JSON.parse(String(read.init.body))).toEqual(lookup);
      expect(new Headers(read.init.headers).get("Idempotency-Key")).toBe(id);
      const reply=(body:object)=>buildWorkbenchBrowserResponse(Response.json(body),read.responseContract);
      const saved={action:"delete",planId:id,key:id,found:true};
      expect(await (await reply(saved)).json()).toEqual(saved);
      expect((await reply({...saved,planId:undefined})).status).not.toBe(200);
      expect((await reply({...saved,found:false})).status).not.toBe(200);
    }
    expect(await send(lookup,"")).toBeInstanceOf(Response);
    for(const fields of [{action:"create"},{action:"edit"},{planId:undefined},{control:{expectedRevision:"0"}},{create:{}}])
      expect(await send({...lookup,...fields})).toBeInstanceOf(Response);
  });

  it("looks up review receipts with the original key and no write or payload", async () => {
    const parts = ["tasks", id, "review-receipt"];
    const send = (key: string, body?: string) => buildWorkbenchUpstreamRequest(
      new Request("http://localhost/api/workbench/" + parts.join("/"), {
        method: "POST", headers: { ...scope, Origin: "http://localhost", "Idempotency-Key": key }, body,
      }), parts, "server-token", "user-a");
    const read = await send(id);
    expect(read).not.toBeInstanceOf(Response);
    if (!(read instanceof Response)) {
      expect(read.sourceMutation).toBe(false);
      expect(read.url).toContain(parts.join("/"));
      expect(new Headers(read.init.headers).get("Idempotency-Key")).toBe(id);
    }
    expect(await send("")).toBeInstanceOf(Response);
    expect(await send(id, "{}")).toBeInstanceOf(Response);
    const missing = { taskId: id, missing: true };
    const response = await buildWorkbenchBrowserResponse(Response.json(missing), "ai-task-review-receipt");
    expect(await response.json()).toEqual(missing);
    const mixed = await buildWorkbenchBrowserResponse(Response.json({...missing, replay:true}), "ai-task-review-receipt");
    expect(mixed.status).not.toBe(200);
  });

  it("forwards the exact copy restoration intent and never forwards proposed copy",async()=>{
    const parts=["tasks",id,"restore-copy"];
    const send=(body:object,key=id)=>buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+parts.join("/"),{
      method:"POST",headers:{...scope,Origin:"http://localhost","Idempotency-Key":key,"Content-Type":"application/json"},body:JSON.stringify(body),
    }),parts,"server-token","user-a");
    const input={conversationId:id,assistantMessageId:id,reviewId:id,revision:"2",productVersion:"9007199254740994",publicationId:"review:applied",targets:{title:true,positions:[1,3]}};
    const ref=(n:number)=>id.slice(0,-1)+n;
    const prior={assistantMessageId:ref(1),taskId:ref(2),reviewId:ref(3),revision:"3",baseVersion:"1",basePublicationId:"a",targets:{title:true}};
    const generated={assistantMessageId:ref(4),taskId:ref(5),reviewId:ref(6),revision:"1",baseVersion:input.productVersion,basePublicationId:input.publicationId,targets:{positions:[1]}};
    const mixed={...input,history:[prior],generated};
    const forwarded=await send(mixed);
    expect(forwarded).not.toBeInstanceOf(Response);
    if(!(forwarded instanceof Response))expect(JSON.parse(String(forwarded.init.body))).toEqual(mixed);
    for(const invalid of [{history:[]},{history:[prior,prior]},{history:[{...prior,targets:undefined}]},
      {generated:{...generated,revision:"2"}},{generated:{...generated,basePublicationId:"other"}},
      {history:[{...prior,targets:{positions:[1]}}]},{history:[{...prior,targets:{description:true}}]},{generated:{...generated,text:"fake"}}]){
      expect(await send({...mixed,...invalid})).toBeInstanceOf(Response);
    }
    const accepted=await send(input);
    expect(accepted).not.toBeInstanceOf(Response);
    if(!(accepted instanceof Response)){
      expect(accepted.url).toContain(parts.join("/"));
      expect(JSON.parse(String(accepted.init.body))).toEqual(input);
      expect(new Headers(accepted.init.headers).get("Idempotency-Key")).toBe(id);
    }
    for(const invalid of [{text:"forged"},...([{}, {title:false}, {positions:[]},{positions:[0]},{positions:[11]},{positions:[2,1]},{positions:[1,1]},{description:true,text:"fake"}]).map(targets=>({targets})),{revision:1},{productVersion:"01"},{reviewId:"invalid"}]){
      expect(await send({...input,...invalid})).toBeInstanceOf(Response);
    }
    expect(await send(input,"")).toBeInstanceOf(Response);
    parts[2]="restore-copy-receipt";
    const read=await send(input);
    expect(read).not.toBeInstanceOf(Response);
    if(!(read instanceof Response)){
      expect(read.sourceMutation).toBe(false);
      expect(read.url).toContain(parts.join("/"));
      expect(new Headers(read.init.headers).get("Idempotency-Key")).toBe(id);
      expect(JSON.parse(String(read.init.body))).toEqual(input);
    }
    expect(await send(input,"")).toBeInstanceOf(Response);
    expect(await send({...input,text:"forged"})).toBeInstanceOf(Response);
    for (const reviewId of [null,id]){
      const receipt=await buildWorkbenchBrowserResponse(Response.json({reviewId}),"ai-task-restore-copy-receipt");
      expect(receipt.status).toBe(200);
      expect(await receipt.json()).toEqual({reviewId});
    }
    const reply=await buildWorkbenchBrowserResponse(Response.json({reviewId:id}),"ai-task-restore-copy");
    expect(reply.status).toBe(200);
    expect(await reply.json()).toEqual({reviewId:id});
  });
  it("keeps visible tasks when a content task has a protected history placeholder", async () => {
    const visible = {id,conversationId:id,proposalId:id,title:"Visible product task",goalSummary:"Visible",
      createdAt:"2026-10-18T00:00:00Z",kind:"product.content.localize",projectionAvailable:true,state:"COMPLETED",
      canStart:false,canReconcile:false,canResume:false,canReview:false,productDetailsAvailable:true};
    const protectedID = "550e8400-e29b-41d4-a716-446655440001";
    const {state: _state, ...fields} = visible;
    const hidden = {...fields,id:protectedID,title:"相关商品当前不可访问",goalSummary:"",conversationId:"",
      proposalId:"",projectionAvailable:false,productDetailsAvailable:false,historyUnavailable:true};
    const list = (item:object)=>buildWorkbenchBrowserResponse(Response.json({tasks:[visible,item],next:""}), "ai-task-list");
    const both = await list(hidden);
    expect(both.status).toBe(200);
    expect(await both.json()).toEqual({tasks:[visible,hidden],next:""});
    expect((await buildWorkbenchBrowserResponse(Response.json({task:hidden}),"ai-task-read")).status).toBe(200);
    for(const mismatch of [
      {historyUnavailable:undefined}, {title:"product details"}, {conversationId:id}, {canStart:true},
      {reviewId:id}, {productKey:"hidden-product"}, {chatOrigin:{messageId:id,before:2}},
    ]) expect((await list({...hidden,...mismatch})).status).toBe(502);
  });
  it("forwards only the durable scheduled rejection proof and never fabricates it",async()=>{
    const accepted=await buildWorkbenchBrowserResponse(Response.json({code:"SCHEDULE_COMMAND_REJECTED",commandAccepted:false,secret:"hidden"},{status:409}),"ai-schedule-create",undefined,{sourceMutation:true});
    expect(accepted.status).toBe(409);expect(await accepted.json()).toMatchObject({code:"SCHEDULE_COMMAND_REJECTED",commandAccepted:false});
    const unknown=await buildWorkbenchBrowserResponse(Response.json({code:"SCHEDULE_COMMAND_REJECTED"},{status:409}),"ai-schedule-create",undefined,{sourceMutation:true});
    expect(unknown.status).toBe(503);expect(await unknown.json()).not.toHaveProperty("commandAccepted");
  });
  it.each(["pause","close","delete"])("preserves scheduled %s CAS and retry identity, and rejects forged owner fields",async action=>{
    const make=(body:object)=>new Request(`http://localhost/api/workbench/schedules/${id}/${action}`,{method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify(body)});
    const result=await buildWorkbenchUpstreamRequest(make({expectedRevision:"9007199254740993"}),["schedules",id,action],"server-token","user-a");
    expect(result).not.toBeInstanceOf(Response);
    if(!(result instanceof Response)){expect(result.init.body).toBe('{"expectedRevision":"9007199254740993"}');expect(new Headers(result.init.headers).get("Idempotency-Key")).toBe(id);expect(result.sourceMutation).toBe(true);}
    const forged=await buildWorkbenchUpstreamRequest(make({expectedRevision:"2",actorId:"other"}),["schedules",id,action],"server-token","user-a");
    expect(forged).toBeInstanceOf(Response);if(forged instanceof Response)expect(forged.status).toBe(400);
  });
  it.each([
    {segment:["recheck"], body:{planId:id, revision:2}, forged:{planId:id, revision:2, sourceId:id}},
    {segment:["messages",id,"confirm-content-main"], body:{digest:"a".repeat(64)}, forged:{digest:"a".repeat(64),url:"https://elsewhere.example/another.png"}},
  ])("forwards only the server-bound Chat recheck action $segment", async ({segment,body,forged})=>{
    const parts=["chat","conversations",id,"listing",...segment];
    const submit=(value:object)=>buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+parts.join("/"),{
      method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json"},body:JSON.stringify(value),
    }),parts,"server-token","user-a");
    const accepted=await submit(body);
    expect(accepted).not.toBeInstanceOf(Response);
    if(!(accepted instanceof Response)){
      expect(accepted.url).toContain(parts.join("/"));
      expect(JSON.parse(String(accepted.init.body))).toEqual(body);
      expect(new Headers(accepted.init.headers).has("Idempotency-Key")).toBe(false);
      expect(accepted.sourceMutation).toBe(true);
    }
    const rejected=await submit(forged);
    expect(rejected).toBeInstanceOf(Response);
    if(rejected instanceof Response)expect(rejected.status).toBe(400);
  });

  it("allows a scoped Chat create and strips browser identity claims", async () => {
    const request = new Request("http://localhost/api/workbench/chat/conversations", {
      method: "POST", headers: { ...scope, Origin: "http://localhost", "Content-Type": "application/json", "Idempotency-Key": id, "X-Tenant-ID": "victim" }, body: JSON.stringify({scopeSelection:{kind:"general"},scopeConfirmation:"a".repeat(64)}),
    });
    const mapped = await buildWorkbenchUpstreamRequest(request, ["chat", "conversations"], "server-token", "user-a");
    expect(mapped).not.toBeInstanceOf(Response);
    if (mapped instanceof Response) return;
    expect(mapped.url).toMatch(/\/api\/v1\/workbench\/chat\/conversations$/);
    const headers = new Headers(mapped.init.headers);
    expect(headers.get("Authorization")).toBe("Bearer server-token");
    expect(headers.get("X-Requested-Organization-ID")).toBe("org-b");
    expect(headers.get("X-Tenant-ID")).toBeNull();
    expect(mapped.sourceMutation).toBe(true);
  });

  it("rejects retired standalone quote preparation", async () => {
    const request = new Request("http://localhost/api/workbench/chat/conversations", {
      method: "POST", headers: {...scope, Origin:"http://localhost", "Content-Type":"application/json", "Idempotency-Key":id},
      body: JSON.stringify({prepareIndependentQuote: true}),
    });
    const mapped = await buildWorkbenchUpstreamRequest(request, ["chat", "conversations"], "server-token", "user-a");
    expect(mapped).toBeInstanceOf(Response);
    if (mapped instanceof Response) expect(mapped.status).toBe(400);
  });

  it("rejects a write after the expected enterprise changes", async () => {
    const request = new Request("http://localhost/api/workbench/chat/conversations", {
      method: "POST", headers: { ...scope, "X-Expected-Organization-ID": "org-a", Origin: "http://localhost", "Content-Type": "application/json", "Idempotency-Key": id }, body: "{}",
    });
    const mapped = await buildWorkbenchUpstreamRequest(request, ["chat", "conversations"], "server-token", "user-a");
    expect(mapped).toBeInstanceOf(Response);
    if (mapped instanceof Response) expect(mapped.status).toBe(409);
  });

  it("scopes knowledge limits to rejected messages and confirmations", async () => {
    const code = "KNOWLEDGE_CONTEXT_TOO_LARGE";
    const upstream = (messageAccepted?: boolean, status = 409) =>
      Response.json({code, messageAccepted, secret: "private knowledge"}, {status});
    const rejected = await buildWorkbenchBrowserResponse(upstream(false), "ai-message");
    expect(rejected.status).toBe(409);
    const payload = await rejected.json();
    expect(payload).toMatchObject({code, messageAccepted: false});
    expect(payload).not.toHaveProperty("secret");
    for (const invalid of [upstream(), upstream(true), upstream(false, 503)]) {
      expect((await buildWorkbenchBrowserResponse(invalid, "ai-message")).status).toBe(502);
    }
    const confirm = await buildWorkbenchBrowserResponse(upstream(), "ai-confirm");
    expect(confirm.status).toBe(409);
    expect(await confirm.json()).toMatchObject({code});
    expect((await buildWorkbenchBrowserResponse(upstream(false), "ai-conversation-create")).status).toBe(502);
  });

  it("returns only the verified missing facts for a normal message that was not accepted", async () => {
    const gap = {available: 4, missing: 1, question: "请补充不含包装的空杯重量，并注明单位。"};
    const upstream = (sellingPointEvidenceGap: object, messageAccepted = false) => Response.json({
      code: "CONFIRMED_SELLING_POINT_EVIDENCE_MISSING", messageAccepted, sellingPointEvidenceGap, secret: "never forward",
    }, {status: 422});
    const response = await buildWorkbenchBrowserResponse(upstream(gap), "ai-message");
    expect(response.status).toBe(422);
    const payload = await response.json();
    expect(payload).toMatchObject({sellingPointEvidenceGap: gap, messageAccepted: false});
    expect(payload).not.toHaveProperty("secret");
    expect((await buildWorkbenchBrowserResponse(upstream({...gap, missing: 0}), "ai-message")).status).toBe(502);
    expect((await buildWorkbenchBrowserResponse(upstream(gap, true), "ai-message")).status).toBe(502);
    expect((await buildWorkbenchBrowserResponse(upstream(gap), "ai-conversation-create")).status).toBe(502);
  });

  it("allows only a valid scoped Skill draft page query", async () => {
    const parts = ["chat","conversations",id,"skill-authoring"];
    const read = (query:string) => buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+parts.join("/")+"?"+query,
      {headers:scope}),parts,"server-token","user-a");
    const page = await read("purpose=chat-text&after="+id);
    expect(page).not.toBeInstanceOf(Response);
    if (!(page instanceof Response)) expect(page.url).toContain("?purpose=chat-text&after="+id);
    for (const query of ["after=no","after="+id+"&after="+id,"purpose=private","purpose=chat-text&purpose=chat-text","member=other"]) {
      expect(await read(query)).toMatchObject({status:400});
    }
  });

  it("distinguishes a missing original generation from unavailable or hidden drafts", async () => {
    const contract="ai-skill-authoring-recover-generation";
    const proof={missing:true,generationKey:id};
    const response=await buildWorkbenchBrowserResponse(Response.json(proof),contract);
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual(proof);
    for(const malformed of [{missing:true},{missing:false,generationKey:id},{...proof,generationKey:"x"},{...proof,state:"READY"}]){
      expect((await buildWorkbenchBrowserResponse(Response.json(malformed),contract)).ok).toBe(false);
    }
    expect((await buildWorkbenchBrowserResponse(Response.json(proof),"ai-skill-authoring-start")).ok).toBe(false);
    const denied=await buildWorkbenchBrowserResponse(Response.json({code:"NOT_FOUND",...proof},{status:404}),contract);
    expect(denied.status).toBe(404);
    expect(await denied.json()).not.toHaveProperty("missing");
  });
  it.each(["recover-save", "recover-generation"])("scopes skill authoring %s and rejects substituted input", async (action) => {
    const parts = ["chat", "conversations", id, "skill-authoring", id, action];
    const url = "http://localhost/api/workbench/" + parts.join("/");
    const original = await buildWorkbenchUpstreamRequest(new Request(url, {
      method: "POST", headers: {...scope, Origin: "http://localhost"},
    }), parts, "server-token", "user-a");
    expect(original).not.toBeInstanceOf(Response);
    if (!(original instanceof Response)) {
      expect(original.init.body).toBeFalsy();
      expect(new Headers(original.init.headers).get("X-Requested-Organization-ID")).toBe("org-b");
    }
    const switched = await buildWorkbenchUpstreamRequest(new Request(url, {
      method: "POST", headers: {...scope, Origin: "http://localhost", "X-Expected-Organization-ID": "org-a"},
    }), parts, "server-token", "user-a");
    expect(switched).toBeInstanceOf(Response);
    if (switched instanceof Response) expect(switched.status).toBe(409);
    const forged = await buildWorkbenchUpstreamRequest(new Request(url, {
      method: "POST", headers: {...scope, Origin: "http://localhost", "Content-Type":"application/json"}, body: '{"expiresAt":"2000-01-01T00:00:00Z"}',
    }), parts, "server-token", "user-a");
    expect(forged).toBeInstanceOf(Response);
    if (forged instanceof Response) expect(forged.status).toBe(400);
  });

  it("forwards only the scoped saved-conversation page filter", async () => {
    const headers = { ...scope };
    const cursor = "A".repeat(31) + "B";
    const accepted = new Request(`http://localhost/api/workbench/chat/conversations?limit=50&saved=true&after=${cursor}`, { headers });
    const mapped = await buildWorkbenchUpstreamRequest(accepted, ["chat", "conversations"], "server-token", "user-a");
    expect(mapped).not.toBeInstanceOf(Response);
    if (mapped instanceof Response) return;
    expect(mapped.url).toContain(`?limit=50&saved=true&after=${cursor}`);
    const archived = new Request(`http://localhost/api/workbench/chat/conversations?archived=true&after=${cursor}`, { headers });
    const archivedMapped = await buildWorkbenchUpstreamRequest(archived, ["chat", "conversations"], "server-token", "user-a");
    expect(archivedMapped).not.toBeInstanceOf(Response);
    if (!(archivedMapped instanceof Response)) expect(archivedMapped.url).toContain(`?archived=true&after=${cursor}`);
    for (const suffix of ["saved=false", "saved=true&saved=true", "archived=false", "saved=true&archived=true", "unknown=true", `after=${id}`]) {
      const rejected = new Request(`http://localhost/api/workbench/chat/conversations?${suffix}`, { headers });
      const result = await buildWorkbenchUpstreamRequest(rejected, ["chat", "conversations"], "server-token", "user-a");
      expect(result).toBeInstanceOf(Response);
      if (result instanceof Response) expect(result.status).toBe(400);
    }
  });

  it("accepts only the curated Task projection fields", async () => {
    const task = { id, conversationId: id, proposalId: id, title: "Title suggestion", goalSummary: "Improve title", createdAt: "2026-10-03T00:00:00Z",
      projectionAvailable: true, state: "WAITING_CONFIRMATION", reason: "pending", canStart: false, canReconcile: false, canResume: false, canReview: false,
      productDetailsAvailable: false, secret: "never forward" };
    const response = await buildWorkbenchBrowserResponse(Response.json({ task }), "ai-task-read");
    expect(response.status).toBe(200);
    expect(await response.json()).toMatchObject({ task: { id, state: "WAITING_CONFIRMATION" } });
    expect(JSON.stringify(await buildWorkbenchBrowserResponse(Response.json({ task }), "ai-task-read").then(r => r.json()))).not.toContain("never forward");
  });

  it("projects bounded missing content evidence on the original task", async () => {
    const task = { id, conversationId: id, proposalId: id, title: "商品卖点", goalSummary: "写五条卖点", createdAt: "2026-12-10T00:00:00Z",
      kind: "product.content.localize", projectionAvailable: true, state: "PAUSED", reason: "CONTENT_EVIDENCE_MISSING",
      canStart: false, canReconcile: false, canResume: false, canReview: false, productDetailsAvailable: true,
      missingContentEvidence: ["再补充两项已确认的商品特征。"] };
    const response = await buildWorkbenchBrowserResponse(Response.json({ task }), "ai-task-read");
    expect(response.status).toBe(200);
    expect(await response.json()).toMatchObject({ task: { missingContentEvidence: task.missingContentEvidence, canResume: false } });
    const tooLong = await buildWorkbenchBrowserResponse(Response.json({ task: {...task, missingContentEvidence: ["a".repeat(513)]} }), "ai-task-read");
    expect(tooLong.status).toBe(502);
  });

  it("requires and forwards a canonical key for each Task mutation", async () => {
    for (const action of ["start", "resume", "review"] as const) {
      const body = action === "resume" ? JSON.stringify({ revision: "2", feedback: "Use the source title" }) : undefined;
      const make = (key?: string) => new Request(`http://localhost/api/workbench/tasks/${id}/${action}`, {
        method: "POST", headers: { ...scope, Origin: "http://localhost", ...(body ? { "Content-Type": "application/json" } : {}),
          ...(key ? { "Idempotency-Key": key } : {}) }, ...(body ? { body } : {}),
      });
      const path = ["tasks", id, action];
      const missing = await buildWorkbenchUpstreamRequest(make(), path, "server-token", "user-a");
      expect(missing).toBeInstanceOf(Response);
      if (missing instanceof Response) expect(missing.status).toBe(400);
      const mapped = await buildWorkbenchUpstreamRequest(make(id), path, "server-token", "user-a");
      expect(mapped).not.toBeInstanceOf(Response);
      if (!(mapped instanceof Response)) expect(new Headers(mapped.init.headers).get("Idempotency-Key")).toBe(id);
    }
  });

  it("forwards ordinary business confirmation and rejects the retired quote command", async () => {
    const path = ["chat", "conversations", id, "proposals", id, "confirm"];
    const url = "http://localhost/api/workbench/" + path.join("/");
    const send = (body?: string, json = body !== undefined) => buildWorkbenchUpstreamRequest(new Request(url, {
      method: "POST", headers: { ...scope, Origin: "http://localhost", "Idempotency-Key": id,
        ...(json ? { "Content-Type": "application/json" } : {}) }, body,
    }), path, "server-token", "user-a");
    expect(await send()).not.toBeInstanceOf(Response);
    expect(await send("", true)).not.toBeInstanceOf(Response);
    for (const wrong of ['{}', '{"confirmIndependentQuote":true}', '{"confirmIndependentQuote":true,"confirmationKey":"secret"}']) {
      const rejected = await send(wrong);
      expect(rejected).toBeInstanceOf(Response);
      if (rejected instanceof Response) expect(rejected.status).toBe(400);
    }
  });

  it("rejects Resume feedback over 8 KiB in UTF-8 before forwarding", async () => {
    const request = new Request(`http://localhost/api/workbench/tasks/${id}/resume`, {
      method: "POST", headers: { ...scope, Origin: "http://localhost", "Content-Type": "application/json", "Idempotency-Key": id },
      body: JSON.stringify({ revision: "2", feedback: "中".repeat(2731) }),
    });
    const mapped = await buildWorkbenchUpstreamRequest(request, ["tasks", id, "resume"], "server-token", "user-a");
    expect(mapped).toBeInstanceOf(Response);
    if (mapped instanceof Response) expect(mapped.status).toBe(400);
  });

  it("preserves a verified organization revocation response for Chat", async () => {
    const response = await buildWorkbenchBrowserResponse(Response.json({ code: "ORGANIZATION_ACCESS_REVOKED" }, { status: 403 }), "ai-conversation-read");
    expect(response.status).toBe(403);
    expect(await response.json()).toMatchObject({ code: "ORGANIZATION_ACCESS_REVOKED" });
  });

  it("preserves the read-only project quote and rejects fields that could authorize a send", async () => {
    const stamp = "2026-12-10T00:00:00Z";
    const conversation = { ID: id, Scope: { OrganizationID: "org-b", ActorID: "user-a" },
      Title: "", Favorite: false, Archived: false, MetadataRevision: 1, NextSequence: 2, CreatedAt: stamp, UpdatedAt: stamp };
    const contentVerificationQuote = { estimatedMicropoints: 13_986_000, maximumMicropoints: 14_512_000, maximumOutputTokens: 2910 };
    const upstream = { conversation, messages: [], proposals: [], before: "" };
    const valid = await buildWorkbenchBrowserResponse(Response.json({ ...upstream, contentVerificationQuote }), "ai-conversation-read");
    expect(valid.status).toBe(200);
    expect(await valid.json()).toMatchObject({ contentVerificationQuote });
    for (const invalid of [{ ...contentVerificationQuote, commandKey: id }, { ...contentVerificationQuote, maximumMicropoints: 1 }]) {
      const response = await buildWorkbenchBrowserResponse(Response.json({ ...upstream, contentVerificationQuote: invalid }), "ai-conversation-read");
      expect(response.status).toBe(502);
      expect(await response.json()).not.toHaveProperty("contentVerificationQuote");
    }
    const proposal = { id, sourceSequence: 1, digest: "a".repeat(64), goalSummary: "生成商品内容",
      kind: "product.content.localize", humanReviewRequired: true, detailsAvailable: true, titleProfileReady: false,
      executionProfileReady: true, executionAuthorized: true, contentVerificationState: "ready", confirmationKey: id };
    const card = await buildWorkbenchBrowserResponse(Response.json({ ...upstream, proposals: [proposal] }), "ai-conversation-read");
    expect(card.status).toBe(200);
    const cardJSON = await card.json();
    expect(cardJSON.proposals[0]).toMatchObject({ contentVerificationState: "ready" });
    expect(cardJSON.proposals[0]).not.toHaveProperty("confirmationKey");
    const independent = await buildWorkbenchBrowserResponse(Response.json({
      ...upstream,
      conversation:{ ...conversation, businessScope:{version:"workbench-scope-v1", kind:"general", trialQuoteOnly:true}},
      contentVerificationConfirmationOnly:true,
      proposals:[{...proposal, contentVerificationState:"quote_only", executionAuthorized:false, maximumMicropoints:"13258000"}],
    }), "ai-conversation-read");
    expect(independent.status).toBe(200);
    const quotePage = await independent.json();
    expect(quotePage.conversation.businessScope.trialQuoteOnly).toBe(true);
    expect(quotePage.proposals[0]).toMatchObject({contentVerificationState:"quote_only", executionAuthorized:false, maximumMicropoints:"13258000"});
    expect(quotePage.proposals[0]).not.toHaveProperty("confirmationKey");
    const filtered = await buildWorkbenchBrowserResponse(Response.json({ ...upstream, contentVerificationConfirmationOnly: true }), "ai-conversation-read");
    expect(filtered.status).toBe(200);
    expect(await filtered.json()).toMatchObject({ contentVerificationConfirmationOnly: true, proposals: [] });
  });

  it("forwards exact Workbench revision and Task outcome errors", async () => {
    for (const [code, status] of [["REVISION_MISMATCH", 409], ["TASK_OUTCOME_UNKNOWN", 503]] as const) {
      const response = await buildWorkbenchBrowserResponse(Response.json({ code }, { status }), "ai-task-resume", undefined, { sourceMutation: true });
      expect(response.status).toBe(status);
      expect(await response.json()).toMatchObject({ code });
    }
  });
});

it("resolves only the explicit scoped subject namespace without mutation semantics",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 const path=["chat","subjects","own_product",id];
 const request=new Request(`http://localhost/api/workbench/${path.join("/")}`,{headers:scope});
 const mapped=await buildWorkbenchUpstreamRequest(request,path,"token","user-a");
 expect(mapped).not.toBeInstanceOf(Response);if(mapped instanceof Response)return;
 expect(mapped.sourceMutation).toBe(false);expect(mapped.expectedStoreId).toBe(`own_product:${id}`);
 const payload={subject:{kind:"own_product",id,catalogVersion:"2",publicationId:"current-publication"},productKey:"product"};
 expect((await buildWorkbenchBrowserResponse(Response.json(payload),"ai-subject-read",mapped.expectedStoreId)).status).toBe(200);
 expect((await buildWorkbenchBrowserResponse(Response.json({...payload,subject:{...payload.subject,kind:"acquisition"}}),"ai-subject-read",mapped.expectedStoreId)).status).toBe(502);
 expect(await buildWorkbenchUpstreamRequest(new Request(request.url+"?version=1",{headers:scope}),path,"token","user-a")).toBeInstanceOf(Response);
});
it("passes just one authorized conversation query on an own-product read and requires a scoped work state",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 const conv="a1111111-1111-4111-8111-111111111111";
 const build=(query:string,kind="own_product")=>{const path=["chat","subjects",kind,id];return buildWorkbenchUpstreamRequest(
   new Request("http://localhost/api/workbench/"+path.join("/")+query,{headers:scope}),path,"token","user-a");};
 const q="?conversationId="+conv,mapped=await build(q),plain=await build("");
 if(mapped instanceof Response||plain instanceof Response)throw Error("expected GET");
 expect(mapped.url.endsWith("/subjects/own_product/"+id+q)).toBe(true);expect(mapped.sourceMutation).toBe(false);
 const payload={subject:{kind:"own_product",id,catalogVersion:"2",publicationId:"p2"},productKey:"tray",contentFacts:{titlePresent:true,descriptionPresent:false,sellingPointCount:2}};
 for(const gapWorkState of ["clear","outstanding","unverified"]){
   expect((await buildWorkbenchBrowserResponse(Response.json({...payload,gapWorkState}),mapped.responseContract,mapped.expectedStoreId)).status).toBe(200);
   expect((await buildWorkbenchBrowserResponse(Response.json({...payload,gapWorkState}),plain.responseContract,plain.expectedStoreId)).status).toBe(502);
 }
 for(const invalid of [payload,{...payload,gapWorkState:"ready"},{...payload,gapWorkState:"clear",contentFacts:undefined}])
   expect((await buildWorkbenchBrowserResponse(Response.json(invalid),mapped.responseContract,mapped.expectedStoreId)).status).toBe(502);
 for(const invalid of ["?conversationId=bad",q+"&conversationId="+conv,q+"&other=1","?other=1"])
   expect(await build(invalid)).toBeInstanceOf(Response);
 expect(await build(q,"acquisition")).toBeInstanceOf(Response);
});
it("only forwards completeMissing on a single original en-US own-product gap with explicit selling-point count",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 const path=["chat","conversations",id,"messages"],subject={kind:"own_product",id,catalogVersion:"3",publicationId:"p3"};
 const body={content:"补卖点",completeMissing:true,requestedSellingPointsCount:2,taskSelection:{capability:"product.content.localize",subject,parameters:{targetLanguage:"en-US",sellingPoints:true}}};
 const send=(input:unknown)=>buildWorkbenchUpstreamRequest(new Request("http://localhost/api/workbench/"+path.join("/"),{
   method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify(input)}),path,"token","user-a");
 const mapped=await send(body);if(mapped instanceof Response)throw Error("explicit single gap not forwarded");
 expect(JSON.parse(String(mapped.init.body))).toEqual(body);
 for(const invalid of [{...body,requestedSellingPointsCount:undefined},{...body,completeMissing:false},{...body,revisionTaskId:id},
   {...body,taskSelection:{...body.taskSelection,subject:{...subject,kind:"acquisition"}}},
   {...body,taskSelection:{...body.taskSelection,parameters:{sellingPoints:true,description:true,targetLanguage:"en-US"}}}])
   expect(await send(invalid)).toBeInstanceOf(Response);
});
it("forwards full content selection without accepting acquisition/title or identity claims",async()=>{
 vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
 const taskSelection={subject:{kind:"own_product",id,catalogVersion:"3",publicationId:"effective-publication"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true,sellingPoints:true}};
 const path=["chat","conversations",id,"messages"];
 const make=(body:unknown)=>new Request(`http://localhost/api/workbench/${path.join("/")}`,{method:"POST",headers:{...scope,Origin:"http://localhost","Content-Type":"application/json","Idempotency-Key":id},body:JSON.stringify(body)});
 const body={content:"Localize",taskSelection};
 const mapped=await buildWorkbenchUpstreamRequest(make(body),path,"token","user-a");
 expect(mapped).not.toBeInstanceOf(Response);if(!(mapped instanceof Response))expect(JSON.parse(mapped.init.body as string)).toEqual(body);
 for(const invalid of [{...body,operationId:id,targetPlatform:"shein"},{...body,taskSelection:{...taskSelection,subject:{...taskSelection.subject,organizationId:"other"}}}])expect(await buildWorkbenchUpstreamRequest(make(invalid),path,"token","user-a")).toBeInstanceOf(Response);
});
