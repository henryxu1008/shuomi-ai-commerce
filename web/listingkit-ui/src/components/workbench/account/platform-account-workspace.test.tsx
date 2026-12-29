import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type {ComponentProps} from "react";
import {PlatformAccountWorkspace} from "./platform-account-workspace";
import {PlatformProviderAccounts} from "./platform-provider-accounts";

afterEach(cleanup);
beforeEach(()=>{
 Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true;}});
 Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false;}});
});

function props(overrides:Partial<ComponentProps<typeof PlatformAccountWorkspace>>={}):ComponentProps<typeof PlatformAccountWorkspace>{
 const account={id:"account-a",label:"测试账号",template:"platform-bailian-text-setup-v1",enabled:true,hasKey:true};
 return {channels:[account],current:account,models:[],busy:false,directory:null,accountCheck:null,accountManagement:{canWrite:true},
  canVerify:false,canConfigure:false,headingRef:()=>{},onSelectModel:()=>{},renderPrice:()=>null,onSwitch:()=>{},
  storageOnly:true,setup:true,detail:true,firstUse:{directoryAvailable:false},...overrides};
}

it.each([[false,"添加型号"],[true,"从提供方加载型号"]] as const)(
 "advertises one next action for a saved account depending on directory entitlement: %j",async(directoryAvailable,label)=>{
  const user=userEvent.setup(),onAdd=vi.fn();
  render(<PlatformAccountWorkspace {...props({onAdd,firstUse:{directoryAvailable}})}/>);
  const summary=within(screen.getByRole("region",{name:"账号已保存"}));
  expect(summary.getByText("尚未添加型号")).toBeVisible();
  expect(summary.getByText("尚未向企业开放")).toBeVisible();
  expect(screen.getAllByRole("button",{name:/^(添加型号|从提供方加载型号)$/})).toHaveLength(1);
  expect(onAdd).not.toHaveBeenCalled();
  await user.click(summary.getByRole("button",{name:label}));
  expect(onAdd).toHaveBeenCalledOnce();
});

it("returns to account management without opening a modal and preserves the model list category",async()=>{
 const onAccountList=vi.fn();
 render(<PlatformAccountWorkspace {...props({onAccountList,category:"generation"})}/>);
 expect(screen.getByRole("link",{name:"返回型号列表"})).toHaveAttribute("href","/workbench/account/organization/platform-models?serviceType=generation");
 await userEvent.click(screen.getByRole("button",{name:"返回提供方账号"}));
 expect(onAccountList).toHaveBeenCalledOnce();
});

it("uses a single full detail for one model and a selector for two models",async()=>{
 const alpha={name:"alpha",verified:true,hasPrice:true,count:1};
 const config=props({models:[alpha],onSelectModel:vi.fn()});
 const view=render(<PlatformAccountWorkspace {...config}/>);
 expect(screen.getByRole("heading",{name:"alpha"})).toBeVisible();
 expect(screen.queryByRole("group",{name:"已添加的型号"})).toBeNull();
 view.rerender(<PlatformAccountWorkspace {...config} models={[alpha,{...alpha,name:"beta"}]}/>);
 const list=within(screen.getByRole("group",{name:"已添加的型号"}));
 expect(list.getByRole("button",{name:/alpha/})).toHaveAttribute("aria-pressed","true");
 await userEvent.click(list.getByRole("button",{name:/beta/}));
 expect(config.onSelectModel).toHaveBeenCalledWith("beta");
 expect(screen.getByRole("searchbox",{name:"查找已添加模型"})).toBeVisible();
});

it("keeps the selected model and its controls when filtering or clearing the added list",async()=>{
 const user=userEvent.setup(),choose=vi.fn();
 const alpha={name:"alpha",verified:true,hasPrice:true,count:1},beta={...alpha,name:"beta"};
 const models=[alpha,beta,...["gamma","delta","epsilon"].map(name=>({...alpha,name}))];
 render(<PlatformAccountWorkspace {...props({models,selectedModel:"beta",onSelectModel:choose})}/>);
 const search=screen.getByRole("searchbox",{name:"查找已添加模型"});
 await user.type(search,"ALP");
 expect(screen.queryByRole("button",{name:/beta/})).not.toBeInTheDocument();
 expect(screen.getByRole("button",{name:/alpha/})).toBeVisible();
 await user.type(search,"nonmatch");
 expect(screen.getByText("没有匹配的型号。")).toBeVisible();
 expect(screen.getByRole("heading",{name:"beta"})).toBeVisible();
 await user.click(screen.getByRole("button",{name:"清空型号搜索"}));
 expect(search).toHaveFocus();
 expect(screen.getByRole("button",{name:/beta/})).toHaveAttribute("aria-pressed","true");
 expect(choose).not.toHaveBeenCalled();
});

