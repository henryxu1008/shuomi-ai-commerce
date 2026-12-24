import { lookup } from "node:dns/promises";
import { get as httpGet, type IncomingMessage } from "node:http";
import { get as httpsGet } from "node:https";
import { BlockList, isIP } from "node:net";

import { NextRequest, NextResponse } from "next/server";

import {
  logRequestWarn,
  newRequestLogId,
} from "@/lib/server/request-log";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

const MAX_IMAGE_BYTES = 25 * 1024 * 1024;
const MAX_TRIAL_IMAGE_BYTES = 3 * 1024 * 1024;
const MAX_REDIRECTS = 3;
const IMAGE_TIMEOUT_MS = 10_000;
const AMAZON_IMAGE_HOSTS = [
  "m.media-amazon.com",
  "images-na.ssl-images-amazon.com",
  "images-eu.ssl-images-amazon.com",
  "images-fe.ssl-images-amazon.com",
];
export const DEFAULT_ALLOWED_HOSTS = [
  ...AMAZON_IMAGE_HOSTS,
  "cbu01.alicdn.com",
  "cdn.sdspod.com",
  "e.sdspod.com",
  "img.sdspod.com",
  "sdspod.com",
  "oss.shuomiai.com",
  "cos-1303159911.cos.na-ashburn.myqcloud.com",
  "shuomi-1303159911.cos.ap-hongkong.myqcloud.com",
];
const REQUEST_HEADERS = {
  Accept: "image/avif,image/webp,image/png,image/jpeg,image/gif",
  "Accept-Encoding": "identity",
  Referer: "",
  "User-Agent":
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147 Safari/537.36",
};

function allowedHosts() {
  const configured = process.env.IMAGE_PROXY_ALLOWED_HOSTS?.split(",") ?? [];
  const privateHosts = allowPrivateHosts()
    ? ["127.0.0.1", "localhost", "::1"]
    : [];
  return [...DEFAULT_ALLOWED_HOSTS, ...privateHosts, ...configured]
    .map((host) => host.trim().toLowerCase())
    .filter(Boolean);
}

function allowPrivateHosts() {
  return (
    process.env.IMAGE_PROXY_ALLOW_PRIVATE === "1" ||
    process.env.NODE_ENV !== "production"
  );
}

function hostMatches(hostname: string, allowedHost: string) {
  if (AMAZON_IMAGE_HOSTS.includes(allowedHost)) return hostname === allowedHost;
  return hostname === allowedHost || hostname.endsWith(`.${allowedHost}`);
}

const blockedAddresses = new BlockList();
for (const [address, prefix] of [
  ["0.0.0.0", 8], ["10.0.0.0", 8], ["127.0.0.0", 8], ["100.64.0.0", 10],
  ["169.254.0.0", 16], ["172.16.0.0", 12], ["192.168.0.0", 16],
  ["198.18.0.0", 15], ["224.0.0.0", 3],
] as const) {
  blockedAddresses.addSubnet(address, prefix);
}
blockedAddresses.addAddress("::", "ipv6");
blockedAddresses.addAddress("::1", "ipv6");
blockedAddresses.addSubnet("fc00::", 7, "ipv6");
blockedAddresses.addSubnet("fe80::", 10, "ipv6");
blockedAddresses.addSubnet("ff00::", 8, "ipv6");

function isBlockedAddress(address: string) {
  const family = isIP(address);
  return !family || blockedAddresses.check(address, family === 4 ? "ipv4" : "ipv6");
}

// This admits an exact server-produced source object, never a private host list.
function isSourceMediaTrialURL(raw: string) {
  const base=process.env.IMAGE_PROXY_SOURCE_MEDIA_TRIAL_BASE ?? "";
  const match=/^https:\/\/localhost:([1-9][0-9]{0,4})\/source-media-assets\/([a-z0-9][a-z0-9-]{1,61}[a-z0-9])$/.exec(base);
  if(!match||Number(match[1])>65535||!raw.startsWith(`${base}/product-source/`))return false;
  return /^[a-f0-9]{64}\/[a-f0-9]{64}$/.test(raw.slice(`${base}/product-source/`.length));
}

