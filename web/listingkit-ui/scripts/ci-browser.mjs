import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, readdirSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

// These exact suites use separately seeded backends. Never inherit their
// connection details, real provider credentials or browser profiles in CI.
const dedicated = {
  "seeded Gin / PostgreSQL": [
    "ai-workbench-daily-report","enterprise-bailian-catalog-isolated",
    "platform-account-lifecycle-isolated","platform-bailian-directory-isolated",
    "platform-bailian-saved-account-isolated","platform-openai-probe-isolated",
    "platform-openai-responses-precheck-isolated","platform-ordinary-chat-verification-isolated",
    "platform-provider-fidelity-isolated","platform-provider-surfaces-isolated",
    "platform-registered-models-isolated","platform-sol-probe-isolated",
    "provider-preset-save-isolated","registered-chat-isolated","registered-official-responses-isolated",
  ].map(name => "e2e/"+name+".spec.ts"),
  "seeded store / intake": ["chat-shopify-draft","google-merchant-isolated",
    "meta-catalog-isolated","own-product-intake"].map(name => "e2e/"+name+".spec.ts"),
  "provisioned organization manifest": ["console/foundation","console/fv1","shein-diagnostic/diagnostic",
    "shein-records/records","task-center/layout"].map(name => "integration/"+name+".browser.ts"),
};

const profiles = {
  stream: ["e2e/chat-goal-budget.fixture.spec.ts","e2e/chat-goal-evidence.fixture.spec.ts",
    "e2e/chat-plain-stream-isolated.spec.ts","e2e/chat-own-preparation.fixture.spec.ts"],
  platform: ["e2e/platform-text-test-isolated.spec.ts"],
  image: ["e2e/single-image-analysis-isolated.spec.ts"],
  fx: ["integration/console/automatic-fx-isolated.browser.ts"],
  account: ["e2e/account-popover.spec.ts"],
  schedules: ["e2e/ai-workbench-schedules.spec.ts"],
  cockpit: ["e2e/cockpit-browser-history-isolated.spec.ts"],
  research: ["e2e/market-research-centers.spec.ts","integration/research/five-sample-handoff.browser.ts"],
  pod: ["e2e/pod-fulfillment-readiness-isolated.spec.ts"],
  retained: ["e2e/retained-readonly-isolated.spec.ts"],
  tools: ["e2e/tool-market-readiness-isolated.spec.ts"],
};

export function classify(file) {
  for (const [profile, files] of Object.entries({...dedicated,...profiles})) {
    if (files.includes(file)) return profile;
  }
  return "workbench";
}

export function checkReport(files,report) {
  const pending = new Set(files);
  let passed = 0;
  if(report.errors.length) throw Error("Playwright reported a suite error");
  function checkSuite(suite) {
    for (const spec of suite.specs ?? []) {
      const file = spec.file.replaceAll("\\","/");
      if(!files.includes(file) || !spec.tests.length) throw Error("Invalid suite "+file);
      for (const test of spec.tests) {
        if (test.expectedStatus !== "passed" || test.status !== "expected" ||
            test.results.length !== 1 || test.results[0].status !== "passed") {
          throw Error("Browser check not executed successfully: "+file+" "+spec.title);
        }
        pending.delete(file);
        passed++;
      }
    }
    for(const child of suite.suites ?? []) checkSuite(child);
  }
  checkSuite(report);
  if(!passed || pending.size) throw Error("Missing browser checks: "+[...pending].join(", "));
  return passed;
}

function main(){
  if(!existsSync(".next/BUILD_ID") || readdirSync(".").some(f=>/^\.env(?:\.(?:local|test|production|development)(?:\.local)?)?$/.test(f))) {
    throw Error("Build a clean checkout without local environment files before running browser checks.");
  }
  const suites = ["e2e","integration"].flatMap(dir=>readdirSync(dir,{recursive:true})
    .filter(f=>/\.(spec|test|browser)\.[cm]?[jt]sx?$/.test(f))
    .map(f=>dir+"/"+f.replaceAll("\\","/")));
  const groups = Object.groupBy(suites,classify);
  const runtime = mkdtempSync(path.join(tmpdir(),"shuomi-browser-"));
  const env = Object.fromEntries(Object.entries(process.env).filter(([name])=>
    /^(PATH|TEMP|TMP|TMPDIR|HOME|USERPROFILE|SYSTEMROOT|WINDIR|LOCALAPPDATA|APPDATA|COMSPEC|PATHEXT|PLAYWRIGHT_BROWSERS_PATH)$/i.test(name)));
  for(const name of Object.keys(dedicated)) {
    console.log("Requires separate "+name+":",groups[name]?.join(", "));
  }
  const cli = fileURLToPath(import.meta.resolve("@playwright/test/cli"));
  for(const profile of [...Object.keys(profiles),"workbench"]){
    const files=groups[profile];
    if(!files?.length) throw Error("Missing browser profile "+profile);
    const resultPath=path.join(runtime,profile+".json");
    const proc=spawnSync(process.execPath,[cli,"test","--config","playwright.ci.config.ts"],{
      stdio:"inherit",env:{...env,CI:"1",BROWSER_PROFILE:profile,BROWSER_FILES:JSON.stringify(files),
        PLAYWRIGHT_JSON_OUTPUT_FILE:resultPath,NEXT_TELEMETRY_DISABLED:"1"},
    });
    if(proc.error || proc.status!==0) throw proc.error??Error("Browser profile failed: "+profile);
    console.log(profile,checkReport(files,JSON.parse(readFileSync(resultPath,"utf8"))),"browser checks passed");
  }
}

if(process.argv[1] && import.meta.url===pathToFileURL(process.argv[1]).href) main();
