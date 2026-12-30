"""Contract of the retained and ERPNext CI test runner."""

import runpy
import tempfile
import unittest
import uuid
from contextlib import redirect_stderr
from io import StringIO
from pathlib import Path

run_suite = runpy.run_path(str(Path(__file__).with_name("isolated-python.py")))[
    "run_suite"
]


class IsolatedPython(unittest.TestCase):
    def run_fixture(self, *methods, undiscovered=False):
        with tempfile.TemporaryDirectory() as path, redirect_stderr(StringIO()):
            if methods:
                name = "test_" + uuid.uuid4().hex + ".py"
                Path(path, name).write_text(
                    "import unittest\nclass Example(unittest.TestCase):\n"
                    + "\n".join(methods),
                    encoding="utf-8",
                )
            if undiscovered:
                Path(path, "test_missed.py").write_text(
                    "def test_missed(): pass\n", encoding="utf-8"
                )
            run_suite(path)

    def test_new_method_runs(self):
        self.run_fixture(
            "    def test_current(self): pass", "    def test_new(self): pass"
        )
        with self.assertRaises(SystemExit):
            self.run_fixture(
                "    def test_current(self): pass",
                "    def test_new(self): self.fail()",
            )

    def test_empty_skip_and_missing_file_fail(self):
        with self.assertRaises(SystemExit):
            self.run_fixture()
        with self.assertRaises(SystemExit):
            self.run_fixture(
                "    def test_skip(self): self.skipTest('dedicated site missing')"
            )
        with self.assertRaises(SystemExit):
            self.run_fixture("    def test_ok(self): pass", undiscovered=True)
