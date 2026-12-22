#!/bin/sh
# Loaded only by the #36 image after account-schema-init validates the mode,
# original topology, retained sample and the dedicated runtime credentials.

initialize_issue36_trial() {
  if [ -f "$state/.init-complete" ]; then return; fi
  owner_dsn="postgresql://store_center_owner:$(tr -d '\r\n' < "$store_owner_secret/store-owner-password")@127.0.0.1:5433/store_center?sslmode=disable"
  issue36-local-trial-init -mode schema -config "$work/store-owner-schema.json"
  psql "$owner_dsn" -v ON_ERROR_STOP=1 -f /etc/issue36-listing-schema.sql
  psql "$owner_dsn" -v ON_ERROR_STOP=1 <<SQL
GRANT CONNECT ON DATABASE store_center TO issue36_trial_runtime;
GRANT USAGE ON SCHEMA public TO issue36_trial_runtime;
GRANT SELECT ON TABLE public.workbench_stores TO issue36_trial_runtime;
GRANT SELECT, INSERT, UPDATE ON TABLE
  public.product_snapshot_versions, public.product_snapshot_heads,
  public.product_source_publications, public.product_source_publication_receipts,
  public.product_title_proposals, public.product_title_operations,
  public.product_approved_assets, public.product_approval_receipts,
  public.product_approved_inventory_heads, public.product_approved_inventory_version_heads,
  public.listing_shein_records, public.listing_shein_record_operations
  TO issue36_trial_runtime;
SQL
  jq --rawfile password "$issue36_trial_runtime_secret/password" \
    '.localTrial = {enabled:true,database:{host:"127.0.0.1",port:5433,user:"issue36_trial_runtime",password:($password|rtrimstr("\n")),database:"store_center",maxConnections:4}}' \
    "$runtime/current-application.json" > "$runtime/current-application.json.tmp"
  chmod 600 "$runtime/current-application.json.tmp"
  mv "$runtime/current-application.json.tmp" "$runtime/current-application.json"
  issue36-local-trial-init -mode seed -config "$work/store-owner-schema.json" \
    -organization-id "$(tr -d '\r\n' < "$runtime/signup-org-id")" \
    -actor-id "$(tr -d '\r\n' < "$runtime/bootstrap-user-id")" \
    -sample-output "$runtime/issue36-sample.json"
}
