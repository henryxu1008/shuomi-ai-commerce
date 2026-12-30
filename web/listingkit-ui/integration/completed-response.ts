
import type { Page, Response } from "@playwright/test";

// A remount can abort a read after headers arrive. Read only completed
// requests so the assertions check the body actually available to the UI.
export async function completedResponse(page: Page, pathname: string): Promise<Response> {
  const request = await page.waitForEvent("requestfinished", (current) => new URL(current.url()).pathname === pathname);
  const response = await request.response();
  if (!response) throw Error("Missing response for " + pathname);
  return response;
}
