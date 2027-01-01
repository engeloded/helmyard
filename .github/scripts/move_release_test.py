import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).with_name("move_release.sh")
COMMIT = "0123456789abcdef0123456789abcdef01234567"
# Stands in for gh: answers from answers.json and keeps what it was asked.
GH = """
import json, sys
from pathlib import Path
here = Path(__file__).parent
args = sys.argv[1:]
with (here / "calls").open("a") as calls:
    calls.write(json.dumps(args) + "\\n")
answers = json.loads((here / "answers.json").read_text())
path = next(a for a in args if a.startswith("repos/owner/project/"))[len("repos/owner/project/"):]
if "PATCH" in args:
    sys.exit(0 if answers["movable"] else "HTTP 422: refusing to allow a GitHub App to update a workflow")
if path == "releases/latest":
    print(answers["latest"])
elif path == "commits/tags/v1.2.0":
    print(answers["commit"])
elif path == "compare/release..." + answers["commit"]:
    print(answers["status"])
else:
    sys.exit("HTTP 404")
"""


class MoveReleaseTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.folder = Path(scratch.name)
        gh = self.folder / "gh"
        gh.write_text(f"#!{sys.executable}\n{GH}")
        gh.chmod(0o755)

    def move(self, tag="v1.2.0", **answers):
        answers = {"latest": "v1.2.0", "commit": COMMIT, "status": "ahead", "movable": True, **answers}
        (self.folder / "answers.json").write_text(json.dumps(answers))
        (self.folder / "calls").write_text("")
        return subprocess.run(
            ["bash", str(SCRIPT), tag],
            env={"PATH": f"{self.folder}{os.pathsep}{os.environ['PATH']}", "GH_REPO": "owner/project"},
            capture_output=True,
            text=True,
            check=False,
            timeout=30,
        )

    def moves(self):
        calls = [json.loads(line) for line in (self.folder / "calls").read_text().splitlines()]
        return [call for call in calls if "PATCH" in call]

    def test_the_latest_release_moves_the_branch_without_force(self):
        done = self.move()
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        (call,) = self.moves()
        self.assertIn("repos/owner/project/git/refs/heads/release", call)
        self.assertIn(f"sha={COMMIT}", call)
        self.assertIn("force=false", call)
        self.assertNotIn("force=true", call)

    def test_an_older_release_leaves_the_branch(self):
        done = self.move(latest="v1.3.0")
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        self.assertEqual(self.moves(), [])

    def test_a_branch_that_is_there_stays(self):
        done = self.move(status="identical")
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        self.assertEqual(self.moves(), [])

    def test_no_fast_forward_fails_loudly(self):
        for status in ("diverged", "behind"):
            with self.subTest(status=status):
                done = self.move(status=status)
                self.assertEqual(done.returncode, 1)
                self.assertIn("::error::", done.stdout)
                self.assertIn(status, done.stdout)
                self.assertEqual(self.moves(), [])

    def test_a_refusal_says_how_to_move_it_by_hand(self):
        done = self.move(movable=False)
        self.assertEqual(done.returncode, 1)
        self.assertIn(f"git push origin {COMMIT}:refs/heads/release", done.stdout)

    def test_only_a_release_tag_is_taken(self):
        for tag in ("v1.2.0-rc.1", "v1.2", "develop", "v1.2.0;x", ""):
            with self.subTest(tag=tag):
                done = self.move(tag=tag)
                self.assertEqual(done.returncode, 1)
                self.assertEqual((self.folder / "calls").read_text(), "")

    def test_a_question_that_github_refuses_fails(self):
        done = self.move(tag="v1.4.0", latest="v1.4.0")
        self.assertNotEqual(done.returncode, 0)
        self.assertEqual(self.moves(), [])


if __name__ == "__main__":
    unittest.main()
