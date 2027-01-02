# Architecture

This page is for people who want to change SessionBay, or to know what it does on their machine.

## The parts

```mermaid
flowchart LR
  B[Browser] -->|HTTP and WebSocket| D[SessionBay daemon]
  C[sessionbay command] -->|HTTP with a token| D
  D -->|starts, types, reads the screen| T[tmux server]
  T --> A[Claude Code or Codex]
  A -->|writes| F[Session files]
  A -->|runs| H[Hooks]
  H -->|write| M[Marker files]
  D -->|reads| F
  D -->|reads| M
  D --> L[(SQLite ledger)]
```

Everything ships as one Go program. The web app is React and TypeScript. It is built first and embedded in the program, so an
install needs neither Node nor Go. The same program is the daemon, the command line, the installer and the hook that the
agents run. How the web app looks, and what each colour says there, is in [design.md](design.md).

**The daemon** (`sessionbay serve`) is a systemd user service on Linux and a launchd agent on macOS. It holds the API, the
pages, and the loops that watch the sessions. After a crash it is started again within seconds. When it refuses its
configuration, or another daemon has the data folder, it stays down, since starting it again would not help.

**tmux** holds the agents. SessionBay has a tmux server of its own, apart from yours, with one tmux session for each SessionBay
session. This is why the daemon can stop, crash or be upgraded without touching an agent.

**The ledger** is a SQLite database in the data folder. It knows which sessions exist, which run is the current one, and what
should happen after a reboot. It does not hold the conversations.

The switches of the kinds of alert are in the ledger and not in the configuration file, since a change of that file needs a
restart and a switch counts at once.

## The terminal

A viewer in the browser is a tmux control client (`tmux -C attach`), and not a client that draws. The daemon sends the page a
snapshot of the pane (history, screen and the modes that tmux tells), and after it the bytes that the program writes, unchanged.
xterm.js in the page draws them and keeps the history, so it scrolls, selects and searches by itself.

- A viewer that does not keep up loses output and gets a new snapshot. It never holds up the agent, the daemon or another
  viewer.
- A new size, and leaving the alternate screen, bring a new snapshot, as only tmux knows how the lines then stand.
- Keys go back with `send-keys -H` and a paste through a tmux buffer. Their text is never logged.
- A window with several panes shows the active one.

The protocol is written down at the head of `internal/api/terminal_stream.go`, the stream is in `internal/tmux`, and the page's
side in `web/src/components/advanced`. The view of a tmux client in a pseudo-terminal remains, as `terminal.view: tmux`.
[terminal-design.md](terminal-design.md) has the reasons.

## Starting a session

1. The ledger records the session and a new run before anything starts. A crash at any later moment leaves a row that says
   what may be running.
2. The command, environment and keys go into a private file. They do not go through tmux's arguments, which every user of the
   machine could list.
3. tmux opens a pane that runs `sessionbay` itself. It takes the file, removes it and becomes the agent. The file is also the
   permission to start: once it is gone, that run cannot start a second time.

Before it becomes the agent, it asks the user's login shell for its environment, as the daemon does when it starts
(`internal/loginshell`). That shell may be any, so it only starts our own program or `/bin/sh`, which runs all scripts of ours. It has 30 seconds
and no terminal. Without an answer, or after Ctrl+C, the agent starts with what the daemon has. A shell that was too slow when the
daemon started is asked again in the background.

A conversation is never opened twice. The daemon checks the ledger and the running processes before it starts or resumes one.

## Knowing what an agent does

Neither agent offers one interface for all that SessionBay shows, so it combines four sources:

- **Hooks.** Claude Code and Codex run a small command when they finish a turn or need an answer. It writes a marker file and
  exits. The daemon reads the markers.
- **A plugin in Claude.** It tells the daemon the model, effort and permission mode as they change: see below.
- **Session files.** Both agents write their conversation to disk. Chat and the latest line on the home page come from
  there. Reads are bounded, however long the conversation is.
- **The screen.** Some things appear only in the terminal, such as a permission dialog, the folder trust question or the
  current mode. The daemon reads the pane through tmux.

