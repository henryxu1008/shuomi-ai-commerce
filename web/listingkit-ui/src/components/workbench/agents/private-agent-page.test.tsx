import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { SupplyAPIError } from "@/lib/api/supply-error";
import { AgentPage } from "./agent-page";
import { PrivateAgentPage } from "./private-agent-page";
const permissions=["workbench.agent.read","workbench.agent.use","workbench.collection.read","workbench.supply.read","workbench.store.read"];
const state=vi.hoisted(()=>({member:"first",permissions:[] as string[]}));
vi.mock("@/components/providers/workbench-context-provider",()=>({useWorkbenchContext:()=>({user:{id:"actor"},effectiveOrganization:{id:"org",name:"测试企业"},effectiveMemberId:state.member,roles:[],permissions:state.permissions,registerOrganizationSwitchGuard:()=>()=>{}})}));
const id="b510c346-54e7-4cbd-91b2-05f7c0149b42",recordId="11111111-1111-4111-8111-111111111111";
const at="2026-10-09T00:00:00Z",hash="a".repeat(64);
const delivery={id,requestId:id,organizationId:"org",definition:"product.quality.check",version:"2.0.0",name:"平台草稿资料质检",createdBy:"staff",createdAt:at};
const draft={recordId,revision:3,sourceId:id,preparationId:id,storeId:id,platform:"shein",site:"shein-us",productKey:"own:fixture",productVersion:"1",title:"盒子",recordHash:hash,productHash:hash,rulesHash:hash,inventoryHash:hash,savedAt:at,readyForUpload:false,issues:[{code:"missing",field:"category_id",message:"选择当前店铺可发布的末级类目"}]};
const run={id,deliveryId:id,organizationId:"org",actorId:"actor",key:id,definition:"product.quality.check",version:"2.0.0",draft,createdAt:at};
const summary={id,deliveryId:id,organizationId:"org",actorId:"actor",version:"2.0.0",title:"盒子",findingCount:1,createdAt:at,draft:Object.fromEntries(Object.entries(draft).filter(([key])=>!["issues","readyForUpload"].includes(key)))};
vi.mock("@/lib/api/supply-chain",()=>({listSupplyPreparations:vi.fn(async()=>({items:[{id,name:"测试批次"}]})),listSupplyStages:vi.fn(async()=>({items:[{sourceId:id,stage:"missing",summary:{source:{id,preparationId:id,source:{productKey:"own:fixture"}},title:"盒子"}}]})),readSupplyRecord:vi.fn(async()=>({id:recordId,revision:3,result:{product:{multi_language_name_list:[{name:"盒子"}]}}})),readSupplyTarget:vi.fn(async()=>({id:recordId,revision:3,createdAt:at,source:{id,preparationId:id,source:{productKey:"own:fixture"}},result:{ready_for_upload:false,product:{multi_language_name_list:[{name:"盒子"}]}}}))}));
vi.mock("@/lib/api/workbench-stores",()=>({listWorkbenchStores:vi.fn(async()=>({items:[{id,name:"测试店铺"}],pagination:{total:1}}))}));
beforeEach(()=>{sessionStorage.clear();vi.restoreAllMocks();state.member="first";state.permissions=[...permissions]});
afterEach(()=>{cleanup();vi.restoreAllMocks()});
function reads(url:unknown){return Response.json(String(url).includes("execution-modes/private_delivery/")?{subject:{kind:"private_delivery",id},definition:{id:"product.quality.check",version:"2.0.0"},mode:"default",revision:"0",policyVersion:"agent-execution-policy-v1",canConfigure:false,updatedAt:at,updatedBy:""}:String(url).endsWith("/reports")?{items:[],nextCursor:""}:String(url).includes("/reports/")?run:delivery)}

