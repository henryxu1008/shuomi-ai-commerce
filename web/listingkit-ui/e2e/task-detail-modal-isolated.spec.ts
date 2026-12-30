import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test } from "@playwright/test";

const secret = "codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE !== "1" || process.env.AUTH_SECRET !== secret, "requires the isolated synthetic UI fixture");

for (const width of [1440, 390]) {
  test(`opens the same task without leaving the filtered list at ${width}px`, async ({ page, context, baseURL }) => {
    test.setTimeout(120_000);
    const origin = baseURL!;
    const id = "22222222-2222-4222-8222-222222222222";
    const conversationId = "11111111-1111-4111-8111-111111111111";
    const messageId = "33333333-3333-4333-8333-333333333333";
    const date = "2026-12-10T00:00:00Z";
    const tokenName = "shuomi." + createHash("sha256").update(JSON.stringify([origin, "https://chat-compose.invalid", "chat-compose-fixture"])).digest("hex").slice(0,32) + ".session-token";
    const token = await encode({secret,salt:tokenName,maxAge:600,token:{accessToken:"synthetic-task-modal",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
    await context.addCookies([{name:tokenName,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
    await page.setViewportSize({width,height:800});
    const task = {id,kind:"product.content.localize",conversationId,proposalId:"55555555-5555-4555-8555-555555555555",
      chatOrigin:{messageId,before:2},title:"Original task",goalSummary:"Prepare title",createdAt:date,projectionAvailable:true,state:"COMPLETED",
      canStart:false,canReconcile:false,canResume:false,canReview:false,productDetailsAvailable:false};
    const writes: string[] = [];
    await page.route("**/*", async route => {
      const request = route.request(), url = new URL(request.url());
      if (url.origin !== origin) return route.abort();
      if (!url.pathname.startsWith("/api/")) return route.continue();
      if (request.method() !== "GET") { writes.push(request.method()); return route.abort(); }
      const json = (body:unknown) => route.fulfill({json:body});
      if (url.pathname === "/api/workbench/context") return json({
        user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",
        selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",
        organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],permissions:["workbench.task.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}],
      });
      if (url.pathname === "/api/workbench/tasks") return json({tasks:[task],next:""});
      if (url.pathname === `/api/workbench/tasks/${id}`) return json({task});
      return json({});
    });

    await page.goto("/workbench/ai/tasks");
    const search = page.getByRole("searchbox",{name:"搜索已加载记录"});
    await search.fill("Original");
    const list = page.getByRole("region",{name:"任务列表"});
    const row = list.getByRole("button",{name:/Original task/});
    await row.scrollIntoViewIfNeeded();
    // The operation column is on the right of the scrolling table on narrow screens.
    await row.focus();
    const scrollLeft = await list.evaluate(element=>element.scrollLeft);
    const detailRead = page.waitForResponse(res=>new URL(res.url()).pathname===`/api/workbench/tasks/${id}`);
    await row.press("Enter");
    expect((await detailRead).ok()).toBe(true);
    const dialog = page.getByRole("dialog",{name:"任务详情"});
    await expect(dialog.getByRole("heading",{name:"Original task"})).toBeVisible();
    await expect(dialog.getByRole("heading",{name:"任务详情",exact:true})).toBeFocused();
    expect(await dialog.evaluate(element=>element.matches(":modal"))).toBe(true);
    // The native dialog is focusable before the opening transition ends.
    await expect.poll(async () => {
      const box = await dialog.boundingBox();
      if (!box) return null;
      return (width===390 ? [box.x, box.y, box.width, box.height] : [box.width]).map(Math.round);
    }).toEqual(width===390 ? [0,0,390,800] : [920]);
    await expect(page).toHaveURL(origin+"/workbench/ai/tasks");
    const href = `/workbench/ai/chat/${conversationId}?sourceMessage=${messageId}&beforeSource=2`;
    await expect(dialog.getByRole("link",{name:"查看原消息"})).toHaveAttribute("href",href);
    await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
    await expect(row).toBeFocused();
    await expect(search).toHaveValue("Original");
    expect(await list.evaluate(element=>element.scrollLeft)).toBe(scrollLeft);
    await page.goto(`/workbench/ai/tasks/${id}`);
    await expect(page.getByRole("link",{name:"查看原消息"})).toHaveAttribute("href",href);
    await expect(dialog).toHaveCount(0);
    expect(writes).toEqual([]);
  });
}
