"""Run all Go tests in disposable jobs. Use the Go tool's own test inventory."""

import argparse
import collections
import hashlib
import json
import os
import re
import subprocess
from contextlib import ExitStack, nullcontext
from pathlib import Path

from critical_services import clean_env, postgres, services

HTTP_SHARDS = ("http-0", "http-1", "http-2", "http-3")

# Tools that require an operator, a historical copy or a parent process are
# separate entry points. Never infer exemptions from test names or skip text.
EXTERNAL = {
    "cmd/ai-workbench-retained-prepare": {
        "TestFormalCoordinatorAgainstIsolatedCopy",
        "TestFormalCaptureAgainstIsolatedOldCopy",
        "TestRecordedIsolatedProvenance",
    },
    "internal/app/httpapi": {
        # The provision/serve tools bind to a separately owned local manifest.
        "TestIssue357Provision",
        "TestIssue357Seed",
        "TestIssue357GrantSourceAccountRuntime",
        "TestIssue357SourceAccountSnapshot",
        "TestIssue357SourceAccountPermission",
        "TestIssue357Snapshot",
        "TestIssue357Serve",
        "TestIssue411CapabilityBrowserFixture",
        "TestControlledLocalDraftRetainedCopy",
        "TestDraftCoexistenceRetainedCopy",
        "TestChatGalleryBrowserBridge",
        "TestShopTitleReceiptsBrowser",
        "TestBrowserCaptureWebFixture",
        "TestMembershipBrowserFixture",
        "TestPlatformBailianNativeDirectoryBrowser",
        "TestProviderCapabilityWorkbenchEdge",
        "TestPlatformBailianSavedAccountVisibleInBrowser",
        "TestProductTitleReviewBrowserFixture",
        "TestSheinDiagnosticBrowserFixture",
        "TestSourceAccountBrowserFixture",
    },
    "internal/integration/zitadel/membership": {"TestNativeMembershipProvider"},
}
HELPERS = {
    "internal/integration/orgresource": {
        "TestNativeContentExitAtProviderHandoff",
        "TestSharedPlatformStoreRouteChoiceProcess",
    },
    "internal/integration/persistence/knowledge": {
        "TestKnowledgeContextPreclaimProcess"
    },
    "internal/app/setupcontrol": {
        "TestControlProcessHelper",
        "TestRecoveryProcessHelper",
    },
    "internal/app/runtime/setup": {"TestRecoveryNativeProcessHelper"},
}
WINDOWS = {
    "internal/toolmarket": {"TestDeploymentBuildPackage"},
    "internal/toolmarket/httpapi": {"TestDeploymentBuildPackageDownload"},
    "cmd/1688-batch-import": {
        "TestOperationalWrapperResolvesPathsBeforeChangingDirectory"
    },
    "tests": {"TestIssue388Chain1ScriptExecutionReceipts"},
}


def http_partition(shard, tests):
    index = HTTP_SHARDS.index(shard)
    return {
        test
        for test in tests
        if int.from_bytes(hashlib.sha256(test.encode()).digest()) % len(HTTP_SHARDS)
        == index
    }


def check_inventory(files, compiled, *, windows=False):
    if windows:
        missing = {
            p for p in files if p.endswith("_windows_test.go") and p not in compiled
        }
        if missing:
            raise RuntimeError("unassigned Windows test files: " + str(sorted(missing)))
        return
    # Compare to the tracked source, including completely tag-hidden packages.
    # Windows sources are checked on the Windows runner. The two named files
    # only provide endpoints to dedicated POD browser launchers.
    exceptions = {
        "internal/app/listing/shopify_pod_browser_preview_test.go",
        "internal/app/listing/shopify_pod_readiness_browser_test.go",
    }
    missing = {
        p for p in files if p not in compiled and not p.endswith("_windows_test.go")
    }
    for name in sorted(missing & exceptions):
        print("Dedicated POD server:", name)
    if missing - exceptions:
        raise RuntimeError(
            "unassigned Go test files: " + str(sorted(missing - exceptions))
        )


def bucket(path):
    if path == "tests" or path.startswith("tests/"):
        return "contracts"
    if path.startswith("internal/product/"):
        return "products"
    if path.startswith("cmd/") or path == "internal/batchcapture":
        return "capture"
    if path == "internal/app/httpapi":
        return "http"
    if path == "internal/integration/persistence/aiworkbench":
        return "workbench"
    if path.startswith("internal/integration/"):
        return "owners"
    return "services"


