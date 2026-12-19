import type {ManagedConnection} from "./channel-credentials";
import {documentedOpenAIServiceTypes,officialOpenAIModelsURL,publicOpenAIServiceLabels} from "./official-openai-services";

export type ProviderServices={name:string;source:string;types:readonly string[]};
type Template=NonNullable<ManagedConnection["registration"]>["template"];

// Examples from each provider's own service guide, checked 2026-12-16.
// No account-specific metadata, activation flags or model identifiers here.
const openAI:ProviderServices={name:"OpenAI",source:officialOpenAIModelsURL,types:documentedOpenAIServiceTypes.map(type=>publicOpenAIServiceLabels[type])};
const bailian:ProviderServices={name:"阿里云百炼",source:"https://help.aliyun.com/zh/model-studio/models",
 types:["文本生成","看图理解","图片生成","视频生成","语音转文字","语音合成"]};
const grsai:ProviderServices={name:"GRSai",source:"https://grsai.com/zh/announcements",types:["文本生成","图片生成","视频生成"]};

const services:Record<Template,ProviderServices|undefined>={
 "openai-mini-v1":openAI,
 "openai-responses-v1":openAI,
 "openai-compatible-mini-v1":undefined,
 "bailian-responses-v1":bailian,
 "enterprise-bailian-beijing-catalog-v1":bailian,
 "platform-bailian-text-setup-v1":bailian,
 "grsai-product-image-v1":grsai,
 "platform-grsai-product-image-v1":grsai,
 "grsai-responses-v1":grsai,
 "platform-grsai-text-setup-v1":grsai,
 "toapis-product-image-v1":{name:"ToAPIs",source:"https://docs.toapis.com/docs/zh/quickstart",types:["文本生成","图片生成","视频生成"]},
 "anthropic-official-messages-v1":{name:"Anthropic",source:"https://platform.claude.com/docs/en/models/overview",types:["文本生成","看图理解"]},
 "ark-beijing-chat-v1":{name:"火山方舟",source:"https://console.volcengine.com/ark/region%3Acn-beijing/model?view=CARD_VIEW",
  types:["文本生成","看图理解","图片生成","视频生成","实时语音","语音合成"]},
 "deepseek-official-chat-v1":{name:"DeepSeek",source:"https://api-docs.deepseek.com/zh-cn/guides/build_a_chatbot/",
  types:["文本生成","联网搜索","文件解析"]},
 "google-gemini-content-v1":{name:"Google Gemini",source:"https://ai.google.dev/gemini-api/docs",types:["文本生成","看图理解","图片生成与编辑","视频理解","视频生成","音频理解","实时语音","文档理解","联网搜索"]},
 "minimax-cn-chat-v1":{name:"MiniMax",source:"https://platform.minimax.cn/docs/guides/models-intro",types:["文本生成","图片生成","视频生成","语音合成"]},
 "moonshot-cn-chat-v1":{name:"月之暗面",source:"https://www.kimi.com/ai-models/kimi-k2-5",types:["文本生成","看图理解","视频理解"]},
 "openrouter-chat-v1":{name:"OpenRouter",source:"https://openrouter.ai/discover",
  types:["文本生成","看图理解","图片生成与编辑","视频生成","语音转文字","语音合成","向量检索"]},
 "siliconflow-cn-chat-v1":{name:"硅基流动",source:"https://docs.siliconflow.cn/docs/userguide/introduction",
  types:["文本生成","图片生成","视频生成","语音转文字","语音合成","向量检索"]},
 "zhipu-cn-chat-v1":{name:"智谱",source:"https://docs.bigmodel.cn/cn/guide/start/model-overview",
  types:["文本生成","看图理解","图片生成","视频生成","语音转文字","语音合成","向量检索"]},
};

export function documentedProviderServices(template?:string){
 return template&&Object.hasOwn(services,template)?services[template as Template]:undefined;
}
