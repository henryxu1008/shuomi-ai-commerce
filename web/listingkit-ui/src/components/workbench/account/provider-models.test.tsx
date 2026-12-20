import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {act,cleanup,render,screen,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {providerOperations,type ManagedConnection} from "@/lib/contracts/channel-credentials";
import {officialOpenAIModelServices} from "@/lib/contracts/official-openai-services";
import {DraftRegistration,ProviderTools} from "./provider-models";

const organizationId="shop-a",member="member-a",userId="operator",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",revision="2";
const model="gpt-5.4-mini-2026-03-17";
const connection:ManagedConnection={
 organizationId,connectionId,account:"default",channel:"openai-direct",provider:"openai",baseUrl:"https://api.openai.com/v1",region:"global",
 revision,enabled:true,keyPresent:true,models:[],
 registration:{template:"openai-mini-v1",name:"主账号",revision:"1",connectionId,organizationId},
};
const directoryTarget={connectionId,revision};
const props={
 scope:{organizationId,userId}, connection, member, disabled:false, compact:true,
 operations:{directoryTarget,directoryTemplates:[]},registered:[{name:model,state:"可选用"}],
};
const platformOwner="platform-model-channel-owner";
const platformConnection={...connection,organizationId:platformOwner,
 registration:{...connection.registration!,organizationId:platformOwner}};
const inline={scope:props.scope,member,operations:props.operations,registered:props.registered};
const reply=(status:string,models?:string[],extra={})=>Response.json({
 organizationId,memberId:member,actorId:userId,expectedRevision:revision,connectionId,
 result:{status,checkedAt:"2026-12-16T09:00:00Z",models}, ...extra,
});
beforeEach(()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}});
});
afterEach(()=>{cleanup();vi.unstubAllGlobals();sessionStorage.clear();localStorage.clear()});

it.each(["platform","enterprise"] as const)("offers a new image model once with both abilities and its unit price for %s",async owner=>{
 const user=userEvent.setup(),register=vi.fn().mockResolvedValue({revision:"r2"});
 const fetch=vi.fn().mockResolvedValue(reply("listed",[],{result:{status:"listed",checkedAt:new Date().toISOString(),
  models:[{model:"future-image",abilities:["generation","editing"],imageMicros:120000},{model:"future-vision",abilities:["vision","text"]}]}}));
 vi.stubGlobal("fetch",fetch);
 render(<DraftRegistration dynamic disabled={false} connection={owner==="platform"?platformConnection:connection}
  revision="NONE" existing={[]} textDirectory={{...inline,owner}} register={register} refresh={vi.fn()} close={vi.fn()}/>);
 await user.click(screen.getByRole("button",{name:"从提供方加载"}));
 await user.selectOptions(await screen.findByRole("combobox",{name:"筛选服务类型"}),"editing");
 expect(screen.getByText(/¥0\.12.*张/)).toBeVisible();
 expect(screen.queryByText("future-vision")).toBeNull();
 await user.click(screen.getByRole("button",{name:"选择型号 future-image"}));
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 expect(register).toHaveBeenCalledExactlyOnceWith("future-image","NONE");
 expect(fetch).toHaveBeenCalledTimes(1);
});

it.each(["platform","enterprise"] as const)("shows three USD token rates for %s image models without a per-image price",async owner=>{
 const user=userEvent.setup(),register=vi.fn().mockResolvedValue({revision:"r2"});
 const imageTokens={textInput:1250000,imageInput:5000000,imageOutput:20000000};
 const fetch=vi.fn().mockResolvedValue(reply("listed",[],{result:{status:"listed",checkedAt:new Date().toISOString(),
  models:[{model:"official-image",abilities:["generation","editing"],imageTokens}]}}));
 vi.stubGlobal("fetch",fetch);
 render(<DraftRegistration dynamic disabled={false} connection={owner==="platform"?platformConnection:connection}
  revision="NONE" existing={[]} textDirectory={{...inline,owner}} register={register} refresh={vi.fn()} close={vi.fn()}/>);
 await user.click(screen.getByRole("button",{name:"从提供方加载"}));
 const row=await screen.findByRole("listitem");
 expect(row).toHaveTextContent(/每百万 token.*文字输入 US\$1\.25.*图片输入 US\$5.*图片输出 US\$20/);
 expect(row).not.toHaveTextContent(/\/ 张|暂无公开参考价/);
 await user.click(screen.getByRole("button",{name:"选择型号 official-image"}));
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 expect(register).toHaveBeenCalledExactlyOnceWith("official-image","NONE");
 expect(fetch).toHaveBeenCalledTimes(1);
});

