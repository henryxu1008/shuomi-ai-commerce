import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const root=path.resolve(__dirname,".."),port=process.env.ENTERPRISE_BAILIAN_FIXTURE_WEB_PORT,backend=process.env.ENTERPRISE_BAILIAN_FIXTURE_BACKEND;
if(!port||!/^\d{4,5}$/.test(port)||!backend||!/^http:\/\/127\.0\.0\.1:\d{4,5}$/.test(backend)||
 [".env",".env.local",".env.development",".env.development.local"].some(file=>existsSync(path.join(root,file))))
 throw new Error("Requires a clean checkout and an isolated loopback backend.");
const baseURL="http://127.0.0.1:"+port;
const env={
 ENTERPRISE_BAILIAN_BROWSER_FIXTURE:"1",AUTH_URL:baseURL,AUTH_SECRET:"bailian-enterprise-provider-fixture",
 ZITADEL_ISSUER_URL:"https://enterprise-bailian.invalid",ZITADEL_CLIENT_ID:"enterprise-bailian-fixture",
 LISTINGKIT_SERVICE_API_BASE:backend+"/api/v1",LISTINGKIT_PUBLIC_BASE_URL:baseURL,
 LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:"enterprise-bailian-catalog-isolated.spec.ts",workers:1,reporter:[["line"]],
 outputDir:path.resolve(root,"../../.local/enterprise-bailian-proof/browser"),timeout:105000,
 use:{baseURL,actionTimeout:14000,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port "+port,
  cwd:root,env,reuseExistingServer:false,timeout:120000,url:baseURL},
 projects:[{name:"chromium",use:{...devices["Desktop Chrome"]}}],
});
