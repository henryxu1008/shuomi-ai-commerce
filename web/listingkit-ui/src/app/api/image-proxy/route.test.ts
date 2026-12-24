import { EventEmitter } from "node:events";
import { Readable } from "node:stream";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NextRequest } from "next/server";

import { DEFAULT_ALLOWED_HOSTS, GET } from "./route";
const state=vi.hoisted(()=>({lookup:vi.fn(),fetch:vi.fn(),dial:vi.fn(),connected:vi.fn()}));
vi.mock("node:dns/promises",()=>({lookup:state.lookup,default:{lookup:state.lookup}}));
vi.mock("node:http",()=>({get:state.dial}));
vi.mock("node:https",()=>({get:state.dial}));
vi.mock("@/lib/server/request-log",()=>({logRequestWarn:vi.fn(),newRequestLogId:()=>"test"}));
const png = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]);
function upstream(chunks: Buffer[], headers: Record<string, string> = {}, statusCode = 200) {
 return Object.assign(Readable.from(chunks), {headers, statusCode});
}
beforeEach(()=>{
 vi.stubEnv("NODE_ENV","production");vi.stubEnv("IMAGE_PROXY_ALLOW_PRIVATE","");vi.stubEnv("IMAGE_PROXY_ALLOWED_HOSTS","");
 vi.stubGlobal("fetch",vi.fn().mockRejectedValue(new Error("Unexpected unpinned fetch")));
 state.lookup.mockReset().mockResolvedValue([{address:"203.0.113.10",family:4}]);
 state.fetch.mockReset().mockImplementation(()=>upstream([png],{"content-type":"image/png"}));
 state.connected.mockReset();
 state.dial.mockReset().mockImplementation((url,options,callback)=>{
  const request=new EventEmitter();
  const abort=()=>request.emit("error",options.signal.reason);
  options.signal.addEventListener("abort",abort,{once:true});
  queueMicrotask(()=>{
   options.lookup(url.hostname, {all:true}, (error: Error | null, addresses: unknown) => {
    if (error) request.emit("error", error);
    else state.connected(addresses);
   });
   const response=state.fetch();
   if(!response)return;
   options.signal.removeEventListener("abort",abort);
   options.signal.addEventListener("abort",()=>response.destroy(options.signal.reason),{once:true});
   callback(response);
  });
  return request;
 });
});
afterEach(()=>{vi.unstubAllEnvs();vi.unstubAllGlobals();vi.restoreAllMocks();});
const preview=(url:string)=>GET(new NextRequest(`https://app.example/api/image-proxy?url=${encodeURIComponent(url)}`));

describe("image proxy default allowlist", () => {
  it("includes the COS hosts used by Studio image URLs", () => {
    expect(DEFAULT_ALLOWED_HOSTS).toEqual(
      expect.arrayContaining([
        "cos-1303159911.cos.na-ashburn.myqcloud.com",
        "shuomi-1303159911.cos.ap-hongkong.myqcloud.com",
        "cbu01.alicdn.com",
      ]),
    );
  });
});

it.each(["m.media-amazon.com","images-na.ssl-images-amazon.com","images-eu.ssl-images-amazon.com","images-fe.ssl-images-amazon.com"])("previews admitted Amazon evidence from %s",async host=>{
 const response=await preview(`https://${host}/images/I/source.jpg`);
 expect(response.status).toBe(200);
 expect(response.headers.get("Content-Type")).toBe("image/png");
 expect(response.headers.get("X-Content-Type-Options")).toBe("nosniff");
 expect(Buffer.from(await response.arrayBuffer())).toEqual(png);
 expect(state.fetch).toHaveBeenCalledOnce();
});
it.each(["arbitrary.example","m.media-amazon.com.evil.example","sub.m.media-amazon.com"])("rejects a host outside the admitted Amazon image set: %s",async host=>{
 expect((await preview(`https://${host}/x.jpg`)).status).toBe(400);
 expect(state.fetch).not.toHaveBeenCalled();
});
it("rejects private DNS answers and redirects away from the allowed source",async()=>{
 state.lookup.mockResolvedValueOnce([{address:"127.0.0.1",family:4}]);
 expect((await preview("https://m.media-amazon.com/x.jpg")).status).toBe(400);
 expect(state.fetch).not.toHaveBeenCalled();
 state.fetch.mockReturnValueOnce(upstream([],{location:"https://arbitrary.example/x.jpg"},302));
 expect((await preview("https://m.media-amazon.com/x.jpg")).status).toBe(400);
 expect(state.fetch).toHaveBeenCalledOnce();
});

