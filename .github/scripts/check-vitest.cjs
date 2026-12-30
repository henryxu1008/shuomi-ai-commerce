const { readFileSync } = require("node:fs");

// Vitest exits successfully for skip/todo. Require both its run summary
// and every collected result. --allowOnly=false catches focused suites.
function checkVitest(report) {
  let count = 0;
  for (const file of report.testResults) {
    if (file.status !== "passed" || !file.assertionResults?.length) {
      throw Error("Missing or unsuccessful Vitest file: " + file.name);
    }
    for (const item of file.assertionResults) {
      if (item.status !== "passed") {
        throw Error(`Vitest ${item.status}: ${file.name} > ${item.fullName}`);
      }
      count++;
    }
  }
  if (!count || report.success !== true ||
      report.numPassedTests !== count || report.numTotalTests !== count ||
      report.numFailedTests !== 0 || report.numPendingTests !== 0 || report.numTodoTests !== 0 ||
      report.numFailedTestSuites !== 0 || report.numPendingTestSuites !== 0 ||
      !(report.numTotalTestSuites >= report.testResults.length) ||
      report.numPassedTestSuites !== report.numTotalTestSuites) {
    throw Error("Vitest results are empty, incomplete or contain unexecuted tests.");
  }
  return count;
}

module.exports = { checkVitest };

if (require.main === module) {
  const report = JSON.parse(readFileSync(process.argv[2], "utf8"));
  console.log(`Vitest verified ${checkVitest(report)} tests across ${report.testResults.length} files.`);
}