import io
import json
from pathlib import Path
import tempfile
import unittest

from go_shard import balanced_packages, merge_coverage, verify_inventory
from test_report import MODULE


class GoShardTest(unittest.TestCase):
    def test_package_bins_cover_the_inventory_in_any_input_order(self):
        names = ["cmd/sessionbay", "internal/api", "internal/new", "internal/chat"]
        groups = balanced_packages(names)
        self.assertEqual(groups, balanced_packages(reversed(names)))
        self.assertCountEqual([package for group in groups for package in group],
                              [MODULE + name for name in names])

    def test_coverage_combines_hits_for_repeated_blocks(self):
        with tempfile.TemporaryDirectory() as directory:
            first, second, merged = [Path(directory) / name for name in ("a", "b", "merged")]
            first.write_text("mode: atomic\nexample.go:1.1,2.1 2 0\n")
            second.write_text("mode: atomic\nexample.go:1.1,2.1 2 3\nexample.go:3.1,4.1 1 4\n")
            merge_coverage(merged, [first, second])
            self.assertEqual(merged.read_text(), "mode: atomic\nexample.go:1.1,2.1 2 3\n"
                                                 "example.go:3.1,4.1 1 4\n")
            second.write_text("mode: set\n")
            with self.assertRaisesRegex(ValueError, "atomic coverage"):
                merge_coverage(merged, [first, second])

    def test_package_without_tests_counts_but_build_failure_does_not(self):
        package = MODULE + "internal/testsupport"
        skip = json.dumps({"Package": package, "Action": "skip"})
        verify_inventory(io.StringIO(skip), {package}, set())
        failure = json.dumps({"ImportPath": package, "Action": "build-fail"})
        with self.assertRaisesRegex(ValueError, "package inventory"):
            verify_inventory(io.StringIO(failure), {package}, set())

    def test_inventory_checks_missing_packages_and_top_level_tests(self):
        package = MODULE + "internal/supervisor"
        events = [
            {"Package": package, "Action": "pass", "Test": "TestA/subtest"},
            {"Package": package, "Action": "pass", "Test": "TestA"},
            {"Package": package, "Action": "skip", "Test": "TestB"},
            {"Package": package, "Action": "pass"},
        ]
        raw = "\n".join(map(json.dumps, events))
        verify_inventory(io.StringIO(raw), {package}, {"TestA", "TestB"})
        with self.assertRaisesRegex(ValueError, "package inventory"):
            verify_inventory(io.StringIO(raw), {package, MODULE + "missing"}, set())
        with self.assertRaisesRegex(ValueError, "test inventory"):
            verify_inventory(io.StringIO(raw), {package}, {"TestA", "TestB", "TestC"})


if __name__ == "__main__":
    unittest.main()
