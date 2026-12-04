import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import Page from "@/app/workbench/ai/page";

const fixture = vi.hoisted(() => ({
  reports: false,
  review: false,
  history: false,
  native: false,
  context: {
    user: { id: "user-a" },
    aiWorkbenchAvailable: false,
    projectCenterAvailable: false,
    isLoading: false,
    isSwitching: false,
    selectionRequired: false,
    error: null,
    blockingError: null,
    effectiveOrganization: { id: "org-a" },
    permissions: [] as string[],
  },
}));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => fixture.context }));
vi.mock("@/lib/server/report-center-availability", () => ({ isReportCenterAvailable: () => fixture.reports }));
vi.mock("@/lib/server/product-title-review-request", () => ({ configuredProductReviewOrigin: () => fixture.review ? "https://review.test" : null }));
vi.mock("@/lib/server/shein-records-availability", () => ({ isSheinRecordsAvailable: () => fixture.history }));
vi.mock("@/lib/server/agent-configuration-origin", () => ({ isAgentConfigurationAvailable: () => fixture.native }));

beforeEach(() => {
  fixture.reports = fixture.review = fixture.history = fixture.native = false;
  fixture.context.aiWorkbenchAvailable = fixture.context.projectCenterAvailable = false;
  fixture.context.isLoading = fixture.context.isSwitching = fixture.context.selectionRequired = false;
  fixture.context.permissions = [];
});
afterEach(cleanup);

it("shows the prototype's introduction, guide and six existing destinations", () => {
  fixture.context.aiWorkbenchAvailable = fixture.context.projectCenterAvailable = fixture.reports = true;
  fixture.context.permissions = ["workbench.chat.read", "workbench.task.read", "workbench.project.read", "workbench.knowledge.read", "workbench.report.read"];

  render(<Page />);

  expect(screen.getByRole("heading", { name: "说出需求，让 AI 帮你推进每一步", level: 1 })).toBeVisible();
  expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
  const guide = screen.getByRole("list", { name: "使用指引" });
  expect(within(guide).getAllByRole("listitem")).toHaveLength(4);
  const entries = screen.getByRole("navigation", { name: "AI工作台入口" });
  expect(guide.compareDocumentPosition(entries) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(within(entries).getAllByRole("heading", { level: 2 }).map(heading => heading.textContent)).toEqual([
    "硕米Chat", "任务中心", "项目中心", "知识库", "技能库", "我的报告",
  ]);
  for (const [label, href] of [
    ["硕米Chat", "/workbench/ai/chat/new"],
    ["任务中心", "/workbench/ai/tasks"],
    ["项目中心", "/workbench/ai/projects"],
    ["知识库", "/workbench/ai/knowledge"],
    ["技能库", "/workbench/agents/skills/official"],
    ["我的报告", "/workbench/ai/reports"],
  ]) {
    expect(within(entries).getByRole("link", { name: "进入" + label })).toHaveAttribute("href", href);
  }
  expect(screen.getByText("使用建议")).toBeVisible();
});

it("marks unavailable cards without linking to modules outside the current permissions", () => {
  fixture.context.aiWorkbenchAvailable = fixture.context.projectCenterAvailable = fixture.reports = true;
  fixture.context.permissions = ["workbench.knowledge.read"];

  render(<Page />);

  const entries = screen.getByRole("navigation", { name: "AI工作台入口" });
  expect(within(entries).getAllByRole("link").map(link => link.getAttribute("href"))).toEqual([
    "/workbench/ai/knowledge", "/workbench/agents/skills/official",
  ]);
  expect(within(entries).getAllByText("暂不可用")).toHaveLength(4);
});

it("keeps the independent homepage and skills with optional services closed", () => {
  render(<Page />);

  expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
  expect(screen.getAllByRole("heading", { level: 2 })).toHaveLength(6);
  expect(screen.getByRole("link", { name: "进入技能库" })).toHaveAttribute("href", "/workbench/agents/skills/official");
  expect(screen.getAllByRole("link")).toHaveLength(1);
});

it.each([
  ["review", ["local_agent.write"]],
  ["history", ["listingkit.admin.read"]],
  ["native", ["workbench.agent.read", "workbench.agent.use"]],
] as const)("shows independent %s task access only with the existing permission", (capability, permissions) => {
  fixture[capability] = true;
  const view = render(<Page />);
  expect(screen.queryByRole("link", { name: "进入任务中心" })).not.toBeInTheDocument();

  fixture.context.permissions = [...permissions];
  view.rerender(<Page />);
  expect(screen.getByRole("link", { name: "进入任务中心" })).toHaveAttribute("href", "/workbench/ai/tasks");
});

it.each(["isLoading", "isSwitching", "selectionRequired"] as const)("clears the AI homepage during %s", flag => {
  fixture.context[flag] = true;
  render(<Page />);

  expect(screen.queryByRole("heading", { level: 1 })).not.toBeInTheDocument();
  expect(screen.queryByRole("navigation", { name: "AI工作台入口" })).not.toBeInTheDocument();
});
