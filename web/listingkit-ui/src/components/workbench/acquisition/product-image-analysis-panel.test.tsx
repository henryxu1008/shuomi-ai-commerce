import {createHash,webcrypto} from "node:crypto";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {ProductImageAnalysisPanel} from "./product-image-analysis-panel";
const context=vi.hoisted(()=>({imageAnalysisAvailable:true as boolean|undefined,user:{id:"actor"},effectiveOrganization:{id:"B"},permissions:["workbench.agent.use","local_agent.write"] as string[]|undefined}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>context}));
vi.mock("../agents/agent-configuration-hooks",()=>({useConfigurationRead:()=>({data:{mode:"review",revision:"0"}})}));
const id="11111111-1111-4111-8111-111111111111",key="22222222-2222-4222-8222-222222222222",hash="a".repeat(64),base=`/api/workbench/sourcing/1688/acquisitions/${id}/images/analysis`;
const imageBytes=Buffer.from("89504e470d0a1a0a", "hex");
const contentSha256=createHash("sha256").update(imageBytes).digest("hex");
let fetch:ReturnType<typeof vi.fn>,current:Record<string,unknown>,uncertain:boolean;
const slot=`product-image-analysis:actor:B:acquisition:${id}`;
const pending=()=>JSON.parse(localStorage.getItem(slot)!) as {key:string;uncertain:boolean};
function installLocks(wait?:Promise<void>){
 const held=new Set<string>();
 Object.defineProperty(navigator,"locks",{configurable:true,value:{
  async request(name:string,options:LockOptions,run:(lock:object|null)=>Promise<void>){
   if(!options.ifAvailable)throw Error("old clicks must not queue");
   if(held.has(name))return run(null);
   held.add(name);
   try{if(wait)await wait;await run({name})}finally{held.delete(name)}
  }
 }});
}
beforeEach(()=>{
 installLocks();
 context.imageAnalysisAvailable=true;
 vi.stubGlobal("crypto",webcrypto);
 vi.stubGlobal("URL",class extends URL {
  static createObjectURL(){return "blob:analysis-preview"}
  static revokeObjectURL(){}
 });
 localStorage.clear();uncertain=false;context.permissions=["workbench.agent.use","local_agent.write"];current={contextKind:"acquisition",contextId:id,requestKey:key,catalogVersion:"1",publicationId:"pub",unitVersion:"ai-micropoint-v1",status:"prepared",stopReason:"",runId:"",kind:"source",imageId:"img",modelId:"enterprise-mini",preparationId:id,configurationDigest:hash,sendAvailable:true,selectionDigest:hash,contentSha256,maximumMicropoints:"1000001",actualMicropoints:"",width:2,height:2};
 fetch=vi.fn(async(input,init)=>{const url=String(input);if(url===base)return Response.json({contextKind:"acquisition",contextId:id,productKey:"p",catalogVersion:"1",publicationId:"pub",ready:true,reason:"",inventoryStatus:"NOT_READY",inventoryDigest:"",choices:[{kind:"source",id:"img",url:"https://images.test/1.png"}]});if(url.endsWith("/runs"))return Response.json({contextKind:"acquisition",contextId:id,items:[],nextCursor:""});if(url.endsWith("/prepare")){current={...current,requestKey:new Headers(init.headers).get("Idempotency-Key")};return Response.json(current)}if(url.endsWith("/confirm")){if(uncertain)throw Error("lost reply");current={...current,status:"completed",runId:id,actualMicropoints:"31",opinion:{observations:[],suggestions:[],unknowns:["仅离线示例"]}};return Response.json(current)}if(url.endsWith("/preview"))return new Response(imageBytes,{headers:{"Content-Type":"image/png"}});if(url.includes("/by-key/"))return Response.json(current);throw Error(url)});vi.stubGlobal("fetch",fetch);
});
afterEach(()=>{cleanup();vi.unstubAllGlobals();localStorage.clear();Reflect.deleteProperty(navigator,"locks")});
const clicks=(suffix:string)=>fetch.mock.calls.filter(([url])=>String(url).endsWith(suffix));
const prepare=()=>screen.getByRole("button",{name:"核对所选图片"});
const verify=()=>screen.getByRole("button",{name:"核实原请求"});
const send=()=>screen.getByRole("button",{name:"发送所选图片并检查"});
it.each([false,undefined])("keeps the scoped supply receipt without reading unmounted routes (available: %s)",available=>{
 context.imageAnalysisAvailable=available;
 const supplySlot="product-image-analysis:actor:B:supply:"+id;
 const marker=JSON.stringify({key,uncertain:true,followUp:"confirm"});
 localStorage.setItem(supplySlot,marker);
 localStorage.setItem(supplySlot.replace(":B:",":A:"),JSON.stringify({key:id,uncertain:true}));
 const panel=<ProductImageAnalysisPanel kind="supply" contextId={id}/>;
 const view=render(panel);
 expect(fetch).not.toHaveBeenCalled();
 expect(screen.getByText(/暂不提供单图检查/)).toBeVisible();
 expect(screen.getByText("原请求编号："+key)).toBeVisible();
 expect(screen.queryByText(new RegExp(id))).toBeNull();
 expect(screen.queryByRole("button")).toBeNull();
 expect(localStorage.getItem(supplySlot)).toBe(marker);
 context.permissions=[];
 view.rerender(<ProductImageAnalysisPanel kind="supply" contextId={id}/>);
 expect(view.container).toBeEmptyDOMElement();
 expect(localStorage.getItem(supplySlot)).toBe(marker);
});

