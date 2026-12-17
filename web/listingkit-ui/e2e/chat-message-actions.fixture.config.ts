import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const root=path.resolve(__dirname,".."), baseURL="http://127.0.0.1:43791";
const env={
 CHAT_MESSAGE_ACTIONS_FIXTURE:"1",CHAT_COMPOSE_UI_FIXTURE:"1",AUTH_URL:baseURL,
 AUTH_SECRET:"codex-chat-compose-synthetic-ui-only",ZITADEL_ISSUER_URL:"https://chat-compose.invalid",
 ZITADEL_CLIENT_ID:"chat-compose-fixture",LISTINGKIT_PUBLIC_BASE_URL:baseURL,
 LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:9/api/v1",PRODUCT_REVIEW_API_ORIGIN:"http://127.0.0.1:9",
 LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
const output=path.resolve(root,"../../.local/playwright/chat-message-actions-native");
export default defineConfig({
 testDir:".",testMatch:["chat-message-actions.fixture.spec.ts","chat-compose-isolated.spec.ts"],
 grep:/message actions follow exact|hidden actions when task permission|ordinary reply with a temporary store/,workers:1,outputDir:output,
 reporter:[["line"],["json",{outputFile:path.join(output,"run.json")}]],
 use:{baseURL,actionTimeout:12000,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev --hostname 127.0.0.1 --port 43791",cwd:root,env,reuseExistingServer:false,timeout:100000,url:baseURL},
 projects:[{name:"react",use:{...devices["Desktop Chrome"]}}],
});