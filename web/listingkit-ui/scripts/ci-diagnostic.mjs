
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { checkReport, diagnosticFiles } from "./ci-browser.mjs";

// Only the parent creates the synthetic identities and the disposable database.
const manifest = resolve(process.argv[2]);
const { origin, controlDirectory } = JSON.parse(readFileSync(manifest, "utf8"));
if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(origin) || dirname(manifest) !== resolve(controlDirectory)) {
  throw Error("Expected a fresh loopback fixture manifest");
}
const output = join(controlDirectory, "diagnostic-tests.json");
const command = [fileURLToPath(import.meta.resolve("@playwright/test/cli")), "test", "--config", "playwright.ci.config.ts"];
const env = Object.fromEntries(Object.entries(process.env).filter(([key]) =>
  /^(PATH|TEMP|TMP|TMPDIR|HOME|USERPROFILE|SYSTEMROOT|WINDIR|LOCALAPPDATA|APPDATA|COMSPEC|PATHEXT|PLAYWRIGHT_BROWSERS_PATH)$/i.test(key)));
Object.assign(env, {
  CI: "1", NEXT_TELEMETRY_DISABLED: "1", PLAYWRIGHT_JSON_OUTPUT_FILE: output,
  BROWSER_PROFILE: "diagnostic", BROWSER_FILES: JSON.stringify(diagnosticFiles),
  ISSUE324_FIXTURE_MANIFEST: manifest, ISSUE328_FIXTURE_MANIFEST: manifest, ISSUE331_FIXTURE_MANIFEST: manifest,
});
const result = spawnSync(process.execPath, command, { env, stdio: "inherit" });
if (result.error || result.status !== 0) throw result.error ?? Error("Diagnostic checks failed");
const passed = checkReport(diagnosticFiles, JSON.parse(readFileSync(output, "utf8")));
console.log("Verified", passed, "isolated diagnostic and task-center browser tests");