it("tracks storage changes without exposing malformed data or replaying a request on recovery",async()=>{
 context.imageAnalysisAvailable=false;
 localStorage.setItem(slot,"bad-raw-value");
 const view=render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 expect(screen.getByRole("alert")).toHaveTextContent(/浏览器存储/);
 expect(screen.queryByText(/bad-raw-value/)).toBeNull();
 expect(localStorage.getItem(slot)).toBe("bad-raw-value");
 const marker=JSON.stringify({key,uncertain:true,followUp:"read"});
 localStorage.setItem(slot,marker);
 fireEvent(window,new StorageEvent("storage",{key:slot}));
 expect(screen.getByText("原请求编号："+key)).toBeVisible();
 expect(fetch).not.toHaveBeenCalled();
 context.imageAnalysisAvailable=true;
 view.rerender(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 expect(await screen.findByText(/暂无已开始的检查/)).toBeVisible();
 expect(fetch.mock.calls.map(([url])=>url)).toEqual([base,base+"/runs"]);
 expect(verify()).toBeEnabled();
 expect(localStorage.getItem(slot)).toBe(marker);
});

it("retains history for a read-only member when no model is ready",async()=>{
 context.permissions=["workbench.agent.use"];
 fetch.mockResolvedValueOnce(Response.json({contextKind:"acquisition",contextId:id,productKey:"p",catalogVersion:"1",publicationId:"pub",
  ready:false,reason:"MODEL_NOT_READY",inventoryStatus:"NOT_READY",inventoryDigest:"",choices:[]}));
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 expect(await screen.findByText(/图片分析模型还需检查配置/)).toBeVisible();
 expect(await screen.findByText(/暂无已开始的检查/)).toBeVisible();
 expect(prepare()).toBeDisabled();
 expect(fetch.mock.calls.map(([url])=>url)).toEqual([base,base+"/runs"]);
});

it.each(["sources","recent"])("retries only the failed supply %s read without losing the original confirmation",async failed=>{
 const supplyBase=`/api/workbench/supply-preparations/sources/${id}/images/analysis`;
 const marker=JSON.stringify({key,uncertain:true,followUp:"confirm"});
 const supplySlot=`product-image-analysis:actor:B:supply:${id}`;
 localStorage.setItem(supplySlot,marker);
 let unavailable=true;
 fetch.mockImplementation(async(input)=>{
  const isHistory=String(input).endsWith("/runs");
  if(unavailable&&isHistory===(failed==="recent"))return Response.json({code:"DEPENDENCY_UNAVAILABLE"},{status:503});
  const binding={contextKind:"collection",contextId:id};
  return Response.json(isHistory?{...binding,items:[],nextCursor:""}:{...binding,productKey:"p",catalogVersion:"1",publicationId:"pub",
   ready:true,reason:"",inventoryStatus:"NOT_READY",inventoryDigest:"",choices:[{kind:"source",id:"img",url:"https://images.test/1.png"}]});
 });
 render(<ProductImageAnalysisPanel kind="supply" contextId={id}/>);
 const retry=await screen.findByRole("button",{name:failed==="sources"?"重新读取图片来源":"重新读取检查历史"});
 expect(screen.queryByText("正在读取图片来源")).toBeNull();
 expect(screen.getByRole("alert")).toHaveTextContent(failed==="sources"?"图片来源":"检查历史");
 if(failed==="sources")expect(screen.getByText(/暂无已开始的检查/)).toBeVisible();
 else expect(screen.getByLabelText("待检查图片")).toBeDisabled();
 unavailable=false;
 fireEvent.click(retry);
 await waitFor(()=>expect(screen.queryByRole("alert")).toBeNull());
 expect(await screen.findByLabelText("待检查图片")).toBeDisabled();
 expect(await screen.findByText(/暂无已开始的检查/)).toBeVisible();
 expect(clicks(supplyBase)).toHaveLength(failed==="sources"?2:1);
 expect(clicks(supplyBase+"/runs")).toHaveLength(failed==="recent"?2:1);
 expect(fetch.mock.calls.map(([,init])=>init.method)).toEqual(["GET","GET","GET"]);
 expect(localStorage.getItem(supplySlot)).toBe(marker);
 expect(verify()).toBeEnabled();
});

async function prepareImage(){
 const page=render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.change(await screen.findByLabelText("待检查图片"),{target:{value:"source:img"}});
 fireEvent.click(prepare());
 fireEvent.load(await screen.findByAltText("即将发送给模型的图片"));
 await waitFor(()=>expect(send()).toBeEnabled());
 return page;
}

it.each(["read","confirm","prepare"])("rejects a stale %s even before the other tab's storage event arrives",async action=>{
 await prepareImage();
 const original=pending();
 localStorage.setItem(slot,JSON.stringify({key,uncertain:true}));
 fireEvent.click(action==="read"?verify():action==="confirm"?send():prepare());
 await waitFor(()=>expect(screen.getByText(new RegExp(key))).toBeVisible());
 expect(pending()).toEqual({key,uncertain:true});
 expect(prepare()).toBeDisabled();
 expect(clicks("/confirm")).toHaveLength(0);
 expect(clicks("/prepare")).toHaveLength(1);
 expect(clicks("/by-key/"+original.key)).toHaveLength(0);
});
it("invalidates the old tab's preview and only reads the current key after a storage event",async()=>{
 await prepareImage();
 localStorage.setItem(slot,JSON.stringify({key,uncertain:true}));
 current={...current,requestKey:key,status:"unknown",sendAvailable:false};
 fireEvent(window,new StorageEvent("storage",{key:slot}));
 expect(screen.queryByAltText("即将发送给模型的图片")).toBeNull();
 fireEvent.click(verify());
 await screen.findByText(/仅查询原结果/);
 expect(clicks("/by-key/"+key)).toHaveLength(1);
 expect(clicks("/confirm")).toHaveLength(0);
 expect(prepare()).toBeDisabled();
});
it.each(["read","confirm"])("discards late %s responses after another request has replaced the slot",async action=>{
 await prepareImage();
 const result={...current,requestKey:pending().key,status:"completed",runId:id,actualMicropoints:"31",opinion:{observations:[],suggestions:[],unknowns:["过时结果"]}};
 const delayed=Promise.withResolvers<Response>();
 fetch.mockImplementationOnce(()=>delayed.promise);
 fireEvent.click(action==="read"?verify():send());
 await waitFor(()=>expect(clicks(action==="read"?"/by-key/"+result.requestKey:"/confirm")).toHaveLength(1));
 localStorage.setItem(slot,JSON.stringify({key,uncertain:true}));
 await act(async()=>delayed.resolve(Response.json(result)));
 await waitFor(()=>expect(verify()).toBeEnabled());
 expect(pending()).toEqual({key,uncertain:true});
 expect(screen.queryByText("过时结果")).toBeNull();
 expect(prepare()).toBeDisabled();
});
it("only allows the same key after an ambiguous confirm reads back as prepared",async()=>{
 await prepareImage();
 const original=pending().key;
 uncertain=true;fireEvent.click(send());
 await screen.findByRole("alert");
 fireEvent.click(verify());
 await waitFor(()=>expect(send()).toBeEnabled());
 expect(prepare()).toBeDisabled();
 expect(clicks("/confirm")).toHaveLength(1);
 uncertain=false;fireEvent.click(send());
 await screen.findByText("仅离线示例");
 expect(clicks("/by-key/"+original+"/confirm")).toHaveLength(2);
 expect(prepare()).toBeEnabled();
});
it("does not revive a stale preview when another tab settles the same key",async()=>{
 await prepareImage();
 uncertain=true;fireEvent.click(send());
 await screen.findByText(/结果尚未确认，请核实/);
 localStorage.setItem(slot,JSON.stringify({key:pending().key,uncertain:false}));
 fireEvent(window,new StorageEvent("storage",{key:slot}));
 expect(screen.queryByRole("button",{name:"发送所选图片并检查"})).toBeNull();
 expect(screen.queryByText(/结果尚未确认，请核实/)).toBeNull();
 expect(prepare()).toBeEnabled();
 expect(clicks("/confirm")).toHaveLength(1);
});
it("keeps a reported unknown pinned if a later read only finds preparation",async()=>{
 await prepareImage();
 const original=pending().key;
 fetch.mockResolvedValueOnce(Response.json({...current,status:"unknown",sendAvailable:false,runId:id}));
 fireEvent.click(send());
 await screen.findByText(/仅查询原结果/);
 fireEvent.click(verify());
 await waitFor(()=>expect(verify()).toBeEnabled());
 expect(prepare()).toBeDisabled();
 expect(pending().key).toBe(original);
 expect(clicks("/confirm")).toHaveLength(1);
});
it.each(["permission","availability"])("does not carry a delayed confirmation across a %s change",async change=>{
 const view=await prepareImage();
 const wait=Promise.withResolvers<void>();
 installLocks(wait.promise);
 fireEvent.click(send());
 if(change==="permission")context.permissions=["workbench.agent.use"];
 else context.imageAnalysisAvailable=false;
 view.rerender(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 await act(async()=>wait.resolve());
 expect(clicks("/confirm")).toHaveLength(0);
 expect(pending().uncertain).toBe(false);
});
it.each(["busy","unsupported","broken"])("fails closed before a fresh preparation with %s locking or storage",async failure=>{
 if(failure==="broken")localStorage.setItem(slot,"invalid");
 else Object.defineProperty(navigator,"locks",{configurable:true,value:failure==="unsupported"?undefined:{
  request:async(_name:string,_options:LockOptions,run:(lock:null)=>unknown)=>run(null),
 }});
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.change(await screen.findByLabelText("待检查图片"),{target:{value:"source:img"}});
 fireEvent.click(prepare());
 await screen.findByRole("alert");
 expect(clicks("/prepare")).toHaveLength(0);
 expect(localStorage.getItem(slot)).toBe(failure==="broken"?"invalid":null);
});
it.each([undefined,[]])("does not expose or read the analysis capability without a permission projection %s",permissions=>{
 context.permissions=permissions;render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);expect(screen.queryByLabelText("单图只读检查")).toBeNull();expect(fetch).not.toHaveBeenCalled();
});
it("keeps provider-paid analysis linked to the original request on preview and replay",async()=>{
 current={...current,billingMode:"usage_only",maximumMicropoints:"0"};
 await prepareImage();
 expect(screen.getByLabelText("原检查结果")).toHaveTextContent(/企业直接向服务商付费.*不扣 AI 点数/);
 expect(clicks("/confirm")).toHaveLength(0);
 current={...current,sendAvailable:false,status:"completed",runId:id,actualMicropoints:"0",opinion:{observations:[],suggestions:[],unknowns:["已读取直付检查"]}};
 fireEvent.click(verify());
 expect(await screen.findByText("已读取直付检查")).toBeVisible();
 expect(screen.getByLabelText("原检查结果")).toHaveTextContent("不扣 AI 点数");
 expect(screen.queryByText(/实际 0 点/)).toBeNull();
 expect(clicks("/confirm")).toHaveLength(0);
});
it.each(["unknown","failed","not_sent"])("never implies a platform hold or debit on a %s direct receipt",async status=>{
 current={...current,billingMode:"usage_only",maximumMicropoints:"0",status,actualMicropoints:status==="unknown"?"":"0",sendAvailable:false};
 localStorage.setItem(slot,JSON.stringify({key,uncertain:status==="unknown"}));
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.click(verify());
 const result=await screen.findByLabelText("原检查结果");
 expect(result).toHaveTextContent("不扣 AI 点数");
 expect(result).not.toHaveTextContent(/原占用|实际 0 点|原账本结算/);
 expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});
it("requires the exact preview before the send button and renders the readonly result",async()=>{
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.change(await screen.findByLabelText("待检查图片"),{target:{value:"source:img"}});
 fireEvent.click(screen.getByRole("button",{name:"核对所选图片"}));
 const preview=await screen.findByAltText("即将发送给模型的图片");
 expect(screen.getByText(/模型 enterprise-mini/)).toBeVisible();
 expect(screen.getByLabelText("原检查结果")).toHaveTextContent("按实际用量扣点");
 expect(screen.queryByText(/1.000001 点/)).toBeNull();
 expect(screen.queryByRole("checkbox")).toBeNull();
 const confirm=screen.getByRole("button",{name:"发送所选图片并检查"});expect(confirm).toBeDisabled();
 expect(fetch.mock.calls.filter(([,i])=>i?.method==="POST")).toHaveLength(1);
 fireEvent.load(preview);await waitFor(()=>expect(confirm).toBeEnabled());fireEvent.click(confirm);
 expect(await screen.findByText("仅离线示例")).toBeVisible();
 expect(screen.getByText("模型 enterprise-mini")).toBeVisible();
 const usage=screen.getByText(/0.000031 点/);expect(usage).not.toBeVisible();
 const disclosure=screen.getByText("查看原检查用量记录");expect(disclosure).toBeVisible();fireEvent.click(disclosure);expect(usage).toBeVisible();
 expect(screen.queryByRole("button",{name:/采用|保存结果|重试生成/})).toBeNull();
 const confirmations=fetch.mock.calls.filter(([u])=>String(u).endsWith("/confirm"));
 expect(confirmations).toHaveLength(1);
 expect(JSON.parse(confirmations[0][1].body)).toStrictEqual({
  version:"selected-image-v2",preparationId:id,configurationDigest:hash,selectionDigest:hash,contentSha256,modelId:"enterprise-mini",
 });
});
it.each([
 ["failed","31","0.000031","检查未完成可展示结果"],
 ["unknown","31","0.000031","结果尚未确认；保留原请求和原占用"],
 ["not_sent","0","0","已确认未发送，实际用量为零"],
])("preserves actual usage and the original %s receipt on a read only",async(status,micropoints,points,reason)=>{
 current={...current,status,actualMicropoints:micropoints,sendAvailable:false};
 localStorage.setItem(`product-image-analysis:actor:B:acquisition:${id}`,JSON.stringify({key,uncertain:status==="unknown"}));
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.click(screen.getByRole("button",{name:"核实原请求"}));
 expect(await screen.findByText(new RegExp(reason))).toBeVisible();
 expect(screen.getByText(`模型 enterprise-mini · 实际 ${points} 点`)).toBeVisible();
 expect(screen.queryByText("查看原检查用量记录")).toBeNull();
 expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});
it("retains an uncertain original request across reload without automatically posting again",async()=>{
 uncertain=true;const view=render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.change(await screen.findByLabelText("待检查图片"),{target:{value:"source:img"}});fireEvent.click(screen.getByRole("button",{name:"核对所选图片"}));fireEvent.load(await screen.findByAltText("即将发送给模型的图片"));
 const confirm=screen.getByRole("button",{name:"发送所选图片并检查"});
 await waitFor(()=>expect(confirm).toBeEnabled());
 fireEvent.click(confirm);
 await screen.findByText(/结果尚未确认/);expect(screen.getByRole("button",{name:"核对所选图片"})).toBeDisabled();const posts=fetch.mock.calls.filter(([,i])=>i?.method==="POST").length;
 view.unmount();render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);fireEvent.click(await screen.findByRole("button",{name:"核实原请求"}));
 await waitFor(()=>expect(fetch.mock.calls.filter(([u])=>String(u).includes("/by-key/")).length).toBeGreaterThan(0));expect(fetch.mock.calls.filter(([,i])=>i?.method==="POST")).toHaveLength(posts);
});

