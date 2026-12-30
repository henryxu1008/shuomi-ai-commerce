import { PRODUCT_REVIEW_RESPONSE_BYTES, parseProductTitleReviewFailure, type ProductTitleReviewFailure } from "./product-title-review";
import { readProductReviewJSON } from "./product-title-review-json";

export type Scope = { organizationId: string; userId?: string; signal?: AbortSignal };
type Submission = { key: string; body: string } | { memberId: string; body: string; maxBytes: number };
type Outcome = "not_sent" | "rejected" | "unknown";
export class ProductTitleReviewError extends Error {
  constructor(public readonly status: number, public readonly code: string, public readonly payload: ProductTitleReviewFailure, public readonly outcome: Outcome) {
    super(outcome === "unknown" ? "操作结果待核实，请显式核实本次操作" : `Product title review request failed (${code})`);
    this.name = "ProductTitleReviewError";
  }
}
const error = (status: number, code: string, outcome: "not_sent" | "unknown") => new ProductTitleReviewError(status, code, { code, message: "Product title review request could not complete", requestId: "", fieldErrors: [], outcome }, outcome);
export const invalid = () => error(400, "INVALID_REQUEST", "not_sent");
export const inputTooLarge = () => error(413, "INPUT_TOO_LARGE", "not_sent");

export async function request<T>(path: string, input: Scope, parse: (value: unknown) => T | null, write?: Submission): Promise<T> {
  if (input.signal?.aborted) throw error(504, "DEADLINE_EXCEEDED", "not_sent");
  let dispatched = false;
  try {
    dispatched = true;
    const response = await fetch(path, {
      method: write ? "POST" : "GET", credentials: "same-origin", cache: "no-store", redirect: "error", signal: input.signal,
      headers: { Accept: "application/json", "X-Expected-Organization-ID": input.organizationId,
        ...(input.userId ? {"X-Expected-User-ID":input.userId} : {}),
        ...(write ? { "Content-Type": "application/json", ...("key" in write ? { "Idempotency-Key": write.key } : { "X-Expected-Member-ID": write.memberId }) } : {}) },
      ...(write ? { body: write.body } : {}),
    });
    const payload = await readProductReviewJSON(response, write && "maxBytes" in write ? write.maxBytes : PRODUCT_REVIEW_RESPONSE_BYTES, input.signal);
    if (response.status === 200) {
      const parsed = parse(payload); if (parsed) return parsed;
    } else {
      const failure = parseProductTitleReviewFailure(payload, response.status);
      if (failure) {
        const outcome = "outcome" in failure ? failure.outcome : write && response.status >= 500 ? "unknown" : "rejected";
        throw new ProductTitleReviewError(response.status, "error" in failure ? failure.error : failure.code, failure, outcome);
      }
    }
    throw error(502, write ? "RESULT_UNVERIFIED" : "INVALID_UPSTREAM_RESPONSE", write ? "unknown" : "not_sent");
  } catch (e) {
    if (e instanceof ProductTitleReviewError) throw e;
    throw error(input.signal?.aborted ? 504 : 502, write && dispatched ? "RESULT_UNVERIFIED" : "DEPENDENCY_UNAVAILABLE", write && dispatched ? "unknown" : "not_sent");
  }
}
