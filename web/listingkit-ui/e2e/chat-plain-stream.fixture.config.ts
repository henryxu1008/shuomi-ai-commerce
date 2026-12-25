import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const root=path.resolve(__dirname,"..");
const baseURL="http://127.0.0.1:43771";
const env={
 CHAT_PLAIN_STREAM_FIXTURE:"1", AUTH_URL:baseURL, AUTH_SECRET:"codex-chat-compose-synthetic-ui-only",
 ZITADEL_ISSUER_URL:"https://chat-compose.invalid", ZITADEL_CLIENT_ID:"chat-compose-fixture",
 LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:43772/api/v1", LISTINGKIT_PUBLIC_BASE_URL:baseURL,
 LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true", NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:["chat-plain-stream-isolated.spec.ts","chat-goal-evidence.fixture.spec.ts","chat-goal-budget.fixture.spec.ts","chat-own-preparation.fixture.spec.ts"],workers:1,
 outputDir:path.resolve(root,"../../.local/playwright/chat-plain-stream"), reporter:[["line"]],
 use:{baseURL,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev "+(process.env.TEST_EDGE==="1"?"--webpack ":"")+"--hostname 127.0.0.1 --port 43771",cwd:root,env,reuseExistingServer:false,timeout:100000,url:"http://127.0.0.1:43771"},
 projects:[{name:"chromium",use:{...devices["Desktop Chrome"],...(process.env.TEST_EDGE==="1"?{channel:"msedge"}:{})}}],
});
