---
name: run-isolated-app
description: How to run SessionBay for a test without reaching the installed one, which is the user's production system. Use before you try sessionbay or its taskctl by hand or in a script, above all install, uninstall, --purge, update or anything that deletes; after a change to a page or to how agents are started, read or typed into, to run, screenshot or verify the app; and for live tests with real agents or a new version of them.
---

# Run the app in isolation

The installed SessionBay on this computer is **production**: the user works in it, and you probably run inside one of its sessions.
Never start, stop, update, configure or uninstall it, and never run a build of yours without the isolation below: it would take over
their data and sessions. Only what the user or SessionBay itself asked of you as its agent goes to the installed one, such as answering
a message with `"$SESSIONBAY_BIN" send` or work on a real ticket. That is never a test.

## Test or production

**A private `HOME` is not enough.** A shell in a session inherits `SESSIONBAY_DATA_DIR`, which names the real data and wins over
`HOME`. It also has `SESSIONBAY_BIN`, `SESSIONBAY_SESSION_ID`, `SESSIONBAY_RUN_ID`, `TMUX` and `XDG_RUNTIME_DIR` (the real tmux socket
and service manager), and a `PATH` on which `sessionbay` is the installed one, and a `taskctl` is not that of your build. Do not unset them one by one, since
the next one is forgotten: start from nothing with `env -i`.

| You want to | Do it with |
|---|---|
| Try the app or a command | `scripts/instance.py`, below. `FOLDER/app` has a clean environment |
| Run a script or a command without a daemon | The clean environment below |
| Try `install`, `uninstall`, `--purge`, `update` or `hooks install` | `go test ./internal/install ./internal/hooks`, which have a made-up host and home, or the throwaway machines of `make e2e-lxc` and `make e2e-vm` (`CONTRIBUTING.md`). Not by hand on this computer, also not with private folders: the service has the same name in every home |

```sh
# Once, in the worktree, after "make build". It prints the path of a program that runs a command in a clean environment.
T=$(scripts/dev.sh tmp NAME) && mkdir -m 700 "$T/home" "$T/data" "$T/run" && touch "$T/config.yaml" &&
cat >"$T/private" <<END && chmod 700 "$T/private" && echo "$T/private"
#!/bin/sh
exec env -i HOME='$T/home' PATH='$PWD/bin:/usr/bin:/bin' SHELL=/bin/sh LANG=C.UTF-8 TERM=xterm-256color \\
    SESSIONBAY_CONFIG='$T/config.yaml' SESSIONBAY_DATA_DIR='$T/data' SESSIONBAY_TMUX_DIR='$T/run' SESSIONBAY_ADDR=127.0.0.1:0 "\$@"
END
```

Then, with the printed path, also for a whole script:

```sh
T/private sh -c 'command -v sessionbay; echo "$HOME"; echo "$SESSIONBAY_DATA_DIR"'   # the check
T/private sessionbay tasks status                                                    # taskctl is "sessionbay taskctl"
T/private sh my-test.sh
```

**Before a command that deletes, stops or overwrites**, run the check with the same `T/private`, as a command of its own, and read it:
the program has to be in your worktree, and both folders in your `.dev/tmp` folder. If one is not, or you are not sure, do not run
it. Write out the folder in an `rm`, and give `tmux` its `-S`. That the program asks or refuses is no protection to count on,
and its flag `--other-home`, which overrides such a refusal, is the user's to ask for and never yours to add.

- `ssh` takes the user's keys and settings whatever `HOME` says, so do not run `servers add` against a real host.
- Reading counts too: `tasks status` or `sessionbay taskctl` without the isolation opens the real data.
- If a command did reach production, stop, change nothing more, and tell the user which command and what it touched.

## Start and stop

```sh
make build
scripts/instance.py start bin/PROGRAM      # the first line of the answer is its FOLDER
FOLDER/app login                           # a link that logs one browser in, once; --json for scripts
FOLDER/app launch --agent claude --cwd FOLDER/work -- hello
FOLDER/app list                            # every other command works too
scripts/instance.py restart FOLDER         # reads FOLDER/config.yaml again; the sessions go on
scripts/instance.py stop FOLDER            # ends its sessions and deletes the folder
```

- It is a copy of your build: after a change, build, stop and start again.
- The agents `claude` and `codex` are made up. They cost nothing and do what a typed line says: see the head of
  `web/e2e/fake-talk.py`. For what they cannot do, write another one into `FOLDER/config.yaml` and restart.
- `FOLDER/app` refuses the commands that change the user's services, settings or network. Do not do the same through the
  Settings page.
- The log is `FOLDER/daemon.log`. The tmux server is `tmux -S FOLDER/run/tmux.sock`; never use `tmux` without `-S`.

**Pages:** look at 1440×900 and at a phone (390×844, touch), in a light and a dark theme, and compare with
`docs/design.md`. Use a browser of your own and not the user's. The link opens a page with the button "Log in". Without a
browser tool, write a short script with `@playwright/test` in `web/`, which is installed there, and delete it afterwards. Look at the
pictures yourself; put those that the user should see in `.dev/out/`.

## With the real Claude Code or Codex

Take the first of these that answers the question:

1. **Real program, made-up model.** No login, no cost. The tests named `TestReal…` in `.github/expected-skips.txt`, whose head has the
   commands, and `test/newestagents`. CI skips the first kind, so **run those that cover your change**: names, models, settings,
   hooks, what Chat reads.
2. **Real program and model, by hand.** `scripts/instance.py start bin/PROGRAM --real claude` (or `codex`) has one agent, `real`. It uses
   the user's login and **costs turns**: a prompt such as "Reply with only: ok", the cheapest model (`--model haiku`) unless the test is about another one, few sessions.
   Ask first if you need more than a few turns.
3. **The tests with the build tag `realagents`**, in `internal/supervisor` and `internal/daemon`. They cost turns as well; their heads
   say how many and how to run them. Put the test program in a folder from `scripts/dev.sh tmp`. Running once those that cover
   your change needs no question. Ask before you repeat them or run all.

Good to know:

- Claude draws on the full screen or on the normal one, and things stand in other places there. Try both
  (`CLAUDE_CODE_NO_FLICKER=1` and `0`), idle and during a turn, also at 80x24. `TestSettingsInEachState` in `test/newestagents`
  shows how, at no cost.
- "Finished" shows as soon as Claude's Stop hook runs. Claude sends its idle notice only 60 seconds later, and that changes nothing shown.
- The conversations of 2 and 3 stay in the user's home, as for any use of the agents. Do not read others there.
- Screens and files of the agents differ between versions. Write the version down (`claude --version`), and make the example for a
  test up in the shape you saw.
- After a test with a newer version that passed, raise it in `internal/harness/versions.go`.

## When you are done

Stop the instance, also after a failure. `ls .dev/tmp` in the main checkout shows what is left; remove only your own.
