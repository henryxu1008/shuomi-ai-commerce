import path from "node:path";
import {defineConfig,devices} from "@playwright/test";

// Used only by the task-owned Go HTTP/PostgreSQL fixture. Never reuse a running
// server or authenticated workbench instance for these write tests.
const root=path.resolve(__dirname,"..");
const baseURL="http://127.0.0.1:3237";
export default defineConfig({
 testDir:".",testMatch:"provider-preset-save-isolated.spec.ts",
 outputDir:path.resolve(root,"../../.local/playwright/provider-presets"),
 reporter:[["line"]],
 use:{baseURL,screenshot:"only-on-failure",trace:"retain-on-failure"},
 webServer:{command:"node node_modules/next/dist/bin/next dev --hostname 127.0.0.1 --port 3237",cwd:root,reuseExistingServer:false,timeout:90000,url:baseURL},
 projects:[{name:"chromium",use:{...devices["Desktop Chrome"]}}],
});