it("documents exact models only, including case, and never infers capability from a prefix",()=>{
 expect(officialOpenAIModelServices(model)).toEqual(["text","vision"]);
 for(const name of [model.toUpperCase(),"gpt-image-fiction","gpt-5.4-mini-extra","gpt-6.3-astra:custom","toString"])
  expect(officialOpenAIModelServices(name)).toEqual([]);
 expect(officialOpenAIModelServices("gpt-6.3-astra")).toEqual(["text","vision","audioInput"]);
 expect(officialOpenAIModelServices("gpt-4o-mini-tts")).toEqual(["speech"]);
 expect(officialOpenAIModelServices("gpt-image-2.6-flare")).toEqual(["images"]);
 expect(officialOpenAIModelServices("text-embedding-3-small")).toEqual(["embeddings"]);
});
it("needs one exact saved official channel and revision, not a template or credentials alone",async()=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const user=userEvent.setup();
 expect(providerOperations.safeParse({directoryTemplates:[],directoryTarget:{connectionId,revision:"0"}}).success).toBe(false);
 const {rerender}=render(<ProviderTools {...props} operations={{directoryTemplates:["openai-mini-v1"]}}/>);
 expect(screen.queryByText("获取型号")).toBeNull();
 await user.click(screen.getByRole("button",{name:"服务类型"}));
 expect(screen.getByRole("link",{name:/官方说明/})).toHaveAttribute("href","https://developers.openai.com/api/docs/models/all");
 expect(screen.getByText(/当前渠道尚未开放/)).toBeInTheDocument();
 for(const changes of [
  {operations:null},{member:""},{operations:{...props.operations,directoryTarget:{...directoryTarget,revision:"3"}}},
  {operations:{...props.operations,directoryTarget:{...directoryTarget,connectionId:"uc-00000000-0000-8000-8000-000000000000"}}},
  {connection:{...connection,enabled:false}},{connection:{...connection,keyPresent:false}},
  {connection:{...connection,baseUrl:"https://service.invalid/v1"}},{connection:{...connection,channel:"openai-compatible"}},
  {scope:{...props.scope,organizationId:"other"}},{platform:true},
 ]){
  rerender(<ProviderTools {...props} {...changes}/>);
  expect(screen.queryByText("获取型号")).toBeNull();
 }
 expect(fetch).not.toHaveBeenCalled();
});

