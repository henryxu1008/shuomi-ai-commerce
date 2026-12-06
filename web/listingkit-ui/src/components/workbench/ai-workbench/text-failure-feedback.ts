import {formatMicropoints} from "@/lib/contracts/ai-points";
import type {AITextFailureFeedback} from "@/lib/contracts/ai-workbench";

const reasons: Record<AITextFailureFeedback["reason"], string> = {
  input_too_large: "本次资料超过可处理的长度。",
  member_points: "本次未发送，你本月的 AI 点数额度不足。",
  organization_points: "本次未发送，企业可用 AI 点数不足。",
  not_sent: "本次请求未发送。",
  output_limit: "生成未完成，已达到本次输出上限。",
  output_empty: "这次没有收到可用的回复内容。",
  output_format: "返回的内容无法用于本次操作。",
  output_unavailable: "这次没有生成可用结果。",
  outcome_pending: "原请求的结果仍待核实。",
};

export function textFailureReason(reason: AITextFailureFeedback["reason"], task: boolean): string {
  if (reason === "outcome_pending") return reasons[reason] + "请刷新查看原请求的结果。";
  if (reason === "member_points") return reasons[reason] + "可联系管理员核对个人月度额度。";
  if (reason === "organization_points") return reasons[reason] + "可联系管理员核对企业余额。";
  return reasons[reason] + (task ? "可返回项目查看可继续的操作。" : "原需求已保留，可检查后修改。");
}

export function textFailureMessage(feedback: AITextFailureFeedback, task: boolean): string {
  const reason = textFailureReason(feedback.reason, task);
  switch (feedback.pointsStatus) {
    case "charged":
      return reason + `本次已扣除 ${formatMicropoints(feedback.micropoints)} AI 点。`;
    case "not_charged":
      return reason + "本次未扣点。";
    case "provider_usage":
      return reason + "企业自有模型的费用以供应商账单为准。";
    case "pending":
      return reason + "本次扣点仍待核实。";
  }
}
