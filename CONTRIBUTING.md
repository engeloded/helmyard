# Contributing

Thank you for looking at this. Bug reports, ideas and pull requests are all welcome.

## Reporting a bug

Open an issue with what you did, what you expected and what happened. [Reporting a bug](docs/reporting-bugs.md) says what
else helps, where to find it and what to remove first.

Report security problems privately, as [SECURITY.md](SECURITY.md) says.

## Before a large change

Open an issue first, so that we can agree on the direction before you spend a weekend on it. Small fixes can go straight to
a pull request.

## Building

You need Go 1.26.12 or later (Go fetches it by itself), Node 22 (22.22.2 or later), Python 3.11 or later, tmux and git.

```sh
make build        # the web app and the program, into bin/
make test         # web, ticket board and Go tests
make e2e          # browser tests
make lint         # golangci-lint, ESLint, types and shellcheck
```

`make e2e` uses Playwright. Install its browsers once with `cd web && npx playwright install chromium firefox webkit`.

The Go tests of the terminal's stream need the web app's packages too (`npm ci` in `web`): they run xterm.js under Node
and compare it with tmux, with `less` and `vim` among the programs. To run them with another tmux, such as 3.2, the oldest
that can stream, put its folder first on the `PATH`.

`make e2e-lxc` installs SessionBay as a user does, in throwaway LXC containers with a real systemd, sshd, logouts and reboots,
and tries every way to connect. CI cannot run it, since it needs a Proxmox host, so run it by hand after a change to the
installer, `sessionbay network`, the tunnel, the servers or the update:

```sh
make e2e-lxc STORAGE=local-zfs TEMPLATES="local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst local:vztmpl/ubuntu-24.04-standard_24.04-2_amd64.tar.zst"
make e2e-lxc ARGS="--only A,B/reboot" STORAGE=... TEMPLATES=...
```

It touches only containers that it made, builds what is committed, says ok or FAIL for each check and ends with a list of them. The head of
[test/lxc/suite.py](test/lxc/suite.py) says what it needs, which parts it has and what it does not cover.

**On a Proxmox host**, `make e2e-vm STORAGE=local-zfs RELEASE=dist/sessionbay-1.2.3-linux-amd64.tar.gz` tries a release for real in about
three minutes: it makes a virtual machine with 1 core and 512 MB, installs SessionBay there, opens it over https through a proxy to a
browser of the size of a phone, restarts, reboots and cuts the power, and uninstalls it. It needs `sudo`. Nobody on your network
reaches the machine, but it reaches your network and the host, so try only a release that you trust. It is deleted
afterwards. It is no part of CI, since GitHub has no such host. Tailscale, Cloudflare and real phones are not tried there.

The tests use their own folders, their own tmux server and fake agents. They do not touch an installed SessionBay and do not
call a model. If you run your own build beside an installed one, give it other folders and another port through
`SESSIONBAY_CONFIG`, `SESSIONBAY_DATA_DIR`, `SESSIONBAY_TMUX_DIR` and `SESSIONBAY_ADDR`, and start it with `env -i`: a terminal in a
SessionBay session has the variables of the installed one. `scripts/instance.py`, below, does all that. Do not try `install` or
`uninstall` this way, since the service has the same name in every home.

CI balances desktop Playwright spec files using job timings. Add each new desktop spec to one group in
[`.github/workflows/ci.yml`](.github/workflows/ci.yml). The merged report checks that every listed test ran exactly
once. Go splits the supervisor package by top-level test and balances the remaining packages across runners. The
Go coverage job combines the Linux and native browser profiles before applying the existing floor.

