"use strict";

const fs = require("node:fs");

function normalizePath(value) {
  if (typeof value !== "string") {
    throw new TypeError("path must be a string");
  }
  return value.replaceAll("\\", "/").replace(/^\.\//, "");
}

function matchesPrefix(path, prefix) {
  return path === prefix || path.startsWith(prefix.endsWith("/") ? prefix : `${prefix}/`);
}

function classifyChangedPaths(paths, { full = false } = {}) {
  if (!Array.isArray(paths)) {
    throw new TypeError("paths must be an array");
  }
  const fullSelection = {
    backend: true,
    frontend: true,
    code_health: true,
    release_authority: true,
    capture_extension: true,
    isolated_runtime: true,
  };
  if (full) return fullSelection;
  if (paths.length === 0) {
    throw new Error("PR classification requires changed paths");
  }

  const result = {
    backend: false,
    frontend: false,
    code_health: false,
    release_authority: false,
    capture_extension: false,
    isolated_runtime: false,
  };

  for (const raw of paths) {
    const path = normalizePath(raw);
    if (!path) throw new Error("empty changed path");

    if (path === ".github/workflows/ci.yml" ||
        path.startsWith(".github/scripts/check-vitest.") ||
        path.startsWith(".github/scripts/critical_") ||
        path.startsWith(".github/scripts/isolated-") ||
        path.startsWith(".github/scripts/test_") ||
        path.startsWith("tests/scripts/") ||
        path.startsWith("tests/acceptance/retained/") ||
        path.startsWith("extensions/erpnext-fulfillment/") ||
        path === ".github/scripts/ci-change-classifier.cjs" ||
        path === ".github/scripts/ci-change-classifier.test.cjs") {
      return fullSelection;
    }

    // The isolated Docker stacks exercise multiple runtimes, just like their former deployment paths.
    if (matchesPrefix(path, "tools/dev") ||
        matchesPrefix(path, "cmd/retained-entry") ||
        path === "tests/acceptance/retained/test_version_pair.py") return fullSelection;

    // Architecture Contract Guards run for every PR and cover the document contracts.
    const repositoryMarkdown =
      path === "AGENTS.md" ||
      path === "README.md" ||
      path === "deployments/docker/README.md" ||
      (matchesPrefix(path, "docs") && path.endsWith(".md")) ||
      // These are maintained documentation inventories, not CI inputs.
      path === "docs/document-inventory.csv" ||
      path === "docs/development/shuomi-design-system-assets.csv";

    const backendSource =
      path === "go.mod" ||
      path === "go.sum" ||
      path === "go.work" ||
      path === "go.work.sum" ||
      path === "Makefile" ||
      matchesPrefix(path, "cmd") ||
      matchesPrefix(path, "config") ||
      matchesPrefix(path, "hack/debug") ||
      matchesPrefix(path, "internal") ||
      matchesPrefix(path, "prompts") ||
      matchesPrefix(path, "scripts") ||
      matchesPrefix(path, "tests") ||
      matchesPrefix(path, "tools") ||
      path === "deployments/docker/Dockerfile.product-listing-api";

    // Go tests enforce the retired production workflows' fixed denial and CI contracts.
    const backendContract =
      path === ".golangci.yml" ||
      matchesPrefix(path, ".github/workflows");

    // Browser/extension changes also affect Go-launched browser contracts.
    const backend = backendSource || backendContract ||
      matchesPrefix(path, "extensions/product-capture") ||
      matchesPrefix(path, "web/listingkit-ui/e2e") ||
      matchesPrefix(path, "web/listingkit-ui/integration") ||
      matchesPrefix(path, "web/listingkit-ui/scripts");

    const frontend =
      matchesPrefix(path, "web/listingkit-ui") ||
      path === "deployments/docker/Dockerfile.listingkit-ui";

    const codeHealth =
      backendSource ||
      frontend ||
      path === ".golangci.yml" ||
      path === "docs/refactoring/code-health-decisions.md" ||
      path === "docs/engineering/code-health-decisions.md" ||
      path === "docs/engineering/code-health-rules.md";

    const releaseAuthority =
      matchesPrefix(path, ".github/workflows") ||
      path === "tests/listingkit_production_release_authority_test.go" ||
      path === "scripts/build-push-deploy-listingkit-workbench.ps1";

    const captureExtension = matchesPrefix(path, "extensions/product-capture");
    const isolatedRuntime =
      matchesPrefix(path, "tests/acceptance/issue357") ||
      path === "scripts/issue357-runtime.mjs" ||
      path === "web/listingkit-ui/scripts/current-application-final-acceptance.mjs";

    if (!repositoryMarkdown && !backend && !frontend && !codeHealth &&
        !releaseAuthority && !captureExtension && !isolatedRuntime) {
      return fullSelection;
    }

    result.backend ||= backend;
    result.frontend ||= frontend;
    result.code_health ||= codeHealth;
    result.release_authority ||= releaseAuthority;
    result.capture_extension ||= captureExtension;
    result.isolated_runtime ||= isolatedRuntime;
  }

  return result;
}

function formatOutputs(result) {
  return Object.entries(result)
    .map(([key, value]) => `${key}=${value ? "true" : "false"}`)
    .join("\n");
}

function main(argv) {
  if (argv.includes("--all")) {
    process.stdout.write(`${formatOutputs(classifyChangedPaths([], { full: true }))}\n`);
    return;
  }
  if (argv.length !== 1) {
    throw new Error("usage: node ci-change-classifier.cjs <changed-files.txt> | --all");
  }
  const input = fs.readFileSync(argv[0], "utf8");
  const paths = input.split(/\r?\n/).filter(Boolean);
  process.stdout.write(`${formatOutputs(classifyChangedPaths(paths))}\n`);
}

if (require.main === module) {
  main(process.argv.slice(2));
}

module.exports = { classifyChangedPaths, formatOutputs, normalizePath };
