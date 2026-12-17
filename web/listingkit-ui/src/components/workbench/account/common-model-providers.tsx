import {Button} from "@/components/ui/button";
import styles from "./model-route-pricing.module.css";

const providers = [
  {id:"openai", name:"OpenAI", docs:"https://platform.openai.com/docs/overview"},
  {id:"bailian", name:"阿里云百炼（千问）", docs:"https://help.aliyun.com/zh/model-studio/compatibility-of-openai-with-dashscope"},
  {id:"deepseek", name:"DeepSeek", docs:"https://api-docs.deepseek.com/"},
  {id:"anthropic", name:"Anthropic（Claude）", docs:"https://platform.claude.com/docs/en/api/overview"},
  {id:"gemini", name:"Google（Gemini）", docs:"https://ai.google.dev/gemini-api/docs/openai"},
  {id:"ark", name:"火山方舟（豆包）", docs:"https://docs.volcengine.com/docs/ark/ai-tools-other-tools"},
  {id:"moonshot", name:"月之暗面（Kimi）", docs:"https://platform.moonshot.cn/docs/guide/start-using-kimi-api"},
  {id:"zhipu", name:"智谱（GLM）", docs:"https://docs.bigmodel.cn/"},
  {id:"minimax", name:"MiniMax", docs:"https://platform.minimax.io/docs/api-reference/text-chat"},
  {id:"siliconflow", name:"硅基流动", docs:"https://docs.siliconflow.cn/"},
  {id:"openrouter", name:"OpenRouter", docs:"https://openrouter.ai/developers"},
] as const;

export function CommonModelProviders({chooseOpenAI, chooseBailian}: {chooseOpenAI: () => void; chooseBailian?: () => void}) {
  return <details className={styles.help}>
    <summary>查看常用模型提供商</summary>
    <p>只有上方列出的选项可以配置。其余提供商暂未接入，请勿填写这些服务的密钥。</p>
    <ul>
      {providers.map(({id, name, docs}) => {
        const choose = id === "openai" ? chooseOpenAI : id === "bailian" ? chooseBailian : undefined;
        return <li key={id}>
          {name} · {choose ? "可在上方选择" : "此处暂不可配置"} ·{" "}
          {choose && <Button type="button" variant="ghost" onClick={choose} aria-label={"选用" + name + "模板"}>选用模板</Button>}{" "}
          <a href={docs} target="_blank" rel="noreferrer" aria-label={name + "官方说明"}>官方说明</a>
        </li>;
      })}
    </ul>
  </details>;
}