const sourceTrialBase="https://localhost:39744/source-media-assets/source-media-trial";
const sourceTrialImage=`${sourceTrialBase}/product-source/${"a".repeat(64)}/${"b".repeat(64)}`;
it("allows only the configured source-media object in production without the general private switch",async()=>{
 vi.stubEnv("IMAGE_PROXY_SOURCE_MEDIA_TRIAL_BASE",sourceTrialBase);
 state.lookup.mockResolvedValue([{address:"127.0.0.1",family:4},{address:"::1",family:6}]);
 expect((await preview(sourceTrialImage)).status).toBe(200);
 expect(state.fetch).toHaveBeenCalledOnce();
 expect(state.dial.mock.calls[0][0].hostname).toBe("localhost");
 expect(state.dial.mock.calls[0][1].headers).not.toHaveProperty("Authorization");
 expect(state.dial.mock.calls[0][1].headers).not.toHaveProperty("Cookie");
});
it.each([
 sourceTrialImage.replace("39744","39745"),sourceTrialImage.replace("localhost","127.0.0.1"),
 sourceTrialImage.replace("source-media-trial","other-bucket"),`${sourceTrialImage}?download=1`,`${sourceTrialImage}#x`,
 `${sourceTrialBase}/../source-media-trial/product-source/${"a".repeat(64)}/${"b".repeat(64)}`,
 `${sourceTrialBase}/product-source/${"a".repeat(64)}/${"b".repeat(64)}%2fextra`,
 "https://localhost:39744/api/v1/context","https://localhost:39744/source-media-assets/source-media-trial/",
])("does not admit a different private target through the source-media trial: %s",async url=>{
 vi.stubEnv("IMAGE_PROXY_SOURCE_MEDIA_TRIAL_BASE",sourceTrialBase);
 state.lookup.mockResolvedValue([{address:"127.0.0.1",family:4}]);
 expect((await preview(url)).status).toBe(400);expect(state.fetch).not.toHaveBeenCalled();
});
it("requires loopback resolution and refuses redirects or non-source file types",async()=>{
 vi.stubEnv("IMAGE_PROXY_SOURCE_MEDIA_TRIAL_BASE",sourceTrialBase);
 expect((await preview(sourceTrialImage)).status).toBe(400);expect(state.fetch).not.toHaveBeenCalled();
 state.lookup.mockResolvedValue([{address:"127.0.0.1",family:4}]);
 state.fetch.mockReturnValueOnce(upstream([],{location:sourceTrialImage},302));
 expect((await preview(sourceTrialImage)).status).toBe(400);expect(state.fetch).toHaveBeenCalledOnce();
 state.fetch.mockReturnValueOnce(upstream([Buffer.from("<svg/>")],{"content-type":"image/svg+xml"}));
 expect((await preview(sourceTrialImage)).status).toBe(400);
});
it("keeps the production source-media exception disabled by default",async()=>{
 state.lookup.mockResolvedValue([{address:"127.0.0.1",family:4}]);
 expect((await preview(sourceTrialImage)).status).toBe(400);expect(state.fetch).not.toHaveBeenCalled();
});

const amazonImage = "https://m.media-amazon.com/x.jpg";

it.each([
 ["<html>not an image</html>", "text/html"],
 ["<svg/>", "image/svg+xml"],
 ["not an image", "image/png"],
])("rejects invalid image content: %s", async (content, type) => {
 state.fetch.mockReturnValueOnce(upstream([Buffer.from(content)], {"content-type":type}));
 expect((await preview(amazonImage)).status).toBe(400);
});

it("rejects a MIME mismatch and derives MIME when the header is absent", async () => {
 state.fetch.mockReturnValueOnce(upstream([png], {"content-type":"image/jpeg"}));
 expect((await preview(amazonImage)).status).toBe(400);
 state.fetch.mockReturnValueOnce(upstream([]));
 expect((await preview(amazonImage)).status).toBe(400);
 state.fetch.mockReturnValueOnce(upstream([png.subarray(0, 3), png.subarray(3)]));
 const response = await preview(amazonImage);
 expect(response.status).toBe(200);
 expect(response.headers.get("content-type")).toBe("image/png");
});

