import { spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

// Dedicated launchers own real BFF/Go and service-fixture lifecycles. Only
// named cases are deferred, never a new test in the same source file.
const dedicated = JSON.parse(readFileSync("scripts/ci-browser-dedicated.json", "utf8"));
export const diagnosticFiles = Object.keys(dedicated).filter(file =>
  dedicated[file].launcher.startsWith("scripts/shein-diagnostic-fixture.mjs"));
const gallery = "e2e/chat-gallery-delivery-isolated.spec.ts";
const isVitest = file => file.startsWith("e2e/issue") && file.endsWith(".integration.ts");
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
  if (file !== gallery && Object.hasOwn(dedicated,file)) return "dedicated";
  for (const [profile, files] of Object.entries(profiles)) {
    if (files.includes(file)) return profile;
  }
  return "workbench";
}

function* cases(suite) {
  yield* suite.specs ?? [];
  for (const child of suite.suites ?? []) yield* cases(child);
}

export function checkReport(files,report) {
  const pending = new Set(files);
  let passed = 0;
  if (report.errors.length) throw Error("Playwright reported a suite error");
  for (const spec of cases(report)) {
    const file = spec.file.replaceAll("\\","/");
    if (!files.includes(file) || !spec.tests.length) throw Error("Invalid suite "+file);
    for (const test of spec.tests) {
      if (test.expectedStatus !== "passed" || test.status !== "expected" ||
          test.results.length !== 1 || test.results[0].status !== "passed") {
        throw Error("Browser check not executed successfully: "+file+" "+spec.title);
      }
      pending.delete(file);
      passed++;
    }
  }
  if (!passed || pending.size) throw Error("Missing browser checks: "+[...pending].join(", "));
  return passed;
}

export function checkDedicated(actual, expected = dedicated) {
  const normalize = list => list.map(title=>title.trim().replace(/\s+/g," ")).sort();
  for (const file of new Set([...Object.keys(expected), ...Object.keys(actual)])) {
    if (diagnosticFiles.includes(file) && actual[file]?.length && expected[file]?.launcher) continue;
    if (!expected[file]?.launcher || !actual[file]?.length ||
        JSON.stringify(normalize(actual[file])) !== JSON.stringify(normalize(expected[file].tests))) {
      throw Error("Dedicated checks changed in "+file+". Run new tests in an isolated profile.");
    }
    console.log("Separate launcher:", file, "→", expected[file].launcher, "("+actual[file].length+")");
  }
}

function run(args, env, resultPath) {
  const proc=spawnSync(process.execPath,args,{stdio:"inherit",env});
  if (proc.error || proc.status!==0) throw proc.error ?? Error("Check failed: "+args.join(" "));
  return JSON.parse(readFileSync(resultPath,"utf8"));
}

function inventory(files, env, runtime, command) {
  const manifest=path.join(runtime,"list-only.json");
  writeFileSync(manifest,JSON.stringify({origin:"http://127.0.0.1:9"}));
  const out=path.join(runtime,"catalog.json");
  const report=run([...command,"--list","--reporter=json"],{
    ...env, BROWSER_PROFILE:"catalog", PLAYWRIGHT_JSON_OUTPUT_FILE:out,
    BROWSER_FILES:JSON.stringify([...files.filter(file=>!isVitest(file)),gallery]),
    ISSUE324_FIXTURE_MANIFEST:manifest, ISSUE328_FIXTURE_MANIFEST:manifest, ISSUE331_FIXTURE_MANIFEST:manifest,
  },out);
  if (report.errors.length) throw Error("Cannot list dedicated browser checks");
  const found={};
  for (const spec of cases(report)) {
    const file=spec.file.replaceAll("\\","/");
    if (file!==gallery || spec.tags.includes("go-gallery")) (found[file]??=[]).push(spec.title);
  }
  const vitestOut=path.join(runtime,"vitest.json");
  const list=run(["node_modules/vitest/vitest.mjs","list","--staticParse",
    "--config","scripts/ci-browser-vitest.config.ts","--json="+vitestOut],env,vitestOut);
  for (const item of list) {
    const file=path.relative(process.cwd(),item.file).replaceAll("\\","/");
    (found[file]??=[]).push(item.name);
  }
  checkDedicated(found);
}

function main() {
  if (!existsSync(".next/BUILD_ID") || readdirSync(".").some(f=>/^\.env(?:\.(?:local|test|production|development)(?:\.local)?)?$/.test(f))) {
    throw Error("Build a clean checkout without local environment files before running browser checks.");
  }
  const suites = ["e2e","integration"].flatMap(dir=>readdirSync(dir,{recursive:true})
    .filter(f=>/\.(spec|test|browser|integration)\.[cm]?[jt]sx?$/.test(f))
    .map(f=>dir+"/"+f.replaceAll("\\","/")));
  const groups = Object.groupBy(suites,classify);
  const env = Object.fromEntries(Object.entries(process.env).filter(([name])=>
    /^(PATH|TEMP|TMP|TMPDIR|HOME|USERPROFILE|SYSTEMROOT|WINDIR|LOCALAPPDATA|APPDATA|COMSPEC|PATHEXT|PLAYWRIGHT_BROWSERS_PATH)$/i.test(name)));
  Object.assign(env,{CI:"1",NEXT_TELEMETRY_DISABLED:"1"});
  const command=[fileURLToPath(import.meta.resolve("@playwright/test/cli")),"test","--config","playwright.ci.config.ts"];
  // Match the application image: standalone does not copy static files.
  for (const dir of ["public",".next/static"]) cpSync(dir,path.join(".next/standalone",dir),{recursive:true});
  const runtime = mkdtempSync(path.join(tmpdir(),"shuomi-browser-"));
  const failed=[];
  try {
    for (const profile of ["dedicated", ...Object.keys(profiles), "workbench"]) {
      try {
        const files=groups[profile];
        if (!files?.length) throw Error("Missing browser profile "+profile);
        if (profile==="dedicated") {
          inventory(files,env,runtime,command);
          continue;
        }
        const output=path.join(runtime,profile+".json");
        const report=run(command,{...env,BROWSER_PROFILE:profile,BROWSER_FILES:JSON.stringify(files),
          PLAYWRIGHT_JSON_OUTPUT_FILE:output},output);
        console.log(profile, checkReport(files,report), "browser checks passed");
      } catch (error) {
        failed.push(profile);
        console.error(profile,error);
      }
    }
  } finally {
    rmSync(runtime,{recursive:true,force:true});
  }
  if (failed.length) throw Error("Failed browser profiles: "+failed.join(", "));
}

if (process.argv[1] && import.meta.url===pathToFileURL(process.argv[1]).href) main();
