import {managedChannels} from "@/lib/contracts/managed-model-channels";
import {afterEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,waitFor,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {ProviderAccountSummary} from "./common-model-providers";
import {ManagedModelChannels} from "./managed-model-channels";
import {EnterpriseBailianDraftEditor} from "./enterprise-bailian-draft-editor";

afterEach(()=>{
 cleanup();
 sessionStorage.clear();
 vi.unstubAllGlobals();
});

it("recovers an added channel by the original receipt without sending its Key again",async()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true;}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false;}});
 const organizationId="org-a",userId="operator",memberId="member-a";
 const connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1";
 const template="openai-mini-v1";
 const registration={organizationId,connectionId,template,name:"官方渠道",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",
  revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://api.openai.com/v1",registration};
 let requestKey="",committed=false;
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method==="POST"){
   requestKey=new Headers(init.headers).get("Idempotency-Key")??"";
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:memberId,input:{template,name:"官方渠道",apiKey:"synthetic-private-key"}});
   committed=true;
   throw new Error("fixture lost acknowledgement");
  }
  if(url.endsWith("/receipts/"+requestKey)){
   return Response.json({actorId:userId,memberId,organizationId,requestKey,result:{connection,registration}});
  }
  return Response.json({organizationId,channels:committed?[connection]:[],bindings:[],bindingTemplates:[],
   canSave:true,canRename:true,canAttach:true,modelQueryTargets:null});
 });
 vi.stubGlobal("fetch",fetch);
 const client=new QueryClient();
 const user=userEvent.setup();
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={{organizationId,userId}} memberId={memberId}
  blocked={false} onSaved={()=>client.invalidateQueries({queryKey:["model-services"]})} onCredentials={vi.fn()}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加提供方"}));
 expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
 expect(screen.getByRole("button",{name:/DeepSeek/})).toBeDisabled();
 expect(screen.getByRole("button",{name:/GRSai/})).toBeDisabled();
 await user.click(screen.getByRole("button",{name:"自定义"}));
 expect(screen.queryByRole("button",{name:/OpenAI 官方/})).not.toBeInTheDocument();
 await user.type(screen.getByRole("searchbox",{name:"搜索提供方"}),"no-such-model");
 await user.click(screen.getByRole("button",{name:"清空筛选"}));
 await user.type(screen.getByRole("searchbox",{name:"搜索提供方"}),"GPT-5.4");
 await user.click(screen.getByRole("button",{name:/OpenAI 兼容接口/}));
 await user.type(screen.getByLabelText("服务基础地址"),"https://models.example.com/v1");
 await user.type(screen.getByLabelText("服务密钥"),"different-provider-key");
 await user.click(screen.getByRole("button",{name:"重新选择提供方"}));
 expect(screen.getByRole("searchbox",{name:"搜索提供方"})).toHaveValue("GPT-5.4");
 await user.click(screen.getByRole("button",{name:/OpenAI 官方/}));
 expect(screen.getByLabelText("服务密钥")).toHaveValue("");
 expect(screen.getByLabelText("服务地址")).toHaveAttribute("readonly");
 expect(screen.getByLabelText("渠道名称")).toHaveValue("OpenAI 官方");
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(0);
 await user.clear(screen.getByLabelText("渠道名称"));
 await user.type(screen.getByLabelText("渠道名称"),"官方渠道");
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-private-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 await waitFor(()=>expect(screen.getByLabelText("服务密钥")).toHaveValue(""));
 await screen.findByRole("alert");
 const saved=JSON.stringify({...sessionStorage});
 expect(saved).toContain(requestKey);
 expect(saved).not.toContain("synthetic-private-key");
 expect(saved).not.toContain("apiKey");
 await user.click(screen.getByRole("button",{name:"取消"}));
 await user.click(screen.getByRole("button",{name:"查询本次结果"}));
 expect(await screen.findByRole("heading",{name:"官方渠道"})).toBeVisible();
 expect(screen.getByText("配置用途")).toHaveAttribute("aria-current","step");
 const status=within(screen.getByRole("heading",{name:"账号已保存"}).parentElement!);
 expect(status.getByText(/尚未关联型号/)).toBeVisible();
 expect(status.getByText("当前企业的文本用途配置暂不支持关联此型号，不需要更换密钥。")).toBeVisible();
 expect(status.queryByRole("button",{name:"关联文本模型"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
 await user.click(screen.getByRole("button",{name:"返回渠道列表"}));
 expect(screen.getByRole("button",{name:"官方渠道"})).toBeVisible();
 client.clear();
});

it("keeps account discovery read-only; the existing business action still attaches only the approved model",async()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true;}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false;}});
 const organizationId="org-a",userId="operator",memberId="member-a",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const template="openai-mini-v1",model="gpt-5.4-mini-2026-03-17";
 const registration={organizationId,connectionId,template,name:"测试直连",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",
  revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://api.openai.com/v1",registration};
 const calls:string[]=[];
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method==="POST"){
   calls.push(url);
   if(url.endsWith("/models")){
    expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:memberId,input:{action:"attach",expectedRevision:"1"}});
    return Response.json({organizationId,actorId:userId,memberId,requestKey:new Headers(init.headers).get("Idempotency-Key"),
     result:{organizationId,connectionId,bindingId:"um-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",template,enabled:true}});
   }
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:memberId,expectedRevision:"1"});
   return Response.json({organizationId,actorId:userId,memberId,connectionId,expectedRevision:"1",
    result:{status:"partial",models:[model,"gpt-5.3-codex"],checkedAt:new Date().toISOString()}});
  }
  return Response.json({organizationId,channels:[connection],bindings:[],bindingTemplates:[template],canSave:true,canRename:true,canAttach:true,modelQueryTargets:[],providerOperations:{directoryTemplates:[],directoryTarget:{connectionId,revision:"1"}}});
 });
 vi.stubGlobal("fetch",fetch);
 const client=new QueryClient(),user=userEvent.setup();
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={{organizationId,userId}} memberId={memberId} testMemberId={memberId}
  blocked={false} onSaved={async()=>{}} onCredentials={()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"测试直连"}));expect(calls).toHaveLength(0);
 await user.click(screen.getByRole("button",{name:"获取型号"}));
 const dialog=within(await screen.findByRole("dialog"));
 expect(await dialog.findByText(model)).toBeVisible();
 expect(dialog.getByText("gpt-5.3-codex")).toBeVisible();
 expect(dialog.queryByRole("checkbox")).toBeNull();
 expect(dialog.queryByRole("button",{name:/添加|登记|关联/})).toBeNull();
 await user.selectOptions(dialog.getByRole("combobox",{name:"筛选服务类型"}),"vision");
 expect(dialog.queryByText("gpt-5.3-codex")).toBeNull();
 await user.type(dialog.getByRole("searchbox"),"mini");
 expect(dialog.getByText(model)).toBeVisible();
 await user.keyboard("{Escape}");
 if(screen.queryByRole("dialog"))await user.click(dialog.getByRole("button",{name:/^关闭/}));
 expect(calls.map(call=>call.split("/").at(-1))).toEqual(["model-directory"]);
 await user.click(screen.getByRole("button",{name:"关联文本模型"}));
 expect(await screen.findByText("模型配置已保存。")).toBeVisible();
 expect(calls.map(call=>call.split("/").at(-1))).toEqual(["model-directory","models"]);client.clear();
});

