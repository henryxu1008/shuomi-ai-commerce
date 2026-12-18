import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const port=process.env.REGISTERED_CHAT_FIXTURE_WEB_PORT;
const backend=new URL(process.env.REGISTERED_CHAT_FIXTURE_BACKEND??"http://127.0.0.1:9");
if(process.env.REGISTERED_CHAT_BROWSER_FIXTURE!=="1"||!port||!/^\d{4,5}$/.test(port)||
 backend.protocol!=="http:"||backend.hostname!=="127.0.0.1"||backend.pathname!=="/"||backend.search||backend.username||backend.password)
 throw new Error("requires the loopback-only Gin/PostgreSQL fixture");
const here=path.resolve(__dirname,"..");
if([".env",".env.local",".env.development",".env.development.local"].some(file=>existsSync(path.join(here,file))))
 throw new Error("use a clean fixture checkout without developer environment files");
const origin="http://127.0.0.1:"+port;
const officialResponses=process.env.REGISTERED_OFFICIAL_RESPONSES_EDGE==="1";
const env={
 AUTH_URL:origin,AUTH_SECRET:"registered-plain-chat-synthetic-fixture-only",
 ZITADEL_ISSUER_URL:"https://registered-plain-chat.invalid",ZITADEL_CLIENT_ID:"registered-plain-chat-fixture",
 LISTINGKIT_SERVICE_API_BASE:backend.origin+"/api/v1",LISTINGKIT_PUBLIC_BASE_URL:origin,
 LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:officialResponses?"registered-official-responses-isolated.spec.ts":"registered-chat-isolated.spec.ts",workers:1,reporter:[["line"]],
 outputDir:path.resolve(here,"../../.local/registered-plain-chat-proof/browser"),timeout:200000,
 use:{baseURL:origin,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port "+port,
 cwd:here,env,reuseExistingServer:false,timeout:120000,url:origin},
 projects:officialResponses?[{name:"msedge",use:{...devices["Desktop Edge"],channel:"msedge"}}]:[{name:"chromium",use:{...devices["Desktop Chrome"]}}],
});
