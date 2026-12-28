import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ImageAgentPage } from "./image-agent-page";
import {installCreationLocks} from "../resources/creation-lock.fixture";
import { imageTemplateSchema } from "@/lib/contracts/image-set-configuration";

const configurationContext=vi.hoisted(()=>{
  const guards=new Set<()=>boolean>();
  return {guards,registerOrganizationSwitchGuard:vi.fn((guard:()=>boolean)=>{guards.add(guard);return()=>guards.delete(guard);})};
});
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>configurationContext}));

const id="product.image.agent";
const detail={agent:{agentId:id,activation:"ENABLED",revision:"1",activationEpoch:"1",defaultTemplate:null,updatedAt:"2026-10-09T00:00:00Z"},name:"商品图片智能体",description:"整套图片",definitionVersion:"v1.0.0",parameterSchema:"image-config-v1",canConfigure:true,canUse:false,canReadRuns:false,capabilities:[]};
beforeEach(()=>{installCreationLocks();localStorage.clear();configurationContext.guards.clear();});
afterEach(()=>{Reflect.deleteProperty(navigator,"locks");cleanup();vi.unstubAllGlobals();vi.restoreAllMocks();localStorage.clear();});

it("uses the saved-product entry from image configuration without starting acquisition or generation",async()=>{
 const fetch=vi.fn(async(_url:unknown,_init?:RequestInit)=>{void _url;void _init;return Response.json({...detail,canUse:true})});
 vi.stubGlobal("fetch",fetch);
 render(<ImageAgentPage scope={{organizationId:"org-a",userId:"actor"}} organization="企业A"/>);
 expect(await screen.findByRole("link",{name:"选择已有商品处理图片 →"})).toHaveAttribute("href","/workbench/data/mine?view=own");
 expect(fetch.mock.calls.every(([,init])=>!init||!["POST","PUT","DELETE"].includes(init.method??"GET"))).toBe(true);
});

it.each([["通用商品主图","carousel","product_identity"],["通用使用场景","carousel","usage_scene"],["通用卖点详情","detail","key_benefits"]])("saves %s only after explicit confirmation without changing the enterprise default",async(name,group,purpose)=>{
  const retainedDefault={templateId:"45a227bb-b572-4138-8e2a-5f1a0be98617",revision:"7"};
  const read={...detail,agent:{...detail.agent,defaultTemplate:retainedDefault}};
  const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{
    if(init?.method==="POST")return Response.json({commandId:"8fc227bb-b572-4138-8e2a-5f1a0be98617",operation:"create-template",agentId:id,templateId:retainedDefault.templateId,revision:"1",version:"1",noop:false,committedAt:"2026-10-19T00:00:00Z"});
    return Response.json(String(url).includes("/templates")?{items:[],nextCursor:""}:read);
  });vi.stubGlobal("fetch",fetch);
  render(<ImageAgentPage scope={{userId:"actor",organizationId:"org-a"}} organization="企业A"/>);
  fireEvent.click(await screen.findByRole("button",{name:`从${name}方案新建`}));
  expect(screen.getByLabelText("模板名称")).toHaveValue(name);
  expect(fetch.mock.calls.some(([,init])=>init?.method==="POST"||init?.method==="PUT")).toBe(false);
  fireEvent.click(screen.getByRole("button",{name:"保存图片模板"}));
  await waitFor(()=>expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(true));
  const writes=fetch.mock.calls.filter(([,init])=>init?.method==="POST"||init?.method==="PUT");expect(writes).toHaveLength(1);
  const body=JSON.parse(String(writes[0][1]!.body));
  expect(body).toMatchObject({name,targetPlatform:"product",image:{schema:"image-config-v1",mode:"standard",language:"zh",shareOriginals:true}});
  expect(body.image.carousel.length+body.image.detail.length).toBe(1);
  expect(body.image[group][0].purpose).toBe(purpose);
  expect(JSON.stringify(body)).not.toMatch(/IKEA|马克杯|24 cl|202\.829/);
  expect(writes[0][0]).not.toContain("default-template");
  expect(read.agent.defaultTemplate).toEqual(retainedDefault);
});

