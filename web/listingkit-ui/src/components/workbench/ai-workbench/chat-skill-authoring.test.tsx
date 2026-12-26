import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {act,cleanup,fireEvent,render,screen,waitFor} from "@testing-library/react";
import {afterEach,expect,it,vi} from "vitest";
import {ChatSkillAuthoring,ChatSkillTurn,GeneralSkillAuthoring} from "./chat-skill-authoring";
import {AIWorkbenchError,requestAIWorkbench} from "@/lib/api/ai-workbench";
import type {AISkillAuthoringJob} from "@/lib/contracts/ai-workbench";
vi.mock("@/lib/api/ai-workbench",async original=>({...await original<object>(),requestAIWorkbench:vi.fn().mockResolvedValue({valid:true})}));
afterEach(()=>{
 cleanup();
 // A debounced validation may fire in the next editor even when the
 // preceding recovery fixture replaced and reset its own requests.
 vi.mocked(requestAIWorkbench).mockReset().mockResolvedValue({valid:true});
});
const titleChat="71800231-9982-4f11-8123-45951e48dd04",titleTurn="6ce6627e-b82c-4a3a-8fac-63d9e6bbca58",titleChild="11111111-1111-4111-8111-111111111111";
const titlePath="chat/conversations/"+titleChat+"/turns/"+titleTurn;
const titleScope={userId:"user",organizationId:"org"};
const skill={version:2 as const,digest:"a".repeat(64)};
const requirement="使用核实过的品牌和型号";
const titleJob:AISkillAuthoringJob={key:titleChild,generationKey:titleChild,state:"READY",billing:"pending",requirement,draft:null,savePending:false,savedSkillId:null};
function titleCard(readOnly=false,onRecover?:()=>Promise<void>,client=new QueryClient()){
 return <QueryClientProvider client={client}><ChatSkillTurn scope={titleScope} authorizationKey="member" conversation={titleChat}
  turnKey={titleTurn} readOnly={readOnly} onRevise={vi.fn()} onRecover={onRecover}/></QueryClientProvider>;
}

it.each(["unbound","bound","composer"])("checks the %s title turn without starting a model and explicitly continues only the displayed turn",async scenario=>{
 const request=vi.mocked(requestAIWorkbench).mockReset();
 const onRecover=scenario==="composer"?vi.fn(async()=>{}):undefined;
 const turn={state:"PROCESSING" as const,kind:"CREATE_TITLE_SKILL" as const,skill,...(scenario==="unbound"?{requirement}:{authoring:titleJob})};
 request.mockResolvedValue(turn);
 render(titleCard(false,onRecover));
 fireEvent.click(await screen.findByRole("button",{name:"核实原生成请求"}));
 await waitFor(()=>expect(request).toHaveBeenCalledTimes(2));
 for(const [args] of request.mock.calls)expect(args).toMatchObject({method:"GET",route:"chat-turn-read",path:titlePath,scope:titleScope});
 if(onRecover)expect(onRecover).not.toHaveBeenCalled();
 const resume=screen.getByRole("button",{name:"继续原生成"});
 await waitFor(()=>expect(resume).toBeEnabled());
 expect(resume).toHaveAccessibleDescription(/使用核实过的品牌和型号.*首次.*点.*已开始/);
 await act(async()=>{fireEvent.click(resume);fireEvent.click(resume);});
 const writes=request.mock.calls.filter(([v])=>v.method==="POST");
 if(onRecover){
  expect(onRecover).toHaveBeenCalledOnce();
  expect(writes).toHaveLength(0);
 }else{
  expect(writes).toHaveLength(1);
  expect(writes[0][0]).toMatchObject({route:"chat-turn-recover",path:titlePath+"/recover",scope:titleScope});
  expect(writes[0][0]).not.toHaveProperty("body");
 }
});

