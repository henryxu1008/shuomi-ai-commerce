import { readFileSync } from "node:fs";
import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";
import { selectWorkbenchOrganization } from "../../scripts/workbench-account-menu.mjs";

const path = process.env.ISSUE331_FIXTURE_MANIFEST;
if (!path) throw new Error("Start the isolated diagnostic fixture and supply its current manifest.");
const fixture = JSON.parse(readFileSync(path, "utf8"));
if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(fixture.origin)) throw new Error("Loopback fixture required");

// The isolated diagnostic server supplies real workbench identities but no store backend.
const storeId = "11111111-1111-4111-8111-111111111111";
const metric = { value: null, unknown: 0, complete: false, reason: "unavailable" };
const stamp = "2026-09-06T00:00:00Z";
const store = {
  id: storeId, name: "隔离视觉验证店铺", platform: "shein", region: "US", externalStoreId: "ISOLATED-VISUAL-ONLY",
  recordStatus: "active", serviceStatus: "pending_activation", serviceStartedAt: null, serviceExpiresAt: null,
  connectionStatus: "disconnected", version: 1, createdAt: stamp, updatedAt: stamp, attention: "attention",
  profile: { storeId, groupId: null, responsibleMemberId: null, lowStockThreshold: null, profileVersion: 0, updatedAt: null },
  signals: {
    applicationType: "", connectionStatus: "disconnected", products: metric, orders: metric, inventory: metric,
    syncHealthy: false, productSync: "", orderSync: "", observedAt: null, reason: "unavailable",
  },
};
const list = {
  schemaVersion: "store-center-v1", organizationId: "200", userId: "store",
  data: {
    items: [store], pagination: { page: 1, pageSize: 20, total: 1 },
    metrics: { total: 1, normal: null, attention: null, syncHealthy: null, unknown: 1, complete: false, observedAt: stamp },
    facets: { regions: ["US"], groups: [], applicationTypes: [], canManageGroups: false },
  },
};
async function accessible(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  expect((await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze()).violations).toEqual([]);
}
test.beforeEach(async ({ context }) => { await context.addCookies(fixture.sessions.owner); });

for (const width of [1440, 390]) {
  test(`single Shell: overview → Chat → Store, ${width}px`, async ({ page, context }, info) => {
    await context.addCookies(fixture.sessions.store);
    await page.setViewportSize({ width, height: width === 1440 ? 900 : 844 });
    const businessRequests: string[] = [];
    page.on("request", (r) => { if (r.url().includes("/api/") && !r.url().includes("/context") && !r.url().includes("/auth")) businessRequests.push(r.url()); });
    await page.goto(`${fixture.origin}/workbench`);
    await expect(page.getByRole("heading", { level: 1, name: "经营全局 · 一屏掌握" })).toBeVisible();
    await accessible(page);
    await page.mouse.move(0, 0);
    await page.screenshot({ path: info.outputPath(`overview-${width}.png`), fullPage: width === 390 });
    expect(businessRequests).toEqual([]);
    if (width === 390) await page.getByRole("button", { name: "打开工作台导航" }).click();
    const nav = page.getByRole("navigation", { name: width === 390 ? "移动工作台导航" : "工作台导航", exact: true });
    await expect(nav).toBeVisible();
    // Check inside the expanded section so a collapsed menu cannot mask an unauthorized link.
    await nav.getByRole("button", { name: "展开AI工作台", exact: true }).click();
    await expect(nav.getByRole("button", { name: "收起AI工作台", exact: true })).toHaveAttribute("aria-expanded", "true");
    await expect(nav.getByRole("link", { name: "硕米Chat", exact: true })).toHaveCount(0);
    await page.goto(fixture.origin + "/workbench/ai/chat/new");
    await expect(page.getByRole("heading", { name: "硕米Chat", exact: true })).toBeVisible();
    await expect(page.getByRole("main").getByRole("status")).toContainText("暂未启用");
    await accessible(page);
    await page.mouse.move(0, 0);
    await page.screenshot({ path: info.outputPath(`chat-${width}.png`), fullPage: width === 390 });
    expect(businessRequests).toEqual([]);
    await page.route((url) => url.pathname === "/api/workbench/store-center/catalog", (route) => {
      expect(route.request().method()).toBe("GET");
      return route.fulfill({ json: list });
    });
    if (width === 390) await page.getByRole("button", { name: "打开工作台导航" }).click();
    await nav.getByRole("button", { name: "展开店铺中心", exact: true }).click();
    await nav.getByRole("link", { name: "我的店铺", exact: true }).click();
    await expect(page.getByRole("heading", { name: store.name })).toBeVisible();
    await expect(page.getByRole("main")).toHaveCount(1);
    await accessible(page);
    await page.mouse.move(0, 0);
    await page.screenshot({ path: info.outputPath(`stores-${width}.png`), fullPage: width === 390 });
    if (width === 390) {
      const trigger = page.getByRole("button", { name: "打开工作台导航" });
      await trigger.click();
      await page.keyboard.press("Escape");
      await expect(page.getByRole("navigation", { name: "移动工作台导航" })).toHaveCount(0, { timeout: 1000 });
      await expect(trigger).toBeFocused();
      await trigger.click();
      const link = page.getByRole("navigation", { name: "移动工作台导航" }).getByRole("link", { name: "我的店铺", exact: true });
      await link.focus(); await link.press("Escape");
      await expect(trigger).toBeFocused();
      await expect(page.getByRole("navigation", { name: "移动工作台导航" })).toHaveCount(0);
    }
  });
}

