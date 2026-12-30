import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { openThemeSettings, selectColorMode } from "./workbench-theme";
import { commercialOverviewFixture } from "../src/test/fixtures/commercial-overview";
import { commercialResourcesFixture } from "../src/test/fixtures/commercial-resources";

// Use the regular Next development server and Auth.js with a synthetic session.
// The browser only uses the loopback server and reads a fixture organization.
const secret = "shuomi-account-popover-synthetic-ui-only";
const issuer = "https://account-popover-ui.invalid";
const client = "account-popover-fixture";
const userId = "123456789";
const displayName = "陈小明";
const workbenchDarkSurface = "rgb(47, 51, 73)";
test.skip(process.env.AUTH_SECRET !== secret, "Requires the explicit synthetic account popover environment.");

for (const width of [1440, 390]) {
  for (const theme of ["light", "dark"]) {
    test(`own-product actions and unsaved return at ${width}px in ${theme}`, async ({ page }, info) => {
      test.skip(process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED !== "true" || process.env.LISTINGKIT_PRODUCT_AGENT_ENABLED !== "true" || process.env.LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED !== "true", "Requires the explicit isolated own-product UI features.");
      const itemId = "550e8400-e29b-41d4-a716-446655440002";
      const title = "【合成回归】三规格商品";
      await page.setViewportSize({ width, height: 844 });
      await page.route("**/api/workbench/context", route => route.fulfill({ json: {
        user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId: "org", effectiveMemberId: "member", selectionRequired: false,
        organizations: [{ id: "org", name: "测试企业", roles: [], permissions: ["workbench.collection.read", "workbench.collection.manage", "local_agent.write", "workbench.agent.use", "workbench.supply.read", "workbench.supply.manage"] }],
      } }));
      await page.route(`**/api/workbench/collections/items/${itemId}`, route => route.fulfill({ json: {
        item: { id: itemId, batchId: itemId, revision: 1, createdAt: "2026-11-08T00:00:00Z", source: { kind: "own", productKey: "own-responsive-fixture", publicationId: itemId, version: "1" } },
        product: { title, description: "只用于共享页面操作区布局回归。", variants: [
          { source_id: "black-m", title: "黑 M", sku: "BLK-M", attributes: [{ name: "颜色", value: "黑" }, { name: "尺码", value: "M" }], price: { currency: "CNY", amount: 29 }, stock: 0, own_stock_declared: true },
          { source_id: "black-l", title: "黑 L", sku: "BLK-L", attributes: [{ name: "颜色", value: "黑" }, { name: "尺码", value: "L" }], price: { currency: "CNY", amount: 29 } },
          { source_id: "white-m", title: "白 M", sku: "WHT-M", attributes: [{ name: "颜色", value: "白" }, { name: "尺码", value: "M" }], price: { currency: "CNY", amount: 29 } },
        ] },
      } }));
      await page.goto(`/workbench/data/mine/own/${itemId}`);
      await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
      await selectColorMode(page, theme);
      const actions = page.getByRole("group", { name: "页面操作", exact: true });
      await expect(actions.getByRole("link")).toHaveCount(5);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
      for (const action of await actions.getByRole("link").all()) {
        expect(await action.evaluate(node => {
          const rect = node.getBoundingClientRect();
          return rect.left >= 0 && rect.right <= document.documentElement.clientWidth;
        })).toBe(true);
      }
      await page.screenshot({ path: info.outputPath(`own-product-actions-${width}-${theme}.png`) });
      const nativeDialogs: string[] = [];
      const writes: string[] = [];
      page.on("dialog", async dialog => { nativeDialogs.push(dialog.message()); await dialog.dismiss(); });
      page.on("request", request => { if (request.method() !== "GET") writes.push(request.url()); });
      const readInputs = () => page.locator("main input, main select, main textarea, main [contenteditable=true]").evaluateAll(nodes => nodes.map(node => {
        const control = node as HTMLInputElement;
        return { tag: node.tagName, label: node.getAttribute("aria-label"), value: control.value ?? node.textContent, checked: control.checked ?? null };
      }));
      await page.getByRole("link", { name: "编辑商品", exact: true }).press("Enter");
      const name = page.getByRole("textbox", { name: "商品名称", exact: true });
      await expect(name).toHaveValue(title);
      await expect(page.getByRole("textbox", { name: "商品描述", exact: true })).toContainText("只用于共享页面操作区布局回归。");
      const baseline = await readInputs();
      await name.fill(`${title}未保存`);
      await page.getByRole("textbox", { name: "品牌", exact: true }).fill("未保存品牌");
      await page.getByRole("textbox", { name: "商品描述", exact: true }).fill("只在表单中保留的未保存描述");
      const dirty = await readInputs();
      const trigger = page.getByRole("button", { name: "取消并返回详情", exact: true });
      const dialog = page.getByRole("dialog", { name: "放弃未保存的修改？", exact: true });
      const keep = dialog.getByRole("button", { name: "继续编辑", exact: true });
      await trigger.press("Enter");
      await expect(dialog).toBeVisible();
      await expect(keep).toBeFocused();
      await expect(dialog).toHaveCSS("background-color", theme === "dark" ? workbenchDarkSurface : "rgb(255, 255, 255)");
      expect(await dialog.evaluate(node => { const rect = node.getBoundingClientRect(); return rect.left >= 0 && rect.right <= document.documentElement.clientWidth && rect.top >= 0 && rect.bottom <= innerHeight; })).toBe(true);
      await page.screenshot({ path: info.outputPath(`unsaved-dialog-${width}-${theme}.png`) });
      await keep.press("Enter");
      await expect(dialog).toBeHidden();
      await expect(trigger).toBeFocused();
      expect(await readInputs()).toEqual(dirty);
      await trigger.press("Enter");
      await keep.press("Escape");
      await expect(dialog).toBeHidden();
      await expect(trigger).toBeFocused();
      expect(await readInputs()).toEqual(dirty);
      await trigger.press("Enter");
      await dialog.getByRole("button", { name: "关闭", exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect(trigger).toBeFocused();
      expect(await readInputs()).toEqual(dirty);
      await trigger.press("Enter");
      await keep.press("Tab");
      await expect(dialog.getByRole("button", { name: "放弃修改", exact: true })).toBeFocused();
      await dialog.getByRole("button", { name: "放弃修改", exact: true }).press("Enter");
      await expect(page).toHaveURL(new RegExp(`/workbench/data/mine/own/${itemId}$`));
      await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
      await page.getByRole("link", { name: "编辑商品", exact: true }).click();
      await expect(name).toHaveValue(title);
      await expect(page.getByRole("textbox", { name: "商品描述", exact: true })).toContainText("只用于共享页面操作区布局回归。");
      expect(await readInputs()).toEqual(baseline);
      await expect(page.getByRole("spinbutton", { name: "库存 1", exact: true })).toHaveValue("0");
      await expect(page.getByRole("spinbutton", { name: "库存 2", exact: true })).toHaveValue("");
      expect(nativeDialogs).toEqual([]);
      expect(writes).toEqual([]);
    });
  }
}

test.beforeEach(async ({ context, page, baseURL }) => {
  if (baseURL !== "http://127.0.0.1:3210") throw new Error("Loopback fixture required");
  const namespace = createHash("sha256").update(JSON.stringify([baseURL, issuer, client])).digest("hex").slice(0, 32);
  const name = `shuomi.${namespace}.session-token`;
  const value = await encode({ secret, salt: name, maxAge: 600, token: {
    accessToken: "synthetic-access", expiresAt: Math.floor(Date.now() / 1000) + 600, identityVersion: 3,
    identity: { tenantId: "org", userId, userType: "zitadel", roles: [] },
  } });
  await context.addCookies([{ name, value, url: baseURL, httpOnly: true, sameSite: "Lax" }]);
  await page.route("**/*", async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (url.origin !== baseURL || request.method() !== "GET") return route.abort();
    if (url.pathname === "/api/workbench/context") return route.fulfill({ json: {
      user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId: "org", effectiveMemberId: "member", selectionRequired: false,
      organizations: [{ id: "org", name: "测试企业", roles: [], permissions: ["workbench.store.read"] }],
    } });
    if (url.pathname === "/api/account/profile" && request.headers()["x-expected-user-id"] === userId) return route.fulfill({ json: {
      schemaVersion: "account-v1", userId, homeOrganizationId: "org", displayName,
      email: null, emailVerified: null, phoneNumber: null, phoneNumberVerified: null,
      readAt: "2026-11-07T00:00:00Z", source: "zitadel_userinfo",
    } });
    if (url.pathname === "/api/notifications/identity") return route.fulfill({ json: { userId } });
    if (/^\/api\/notifications\/(official|business)$/.test(url.pathname)) return route.fulfill({ json: {
      schemaVersion: "notification-center-v1", items: [], coverage: [], exact: true, count: 0, unread: 0, pending: 0, next: "",
    } });
    if (url.pathname === "/api/workbench/store-center/catalog") return route.fulfill({ json: {
      schemaVersion: "store-center-v1", organizationId: "org", userId, data: {
        items: [], pagination: { page: 1, pageSize: 20, total: 0 },
        metrics: { total: 0, normal: 0, attention: 0, syncHealthy: 0, unknown: 0, complete: true, observedAt: "2026-11-07T00:00:00Z" },
        facets: { regions: [], applicationTypes: [], groups: [], canManageGroups: true },
      },
    } });
    if (url.pathname === "/api/workbench/store-center/groups") return route.fulfill({ json: {
      schemaVersion: "store-center-v1", organizationId: "org", userId, data: { items: [] },
    } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ status: 404, json: { code: "NOT_FOUND" } });
    return route.continue();
  });
});

for (const width of [1440, 390]) {
  test(`keeps the same workbench toolbar across pages at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const banner = page.getByRole("banner");
    const actions = banner.getByRole("button", { name: /^(联系客服|通知|显示主题|我的账户)$/ });
    const layout = () => actions.evaluateAll(buttons => buttons.map(button => {
      const { top, right, width, height } = button.getBoundingClientRect();
      const header = button.closest("header")!.getBoundingClientRect();
      return [top - header.top, header.right - right, width, height].map(Math.round);
    }));

    await page.goto("/workbench");
    await expect(actions).toHaveCount(4);
    const expectedLayout = await layout();
    for (const path of ["/workbench/account", "/workbench/plans", "/workbench/listing"]) {
      await page.goto(path);
      await expect(actions).toHaveCount(4);
      await expect(actions).toHaveText(["", "", "", ""]);
      expect(await actions.evaluateAll(buttons => buttons.map(button => button.getAttribute("aria-label"))))
        .toEqual(["联系客服", "通知", "显示主题", "我的账户"]);
      await expect(actions.last()).toBeInViewport();
      expect(await layout()).toEqual(expectedLayout);
    }
  });

  test(`account popover switches enterprise, closes with Escape and follows the theme at ${width}px`, async ({ page }) => {
    let effectiveOrganizationId = "org";
    const enterpriseContext = () => ({
      user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId, effectiveMemberId: "member", selectionRequired: false,
      projectCenterAvailable: true, operationsCockpitAvailable: true,
      organizations: [
        { id: "org", name: "测试企业", roles: ["custom-project-knowledge"], permissions: ["workbench.project.read", "workbench.knowledge.read"] },
        { id: "other-org", name: "另一家测试企业", roles: ["listingkit_admin"], permissions: ["workbench.store.read", "workbench.cockpit.goals.read", "workbench.commercial.read"] },
      ],
    });
    await page.route("**/api/workbench/context", route => route.fulfill({ json: enterpriseContext() }));
    await page.route("**/api/workbench/context/effective-organization", route => {
      expect(route.request().method()).toBe("PUT");
      expect(route.request().postDataJSON()).toEqual({ organizationId: "other-org" });
      effectiveOrganizationId = "other-org";
      return route.fulfill({ json: enterpriseContext() });
    });
    await page.setViewportSize({ width, height: 844 });
    await page.goto("/workbench/ai");

    const trigger = page.getByRole("button", { name: "我的账户", exact: true });
    const panel = page.getByRole("dialog", { name: "账户快捷操作" });
    const switchAction = panel.getByRole("button", { name: "切换企业", exact: true });
    const dialog = page.getByRole("dialog", { name: "切换企业", exact: true });
    const search = dialog.getByRole("searchbox", { name: "搜索企业" });
    const currentCompany = dialog.getByRole("radio", { name: /^测试企业/ });
    const otherCompany = dialog.getByRole("radio", { name: /^另一家测试企业/ });
    const confirmSwitch = dialog.getByRole("button", { name: "确认切换" });
    const profile = page.getByRole("link", { name: "账户资料", exact: true });
    const mobileNav = page.getByRole("navigation", { name: "移动工作台导航" });
    if (width === 390) await page.getByRole("button", { name: "打开工作台导航" }).click();
    const sidebar = width === 390 ? mobileNav : page.getByRole("navigation", { name: "工作台导航", exact: true });
    await expect(sidebar.getByRole("link", { name: "项目中心" })).toBeVisible();
    await expect(sidebar.getByRole("link", { name: "知识库" })).toBeVisible();
    for (const name of ["运营驾驶舱", "店铺中心", "我的报告", "套餐与权益"]) {
      await expect(sidebar.getByRole("link", { name })).toHaveCount(0);
    }

    await expect(page.getByRole("banner").getByText(/测试企业/)).toHaveCount(0);
    await trigger.press("Enter");
    await expect(switchAction).toBeFocused();
    await expect(panel.getByText("当前企业", { exact: true })).toBeVisible();
    await expect(panel.getByText("测试企业", { exact: true })).toBeVisible();
    await expect(dialog).toBeHidden();
    await expect(panel.getByText(displayName, { exact: true })).toBeVisible();
    await expect(panel.getByText(userId, { exact: true })).toHaveCount(0);
    await page.keyboard.press("Shift+Tab");
    await expect(profile).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(profile).toBeHidden();
    await expect(trigger).toBeFocused();
    if (width === 390) {
      await expect(mobileNav).toBeVisible();
      await page.getByRole("button", { name: "关闭工作台导航" }).click();
    }

    await trigger.press("Enter");
    await expect(panel).toBeVisible();
    await expect(profile).toHaveAttribute("href", "/workbench/account/profile");
    await expect(panel.getByRole("link", { name: "退出登录" })).toHaveAttribute("href", "/api/zitadel-auth/logout");
    const darkSurface = await panel.evaluate((node) => getComputedStyle(node).backgroundColor);
    await switchAction.click();
    await expect(dialog).toBeVisible();
    const darkDialogSurface = await dialog.evaluate(node => getComputedStyle(node).backgroundColor);
    await page.keyboard.press("Escape");
    await expect(trigger).toBeFocused();
    await trigger.press("Enter");

    const themeTrigger = page.getByRole("button", { name: "显示主题", exact: true });
    await themeTrigger.focus();
    await expect(panel).toBeHidden();
    await expect(themeTrigger).toBeFocused();
    await selectColorMode(page, "light");
    await expect(page.locator("html")).toHaveClass(/\blight\b/);

    await page.reload();
    const themeSettings = await openThemeSettings(page);
    await expect(themeSettings.getByRole("combobox", { name: "明暗模式" })).toHaveValue("light");
    await page.keyboard.press("Escape");
    await expect(themeSettings).toBeHidden();
    await expect(themeTrigger).toBeFocused();
    await trigger.press("Enter");
    await expect(panel).toBeVisible();
    expect(await panel.evaluate((node) => getComputedStyle(node).backgroundColor)).not.toBe(darkSurface);
    await expect.poll(async () => panel.evaluate((node) => {
      const { left, right, top, bottom } = node.getBoundingClientRect();
      return left >= 0 && right <= innerWidth && top >= 0 && bottom <= innerHeight;
    })).toBe(true);

    await switchAction.press("Enter");
    await expect(dialog).toBeVisible();
    await expect(panel).toBeHidden();
    await expect(dialog.getByRole("button", { name: "关闭切换企业" })).toBeFocused();
    await expect.poll(() => dialog.evaluate(node => {
      const rect = node.getBoundingClientRect();
      return Math.abs(rect.x + rect.width / 2 - innerWidth / 2) <= 2 &&
        Math.abs(rect.y + rect.height / 2 - innerHeight / 2) <= 2 && rect.left >= 12 && rect.right <= innerWidth - 12;
    })).toBe(true);
    expect(await dialog.evaluate(node => getComputedStyle(node).backgroundColor)).not.toBe(darkDialogSurface);
    await expect(dialog.getByText("当前企业", { exact: true })).toBeVisible();
    await expect(currentCompany).toBeChecked();
    await expect(confirmSwitch).toBeDisabled();
    await search.fill("找不到的企业");
    await expect(dialog.getByText("没有找到匹配的企业")).toBeVisible();
    await search.fill("另一家");
    await expect(currentCompany).toHaveCount(0);
    await otherCompany.focus();
    await page.keyboard.press("Space");
    await expect(otherCompany).toBeChecked();
    await expect(confirmSwitch).toBeEnabled();
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
    expect(effectiveOrganizationId).toBe("org");

    await trigger.press("Enter");
    await switchAction.click();
    await expect(search).toBeEmpty();
    await expect(currentCompany).toBeChecked();
    await otherCompany.check();
    await expect(confirmSwitch).toHaveCSS("background-color", "rgb(104, 91, 216)");
    await expect(confirmSwitch).toHaveCSS("color", "rgb(255, 255, 255)");
    await confirmSwitch.click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("status", { name: "企业代管状态" })).toContainText("正在代管另一家测试企业");
    if (width === 390) await page.getByRole("button", { name: "打开工作台导航" }).click();
    await expect(sidebar.getByRole("link", { name: "店铺中心" })).toBeVisible();
    await expect(sidebar.getByRole("link", { name: "套餐与权益" })).toBeVisible();
    await sidebar.getByRole("button", { name: "展开运营驾驶舱" }).click();
    await expect(sidebar.getByRole("link", { name: "目标管理" })).toBeVisible();
    await expect(sidebar.getByRole("link", { name: "店铺矩阵" })).toHaveCount(0);
    await expect(sidebar.getByRole("link", { name: "项目中心" })).toHaveCount(0);
    await expect(sidebar.getByRole("link", { name: "知识库" })).toHaveCount(0);
    await trigger.press("Enter");
    await expect(panel.getByText("另一家测试企业", { exact: true })).toBeVisible();
    await profile.click();
    await expect(page).toHaveURL(/\/workbench\/account\/profile$/);
    await expect(panel).toBeHidden();
  });
}

test("direct store and report URLs do not expose data to a restricted account", async ({ page }) => {
  test.skip(process.env.LISTINGKIT_REPORT_CENTER_ENABLED !== "true", "Requires the isolated report UI feature.");
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId: "org", effectiveMemberId: "member", selectionRequired: false,
    organizations: [{ id: "org", name: "测试企业", roles: ["custom-project-knowledge"], permissions: ["workbench.project.read", "workbench.knowledge.read"] }],
  } }));
  await page.route("**/api/workbench/store-center/catalog?*", route => route.fulfill({
    status: 403, json: { code: "PERMISSION_DENIED" },
  }));

  await page.goto("/workbench/stores");
  await expect(page.getByText("没有查看当前企业店铺的权限")).toBeVisible();
  await expect(page.getByRole("list", { name: "我的店铺列表" })).toHaveCount(0);
  await page.goto("/workbench/ai/reports");
  await expect(page.getByText("报告尚不可用", { exact: true })).toBeVisible();
  await expect(page.getByRole("textbox", { name: "报告标题或商品关键词" })).toHaveCount(0);
});

test("shares the Workbench colors across modules and follows the system preference", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ colorScheme: "light" });
  const readColors = () => page.locator(".console-frame").evaluate(frame => {
    const root = getComputedStyle(document.documentElement);
    const surface = getComputedStyle(frame);
    return {
      background: surface.getPropertyValue("--background").trim(),
      card: surface.getPropertyValue("--card").trim(),
      link: surface.getPropertyValue("--primary").trim(),
      action: surface.getPropertyValue("--primary-action").trim(),
      portalCard: root.getPropertyValue("--card").trim(),
    };
  });

  for (const route of ["/workbench", "/workbench/account", "/workbench/plans/usage", "/workbench/stores"]) {
    await page.goto(route);
    await expect.poll(readColors).toEqual({
      background: "#25293c", card: "#2f3349", link: "#c6beff", action: "#685bd8", portalCard: "#2f3349",
    });
    await expect(page.locator(".console-sidebar")).toHaveCSS("background-color", workbenchDarkSurface);
  }
  const selectedMenu = page.locator(".console-sidebar .console-nav-row:has(> a[aria-current='page'])");
  await expect(selectedMenu).toHaveCSS("background-color", "rgb(104, 91, 216)");
  await expect(selectedMenu).toHaveCSS("color", "rgb(255, 255, 255)");

  await selectColorMode(page, "system");
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(readColors).toEqual({
    background: "#f8f7fa", card: "#fff", link: "#5748bc", action: "#685bd8", portalCard: "#fff",
  });
  await page.goto("/workbench/plans/usage");
  await expect.poll(readColors).toEqual({
    background: "#f8f7fa", card: "#fff", link: "#5748bc", action: "#685bd8", portalCard: "#fff",
  });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
});

test("applies the saved palette and system mode before hydration", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.addInitScript(() => {
    if (localStorage.getItem("listingkit-theme") === null) localStorage.setItem("listingkit-theme", "system");
    if (localStorage.getItem("listingkit-workbench-palette") === null) localStorage.setItem("listingkit-workbench-palette", "forest-green");
  });

  // The inline theme script can run while the application scripts are held.
  let releaseScripts!: () => void;
  const hydration = new Promise<void>((resolve) => { releaseScripts = resolve; });
  await page.route("**/_next/static/**", async (route) => {
    if (route.request().resourceType() === "script") await hydration;
    await route.continue();
  });
  try {
    await page.goto("/workbench", { waitUntil: "commit" });
    await expect(page.locator("html")).toHaveClass(/\blight\b/);
    await expect(page.locator("html")).toHaveAttribute("data-workbench-palette", "forest-green");
  } finally {
    releaseScripts();
  }
  const settings = await openThemeSettings(page);
  await expect(settings.getByRole("combobox", { name: "配色方案" })).toHaveValue("forest-green");
  const trigger = page.getByRole("button", { name: "显示主题", exact: true });
  const mode = settings.getByRole("combobox", { name: "明暗模式" });
  await expect(mode).toHaveValue("system");
  await mode.selectOption("dark");
  await page.keyboard.press("Escape");
  await expect(trigger).toBeFocused();
  await expect(page.locator("html")).toHaveClass(/\bdark\b/);
  await page.reload();
  await expect(page.locator("html")).toHaveClass(/\bdark\b/);
  await expect(page.locator("html")).toHaveAttribute("data-workbench-palette", "forest-green");
});

test("switches all palettes across workbench pages and remembers the choice", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/workbench/stores");
  const settings = await openThemeSettings(page);
  const palette = settings.getByRole("combobox", { name: "配色方案" });
  const mode = settings.getByRole("combobox", { name: "明暗模式" });
  const frame = page.locator(".workbench-theme");
  const sidebar = page.locator(".console-sidebar");
  const selectedMenu = sidebar.locator(".console-nav-row:has(> a[aria-current='page'])");
  const appearances = [
    { label: "蓝灰紫", dark: "rgb(37, 41, 60)", light: "rgb(248, 247, 250)", darkCard: "rgb(47, 51, 73)", lightCard: "rgb(255, 255, 255)", action: "rgb(104, 91, 216)" },
    { label: "石墨蓝", dark: "rgb(32, 37, 45)", light: "rgb(242, 245, 248)", darkCard: "rgb(42, 49, 61)", lightCard: "rgb(255, 255, 255)", action: "rgb(54, 94, 157)" },
    { label: "深绿", dark: "rgb(32, 40, 35)", light: "rgb(247, 245, 239)", darkCard: "rgb(42, 52, 45)", lightCard: "rgb(255, 253, 248)", action: "rgb(37, 105, 75)" },
  ];
  for (const appearance of appearances) {
    await palette.selectOption({ label: appearance.label });
    await mode.selectOption("dark");
    await expect(frame).toHaveCSS("background-color", appearance.dark);
    await expect(sidebar).toHaveCSS("background-color", appearance.darkCard);
    await expect(settings).toHaveCSS("background-color", appearance.darkCard);
    await expect(selectedMenu).toHaveCSS("background-color", appearance.action);
    await expect(selectedMenu).toHaveCSS("color", "rgb(255, 255, 255)");
    await mode.selectOption("light");
    await expect(frame).toHaveCSS("background-color", appearance.light);
    await expect(settings).toHaveCSS("background-color", appearance.lightCard);
  }
  await mode.selectOption("system");
  await page.keyboard.press("Escape");
  await sidebar.getByRole("link", { name: "我的账户", exact: true }).click();
  await expect(page).toHaveURL(/\/workbench\/account$/);
  await page.emulateMedia({ colorScheme: "dark" });
  await expect(frame).toHaveCSS("background-color", "rgb(32, 40, 35)");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await openThemeSettings(page);
  await expect(palette).toHaveValue("forest-green");
  await expect(mode).toHaveValue("system");
  await expect(settings).toHaveCSS("background-color", "rgb(42, 52, 45)");
  await page.emulateMedia({ colorScheme: "light" });
  await expect(settings).toHaveCSS("background-color", "rgb(255, 253, 248)");
  expect(await settings.evaluate(node => {
    const { left, right } = node.getBoundingClientRect();
    return left >= 0 && right <= innerWidth;
  })).toBe(true);

  await page.evaluate(() => localStorage.setItem("listingkit-workbench-palette", "unknown-palette"));
  await page.reload();
  await openThemeSettings(page);
  await expect(palette).toHaveValue("blue-purple");
  await expect(settings).toHaveCSS("background-color", "rgb(255, 255, 255)");
  await expect(frame).toHaveCSS("background-color", "rgb(248, 247, 250)");

  await palette.selectOption({ label: "深绿" });
  await page.goto("/");
  await expect(page.locator("html")).toHaveAttribute("data-workbench-palette", "forest-green");
  await expect(page.locator(".workbench-theme")).toHaveCount(0);
  await expect(page.locator("body")).not.toHaveCSS("background-color", "rgb(247, 245, 239)");
});

test("aligns all four cockpit subpages with the shared responsive title panel", async ({ page }) => {
  test.setTimeout(60_000);
  const organization = "org";
  const time = "2026-12-02T00:00:00Z";
  const store = { id: "123e4567-e89b-42d3-a456-426614174000", name: "测试店铺", platform: "shein", region: "US", status: "active" };
  const totals = { revenue: 10000, refunds: 0, procurement: 0, logistics: 0, platform: 0,
    advertising: 0, other: 0, netRevenue: 10000, netProfit: 10000, margin: null };
  const rules = {
    rules: [], total: 0, summary: { total: 0, critical: 0, attention: 0, data: 0 },
    page: 1, capturedAt: time, goalUnavailable: false,
    observations: { state: "unavailable", exceptional: 0, complete: false, sources: [], latest: [], actionPath: "/workbench/store-orders" },
  };
  const replies: Record<string, unknown> = {
    capabilities: {
      access: { goalsRead: true, goalsCreate: true, goalsManage: false, storesRead: true, factsWrite: false, alertsRead: true, adviceRead: true },
      today: "2026-12-02", stores: [store],
    },
    goals: { goal: null, evaluation: null, head: null, goalUnavailable: false, capturedAt: time, basis: [] },
    stores: {
      rows: [{ store, complete: true, state: "recorded_complete", totals, growth: null, gapCount: 0, excludedCount: 0, recordCount: 1 }],
      total: 1, page: 1, summary: totals, summaryComplete: true, capturedAt: time,
      states: { loss: 0, break_even: 0, recorded_complete: 1, data_incomplete: 0 },
    },
    alerts: rules,
    advice: rules,
  };
  const pages = [
    { route: "goals", title: "目标管理", label: "适用店铺", role: "group" },
    { route: "stores", title: "店铺矩阵", label: "店铺经营数据表", role: "region" },
    { route: "alerts", title: "经营预警", label: "全部预警", role: "group" },
    { route: "advice", title: "经营建议", label: "建议队列", role: "region" },
  ] as const;
  let available = true;
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: organization, effectiveOrganizationId: organization,
    effectiveMemberId: "member", selectionRequired: false, operationsCockpitAvailable: available,
    organizations: [{ id: organization, name: "测试企业", roles: [], permissions: pages.map(item => `workbench.cockpit.${item.route}.read`) }],
  } }));
  const requests: string[] = [];
  await page.route("**/api/operations-cockpit/**", route => {
    const request = route.request();
    const endpoint = new URL(request.url()).pathname.split("/").at(-1)!;
    requests.push(endpoint);
    return request.method() === "GET" && replies[endpoint]
      ? route.fulfill({ json: replies[endpoint] })
      : route.fulfill({ status: 405 });
  });

  const main = page.locator("#console-main");
  for (const { route, title, role, label } of pages) {
    await page.goto(`/workbench/overview/${route}`);
    const content = main.getByRole(role, { name: label, exact: true });
    await expect(content).toBeVisible();
    const heading = page.getByRole("heading", { name: title, level: 1, exact: true });
    const titlePanel = main.locator(".console-page > div").filter({ has: heading });
    await expect(titlePanel.getByRole("link", { name: "运营驾驶舱", exact: true })).toHaveAttribute("href", "/workbench");
    for (const { width, height, font } of [
      { width: 390, height: 112, font: 23 },
      { width: 1920, height: 140, font: 28 },
      { width: 2560, height: 152, font: 30 },
    ]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(titlePanel).toHaveCSS("min-block-size", `${height}px`);
      await expect(heading).toHaveCSS("font-size", `${font}px`);
      const geometry = await titlePanel.evaluate(panel => {
        const titleBox = panel.getBoundingClientRect();
        const contentBox = panel.nextElementSibling!.getBoundingClientRect();
        return {
          aligned: Math.abs(titleBox.left - contentBox.left) <= 1 && Math.abs(titleBox.right - contentBox.right) <= 1,
          panelWidth: titleBox.width,
          fits: document.documentElement.scrollWidth <= document.documentElement.clientWidth,
        };
      });
      expect(geometry.aligned && geometry.fits).toBe(true);
      if (width === 1920) expect(geometry.panelWidth).toBe(1600);
      if (width === 2560) expect(geometry.panelWidth).toBe(1740);
      if (width === 390 && route === "stores") {
        expect(await content.evaluate(container => container.scrollWidth > container.clientWidth &&
          getComputedStyle(container).overflowX === "auto")).toBe(true);
      }
    }
  }

  available = false;
  requests.length = 0;
  await page.goto("/workbench/overview/goals");
  await expect(main.getByRole("heading", { name: "目标管理", level: 1 })).toBeVisible();
  await expect(main.getByText("当前实例尚未开放运营驾驶舱")).toBeVisible();
  await expect(main.getByRole("navigation", { name: "面包屑" })).toBeVisible();
  await expect(main.getByRole("button", { name: "刷新数据" })).toHaveCount(0);
  expect(requests).toEqual([]);
});

test("aligns account sections and their navigation pages with the shared responsive title panel", async ({ page }) => {
  test.setTimeout(120_000);
  const readAt = "2026-12-02T00:00:00Z";
  await page.route("**/api/account/organization", route => route.fulfill({ json: {
    schemaVersion: "account-v1", userId, homeOrganizationId: "org", effectiveOrganizationId: "org",
    name: "测试企业", roles: [], authorizationMaxAgeSeconds: 60,
    source: "zitadel_project_authorizations", readAt,
  } }));
  await page.route("**/api/account/business-profile", route => route.fulfill({ json: {
    schemaVersion: "account-business-profile-v1", userId, userRole: "跨境电商卖家", shopSituation: "已有店铺",
    factorySituation: "", platforms: ["Amazon"], sites: ["美国站"], shopType: "自营店", services: [],
    source: "account_profile", updatedAt: null, readAt,
  } }));
  await page.route("**/api/account/referrals", route => route.fulfill({ json: {
    code: "TESTCODE", codeAvailability: "available", count: 2, generatedAt: readAt,
    earnings: { availability: "unavailable", amount: null },
  } }));
  await page.route("**/api/account/referral-withdrawals", route => route.fulfill({ json: {
    schemaVersion: "referral-withdrawals-v1", withdrawals: [],
  } }));

  const pages = [
    { path: "profile", title: "账户资料", nav: "账户资料导航", role: "heading", content: displayName, link: "账户设置", destination: "profile/settings" },
    { path: "organization", title: "企业空间", nav: "企业空间业务导航", role: "region", content: "当前企业信息", link: "成员管理", destination: "organization/members" },
    { path: "referrals", title: "推广与收益", nav: "推广与收益业务导航", role: "region", content: "推广与收益概览", link: "收益明细", destination: "referrals/earnings" },
    { path: "profile/settings", title: "账户设置", nav: "账户资料导航", role: "region", content: "账户资料设置", link: "账户概览", destination: "profile" },
    { path: "profile/business", title: "经营画像", nav: "账户资料导航", role: "region", content: "经营角色", link: "账户概览", destination: "profile" },
    { path: "profile/verification", title: "认证信息", nav: "账户资料导航", role: "region", content: "身份认证", link: "账户概览", destination: "profile" },
    { path: "organization/members", title: "成员管理", nav: "企业空间业务导航", link: "企业空间", destination: "organization" },
    { path: "organization/roles", title: "角色权限", nav: "企业空间业务导航", link: "企业空间", destination: "organization" },
    { path: "organization/resources", title: "资源与额度", nav: "企业空间业务导航", link: "企业空间", destination: "organization" },
    { path: "organization/audit", title: "操作记录", nav: "企业空间业务导航", link: "企业空间", destination: "organization" },
    { path: "referrals/center", title: "推广中心", nav: "推广与收益业务导航", link: "推广与收益", destination: "referrals" },
    { path: "referrals/earnings", title: "收益明细", nav: "推广与收益业务导航", link: "推广与收益", destination: "referrals" },
    { path: "referrals/withdrawals", title: "提现管理", nav: "推广与收益业务导航", link: "推广与收益", destination: "referrals" },
    { path: "referrals/rules", title: "推广规则", nav: "推广与收益业务导航", link: "推广与收益", destination: "referrals" },
  ] as const;
  const main = page.locator("#console-main");
  for (const entry of pages) {
    const { path, title, nav, link, destination } = entry;
    const href = `/workbench/account/${path}`;
    await page.goto(href);
    if ("content" in entry) {
      await expect(main.getByRole(entry.role, { name: entry.content, exact: true })).toBeVisible();
    }
    const heading = page.getByRole("heading", { name: title, exact: true, level: 1 });
    const panel = main.locator(".console-page > div").filter({ has: heading });
    const navigation = main.getByRole("navigation", { name: nav });
    await expect(panel.getByRole("link", { name: "我的账户", exact: true })).toHaveAttribute("href", "/workbench/account");
    await expect(navigation.locator('a[aria-current="page"]')).toHaveAttribute("href", href);
    await expect(navigation.getByRole("link", { name: link, exact: true })).toHaveAttribute("href", `/workbench/account/${destination}`);
    const parentLink = panel.getByRole("link", { name: destination === "profile" ? "账户资料" : link, exact: true });
    if (path.startsWith(`${destination}/`)) {
      await expect(parentLink).toHaveAttribute("href", `/workbench/account/${destination}`);
    }
    for (const { width, minimum, font } of [
      { width: 390, minimum: 112, font: 23 },
      { width: 1920, minimum: 140, font: 28 },
      { width: 2560, minimum: 152, font: 30 },
    ]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(panel).toHaveCSS("min-block-size", `${minimum}px`);
      await expect(heading).toHaveCSS("font-size", `${font}px`);
      const geometry = await panel.evaluate(card => {
        const titleBox = card.getBoundingClientRect();
        const bodyBox = card.nextElementSibling!.getBoundingClientRect();
        return {
          aligned: Math.abs(titleBox.left - bodyBox.left) <= 1 && Math.abs(titleBox.right - bodyBox.right) <= 1,
          width: titleBox.width,
          fits: document.documentElement.scrollWidth <= document.documentElement.clientWidth,
        };
      });
      expect(geometry.aligned && geometry.fits).toBe(true);
      if (width === 1920) expect(geometry.width).toBe(1600);
      if (width === 2560) expect(geometry.width).toBe(1740);
    }
    if (path === "profile/verification" || path === "organization/audit" || path === "referrals/rules") {
      await parentLink.click();
      await expect(page).toHaveURL(`/workbench/account/${destination}`);
    }
  }
});

test("aligns the task center and all four status lists with the shared title panel", async ({ page }) => {
  test.setTimeout(90_000);
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId: "org",
    effectiveMemberId: "member", selectionRequired: false, aiWorkbenchAvailable: true,
    organizations: [{ id: "org", name: "测试企业", roles: [], permissions: ["workbench.task.read"] }],
  } }));
  const views = [
    ["进行中", "running", "RUNNING"],
    ["待确认", "pending", "WAITING_CONFIRMATION"],
    ["已完成", "completed", "COMPLETED"],
    ["异常任务", "errors", "ERROR"],
  ] as const;
  const tasks = views.map(([label, , state], index) => ({
    id: `550e8400-e29b-41d4-a716-44665544000${index + 1}`,
    conversationId: "550e8400-e29b-41d4-a716-446655440005", proposalId: "550e8400-e29b-41d4-a716-446655440006",
    title: `布局测试任务：${label}`, goalSummary: "核对状态列表", createdAt: "2026-12-02T00:00:00Z",
    state, projectionAvailable: true, canStart: false, canResume: false, canReconcile: false, canReview: false,
    productDetailsAvailable: false,
  }));
  await page.route("**/api/workbench/tasks?*", route => route.fulfill({ json: { tasks, next: "" } }));
  await page.route("**/api/product/text-proposals?*", route => route.fulfill({ json: {
    schema_version: 1, coverage: "product-title-proposals-only", items: [], next_cursor: null,
  } }));
  await page.route("**/api/workbench/schedules/availability", route => route.fulfill({ json: { enabled: false, ready: false } }));
  const root = "/workbench/ai/tasks";
  const main = page.locator("#console-main");
  const heading = page.getByRole("heading", { name: "任务中心", exact: true, level: 1 });
  const panel = main.locator(".console-page > div").filter({ has: heading });
  const nav = main.getByRole("navigation", { name: "任务状态", exact: true });
  const filters = main.getByRole("searchbox", { name: "搜索已加载记录" }).locator("..");
  const list = main.locator(".console-page > div").filter({ has: page.getByRole("heading", { name: "任务列表" }) });
  const table = list.getByRole("table", { name: "业务任务与待确认事项" });
  await page.goto(root);
  for (const [index, [label, segment]] of [["全部", ""], ...views].entries()) {
    const href = segment ? `${root}/${segment}` : root;
    if (segment) await nav.getByRole("link", { name: label, exact: true }).click();
    await expect(page).toHaveURL(href);
    await expect(nav.locator('a[aria-current="page"]')).toHaveAttribute("href", href);
    await expect(panel.getByRole("link", { name: "AI工作台", exact: true })).toHaveAttribute("href", "/workbench/ai");
    await expect(table.getByRole("row")).toHaveCount(segment ? 2 : 5);
    if (segment) await expect(table.getByText(tasks[index - 1].title, { exact: true })).toBeVisible();
    for (const [width, font, maxContent] of [[390, 23, Infinity], [1920, 28, 1600], [2560, 30, 1740]]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(heading).toHaveCSS("font-size", `${font}px`);
      const title = (await panel.boundingBox())!;
      if (Number.isFinite(maxContent)) expect(title.width).toBe(maxContent);
      for (const body of [nav, filters, list]) {
        const box = (await body.boundingBox())!;
        expect(box.x).toBeCloseTo(title.x, 0);
        expect(box.width).toBeCloseTo(title.width, 0);
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    }
  }
  await panel.getByRole("link", { name: "任务中心", exact: true }).click();
  await expect(page).toHaveURL(root);
  await expect(table.getByRole("row")).toHaveCount(5);
});

test("aligns the project guide, lists and templates with the shared title panel", async ({ page }) => {
  test.setTimeout(90_000);
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId: "org",
    effectiveMemberId: "member", selectionRequired: false, projectCenterAvailable: true,
    organizations: [{ id: "org", name: "测试企业", roles: [], permissions: ["workbench.project.read"] }],
  } }));
  const createdAt = "2026-12-02T00:00:00Z";
  const fields = { title: "试用项目", goal: "核对布局", kind: "OTHER", dueDate: "" };
  await page.route("**/api/workbench/projects?*", route => {
    const mode = new URL(route.request().url()).searchParams.get("mode");
    return route.fulfill({ json: { projects: [{
      ...fields, id: "550e8400-e29b-41d4-a716-446655440001", revision: 1,
      createdAt, updatedAt: createdAt, archived: mode === "archived", storeScope: false,
      references: [], taskTotal: 0, taskCompleted: 0, taskPending: 0, taskSummaryAvailable: true,
    }], next: "" } });
  });
  await page.route("**/api/workbench/projects/overview?*", route => route.fulfill({ json: {
    activeProjects: 1, todayUpdatedProjects: 0, storeProjects: 0, generalProjects: 1, waitingTasks: 0,
    timeZone: "UTC", today: "2026-12-02", stores: [], storesAvailable: true,
  } }));
  await page.route("**/api/workbench/projects/templates", route => route.fulfill({ json: {
    templates: [{ ...fields, id: "550e8400-e29b-41d4-a716-446655440002", name: "试用模板", revision: 1, archived: false, createdAt }],
    next: "",
  } }));
  const root = "/workbench/ai/projects";
  const main = page.locator("#console-main");
  const heading = page.getByRole("heading", { name: "项目中心", exact: true, level: 1 });
  const panel = main.locator(".console-page > div").filter({ has: heading });
  const crumbs = panel.getByRole("navigation", { name: "面包屑" });
  const navigation = main.getByRole("navigation", { name: "项目中心分类" });
  await page.goto(root);
  for (const [segment, label, content, active] of [
    ["", "项目中心", "一个项目，从目标到任务，再到最终成果", ""],
    ["/active", "我的项目", "我的项目", "/active"],
    ["/recent", "最近访问", "最近访问", "/active"],
    ["/templates", "项目模板", "个人模板", "/templates"],
    ["/archived", "已归档", "已归档项目", "/archived"],
  ]) {
    if (segment === "/recent") await main.getByRole("link", { name: label, exact: true }).click();
    else if (segment) await navigation.getByRole("link", { name: label, exact: true }).click();
    await expect(page).toHaveURL(root + segment);
    await expect(crumbs.locator('[aria-current="page"]')).toHaveText(label);
    await expect(navigation.locator('a[aria-current="page"]')).toHaveAttribute("href", root + active);
    const section = main.locator(".console-page > div").filter({
      has: page.getByRole("heading", { name: content, exact: true, level: 2 }),
    });
    await expect(section).toBeVisible();
    if (segment === "/templates") {
      await expect(section.getByRole("heading", { name: "试用模板", exact: true })).toBeVisible();
    } else if (segment) {
      await expect(section.getByRole("table", { name: content })).toBeVisible();
      await expect(section.getByRole("search", { name: "按项目名称查找" })).toBeVisible();
    }
    for (const [width, font, cap] of [[390, 23, Infinity], [1920, 28, 1600], [2560, 30, 1740]]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(heading).toHaveCSS("font-size", `${font}px`);
      const title = (await panel.boundingBox())!;
      if (Number.isFinite(cap)) expect(title.width).toBe(cap);
      for (const body of [navigation, section]) {
        const box = (await body.boundingBox())!;
        expect(box.x).toBeCloseTo(title.x, 0);
        expect(box.width).toBeCloseTo(title.width, 0);
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    }
  }
  await crumbs.getByRole("link", { name: "项目中心", exact: true }).click();
  await expect(page).toHaveURL(root);
  await expect(main.getByRole("heading", { name: "一个项目，从目标到任务，再到最终成果" })).toBeVisible();
});

test("aligns the knowledge overview and both lists with the shared title panel", async ({ page }) => {
  test.setTimeout(90_000);
  test.skip(process.env.LISTINGKIT_KNOWLEDGE_ENABLED !== "true", "Requires the isolated knowledge fixture.");
  let canRead = true;
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId: "org",
    effectiveMemberId: "member", selectionRequired: false,
    organizations: [{ id: "org", name: "测试企业", roles: [], permissions: canRead ? ["workbench.knowledge.read"] : [] }],
  } }));
  await page.route("**/api/workbench/official-knowledge", route => route.fulfill({ json: { items: [{
    id: "layout-guide", revision: "1", title: "官方试用指南", summary: "核对官方资料卡片",
    category: "使用说明", updatedAt: "2026-12-02", maintainedBy: "测试", digest: "a".repeat(64),
  }] } }));
  const createdAt = "2026-12-02T00:00:00Z";
  await page.route("**/api/workbench/knowledge-bases?*", route => route.fulfill({ json: {
    items: [{ id: "550e8400-e29b-41d4-a716-446655440001", name: "企业试用知识库", state: "ACTIVE", version: 1,
      createdBy: "测试", updatedBy: "测试", createdAt, updatedAt: createdAt }],
    pagination: { page: 1, pageSize: 20, total: 1 },
  } }));
  const root = "/workbench/ai/knowledge";
  const main = page.locator("#console-main");
  const navigation = main.getByRole("navigation", { name: "知识库分类", exact: true });
  const crumbs = main.getByRole("navigation", { name: "面包屑", exact: true });
  await page.goto(root);
  for (const [suffix, label, title, link, content, bodySelector] of [
    ["", "知识库", "知识库", "知识库首页", "官方知识库", ".knowledge-entry-grid"],
    ["/official", "官方知识库", "官方知识库", "切换到官方知识库", "官方试用指南", ".knowledge-grid"],
    ["/mine", "我的知识库", "我的知识库（当前企业）", "切换到我的知识库", "企业试用知识库", ".knowledge-grid"],
  ]) {
    if (suffix) await navigation.getByRole("link", { name: link, exact: true }).click();
    await expect(page).toHaveURL(root + suffix);
    await expect(crumbs.locator('[aria-current="page"]')).toHaveText(label);
    await expect(navigation.locator('a[aria-current="page"]')).toHaveAttribute("href", root + suffix);
    const heading = page.getByRole("heading", { name: title, exact: true, level: 1 });
    const panel = main.locator(".console-page > div").filter({ has: heading });
    const cards = main.locator(bodySelector);
    await expect(cards.getByRole("heading", { name: content, exact: true })).toBeVisible();
    for (const [width, font, cap] of [[390, 23, Infinity], [1920, 28, 1600], [2560, 30, 1740]]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(heading).toHaveCSS("font-size", `${font}px`);
      const titleBox = (await panel.boundingBox())!;
      if (Number.isFinite(cap)) expect(titleBox.width).toBe(cap);
      for (const body of [navigation, cards]) {
        const box = (await body.boundingBox())!;
        expect(box.x).toBeCloseTo(titleBox.x, 0);
        expect(box.width).toBeCloseTo(titleBox.width, 0);
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    }
  }
  await crumbs.getByRole("link", { name: "知识库", exact: true }).click();
  await expect(page).toHaveURL(root);
  canRead = false;
  for (const [suffix, title] of [["/official", "官方知识库"], ["/mine", "我的知识库（当前企业）"]]) {
    await page.goto(root + suffix);
    const heading = page.getByRole("heading", { name: title, exact: true, level: 1 });
    await expect(heading).toHaveCSS("font-size", "30px");
    await expect(main.getByRole("heading", { name: "当前身份没有知识库读取权限", exact: true })).toBeVisible();
    await expect(navigation.locator('a[aria-current="page"]')).toHaveAttribute("href", root + suffix);
  }
});

test("shares a responsive canvas and title panel across workbench overviews", async ({ page }) => {
  test.setTimeout(90_000);
  test.skip(process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED !== "true", "Requires the isolated product collections fixture.");
  const organization = "org";
  const permissions = [
    "workbench.commercial.read", "workbench.store.read", "workbench.collection.read",
    "workbench.supply-market.read", "workbench.project.read",
  ];
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: organization, effectiveOrganizationId: organization,
    effectiveMemberId: "member", selectionRequired: false,
    marketResearchAvailable: true, projectCenterAvailable: true,
    organizations: [{ id: organization, name: "测试企业", roles: [], permissions }],
  } }));
  await page.route("**/api/workbench/commercial/overview", route =>
    route.fulfill({ json: commercialOverviewFixture(organization) }));
  await page.route("**/api/account/organization", route => route.fulfill({ json: {
    schemaVersion: "account-v1", userId, homeOrganizationId: organization, effectiveOrganizationId: organization,
    name: "测试企业", roles: [], authorizationMaxAgeSeconds: 60,
    source: "zitadel_project_authorizations", readAt: "2026-11-07T00:00:00Z",
  } }));
  await page.emulateMedia({ reducedMotion: "reduce" });

  const screens = [
    { width: 320, gutter: 12, offset: 14, titleHeight: 112, titleFont: 23 },
    { width: 768, gutter: 12, offset: 16, titleHeight: 104, titleFont: 23 },
    { width: 1024, gutter: 16, offset: 16, titleHeight: 104, titleFont: 23 },
    { width: 1280, gutter: 16, offset: 20, titleHeight: 116, titleFont: 28 },
    { width: 1440, gutter: 20, offset: 24, titleHeight: 130, titleFont: 28 },
    { width: 1600, gutter: 24, offset: 28, titleHeight: 132, titleFont: 28 },
    { width: 1920, gutter: 24, offset: 32, titleHeight: 140, titleFont: 28, maxContent: 1600 },
    { width: 2560, gutter: 24, offset: 44, titleHeight: 152, titleFont: 30, maxContent: 1740 },
  ];
  const main = page.locator("#console-main");
  const canvas = main.locator(":scope > .console-page");
  const heading = main.getByRole("heading", { level: 1 });
  const headingPanel = canvas.locator(":scope > div").filter({ has: page.getByRole("heading", { level: 1 }) });
  const verifyGeometry = async ({ gutter, offset, titleHeight, titleFont, maxContent }: typeof screens[number]) => {
    await expect(canvas).toHaveCSS("padding-inline-start", `${gutter}px`);
    await expect(canvas).toHaveCSS("padding-block-start", `${offset}px`);
    await expect(headingPanel).toHaveCSS("min-block-size", `${titleHeight}px`);
    await expect(heading).toHaveCSS("font-size", `${titleFont}px`);
    const mainBox = (await main.boundingBox())!;
    const panel = (await headingPanel.boundingBox())!;
    expect(panel.width).toBeCloseTo(Math.min(maxContent ?? Infinity, mainBox.width - gutter * 2), 0);
    expect(panel.x + panel.width / 2).toBeCloseTo(mainBox.x + mainBox.width / 2, 0);
    expect(panel.height).toBeGreaterThanOrEqual(titleHeight);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      await page.evaluate(() => document.documentElement.clientWidth),
    );
  };

  const routes = [
    { route: "data", role: "navigation", name: "数据服务主要入口", enabled: true },
    { route: "store-center", role: "region", name: "核心业务入口", enabled: true },
    { route: "plans", role: "region", name: "管理入口", enabled: true },
    { route: "agents", role: "navigation", name: "智能市场入口", enabled: true },
    { route: "tools", role: "navigation", name: "工具市场入口", enabled: process.env.LISTINGKIT_TOOL_MARKET_ENABLED === "true" },
    { route: "services", role: "navigation", name: "生态服务入口", enabled: process.env.LISTINGKIT_ECOSERVICES_ENABLED === "true" },
    { route: "supply", role: "navigation", name: "供应市场入口", enabled: process.env.LISTINGKIT_SUPPLY_MARKET_ENABLED === "true" },
    { route: "ai", role: "navigation", name: "AI工作台入口", enabled: true },
    { route: "data/research?mode=archived&search=sample", role: "link", name: /开始调研/, step: "projects", enabled: true },
    { route: "supply/selection?mode=archived&search=sample", role: "link", name: /挑选重点商品/, step: "candidates", enabled: true },
    { route: "account", role: "link", name: "管理资料", enabled: true },
  ] as const;
  for (const target of routes) {
    const { route, role, name, enabled } = target;
    if (!enabled) continue;
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`/workbench/${route}`);
    const entries = main.getByRole(role, { name });
    const entry = role === "link" ? entries : entries.getByRole("link").first();
    await expect(entry).toBeVisible();
    await expect(headingPanel.getByRole("navigation", { name: "面包屑" })).toBeVisible();
    await expect(canvas).toHaveCSS("animation-name", "none");
    if ("step" in target) {
      const href = new URL((await entry.getAttribute("href"))!, page.url());
      expect(href.searchParams.get("step")).toBe(target.step);
      expect(href.searchParams.get("mode")).toBe("archived");
      expect(href.searchParams.get("search")).toBe("sample");
      await expect(headingPanel.getByRole("link", { name: "返回工作台" })).toHaveAttribute("href", "/workbench");
    }
    for (const screen of screens) {
      await page.setViewportSize({ width: screen.width, height: 900 });
      await verifyGeometry(screen);
    }
    const widescreen = screens[screens.length - 2];
    await page.setViewportSize({ width: widescreen.width, height: 900 });
    const expandedWidth = (await main.boundingBox())!.width;
    await page.getByRole("button", { name: "收窄侧栏" }).click();
    await expect.poll(async () => (await main.boundingBox())!.width).toBeGreaterThan(expandedWidth);
    await verifyGeometry(widescreen);
    await page.getByRole("button", { name: "展开侧栏" }).click();
    await expect.poll(async () => (await main.boundingBox())!.width).toBeCloseTo(expandedWidth, 0);
  }

  await page.setViewportSize({ width: 390, height: 844 });
  await selectColorMode(page, "light");
  await expect(headingPanel).toHaveCSS("background-color", "rgb(255, 255, 255)");
  await selectColorMode(page, "dark");
  await expect(headingPanel).toHaveCSS("background-color", workbenchDarkSurface);

  await page.goto("/workbench/data");
  const myData = main.getByRole("link", { name: "查看我的数据" });
  await myData.press("Tab");
  await page.keyboard.press("Shift+Tab");
  await expect(myData).toBeFocused();
  expect(await myData.evaluate(link => link.matches(":focus-visible"))).toBe(true);
});

test("aligns market and collection subpages while keeping their controls usable", async ({ page }) => {
  test.setTimeout(60_000);
  test.skip(
    process.env.LISTINGKIT_DATA_SERVICES_ENABLED !== "true" ||
    process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED !== "true" ||
    process.env.LISTINGKIT_ECOSERVICES_ENABLED !== "true",
    "Requires the isolated data and service market fixtures.",
  );
  const permissions = ["workbench.data-market.use", "workbench.collection.read", "workbench.ecoservices.read"];
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId: "org",
    effectiveMemberId: "member", selectionRequired: false,
    organizations: [{ id: "org", name: "测试企业", roles: [], permissions }],
  } }));
  await page.route("**/api/workbench/data-services/**", route => route.fulfill({ json:
    new URL(route.request().url()).pathname.endsWith("/options") ? {
      sites: [{ code: "us", domain: "www.amazon.com", name: "美国" }],
      customSites: [{ code: "us", domain: "www.amazon.com", name: "美国" }],
      fields: ["asin", "title"], price: { offerId: "test-offer", pricingVersion: "test-price", currency: "CNY", unitPriceFen: "5" },
      maximumRows: 200, formats: ["csv", "json", "xlsx"], acquisitionReady: true,
    } : [],
  }));
  const batch = { id: "550e8400-e29b-41d4-a716-446655440002", name: "测试采集批次", kind: "amazon_data",
    revision: 1, count: 2, supplyTransferSupported: false, createdAt: "2026-11-07T00:00:00Z" };
  await page.route("**/api/workbench/collections/batches?*", route => {
    const keyword = new URL(route.request().url()).searchParams.get("keyword");
    return route.fulfill({ json: keyword ? { items: [], total: 0 } : { items: [batch], total: 1 } });
  });
  await page.route("**/api/workbench/collections/own-products?*", route => route.fulfill({ json: { items: [], total: 0 } }));
  await page.route("**/api/ecoservices/catalog?*", route => route.fulfill({ json: {
    listings: [], total: "0", counts: { COMPANY_REGISTRATION: 0, TRADEMARK_REGISTRATION: 0, STORE_OPENING: 0, STORE_OPERATION: 0 },
  } }));
  await page.emulateMedia({ reducedMotion: "reduce" });

  const main = page.locator("#console-main");
  const panel = main.locator(".console-page > div").filter({ has: page.getByRole("heading", { level: 1 }) });
  for (const [route, title, body] of [
    ["data/market", "数据市场", ".console-page > div:nth-child(2)"],
    ["data/mine", "我的数据", '[role="tablist"]'],
    ["services/market", "服务市场", ".eco-catalog-filter"],
  ]) {
    await page.goto(`/workbench/${route}`);
    await expect(panel.getByRole("heading", { level: 1, name: title })).toBeVisible();
    await expect(panel.getByRole("navigation", { name: "面包屑" }).getByRole("link")).toHaveCount(1);
    for (const [width, font, cap] of [[390, 23, Infinity], [1440, 28, Infinity], [1920, 28, 1600], [2560, 30, 1740]]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(panel.getByRole("heading", { level: 1 })).toHaveCSS("font-size", `${font}px`);
      await expect(main.locator(body)).toBeVisible();
      const area = (await main.boundingBox())!;
      const header = (await panel.boundingBox())!;
      const content = (await main.locator(body).boundingBox())!;
      expect(header.width).toBeLessThanOrEqual(cap);
      expect(header.x + header.width / 2).toBeCloseTo(area.x + area.width / 2, 0);
      expect(content.x).toBeCloseTo(header.x, 0);
      expect(content.width).toBeCloseTo(header.width, 0);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    }
  }

  await page.setViewportSize({ width: 390, height: 844 });
  const serviceSearch = main.getByRole("search", { name: "查找已发布服务" });
  await main.getByRole("button", { name: "店铺服务 0" }).click();
  await serviceSearch.getByRole("searchbox", { name: "搜索服务名称" }).fill("测试服务");
  const serviceRead = page.waitForRequest(request => {
    const url = new URL(request.url());
    return url.pathname === "/api/ecoservices/catalog" && url.searchParams.get("group") === "shop" &&
      url.searchParams.get("search") === "测试服务";
  });
  await serviceSearch.getByRole("button", { name: "搜索", exact: true }).click();
  await serviceRead;
  await expect(main.getByRole("heading", { name: "未找到符合条件的服务" })).toBeVisible();
  await serviceSearch.getByRole("button", { name: "重置", exact: true }).click();
  await expect(main.getByRole("heading", { name: "暂无已发布服务" })).toBeVisible();
  await selectColorMode(page, "light");
  await expect(panel).toHaveCSS("background-color", "rgb(255, 255, 255)");
  await selectColorMode(page, "dark");
  await expect(panel).toHaveCSS("background-color", workbenchDarkSurface);

  await page.goto("/workbench/data/market");
  await expect(main.getByRole("button", { name: "新建采集任务" })).toBeEnabled();
  await panel.getByRole("link", { name: "我的数据" }).click();
  await expect(page).toHaveURL(/\/workbench\/data\/mine$/);
  const batchTable = main.getByRole("table");
  await expect(batchTable.getByRole("button", { name: batch.name })).toBeVisible();
  expect(await batchTable.evaluate(table => {
    const scroller = table.parentElement!;
    return scroller.scrollWidth > scroller.clientWidth && getComputedStyle(scroller).overflowX === "auto";
  })).toBe(true);
  const batchSearch = main.getByRole("search", { name: "筛选我的数据" });
  await batchSearch.getByRole("textbox", { name: "搜索批次名称" }).fill("不存在");
  await batchSearch.getByRole("button", { name: "搜索", exact: true }).click();
  await expect(main.getByText("没有符合搜索条件的采集批次。")).toBeVisible();
  await main.getByRole("tab", { name: "自有商品库" }).click();
  await expect(main.getByRole("tab", { name: "自有商品库", selected: true })).toBeVisible();
  await expect(page).toHaveURL(/\/workbench\/data\/mine$/);
  await expect(main.getByText("还没有自有商品，添加商品后可继续适配。")).toBeVisible();
  await page.goto("/workbench/data/mine?view=own");
  await expect(panel.getByRole("heading", { level: 1, name: "我的数据" })).toBeVisible();
  await expect(main.getByRole("tab", { name: "自有商品库", selected: true })).toBeVisible();
  await expect(main.getByRole("textbox", { name: "搜索商品名称或标识" })).toBeVisible();
});

async function expectCommercialSubpageLayout(page: Page, title: string) {
  const main = page.locator("#console-main");
  const canvas = main.locator(":scope > .console-page");
  const heading = page.getByRole("heading", { level: 1, name: title, exact: true });
  const titlePanel = canvas.locator(":scope > div").filter({ has: heading });
  await expect(titlePanel.getByRole("navigation", { name: "面包屑" })).toBeVisible();
  await expect(titlePanel.getByRole("link", { name: "套餐与权益" })).toHaveAttribute("href", "/workbench/plans");

  const previousViewport = page.viewportSize()!;
  for (const { width, gutter, height, fontSize, maxContent } of [
    { width: 390, gutter: 12, height: 112, fontSize: 23, maxContent: Infinity },
    { width: 1440, gutter: 20, height: 130, fontSize: 28, maxContent: Infinity },
    { width: 2560, gutter: 24, height: 152, fontSize: 30, maxContent: 1740 },
  ]) {
    await page.setViewportSize({ width, height: previousViewport.height });
    await expect(canvas).toHaveCSS("padding-inline-start", `${gutter}px`);
    await expect(titlePanel).toHaveCSS("min-block-size", `${height}px`);
    await expect(heading).toHaveCSS("font-size", `${fontSize}px`);
    const mainBox = (await main.boundingBox())!;
    const panelBox = (await titlePanel.boundingBox())!;
    expect(panelBox.width).toBeCloseTo(Math.min(maxContent, mainBox.width - gutter * 2), 0);
    expect(panelBox.x + panelBox.width / 2).toBeCloseTo(mainBox.x + mainBox.width / 2, 0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  }
  await page.setViewportSize(previousViewport);
}

test("keeps catalog prices, purchase destinations and entitlement details in the aligned layout", async ({ page }) => {
  const organization = "org";
  const permissions = ["workbench.commercial.read", "workbench.commercial.purchase", "workbench.store.read"];
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: organization, effectiveOrganizationId: organization,
    effectiveMemberId: "member", selectionRequired: false, storageCapacityAvailable: true,
    organizations: [{ id: organization, name: "测试企业", roles: ["listingkit_admin"], permissions }],
  } }));
  const offers = [
    ["renewal", "STORE_RENEWAL_PERIOD", "store_renewal_period", "16800"],
    ["points", "AI_POINT", "ai_point", "7"],
    ["data", "DATA_ROW", "data_row", "1"],
  ].map(([offer_id, product_kind, resource_type, unit_price_minor]) => ({
    offer_id, product_kind, resource_type, unit_price_minor, currency: "CNY",
    min_quantity: "1", max_quantity: "1000", pricing_version: "v1",
  }));
  const reads: Record<string, unknown> = {
    "/api/workbench/commercial/overview": commercialOverviewFixture(organization),
    "/api/workbench/commercial/resources": commercialResourcesFixture(organization),
    "/api/workbench/commercial/resource-offers": { organization_id: organization, items: offers },
    "/api/workbench/commercial/storage-offers": {
      schema_version: "storage-price-catalog-v1", organization_id: organization,
      items: [{ offer_id: "storage", product_kind: "STORAGE_CAPACITY_PACK", currency: "CNY",
        unit_price_minor: "1990", min_quantity: "1", max_quantity: "10", storage_unit_bytes: "53687091200",
        storage_duration_seconds: "2592000", pricing_version: "v1" }],
    },
    "/api/workbench/storage/summary": {
      organization_id: organization, summary: {
        base_bytes: "5368709120", quota_bytes: "59055800320", occupied_bytes: "1073741824",
        reserved_bytes: "1073741824", remaining_bytes: "56908316672", overage_bytes: "0",
        categories: { product_media: "1073741824" }, more_lots: false,
        active_lots: [{ order_id: "trial-lot", bytes: "53687091200",
          activated_at: "2026-12-01T00:00:00Z", expires_at: "2026-12-31T00:00:00Z" }],
        observed_at: "2026-12-02T00:00:00Z",
      },
    },
  };
  const writeRequests: string[] = [];
  for (const pattern of ["**/api/workbench/commercial/**", "**/api/workbench/storage/summary"]) {
    await page.route(pattern, route => {
      const request = route.request();
      const path = new URL(request.url()).pathname;
      if (request.method() !== "GET") {
        writeRequests.push(path);
        return route.fulfill({ status: 405 });
      }
      return reads[path]
        ? route.fulfill({ json: reads[path] })
        : route.fulfill({ status: 404, json: { code: "NOT_FOUND" } });
    });
  }

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/workbench/plans");
  const plansBilling = page.getByRole("region", { name: "基础方案 · 按需使用" });
  const billingTitle = plansBilling.getByRole("heading", { name: "基础方案 · 按需使用" });
  const firstMetric = plansBilling.getByText("店铺服务期数", { exact: true });
  const management = page.getByRole("region", { name: "管理入口" });
  const entryCards = management.getByRole("article");
  const distinctRows = async () => new Set(await entryCards.evaluateAll(cards =>
    cards.map(card => Math.round(card.getBoundingClientRect().top))
  )).size;
  await expect(entryCards).toHaveCount(5);
  await expect.poll(distinctRows).toBe(1);
  const billingBox = await billingTitle.boundingBox();
  const metricBox = await firstMetric.boundingBox();
  expect(metricBox!.x).toBeGreaterThan(billingBox!.x + billingBox!.width);
  await expect(page.getByRole("meter", { name: "企业存储占用比例" })).toBeVisible();

  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(distinctRows).toBe(5);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  await page.setViewportSize({ width: 1440, height: 900 });
  await entryCards.first().hover();
  await expect(entryCards.first()).toHaveCSS("box-shadow", /3px 0px 0px 0px inset/);
  await page.getByRole("link", { name: "进入套餐方案", exact: true }).click();
  const charges = page.getByRole("region", { name: "收费构成" });
  const priceCards = charges.getByRole("link");
  await expect(priceCards).toHaveCount(4);
  await expectCommercialSubpageLayout(page, "套餐方案");
  await expect(charges.getByText("¥0.07 / 点")).toBeVisible();
  await expect(charges.getByText("¥19.90 / 扩容包")).toBeVisible();
  const cardTops = () => priceCards.evaluateAll(cards => cards.map(card => Math.round(card.getBoundingClientRect().top)));
  await expect.poll(async () => new Set(await cardTops()).size).toBe(1);
  await charges.getByRole("link", { name: /^AI 点数/ }).click();
  await expect(page).toHaveURL(/\/workbench\/plans\/top-up#ai_point$/);
  await expect(page.getByRole("region", { name: "AI 点数购买" })).toBeVisible();
  await expectCommercialSubpageLayout(page, "充值中心");
  await page.goBack();
  await page.getByRole("link", { name: "查看我的权益", exact: true }).click();
  const resources = page.getByRole("region", { name: "企业资源余额" });
  await expect(resources.getByText("9,007,199,254.740993 点", { exact: true })).toHaveCount(1);
  await expectCommercialSubpageLayout(page, "我的权益");
  const tiles = resources.getByRole("region", { name: /余额$|企业存储容量/ });
  await expect(tiles).toHaveCount(4);
  await expect.poll(async () => new Set(await tiles.evaluateAll(cards => cards.map(card => Math.round(card.getBoundingClientRect().top)))).size).toBe(1);
  await expect(resources.getByText("尚无资源记录")).toBeVisible();
  const storage = resources.getByRole("region", { name: "企业存储容量" });
  await expect(storage.getByText("53.00 GiB", { exact: true })).toBeVisible();
  await expect(storage.getByText("总容量", { exact: true })).toBeHidden();
  await expect(storage.getByText("已使用", { exact: true })).toBeHidden();
  await expect(storage.getByText(/扩容包 · 到期时间/)).toBeHidden();
  await expect(page.getByRole("heading", { name: "店铺服务权益" })).toBeInViewport();
  const storageDetails = storage.getByText("查看容量明细", { exact: true });
  await storageDetails.press("Enter");
  await expect(storageDetails).toBeFocused();
  await expect(storage.getByText("55.00 GiB", { exact: true })).toBeVisible();
  await expect(storage.getByText("已使用", { exact: true })).toBeVisible();
  await expect(storage.getByText("为上传、生成等操作暂留", { exact: true })).toBeVisible();
  await expect(storage.getByText(/商品媒体 1.00 GiB/)).toBeVisible();
  await expect(storage.getByText(/存储读取于/)).toBeVisible();
  await expect(storage.getByText(/扩容包 · 到期时间/)).toBeVisible();
  await storageDetails.press("Enter");
  await expect(storage.getByText("总容量", { exact: true })).toBeHidden();
  await expect(storage.getByRole("button", { name: "购买扩容包" })).toHaveCount(0);
  await expect(page.getByRole("region", { name: "店铺服务权益" }).getByText("2 家")).toBeVisible();
  await expect(page.getByRole("link", { name: "管理资源与额度" })).toHaveAttribute("href", "/workbench/account/organization/resources");

  await page.setViewportSize({ width: 390, height: 844 });
  const themeSettings = await openThemeSettings(page);
  await themeSettings.getByRole("combobox", { name: "配色方案" }).selectOption({ label: "深绿" });
  await themeSettings.getByRole("combobox", { name: "明暗模式" }).selectOption("light");
  await page.keyboard.press("Escape");
  const titlePanel = page.locator("#console-main > .console-page > div").filter({ has: page.getByRole("heading", { level: 1 }) });
  await expect(titlePanel).toHaveCSS("background-color", "rgb(255, 253, 248)");
  await expect.poll(async () => new Set(await tiles.evaluateAll(cards => cards.map(card => Math.round(card.getBoundingClientRect().top)))).size).toBe(4);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.getByRole("link", { name: "查看套餐方案", exact: true }).click();
  await expect(titlePanel).toHaveCSS("background-color", "rgb(255, 253, 248)");
  await expect.poll(async () => new Set(await cardTops()).size).toBe(4);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.getByRole("navigation", { name: "面包屑" }).getByRole("link", { name: "套餐与权益" }).click();
  await expect(page).toHaveURL(/\/workbench\/plans$/);
  expect(writeRequests).toEqual([]);
});

test("aligns the remaining commercial pages without changing their entry points", async ({ page }) => {
  const org = "org";
  const time = "2026-12-02T00:00:00Z";
  const order = {
    order_id: "aligned-order",
    organization_id: org,
    kind: "RESOURCE_PURCHASE",
    product_kind: "AI_POINT",
    description: "AI 点数 × 3",
    currency: "CNY",
    total_minor: "30",
    status: "FULFILLED",
    items: [{ order_item_id: "aligned-item", product_kind: "AI_POINT", resource_type: "ai_point", resource_quantity: "3", amount_minor: "30" }],
    created_at: time,
    updated_at: time,
  };
  const reads: Record<string, unknown> = {
    "/api/workbench/context": {
      user: { id: userId }, homeOrganizationId: org, effectiveOrganizationId: org,
      effectiveMemberId: "member", selectionRequired: false, storageCapacityAvailable: false,
      organizations: [{ id: org, name: "测试企业", roles: [], permissions: ["workbench.commercial.read"] }],
    },
    "/api/workbench/commercial/resources/events": { organization_id: org, items: [], next_cursor: null },
    "/api/workbench/commercial/wallet": {
      organization_id: org, currency: "CNY", available_minor: "12000", reserved_minor: "0", debt_minor: "0",
      lifetime_topup_minor: "12000", lifetime_spend_minor: "0", version: "1", observed_at: time,
    },
    "/api/workbench/commercial/wallet/entries": { organization_id: org, items: [], next_cursor: "" },
    "/api/workbench/commercial/resource-offers": { organization_id: org, items: [] },
    "/api/workbench/commercial/orders/summary": {
      organization_id: org, currency: "CNY", from: "2026-11-02T00:00:00Z", until: time,
      spend_minor: "30", store_renewal_spend_minor: "0", ai_point_spend_minor: "30",
      data_row_spend_minor: "0", other_spend_minor: "0", observed_at: time,
    },
    "/api/workbench/commercial/orders": { organization_id: org, items: [order], next_cursor: "" },
    "/api/workbench/commercial/orders/aligned-order": order,
  };
  const writes: string[] = [];
  for (const pattern of ["**/api/workbench/context", "**/api/workbench/commercial/**"]) {
    await page.route(pattern, route => {
      const request = route.request();
      const path = new URL(request.url()).pathname;
      if (request.method() !== "GET") {
        writes.push(path);
        return route.fulfill({ status: 405 });
      }
      return reads[path] ? route.fulfill({ json: reads[path] }) : route.fallback();
    });
  }

  const titlePanel = page.locator("#console-main > .console-page > div").filter({ has: page.getByRole("heading", { level: 1 }) });
  await page.setViewportSize({ width: 1120, height: 900 });
  await page.goto("/workbench/plans/usage");
  await selectColorMode(page, "light");
  const usage = page.getByRole("region", { name: "用量记录" });
  await expect(titlePanel).toHaveCSS("background-color", "rgb(255, 255, 255)");
  await expect(usage.getByRole("heading", { name: "用量记录" })).toBeVisible();
  await expectCommercialSubpageLayout(page, "用量明细");
  await usage.getByRole("button", { name: "全部变动" }).click();
  await expect(usage.getByText("暂无符合条件的用量记录。")).toBeVisible();

  await page.getByRole("navigation", { name: "工作台导航" }).getByRole("link", { name: "充值中心" }).click();
  await expect(titlePanel).toHaveCSS("background-color", "rgb(255, 255, 255)");
  const wallet = page.getByRole("region", { name: "企业钱包可用余额" });
  await expect(wallet.getByText("¥120.00").first()).toBeVisible();
  await expect(page.getByRole("region", { name: "使用充值余额" })).toBeVisible();
  await expect(page.getByText("暂无钱包流水")).toBeVisible();
  await page.getByRole("link", { name: "查看账单与订单" }).click();

  await expect(titlePanel).toHaveCSS("background-color", "rgb(255, 255, 255)");
  const orderFilters = page.getByRole("form", { name: "订单筛选" });
  const orders = page.getByRole("region", { name: "订单列表" });
  await expect(page.getByRole("region", { name: "支出概览" })).toBeVisible();
  await expect(orders.getByText("AI 点数 × 3")).toBeVisible();
  await expectCommercialSubpageLayout(page, "账单与订单");
  const controlsFit = () => orderFilters.evaluate(form => form.scrollWidth <= form.clientWidth + 1);
  expect(await controlsFit()).toBe(true);
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await controlsFit()).toBe(true);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await orders.focus();
  await expect(orders).toBeFocused();
  await orders.getByRole("link", { name: "详情" }).click();
  await expect(page.getByRole("heading", { name: "订单详情", exact: true })).toBeVisible();
  await expect(page.getByRole("table", { name: "订单项目明细" }).getByText("AI 点数", { exact: true })).toBeVisible();
  await page.getByRole("link", { name: "返回账单与订单" }).click();
  await expect(orders.getByText("AI 点数 × 3")).toBeVisible();
  expect(writes).toEqual([]);
});

test.describe("workbench notification and store overlays", () => {
  test.skip(process.env.LISTINGKIT_NOTIFICATION_CENTER_ENABLED !== "true" || process.env.CHATWOOT_API_TOKEN !== "overlay-synthetic-only", "Requires the loopback notification and support fixture settings.");

  for (const width of [1440, 390]) {
    test(`${width}px follows system changes with the notification and store overlays open`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.emulateMedia({ colorScheme: "light" });
      await page.goto("/workbench/stores");

      const html = page.locator("html");
      const settings = await openThemeSettings(page);
      const preference = settings.getByRole("combobox", { name: "明暗模式" });
      await expect(preference).toHaveValue("dark");
      await expect(html).toHaveClass(/\bdark\b/);
      await preference.selectOption("system");
      await expect(html).toHaveClass(/\blight\b/);
      await page.keyboard.press("Escape");

      const notice = page.getByRole("button", { name: "通知", exact: true });
      const panel = page.getByRole("region", { name: "通知面板", exact: true });
      const noticeClose = panel.getByRole("button", { name: "关闭通知面板" });
      await notice.press("Enter");
      await expect(panel).toHaveCSS("background-color", "rgb(255, 255, 255)");
      await page.emulateMedia({ colorScheme: "dark" });
      await expect(panel).toHaveCSS("background-color", workbenchDarkSurface);
      await expect(noticeClose).toBeFocused();
      await page.keyboard.press("Escape");
      await expect(notice).toBeFocused();

      const groups = page.getByRole("button", { name: "管理分组", exact: true });
      const dialog = page.getByRole("dialog", { name: "分组管理", exact: true });
      await expect(groups).toBeEnabled();
      await groups.press("Enter");
      await expect(dialog).toHaveCSS("background-color", workbenchDarkSurface);
      await page.emulateMedia({ colorScheme: "light" });
      await expect(dialog).toHaveCSS("background-color", "rgb(255, 255, 255)");
      await expect(dialog.getByRole("button", { name: "关闭" })).toBeFocused();
      await page.keyboard.press("Escape");
      await expect(groups).toBeFocused();

      await page.reload();
      await openThemeSettings(page);
      await expect(preference).toHaveValue("system");
      await expect(html).toHaveClass(/\blight\b/);
      await preference.selectOption("light");
      await page.emulateMedia({ colorScheme: "dark" });
      await expect(html).toHaveClass(/\blight\b/);
      await page.reload();
      await openThemeSettings(page);
      await expect(preference).toHaveValue("light");
      await expect(html).toHaveClass(/\blight\b/);
    });

    for (const theme of ["dark", "light"]) {
      test(`${width}px ${theme}: keyboard and focus restoration`, async ({ page }) => {
        await page.setViewportSize({ width, height: 844 });
        await page.emulateMedia({ colorScheme: theme === "dark" ? "light" : "dark" });
        await page.addInitScript((value) => localStorage.setItem("listingkit-theme", value), theme);
        await page.goto("/workbench/stores");
        await expect(page.locator("html")).toHaveClass(new RegExp(`\\b${theme}\\b`));
        await expect(page.getByRole("button", { name: "联系客服", exact: true })).toBeEnabled();

        const notice = page.getByRole("button", { name: "通知", exact: true });
        const panel = page.getByRole("region", { name: "通知面板", exact: true });
        const close = panel.getByRole("button", { name: "关闭通知面板" });
        const official = panel.getByRole("tab", { name: "硕米官方通知" });
        const business = panel.getByRole("tab", { name: "商家经营触发通知" });
        await notice.press("Enter");
        await expect(official).toBeVisible();
        await expect(close).toBeFocused();
        const surface = theme === "dark" ? workbenchDarkSurface : "rgb(255, 255, 255)";
        await expect(panel).toHaveCSS("background-color", surface);
        await page.keyboard.press("Tab");
        await expect(official).toBeFocused();
        await page.keyboard.press("ArrowRight");
        await expect.soft(business).toBeFocused({ timeout: 1500 });
        await expect.soft(business).toHaveAttribute("aria-selected", "true", { timeout: 1500 });
        await expect(panel.getByRole("tabpanel", { name: "商家经营触发通知" })).toBeVisible();
        await expect.poll(async () => panel.evaluate((node) => {
          const { left, right } = node.getBoundingClientRect();
          return left >= 0 && right <= document.documentElement.clientWidth + 1;
        })).toBe(true);
        await page.keyboard.press("ArrowLeft");
        await expect(official).toBeFocused();
        await page.keyboard.press("Escape");
        await expect(panel).toBeHidden();
        await expect.soft(notice).toBeFocused({ timeout: 1500 });

        const groups = page.getByRole("button", { name: "管理分组", exact: true });
        const dialog = page.getByRole("dialog", { name: "分组管理", exact: true });
        await expect(groups).toBeEnabled();
        await groups.press("Enter");
        await expect(dialog).toHaveCSS("background-color", surface);
        await expect(dialog.getByRole("button", { name: "关闭" })).toBeFocused();
        await page.keyboard.press("Tab");
        await expect(dialog.getByRole("textbox", { name: "新建分组" })).toBeFocused();
        await page.keyboard.press("Escape");
        await expect(dialog).toBeHidden();
        await expect(groups).toBeFocused();
        await groups.press("Enter");
        await dialog.getByRole("button", { name: "关闭" }).click();
        await expect(dialog).toBeHidden();
        await expect(groups).toBeFocused();
      });
    }
  }
});

test("keeps store and data overview cards usable with the shared ecology layout", async ({ page }) => {
  test.setTimeout(60_000);
  test.skip(
    process.env.LISTINGKIT_DATA_SERVICES_ENABLED !== "true" ||
    process.env.LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED !== "true" ||
    process.env.LISTINGKIT_ECOSERVICES_ENABLED !== "true" ||
    process.env.LISTINGKIT_TOOL_MARKET_ENABLED !== "true" ||
    process.env.LISTINGKIT_SUPPLY_MARKET_ENABLED !== "true",
    "Requires the isolated overview feature switches.",
  );
  await page.route("**/api/workbench/context", route => route.fulfill({ json: {
    user: { id: userId }, homeOrganizationId: "org", effectiveOrganizationId: "org",
    effectiveMemberId: "member", selectionRequired: false, storeObservationsAvailable: true,
    organizations: [{ id: "org", name: "测试企业", roles: [], permissions: [
      "workbench.store.read", "workbench.store.products.read", "workbench.store.orders.read",
      "workbench.data-market.use", "workbench.collection.manage", "workbench.collection.read",
      "workbench.data-api.manage", "workbench.supply-market.read",
    ] }],
  } }));
  const cards = (scene: Locator) => scene.getByRole("link");
  const rows = async (links: Locator) => new Set(await links.evaluateAll(nodes =>
    nodes.map(node => Math.round(node.getBoundingClientRect().top))
  )).size;
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/workbench/store-center");
    const store = page.getByRole("region", { name: "核心业务入口" });
    await expect(page.getByRole("heading", { name: "店铺中心", exact: true })).toBeVisible();
    await expect(cards(store)).toHaveCount(4);
    await expect(store.getByRole("link",{name:"SHEIN 草稿准备"})).toBeVisible();
    if (width === 1440) {
      await selectColorMode(page, "dark");
      await expect(store.getByRole("heading", { name: "我的店铺" })).toHaveCSS("color", "rgb(98, 169, 255)");
      await expect(store.getByRole("heading", { name: "店铺商品" })).toHaveCSS("color", "rgb(173, 138, 255)");
      await expect(store.getByRole("heading", { name: "订单履约" })).toHaveCSS("color", "rgb(244, 191, 100)");
      const storeCard = store.locator('[data-accent="blue"]').filter({ hasText: "我的店铺" });
      await storeCard.hover();
      const midEdge = await storeCard.evaluate(card => {
        const shadow = card.getAnimations().find(animation =>
          animation instanceof CSSTransition && animation.transitionProperty === "box-shadow"
        );
        if (!shadow) return null;
        shadow.pause();
        shadow.currentTime = 100;
        const inset = getComputedStyle(card).boxShadow.split("inset")[0];
        shadow.finish();
        const width = inset.match(/([\d.]+)px 0px 0px 0px\s*$/)?.[1];
        return width ? Number(width) : null;
      });
      expect(midEdge).toBeGreaterThan(0);
      expect(midEdge).toBeLessThan(3);
      await expect(storeCard).toHaveCSS("box-shadow", /rgb\(98, 169, 255\) 3px 0px 0px 0px inset/);
    }
    await expect.poll(() => rows(cards(store))).toBe(width === 1440 ? 1 : 4);
    await expect(store.getByRole("link", { name: "进入采购管理" })).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await store.getByRole("link", { name: "管理我的店铺", exact: true }).click();
    await expect(page).toHaveURL(/\/workbench\/stores$/);
    await page.goBack();
    await expect(store.getByRole("link", { name: "管理我的店铺", exact: true })).toBeVisible();

    await page.goto("/workbench/data");
    const data = page.getByRole("navigation", { name: "数据服务主要入口" });
    await expect(cards(data)).toHaveCount(2);
    if (width === 1440) {
      await expect(data.getByRole("heading", { name: "数据市场" })).toHaveCSS("color", "rgb(98, 169, 255)");
      await expect(data.getByRole("heading", { name: "我的数据" })).toHaveCSS("color", "rgb(79, 209, 189)");
      const collection = data.locator('[data-accent="teal"]');
      await collection.hover();
      await expect(collection).toHaveCSS("box-shadow", /rgb\(79, 209, 189\) 3px 0px 0px 0px inset/);
      await page.mouse.move(0, 0);
      await expect(collection).toHaveCSS("box-shadow", /rgb\(79, 209, 189\) 0px 0px 0px 0px inset/);
    }
    await expect.poll(() => rows(cards(data))).toBe(width === 1440 ? 1 : 2);
    const api = page.getByRole("region", { name: "API 管理", exact: true });
    await expect(api.getByRole("link", { name: "管理 API" })).toBeVisible();
    await data.getByRole("link", { name: "查看我的数据", exact: true }).click();
    await expect(page).toHaveURL(/\/workbench\/data\/mine$/);
    await page.goBack();
    await expect(data.getByRole("link", { name: "查看我的数据", exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);

    await page.goto("/workbench/services");
    const services = page.getByRole("navigation", { name: "生态服务入口" });
    await expect(cards(services)).toHaveCount(3);
    await expect.poll(() => rows(cards(services))).toBe(width === 1440 ? 1 : 3);
    if (width === 1440) {
      const serviceCard = services.locator(":scope > div").filter({ has: page.getByRole("heading", { name: "服务市场", exact: true }) });
      await serviceCard.hover();
      await expect(serviceCard).toHaveCSS("box-shadow", /3px 0px 0px 0px inset/);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  }
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/workbench/data");
  await selectColorMode(page, "light");
  const data = page.getByRole("navigation", { name: "数据服务主要入口" });
  await expect(data.getByRole("heading", { name: "我的数据" })).toHaveCSS("color", "rgb(68, 64, 80)");
  const collection = data.locator('[data-accent="teal"]');
  await collection.hover();
  await expect(collection).toHaveCSS("box-shadow", /rgb\(79, 209, 189\) 3px 0px 0px 0px inset/);

  for (const [path, name] of [
    ["agents", "智能市场入口"], ["tools", "工具市场入口"], ["supply", "供应市场入口"],
  ]) {
    await page.goto(`/workbench/${path}`);
    const entry = page.getByRole("navigation", { name }).locator(":scope > div").first();
    await expect(entry.getByRole("link")).toBeVisible();
    await entry.hover();
    await expect(entry).toHaveCSS("box-shadow", /3px 0px 0px 0px inset/);
  }

  await page.emulateMedia({ reducedMotion: "reduce" });
  const supplyEntry = page.getByRole("navigation", { name: "供应市场入口" }).locator(":scope > div").first();
  await expect(supplyEntry).toHaveCSS("transition-duration", "0s");
});
