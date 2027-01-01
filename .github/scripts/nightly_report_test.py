import json
from pathlib import Path
import re
import unittest
from urllib.parse import unquote

from nightly_report import TARGETS, report

REPO = "owner/project"
BOT = {"login": "github-actions[bot]", "type": "Bot"}
TIMEOUT = "The job has exceeded the maximum execution time of 45m0s"
WORKFLOWS = Path(__file__).resolve().parents[1] / "workflows"
CI, RELEASE, AGENTS = (
    ".github/workflows/ci.yml",
    ".github/workflows/nightly-release.yml",
    ".github/workflows/newest-agents.yml",
)


def job(name, conclusion, steps=(), number=None):
    return {"name": name, "conclusion": conclusion, "number": number, "steps": [{"name": n, "conclusion": c} for n, c in steps]}


class FakeGitHub:
    """The few endpoints that the report uses."""

    def __init__(self):
        self.runs, self.jobs, self.notes, self.issues, self.comments = {}, {}, {}, [], []
        self.writes = []

    def add_run(self, run_id, path=CI, conclusion="failure", jobs=(), **fields):
        self.runs[run_id] = {
            "id": run_id,
            "path": path,
            "event": "schedule",
            "status": "completed",
            "conclusion": conclusion,
            "head_branch": "develop",
            "head_sha": f"sha{run_id}",
            "head_repository": {"full_name": REPO},
            "html_url": f"https://example.test/runs/{run_id}",
            "run_started_at": "2027-01-02T00:37:12Z",
            **fields,
        }
        self.jobs[run_id] = []
        for index, one in enumerate(jobs):
            job_id = run_id * 100 + index
            self.jobs[run_id].append({**one, "id": job_id})

    def add_issue(self, body, user=BOT, state="open", **fields):
        number = len(self.issues) + 1
        self.issues.append({"number": number, "body": body, "user": user, "state": state, "title": "t", **fields})
        return self.issues[-1]

    def __call__(self, method, path, body=None, paginate=False):
        path, _, query = path.partition("?")
        parts = path.split("/")
        assert parts[:3] == ["repos", "owner", "project"], path
        rest = parts[3:]
        if method != "GET":
            self.writes.append((method, path))
        if method == "GET" and rest[:2] == ["actions", "runs"] and len(rest) == 3:
            return self.runs[int(rest[2])]
        if method == "GET" and rest[:2] == ["actions", "runs"] and rest[3:] == ["jobs"]:
            assert paginate
            jobs = self.jobs[int(rest[2])]
            return [{"jobs": jobs[:2]}, {"jobs": jobs[2:]}]
        if method == "GET" and rest[:1] == ["check-runs"]:
            return [{"message": m} for m in self.notes.get(int(rest[1]), [])]
        if method == "GET" and rest == ["issues"]:
            assert paginate
            assert "creator=github-actions[bot]" in unquote(query), query
            assert "state=open" in query
            # GitHub filters by creator; the script must not rely on that alone.
            return [[i for i in self.issues if i["state"] == "open"]]
        if method == "POST" and rest == ["issues"]:
            return self.add_issue(body["body"], title=body["title"])
        if method == "PATCH" and rest[:1] == ["issues"]:
            self.issues[int(rest[1]) - 1].update(body)
            return self.issues[int(rest[1]) - 1]
        if method == "POST" and rest[:1] == ["issues"] and rest[2:] == ["comments"]:
            self.comments.append((int(rest[1]), body["body"]))
            return {}
        raise AssertionError(f"unexpected {method} {path}")