it("shows only this account's public models, combines local filters and resets at close",async()=>{
 const user=userEvent.setup(),fetch=vi.fn().mockResolvedValueOnce(reply("listed",["gpt-5.3-codex","gpt-image-2.6-flare",model]));
 vi.stubGlobal("fetch",fetch);
 const root=render(<ProviderTools {...props}/>);
 expect(fetch).not.toHaveBeenCalled();
 const trigger=screen.getByRole("button",{name:"获取型号"});
 await user.click(trigger);
 const panel=within(await screen.findByRole("dialog"));
 expect(await panel.findByText(model)).toBeVisible();
 expect(panel.getByText("可选用")).toBeVisible();
 expect(panel.getByText(/硕米在此渠道仅支持配置/)).toHaveTextContent(model);
 expect(panel.getAllByRole("listitem")[0]).toHaveTextContent(model);
 expect(panel.getAllByText("未登记")).toHaveLength(2);
 expect(panel.getByText("gpt-5.3-codex")).toBeVisible();
 expect(panel.getByText("类型未确认",{selector:"span"})).toBeVisible();
 await user.selectOptions(panel.getByRole("combobox",{name:"筛选服务类型"}),"unknown");
 expect(panel.queryByText(model)).toBeNull();
 await user.type(panel.getByRole("searchbox"),"missing");
 await user.click(panel.getByRole("button",{name:"清空筛选"}));
 expect(panel.getByText(model)).toBeVisible();
 expect(fetch).toHaveBeenCalledTimes(1);
 expect(fetch.mock.calls[0][0]).toBe("/api/model-route-pricing/managed-channels/"+connectionId+"/model-directory");
 expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({expectedMemberId:member,expectedRevision:revision});
 expect(fetch.mock.calls[0][1].cache).toBe("no-store");
 expect(JSON.stringify([localStorage,sessionStorage])).not.toContain("gpt-5.3-codex");
 await user.click(panel.getByRole("button",{name:/^关闭/}));
 expect(trigger).toHaveFocus();
 expect(screen.queryByText("gpt-5.3-codex")).toBeNull();
 root.unmount();
});

it("aborts in-flight reads and never displays old results under a changed identity, role or key",async()=>{
 const user=userEvent.setup();
 for(const changed of [{member:"new"},{scope:{...props.scope,userId:"new"}},{operations:null},{disabled:true},
 {scope:{...props.scope,organizationId:"other"}},{connection:{...connection,revision:"3"}}]){
  const pending=Promise.withResolvers<Response>();
  const fetch=vi.fn().mockImplementation(()=>pending.promise);vi.stubGlobal("fetch",fetch);
  const {rerender,unmount}=render(<ProviderTools {...props}/>);
  await user.click(screen.getByRole("button",{name:"获取型号"}));
  expect(screen.getByRole("dialog")).toHaveTextContent(/正在读取/);
  rerender(<ProviderTools {...props} {...changed}/>);
  expect(fetch.mock.calls[0][1].signal.aborted).toBe(true);
  await act(async()=>pending.resolve(reply("listed",["gpt-6-astra"])));
  expect(screen.queryByText("gpt-6-astra")).toBeNull();
  expect(screen.queryByRole("dialog")).toBeNull();
  unmount();
 }
});

it.each([
 ["empty",/没有可展示的公开型号/],["denied",/没有.*目录.*权限/],
 ["timeout",/读取超时/],["throttled",/稍后再试/],["unavailable",/暂时无法/],
 ["unconfirmed",/无法确认/],
] as const)("handles %s without silently retrying or offering writes",async(status,notice)=>{
 const user=userEvent.setup(),fetch=vi.fn().mockResolvedValueOnce(reply(status));
 vi.stubGlobal("fetch",fetch);
 render(<ProviderTools {...props}/>);
 await user.click(screen.getByRole("button",{name:"获取型号"}));
 const panel=within(await screen.findByRole("dialog"));
 expect(await panel.findByText(notice)).toBeVisible();
 expect(fetch).toHaveBeenCalledTimes(1);
 expect(panel.queryByRole("checkbox")).toBeNull();
});
it("does not show stale results after a refresh loses authority",async()=>{
 const user=userEvent.setup(),fetch=vi.fn().mockResolvedValueOnce(reply("listed",["gpt-6.2-sol"])).mockResolvedValueOnce(Response.json({code:"FORBIDDEN"},{status:403}));
 vi.stubGlobal("fetch",fetch);
 render(<ProviderTools {...props}/>);
 await user.click(screen.getByRole("button",{name:"获取型号"}));
 await screen.findByText("gpt-6.2-sol");
 await user.click(screen.getByRole("button",{name:"刷新型号"}));
 expect(await screen.findByRole("alert")).toHaveTextContent("权限");
 expect(screen.queryByText("gpt-6.2-sol")).toBeNull();
 expect(screen.queryByRole("button",{name:"刷新型号"})).toBeNull();
});

