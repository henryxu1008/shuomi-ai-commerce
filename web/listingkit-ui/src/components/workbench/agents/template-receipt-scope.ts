import { pendingPayloadDigest } from "../resources/pending-payload";

// The Workbench shell also sees permission and organization changes while
// the template editor is unmounted. Keep its cleanup independent of the form.
export const templateReceiptSlot = "workbench.agent-template-receipts";

export function templateAuthority(
  userId: string,
  organizationId: string,
  memberId: string | undefined,
  roles: readonly string[],
  permissions: readonly string[],
) {
  return JSON.stringify([userId, organizationId, memberId, [...roles].sort(), [...permissions].sort()]);
}

export function clearTemplateReceipts() {
  try {
    sessionStorage.removeItem(templateReceiptSlot);
  } catch {
    // Storage can be disabled. A marker alone never authorizes any operation.
  }
}

// On a hard navigation there is no previous React context to compare. Only
// remove the exact marker observed before the asynchronous digest started.
export async function reconcileTemplateAuthority(authority: string) {
  try {
    const previous = sessionStorage.getItem(templateReceiptSlot);
    if (!previous) return;
    const current = await pendingPayloadDigest(authority);
    if (JSON.parse(previous)?.authority !== current && sessionStorage.getItem(templateReceiptSlot) === previous) {
      clearTemplateReceipts();
    }
  } catch {
    // Saving also checks the signed-in generation and the full marker.
    // A failed comparison is no reason to discard an unresolved receipt.
  }
}