it("keeps a multi-ability model in both platform categories and selects only a matching detail",()=>{
 const account={verified:false,hasPrice:false,count:0};
 const models=[{...account,name:"future-text",abilities:["text"]},{...account,name:"future-art",abilities:["generation","editing"]},
  {...account,name:"future-other",abilities:[]}];
 const configure=props({models,selectedModel:"future-text",onCategoryChange:vi.fn()});
 const view=render(<PlatformAccountWorkspace {...configure} category="editing"/>);
 const list=within(screen.getByRole("group",{name:"已添加的型号"}));
 expect(list.getAllByRole("button")).toHaveLength(1);
 expect(list.getByRole("button",{name:/future-art/})).toHaveAttribute("aria-pressed","true");
 expect(screen.getByRole("heading",{name:"future-art"})).toBeVisible();
 view.rerender(<PlatformAccountWorkspace {...configure} category="generation"/>);
 expect(list.getByRole("button",{name:/future-art/})).toBeVisible();
 view.rerender(<PlatformAccountWorkspace {...configure} category="vision"/>);
 expect(list.queryAllByRole("button")).toHaveLength(0);
 expect(screen.queryByRole("heading",{name:/future-/})).toBeNull();
 view.rerender(<PlatformAccountWorkspace {...configure} category="unknown"/>);
 expect(list.getByRole("button",{name:/future-other/})).toBeVisible();
});

it("only defaults to a visible result when search and category change together",async()=>{
 const user=userEvent.setup();
 const models=["alpha","beta","gamma","delta","epsilon"].map(name=>({name,verified:false,hasPrice:false,count:0,abilities:["generation","editing"]}));
 const configure=props({models,onCategoryChange:vi.fn()});
 const view=render(<PlatformAccountWorkspace {...configure} category="generation"/>);
 const input=screen.getByRole("searchbox",{name:"查找已添加模型"});
 await user.type(input,"beta");
 view.rerender(<PlatformAccountWorkspace {...configure} category="editing"/>);
 expect(screen.getByRole("heading",{name:"beta"})).toBeVisible();
 await user.type(input,"zzz");
 expect(screen.queryByRole("heading",{name:/alpha|beta/})).toBeNull();
 expect(screen.getByText("没有匹配的型号。")).toBeVisible();
});

it("combines category and model search on the same registered platform model",async()=>{
 const user=userEvent.setup();
 const account={id:"a",name:"甲",accessibleName:"甲",channel:"one",enabled:true,hasKey:true,imageService:false};
 render(<PlatformProviderAccounts channels={[
  {...account,models:[{name:"future-text",abilities:["text"]},{name:"future-art",abilities:["editing","generation"]}]},
  {...account,id:"b",name:"乙",accessibleName:"乙",models:[{name:"future-text",abilities:["text"]}]},
 ]} category="editing" onCategoryChange={vi.fn()} busy={false} addDisabled headingRef={()=>{}} onSelect={vi.fn()} searchAccount={{description:"未启用"}}/>);
 expect(screen.getByRole("button",{name:"查看 甲"})).toHaveTextContent("future-art");
 expect(screen.queryByRole("button",{name:"查看 乙"})).toBeNull();
 await user.type(screen.getByRole("searchbox",{name:"搜索平台账号"}),"future-text");
 expect(screen.queryByRole("button",{name:"查看 甲"})).toBeNull();
});

