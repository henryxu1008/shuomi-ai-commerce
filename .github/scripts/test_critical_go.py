import unittest

from critical_go import HTTP_SHARDS, Results, bucket, check_inventory, http_partition


class CriticalChecks(unittest.TestCase):
    def test_new_top_level_is_required_per_package(self):
        checks = Results({("first", "TestNew"), ("second", "TestNew")})
        self.complete(checks, "first", "TestNew")
        with self.assertRaisesRegex(RuntimeError, "second"):
            checks.finish()

    def test_nested_skip_cannot_hide_behind_passing_parent(self):
        checks = Results({("p", "TestBill")})
        checks.record(
            {"Action": "skip", "Package": "p", "Test": "TestBill/shared/denied"}
        )
        self.complete(checks, "p", "TestBill")
        with self.assertRaisesRegex(RuntimeError, "shared/denied"):
            checks.finish()

    def test_missing_and_failed_children_rejected(self):
        for action in ("run", "fail"):
            checks = Results({("p", "TestBill")})
            checks.record({"Action": action, "Package": "p", "Test": "TestBill/new"})
            self.complete(checks, "p", "TestBill")
            with self.assertRaisesRegex(RuntimeError, "TestBill/new"):
                checks.finish()

    def test_empty_selection_and_no_run_rejected(self):
        with self.assertRaises(RuntimeError):
            Results(set()).finish()
        checks = Results({("p", "TestX")})
        checks.record({"Action": "pass", "Package": "p", "Test": "TestX"})
        with self.assertRaises(RuntimeError):
            checks.finish()

    def test_complete(self):
        checks = Results({("p", "TestNew")})
        for name in ["TestNew", "TestNew/sub"]:
            self.complete(checks, "p", name)
        checks.finish()

    def test_new_packages_get_a_shard(self):
        self.assertIn(bucket("internal/new"), ["services", "owners"])
        self.assertEqual(bucket("internal/app/httpapi"), "http")

    def test_http_partition_covers_each_test_once(self):
        tests = {f"TestIntegration{i}" for i in range(500)}
        shards = [http_partition(name, tests) for name in HTTP_SHARDS]
        self.assertTrue(all(shards))
        self.assertEqual(set.union(*shards), tests)
        self.assertEqual(sum(map(len, shards)), len(tests))

    def test_unknown_constraints_must_not_hide_tests(self):
        check_inventory({"allowed_test.go", "n_windows_test.go"}, {"allowed_test.go"})
        for file in ("new_build_tag_test.go", "example_darwin_test.go"):
            with self.assertRaisesRegex(RuntimeError, file):
                check_inventory({file}, set())

    def test_windows_tag_must_compile_on_windows(self):
        with self.assertRaisesRegex(RuntimeError, "new_windows_test"):
            check_inventory({"new_windows_test.go"}, set(), windows=True)
        check_inventory(
            {"other_test.go", "x_windows_test.go"}, {"x_windows_test.go"}, windows=True
        )

    def complete(self, checks, pkg, name):
        for action in ["run", "pass"]:
            checks.record({"Action": action, "Package": pkg, "Test": name})


if __name__ == "__main__":
    unittest.main()