it.each([false,true])("registers only confirmed OpenAI text entries, excluding image models (unified %s)",async unified=>{
 const user=userEvent.setup(),register=vi.fn(),pending=Promise.withResolvers<Response>();
 const fetch=vi.fn().mockImplementation(()=>pending.promise);
 vi.stubGlobal("fetch",fetch);
 const none=vi.fn();
 render(<DraftRegistration dynamic disabled={false} connection={platformConnection} revision="NONE" existing={[]}
  reservedModel={model} directory={inline} textDirectory={unified?inline:undefined} register={register} refresh={none} close={none}/>);
 const picker=within(screen.getByRole("region",{name:"从提供方选型号"}));
 expect(screen.queryByRole("textbox")).toBeNull();
 expect(fetch).not.toHaveBeenCalled();
 const submit=screen.getByRole("button",{name:"添加型号"});
 expect(submit).toBeDisabled();
 await user.click(picker.getByRole("button",{name:"从提供方加载"}));
 expect(picker.getByRole("button",{name:"正在加载…"})).toBeDisabled();
 await user.click(picker.getByRole("button",{name:"正在加载…"}));
 expect(fetch).toHaveBeenCalledTimes(1);
 expect(fetch.mock.calls[0][0]).toBe("/api/model-route-pricing/platform-channels/"+connectionId+(unified?"/text-directory":"/model-directory"));
 expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({expectedMemberId:member,expectedRevision:revision});
 const models=[model,"gpt-4.1-2025-04-14","gpt-5.3-codex","gpt-image-2.6-flare"];
 await act(async()=>pending.resolve(unified?reply("listed",[],{result:{status:"listed",checkedAt:new Date().toISOString(),models:models.map(model=>({model}))}}):reply("listed",models)));
 expect(picker.getByRole("combobox",{name:"筛选服务类型"})).toBeVisible();
 expect(picker.queryByRole("button",{name:"选择型号 "+model})).toBeNull();
 expect(picker.queryByRole("button",{name:"选择型号 gpt-image-2.6-flare"})).toBeNull();
 await user.click(picker.getByRole("button",{name:"选择型号 gpt-4.1-2025-04-14"}));
 await user.click(picker.getByRole("button",{name:"选择型号 gpt-5.3-codex"}));
 await user.click(screen.getByRole("button",{name:"移除型号 gpt-4.1-2025-04-14"}));
 expect(picker.getAllByText("已选")).toHaveLength(1);
 expect(register).not.toHaveBeenCalled();
 register.mockResolvedValue({revision:"r1"});
 await user.click(submit);
 expect(register).toHaveBeenCalledExactlyOnceWith("gpt-5.3-codex","NONE");
 expect(fetch).toHaveBeenCalledTimes(1);
 expect(JSON.stringify([localStorage,sessionStorage])).not.toContain("gpt-5.3-codex");
});

