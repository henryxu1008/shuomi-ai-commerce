// @vitest-environment node
import { NextRequest } from "next/server";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { POST, GET } from "@/app/api/product/text-proposals/[proposal_id]/draft/route";
import { requestReviewDraft } from "@/lib/api/product-review-draft";
import { ProductTitleReviewError } from "@/lib/api/product-title-review-client";

vi.mock("@/auth", () => ({
  serverAuth: (handle: (req: NextRequest) => Promise<Response>) => (req: NextRequest) => handle(req),
}));
vi.mock("./zitadel-server-token", () => ({ readZitadelServerAccessToken: () => "server-token" }));
vi.mock("./zitadel-auth", async original => ({
  ...await original<typeof import("./zitadel-auth")>(), readZitadelIdentityFromSession: () => ({ userId: "actor" }),
}));

const scope = { userId:"actor", organizationId:"B", memberId:"member", proposalId:"50576531-a9f9-4314-8925-5db2fdc5bb8d" };
const path = `/api/product/text-proposals/${scope.proposalId}/draft`;
const read = { action:"read", product_key:"product", base_version:"9007199254740993", expected_revision:"1", expected_state:"pending" } as const;
const mutation_id = "801e6569-2913-4326-8bae-22b6e1ab6f6f";
const save = { ...read, action:"save", draft_version:"0", mutation_id, values:{ title:" 储存盒 " } } as const;
const saved = { draft_version:"1", mutation_id, values:save.values };
const expected = { "X-Expected-User-ID":"actor", "X-Expected-Organization-ID":"B", "X-Expected-Member-ID":"member" };
const server = vi.fn();
beforeEach(() => {
  vi.stubEnv("PRODUCT_REVIEW_API_ORIGIN", "http://127.0.0.1:9999");
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL", "https://console.test");
  vi.stubGlobal("fetch", server);
});
afterEach(() => { vi.unstubAllEnvs(); vi.unstubAllGlobals(); server.mockReset(); });

function request(body = JSON.stringify(read), url = path) {
  return new NextRequest("https://console.test"+url, { method:"POST", body, headers:{
    ...expected, Cookie:"shuomi_effective_organization=B", Origin:"https://console.test", "Content-Type":"application/json",
    Authorization:"Bearer browser", "X-User-Roles":"admin", "X-Requested-Organization-ID":"A",
  } });
}

it("authenticates draft reads and writes and sends only the verified request scope and original edits", async () => {
  const clear = { ...read, action:"clear", draft_version:"1", mutation_id };
  for (const [input, result] of [[read, {draft_version:"0"}], [save, saved], [clear, {draft_version:"2",mutation_id}]] as const) {
    server.mockResolvedValueOnce(Response.json(result));
    const response = await POST(request(JSON.stringify(input)));
    expect(await response.json()).toEqual(result);
    expect(response.headers.get("cache-control")).toContain("no-store");
    const [url, init] = server.mock.calls.at(-1)!;
    expect(String(url)).toBe("http://127.0.0.1:9999"+path);
    expect(init).toMatchObject({ method:"POST", cache:"no-store", redirect:"manual" });
    expect(JSON.parse(init.body)).toEqual(input);
    expect(Object.fromEntries(init.headers)).toEqual({
      accept:"application/json", authorization:"Bearer server-token", "content-type":"application/json",
      "x-requested-organization-id":"B", "x-expected-organization-id":"B", "x-expected-user-id":"actor", "x-expected-member-id":"member",
    });
  }
});