it.each(["UNKNOWN","NOT_STARTED","FAILED","revoked","stale","no-authority","usage_only","committed"])("does not offer to start generation for a %s title request",async reason=>{
 const request=vi.mocked(requestAIWorkbench).mockReset();
 const state=reason==="UNKNOWN"||reason==="NOT_STARTED"||reason==="FAILED"?reason:"PROCESSING";
 const authoring:AISkillAuthoringJob={...titleJob,state:state==="UNKNOWN"||state==="FAILED"?state:"READY",billing:reason==="usage_only"||reason==="committed"?reason:"pending"};
 const turn={state,kind:"CREATE_TITLE_SKILL",skill,...(reason==="no-authority"||state==="NOT_STARTED"?{}:{authoring})} as const;
 request.mockImplementation(async args=>args.route==="skill-authoring-recover-generation"?authoring:turn);
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const page=render(titleCard(false,undefined,client));
 await waitFor(()=>expect(client.getQueryState(["chat-turn","user","org","member",titleChat,titleTurn])?.status).toBe("success"));
 if(reason==="revoked"||reason==="stale"){
  await screen.findByRole("button",{name:"继续原生成"});
  if(reason==="revoked")page.rerender(titleCard(true,undefined,client));
  else{
   request.mockRejectedValueOnce(new Error("forbidden"));
   fireEvent.click(screen.getByRole("button",{name:"核实原生成请求"}));
   await screen.findByRole("button",{name:"重新读取草稿"});
  }
 }
 expect(screen.queryByRole("button",{name:"继续原生成"})).toBeNull();
 expect(request.mock.calls.filter(([args])=>args.method==="POST")).toHaveLength(0);
 if(reason==="UNKNOWN"||reason==="usage_only"||reason==="committed"){
  await act(async()=>fireEvent.click(screen.getByRole("button",{name:"核实原生成请求"})));
  const writes=request.mock.calls.filter(([args])=>args.method==="POST");
  expect(writes).toHaveLength(1);
  expect(writes[0][0]).toMatchObject({scope:titleScope,route:"skill-authoring-recover-generation",
   path:"chat/conversations/"+titleChat+"/skill-authoring/"+titleChild+"/recover-generation"});
  expect(writes[0][0]).not.toHaveProperty("body");
  expect(request.mock.calls.at(-1)?.[0]).toMatchObject({method:"GET",route:"chat-turn-read",path:titlePath});
 }
});

