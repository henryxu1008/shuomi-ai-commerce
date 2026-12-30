import assert from "node:assert/strict";
import { test } from "vitest";
import { checkDedicated, checkReport, classify } from "./ci-browser.mjs";

const file = "e2e/new-permission.spec.ts";
const passed = { expectedStatus: "passed", status: "expected", results: [{ status: "passed" }] };
const report = item => ({ errors: [], suites: [{ suites: [{ specs: [{file, title:"nested",tests:[item]}] }] }] });
test("new ordinary and dedicated browser suites run by default, including subdirectories", () => {
  for (const name of [file, "integration/org/roles.browser.ts","e2e/nested/refund.test.ts"]) {
    assert.equal(classify(name),"workbench");
  }
});
test("missing files, skips, expected failures and an empty result break the required check", () => {
  assert.equal(checkReport([file],report(passed)),1);
  assert.throws(() => checkReport([file],{errors:[],suites:[]}));
  assert.throws(() => checkReport([file,"e2e/cap.spec.ts"],report(passed)));
  assert.throws(() => checkReport([file],report({...passed,results:[]})));
  assert.throws(() => checkReport([file],report({...passed,status:"skipped",results:[{status:"skipped"}]})));
  assert.throws(() => checkReport([file],report({...passed,expectedStatus:"failed",results:[{status:"failed"}]})));
});

test("a new scenario in an existing launcher cannot silently inherit its exemption", () => {
  const expected = {[file]:{launcher:"mock database",tests:["already   provisioned"]}};
  checkDedicated({[file]:["already provisioned"]},expected);
  assert.throws(() => checkDedicated({[file]:["already provisioned","new cap"]},expected));
  assert.throws(() => checkDedicated({[file]:["already provisioned","already provisioned"]},expected));
  assert.throws(() => checkDedicated({},expected));
});
