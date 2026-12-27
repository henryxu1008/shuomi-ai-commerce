import { z } from "zod";
import { COLLECTION_MAX_BYTES, collectionID, collectionCommandSchema } from "../contracts/product-collection";
import type { CollectionIntent } from "./product-collection";

export const collectionIntentStorageKey = "listingkit.collection.intent";
const identity = z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/);
const envelope = z.object({ userId: identity, organizationId: identity, key: collectionID, command: collectionCommandSchema }).strict();
function parseCollectionIntent(raw: string | null): CollectionIntent | null {
  if (!raw || new TextEncoder().encode(raw).length > COLLECTION_MAX_BYTES + 1024) return null;
  try { const parsed = envelope.safeParse(JSON.parse(raw)); return parsed.success ? parsed.data : null; }
  catch { return null; }
}
export function loadCollectionIntent(): CollectionIntent | null {
  try { return parseCollectionIntent(localStorage.getItem(collectionIntentStorageKey)); } catch { return null; }
}
export function saveCollectionIntent(intent: CollectionIntent | null, expected: CollectionIntent | null): boolean {
  try {
    const stored = localStorage.getItem(collectionIntentStorageKey);
    // An old page can neither restore a completed command nor clear a newer one.
    if (expected) {
      const prior = parseCollectionIntent(stored);
      if (!prior || JSON.stringify(prior) !== JSON.stringify(parseCollectionIntent(JSON.stringify(expected)))) return false;
      if (intent !== null) return intent === expected;
    } else if (stored !== null) return false;
    if (intent === null) {
      localStorage.removeItem(collectionIntentStorageKey); return true;
    }
    const raw = JSON.stringify(intent);
    if (!parseCollectionIntent(raw)) return false;
    localStorage.setItem(collectionIntentStorageKey, raw);
    return true;
  } catch { return false; }
}
