import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const root=path.resolve(__dirname,".."),port=process.env.ENTERPRISE_BUSINESS_MODELS_WEB_PORT;
if(!port||!/^\d{4,5}$/.test(port)||[".env",".env.local",".env.development",".env.development.local"].some(file=>existsSync(path.join(root,file))))
 throw new Error("Requires a clean checkout and a separate loopback port.");
const baseURL="http://127.0.0.1:"+port;
const env={
 ENTERPRISE_BUSINESS_MODELS_FIXTURE:"1",MODEL_SETTINGS_UI_FIXTURE:"1",AUTH_URL:baseURL,AUTH_SECRET:"codex-chat-compose-synthetic-ui-only",
 ZITADEL_ISSUER_URL:"https://chat-compose.invalid",ZITADEL_CLIENT_ID:"chat-compose-fixture",
 LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:9/api/v1",LISTINGKIT_PUBLIC_BASE_URL:baseURL,
 LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:["enterprise-business-models-isolated.spec.ts","model-settings-workspace-isolated.spec.ts","enterprise-text-provider-isolated.spec.ts","platform-provider-inline-isolated.spec.ts"],workers:1,reporter:[["line"]],
 outputDir:path.resolve(root,"../../.local/enterprise-business-models-proof/browser"),timeout:160000,
 use:{baseURL,actionTimeout:12000,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port "+port,
 cwd:root,env,reuseExistingServer:false,timeout:120000,url:baseURL},
 projects:[{name:"chromium",use:{...devices["Desktop Chrome"]}}],
});