it.each([false, true])("bounds chunked bodies at the limit (trial=%s)", async (trial) => {
 if (trial) {
  vi.stubEnv("IMAGE_PROXY_SOURCE_MEDIA_TRIAL_BASE", sourceTrialBase);
  state.lookup.mockResolvedValue([{address:"127.0.0.1",family:4}]);
 }
 const url = trial ? sourceTrialImage : amazonImage;
 const mib = 1024 * 1024;
 const limit = trial ? 3 * mib : 25 * mib;
 const chunks = [png, ...Array.from({length:limit / mib - 1}, () => Buffer.alloc(mib)), Buffer.alloc(mib - png.length)];
 state.fetch.mockReturnValueOnce(upstream(chunks));
 expect((await preview(url)).status).toBe(200);
 const tooLarge = upstream([...chunks, Buffer.alloc(1), Buffer.alloc(1)]);
 state.fetch.mockReturnValueOnce(tooLarge);
 expect((await preview(url)).status).toBe(413);
 expect(tooLarge.destroyed).toBe(true);
});

it("rejects an oversized Content-Length without reading the body", async () => {
 const body = upstream([png], {"content-length":String(25 * 1024 * 1024 + 1)});
 const read = vi.spyOn(body, "read");
 state.fetch.mockReturnValueOnce(body);
 expect((await preview(amazonImage)).status).toBe(413);
 expect(read).not.toHaveBeenCalled();
 expect(body.destroyed).toBe(true);
});

it.each(["dns", "connection", "body"])("applies the deadline during %s", async stage => {
 const controller = new AbortController();
 vi.spyOn(AbortSignal, "timeout").mockReturnValue(controller.signal);
 const body = Object.assign(new Readable({read(){}}), {headers:{},statusCode:200});
 if (stage === "dns") state.lookup.mockReturnValueOnce(new Promise(()=>{}));
 else state.fetch.mockReturnValueOnce(stage === "connection" ? undefined : body);
 const pending = preview(amazonImage);
 await new Promise(resolve=>setImmediate(resolve));
 controller.abort();
 expect((await pending).status).toBe(504);
 if (stage === "body") expect(body.destroyed).toBe(true);
});

it("pins the validated address while preserving the hostname on every hop", async () => {
 state.lookup.mockResolvedValueOnce([{address:"203.0.113.10",family:4}])
  .mockResolvedValueOnce([{address:"203.0.113.11",family:4}]);
 state.fetch.mockReturnValueOnce(upstream([], {location:"https://images-na.ssl-images-amazon.com/x.jpg"}, 302));
 expect((await preview(amazonImage)).status).toBe(200);
 expect(state.lookup).toHaveBeenCalledTimes(2);
 for (const [index, hostname] of ["m.media-amazon.com", "images-na.ssl-images-amazon.com"].entries()) {
  const [url,options] = state.dial.mock.calls[index];
  expect(url.hostname).toBe(hostname);
  expect(options.agent).toBe(false);
  expect(options.rejectUnauthorized).toBe(true);
  expect(state.connected).toHaveBeenNthCalledWith(index + 1, [{address:`203.0.113.${index + 10}`,family:4}]);
  const selected = vi.fn();
  options.lookup(hostname, {}, selected);
  expect(selected).toHaveBeenCalledWith(null, `203.0.113.${index + 10}`, 4);
 }
 expect(state.lookup).toHaveBeenCalledTimes(2);
});

it("does not connect when a redirect target resolves to a blocked address", async () => {
 state.lookup.mockResolvedValueOnce([{address:"203.0.113.10",family:4}])
  .mockResolvedValueOnce([{address:"::ffff:a00:1",family:6}]);
 state.fetch.mockReturnValueOnce(upstream([], {location:"https://images-na.ssl-images-amazon.com/x.jpg"}, 302));
 expect((await preview(amazonImage)).status).toBe(400);
 expect(state.dial).toHaveBeenCalledOnce();
});