it("recovers the ninth general draft by its original key without starting generation", async () => {
  const conversation = "71800231-9982-4f11-8123-45951e48dd04";
  const key = "6ce6627e-b82c-4a3a-8fac-63d9e6bbca58";
  const old: AISkillAuthoringJob = {key, generationKey:key, state:"UNKNOWN", requirement:"旧需求", billing:"pending",
    savePending:false, savedSkillId:null, purpose:"chat-text", draft:null};
  const newer = Array.from({length:8}, (_, n) => ({...old, key: key.slice(0,-1)+n, generationKey:key.slice(0,-1)+n,
    state:"FAILED" as const, billing:"released" as const}));
  const next = newer[7]!.key;
  const request = vi.mocked(requestAIWorkbench);
  const writes:string[] = [];
  request.mockImplementation(async args => {
    if (args.route === "skill-authoring-list") return args.path.endsWith("&after="+next)
      ? {drafts:[old],next:""} : {drafts:newer,next};
    if (args.method === "POST") writes.push(args.path);
    if (args.route === "skill-authoring-recover-generation") return old;
    return {ready:false,skill:null};
  });
  try {
    render(<QueryClientProvider client={new QueryClient()}><GeneralSkillAuthoring scope={{organizationId:"store",userId:"user"}}
      conversation={conversation} memberId="member" authorizationKey="actor" onClose={vi.fn()}
      expectedVersion={null} expectedDigest={null} initialRequirement=""/></QueryClientProvider>);
    fireEvent.click(await screen.findByRole("button",{name:"查看更多草稿"}));
    fireEvent.click(await screen.findByRole("button",{name:"查看待核实的生成"}));
    expect(writes).toEqual([]);
    fireEvent.click(await screen.findByRole("button",{name:"核实原生成请求"}));
    await waitFor(() => expect(writes).toEqual(["chat/conversations/"+conversation+"/skill-authoring/"+key+"/recover-generation"]));
  } finally {request.mockReset();}
});
it("preserves an edited draft when an older history read changes revision during editing",async()=>{
 const scope={userId:"user",organizationId:"org"},key="11111111-1111-4111-8111-111111111111",revision="22222222-2222-4222-8222-222222222222";
 const job:AISkillAuthoringJob={key,generationKey:key,revision:key,state:"COMPLETE",requirement:"生成",billing:"committed",savePending:false,savedSkillId:null,draft:{name:"title",displayName:"标题",description:"整理",instructions:"原规则"}};
 const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
 const tree=(current:AISkillAuthoringJob)=><QueryClientProvider client={client}><ChatSkillAuthoring scope={scope} authorizationKey="member" conversation={key} initialJob={current}/></QueryClientProvider>;
 const view=render(tree(job));
 fireEvent.change(screen.getByLabelText("正文"),{target:{value:"保留我的人工编辑"}});
 await waitFor(()=>expect(requestAIWorkbench).toHaveBeenCalledWith(expect.objectContaining({
  route:"skill-authoring-validate",body:expect.objectContaining({instructions:"保留我的人工编辑"}),
 })));
 view.rerender(tree({...job,revision,generationKey:revision,draft:{...job.draft!,instructions:"新回复"}}));
 await waitFor(()=>expect(screen.getByLabelText("正文")).toHaveValue("保留我的人工编辑"));
 expect(screen.getByRole("button",{name:"保存到我的技能"})).toBeDisabled();
 expect(await screen.findByText(/当前草稿已更新/)).toBeVisible();
});
it("keeps the message editor mounted across a fresh canonical revision read",async()=>{
 const scope={userId:"user",organizationId:"org"},key="11111111-1111-4111-8111-111111111111",revision="22222222-2222-4222-8222-222222222222";
 const job:AISkillAuthoringJob={key,generationKey:key,revision:key,state:"COMPLETE",requirement:"生成",billing:"committed",savePending:false,savedSkillId:null,draft:{name:"title",displayName:"标题",description:"整理",instructions:"原规则"}};
 const queryKey=["chat-turn","user","org","member",key,key];
 const client=new QueryClient({defaultOptions:{queries:{retry:false,refetchOnMount:false}}});
 const result={state:"COMPLETE",kind:"CREATE_TITLE_SKILL",skill:{version:2,digest:"a".repeat(64)},authoring:job};
 client.setQueryData(queryKey,result);
 render(<QueryClientProvider client={client}><ChatSkillTurn scope={scope} authorizationKey="member" conversation={key} turnKey={key} onRevise={vi.fn()}/></QueryClientProvider>);
 fireEvent.change(screen.getByLabelText("正文"),{target:{value:"保留我的人工编辑"}});
 await act(async()=>{client.setQueryData(queryKey,{...result,authoring:{...job,revision,generationKey:revision,draft:{...job.draft!,instructions:"新回复"}}});});
 await waitFor(()=>expect(screen.getByLabelText("正文")).toHaveValue("保留我的人工编辑"));
 expect(screen.getByRole("button",{name:"保存到我的技能"})).toBeDisabled();
 fireEvent.click(screen.getByRole("button",{name:"使用最新草稿并替换当前编辑"}));
 expect(screen.getByLabelText("正文")).toHaveValue("新回复");
});