it("labels offline trial reports after a server read and hides unavailable editing links",async()=>{
  vi.stubGlobal("fetch",vi.fn(async(url:unknown)=>Response.json(String(url).endsWith("/reports")?{items:[{...summary,draft:{...summary.draft,offlineTrial:true}}],nextCursor:""}:String(url).includes("/reports/")?{...run,draft:{...draft,offlineTrial:true}}:delivery)));
  render(<PrivateAgentPage id={id} offlineTrial />);
  expect(await screen.findByText(/这是隔离离线试用/)).toBeInTheDocument();
  await screen.findByRole("button",{name:"查看报告"});
  fireEvent.click(screen.getByRole("button",{name:"查看报告"}));
  expect(await screen.findByText("规则来源：离线测试规则，未获取 SHEIN 官方规则。",{exact:true})).toBeInTheDocument();
  expect(screen.queryByRole("link",{name:/补全/})).not.toBeInTheDocument();
});
it("reads one selected draft after displaying source summaries",async()=>{
 vi.spyOn(globalThis,"fetch").mockImplementation(async url=>reads(url));
 const {readSupplyTarget}=await import("@/lib/api/supply-chain");
 vi.mocked(readSupplyTarget).mockClear();
 render(<PrivateAgentPage id={id}/>);
 await screen.findByRole("option",{name:"测试批次"});
 await screen.findByRole("option",{name:"测试店铺"});
 fireEvent.change(screen.getByRole("combobox",{name:"供应链批次"}),{target:{value:id}});
 fireEvent.change(screen.getByRole("combobox",{name:"目标店铺"}),{target:{value:id}});
 await screen.findByRole("option",{name:/盒子/});
 expect(readSupplyTarget).not.toHaveBeenCalled();
 expect(screen.getByRole("button",{name:"检查并保存报告"})).toBeDisabled();
 fireEvent.change(screen.getByRole("combobox",{name:"平台草稿"}),{target:{value:id}});
 await screen.findByText(/将检查草稿 v3/);
 expect(readSupplyTarget).toHaveBeenCalledOnce();
 expect(screen.getByRole("button",{name:"检查并保存报告"})).toBeEnabled();
});

it("discards the selected private draft when the effective member changes",async()=>{
 vi.spyOn(globalThis,"fetch").mockImplementation(async url=>reads(url));
 const view=render(<PrivateAgentPage id={id}/>);
 await choose();
 state.member="second";
 view.rerender(<PrivateAgentPage id={id}/>);
 await screen.findByRole("option",{name:"测试批次"});
 expect(screen.queryByRole("option",{name:/盒子/})).toBeNull();
 expect(screen.queryByText(/将检查草稿 v3/)).toBeNull();
 expect(screen.getByRole("button",{name:"检查并保存报告"})).toBeDisabled();
});

it.each([["PERMISSION_DENIED",403],["ORGANIZATION_CONTEXT_CHANGED",409],["IDENTITY_CONTEXT_CHANGED",409]] as const)("clears the draft list when a detail read is no longer authorized (%s)",async(code,status)=>{
 vi.spyOn(globalThis,"fetch").mockImplementation(async url=>reads(url));
 const {readSupplyTarget}=await import("@/lib/api/supply-chain");
 vi.mocked(readSupplyTarget).mockRejectedValueOnce(new SupplyAPIError(code,status));
 render(<PrivateAgentPage id={id}/>);
 await screen.findByRole("option",{name:"测试批次"});
 await screen.findByRole("option",{name:"测试店铺"});
 fireEvent.change(screen.getByRole("combobox",{name:"供应链批次"}),{target:{value:id}});
 fireEvent.change(screen.getByRole("combobox",{name:"目标店铺"}),{target:{value:id}});
 await screen.findByRole("option",{name:/盒子/});
 fireEvent.change(screen.getByRole("combobox",{name:"平台草稿"}),{target:{value:id}});
 await screen.findByText(/无法读取所选草稿/);
 expect(screen.queryByRole("option",{name:/盒子/})).toBeNull();
 expect(screen.getByRole("button",{name:"检查并保存报告"})).toBeDisabled();
});

