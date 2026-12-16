import type { z } from "zod";
import Link from "next/link";
import { PencilLine } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { modelChannelLabel, type ModelOption, type routeCurrent } from "@/lib/contracts/model-route-pricing";
import type { ModelServiceCategory } from "@/lib/contracts/model-services-navigation";
import styles from "./model-route-pricing.module.css";

const labels = {
  text: "企业默认文本模型",
  multimodal: "图片分析模型",
  "image-generation": "图片生成模型",
};
const categoryOrder = ["text", "multimodal", "image-generation"] as const;
const priceReasons = new Set(["OFFICIAL_PRICE_MISSING", "PRICE_OR_FX_NOT_APPLICABLE", "PRICE_APPLICABILITY_MISSING"]);

type ChatStatus = "checking" | "unknown" | "closed" | "AVAILABLE" | "NEEDS_CONFIGURATION" | "UNAVAILABLE";
type Props = {
  current?: z.infer<typeof routeCurrent>;
  checking: boolean;
  chat: ChatStatus;
  credentials: boolean;
  platformPricesHref?: string;
  disabled: boolean;
  onSelectModel: (category: ModelServiceCategory) => void;
  onCredentials: (model: ModelOption) => void;
  onRefresh: () => void;
  compact?: boolean;
};

function modelStatus(model: ModelOption | undefined, status: Props["current"], checking: boolean) {
  if (checking) return "正在检查";
  if (status?.status === "UNCONFIGURED") return "尚未发布模型";
  if (!model) return status?.revision?.payload.sharedModels?.schemaVersion===2 && status.preview ? "尚未选择" : "模型配置暂时无法确认";
  if (model.ready) return "模型配置符合条件";
  if (model.reason === "OFFICIAL_PRICE_MISSING") return "缺少适用参考价";
  if (model.reason && priceReasons.has(model.reason)) return "参考价或汇率暂不适用";
  if (model.reason === "CREDENTIAL_NOT_ADMITTED") return "渠道暂不可用，请核对渠道配置";
  if (model.reason === "PROTOCOL_AND_COST_BOUND_MISSING") return "还不能生成图片，请先设置图片服务";
  return "暂不能使用，请查看原因";
}

const chatLabels: Record<ChatStatus, string> = {
  checking: "正在检查",
  unknown: "暂时无法确认对话助手能否使用",
  closed: "当前企业暂未开放 Chat",
  AVAILABLE: "对话助手已选好模型",
  NEEDS_CONFIGURATION: "对话助手需要先选模型",
  UNAVAILABLE: "对话助手暂不可用",
};

export function ModelServicesOverview({ current, checking, chat, credentials, platformPricesHref, disabled, onSelectModel, onCredentials, onRefresh, compact=false }: Props) {
  const rows = categoryOrder.map(category => {
    const model = current?.preview?.models.find(option => option.category === category);
    const qualification = modelStatus(model, current, checking);
    const ready = qualification === "模型配置符合条件";
    return { category, model, qualification, ready };
  });
  if(compact)return <div className={styles.prototypeDefaults}>{rows.map(({category,model,qualification})=>
    <button className={styles.prototypeDefaultCard} type="button" key={category} aria-label={"修改"+labels[category]} disabled={disabled||checking}
     onClick={()=>model?.reason==="CREDENTIAL_NOT_ADMITTED"&&credentials?onCredentials(model):onSelectModel(category)}>
     <span>企业默认 · {category==="text"?"文本模型":category==="multimodal"?"图片理解":"图片生成"}<PencilLine size={15} aria-hidden="true"/></span>
     <strong>{model&&model.model!=="UNKNOWN"?model.model:qualification}</strong>
     {model&&<small>{modelChannelLabel(model.channel,model.channelName)+(model.ready?(model.billingMode==="usage_only"?" · 由服务商收费":model.source==="platform"||model.billingMode==="platform_points"?" · 使用硕米 AI 点数":" · 可使用"):" · "+qualification)}</small>}
    </button>)}</div>;
  rows.sort((first, second) => Number(first.ready) - Number(second.ready));

  return <Card className={styles.panel}>
    <div className={styles.sectionHeader}>
      <div>
        <h2>使用概览</h2>
        <p>这里显示企业默认模型。已单独指定的业务用途使用各自的型号。</p>
      </div>
      <Button variant="outline" disabled={checking} onClick={onRefresh}>重新读取状态</Button>
    </div>
    <p role="status">{chatLabels[chat]}</p>
    <div className={styles.modelGrid}>
      {rows.map(({ category, model, qualification, ready }) => {
        const credentialProblem = model?.reason === "CREDENTIAL_NOT_ADMITTED";
        const priceProblem = model?.reason && priceReasons.has(model.reason);

        const action = current?.status === "UNCONFIGURED" ? "去选模型" : "查看模型";
        return <section className={styles.modelCard} aria-label={labels[category]} key={category}>
          <h3 data-model-service={category} tabIndex={-1}>{labels[category]}</h3>
          <span className={styles.overviewStatus} data-ready={ready} role="status">{qualification}</span>

          {model && model.model !== "UNKNOWN" && <p>{model.model} · {modelChannelLabel(model.channel, model.channelName)}</p>}
          {credentialProblem && !credentials && <p>请联系本企业渠道管理员。</p>}
          {priceProblem && !platformPricesHref && <p>请联系平台维护人员检查参考价与汇率。</p>}
          {!checking && (credentialProblem && credentials && model
            ? <Button variant="outline" disabled={disabled} onClick={() => onCredentials(model)}>查看渠道配置</Button>
            : priceProblem && platformPricesHref && !disabled
              ? <Button asChild variant="outline"><Link href={platformPricesHref} prefetch={false}>查看平台参考价与汇率</Link></Button>
              : <Button variant="outline" disabled={disabled} onClick={() => onSelectModel(category)}>{action}</Button>)}
        </section>;
      })}
    </div>
  </Card>;
}
