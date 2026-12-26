import type { SkillScope } from "@/lib/api/skill";
import type { SkillSpace } from "@/lib/contracts/skill";
import { hasCreation, withCreation, type CreationMarker } from "../resources/pending-creation";

export type SkillIntent = {
  path: string;
  payload: unknown;
  // Display only. Never send this text or store it in the create marker.
  summary?: string;
  key: string;
  revision?: string;
  method: "POST" | "PUT";
};

const paths = new Set(["personal", "organization", "official", "personal/copy", "organization/copy"]);
const slot = (scope: SkillScope, path: string) =>
  "skill-create:" + JSON.stringify([scope.userId, path, path.startsWith("organization") ? scope.organizationId : null]);

export function hasPendingCreate(scope: SkillScope, space: SkillSpace) {
  const actions = space === "official" ? ["official", "personal/copy", "organization/copy"] : [space];
  return actions.some(path => hasCreation(slot(scope, path)));
}

// Only an explicit submit supplies the original bytes after navigation.
// The Skill owner still checks authorization and the exact command fingerprint.
export function withSkillCreate(scope: SkillScope, request: SkillIntent, retry: boolean,
  submit: (marker?: CreationMarker) => Promise<void>, signal: AbortSignal) {
  if (request.method !== "POST" || !paths.has(request.path)) return submit();
  return withCreation(slot(scope, request.path), [request.method, request.revision, request.payload], request.key, retry, submit, signal);
}
