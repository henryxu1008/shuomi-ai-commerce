"""Run the retained recovery contracts and the disposable ERPNext site suites."""

import inspect
import os
import secrets
import subprocess
import sys
import unittest
from pathlib import Path


class Results(unittest.TextTestResult):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.passed = []

    def addSuccess(self, test):
        super().addSuccess(test)
        self.passed.append(Path(inspect.getfile(type(test))).resolve())


def run_suite(directory, top=None):
    files = {path.resolve() for path in Path(directory).rglob("test_*.py")}
    tests = unittest.TestLoader().discover(
        str(directory), pattern="test_*.py", top_level_dir=top
    )
    expected = tests.countTestCases()
    if not expected:
        raise SystemExit(f"No tests discovered in {directory}")
    result = unittest.TextTestRunner(verbosity=2, resultclass=Results).run(tests)
    if (
        not result.wasSuccessful()
        or result.skipped
        or result.expectedFailures
        or len(result.passed) != expected
    ):
        raise SystemExit(f"Expected all {expected} tests to run and pass")
    missing = files.difference(result.passed)
    if missing:
        raise SystemExit(f"Test files with no cases executed: {sorted(missing)}")


def in_disposable_site():
    if not os.getenv("CI_SITE_PASSWORD") or not Path("/.dockerenv").is_file():
        raise SystemExit("Run via the disposable ERPNext compose project")
    import frappe

    frappe.init(site="synthetic.localhost")
    try:
        if not (
            frappe.conf.allow_tests
            and frappe.conf.commerce_fulfillment_test_site
            and frappe.conf.db_host == "127.0.0.1"
        ):
            raise SystemExit("Dedicated synthetic site required")
        frappe.connect()
        frappe.flags.in_test = True
        # Use the installed apps' native test bootstrap for a fresh synthetic company.
        for hook in frappe.get_hooks("before_tests"):
            frappe.get_attr(hook)()
        directory = Path(frappe.get_app_path("commerce_fulfillment"))
        run_suite(directory, str(directory.parent))
    finally:
        frappe.destroy()


def erpnext():
    compose = [
        "docker",
        "compose",
        "--env-file",
        os.devnull,
        "--project-name",
        "cf-ci-" + secrets.token_hex(10),
        "-f",
        str(Path(__file__).with_name("isolated-erpnext.yml")),
    ]
    env = dict(os.environ, CI_SITE_PASSWORD=secrets.token_hex(20))
    try:
        subprocess.run(
            [*compose, "up", "--build", "--exit-code-from", "tests"],
            env=env,
            check=True,
        )
    finally:
        subprocess.run(
            [*compose, "down", "--volumes", "--rmi", "local"], env=env, check=True
        )


if __name__ == "__main__":
    if sys.argv[1:] == ["policy"]:
        run_suite(".github/scripts")
    elif sys.argv[1:] == ["retained"]:
        run_suite("tests/acceptance/retained")
    elif sys.argv[1:] == ["erpnext"]:
        erpnext()
    elif sys.argv[1:] == ["site"]:
        in_disposable_site()
    else:
        raise SystemExit("Choose policy, retained or erpnext")
