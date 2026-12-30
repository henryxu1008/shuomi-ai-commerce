// Only used with vitest list --staticParse. The server-backed integration
// suites have separate launchers and must not initialize during discovery.
import { defineConfig } from "vitest/config";
export default defineConfig({
  test:{include:["e2e/issue*.integration.ts"],environment:"node"},
});
