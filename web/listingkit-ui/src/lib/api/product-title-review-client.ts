import { parseProductReviewReceipt, parseProductTitleProposal, parseProductTitleProposalList, productTitleApplySchema, productTitleCursorSchema, productTitleDecisionSchema, productTitleIDSchema, productTitleIdempotencyKeySchema, productTitleOrganizationSchema, type ProductTitleApplyInput, type ProductTitleDecisionInput, type ProductTitleProposal, type ProductTitleProposalList } from "./product-title-review";
import { invalid, request, type Scope } from "./product-review-request";
export { ProductTitleReviewError } from "./product-review-request";

type Detail = Scope & { proposalId: string };
type Write<T> = Detail & { idempotencyKey: string; input: T };
const base = "/api/product/text-proposals";
function validateScope(input: Scope) { if (!productTitleOrganizationSchema.safeParse(input.organizationId).success || (input.userId!==undefined && !productTitleOrganizationSchema.safeParse(input.userId).success)) throw invalid(); }
function validateDetail(input: Detail) { validateScope(input); if (!productTitleIDSchema.safeParse(input.proposalId).success) throw invalid(); }

const detailParser = (id: string) => (value: unknown) => { const p = parseProductTitleProposal(value); return p?.proposal_id === id ? p : null; };
export async function fetchProductTitleProposals(input: Scope & { limit?: number; cursor?: string }): Promise<ProductTitleProposalList> {
  validateScope(input); const limit = input.limit ?? 20;
  if (!Number.isInteger(limit) || limit < 1 || limit > 100 || (input.cursor !== undefined && !productTitleCursorSchema.safeParse(input.cursor).success)) throw invalid();
  const query = new URLSearchParams({ view: "actionable", limit: String(limit) });
  if (input.cursor !== undefined) query.set("cursor", input.cursor);
  return request(`${base}?${query}`, input, parseProductTitleProposalList);
}
export async function fetchProductTitleProposal(input: Detail): Promise<ProductTitleProposal> {
  validateDetail(input); return request(`${base}/${input.proposalId}`, input, detailParser(input.proposalId));
}
export async function readProductReviewReceipt(input: Write<ProductTitleDecisionInput | ProductTitleApplyInput>) {
  validateDetail(input);
  const decision = "action" in input.input;
  const parsed = (decision ? productTitleDecisionSchema : productTitleApplySchema).safeParse(input.input);
  if (!parsed.success || !productTitleIdempotencyKeySchema.safeParse(input.idempotencyKey).success) throw invalid();
  return request(`${base}/${input.proposalId}/${decision ? "decisions" : "apply"}/receipt`, input,
    value => parseProductReviewReceipt(value, input.proposalId), { key: input.idempotencyKey, body: JSON.stringify(parsed.data) });
}

export async function decideProductTitleProposal(input: Write<ProductTitleDecisionInput>): Promise<ProductTitleProposal> {
  validateDetail(input);
  const parsed = productTitleDecisionSchema.safeParse(input.input);
  if (!parsed.success || !productTitleIdempotencyKeySchema.safeParse(input.idempotencyKey).success) throw invalid();
  return request(`${base}/${input.proposalId}/decisions`, input, detailParser(input.proposalId), { key: input.idempotencyKey, body: JSON.stringify(parsed.data) });
}
export async function applyProductTitleProposal(input: Write<ProductTitleApplyInput>): Promise<ProductTitleProposal> {
  validateDetail(input);
  const parsed = productTitleApplySchema.safeParse(input.input);
  if (!parsed.success || !productTitleIdempotencyKeySchema.safeParse(input.idempotencyKey).success) throw invalid();
  return request(`${base}/${input.proposalId}/apply`, input, detailParser(input.proposalId), { key: input.idempotencyKey, body: JSON.stringify(parsed.data) });
}