async function choose(){await screen.findByRole("option",{name:"测试批次"});await screen.findByRole("option",{name:"测试店铺"});fireEvent.change(screen.getByRole("combobox",{name:"供应链批次"}),{target:{value:id}});fireEvent.change(screen.getByRole("combobox",{name:"目标店铺"}),{target:{value:id}});await screen.findByRole("option",{name:"盒子"});fireEvent.change(screen.getByRole("combobox",{name:"平台草稿"}),{target:{value:id}});await screen.findByText(/将检查草稿 v3/)}
it("keeps private draft delivery visible when title configuration is unavailable",async()=>{
  vi.spyOn(globalThis,"fetch").mockImplementation(async url=>String(url).includes("agent-customization/agents")?Response.json({items:[delivery],nextCursor:""}):Response.json({code:"DEPENDENCY_UNAVAILABLE"},{status:503}));
  render(<AgentPage mode="mine"/>);expect(await screen.findByRole("link",{name:"进入使用"})).toHaveAttribute("href","/workbench/agents/mine/private/"+id);expect(await screen.findByText("智能体配置不可用")).toBeInTheDocument();
});
it("selects a saved draft and restores only its frozen original reference and key after UNKNOWN",async()=>{
  const fetch=vi.spyOn(globalThis,"fetch").mockImplementation(async(url,init)=>{if(init?.method==="POST")throw new Error("response lost");return reads(url)});
  const first=render(<PrivateAgentPage id={id}/>);await choose();expect(screen.queryByRole("textbox",{name:"商品名称"})).not.toBeInTheDocument();fireEvent.click(screen.getByRole("button",{name:"检查并保存报告"}));await screen.findByText("原检查结果尚未确认，请核对草稿后再继续。");
  const original=fetch.mock.calls.find(v=>v[1]?.method==="POST")!;expect(JSON.parse(String(original[1]?.body))).toEqual({recordId,expectedRevision:3,expectedModeRevision:"0"});first.unmount();
  fetch.mockImplementation(async(url,init)=>init?.method==="POST"?Response.json({...run,key:new Headers(init.headers).get("Idempotency-Key")}):reads(url));
  render(<PrivateAgentPage id={id}/>);fireEvent.click(await screen.findByRole("button",{name:"继续检查并保存报告"}));await screen.findByRole("heading",{name:"草稿质检报告 · 盒子"});
  const calls=fetch.mock.calls.filter(v=>v[1]?.method==="POST");expect(calls).toHaveLength(2);expect(calls[1][1]?.body).toBe(original[1]?.body);expect(new Headers(calls[1][1]?.headers).get("Idempotency-Key")).toBe(new Headers(original[1]?.headers).get("Idempotency-Key"));
  await waitFor(()=>expect(screen.queryByRole("button",{name:"继续检查并保存报告"})).not.toBeInTheDocument());expect(screen.getByText("选择当前店铺可发布的末级类目")).toBeInTheDocument();
});
it("requires a new explicit selection after known revision rejection without auto retry",async()=>{
  const fetch=vi.spyOn(globalThis,"fetch").mockImplementation(async(url,init)=>init?.method==="POST"?Response.json({code:"CUSTOMIZATION_REVISION_MISMATCH"},{status:412}):reads(url));
  render(<PrivateAgentPage id={id}/>);await choose();fireEvent.click(screen.getByRole("button",{name:"检查并保存报告"}));await screen.findByText("草稿版本或可用状态已变化，请重新选择当前草稿。");expect(fetch.mock.calls.filter(v=>v[1]?.method==="POST")).toHaveLength(1);expect(screen.getByRole("button",{name:"检查并保存报告"})).toBeDisabled();
});
it("refreshes the private mode on explicit draft refresh and uses it only for a new check",async()=>{
 let revision="0";
 const fetch=vi.spyOn(globalThis,"fetch").mockImplementation(async(url,init)=>init?.method==="POST"?Response.json({code:"CUSTOMIZATION_REVISION_MISMATCH"},{status:412}):String(url).includes("execution-modes/private_delivery/")?Response.json({...await reads(url).json(),mode:revision==="0"?"default":"read_only",revision}):reads(url));
 render(<PrivateAgentPage id={id}/>);await choose();revision="1";
 fireEvent.click(screen.getByRole("button",{name:"刷新草稿"}));await screen.findByText(/只读 · 模式版本 1/);
 fireEvent.change(screen.getByRole("combobox",{name:"平台草稿"}),{target:{value:id}});await screen.findByText(/将检查草稿 v3/);
 fireEvent.click(screen.getByRole("button",{name:"检查并保存报告"}));await screen.findByText("草稿版本或可用状态已变化，请重新选择当前草稿。");
 const attempts=fetch.mock.calls.filter(v=>v[1]?.method==="POST");expect(attempts).toHaveLength(1);expect(JSON.parse(String(attempts[0][1]?.body)).expectedModeRevision).toBe("1");
});
it.each([400,404,412])("keeps the frozen UNKNOWN command after verification returns %i and restores it unchanged",async status=>{
  const fetch=vi.spyOn(globalThis,"fetch").mockImplementation(async(url,init)=>{if(init?.method==="POST")throw new Error("response lost");return reads(url)});
  const first=render(<PrivateAgentPage id={id}/>);await choose();fireEvent.click(screen.getByRole("button",{name:"检查并保存报告"}));await screen.findByText("原检查结果尚未确认，请核对草稿后再继续。");
  const original=fetch.mock.calls.find(v=>v[1]?.method==="POST")!;first.unmount();
  fetch.mockImplementation(async(url,init)=>init?.method==="POST"?Response.json({code:"CUSTOMIZATION_NOT_FOUND"},{status}):reads(url));
  const second=render(<PrivateAgentPage id={id}/>);
  const verify=await screen.findByRole("button",{name:"继续检查并保存报告"});
  const {readSupplyRecord}=await import("@/lib/api/supply-chain");
  const read=vi.mocked(readSupplyRecord).getMockImplementation()!;
  let release!:()=>void;
  const gate=new Promise<void>(resolve=>{release=resolve});
  vi.mocked(readSupplyRecord).mockImplementationOnce(async(...args)=>{await gate;return read(...args)});
  fireEvent.click(verify);
  await waitFor(()=>expect(fetch.mock.calls.filter(v=>v[1]?.method==="POST")).toHaveLength(2));
  await screen.findByText("暂时无法核实原检查，请保留原草稿引用与请求编号，恢复来源访问后核实。");
  expect(screen.getByText("正在核对原草稿…")).toBeVisible();
  expect(screen.queryByRole("button",{name:"继续检查并保存报告"})).toBeNull();
  expect(screen.getByRole("button",{name:"检查并保存报告"})).toBeDisabled();
  release();
  expect(await screen.findByRole("button",{name:"继续检查并保存报告"})).toBeEnabled();
  expect(screen.getByRole("button",{name:"检查并保存报告"})).toBeDisabled();
  expect(fetch.mock.calls.filter(v=>v[1]?.method==="POST")).toHaveLength(2);
  second.unmount();
  fetch.mockImplementation(async(url,init)=>init?.method==="POST"?Response.json({...run,key:new Headers(init.headers).get("Idempotency-Key")}):reads(url));
  render(<PrivateAgentPage id={id}/>);fireEvent.click(await screen.findByRole("button",{name:"继续检查并保存报告"}));await screen.findByRole("heading",{name:"草稿质检报告 · 盒子"});
  const calls=fetch.mock.calls.filter(v=>v[1]?.method==="POST");expect(calls).toHaveLength(3);for(const call of calls){expect(call[1]?.body).toBe(original[1]?.body);expect(new Headers(call[1]?.headers).get("Idempotency-Key")).toBe(new Headers(original[1]?.headers).get("Idempotency-Key"))}
});
it("reads actor-private summaries and fetches complete details only on selection",async()=>{
  const fetch=vi.spyOn(globalThis,"fetch").mockImplementation(async url=>String(url).endsWith("/reports")?Response.json({items:[summary],nextCursor:""}):reads(url));
  const page=render(<PrivateAgentPage id={id}/>);fireEvent.click(await screen.findByRole("button",{name:"查看报告"}));await screen.findByRole("heading",{name:"草稿质检报告 · 盒子"});expect(fetch.mock.calls.some(([url])=>String(url).endsWith(`/reports/${id}`))).toBe(true);
  state.permissions=permissions.filter(p=>p!=="workbench.collection.read");page.rerender(<PrivateAgentPage id={id}/>);expect(screen.queryByRole("heading",{name:"草稿质检报告 · 盒子"})).not.toBeInTheDocument();
});
it("keeps old 1.0.0 facts read-only without offering a manual executor",async()=>{
  const old={...delivery,version:"1.0.0"};vi.spyOn(globalThis,"fetch").mockImplementation(async url=>String(url).endsWith("/reports")?Response.json({items:[],nextCursor:""}):Response.json(old));render(<PrivateAgentPage id={id}/>);await screen.findByText("此版本为原手工输入试用的只读历史，不能执行新的检查。");expect(screen.queryByRole("button",{name:"检查并保存报告"})).not.toBeInTheDocument();
});

