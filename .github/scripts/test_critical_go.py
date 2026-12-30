import unittest

from critical_go import Results, bucket


class CriticalChecks(unittest.TestCase):
    def test_new_top_level_is_required_per_package(self):
        checks = Results({("first", "TestNew"), ("second", "TestNew")})
        self.complete(checks, "first", "TestNew")
        with self.assertRaisesRegex(RuntimeError, "second"):
            checks.finish()

    def test_nested_skip_cannot_hide_behind_passing_parent(self):
        checks = Results({("p", "TestBill")})
        checks.record({"Action":"skip", "Package":"p", "Test":"TestBill/shared/denied"})
        self.complete(checks,"p", "TestBill")
        with self.assertRaisesRegex(RuntimeError, "shared/denied"):
            checks.finish()

    def test_missing_and_failed_children_rejected(self):
        for action in ("run", "fail"):
            checks = Results({("p", "TestBill")})
            checks.record({"Action":action, "Package":"p", "Test":"TestBill/new"})
            self.complete(checks,"p", "TestBill")
            with self.assertRaisesRegex(RuntimeError,"TestBill/new"):
                checks.finish()

    def test_empty_selection_and_no_run_rejected(self):
        with self.assertRaises(RuntimeError):
            Results(set()).finish()
        checks = Results({("p", "TestX")})
        checks.record({"Action":"pass", "Package":"p", "Test":"TestX"})
        with self.assertRaises(RuntimeError):
            checks.finish()

    def test_complete(self):
        checks = Results({("p","TestNew")})
        for name in ["TestNew","TestNew/sub"]:
            self.complete(checks,"p",name)
        checks.finish()

    def test_new_packages_get_a_shard(self):
        self.assertIn(bucket("internal/new"), ["services", "owners"])
        self.assertEqual(bucket("internal/app/httpapi"), "http")

    def complete(self, checks, pkg, name):
        for action in ["run","pass"]:
            checks.record({"Action":action,"Package":pkg,"Test":name})


if __name__ == "__main__":
    unittest.main()
