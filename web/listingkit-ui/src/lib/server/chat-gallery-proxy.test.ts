import {createHash} from "node:crypto";
import {afterEach,beforeEach,describe,expect,it,vi} from "vitest";
import {aiWorkbenchPath} from "@/lib/contracts/ai-workbench";
import {buildWorkbenchBrowserResponse,buildWorkbenchUpstreamRequest} from "./workbench-proxy";

const uuid=(c:string)=>c.repeat(8)+"-"+c.repeat(4)+"-4"+c.repeat(3)+"-8"+c.repeat(3)+"-"+c.repeat(12);
const path=["chat","conversations",uuid("1"),"own-product-intakes",uuid("2"),"gallery"];
const origin="http://localhost";
beforeEach(()=>vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL",origin));
afterEach(()=>vi.unstubAllEnvs());
const headers={
  origin,"sec-fetch-site":"same-origin",cookie:"shuomi_effective_organization=org-a","X-Expected-Organization-ID":"org-a",
  "X-Expected-User-ID":"seller-a","X-Expected-Member-ID":"member-a","Content-Type":"application/json",
};
const req=(additional:string[],method="GET",query="",body?:object,over:Record<string,string>={})=>
  buildWorkbenchUpstreamRequest(new Request(origin+"/api/workbench/"+[...path,...additional].join("/")+query,
    {method,headers:{...headers,...over},body:body?JSON.stringify(body):undefined}),[...path,...additional],"server-token","seller-a");
const key=uuid("3"),h="a".repeat(64);
describe("Chat gallery proxy - scoped delivery only",()=>{
  it("requires canonical routes and matching scope headers",async()=>{
    expect(aiWorkbenchPath("POST",[...path,"draft-generate"])).toBeNull();
    expect(aiWorkbenchPath("GET",[...path,"actions",key,"image","anything"])).toBeNull();
    const rejected=await req([],"GET","",undefined,{"X-Expected-User-ID":"wrong"});
    expect(rejected).toBeInstanceOf(Response);
    const wrong=await req([],"GET","",undefined,{"X-Expected-Member-ID":"member-a, member-b"});
    expect(wrong).toBeInstanceOf(Response);
    const call=await req([]);
    expect(call).not.toBeInstanceOf(Response);
    if(call instanceof Response)throw new Error(await call.text());
    expect(new Headers(call.init.headers).get("X-Expected-Member-ID")).toBe("member-a");
    expect(call.responseContract).toBe("ai-chat-gallery-overview");
    expect(call.sourceMutation).toBe(false);
  });
  it("only allows stable exact JSON for preview and confirmation, without a retry on preview",async()=>{
    const input={basisDigest:h,edit:{role:"main",copy:{title:""}}};
    const preview=await req(["preview"],"POST","",input);
    expect(preview).not.toBeInstanceOf(Response);
    if(preview instanceof Response)throw new Error(await preview.text());
    expect(preview.responseContract).toBe("ai-chat-gallery-preview");
    expect(preview.sourceMutation).toBe(false);
    expect(await req(["preview"],"POST","",input,{"Idempotency-Key":key})).toBeInstanceOf(Response);
    const slots=["main","scene","benefits","detail","specifications"].map(role=>({role,copy:{title:""},digest:h}));
    const body={basisDigest:h,actionId:key,slots};
    const wrong=await req(["confirm"],"POST","",body,{"Idempotency-Key":uuid("4")});
    expect(wrong).toBeInstanceOf(Response);
    const accepted=await req(["confirm"],"POST","",body,{"Idempotency-Key":key});
    expect(accepted).not.toBeInstanceOf(Response);
    if(accepted instanceof Response)throw new Error(await accepted.text());
    expect(accepted.sourceMutation).toBe(true);
    expect(accepted.expectedStoreId).toBe(key);
  });
  it("requires explicit missing roles on its own storyboard save action",async()=>{
    const body={basisDigest:h,actionId:key,slots:["main","benefits"].map(role=>({role,copy:{title:""},digest:h})),
      storyboardApproval:{mode:"product-gallery-storyboard-archive-v1",identity:h,missing:["scene","detail","specifications"]}};
    expect(await req(["confirm"],"POST","",body,{"Idempotency-Key":key})).toBeInstanceOf(Response);
    expect(await req(["storyboard-confirm"],"POST","",body,{"Idempotency-Key":uuid("5")})).toBeInstanceOf(Response);
    const wrong={...body,storyboardApproval:{...body.storyboardApproval,missing:["detail","scene","specifications"]}};
    expect(await req(["storyboard-confirm"],"POST","",wrong,{"Idempotency-Key":key})).toBeInstanceOf(Response);
    const valid=await req(["storyboard-confirm"],"POST","",body,{"Idempotency-Key":key});
    expect(valid).not.toBeInstanceOf(Response);
    if(valid instanceof Response)throw new Error(await valid.text());
    expect(valid.sourceMutation).toBe(true);
    expect(valid.expectedStoreId).toBe(key);
    expect(valid.responseContract).toBe("ai-chat-gallery-storyboard-confirm");
  });
  it("reads the exact historical and outlined gallery receipts, never an unknown renderer",async()=>{
    const roles=["main","benefits"];
    const payload={actionId:key,state:"ready",revision:1,basisDigest:h,fontDigest:h,
      slots:roles.map(role=>({role,copy:{title:""},digest:h})),
      storyboardApproval:{mode:"product-gallery-storyboard-archive-v1",identity:h,missing:["scene","detail","specifications"]},
      manifest:{sha256:h,bytes:400,entries:roles.map(role=>({slot:role,sha256:h,bytes:100}))}};
    const ret=(renderer:string)=>buildWorkbenchBrowserResponse(new Response(JSON.stringify({...payload,renderer}),{
      headers:{"Content-Type":"application/json"},
    }),"ai-chat-gallery-status",key);
    for(const renderer of ["shuomi-gallery-layout-en-v1","shuomi-gallery-layout-en-v2-outlined-callouts"]){
      const reply=await ret(renderer);
      expect(reply.status).toBe(200);
      expect((await reply.json()).renderer).toBe(renderer);
    }
    expect((await ret("shuomi-gallery-layout-en-v3-unknown")).status).toBe(502);
  });
  it("keeps the outline review authority bound to the exact ready v1 archive",async()=>{
    const roles=["main","scene","benefits","detail","specifications"];
    const receipt={actionId:key,state:"ready",revision:1,basisDigest:h,fontDigest:h,renderer:"shuomi-gallery-layout-en-v1",
      slots:roles.map(role=>({role,copy:{title:""},digest:h})),
      manifest:{sha256:h,bytes:600,entries:roles.map(slot=>({slot,sha256:h,bytes:100}))}};
    const basis={digest:"b".repeat(64),outlineReviewActionId:key,slots:roles.map(role=>({role,available:true,facts:null}))};
    const ret=(b:object,r:object)=>buildWorkbenchBrowserResponse(new Response(JSON.stringify({basis:b,receipt:r}),
      {headers:{"Content-Type":"application/json"}}),"ai-chat-gallery-overview");
    expect((await ret(basis,receipt)).status).toBe(200);
    expect((await ret({...basis,outlineReviewActionId:uuid("4")},receipt)).status).toBe(502);
    expect((await ret(basis,{...receipt,state:"pending"})).status).toBe(502);
    expect((await ret(basis,{...receipt,renderer:"shuomi-gallery-layout-en-v2-outlined-callouts"})).status).toBe(502);
    const successor={...receipt,actionId:uuid("4"),parentActionId:key,renderer:"shuomi-gallery-layout-en-v2-outlined-callouts",revision:2};
    for(const state of ["quota_rejected","source_changed","closed"]){
      expect((await ret(basis,{...successor,state})).status).toBe(200);
      expect((await ret({...basis,outlineReviewActionId:uuid("4")},{...successor,state})).status).toBe(502);
    }
    expect((await ret(basis,{...successor,state:"pending"})).status).toBe(502);
    expect((await ret(basis,{...successor,state:"closed",parentActionId:undefined})).status).toBe(502);
  });
  it("binds the separate old-preview retirement to the old action, source basis and mutation token",async()=>{
    const roles=["main","scene","benefits","detail","specifications"];
    const body={actionId:key,basisDigest:h,slots:roles.map(role=>({role,copy:{title:""},digest:h}))};
    const ok=await req(["actions",key,"retire-outline"],"POST","",body,{"Idempotency-Key":key});
    expect(ok).not.toBeInstanceOf(Response);
    if(ok instanceof Response)throw new Error(await ok.text());
    expect(ok.sourceMutation).toBe(true);
    expect(ok.expectedStoreId).toBe(key+":"+h);
    expect(await req(["actions",uuid("4"),"retire-outline"],"POST","",body,{"Idempotency-Key":key})).toBeInstanceOf(Response);
    const response=(basisDigest:string)=>buildWorkbenchBrowserResponse(new Response(JSON.stringify({actionId:key,basisDigest,disposition:"retired"}),
      {headers:{"Content-Type":"application/json"}}),"ai-chat-gallery-retire-outline",ok.expectedStoreId);
    expect((await response(h)).status).toBe(200);
    expect((await response("b".repeat(64))).status).toBe(502);
  });
  it("recovers only the existing action at the same key with no input replacement",async()=>{
    const original=await req(["actions",key,"recover"],"POST","",undefined,{"Idempotency-Key":key});
    expect(original).not.toBeInstanceOf(Response);
    if(original instanceof Response)throw new Error(await original.text());
    expect(original.sourceMutation).toBe(true);
    expect(original.expectedStoreId).toBe(key);
    expect(original.init.body).toBeUndefined();
    const wrong=await req(["actions",key,"recover"],"POST","",undefined,{"Idempotency-Key":uuid("5")});
    expect(wrong).toBeInstanceOf(Response);
    const override=await req(["actions",key,"recover"],"POST","",{edit:"wrong"},{"Idempotency-Key":key});
    expect(override).toBeInstanceOf(Response);
  });
  it("only reads the exact approved source slot and rejects raw upstream details",async()=>{
    const p=["actions",key,"origin","scene"];
    const valid=await req(p);
    expect(valid).not.toBeInstanceOf(Response);
    if(valid instanceof Response)throw new Error(await valid.text());
    expect(valid.responseContract).toBe("ai-chat-gallery-origin");
    expect(valid.sourceMutation).toBe(false);
    expect(valid.expectedStoreId).toBe(key+":scene");
    expect(await req(p,"GET","?run=outside")).toBeInstanceOf(Response);
    expect(await req(p,"GET","",undefined,{"Idempotency-Key":key})).toBeInstanceOf(Response);
    expect(aiWorkbenchPath("GET",[...path,"actions",key,"origin","wrong"])).toBeNull();
    expect(aiWorkbenchPath("POST",[...path,...p])).toBeNull();
    const payload={actionId:key,role:"scene",basisDigest:h,revision:1,kind:"generated_candidate",sourceVersion:"1",attempt:2};
    const ret=(value:object)=>buildWorkbenchBrowserResponse(new Response(JSON.stringify(value),{
      headers:{"Content-Type":"application/json"},
    }),"ai-chat-gallery-origin",valid.expectedStoreId);
    const reply=await ret(payload);
    expect(reply.status).toBe(200);
    expect(reply.headers.get("cache-control")).toBe("private, no-store");
    expect(await reply.json()).toEqual(payload);
    for(const wrong of [{...payload,role:"main"},{...payload,actionId:uuid("8")},{...payload,rawUrl:"https://example.invalid/private"},
      {...payload,providerReceipt:"not-issued-by-this-route"},{...payload,kind:"unavailable"}]){
      expect((await ret(wrong)).status).toBe(502);
    }
  });
  it("forwards only a bounded photo frame on an authenticated benefit preview",async()=>{
    const body={basisDigest:h,edit:{role:"benefits",copy:{title:""}}};
    const preview=await req(["preview"],"POST","",body);
    if(preview instanceof Response)throw new Error(await preview.text());
    expect(preview.expectedStoreId).toBe("benefits");
    const png=Buffer.from([137,80,78,71,13,10,26,10]);
    const frame="42,302,940,626";
    const response=(layout?:string, digest=createHash("sha256").update(png).digest("hex"))=>new Response(new Uint8Array(png),{
      headers:{"Content-Type":"image/png","Content-Length":String(png.length),"X-Chat-Gallery-SHA256":digest,
        "X-Chat-Gallery-Preview":h,...(layout===undefined?{}:{"X-Chat-Gallery-Photo-Frame":layout})},
    });
    const ret=(layout?:string,role="benefits")=>buildWorkbenchBrowserResponse(response(layout),"ai-chat-gallery-preview",role);
    const r=await ret(frame);
    expect(r.status).toBe(200);
    expect(r.headers.get("x-chat-gallery-photo-frame")).toBe(frame);
    expect(r.headers.get("cache-control")).toBe("private, no-store");
    expect((await ret()).status).toBe(200);
    for(const invalid of ["42,302,983,626","42,-1,940,626","42,302,0,626","42,302,940,0","42,302,940,723","42.5,302,940,626",frame+",1"]){
      expect((await ret(invalid)).status).toBe(502);
    }
    expect((await ret(frame,"scene")).status).toBe(502);
    expect((await buildWorkbenchBrowserResponse(response(frame,h),"ai-chat-gallery-preview","benefits")).status).toBe(502);
  });
  it("validates selected order and hashes binary bytes before returning a private attachment",async()=>{
    const valid=await req(["actions",key,"zip"],"GET","?slots=main,benefits");
    expect(valid).not.toBeInstanceOf(Response);
    for(const value of ["benefits,main","main,main","main&slots=scene","main&secret=1"]){
      expect(await req(["actions",key,"zip"],"GET","?slots="+value)).toBeInstanceOf(Response);
    }
    const png=Buffer.from([137,80,78,71,13,10,26,10]);
    const sha=createHash("sha256").update(png).digest("hex");
    const ret=(digest:string,filename="03-benefits.png")=>buildWorkbenchBrowserResponse(new Response(new Uint8Array(png),{
      headers:{"Content-Type":"image/png","Content-Length":String(png.length),"X-Chat-Gallery-SHA256":digest,
        "Content-Disposition":'attachment; filename="'+filename+'"'},
    }),"ai-chat-gallery-image","benefits");
    const reply=await ret(sha);
    expect(reply.status).toBe(200);
    expect(reply.headers.get("cache-control")).toBe("private, no-store");
    expect(reply.headers.get("x-chat-gallery-bytes")).toBe(String(png.length));
    expect(reply.headers.get("content-disposition")).toBe('attachment; filename="03-benefits.png"');
    expect((await ret(h)).status).toBe(502);
    expect((await ret(sha,"02-scene.png")).status).toBe(502);
  });
});