it("shows generic plans to members without granting configuration writes",async()=>{
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json(String(url).includes("/templates")?{items:[],nextCursor:""}:{...detail,canConfigure:false})));
  render(<ImageAgentPage scope={{userId:"member",organizationId:"org-a"}} organization="企业A"/>);
  await screen.findByRole("heading",{name:"通用图片模板"});
  expect(screen.getByRole("heading",{name:"通用使用场景"})).toBeVisible();
  expect(screen.queryByText(/核对整套计划和点数|确认张数、点数/)).toBeNull();
  expect(screen.queryByRole("button",{name:/从通用.*方案新建/})).toBeNull();
});

it("keeps image readiness and unsupported platform capabilities honest in the shared panel",async()=>{
  const entry={...detail,canConfigure:false,capabilities:[
    {id:"image.generate",support:"REQUIRED",readiness:"NEEDS_CONFIGURATION",reason:"本企业图片路由尚未配置",observedAt:"2026-10-17T00:00:00Z"},
    {id:"product.source-evidence",support:"REQUIRED",readiness:"AVAILABLE",reason:"只读原有商品素材",observedAt:"2026-10-17T00:00:00Z"},
    {id:"platform.write",support:"NOT_SUPPORTED",readiness:"AVAILABLE",reason:"图片配置不授予平台写入",observedAt:"2026-10-17T00:00:00Z"},
  ]};
  const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{void init;return Response.json(String(url).endsWith(`/agents/${id}`)?entry:{items:[],nextCursor:""});});
  vi.stubGlobal("fetch",fetch);
  render(<ImageAgentPage scope={{userId:"actor",organizationId:"org-a"}} organization="企业A"/>);
  expect(await screen.findByText("本企业图片路由尚未配置")).toBeInTheDocument();
  expect(screen.getByRole("heading",{name:"商品素材读取 · 必需"})).toBeInTheDocument();
  expect(screen.getByRole("heading",{name:"平台写入 · 不支持"})).toBeInTheDocument();
  expect(screen.getByText("不支持")).toBeInTheDocument();
  expect(screen.queryByRole("link",{name:"进入采集商品选择素材 →"})).toBeNull();
  expect(fetch.mock.calls.every(([,init])=>!init?.method||init.method==="GET")).toBe(true);
});

function templateLookup(request: RequestInit, operation = "create-template") {
  return Response.json({
    requestKey: new Headers(request.headers).get("Idempotency-Key"),
    receipt: { commandId: crypto.randomUUID(), operation, agentId: id, templateId: template.templateId,
      ...(operation === "update-template" ? { beforeRevision: "1" } : {}),
      revision: "2", version: "2", noop: false, committedAt: detail.agent.updatedAt },
  });
}

it("restores an aborted template request only in its original scope and preserves it through a temporary denial",async()=>{
  let attempts=0;
  const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{
    if(init?.method==="POST"){
      attempts++;
      if(attempts===1)return new Promise<Response>((_,reject)=>init.signal?.addEventListener("abort",()=>reject(new Error("lost response")),{once:true}));
      if(attempts===2)return Response.json({code:"FORBIDDEN"},{status:403});
      return templateLookup(init);
    }
    return Response.json(String(url).includes("/templates")?{items:[],nextCursor:""}:detail);
  });
  vi.stubGlobal("fetch",fetch);
  const first=render(<ImageAgentPage scope={{userId:"actor",organizationId:"org-a"}} organization="企业A"/>);
  fireEvent.click(await screen.findByRole("button",{name:"新建图片模板"}));
  fireEvent.change(screen.getByLabelText("模板名称"),{target:{value:"必须保留的完整模板"}});
  fireEvent.click(screen.getByRole("button",{name:"保存图片模板"}));
  await waitFor(()=>expect(attempts).toBe(1));
  first.unmount();
  const other=render(<ImageAgentPage scope={{userId:"actor",organizationId:"org-b"}} organization="企业B"/>);
  await screen.findByRole("button",{name:"新建图片模板"});
  expect(screen.queryByRole("button",{name:"核实原操作"})).not.toBeInTheDocument();
  other.unmount();
  render(<ImageAgentPage scope={{userId:"actor",organizationId:"org-a"}} organization="企业A"/>);
  const verify=await screen.findByRole("button",{name:"核实原操作"});
  expect(attempts).toBe(1);
  expect([...configurationContext.guards].every(guard=>guard())).toBe(false);
  expect(screen.getByRole("button",{name:"新建图片模板"})).toBeDisabled();
  fireEvent.click(verify);
  await screen.findByText("当前身份没有操作权限。");
  const retry=screen.getByRole("button",{name:"核实原操作"});
  await waitFor(()=>expect(retry).toBeEnabled());
  fireEvent.click(retry);
  await screen.findByText("操作已保存，正在读取当前企业配置。");
  const saves=fetch.mock.calls.filter(([,init])=>init?.method==="POST");
  expect(saves).toHaveLength(3);
  expect(saves.map(([path])=>String(path).endsWith("/receipt"))).toEqual([false,true,true]);
  for(const [,init] of saves){
    expect(new Headers(init?.headers).get("Idempotency-Key")).toBe(new Headers(saves[0][1]?.headers).get("Idempotency-Key"));
    expect(new Headers(init?.headers).get("X-Expected-Organization-ID")).toBe("org-a");
    expect(init?.body).toBe(saves[0][1]?.body);
  }
  expect(localStorage.length).toBe(0);
  await waitFor(()=>expect([...configurationContext.guards].every(guard=>guard())).toBe(true));
});

