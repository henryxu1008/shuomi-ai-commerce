import type { APIResponse, Page, Request, Response } from "@playwright/test";

const originals = new WeakMap<Request, APIResponse>();

// Chromium can discard a no-store body during navigation. Keep the original
// BFF response for the exact browser request and forward it unchanged, once.
// The UI must still render it, including the error states after revocation.
export async function observeReads(page: Page, origin: string) {
  if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(origin)) throw Error("Loopback fixture required");
  await page.route(url => url.origin === origin &&
    (url.pathname === "/api/workbench/completed-work" ||
      /^\/api\/listing\/shein-records\/[^/]+\/offline-diagnostic$/.test(url.pathname)), async route => {
    const request = route.request();
    if (request.method() !== "GET") throw Error("Expected a read-only request");
    const response = await route.fetch({ maxRedirects: 0, maxRetries: 0 });
    originals.set(request, response);
    await route.fulfill({ response });
  });
}

export function completedResponse(page: Page, pathname: string) {
  return page.waitForResponse(response => new URL(response.url()).pathname === pathname);
}

export function readJSON(response: Response) {
  const original = originals.get(response.request());
  if (!original || original.status() !== response.status() || original.url() !== response.url()) {
    throw Error("Missing or mismatched response for the original browser request");
  }
  return original.json();
}
