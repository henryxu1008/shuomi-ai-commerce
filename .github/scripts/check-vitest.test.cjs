const assert = require("node:assert/strict");
const { test } = require("node:test");
const { checkVitest } = require("./check-vitest.cjs");

function passed() {
  return {
    success: true,
    // Vitest counts nested suites separately from the file results.
    numTotalTestSuites: 2, numPassedTestSuites: 2,
    numPendingTestSuites: 0, numFailedTestSuites: 0,
    numTotalTests: 1, numPassedTests: 1,
    numPendingTests: 0, numTodoTests: 0, numFailedTests: 0,
    testResults: [{
      name: "wallet.test.ts", status: "passed",
      assertionResults: [{ fullName: "wallet reserves once", status: "passed" }],
    }],
  };
}

test("a complete Vitest run accounts for each assertion across nested suites", () => {
  assert.equal(checkVitest(passed()), 1);
});

test("a filtered, skipped or todo case fails even when the suite reports success", () => {
  for (const status of ["skipped", "pending", "todo", "failed"]) {
    const report = passed();
    report.testResults[0].assertionResults[0].status = status;
    assert.throws(() => checkVitest(report), /wallet reserves once/);
  }
  for (const key of ["numPendingTests", "numTodoTests", "numPendingTestSuites", "numFailedTests", "numFailedTestSuites"]) {
    assert.throws(() => checkVitest({ ...passed(), [key]: 1 }));
  }
});

test("an empty run, a failed file or missing results cannot pass", () => {
  assert.throws(() => checkVitest({ ...passed(), testResults: [], numTotalTests: 0, numPassedTests: 0 }));
  assert.throws(() => checkVitest({ ...passed(), numTotalTests: 2, numPassedTests: 2 }));
  assert.throws(() => checkVitest({ ...passed(), numPassedTests: 0 }));
  assert.throws(() => checkVitest({ ...passed(), success: false }));
  const report = passed();
  report.testResults[0].status = "failed";
  assert.throws(() => checkVitest(report));
  report.testResults[0].status = "passed";
  report.testResults[0].assertionResults = [];
  assert.throws(() => checkVitest(report));
});