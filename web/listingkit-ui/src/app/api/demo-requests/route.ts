import { isIP } from "node:net";
import { NextResponse } from "next/server";

export const runtime = "nodejs";

const MAX_MESSAGE_LENGTH = 1_000;
const MAX_TEXT_LENGTH = 160;
const MAX_BODY_BYTES = 16 * 1024;
const WINDOW_MS = 60_000;
const CLIENT_LIMIT = 5;
const PROCESS_LIMIT = 60;
const submissions = new Map<string, number>();
let windowEnd = 0;
let total = 0;

function retryAfter(request: Request): number | undefined {
  const now = Date.now();
  if (now >= windowEnd) {
    windowEnd = now + WINDOW_MS;
    total = 0;
    submissions.clear();
  }
  // Managed ingress overwrites X-Real-IP. The process cap also applies
  // when no trusted ingress is present, regardless of forwarded headers.
  const ip = request.headers.get("x-real-ip");
  const client = ip && isIP(ip) && !ip.includes("%") ? ip : "";
  const count = submissions.get(client) ?? 0;
  if (total >= PROCESS_LIMIT || count >= CLIENT_LIMIT) return Math.ceil((windowEnd - now) / 1000);
  total++;
  submissions.set(client, count + 1);
}

class BodyTooLarge extends Error {}

async function readPayload(request: Request): Promise<unknown> {
  const reader = request.body?.getReader();
  if (!reader) throw new Error("Missing request body");
  const decoder = new TextDecoder("utf-8", { fatal: true });
  let bytes = 0;
  let text = "";
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return JSON.parse(text + decoder.decode());
      bytes += value.byteLength;
      if (bytes > MAX_BODY_BYTES) throw new BodyTooLarge();
      text += decoder.decode(value, { stream: true });
    }
  } catch (error) {
    void reader.cancel().catch(() => undefined);
    throw error;
  } finally {
    reader.releaseLock();
  }
}

function text(value: unknown, maxLength = MAX_TEXT_LENGTH) {
  return typeof value === "string" ? value.trim().slice(0, maxLength) : "";
}

function list(value: unknown) {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is string => typeof item === "string")
    .map((item) => item.trim().slice(0, 40))
    .filter(Boolean)
    .slice(0, 8);
}

export async function POST(request: Request) {
  const webhook = process.env.LISTINGKIT_DEMO_WEBHOOK_URL?.trim();
  if (!webhook) {
    return NextResponse.json({ error: "Demo request delivery is not configured." }, { status: 503 });
  }

  let payload: unknown;
  try {
    payload = await readPayload(request);
  } catch (error) {
    if (error instanceof BodyTooLarge) {
      return NextResponse.json({ error: "Request is too large." }, { status: 413 });
    }
    return NextResponse.json({ error: "Invalid request." }, { status: 400 });
  }

  if (!payload || typeof payload !== "object") {
    return NextResponse.json({ error: "Invalid request." }, { status: 400 });
  }

  const input = payload as Record<string, unknown>;
  const type = text(input.type, 32);
  const name = text(input.name, 80);
  const company = text(input.company, 120);
  const contact = text(input.contact, 160);
  const platforms = list(input.platforms);
  const message = text(input.message, MAX_MESSAGE_LENGTH);

  if (type === "contact" && !contact) {
    return NextResponse.json({ error: "Please provide a contact method." }, { status: 400 });
  }

  if (type !== "contact" && (!name || !company || !contact || platforms.length === 0)) {
    return NextResponse.json({ error: "Please complete the required fields." }, { status: 400 });
  }

  const retry = retryAfter(request);
  if (retry !== undefined) {
    return NextResponse.json({ error: "Too many requests. Please try again later." }, {
      status: 429,
      headers: { "Retry-After": String(retry) },
    });
  }

  const content = type === "contact"
    ? ["【硕米智能引擎 联系咨询】", `联系方式：${contact}`, `需求说明：${message || "未填写"}`].join("\n")
    : [
      "【ListingKit 预约演示】",
      `联系人：${name}`,
      `公司/店铺：${company}`,
      `联系方式：${contact}`,
      `目标渠道：${platforms.join("、")}`,
      `需求说明：${message || "未填写"}`,
    ].join("\n");

  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 10_000);
  try {
    const response = await fetch(webhook, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ msgtype: "text", text: { content } }),
      signal: controller.signal,
    });
    const result = await response.json().catch(() => null) as { errcode?: number } | null;
    if (!response.ok || result?.errcode !== 0) {
      console.error("Demo request webhook rejected the request.", { status: response.status, errcode: result?.errcode });
      return NextResponse.json({ error: "Unable to submit your request. Please try again." }, { status: 502 });
    }
  } catch (error) {
    console.error("Demo request webhook failed.", error);
    return NextResponse.json({ error: "Unable to submit your request. Please try again." }, { status: 502 });
  } finally {
    clearTimeout(timeout);
  }

  return NextResponse.json({ ok: true });
}
