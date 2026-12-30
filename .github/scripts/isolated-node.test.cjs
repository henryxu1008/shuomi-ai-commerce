const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const pass = "import { test } from 'node:test'; test('ok', () => {});";

function fixture(t, extra, mode = "admission") {
  const cwd = fs.mkdtempSync(path.join(os.tmpdir(), "native-tests-"));
  t.after(() => fs.rmSync(cwd, { recursive: true, force: true }));
  const runner = ".github/scripts/isolated-node.cjs";
  const files = {
    [runner]: fs.readFileSync(path.join(__dirname, "isolated-node.cjs")),
    ".github/scripts/policy.test.cjs": "require('node:test')('ok', () => {});",
    "tests/scripts/build.test.mjs": pass,
    ...extra,
  };
  for (const [name, source] of Object.entries(files)) {
    const file = path.join(cwd, name);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    if (source !== null) fs.writeFileSync(file, source);
  }
  const env = { ...process.env };
  delete env.NODE_TEST_CONTEXT;
  const result = spawnSync(process.execPath, [runner, mode], { cwd, env, encoding: "utf8" });
  assert.ifError(result.error);
  return result;
}

test("discovers new native files and checks their own execution summaries", (t) => {
  const result = fixture(t, {
    "tests/scripts/added.test.mjs": "import { describe, it } from 'node:test'; describe('s', () => it('a', () => {}));",
  });
  assert.equal(result.status, 0, result.stderr);
  for (const name of ["policy.test.cjs", "build.test.mjs", "added.test.mjs"]) {
    assert.ok(result.stdout.includes(name), result.stdout);
  }
});

test("Windows suite discovers new issue357 files independently", (t) => {
  const result = fixture(t, {
    "tests/acceptance/issue357/added.test.mjs": pass,
    "tests/scripts/build.test.mjs": "throw Error('wrong suite');",
  }, "windows");
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /added\.test\.mjs/);
});

test("a populated suite cannot hide another missing suite", (t) => {
  const result = fixture(t, { "tests/scripts/build.test.mjs": null });
  assert.equal(result.status, 1, result.stderr);
  assert.match(result.stderr, /tests[\\/]scripts/);
});

for (const [label, source] of Object.entries({
  "empty file": "",
  "premature exit": "process.exit(0);",
  "empty suite": pass + "import { describe } from 'node:test'; describe('empty', () => {});",
  skip: pass + "test.skip('not run', () => {});",
  "skipped suite": pass + "import { describe } from 'node:test'; describe.skip('ignored', () => {});",
  todo: pass + "test.todo('pending');",
  failure: pass + "test('fails', () => { throw Error('bad'); });",
})) {
  test("rejects " + label + " despite passing siblings", (t) => {
    const result = fixture(t, { "tests/scripts/new.test.mjs": source });
    assert.equal(result.status, 1, result.stderr);
    assert.match(result.stderr, /new\.test\.mjs/);
  });
}
