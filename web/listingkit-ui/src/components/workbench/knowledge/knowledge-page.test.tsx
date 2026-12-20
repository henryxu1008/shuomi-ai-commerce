import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {afterEach,expect,it,vi} from "vitest";
import {WorkbenchContextProvider,useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {OrganizationSwitcher} from "@/components/workbench/organization-switcher";
import {KnowledgePage} from "./knowledge-page";
afterEach(()=>{cleanup();vi.useRealTimers();vi.unstubAllGlobals();});
const baseId="4841d296-ef14-4c16-8d25-a7667e534feb",sourceId="d6c33a5b-95dd-4a3c-a420-652ec52b5f08",oldId="f5dd72eb-e639-436e-b057-38c713d12ce9",latestId="b6f6b343-b4d6-4db4-ac21-98585bc527f6";
const context={user:{id:"reader"},homeOrganizationId:"org-a",effectiveOrganizationId:"org-a",selectionRequired:false,organizations:[{id:"org-a",name:"企业甲",roles:["listingkit_admin"], permissions: ["listingkit.admin.read","listingkit.admin.write","product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.agent.configure","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.knowledge.manage","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.store.delete","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.organization_member.manage","workbench.commercial.read","workbench.commercial.purchase","workbench.commercial.wallet_topup"]},{id:"org-b",name:"企业乙",roles:["listingkit_admin"], permissions: ["listingkit.admin.read","listingkit.admin.write","product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.agent.configure","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.knowledge.manage","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.store.delete","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.organization_member.manage","workbench.commercial.read","workbench.commercial.purchase","workbench.commercial.wallet_topup"]}]};
const timestamp="2026-09-28T10:00:00Z";
const base={id:baseId,name:"品牌指南",state:"ACTIVE",version:1,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp};
const old={id:oldId,number:1,filename:"old.txt",contentType:"text/plain",sizeBytes:5,state:"AVAILABLE",createdAt:timestamp,updatedAt:timestamp};
it("refreshes an externally renamed and disabled base alongside its sources",async()=>{
 vi.useFakeTimers();let current=base;
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(url.endsWith("/sources"))return Response.json({items:[{id:sourceId,knowledgeBaseId:baseId,name:"产品资料",state:"ACTIVE",version:1,latestRevision:old,currentReadableRevision:old,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp}]});
 if(url.endsWith("/preview"))return Response.json({revisionId:oldId,text:"已保存正文"});return Response.json(current);
 }));const unmount=mount(baseId);await act(async()=>{await vi.advanceTimersByTimeAsync(10);});
 expect(screen.getByRole("heading",{name:"品牌指南"})).toBeVisible();
 expect(screen.getByRole("link",{name:"我的知识库"})).toHaveAttribute("href","/workbench/ai/knowledge/mine");
 expect(screen.getByRole("navigation",{name:"面包屑"})).toHaveTextContent("AI工作台 / 知识库 / 我的知识库 / 品牌指南");
 current={...base,name:"更新后的指南",version:2};await act(async()=>{await vi.advanceTimersByTimeAsync(5010);});
 expect(screen.getByRole("heading",{name:"更新后的指南"})).toBeVisible();
 fireEvent.click(screen.getByRole("button",{name:"预览"}));await act(async()=>{await vi.advanceTimersByTimeAsync(10);});expect(screen.getByText("已保存正文")).toBeVisible();
 current={...current,state:"DISABLED",version:3};await act(async()=>{await vi.advanceTimersByTimeAsync(5010);});
 expect(screen.getByText("知识库已停用")).toBeVisible();expect(screen.queryByText("已保存正文")).not.toBeInTheDocument();
 for(const name of ["编辑名称","停用知识库","上传资料","重新上传","预览"])expect(screen.queryByRole("button",{name})).not.toBeInTheDocument();unmount();
});
async function editKnowledgeName() {
 vi.useFakeTimers();
 const state = { current: base, scope: context, readStatus: 200, responses: [] as number[] };
 const writes: {key:string|null;cas:string|null;body:string}[] = [];
 const flush = async (ms=30) => act(async()=>{await vi.advanceTimersByTimeAsync(ms);});
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
  if(url==="/api/workbench/context")return Response.json(state.scope);
  if(url.endsWith("/sources"))return Response.json({items:[]});
  if(url.includes("/original-files?"))return Response.json(originalPage([]));
  if(init?.method==="PUT"){
   const headers=new Headers(init.headers);
   const write={key:headers.get("Idempotency-Key"),cas:headers.get("If-Match"),body:String(init.body)};
   writes.push(write);
   const status=state.responses.shift();
   if(status===503)return Response.json({code:"OUTCOME_UNKNOWN"},{status});
   if(status===403)return Response.json({code:"PERMISSION_DENIED"},{status});
   if(status!==200 && write.cas!=='"'+state.current.version+'"')return Response.json({code:"KNOWLEDGE_CONFLICT"},{status:409});
   return Response.json({knowledgeBase:{...state.current,name:JSON.parse(write.body).name}});
  }
  if(state.readStatus!==200)return Response.json({code:"KNOWLEDGE_UNAVAILABLE"},{status:state.readStatus});
  return Response.json(state.current);
 }));
 const unmount=mount(baseId,true); await flush();
 const click=(name:string)=>fireEvent.click(screen.getByRole("button",{name}));
 click("编辑名称");
 const input=screen.getByLabelText("知识库名称") as HTMLInputElement;
 fireEvent.change(input,{target:{value:"甲的草稿"}});
 return {state, writes, input, click, flush, unmount};
}

it.each(["poll","conflict"])("protects an open rename against a competing update discovered by %s", async scenario=>{
 const {state,writes,input,click,flush,unmount}=await editKnowledgeName();
 state.current={...base,name:"乙的新名称",version:2};
 if(scenario==="poll")await flush(5010);
 else {click("保存");await flush();expect(writes[0].cas).toBe('"1"');}
 expect(screen.getByRole("heading",{name:"乙的新名称"})).toBeVisible();
 expect(input).toHaveValue("甲的草稿");
 fireEvent.submit(input.form!);await flush();
 expect(writes).toHaveLength(scenario==="poll"?0:1);
 expect(screen.getByRole("button",{name:"保存"})).toBeDisabled();
 click("按最新版本继续编辑");
 expect(input).toHaveValue("甲的草稿");
 const before=writes.length;
 click("保存");await flush();
 expect(writes).toHaveLength(before+1);
 expect(writes[before].cas).toBe('"2"');
 expect(JSON.parse(writes[before].body)).toEqual({name:"甲的草稿"});
 if(before)expect(writes[before].key).not.toBe(writes[0].key);
 expect(screen.getByText("操作已保存。")).toBeVisible();
 unmount();
});

