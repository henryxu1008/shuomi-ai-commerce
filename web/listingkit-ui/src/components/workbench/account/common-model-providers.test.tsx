import {afterEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {AddProvider} from "./common-model-providers";

afterEach(cleanup);

const gemini={template:"google-gemini-content-v1",baseUrl:"https://generativelanguage.googleapis.com"} as const;
const callbacks=()=>({onCancel:vi.fn(),onSave:vi.fn(),onReselect:vi.fn()});

it.each([{platform:true as const,presets:[gemini]},{organization:"验收企业",presets:[gemini]}])(
 "uses the same public capability list on the catalog and on the setup step (%j)",
 async(options)=>{
  const user=userEvent.setup(), events=callbacks();
  render(<AddProvider options={options} disabled={false} busy={false} feedback={null} {...events}/>);
  const card=screen.getByRole("button",{name:/Google Gemini/});
  const capabilities=["文本生成","看图理解","图片生成与编辑","视频理解","视频生成","音频理解","实时语音","文档理解","联网搜索"];
  for(const type of capabilities)expect(within(card).getByText(type,{exact:true})).toBeVisible();
  await user.click(within(screen.getByRole("group",{name:"按公开能力筛选"})).getByRole("button",{name:"图片生成与编辑"}));
  expect(card).toBeVisible();
  expect(screen.queryByRole("button",{name:/OpenAI 兼容接口/})).not.toBeInTheDocument();
  await user.type(screen.getByRole("searchbox",{name:"搜索提供方"}),"商品生图");
  expect(card).toBeVisible();
  await user.click(card);
  await user.click(screen.getByText("查看提供方公开能力",{exact:true}));
  const summary=screen.getByLabelText("提供方服务类型");
  for(const type of capabilities)expect(within(summary).getByText(type,{exact:true})).toBeVisible();
  expect(screen.getByLabelText("服务密钥")).toHaveValue("");
  expect(events.onSave).not.toHaveBeenCalled();
 },
);

it("shows and filters documented capabilities even when adding is not allowed",async()=>{
 const user=userEvent.setup(),events=callbacks();
 render(<AddProvider options={{organization:"验收企业"}} disabled={false} busy={false} feedback={null} {...events}/>);
 expect(screen.getByRole("button",{name:/Google Gemini/}).closest("details")).not.toHaveAttribute("open");
 await user.click(within(screen.getByRole("group",{name:"按公开能力筛选"})).getByRole("button",{name:"联网搜索"}));
 const card=screen.getByRole("button",{name:/Google Gemini/});
 expect(card).toBeDisabled();
 expect(within(card).getByText("联网搜索",{exact:true})).toBeVisible();
 expect(within(card).getByText("当前无法添加")).toBeVisible();
 expect(screen.queryByRole("button",{name:/Anthropic/})).not.toBeInTheDocument();
 await user.click(card);
 expect(screen.queryByLabelText("服务密钥")).not.toBeInTheDocument();
 expect(events.onSave).not.toHaveBeenCalled();
});

it("adds one generic OpenAI official platform account, preserving the real credential contract",async()=>{
 const user=userEvent.setup(), events=callbacks();
 render(<AddProvider options={{platform:true}} disabled={false} busy={false} feedback={null} {...events}/>);
 const cards=screen.getAllByRole("button",{name:/^OpenAI 官方/});
 expect(cards).toHaveLength(1);
 expect(cards[0]).not.toHaveTextContent(/Mini|Sol|GPT-6\.2/i);
 expect(within(cards[0]).getByText(/从目录添加型号/)).toBeVisible();
 await user.click(cards[0]);
 expect(screen.getByLabelText("渠道名称")).toHaveValue("OpenAI 官方");
 expect(events.onSave).not.toHaveBeenCalled();
 await user.type(screen.getByLabelText("服务密钥"),"synthetic-key");
 await user.click(screen.getByRole("button",{name:"保存并继续"}));
 expect(events.onSave).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({template:"openai-mini-v1",name:"OpenAI 官方"}));
});

it("does not resurrect fixed Sol enrollment on an old setup bookmark or silently change its credential owner",()=>{
 const events=callbacks();
 render(<AddProvider options={{platform:true}} selectedProvider={{template:"openai-responses-v1",set:vi.fn()}} disabled={false} busy={false} feedback={null} {...events}/>);
 expect(screen.getByRole("alert")).toHaveTextContent("当前已无法添加刚才选择的提供方");
 expect(screen.queryByLabelText("服务密钥")).toBeNull();
 expect(events.onSave).not.toHaveBeenCalled();
});

it.each([
 {options:{platform:true as const,setup:["platform-bailian-text-setup-v1" as const]},label:"北京业务空间地址",hint:/完整 HTTPS 服务地址/},
 {options:{organization:"验收企业",bailian:true},label:"北京业务空间 ID",hint:/不要填写服务地址/},
])("describes the Bailian field before any validation error: $label",async({options,label,hint})=>{
 const user=userEvent.setup(), events=callbacks();
 render(<AddProvider options={options} disabled={false} busy={false} feedback={null} {...events}/>);
 await user.click(screen.getByRole("button",{name:/^阿里云百炼/}));
 const input=screen.getByRole("textbox",{name:label});
 expect(input).toHaveAccessibleDescription(hint);
 expect(screen.queryByRole("alert")).not.toBeInTheDocument();
 expect(events.onSave).not.toHaveBeenCalled();
});

it("shows every OpenAI public capability in the compact platform catalog without joining account flows",async()=>{
 const user=userEvent.setup(),events=callbacks();
 render(<AddProvider options={{platform:true}} disabled={false} busy={false} feedback={null} {...events}/>);
 const account=screen.getByRole("button",{name:/^OpenAI 官方 使用官方账号/});
 expect(Array.from(account.querySelectorAll("[data-provider-capability]"),n=>n.textContent)).toEqual([
  "文本生成","看图理解","图片生成与编辑","实时语音","音频输入","语音对话","语音合成","语音转文字","语音翻译","向量检索","内容审核",
 ]);
 expect(screen.getByText(/不代表硕米已接入或已对企业开放/)).toBeVisible();
 expect(screen.getByRole("list",{name:"添加进度"}).querySelector("[aria-current=step]")).toHaveTextContent("选择提供方");
 await user.click(screen.getByRole("button",{name:"返回提供方账号"}));
 expect(events.onCancel).toHaveBeenCalledOnce();
 expect(events.onSave).not.toHaveBeenCalled();
});

it.each([true,false])("uses a generic official account and explains compatible registration according to owner (%s)",async platform=>{
 const user=userEvent.setup(),events=callbacks();
 render(<AddProvider options={platform?{platform:true}:{organization:"验收企业"}} disabled={false} busy={false} feedback={null} {...events}/>);
 await user.type(screen.getByRole("searchbox",{name:"搜索提供方"}),"GPT-5.4");
 const card=screen.getByRole("button",{name:/^OpenAI 官方 使用官方账号/});
 expect(screen.getAllByRole("button",{name:/^OpenAI 官方/})).toHaveLength(1);
 expect(card).not.toHaveTextContent(/mini|Sol|GPT-6\.2|仅支持/i);
 await user.click(screen.getByRole("button",{name:/OpenAI 兼容接口/}));
 expect(screen.queryByText(/当前仅支持/)).not.toBeInTheDocument();
 if(platform)expect(screen.getByText(/平台兼容账号.*已核准/)).toBeVisible();
 else expect(screen.getByText(/获准.*普通聊天.*无型号列表.*手填/)).toBeVisible();
 expect(events.onSave).not.toHaveBeenCalled();
});
