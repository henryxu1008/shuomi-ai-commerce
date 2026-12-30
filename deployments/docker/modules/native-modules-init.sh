#!/bin/sh
# Consume existing owner installers once, after the base/Product fresh install.
set -eu
. /usr/local/lib/account-compose/deployment-origins.sh
account_resolve_origins
umask 077
test "${ACCOUNT_NATIVE_MODULES_ENABLED:-}" = 1
case "${ACCOUNT_APPLICATION_PORT:-}" in ''|*[!0-9]*) echo 'application port required' >&2; exit 1 ;; esac
test "$ACCOUNT_APPLICATION_PORT" -ge 1 && test "$ACCOUNT_APPLICATION_PORT" -le 65535
if test -f /state/.complete; then
 # Existing installations retain their original contract; never add roles or
 # schema to a retained database while starting a newer image.
 case "$(cat /state/.complete)" in
  native-modules-v1) ;;
  native-modules-v2|native-modules-v3)
   jq -e '.productAgent.enabled==false and .aiWorkbench==null and .marketResearch.database.user=="product_research_runtime" and .modelRoutePricing.writer.user=="model_route_config_writer" and ((.modelRoutePricing.bindings//[])|length==0) and ((.modelRoutePricing.commerceDecisionEvidence//[])|length==0) and .channelCredentials.managementWriter.user=="title_credential_writer" and .nativeModelOwnerCredentials==true and .modelRoutePricing.writer.password==null and .channelCredentials.managementWriter.password==null and .channelCredentials.protectionKey==null' /runtime/current-application.json >/dev/null
   case "$(cat /state/.complete)" in
    native-modules-v2)
     jq -e '(.modelRoutePricing.ownedCommerceActionTests//false)==false and .channelCredentials.reader==null' /runtime/current-application.json >/dev/null ;;
    native-modules-v3)
     jq -e '.modelRoutePricing.ownedCommerceActionTests==true and .channelCredentials.reader=={host:"127.0.0.1",port:5433,user:"ai_channel_secret_reader",database:"product_agent",maxConnections:2}' /runtime/current-application.json >/dev/null ;;
   esac
   test -s /model-private/credentials.json ;;
  *) echo 'Unknown native module installation marker' >&2; exit 1 ;;
 esac
 test -s /runtime/current-application.json
 test -s /qualification-storage-secret/root-password || { echo 'Retained qualification storage requires its original private root secret' >&2; exit 1; }
 echo 'Native module facts and configuration retained'
 exit 0
fi
test ! -f /state/.started || { echo 'Inspect interrupted empty installation before retry; facts retained' >&2; exit 1; }
test -s /base/current-application.json
jq -e '.productCollections == true and .dataServices != null and .projectCenter==null and .marketResearch==null and .modelRoutePricing==null and .channelCredentials==null and .referrals.instanceID=="local-account-center-compose" and (.referrals.signupOrganizationID|type=="string" and test("^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$"))' /base/current-application.json >/dev/null
test -s /secrets/acquisition-owner/acquisition-db-password
test -s /secrets/product-agent-owner/product-agent-db-password
test ! -e /model-private/credentials.json
touch /state/.started
export PGHOST=127.0.0.1 PGPORT=5433 PGUSER=business_cluster_admin
export PGPASSWORD="$(cat /secrets/admin/admin-password)"

