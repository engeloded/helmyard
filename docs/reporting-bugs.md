# Reporting a bug

A good report lets me see the problem without your machine. Send what you have. If something is hard to get, skip it and
say so.

Security problems don't go in an issue. Report them privately, as [SECURITY.md](../SECURITY.md) says.

## Read before you paste

The issues are public. Logs, transcripts, screenshots and even command output can hold your work. Look for:

- tokens, keys, passwords and login links
- paths, which often have your user name and project names in them
- company names, ticket numbers, host names and domains
- prompts, code and the agent's answers

Replace them with something like `REDACTED`.

## What to include

- What you did, step by step
- What you expected, and what happened instead
- The version and commit: `sessionbay version`
- Your system: `uname -srm` on Linux, `sw_vers` and `uname -m` on a Mac
- tmux: `tmux -V`
- The agent and its version: `claude --version` or `codex --version`
- The browser and device, if the problem is on a page
- The output of `sessionbay doctor --no-agents`

`--no-agents` keeps doctor from running your agents. If the problem is that an agent won't start or resume, run
`sessionbay doctor` and say yes when it asks. It costs a few tokens.

## The log

Take the lines from around the time it went wrong, not the whole log.

On Linux it is in the journal:

```sh
journalctl --user -u sessionbay -n 100 --no-pager
```

On a Mac it is a file:

```sh
tail -n 100 ~/.local/share/sessionbay/daemon.log
```

If you moved the data folder with `SESSIONBAY_DATA_DIR` or `XDG_DATA_HOME`, the file is there instead.

## About one session

Add whatever fits the problem:

```sh
sessionbay list --all        # the sessions
sessionbay show ID           # one session: state, agent, model, permissions
sessionbay events --session ID
sessionbay message list      # messages between sessions, and what became of them
```

These print session names and folders, so read them first.

## When Chat shows something wrong

Chat is built from the agent's transcript, so I often need to know what was in it. Please don't attach the transcript
itself. It has your whole conversation. The list of entry types is usually enough.

`sessionbay show ID` prints the conversation id. Claude Code keeps the file here:

```sh
ls ~/.claude/projects/*/CONVERSATION_ID.jsonl
```

and Codex here:

```sh
find ~/.codex/sessions -name '*CONVERSATION_ID*.jsonl'
```

With `CLAUDE_CONFIG_DIR` or `CODEX_HOME` set, look in that folder instead.

Then, with [jq](https://jqlang.org), keep only the types:

```sh
jq -c '[.type, .subtype, .payload.type?, (.message.content? | arrays | map(.type))]' FILE.jsonl | tail -n 40
```

It prints lines like `["assistant",null,null,["tool_use"]]`, with none of the text. Say which line is the one that looks
wrong in Chat, if you can tell. For a problem further back, drop the `tail`.