it.each([[503,"PRODUCT_AGENT_UNAVAILABLE"],[503,"DEPENDENCY_UNAVAILABLE"],[409,"AGENT_CONFLICT"]])("retains the original key after confirm readback fails with %s %s",async(status,code)=>{
 let rejectRead=true;const original=fetch.getMockImplementation()! as (input:unknown,init:RequestInit)=>Promise<Response>;fetch.mockImplementation(async(input,init)=>{if(String(input).endsWith("/confirm")){current={...current,status:"completed",runId:id,actualMicropoints:"31",opinion:{observations:[],suggestions:[],unknowns:["原结果已保存"]}};return Response.json({code},{status})}if(String(input).split("/").at(-2)==="by-key"&&init.method==="GET"&&rejectRead){rejectRead=false;return Response.json({code:"FORBIDDEN"},{status:403})}return original(input,init)});
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);fireEvent.change(await screen.findByLabelText("待检查图片"),{target:{value:"source:img"}});fireEvent.click(screen.getByRole("button",{name:"核对所选图片"}));fireEvent.load(await screen.findByAltText("即将发送给模型的图片"));
 const confirm=screen.getByRole("button",{name:"发送所选图片并检查"});
 await waitFor(()=>expect(confirm).toBeEnabled());
 fireEvent.click(confirm);
 await screen.findByRole("alert");expect(screen.getByRole("button",{name:"核对所选图片"})).toBeDisabled();expect(screen.getByRole("button",{name:"发送所选图片并检查"})).toBeDisabled();
 const storage=localStorage.getItem(`product-image-analysis:actor:B:acquisition:${id}`)!;expect(JSON.parse(storage).uncertain).toBe(true);
 fireEvent.click(screen.getByRole("button",{name:"核实原请求"}));await screen.findByText("当前身份无权执行此操作。");expect(screen.getByRole("button",{name:"核对所选图片"})).toBeDisabled();expect(JSON.parse(localStorage.getItem(`product-image-analysis:actor:B:acquisition:${id}`)!).uncertain).toBe(true);
 fireEvent.click(screen.getByRole("button",{name:"核实原请求"}));expect(await screen.findByText("原结果已保存")).toBeVisible();expect(fetch.mock.calls.filter(([,i])=>i?.method==="POST")).toHaveLength(2);
});
it("allows a new preparation after a proven initial rejection",async()=>{
 const original=fetch.getMockImplementation()! as (input:unknown,init:RequestInit)=>Promise<Response>;fetch.mockImplementation(async(input,init)=>String(input).endsWith("/prepare")?Response.json({code:"CONFIGURATION_CHANGED"},{status:409}):original(input,init));
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);fireEvent.change(await screen.findByLabelText("待检查图片"),{target:{value:"source:img"}});fireEvent.click(screen.getByRole("button",{name:"核对所选图片"}));await screen.findByRole("alert");expect(screen.getByRole("button",{name:"核对所选图片"})).not.toBeDisabled();
});

