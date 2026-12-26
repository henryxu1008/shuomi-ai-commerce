import { z } from "zod";
import { aiMessageBody, aiTaskSelection } from "@/lib/contracts/ai-workbench";
import { chatView, page, prepared, query, receipt, setting, store, updated } from "../contract";

const root = "/api/v1/workbench/chat/conversations";
const reply = (payload: unknown, status = 200) =>
  Response.json(payload, { status, headers: { "Cache-Control": "no-store, private" } });

class ReadError extends Error {
  constructor(readonly status: number) { super("Not available"); }
}

// Only the test-owned loopback process. No credentials from the actual app,
// no user-supplied URL, no forwarded cookie, no confirmation/execution route.
async function fixture(path: string, body?: unknown, key?: string): Promise<unknown> {
  const url = process.env.SM4_SYNTHETIC;
  if (!url || !/^http:\/\/127\.0\.0\.1:\d{2,5}$/.test(url)) throw new ReadError(503);
  const response = await fetch(url + root + path, {
    method: body === undefined ? "GET" : "POST", redirect: "error", cache: "no-store",
    signal: AbortSignal.timeout(14000),
    headers: {
      "Content-Type": "application/json", "Authorization": "Bearer admin",
      "X-Requested-Organization-ID": "B", ...(key ? { "Idempotency-Key": key } : {}),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) throw new ReadError(response.status);
  return response.json();
}

async function selectedScope(id?: string) {
  const options = z.object({
    options: z.tuple([z.object({
      confirmation: z.string().regex(/^[0-9a-f]{64}$/),
      scope: z.object({ kind: z.string(), storeId: z.string().optional() }),
    })]),
  }).parse(await fixture(id ? "/scopes?kind=store&storeId=" + z.uuid().parse(id) : "/scopes?kind=general"));
  const current = options.options[0];
  if (current.scope.kind !== (id ? "store" : "general") || current.scope.storeId !== id)
    throw new ReadError(404);
  return current.confirmation;
}

export async function POST(request: Request) {
  const host = request.headers.get("host");
  if (!host || !/^127\.0\.0\.1:\d+$/.test(host) || request.headers.get("origin") !== "http://" + host ||
      !process.env.SM4_SCREEN_TOKEN || request.headers.get("x-sm4-test") !== process.env.SM4_SCREEN_TOKEN ||
      request.headers.get("content-type") !== "application/json") return reply({}, 403);
  try {
    const raw = await request.text();
    if (raw.length > 4096) return reply({}, 400);
    const parsed = query.safeParse(JSON.parse(raw));
    if (!parsed.success) return reply({}, 400);
    const q = parsed.data;
    if (q.op === "scope") {
      const storeId = z.uuid().parse(q.which === "north" ? process.env.SM4_NORTH : process.env.SM4_SOUTH);
      // The isolated connection fixture has revision 1. The Go owner checks
      // both the preview confirmation and its own live connection revision.
      return reply(store.parse({ kind: "store", storeId, connectionVersion: 1,
        scopeConfirmation: await selectedScope(storeId) }));
    }
    if (q.op === "create") {
      const body = { scopeSelection: { kind: "general" }, scopeConfirmation: await selectedScope(), favorite: false };
      const res = z.object({ conversation: z.object({ ID: z.uuid() }) }).parse(await fixture("", body, q.key));
      return reply(chatView.parse({ id: res.conversation.ID }));
    }
    const path = "/" + q.chat;
    if (q.op === "prepare") {
      const taskSelection = aiTaskSelection.parse(JSON.parse(process.env.SM4_TASK_SELECTION || "null"));
      const body = aiMessageBody.parse({ content: q.content, storeChoice: q.store, taskSelection,
        prepareProductContent: true });
      const res = z.object({ proposal: z.object({ id: z.uuid(), executionAuthorized: z.boolean() }) })
        .parse(await fixture(path + "/messages", { ...body, titlePreference: q.preference }, q.key));
      return reply(prepared.parse({ id: res.proposal.id, authorized: res.proposal.executionAuthorized }));
    }
    if (q.op === "tasks") {
      const result = await fixture(path + "/shop-title-tasks", { storeChoice: q.store, taskId: q.task });
      return reply(q.task ? receipt.parse(result) : page.parse(result));
    }
    const resource = path + "/title-preference";
    if (q.op === "read") return reply(setting.parse(await fixture(resource, { action: "read", storeChoice: q.store })));
    const mutation = { action: q.style ? "save" : "forget", storeChoice: q.store, style: q.style ?? undefined,
      confirmed: q.confirmed, expectedRevision: q.revision };
    return reply(updated.parse(await fixture(resource, mutation, q.key)));
  } catch (error) {
    if (error instanceof ReadError) return reply({}, error.status);
    if (error instanceof z.ZodError) console.warn("Rejected synthetic contract", error.issues.map(i => i.path.join(".")));
    return reply({}, 503);
  }
}
