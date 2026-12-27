# Features

What Helmyard does, part by part. The [guide](https://engeloded.github.io/helmyard/guide.html) shows how to use it, with pictures.

## Home

The home page starts with what's waiting for you. Below that are the live sessions, each with the latest line its agent wrote,
grouped by parent session or folder. A session that an agent started stands under the one that started it.
Your projects are there too, with one click to start an agent or a shell in each.

`Ctrl+K` (`Cmd+K` on a Mac) finds sessions, projects, pages, settings and actions. History keeps every session and can be
searched. Resume lists the past conversations that Claude Code and Codex have on this machine, including ones you never
started from Helmyard, and continues the one you pick.

## Chat

Chat is a readable view of a running agent. Messages appear as they are written, tool calls are folded, and edits are shown
as diffs. You can:

- write to the agent, attach photos, queue messages while it works, and stop it (escape sequences and control characters in
  pasted text are taken out)
- start a line with `!` to run a shell command, as in the agent's own terminal (Claude then answers it, which costs a turn)
- answer its questions and permission requests, and approve a plan or send it back
- change the model, the reasoning effort and the permission mode of a running session, with the model list taken from the
  agent itself or from your own gateway
- use the agent's own slash commands, skills and MCP server menu
- follow its subagents and the commands it has running
- edit an earlier message and go on from there

Underneath it is still the real Claude Code or Codex in a terminal. You can switch between Chat and Terminal at any moment.

## Terminal

A full terminal in the browser with search, copy and paste, photo upload and full screen. On a phone it gets a command line
and a row of the keys that phones lack, such as Esc, Tab, Ctrl and the arrows. You can also attach from your own terminal:
the session's menu gives you the tmux command. A session can be a plain shell, without an agent.

## Changes

The side panel of a session shows the branch, the changed files with their diffs and the last commits. It opens at the
repository where the agent last edited. It can also compare with the point where the branch left the main one. Helmyard only
reads git here.

## Alerts

Helmyard tells you when an agent asks something, when it has finished and waits, and when a usage limit has paused it. The
alert can come as a browser notification, as web push to your phone, or through [ntfy](https://ntfy.sh). Web push is off
by default and needs a page that the browser trusts: HTTPS, or localhost on the machine that runs Helmyard. ntfy needs
neither, so it is the quickest way to reach a phone. The Settings and the setup show whether push works on the device you hold,
and send a test. The bell speaks of push only when it needs you. By default a web push pop-up says only that a session needs
you; turn off "Hide details in pop-ups" to read the title, the question and the folder there.

On a Mac, notifications show only after you allow the browser in macOS too: System Settings → Notifications → Google Chrome, or
the browser you use. An app installed from Chrome counts as Chrome.

## On a phone

The pages are made for a phone as much as for a desktop. Over HTTPS you can install Helmyard as an app from the browser's menu. You need a way to reach
your machine from the phone first. [Remote access](remote-access.md) says how.

## Recovery

After a reboot, Helmyard reopens the sessions that were open, each in the same conversation. By default they wait for you.
You can also have them told to go on (the words are yours to edit in the Settings or as `recovery.prompt`), be asked for
each one, or leave them closed. This can be set for everything or for one session. An agent that crashed is listed with a
Resume button and is never restarted behind your back.

## VS Code in the browser

You can install VS Code next to Helmyard and open a session's folder in it, under the same login. In the installed app it
can have its own window, next to the chat. This is Microsoft's
program under Microsoft's license, and you have to accept that license first. Its web views load from a Microsoft
address, and that request seems to include the address of your Helmyard page. Leave it out if that bothers you.

## Settings and looks

Everything can be changed on the Settings page, including the global settings of Claude Code and Codex themselves: model,
effort, permissions, MCP servers and instructions. There are six color palettes, each in light and dark.