function isLoopbackAddress(address: string) {
  return address==="::1" || (isIP(address)===4 && address.startsWith("127."));
}

function validateImageURL(url: URL, sourceTrial: boolean) {
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    return "unsupported_protocol";
  }
  if (url.username || url.password) return "invalid_url";
  if (sourceTrial) {
    return url.protocol === "https:" && url.hostname === "localhost" ? "" : "host_not_allowed";
  }
  const hostname = url.hostname.replace(/^\[(.*)\]$/, "$1");
  if (!allowedHosts().some((allowedHost) => hostMatches(hostname, allowedHost))) {
    return "host_not_allowed";
  }
  return "";
}

async function resolveAddresses(url: URL, signal: AbortSignal) {
  signal.throwIfAborted();
  const hostname = url.hostname.replace(/^\[(.*)\]$/, "$1");
  const family = isIP(hostname);
  if (family) return [{ address: hostname, family }];

  let onAbort: () => void = () => {};
  try {
    return await Promise.race([
      lookup(hostname, { all: true, verbatim: true }),
      new Promise<never>((_, reject) => {
        onAbort = () => reject(signal.reason);
        signal.addEventListener("abort", onAbort, { once: true });
      }),
    ]);
  } finally {
    signal.removeEventListener("abort", onAbort);
  }
}

async function fetchValidatedImage(url: URL, sourceTrial: boolean, signal: AbortSignal) {
  let current = url;
  for (let redirect = 0; redirect <= MAX_REDIRECTS; redirect += 1) {
    const validationError = validateImageURL(current, sourceTrial);
    if (validationError) {
      return { error: validationError, response: null };
    }

    const addresses = await resolveAddresses(current, signal);
    if (addresses.length === 0 || addresses.some(({ address }) =>
      sourceTrial ? !isLoopbackAddress(address) : !allowPrivateHosts() && isBlockedAddress(address)
    )) {
      return { error: "host_not_allowed", response: null };
    }

    signal.throwIfAborted();
    const get = current.protocol === "https:" ? httpsGet : httpGet;
    const response = await new Promise<IncomingMessage>((resolve, reject) => {
      get(current, {
        agent: false,
        headers: REQUEST_HEADERS,
        signal,
        rejectUnauthorized: true,
        lookup: (_hostname, options, callback) => {
          if (options.all) callback(null, addresses);
          else callback(null, addresses[0].address, addresses[0].family);
        },
      }, resolve).once("error", reject);
    });

    const status = response.statusCode ?? 502;
    if (status >= 300 && status < 400) {
      response.destroy();
      const location = response.headers.location;
      if (sourceTrial || !location) {
        return { error: "invalid_redirect", response: null };
      }
      try {
        current = new URL(location, current);
      } catch {
        return { error: "invalid_redirect", response: null };
      }
      continue;
    }

    return { error: "", response };
  }

  return { error: "too_many_redirects", response: null };
}

function bitmapType(body: Buffer, sourceTrial: boolean) {
  if (body.subarray(0, 3).equals(Buffer.from([0xff, 0xd8, 0xff]))) return "image/jpeg";
  if (body.subarray(0, 8).equals(Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]))) return "image/png";
  if (sourceTrial) return null;
  const signature = body.toString("latin1", 0, 6);
  if (signature === "GIF87a" || signature === "GIF89a") return "image/gif";
  if (body.toString("latin1", 0, 4) === "RIFF" && body.toString("latin1", 8, 12) === "WEBP") return "image/webp";
  if (body.length >= 16 && body.toString("latin1", 4, 8) === "ftyp") {
    const end = body.readUInt32BE(0);
    if (end >= 16 && end <= body.length && end % 4 === 0) {
      const isAvifBrand = (offset: number) => {
        const brand = body.toString("latin1", offset, offset + 4);
        return brand === "avif" || brand === "avis";
      };
      if (isAvifBrand(8)) return "image/avif";
      for (let offset = 16; offset < end; offset += 4) {
        if (isAvifBrand(offset)) return "image/avif";
      }
    }
  }
  return null;
}