it("shows stale, disabled, and another account's grant as different inline states with no query",async()=>{
 const user=userEvent.setup(),fetch=vi.fn(),none=vi.fn();
 vi.stubGlobal("fetch",fetch);
 const options=[
  {connection:platformConnection,operations:{directoryTemplates:[],directoryNeedsMaintenance:directoryTarget},message:"密钥已更新"},
  {connection:{...platformConnection,enabled:false},operations:inline.operations,message:"渠道已停用"},
  {connection:platformConnection,operations:{directoryTemplates:[],directoryTarget:{connectionId:"uc-00000000-0000-8000-8000-000000000000",revision}},message:"尚未开放型号查询"},
 ];
 for(const {connection,operations,message} of options){
  const made=render(<DraftRegistration dynamic disabled={false} connection={connection} revision="NONE" existing={[]}
   directory={{...inline,operations}} register={none} refresh={none} close={none}/>);
  const area=within(screen.getByRole("region",{name:"从提供方选型号"}));
  expect(area.getByRole("status")).toHaveTextContent(message);
  await user.click(area.getByRole("button",{name:"从提供方加载"}));
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(screen.getByRole("button",{name:"添加型号"})).toBeDisabled();
  expect(area.queryByRole("list")).toBeNull();
  made.unmount();
 }
 expect(fetch).not.toHaveBeenCalled();
});
it("discards and aborts a pending directory response instead of carrying it to a different platform account",async()=>{
 const user=userEvent.setup(),pending=Promise.withResolvers<Response>();
 const fetch=vi.fn().mockImplementation(()=>pending.promise);
 vi.stubGlobal("fetch",fetch);
 const both={...inline,compact:true,disabled:false,platform:true,mode:"picker" as const,onChooseModel:vi.fn()};
 const {rerender}=render(<ProviderTools {...both} connection={platformConnection}/>);
 await user.click(screen.getByRole("button",{name:"从提供方加载"}));
 const id="uc-00000000-0000-8000-8000-000000000000";
 rerender(<ProviderTools {...both} connection={{...platformConnection,connectionId:id,registration:{...platformConnection.registration,connectionId:id}}}/>);
 expect(fetch.mock.calls[0][1].signal.aborted).toBe(true);
 await act(async()=>pending.resolve(reply("listed",["gpt-4.1-2025-04-14"])));
 expect(screen.queryByText("gpt-4.1-2025-04-14")).toBeNull();
 expect(screen.getByRole("status")).toHaveTextContent("尚未开放型号查询");
 await user.click(screen.getByRole("button",{name:"从提供方加载"}));
 expect(fetch).toHaveBeenCalledTimes(1);
});

it("searches the entire large text directory locally without rendering thousands of rows or reading again",async()=>{
 const user=userEvent.setup();
 const models=Array.from({length:4096},(_,i)=>({model:"Text-"+i+"z".repeat(110),rate:{currency:"USD",inputText:123456,outputText:654321}}));
 const read=vi.fn(async()=>reply("listed",[],{result:{status:"listed",checkedAt:new Date().toISOString(),models}}));
 vi.stubGlobal("fetch",read);
 render(<DraftRegistration connection={platformConnection} revision="NONE" existing={[]} disabled={false} dynamic
  consumeDirectoryRequest={vi.fn()} textDirectory={inline} register={vi.fn()} refresh={vi.fn()} close={vi.fn()}/>);
 const picker=within(await screen.findByRole("region",{name:"从提供方选型号"}));
 await picker.findByRole("button",{name:"选择型号 "+models[0].model});
 expect(picker.getAllByRole("listitem").length).toBeLessThan(4096);
 await user.type(picker.getByRole("searchbox"),"Text-4095");
 await user.click(picker.getByRole("button",{name:"选择型号 "+models.at(-1)!.model}));
 expect(screen.getByRole("button",{name:"添加型号"})).toBeEnabled();
 expect(read).toHaveBeenCalledOnce();
});

