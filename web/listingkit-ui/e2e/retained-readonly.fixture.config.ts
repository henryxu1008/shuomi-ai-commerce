import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const root=path.resolve(__dirname,".."), origin="http://127.0.0.1:43882";
if([".env",".env.local",".env.development",".env.development.local"].some(p=>existsSync(path.join(root,p)))) throw Error("developer credentials excluded");
const env={
 RETAINED_READONLY_FIXTURE:"1",AUTH_URL:origin,AUTH_SECRET:"retained-readonly-synthetic-ui-only",
 ZITADEL_ISSUER_URL:"https://retained-readonly.invalid",ZITADEL_CLIENT_ID:"retained-readonly-fixture",
 LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:43883/api/v1",LISTINGKIT_PUBLIC_BASE_URL:origin,
 LISTINGKIT_SUPPLY_CHAIN_ENABLED:"true",LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",
 NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:"retained-readonly-isolated.spec.ts",workers:1,retries:0,timeout:120000,
 outputDir:path.resolve(root,"../../.local/playwright/retained-readonly"),reporter:"line",
 use:{baseURL:origin,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{url:origin,command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port 43882",cwd:root,env,timeout:120000,reuseExistingServer:false},
 projects:[{name:"edge",use:{...devices["Desktop Edge"],channel:"msedge"}}],
});
