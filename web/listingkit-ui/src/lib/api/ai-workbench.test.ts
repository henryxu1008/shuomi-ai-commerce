import {afterEach,expect,it,vi} from "vitest";
import {requestAIWorkbench,requestPlainReplyStream} from "./ai-workbench";
afterEach(()=>vi.unstubAllGlobals());
it("retains the owner's confirmed task reference through response validation",async()=>{
 const id="550e8400-e29b-41d4-a716-446655440000",taskId="5892474d-1c8a-47e4-9550-45ed946e8197";
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({conversation:{ID:id,Scope:{OrganizationID:"org",ActorID:"actor"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:2,CreatedAt:"2026-10-03T00:00:00Z",UpdatedAt:"2026-10-03T00:00:00Z"},messages:[],before:"",proposals:[{id,digest:"a".repeat(64),sourceSequence:1,goalSummary:"Generate content",confirmedTaskId:taskId,humanReviewRequired:true,detailsAvailable:false,titleProfileReady:false,executionAuthorized:false}]})));
 await expect(requestAIWorkbench({route:"conversation-read",method:"GET",path:`chat/conversations/${id}`,scope:{userId:"actor",organizationId:"org"}})).resolves.toMatchObject({proposals:[{confirmedTaskId:taskId}]});
});
it.each([false,undefined] as const)("preserves the explicit message acceptance evidence %s",async(messageAccepted)=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code:"INVALID_REQUEST",...(messageAccepted===false?{messageAccepted}:{})},{status:400})));
 const request=requestAIWorkbench({route:"message",method:"POST",path:"chat/conversations/id/messages",scope:{userId:"actor",organizationId:"org"},key:"key",body:{}});
 await expect(request).rejects.toMatchObject({code:"INVALID_REQUEST",messageAccepted});
});
it.each([["SCHEDULE_COMMAND_REJECTED",409,false],["INVALID_REQUEST",400,undefined],["DEPENDENCY_UNAVAILABLE",503,undefined]] as const)("only accepts durable schedule rejection proof for %s",async(code,status,commandAccepted)=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code,commandAccepted:false},{status})));
 await expect(requestAIWorkbench({route:"schedule-create",method:"POST",path:"schedules",scope:{userId:"actor",organizationId:"org"},body:{}})).rejects.toMatchObject({code,commandAccepted});
});

it.each([
 ["message-listing-target-save",400,"INVALID_REQUEST",false],
 ["message-listing-target-save",503,"OUTCOME_UNKNOWN",undefined],
 ["message-listing-target-check",400,"INVALID_REQUEST",undefined],
] as const)("scopes explicit price rejection proof to the write request (%s %s)",async(route,status,code,commandAccepted)=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code,commandAccepted:false},{status})));
 const path = route === "message-listing-target-save" ? "target" : "target-check";
 await expect(requestAIWorkbench({route,method:"POST",path:`chat/conversations/id/listing/messages/id/${path}`,
  scope:{userId:"actor",organizationId:"org"},key:"key",body:{}})).rejects.toMatchObject({code,commandAccepted});
});

it.each([
 [400,"INVALID_REQUEST",false,false],
 [400,"INVALID_REQUEST",undefined,undefined],
 [503,"OUTCOME_UNKNOWN",false,undefined],
] as const)("requires explicit pre-acceptance proof for title skill turns (%s %s %s)",async(status,code,messageAccepted,visibleProof)=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code,messageAccepted},{status})));
 const request=requestAIWorkbench({route:"chat-turn-submit",method:"POST",path:"chat/conversations/id/turns",scope:{userId:"actor",organizationId:"org"},key:"key",body:{}});
 await expect(request).rejects.toMatchObject({code,messageAccepted:visibleProof});
});

it("preserves the exact verified charge on the original failed planning receipt", async () => {
  const failureFeedback = {reason: "output_empty", pointsStatus: "charged", micropoints: "1600001"};
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({state: "PLANNER_INVALID_OUTPUT", failureFeedback})));
  await expect(requestAIWorkbench({route: "message", method: "POST", path: "chat/conversations/id/messages", scope: {userId: "actor", organizationId: "org"}, key: "key", body: {}}))
    .resolves.toMatchObject({failureFeedback});
});

it.each([
  ["message", false, true],
  ["message", undefined, false],
  ["confirm", undefined, true],
] as const)("reads the confirmed selling point gap for %s with acceptance %s", async (route, messageAccepted, visible) => {
  const code = "CONFIRMED_SELLING_POINT_EVIDENCE_MISSING";
  const gap = {available: 4, missing: 1, question: "请补充不含包装的空杯重量，并注明单位。"};
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({
    code, messageAccepted, sellingPointEvidenceGap: gap,
  }, {status: 422})));
  const path = route === "message" ? "chat/conversations/id/messages" : "chat/proposals/id/confirm";
  const request = requestAIWorkbench({route, method: "POST", path, scope: {userId: "actor", organizationId: "org"}, body: {}});
  await expect(request).rejects.toMatchObject({code, messageAccepted, sellingPointEvidenceGap: visible ? gap : undefined});
});

