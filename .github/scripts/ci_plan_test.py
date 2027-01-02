import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest

from ci_plan import ORDINARY_PACKAGES, changed_paths, gate, plan, platform_code

ROOT = Path(__file__).resolve().parents[2]
CI = (ROOT / ".github" / "workflows" / "ci.yml").read_text()
LINUX = {"name": "Linux", "system": "linux", "runner": "ubuntu-24.04"}
APPLE = {"name": "macOS Apple", "system": "macos", "runner": "macos-15"}
INTEL = {"name": "macOS Intel", "system": "macos", "runner": "macos-15-intel"}
TO_DEVELOP = ("push", "refs/heads/develop")
PULL = ("pull_request", "refs/pull/1/merge")


# The areas whose faults may show only on a Mac, or only on an Intel Mac.
SENSITIVE = (
    "internal/chat/claude_output_darwin.go",
    "internal/hostload/hostload_linux_test.go",
    "internal/supervisor/shutdown_macos.go",
    "internal/tmux/server.go",
    "internal/api/terminal.go",
    "internal/api/restart_test.go",
    "internal/supervisor/launch.go",
    "internal/procfs/process.go",
    "internal/daemon/launches.go",
    "internal/recovery/recovery.go",
    "internal/envelope/envelope.go",
    "internal/harness/argv.go",
    "internal/store/schema.go",
    "internal/store/schema_names.go",
    "internal/store/store.go",
    "internal/store/kill.go",
    "internal/browser/chromium.go",
    "internal/api/browser_inspect.go",
    "internal/editor/editor.go",
    "internal/api/editor_setup_test.go",
    "internal/install/paths.go",
    "internal/update/record.go",
    "internal/api/update.go",
    "internal/service/service.go",
    "internal/tasks/tasks.go",
    "internal/servers/ssh.go",
    "cmd/sessionbay/serve.go",
    "cmd/sessionbay/serve.go",
    "packaging/release.sh",
    "packaging/sign-release.sh",
    "install.sh",
    ".github/workflows/ci.yml",
    ".github/expected-skips.txt",
    "Makefile",
    "go.mod",
    "go.sum",
    "web/package.json",
    "web/package-lock.json",
    "web/vite.config.ts",
    "tasks/requirements-macos.txt",
    "tasks/embed.go",
)
# Nobody has said what these are.
UNKNOWN = (
    "internal/newpackage/a.go",
    "internal/new.go",
    "anything",
    "LICENSE",
    ".golangci.yml",
    "test/lxc/run.sh",
    "web/tsconfig.json",
    "web/newfolder/a.ts",
    "website/x",
    "web",
    "docs.go",
)
ORDINARY = (
    "internal/api/chat.go",
    "internal/chat/claude.go",
    "internal/chat/testdata/one.jsonl",
    "internal/notifier/notifier.go",
    "internal/store/preferences.go",
    "internal/watcher/watcher_test.go",
    "test/newestagents/options_test.go",
    "tasks/sessionbay_tasks/cli.py",
    "tasks/sessionbay_tasks/cli.py",
    "tasks/tests/test_cli.py",
)
PAGE_FILES = ("web/src/App.tsx", "web/e2e/chat.e2e.spec.ts", "web/public/icon.svg", "docs/features.md", "site/index.html", "README.md", "CHANGELOG.md")


