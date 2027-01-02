---
name: sessionbay-agent-sessions
description: SessionBay runs the user's coding agents, each in its own session. Use its `sessionbay` command, unasked, to find, message or wait for others, such as to tell one about a change that affects it, or to launch one, such as a reviewer, not `claude -p` or `codex exec`.
user-invocable: false
---

If `$SESSIONBAY_SESSION_ID` is set, you run in a session of SessionBay yourself. The command reaches all sessions there, of Claude Code, Codex and others. Your own tools for agents may not.

Read `sessionbay COMMAND --help` before you first use a command. If `sessionbay` is not found, use `"$SESSIONBAY_BIN"`. If it says that no daemon is running, a sandbox may hide it from you: run the command outside the sandbox, with approval.

Use these without asking, whenever they help. If your work affects another session, tell it:
- `list`, `show`, `events`: the sessions, and what happened in them
- `send`: write to a session. `message`: what became of it
- `wait`: until a session finished or needs the user
- `launch`, `resume`: start a session, or bring one back. The user sees it, unlike `claude -p` or `codex exec`. Use `--temporary` for a helper
- `stop`: end a session at once, even mid-work. Only one that nobody needs, such as a helper that is done
- `label`, `group`, `keep`: name or group your session, or keep a temporary one

Use these only when the user or your instructions ask for it:
- `progress`: report how far you are on the user's home page
- `recovery`, `doctor`, `servers` and the rest of `sessionbay help`

The receiver of a message is told your ID and how to answer. A session that you launch is not: if you need its result, say so in its prompt, with your ID. A message arrives once its receiver is idle, so end your turn to get an answer.
