import { describe, expect, it } from "vitest";
import { matchesResearchInspection } from "../api/research-handoff";
import { jobSchema, type DataJob } from "../contracts/data-services";
import { researchAnalysisInput, researchInspectionSchema } from "../contracts/research-analysis";
import { draftMatchesJob, eligibleResearchJob, opportunityPriceRange, specificationFacts } from "./research-handoff";

const ids = Array.from({length: 8}, (_, n) => "92800000-0000-4000-8000-" + String(n + 1).padStart(12, "0"));
const [jobId, batchId, candidateA, candidateB, itemA, itemB, pubA, pubB] = ids;
const asins = ["B000000101", "B000000102"];
const fields: NonNullable<DataJob["query"]["fields"]> = ["attributes", "price", "currency"];
const query = { site: "us", mode: "asin", asins, limit: 2, fields } as const;
const capturedAt = "2026-12-15T04:00:00Z";
const job = jobSchema.parse({
  id: jobId, batchId, saved: 2, state: "SUCCEEDED", query,
  commandKey: jobId, discovered: false, canceled: false, failed: 0, pending: 0, createdAt: capturedAt,
  deadline: "2026-12-15T04:15:00Z", priceStatus: "FROZEN",
  price: { offerId: "offline", pricingVersion: "fixture", currency: "CNY", unitPriceFen: "0" },
  confirmedFen: "0", pendingFen: "0",
});
const candidates = [candidateA, candidateB].map((candidateId, i) => ({
  candidateId,
  expectedRevision: "1",
  linkId: candidateId,
  evidenceDigest: "a".repeat(64),
  selection: { itemId: [itemA, itemB][i], expectedRevision: "2", originalPublicationId: [pubA, pubB][i], originalVersion: "3" },
}));
const input = researchAnalysisInput.parse({ candidates });
const use = "desktop small-item compartment tray";
const names = ["Product dimensions", "Main material", "Compartment design", "Sales unit"];
const amounts = [14.99, 18.49];
const values = [
  ["10 x 6 x 1 in", "Bamboo", "3 fixed compartments", "1 tray"],
  ["11 x 7 x 1.2 in", "ABS plastic", "4 fixed compartments", "1 tray"],
];
const inspection = researchInspectionSchema.parse({
  version: "market-research-inspection-v1", projectId: jobId,
  summary: { selected: 2, unpriced: 0, prices: [{ currency: "USD", basis: "displayed_listing_offer", count: 2, minimum: 14.99, maximum: 18.49 }] },
  candidates: candidates.map((choice, i) => ({
    research: { CandidateID: choice.candidateId, CandidateRevision: choice.expectedRevision, SelectedLinkID: choice.linkId, EvidenceDigest: choice.evidenceDigest },
    ref: { ItemID: choice.selection.itemId, ItemRevision: choice.selection.expectedRevision, PublicationID: choice.selection.originalPublicationId, CatalogVersion: choice.selection.originalVersion, ProductKey: "us:" + asins[i] },
    observation: {
      site: "us", asin: asins[i], capturedAt, parserVersion: "amazon-v1", checksum: "c".repeat(64),
      query: { mode: "asin", asinCount: 2, limit: 2, fields },
      price: amounts[i], currency: "USD", priceBasis: "displayed_listing_offer",
    },
    facts: names.map((Name, j) => ({ id: "fact:" + String(i * names.length + j).padStart(64, "0"), path: "attributes." + j, value: { Name, Value: values[i][j] } })),
    missing: [],
    warnings: [],
  })),
});
const evidence = asins.map(asin => ({
  asin, jobId, batchId, site: "us", offerASIN: asin, use, unit: "1 tray", offer: "unconditional primary listing",
}));

// A test-only sketch of the extra checks needed for the proposed exact pair; this is not deployed code.
function exactPairForProof(rows: typeof evidence, proof = inspection) {
  if (rows.length !== 2 || new Set(rows.map(row => row.asin)).size !== 2 ||
      !asins.every(asin => rows.some(row => row.asin === asin)) || !matchesResearchInspection(proof, input)) return false;
  return rows.every(row => {
    const candidate = proof.candidates.find(item => item.observation.asin === row.asin);
    if (!candidate) return false;
    const offer = candidate.observation;
    const specs = new Map(specificationFacts(candidate).map(spec => [spec.name, spec.value]));
    return row.jobId === jobId && row.batchId === batchId && row.site === "us" && row.use === use &&
      row.unit === "1 tray" && row.offerASIN === row.asin && row.offer === "unconditional primary listing" &&
      offer.site === row.site && offer.query.mode === "asin" && offer.query.asinCount === 2 && offer.currency === "USD" && offer.priceBasis === "displayed_listing_offer" && (offer.price ?? 0) > 0 &&
      names.every(name => specs.has(name)) && specs.get("Sales unit") === row.unit;
  });
}

describe("isolated evidence check for two synthetic desk trays", () => {
  it("reads each structured fact and exact original, then rejects ASIN mode in the shipped formal gate", () => {
    expect(inspection.candidates.map(row => specificationFacts(row).map(fact => [fact.name, fact.value])))
      .toEqual(values.map(specs => names.map((name, i) => [name, specs[i]])));
    expect(matchesResearchInspection(inspection, input)).toBe(true);
    expect(opportunityPriceRange(inspection.candidates, candidateA)).toEqual({ currency: "USD", minimum: 14.99, maximum: 18.49 });
    expect(eligibleResearchJob(job)).toBe(false);
    expect(draftMatchesJob(job, { ...query, fields, asinCount: 2 }, jobId, batchId)).toBe(false);
  });

  it("accepts only the intended two originals and comparable offers in the test-only sketch", () => {
    expect(exactPairForProof(evidence)).toBe(true);
    expect(exactPairForProof([...evidence].reverse())).toBe(true);
    for (const invalid of [
      { asin: asins[0] }, { asin: "B000000103" }, { jobId: itemA }, { batchId: itemB },
      { site: "ca" }, { use: "drawer inserts" }, { unit: "2 trays" }, { offerASIN: asins[0] }, { offer: "coupon only" },
    ]) {
      expect(exactPairForProof([evidence[0], { ...evidence[1], ...invalid }])).toBe(false);
    }
    const [first, second] = inspection.candidates;
    for (const invalid of [
      { ...second, ref: { ...second.ref, CatalogVersion: "4" } },
      { ...second, observation: { ...second.observation, currency: "CAD" } },
      { ...second, observation: { ...second.observation, asin: asins[0] } },
      { ...second, facts: second.facts.filter(fact => fact.path !== "attributes.2") },
    ]) {
      expect(exactPairForProof(evidence, { ...inspection, candidates: [first, invalid] })).toBe(false);
    }
  });
});
