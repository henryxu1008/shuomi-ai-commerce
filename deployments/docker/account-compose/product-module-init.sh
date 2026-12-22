#!/bin/sh
# Fresh Data Services and opt-in plans are two modes of the same Product owner.
# The executable/mount name selects the mode, never a caller-provided flag.
set -eu
umask 077
case "$#:${0##*/}" in
 0:data-services-init)
  test ! -f /schema-state/.init-complete || { echo 'data services require a new empty Product installation' >&2; exit 1; }
  base=/runtime/current-application.json
  for path in /secrets/acquisition-runtime/acquisition-runtime-password /secrets/data-services-runtime/password "$base"; do
   test -s "$path" || { echo 'data services installation inputs unavailable' >&2; exit 1; }
  done
  market=false
  if [ "${ACCOUNT_NATIVE_MODULES_ENABLED:-}" = 1 ]; then market=true; fi
  features="{\"dataServices\":true,\"supplyMarket\":$market}"
  set -- -confirm-empty-database product_acquisition ;;
 0:acquisition-plans-init.sh)
  base=/base/current-application.json
  test -s "$base"
  jq -e '.productCollections==true and .productAcquisitionDatabase.database=="product_acquisition" and .productAcquisitionDatabase.user=="source_acquisition_runtime"' "$base" >/dev/null
  features='{"acquisitionPlans":true}'
  set -- -enable-acquisition-plans -confirm-database product_acquisition ;;
 *) echo 'Expected a fixed Product installer entrypoint' >&2; exit 2 ;;
esac

test -s /secrets/acquisition-owner/acquisition-db-password
work=$(mktemp -d)
staged=
credential_tmp=
trap 'rm -rf "$work"; test -z "$staged" || rm -f "$staged"; test -z "$credential_tmp" || rm -f "$credential_tmp"' EXIT
jq -n --argjson features "$features" --rawfile password /secrets/acquisition-owner/acquisition-db-password \
 '{schemaVersion:1,collections:true} + $features + {database:{host:"127.0.0.1",port:5433,user:"acquisition_owner",password:($password|rtrimstr("\n")),database:"product_acquisition"}}' > "$work/product.json"
product-acquisition-init -config "$work/product.json" "$@"

# Stage on the runtime volume itself so the final rename cannot cross filesystems.
staged=$(mktemp /runtime/.manifest.XXXXXX)
case "${0##*/}" in
 data-services-init)
 jq --rawfile productPassword /secrets/acquisition-runtime/acquisition-runtime-password --rawfile dataPassword /secrets/data-services-runtime/password \
  '.productCollections=true |
  .productAcquisitionDatabase={host:"127.0.0.1",port:5433,user:"source_acquisition_runtime",password:($productPassword|rtrimstr("\n")),database:"product_acquisition",maxConnections:4} |
  .dataServices={database:{host:"127.0.0.1",port:5433,user:"data_services_runtime",password:($dataPassword|rtrimstr("\n")),database:"product_acquisition",maxConnections:4},temporalAddress:"127.0.0.1:7233",temporalNamespace:"default",browserExecutable:"/opt/data-services/chromium",driverDirectory:"/opt/data-services/playwright",enabledSites:["us","uk","de","fr","it","es","ca","jp","au","mx","br","in","ae","sa"],trustedProxyCIDRs:["127.0.0.1/32","::1/128"]}' \
  "$base" > "$staged" ;;
 acquisition-plans-init.sh)
  if [ ! -s /collector-private/credential ]; then
   credential_tmp=$(mktemp /collector-private/.credential.XXXXXX)
   credential=$(openssl rand -hex 32)
   test "${#credential}" -eq 64
   printf '%s' "$credential" > "$credential_tmp"
   unset credential
   chgrp 65534 "$credential_tmp"
   chmod 440 "$credential_tmp"
   mv "$credential_tmp" /collector-private/credential
  fi
 jq --rawfile credential /collector-private/credential \
  '.acquisitionPlans=true | .browserCollector={endpoint:"http://browser-collector:19545",credential:$credential,timeout:40000000000}' \
  "$base" > "$staged" ;;
esac
chmod 600 "$staged"
mv "$staged" /runtime/current-application.json