it("drops unreadable history and restarts at the first page after a denied cursor",async()=>{
 const original=fetch.getMockImplementation()! as (input:unknown,init:RequestInit)=>Promise<Response>;
 let firstPages=0;
 fetch.mockImplementation(async(input,init)=>{
  if(String(input).endsWith("/runs?cursor="+id))return Response.json({code:"FORBIDDEN"},{status:403});
  if(!String(input).endsWith("/runs"))return original(input,init);
  firstPages++;
  return Response.json({contextId:id,contextKind:"acquisition",nextCursor:firstPages===1?id:"",items:[
   {requestKey:firstPages===1?id:key,runId:id,operationId:id,contextKind:"acquisition",productKey:"p",targetPlatform:"product",phase:"stopped",revision:"1",startedAt:"2026-12-10T00:00:00Z"},
  ]});
 });
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.click(await screen.findByRole("button",{name:"更早记录"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("无权读取检查历史");
 expect(screen.queryByRole("button",{name:/查看原检查/})).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"重新读取检查历史"}));
 expect(await screen.findByRole("button",{name:/查看原检查/})).toHaveTextContent(key);
 expect(clicks(base)).toHaveLength(1);
 expect(firstPages).toBe(2);
});

it.each([200,403])("only reads history without replacing an unrelated unresolved confirmation (%s)",async status=>{
 const active=JSON.stringify({key,uncertain:true,followUp:"confirm"});
 localStorage.setItem(slot,active);
 const original=fetch.getMockImplementation()! as (input:unknown,init:RequestInit)=>Promise<Response>;
 fetch.mockImplementation(async(input,init)=>{
  if(String(input).endsWith("/runs"))return Response.json({contextId:id,contextKind:"acquisition",nextCursor:"",items:[
   {requestKey:id,runId:id,operationId:id,contextKind:"acquisition",productKey:"p",targetPlatform:"product",phase:"stopped",revision:"1",startedAt:"2026-12-10T00:00:00Z"},
  ]});
  if(String(input).endsWith("/by-key/"+id))return status===403?Response.json({code:"FORBIDDEN"},{status}):
   Response.json({...current,requestKey:id,status:"completed",runId:id,actualMicropoints:"31",sendAvailable:false,opinion:{observations:[],suggestions:[],unknowns:["早前的检查"]}});
  return original(input,init);
 });
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.click(await screen.findByRole("button",{name:"查看原检查 · "+id}));
 await screen.findByText(status===403?"当前身份无权执行此操作。":"早前的检查");
 expect(localStorage.getItem(slot)).toBe(active);
 expect(await screen.findByRole("button",{name:"核对所选图片"})).toBeDisabled();
 expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it("keeps send disabled when the preview bytes differ from the selected image",async()=>{
 const original=fetch.getMockImplementation()! as (input:unknown,init:RequestInit)=>Promise<Response>;
 fetch.mockImplementation((input,init)=>String(input).endsWith("/preview")
  ?Promise.resolve(new Response("different",{headers:{"Content-Type":"image/png"}}))
  :original(input,init));
 render(<ProductImageAnalysisPanel kind="acquisition" contextId={id}/>);
 fireEvent.change(await screen.findByLabelText("待检查图片"),{target:{value:"source:img"}});
 fireEvent.click(screen.getByRole("button",{name:"核对所选图片"}));
 expect(await screen.findByText("无法核对这张图片，请重新核对后再发送。")).toBeVisible();
 expect(screen.getByRole("button",{name:"发送所选图片并检查"})).toBeDisabled();
 expect(fetch.mock.calls.filter(([,i])=>i?.method==="POST")).toHaveLength(1);
});