it.each([true,false])("keeps exact Bailian selections across pages and commits once (unified directory %s)",async unified=>{
 const user=userEvent.setup(),register=vi.fn().mockResolvedValueOnce({revision:"draft-1"}).mockResolvedValueOnce({revision:"draft-2"});
 const read=vi.fn(async (_url:string,init:RequestInit)=>{
  const {page}=JSON.parse(String(init.body));
  const model=page===1?"Candidate-A":"candidate-a";
  return Response.json({organizationId,memberId:member,actorId:userId,expectedRevision:revision,connectionId,
   result:{status:"listed",page,hasMore:page===1,...unified?{checkedAt:new Date().toISOString(),models:[{model}]}:{models:[model]}}});
 });
 vi.stubGlobal("fetch",read);
 const account:ManagedConnection={...platformConnection,provider:"bailian",channel:"platform-bailian-text-setup-v1",
  region:"cn-beijing",baseUrl:"https://test-workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
  registration:{...platformConnection.registration!,name:"已有百炼",template:"platform-bailian-text-setup-v1"}};
 const requested=vi.fn();
 render(<DraftRegistration connection={account} revision="NONE" existing={[]} disabled={false} dynamic bailianDraft
  consumeDirectoryRequest={requested} bailianDirectory={{scope:props.scope,member}} register={register}
  textDirectory={unified?{scope:props.scope,member,registered:[]}:undefined}
  refresh={vi.fn().mockResolvedValue(undefined)} close={vi.fn()}/>);
 await user.click(await screen.findByRole("button",{name:"选择型号 Candidate-A"}));
 await user.click(screen.getByRole("button",{name:"下一页"}));
 await user.click(await screen.findByRole("button",{name:"选择型号 candidate-a"}));
 expect(read.mock.calls.map(([url,init])=>[url.split("/").at(-1),JSON.parse(String(init.body)).page])).toEqual(
  [1,2].map(page=>[unified?"text-directory":"bailian-model-directory",page]));
 expect(requested).toHaveBeenCalledOnce();
 expect(read).toHaveBeenCalledTimes(2);
 expect(register).not.toHaveBeenCalled();
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 expect(register.mock.calls).toEqual([["Candidate-A","NONE"],["candidate-a","draft-1"]]);
});

it.each([
 ["permission-denied","当前密钥没有读取百炼目录的权限。"],
 ["authentication-rejected","百炼未接受当前密钥。"],
] as const)("removes earlier Bailian candidates after a business-level %s response without a manual bypass",async(status,notice)=>{
 const fixture=(page:number,answer:string,models:string[],hasMore:boolean)=>Response.json({
  organizationId,memberId:member,actorId:userId,expectedRevision:revision,connectionId,
  result:{status:answer,page,hasMore,models},
 }); // Deliberately HTTP 200 for both catalog success and the provider's refusal.
 const read=vi.fn().mockResolvedValueOnce(fixture(1,"listed",["workspace-old-candidate"],true))
  .mockResolvedValueOnce(fixture(2,status,[],false));
 vi.stubGlobal("fetch",read);
 const user=userEvent.setup();
 const account:ManagedConnection={...platformConnection,provider:"bailian",channel:"platform-bailian-text-setup-v1",
  region:"cn-beijing",baseUrl:"https://test-workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
  registration:{...platformConnection.registration!,name:"已有百炼",template:"platform-bailian-text-setup-v1"}};
 const register=vi.fn().mockResolvedValue({revision:"draft-1"});
 render(<DraftRegistration connection={account} revision="NONE" existing={[]} disabled={false} dynamic bailianDraft
  bailianDirectory={{scope:props.scope,member}} register={register} refresh={vi.fn().mockResolvedValue(undefined)} close={vi.fn()}/>);
 expect(screen.queryByRole("textbox")).toBeNull();
 await user.click(screen.getByRole("button",{name:"从百炼加载"}));
 await user.click(await screen.findByRole("button",{name:"选择型号 workspace-old-candidate"}));
 expect(screen.getByRole("button",{name:"添加型号"})).toBeEnabled();
 await user.click(screen.getByRole("button",{name:"下一页"}));
 expect(await screen.findByText(notice)).toBeVisible();
 expect(screen.queryByRole("button",{name:"选择型号 workspace-old-candidate"})).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"下一页"})).not.toBeInTheDocument();
 expect(screen.queryByRole("textbox")).toBeNull();
 expect(screen.getByRole("button",{name:"添加型号"})).toBeDisabled();
 expect(register).not.toHaveBeenCalled();
 expect(read.mock.calls.map(([,options])=>JSON.parse(options.body).page)).toEqual([1,2]);
});