it("verifies the exact original draft when reopening a blank form",async()=>{
 const fetch=vi.spyOn(globalThis,"fetch").mockImplementation(async(url,init)=>{if(init?.method==="POST")throw new Error("response lost");return reads(url)});
 const view=render(<PrivateAgentPage id={id}/>);await choose();fireEvent.click(screen.getByRole("button",{name:"检查并保存报告"}));await screen.findByText("原检查结果尚未确认，请核对草稿后再继续。");view.unmount();
 render(<PrivateAgentPage id={id}/>);const b=await screen.findByRole("button",{name:"继续检查并保存报告"});
 await waitFor(()=>expect(b.parentElement).toHaveTextContent("盒子"));
 for (const text of [recordId,"v3","模式版本 0","保存报告"])expect(b.parentElement).toHaveTextContent(text);
 expect(screen.getByRole("combobox",{name:"平台草稿"})).toHaveValue("");
 fireEvent.click(b);await waitFor(()=>expect(fetch.mock.calls.filter(v=>v[1]?.method==="POST")).toHaveLength(2));
 const writes=fetch.mock.calls.filter(v=>v[1]?.method==="POST");expect(writes[1][1]?.body).toBe(writes[0][1]?.body);
 expect(JSON.parse(String(writes[1][1]?.body))).toMatchObject({recordId,expectedRevision:3});expect(new Headers(writes[1][1]?.headers).get("Idempotency-Key")).toBe(new Headers(writes[0][1]?.headers).get("Idempotency-Key"));
});

