import { ecoCheckoutSchema, ecoFileSchema, ecoMerchantSchema, ecoResultSchema } from "@/lib/api/ecoservices";
import type { EcoIntent } from "./shared";

// A well-formed response for another entity does not resolve this operation.
// Use only the identifiers present in both the original route and the receipt.
export function matchesReceipt(intent: EcoIntent, data: unknown): boolean {
  const [root, target, child] = intent.path.split("/");
  const id = root === "provider" ? child : target;
  switch (intent.output) {
    case "file": {
      const file = ecoFileSchema.safeParse(data).data;
      return file?.state === "CONFIRMED" &&
        file.parentKind === (root === "applications" ? "APPLICATION" : "REQUEST") &&
        file.parentId === (id === "files" ? "" : id);
    }
    case "merchant": return ecoMerchantSchema.safeParse(data).data?.applicationId === id;
    case "checkout": return ecoCheckoutSchema.safeParse(data).data?.orderId === id;
    case "financial": return true; // The validated fee projection has no IDs.
  }
  const result = ecoResultSchema.safeParse(data).data;
  if (!result || Object.keys(result).length !== 1) return false;
  if (root === "applications") return !!result.application && (!id || result.application.id === id);
  if (target === "listings") return !!result.listing && (!id || result.listing.id === id);
  if (root === "catalog") return result.request?.listingId === id;
  return result.request?.id === id;
}