class PlanTest(unittest.TestCase):
    def everything(self, result):
        self.assertTrue(result["full"])
        self.assertTrue(result["macos"])
        self.assertEqual(result["install"], [LINUX, APPLE, INTEL])
        self.assertEqual(result["browsers"], ["ubuntu-22.04", "ubuntu-22.04-arm", "macos-15", "macos-15-intel"])
        self.assertEqual(result["release"], ["ubuntu-24.04", "macos-15"])
        self.assertEqual(result["skippable"], [])

    def without_the_slow_macs(self, result):
        self.assertFalse(result["full"])
        self.assertTrue(result["macos"])
        self.assertEqual(result["install"], [LINUX, APPLE])
        self.assertEqual(result["browsers"], ["ubuntu-22.04", "ubuntu-22.04-arm", "macos-15"])
        self.assertEqual(result["release"], ["ubuntu-24.04"])
        self.assertEqual(result["skippable"], ["build-again"])

    def test_nightlies_runs_by_hand_and_tags_run_everything(self):
        for event, ref in (
            ("schedule", "refs/heads/develop"),
            ("workflow_dispatch", "refs/heads/release"),
            ("push", "refs/tags/v1.2.0"),
            ("merge_group", "refs/heads/x"),
        ):
            with self.subTest(event=event, ref=ref):
                self.everything(plan(event, ref, ["web/src/App.tsx"]))

    def test_a_sensitive_file_runs_everything_beside_any_other(self):
        for path in SENSITIVE:
            for event in (PULL, TO_DEVELOP):
                with self.subTest(path=path, event=event[0]):
                    self.everything(plan(*event, ["web/src/App.tsx", "internal/api/chat.go", path]))

    def test_what_nobody_has_classified_runs_everything(self):
        for path in UNKNOWN:
            with self.subTest(path=path):
                self.everything(plan(*PULL, ["web/src/App.tsx", path]))

    def test_without_the_changed_files_everything_runs(self):
        for paths in (None, []):
            for event in (PULL, TO_DEVELOP):
                with self.subTest(paths=paths, event=event[0]):
                    self.everything(plan(*event, paths))

    def test_ordinary_code_leaves_out_the_slow_macs(self):
        for path in ORDINARY:
            for event in (PULL, TO_DEVELOP):
                with self.subTest(path=path, event=event[0]):
                    self.without_the_slow_macs(plan(*event, ["web/src/App.tsx", path]))

    def test_ordinary_code_that_depends_on_the_system_runs_everything(self):
        asked = []

        def platform(path):
            asked.append(path)
            return True

        self.everything(plan(*PULL, ["internal/chat/claude.go"], platform))
        self.assertEqual(asked, ["internal/chat/claude.go"])

    def test_a_pull_request_of_pages_alone_leaves_out_go_and_install_on_macos(self):
        result = plan(*PULL, list(PAGE_FILES))
        self.assertFalse(result["full"])
        self.assertFalse(result["macos"])
        self.assertEqual(result["install"], [LINUX])
        self.assertEqual(result["skippable"], ["build-again", "test-go-macos"])

    def test_a_push_to_develop_keeps_go_and_install_on_macos(self):
        self.without_the_slow_macs(plan(*TO_DEVELOP, list(PAGE_FILES)))

    def test_the_allowed_packages_exist(self):
        for name in ORDINARY_PACKAGES:
            with self.subTest(package=name):
                self.assertTrue((ROOT / "internal" / name).is_dir())


class GitTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.repo = Path(scratch.name)
        self.git("init", "-q", "-b", "main")
        self.commit("internal/a.go", "one")

    def git(self, *args):
        command = ["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@example.invalid", *args]
        return subprocess.run(command, check=True, capture_output=True, text=True).stdout.strip()

    def commit(self, path, text):
        (self.repo / path).parent.mkdir(parents=True, exist_ok=True)
        (self.repo / path).write_text(text)
        self.git("add", "-A")
        self.git("commit", "-qm", path)

    def merge_a_move(self):
        self.git("switch", "-qc", "topic")
        (self.repo / "docs").mkdir()
        self.git("mv", "internal/a.go", "docs/a b\u00e9.md")
        self.git("commit", "-qm", "moved")
        self.git("switch", "-q", "main")
        # Git takes the files of one folder that all move for a renamed folder: add this one elsewhere.
        self.commit("cmd/other.go", "two")
        before = self.git("rev-parse", "HEAD")
        self.git("merge", "-q", "--no-ff", "-m", "merge", "topic")
        return before

    def test_a_merge_commit_has_what_the_branch_brings(self):
        self.merge_a_move()
        # The old name counts too: a file that leaves the code changes the code.
        self.assertEqual(changed_paths(self.repo), ["docs/a b\u00e9.md", "internal/a.go"])

    def test_a_pull_request_without_a_merge_commit_is_unclear(self):
        self.commit("docs/b.md", "two")
        self.assertIsNone(changed_paths(self.repo))

    def test_a_push_has_what_it_brought_on_top_of_what_was_there(self):
        before = self.merge_a_move()
        self.assertEqual(changed_paths(self.repo, before), ["docs/a b\u00e9.md", "internal/a.go"])
        before = self.git("rev-parse", "HEAD")
        self.commit("docs/c.md", "three")
        self.assertEqual(changed_paths(self.repo, before), ["docs/c.md"])

    def test_a_push_of_more_than_one_commit_is_unclear(self):
        before = self.git("rev-parse", "HEAD")
        self.commit("internal/b.go", "two")
        self.commit("docs/c.md", "three")
        for old in (before, "", "0" * 40):
            with self.subTest(before=old):
                self.assertIsNone(changed_paths(self.repo, old))

    def test_without_a_repository_it_is_unclear(self):
        with tempfile.TemporaryDirectory() as empty:
            self.assertIsNone(changed_paths(Path(empty)))

    def test_code_for_one_system_is_seen_in_what_it_says(self):
        for text, depends in (
            ("package a\n", False),
            ("//go:build darwin\n\npackage a\n", True),
            ("// +build linux\n\npackage a\n", True),
            ('package a\n\nfunc f() bool { return runtime.GOOS == "darwin" }\n', True),
        ):
            with self.subTest(text=text):
                self.commit("internal/b.go", text)
                self.commit("internal/c.go", text)
                self.assertEqual(platform_code(self.repo, "internal/c.go"), depends)

    def test_what_a_change_takes_out_counts_too(self):
        self.commit("internal/b.go", "//go:build darwin\n\npackage a\n")
        self.commit("internal/b.go", "package a\n")
        self.assertTrue(platform_code(self.repo, "internal/b.go"))
        self.git("rm", "-q", "internal/b.go")
        self.git("commit", "-qm", "gone")
        self.assertFalse(platform_code(self.repo, "internal/b.go"))

    def test_a_file_that_cannot_be_read_counts(self):
        self.assertTrue(platform_code(self.repo, "internal/nowhere.go"))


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
        self.assertEqual(skipped, plan(*PULL, ["web/src/a"])["skippable"])
        for job in skipped:
            self.assertIn("plan", self.needs(job))

    def test_a_job_after_one_that_may_be_skipped_says_when_it_runs(self):
        may = set(plan(*PULL, ["web/src/a"])["skippable"])
        for job in self.jobs:
            if job != "ci" and may & set(self.needs(job)):
                with self.subTest(job=job):
                    self.assertIn("\n    if: ${{ !failure() && !cancelled() }}\n", self.jobs[job])

    def test_every_output_that_is_read_is_one_of_the_plan(self):
        read = set(re.findall(r"needs\.plan\.outputs\.([a-z]+)", CI))
        declared = set(re.findall(r"^      ([a-z]+): \$\{\{ steps\.plan\.outputs\.\1 \}\}$", self.jobs["plan"], re.M))
        self.assertEqual(declared, set(plan(*PULL, None)))
        self.assertLessEqual(read, declared)


