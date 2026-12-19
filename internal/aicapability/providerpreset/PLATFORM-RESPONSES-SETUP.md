# Platform GRSai and Bailian credential setup

This patch makes the two existing provider cards available for credential
configuration without opening the legacy Responses workflow. It is separate
from the fixed nine-provider group and from future UX and execution work.

- Dedicated scope: the existing platform-maintainer organization/project and
  authorized platform administrators; trusted opt-in is
  platformTextSetupTemplates. Omission keeps new saves/rotation off. The old
  legacy flags, enterprise scope and customer choices are unchanged.
- Persistently setup-only identities platform-grsai-text-setup-v1 and
  platform-bailian-text-setup-v1 use a separate registration CHECK group.
  GRSai is fixed to its official configured address, and Bailian must be an
  official Beijing workspace. The receipt freezes the validated non-secret
  endpoint internally. No browser or receipt contains a live secret.
- Existing ledger/dispatch not changed. The reader cannot decrypt these keys
  for use. Platform model drafts and empty or nonempty publications, specific
  price attachment, old probes and image-planning defaults cannot use the new
  accounts. Separate pricing of unrelated services is unchanged.
- To roll out after review: install the paired compatible reader first with
  no new scope, then have product_agent_owner run
  product-agent-runtime-prepare --target platform-text-setup-registration,
  then enable only the exact templates for the existing test maintainer.
  Do not run platform-grsai-text or platform-bailian-text as a shortcut.
  Before DDL, rollback may restore old containers. After DDL, retain a
  reader of the new schema; rollback removes scope only, preserving existing
  read, stop and original receipt recovery. Do not delete schema/data or boot
  the old CHECK decoder.