it.each(["disabled","read error","different base"])("blocks a new rename after %s without discarding the draft",async scenario=>{
 const {state,writes,input,flush,unmount}=await editKnowledgeName();
 if(scenario==="disabled")state.current={...base,state:"DISABLED",version:2};
 if(scenario==="read error")state.readStatus=503;
 if(scenario==="different base")state.current={...base,id:sourceId};
 await flush(5010);
 expect(input).toHaveValue("甲的草稿");
 fireEvent.submit(input.form!);await flush();
 expect(writes).toHaveLength(0);
 expect(screen.getByRole("button",{name:"保存"})).toBeDisabled();
 expect(screen.queryByRole("button",{name:"按最新版本继续编辑"})).toBeNull();
 unmount();
});

it("retains an unconfirmed rename with the exact input and version after a poll and denied check",async()=>{
 const {state,writes,input,click,flush,unmount}=await editKnowledgeName();
 state.responses=[503,403,200];
 click("保存");await flush();
 expect(writes[0].cas).toBe('"1"');
 expect(writes[0].key).toBeTruthy();
 state.current={...base,version:2,name:"甲的草稿"};
 await flush(5010);
 expect(input).toBeDisabled();
 expect(screen.queryByRole("button",{name:"按最新版本继续编辑"})).toBeNull();
 click("重试同一次操作");await flush();
 click("重试同一次操作");await flush();
 expect(writes).toEqual([writes[0],writes[0],writes[0]]);
 expect(screen.getByText("操作已保存。")).toBeVisible();
 unmount();
});

it("saves the rename at the opened version after an unchanged poll",async()=>{
 const {writes,click,flush,unmount}=await editKnowledgeName();
 await flush(5010);
 click("保存");await flush();
 expect(writes).toHaveLength(1);
 expect(writes[0].cas).toBe('"1"');
 expect(screen.getByText("操作已保存。")).toBeVisible();
 unmount();
});

it("clears a rename draft on a change of organization",async()=>{
 const {state,writes,click,flush,unmount}=await editKnowledgeName();
 state.scope={...context,effectiveOrganizationId:"org-b"};
 click("更新企业授权");await flush();
 expect(screen.queryByDisplayValue("甲的草稿")).toBeNull();
 expect(writes).toHaveLength(0);
 unmount();
});

