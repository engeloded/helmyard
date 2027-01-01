# Helmyard: instructions for agents

`AGENTS.md` and `CLAUDE.md` are both links to this file, `docs/agents.md`. Change it here only. Paths are from the root of
the repository.

Read `README.md` for what Helmyard does, `docs/architecture.md` for how the parts fit together and `CONTRIBUTING.md` for how
to build and test it.

## Rules

- The core knows no skill, ticket prefix, branch name or company. Such things belong in the configuration.
- Nothing starts work by itself, nothing answers an agent for the user, and no feature makes the agents use more tokens.
- Tests use a private folder, a private tmux socket and a free port. Never touch an installed Helmyard, its data or the
  user's own tmux server and agent settings.
- Stop only processes you started, by PID. Never by name: other sessions run the same programs.
- Never print the environment. Never commit keys, tokens, personal paths, private domains or real conversations. Test data is
  made up.
- Never log a secret or the text of a conversation.
- Database migrations only go forward. Do not edit one that was released. Before you number a new one, look for the same
  number in the open pull requests.

## Where work goes: `.dev/`

Several sessions work on this repository at once. All local work lives in `.dev/` of the **main checkout**, which git ignores:

| Folder | For |
|---|---|
| `.dev/worktrees/` | One worktree for each branch |
| `.dev/tmp/` | Scratch: trial builds, copies, downloads, probes. Delete yours when the task ends |
| `.dev/out/` | What the user should look at: screenshots, reports, trial releases |
| `.dev/notes/` | Plans and hand-overs between sessions that do not belong in a pull request |

`scripts/dev.sh` finds the main checkout from any worktree and makes these folders:

```sh
scripts/dev.sh new fix/chat-scroll     # a worktree with a new branch off origin/develop; prints its path
scripts/dev.sh tmp chat-scroll         # a new folder in .dev/tmp; prints its path
scripts/dev.sh status                  # all worktrees, what is merged or has changes, and the sizes
scripts/dev.sh rm fix-chat-scroll      # removes a worktree without changes; its branch stays
```

### Worktrees

- Make every change in a worktree of your own, a small one too. Do not edit, commit or switch branches in the main checkout:
  other sessions and the user have it open.
- Make it with `scripts/dev.sh new`. Do not put worktrees beside the repository, in `/tmp` or in `.claude/worktrees`, and do
  not use an agent's own worktree option, which puts them elsewhere. Give a subagent that edits files a worktree made this way.
- Name the branch `type/short-topic`, with a type of the commit messages below. One branch has one topic and one owner.
- Never edit, clean or remove a worktree that another session made. Ask that session or the user.
- Remove yours once its pull request is merged. First check that nothing in it is uncommitted or unpushed.

### Temporary files

- Put nothing of your own in `/tmp`. It is often kept in memory, with a limit on its size and on the number of files. Use
  `scripts/dev.sh tmp`, also when your tools suggest a scratch folder in `/tmp`.
- Keep the default Go and npm caches. Never set `GOCACHE` for a task: each new one costs gigabytes and a full rebuild.
- Do not point `TMPDIR` or `GOTMPDIR` at `.dev/` for the tests. Paths of sockets get too long there, and tests that need a
  folder outside a repository would find this one. The tests use the system's temporary folder and clean up after themselves.
- If a test run is killed, delete the folders that it left in `/tmp`, and only those.

## Workflow

- `develop` is the default branch. Open a pull request against it. The maintainer merges: never merge, push to `develop` or
  turn on auto-merge unless the user asks for that pull request.
- Commit messages start with a type: `feat`, `fix`, `refactor`, `docs`, `test`, `chore`, `perf` or `ci`.
- Commit with the GitHub `noreply` address of the author, as the history does. GitHub refuses a push with a private one.
- A pull request has one topic, and says what changes for the user, how it was tested and what was not tested. Open it as a
  draft until it is ready. Before you start, look whether an open one already does the same.
- Merge `develop` into a pushed branch to update it. Do not rebase or force-push it once others may have it.
- Add tests for what you change, and for a bug one that fails without the fix. Check pages at desktop and phone size.
- While you work, run only the tests of the parts you touched, such as `go test ./internal/chat` or
  `cd web && npx vitest run <file>`. The computer is shared: do not run the whole suites side by side.
- A pull request can be merged when the check `ci` is green. A new skipped test needs a reason in
  `.github/expected-skips.txt`, and coverage floors only go up.
- When a test fails at random, find out why. Do not run it until it passes, and do not raise its limit without a measurement.
- A tag `vX.Y.Z` on `develop` makes the draft of a release. Only the maintainer pushes one, and signs the draft on their own
  computer: never make, ask for or touch a private release key. See `docs/releasing.md`.

## Skills

Use these instead of working it out anew. In Claude Code type `/NAME`, in Codex `$NAME`.

| Skill | When |
|---|---|
| `fix-security-alerts` | Anything about security alerts, CodeQL, Dependabot or vulnerable packages, and a regular security round |
| `fix-failing-ci` | A check is red or a test is flaky, and before anybody runs a job again |
| `run-isolated-app` | Trying a change by hand, screenshots, and tests with the real Claude Code or Codex |

They are in `.agents/skills/NAME/SKILL.md`, where Codex finds them. Claude Code finds them through links in `.claude/skills/`,
which are committed too, so a clone or a worktree has them with nothing to install. After you add, rename or remove one:

```sh
scripts/skills.sh      # makes the links and removes those of skills that are gone; leaves the skills of others alone
```

Codex lists only the names of skills, so a name has to say what the skill is for, and each one needs a line in this table. Add one
only for work that keeps coming back and that agents get wrong. Say there what is not in these documents, and link to the rest.

## Before you say that it is done

1. The tests of what you touched pass, and `make lint` does.
2. Your pull request says what you did not test.
3. The check `CodeQL` of your pull request is green. `ci` does not include it, so a new security alert does not stop a merge.
4. Your folders in `.dev/tmp`, your processes and your test servers are gone.