it.each([
  ["新建图片模板","新建图片模板"],["新建图片模板","编辑"],["编辑","新建图片模板"],
  ["归档","新建图片模板"],["设为默认 v1","新建图片模板"],
])("protects the shared image slot when %s races %s", async(firstAction,secondAction)=>{
  const writes:string[]=[];
  vi.stubGlobal("fetch",vi.fn(async(url:unknown,init?:RequestInit)=>{
    if(init?.method==="POST"||init?.method==="PUT"){
      writes.push(new Headers(init.headers).get("Idempotency-Key")!);
      throw Error("lost response");
    }
    return Response.json(String(url).includes("/templates")?{items:[template],nextCursor:""}:detail);
  }));
  async function draft(action:string){
    const page=within(render(imagePage()).container);
    const button=await page.findByRole("button",{name:action});
    if(action!=="新建图片模板" && action!=="编辑")return button;
    fireEvent.click(button);
    fireEvent.change(page.getByLabelText("模板名称"),{target:{value:"原图展示"}});
    return page.getByRole("button",{name:"保存图片模板"});
  }
  const first=await draft(firstAction),second=await draft(secondAction);
  const read=Storage.prototype.getItem;
  let competing=true;
  vi.spyOn(Storage.prototype,"getItem").mockImplementation(function(this:Storage,key){
    const previous=read.call(this,key);
    if(this===localStorage && key.includes("agent-configuration") && competing){
      // Tab B also clicks after A's read but before A can persist its intent.
      competing=false;
      second.click();
    }
    return previous;
  });
  fireEvent.click(first);
  await waitFor(()=>expect(screen.getAllByText(/操作结果尚未确认/).length).toBeGreaterThan(0));
  expect(competing).toBe(false);
  expect(writes).toHaveLength(1);
  expect(JSON.stringify(localStorage)).toContain(writes[0]);
});

it("does not dispatch configuration when the original command cannot be stored",async()=>{
  const fetch=vi.fn<(url:unknown,init?:RequestInit)=>Promise<Response>>(async(url)=>Response.json(String(url).includes("/templates")?{items:[],nextCursor:""}:detail));
  vi.stubGlobal("fetch",fetch);
  render(<ImageAgentPage scope={{userId:"actor",organizationId:"org-a"}} organization="企业A"/>);
  fireEvent.click(await screen.findByRole("button",{name:"新建图片模板"}));
  fireEvent.change(screen.getByLabelText("模板名称"),{target:{value:"存储失败时不能发送"}});
  vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new DOMException("Full","QuotaExceededError");});
  fireEvent.click(screen.getByRole("button",{name:"保存图片模板"}));
  await screen.findByRole("heading",{name:"当前能力或依赖不可用，请稍后重试。"});
  expect(fetch.mock.calls.some(([,init])=>init?.method==="POST")).toBe(false);
});