create_owner() {
 psql -X -v ON_ERROR_STOP=1 -d postgres -At -c "SELECT count(*) FROM pg_database WHERE datname='$1'" | grep -qx 0
 openssl rand -hex 24 | tr -d '\n' > "/state/$1-owner-password"
 openssl rand -hex 24 | tr -d '\n' > "/state/$1-runtime-password"
 test -s "/state/$1-owner-password" && test -s "/state/$1-runtime-password"
 {
 printf "\\set ownerpassword '%s'\n" "$(cat /state/$1-owner-password)"
 printf "\\set runtimepassword '%s'\n" "$(cat /state/$1-runtime-password)"
 cat <<'SQL'
CREATE ROLE :"owner" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'ownerpassword';
CREATE ROLE :"runtime" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'runtimepassword';
ALTER ROLE :"runtime" SET statement_timeout='10s';
CREATE DATABASE :"database" OWNER :"owner";
REVOKE ALL ON DATABASE :"database" FROM PUBLIC;
GRANT CONNECT ON DATABASE :"database" TO :"runtime";
SQL
 } | psql -X -v ON_ERROR_STOP=1 -d postgres -v database="$1" -v owner="$2" -v runtime="$3"
 psql -X -v ON_ERROR_STOP=1 -d "$1" -c 'REVOKE CREATE ON SCHEMA public FROM PUBLIC;'
}

create_owner notification_center notification_center_owner notification_center_runtime
create_owner agent_customization agent_customization_owner agent_customization_runtime
create_owner ai_projects ai_projects_owner ai_projects_runtime
create_owner reports report_center_owner report_center_runtime
psql -X -v ON_ERROR_STOP=1 -d postgres -c 'ALTER ROLE agent_customization_owner NOLOGIN; ALTER ROLE report_center_owner NOLOGIN;'
NOTIFICATION_CENTER_SCHEMA_DSN="host=127.0.0.1 port=5433 user=notification_center_owner password=$(cat /state/notification_center-owner-password) dbname=notification_center sslmode=disable" notification-center-schema-init --runtime-role notification_center_runtime
AGENT_CUSTOMIZATION_SCHEMA_DSN="host=127.0.0.1 port=5433 user=business_cluster_admin password=$PGPASSWORD dbname=agent_customization sslmode=disable" agent-customization-schema-init --runtime-role agent_customization_runtime
PROJECT_CENTER_SCHEMA_DSN="host=127.0.0.1 port=5433 user=ai_projects_owner password=$(cat /state/ai_projects-owner-password) dbname=ai_projects sslmode=disable" project-center-schema-init --runtime-role ai_projects_runtime --expected-database ai_projects --expected-owner ai_projects_owner --expected-server-address 127.0.0.1 --expected-server-port 5433
printf 'host=127.0.0.1 port=5433 user=business_cluster_admin password=%s dbname=reports sslmode=disable\n' "$PGPASSWORD" > /state/reports-owner-dsn
report-center-schema-init -dsn-file /state/reports-owner-dsn -confirm-database reports -install-empty-schema

openssl rand -hex 24 | tr -d '\n' > /state/product-runtime-password
test -s /state/product-runtime-password
{
printf "\\set password '%s'\n" "$(cat /state/product-runtime-password)"
cat <<'SQL'
CREATE ROLE product_agent_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'password';
ALTER ROLE product_agent_runtime SET statement_timeout='10s';
GRANT CONNECT ON DATABASE product_agent TO product_agent_runtime;
SQL
} | psql -X -v ON_ERROR_STOP=1 -d postgres
psql -X -v ON_ERROR_STOP=1 -d product_agent -c 'GRANT SELECT ON public.ai_invocations TO product_agent_runtime;'
AGENT_CONFIGURATION_SCHEMA_DSN="host=127.0.0.1 port=5433 user=business_cluster_admin password=$PGPASSWORD dbname=product_agent sslmode=disable" agent-configuration-schema-init --runtime-role product_agent_runtime