function RefreshContext(){const context=useWorkbenchContext();return <button onClick={()=>void context.retry()}>更新企业授权</button>;}
function mount(baseId?:string,refresh=false,client=new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}})){const view=render(<QueryClientProvider client={client}><WorkbenchContextProvider><OrganizationSwitcher/>{refresh?<RefreshContext/>:null}<KnowledgePage baseId={baseId}/></WorkbenchContextProvider></QueryClientProvider>);return ()=>{view.unmount();client.clear();};}
it.each(["listingkit_operator","listingkit_viewer","admin",""])("hides creation for current organization role %s even with admin in another organization",async(role)=>{
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>url==="/api/workbench/context"?Response.json({...context,organizations:[{...context.organizations[0],roles:role?[role]:[],permissions: role === "listingkit_operator" ? ["workbench.knowledge.read"] : []},context.organizations[1]]}):Response.json({items:[base],pagination:{page:1,pageSize:20,total:1}})));
 const unmount=mount();if(role==="listingkit_operator"){await screen.findByText("品牌指南");expect(screen.getByRole("link",{name:"打开知识库"})).toBeVisible();}else{await screen.findByText("当前身份没有知识库读取权限");expect(screen.queryByText("品牌指南")).not.toBeInTheDocument();}expect(screen.queryByRole("button",{name:"创建知识库"})).not.toBeInTheDocument();unmount();
});
it.each([undefined,baseId])("clears protected reads on same-organization read revocation for %s",async(id)=>{
 let roles=["listingkit_operator"];
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
 if(url==="/api/workbench/context")return Response.json({...context,organizations:[{...context.organizations[0],roles,permissions: roles.includes("listingkit_admin") ? ["workbench.knowledge.read","workbench.knowledge.manage"] : roles.includes("listingkit_operator") ? ["workbench.knowledge.read"] : []},context.organizations[1]]});
 if(url.endsWith("/sources"))return Response.json({items:[{id:sourceId,knowledgeBaseId:baseId,name:"产品资料",state:"ACTIVE",version:1,latestRevision:old,currentReadableRevision:old,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp}]});
 if(url.endsWith("/preview"))return Response.json({revisionId:oldId,text:"受保护正文"});return Response.json(id?base:{items:[base],pagination:{page:1,pageSize:20,total:1}});
 }));const unmount=mount(id,true);await screen.findByRole("heading",{name:"品牌指南"});
 if(id){await userEvent.click(await screen.findByRole("button",{name:"预览"}));await screen.findByText("受保护正文");}
 roles=["listingkit_viewer"];await userEvent.click(screen.getByRole("button",{name:"更新企业授权"}));await screen.findByText("当前身份没有知识库读取权限");
 for(const value of ["品牌指南","产品资料","受保护正文"])expect(screen.queryAllByText(value)).toHaveLength(0);expect(screen.queryByText(/old.txt/)).not.toBeInTheDocument();
 roles=["listingkit_operator"];await userEvent.click(screen.getByRole("button",{name:"更新企业授权"}));await screen.findByRole("heading",{name:"品牌指南"});unmount();
});
it.each(["list","base","sources","preview"])("suppresses all cached knowledge after a %s authorization error",async(route)=>{
 vi.useFakeTimers();let denied=false;const client=new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}});
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 const kind=url.endsWith("/preview")?"preview":url.endsWith("/sources")?"sources":url.includes("page=")?"list":"base";
 if(denied && kind===route)return Response.json({code:"PERMISSION_DENIED"},{status:403});
 if(kind==="sources")return Response.json({items:[{id:sourceId,knowledgeBaseId:baseId,name:"产品资料",state:"ACTIVE",version:1,latestRevision:old,currentReadableRevision:old,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp}]});
 if(kind==="preview")return Response.json({revisionId:oldId,text:"受保护正文"});return Response.json(kind==="list"?{items:[base],pagination:{page:1,pageSize:20,total:1}}:base);
 }));const unmount=mount(route==="list"?undefined:baseId,false,client);await act(async()=>{await vi.advanceTimersByTimeAsync(10);});
 if(route!=="list"){fireEvent.click(screen.getByRole("button",{name:"预览"}));await act(async()=>{await vi.advanceTimersByTimeAsync(10);});expect(screen.getByText("受保护正文")).toBeVisible();}
 denied=true;await act(async()=>{await client.invalidateQueries({queryKey:["knowledge","reader","org-a"]});await vi.advanceTimersByTimeAsync(10);});
 for(const value of ["品牌指南","产品资料","受保护正文"])expect(screen.queryAllByText(value)).toHaveLength(0);expect(screen.queryByText(/old.txt/)).not.toBeInTheDocument();expect(screen.getByText("当前身份没有知识库管理或读取权限。")).toBeVisible();unmount();
});
it("cancels an old read when roles lose access and rejects its late result",async()=>{
 let roles=["listingkit_operator"],sourceReads=0;let release!:(response:Response)=>void;const late=new Promise<Response>(resolve=>{release=resolve;});let signal:AbortSignal|undefined;
 const source={id:sourceId,knowledgeBaseId:baseId,name:"已撤销资料",state:"ACTIVE",version:1,latestRevision:old,currentReadableRevision:old,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp};
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return Response.json({...context,organizations:[{...context.organizations[0],roles,permissions: roles.includes("listingkit_admin") ? ["workbench.knowledge.read","workbench.knowledge.manage"] : roles.includes("listingkit_operator") ? ["workbench.knowledge.read"] : []},context.organizations[1]]});
 if(url.endsWith("/sources")){if(sourceReads++===0){signal=init?.signal??undefined;return late;}return Response.json({items:[{...source,name:"重新授权资料"}]});}return Response.json(base);
 }));const unmount=mount(baseId,true);await waitFor(()=>expect(signal).toBeDefined());
 roles=["listingkit_viewer"];await userEvent.click(screen.getByRole("button",{name:"更新企业授权"}));await screen.findByText("当前身份没有知识库读取权限");expect(signal?.aborted).toBe(true);
 await act(async()=>release(Response.json({items:[source]})));expect(screen.queryByText("已撤销资料")).not.toBeInTheDocument();
 roles=["listingkit_operator"];await userEvent.click(screen.getByRole("button",{name:"更新企业授权"}));await screen.findByText("重新授权资料");expect(screen.queryByText("已撤销资料")).not.toBeInTheDocument();unmount();
});
it("keeps a preview authorization failure latched when a late source response changes its revision",async()=>{
 vi.useFakeTimers();let denied=false,release!:(response:Response)=>void;let sourceSignal:AbortSignal|undefined;const late=new Promise<Response>(resolve=>{release=resolve;});
 const source={id:sourceId,knowledgeBaseId:baseId,name:"产品资料",state:"ACTIVE",version:1,latestRevision:old,currentReadableRevision:old,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp};
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(url.endsWith("/sources")){if(denied){sourceSignal=init?.signal??undefined;return late;}return Response.json({items:[source]});}
 if(url.endsWith("/preview"))return denied?Response.json({code:"PERMISSION_DENIED"},{status:403}):Response.json({revisionId:oldId,text:"受保护正文"});return Response.json(base);
 }));const unmount=mount(baseId);await act(async()=>{await vi.advanceTimersByTimeAsync(10);});fireEvent.click(screen.getByRole("button",{name:"预览"}));await act(async()=>{await vi.advanceTimersByTimeAsync(10);});expect(screen.getByText("受保护正文")).toBeVisible();
 denied=true;await act(async()=>{await vi.advanceTimersByTimeAsync(5010);});expect(screen.getByText("当前身份没有知识库管理或读取权限。")).toBeVisible();
 await act(async()=>{release(Response.json({items:[{...source,latestRevision:{...old,id:latestId,number:2},currentReadableRevision:{...old,id:latestId,number:2}}]}));await vi.advanceTimersByTimeAsync(10);});
 for(const value of ["品牌指南","产品资料","受保护正文"])expect(screen.queryAllByText(value)).toHaveLength(0);expect(screen.queryByText(/old.txt/)).not.toBeInTheDocument();expect(sourceSignal?.aborted).toBe(true);
 denied=false;fireEvent.click(screen.getByRole("button",{name:"重新确认"}));await act(async()=>{await vi.advanceTimersByTimeAsync(10);});await act(async()=>{await vi.advanceTimersByTimeAsync(10);});expect(screen.getByRole("heading",{name:"品牌指南"})).toBeVisible();unmount();
});
it("lets an operator preview saved text while hiding all management controls",async()=>{
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
 if(url==="/api/workbench/context")return Response.json({...context,organizations:[{...context.organizations[0],roles:["listingkit_operator"], permissions: ["product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.commercial.read"]},context.organizations[1]]});
 if(url.endsWith("/sources"))return Response.json({items:[{id:sourceId,knowledgeBaseId:baseId,name:"产品资料",state:"ACTIVE",version:1,latestRevision:old,currentReadableRevision:old,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp}]});
 if(url.endsWith("/preview"))return Response.json({revisionId:oldId,text:"只读正文"});return Response.json(base);
 }));const unmount=mount(baseId);await screen.findByText("产品资料");
 for(const name of ["编辑名称","停用知识库","上传资料","上传并处理","重新上传","停用"])expect(screen.queryByRole("button",{name})).not.toBeInTheDocument();
 expect(screen.queryByLabelText("上传新资料")).not.toBeInTheDocument();expect(screen.queryByLabelText("资料名称")).not.toBeInTheDocument();
 await userEvent.click(screen.getByRole("button",{name:"预览"}));expect(await screen.findByText("只读正文")).toBeVisible();unmount();
});
it.each(["listingkit_admin","platform_admin"])("retains management controls for verified %s including configured admin projection",async(role)=>{
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
 if(url==="/api/workbench/context")return Response.json({...context,organizations:[{...context.organizations[0],roles:[role]},context.organizations[1]]});
 if(url.endsWith("/sources"))return Response.json({items:[]});return Response.json(base);
 }));const unmount=mount(baseId);await screen.findByText("尚未上传资料");
 expect(screen.getByRole("button",{name:"编辑名称"})).toBeVisible();expect(screen.getByRole("button",{name:"停用知识库"})).toBeVisible();expect(screen.getByRole("button",{name:"上传资料"})).toBeVisible();expect(screen.getByLabelText("上传新资料")).toBeVisible();unmount();
});
it("shows original deletion when a disabled source finishes processing without a version bump", async () => {
 vi.useFakeTimers();
 let state = "PROCESSING";
 const source = {
  id: sourceId, knowledgeBaseId: baseId, name: "", state: "DISABLED", version: 2,
  currentReadableRevision: null, createdBy: "reader", updatedBy: "reader", createdAt: timestamp, updatedAt: timestamp,
 };
 vi.stubGlobal("fetch", vi.fn(async (url: string) => {
  if (url === "/api/workbench/context") return Response.json(context);
  if (url.endsWith("/sources")) return Response.json({ items: [{ ...source, latestRevision: { ...old, filename: "", state } }] });
  if (url.includes("/original-files?")) return Response.json(originalPage(state==="PROCESSING"?[]:[
    {sourceId,sourceVersion:source.version,revisionId:oldId,revisionNumber:1,bytes:old.sizeBytes}
  ]));
  if (url.endsWith("/original-file")) {
   if (state === "PROCESSING") return Response.json({ code: "KNOWLEDGE_NOT_FOUND" }, { status: 404 });
   return Response.json({ sourceId, sourceVersion: source.version, revisionId: oldId, revisionNumber: 1, bytes: old.sizeBytes, canDelete: true });
  }
  return Response.json(base);
 }));
 const unmount = mount(baseId);
 await act(async () => { await vi.advanceTimersByTimeAsync(10); });
 expect(screen.getByRole("heading", { name: "已停用资料" })).toBeVisible();
 expect(screen.queryByRole("button", { name: "永久删除原文件" })).not.toBeInTheDocument();

 state = "AVAILABLE";
 await act(async () => { await vi.advanceTimersByTimeAsync(5010); });
 expect(screen.queryByRole("button", { name: "永久删除原文件" })).not.toBeInTheDocument();
 fireEvent.click(screen.getByRole("button", {name:"核对原文件"}));
 await act(async()=>{await vi.advanceTimersByTimeAsync(20);});
 expect(screen.getByRole("button", { name: "永久删除原文件" })).toBeEnabled();
 expect(screen.queryByRole("button", { name: "预览" })).not.toBeInTheDocument();
 unmount();
});
it("shows processing replacements while previewing the prior readable revision",async()=>{
 const fetch=vi.fn(async(url:string)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(url.endsWith("/sources"))return Response.json({items:[{id:sourceId,knowledgeBaseId:baseId,name:"产品资料",state:"ACTIVE",version:2,latestRevision:{...old,id:latestId,number:2,state:"PROCESSING"},currentReadableRevision:old,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp}]});
 if(url.endsWith("/preview"))return Response.json({revisionId:oldId,text:"原版本正文"});
 return Response.json(base);
 });vi.stubGlobal("fetch",fetch);const unmount=mount(baseId);
 expect(await screen.findByText("处理中")).toBeVisible();await userEvent.click(screen.getByRole("button",{name:"预览旧版本"}));expect(await screen.findByText("原版本正文")).toBeVisible();
 expect(fetch.mock.calls.some(([url])=>url.includes(oldId+"/preview"))).toBe(true);expect(screen.getByRole("button",{name:"重新上传"})).toBeDisabled();unmount();
});
it("hides a late response from the previous organization",async()=>{
 let release!:(value:Response)=>void;const late=new Promise<Response>(resolve=>{release=resolve;});const requests:RequestInit[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(url==="/api/workbench/context/effective-organization")return Response.json({...context,effectiveOrganizationId:"org-b"});
 requests.push(init!);return new Headers(init?.headers).get("X-Expected-Organization-ID")==="org-a"?late:Response.json({items:[],pagination:{page:1,pageSize:20,total:0}});
 }));const unmount=mount();await waitFor(()=>expect(requests.length).toBe(1));await userEvent.click(screen.getByRole("radio", { name: /企业乙/ })); await userEvent.click(screen.getByRole("button", { name: "确认切换" }));expect(await screen.findByText("当前企业还没有知识库")).toBeVisible();
 await act(async()=>release(Response.json({items:[base],pagination:{page:1,pageSize:20,total:1}})));expect(screen.queryByText("品牌指南")).not.toBeInTheDocument();expect(requests[0].signal?.aborted).toBe(true);unmount();
});
it("reuses the original command after admission succeeded but the HTTP response was 503",async()=>{
 const keys:string[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(init?.method==="POST"){keys.push(new Headers(init.headers).get("Idempotency-Key")!);return keys.length===1?Response.json({code:"KNOWLEDGE_UNAVAILABLE"},{status:503}):Response.json({knowledgeBase:base},{status:201});}
 return Response.json({items:[],pagination:{page:1,pageSize:20,total:0}});
 }));
 const unmount=mount();await screen.findByText("当前企业还没有知识库");await userEvent.click(screen.getByRole("button",{name:"创建知识库"}));await userEvent.type(screen.getByLabelText("知识库名称"),"品牌指南");await userEvent.click(screen.getByRole("button",{name:"保存"}));
 await userEvent.click(await screen.findByRole("button",{name:"重试同一次操作"}));await screen.findByText("操作已保存。");expect(keys).toHaveLength(2);expect(keys[1]).toBe(keys[0]);unmount();
});
it("retains an unknown write through failed context confirmation and same-scope recovery",async()=>{
 const keys:string[]=[];let contextReads=0;
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return ++contextReads===2?Response.json({code:"DEPENDENCY_UNAVAILABLE"},{status:503}):Response.json(context);
 if(init?.method==="POST"){keys.push(new Headers(init.headers).get("Idempotency-Key")!);return keys.length===1?Response.json({code:"OUTCOME_UNKNOWN"},{status:503}):Response.json({knowledgeBase:base},{status:201});}
 return keys.length===1 && contextReads<3?Response.json({code:"PERMISSION_DENIED"},{status:403}):Response.json({items:[],pagination:{page:1,pageSize:20,total:0}});
 }));const unmount=mount();await screen.findByText("当前企业还没有知识库");await userEvent.click(screen.getByRole("button",{name:"创建知识库"}));await userEvent.type(screen.getByLabelText("知识库名称"),"品牌指南");await userEvent.click(screen.getByRole("button",{name:"保存"}));
 await screen.findByText("当前身份没有知识库管理或读取权限。");await userEvent.click(screen.getByRole("button",{name:"重新确认"}));await screen.findByText("企业上下文不可用");
 await userEvent.click(screen.getByRole("button",{name:"重新确认"}));await screen.findByText("当前身份没有知识库管理或读取权限。");expect(screen.getByText(/请求结果尚未确认/)).toBeVisible();
 await userEvent.click(screen.getByRole("button",{name:"重新确认"}));await userEvent.click(await screen.findByRole("button",{name:"重试同一次操作"}));await screen.findByText("操作已保存。");expect(keys).toHaveLength(2);expect(keys[1]).toBe(keys[0]);unmount();
});
it("retains the original unknown intent when refreshed authority becomes read-only",async()=>{
 const keys:string[]=[];let contextReads=0;
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context"){const roles=[["listingkit_admin"],["listingkit_operator"],["listingkit_viewer"]][contextReads++]??["listingkit_admin"];return Response.json({...context,organizations:[{...context.organizations[0],roles,permissions: roles.includes("listingkit_admin") ? ["workbench.knowledge.read","workbench.knowledge.manage"] : roles.includes("listingkit_operator") ? ["workbench.knowledge.read"] : []},context.organizations[1]]});}
 if(init?.method==="POST"){keys.push(new Headers(init.headers).get("Idempotency-Key")!);return keys.length===1?Response.json({code:"KNOWLEDGE_UNAVAILABLE"},{status:503}):keys.length===2?Response.json({code:"PERMISSION_DENIED"},{status:403}):Response.json({knowledgeBase:base},{status:201});}
 return Response.json({items:[],pagination:{page:1,pageSize:20,total:0}});
 }));const unmount=mount(undefined,true);await screen.findByText("当前企业还没有知识库");
 await userEvent.click(screen.getByRole("button",{name:"创建知识库"}));await userEvent.type(screen.getByLabelText("知识库名称"),"品牌指南");await userEvent.click(screen.getByRole("button",{name:"保存"}));await screen.findByRole("button",{name:"重试同一次操作"});
 await userEvent.click(screen.getByRole("button",{name:"更新企业授权"}));await waitFor(()=>expect(screen.queryByRole("button",{name:"创建知识库"})).not.toBeInTheDocument());
 await userEvent.click(screen.getByRole("radio", { name: /企业乙/ })); await userEvent.click(screen.getByRole("button", { name: "确认切换" }));await waitFor(()=>expect(screen.getByRole("radio", { name: /企业甲/ })).toBeChecked());
 await userEvent.click(screen.getByRole("button",{name:"重试同一次操作"}));await waitFor(()=>expect(keys).toHaveLength(2));expect(keys[1]).toBe(keys[0]);await screen.findByRole("button",{name:"重试同一次操作"});
 await userEvent.click(screen.getByRole("button",{name:"更新企业授权"}));await screen.findByText("当前身份没有知识库读取权限");expect(screen.queryByRole("button",{name:"重试同一次操作"})).not.toBeInTheDocument();
 await userEvent.click(screen.getByRole("button",{name:"更新企业授权"}));await waitFor(()=>expect(screen.getByRole("button",{name:"创建知识库"})).toBeDisabled());
 await userEvent.click(screen.getByRole("button",{name:"重试同一次操作"}));await screen.findByText("操作已保存。");expect(keys).toHaveLength(3);expect(keys[2]).toBe(keys[0]);unmount();
});
it("uploads a legal long filename with a separately bounded source display name",async()=>{
 let sent:FormData|undefined;
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(init?.method==="POST"){sent=init.body as FormData;return Response.json({code:"OUTCOME_UNKNOWN"},{status:503});}
 if(url.endsWith("/sources"))return Response.json({items:[]});return Response.json(base);
 }));
 const unmount=mount(baseId);await screen.findByText("尚未上传资料");
 const filename="a".repeat(121)+".txt";await userEvent.upload(screen.getByLabelText("上传新资料"),new File(["hello"],filename,{type:"text/plain"}));
 await userEvent.type(screen.getByLabelText("资料名称"),"{Home} {End} ");
 await userEvent.click(screen.getByRole("button",{name:"上传并处理"}));await waitFor(()=>expect(sent).toBeDefined());
 expect((sent!.get("file") as File).name).toBe(filename);expect([...(sent!.get("name") as string)].length).toBeLessThanOrEqual(120);unmount();
});
it("keeps a near-limit file from exceeding the whole multipart request budget",async()=>{
 const requests:RequestInit[]=[];const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
 requests.push(init??{});
 if(url==="/api/workbench/context")return Response.json(context);
 if(url.endsWith("/sources"))return Response.json({items:[]});return Response.json(base);
 });vi.stubGlobal("fetch",fetch);const unmount=mount(baseId);await screen.findByText("尚未上传资料");
 await userEvent.upload(screen.getByLabelText("上传新资料"),new File([new Uint8Array(10*1024*1024-1)],"near-limit.txt",{type:"text/plain"}));
 expect(screen.getByRole("button",{name:"上传并处理"})).toBeDisabled();expect(screen.getByText("文件接近大小上限，请缩小一点后上传。")).toBeVisible();
 expect(requests.every(init=>init.method!=="POST")).toBe(true);unmount();
});
const pickerSource={id:sourceId,knowledgeBaseId:baseId,name:"产品资料",state:"ACTIVE",version:1,latestRevision:old,currentReadableRevision:old,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp};
const replacedRevision = {...old,id:latestId,number:2,filename:"new.txt"};
const replacedSource = {...pickerSource,version:2,name:"新版资料",latestRevision:replacedRevision,currentReadableRevision:replacedRevision};
const disabledSource = {...pickerSource,state:"DISABLED",version:2,name:"",latestRevision:{...old,filename:""},currentReadableRevision:null};