class ScrollBurstTest(unittest.TestCase):
    """The burst of "Browser / visible scroll motion" stays out of the reduced run, and only of it."""

    def setUp(self):
        self.job = CI.split("\n  browser-motion:\n", 1)[1].split("\n  coverage-go:\n", 1)[0]
        step = self.job.split("- name: Compare displayed scroll motion with direct Chromium\n", 1)[1]
        script = step.split("        run: |\n", 1)[1].split("\n      - name:", 1)[0]
        self.check = "\n".join(line[10:] for line in script.splitlines() if "run-display.sh" not in line)

    def test_only_a_reduced_run_says_to_leave_it_out(self):
        self.assertIn("    needs: plan\n", self.job)
        # Of the whole job, so that the headless companion measures the same.
        setting = "      SESSIONBAY_INSPECTOR_BURST: ${{ needs.plan.outputs.full == 'false' && 'skip' || 'run' }}\n"
        self.assertIn("\n    env:\n" + "      # ", self.job)
        self.assertIn(setting, self.job.split("    steps:\n", 1)[0])
        # No step sets it otherwise.
        self.assertEqual(len(re.findall(r"^ +SESSIONBAY_INSPECTOR_BURST:", self.job, re.M)), 1)
        spec = (ROOT / "test" / "browser" / "inspector" / "responsiveness.spec.ts").read_text()
        self.assertIn("scenario !== 'iframe-burst' || process.env.SESSIONBAY_INSPECTOR_BURST !== 'skip'", spec)
        self.assertIn("for (const scenario of measured)", spec)

    def test_only_a_reduced_run_leaves_x86_out(self):
        self.assertIn("""        runner: ${{ fromJSON(needs.plan.outputs.full == 'false' && '["ubuntu-22.04-arm"]' """
                      """|| '["ubuntu-22.04-arm", "ubuntu-22.04"]') }}\n""", self.job)
        self.assertIn("    runs-on: ${{ matrix.runner }}\n", self.job)

    def missing(self, burst, *written):
        with tempfile.TemporaryDirectory() as results:
            for name in written:
                (Path(results) / f"{name}-scroll-motion.json").write_text("{}")
            env = {"PATH": os.environ["PATH"], "SESSIONBAY_INSPECTOR_RESULTS": results}
            if burst is not None:
                env["SESSIONBAY_INSPECTOR_BURST"] = burst
            done = subprocess.run(["bash", "-eo", "pipefail", "-c", self.check], env=env, check=False)
            return done.returncode != 0

    def test_the_step_asks_for_a_result_of_each_scenario_that_ran(self):
        all_three = ("ordinary", "iframe-churn", "iframe-burst")
        for burst in ("run", "skip", "", "anything", None):
            with self.subTest(burst=burst):
                self.assertFalse(self.missing(burst, *all_three))
                for name in ("ordinary", "iframe-churn"):
                    self.assertTrue(self.missing(burst, *(one for one in all_three if one != name)))
                # Only "skip" leaves the burst out: anything else fails towards running more.
                self.assertEqual(self.missing(burst, "ordinary", "iframe-churn"), burst != "skip")


if __name__ == "__main__":
    unittest.main()
