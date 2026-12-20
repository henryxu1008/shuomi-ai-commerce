import { AIWorkbenchError } from "@/lib/api/ai-workbench";

export type TaskMode = "all" | "running" | "pending" | "completed" | "errors";
export const filters: { mode: TaskMode; label: string; href: string }[] = [
  { mode: "all", label: "全部", href: "/workbench/ai/tasks" },
  { mode: "running", label: "执行中", href: "/workbench/ai/tasks/running" },
  { mode: "pending", label: "待确认", href: "/workbench/ai/tasks/pending" },
  { mode: "completed", label: "已完成", href: "/workbench/ai/tasks/completed" },
  { mode: "errors", label: "异常", href: "/workbench/ai/tasks/errors" },
];
export const taskState: Record<string, string> = { RUNNING: "执行中", WAITING_CONFIRMATION: "待确认", COMPLETED: "已完成", ERROR: "异常", PAUSED: "已暂停" };
export const projectTaskState: Record<string, string> = { paused: "项目已暂停", stopping: "项目正在停止", stopped: "项目已停止" };
const reasonText: Record<string, string> = { EXECUTION_MODE_CHANGED:"权限模式或准入已变化，保留原任务并重新确认新运行", START_NOT_CLAIMED: "执行尚未启动，可使用原任务启动", EXECUTION_OUTCOME_UNKNOWN: "执行结果无法确认，不会自动重发模型请求",
  IMAGE_SOURCE_UNAVAILABLE: "当前无法读取这次任务的商品资料",
  IMAGE_MATERIALS_NOT_AVAILABLE: "没有符合本次选择的已有图片",
  IMAGE_AUTONOMOUS_ATTENTION: "补图需要核对",
  IMAGE_DELIVERY_PENDING: "图片文件仍待核实",
  IMAGE_DELIVERY_PREVIEW_CHANGED: "原图已经变化，需要重新准备并审核",
  PROJECT_EXECUTION_STOPPED: "原任务保留在这里，无法再启动或继续。",
  EXECUTION_LIMITS_CHANGED: "当前预算不足以启动原任务，请回到会话重新发起。",
  PLANNING_FORMAT_RETIRED: "原方案已失效，请回到会话重新发起。",
  BUDGET_CONFIRMATION_RETIRED: "原费用确认已失效。请在会话里重新发起。",
  EXECUTION_PROFILE_UNAVAILABLE:"当前执行模型配置不可用，请检查配置。",
  TITLE_PROFILE_UNAVAILABLE: "原任务使用的标题模型配置已不可用，请检查企业配置",
  HUMAN_REVIEW_REQUIRED: "需要人工审核标题建议", AGENT_RESULT_NOT_REVIEWABLE: "标题建议未通过验证，无法提交审核",
  budget_cost: "任务已达到费用上限，无法继续", budget_tokens: "任务已达到处理量上限，无法继续",
  description_evidence_missing: "商品资料不足，本次未生成短描述。请核对模型建议补充的资料。",
  CONTENT_EVIDENCE_MISSING: "已确认的商品资料不足，未生成满足要求的建议。",
  description_input_limit: "商品资料超过短描述生成上限，本次未生成。可先精简商品资料，再新建任务。",
  content_input_limit: "所选资料超过商品内容生成上限。可减少本次引用的资料，再新建任务。",
  tool_error: "任务处理遇到问题，请稍后重试", dependency_unavailable: "相关服务暂不可用，请稍后重试",
  AGENT_INTERRUPTED_DEADLINE_EXPIRED: "原执行期限已过，不能继续此中断任务", invalid_model_output: "模型返回格式不符合要求，已记录实际用量",
  pending: "提案待审核", accepted: "提案已接受，待应用", applied: "提案已应用", rejected: "提案已拒绝" };
export function taskReason(reason: string, kind: string | undefined): string | undefined {
  if (kind === "product.content.localize") {
    if (reason === "HUMAN_REVIEW_REQUIRED") return "需要人工审核内容建议";
    if (reason === "AGENT_RESULT_NOT_REVIEWABLE") return "内容建议未通过验证，无法提交审核";
  }
  return reasonText[reason];
}
type TaskActionFacts = {
  projectionAvailable: boolean;
  state?: string;
  kind?: string;
  executionMode?: string;
  reviewId?: string;
  reviewState?: string;
  canStart: boolean;
  canResume: boolean;
  canReview: boolean;
  canReconcile: boolean;
  missingContentEvidence?: readonly string[];
  missingDescriptionEvidence?: readonly string[];
};

// These labels navigate to the original task or Review. They never authorize an action.
export function taskPrimaryAction(task: TaskActionFacts, review: { available: boolean; writable: boolean }) {
  if (!task.projectionAvailable) return "查看详情";
  if (task.canReconcile) return "核实执行结果";
  if (review.available && task.reviewId) {
    const writable = review.writable && task.executionMode !== "read_only";
    if (task.reviewState === "pending" || task.reviewState === "accepted") return reviewPrimaryAction(task.reviewState, writable);
    if (task.reviewState === "applied") return "查看成果";
    if (task.reviewState === "rejected") return "查看审核结果";
  }
  if (task.canResume) return "查看继续条件";
  if (task.canStart) return "查看启动条件";
  if (task.canReview && !task.reviewId) return "准备提交审核";
  if (task.missingContentEvidence?.length || task.missingDescriptionEvidence?.length) return "查看待补充资料";
  if (task.state === "RUNNING") return "查看进展";
  if (task.state === "COMPLETED") return "查看完成记录";
  if (task.state === "ERROR") return "查看异常";
  if (task.state === "PAUSED") return "查看暂停原因";
  return "查看详情";
}

export function reviewPrimaryAction(state: "pending" | "accepted", writable: boolean) {
  return writable ? state === "accepted" ? "查看待采用建议" : "审核结果" : "查看建议";
}
export const errorText = (error: unknown) => error instanceof AIWorkbenchError ? ({
  TASK_OUTCOME_UNKNOWN: "操作结果暂无法确认，请刷新任务状态后重试核实",
  OUTCOME_UNKNOWN: "网络结果暂无法确认，请刷新任务状态后重试核实",
  AUTHENTICATION_REQUIRED: "请重新登录后核实原操作",
  IDENTITY_CONTEXT_CHANGED: "登录身份已变化，请使用原身份核实",
  ORGANIZATION_CONTEXT_CHANGED: "当前企业已变化，请返回原企业核实",
  FORBIDDEN: "当前身份没有操作权限，请恢复权限后再试",
  PERMISSION_DENIED: "当前身份没有操作权限，请恢复权限后再试",
  ORGANIZATION_ACCESS_DENIED: "当前身份没有企业访问权限",
  ORGANIZATION_ACCESS_REVOKED: "当前身份没有企业访问权限",
  DEPENDENCY_UNAVAILABLE: "暂时无法核实任务状态，请稍后重试",
  NOT_FOUND: "暂时无法核实，请稍后再试",
  REVISION_MISMATCH: "原任务状态已变化，请刷新后再操作",
  PROJECT_EXECUTION_STOPPED: "项目已停止，这条任务无法再启动或继续",
} as Record<string, string>)[error.code] ?? "请求未完成，请稍后重试" : "任务服务暂不可用";
