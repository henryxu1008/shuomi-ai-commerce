import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test } from "@playwright/test";

const secret = "codex-cockpit-history-synthetic-ui-only";
const issuer = "https://cockpit-history.invalid";
const client = "cockpit-history-fixture";
test.skip(process.env.AUTH_SECRET !== secret || process.env.ZITADEL_ISSUER_URL !== issuer ||
  process.env.ZITADEL_CLIENT_ID !== client, "Requires the isolated cockpit UI fixture");

const totals = {
  revenue: 0, refunds: 0, procurement: 0, logistics: 0, platform: 0,
  advertising: 0, other: 0, netRevenue: 0, netProfit: 0, margin: null,
};
const access = {
  goalsRead: false, goalsCreate: false, goalsManage: false, storesRead: true,
  factsWrite: false, alertsRead: false, adviceRead: false,
};

for (const [section, anchor] of [
  ["", ""],
  ["经营表现", "#cockpit-performance"],
  ["经营关注与待办", "#cockpit-attention"],
  ["店铺表现", "#cockpit-store-performance"],
]) {
  test(`restores cockpit content when going back from the store matrix (${section || "no anchor"})`, async ({ page, context, baseURL }) => {
    const origin = new URL(baseURL!).origin;
    const namespace = createHash("sha256").update(JSON.stringify([origin, issuer, client])).digest("hex").slice(0, 32);
    const name = `shuomi.${namespace}.session-token`;
    const value = await encode({
      secret, salt: name, maxAge: 600,
      token: {
        accessToken: "synthetic-cockpit-history", expiresAt: Math.floor(Date.now() / 1000) + 600, identityVersion: 3,
        identity: { tenantId: "org", userId: "user", userType: "zitadel", roles: [] },
      },
    });
    await context.addCookies([{ name, value, url: origin, httpOnly: true, sameSite: "Lax" }]);
    await page.route("**/*", route => {
      const request = route.request();
      const url = new URL(request.url());
      if (url.origin !== origin) return route.abort();
      if (!url.pathname.startsWith("/api/")) return route.continue();
      if (request.method() !== "GET") return route.abort();
      switch (url.pathname) {
        case "/api/workbench/context":
          return route.fulfill({ json: {
            user: { id: "user" }, homeOrganizationId: "org", effectiveOrganizationId: "org", effectiveMemberId: "member",
            selectionRequired: false, operationsCockpitAvailable: true,
            organizations: [{ id: "org", name: "测试企业", roles: ["listingkit_admin"], permissions: ["workbench.cockpit.stores.read"] }],
          } });
        case "/api/operations-cockpit/capabilities":
          return route.fulfill({ json: { access, today: "2026-12-12", stores: [] } });
        case "/api/operations-cockpit/stores":
          return route.fulfill({ json: {
            rows: [], total: 0, page: 1, summary: totals, summaryComplete: false,
            states: { loss: 0, break_even: 0, recorded_complete: 0, data_incomplete: 0 },
            capturedAt: "2026-12-12T00:00:00Z",
          } });
        default:
          return route.fulfill({ json: {} });
      }
    });

    const cockpit = page.getByRole("heading", { name: "经营全局 · 一屏掌握", level: 1 });
    const matrix = page.getByRole("heading", { name: "店铺矩阵", level: 1 });
    const cockpitURL = `${origin}/workbench${anchor}`;
    await page.goto("/workbench");
    await expect(cockpit).toBeVisible();
    await page.getByRole("button", { name: "昨日", exact: true }).click();
    if (section) {
      await page.getByRole("navigation", { name: "运营总览页内导航" }).getByRole("link", { name: section, exact: true }).click();
      await expect(page.locator(anchor)).toBeInViewport();
    }
    await expect(page).toHaveURL(cockpitURL);
    await page.getByRole("link", { name: /查看全部店铺/ }).click();
    await expect(matrix).toBeVisible();
    const matrixURL = new URL(page.url());
    expect(matrixURL.pathname).toBe("/workbench/overview/stores");
    expect(matrixURL.searchParams.get("startDate")).toBe("2026-12-11");
    expect(matrixURL.searchParams.get("endDate")).toBe("2026-12-11");

    await page.goBack();
    await expect(page).toHaveURL(cockpitURL);
    await expect(cockpit).toBeVisible();
    await expect(matrix).toHaveCount(0);

    await page.goForward();
    await expect(page).toHaveURL(matrixURL.href);
    await expect(matrix).toBeVisible();
    await expect(cockpit).toHaveCount(0);
  });
}
