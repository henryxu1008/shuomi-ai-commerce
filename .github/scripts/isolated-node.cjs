const { readdirSync } = require("node:fs");
const path = require("node:path");
const { run } = require("node:test");

const root = path.resolve(__dirname, "../..");
const groups = {
  admission: [".github/scripts", "tests/scripts"],
  windows: ["tests/acceptance/issue357"],
};

function discover(directory) {
  const files = readdirSync(path.join(root, directory), { withFileTypes: true })
    .filter((entry) => /\.test\.[cm]?js$/.test(entry.name))
    .map((entry) => {
      const file = path.join(root, directory, entry.name);
      if (!entry.isFile()) throw Error("Expected regular test file: " + file);
      return file;
    });
  if (!files.length) throw Error("No native test files in " + directory);
  return files.sort();
}

async function main(group) {
  if (!Object.hasOwn(groups, group)) throw Error("Choose admission or windows");
  const files = groups[group].flatMap(discover);
  const missing = new Set(files);
  let total = 0;
  let summary;
  const problems = [];
  const starts = [];
  let passed = 0;
  // Run files in separate processes. The Windows lifecycle suite owns child
  // processes and locks, so don't make its timings depend on other files.
  for await (const { type, data } of run({ files, concurrency: group === "windows" ? 1 : 2 })) {
    if (type === "test:start") starts[data.nesting] = passed;
    if (type === "test:pass" || type === "test:fail") {
      const label = data.file + " > " + data.name;
      if (data.skip || data.todo) {
        problems.push((data.skip ? "Skipped: " : "Todo: ") + label);
      } else if (type === "test:fail") {
        problems.push("Failed: " + label);
        console.error(data.details.error);
      } else if (data.details.type === "suite") {
        if (starts[data.nesting] === passed) problems.push("Empty suite: " + label);
      } else {
        passed++;
      }
    }
    if (type !== "test:summary") continue;
    if (!data.file) {
      summary = data;
      continue;
    }
    // Node reports even an empty file as a passing wrapper test. Only the
    // child process summary establishes how many tests actually ran there.
    const file = path.resolve(data.file);
    const { tests, passed: count, skipped, todo } = data.counts;
    if (!missing.delete(file) || !data.success || !count || count !== tests || skipped || todo) {
      problems.push("Incomplete test file: " + file + " " + JSON.stringify(data.counts));
    }
    total += count;
    console.log(path.relative(root, file) + ": " + count + "/" + tests + " passed");
  }
  for (const file of missing) problems.push("No test summary: " + file);
  if (!summary?.success || !total || summary.counts.tests !== total || total !== passed) {
    problems.push("Native test totals did not match completed tests");
  }
  if (problems.length) throw Error(problems.join("\n"));
  console.log("Passed " + total + " native tests in " + files.length + " files");
}

main(process.argv[2]).catch((error) => {
  console.error(error.message);
  process.exitCode = 1;
});