it.each(["denied","newer"])("keeps the unresolved inspection locked when its original draft is %s",async reason=>{
 const fetch=vi.spyOn(globalThis,"fetch").mockImplementation(async(url,init)=>{if(init?.method==="POST")throw new Error("response lost");return reads(url)});
 const view=render(<PrivateAgentPage id={id}/>);await choose();
 fireEvent.click(screen.getByRole("button",{name:"检查并保存报告"}));
 await screen.findByText("原检查结果尚未确认，请核对草稿后再继续。");view.unmount();
 const {readSupplyRecord}=await import("@/lib/api/supply-chain");
 vi.mocked(readSupplyRecord).mockImplementationOnce(async()=>{if(reason==="denied")throw Error();return {id:recordId,revision:4,result:{product:{multi_language_name_list:[{name:"新版本名称"}]}}} as unknown as Awaited<ReturnType<typeof readSupplyRecord>>});
 render(<PrivateAgentPage id={id}/>);
 await screen.findByRole("button",{name:"重新读取原草稿"});
 expect(screen.queryByText(/新版本名称/)).toBeNull();
 expect(screen.queryByRole("button",{name:"继续检查并保存报告"})).toBeNull();
 expect(fetch.mock.calls.filter(c=>c[1]?.method==="POST")).toHaveLength(1);
 fireEvent.click(screen.getByRole("button",{name:"重新读取原草稿"}));
 await screen.findByRole("button",{name:"继续检查并保存报告"});
 expect(fetch.mock.calls.filter(c=>c[1]?.method==="POST")).toHaveLength(1);
});
