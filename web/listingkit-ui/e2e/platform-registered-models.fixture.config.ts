import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const port=process.env.PLATFORM_MODELS_FIXTURE_WEB_PORT;
const backend=new URL(process.env.PLATFORM_MODELS_FIXTURE_BACKEND??"http://127.0.0.1:9");
if(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||!port||!/^\d{4,5}$/.test(port)||
 backend.protocol!=="http:"||backend.hostname!=="127.0.0.1"||backend.pathname!=="/"||backend.search||backend.username||backend.password)
 throw new Error("requires the loopback-only platform-model fixture");
const here=path.resolve(__dirname,"..");
if([".env",".env.local",".env.development",".env.development.local"].some(file=>existsSync(path.join(here,file))))
 throw new Error("use a clean fixture checkout without developer environment files");
const origin="http://127.0.0.1:"+port;
const env={
 AUTH_URL:origin,AUTH_SECRET:"registered-platform-models-synthetic-fixture",
 ZITADEL_ISSUER_URL:"https://registered-platform-models.invalid",ZITADEL_CLIENT_ID:"registered-platform-models-fixture",
 LISTINGKIT_SERVICE_API_BASE:backend.origin+"/api/v1",LISTINGKIT_PUBLIC_BASE_URL:origin,
 LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:process.env.PLATFORM_MODELS_FIXTURE_TEXT_TEST==="1"?"platform-text-test-isolated.spec.ts":
    process.env.PLATFORM_MODELS_FIXTURE_OPENAI_PRECHECK==="1"?"platform-openai-responses-precheck-isolated.spec.ts":process.env.PLATFORM_MODELS_FIXTURE_SOL_PROBE==="1"?"platform-sol-probe-isolated.spec.ts":
    process.env.PLATFORM_MODELS_FIXTURE_PLAIN_CHAT==="1"?"platform-ordinary-chat-verification-isolated.spec.ts":
    process.env.PLATFORM_MODELS_FIXTURE_BAILIAN_SETUP==="1"?"platform-bailian-saved-account-isolated.spec.ts":
    process.env.PLATFORM_MODELS_FIXTURE_BAILIAN_DIRECTORY==="1"?"platform-bailian-directory-isolated.spec.ts":
    process.env.PLATFORM_MODELS_FIXTURE_LIFECYCLE==="1"?"platform-account-lifecycle-isolated.spec.ts":
    process.env.PLATFORM_MODELS_FIXTURE_OPENAI_PROBE==="1"?"platform-openai-probe-isolated.spec.ts":"platform-registered-models-isolated.spec.ts",workers:1,reporter:[["line"]],
 outputDir:path.resolve(here,"../../.local/platform-proof/browser"),timeout:170000,
 use:{baseURL:origin,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port "+port,
 cwd:here,env,reuseExistingServer:false,timeout:120000,url:origin},
 projects:process.env.PLATFORM_MODELS_FIXTURE_OPENAI_PRECHECK==="1"||process.env.PLATFORM_MODELS_FIXTURE_SOL_PROBE==="1"||(process.env.PLATFORM_MODELS_FIXTURE_BAILIAN_DIRECTORY==="1"&&process.env.PLATFORM_MODELS_FIXTURE_ACCOUNT_WIDTH==="390")?[{name:"edge",use:{...devices["Desktop Edge"],channel:"msedge"}}]:[{name:"chromium",use:{...devices["Desktop Chrome"]}}],
});