it("pages legal near-limit image templates within the configuration response cap",async()=>{
  const image={schema:"image-config-v1",mode:"custom",shareOriginals:true,background:"",language:"en",carousel:Array.from({length:32},(_,i)=>({id:`task-${i}`,purpose:"custom",brief:"x".repeat(1990)})),detail:[]};
  image.background="x".repeat(65520-new TextEncoder().encode(JSON.stringify(image)).length);
  const rows=["Large first","Large second"].map((name,i)=>imageTemplateSchema.parse({templateId:`45a227bb-b572-4138-8e2a-5f1a0be9861${i}`,agentId:id,lifecycle:"ACTIVE",revision:"1",version:"1",schemaVersion:"image-config-v1",name:`${name} ${"😀".repeat(100)}`,targetPlatform:"product",createdAt:"2026-10-09T00:00:00Z",image}));
  expect(new TextEncoder().encode(JSON.stringify({items:rows,nextCursor:""})).length).toBeGreaterThan(128*1024);
  const fetch=vi.fn(async(input:unknown)=>{
    const url=new URL(String(input),"https://app.test");
    if(!url.pathname.endsWith("/templates"))return Response.json(detail);
    const page=url.searchParams.get("pageSize")==="1"?{items:[rows[url.searchParams.has("cursor")?1:0]],nextCursor:url.searchParams.has("cursor")?"":"next-page"}:{items:rows,nextCursor:""};
    return new TextEncoder().encode(JSON.stringify(page)).length>128*1024?Response.json({code:"DEPENDENCY_UNAVAILABLE"},{status:503}):Response.json(page);
  });
  vi.stubGlobal("fetch",fetch);
  render(<ImageAgentPage scope={{userId:"actor",organizationId:"org-a"}} organization="企业A"/>);
  await screen.findByRole("heading",{name:/Large first/});
  fireEvent.click(screen.getByRole("button",{name:"下一页"}));
  await screen.findByRole("heading",{name:/Large second/});
  fireEvent.click(screen.getByRole("button",{name:"编辑"}));
  expect(screen.getByLabelText("模板名称")).toHaveValue(rows[1]!.name);
  expect(fetch.mock.calls.filter(([url])=>String(url).includes("/templates?")).map(([url])=>new URL(String(url),"https://app.test").searchParams.get("pageSize"))).toEqual(["1","1"]);
});

const template = imageTemplateSchema.parse({
  templateId:"45a227bb-b572-4138-8e2a-5f1a0be98617", agentId:id, lifecycle:"ACTIVE",
  revision:"1", version:"1", schemaVersion:"image-config-v1", name:"测试模板", targetPlatform:"product", createdAt:detail.agent.updatedAt,
  image:{schema:"image-config-v1",mode:"standard",shareOriginals:true,background:"白色",language:"en",
    carousel:[{id:"main-identity",purpose:"product_identity"}],detail:[{id:"detail-closeup",purpose:"detail_closeup"}]},
});
const imagePage = () => <ImageAgentPage scope={{userId:"actor",organizationId:"org-a"}} organization="企业A"/>;
const canSwitch = () => [...configurationContext.guards].every(guard=>guard());

it.each(["新建图片模板","编辑"])("checks the original image parameters after remount and requires explicit retry for %s",async action=>{
  const requests: {path:string; body: BodyInit | null | undefined; key:string | null; revision:string | null}[]=[];
  const editing=action==="编辑";
  vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
    if(init?.method==="PUT"||init?.method==="POST"){
      const headers=new Headers(init.headers);
      const key=headers.get("Idempotency-Key");
      requests.push({path:url,body:init.body,key,revision:headers.get("If-Match")});
      if(requests.length===1)throw new Error("response lost");
      if(url.endsWith("/receipt"))return Response.json({requestKey:key,receipt:null});
      return Response.json({commandId:crypto.randomUUID(),operation:editing?"update-template":"create-template",
        agentId:id,templateId:template.templateId,...(editing?{beforeRevision:"1"}:{}),revision:"2",version:"2",noop:false,committedAt:detail.agent.updatedAt});
    }
    return Response.json(url.includes("/templates?")?{items:[template],nextCursor:""}:detail);
  }));
  const first=render(imagePage());
  fireEvent.click(await screen.findByRole("button",{name:action}));
  fireEvent.change(screen.getByLabelText("模板名称"),{target:{value:"原图片配置"}});
  fireEvent.click(screen.getByRole("button",{name:"保存图片模板"}));
  await screen.findByText(/操作结果尚未确认/);
  first.unmount();
  render(imagePage());
  const verify=await screen.findByRole("button",{name:"核实原操作"});
  expect(requests).toHaveLength(1);
  expect(screen.queryByRole("button",{name:"确认重试原保存"})).toBeNull();
  fireEvent.click(verify);
  const retry=await screen.findByRole("button",{name:"确认重试原保存"});
  expect(requests).toEqual([requests[0],{...requests[0],path:requests[0].path+"/receipt"}]);
  const original=within(screen.getByRole("region",{name:"原图片模板配置"}));
  expect(original.getByText(/原图片配置/)).toBeVisible();
  expect(original.getByText(/白色.*en/)).toBeVisible();
  expect(original.getByText("商品识别主图")).toBeVisible();
  expect(original.getByText("细节特写")).toBeVisible();
  if(editing)expect(original.getByText(/基于版本 1/)).toBeVisible();
  fireEvent.click(retry);
  await screen.findByText(/操作已保存/);
  expect(requests).toHaveLength(3);
  expect(requests[2]).toEqual(requests[0]);
  expect(localStorage.length).toBe(0);
});

