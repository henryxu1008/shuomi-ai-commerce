import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test } from "@playwright/test";

const secret = "codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE !== "1" || process.env.AUTH_SECRET !== secret, "requires the isolated synthetic UI fixture");

for (const width of [1440, 390]) {
  test(`opens the original Chat proposal and formats the reply at ${width}px`, async ({page, context, baseURL}) => {
    test.setTimeout(120_000);
    const origin = baseURL!, id = "11111111-1111-4111-8111-111111111111";
    const taskId = "22222222-2222-4222-8222-222222222222", date = "2026-12-10T00:00:00Z";
    const originalId = "33333333-3333-4333-8333-333333333333";
    const namespace = createHash("sha256").update(JSON.stringify([origin, "https://chat-compose.invalid", "chat-compose-fixture"])).digest("hex").slice(0, 32);
    const name = `shuomi.${namespace}.session-token`;
    const token = await encode({secret, salt: name, maxAge: 600, token: {accessToken: "synthetic-chat-reply", expiresAt: Math.floor(Date.now() / 1000) + 600, identityVersion: 3, identity: {tenantId: "org", userId: "user", userType: "zitadel", roles: []}}});
    await context.addCookies([{name, value: token, url: origin, httpOnly: true, sameSite: "Lax"}]);
    await page.setViewportSize({width, height: 900});
    const appRequests: string[] = [];
    await page.route("**/*", async route => {
      const request = route.request(), url = new URL(request.url());
      if (url.origin !== origin) return route.abort();
      if (!url.pathname.startsWith("/api/")) return route.continue();
      appRequests.push(request.method());
      const json = (body: unknown) => route.fulfill({json: body});
      if (url.pathname === "/api/workbench/context") return json({
        user: {id: "user"}, homeOrganizationId: "org", effectiveOrganizationId: "org", effectiveMemberId: "member",
        selectionRequired: false, aiWorkbenchAvailable: true, projectCenterAvailable: true, aiWorkbenchChatTurnsReady: true, aiWorkbenchPlanningReadiness: "AVAILABLE",
        organizations: [{id: "org", name: "Fixture", roles: ["listingkit_admin"], permissions: ["workbench.chat.use", "workbench.chat.read", "workbench.task.read"], capabilities: {"workbench.source_account.manage": false, "workbench.chat.use": true}}],
      });
      if (url.pathname === `/api/workbench/tasks/${taskId}`) return json({task:{
        id:taskId, kind:"product.content.localize", conversationId:id, proposalId:"55555555-5555-4555-8555-555555555555",
        chatOrigin:{messageId:originalId,before:2}, title:"Original task", goalSummary:"Prepare title", createdAt:date,
        projectionAvailable:true, state:"COMPLETED", canStart:false, canReconcile:false, canResume:false, canReview:false,
        productDetailsAvailable:false,
      }});
      if (url.pathname === `/api/workbench/chat/conversations/${id}` && url.searchParams.get("before")==="2") {
        return json({
          conversation:{ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"Listing proposal",Favorite:false,Archived:false,
            MetadataRevision:1,NextSequence:4,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
          messages:[{ID:originalId,ConversationID:id,Sequence:1,Author:"USER",Content:"Original title request",CreatedAt:date}],
          proposals:[],before:"",
        });
      }
      if (url.pathname === `/api/workbench/chat/conversations/${id}`) return json({
        conversation: {ID: id, Scope: {OrganizationID: "org", ActorID: "user"}, Title: "Listing proposal", Favorite: false, Archived: false, MetadataRevision: 1, NextSequence: 3, CreatedAt: date, UpdatedAt: date, businessScope: {version: "workbench-scope-v1", kind: "general"}},
        messages: [
          {ID: "33333333-3333-4333-8333-333333333333", ConversationID: id, Sequence: 1, Author: "USER", Content: "Original title request", CreatedAt: date},
          {ID: "44444444-4444-4444-8444-444444444444", ConversationID: id, Sequence: 2, Author: "ASSISTANT", Content: "## Result\n\n- Check the **title**\n\n| Item | Status |\n| --- | --- |\n| Title | Ready |\n\n```text\n"+ "wideCode".repeat(35) +"\n```\n\n[External](https://example.com) ![Remote](https://example.com/image.png)", CreatedAt: date},
        ],
        proposals: [{id: "55555555-5555-4555-8555-555555555555", digest: "a".repeat(64), sourceSequence: 1, goalSummary: "Prepare an English title", confirmedTaskId: taskId, humanReviewRequired: true, detailsAvailable: true, titleProfileReady: true, executionAuthorized: true}],
        before: "",
      });
      return json({});
    });

    await page.goto(`/workbench/ai/chat/${id}`);
    await expect(page.getByRole("heading", {name: "Result"})).toBeVisible();
    await expect(page.getByRole("cell", {name: "Ready"})).toBeVisible();
    await expect(page.getByRole("link", {name: "External", exact: true})).toHaveCount(0);
    await expect(page.getByRole("img", {name: "Remote"})).toHaveCount(0);
    const original = page.getByText("Original title request").locator("..");
    await expect(original.getByRole("link", {name: "查看已确认任务"})).toHaveAttribute("href", `/workbench/ai/tasks/${taskId}`);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await page.reload();
    await expect(original.getByRole("link", {name: "查看已确认任务"})).toBeVisible();
    await page.goto(`/workbench/ai/tasks/${taskId}`);
    await page.getByRole("link", {name:"查看原消息"}).click();
    const target = page.getByRole("region", {name:"任务原消息"});
    await expect(target.getByText("Original title request")).toBeVisible();
    await expect(target.getByRole("heading")).toBeFocused();
    await page.reload();
    await expect(target.getByText("Original title request")).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    expect(appRequests.every(method => method === "GET")).toBe(true);
  });
}