class NightlyReportTest(unittest.TestCase):
    def setUp(self):
        self.github = FakeGitHub()

    def failing(self, run_id, *names, **fields):
        self.github.add_run(run_id, jobs=[job(n, "failure", [("Set up", "success"), ("go test", "failure")]) for n in names], **fields)
        return report(self.github, REPO, run_id)

    def passing(self, run_id, **fields):
        self.github.add_run(run_id, conclusion="success", jobs=[job("ci", "success")], **fields)
        return report(self.github, REPO, run_id)

    def open_issues(self):
        return [i for i in self.github.issues if i["state"] == "open"]

    def test_a_failure_opens_one_issue_with_only_the_allowed_facts(self):
        self.failing(1, "Lint / Go", "ci")
        (issue,) = self.open_issues()
        self.assertEqual(issue["title"], "The nightly of develop is failing")
        body = issue["body"]
        self.assertTrue(body.startswith("<!-- nightly-report:develop -->\n"))
        for fact in ("https://example.test/runs/1", "sha1", "2027-01-02", "`Lint / Go`", "`go test`"):
            self.assertIn(fact, body)
        self.assertNotIn("Set up", body)
        self.assertEqual(self.github.comments, [])

    def test_the_same_failure_updates_the_body_without_a_comment(self):
        self.failing(1, "Lint / Go", "ci")
        self.failing(2, "ci", "Lint / Go")
        (issue,) = self.open_issues()
        self.assertIn("runs/2", issue["body"])
        self.assertNotIn("runs/1", issue["body"])
        self.assertEqual(self.github.comments, [])

    def test_other_failed_jobs_are_said_in_a_comment(self):
        self.failing(1, "Lint / Go", "ci")
        self.failing(2, "Test / Web", "ci")
        (issue,) = self.open_issues()
        ((number, comment),) = self.github.comments
        self.assertEqual(number, issue["number"])
        self.assertIn("`Test / Web`", comment)
        self.assertIn("runs/2", comment)
        self.failing(3, "Test / Web", "ci")
        self.assertEqual(len(self.github.comments), 1)

    def test_passing_again_comments_and_closes(self):
        self.failing(1, "ci")
        self.passing(2)
        self.assertEqual(self.open_issues(), [])
        ((_, comment),) = self.github.comments
        self.assertIn("runs/2", comment)
        self.assertEqual(self.github.issues[0]["state_reason"], "completed")

    def test_passing_without_an_issue_writes_nothing(self):
        self.passing(1)
        self.assertEqual(self.github.writes, [])

    def test_a_failure_after_a_closed_issue_opens_a_new_one(self):
        self.failing(1, "ci")
        self.passing(2)
        self.failing(3, "ci")
        self.assertEqual(len(self.github.issues), 2)
        self.assertEqual(len(self.open_issues()), 1)

    def test_each_target_has_its_own_issue(self):
        self.failing(1, "ci")
        self.failing(2, "Newest agents", path=AGENTS)
        self.assertEqual(
            [i["title"] for i in self.open_issues()],
            ["The nightly of develop is failing", "The newest Claude Code and Codex nightly is failing"],
        )
        self.passing(3)
        self.assertEqual([i["title"] for i in self.open_issues()], ["The newest Claude Code and Codex nightly is failing"])

    def test_issues_of_others_are_never_taken(self):
        marker = "<!-- nightly-report:develop -->\n"
        stranger = self.github.add_issue(marker, user={"login": "stranger", "type": "User"})
        imposter = self.github.add_issue(marker, user={"login": "github-actions[bot]", "type": "User"})
        quoted = self.github.add_issue("See " + marker)
        pull = self.github.add_issue(marker, pull_request={})
        empty = self.github.add_issue(None)
        before = json.dumps(self.github.issues)
        self.passing(1)
        self.assertEqual(json.dumps(self.github.issues), before)
        self.failing(2, "ci")
        self.assertEqual(len(self.github.issues), 6)
        for other in (stranger, imposter, pull):
            self.assertEqual(other["body"], marker)
        self.assertEqual(quoted["body"], "See " + marker)
        self.assertIsNone(empty["body"])
        self.assertEqual(self.github.comments, [])

    def test_runs_that_are_no_nightly_are_left_alone(self):
        others = [
            {"event": "pull_request"},
            {"event": "push"},
            {"event": "workflow_dispatch"},
            {"head_branch": "feature"},
            {"head_repository": {"full_name": "fork/project"}},
            {"head_repository": None},
            {"path": ".github/workflows/pages.yml"},
            {"path": AGENTS, "event": "workflow_dispatch"},
        ]
        for number, fields in enumerate(others, 1):
            with self.subTest(fields=fields):
                self.failing(number, "ci", **fields)
        self.assertEqual(self.github.writes, [])

    def test_a_cancelled_nightly_changes_nothing(self):
        # Cancelling a run leaves the gate job, which runs in any case, as failed.
        self.failing(1, "ci")
        self.github.add_run(2, conclusion="cancelled", jobs=[job("Test / Web", "cancelled"), job("ci", "failure")])
        self.github.notes[200] = ["The run was canceled by @someone."]
        writes = len(self.github.writes)
        report(self.github, REPO, 2)
        self.assertEqual(len(self.github.writes), writes)

    def test_a_job_over_its_time_counts_in_a_cancelled_run(self):
        self.github.add_run(
            1,
            path=AGENTS,
            conclusion="cancelled",
            jobs=[job("Newest agents", "cancelled", [("Their options", "cancelled"), ("Summary", "skipped")])],
        )
        self.github.notes[100] = [TIMEOUT, "The operation was canceled."]
        report(self.github, REPO, 1)
        (issue,) = self.open_issues()
        self.assertIn("`Newest agents` (over its time limit)", issue["body"])
        self.assertIn("`Their options`", issue["body"])
        self.assertNotIn("Summary", issue["body"])

    def test_a_cancelled_job_counts_in_a_failed_run(self):
        self.github.add_run(1, jobs=[job("E2E / phone", "cancelled"), job("ci", "failure"), job("Build", "success")])
        report(self.github, REPO, 1)
        body = self.open_issues()[0]["body"]
        self.assertIn("`E2E / phone`", body)
        self.assertNotIn("Build", body)

    def test_a_run_that_started_no_job_is_a_failure(self):
        self.github.add_run(1, conclusion="startup_failure", jobs=[])
        report(self.github, REPO, 1)
        self.assertIn("No job failed by name", self.open_issues()[0]["body"])

    def test_names_cannot_leave_their_code_span(self):
        self.failing(1, "a`b @someone\nc <!-- d " + "x" * 300)
        body = self.open_issues()[0]["body"]
        (line,) = [line for line in body.splitlines() if line.startswith("- `a")]
        self.assertEqual(line.count("`"), 2)
        self.assertLess(len(line), 200)


