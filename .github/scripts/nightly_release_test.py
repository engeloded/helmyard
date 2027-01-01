import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock

from gh_api import ApiError, gh_api
from nightly_release import start, wait

REPO = "owner/project"


class Clock:
    def __init__(self):
        self.now = 0

    def __call__(self):
        return self.now

    def sleep(self, seconds):
        self.now += seconds


class NightlyReleaseTest(unittest.TestCase):
    def setUp(self):
        self.clock = Clock()
        self.calls = []

    def api(self, *answers):
        left = list(answers)

        def call(method, path, body=None, paginate=False):
            self.calls.append((method, path, body))
            answer = left.pop(0) if len(left) > 1 else left[0]
            if isinstance(answer, Exception):
                raise answer
            return answer

        return call

    def wait(self, *answers):
        return wait(self.api(*answers), REPO, "7", sleep=self.clock.sleep, clock=self.clock, limit=3600)

    def test_start_dispatches_ci_on_release_and_keeps_the_run_number(self):
        with tempfile.TemporaryDirectory() as scratch:
            output = Path(scratch) / "output"
            start(self.api({"workflow_run_id": 7, "html_url": "https://example.test/runs/7"}), REPO, output)
            self.assertEqual(output.read_text(), "run=7\n")
        self.assertEqual(
            self.calls,
            [("POST", "repos/owner/project/actions/workflows/ci.yml/dispatches", {"ref": "release", "return_run_details": True})],
        )

    def test_start_fails_without_a_run_number(self):
        for answer in (None, {}, {"workflow_run_id": "7\nother=1"}):
            with self.subTest(answer=answer), tempfile.TemporaryDirectory() as scratch:
                with self.assertRaises(ValueError):
                    start(self.api(answer), REPO, Path(scratch) / "output")
                self.assertFalse((Path(scratch) / "output").exists())

    def test_wait_ends_as_the_run_does(self):
        running = {"status": "in_progress", "conclusion": None}
        self.assertTrue(self.wait(running, {"status": "queued"}, {"status": "completed", "conclusion": "success"}))
        self.assertEqual(self.calls[0][:2], ("GET", "repos/owner/project/actions/runs/7"))
        self.assertEqual(len(self.calls), 3)
        for conclusion in ("failure", "cancelled", "timed_out"):
            with self.subTest(conclusion=conclusion):
                self.assertFalse(self.wait({"status": "completed", "conclusion": conclusion}))

    def test_wait_outlives_a_few_failed_questions(self):
        errors = [ApiError("502")] * 5
        self.assertTrue(self.wait(*errors, {"status": "completed", "conclusion": "success"}))

    def test_wait_gives_up_when_github_stays_away(self):
        with self.assertRaises(ApiError):
            self.wait(ApiError("502"))
        self.assertLessEqual(len(self.calls), 20)

    def test_wait_gives_up_after_its_limit(self):
        self.assertFalse(self.wait({"status": "in_progress"}))
        self.assertGreaterEqual(self.clock.now, 3600)
        self.assertLess(self.clock.now, 3700)

    def test_wait_takes_only_a_number(self):
        with self.assertRaises(ValueError):
            wait(self.api({}), REPO, "", sleep=self.clock.sleep, clock=self.clock, limit=1)
        self.assertEqual(self.calls, [])


class GhApiTest(unittest.TestCase):
    def run_gh(self, returncode=0, stdout="", stderr=""):
        done = subprocess.CompletedProcess([], returncode, stdout, stderr)
        return mock.patch("gh_api.subprocess.run", return_value=done)

    def test_it_sends_the_body_on_standard_input(self):
        with self.run_gh(stdout='{"a": 1}') as run:
            self.assertEqual(gh_api("POST", "repos/x/y/issues", {"title": "@x $(y)"}), {"a": 1})
        self.assertEqual(run.call_args.args[0], ["gh", "api", "--method", "POST", "repos/x/y/issues", "--input", "-"])
        self.assertEqual(json.loads(run.call_args.kwargs["input"]), {"title": "@x $(y)"})

    def test_it_asks_for_all_pages(self):
        with self.run_gh(stdout="[[1], [2]]") as run:
            self.assertEqual(gh_api("GET", "repos/x/y/issues", paginate=True), [[1], [2]])
        self.assertIn("--paginate", run.call_args.args[0])
        self.assertIn("--slurp", run.call_args.args[0])

    def test_an_empty_answer_is_none(self):
        with self.run_gh():
            self.assertIsNone(gh_api("PATCH", "repos/x/y/issues/1", {}))

    def test_a_refusal_is_an_error(self):
        with self.run_gh(returncode=1, stderr="HTTP 403"), self.assertRaisesRegex(ApiError, "HTTP 403"):
            gh_api("GET", "repos/x/y")

    def test_a_question_without_an_answer_is_an_error(self):
        with mock.patch("gh_api.subprocess.run", side_effect=subprocess.TimeoutExpired("gh", 120)):
            with self.assertRaises(ApiError):
                gh_api("GET", "repos/x/y")


if __name__ == "__main__":
    unittest.main()