it.each(["platform","enterprise"] as const)("shows per-operation image prices on the %s directory",async owner=>{
 const user=userEvent.setup(),register=vi.fn().mockResolvedValue({revision:"r2"});
 const imagePrices=[{currency:"CNY",ability:"generation",imageMicros:100000},{currency:"CNY",ability:"editing",imageMicros:130000,inputImage:20000}];
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(reply("listed",[],{result:{status:"listed",checkedAt:new Date().toISOString(),
  models:[{model:"new-image-model",abilities:["generation","editing"],imagePrices}]}})));
 render(<DraftRegistration dynamic disabled={false} connection={owner==="platform"?platformConnection:connection}
  revision="NONE" existing={[]} textDirectory={{...inline,owner}} register={register} refresh={vi.fn()} close={vi.fn()}/>);
 await user.click(screen.getByRole("button",{name:"从提供方加载"}));
 const row=await screen.findByRole("listitem");
 expect(row).toHaveTextContent(/图片生成.*¥0\.1.*图片编辑.*¥0\.13.*原图.*¥0\.02/);
 expect(row).not.toHaveTextContent("暂无公开参考价");
 await user.selectOptions(screen.getByRole("combobox",{name:"筛选服务类型"}),"editing");
 const edited=screen.getByRole("listitem");
 expect(edited).toHaveTextContent(/图片编辑.*¥0\.13/);
 expect(edited).not.toHaveTextContent("¥0.1 / 张");
 await user.click(screen.getByRole("button",{name:"选择型号 new-image-model"}));
 await user.click(screen.getByRole("button",{name:"添加型号"}));
 expect(register).toHaveBeenCalledExactlyOnceWith("new-image-model","NONE");
});

it("shows a missing rate when the selected capability has no matching price in the directory",async()=>{
 const user=userEvent.setup();
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(reply("listed",[],{result:{status:"listed",checkedAt:new Date().toISOString(),
  models:[{model:"future-mixed",abilities:["text","generation","editing"],
   rate:{currency:"CNY",inputText:1200000,outputText:7000000},imagePrices:[{currency:"CNY",ability:"generation",imageMicros:100000}]}]}})));
 render(<DraftRegistration dynamic disabled={false} connection={platformConnection}
  revision="NONE" existing={[]} textDirectory={inline} register={vi.fn()} refresh={vi.fn()} close={vi.fn()}/>);
 await user.click(screen.getByRole("button",{name:"从提供方加载"}));
 await user.selectOptions(await screen.findByRole("combobox",{name:"筛选服务类型"}),"editing");
 const item=screen.getByRole("listitem");
 expect(item).toHaveTextContent("暂无公开参考价");
 expect(item).not.toHaveTextContent(/百万 token|¥0\.1/);
});

it.each([true,false])("uses the scoped account check for Bailian without fetching a directory (%s)",async platform=>{
 const owner=platform?platformOwner:organizationId;
 const target={...connection,provider:"bailian",organizationId:owner,registration:{...connection.registration!,organizationId:owner,
  template:platform?"platform-bailian-text-setup-v1" as const:"enterprise-bailian-beijing-catalog-v1" as const}};
 const fetch=vi.fn(async()=>reply("metadata-only"));
 vi.stubGlobal("fetch",fetch);
 render(<ProviderTools {...props} platform={platform} mode={platform?"toolbar-check":"account-check"} connection={target}/>);
 const button=screen.getByRole("button",{name:platform?"核对连接设置":"配置检查"});
 expect(button).toBeEnabled();
 expect(fetch).not.toHaveBeenCalled();
 await userEvent.setup().click(button);
 expect(await screen.findByText(/已核对启用状态/)).toBeVisible();
 expect(fetch).toHaveBeenCalledExactlyOnceWith("/api/model-route-pricing/"+(platform?"platform-channels":"managed-channels")+"/"+connectionId+"/configuration-check",expect.objectContaining({method:"POST",body:JSON.stringify({expectedMemberId:member,expectedRevision:revision})}));
});
