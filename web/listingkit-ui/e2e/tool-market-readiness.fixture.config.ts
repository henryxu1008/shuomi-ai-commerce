import {existsSync} from "node:fs";
import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

const port=process.env.TOOL_MARKET_UI_FIXTURE_PORT;
if(process.env.TOOL_MARKET_UI_FIXTURE!=="1"||!port||!/^[1-9]\d{3,4}$/.test(port))throw Error("isolated tool-market UI fixture required");
const here=path.resolve(__dirname,".."),origin="http://127.0.0.1:"+port;
if([".env",".env.local",".env.development",".env.development.local"].some(p=>existsSync(path.join(here,p))))throw Error("developer credentials excluded");
const env={
 AUTH_URL:origin,AUTH_SECRET:"tool-market-ui-synthetic-fixture-only",ZITADEL_ISSUER_URL:"https://tool-market-ui.invalid",
 ZITADEL_CLIENT_ID:"tool-market-ui-fixture",LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:1/api/v1",
 LISTINGKIT_PUBLIC_BASE_URL:origin,LISTINGKIT_TOOL_MARKET_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
 testDir:".",testMatch:"tool-market-readiness-isolated.spec.ts",workers:1,retries:0,timeout:125000,reporter:"line",
 outputDir:path.resolve(here,"../../.local/tool-market-readiness-edge"),
 use:{baseURL:origin,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{url:origin,command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port "+port,
  cwd:here,env,timeout:100000,reuseExistingServer:false},
 projects:[{name:"edge",use:{...devices["Desktop Edge"],channel:"msedge"}}],
});
