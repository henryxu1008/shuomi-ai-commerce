import { cleanup, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import AgentsPage from "@/app/workbench/agents/page";
import ToolsPage from "@/app/workbench/tools/page";
import StorePage from "@/app/workbench/store-center/page";
import WorkbenchPage from "@/app/workbench/page";
import AIPage from "@/app/workbench/ai/page";

const fixture = vi.hoisted(() => ({ redirect: vi.fn(), context: {
  user: { id: "user-a" }, effectiveOrganization: { id: "org-a" }, permissions: [] as string[],
  operationsCockpitAvailable: false, aiWorkbenchAvailable: false, projectCenterAvailable: false,
  isLoading: false, isSwitching: false, selectionRequired: false, error: null, blockingError: null,
} }));
vi.mock("next/navigation", () => ({ redirect: fixture.redirect }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => fixture.context }));
vi.mock("@/lib/server/knowledge-availability", () => ({ isKnowledgeAvailable: () => false }));
vi.mock("@/lib/server/report-center-availability", () => ({ isReportCenterAvailable: () => false }));
vi.mock("@/lib/server/product-title-review-request", () => ({ configuredProductReviewOrigin: () => null }));
vi.mock("@/lib/server/shein-records-availability", () => ({ isSheinRecordsAvailable: () => false }));
afterEach(() => { cleanup(); vi.unstubAllEnvs(); fixture.redirect.mockReset(); fixture.context.isSwitching = false; });

it.each([
  [AgentsPage, "打造属于自己的 AI 电商团队"],
  [ToolsPage, "连接工具能力，让业务流程更高效"],
  [StorePage, "统一管理店铺、刊登、商品与订单"],
  [WorkbenchPage, "经营全局 · 一屏掌握"],
  [AIPage, "说出需求，让 AI 帮你推进每一步"],
])("retains the independent primary homepage", (Page, title) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><Page /></QueryClientProvider>);
  expect(fixture.redirect).not.toHaveBeenCalled();
  expect(screen.getByRole("heading", { level: 1, name: title })).toBeVisible();
});

it("keeps the tools introduction when its owner is not mounted without advertising active child links", () => {
  vi.stubEnv("LISTINGKIT_TOOL_MARKET_ENABLED", "false");
  render(<ToolsPage />);
  expect(fixture.redirect).not.toHaveBeenCalled();
  expect(screen.getByRole("heading", { name: "标准工具使用流程" })).toBeVisible();
  const destinations = within(screen.getByRole("navigation", { name: "工具市场入口" }));
  expect(destinations.queryAllByRole("link")).toHaveLength(0);
  expect(destinations.getAllByText("暂未启用")).toHaveLength(3);
});

it("retains the AI homepage when a child becomes available", () => {
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions = ["workbench.project.read"];
  render(<AIPage />);
  expect(fixture.redirect).not.toHaveBeenCalled();
  expect(screen.getByRole("link", { name: /进入项目中心/ })).toHaveAttribute("href", "/workbench/ai/projects");
  fixture.context.projectCenterAvailable = false;
  fixture.context.permissions = [];
});

const markets = [
  {
    Page: AgentsPage,
    title: "智能市场",
    headline: "打造属于自己的 AI 电商团队",
    capabilities: "智能体适用场景",
    guide: "如何开始使用",
    entries: [
      ["智能体市场", "/workbench/agents/market"],
      ["我的智能体", "/workbench/agents/mine"],
      ["智能体定制", "/workbench/agents/custom"],
    ],
  },
  {
    Page: ToolsPage,
    title: "工具市场",
    headline: "连接工具能力，让业务流程更高效",
    capabilities: "面向日常运营的工具能力",
    guide: "标准工具使用流程",
    entries: [
      ["官方工具", "/workbench/tools/official"],
      ["我的工具", "/workbench/tools/mine"],
      ["工具定制", "/workbench/tools/custom"],
    ],
  },
] as const;

it.each(markets)("puts the $title destinations before its usage guide", ({ Page, title, headline, capabilities, guide, entries }) => {
  vi.stubEnv("LISTINGKIT_TOOL_MARKET_ENABLED", "true");
  render(<Page />);

  expect(screen.getByRole("heading", { level: 1, name: headline })).toBeVisible();
  const destinations = screen.getByRole("navigation", { name: title + "入口" });
  expect(within(destinations).getAllByRole("link")).toHaveLength(entries.length);
  for (const [name, href] of entries) {
    expect(within(destinations).getByRole("link", { name: new RegExp("^" + name + " ") })).toHaveAttribute("href", href);
  }
  const examples = screen.getByRole("region", { name: capabilities });
  expect(within(examples).getAllByRole("heading", { level: 3 })).toHaveLength(4);
  const usage = screen.getByRole("heading", { name: guide });
  expect(destinations.compareDocumentPosition(examples) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(examples.compareDocumentPosition(usage) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

  expect(screen.getByRole("complementary", { name: "使用说明" })).toBeVisible();
});
