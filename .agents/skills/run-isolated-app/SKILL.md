---
name: run-isolated-app
description: Starts a build of this repository beside the installed one, with its own data, tmux server and port, to try a change by hand, look at pages at desktop and phone size, or test with the real Claude Code or Codex. Use after a change to a page or to how agents are started, read or typed into, to run, screenshot or verify the app, and for live tests with real agents or a new version of them.
---

# Run the app in isolation

The user works in an installed copy of this program on the same computer. Never start, stop, update or configure that one, and never
start a build of yours without the isolation below: it would take over their data and sessions.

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
