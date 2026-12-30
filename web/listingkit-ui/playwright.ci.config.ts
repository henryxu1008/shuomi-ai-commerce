import path from "node:path";
import { defineConfig, devices } from "@playwright/test";

function session(issuer: string, secret: string, flags: Record<string,string>, client = issuer + "-fixture") {
  return { AUTH_SECRET: secret, ZITADEL_CLIENT_ID:client, ZITADEL_ISSUER_URL:"https://"+issuer+".invalid", ...flags };
}

// Each group has one loopback Next process, its own synthetic issuer and no
// application backend. Page routes supply the business API responses.
const profiles: Record<string,Record<string,string>> = {
  workbench: session("chat-compose","codex-chat-compose-synthetic-ui-only",{
    CHAT_COMPOSE_UI_FIXTURE:"1", CHAT_MESSAGE_ACTIONS_FIXTURE:"1",
    ENTERPRISE_BUSINESS_MODELS_FIXTURE:"1", MODEL_SETTINGS_UI_FIXTURE:"1", LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",
  }),
  stream: session("chat-compose","codex-chat-compose-synthetic-ui-only",{
    CHAT_PLAIN_STREAM_FIXTURE:"1", LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",
  }),
  platform: session("registered-platform-models","registered-platform-models-synthetic-fixture",{
    PLATFORM_MODELS_BROWSER_FIXTURE:"1", LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",
  }),
  image: session("image-analysis","synthetic-image-analysis-test-only",{
    SINGLE_IMAGE_ANALYSIS_FIXTURE:"1",LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",
  }),
  fx: session("fx-browser","synthetic-fx-browser-only",{FX_BROWSER_ISOLATED:"1",LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true"}),
  account: session("account-popover-ui","shuomi-account-popover-synthetic-ui-only",{
    LISTINGKIT_NOTIFICATION_CENTER_ENABLED:"true",CHATWOOT_API_TOKEN:"overlay-synthetic-only",
    CHATWOOT_ORIGIN:"http://127.0.0.1:9",CHATWOOT_ACCOUNT_ID:"1",CHATWOOT_INBOX_ID:"1",
    LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",LISTINGKIT_PRODUCT_AGENT_ENABLED:"true",
    LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED:"true",LISTINGKIT_REPORT_CENTER_ENABLED:"true",
    LISTINGKIT_KNOWLEDGE_ENABLED:"true",LISTINGKIT_DATA_SERVICES_ENABLED:"true",
    LISTINGKIT_ECOSERVICES_ENABLED:"true",LISTINGKIT_TOOL_MARKET_ENABLED:"true",LISTINGKIT_SUPPLY_MARKET_ENABLED:"true",
  },"account-popover-fixture"),
  schedules: session("scheduled-ui","codex-scheduled-content-synthetic-ui-only",{
    SCHEDULES_UI_FIXTURE:"1",LISTINGKIT_REPORT_CENTER_ENABLED:"true",
  }),
  cockpit: session("cockpit-history","codex-cockpit-history-synthetic-ui-only",{}),
  research: session("research-ui","codex-research-centers-synthetic-ui-secret-only",{
    RESEARCH_CENTERS_UI_FIXTURE:"1", LISTINGKIT_DATA_SERVICES_ENABLED:"true",LISTINGKIT_SUPPLY_MARKET_ENABLED:"true",
  }),
  pod: session("pod-fulfillment-readiness","pod-fulfillment-readiness-synthetic-ui-only",{
    POD_FULFILLMENT_READINESS_FIXTURE:"1", LISTINGKIT_SUPPLY_MARKET_ENABLED:"true",
    LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED:"true",LISTINGKIT_SDS_POD_ENABLED:"false",
  }),
  retained: session("retained-readonly","retained-readonly-synthetic-ui-only",{
    RETAINED_READONLY_FIXTURE:"1",LISTINGKIT_SUPPLY_CHAIN_ENABLED:"true",LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",
  }),
  catalog:{},
  diagnostic:{},
  tools: session("tool-market-ui","tool-market-ui-synthetic-fixture-only",{
    TOOL_MARKET_UI_FIXTURE:"1",LISTINGKIT_TOOL_MARKET_ENABLED:"true",
  }),
};

const group = process.env.BROWSER_PROFILE ?? "";
const files = JSON.parse(process.env.BROWSER_FILES ?? "[]") as string[];
if(!Object.hasOwn(profiles,group) || !files.length) throw Error("Run pnpm test:ci:browser in a clean checkout");
const port = group==="account" ? 3210 : 39211 + Object.keys(profiles).indexOf(group);
const baseURL = "http://127.0.0.1:"+port;
const env = {
  ...profiles[group], AUTH_URL:baseURL, LISTINGKIT_PUBLIC_BASE_URL:baseURL,
  LISTINGKIT_SERVICE_API_BASE:group==="stream"?"http://127.0.0.1:43772/api/v1":"http://127.0.0.1:9/api/v1", PRODUCT_REVIEW_API_ORIGIN:"http://127.0.0.1:9",
};
Object.assign(process.env,env);
export default defineConfig({
  testDir:".", testMatch:files, forbidOnly:true, retries:0, workers:["stream","diagnostic"].includes(group)?1:2, fullyParallel:!["stream","diagnostic"].includes(group),
  // These four cases use the Go/PG gallery bridge and its signed archive.
  grepInvert:group==="workbench"?/chat-gallery-delivery-isolated\.spec\.ts.*@go-gallery/:undefined,
  timeout:120_000, expect:{timeout:10_000},
  outputDir:path.resolve(__dirname,"../../.local/playwright/ci",group),
  reporter:[["list"],["json"]],
  use:{...devices["Desktop Chrome"],baseURL,actionTimeout:group==="diagnostic"?60_000:12_000,serviceWorkers:"block",
    launchOptions:{args:["--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"]}},
  webServer:group==="diagnostic"?undefined:{command:"node .next/standalone/server.js",
    url:baseURL,env:{...env,HOSTNAME:"127.0.0.1",PORT:String(port)},reuseExistingServer:false,timeout:60_000},
});