async function openReplacement() {
 vi.useFakeTimers();
 const requests:{url:string,init:RequestInit}[]=[];
 const server={
  sources:()=>Response.json({items:[pickerSource]}),
  base:()=>Response.json(base),
  submit:()=>Response.json({source:replacedSource,revision:replacedRevision},{status:201}),
 };
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
  if(url==="/api/workbench/context")return Response.json(context);
  if(init?.method==="POST"){requests.push({url,init});return server.submit();}
  if(url.endsWith("/sources"))return server.sources();
  if(url.includes("/original-files?"))return Response.json(originalPage([]));
  return server.base();
 }));
 const advance=async(ms=20)=>act(async()=>{await vi.advanceTimersByTimeAsync(ms);});
 const unmount=mount(baseId);
 await advance();
 const choose=(name:string,filename:string)=>{
  fireEvent.click(screen.getByRole("button",{name:"重新上传"}));
  const input=screen.getByLabelText("替换："+name);
  fireEvent.change(input,{target:{files:[new File(["hello"],filename,{type:"text/plain"})]}});
 };
 choose("产品资料","brand.txt");
 const submit=screen.getByRole("button",{name:"提交新版本"});
 expect(submit).toBeEnabled();
 return {server,requests,submit,advance,unmount};
}

it.each([
 ["disabling",()=>Response.json({items:[{...disabledSource,state:"DISABLING"}]})],
 ["disabled",()=>Response.json({items:[disabledSource]})],
 ["missing",()=>Response.json({items:[]})],
 ["read error",()=>Response.json({},{status:503})],
 ["source version change",()=>Response.json({items:[{...pickerSource,version:2,name:"新版资料"}]})],
 ["latest revision change",()=>Response.json({items:[{...replacedSource,version:1}]})],
 ["processing",()=>Response.json({items:[{...pickerSource,latestRevision:{...old,state:"PROCESSING"}}]})],
 ["base error",()=>Response.json({items:[pickerSource]})],
] as const)("blocks a stale replacement without turning it into a new upload after %s",async(mode,sources)=>{
 const {server,requests,advance,unmount}=await openReplacement();
 server.sources=sources;
 if(mode==="base error")server.base=()=>Response.json({},{status:503});
 await advance(5020);
 const submit=screen.getByRole("button",{name:"提交新版本"});
 fireEvent.click(submit);
 await advance();
 expect(requests).toHaveLength(0);
 expect(submit).toBeDisabled();
 expect(screen.queryByLabelText("替换：产品资料")).not.toBeInTheDocument();
 if(mode!=="processing")expect(screen.queryByText("产品资料")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"上传并处理"})).not.toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"取消替换"}));
 expect(screen.getByRole("button",{name:"上传并处理"})).toBeDisabled();
 unmount();
});

