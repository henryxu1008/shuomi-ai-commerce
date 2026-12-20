import { z } from "zod";
import type { SkillScope } from "@/lib/api/skill";
import type { SkillSpace } from "@/lib/contracts/skill";
import { pendingPayloadDigest } from "../resources/pending-payload";

export type SkillIntent = {
  path: string;
  payload: unknown;
  // Display only. Never send this text or store it in the create marker.
  summary?: string;
  key: string;
  revision?: string;
  method: "POST" | "PUT";
};

const markers = z.record(z.string().regex(/^[a-f0-9]{64}$/), z.uuid());
const paths = new Set(["personal", "organization", "official", "personal/copy", "organization/copy"]);
const slot = (scope: SkillScope, path: string) =>
  "skill-create:" + JSON.stringify([scope.userId, path, path.startsWith("organization") ? scope.organizationId : null]);
function read(key: string) {
  const raw = sessionStorage.getItem(key);
  return raw === null ? {} : markers.parse(JSON.parse(raw));
}

export function hasPendingCreate(scope: SkillScope, space: SkillSpace) {
  const actions = space === "official" ? ["official", "personal/copy", "organization/copy"] : [space];
  try {
    return actions.some(path => sessionStorage.getItem(slot(scope, path)) !== null);
  } catch { return false; }
}

// Only a fresh, explicit submit supplies the original bytes after navigation.
// The Skill owner still checks authorization and the exact command fingerprint.
export async function retainCreate(scope: SkillScope, request: SkillIntent, retry: boolean, signal: AbortSignal) {
  if (request.method !== "POST" || !paths.has(request.path)) return;
  const storageKey = slot(scope, request.path);
  const digest = await pendingPayloadDigest(JSON.stringify([storageKey, request.method, request.revision, request.payload]));
  signal.throwIfAborted();
  const saved = read(storageKey);
  if (retry && saved[digest] !== request.key) throw Error("Pending creation changed");
  const key = saved[digest] ?? request.key;
  if (!saved[digest]) {
    const value = JSON.stringify({ ...saved, [digest]: key });
    sessionStorage.setItem(storageKey, value);
    if (sessionStorage.getItem(storageKey) !== value) throw Error("Creation marker was not retained");
  }
  return { key, replay: !!saved[digest], clear() {
    const current = read(storageKey);
    if (current[digest] !== key) return;
    delete current[digest];
    if (Object.keys(current).length === 0) sessionStorage.removeItem(storageKey);
    else sessionStorage.setItem(storageKey, JSON.stringify(current));
  } };
}
