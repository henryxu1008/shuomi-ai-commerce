import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const root=path.resolve(__dirname,"..");
const baseURL="http://127.0.0.1:3247";
const env={
 CHAT_COMPOSE_UI_FIXTURE:"1", AUTH_URL:baseURL, AUTH_SECRET:"codex-chat-compose-synthetic-ui-only",
 ZITADEL_ISSUER_URL:"https://chat-compose.invalid", ZITADEL_CLIENT_ID:"chat-compose-fixture",
 LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:9/api/v1", LISTINGKIT_PUBLIC_BASE_URL:baseURL,
 LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true", NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:["chat-first-send-isolated.spec.ts","chat-compose-isolated.spec.ts","chat-reply-isolated.spec.ts"],
 outputDir:path.resolve(root,"../../.local/playwright/chat-first-send"), reporter:[["line"]],
 use:{baseURL,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev "+(process.env.TEST_EDGE==="1"?"--webpack ":"")+"--hostname 127.0.0.1 --port 3247",cwd:root,env,reuseExistingServer:false,timeout:100000,url:baseURL},
 projects:[{name:"chromium",use:{...devices["Desktop Chrome"],...(process.env.TEST_EDGE==="1"?{channel:"msedge"}:{})}}],
});