class ReleaseNightlyTest(unittest.TestCase):
    def setUp(self):
        self.github = FakeGitHub()

    def child(self, run_id, conclusion, jobs, **fields):
        self.github.add_run(run_id, conclusion=conclusion, jobs=jobs, event="workflow_dispatch", head_branch="release", **fields)

    def wrapper(self, run_id, conclusion, child=None, **fields):
        jobs = [job("Start CI on release", "success")]
        if child is not None:
            jobs.append(job(f"CI on release, run {child}", conclusion))
        self.github.add_run(run_id, path=RELEASE, conclusion=conclusion, jobs=jobs, **fields)

    def open_issues(self):
        return [i for i in self.github.issues if i["state"] == "open"]

    def test_the_run_on_release_is_what_is_reported(self):
        self.child(7, "failure", [job("Install / Linux", "failure"), job("ci", "failure")])
        self.wrapper(1, "failure", child=7)
        report(self.github, REPO, 1)
        (issue,) = self.open_issues()
        self.assertEqual(issue["title"], "The nightly of release is failing")
        for fact in ("runs/7", "sha7", "`Install / Linux`"):
            self.assertIn(fact, issue["body"])
        self.assertNotIn("CI on release, run", issue["body"])

    def test_it_closes_when_the_run_on_release_passes(self):
        self.child(7, "failure", [job("ci", "failure")])
        self.wrapper(1, "failure", child=7)
        report(self.github, REPO, 1)
        self.child(8, "success", [job("ci", "success")])
        self.wrapper(2, "success", child=8, event="workflow_dispatch")
        report(self.github, REPO, 2)
        self.assertEqual(self.open_issues(), [])

    def test_a_cancelled_run_on_release_changes_nothing(self):
        self.child(7, "cancelled", [job("ci", "failure")])
        self.wrapper(1, "failure", child=7)
        report(self.github, REPO, 1)
        self.assertEqual(self.github.writes, [])

    def test_a_cancelled_wrapper_changes_nothing(self):
        self.child(7, "failure", [job("ci", "failure")])
        self.wrapper(1, "cancelled", child=7)
        report(self.github, REPO, 1)
        self.assertEqual(self.github.writes, [])

    def test_a_dispatch_that_failed_is_reported(self):
        self.github.add_run(
            1,
            path=RELEASE,
            jobs=[job("Start CI on release", "failure", [("Start", "failure")]), job("CI on release, run ", "skipped")],
        )
        report(self.github, REPO, 1)
        (issue,) = self.open_issues()
        self.assertIn("runs/1", issue["body"])
        self.assertIn("`Start CI on release`", issue["body"])

    def test_a_run_that_did_not_end_in_time_is_reported(self):
        self.child(7, None, [], status="in_progress")
        self.wrapper(1, "cancelled", child=7)
        self.github.notes[101] = [TIMEOUT]
        report(self.github, REPO, 1)
        (issue,) = self.open_issues()
        self.assertIn("runs/1", issue["body"])
        self.assertIn("over its time limit", issue["body"])

    def test_only_a_run_of_ci_on_release_is_believed(self):
        self.github.add_run(7, conclusion="success", jobs=[])
        self.wrapper(1, "success", child=7)
        with self.assertRaises(ValueError):
            report(self.github, REPO, 1)
        self.wrapper(2, "success")
        with self.assertRaises(ValueError):
            report(self.github, REPO, 2)
        self.assertEqual(self.github.writes, [])


class WorkflowsTest(unittest.TestCase):
    def test_the_report_listens_to_every_target_by_its_name(self):
        listened = re.search(r"workflows: \[(.*)\]", (WORKFLOWS / "nightly-report.yml").read_text())[1]
        names = []
        for path in TARGETS:
            text = (WORKFLOWS / Path(path).name).read_text()
            names.append(re.search(r"^name: (.*)$", text, re.M)[1])
        self.assertEqual(sorted(name.strip() for name in listened.split(",")), sorted(names))

    def test_the_job_that_carries_the_run_number_is_named_as_read(self):
        text = (WORKFLOWS / "nightly-release.yml").read_text()
        self.assertIn("name: CI on release, run ${{ needs.start.outputs.run }}\n", text)


if __name__ == "__main__":
    unittest.main()