it("does not advertise registration for an unsupported or disabled account",()=>{
 const current={id:"account-a",label:"测试账号",template:"platform-bailian-text-setup-v1",enabled:true,hasKey:true};
 const {rerender}=render(<PlatformAccountWorkspace {...props()}/>);
 const summary=within(screen.getByRole("region",{name:"账号已保存"}));
 expect(summary.getByText("当前账号不能添加型号；请核对渠道权限。")).toBeVisible();
 expect(summary.queryByRole("button")).not.toBeInTheDocument();
 rerender(<PlatformAccountWorkspace {...props({current:{...current,enabled:false}})}/>);
 expect(screen.queryByRole("region",{name:"账号已保存"})).not.toBeInTheDocument();
});

it("does not present a draft as usable or enable a hidden configure action",()=>{
 const onConfigure=vi.fn(),model={name:"qwen-test",verified:false,hasPrice:false,count:0,draftOnly:true,bailianDraft:true} as const;
 render(<PlatformAccountWorkspace {...props({models:[model],onConfigure})}/>);
 const summary=within(screen.getByRole("region",{name:"账号已保存"}));
 expect(summary.getByText("qwen-test · 已登记，未核验")).toBeVisible();
 expect(summary.getByText("尚未向企业开放")).toBeVisible();
 expect(summary.queryByRole("button")).not.toBeInTheDocument();
 expect(onConfigure).not.toHaveBeenCalled();
});

it("opens a useful, exact-model diagnostic even without a permissible live test",async()=>{
 const selection={name:"gpt-5.6-sol",verified:false,hasPrice:false,count:0};
 const check=vi.fn<NonNullable<Parameters<typeof PlatformAccountWorkspace>[0]["renderLocalModelCheck"]>>(()=> <p>仅检查本地配置，不调用提供方</p>);
 const user=userEvent.setup();
 render(<PlatformAccountWorkspace {...props({models:[selection],renderLocalModelCheck:check})}/>);
 const trigger=screen.getByRole("button",{name:"测试模型"});
 await user.click(trigger);
 expect(check.mock.calls[0]?.[0]).toEqual(selection);
 const dialog=screen.getByRole("dialog",{name:"测试模型 · gpt-5.6-sol"});
 expect(within(dialog).getByText("仅检查本地配置，不调用提供方")).toBeVisible();
 await user.click(within(dialog).getByRole("button",{name:"关闭测试模型 · gpt-5.6-sol"}));
 expect(trigger).toHaveFocus();
});

it("pins the formal verification controls to one model on the account",async()=>{
 const user=userEvent.setup(), verified={name:"qwen-approved",verified:false,hasPrice:false,count:0,verify:true}, other={...verified,name:"qwen-other"};
 const probe=<p>精确型号真实测试入口</p>;
 const check=vi.fn<NonNullable<Parameters<typeof PlatformAccountWorkspace>[0]["renderLocalModelCheck"]>>((_row,actions)=><p>{actions.hasProbeEntry?"有独立测试入口":"没有调用验证"}</p>);
 const options=props({canConfigure:true,verification:probe,verificationModel:verified.name,models:[verified,other],renderLocalModelCheck:check});
 const {rerender}=render(<PlatformAccountWorkspace {...options} selectedModel={other.name}/>);
 const trigger=screen.getByRole("button",{name:"测试模型"});
 await user.click(trigger);
 expect(screen.getByText("没有调用验证")).toBeVisible();
 expect(screen.queryByText("精确型号真实测试入口")).not.toBeInTheDocument();
 await user.click(screen.getByRole("button",{name:"关闭测试模型 · qwen-other"}));
 rerender(<PlatformAccountWorkspace {...options} selectedModel={verified.name}/>);
 await user.click(trigger);
 expect(screen.getByText("有独立测试入口")).toBeVisible();
 expect(screen.getByText("精确型号真实测试入口")).toBeVisible();
});

it("keeps verified business evidence separate from the current test availability",()=>{
 const selection={name:"gpt-6.2-sol",verified:true,hasPrice:true,count:0};
 render(<PlatformAccountWorkspace {...props({
  models:[selection],renderTestStatus:()=> <span>Responses 文本：缺少有效测试授权或服务商费率。</span>,
 })}/>);
 expect(screen.getByText("业务用途已核验")).toBeVisible();
 expect(screen.getByRole("button",{name:"测试模型"})).toHaveAccessibleDescription("Responses 文本：缺少有效测试授权或服务商费率。");
});