# Fresh business owners, not additional Agent services. The original narrow
# installers own their schema and grants. No provider credential, selection,
# model evidence, project admission or execution policy is generated here.
prepare_role() {
 role=$1; database=$2; limit=$3
 openssl rand -hex 24 | tr -d '\n' > "/state/$role-password"
 test "$(wc -c < "/state/$role-password")" -eq 48
 {
  printf "\\set password '%s'\n" "$(cat "/state/$role-password")"
  cat <<'SQL'
CREATE ROLE :"role" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT :limit PASSWORD :'password';
ALTER ROLE :"role" SET statement_timeout='10s';
GRANT CONNECT ON DATABASE :"database" TO :"role";
SQL
 } | psql -X -v ON_ERROR_STOP=1 -d postgres -v role="$role" -v database="$database" -v limit="$limit"
}
prepare_role product_research_runtime product_acquisition 4
prepare_role product_review_runtime product_acquisition 4
prepare_role model_route_config_writer product_agent 2
prepare_role title_credential_writer product_agent 2
prepare_role ai_channel_secret_reader product_agent 2
product_run_dsn="host=127.0.0.1 port=5433 user=product_agent_owner password=$(cat /secrets/product-agent-owner/product-agent-db-password) dbname=product_agent sslmode=disable"
product_review_dsn="host=127.0.0.1 port=5433 user=acquisition_owner password=$(cat /secrets/acquisition-owner/acquisition-db-password) dbname=product_acquisition sslmode=disable"
MARKET_RESEARCH_SCHEMA_DSN="$product_review_dsn" market-research-schema-init --runtime-role product_research_runtime
PRODUCT_REVIEW_SCHEMA_DSN="$product_review_dsn" product-agent-runtime-prepare --target review
PRODUCT_REVIEW_SCHEMA_DSN="$product_review_dsn" product-agent-runtime-prepare --target review-drafts
PRODUCT_AGENT_SCHEMA_DSN="$product_run_dsn" product-agent-runtime-prepare --target run
# The original shared invocation ledger must be ready before enabling the
# bounded enterprise model test owner. Fresh installation only; no new
# admission, reservation, balance, price or invocation is created.
PRODUCT_AGENT_SCHEMA_DSN="$product_run_dsn" product-agent-runtime-prepare --target invocation-billing-mode
PRODUCT_AGENT_SCHEMA_DSN="$product_run_dsn" product-agent-runtime-prepare --target invocation-direct-settlement
PRODUCT_AGENT_SCHEMA_DSN="$product_run_dsn" product-agent-runtime-prepare --target invocation-shared-dispatch
PRODUCT_AGENT_SCHEMA_DSN="$product_run_dsn" product-agent-runtime-prepare --target invocation-platform-verification
AGENT_CONFIGURATION_SCHEMA_DSN="$product_run_dsn" agent-configuration-schema-init --runtime-role product_agent_runtime --model-route-pricing-only --model-route-writer-role model_route_config_writer
PRODUCT_AGENT_SCHEMA_DSN="$product_run_dsn" product-agent-runtime-prepare --target managed-model-channels
PRODUCT_AGENT_SCHEMA_DSN="$product_run_dsn" product-agent-runtime-prepare --target platform-openai-text
PRODUCT_AGENT_SCHEMA_DSN="$product_run_dsn" product-agent-runtime-prepare --target platform-text-setup-registration
unset product_run_dsn product_review_dsn
openssl rand -base64 32 | tr -d '\n' > /state/channel-protection-key
test "$(wc -c < /state/channel-protection-key)" -eq 44
# Only this installer and the serving application can mount the model owner
# secret bundle. Derived business manifests carry metadata, never these values.
jq -n --rawfile routes /state/model_route_config_writer-password --rawfile credentials /state/title_credential_writer-password --rawfile reader /state/ai_channel_secret_reader-password --rawfile protection /state/channel-protection-key \
 '{routeWriterPassword:$routes,credentialWriterPassword:$credentials,secretReaderPassword:$reader,protectionKey:$protection}' > /model-private/credentials.json.tmp
chmod 600 /model-private/credentials.json.tmp
mv /model-private/credentials.json.tmp /model-private/credentials.json

