# SessionBay: instructions for agents

`AGENTS.md` and `CLAUDE.md` are both links to this file, `docs/agents.md`. Change it here only. Paths are from the root of
the repository.

Read `README.md` for what SessionBay does, `docs/architecture.md` for how the parts fit together and `CONTRIBUTING.md` for how
to build and test it.

## Rules

- Read `docs/design.md` before you change anything that is seen.
- The core knows no skill, ticket prefix, branch name or company. Such things belong in the configuration.
- Nothing starts work by itself, nothing answers an agent for the user, and no feature makes the agents use more tokens.
  The one exception is the small skill for agents (`internal/agentskill`), which only the user installs.
- Tests use a private folder, a private tmux socket and a free port. Never touch an installed SessionBay, its data or the
  user's own tmux server and agent settings. Your shell may be in a session of the installed one and point to its data, also with
  another `HOME`: run a test or a trial, of `sessionbay taskctl` too, only as the skill `run-isolated-app` says.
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

## How a change is made

This holds for every change, also when the request does not repeat it. It is for the session that has the task. A subagent does
only what it was asked for, and starts no reviews of its own. A typo or a few words in a document need no plan and no review.

1. **Understand it.** For a bug, find the cause before you change code, and look for the same cause in other places. Fix the
   cause for all cases, not the one in the report. If only a workaround is possible, say so before you build it.
2. **Plan what is large.** If a change touches several parts, write a short plan first, and have the strongest model make it.
3. **Show what is visible.** For a new page, a new look or a new way to use something, show a few cheap mocks and wait for the
   choice. Do not write the code before. A fix of what is there needs no mock.
4. **Keep it cheap.** Give long searches, and work that stands on its own, to subagents that answer in a few lines, each with the
   cheapest model that can do it: see "Which model" below.
5. **Test it** as described under Workflow. CI runs the whole suites, so do not repeat them here. Run what CI cannot, such as
   tests with the real agents, when you touched what they cover.
6. **Update what describes it**, in the same pull request and without being asked, when a user can see, type or set something
   new, or something works in another way or is gone: see "README, docs and website" below.
7. **Get it reviewed** by an agent that did not write it, before the pull request is ready:
   - Claude Code: the skill `code-review`, in a fresh subagent.
   - Codex: a fresh subagent with the message `$review-agent Review the diff of this branch to origin/develop.` Codex does not
     use this skill unless it is named.

   Add to either: "Also check step 6 of docs/agents.md, and docs/design.md if something that is seen changed." Check each finding,
   fix the real ones, and have the fixes reviewed too if they are more than a few lines.
8. **Finish it.** Keep related work in one pull request and push when it is ready, not after each step: every push starts a whole
   run of CI. Stay with it until `ci` and `CodeQL` are green, and merge it if the next section lets you. Then say in plain
   words what changes for the user, what was not tested, and whether it is merged or waits for the maintainer.

### README, docs and website

Search them all for the part that you changed, by the words that a user has for it, such as
`git grep -inE 'sidebar|session list' -- README.md SECURITY.md docs site internal/agentskill`. Correct every place that is no
longer true, and add what is new where it belongs:

| Where | What belongs there |
|---|---|
| `docs/features.md` | What each part does. What now exists goes out of `docs/roadmap.md` |
| `docs/command-line.md`, `configuration.md`, `install.md`, `remote-access.md` | Commands, settings with their defaults, install, access |
| `internal/agentskill/SKILL.md` | The skill that users give their agents. Look at it when a `sessionbay` command or what it does changes. Add only what an agent must know before it reads `--help`: that a command exists, if it may use it unasked, and what it would get wrong. Often that is nothing, as each word costs the users tokens |
| `SECURITY.md` | What is protected, what is not, and what goes to third parties |
| `site/guide.html`, `site/phone.html` | How to use it: what there is to click, type or set up |
| `README.md`, `site/index.html`, `site/llms.txt` | Only what somebody should know before they install it. Keep these short |
| `site/img/`, `site/video/` | Only those that now look clearly different: `web/demo/make-media.sh -g 'NAME OF TEST'` after `make build`. Look at each before you commit it |

A refactoring, a test, or a small fix that makes nothing there false needs nothing. Rather change a sentence than add one. Say in the
pull request what you updated, or in a few words why nothing.

### Which model

**Use the cheapest model that can do the job.** Not the size of the job decides, but what happens when the answer is wrong:

| The job | Claude Code | Codex |
|---|---|---|
| **A mistake shows at once:** searching, reading logs, lists, renaming, mechanical edits that the compiler checks | `haiku` | `gpt-6.2-sol`, effort `low` |
| **It is clear what to do, and the details need care:** code for a finished plan, tests, documents, pages | `sonnet` | `gpt-6.2-sol`, effort `medium` |
| **A mistake would stay unseen or cost days:** plans, the cause of a hard bug, concurrent code, security, migrations, every review | `opus` | `gpt-6.3-astra`, effort `high` |