class Results:
    def __init__(self, required):
        self.required = required
        self.ran = set()
        self.passed = set()
        self.bad = set()

    def record(self, event):
        if "Test" not in event:
            return
        key = (event["Package"], event["Test"])
        action = event["Action"]
        if action == "run":
            self.ran.add(key)
        if action == "pass":
            self.passed.add(key)
        if action in ("skip", "fail"):
            self.bad.add(key)

    def finish(self):
        if not self.required:
            raise RuntimeError("empty test selection")
        absent = (self.required | self.ran) - (self.ran & self.passed)
        if self.bad or absent:
            raise RuntimeError(
                "skipped, failed or missing tests: "
                + ", ".join(f"{pkg}:{test}" for pkg, test in sorted(self.bad | absent))
            )
        print(
            f"Verified {len(self.required)} tests and {len(self.ran - self.required)} subtests",
            flush=True,
        )


def events(command, env):
    with subprocess.Popen(
        command, stdout=subprocess.PIPE, env=env, text=True, encoding="utf8"
    ) as proc:
        for line in proc.stdout:
            yield json.loads(line)
        if proc.wait():
            raise RuntimeError("Go tool returned non-zero")


def inventory(tags):
    files = (
        subprocess.check_output(["git", "ls-files", "-z", "*_test.go"])
        .decode()
        .rstrip("\0")
        .split("\0")
    )
    fmt = "{{range .TestGoFiles}}{{println $.Dir .}}{{end}}{{range .XTestGoFiles}}{{println $.Dir .}}{{end}}"
    included = subprocess.check_output(
        ["go", "list", "-tags", tags, "-race", "-f", fmt, "./..."],
        text=True,
        env=clean_env(),
    )
    compiled = {
        (Path(folder) / file).relative_to(Path.cwd()).as_posix()
        for folder, file in (
            line.rsplit(" ", 1) for line in included.splitlines() if line
        )
    }
    check_inventory(files, compiled, windows=os.name == "nt")
    fmt = "{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}} {{.Dir}}{{end}}"
    lines = subprocess.check_output(
        ["go", "list", "-tags", tags, "-race", "-f", fmt, "./..."],
        text=True,
        env=clean_env(),
    )
    return {
        pkg: Path(folder).relative_to(Path.cwd()).as_posix()
        for pkg, folder in (line.split(" ", 1) for line in lines.splitlines() if line)
    }


def listing(flags, packages):
    found = collections.defaultdict(set)
    for event in events(["go", "test", *flags, "-list=^Test", *packages], clean_env()):
        name = event.get("Output", "").strip()
        if event["Action"] == "build-output":
            print(name)
        if re.fullmatch(r"Test(?:[^a-z]\w*)?", name):
            found[event["Package"]].add(name)
    return found


def checked_run(flags, packages, required, env, select=()):
    checks = Results(required)
    tail = collections.defaultdict(lambda: collections.deque(maxlen=120))
    command = ["go", "test", *flags, "-timeout=60m", *select, *packages]
    for event in events(command, env):
        pkg, name, action = (
            event.get("Package", ""),
            event.get("Test", ""),
            event["Action"],
        )
        if action == "build-output":
            print(event["Output"], end="")
        if action == "output":
            tail[pkg, name].append(event["Output"])
        if action == "pass":
            tail.pop((pkg, name), None)
            if not name:
                print("PASS", pkg, event.get("Elapsed"), flush=True)
        if action in ("skip", "fail"):
            print(action, pkg, name, "".join(tail.pop((pkg, name), [])), flush=True)
        checks.record(event)
    checks.finish()