it.each(["编辑","归档","设为默认 v1"])("releases a confirmed revision conflict on %s only after checking the original image command",async(action)=>{
  const writes:{key:string|null;version:string|null;method:string;path:string;body:BodyInit|null|undefined}[]=[];
  const responses=[
    [503,"OUTCOME_UNKNOWN"],[403,"FORBIDDEN"],[503,"DEPENDENCY_UNAVAILABLE"],
    [412,"OUTCOME_UNKNOWN"],[412,"REVISION_MISMATCH"],
  ] as const;
  vi.stubGlobal("fetch",vi.fn(async (url:string,init?:RequestInit)=>{
    if(init?.method==="PUT" || init?.method==="POST"){
      const h=new Headers(init.headers);
      writes.push({key:h.get("Idempotency-Key"),version:h.get("If-Match"),method:init.method,path:url,body:init.body});
      if(action==="编辑" && writes.length===5)return Response.json({requestKey:h.get("Idempotency-Key"),receipt:null});
      const [status,code]=responses[writes.length===6?4:writes.length-1]??responses[0];
      return Response.json({code},{status});
    }
    const current=writes.length?{...template,revision:"2",version:"2"}:template;
    return Response.json(url.includes("/templates?")?{items:[current],nextCursor:""}:detail);
  }));
  const first=render(imagePage());
  fireEvent.click(await screen.findByRole("button",{name:action}));
  if(action==="编辑"){
    fireEvent.change(screen.getByLabelText("模板名称"),{target:{value:"本地编辑"}});
    fireEvent.click(screen.getByRole("button",{name:"保存图片模板"}));
  }
  for(const text of [/操作结果尚未确认/,/当前身份没有操作权限/,/当前能力或依赖不可用/,/操作结果尚未确认/]){
    await screen.findByText(text);
    // A denied replay must refresh current permissions before another attempt.
    const retry=await screen.findByRole("button",{name:"核实原操作"});
    await waitFor(()=>expect(retry).toBeEnabled());
    expect(writes[0].key).toBeTruthy();
    expect(JSON.stringify(localStorage)).toContain(writes[0].key);
    expect(canSwitch()).toBe(false);
    fireEvent.click(retry);
  }
  if(action==="编辑")fireEvent.click(await screen.findByRole("button",{name:"确认重试原保存"}));
  await screen.findByText(/配置已被更新/);
  if(action==="编辑") {
    const check={...writes[0],method:"POST",path:writes[0].path+"/receipt"};
    expect(writes).toEqual([writes[0],check,check,check,check,writes[0]]);
  }else expect(writes).toEqual(Array(responses.length).fill(writes[0]));
  expect(writes[0].version).toBe('"1"');
  expect(screen.queryByRole("button",{name:"核实原操作"})).not.toBeInTheDocument();
  expect(localStorage.length).toBe(0);
  await waitFor(()=>expect(canSwitch()).toBe(true));
  await screen.findByRole("heading",{name:"测试模板 · v2"});
  if(action==="编辑"){
    expect(screen.getByLabelText("模板名称")).toHaveValue("本地编辑");
    expect(screen.getByRole("button",{name:"保存图片模板"})).toBeDisabled();
    fireEvent.click(screen.getByRole("button",{name:"取消编辑"}));
  }
  expect(screen.getByRole("button",{name:"新建图片模板"})).toBeEnabled();
  first.unmount();
  render(imagePage());
  fireEvent.click(await screen.findByRole("button",{name:"编辑"}));
  expect(screen.getByLabelText("模板名称")).toHaveValue("测试模板");
  expect(screen.getByRole("button",{name:"保存图片模板"})).toBeEnabled();
  expect(screen.queryByRole("button",{name:"核实原操作"})).not.toBeInTheDocument();
  expect(canSwitch()).toBe(true);
  expect(writes).toHaveLength(responses.length+(action==="编辑"?1:0));
});