If two lines fit, take the lower one.

- Name the model each time you start a subagent, or it gets the one of your session. This file is the permission to do so: in Codex
  set `model` and `reasoning_effort`, with `fork_turns: "none"`.
- You cannot change your own model. If it is stronger or weaker than a job needs, give the job to a subagent if it stands on its
  own and takes more than a few commands. A subagent does its job itself.
- If an answer is not good enough, do not repeat it on the same line. Go one line down and pass on what is known. After the last
  line, tell the user.

### Who merges

The session that owns a pull request merges it into `develop` itself, without asking, when all of this holds:

1. `ci` and `CodeQL` are green on its last commit. Merge `develop` in and wait again only if there is a conflict, or `develop` has
   since changed the same files or something that yours uses.
2. If it needed a review (step 7), it had one and the real findings are fixed. No comment is open.
3. It is not a draft, and nobody asked to see it first.

Merge with `gh pr merge N --merge --match-head-commit SHA`, one at a time. Then watch the run of CI on `develop`. If your change
broke it, open a pull request that reverts it, and look for the cause after that.

**These wait for the maintainer**, also when everything is green. Tell them why in your answer. In the pull request say only
that it waits, because a word such as "security" there would point everybody at the hole:

- releases, signing, the installer and the updater
- login, remote access and fixes of security findings
- `site/`, which a merge publishes at once, unless the change is only to words in existing pages, or to pictures made by
  `make-media.sh`, and describes what the same pull request changes. Install commands, scripts, styles, links to other websites,
  and what it says about security, privacy or cost always wait
- `.github/`, this file, `CONTRIBUTING.md` and the skills
- database migrations
- a feature that goes away, and a new design that the maintainer did not choose

If you are not sure whether one of these fits, it does. Never merge the pull request of another session, and never push to
`develop` directly.

## Workflow

- `develop` is the default branch. Open a pull request against it. "Who merges" above says when you may merge it.
- Commit messages start with a type: `feat`, `fix`, `refactor`, `docs`, `test`, `chore`, `perf` or `ci`.
- Commit with the GitHub `noreply` address of the author, as the history does. GitHub refuses a push with a private one.
- A pull request has one topic, and says what changes for the user, how it was tested and what was not tested. Open it as a
  draft until it is ready. Before you start, look whether an open one already does the same.
- Merge `develop` into a pushed branch to update it. Do not rebase or force-push it once others may have it.
- Add tests for what you change, and for a bug one that fails without the fix. Check pages at desktop and phone size.
- While you work, run only the tests of the parts you touched, such as `go test ./internal/chat` or
  `cd web && npx vitest run <file>`. The computer is shared: do not run the whole suites side by side.
- A new skipped test needs a reason in
  `.github/expected-skips.txt`, and coverage floors only go up.
- When a test fails at random, find out why. Do not run it until it passes, and do not raise its limit without a measurement.
- A tag `vX.Y.Z` on `develop` makes the draft of a release. Only the maintainer pushes one, and signs the draft on their own
  computer: never make, ask for or touch a private release key. See `docs/releasing.md`.

## Skills

When a task fits a line below, also in the middle of other work, use that skill before you start, without being asked. Claude Code
has a tool for it; in Codex read `.agents/skills/NAME/SKILL.md`. A person types `/NAME` in Claude Code and `$NAME` in Codex.

| Skill | When |
|---|---|
| `fix-security-alerts` | `CodeQL`, `npm audit` or `govulncheck` is red, or the user asks about security alerts or vulnerable packages |
| `fix-failing-ci` | Any other check or a nightly is red, a test fails at random, or you are about to run a job again |
| `run-isolated-app` | You are about to try `sessionbay` or its `taskctl`, by hand or in a script, above all to install, uninstall or delete; you changed a page or how an agent is started, read or typed into, and want to see it work; screenshots; the real Claude Code or Codex |

The text of a skill is in `.agents/skills/NAME/SKILL.md`, where Codex looks. Claude Code looks in `.claude/skills/`, where each
skill has a link to it. Both are committed, so every clone and worktree has them and there is nothing to install. For a new one:

```sh
mkdir -p .claude/skills && ln -s ../../.agents/skills/NAME .claude/skills/ && git add -f .claude/skills/NAME
```

Codex lists only the names of skills, so a name has to say what the skill is for, and each one needs a line in this table. Add one
only for work that keeps coming back and that agents get wrong. Say there what is not in these documents, and link to the rest.

## Before you say that it is done

1. The tests of what you touched pass, and `make lint` does.
2. Your folders in `.dev/tmp`, your processes and your test servers are gone.
