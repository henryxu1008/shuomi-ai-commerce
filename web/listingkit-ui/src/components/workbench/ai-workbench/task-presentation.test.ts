import { describe, expect, it } from "vitest";
import { taskReason } from "./task-presentation";

describe("task reason", () => {
  it("uses content terminology for content tasks and preserves title terminology for title tasks", () => {
    expect(taskReason("HUMAN_REVIEW_REQUIRED", "product.content.localize")).toBe("需要人工审核内容建议");
    expect(taskReason("AGENT_RESULT_NOT_REVIEWABLE", "product.content.localize")).toBe("内容建议未通过验证，无法提交审核");
    expect(taskReason("HUMAN_REVIEW_REQUIRED", "product.title.optimize")).toBe("需要人工审核标题建议");
  });
  it("explains known stopped-task reasons without exposing internal codes", () => {
    expect(taskReason("PLANNING_FORMAT_RETIRED", "product.content.localize")).toBe("原方案已失效，请回到会话重新发起。");
    expect(taskReason("budget_cost", "product.content.localize")).toBe("任务已达到费用上限，无法继续");
    expect(taskReason("budget_tokens", "product.content.localize")).toBe("任务已达到处理量上限，无法继续");
    expect(taskReason("description_evidence_missing", "product.content.localize")).toBe("商品资料不足，本次未生成短描述。请核对模型建议补充的资料。");
    expect(taskReason("description_input_limit", "product.content.localize")).toBe("商品资料超过短描述生成上限，本次未生成。可先精简商品资料，再新建任务。");
    expect(taskReason("content_input_limit", "product.content.localize")).toBe("所选资料超过商品内容生成上限。可减少本次引用的资料，再新建任务。");
    expect(taskReason("tool_error", "product.content.localize")).toBe("任务处理遇到问题，请稍后重试");
    expect(taskReason("dependency_unavailable", "product.content.localize")).toBe("相关服务暂不可用，请稍后重试");
  });
});
