import type { ExecutionModel } from "@/lib/contracts/model-route-pricing";

export function executionBillingText(mode: ExecutionModel["billingMode"]) {
  return mode === "usage_only"
    ? "企业自有账号 · 企业直接向服务商付费，不扣 AI 点数"
    : "平台模型 · 使用当前企业的 AI 点数";
}

export function visionBillingText(mode: ExecutionModel["billingMode"] | undefined) {
  return mode === "usage_only" ? executionBillingText(mode) : "平台模型 · 按实际用量扣点";
}

export function ExecutionModelSummary({ model }: { model: ExecutionModel }) {
  return (
    <span className="block min-w-0 text-sm">
      <span className="block">生成模型 · <bdi className="break-all font-medium">{model.modelId}</bdi></span>
      <span className="block text-muted-foreground">
        {executionBillingText(model.billingMode)}
      </span>
    </span>
  );
}
