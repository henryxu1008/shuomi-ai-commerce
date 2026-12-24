#!/bin/sh
# These two existing service commands share only the retained-manifest lifecycle.
# Compose still gives each installer its own writable state and its original mounts.
set -eu
umask 077
case "$#:${0##*/}" in
 0:chat-init) role=chat; marker=chat-conversations-v1 ;;
 0:ecoservices-init) role=ecoservices; marker=ecoservices-qualification-v1 ;;
 *) echo 'Expected the fixed Chat or Ecoservices installer entrypoint' >&2; exit 2 ;;
esac
base=/base/current-application.json
runtime=/runtime/current-application.json
test -s "$base"
digest() {
 sum=$(sha256sum "$1") || return 1
 printf '%s\n' "${sum%% *}"
}
source_hash=$(digest "$base")
if [ "$role" = chat ]; then
 organizations=$(printf '%s' "${CHAT_ALLOWED_ORGANIZATION_IDS:?explicit trial organizations required}" | jq -ce 'select(type=="array" and length>0 and length<=64 and length==(unique|length) and all(.[]; type=="string" and test("^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$")))')
fi
# V3 already contains the original invocation, tool and model-owner schema.
# Keep the old marker byte-for-byte on retained starts. Only a fresh Chat
# installer may admit the narrow dynamic consumer.
if [ "$role" = chat ] && test ! -f /state/.complete && jq -e '.nativeModelOwnerCredentials==true and .modelRoutePricing.ownedCommerceActionTests==true and .productAgent.enabled==false and .productAgent.database.user=="product_agent_runtime" and .channelCredentials.reader=={host:"127.0.0.1",port:5433,user:"ai_channel_secret_reader",database:"product_agent",maxConnections:2}' "$base" >/dev/null; then
 marker=chat-commerce-goal-v2
fi
if [ -f /state/.complete ]; then
 if [ "$role" = chat ] && [ "$(cat /state/.complete)" = chat-commerce-goal-v2 ]; then marker=chat-commerce-goal-v2; fi
 test "$(cat /state/.complete)" = "$marker"
 test "$source_hash" = "$(cat /state/source-manifest.sha256)" || { echo 'Base manifest changed; inspect the retained installation' >&2; exit 1; }
 test -s "$runtime"
 test "$(digest "$runtime")" = "$(cat /state/runtime-manifest.sha256)"
 case "$role" in
  chat)
   test -s /state/runtime-password
   jq -e --arg marker "$marker" --argjson organizations "$organizations" --rawfile password /state/runtime-password '.aiWorkbench.enabled==true and .aiWorkbench.conversationOnly==true and .aiWorkbench.allowedOrganizationIds==$organizations and (.aiWorkbench.dynamicCommerceGoal//false)==($marker=="chat-commerce-goal-v2") and .aiWorkbench.database.password==$password' "$runtime" >/dev/null ;;
  ecoservices)
   test -s /object-root/root-password
   test -s /object-runtime/access-key
   test -s /object-runtime/secret-key
   jq -e '.ecoservices.enabled==true and .ecoservices.nonPaymentOnly==true' "$runtime" >/dev/null ;;
 esac
 echo "$role: original private runtime configuration retained"
 exit 0
fi
test ! -f /state/.started || { echo "Inspect interrupted $role installation before retry; facts retained" >&2; exit 1; }
case "$role" in
 chat) jq -e '.ecoservices.enabled==true and .productAgent.enabled==false and .productAgent.database.database=="product_agent" and .aiWorkbench==null' "$base" >/dev/null ;;
 ecoservices) jq -e '.productCollections==true and .dataServices!=null and .ecoservices==null' "$base" >/dev/null ;;
esac

# Select one owner only. None of the other service's volumes or secrets are needed.
export PGHOST=127.0.0.1 PGPORT=5433 PGUSER=business_cluster_admin
PGPASSWORD=$(cat /secrets/admin/admin-password)
export PGPASSWORD

