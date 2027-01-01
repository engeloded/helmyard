---
name: fix-failing-ci
description: Finds out why a check of this repository failed on GitHub and fixes the cause, in the change, a flaky test or the machine, without re-running until it is green. Use when ci, E2E, a macOS or Linux Go job, coverage, lint or a nightly is red, when a test is flaky or fails only in CI, and before anybody re-runs a job.
---

# Fix failing CI

Running it again until it is green hides bugs: some of the "flaky" tests here had found a real one.

## 1. Find the job that really failed

```sh
gh pr checks N --json name,bucket,link --jq '.[] | select(.bucket == "fail") | [.name, .link] | @tsv'      # the newest commit of a pull request
gh run view RUN --json jobs --jq '.jobs[] | select(.conclusion == "failure") | [.databaseId, .name] | @tsv'  # any run: develop, a nightly, an older commit
```

"No checks reported" is not green: the run still waits, often behind the one before it (`gh run list --branch BRANCH`), or the pull
request has a conflict. `gh pr checks --watch` ends at once then, so start it when the checks are there.

`ci` and `E2E / Report` are red only because another job is; look at them last. `Go coverage` can be red by itself. The check
`CodeQL` is not part of `ci`: for that one use the skill `fix-security-alerts`.

Read the log of the **job** (JOB is the number at the end of its link). `gh run view --log-failed` has nothing until the whole run ended, and
without the flag `gh api` may write an empty file:

```sh
scripts/dev.sh tmp ci      # prints a folder, FOLDER below: write its whole path in each command
gh api --allow-escape-sequences 'repos/{owner}/{repo}/actions/jobs/JOB/logs' >FOLDER/job.log
grep -nE -B3 -- '--- FAIL|_test\.go:[0-9]+:|npm error|##\[error\]|panic:|DATA RACE|✘|Error:' FOLDER/job.log | head -60
```

Take the **first** failure; later ones often follow from it. For a browser test get its trace, which is kept for 3 days:

```sh
gh run download RUN -n e2e-blob-desktop-3-of-12-attempt-1 -D FOLDER/blob      # names: gh api 'repos/{owner}/{repo}/actions/runs/RUN/artifacts' --jq '.artifacts[].name'
(cd web && PLAYWRIGHT_HTML_OPEN=never PLAYWRIGHT_HTML_OUTPUT_DIR=FOLDER/report npx playwright merge-reports --reporter=html FOLDER/blob)
# the traces are the zip files in FOLDER/report/data
```

## 2. Decide whose failure it is

| Sign | Whose |
|---|---|
| The test covers what the change touches, or the diff explains the message | The change. Fix it. |
| The same test failed on `develop` or on a pull request with other changes | Flaky, or broken on `develop`. Go to step 3. |
| The log names a download, a registry, another outside service, a lost runner or a full disk, and no test of ours | The machine or that service. The only case for `gh run rerun RUN --failed`, once. Say what you saw. If it comes back, it has a cause: find it. |
| `skipped, and not in expected-skips.txt` | The change. Make the test run; else a line with the reason there. |
| The coverage floor | The change. Add tests. Floors never go down. |
| A spec is missing or ran twice in the E2E report | A new desktop spec needs a place in one group of `ci.yml`. |

To look whether others have it: the open issues about flaky tests and failed nightlies, open pull requests with `flaky` in
their name (somebody may be fixing it: do not do it twice), and the last failed runs:

```sh
gh issue list --search 'flaky OR nightly in:title'; gh pr list --search 'flaky in:title'
gh run list --workflow ci.yml --status failure --limit 15 --json databaseId,headBranch,createdAt --jq '.[] | [.databaseId, .headBranch, .createdAt] | @tsv'
```

That list has only the runs: for those that could fit, get the failed jobs and their logs as in step 1, and compare the message.

"It passes on my computer" and "I did not touch it" are no proof that a test is flaky. The same failure elsewhere is.

## 3. Fix a flaky test at its cause

Say in one sentence what has to happen in which order for the test to fail. Then **force that order** (a pause in the code, a slower
fake agent, a request held back) and see the same message as in CI. Without that you have a guess. Causes found here before:

| It looked like | It was |
|---|---|
| A wait that is too short on macOS | Real time in a test that the computer paused. `testing/synctest` has a clock that a pause does not move |
| Something does not show within 10 s | The product only looked every 10 s. The product was fixed |
| A banner is not seen | It shows for less time than `expect` takes between two looks. Look at each frame |
| The old answer after a route was replaced | A request that had begun before. Wait for it, then replace |
| The port is in use | The test gave its port back and asked for it again. Hand over the open listener |
| A file vanishes while a folder is copied | `git commit` starts maintenance in the background. Turn it off in the test's git settings |

Do not raise a limit without a measurement, add a retry or a sleep, or skip the test. Keep the repetitions small
(`go test -run '^TestX$' -count=5 ./internal/PACKAGE`), one at a time: the computer is shared, and no stress tests. Forcing the order
tells more than a hundred runs.

A flaky fix that has nothing to do with the pull request goes in a pull request of its own.

## 4. Finish

- Run the tests of what you touched, and the failed one. CI runs the rest.
- After the push wait for the checks without a loop of your own: `gh pr checks N --watch --fail-fast`, in the background.
- In the pull request: the cause, how you forced it, and what is still a guess. If you could not find the cause, say so, and add
  the job, the test, the message and what you ruled out to the issue about flaky tests.
- If another session works on `.github/`, ask it before you change a workflow.
