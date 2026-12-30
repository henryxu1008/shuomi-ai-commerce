import { z } from "zod";
import { productTitleDecisionSchema, type ProductTitleProposal } from "@/lib/api/product-title-review";
import { contentEdit } from "./content-review-presentation";

export function reviewDraftIdentity(user: string, org: string, member: string | null | undefined, proposal: string,
  roles: readonly string[] | undefined, permissions: readonly string[]) {
  // A partially initialized workbench must never match an authorized empty role set.
  return JSON.stringify([user, org, member, proposal, roles && [...roles].sort(), [...permissions].sort()]);
}

export function reviewTarget(data: ProductTitleProposal) {
  return JSON.stringify([data.proposal_id, data.owner, data.policy, data.input.product_key,
    data.execution?.runId, data.execution?.binding,
    data.policy === "product-content-review-v1" && [data.content.selection, data.selling_point_position, data.restored_from]]);
}

export const reviewVersion = (p: ProductTitleProposal) =>
  JSON.stringify([p.input.base_version, p.revision, p.state]);

const sync = z.strictObject({
  change:z.uuid(), base:z.string().regex(/^(0|[1-9][0-9]{0,18})$/).optional(),
  prior:z.uuid().optional(), clear:z.literal(true).optional(),
});
const schema = z.strictObject({
  sync:sync.optional(),
  identity: z.string(), target: z.string(), version: z.string(), updated: z.number().int().nonnegative(),
  values: z.record(z.string(), z.string()), scope: z.string().optional(),
  sent: z.union([z.strictObject({listing:z.uuid()}), z.strictObject({image:z.uuid()}), z.strictObject({ key: z.uuid() })]).optional(),
});
export type Draft = z.infer<typeof schema>;
export type Entry = { draft: Draft; key?: string; failed?: boolean; restored?: boolean };

function prefix(identity: string) {
  const ids = JSON.parse(identity);
  if (!Array.isArray(ids) || ids.length!==6 || !Array.isArray(ids[4]) || !Array.isArray(ids[5]) || !ids.slice(0,4).every((id: unknown) => typeof id === "string" && id.trim())) throw Error("Incomplete identity");
  return namespace + identity + ":";
}

// Never mutate a shared "current draft" pointer. A delayed callback can only
// retire the immutable record that was loaded or written in its own editor.
export function removeEntry(entry: Entry) {
  try {
    if (entry.key) localStorage.removeItem(entry.key);
    return true;
  } catch { return false; }
}

export function saveDraft(draft: Draft, prior?: Entry): Entry {
  try {
    const key = prefix(draft.identity) + crypto.randomUUID();
    const raw = JSON.stringify(draft);
    if (raw.length > 262144 || localStorage.getItem(key) !== null) throw Error("Draft storage unavailable");
    localStorage.setItem(key, raw);
    if (prior) removeEntry(prior);
    return { draft, key };
  } catch {
    // Retain the last successful save for subsequent replacement or cancellation.
    return { draft, key: prior?.key, failed: true };
  }
}

export function permittedFields(p: ProductTitleProposal, draft: Draft) {
  const fields = Object.keys(draft.values);
  if (draft.sync?.clear) return !draft.sent && !fields.length;
  if (!fields.length) return false;
  if (p.policy === "title-review-v1") return draft.scope === undefined && fields.length === 1 && fields[0] === "title";
  const {scope} = draft;
  if (!scope) return false;
  const {inputs} = contentEdit(p.content.after,scope,{},p.restored_from?.targets);
  if (p.selling_point_position ? scope !== "point-"+p.selling_point_position :
      p.restored_from && scope !== "all") return false;
  return fields.every(field => inputs.some(input => input.id === field));
}

const namespace = "listingkit.review-draft.v1:";

function recordsFor(identity?: string): Entry[] {
  const start = identity ? prefix(identity) : namespace;
  const records: Entry[] = [];
  for (const key of Object.keys(localStorage)) {
    if (!key.startsWith(start)) continue;
    const raw = localStorage.getItem(key);
    if (!raw || raw.length > 262144) continue;
    try {
      const draft = schema.parse(JSON.parse(raw));
      if (identity && draft.identity !== identity) continue;
      const own = prefix(draft.identity);
      if (!key.startsWith(own) || !z.uuid().safeParse(key.slice(own.length)).success) continue;
      records.push({draft, key, restored:true});
    } catch { /* An invalid record cannot authorize another field or block valid siblings. */ }
  }
  return records;
}

export function queuedEdits() {
  try { return recordsFor().filter(e=>e.draft.sync && !e.draft.sent); }
  catch { return []; }
}

export function removeImageSubmission(identity: string, key: string) {
  try {
    for (const record of recordsFor(identity)) {
      const sent = record.draft.sent;
      if (sent && "image" in sent && sent.image === key) removeEntry(record);
    }
  } catch { /* Retain the original receipt if browser storage is unavailable. */ }
}

export function readDrafts(identity: string, p: ProductTitleProposal): Entry[] {
  const target = reviewTarget(p);
  const records = recordsFor(identity).filter(({draft}) => draft.target === target && permittedFields(p,draft));
  return records.sort((a,b) => b.draft.updated - a.draft.updated || (b.key ?? "").localeCompare(a.key ?? ""));
}

export function clearInaccessible(identity: string) {
  try {
    const start = prefix(identity);
    for (const key of Object.keys(localStorage)) if (key.startsWith(start)) localStorage.removeItem(key);
  } catch { /* Loss of browser storage must never defeat the access check. */ }
}

// Only the original request ID and user edits are saved. Reconstruct the exact
// edit against a newly authorized, unchanged proposal, never an untrusted body.
export function originalEdit(p: ProductTitleProposal, draft: Draft) {
  if (!draft.sent || "image" in draft.sent || draft.version !== reviewVersion(p) || draft.target !== reviewTarget(p)) return;
  const fields = p.policy === "title-review-v1" ? {title:draft.values.title} :
    {content:contentEdit(p.content.after,draft.scope ?? "",draft.values,p.restored_from?.targets).candidate};
  const result = productTitleDecisionSchema.safeParse({action:"edit",expected_revision:p.revision,...fields});
  if (result.success) return {idempotencyKey:"listing" in draft.sent ? draft.sent.listing : draft.sent.key,input:result.data};
}
