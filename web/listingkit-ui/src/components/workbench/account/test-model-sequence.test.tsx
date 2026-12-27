import {cleanup,render,screen,waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {PlatformTextTest,type TestStep} from "./platform-text-test";
import {textTestReply} from "@/lib/contracts/platform-text-test";

const scope={organizationId:"org-a",userId:"operator"},member="member";
const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",revision="2",model="future-model",modelVersion="saved-v1";
const target={connectionId,credentialRevision:revision,model,modelVersion};
const identity={organizationId:scope.organizationId,actorId:scope.userId,memberId:member};
const text={terms:"文字样例"},vision={ability:"vision",terms:"看图样例"} as const;
const commerce={ability:"commerce-action-v2",terms:"经营样例"} as const;
const images=[{ability:"generation",terms:"生成一张"},{ability:"editing",terms:"编辑一张"}] as const;
function slot(ability="text",version=modelVersion){
 return JSON.stringify(["enterprise-"+ability+"-test",scope.organizationId,scope.userId,member,connectionId,revision,model,version]);
}
beforeEach(()=>{
 Object.defineProperty(navigator,"locks",{configurable:true,value:{request:async(name:string,options:unknown,run:(lock:object)=>Promise<void>)=>run({name})}});
});
afterEach(()=>{cleanup();localStorage.clear();sessionStorage.clear();Reflect.deleteProperty(navigator,"locks");vi.unstubAllGlobals()});

type Action={method:string;kind:string;request:boolean;key:string;version?:string};
function setup(steps:readonly TestStep[],intercept?:(a:Action)=>object|undefined,owner:"platform"|"enterprise"="enterprise"){
 const refresh=vi.fn(async()=>true),calls:Action[]=[];
 const fetch=vi.fn(async(url:string,init:RequestInit={})=>{
  const q=new URL(url,"https://example.invalid").searchParams;
  const body=init.body?JSON.parse(String(init.body)):undefined;
  const key=body?new Headers(init.headers).get("Idempotency-Key")!:q.get("requestKey")??q.get("offerKey")!;
  const ability=body?.ability??q.get("ability")??undefined;
  const action={method:init.method??"GET",kind:ability??"text",key,version:body?.modelVersion,request:q.has("requestKey")};
  calls.push(action);
  const version=body?.modelVersion??(owner==="platform"&&ability?"saved-v2":modelVersion);
  const offer={modelVersion:version,id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",
   quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()};
  const reply=intercept?.(action)??(body||action.request?{status:"verified",currency:"USD",costMicros:80,
   ...ability==="generation"||ability==="editing"?{images:1}:{usage:{input:17,output:2,total:19}}}:{status:"ready",offer});
  return Response.json({...identity,requestKey:body||action.request?key:undefined,result:{...target,modelVersion:version,ability,...reply}});
 });
 vi.stubGlobal("fetch",fetch);
 const component=(rev=revision)=><PlatformTextTest scope={scope} member={member} owner={owner} connectionId={connectionId} revision={rev}
  model={model} modelVersion={modelVersion} steps={steps} disabled={false} onVerified={refresh}/>;
 const view=render(component());
 const user=userEvent.setup(),click=async(name="测试模型")=>user.click(screen.getByRole("button",{name}));
 return {click,calls,refresh,view,component};
}
it("runs only applicable missing items once, sequentially under separate offers",async()=>{
 const t=setup([text,{...commerce,verified:true},vision,{...images[0],unavailable:"参考价不适用"}]);
 expect(screen.getAllByRole("button")).toHaveLength(1);
 expect(t.calls).toHaveLength(0);
 await t.click();
 await waitFor(()=>expect(t.refresh).toHaveBeenCalledTimes(1));
 expect(t.calls.map(a=>a.kind+" "+a.method)).toEqual(["text GET","text POST","vision GET","vision POST"]);
 expect(t.calls[0].key).toBe(t.calls[1].key);
 expect(t.calls[2].key).toBe(t.calls[3].key);
 expect(t.calls[0].key).not.toBe(t.calls[2].key);
 expect(localStorage.length).toBe(0);
});
it("shows a single disabled test control with all current evidence",async()=>{
 const t=setup([text,commerce,vision].map(step=>({...step,verified:true})));
 expect(screen.getByRole("button",{name:"测试模型"})).toBeDisabled();
 expect(t.calls).toHaveLength(0);
});
it("uses the new revision only on an explicit verified platform price transition",async()=>{
 const t=setup([text,vision],a=>a.kind==="text"&&a.method==="POST"?{
  status:"verified",usage:{input:17,output:2,total:19},costMicros:80,currency:"USD",enterprisePrice:"automatic",nextModelVersion:"saved-v2"}:undefined,"platform");
 await t.click();
 await waitFor(()=>expect(t.calls).toHaveLength(4));
 expect(t.calls[3]).toMatchObject({method:"POST",kind:"vision",version:"saved-v2"});
});
it("reuses an in-lock skip without synthesizing a new usage receipt",async()=>{
 const t=setup([text,commerce],a=>a.kind==="text"&&a.method==="POST"?{status:"unavailable",reason:"already-verified"}:undefined);
 await t.click();
 await waitFor(()=>expect(t.calls).toHaveLength(4));
 expect(t.calls[3].kind).toBe("commerce-action-v2");
 expect(localStorage.length).toBe(0);
});
it("does not turn a pending item into any paid test, even when another item is due",async()=>{
 const original=crypto.randomUUID();
 localStorage.setItem(slot("vision","previous"),original);
 const t=setup([text,{...vision,verified:true}],()=>({status:"unknown",modelVersion:"previous",reason:"probe_usage_unverified"}));
 await t.click("查看测试结果");
 expect(t.calls).toEqual([expect.objectContaining({key:original,kind:"vision",method:"GET",request:true})]);
 expect(localStorage.getItem(slot("vision","previous"))).toBe(original);
});
it("stops after an unknown result and does not resume automatically on remount",async()=>{
 const t=setup([text,vision],a=>a.method==="POST"?{status:"unknown",reason:"probe_usage_unverified"}:undefined);
 await t.click();
 expect(t.calls.map(a=>a.kind)).toEqual(["text","text"]);
 t.view.unmount();
 render(t.component());
 expect(screen.getByRole("button",{name:"查看测试结果"})).toBeEnabled();
 expect(t.calls).toHaveLength(2);
});
it("preserves budget denial, never schedules or retries the missing image",async()=>{
 const t=setup(images,a=>a.kind==="editing"?{status:"unavailable",reason:"test-budget-exhausted"}:undefined);
 await t.click();
 expect(await screen.findByText(/一分钟内的测试额度已用完/)).toBeVisible();
 expect(t.calls.map(a=>a.kind)).toEqual(["generation","generation","editing"]);
});
it("won't dispatch a second capability across a changed account",async()=>{
 const t=setup([text,vision],a=>{if(a.method==="POST")t.view.rerender(t.component("3"));return undefined});
 await t.click();
 expect(t.calls).toHaveLength(2);
});
it("rejects synthetic price transitions and fabricated free receipts",()=>{
 const base={...identity,requestKey:crypto.randomUUID()};
 expect(textTestReply.safeParse({...base,result:{...target,status:"unavailable",reason:"already-verified",costMicros:1,currency:"USD"}}).success).toBe(false);
 expect(textTestReply.safeParse({...base,result:{...target,status:"verified",costMicros:1,currency:"USD",usage:{input:1,output:1,total:2},nextModelVersion:"other"}}).success).toBe(false);
});
it("stops at a changed version that was not approved by the first reply",async()=>{
 const t=setup([text,vision],undefined,"platform");
 await t.click();
 expect(t.calls.map(a=>a.kind+" "+a.method)).toEqual(["text GET","text POST","vision GET"]);
 expect(await screen.findByText(/账号或型号已变化/)).toBeVisible();
});
it("stops if a different receipt appears while quoting",async()=>{
 const pending=crypto.randomUUID();
 const t=setup([text,vision],()=>{localStorage.setItem(slot("vision"),pending);return undefined});
 await t.click();
 expect(t.calls.map(a=>a.kind+" "+a.method)).toEqual(["text GET"]);
 expect(localStorage.getItem(slot("vision"))).toBe(pending);
});
it("stops on an unavailable quote for a different, unconfirmed revision",async()=>{
 const t=setup([text,vision,images[0]],a=>a.kind==="vision"?{status:"unavailable",reason:"price-missing"}:undefined,"platform");
 await t.click();
 expect(t.calls.map(a=>a.kind+" "+a.method)).toEqual(["text GET","text POST","vision GET"]);
 expect(await screen.findByText(/账号或型号已变化/)).toBeVisible();
});
it("prioritizes a stored request even after the matching capability disappears from the sheet",async()=>{
 const original=crypto.randomUUID();
 localStorage.setItem(slot("vision"),original);
 const t=setup([text]);
 await t.click("查看测试结果");
 expect(t.calls).toEqual([expect.objectContaining({key:original,kind:"vision",method:"GET",request:true})]);
});
it("stops and releases only the unsubmitted item on a changed version at dispatch",async()=>{
 const t=setup([text,vision],a=>a.kind==="text"&&a.method==="POST"?{status:"unavailable",modelVersion:"other",reason:"price-missing"}:undefined);
 await t.click();
 expect(t.calls.map(a=>a.kind+" "+a.method)).toEqual(["text GET","text POST"]);
 expect(localStorage.length).toBe(0);
});
it("shows the previous uncertainty without allowing payment for a withdrawn capability",async()=>{
 const original=crypto.randomUUID();
 localStorage.setItem(slot("editing"),original);
 const t=setup([],()=>({status:"unknown",reason:"probe_usage_unverified",newTestAfter:new Date(Date.now()-10000).toISOString()}));
 await t.click("查看测试结果");
 expect(await screen.findByText(/用量未核实/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"测试模型"})).toBeNull();
 expect(t.calls).toEqual([expect.objectContaining({key:original,kind:"editing",method:"GET",request:true})]);
});