it("keeps the file through a failed read and allows replacement when the same target is verified again",async()=>{
 const {server,requests,submit,advance,unmount}=await openReplacement();
 const current=server.sources;
 server.sources=()=>Response.json({},{status:503});
 await advance(5020);
 expect(submit).toBeDisabled();
 server.sources=current;
 fireEvent.click(screen.getByRole("button",{name:"重新读取"}));
 await advance();
 expect(screen.getByLabelText("替换：产品资料")).toBeEnabled();
 expect(submit).toBeEnabled();
 fireEvent.click(submit);
 await advance();
 expect(requests).toHaveLength(1);
 expect(((requests[0].init.body as FormData).get("file") as File).name).toBe("brand.txt");
 unmount();
});

it("requires a fresh file and targets the current version after reselecting a replacement",async()=>{
 const {server,requests,submit,advance,unmount}=await openReplacement();
 server.sources=()=>Response.json({items:[replacedSource]});
 await advance(5020);
 expect(submit).toBeDisabled();
 fireEvent.click(screen.getByRole("button",{name:"重新上传"}));
 expect(submit).toBeDisabled();
 fireEvent.change(screen.getByLabelText("替换：新版资料"),{target:{files:[new File(["next"],"next.txt",{type:"text/plain"})]}});
 fireEvent.click(submit);
 await advance();
 expect(requests).toHaveLength(1);
 const {url,init}=requests[0];
 expect(url).toBe("/api/workbench/knowledge-sources/"+sourceId+"/revisions");
 expect(new Headers(init.headers).get("If-Match")).toBe('"2"');
 expect((init.body as FormData).get("name")).toBe("新版资料");
 expect(((init.body as FormData).get("file") as File).name).toBe("next.txt");
 unmount();
});