it.each([
 ["own-intake-save",400,"INVALID_REQUEST",false,false],
 ["own-intake-save",400,"INVALID_REQUEST",undefined,undefined],
 ["own-intake-save",503,"OUTCOME_UNKNOWN",false,undefined],
 ["own-intake-continue",400,"INVALID_REQUEST",false,undefined],
] as const)("scopes own product rejection evidence to the original save (%s %s)",async(route,status,code,commandAccepted,visibleProof)=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code,commandAccepted},{status})));
 await expect(requestAIWorkbench({route,method:"POST",path:"chat/conversations/id/own-product-intakes/id",
  scope:{userId:"actor",organizationId:"org"},key:"key"})).rejects.toMatchObject({code,commandAccepted:visibleProof});
});


it.each([false,undefined] as const)("keeps early non-acceptance proof on the one negotiated POST: %s",async(messageAccepted)=>{
 const fetcher=vi.fn().mockResolvedValue(Response.json({code:"PLAIN_REPLY_UNAVAILABLE",messageAccepted},{status:409}));
 vi.stubGlobal("fetch",fetcher);
 const onPreview=vi.fn();
 await expect(requestPlainReplyStream({scope:{userId:"actor",organizationId:"org"},conversationId:"id",key:"original",expectedMember:"member-a",
   signal:new AbortController().signal,body:{content:"hello",plainReply:"chat-plain-reply-v2"},onPreview}))
  .rejects.toMatchObject({code:"PLAIN_REPLY_UNAVAILABLE",messageAccepted});
 expect(fetcher).toHaveBeenCalledOnce();
 expect(new Headers(fetcher.mock.calls[0][1].headers).get("Idempotency-Key")).toBe("original");
 expect(new Headers(fetcher.mock.calls[0][1].headers).get("X-Expected-Member-ID")).toBe("member-a");
 expect(onPreview).not.toHaveBeenCalled();
});

it("emits only preview text and leaves an interrupted request unknown without replay",async()=>{
 const chunk=new TextEncoder().encode('event: answer_delta\ndata: {"seq":1,"text":"早安"}\n\n');
 const body=new ReadableStream<Uint8Array>({start(c){c.enqueue(chunk);c.close()}});
 const fetcher=vi.fn().mockResolvedValue(new Response(body,{headers:{"Content-Type":"text/event-stream"}}));
 vi.stubGlobal("fetch",fetcher);
 const onPreview=vi.fn();
 await expect(requestPlainReplyStream({scope:{userId:"actor",organizationId:"org"},conversationId:"id",key:"original",
   signal:new AbortController().signal,body:{content:"hello",plainReply:"chat-plain-reply-v2"},onPreview}))
  .rejects.toMatchObject({code:"OUTCOME_UNKNOWN",messageAccepted:undefined});
 expect(onPreview.mock.calls).toEqual([["早安"]]);
 expect(fetcher).toHaveBeenCalledOnce();
});

it.each(["own","acquisition","wrong-source","negative","unverified-claim"])("validates owned content-presence facts on the actual subject-read route: %s",async scenario=>{
 const id="550e8400-e29b-41d4-a716-446655440000",kind=["acquisition","wrong-source"].includes(scenario)?"acquisition":"own_product";
 const facts={titlePresent:true,descriptionPresent:false,sellingPointCount:scenario==="negative"?-1:0,...(scenario==="unverified-claim"&&{humanApproved:true})};
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({subject:{id,kind,catalogVersion:"1",publicationId:"pub-1"},
  productKey:"tray",...(scenario!=="acquisition"&&{contentFacts:facts})})));
 const read=requestAIWorkbench({route:"subject-read",method:"GET",scope:{userId:"actor",organizationId:"org"},path:"chat/subjects/"+kind+"/"+id});
 if(scenario==="own")await expect(read).resolves.toMatchObject({contentFacts:facts});
 else if(scenario==="acquisition")expect(await read).not.toHaveProperty("contentFacts");
 else await expect(read).rejects.toThrow();
});


it("accepts only an ordinary bound long reply projection while preserving withheld and old protected references",async()=>{
 const id="550e8400-e29b-41d4-a716-446655440000",messageId="5892474d-1c8a-47e4-9550-45ed946e8197",stamp="2026-10-03T00:00:00Z";
 const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"actor"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:2,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const ref={ID:messageId,ConversationID:id,Sequence:1,Author:"ASSISTANT",CreatedAt:stamp,Content:"\u6b64\u56de\u590d\u5df2\u4fdd\u5b58\u3002",kind:"COMMERCE_GOAL_REF"};
 const text="q".repeat(20*1024), read=()=>requestAIWorkbench({route:"conversation-read",method:"GET",path:`chat/conversations/${id}`,scope:{userId:"actor",organizationId:"org"}});
 for(const message of [ref,{...ref,ordinaryReply:true,commerceGoal:{text,markdown:true}}]){
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({conversation,messages:[message],before:"",proposals:[]})));
  await expect(read()).resolves.toMatchObject({messages:[message]});
 }
 for(const message of [{...ref,ordinaryReply:true},{...ref,commerceGoal:{text,markdown:true}},{...ref,ordinaryReply:true,commerceGoal:{text}},{...ref,ordinaryReply:true,commerceGoal:{text:"short",markdown:true}},{...ref,ordinaryReply:true,commerceGoal:{text:"q".repeat(24*1024+1),markdown:true}},{...ref,Content:"\u6b64\u56de\u590d\u5f15\u7528\u4e86\u7ecf\u8425\u8d44\u6599\u3002",ordinaryReply:true,commerceGoal:{text,markdown:true}}]){
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({conversation,messages:[message],before:"",proposals:[]})));
  await expect(read()).rejects.toBeDefined();
 }
});