create_owner tool_market tool_market_owner tool_market_runtime
psql -X -v ON_ERROR_STOP=1 -d tool_market <<'SQL'
ALTER ROLE tool_market_owner NOLOGIN;
CREATE SCHEMA tool_market AUTHORIZATION tool_market_owner;
SET ROLE tool_market_owner;
\i /etc/tool-market-schema.sql
RESET ROLE;
GRANT USAGE ON SCHEMA tool_market TO tool_market_runtime;
GRANT SELECT,INSERT,UPDATE ON tool_market.activations,tool_market.requests,tool_market.commands TO tool_market_runtime;
GRANT SELECT,INSERT ON tool_market.events,tool_market.attachments TO tool_market_runtime;
SQL

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
jq -n --rawfile password /secrets/store-owner/store-owner-password '{host:"127.0.0.1",port:5433,user:"store_center_owner",password:($password|rtrimstr("\n")),database:"store_center",maxConnections:2,maxIdleConnections:1}' > "$work/store-owner.json"
store-center-schema-init -config "$work/store-owner.json" --operations-cockpit
openssl rand -hex 24 | tr -d '\n' > /qualification-storage-secret/root-password
openssl rand -hex 16 | tr -d '\n' > /runtime/qualification-access-key
openssl rand -hex 24 | tr -d '\n' > /runtime/qualification-secret-key
jq --arg appURL "${account_public_app:-https://localhost:$ACCOUNT_APPLICATION_PORT}/capture/1688" --rawfile nc /state/notification_center-runtime-password --rawfile ac /state/agent_customization-runtime-password --rawfile pc /state/ai_projects-runtime-password --rawfile rc /state/reports-runtime-password --rawfile tc /state/tool_market-runtime-password --rawfile pr /state/product-runtime-password --rawfile token /base/membership-read.pat --rawfile ak /runtime/qualification-access-key --rawfile sk /runtime/qualification-secret-key \
 --rawfile research /state/product_research_runtime-password --rawfile review /state/product_review_runtime-password '
 def db($name;$role;$password): {host:"127.0.0.1",port:5433,user:$role,password:($password|rtrimstr("\n")),database:$name,maxConnections:4};
 .notificationCenterDatabase=db("notification_center";"notification_center_runtime";$nc) |
 .agentCustomizationDatabase=db("agent_customization";"agent_customization_runtime";$ac) |
 .projectCenter={database:db("ai_projects";"ai_projects_runtime";$pc)} |
 .reportCenter={database:db("reports";"report_center_runtime";$rc)} |
 .toolMarket={database:db("tool_market";"tool_market_runtime";$tc),captureAppURL:$appURL,packageDirectory:"/private/tool-release"} |
 .productAgent={enabled:false,database:db("product_agent";"product_agent_runtime";$pr),reviewDatabase:db("product_acquisition";"product_review_runtime";$review)} |
 .marketResearch={database:db("product_acquisition";"product_research_runtime";$research)} |
 .nativeModelOwnerCredentials=true |
 .modelRoutePricing={writer:(db("product_agent";"model_route_config_writer";"")|del(.password)|.maxConnections=2),platformMaintainerOrganization:.referrals.signupOrganizationID,ownedCommerceActionTests:true,platformTextSetupTemplates:["platform-bailian-text-setup-v1","platform-grsai-text-setup-v1"]} |
 .channelCredentials={reader:(db("product_agent";"ai_channel_secret_reader";"")|del(.password)|.maxConnections=2),managementWriter:(db("product_agent";"title_credential_writer";"")|del(.password)|.maxConnections=2),protectionKeyId:"local-channel-v1"} |
 .storeCenter.operationsCockpit=true |
 .identity.tenantDirectoryToken=($token|rtrimstr("\n")) |
 .supplyMarket={storage:{region:"us-east-1",bucket:"qualifications",accessKeyId:($ak|rtrimstr("\n")),secretAccessKey:($sk|rtrimstr("\n")),mode:"aws",endpoint:"http://127.0.0.1:9000"}}
 ' /base/current-application.json > /runtime/current-application.json.tmp
chmod 600 /runtime/*
mv /runtime/current-application.json.tmp /runtime/current-application.json
printf '%s\n' native-modules-v3 > /state/.complete
echo 'Research, model configuration and bounded enterprise model test owners prepared; business execution and Shopify remain unconfigured; no provider calls or business data'
