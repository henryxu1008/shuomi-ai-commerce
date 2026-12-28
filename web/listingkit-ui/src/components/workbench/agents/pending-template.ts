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
type TemplateMarker = { scope: string | null; digest: string; sharedSlot?: string; prior?: { scope: string; digest: string } };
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

// Acquire before asynchronous session and fingerprint checks. A queued click
// could wake up after a successful creation had already removed its marker.
export async function withTemplateLock(slot: string, signal: AbortSignal, run: () => Promise<void>) {
  if (!navigator.locks) throw new ConfigurationError("TEMPLATE_LOCK_UNAVAILABLE");
  await navigator.locks.request(slot, { ifAvailable: true }, async lock => {
    if (!lock) throw new ConfigurationError("TEMPLATE_BUSY");
    signal.throwIfAborted();
    await run();
  });
}

const creationKeys = z.record(z.string().regex(/^(?:[0-9a-f]{64}|lookup)$/), knowledgeId);
function readCreations(slot: string) {
  const raw = localStorage.getItem(slot);
  return raw === null ? {} as Record<string,string> : creationKeys.parse(JSON.parse(raw));
}

// A create has no revision CAS. One exact input shares only a digest and
// opaque keys. An unknown login generation is a lookup hint, never a retry.
async function prepareCreation(
  command: TemplateSave, authority: string, scope: string | null, signal: AbortSignal,
): Promise<TemplateSave> {
  const [fingerprint, authorityDigest, oldHash] = await Promise.all([
    pendingPayloadDigest(JSON.stringify([authority, command.path, command.method, command.payload])),
    pendingPayloadDigest(authority),
    scope && pendingPayloadDigest(JSON.stringify([scope, command.path, command.method, command.revision, command.payload])),
  ]);
  signal.throwIfAborted();
  const sharedSlot = `${templateReceiptSlot}:${fingerprint}`;
  const keys = readCreations(sharedSlot);
  // The shipping client recorded creates in the same tab as updates. Keep
  // the old evidence until its exact receipt is resolved, not just copied.
  const prior = read();
  if (prior?.authority === authorityDigest && !scope) throw new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED");
  const oldKey = prior?.authority === authorityDigest && prior.scope === scope && oldHash ? prior.keys[oldHash] : undefined;
  if (oldKey && [keys.lookup, scope && keys[scope]].some(key => key && key !== oldKey)) {
    throw new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED");
  }
  if (!scope && !keys.lookup && Object.keys(keys).length) throw new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED");
  const digest = keys.lookup || !scope ? "lookup" : scope;
  const previous = keys[digest];
  if (command.marker && (command.marker.sharedSlot !== sharedSlot || command.marker.digest !== digest || previous !== command.key)) {
    throw new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED");
  }
  const key = previous ?? oldKey ?? command.key;
  if (!previous) {
    const encoded = JSON.stringify({ ...keys, [digest]: key });
    localStorage.setItem(sharedSlot, encoded);
    if (localStorage.getItem(sharedSlot) !== encoded) throw new ConfigurationError("TEMPLATE_SESSION_UNVERIFIED");
  }
  return { ...command, key, marker: { scope: digest === "lookup" ? null : scope, digest, sharedSlot,
    prior: oldKey && oldHash && scope ? { scope, digest: oldHash } : undefined } };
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
  if (command.marker?.scope && scope && command.marker.scope !== scope) {
    clearTemplateReceipts();
    throw new ConfigurationError("IDENTITY_CONTEXT_CHANGED", 409);
  }
  if (command.marker === null) return command;
  if (command.method === "POST") return prepareCreation(command, authority, scope, signal);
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
    const { sharedSlot, digest } = command.marker;
    if (sharedSlot) {
      const current = readCreations(sharedSlot);
      if (current[digest] !== command.key) return;
      delete current[digest];
      if (Object.keys(current).length) localStorage.setItem(sharedSlot, JSON.stringify(current));
      else localStorage.removeItem(sharedSlot);
      if (!command.marker.prior) return;
    }
    const stored = read();
    const original = command.marker.prior ?? command.marker;
    if (stored?.scope !== original.scope || stored.keys[original.digest] !== command.key) return;
    delete stored.keys[original.digest];
    if (Object.keys(stored.keys).length) sessionStorage.setItem(templateReceiptSlot, JSON.stringify(stored));
    else clearTemplateReceipts();
  } catch {
    // A committed server receipt is authoritative even if local cleanup fails.
  }
}
