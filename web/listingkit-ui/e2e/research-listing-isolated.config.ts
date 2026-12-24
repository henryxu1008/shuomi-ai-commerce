import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";
const port=process.env.RESEARCH_LISTING_WEB_PORT;
const backend=new URL(process.env.RESEARCH_LISTING_BACKEND??"http://127.0.0.1:9");
if(process.env.RESEARCH_LISTING_EDGE!=="1"||!port||!/^\d{4,5}$/.test(port)||
 backend.protocol!=="http:"||backend.hostname!=="127.0.0.1"||backend.pathname!=="/"||backend.search||backend.username||backend.password) throw new Error("Requires task-owned loopback Gin/PostgreSQL fixture");
const root=path.resolve(__dirname,"..");
if([".env",".env.local",".env.development",".env.development.local"].some(file=>existsSync(path.join(root,file))))throw new Error("Use clean test checkout without developer credentials");
const origin="http://127.0.0.1:"+port;
const env={AUTH_URL:origin,AUTH_SECRET:"codex-own-intake-isolated-browser-only",ZITADEL_ISSUER_URL:"https://own-intake-ui.invalid",ZITADEL_CLIENT_ID:"own-intake-fixture",
 LISTINGKIT_SERVICE_API_BASE:backend.origin+"/api/v1",LISTINGKIT_PUBLIC_BASE_URL:origin,LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1"};
Object.assign(process.env,env);
export default defineConfig({testDir:".",testMatch:"research-listing-isolated.spec.ts",workers:1,reporter:"line",timeout:180000,expect:{timeout:25000},
 outputDir:path.resolve(root,process.env.RESEARCH_LISTING_RECEIPT_PRODUCT?"../../.local/playwright/research-listing-receipt":"../../.local/playwright/research-listing"),use:{baseURL:origin,trace:"retain-on-failure",screenshot:"only-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port "+port,cwd:root,env,reuseExistingServer:false,timeout:120000,url:origin},
 projects:[{name:"msedge",use:{...devices["Desktop Edge"],channel:"msedge"}}]});