it("hides a disabled replacement name but retries only the original unknown request",async()=>{
 const {server,requests,submit,advance,unmount}=await openReplacement();
 server.sources=()=>Response.json({items:[disabledSource]});
 server.submit=()=>Response.json({code:"OUTCOME_UNKNOWN"},{status:503});
 fireEvent.click(submit);
 await advance();
 expect(screen.getByRole("heading",{name:"已停用资料"})).toBeVisible();
 expect(screen.queryByLabelText("替换：产品资料")).not.toBeInTheDocument();
 expect(submit).toBeDisabled();
 expect(screen.getByRole("button",{name:"取消替换"})).toBeDisabled();
 server.submit=()=>Response.json({source:pickerSource,revision:old},{status:201});
 fireEvent.click(screen.getByRole("button",{name:"重试同一次操作"}));
 await advance();
 expect(screen.getByText("操作已保存。")).toBeVisible();
 expect(requests).toHaveLength(2);
 const [first,retry]=requests;
 expect(retry.url).toBe("/api/workbench/knowledge-sources/"+sourceId+"/revisions");
 expect(retry.url).toBe(first.url);
 const headers=new Headers(retry.init.headers);
 expect(headers.get("If-Match")).toBe('"1"');
 expect(headers.get("Idempotency-Key")).toBeTruthy();
 expect(headers.get("Idempotency-Key")).toBe(new Headers(first.init.headers).get("Idempotency-Key"));
 expect(retry.init.body).toBe(first.init.body);
 expect((retry.init.body as FormData).get("name")).toBe("产品资料");
 expect(((retry.init.body as FormData).get("file") as File).name).toBe("brand.txt");
 unmount();
});

