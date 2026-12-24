import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

describe("demo request webhook route", () => {
  let POST: typeof import("./route").POST;
  beforeEach(async () => {
    vi.resetModules();
    ({ POST } = await import("./route"));
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  it("forwards a valid request to the configured webhook", async () => {
    vi.stubEnv("LISTINGKIT_DEMO_WEBHOOK_URL", "https://webhook.example.test/send");
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ errcode: 0 }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    const response = await POST(new Request("http://localhost/api/demo-requests", {
      method: "POST",
      body: JSON.stringify({
        name: "李明",
        company: "示例店铺",
        contact: "hello@example.com",
        platforms: ["SHEIN", "TEMU"],
        message: "希望了解多平台资料同步。",
      }),
    }));

    expect(response.status).toBe(200);
    expect(fetchMock).toHaveBeenCalledOnce();
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST" });
  });

  it("rejects incomplete requests before calling the webhook", async () => {
    vi.stubEnv("LISTINGKIT_DEMO_WEBHOOK_URL", "https://webhook.example.test/send");
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);

    const response = await POST(new Request("http://localhost/api/demo-requests", {
      method: "POST",
      body: JSON.stringify({ name: "李明", company: "示例店铺", contact: "" }),
    }));

    expect(response.status).toBe(400);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("forwards a compact contact-panel request to the configured webhook", async () => {
    vi.stubEnv("LISTINGKIT_DEMO_WEBHOOK_URL", "https://webhook.example.test/send");
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ errcode: 0 }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    const response = await POST(new Request("http://localhost/api/demo-requests", {
      method: "POST",
      body: JSON.stringify({ type: "contact", contact: "13800138000", message: "想了解供应链接入。" }),
    }));

    expect(response.status).toBe(200);
    expect(fetchMock).toHaveBeenCalledOnce();
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST" });
  });

  it.each([undefined, "2"])("rejects an oversized stream even with content-length %s", async (length) => {
    vi.stubEnv("LISTINGKIT_DEMO_WEBHOOK_URL", "https://webhook.example.test/send");
    const fetchMock = vi.fn(), cancel = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const bytes = new TextEncoder().encode(JSON.stringify({ type: "contact", contact: "测试".repeat(3000) }));
    const body = new ReadableStream({
      start(controller) {
        controller.enqueue(bytes.subarray(0, 8192));
        controller.enqueue(bytes.subarray(8192, -1));
        controller.enqueue(bytes.subarray(-1));
        controller.close();
      },
      cancel,
    });
    const response = await POST(new Request("http://localhost/api/demo-requests", {
      method: "POST",
      headers: length ? { "Content-Length": length } : undefined,
      body,
      duplex: "half",
    } as RequestInit & { duplex: "half" }));
    expect(response.status).toBe(413);
    expect(cancel).toHaveBeenCalledOnce();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("rejects an empty body without calling the webhook", async () => {
    vi.stubEnv("LISTINGKIT_DEMO_WEBHOOK_URL", "https://webhook.example.test/send");
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    expect((await POST(new Request("http://localhost/api/demo-requests", { method: "POST" }))).status).toBe(400);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("limits a client and lets it submit again after the window", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-01-01T00:00:00Z"));
    vi.stubEnv("LISTINGKIT_DEMO_WEBHOOK_URL", "https://webhook.example.test/send");
    const fetchMock = vi.fn(async () => Response.json({ errcode: 0 }));
    vi.stubGlobal("fetch", fetchMock);
    const submit = (ip: string) => POST(new Request("http://localhost/api/demo-requests", {
      method: "POST",
      headers: { "X-Real-IP": ip },
      body: JSON.stringify({ type: "contact", contact: "hello@example.com" }),
    }));
    for (let i = 0; i < 5; i++) expect((await submit("192.0.2.1")).status).toBe(200);
    const limited = await submit("192.0.2.1");
    expect(limited.status).toBe(429);
    expect(limited.headers.get("Retry-After")).toBe("60");
    expect(fetchMock).toHaveBeenCalledTimes(5);
    expect((await submit("192.0.2.2")).status).toBe(200);
    vi.setSystemTime(new Date("2026-01-01T00:01:00Z"));
    expect((await submit("192.0.2.1")).status).toBe(200);
  });
});