From these the daemon also says how each session stands (`internal/daemon/activity.go`). An open question comes first, then
a live subagent or background command, then an unseen finished turn. Those two are found as Chat lists them
(`internal/supervisor/conversations.go`): a command by the processes below the terminal, which needs no record of its end, and
a subagent by the conversations. The end of a subagent can stay unrecorded, so a Claude Code that says it is idle has none. When
such a look fails, the last one counts for 15 seconds. Else Claude Code's own file of its process tells whether it works, and
Codex's rollout whether its last turn ended. Claude's file also says at once that it asks something, seconds before its hook has
the words for it, and that it is still busy after a turn's end, while other hooks run (`internal/watcher/status.go`). What Codex cannot tell: a
permission request while its hook is not installed or not approved (it shows as running). Without hooks neither agent shows
finished, and of Claude it shows that it asks something but not what.

One loop looks at all of this and tells the pages when something changed. It is woken by changes: of the markers, of the files that
say how an agent stands or that its program ended, of the conversations of running sessions, and of the ledger
(`internal/daemon/wake.go`). It looks at once after a rest, and then at most about six times a second, however much the agents
write. It also looks once a second, for what only the screen or the time tells and for where files cannot be watched. So
there is one way in which a state is found, and a new source of it only has to wake the loop. A page that reads slowly gets the
newest state and misses those between.

The ledger keeps, for each session, the last turn whose end you have seen. It is named by when the turn ended, not by the
wait, since a marker can be written again. Claude's notice that it waits, a minute after the turn, keeps the end that its
Stop hook wrote, and its notice of a dialog takes the time at which Claude began to ask. So both stay one wait, with one
alert. **Mark unread** keeps the time of the mark in the same place: such a session, once idle, is listed as finished without an
alert, whether or not a finished turn of it is on record. The mark goes once the agent is seen to work. Signals for scripts say `finished` until the session goes on, whoever looked.

The session files and the screen can change with any release of an agent. What knows their formats is in `internal/harness`,
`internal/chat` and `internal/watcher`, and the dialogs are handled in `internal/supervisor`. Look there first when an agent
update breaks something.

### Model, effort and permission mode

Claude Code loads a small plugin of SessionBay's (`internal/claudemod`) with `--plugin-dir`, for that start only. It hears Claude's
own events for these settings and reports them to the daemon. It returns nothing to Claude, so it adds nothing to the
conversation or the screen and costs no tokens. What it could not deliver it says again once the daemon is back. It also reports
every 30 seconds that it is still there. When it is silent for longer, SessionBay goes by the conversation and the screen again.

- The ledger takes a **choice of the user** as it was made, such as `opus[1m]` or the default. A model that Claude takes by
  itself, as in plan mode, is shown in Chat and is no choice.
- For a session on Claude's **default**, the ledger also has the model that this stood for. A resume names it, since Claude
  by itself can go on with a default that was changed meanwhile. It does not where Claude gets its models from another service
  (`ANTHROPIC_BASE_URL`, Bedrock and the like) or has other names for them (`ANTHROPIC_DEFAULT_*_MODEL`): the model before can
  be gone there.
- A report counts only for the newest run of the session, and never gives an agent a mode that it was not started to allow. Each
  choice comes with its time, so one that is told late does not undo a later one. What is told while an agent is being replaced
  counts for the next.
- The plugin takes the secret that it reports with out of Claude's environment as it starts, so commands that Claude runs later
  do not inherit it. This is no wall: see [SECURITY.md](../SECURITY.md).

Before each start the daemon asks Claude to list its plugins with the same option, since Claude refuses to start with it where a
policy forbids it. Then, with a Claude before 2.1.333, and when an HTTP proxy is set that `NO_PROXY` does not exempt the daemon
from, there are no reports. SessionBay then reads the settings from the conversation and the screen, as it always does for Codex,
which has no such events. The conversation also tells what no event does: an effort set between two turns, and a choice that leads
to the same model.

## Names

A session's label and the name of its agent's conversation are kept the same, and the newer one wins. The ledger notes what
the agent was last known to call the conversation. A name that differs from that note was given in the agent, and becomes the
label. A label given in SessionBay is still to reach the agent. One rule, `internal/supervisor/names_rule.go`, decides this.

- Claude Code gets `--name` when it starts. While it runs, its `UserPromptSubmit` hook answers the next message with the
  title (`internal/agentname`). SessionBay reads the name from the file of the process, and from the transcript once it has ended.
- Codex takes a new name at once through `codex app-server`. Its names are in `session_index.jsonl`.

Nothing is typed, and no name is put into the conversation or sent to the model.

## Typing into an agent

One piece of code types messages, for Chat and for messages between sessions. It checks that the input box is there and
empty, that nothing is being asked and that no other message is on its way. It looks at the screen once more before Enter, and then
looks for the message in the session file. When it cannot tell whether a message arrived, it says so. It does not send the
message again by itself.

