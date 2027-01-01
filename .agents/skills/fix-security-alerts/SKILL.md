---
name: fix-security-alerts
description: Reads the open security alerts of this repository on GitHub (CodeQL code scanning, Dependabot, secret scanning), fixes the real ones in a pull request and asks before it dismisses any. Use when the user asks about security alerts, findings, CodeQL, Dependabot or vulnerable packages, when the check "CodeQL" of a pull request is red, and for a regular security round.
---

# Fix security alerts

The repository is public, but its alerts are not. They are easy to miss: the required check `ci` stays green with open alerts.

## Two rules

1. **Nothing about an unfixed finding goes where others can read it**: no issue, pull request, comment, commit message, branch
   name or file of the repository. That holds also for a finding that you leave alone or propose to dismiss. Tell the user in
   your answer. Notes and downloads go in a folder from `scripts/dev.sh tmp`.
2. **Dismiss only what the user said yes to**, alert by alert. With nobody there to ask, as in a scheduled run, dismiss nothing
   and list your proposals at the end.

## 1. Read

With the user's own `gh` login. `gh` fills in `{owner}/{repo}` itself. The secret itself is never asked for or shown:

```sh
gh api --paginate 'repos/{owner}/{repo}/code-scanning/alerts?state=open&per_page=100' \
  --jq '.[] | [.number, (.rule.security_severity_level // .rule.severity), .rule.id, .most_recent_instance.location.path, .most_recent_instance.location.start_line] | @tsv'
gh api --paginate 'repos/{owner}/{repo}/dependabot/alerts?state=open&per_page=100' \
  --jq '.[] | [.number, .security_vulnerability.severity, .dependency.package.name, .dependency.manifest_path, .dependency.scope, .security_vulnerability.vulnerable_version_range, (.security_vulnerability.first_patched_version.identifier // "no fix yet")] | @tsv'
gh api --paginate 'repos/{owner}/{repo}/secret-scanning/alerts?state=open&per_page=100&hide_secret=true' \
  --jq '.[] | [.number, .secret_type_display_name, .created_at] | @tsv'
```

An error, such as 403 or 404, is not "no alerts": say which of the three you could not read. If all three are empty, say so in
one line and stop.

**Look who is on it already.** Look at `gh pr list` and the worktrees of `scripts/dev.sh status` for security work, and ask other
running sessions if you can. Leave alone what another one has, and say so.

## 2. Judge each one

Critical and high first. An alert is a question, not proof.

- **Code scanning.** The reported line is often far from the cause, and the flow sometimes begins in a test. Read the whole flow:

  ```sh
  scripts/dev.sh tmp security      # prints a folder, FOLDER below
  gh api 'repos/{owner}/{repo}/code-scanning/analyses?ref=refs/heads/develop&per_page=20' --jq '.[] | [.id, .category, .commit_sha[0:8], .created_at] | @tsv'
  # ID: the newest one of the language of the alert
  gh api -H 'Accept: application/sarif+json' 'repos/{owner}/{repo}/code-scanning/analyses/ID' >FOLDER/flow.sarif
  jq -r --argjson alert N '.runs[].results[] | select(.properties["github/alertNumber"] == $alert) | .codeFlows[]?.threadFlows[].locations[].location.physicalLocation | [.artifactLocation.uri, .region.startLine] | @tsv' FOLDER/flow.sarif
  ```

  An alert of a simple pattern has no flow. Then read the checks that are there and their tests. `SECURITY.md` says what a login may do by design.
- **Dependabot.** Is the package in what ships, or only in what builds and tests it (`scope`)? Does our code reach the
  vulnerable part? Update it in both cases when there is a fix.
- **Secret scanning.** If the secret is real, **stop and tell the user at once** that it has to be revoked where it was made. Only
  they can do that, and deleting it from the code does not help: the history is public. Never print or try the secret.

**If a released version can really be attacked through it, ask the user before you push.** A pull request shows the hole to
everybody before there is an update. They may prefer a private draft advisory (the repository's Security tab) or to have the
release ready first.

## 3. Fix

In a worktree of your own. One pull request for what belongs together; packages apart from code.

- **Code:** a real check where the value is used (before the conversion, the allocation, the path, the address), and a test that
  fails without it. Do not bend code only to quiet the scanner. If that is all there is to do, leave it and propose a dismissal.
- **npm**, in `web/`: `npm audit` shows the way to the package. Raise what brings it in. Where `overrides` in
  `package.json` already names the package, raise it there; add a new override only when what brings it in has no fixed version.
  Take a version that fixes all alerts of that package. Always `--ignore-scripts`. No `npm audit fix --force`.
- **Go:** `go get MODULE@VERSION && go mod tidy`. For the standard library raise the Go version in `go.mod`. Then `govulncheck ./...`.
- **Python**, in `tasks/`: the requirements have fixed versions with checksums. Change both.
- **Actions** in `.github/`: pinned to a commit, with the version in a comment. Change both.

**Write about the change, not the hole**, in the branch name, the commits and the pull request: "fix: check the size before it is
converted". No alert numbers, no severity, no way to attack, and not a word about alerts that stay open. The other parts of a
pull request are as `docs/agents.md` says.

## 4. Check that the alert is gone

- The check `CodeQL` on the pull request (not the jobs `Security / CodeQL / …`, which only say that the scan ran) is red for
  **new** alerts that are errors or of high severity. It looks only at the changed code, so **its green, and an empty list for `refs/pull/N/merge`, do not prove that
  an old alert is fixed.**
- For that, scan the whole branch. There is no CodeQL on this computer, so let GitHub do it, then compare with the list of step 1:

  ```sh
  gh workflow run security.yml --ref BRANCH      # some minutes
  gh api --paginate 'repos/{owner}/{repo}/code-scanning/alerts?ref=refs/heads/BRANCH&state=open&per_page=100' --jq '.[].number'
  ```

  First see that the list of analyses from step 2, with `ref=refs/heads/BRANCH`, has your last commit for that language.
- Alerts close by themselves after the merge, once `develop` was scanned. Until then they are "fixed in a pull request", not
  closed. Do not close them by hand.

## 5. Ask about the rest

Give the user a short table: alert, where, what it is about, and why you would dismiss it. After a yes, for that alert only:

```sh
gh api -X PATCH 'repos/{owner}/{repo}/code-scanning/alerts/N' -f state=dismissed -f dismissed_reason='false positive' -f dismissed_comment='...'
```

| Alerts | Reasons | |
|---|---|---|
| `code-scanning` | `false positive`, `won't fix`, `used in tests` | comment up to 280 characters |
| `dependabot` | `inaccurate`, `not_used`, `tolerable_risk`, `no_bandwidth` | the same fields |
| `secret-scanning` | `-f state=resolved -f resolution=` `false_positive`, `revoked`, `used_in_tests`, `wont_fix` | `resolution_comment` |

## At the end

Say how many alerts were open, which ones which pull request fixes and how you checked it, which ones you propose to dismiss, which
ones somebody else has, and what you could not read. Delete your folder.