it("blocks missing or duplicate identity, changed account or enterprise, cross-site and unadmitted requests", async () => {
  expect((await GET()).status).toBe(405);
  for (const [name, value] of Object.entries(expected)) {
    const missing = request(); missing.headers.delete(name);
    expect((await POST(missing)).status).toBe(409);
    const duplicate = request(); duplicate.headers.append(name, value);
    expect((await POST(duplicate)).status).toBe(409);
  }
  for (const [name,value] of Object.entries({ "X-Expected-User-ID":"previous-user", Cookie:"shuomi_effective_organization=A",
      Origin:"https://other.test", "Idempotency-Key":"approval", "Content-Encoding":"gzip", "Content-Type":"text/plain" })) {
    const req = request(); req.headers.set(name,value);
    expect((await POST(req)).status).toBeGreaterThanOrEqual(400);
  }
  for (const body of [
    JSON.stringify({...read,draft_version:"0"}), JSON.stringify({...save,action:"clear"}), JSON.stringify({...read,expected_revision:1}),
    JSON.stringify({...save,member:"other"}), JSON.stringify({...save,values:{ title:null }}), JSON.stringify({...save, values:{ token:"secret" }}),
    JSON.stringify(read).replace("{", '{"action":"read",'),
  ]) expect((await POST(request(body))).status).toBe(400);
  expect((await POST(request(undefined,path+"?actor=other"))).status).toBe(400);
  expect((await POST(request(undefined,path+"/receipt"))).status).toBe(400);
  expect((await POST(request(" ".repeat(262145)))).status).toBe(413);
  expect(server).not.toHaveBeenCalled();
});

it("never confirms a changed save, unknown response or late version, and preserves exact conflicts", async () => {
  for (const invalid of [{...saved,draft_version:"2"}, {...saved,values:{ title:"other" }}, {...saved,mutation_id:scope.proposalId}, {...saved,token:"secret"}]) {
    server.mockResolvedValueOnce(Response.json(invalid));
    const response = await POST(request(JSON.stringify(save)));
    expect(await response.json()).toMatchObject({ code:"RESULT_UNVERIFIED", outcome:"unknown" });
  }
  server.mockResolvedValueOnce(Response.json({error:"operation_conflict"},{status:409}));
  expect((await POST(request(JSON.stringify(save)))).status).toBe(409);
  expect(server).toHaveBeenCalledTimes(5);
});

it("sends one private client request with all three expected identities and no formal operation key", async () => {
  const values = {description:"正文\n".repeat(18000)};
  const result = { ...saved, values, scope:"all" };
  server.mockResolvedValueOnce(Response.json(result));
  const input = { ...save, values, scope:"all" };
  expect(await requestReviewDraft({ ...scope,input })).toEqual(result);
  const [url,init] = server.mock.calls[0];
  expect(url).toBe(path);
  expect(init).toMatchObject({ method:"POST", credentials:"same-origin", cache:"no-store", redirect:"error" });
  expect(JSON.parse(init.body)).toEqual(input);
  const headers = new Headers(init.headers);
  for (const [name,value] of Object.entries(expected)) expect(headers.get(name)).toBe(value);
  expect(headers.has("Idempotency-Key")).toBe(false);
  await expect(requestReviewDraft({ ...scope, memberId:"",input:read })).rejects.toBeInstanceOf(ProductTitleReviewError);
  expect(server).toHaveBeenCalledOnce();
});

it("uses the existing typed error and never retries on conflict or lost response", async () => {
  server.mockResolvedValueOnce(Response.json({error:"operation_conflict"},{status:409})).mockRejectedValueOnce(new Error("lost"));
  await expect(requestReviewDraft({...scope,input:save})).rejects.toMatchObject({status:409,code:"operation_conflict",outcome:"rejected"});
  await expect(requestReviewDraft({...scope,input:save})).rejects.toMatchObject({code:"RESULT_UNVERIFIED",outcome:"unknown"});
  expect(server).toHaveBeenCalledTimes(2);
});

it("rejects incomplete scope bindings and marks oversized edits as unsent", async () => {
  const wrong = { ...save, values: { description:"unscoped" } };
  await expect(requestReviewDraft({ ...scope, input:wrong })).rejects.toMatchObject({ status:400, outcome:"not_sent" });
  const large = { ...save, values: { title:"中".repeat(90000) } };
  await expect(requestReviewDraft({ ...scope, input:large })).rejects.toMatchObject({ status:413, outcome:"not_sent" });
  expect(server).not.toHaveBeenCalled();
  server.mockResolvedValueOnce(Response.json({ ...saved, scope:"point-1" }));
  await expect(requestReviewDraft({ ...scope, input:read })).rejects.toMatchObject({ code:"RESULT_UNVERIFIED" });
});
