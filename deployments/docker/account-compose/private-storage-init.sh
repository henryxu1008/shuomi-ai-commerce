#!/bin/sh
# A fixed profile selects only the credentials and policy mounted for this service.
set -eu
umask 077

test "$#" = 1 || { echo 'Expected a private storage profile' >&2; exit 2; }
module=$1
case "$module" in
 knowledge)
  endpoint=http://knowledge-objects:9000
  root_dir=/private
  key_prefix=/private/
  bucket=knowledge
  capacity_prefix=knowledge/
  policy=/init/policy.json ;;
 ecoservices)
  endpoint=http://127.0.0.1:9101
  root_dir=/ecoservices-private
  key_prefix=/object-runtime/
  bucket=ecoservices
  capacity_prefix=ecoservices/files/
  policy=/init/ecoservices-storage-policy.json ;;
 qualification)
  endpoint=http://127.0.0.1:9000
  root_dir=/qualification-private
  key_prefix=/runtime/qualification-
  bucket=qualifications
  policy=/init/qualification-storage-policy.json ;;
 *) echo 'Unknown private storage profile' >&2; exit 2 ;;
esac

export MC_CONFIG_DIR="/tmp/$module-mc"
root_password=$(cat "$root_dir/root-password")
access_key=$(cat "${key_prefix}access-key")
secret_key=$(cat "${key_prefix}secret-key")
if ! test -n "$root_password" || ! test -n "$access_key" || ! test -n "$secret_key"; then
 echo 'Missing private storage credentials' >&2
 exit 1
fi

printf '%s\n%s\n' "${module}_local_root" "$root_password" | mc alias set local "$endpoint" >/dev/null
mc mb --ignore-existing "local/$bucket" >/dev/null
mc anonymous set none "local/$bucket" >/dev/null
mc admin policy create local "$module-runtime" "$policy" >/dev/null
printf '%s\n%s\n' "$access_key" "$secret_key" | mc admin user add local >/dev/null
mc admin policy attach local "$module-runtime" --user "$access_key" >/dev/null
if test "$module" != qualification && test "${ACCOUNT_STORAGE_CAPACITY_ENABLED:-}" = 1; then
 work=$(mktemp -d)
 trap 'rm -rf "$work"' EXIT
 mc admin info --json local > "$work/operator-info.json"
 jq -er '.info.deploymentID | select(type=="string" and test("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$") and .!="00000000-0000-0000-0000-000000000000")' "$work/operator-info.json" > "$work/deployment-id"
 if test -e /capacity-identity/deployment-id; then
  cmp -s /capacity-identity/deployment-id "$work/deployment-id" || { echo 'MinIO deployment changed; original capacity identity retained' >&2; exit 1; }
 fi
 mc admin policy create local "$bucket-capacity-read" /init/capacity-policy.json >/dev/null
 mc admin policy attach local "$bucket-capacity-read" --user "$access_key" >/dev/null
 printf '%s\n%s\n' "$access_key" "$secret_key" | mc alias set capacity-runtime "$endpoint" >/dev/null
 mc admin info --json capacity-runtime > "$work/runtime-info.json"
 jq -er '.info.deploymentID' "$work/runtime-info.json" > "$work/runtime-id"
 cmp -s "$work/deployment-id" "$work/runtime-id" || { echo 'runtime capacity identity verification failed' >&2; exit 1; }
 # Verify the same narrow credentials can read the exact metered prefix/versions.
 # The application retains sole ownership of empty-namespace admission/registration.
 mc ls --json --recursive --versions "capacity-runtime/$bucket/$capacity_prefix" > "$work/versions.json"
 cp "$work/deployment-id" /capacity-identity/deployment-id.tmp
 chmod 600 /capacity-identity/deployment-id.tmp
 mv /capacity-identity/deployment-id.tmp /capacity-identity/deployment-id
 echo 'Original MinIO capacity identity and read policy ready'
fi
case "$module" in
 ecoservices) echo 'Private ecosystem qualification object storage ready' ;;
 qualification) echo 'Private qualification object storage ready' ;;
esac
