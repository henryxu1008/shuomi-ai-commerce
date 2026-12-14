import {defineConfig, devices} from "@playwright/test";

const origin = "http://127.0.0.1:3239";

export default defineConfig({
  testDir: "./integration/research",
  testMatch: "five-sample-handoff.browser.ts",
  outputDir: "../../.local/playwright/research-handoff",
  reporter: "line",
  use: {baseURL: origin, trace: "retain-on-failure"},
  projects: [{name: "chromium", use: {...devices["Desktop Chrome"]}}],
  webServer: {
    command: "pnpm dev --webpack --hostname 127.0.0.1 --port 3239",
    url: origin,
    reuseExistingServer: false,
    timeout: 120_000,
    env: {
      AUTH_SECRET: "codex-research-centers-synthetic-ui-secret-only",
      AUTH_TRUST_HOST: "true",
      AUTH_URL: origin,
      LISTINGKIT_PUBLIC_BASE_URL: origin,
      LISTINGKIT_SERVICE_API_BASE: "http://127.0.0.1:1/api/v1",
      ZITADEL_ISSUER_URL: "https://research-ui.invalid",
      ZITADEL_CLIENT_ID: "research-ui-fixture",
      NEXT_TELEMETRY_DISABLED: "1",
      NODE_OPTIONS: "--max-http-header-size=16384",
    },
  },
});
