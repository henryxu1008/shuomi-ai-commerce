import { ecoCheckoutSchema, ecoFileSchema, ecoMerchantSchema, ecoResultSchema } from "@/lib/api/ecoservices";
import type { EcoIntent } from "./shared";

// Original command inputs here contain scalar fields and ordered lists of
// strings. An empty Go slice can be represented by either null or [].
function containsInput(entity: object | undefined, input: Record<string, unknown>) {
  if (!entity) return false;
  return Object.entries(input).every(([key, expected]) => {
    const actual = Reflect.get(entity, key);
    if (!Array.isArray(expected)) return actual === expected;
    if (actual === null) return expected.length === 0;
    return Array.isArray(actual) && actual.length === expected.length && actual.every((v, i) => v === expected[i]);
  });
}

// A well-formed response for another entity does not resolve this operation.
// Use only the identifiers present in both the original route and the receipt.
export function matchesReceipt(intent: EcoIntent, data: unknown): boolean {
  const [root, target, child] = intent.path.split("/");
  const id = root === "provider" ? child : target;
  switch (intent.output) {
    case "file": {
      const file = ecoFileSchema.safeParse(data).data;
      const source = intent.body instanceof FormData && intent.body.get("file");
      return file?.state === "CONFIRMED" && source instanceof File && file.sizeBytes === String(source.size) &&
        file.parentKind === (root === "applications" ? "APPLICATION" : "REQUEST") &&
        file.parentId === (id === "files" ? "" : id);
    }
    case "merchant": return ecoMerchantSchema.safeParse(data).data?.applicationId === id;
    case "checkout": return ecoCheckoutSchema.safeParse(data).data?.orderId === id;
    case "financial": return true; // The validated fee projection has no IDs.
  }
  const result = ecoResultSchema.safeParse(data).data;
  if (!result || Object.keys(result).length !== 1) return false;
  const version = (BigInt(intent.version ?? "0") + BigInt(1)).toString();
  const input: Record<string, unknown> = typeof intent.body === "string" ? JSON.parse(intent.body) : {};
  if (root === "applications") {
    const app = result.application;
    if (!app || app.version !== version || (id && app.id !== id)) return false;
    if (!id) return app.state === "SUBMITTED" && containsInput(app, input);
    if (child === "agreement") return app.agreementAccepted && app.agreementVersion === input.agreementVersion;
    return app.state === (child === "approve" ? "APPROVED" : "REJECTED") && app.reviewReason === input.reason;
  }
  if (target === "listings") {
    const item = result.listing;
    if (!item || item.version !== version || (id && item.id !== id)) return false;
    return intent.path.endsWith("/publish") ? item.state === "PUBLISHED" : item.state === "DRAFT" && containsInput(item, input);
  }
  const r = result.request;
  if (!r || r.version !== version) return false;
  if (root === "catalog") return r.listingId === id && r.state === "REQUESTED" && containsInput(r, input);
  if (r.id !== id) return false;
  switch (intent.path.split("/").at(-1)) {
    case "quote": return r.state === "QUOTED" && containsInput(r.quote, input);
    case "confirm-quote": return r.state === "ORDER_PENDING" && !!r.quote &&
      r.quote.version === input.quoteVersion && r.quote.policyVersion === input.policyAccepted;
    case "start": return r.state === "SERVICING";
    case "delivery": return r.state === "AWAITING_ACCEPTANCE" && containsInput(r.delivery, input);
    case "accept": return r.state === "ACCEPTED" && r.acceptedDeliveryVersion === input.deliveryVersion;
    case "reject": return r.state === "SERVICING" && containsInput(r.delivery?.rejection, input);
    case "cancel": return r.state === "CANCELLED" || r.state === "CANCEL_REQUESTED";
    case "refund-proposals": return containsInput(r.refund, input);
    case "refund-confirmation": return !!r.refund && r.refund.version === input.refundVersion &&
      (root === "provider" ? r.refund.providerConfirmed : r.refund.buyerConfirmed);
    case "refund-approve":
    case "refund-reject": return !!r.refund && r.refund.version === input.refundVersion &&
      r.refund.state === (intent.path.endsWith("/refund-approve") ? "APPROVED" : "REJECTED") &&
      r.refund.review?.reason === input.reason;
    default: return false;
  }
}