A receipt is the same text with the same number of photos, written down after the typing began. An agent can write it late, so
until another message is typed into that session the daemon looks again whenever a page asks about a message in doubt, and
counts what was written within half an hour of the typing. Where an equal message was still queued or in doubt, a later line
is not counted: neither late, nor for a message whose Enter was not pressed. The page does not compare texts itself: a newer message in the conversation only makes it ask. Claude wraps
long pastes in tags in its records, and `internal/transcript` alone takes them off.

An answer to a dialog is sent only while the screen still shows the dialog that the user saw.

## Recovery

At start, the daemon compares the machine's boot with the last one it saw. After a reboot it notes which sessions were open
before it changes anything, and then reopens them a few at a time according to their settings. What could not come back is
listed with the reason. After a crash of the daemon alone, the agents are still in tmux and there is nothing to reopen.

## Who may ask

One guard stands in front of every route. It checks the `Host` and `Origin` of a request and then asks for a credential: the
login cookie of a browser, or the token that the command line reads from the private data folder. The static files of the web
app, the login itself and a bare health check are open. Claude reports the text it is writing with a secret that is good for
its own session and nothing else, and its settings with another one, which is in its environment only.

The browser uses a random name, `<random>.sessionbay.localhost`. The reason is that browsers share the cookies of `localhost`
between all ports, so any local program could receive the login otherwise.

## Other SessionBays

A third kind of caller is another SessionBay that the user connected. It starts `sessionbay bridge` here, which registers with the
daemon and gets a secret that ends with the connection. With it a request reaches only the routes listed in `internal/peer`,
and no new route is open to it by itself. `peer.APILevel` has to go up when one of those routes changes so that an older
SessionBay could not use it.

The SessionBay that connects is the hub. For each server in its ledger it keeps one `ssh` running, whose input and output carry all
requests and WebSockets at once. A browser asks only the hub: `/api/servers/KEY/api/...` is passed on, for the routes on the same
list. What comes back is data from another machine at the address whose login gives a shell, so the hub keeps only expected types,
and drops cookies, redirects and all other headers.

In the pages a session on another server is `KEY~ID`, also in addresses and in the browser's storage. The API client alone takes the two
apart, and puts the key before each id in what it reads (`web/src/lib/serverRef.ts`). The page follows the live list of each connected
server through the hub and makes one list of them.

The hub follows the bell of each server too, whether or not a page is open (`internal/servers/alerts.go`). The other server decides
what is worth an alert and when. The ledger keeps the id of the last bell that was taken over, written together with it, so none
comes twice or is lost. Before anything is sent, the hub looks in the server's live list whether it still waits. The notifier then
sends it like its own, and remembers what was sent.

A server whose `peer.APILevel` is another gives only its live list, its bell and its update.

The hub pings each link every 5 seconds and ends one that does not answer for 15. It looks every 5 seconds whether the clock
jumped or the addresses of the machine changed (`internal/servers/watch.go`), and then checks the links and tries the others at once.

A transport only opens a stream of bytes, or says why it could not and whether to try again. SSH is the first one.

[SECURITY.md](../SECURITY.md) has the limits of all this.

## Tabs and panes

Each pane is the web app in a frame of its own, because the app takes one page per window for granted: its history, its keys, its
title. The window around them has the tab bar, the sidebar and all that belongs to a window, such as the login, updates and
alerts. A window that never had more than one page has no frame. One pane that is left stays in its frame until the window is loaded
again, because it would lose what it has not saved.

- The layout is a tree in the browser's `sessionStorage`, changed only by functions without side effects (`web/src/lib/workspace`).
  It has addresses and names of tabs, and no text of a conversation.
- Window and pane talk through `messages.ts` there, which takes only messages of the same origin and of the expected frame.
- A frame that is moved in the page loads again. So all frames of all tabs are siblings with a fixed order, and only their place on
  the screen changes (`web/src/components/workspace/Stage.tsx`). Dragging panes, once there is such a thing, has to keep to that.
- The window's address follows the pane in use. All frames share one history of the browser, so a pane adds no entries for its
  dialogs.
- The pages may be framed by SessionBay itself and by nobody else (`frame-ancestors 'self'`).

## Keys

`web/src/lib/keys` has the one list of commands that have keys, with their defaults. Every tooltip and menu reads from it, and one
listener in each page hears it. A command that would change nothing leaves its key to the page or the browser. The daemon keeps
only what the user changed (`GET`, `PATCH /api/shortcuts`, one preference for each kind of keyboard); the browser keeps a copy in
`localStorage`, so the keys work before the daemon has answered, and its `storage` event tells every window and pane of a change.