function tooLarge() {
  return NextResponse.json(
    { error: "image_too_large", message: "Image is too large for preview." },
    { status: 413 },
  );
}

function timedOut() {
  return NextResponse.json(
    { error: "image_fetch_timeout", message: "Image fetch timed out." },
    { status: 504 },
  );
}

export async function GET(request: NextRequest) {
  const requestId = newRequestLogId();
  const startedAt = Date.now();
  const rawUrl = request.nextUrl.searchParams.get("url")?.trim();
  if (!rawUrl) {
    return NextResponse.json(
      { error: "missing_url", message: "Image URL is required." },
      { status: 400 },
    );
  }

  let url: URL;
  try {
    url = new URL(rawUrl);
  } catch {
    return NextResponse.json(
      { error: "invalid_url", message: "Image URL is invalid." },
      { status: 400 },
    );
  }

  const sourceTrial = isSourceMediaTrialURL(rawUrl);
  const signal = AbortSignal.timeout(IMAGE_TIMEOUT_MS);
  const result = await fetchValidatedImage(url, sourceTrial, signal).catch((error: unknown) => ({
    error: error instanceof Error ? `fetch_failed:${error.message}` : "image_fetch_failed",
    response: null,
  }));
  if (signal.aborted) {
    result.response?.destroy();
    return timedOut();
  }
  const { error: proxyError, response: upstream } = result;
  if (proxyError || !upstream) {
    logRequestWarn("image proxy rejected request", {
      requestId,
      host: url.hostname,
      status: 400,
      durationMs: Date.now() - startedAt,
      error: proxyError || "image_fetch_failed",
    });
    return NextResponse.json(
      { error: proxyError || "image_fetch_failed", message: "Image URL is not allowed." },
      { status: 400 },
    );
  }

  const status = upstream.statusCode ?? 502;
  if (status < 200 || status >= 300) {
    upstream.destroy();
    logRequestWarn("image proxy upstream failed", {
      requestId,
      host: url.hostname,
      status,
      durationMs: Date.now() - startedAt,
    });
    return NextResponse.json(
      {
        error: "image_fetch_failed",
        message: `Image fetch failed: ${status}`,
        url: url.toString(),
      },
      { status },
    );
  }

  const contentLength = Number(upstream.headers["content-length"] ?? 0);
  const maxBytes = sourceTrial ? MAX_TRIAL_IMAGE_BYTES : MAX_IMAGE_BYTES;
  if (contentLength > maxBytes) {
    upstream.destroy();
    return tooLarge();
  }

  const chunks: Buffer[] = [];
  let bytes = 0;
  try {
    for await (const chunk of upstream) {
      bytes += chunk.length;
      if (bytes > maxBytes) {
        upstream.destroy();
        return tooLarge();
      }
      chunks.push(chunk);
    }
  } catch (error) {
    if (signal.aborted) return timedOut();
    const message = error instanceof Error ? error.message : "image body read failed";
    logRequestWarn("image proxy body read failed", {
      requestId,
      host: url.hostname,
      status: 502,
      durationMs: Date.now() - startedAt,
      error: message,
    });
    return NextResponse.json(
      { error: "image_body_unavailable", message },
      { status: 502 },
    );
  }
  if (signal.aborted) return timedOut();
  const body = Buffer.concat(chunks, bytes);
  const contentType = bitmapType(body, sourceTrial);
  const declaredType = upstream.headers["content-type"]?.split(";", 1)[0].trim().toLowerCase();
  if (!contentType || (declaredType !== undefined && declaredType !== contentType)) {
    return NextResponse.json(
      { error: "image_type_not_allowed", message: "Image type is not allowed." },
      { status: 400 },
    );
  }

  const durationMs = Date.now() - startedAt;
  if (durationMs > 5_000) {
    logRequestWarn("image proxy slow response", {
      requestId,
      host: url.hostname,
      status,
      durationMs,
      bytes: body.byteLength,
    });
  }

  return new NextResponse(body, {
    headers: {
      "Cache-Control": "no-store",
      "Content-Type": contentType,
      "X-Content-Type-Options": "nosniff",
    },
  });
}
