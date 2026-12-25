import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const root=path.resolve(__dirname,".."),origin="http://127.0.0.1:43884";
if([".env",".env.local",".env.development",".env.development.local"].some(p=>existsSync(path.join(root,p))))throw Error("developer credentials excluded");
const env={
 POD_FULFILLMENT_READINESS_FIXTURE:"1",AUTH_URL:origin,AUTH_SECRET:"pod-fulfillment-readiness-synthetic-ui-only",
 ZITADEL_ISSUER_URL:"https://pod-fulfillment-readiness.invalid",ZITADEL_CLIENT_ID:"pod-fulfillment-readiness-fixture",
 LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:43885/api/v1",LISTINGKIT_PUBLIC_BASE_URL:origin,
 LISTINGKIT_SUPPLY_MARKET_ENABLED:"true",LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED:"true",LISTINGKIT_SDS_POD_ENABLED:"false",NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:"pod-fulfillment-readiness-isolated.spec.ts",workers:1,retries:0,timeout:120000,
 outputDir:path.resolve(root,"../../.local/playwright/pod-fulfillment-readiness"),reporter:"line",
 use:{baseURL:origin,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{url:origin,command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port 43884",cwd:root,env,timeout:120000,reuseExistingServer:false},
 projects:[{name:"edge",use:{...devices["Desktop Edge"],channel:"msedge"}}],
});
