import { z } from "zod";
import { AccountReadError } from "@/lib/api/account";
import { getAccountSessionAuthentication } from "@/lib/api/account-facts";
import { ConfigurationError } from "@/lib/api/agent-configuration";
import { clearTemplateReceipts, templateReceiptSlot } from "./template-receipt-scope";
import { knowledgeId } from "@/lib/api/knowledge";
import { pendingPayloadDigest } from "../resources/pending-payload";

const digest = z.string().regex(/^[0-9a-f]{64}$/);
const markers = z.strictObject({ authority: digest, scope: digest, keys: z.record(digest, knowledgeId) });
type Markers = z.infer<typeof markers>;
type TemplateMarker = { scope: string; digest: string };
export type TemplateSave = {
  path: string;
  method: "POST" | "PUT";
  revision?: string;
  payload: unknown;
  key: string;
  // null = manual retry for this mounted editor only, with no durable key.
  marker?: TemplateMarker | null;
};

function read(): Markers | null {
  const raw = sessionStorage.getItem(templateReceiptSlot);
  return raw === null ? null : markers.parse(JSON.parse(raw));
}

async function sessionScope(userId: string, authority: string, signal: AbortSignal) {
  try {
    const { authenticatedAt } = await getAccountSessionAuthentication({expectedUserId: userId, signal});
    return authenticatedAt ? await pendingPayloadDigest(JSON.stringify([authority, authenticatedAt])) : null;
  } catch (error) {
    signal.throwIfAborted();
    if (error instanceof AccountReadError && [401,403,409].includes(error.status)) {
      clearTemplateReceipts();
      throw new ConfigurationError("IDENTITY_CONTEXT_CHANGED", error.status);
    }
    return null;
  }
}

// Only the matching manual submit can recover a key. No input, name, or
// Knowledge reference is stored and no receipt is inferred from the list.
export async function prepareTemplateSave(
  command: TemplateSave, userId: string, authority: string, signal: AbortSignal,
): Promise<TemplateSave> {
  const scope = await sessionScope(userId, authority, signal);
  signal.throwIfAborted();
  if (command.marker && scope && command.marker.scope !== scope) {
    clearTemplateReceipts();
    throw new ConfigurationError("IDENTITY_CONTEXT_CHANGED", 409);
  }
  if (command.marker === null) return command;
  if (!scope) {
    if (command.marker || read()) throw new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED");
    return {...command, marker: null};
  }
  const [authorityDigest, hash] = await Promise.all([
    pendingPayloadDigest(authority),
    pendingPayloadDigest(JSON.stringify([scope, command.path, command.method, command.revision, command.payload])),
  ]);
  signal.throwIfAborted();
  const stored = read();
  const keys: Markers["keys"] = stored?.scope === scope && stored.authority === authorityDigest ? stored.keys : {};
  if (command.marker && (keys[hash] !== command.key || hash !== command.marker.digest)) {
    throw new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED");
  }
  const key = keys[hash] ?? command.key;
  keys[hash] = key;
  const encoded = JSON.stringify({authority: authorityDigest, scope, keys});
  sessionStorage.setItem(templateReceiptSlot, encoded);
  if (sessionStorage.getItem(templateReceiptSlot) !== encoded) throw new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED");
  return { ...command, key, marker: { scope, digest: hash } };
}

export function forgetTemplateSave(command: TemplateSave) {
  if (!command.marker) return;
  try {
    const stored = read();
    if (stored?.scope !== command.marker.scope || stored.keys[command.marker.digest] !== command.key) return;
    delete stored.keys[command.marker.digest];
    if (Object.keys(stored.keys).length) sessionStorage.setItem(templateReceiptSlot, JSON.stringify(stored));
    else clearTemplateReceipts();
  } catch {
    // A committed server receipt is authoritative even if local cleanup fails.
  }
}