test("light theme uses the same structure and persists the preference", async ({ page }, info) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${fixture.origin}/workbench`);
  const trigger = page.getByRole("button", { name: "显示主题", exact: true });
  const mode = page.getByRole("combobox", { name: "明暗模式" });
  await trigger.click();
  await mode.selectOption("light");
  await page.keyboard.press("Escape");
  await expect(trigger).toBeFocused();
  await expect(page.locator("html")).toHaveClass(/light/);
  await accessible(page);
  await page.screenshot({ path: info.outputPath("overview-light-1440.png") });
  await page.reload();
  await expect(page.locator("html")).toHaveClass(/light/);
  await trigger.click();
  await expect(mode).toHaveValue("light");
});

test("existing diagnostic uses actual BFF/Go/PG and keeps organization isolation", async ({ page }, info) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const diagnostic = () => page.waitForResponse((r) => r.url().includes("offline-diagnostic"));
  let response = diagnostic();
  // Internal diagnostic deep link remains permitted for #331 template regression, not #328 discovery.
  await page.goto(`${fixture.origin}/workbench/shein-records/${fixture.recordId}/diagnostic`);
  expect((await response).status()).toBe(200);
  await expect(page.getByText("发现需要处理的问题")).toBeVisible();
  await accessible(page);
  await page.screenshot({ path: info.outputPath("diagnostic-1440.png") });
  response = diagnostic();
  await selectWorkbenchOrganization(page, "100");
  expect((await response).status()).toBe(404);
  await expect(page.getByRole("main").getByRole("alert")).toContainText("资料不存在或当前账号不可读取");
  await expect(page.getByText("发现需要处理的问题")).toHaveCount(0);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByLabel("企业代管状态")).toBeVisible();
  await accessible(page);
  await page.screenshot({ path: info.outputPath("delegated-error-390.png") });
  response = diagnostic();
  await selectWorkbenchOrganization(page, "200");
  expect((await response).status()).toBe(200);
  await expect(page.getByText("发现需要处理的问题")).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await accessible(page);
  await page.screenshot({ path: info.outputPath("diagnostic-390.png") });
});

test("third-level navigation and browser history keep selection and mobile state consistent", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  // Navigation-only fixture. No model, sender or business backend is enabled here.
  await page.route("**/api/workbench/context", (route) => route.fulfill({ json: {
    user: { id: "owner" }, homeOrganizationId: "200", effectiveOrganizationId: "200",
    effectiveMemberId: "member-owner-200", selectionRequired: false, aiWorkbenchAvailable: true,
    organizations: [{ id: "200", name: "Fixture A", roles: [], permissions: ["workbench.chat.read"] }],
  } }));
  await page.route("**/api/workbench/chat/conversations?*", (route) => {
    expect(route.request().method()).toBe("GET");
    return route.fulfill({ json: { conversations: [], next: "" } });
  });
  await page.goto(`${fixture.origin}/workbench/ai/chat/recent`);
  const trigger = page.getByRole("button", { name: "打开工作台导航" });
  const nav = page.getByRole("navigation", { name: "移动工作台导航" });
  const views = page.getByRole("navigation", { name: "会话视图" });
  const recent = views.getByRole("link", { name: "最近会话", exact: true });
  const saved = views.getByRole("link", { name: "收藏会话", exact: true });
  await expect(recent).toHaveAttribute("aria-current", "page");
  await saved.click();
  await expect(saved).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("heading", { name: "收藏会话", exact: true })).toBeVisible();
  await trigger.click();
  await expect(nav.getByRole("button", { name: "收起AI工作台" })).toHaveAttribute("aria-expanded", "true");
  await expect(nav.getByRole("link", { name: "硕米Chat" })).toHaveAttribute("aria-current", "page");
  await page.goBack();
  await expect(recent).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("heading", { name: "最近会话", exact: true })).toBeVisible();
  await expect(nav).toHaveCount(0);
  await expect(page.getByRole("navigation", { name: "面包屑" })).toContainText("AI工作台 / 硕米Chat / 最近会话");
});

test("delayed actual diagnostic response cannot repopulate a different enterprise", async ({ page }) => {
  let release!: () => void;
  const barrier = new Promise<void>((resolve) => { release = resolve; });
  let received!: () => void;
  const upstreamReceived = new Promise<void>((resolve) => { received = resolve; });
  let delivered!: () => void;
  const responseReleased = new Promise<void>((resolve) => { delivered = resolve; });
  // Delay only the first real BFF response; never replace its payload with invented data.
  let first = true;
  await page.route("**/offline-diagnostic?*", async (route) => {
    if (!first) { await route.continue(); return; }
    first = false;
    const actual = await route.fetch();
    expect(actual.status()).toBe(200);
    received();
    await barrier;
    try { await route.fulfill({ response: actual }); } finally { delivered(); }
  });
  await page.goto(`${fixture.origin}/workbench/shein-records/${fixture.recordId}/diagnostic`);
  await upstreamReceived;
  try {
    await selectWorkbenchOrganization(page, "100");
    await expect(page.getByRole("main").getByRole("alert")).toContainText("资料不存在或当前账号不可读取");
  } finally { release(); }
  await responseReleased;
  await expect(page.getByText("发现需要处理的问题")).toHaveCount(0);
  await selectWorkbenchOrganization(page, "200");
  await expect(page.getByText("发现需要处理的问题")).toBeVisible();
});