it.each(["receipt","conflict"])("keeps the original disable request reachable in the modal through denial until %s",async(result)=>{
  Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
  Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
  const requests:{url:string;key:string|null;revision:string|null;body:BodyInit|null|undefined}[]=[];
  vi.stubGlobal("fetch",vi.fn(async (url:string,init?:RequestInit)=>{
    if(init?.method==="POST"){
      const headers=new Headers(init.headers);
      requests.push({url,key:headers.get("Idempotency-Key"),revision:headers.get("If-Match"),body:init.body});
      if(requests.length===1)return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
      if(requests.length===2)return Response.json({code:"FORBIDDEN"},{status:403});
      if(result==="conflict")return Response.json({code:"REVISION_MISMATCH"},{status:412});
      return Response.json({commandId:"8fc227bb-b572-4138-8e2a-5f1a0be98617",operation:"disable",agentId:id,beforeRevision:"1",revision:"2",noop:false,committedAt:"2026-10-09T00:01:00Z"});
    }
    if(url.includes("/templates?"))return Response.json({items:[],nextCursor:""});
    return Response.json(requests.length<3?detail:{...detail,agent:{...detail.agent,activation:result==="receipt"?"DISABLED":"ENABLED",revision:"2"}});
  }));
  render(imagePage());
  fireEvent.click(await screen.findByRole("button",{name:"停用智能体"}));
  const modal=screen.getByRole("dialog",{name:"停用商品图片智能体"});
  const dialog=within(modal);
  fireEvent.click(dialog.getByRole("button",{name:"确认停用"}));
  for(const text of [/操作结果尚未确认/,/当前身份没有操作权限/]){
    await screen.findByText(text);
    fireEvent(modal,new Event("cancel",{bubbles:false,cancelable:true}));
    expect(modal).toHaveAttribute("open");
    expect(dialog.getByRole("alert")).toHaveTextContent(text);
    for(const name of ["取消","关闭","确认停用"])expect(dialog.getByRole("button",{name})).toBeDisabled();
    const retry=dialog.getByRole("button",{name:"核实原操作"});
    expect(screen.getAllByRole("button",{name:"核实原操作"})).toHaveLength(1);
    expect(retry).toBeEnabled();
    expect(canSwitch()).toBe(false);
    fireEvent.click(retry);
  }
  await screen.findByText(result==="receipt"?/已停用 · 配置版本 2/:/已启用 · 配置版本 2/);
  expect(screen.getByText(result==="receipt"?/操作已保存/:/配置已被更新/)).toBeVisible();
  expect(requests).toHaveLength(3);
  expect(requests[0]).toEqual({url:`/api/workbench/agents/${id}/disable`,key:expect.any(String),revision:'"1"',body:"{}"});
  expect(requests).toEqual(Array(3).fill(requests[0]));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.queryByRole("button",{name:"核实原操作"})).not.toBeInTheDocument();
  expect(localStorage.length).toBe(0);
  await waitFor(()=>expect(canSwitch()).toBe(true));
});

