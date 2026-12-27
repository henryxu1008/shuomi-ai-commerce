import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const root=path.resolve(__dirname,".."),baseURL="http://127.0.0.1:43972";
const env={CHAT_COMPOSE_UI_FIXTURE:"1",AUTH_URL:baseURL,AUTH_SECRET:"codex-chat-compose-synthetic-ui-only",
  ZITADEL_ISSUER_URL:"https://chat-compose.invalid",ZITADEL_CLIENT_ID:"chat-compose-fixture",LISTINGKIT_PUBLIC_BASE_URL:baseURL,
  LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:9/api/v1",LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1"};
Object.assign(process.env,env);
export default defineConfig({testDir:".",testMatch:["chat-listing-advice.fixture.spec.ts","chat-listing-goal.fixture.spec.ts","chat-mixed-carousel.fixture.spec.ts","chat-review-isolated.spec.ts"],
  grep:/original Shopify goal|checks missing content and selects an exact|reopens a published listing/,workers:1,timeout:180000,expect:{timeout:25000},
  reporter:[["line"]],outputDir:path.resolve(root,"../../.local/playwright/natural-listing-goal"),use:{baseURL,actionTimeout:15000,trace:"retain-on-failure"},
  webServer:{command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port 43972",cwd:root,env,reuseExistingServer:false,timeout:120000,url:baseURL},
  projects:[{name:"browser",use:{...devices["Desktop Chrome"],...(process.env.TEST_EDGE==="1"?{channel:"msedge"}:{})}}]});