## Browser

The SessionBay daemon owns the native headless Chromium process and talks to it on inherited private pipes. The desktop pane
displays live frames over an authenticated WebSocket. The same page can occupy several panes, with one input owner.
The Chromium process and its authentication extension use a private forward proxy for public or explicitly approved
development destinations. The proxy resolves each destination and dials a checked IP address. Chromium handles TLS.

Headless Chromium requests hardware acceleration. On Linux the isolated child has no X display, so it uses ANGLE
with Vulkan. The daemon account needs access to the GPU render device and a working Vulkan driver for hardware
compositing. Chromium can still render ordinary pages in software. To require hardware compositing in the native
test, run `SESSIONBAY_NATIVE_REQUIRE_GPU=1 go test -tags browsernative -count=1 ./internal/browser -run TestNativeChromium`.
The test checks Chromium's reported compositor and renderer.

DevTools loads the resource bundle pinned to that Chromium installation. Its authenticated WebSocket attaches to the owned
page and relays the supported DevTools commands through the same private pipe.

## Pull requests

Off until the user turns them on. A loop of the daemon then asks GitHub's GraphQL API through `gh`, so SessionBay holds no token
of its own. One query lists the pull requests, and others read their checks ten at a time. The answer is kept in
`pulls-cache.json` in the data folder, with what was already told, so that a restart tells nothing twice. A change rings
through the notifier like any other alert. No agent is involved, so it costs no tokens.

## Where things are

On the machine:

| Place | What |
|---|---|
| `~/.local/bin/sessionbay` | The program |
| `~/.config/sessionbay/config.yaml` | The configuration, with its last backups beside it |
| `~/.local/share/sessionbay` | The ledger, tokens, markers, photos and the optional parts |

In the repository:

| Folder | What |
|---|---|
| `cmd/sessionbay` | The command line |
| `internal/daemon` | Puts the parts together and runs the loops |
| `internal/guard` | Turns a panic into an error, so that one line, session or loop does not end the daemon |
| `internal/api` | HTTP and WebSocket routes, and the guard |
| `internal/peer` | The link between two SessionBays: the bridge, and what it may carry |
| `internal/supervisor` | Starts, resumes, stops and types into sessions |
| `internal/harness` | What is particular to Claude Code and to Codex |
| `internal/claudemod` | The plugin with which Claude reports its settings, and the reader of its reports |
| `internal/agentname` | The name that waits for Claude's hook, and the hook |
| `internal/tmux`, `internal/envelope` | The tmux server, and the private file of a start |
| `internal/chat`, `internal/conversations` | Reading conversations, and finding past ones |
| `internal/watcher`, `internal/marker`, `internal/hooks` | Who waits for the user |
| `internal/agentskill` | The optional skill that tells the agents how to use the command line |
| `internal/notifier` | The bell, web push and ntfy |
| `internal/github` | The user's pull requests, read with gh |
| `internal/store` | The ledger and its migrations |
| `internal/remote`, `internal/tailscale` | The address for the user's own devices: its record and check, and how Tailscale leads there |
| `internal/cloudflared`, `internal/access` | The tunnel of Cloudflare, and the check of Access's token |
| `internal/servers` | The connections to other SessionBays, how SSH opens one, and how one is added |
| `internal/authkeys` | SessionBay's own lines in `authorized_keys` |
| `internal/recovery` | What happens after a reboot |
| `internal/config`, `internal/agentconf` | SessionBay's configuration, and that of the agents |
| `internal/gitview` | Branches and diffs, read only, and whether a folder is a worktree of a session's repository |
| `internal/mail` | Messages between sessions |
| `internal/install`, `internal/service`, `internal/doctor` | Install, service and checks |
| `internal/tracker` | The contract for tickets, and its adapters for Jira, GitHub Issues and the ticket board. See [tasks-contract.md](tasks-contract.md) |
| `internal/tasks` | Installs and starts the ticket board, and publishes its boards |
| `tasks` | The ticket board, in Python. Installed by hand |
| `web` | The web app, and its browser tests in `web/e2e` |
| `packaging` | Building a release |

## Limits of the design

- It is for one user on one machine. There are no accounts, roles or shared views.
- It needs tmux, which is why there is no Windows version.
- It has no workflow. Agents and project folders are data in the configuration, and the user starts everything. Orchestration will
  be built on top of this.
