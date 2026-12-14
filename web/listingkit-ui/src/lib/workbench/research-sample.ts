import { collectionID } from "@/lib/contracts/product-collection";
import { researchAnalysisInput } from "@/lib/contracts/research-analysis";

export function readResearchSample(sample: string) {
  if (sample.length > 253) return;
  const [format, digest, ...ids] = sample.split(".");
  if (
    format !== "v1" ||
    !/^[a-f0-9]{64}$/.test(digest ?? "") ||
    ids.length < 2 ||
    ids.length > 5 ||
    new Set(ids).size !== ids.length ||
    ids.some(id => !collectionID.safeParse(id).success)
  ) return;
  return { digest, ids };
}

async function fingerprint(context: string, candidates: unknown) {
  const data = new TextEncoder().encode(JSON.stringify([context, candidates]));
  const digest = await crypto.subtle.digest("SHA-256", data);
  return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, "0")).join("");
}

export async function encodeResearchSample(context: string, choices: string) {
  const { candidates } = researchAnalysisInput.parse({ candidates: JSON.parse(choices) });
  return ["v1", await fingerprint(context, candidates), ...candidates.map(row => row.candidateId)].join(".");
}

export async function resolveResearchSample(sample: string, context: string, current: readonly { candidateId: string }[]) {
  const parsed = readResearchSample(sample);
  if (parsed) {
    const candidates = parsed.ids.map(id => current.find(row => row.candidateId === id));
    const input = researchAnalysisInput.safeParse({ candidates });
    return input.success && await fingerprint(context, input.data.candidates) === parsed.digest
      ? parsed.ids
      : null;
  }
  if (sample.length > 16384) throw new Error("Invalid research sample");
  const { candidates } = researchAnalysisInput.parse({ candidates: JSON.parse(sample) });
  return candidates.every(choice => current.some(row => JSON.stringify(row) === JSON.stringify(choice)))
    ? candidates.map(row => row.candidateId)
    : null;
}
