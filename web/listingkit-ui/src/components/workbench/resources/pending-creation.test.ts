import { webcrypto } from "node:crypto";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { installCreationLocks } from "./creation-lock.fixture";
import { withCreation } from "./pending-creation";

const slot = "create:actor/owner";
beforeEach(() => {
  vi.stubGlobal("crypto", webcrypto);
  installCreationLocks();
});
afterEach(() => {
  localStorage.clear();
  Reflect.deleteProperty(navigator, "locks");
  vi.unstubAllGlobals();
});

it("keeps the lock through the owner's response and never queues an old click", async () => {
  const started = Promise.withResolvers<void>(), receipt = Promise.withResolvers<void>();
  const original = crypto.randomUUID(), other = crypto.randomUUID();
  const first = withCreation(slot, "body", original, false, async marker => {
    started.resolve();
    await receipt.promise;
    marker.clear();
  });
  await started.promise;
  const dispatch = vi.fn();
  try {
    await expect(withCreation(slot, "body", other, false, dispatch)).rejects.toThrow(/另一页面/);
    await expect(withCreation(slot, "body", original, true, dispatch)).rejects.toThrow(/另一页面/);
    expect(dispatch).not.toHaveBeenCalled();
    await withCreation("another-owner", "body", other, false, async marker => {
      expect(marker.key).toBe(other);
      marker.clear();
    });
    expect(localStorage.getItem(slot)).toContain(original);
  } finally {
    receipt.resolve();
    await first;
  }
  expect(localStorage.getItem(slot)).toBeNull();
});

it("a late response cannot clear a replacement marker or submit a stale retry", async () => {
  const original = crypto.randomUUID(), replacement = crypto.randomUUID();
  await withCreation(slot, "body", original, false, async marker => {
    localStorage.setItem(slot, localStorage.getItem(slot)!.replace(original, replacement));
    marker.clear();
  });
  expect(localStorage.getItem(slot)).toContain(replacement);
  const dispatch = vi.fn();
  await expect(withCreation(slot, "body", original, true, dispatch)).rejects.toThrow(/记录已变化/);
  expect(dispatch).not.toHaveBeenCalled();
  expect(localStorage.getItem(slot)).toContain(replacement);
});