it("keeps manually edited content when the original save was never accepted", async () => {
 const scope={userId:"user",organizationId:"org"},key="11111111-1111-4111-8111-111111111111";
 const job:AISkillAuthoringJob={key,generationKey:key,revision:key,state:"COMPLETE",requirement:"生成",billing:"committed",savePending:false,savedSkillId:null,draft:{name:"title",displayName:"标题",description:"整理",instructions:"原规则"}};
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async (args) => {
  if(args.route==="skill-authoring-save-package") throw new Error("connection lost before dispatch");
  if(args.route==="skill-authoring-save-recover") return job;
  return {valid:true};
 });
 try {
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  render(<QueryClientProvider client={client}><ChatSkillAuthoring scope={scope} authorizationKey="member" conversation={key} initialJob={job}/></QueryClientProvider>);
  fireEvent.change(screen.getByLabelText("正文"),{target:{value:"保留我的人工编辑"}});
  await waitFor(()=>expect(screen.getByRole("button",{name:"保存到我的技能"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button",{name:"保存到我的技能"}));
  fireEvent.click(await screen.findByRole("button",{name:"核实原保存"}));
  await waitFor(()=>expect(screen.getByLabelText("正文")).toHaveValue("保留我的人工编辑"));
 } finally { request.mockReset().mockResolvedValue({valid:true}); }
});

it.each(["newer canonical revision","lagging canonical projection"])("preserves the correct draft after recovering with %s",async incoming=>{
 const scope={userId:"user",organizationId:"org"},key="11111111-1111-4111-8111-111111111111",second="22222222-2222-4222-8222-222222222222",third="33333333-3333-4333-8333-333333333333";
 const job:AISkillAuthoringJob={key,generationKey:key,revision:key,state:"COMPLETE",requirement:"生成",billing:"committed",savePending:false,savedSkillId:null,draft:{name:"title",displayName:"标题",description:"整理",instructions:"原规则"}};
 const fresh=(revision:string,instructions:string)=>({...job,revision,generationKey:revision,draft:{...job.draft!,instructions}});
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async args=>{
  if(args.route==="skill-authoring-save-package")throw new Error("connection lost before dispatch");
  if(args.route==="skill-authoring-save-recover")return fresh(second,"核实时的规则");
  return {valid:true};
 });
 try{
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  const tree=(current:AISkillAuthoringJob)=><QueryClientProvider client={client}><ChatSkillAuthoring scope={scope} authorizationKey="member" conversation={key} initialJob={current}/></QueryClientProvider>;
  const view=render(tree(job));
  fireEvent.change(screen.getByLabelText("正文"),{target:{value:"人工规则"}});
  await waitFor(()=>expect(screen.getByRole("button",{name:"保存到我的技能"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button",{name:"保存到我的技能"}));
  fireEvent.click(await screen.findByRole("button",{name:"核实原保存"}));
  await screen.findByRole("button",{name:"使用最新草稿并替换当前编辑"});
  const advanced=incoming==="newer canonical revision";
  if(advanced) await act(async()=>{view.rerender(tree(fresh(third,"最新规则")));});
  expect(screen.getByLabelText("正文")).toHaveValue("人工规则");
  fireEvent.click(screen.getByRole("button",{name:"使用最新草稿并替换当前编辑"}));
  if(!advanced) await act(async()=>{view.rerender(tree({...job,requirement:"原请求的更新投影"}));});
  expect(screen.getByLabelText("正文")).toHaveValue(advanced?"最新规则":"核实时的规则");
  await waitFor(()=>expect(screen.getByRole("button",{name:"保存到我的技能"})).toBeEnabled());
 }finally{request.mockReset().mockResolvedValue({valid:true});}
});

it.each(["committed", "usage_only"] as const)("shows the saved billing mode of a skill draft (%s)", (billing) => {
 const scope = {userId:"user", organizationId:"org"};
 const key = "11111111-1111-4111-8111-111111111111";
 const job: AISkillAuthoringJob = {
  key, generationKey:key, revision:key, state:"COMPLETE", requirement:"生成", billing,
  savePending:false, savedSkillId:null,
  draft:{name:"title", displayName:"标题", description:"整理", instructions:"原规则"},
 };
 const client = new QueryClient({defaultOptions:{queries:{retry:false}}});
 render(<QueryClientProvider client={client}>
  <ChatSkillAuthoring scope={scope} authorizationKey="member" conversation={key} initialJob={job} readOnly/>
 </QueryClientProvider>);
 const label = screen.queryByText("企业自有模型 · 硕米只记录用量");
 if (billing === "usage_only") expect(label).toBeVisible();
 else expect(label).not.toBeInTheDocument();
});

it.each([false, true])("allows a new explicit request after a failed independent generation (revision=%s)", async revise => {
 const scope={userId:"member",organizationId:"store"},conversation="71800231-9982-4f11-8123-45951e48dd04";
 const key="6ce6627e-b82c-4a3a-8fac-63d9e6bbca58";
 const selected={version:3,name:"创建技能",digest:"d".repeat(64),description:"创建文字技能"};
 const draft={name:"fixture",displayName:"原草稿",description:"整理商品",instructions:"已生成的原规则"};
 const completed:AISkillAuthoringJob={key,generationKey:key,revision:key,state:"COMPLETE",requirement:"生成初稿",billing:"committed",
  savePending:false,savedSkillId:null,purpose:"chat-text",draft};
 const starts:string[]=[];
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async args=>{
  if(args.route==="skill-authoring-list")return {drafts:revise?[completed]:[],next:""};
  if(args.route==="skill-authoring-catalog")return {skill:selected,ready:true};
  if(args.route==="skill-authoring-start" && args.key) {
   starts.push(args.key);
   const base=revise?completed:{...completed,key:args.key,revision:args.key};
   if(starts.length===1)return {...base,generationKey:args.key,state:"FAILED",billing:"released",draft:revise?draft:null};
   return {...base,generationKey:args.key,revision:args.key,draft:{...draft,instructions:"成功的新规则"}};
  }
  return {valid:true};
 });
 try {
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  render(<QueryClientProvider client={client}><GeneralSkillAuthoring scope={scope} memberId="member" authorizationKey="member"
   conversation={conversation} selected={selected} expectedVersion={null} expectedDigest={null} initialRequirement="编写整理规则" onClose={vi.fn()}/></QueryClientProvider>);
  if (revise) {
   fireEvent.click(await screen.findByRole("button",{name:"原草稿"}));
   fireEvent.change(screen.getByLabelText("正文"),{target:{value:"保留手工修改"}});
   fireEvent.change(screen.getByLabelText("让 Chat 修改"),{target:{value:"核对商品型号"}});
  }
  const button=()=>screen.getByRole("button",{name:revise?"生成修改":"生成草稿"});
  await waitFor(()=>expect(button()).toBeEnabled());
  fireEvent.click(button());
  await screen.findByText(/本次未能生成草稿/);
  if (revise) {
   expect(screen.getByLabelText("正文")).toHaveValue("保留手工修改");
   expect(screen.getByLabelText("让 Chat 修改")).toHaveValue("核对商品型号");
  } else {
   expect(screen.getByLabelText("技能需求")).toHaveValue("编写整理规则");
  }
  await waitFor(()=>expect(button()).toBeEnabled());
  fireEvent.click(button());
  await waitFor(()=>expect(screen.getByLabelText("正文")).toHaveValue("成功的新规则"));
  expect(starts).toHaveLength(2);
  expect(starts[0]).not.toBe(starts[1]);
 } finally {
  request.mockReset().mockResolvedValue({valid:true});
 }
});

it.each(["NOT_FOUND","FORBIDDEN","DEPENDENCY_UNAVAILABLE","wrong-key"])("does not treat %s as permission to start the retained generation",async failure=>{
 const slot="ai-workbench:skill-generation:"+JSON.stringify([titleScope.userId,titleScope.organizationId,"member",titleChat]);
 const saved=JSON.stringify({key:titleTurn,input:{skillVersion:3,skillDigest:skill.digest,requirement}});
 sessionStorage.setItem(slot,saved);
 let hidden=true;
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async args=>{
  if(args.route==="skill-authoring-list")return {drafts:[],next:""};
  if(args.route==="skill-authoring-recover-generation"){
   if(hidden&&failure!=="wrong-key")throw new AIWorkbenchError(failure);
   return {missing:true,generationKey:hidden?titleChild:titleTurn};
  }
  return {ready:false,skill:null};
 });
 try{
  render(<QueryClientProvider client={new QueryClient()}><GeneralSkillAuthoring scope={titleScope} memberId="member" authorizationKey="member"
   conversation={titleChat} expectedVersion={null} expectedDigest={null} initialRequirement="新的需求" onClose={vi.fn()}/></QueryClientProvider>);
  const check=await screen.findByRole("button",{name:"核实原生成请求"});
  for(const unavailable of [true,false,true]){
   hidden=unavailable;
   await act(async()=>fireEvent.click(check));
   expect(check).toBeEnabled();
   const resume=screen.queryByRole("button",{name:"继续原生成"});
   if(hidden)expect(resume).toBeNull();
   else expect(resume).toBeEnabled();
   expect(sessionStorage.getItem(slot)).toBe(saved);
  }
  const writes=request.mock.calls.filter(([args])=>args.method==="POST");
  expect(writes).toHaveLength(3);
  for(const [args] of writes){
   expect(args).toMatchObject({route:"skill-authoring-recover-generation",scope:titleScope,path:"chat/conversations/"+titleChat+"/skill-authoring/"+titleTurn+"/recover-generation"});
   expect(args.body).toBeUndefined();
  }
 }finally{sessionStorage.removeItem(slot)}
});

it("requires the checked permission and unchanged local input to continue a generation",async()=>{
 const slot="ai-workbench:skill-generation:"+JSON.stringify([titleScope.userId,titleScope.organizationId,"member",titleChat]);
 const input={skillVersion:3,skillDigest:skill.digest,requirement};
 sessionStorage.setItem(slot,JSON.stringify({key:titleTurn,input}));
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async args=>{
  if(args.route==="skill-authoring-list")return {drafts:[],next:""};
  if(args.route==="skill-authoring-recover-generation")return {missing:true,generationKey:titleTurn};
  return {ready:false,skill:null};
 });
 try{
  const client=new QueryClient();
  const editor=(authorizationKey:string)=><QueryClientProvider client={client}><GeneralSkillAuthoring scope={titleScope} memberId="member"
   authorizationKey={authorizationKey} conversation={titleChat} expectedVersion={null} expectedDigest={null} initialRequirement="" onClose={vi.fn()}/></QueryClientProvider>;
  const page=render(editor("before"));
  fireEvent.click(await screen.findByRole("button",{name:"核实原生成请求"}));
  await screen.findByRole("button",{name:"继续原生成"});
  page.rerender(editor("after"));
  expect(screen.queryByRole("button",{name:"继续原生成"})).toBeNull();
  fireEvent.click(await screen.findByRole("button",{name:"核实原生成请求"}));
  const resume=await screen.findByRole("button",{name:"继续原生成"});
  const changed=JSON.stringify({key:titleTurn,input:{...input,requirement:"另一份需求"}});
  sessionStorage.setItem(slot,changed);
  await act(async()=>fireEvent.click(resume));
  expect(screen.queryByRole("button",{name:"继续原生成"})).toBeNull();
  expect(request.mock.calls.some(([args])=>args.route==="skill-authoring-start")).toBe(false);
  expect(sessionStorage.getItem(slot)).toBe(changed);
 }finally{sessionStorage.removeItem(slot)}
});

it.each(["chat-text","product-title"])("cannot start %s from a history entry without a local request",async purpose=>{
 const job={...titleJob,...(purpose==="chat-text"?{purpose:"chat-text" as const}:{})};
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async args=>{
  if(args.route==="skill-authoring-list")return {drafts:[job],next:""};
  if(args.route==="skill-authoring-recover-generation")return {missing:true,generationKey:titleChild};
  return {ready:false,skill:null};
 });
 const props={scope:titleScope,conversation:titleChat,authorizationKey:"member"};
 render(<QueryClientProvider client={new QueryClient()}>{purpose==="chat-text"?
  <GeneralSkillAuthoring {...props} memberId="member" expectedVersion={null} expectedDigest={null} initialRequirement="" onClose={vi.fn()}/>:
  <ChatSkillAuthoring {...props}/>}</QueryClientProvider>);
 fireEvent.click(await screen.findByRole("button",{name:purpose==="chat-text"?"查看待核实的生成":"生成结果待核实"}));
 await act(async()=>fireEvent.click(screen.getByRole("button",{name:"核实原生成请求"})));
 expect(screen.getByRole("button",{name:"核实原生成请求"})).toBeEnabled();
 expect(screen.queryByRole("button",{name:"继续原生成"})).toBeNull();
 expect(request.mock.calls.filter(([args])=>args.method==="POST").map(([args])=>args.route)).toEqual(["skill-authoring-recover-generation"]);
});

it.each([[2,false],[2,true],[3,false],[3,true]] as const)("discloses the actual original creator v%s and revision=%s before continuing a missing generation",async(version,revise)=>{
 const storage="ai-workbench:skill-generation:"+JSON.stringify([titleScope.userId,titleScope.organizationId,"member",titleChat]);
 const input={skillVersion:version,skillDigest:"a".repeat(64),requirement:revise?"补充核对商品型号":"为商品编写处理规则",
  ...(revise?{root:titleChild,baseRevision:titleChat,snapshot:{displayName:"原草稿",name:"original",description:"核对信息",instructions:"保留手工修改",
   ...(version===2?{script:{description:"检查空格",source:"print('ok')"}}:{})}}:{})};
 sessionStorage.setItem(storage,JSON.stringify({key:titleTurn,input}));
 const current={version:version===2?3:2,name:"当前选择",digest:"b".repeat(64),description:"当前技能"};
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async args=>{
  if(args.route==="skill-authoring-list")return {drafts:[],next:""};
  if(args.route==="skill-authoring-catalog")return {skill:current,ready:true};
  if(args.route==="skill-authoring-recover-generation")return {missing:true,generationKey:titleTurn};
  if(args.route==="skill-authoring-start")throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  return {valid:true};
 });
 try{
  render(<QueryClientProvider client={new QueryClient()}><GeneralSkillAuthoring scope={titleScope} memberId="member" authorizationKey="member"
   conversation={titleChat} selected={current} expectedVersion={null} expectedDigest={null} initialRequirement="新的需求" onClose={vi.fn()}/></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button",{name:"核实原生成请求"}));
  const resume=await screen.findByRole("button",{name:"继续原生成"});
  expect(resume).toHaveAccessibleDescription(version===2?/商品标题技能/:/通用文字技能/);
  expect(resume).toHaveAccessibleDescription(revise?/修改.*原草稿/:/创建/);
  if(revise){
   if(version===2)expect(resume).toHaveAccessibleDescription(/Python/);
   else expect(resume).not.toHaveAccessibleDescription(/Python/);
   fireEvent.click(screen.getByText("查看将提交的原草稿"));
   expect(screen.getByText("保留手工修改")).toBeVisible();
   if(version===2)expect(screen.getByText("print('ok')")).toBeVisible();
  }
  expect(resume).toHaveAccessibleDescription(new RegExp("v"+version+".*"+input.requirement+".*首次.*扣点.*企业自有"));
  expect(request.mock.calls.some(([args])=>args.route==="skill-authoring-start")).toBe(false);
  await act(async()=>fireEvent.click(resume));
  const starts=request.mock.calls.filter(([args])=>args.route==="skill-authoring-start");
  expect(starts).toHaveLength(1);
  expect(starts[0][0]).toMatchObject({path:"chat/conversations/"+titleChat+"/skill-authoring/"+titleTurn+"/start",key:titleTurn,scope:titleScope});
  expect(starts[0][0].body).toEqual(input);
  expect(JSON.parse(sessionStorage.getItem(storage)!)).toEqual({key:titleTurn,input});
 }finally{sessionStorage.removeItem(storage)}
});

it("restores the submitted local edits when the original revision failed while the page was closed", async () => {
 const scope={userId:"member",organizationId:"store"},conversation="bc3fa5e8-1c73-4795-8626-1f875046e32a";
 const key="113af868-46dd-4e76-b981-99897177cc82",attempt="3185c862-de1d-4d03-8764-9e3c78a67821";
 const selected={version:3,name:"创建技能",digest:"d".repeat(64),description:"创建文字技能"};
 const root={name:"fixture",displayName:"原草稿",description:"整理商品",instructions:"已生成的原规则"};
 const storage="ai-workbench:skill-generation:"+JSON.stringify([scope.userId,scope.organizationId,"member",conversation]);
 const input={requirement:"核对商品型号",skillVersion:selected.version,skillDigest:selected.digest,root:key,baseRevision:key,
  snapshot:{...root,instructions:"保留提交前的手工修改"}};
 sessionStorage.setItem(storage,JSON.stringify({key:attempt,input}));
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async args=>{
  if(args.route==="skill-authoring-list")return {drafts:[],next:""};
  if(args.route==="skill-authoring-catalog")return {skill:selected,ready:true};
  if(args.route==="skill-authoring-recover-generation")return {key,generationKey:attempt,revision:key,state:"FAILED",
   requirement:input.requirement,billing:"released",savePending:false,savedSkillId:null,purpose:"chat-text",draft:root};
  return {valid:true};
 });
 try {
  const client=new QueryClient({defaultOptions:{queries:{retry:false}}});
  render(<QueryClientProvider client={client}><GeneralSkillAuthoring scope={scope} memberId="member" authorizationKey="member"
   conversation={conversation} selected={selected} expectedVersion={null} expectedDigest={null} initialRequirement="" onClose={vi.fn()}/></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button",{name:"核实原生成请求"}));
  await waitFor(()=>expect(screen.getByLabelText("正文")).toHaveValue("保留提交前的手工修改"));
  expect(screen.getByLabelText("让 Chat 修改")).toHaveValue("核对商品型号");
  expect(screen.getByRole("button",{name:"生成修改"})).toBeEnabled();
  expect(sessionStorage.getItem(storage)).toBeNull();
 } finally {
  sessionStorage.removeItem(storage);
  request.mockReset().mockResolvedValue({valid:true});
 }
});

it.each(["advanced", "saved"] as const)("keeps unapplied edits after the original draft is %s elsewhere", async changed => {
 const scope={userId:"member",organizationId:"store"},conversation="bc3fa5e8-1c73-4795-8626-1f875046e32a";
 const key="113af868-46dd-4e76-b981-99897177cc82",attempt="3185c862-de1d-4d03-8764-9e3c78a67821";
 const otherRevision="29719178-624a-4bca-a32a-9d39934daceae";
 const selected={version:3,name:"创建技能",digest:"d".repeat(64),description:"创建文字技能"};
 const current={name:"fixture",displayName:"当前草稿",description:"整理商品",instructions:"另一页面的正文"};
 const storage="ai-workbench:skill-generation:"+JSON.stringify([scope.userId,scope.organizationId,"member",conversation]);
 const input={requirement:"核对商品型号",skillVersion:selected.version,skillDigest:selected.digest,root:key,baseRevision:key,
  snapshot:{...current,instructions:"保留未经保存的编辑"}};
 sessionStorage.setItem(storage,JSON.stringify({key:attempt,input}));
 const request=vi.mocked(requestAIWorkbench);
 request.mockImplementation(async args=>{
  if(args.route==="skill-authoring-list")return {drafts:[],next:""};
  if(args.route==="skill-authoring-catalog")return {skill:selected,ready:true};
  if(args.route==="skill-authoring-recover-generation")return {
   key,generationKey:attempt,revision:changed==="advanced"?otherRevision:key,state:"FAILED",requirement:input.requirement,
   billing:"released",savePending:false,savedSkillId:changed==="saved"?otherRevision:null,purpose:"chat-text",draft:current,
  };
  return {valid:true};
 });
 const tree=()=> <QueryClientProvider client={new QueryClient({defaultOptions:{queries:{retry:false}}})}>
  <GeneralSkillAuthoring scope={scope} memberId="member" authorizationKey="member" conversation={conversation} selected={selected}
   expectedVersion={null} expectedDigest={null} initialRequirement="" onClose={vi.fn()}/>
 </QueryClientProvider>;
 try {
  const first=render(tree());
  fireEvent.click(await screen.findByRole("button",{name:"核实原生成请求"}));
  expect((await screen.findByLabelText<HTMLTextAreaElement>("未应用的编辑")).value).toContain("保留未经保存的编辑");
  expect(screen.queryByRole("button",{name:"生成修改"})).not.toBeInTheDocument();
  first.unmount();
  render(tree());
  expect((await screen.findByLabelText<HTMLTextAreaElement>("未应用的编辑")).value).toContain("保留未经保存的编辑");
  expect(request.mock.calls.filter(([args])=>args.route==="skill-authoring-recover-generation")).toHaveLength(1);
  expect(screen.queryByRole("button",{name:"保存并在 Chat 启用"})).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button",{name:"已取回编辑，清除这份副本"}));
  expect(sessionStorage.getItem(storage)).toBeNull();
 } finally {
  sessionStorage.removeItem(storage);
  request.mockReset().mockResolvedValue({valid:true});
 }
});