it("creates an enterprise Beijing Bailian account as a separate disabled model-draft owner without auto-loading its catalog",async()=>{
 const organizationId="org-a",userId="operator",memberId="member-a";
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1", template="enterprise-bailian-beijing-catalog-v1";
 const workspace="llm-fixturebeijing",name="北京自有百炼";
 const registration={organizationId,connectionId,template,name,revision:"1"};
 const connection={organizationId,connectionId,provider:"bailian",channel:template,region:"cn-beijing",account:"default",
  revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://"+workspace+".cn-beijing.maas.aliyuncs.com/api/v1",registration};
 let saved=false;
 const fetch=vi.fn(async(url:string,init?:RequestInit)=>{
  if(init?.method==="POST"){
   expect(url).toMatch(/managed-channels\/create$/);
   expect(JSON.parse(String(init.body))).toEqual({expectedMemberId:memberId,input:{template,name,workspace,apiKey:"synthetic-enterprise-key"}});
   saved=true;
   return Response.json({actorId:userId,memberId,organizationId,requestKey:new Headers(init.headers).get("Idempotency-Key"),result:{registration,connection}});
  }
  return Response.json({organizationId,channels:saved?[connection]:[],bindings:[],bindingTemplates:[],canSave:true,canRename:true,canAttach:false,
   modelQueryTargets:null,bailianAccountAvailable:true,bailianDirectoryTargets:saved?[{connectionId,revision:"1"}]:[],
   bailianDrafts:saved?{[connectionId]:{revision:"NONE",models:[],canRegister:true}}:{}});
 });
 vi.stubGlobal("fetch",fetch);
 const client=new QueryClient(),user=userEvent.setup();
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={{organizationId,userId}} memberId={memberId} testMemberId={memberId}
  blocked={false} onSaved={()=>client.invalidateQueries({queryKey:["model-services"]})} onCredentials={vi.fn()}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加提供方"}));
 await user.click(screen.getByRole("button",{name:/Qwen4-Max/}));
 await user.clear(screen.getByLabelText("渠道名称"));
 await user.type(screen.getByLabelText("渠道名称"),name);
 await user.type(screen.getByLabelText("北京业务空间 ID"),workspace);
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-enterprise-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 await screen.findByRole("heading",{name});
 const status=within(screen.getByRole("heading",{name:"账号已保存"}).parentElement!);
 expect(status.getByText("尚未登记型号。")).toBeVisible();
 expect(status.getByRole("button",{name:"从百炼加载型号"})).toBeVisible();
 expect(screen.queryByRole("button",{name:"保存型号草稿"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.filter(([,init])=>init?.method==="POST")).toHaveLength(1);
 expect(fetch.mock.calls.some(([path])=>path.includes("bailian-model-directory"))).toBe(false);
 expect(JSON.stringify({...sessionStorage})).not.toContain("synthetic-enterprise-key");
 client.clear();
});

it("only accepts an exact enterprise Bailian directory choice and supports retry",async()=>{
 const user=userEvent.setup(),save=vi.fn();
 const scope={organizationId:"org-a",userId:"operator"},memberId="member-a",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const props={scope,connectionId,memberId,credentialRevision:"1",disabled:false,accountSaved:true,
  draft:{revision:"NONE",models:[],canRegister:true},save};
 const read=vi.fn().mockResolvedValueOnce(Response.json({}, {status:503})).mockResolvedValueOnce(Response.json({
  organizationId:scope.organizationId,actorId:scope.userId,memberId,connectionId,expectedRevision:"1",
  result:{page:1,status:"listed",models:["Qwen-Fixture"],hasMore:false}}));
 vi.stubGlobal("fetch",read);
 const {rerender}=render(<EnterpriseBailianDraftEditor {...props} directory={false}/>);
 expect(screen.queryByRole("button",{name:"添加型号"})).toBeNull();
 rerender(<EnterpriseBailianDraftEditor {...props} directory/>);
 const load=screen.getByRole("button",{name:"从百炼加载型号"});
 await user.click(load);
 expect(await screen.findByRole("alert")).not.toHaveTextContent("手填");
 expect(screen.queryByRole("button",{name:"手动填写型号"})).toBeNull();
 await user.click(load);
 await user.click(await screen.findByRole("button",{name:"Qwen-Fixture"}));
 expect(screen.queryByRole("textbox")).toBeNull();
 expect(save).not.toHaveBeenCalled();
 await user.click(screen.getByRole("button",{name:"保存型号草稿"}));
 expect(save).toHaveBeenCalledExactlyOnceWith("Qwen-Fixture","NONE");
});

it("explains when text-model association is not provided by the environment",async()=>{
 const organizationId="org-a",userId="operator",memberId="member-a",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const template="openai-mini-v1",registration={organizationId,connectionId,template,name:"仅保存账号",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",
  revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://api.openai.com/v1",registration};
 const fetch=vi.fn<(url:string,init?:RequestInit)=>Promise<Response>>(async()=>Response.json({organizationId,channels:[connection],bindings:[],
  bindingTemplates:[],canSave:true,canRename:true,canAttach:false,modelQueryTargets:[]}));
 vi.stubGlobal("fetch",fetch);
 const client=new QueryClient(),user=userEvent.setup();
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={{organizationId,userId}} memberId={memberId}
  blocked={false} onSaved={async()=>{}} onCredentials={()=>{}}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"仅保存账号"}));
 const status=within(screen.getByRole("region",{name:"账号已保存"}));
 expect(status.getByText("当前环境未提供文本模型关联。")).toBeVisible();
 expect(status.queryByRole("button",{name:"关联文本模型"})).not.toBeInTheDocument();
 expect(fetch.mock.calls.every(([,init])=>init?.method!=="POST")).toBe(true);
 client.clear();
});

it("offers only the enabled GRSai region and accepts global image candidates separately from the domestic channel",async()=>{
 const organizationId="org-a",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const global={connectionId,organizationId,provider:"grsai",channel:"grsai-product-image",region:"global",baseUrl:"https://grsaiapi.com",
  account:"default",revision:"1",keyPresent:true,enabled:true,models:[],
  registration:{organizationId,connectionId,template:"grsai-product-image-v1",name:"GRSai 全球",revision:"1"}};
 const list={organizationId,channels:[],bindings:[],bindingTemplates:[],canSave:true,canRename:true,canAttach:false,
  modelQueryTargets:null,grsaiGlobalImageRegistration:true};
 const textProviders={[connectionId]:{currency:"CNY",maxCostMicros:70000,revision:"NONE",canRegister:true,models:[]}};
 const parsed=managedChannels.parse({...list,channels:[global],textProviders});
 const summary=render(<ProviderAccountSummary channel={parsed.channels[0]} textProvider={parsed.textProviders?.[connectionId]}/>);
 expect(screen.getByText(/已添加.*按能力/)).toBeVisible();
 expect(screen.queryByText(/测试通过 0/)).toBeNull();
 summary.unmount();
 expect(managedChannels.safeParse({...list,channels:[{...global,region:"cn",baseUrl:"https://grsai.dakka.com.cn"}],textProviders}).success).toBe(false);
 vi.stubGlobal("fetch",vi.fn(async()=>Response.json(list)));
 const client=new QueryClient(),user=userEvent.setup();
 render(<QueryClientProvider client={client}><ManagedModelChannels scope={{organizationId,userId:"operator"}} memberId="member-a"
  blocked={false} onSaved={vi.fn()} onCredentials={vi.fn()}/></QueryClientProvider>);
 await user.click(await screen.findByRole("button",{name:"添加提供方"}));
 await user.click(screen.getByRole("button",{name:/GRSai/}));
 expect(screen.getByText(/全球 · grsaiapi\.com/)).toBeVisible();
 expect(screen.queryByText(/中国大陆 · grsai/)).toBeNull();
 client.clear();
});
