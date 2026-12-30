"""Run all Go tests in disposable jobs. Use the Go tool's own test inventory."""
import argparse
import collections
import json
from pathlib import Path
import re
import subprocess

from critical_services import clean_env, services

# Tools that require an operator, a historical copy or a parent process are
# separate entry points. Never infer exemptions from test names or skip text.
EXTERNAL = {
    "cmd/ai-workbench-retained-prepare": {
        "TestFormalCoordinatorAgainstIsolatedCopy", "TestFormalCaptureAgainstIsolatedOldCopy",
        "TestRecordedIsolatedProvenance",
    },
    "internal/app/httpapi": {
        "TestControlledLocalDraftRetainedCopy", "TestDraftCoexistenceRetainedCopy",
        "TestChatGalleryBrowserBridge", "TestShopTitleReceiptsBrowser",
        "TestBrowserCaptureWebFixture", "TestMembershipBrowserFixture",
        "TestPlatformBailianNativeDirectoryBrowser", "TestProviderCapabilityWorkbenchEdge",
        "TestPlatformBailianSavedAccountVisibleInBrowser", "TestProductTitleReviewBrowserFixture",
        "TestSheinDiagnosticBrowserFixture", "TestSourceAccountBrowserFixture",
    },
    "internal/integration/zitadel/membership": {"TestNativeMembershipProvider"},
    "internal/toolmarket": {"TestDeploymentBuildPackage"},
    "internal/toolmarket/httpapi": {"TestDeploymentBuildPackageDownload"},
}
HELPERS = {
    "internal/integration/orgresource": {
        "TestNativeContentExitAtProviderHandoff", "TestSharedPlatformStoreRouteChoiceProcess",
    },
    "internal/integration/persistence/knowledge": {"TestKnowledgeContextPreclaimProcess"},
    "internal/app/setupcontrol": {"TestControlProcessHelper", "TestRecoveryProcessHelper"},
    "internal/app/runtime/setup": {"TestRecoveryNativeProcessHelper"},
}
WINDOWS = {
    "cmd/1688-batch-import": {"TestOperationalWrapperResolvesPathsBeforeChangingDirectory"},
    "tests": {"TestIssue388Chain1ScriptExecutionReceipts"},
}


def bucket(path):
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
            raise RuntimeError("skipped, failed or missing tests: " +
                               ", ".join(f"{pkg}:{test}" for pkg, test in sorted(self.bad | absent)))
        print(f"Verified {len(self.required)} tests and {len(self.ran-self.required)} subtests", flush=True)


def events(command, env):
    with subprocess.Popen(command, stdout=subprocess.PIPE, env=env, text=True, encoding="utf8") as proc:
        for line in proc.stdout:
            yield json.loads(line)
        if proc.wait():
            raise RuntimeError("Go tool returned non-zero")


def inventory(tags):
    fmt = "{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}} {{.Dir}}{{end}}"
    lines = subprocess.check_output(["go", "list", "-tags", tags, "-f", fmt, "./..."], text=True)
    return {pkg: Path(folder).relative_to(Path.cwd()).as_posix()
            for pkg, folder in (line.split(" ", 1) for line in lines.splitlines() if line)}


def listing(flags, packages):
    found = collections.defaultdict(set)
    for event in events(["go","test",*flags,"-list=^Test", *packages], clean_env()):
        name = event.get("Output","").strip()
        if event["Action"] == "build-output":
            print(name)
        if re.fullmatch(r"Test(?:[^a-z]\w*)?", name):
            found[event["Package"]].add(name)
    return found


def checked_run(flags, packages, required, env, select=()):
    checks = Results(required)
    tail = collections.defaultdict(lambda: collections.deque(maxlen=30))
    command = ["go", "test", *flags, "-timeout=60m", *select, *packages]
    for event in events(command, env):
        pkg, name, action = event.get("Package",""), event.get("Test",""), event["Action"]
        if action == "build-output":
            print(event["Output"], end="")
        if action == "output":
            tail[pkg, name].append(event["Output"])
        if action == "pass":
            tail.pop((pkg, name), None)
            if not name:
                print("PASS",pkg, event.get("Elapsed"), flush=True)
        if action in ("skip", "fail"):
            print(action, pkg, name, "".join(tail.pop((pkg, name), [])), flush=True)
        checks.record(event)
    checks.finish()


def run_suite(shard):
    windows = shard == "windows"
    tags = "integration,podformaloffline,shuomi_isolated_fx" if not windows else ""
    flags = ["-count=1","-json","-race","-tags",tags]
    packages = inventory(tags)
    if windows:
        packages = {pkg:p for pkg,p in packages.items() if p in WINDOWS or
                    any(Path(p).glob("*_windows_test.go"))}
    else:
        packages = {pkg:p for pkg,p in packages.items() if bucket(p)==shard}
    if not packages:
        raise RuntimeError("no packages discovered")
    print("Discovering",len(packages),"test packages",flush=True)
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
                selected.update(re.findall(r"(?m)^func (Test\w+)\(", file.read_text(encoding="utf8")))
            tests = selected - HELPERS.get(path,set())
            if not tests or tests - listed[pkg]:
                raise RuntimeError(f"missing Windows tests: {path}")
        else:
            for reason, table in [("operator/launcher",EXTERNAL),("child",HELPERS),("Windows",WINDOWS)]:
                for name in table.get(path, set()) & tests:
                    print(f"Separate entry point ({reason}): {path}/{name}")
                    tests.remove(name)
        if not tests:
            continue
        names = {(pkg,n) for n in tests}
        if windows or path in EXTERNAL or path in HELPERS or path in WINDOWS or needs_services(path):
            with services(path) as env:
                selector = ["-run=^("+"|".join(sorted(tests))+")$"] if windows else []
                if not windows:
                    outside = set().union(*(table.get(path, set()) for table in (EXTERNAL,HELPERS,WINDOWS)))
                    if outside:
                        selector.append("-skip=^("+"|".join(sorted(outside))+")$")
                print("Testing",path,len(names),"top level tests",flush=True)
                try:
                    checked_run(flags,[pkg],names,env,selector)
                except RuntimeError as error:
                    failures.append((path,str(error)))
                    print("FAILED",path,error,flush=True)
        else:
            ordinary.append(pkg)
            required.update(names)
    if ordinary:
        checked_run(flags, ordinary, required, clean_env())
    if failures:
        raise RuntimeError(str(failures))


def needs_services(path):
    return any(re.search(r'_DSN|_TEMPORAL|_MINIO|_BROWSER|_OWNED_POSTGRES|_RECOVERY_|_TEST_POSTGRES|LK1103_|KNOWLEDGE_TIKA|_ISOLATED|MINIO_TEST_|ISSUE688_FRONTEND', file.read_text(encoding="utf8"))
               for file in Path(path).glob("*_test.go"))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("shard",choices=["http","workbench","owners","services","windows"])
    run_suite(parser.parse_args().shard)