def run_suite(shard):
    windows = shard == "windows"
    tags = (
        "integration,podformaloffline,shuomi_isolated_fx,issue357"
        if not windows
        else ""
    )
    flags = ["-count=1", "-json", "-race", "-tags", tags]
    packages = inventory(tags)
    if windows:
        packages = {
            pkg: p
            for pkg, p in packages.items()
            if p in WINDOWS or any(Path(p).glob("*_windows_test.go"))
        }
    else:
        packages = {
            pkg: p
            for pkg, p in packages.items()
            if bucket(p) == ("http" if shard in HTTP_SHARDS else shard)
        }
    if not packages:
        raise RuntimeError("no packages discovered")
    print("Discovering", len(packages), "test packages", flush=True)
    listed = listing(flags, packages)
    if not listed:
        raise RuntimeError("no tests discovered")
    failures = []
    ordinary, required = [], set()
    for pkg, path in packages.items():
        tests = listed[pkg]
        if windows:
            # Go selects platform-specific _windows_test.go files automatically.
            selected = set(WINDOWS.get(path, set()))
            for file in Path(path).glob("*_windows_test.go"):
                selected.update(
                    re.findall(
                        r"(?m)^func (Test\w+)\(", file.read_text(encoding="utf8")
                    )
                )
            tests = selected - HELPERS.get(path, set())
            if not tests or tests - listed[pkg]:
                raise RuntimeError(f"missing Windows tests: {path}")
        else:
            for reason, table in [
                ("operator/launcher", EXTERNAL),
                ("child", HELPERS),
                ("Windows", WINDOWS),
            ]:
                for name in table.get(path, set()) & tests:
                    print(f"Separate entry point ({reason}): {path}/{name}")
                    tests.remove(name)
        if shard in HTTP_SHARDS:
            tests = http_partition(shard, tests)
            if not tests:
                raise RuntimeError("empty HTTP shard: " + shard)
        if not tests:
            continue
        if shard in HTTP_SHARDS:
            # These owners exercise different cluster-wide LOGIN policies for
            # the same role names. Per-database separation alone is insufficient.
            for prefix in ("TestStoreRouteChoice", "TestWebSearch"):
                family = {name for name in tests if name.startswith(prefix)}
                if not family:
                    continue
                with ExitStack() as stack:
                    env = clean_env()
                    postgres(stack, env, path, "ISSUE398_TEST_DSN")
                    try:
                        checked_run(
                            flags,
                            [pkg],
                            {(pkg, n) for n in family},
                            env,
                            ["-run=^(" + "|".join(sorted(family)) + ")$"],
                        )
                    except RuntimeError as error:
                        failures.append((prefix, str(error)))
                tests -= family
            if not tests:
                continue
        if path == "internal/app/listing":
            # Both composition entry points require an initially empty
            # fixed-name database. Give the formal run a new cluster.
            formal = "TestPODFormalOfflineThroughExistingProductOwners"
            if formal not in tests:
                raise RuntimeError("missing formal POD test")
            with services(path) as env:
                try:
                    checked_run(
                        flags, [pkg], {(pkg, formal)}, env, ["-run=^" + formal + "$"]
                    )
                except RuntimeError as error:
                    failures.append((path, str(error)))
            tests.remove(formal)
        names = {(pkg, n) for n in tests}
        if (
            windows
            or path in EXTERNAL
            or path in HELPERS
            or path in WINDOWS
            or needs_services(path)
        ):
            with nullcontext(clean_env()) if windows else services(path) as env:
                if windows and path in (
                    "internal/toolmarket",
                    "internal/toolmarket/httpapi",
                ):
                    env["TOOLMARKET_PACKAGE_TEST_DIR"] = os.environ[
                        "TOOLMARKET_PACKAGE_TEST_DIR"
                    ]
                selector = (
                    ["-run=^(" + "|".join(sorted(tests)) + ")$"]
                    if windows or shard in HTTP_SHARDS
                    else []
                )
                if not windows:
                    outside = set().union(
                        *(
                            table.get(path, set())
                            for table in (EXTERNAL, HELPERS, WINDOWS)
                        )
                    )
                    if path == "internal/app/listing":
                        outside.add(formal)
                    if outside:
                        selector.append("-skip=^(" + "|".join(sorted(outside)) + ")$")
                print("Testing", path, len(names), "top level tests", flush=True)
                try:
                    checked_run(flags, [pkg], names, env, selector)
                except RuntimeError as error:
                    failures.append((path, str(error)))
                    print("FAILED", path, error, flush=True)
        else:
            ordinary.append(pkg)
            required.update(names)
    if ordinary:
        checked_run(flags, ordinary, required, clean_env())
    if failures:
        raise RuntimeError(str(failures))


def needs_services(path):
    return any(
        re.search(
            r"_DSN|_TEMPORAL|_MINIO|_BROWSER|_OWNED_POSTGRES|_RECOVERY_|_TEST_POSTGRES|LK1103_|KNOWLEDGE_TIKA|_ISOLATED|MINIO_TEST_|ISSUE688_FRONTEND",
            file.read_text(encoding="utf8"),
        )
        for file in Path(path).glob("*_test.go")
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "shard",
        choices=[
            *HTTP_SHARDS,
            "workbench",
            "owners",
            "services",
            "contracts",
            "capture",
            "products",
            "windows",
        ],
    )
    run_suite(parser.parse_args().shard)