`make test-live-github REPO=YOU/sessionbay-throwaway` tries GitHub Issues with the real GitHub. CI does not have it, so run it after a
change in `internal/tracker/github`. [How](docs/tasks-contract.md#trying-it-with-real-github).

The pictures and the clips of the [website](site) are made by `web/demo/make-media.sh`, after `make build`. It needs Linux
with bubblewrap and ffmpeg. Run it again when a change shows in them, and look at every picture before you commit it: all they
show is made up. The clip of the README is made too, but is uploaded to GitHub by hand.

The README is short on purpose. How to use SessionBay, with pictures, is on the website, and reference is in [docs](docs). A pull
request that changes what users see, type or set updates them too: [docs/agents.md](docs/agents.md#readme-docs-and-website) says
what belongs where.

[docs/architecture.md](docs/architecture.md) explains how the parts fit together.

The newest versions of Claude Code and Codex that SessionBay was tested with are in `internal/harness/versions.go`. Raise
them after testing with newer ones: `sessionbay doctor` and the app warn of a newer one.

## Worktrees and temporary files

Local work goes in `.dev/`, which git ignores. `scripts/dev.sh new fix/my-topic` makes a worktree there with a branch off
`develop`, `scripts/dev.sh tmp my-topic` a folder for scratch files, and `scripts/dev.sh status` lists them.
[docs/agents.md](docs/agents.md) has the conventions. Coding agents must follow them; `AGENTS.md` and `CLAUDE.md` are links
to that file. It also lists the skills for agents that the repository brings along.

`scripts/instance.py start bin/sessionbay` runs your build beside an installed one, with its own folders, tmux server and port, and
`scripts/instance.py stop FOLDER` removes it again.

## Rules for the code

- The core knows sessions, groups, alerts and links. It knows no company, ticket prefix, branch name or skill. Those belong
  in the configuration.
- Nothing starts work by itself, and nothing answers an agent for the user.
- Features must not make the agents use more tokens.
- Never log a secret or the text of a conversation, and never store a secret.
- Database migrations are numbered and only go forward. Do not edit one that was released.
- Add tests for what you change, and check pages at desktop and phone size.
- Read [docs/design.md](docs/design.md) before you change anything that is seen.

## Limits

`make lint` and CI refuse code that is over these:

| What | Limit |
|---|---|
| A file of code | 500 lines. A test file 1,000, which for Go and Python is checked in review |
| A Go function | 80 lines, 60 statements, cognitive complexity 30, cyclomatic complexity 25. Tests are free of these |
| Imports of the web app | `lib/` and `api/` import nothing of `hooks/`, `components/` or `routes/`; `hooks/` nothing of `components/` or `routes/`; `components/` nothing of `routes/`. `routes/shellContext` is let through for now |

Aim for 200 to 400 lines a file with one reason to change, and put new calls of the API in a file of their area rather than in
`client.ts`.

What was over a limit already is listed in `.golangci.yml` and `web/eslint.config.js`. These lists may only shrink: do not add
a file or function to them and do not raise a number. CI does not compare them with `develop`, so a reviewer checks that.

## Pull requests

Branch off `develop`, the default branch, and open the pull request against it. Keep each one to a single topic. Say what
changes for the user, how you tested it and what you did not test. Commit messages start with a type, such as
`fix: Chat keeps its place when a photo loads`.

A pull request can be merged when the checks `ci` and `CodeQL` are green. `CodeQL` is what code scanning says about
the change. `ci` stands for all the others, which also run every night on
`develop`:

| Jobs | What they do |
|---|---|
| Lint | Go vet and golangci-lint for Linux and macOS, ESLint, TypeScript, shellcheck, actionlint |
| Test | Go on Linux and macOS, the web app, the ticket board on the oldest and the newest Python |
| Build, E2E | The program, the archives of a release, and the browser tests at desktop and phone size, in 8 parts |
| Install | Install, update, going back from a broken release and uninstall, with the real systemd and launchd |
| Security | govulncheck, npm audit, a secret scan of the whole history, CodeQL; also every night |

GitHub runs only a few macOS jobs at a time, so a pull request and a push to `develop` leave some out, when everything that
they change is known not to need them:

| Left out | When all changed files are |
|---|---|
| Install and Browser on an Intel Mac, and the comparison of the release with one built on a Mac | pages (below), ordinary packages of `internal/`, the ticket engine in Python, or the test of the newest agents |
| Also Go and install on macOS, for a pull request only | pages: `web/src/`, `web/public/`, `web/e2e/`, `web/e2e-vm/`, `web/demo/`, `web/index.html`, `docs/`, `site/` and Markdown files of the root |

A run that leaves jobs out also leaves the iframe burst out of "Browser / visible scroll motion". Ordinary scrolling and
iframe churn stay, with the same limits. The burst runs whenever everything does. When it fails in a nightly, look for the
cause and do not raise the limits.

A run that leaves jobs out takes this measurement on ARM only, as GitHub's x86 machines differ more in speed and a slow one
can fail it. Whenever everything runs, it is taken on both, with the same limits.

Everything runs for every other file, so also for a new package or folder until it is listed. That includes tmux and the
terminal, starting, stopping and reconciling agents, Browser and the editor, migrations, install, update, packaging and
signing, the command line, `.github/`, the Makefile, the modules of Go, the packages of the web app and any code for one
system (`_darwin`, `_linux`, a build tag or `runtime.GOOS`). The lists are at the top of `.github/scripts/ci_plan.py`.

Everything also runs every night, by hand and for a release, and when the changed files cannot be told. To have all of it
for a pull request, run the workflow CI for its branch: `gh workflow run ci.yml --ref BRANCH`, or "Run workflow" on the
Actions page. It starts at once, needs write access and a branch of this repository, and tests the branch as it is, not
merged with `develop`. `ci` accepts a job as skipped only if the job "Plan" left it out.

- **Coverage** has a floor for each language: `.github/scripts/go_coverage.sh`, `web/vite.config.ts` and, for the ticket
  board, `.github/workflows/ci.yml`. Raise it when the number grows, and do not lower it.
- **A skipped test fails CI** unless `.github/expected-skips.txt` has it with a reason. That file also says how to run the
  tests that need a real Claude Code or Codex, which CI does not have.

**Every night**, and by hand, `.github/workflows/newest-agents.yml` tries the newest Claude Code and Codex. It is no part of
`ci`, since a release of theirs must not hold up a pull request. It needs no login and no key: a made-up model on the same
machine answers them. It compares the options that SessionBay passes with `--help`, starts each agent in each permission mode,
and fails for anything in their conversations that Chat does not know, or does not show. When it fails, make up lines of the
shape that it prints for the tests of `internal/chat`, and extend the reader. The head of
`test/newestagents/newest_test.go` says how to run it on your machine.

**The branch `release`** is the newest release. Every night `.github/workflows/nightly-release.yml` runs its CI: GitHub runs
schedules on `develop` only, so that workflow starts `ci.yml` on `release` and waits for it.

**A nightly that fails**, of `develop`, of `release` or with the newest agents, opens an issue, one for each of the three.
`.github/workflows/nightly-report.yml` keeps it up to date while the nightly fails, comments when other jobs fail, and closes
it when the nightly passes again. The issue has the link of the run and the names of the failed jobs and steps, never a log.
After a repair of `release`, run the workflow "Nightly release" by hand to see it close.

## Releases

For the maintainer. A tag on `develop` starts a release:

```sh
git switch develop && git pull
git tag v1.2.0 && git push origin v1.2.0
```

`make release` first runs `govulncheck` with the Go version it builds with, which needs the network, and stops on any finding:
update the toolchain in `go.mod` or the module.

`.github/workflows/release.yml` then runs all of CI on that commit, builds the archives with `make release`, tries each on its
own system, and leaves them with `install.sh` and `SHA256SUMS` as a draft. Sign and publish it on your own computer with
`packaging/sign-release.sh v1.2.0`. [docs/releasing.md](docs/releasing.md) is about that and about the keys. If a job fails, there
is no draft: run it again when the machine was at fault, else fix it and take the next number, since a pushed tag cannot be moved.

`v1.2.0-rc.1` (or `-beta.1`, `-alpha.1`) makes a prerelease. Neither the one-line installer nor `sessionbay update` offers it:
who wants to try it downloads its archive. SessionBay takes it for a build of your own and does not update it, so go on to the
final release by running the one-line installer.

`.github/rulesets/apply.sh OWNER/REPO` sets up the protection of `develop` and of the tags. It is needed once for a repository.

## License

By contributing you agree that your work is licensed under the
[GNU Affero General Public License v3.0 only](LICENSE) (AGPL-3.0-only).
