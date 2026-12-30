import { z } from "zod";
import { productTitleIDSchema, productTitleKeySchema, productTitleOrganizationSchema, productTitleVersionSchema } from "./product-title-review";
import { inputTooLarge, invalid, request } from "./product-review-request";

export const REVIEW_DRAFT_BYTES = 256 * 1024;
const version = z.union([z.literal("0"), productTitleVersionSchema]);
const field = z.string().regex(/^(title|description|selling_points|seo_keywords|point-[1-9][0-9]*)$/);
const content = {
  values: z.record(field, z.string().refine(value => !/[\uD800-\uDFFF]/u.test(value)))
    .refine(values => Object.keys(values).length > 0),
  scope: z.union([field, z.literal("all")]).optional(),
};
function matchesScope({ values, scope }: { values: Record<string,string>; scope?: string }) {
  return scope === "all" || Object.keys(values).every(key => key === (scope ?? "title"));
}
const target = {
  product_key: productTitleKeySchema,
  base_version: productTitleVersionSchema,
  expected_revision: productTitleVersionSchema,
  expected_state: z.string().refine(value => value === "pending" || value === "accepted"),
};
const mutation = { draft_version: version, mutation_id: productTitleIDSchema };
export const reviewDraftInputSchema = z.discriminatedUnion("action", [
  z.strictObject({ action: z.literal("read"), ...target }),
  z.strictObject({ action: z.literal("save"), ...target, ...mutation, ...content }).refine(matchesScope),
  z.strictObject({ action: z.literal("clear"), ...target, ...mutation }),
]);
const viewSchema = z.strictObject({
  draft_version: version, mutation_id: productTitleIDSchema.optional(), scope: content.scope, values: content.values.optional(),
}).refine(({draft_version, mutation_id, values, scope}) =>
  (!mutation_id || draft_version !== "0") && (values ? !!mutation_id && matchesScope({ values, scope }) : !scope));
export type ReviewDraftInput = z.infer<typeof reviewDraftInputSchema>;
export type ReviewDraftView = z.infer<typeof viewSchema>;

// An acknowledgement must describe this exact mutation, including blank
// fields. A read may return just the retained version after proposal changes.
export function parseReviewDraftView(payload: unknown, input: ReviewDraftInput): ReviewDraftView | null {
  const parsed = viewSchema.safeParse(payload);
  if (!parsed.success) return null;
  const view = parsed.data;
  if (input.action === "read") return view;
  if (view.mutation_id !== input.mutation_id || BigInt(view.draft_version) !== BigInt(input.draft_version) + BigInt(1)) return null;
  if (input.action === "clear") return view.values ? null : view;
  const values = view.values;
  if (!values || view.scope !== input.scope || Object.keys(input.values).length !== Object.keys(values).length) return null;
  return Object.entries(input.values).every(([key, value]) => values[key] === value) ? view : null;
}

export async function requestReviewDraft(scope: {
  userId: string; organizationId: string; memberId: string; proposalId: string; signal?: AbortSignal; input: ReviewDraftInput;
}): Promise<ReviewDraftView> {
  const parsed = reviewDraftInputSchema.safeParse(scope.input);
  if (!parsed.success || !productTitleIDSchema.safeParse(scope.proposalId).success ||
    ![scope.userId, scope.organizationId, scope.memberId].every(id => productTitleOrganizationSchema.safeParse(id).success)) throw invalid();
  const body = JSON.stringify(parsed.data);
  if (new TextEncoder().encode(body).length > REVIEW_DRAFT_BYTES) throw inputTooLarge();
  return request(`/api/product/text-proposals/${scope.proposalId}/draft`, scope,
    payload => parseReviewDraftView(payload, parsed.data), { memberId: scope.memberId, body, maxBytes: REVIEW_DRAFT_BYTES });
}
