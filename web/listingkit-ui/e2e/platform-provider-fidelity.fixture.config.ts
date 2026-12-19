import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";
const port=process.env.PLATFORM_MODELS_FIXTURE_WEB_PORT,backend=process.env.PLATFORM_MODELS_FIXTURE_BACKEND;
if(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||!port||!/^\d{4,5}$/.test(port)||!backend||!/^http:\/\/127\.0\.0\.1:\d{4,5}$/.test(backend))throw Error("isolated loopback fixture required");
const here=path.resolve(__dirname,".."),origin="http://127.0.0.1:"+port;
if([".env",".env.local",".env.development",".env.development.local"].some(p=>existsSync(path.join(here,p))))throw Error("developer credentials excluded");
const env={PLATFORM_PROVIDER_FIDELITY_EVIDENCE:"1",AUTH_URL:origin,AUTH_SECRET:"registered-platform-models-synthetic-fixture",ZITADEL_ISSUER_URL:"https://registered-platform-models.invalid",ZITADEL_CLIENT_ID:"registered-platform-models-fixture",LISTINGKIT_SERVICE_API_BASE:backend+"/api/v1",LISTINGKIT_PUBLIC_BASE_URL:origin,LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1"};
Object.assign(process.env,env);
export default defineConfig({testDir:".",testMatch:["platform-provider-fidelity-isolated.spec.ts","platform-provider-surfaces-isolated.spec.ts"],workers:1,retries:0,timeout:195000,reporter:"line",outputDir:path.resolve(here,"../../.local/provider-fidelity-edge"),use:{baseURL:origin,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{url:origin,command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port "+port,cwd:here,env,timeout:100000,reuseExistingServer:false},projects:[{name:"edge",use:{...devices["Desktop Edge"],channel:"msedge"}}]});