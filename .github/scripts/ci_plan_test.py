import json
from pathlib import Path
import re
import subprocess
import tempfile
import unittest

from ci_plan import changed_paths, gate, plan

CI = (Path(__file__).resolve().parents[1] / "workflows" / "ci.yml").read_text()
LINUX = {"name": "Linux", "system": "linux", "runner": "ubuntu-24.04"}
APPLE = {"name": "macOS Apple", "system": "macos", "runner": "macos-15"}
INTEL = {"name": "macOS Intel", "system": "macos", "runner": "macos-15-intel"}
TO_DEVELOP = ("push", "refs/heads/develop")
PULL = ("pull_request", "refs/pull/1/merge")


class PlanTest(unittest.TestCase):
    def everything(self, result):
        self.assertTrue(result["full"])
        self.assertTrue(result["macos"])
        self.assertEqual(result["install"], [LINUX, APPLE, INTEL])
        self.assertEqual(result["browsers"], ["ubuntu-22.04", "ubuntu-22.04-arm", "macos-15", "macos-15-intel"])
        self.assertEqual(result["release"], ["ubuntu-24.04", "macos-15"])
        self.assertEqual(result["skippable"], [])

    def test_nightlies_runs_by_hand_and_tags_run_everything(self):
        for event, ref in (
            ("schedule", "refs/heads/develop"),
            ("workflow_dispatch", "refs/heads/release"),
            ("push", "refs/tags/v1.2.0"),
            ("merge_group", "refs/heads/x"),
        ):
            with self.subTest(event=event, ref=ref):
                self.everything(plan(event, ref, ["web/src/App.tsx"]))

    def test_a_pull_request_and_a_push_to_develop_leave_out_the_slow_macs(self):
        for event, ref in (PULL, TO_DEVELOP):
            with self.subTest(event=event):
                result = plan(event, ref, ["internal/chat/chat.go", "web/src/App.tsx"])
                self.assertFalse(result["full"])
                self.assertTrue(result["macos"])
                self.assertEqual(result["install"], [LINUX, APPLE])
                self.assertEqual(result["browsers"], ["ubuntu-22.04", "ubuntu-22.04-arm", "macos-15"])
                self.assertEqual(result["release"], ["ubuntu-24.04"])
                self.assertEqual(result["skippable"], ["build-again"])

    def test_a_pull_request_of_pages_alone_leaves_out_go_and_install_on_macos(self):
        pages = ["web/src/App.tsx", "docs/features.md", "site/index.html", "README.md", "CHANGELOG.md"]
        result = plan(*PULL, pages)
        self.assertFalse(result["macos"])
        self.assertEqual(result["install"], [LINUX])
        self.assertEqual(result["skippable"], ["build-again", "test-go-macos"])

    def test_any_other_file_keeps_the_macs(self):
        for path in (
            "go.mod",
            "Makefile",
            "install.sh",
            ".github/workflows/ci.yml",
            "internal/webui/README.md",
            "website/x",
            "web",
            "docs.go",
            "test/README.md",
        ):
            with self.subTest(path=path):
                self.assertTrue(plan(*PULL, ["web/src/App.tsx", path])["macos"])

    def test_without_the_changed_files_a_pull_request_keeps_the_macs(self):
        for paths in (None, []):
            with self.subTest(paths=paths):
                self.assertTrue(plan(*PULL, paths)["macos"])

    def test_a_push_to_develop_never_goes_by_the_paths(self):
        self.assertTrue(plan(*TO_DEVELOP, ["docs/features.md"])["macos"])


class ChangedPathsTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.repo = Path(scratch.name)
        self.git("init", "-q", "-b", "main")
        self.commit("internal/a.go", "one")

    def git(self, *args):
        command = ["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@example.invalid", *args]
        subprocess.run(command, check=True, capture_output=True)

    def commit(self, path, text):
        (self.repo / path).parent.mkdir(parents=True, exist_ok=True)
        (self.repo / path).write_text(text)
        self.git("add", "-A")
        self.git("commit", "-qm", path)

    def test_a_merge_commit_has_what_the_branch_brings(self):
        self.git("switch", "-qc", "topic")
        (self.repo / "docs").mkdir()
        self.git("mv", "internal/a.go", "docs/a b\u00e9.md")
        self.git("commit", "-qm", "moved")
        self.git("switch", "-q", "main")
        self.commit("cmd/other.go", "two")
        self.git("merge", "-q", "--no-ff", "-m", "merge", "topic")
        # The old name counts too: a file that leaves the code changes the code.
        self.assertEqual(changed_paths(self.repo), ["docs/a b\u00e9.md", "internal/a.go"])

    def test_without_a_merge_commit_it_is_unclear(self):
        self.commit("docs/b.md", "two")
        self.assertIsNone(changed_paths(self.repo))

    def test_without_a_repository_it_is_unclear(self):
        with tempfile.TemporaryDirectory() as empty:
            self.assertIsNone(changed_paths(Path(empty)))


