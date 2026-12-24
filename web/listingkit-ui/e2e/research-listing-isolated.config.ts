import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";
// This integration file is not discovered by the default Playwright *.spec/test
// matcher. The Go PG owner starts it explicitly, twice, with actual fixture IDs.
// Validate before starting a browser/server; an incomplete opt-in is a failure.
const port=process.env.RESEARCH_LISTING_WEB_PORT;
const backendURL=process.env.RESEARCH_LISTING_BACKEND;
if(process.env.RESEARCH_LISTING_EDGE!=="1"||!port||!/^\d{4,5}$/.test(port)||Number(port)>65535||!backendURL)
 throw new Error("Requires task-owned loopback Gin/PostgreSQL fixture (EDGE, WEB_PORT, BACKEND)");
const backend=new URL(backendURL);
if(backend.protocol!=="http:"||backend.hostname!=="127.0.0.1"||!backend.port||backend.port===port||backend.pathname!=="/"||backend.search||backend.hash||backend.username||backend.password)
 throw new Error("Requires task-owned loopback Gin/PostgreSQL fixture backend");
for(const key of ["CHAT","USER","ASSISTANT","ITEM","BATCH","SHOP"]){
 if(!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(process.env[`RESEARCH_LISTING_${key}`]??""))
  throw new Error(`Requires task-owned fixture identity RESEARCH_LISTING_${key}`);
}
const receiptProduct=process.env.RESEARCH_LISTING_RECEIPT_PRODUCT;
if(receiptProduct!==undefined&&!/^gid:\/\/shopify\/Product\/[1-9]\d*$/.test(receiptProduct))
 throw new Error("Invalid RESEARCH_LISTING_RECEIPT_PRODUCT fixture identity");
const root=path.resolve(__dirname,"..");
if([".env",".env.local",".env.development",".env.development.local"].some(file=>existsSync(path.join(root,file))))throw new Error("Use clean test checkout without developer credentials");
const origin="http://127.0.0.1:"+port;
const env={AUTH_URL:origin,AUTH_SECRET:"codex-own-intake-isolated-browser-only",ZITADEL_ISSUER_URL:"https://own-intake-ui.invalid",ZITADEL_CLIENT_ID:"own-intake-fixture",
 LISTINGKIT_SERVICE_API_BASE:backend.origin+"/api/v1",LISTINGKIT_PUBLIC_BASE_URL:origin,LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1"};
Object.assign(process.env,env);
export default defineConfig({testDir:".",testMatch:"research-listing-isolated.integration.ts",workers:1,reporter:"line",timeout:180000,expect:{timeout:25000},
 outputDir:path.resolve(root,receiptProduct?"../../.local/playwright/research-listing-receipt":"../../.local/playwright/research-listing"),use:{baseURL:origin,trace:"retain-on-failure",screenshot:"only-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port "+port,cwd:root,env,reuseExistingServer:false,timeout:120000,url:origin},
 projects:[{name:"msedge",use:{...devices["Desktop Edge"],channel:"msedge"}}]});