it.each(["new upload","replacement"])("clears the native file picker after a successful %s",async(mode)=>{
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(init?.method==="POST")return Response.json({source:pickerSource,revision:old},{status:201});
 return Response.json(url.endsWith("/sources")?{items:[pickerSource]}:base);
 }));const unmount=mount(baseId);await screen.findByText("产品资料");
 if(mode==="replacement")await userEvent.click(screen.getByRole("button",{name:"重新上传"}));
 const picker=screen.getByLabelText(mode==="replacement"?"替换：产品资料":"上传新资料") as HTMLInputElement;
 const file=new File(["hello"],"brand.txt",{type:"text/plain"});await userEvent.upload(picker,file);expect(picker.files).toHaveLength(1);
 await userEvent.click(screen.getByRole("button",{name:mode==="replacement"?"提交新版本":"上传并处理"}));await screen.findByText("操作已保存。");
 expect(picker).toHaveValue("");expect(picker.files).toHaveLength(0);expect(screen.getByRole("button",{name:"上传并处理"})).toBeDisabled();
 await userEvent.upload(screen.getByLabelText("上传新资料"),file);expect(screen.getByRole("button",{name:"上传并处理"})).toBeEnabled();unmount();
});
it("allows the same file to be selected again in the native file picker after success",async()=>{
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(init?.method==="POST")return Response.json({source:pickerSource,revision:old},{status:201});
 return Response.json(url.endsWith("/sources")?{items:[pickerSource]}:base);
 }));const unmount=mount(baseId);await screen.findByText("产品资料");const picker=screen.getByLabelText("上传新资料");
 const file=new File(["hello"],"brand.txt",{type:"text/plain"});await userEvent.upload(picker,file);await userEvent.click(screen.getByRole("button",{name:"上传并处理"}));await screen.findByText("操作已保存。");
 expect(screen.getByRole("button",{name:"上传并处理"})).toBeDisabled();await userEvent.upload(picker,file);expect(screen.getByRole("button",{name:"上传并处理"})).toBeEnabled();unmount();
});
it.each(["上传资料","重新上传","取消替换"])("clears the native file picker when choosing %s",async(action)=>{
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
 if(url==="/api/workbench/context")return Response.json(context);return Response.json(url.endsWith("/sources")?{items:[pickerSource]}:base);
 }));const unmount=mount(baseId);await screen.findByText("产品资料");
 if(action==="取消替换")await userEvent.click(screen.getByRole("button",{name:"重新上传"}));
 const picker=screen.getByLabelText(action==="取消替换"?"替换：产品资料":"上传新资料") as HTMLInputElement;
 const file=new File(["hello"],"brand.txt",{type:"text/plain"});await userEvent.upload(picker,file);expect(picker.files).toHaveLength(1);
 await userEvent.click(screen.getByRole("button",{name:action}));expect(picker).toHaveValue("");expect(picker.files).toHaveLength(0);
 const replacement=action==="重新上传";await userEvent.upload(screen.getByLabelText(replacement?"替换：产品资料":"上传新资料"),file);
 expect(screen.getByRole("button",{name:replacement?"提交新版本":"上传并处理"})).toBeEnabled();unmount();
});
it("keeps the native file picker and original upload during UNKNOWN retry",async()=>{
 const keys:string[]=[],bodies:FormData[]=[];
 vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
 if(url==="/api/workbench/context")return Response.json(context);
 if(init?.method==="POST"){keys.push(new Headers(init.headers).get("Idempotency-Key")!);bodies.push(init.body as FormData);return keys.length===1?Response.json({code:"OUTCOME_UNKNOWN"},{status:503}):Response.json({source:pickerSource,revision:old},{status:201});}
 return Response.json(url.endsWith("/sources")?{items:[pickerSource]}:base);
 }));const unmount=mount(baseId);await screen.findByText("产品资料");const picker=screen.getByLabelText("上传新资料") as HTMLInputElement;
 await userEvent.upload(picker,new File(["hello"],"brand.txt",{type:"text/plain"}));await userEvent.click(screen.getByRole("button",{name:"上传并处理"}));await screen.findByRole("button",{name:"重试同一次操作"});
 expect(picker.files).toHaveLength(1);expect(picker.value).toContain("brand.txt");expect(picker).toBeDisabled();expect(screen.getByRole("button",{name:"重新上传"})).toBeDisabled();
 await userEvent.click(screen.getByRole("button",{name:"重试同一次操作"}));await screen.findByText("操作已保存。");expect(keys).toHaveLength(2);expect(keys[1]).toBe(keys[0]);expect(bodies[1]).toBe(bodies[0]);expect((bodies[1].get("file") as File).name).toBe("brand.txt");expect(picker).toHaveValue("");expect(picker.files).toHaveLength(0);unmount();
});

it("offers direct access back to official knowledge and the library home",async()=>{
 vi.stubGlobal("fetch",vi.fn(async(url:string)=>url==="/api/workbench/context"?Response.json(context):Response.json({items:[],pagination:{page:1,pageSize:20,total:0}})));
 const unmount=mount();await screen.findByText("当前企业还没有知识库");
 const nav=screen.getByRole("navigation",{name:"知识库分类"});
 expect(nav.querySelector('a[href="/workbench/ai/knowledge/official"]')).toBeVisible();
 expect(nav.querySelector('a[href="/workbench/ai/knowledge/mine"]')).toHaveAttribute("aria-current","page");
 expect(nav.querySelector('a[href="/workbench/ai/knowledge"]')).toBeVisible();unmount();
});