class GateTest(unittest.TestCase):
    def needs(self, skippable="[]", **results):
        needs = {"plan": {"result": "success", "outputs": {"skippable": skippable}}}
        for job, result in {"build-again": "success", "test-go-macos": "success", **results}.items():
            needs[job.replace("_", "-")] = {"result": result, "outputs": {}}
        return needs

    def test_all_success_passes(self):
        self.assertEqual(gate(self.needs()), [])

    def test_only_what_the_plan_allows_may_be_skipped(self):
        allowed = json.dumps(["build-again"])
        self.assertEqual(gate(self.needs(allowed, build_again="skipped")), [])
        self.assertEqual(gate(self.needs(allowed, test_go_macos="skipped")), ["test-go-macos: skipped"])
        self.assertEqual(gate(self.needs(build_again="skipped")), ["build-again: skipped"])

    def test_what_may_be_skipped_may_not_fail(self):
        for result in ("failure", "cancelled"):
            with self.subTest(result=result):
                self.assertEqual(gate(self.needs('["build-again"]', build_again=result)), [f"build-again: {result}"])

    def test_a_failed_plan_fails(self):
        for result in ("failure", "cancelled", "skipped"):
            with self.subTest(result=result):
                needs = self.needs('["plan", "build-again"]')
                needs["plan"]["result"] = result
                self.assertIn(f"plan: {result}", gate(needs))

    def test_no_plan_fails(self):
        self.assertTrue(gate({"build": {"result": "success"}}))
        self.assertTrue(gate({}))


class WorkflowTest(unittest.TestCase):
    """What ci.yml has to do with the plan."""

    def setUp(self):
        body = CI.split("\njobs:\n", 1)[1]
        parts = re.split(r"^  ([a-z0-9-]+):\n", body, flags=re.M)
        self.jobs = dict(zip(parts[1::2], parts[2::2]))

    def needs(self, job):
        match = re.search(r"^    needs:(?: \[(.*)\]| (\S+)$|\n((?:      - \S+\n)+))", self.jobs[job], re.M)
        if not match:
            return []
        if match[3]:
            return [line.strip()[2:] for line in match[3].splitlines()]
        return [name.strip() for name in (match[1] or match[2]).split(",")]

    def test_the_gate_waits_for_every_job(self):
        self.assertEqual(sorted(self.needs("ci")), sorted(job for job in self.jobs if job != "ci"))

    def test_what_may_be_skipped_is_what_the_plan_can_skip(self):
        skipped = sorted(job for job, text in self.jobs.items() if re.search(r"^    if: needs\.plan\.outputs\.", text, re.M))
        self.assertEqual(skipped, plan(*PULL, ["web/a"])["skippable"])
        for job in skipped:
            self.assertIn("plan", self.needs(job))

    def test_a_job_after_one_that_may_be_skipped_says_when_it_runs(self):
        may = set(plan(*PULL, ["web/a"])["skippable"])
        for job in self.jobs:
            if job != "ci" and may & set(self.needs(job)):
                with self.subTest(job=job):
                    self.assertIn("\n    if: ${{ !failure() && !cancelled() }}\n", self.jobs[job])

    def test_every_output_that_is_read_is_one_of_the_plan(self):
        read = set(re.findall(r"needs\.plan\.outputs\.([a-z]+)", CI))
        declared = set(re.findall(r"^      ([a-z]+): \$\{\{ steps\.plan\.outputs\.\1 \}\}$", self.jobs["plan"], re.M))
        self.assertEqual(declared, set(plan(*PULL, None)))
        self.assertLessEqual(read, declared)


if __name__ == "__main__":
    unittest.main()