it.each(["create", "same-template", "settings"])("retains an independent image draft while recovering another tab's %s", async scenario => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", { configurable: true, value() { this.open = true } });
  Object.defineProperty(HTMLDialogElement.prototype, "close", { configurable: true, value() { this.open = false } });
  const writes: { key: string | null; body: BodyInit | null | undefined }[] = [];
  const paths:string[]=[];
  const editing = scenario === "same-template";
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "POST" || init?.method === "PUT") {
      paths.push(url);
      writes.push({ key: new Headers(init.headers).get("Idempotency-Key"), body: init.body });
      if (writes.length === 1) throw Error("reply lost");
      if (url.endsWith("/receipt")) return templateLookup(init, editing ? "update-template" : "create-template");
      return Response.json({ commandId: crypto.randomUUID(), operation: editing ? "update-template" : "create-template",
        templateId: template.templateId, agentId: id, revision: "2", version: "2", noop: false, committedAt: detail.agent.updatedAt });
    }
    return Response.json(url.includes("/templates?") ? { items: [template], nextCursor: "" } : detail);
  }));
  async function draft(name: string) {
    const page = render(imagePage());
    fireEvent.click(await screen.findByRole("button", { name: editing ? "编辑" : "新建图片模板" }));
    fireEvent.change(screen.getByLabelText("模板名称"), { target: { value: name } });
    return page;
  }
  const first = await draft("另一页的请求");
  fireEvent.click(screen.getByRole("button", { name: "保存图片模板" }));
  await screen.findByText(/操作结果尚未确认/);
  const key = localStorage.key(0)!, value = localStorage.getItem(key)!;
  first.unmount();
  localStorage.clear();
  await draft("此页未提交的输入");
  if (scenario === "settings") {
    fireEvent.click(screen.getByRole("button", { name: "配置整套图片" }));
    fireEvent.change(screen.getByLabelText("图片背景"), { target: { value: "次页保留的背景" } });
  }
  act(() => {
    localStorage.setItem(key, value);
    window.dispatchEvent(new StorageEvent("storage", { key, newValue: value, storageArea: localStorage }));
  });
  if (scenario === "settings") {
    const confirm = within(screen.getByRole("dialog")).getByRole("button", { name: "确认选择" });
    expect(confirm).toBeEnabled();
    fireEvent.click(confirm);
    expect(screen.queryByRole("dialog")).toBeNull();
  }
  const save = screen.getByRole("button", { name: "保存图片模板" });
  expect(save).toBeDisabled();
  const retry = screen.getByRole("button", { name: "核实原操作" });
  expect(retry).toHaveAccessibleDescription(/另一页的请求.*只查询回执/);
  fireEvent.click(retry);
  await screen.findByText(/操作已保存/);
  expect(writes).toEqual([writes[0], writes[0]]);
  expect(paths).toEqual([paths[0],paths[0]+"/receipt"]);
  expect(screen.getByLabelText("模板名称")).toHaveValue("此页未提交的输入");
  if (editing) {
    expect(save).toBeDisabled();
    expect(screen.getByText(/本次修改未保存/)).toBeVisible();
  } else {
    expect(save).toBeEnabled();
    if (scenario === "settings") expect(screen.getByText(/次页保留的背景/)).toBeVisible();
    fireEvent.click(save);
    await waitFor(() => expect(screen.queryByLabelText("模板名称")).toBeNull());
    expect(writes[2].key).not.toBe(writes[0].key);
    expect(JSON.parse(String(writes[2].body)).name).toBe("此页未提交的输入");
  }
});

it("keeps the original full template save frozen when its receipt is unknown",async()=>{
  let attempts=0;
  const fetch=vi.fn(async(url:unknown,init?:RequestInit)=>{
    if(init?.method==="POST"){
      if(++attempts===1)throw new Error("lost response");
      return templateLookup(init);
    }
    return Response.json(String(url).includes("/templates")?{items:[],nextCursor:""}:detail);
  });
  vi.stubGlobal("fetch",fetch);
  render(<ImageAgentPage scope={{userId:"actor",organizationId:"org-a"}} organization="企业A"/>);
  fireEvent.click(await screen.findByRole("button",{name:"新建图片模板"}));
  fireEvent.change(screen.getByLabelText("模板名称"),{target:{value:"完整商品图片"}});
  fireEvent.click(screen.getByRole("button",{name:"保存图片模板"}));
  const verify=await screen.findByRole("button",{name:"核实原操作"});
  expect(screen.getByRole("button",{name:"保存图片模板"})).toBeDisabled();
  expect(screen.getByRole("button",{name:"停用智能体"})).toBeDisabled();
  fireEvent.click(verify);
  await waitFor(()=>expect(attempts).toBe(2));
  const saves=fetch.mock.calls.filter(([,init])=>init?.method==="POST");
  expect(saves[1][0]).toBe(saves[0][0]+"/receipt");
  expect(new Headers(saves[0][1]?.headers).get("Idempotency-Key")).toBe(new Headers(saves[1][1]?.headers).get("Idempotency-Key"));
  expect(saves[0][1]?.body).toBe(saves[1][1]?.body);
  const payload=JSON.parse(String(saves[0][1]?.body));
  expect(payload.image.carousel).toHaveLength(1);
  expect(payload.image.detail).toHaveLength(1);
  expect(payload.image.shareOriginals).toBe(true);
  expect(payload.defaultKnowledgeBaseId).toBeUndefined();
});