const waitingFile={sourceId,sourceVersion:2,revisionId:oldId,revisionNumber:1,bytes:35,operationId:latestId,state:"DELETE_DISPATCHED"};
function originalPage(items: unknown[],page=1,total=items.length){
 return {knowledgeBaseId:baseId,items,pagination:{page,pageSize:20,total}};
}
it("finds prior operations in a disabled knowledge base and reflects another manager's receipt without a write",async()=>{
 vi.useFakeTimers();
 let released=false;
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  if(url==="/api/workbench/context")return Response.json(context);
  if(url.includes("/original-files?"))return Response.json(originalPage([{...waitingFile,state:released?"RELEASED":"DELETE_DISPATCHED"}]));
  if(url.endsWith("/original-file"))return Response.json({...waitingFile,canDelete:false});
  if(url.endsWith("/continue")){
   expect(new Headers(init?.headers).get("Idempotency-Key")).toBe(latestId);
   return Response.json({...waitingFile,canDelete:false},{status:202});
  }
  return Response.json({...base,state:"DISABLED"});
 });
 vi.stubGlobal("fetch",fetch);
 const unmount=mount(baseId);
 await act(async()=>{await vi.advanceTimersByTimeAsync(50);});
 expect(screen.getByText("知识库已停用")).toBeVisible();
 expect(screen.getByText("操作单号 "+latestId)).toBeVisible();
 expect(screen.queryByRole("button",{name:"永久删除原文件"})).not.toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"继续核实"}));
 await act(async()=>{await vi.advanceTimersByTimeAsync(50);});
 released=true;
 await act(async()=>{await vi.advanceTimersByTimeAsync(5100);});
 expect(screen.getByRole("heading",{name:"已释放"})).toBeVisible();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST").map(([url])=>url)).toEqual(["/api/workbench/knowledge-sources/"+sourceId+"/original-file/"+latestId+"/continue"]);
 expect(fetch.mock.calls.some(([url])=>url.endsWith("/sources")||url.endsWith("/preview"))).toBe(false);
 unmount();
});
it("paginates original history without a per-row preflight for 100 disabled sources",async()=>{
 const sources=Array.from({length:100},(_,i)=>({id:sourceId.slice(0,-4)+String(i).padStart(4,"0"),knowledgeBaseId:baseId,name:"",state:"DISABLED",version:2,
  latestRevision:{...old,filename:""},currentReadableRevision:null,createdBy:"reader",updatedBy:"reader",createdAt:timestamp,updatedAt:timestamp}));
 const fetch=vi.fn(async(url:string)=>{
  if(url==="/api/workbench/context")return Response.json(context);
  if(url.endsWith("/sources"))return Response.json({items:sources});
  if(url.includes("/original-files?")) {
   const page=Number(new URL(url,"http://local").searchParams.get("page"));
   return Response.json(originalPage(page===6?[waitingFile]:sources.slice((page-1)*20,page*20).map(s=>({...waitingFile,sourceId:s.id,operationId:s.id})),page,101));
  }
  if(url.endsWith("/original-file"))return Response.json({code:"KNOWLEDGE_NOT_FOUND"},{status:404});
  return Response.json(base);
 });
 vi.stubGlobal("fetch",fetch);
 const unmount=mount(baseId);
 await screen.findByText("品牌指南",{selector:"h1"});
 await waitFor(()=>expect(fetch.mock.calls.some(([url])=>url.includes("/original-files?"))).toBe(true));
 for(let page=2;page<=6;page++)await userEvent.click(await screen.findByRole("button",{name:"下一页"}));
 expect(await screen.findByText("操作单号 "+latestId)).toBeVisible();
 expect(fetch.mock.calls.filter(([url])=>url.endsWith("/original-file"))).toHaveLength(0);
 unmount();
});
it("never loads manager history for a reader in a disabled knowledge base",async()=>{
 const fetch=vi.fn(async(url:string)=>url==="/api/workbench/context"?Response.json({...context,organizations:[{...context.organizations[0],roles:["listingkit_operator"],permissions:["workbench.knowledge.read"]}]}):Response.json({...base,state:"DISABLED"}));
 vi.stubGlobal("fetch",fetch);
 const unmount=mount(baseId);
 expect(await screen.findByText("知识库已停用")).toBeVisible();
 expect(fetch.mock.calls.some(([url])=>url.includes("/original-file"))).toBe(false);
 unmount();
});

it("stops offering a new deletion after the base is disabled with a preflight open",async()=>{
 vi.useFakeTimers();
 let disabled=false;
 const candidate={sourceId,sourceVersion:2,revisionId:oldId,revisionNumber:1,bytes:35};
 const fetch=vi.fn(async(url:string)=>{
  if(url==="/api/workbench/context")return Response.json(context);
  if(url.endsWith("/sources"))return Response.json({items:[]});
  if(url.includes("/original-files?"))return Response.json(originalPage(disabled?[]:[candidate]));
  if(url.endsWith("/original-file"))return Response.json({...candidate,canDelete:true});
  return Response.json(disabled?{...base,state:"DISABLED"}:base);
 });
 vi.stubGlobal("fetch",fetch);
 const unmount=mount(baseId);
 await act(async()=>{await vi.advanceTimersByTimeAsync(30);});
 fireEvent.click(screen.getByRole("button",{name:"核对原文件"}));
 await act(async()=>{await vi.advanceTimersByTimeAsync(30);});
 expect(screen.getByRole("button",{name:"永久删除原文件"})).toBeEnabled();
 disabled=true;
 await act(async()=>{await vi.advanceTimersByTimeAsync(5200);});
 expect(screen.getByText("知识库已停用")).toBeVisible();
 expect(screen.queryByRole("button",{name:"永久删除原文件"})).not.toBeInTheDocument();
 unmount();
});
it("keeps the current receipt visible when it moves past the page boundary",async()=>{
 let complete=false;
 const fetch=vi.fn(async(url:string)=>{
  if(url==="/api/workbench/context")return Response.json(context);
  if(url.includes("/original-files?"))return Response.json(originalPage(complete?[]:[waitingFile]));
  if(url.endsWith("/original-file"))return Response.json({...waitingFile,canDelete:false,state:complete?"RELEASED":"DELETE_DISPATCHED"});
  if(url.endsWith("/continue")){
   complete=true;
   return Response.json({...waitingFile,canDelete:false,state:"RELEASED"});
  }
  return Response.json({...base,state:"DISABLED"});
 });
 vi.stubGlobal("fetch",fetch);
 const unmount=mount(baseId);
 await userEvent.click(await screen.findByRole("button",{name:"继续核实"}));
 await waitFor(()=>expect(fetch.mock.calls.filter(([url])=>url.includes("/original-files?")).length).toBeGreaterThan(1));
 expect(await screen.findByRole("heading",{name:"已释放"})).toBeVisible();
 expect(screen.getByText("操作单号 "+latestId)).toBeVisible();
 unmount();
});
