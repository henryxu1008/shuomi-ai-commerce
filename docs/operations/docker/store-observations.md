# Store observation internal preparation

This optional stage implements [the approved preparation stage](../../architecture/store-observations-preparation-runtime.md). On a **new, empty** project with owner authorization, run `sh ./start.sh --store-observations start` from `deployments/docker`. This also selects the scoped Chat and acquisition stages; the org allowlist and prepared images remain mandatory. The backend uses the existing `data-services-runtime` image target. Retained instances below keep their original release, not this fresh-install command.

The retained Store manifest must point exactly to 127.0.0.1:5433 / store_center before any owner operation or installation marker. The current Store schema must already be installed, `workbench_stores` empty, and `shein_observations` absent. This adds only the original four observation tables and minimal serving grants through `store-center-schema-init -observations-only`; it does not run base Store migrations or other initializers. Nonempty Store or an existing observation schema fails without deleting or changing facts. Obtain explicit authority for the named retained database before installation and save a private Store backup and original manifests/images first. A serving constructor never provisions schema.

For an authorized retained update, build the current backend/UI and schema-init images without changing source bind paths; apply a last private image overlay if needed. Using the same project/environment and complete Compose file set, first `docker compose … run --rm --no-deps store-observations-init`, then `docker compose … up -d --no-deps current-application listingkit-ui`. Do not run the previous initializers. Keep support private mounts/network/credentials and all named volumes. Restart the serving containers directly using the existing retained startup script; the worker lives inside the backend process.

The initializer verifies its source/output digests, completed marker and serving privileges through read-only `store-center-schema-init -config /absolute/private-serving.json -observations-verify` on repetition; it performs no schema operation on a completed run. It also verifies serving privileges before publishing a new manifest. Revoked grants fail without automatic restoration. A partial run or changed base/output is an operator inspection stop, not permission to reinstall or clear state. Never print either manifest or owner credentials.

Normal entries: `/workbench/store-products` and `/workbench/store-orders`. Current enterprise read permissions still apply. Their capabilities report `runtimeReady=true`, `providerConfigured=false`, `available=false`, `canSync=false` once the real worker is started. No product/order/statistic/sync command read or write is admitted. Store catalog/Cockpit consumers receive no saved-observation service during preparation, preserving their existing unknown/unavailable projection. Queue `store-observations-current` registers the existing `StoreObservationsV1` workflow; startup/fatal/shutdown readiness remains the existing lifecycle. Real SHEIN, models, payments and user acceptance are NOT_RUN.



## Retained observation history (read only)

This is not fresh preparation or full execution. An existing observation configuration with both Temporal fields empty and preparation disabled is admitted as history only for the retained Shopify-started installation plus Cockpit, with no official observation execution applications, Shopify lifecycle notifications, or other platform applications. The existing four-table schema and exact SELECT-only ACL must already match, and no observation may be pending or running. No runtime schema initialization, grants, workers, provider calls, synchronization, command/detail/tracking endpoints or saved-amount consumer are enabled.

The original Products and Orders list entries remain available to members with current read permission; supply capabilities are unavailable. Historical entries require current Store membership, authorization and exact local binding evidence, rechecked before response. Missing or changed evidence yields an incomplete/empty projection, not inferred data. Capabilities explicitly report historyReadOnly, runtimeReady=false, providerConfigured=false and canSync=false; the read-only flag never authorizes synchronization. The former savedOnly field remains unknown to the strict loader and may be removed only by an authorized retained-version migration for the verified original read-only shape. Partial/mixed execution configuration fails closed. Neither this contract nor a successful isolated test authorizes a deployment.

## Non-destructive rollback

Stop the backend/worker first. An old manifest with observations disabled cannot use newly enabled observation grants. Under the same explicit Store owner authority, perform this narrow transaction:

```sql
BEGIN;
REVOKE ALL ON shein_observations.commands, shein_observations.syncs,
  shein_observations.records, shein_observations.heads FROM store_center_runtime;
REVOKE USAGE ON SCHEMA shein_observations FROM store_center_runtime;
COMMIT;
```

Leave every table and business row intact. Run the old strict disabled permission preflight and start the saved old images/manifest only after it passes. An explicit later re-enable restores the existing observation grants through `store-center-schema-init -config /absolute/private-owner.json -observations-grants-only`, under separately confirmed owner authority. This command requires the original owner-controlled four-table schema, changes no base Store grants and preserves every business row. It must not call InstallObservations again or discard the completed manifest volume. The three observation narrow modes are mutually exclusive and cannot run base or Cockpit installation. Retained observation facts prevent entering provider-free preparation. Restore full execution only with a separately validated real official application and Store connection configuration.

The observation verifier retains the original table presence/count and exact runtime privilege contract. This rollout installs the original embedded schema and rollback/re-enable changes grants only. It does not certify arbitrary owner-side column/constraint/index rewrites or repair schema drift; such maintenance hardening is recorded separately in PR #654 (4242048994, BACKLOG).