private_hex() {
 value=$(openssl rand -hex "$1")
 test "${#value}" -eq "$((2 * $1))"
 printf '%s' "$value" > "$2"
 unset value
}
begin_empty_install() {
 # Check both the client's exit status and the complete scalar; no pipeline.
 count=$(psql -X -v ON_ERROR_STOP=1 -d "$1" -At -c "$2") || { echo "$role: database preflight failed" >&2; exit 1; }
 [ "$count" = 0 ] || { echo "$role: expected an empty installation target" >&2; exit 1; }
 staged=$(mktemp /runtime/.manifest.XXXXXX)
 trap 'rm -f "$staged"' EXIT
 touch /state/.started
}
install_chat() {
 begin_empty_install product_agent "SELECT (SELECT count(*) FROM pg_namespace WHERE nspname='ai_workbench')+(SELECT count(*) FROM pg_roles WHERE rolname='ai_workbench_runtime')"
 private_hex 24 /state/runtime-password
 test -s /state/runtime-password
 {
 printf "\\set runtimepassword '%s'\n" "$(cat /state/runtime-password)"
 cat <<'SQL'
CREATE ROLE ai_workbench_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'runtimepassword';
ALTER ROLE ai_workbench_runtime SET statement_timeout='10s';
GRANT CONNECT ON DATABASE product_agent TO ai_workbench_runtime;
SQL
 } | psql -X -v ON_ERROR_STOP=1 -d product_agent
 unset PGPASSWORD
 AI_WORKBENCH_SCHEMA_DSN="host=127.0.0.1 port=5433 user=product_agent_owner password=$(cat /secrets/product-agent-owner/product-agent-db-password) dbname=product_agent sslmode=disable" ai-workbench-schema-init --runtime-role ai_workbench_runtime
 jq --arg marker "$marker" --argjson organizations "$organizations" --rawfile password /state/runtime-password '
  .aiWorkbench={enabled:true,conversationOnly:true,allowedOrganizationIds:$organizations,
  database:(.productAgent.database+{user:"ai_workbench_runtime",password:$password,maxConnections:4})} |
  if $marker=="chat-commerce-goal-v2" then .aiWorkbench.dynamicCommerceGoal=true else . end
 ' "$base" > "$staged"
}

install_ecoservices() {
 begin_empty_install postgres "SELECT count(*) FROM pg_database WHERE datname='ecoservices'"
 private_hex 24 /state/owner-password
 private_hex 24 /state/runtime-password
 test -s /state/owner-password
 test -s /state/runtime-password
 {
 printf "\\set ownerpassword '%s'\n" "$(cat /state/owner-password)"
 printf "\\set runtimepassword '%s'\n" "$(cat /state/runtime-password)"
 cat <<'SQL'
CREATE ROLE ecoservices_owner LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'ownerpassword';
CREATE ROLE ecoservices_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'runtimepassword';
ALTER ROLE ecoservices_runtime SET statement_timeout='10s';
CREATE DATABASE ecoservices OWNER ecoservices_owner;
REVOKE ALL ON DATABASE ecoservices FROM PUBLIC;
GRANT CONNECT ON DATABASE ecoservices TO ecoservices_runtime;
SQL
 } | psql -X -v ON_ERROR_STOP=1 -d postgres
 psql -X -v ON_ERROR_STOP=1 -d ecoservices -c 'REVOKE CREATE ON SCHEMA public FROM PUBLIC;'
 ECOSERVICES_SCHEMA_DSN="host=127.0.0.1 port=5433 user=ecoservices_owner password=$(cat /state/owner-password) dbname=ecoservices sslmode=disable" ecoservices-schema-init
 private_hex 24 /object-root/root-password
 private_hex 16 /object-runtime/access-key
 private_hex 24 /object-runtime/secret-key
 jq --rawfile password /state/runtime-password --rawfile ak /object-runtime/access-key --rawfile sk /object-runtime/secret-key '
  .ecoservices={enabled:true,nonPaymentOnly:true,
  database:{host:"127.0.0.1",port:5433,user:"ecoservices_runtime",password:$password,database:"ecoservices",maxConnections:4},
  storage:{mode:"aws",region:"us-east-1",bucket:"ecoservices",endpoint:"http://127.0.0.1:9101",accessKeyId:$ak,secretAccessKey:$sk}}
 ' "$base" > "$staged"
 chmod 600 /object-root/root-password /object-runtime/*
}
case "$role" in
 chat) install_chat ;;
 ecoservices) install_ecoservices ;;
esac
chmod 600 "$staged"
mv "$staged" "$runtime"
printf '%s\n' "$source_hash" > /state/source-manifest.sha256
digest "$runtime" > /state/runtime-manifest.sha256
printf '%s\n' "$marker" > /state/.complete
echo "$role: original owner installed; no model call, payment or sample data"
