import path from "node:path";
import { defineConfig } from "@playwright/test";

const root=path.resolve(__dirname,".."), baseURL="http://127.0.0.1:43857";
const env={
  SINGLE_IMAGE_ANALYSIS_FIXTURE:"1",AUTH_URL:baseURL,AUTH_SECRET:"synthetic-image-analysis-test-only",
  ZITADEL_ISSUER_URL:"https://image-analysis.invalid",ZITADEL_CLIENT_ID:"image-analysis-fixture",
  LISTINGKIT_SERVICE_API_BASE:"http://127.0.0.1:9/api/v1",LISTINGKIT_PUBLIC_BASE_URL:baseURL,
  LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED:"true",LISTINGKIT_AGENT_CONFIGURATION_ENABLED:"true",NEXT_TELEMETRY_DISABLED:"1",
};
Object.assign(process.env,env);
export default defineConfig({
  testDir:".",testMatch:"single-image-analysis-isolated.spec.ts",workers:1,expect:{timeout:12000},
  outputDir:path.resolve(root,"../../.local/playwright/single-image-analysis"),reporter:"line",
  use:{baseURL,actionTimeout:15000,screenshot:"only-on-failure",channel:process.env.TEST_CHROME==="1"?"chrome":undefined},
  webServer:{command:"node node_modules/next/dist/bin/next dev --webpack --hostname 127.0.0.1 --port 43857",cwd:root,env,
    reuseExistingServer:false,timeout:120000,url:baseURL},
});
