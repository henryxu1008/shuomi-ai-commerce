const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawnSync } = require("node:child_process");

const root = path.resolve(__dirname, "../..");
const bash = process.platform === "win32" ? "C:/Program Files/Git/bin/bash.exe" : "bash";
const hook = path.join(root, ".githooks", "pre-push");
const shellPath = (value) => process.platform === "win32"
  ? value.replaceAll("\\", "/").replace(/^([A-Za-z]):/, (_, drive) => "/" + drive.toLowerCase())
  : value;

test("pre-push is executable on Unix and its shebang uses LF on every checkout", () => {
  assert.ok(!fs.readFileSync(hook).includes(13), "Git hook must not contain CR bytes");
  if (process.platform !== "win32") assert.ok(fs.statSync(hook).mode & 0o111, "Git ignores non-executable hooks");
});

test("Make and PowerShell fast entry points select the same maintained packages", () => {
  const makefile = fs.readFileSync(path.join(root, "Makefile"), "utf8");
  const powershell = fs.readFileSync(path.join(root, "scripts", "test-fast.ps1"), "utf8");
  const makePackages = (name) => makefile.match(new RegExp("^" + name + " := ([^\\r\\n]+)", "m"))[1].trim().split(/\s+/);
  const psPackages = (name) => [...powershell.match(new RegExp("\\$" + name + " = @\\(([\\s\\S]*?)\\)"))[1].matchAll(/"([^"]+)"/g)].map((match) => match[1]);
  assert.deepEqual(makePackages("FAST_TEST_PACKAGES"), psPackages("fastTestPackages"));
  assert.deepEqual(makePackages("BOUNDARY_TEST_PACKAGES"), psPackages("boundaryTestPackages"));
});

function runHook({ windows = [], native = false, convert = false, missingScript = false, exitCode = 0 } = {}) {
  // Restrict PATH to fixtures: none of these tests invokes a real PowerShell or Go suite.
  const fixture = fs.mkdtempSync(path.join(os.tmpdir(), "fast-hook-"));
  const repo = path.join(fixture, "repo with spaces");
  const bin = path.join(fixture, "bin");
  const scripts = path.join(repo, "scripts");
  fs.mkdirSync(repo);
  fs.mkdirSync(bin);
  fs.mkdirSync(scripts);
  const files = [];
  function write(filename, contents) {
    fs.writeFileSync(filename, contents, { mode: 0o755 });
    files.push(filename);
  }
  const scriptPath = shellPath(path.join(scripts, "test-fast.ps1"));
  const convertedPath = "C:\\repo with spaces\\scripts\\test-fast.ps1";
  try {
    if (!missingScript) write(path.join(scripts, "test-fast.ps1"), "# fixture only\n");
    write(path.join(bin, "git"), '#!/bin/bash\n[[ "$*" == "rev-parse --show-toplevel" ]] || exit 97\nprintf "%s\\n" "$FIXTURE_REPO"\n');
    if (convert) write(path.join(bin, "cygpath"), '#!/bin/bash\n[[ "$#" == 2 && "$1" == "-w" && "$2" == "$FIXTURE_SCRIPT" ]] || exit 98\nprintf "%s\\n" "$FIXTURE_WINDOWS_SCRIPT"\n');
    for (const name of [...windows, ...(native ? ["pwsh"] : [])]) {
      write(path.join(bin, name), '#!/bin/bash\nprintf "selected=%s\\n" "' + name + '"\nprintf "<%s>\\n" "$@"\nexit "$FIXTURE_EXIT"\n');
    }
    // The directly executed hook uses /usr/bin/env bash; provide its interpreter
    // without making real installers or commands visible to the fixture PATH.
    write(path.join(bin, "bash"), '#!/bin/bash\nexec /bin/bash "$@"\n');
    const result = spawnSync(bash, ["-c", 'PATH="$1"; exec "$2"', "hook-test", shellPath(bin), shellPath(hook)], {
      encoding: "utf8",
      env: {
        ...process.env,
        FIXTURE_REPO: shellPath(repo),
        FIXTURE_SCRIPT: scriptPath,
        FIXTURE_WINDOWS_SCRIPT: convertedPath,
        FIXTURE_EXIT: String(exitCode),
      },
    });
    if (result.error) throw result.error;
    return { ...result, scriptPath, convertedPath };
  } finally {
    for (const file of files) fs.unlinkSync(file);
    fs.rmdirSync(scripts);
    fs.rmdirSync(repo);
    fs.rmdirSync(bin);
    fs.rmdirSync(fixture);
  }
}

function assertSelected(result, executable, args, exitCode = 0) {
  assert.equal(result.status, exitCode, result.stderr);
  assert.deepEqual(result.stdout.trim().split(/\r?\n/).slice(1), [
    "selected=" + executable,
    ...args.map((arg) => "<" + arg + ">"),
  ]);
}

test("native pwsh runs the same test script with spaces and preserves failure status", () => {
  for (const exitCode of [0, 23]) {
    const result = runHook({ native: true, exitCode });
    assertSelected(result, "pwsh", ["-NoProfile", "-File", result.scriptPath], exitCode);
  }
});

test("Windows pwsh.exe takes priority and keeps cygpath and execution policy handling", () => {
  const result = runHook({ windows: ["pwsh.exe", "powershell.exe"], native: true, convert: true });
  assertSelected(result, "pwsh.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", result.convertedPath]);
});

test("Windows powershell.exe fallback preserves original path without cygpath and failure status", () => {
  const result = runHook({ windows: ["powershell.exe"], exitCode: 29 });
  assertSelected(result, "powershell.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", result.scriptPath], 29);
});

test("hook fails closed when the script or both interpreters are missing", () => {
  const missingScript = runHook({ native: true, missingScript: true });
  assert.equal(missingScript.status, 1, missingScript.stderr);
  assert.match(missingScript.stderr, /missing test script/);
  const missingInterpreter = runHook();
  assert.equal(missingInterpreter.status, 1, missingInterpreter.stderr);
  assert.match(missingInterpreter.stderr, /neither pwsh nor powershell is available/);
});
