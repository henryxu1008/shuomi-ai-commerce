import { skillCandidatesSchema, type SkillSelection } from "@/lib/contracts/skill";
import { skillRequest, type SkillScope } from "./skill";

// Selection is a filter on the currently authorized candidate set, never an
// instruction to use a newer version or a reason to skip admission checks.
export function readSkillCandidates(
  scope: SkillScope,
  target: "product-title" | "product-image",
  signal: AbortSignal,
  selected?: SkillSelection,
) {
  const path = target === "product-image" ? "organization/image-candidates" : "organization/candidates";
  const query = selected ? "?" + new URLSearchParams({
    skillId: selected.skillId,
    version: String(selected.version),
    digest: selected.digest,
  }) : "";
  return skillRequest(scope, path + query, skillCandidatesSchema, { signal });
}
