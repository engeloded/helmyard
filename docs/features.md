# Features

What SessionBay does, part by part. The [guide](https://engeloded.github.io/sessionbay/guide.html) shows how to use it, with pictures.

## Home

The home page starts with what's waiting for you, then what has finished. Below that is the progress that sessions report, if any,
and then the other live sessions, each with the latest line its agent wrote, grouped by epic, ticket, chosen name or parent session. A session in no group stands on its own, and one that an agent started stands below the one that started it.
The lists indent two levels below the first session of a group. A deeper one says its level, such as `↳3`, and on hover the whole way to it.
You can choose the group yourself, when you start a session or with **Move to group** in its menu: a group that is there, a new name, or none. What you choose goes before the epic and the ticket.
The menu of a group also starts a session in it, and **End sessions** ends several at once, after you have seen and ticked which. The idle ones of the list can be ended the same way.
Your projects are there too, with one click to start an agent or a shell in each.

`Ctrl+K` (`Cmd+K` on a Mac) finds sessions, projects, pages, settings and actions. History keeps every session and can be
searched. Resume lists the past conversations that Claude Code and Codex have on this machine, including ones you never
started from SessionBay, and continues the one you pick.

## Progress

Overview shows the steps, current status, blockers and links that sessions or scripts report. Ask an agent to run
[`sessionbay progress`](command-line.md#reporting-progress) at the milestones you want to see. Agent reporting is optional and
uses extra model tokens for the instructions and tool calls. Reading reports in Overview or posting from a script does not
call a model.

## Skill for agents

An optional [skill](command-line.md#the-skill-for-agents) tells Claude Code and Codex what SessionBay is and how to
use its `sessionbay` command, so that they can find, message and wait for your other sessions, and start or stop sessions, also
without being asked. They are told to report progress only when you ask. The setup, Settings > Agents and
`sessionbay skill` add and remove it for each agent. Only you add it, and updates of SessionBay then keep it current. It uses about 90 tokens in every session of that agent, and more when the agent reads it. Each message to another session and each session that it starts uses far more.

## The states of a session

| State | When | Its mark |
|---|---|---|
| needs you | The agent asks a question, a permission or for a plan to be approved | amber diamond |
| finished | Its turn ended and you have not looked since, or you marked it unread | orchid square |
| running | It works, or a subagent or background command of it runs | lit disc |
| idle | None of these | empty ring |

A plain shell, or an agent of which nobody can tell, is shown as open. A question stays "needs you" until it is answered, also
after you looked at it. A finished turn is seen once the page of its session is open, visible and
recently used (you typed, clicked, touched or scrolled there within
[`alerts.seen_within_minutes`](configuration.md), 5 by default; 0 asks for a visible page only): it then counts as idle on every
device, it sends no alert if none has gone yet, and its pop-up on the device where you look closes. What was sent through ntfy
stays.

A session is running while its agent works, while a subagent of it works and while a command that it or a subagent left in the
background runs, however long that takes. Claude Code is called again when that ends, so its finished turn is told then. Codex
is not, so its finished turn is alerted at once. The session shows as running all the same, and as finished once the command ends,
unless you looked at it meanwhile.

**Mark unread** in the menu of an idle session puts it back in finished, as your own reminder: however its last turn ended, and
also after a restart. It sends no alert. It stays until you open the session or the agent works again, and does not show while the agent asks.

## Overview and Sessions

Overview puts sessions that need you first, then finished turns and any reported progress. Each section can be folded.
A wide window keeps the full session list in the sidebar beside the page:

- What needs you is on top: first the agents that ask something, then those that finished their turn. A session that waits
  moves up, and returns to its place once you answered or, after a finished turn, looked. The others keep their order.
- `F6` goes from the page to the list and back. There, the arrows and the first letters of a name find a session, and
  `Escape` returns to the open one. In a terminal, `F6` belongs to the program that runs there.
- The sidebar collapses to a narrow column of initials. In a narrow window it opens over the page.
  Drag the right edge of the open sidebar to change its width; a double-click there goes back to the default.
- Once the title of a section or group in the list has scrolled away, it stays at the top. Press it to fold what is under it.
- On a phone, open **Live sessions** from Overview. The way back from a session leads to that list and says how many others wait.
- With two [projects](configuration.md) or more, or with [connected servers](configuration.md#connected-servers), a button on
  top of the list, **All sessions** until you choose, opens a menu that shows those of one project, of one server, or both,
  with a count for each. **X** shows all again, and a note says how many more need you while some are hidden. The choice is
  kept in this browser.
- A session belongs to the project whose folder holds its folder, the deepest such one, also from a git worktree of it
  elsewhere. A group is where its lead is, and without a lead where its oldest session is. Those of no project are under
  **No project**, which is there while there are any, also what waits from a session that SessionBay did not start.
  A connected server
  with an older SessionBay does not tell projects, so all its sessions are there until you update it. Projects of one name on several servers count as one. **New session** starts in the chosen project's folder, and under
  **No project** in a folder of none.
- The folder field of **New session** is one list: the folders of the chosen project by last use, its git repositories that
  have no session yet (found up to three levels below its folder), other recent folders and home. Only folders that are there
  are listed, and a worktree is marked. Type words to search, or `/` or `~/` to complete a path with Tab. Any path can be typed,
  and **Browse folders…** walks the machine. On a phone the list fills the screen.
- With connected servers, each row names its server.
- A server that is offline has an icon on that button and in its menu, and in the collapsed sidebar. **Try again** is
  below it in the menu. Choose the server to see why it is away. The page of one of its sessions says the same. Overview and
  the Sessions page say it under their own filter.

Use **Rename** in a session's menu to change its name. **Restart** is available from the menu and from **Session actions**
once an agent has a conversation. It starts the idle agent again in the same conversation without sending a message.
**End session** stops the agent and closes its terminal. A conversation that has started can be resumed later.

## Tabs and split panes

One window can hold several sessions, on a computer and in any window at least 768 pixels wide:

- A tab is a fresh view of SessionBay. The + opens one, a double-click or `F2` renames it, and a dot says that a session in it needs you.
- A tab splits into panes, beside or below each other, as often as there is room. Drag the line between two of them, or use the
  arrow keys on it. A double-click gives both the same size.
- Drag a session or a page onto a side of a pane to split it, or onto its middle to open it there. A pane is dragged by its header,
  to a side, onto another pane to swap them, or to the tabs. Tabs are dragged to reorder them, or into a pane to join them;
  their menu moves them too. The button Move to a new tab in a pane's header does that at once.
- Split in the header of a session puts another session next to it, its editor, or its Chat beside its terminal. From there it
  also moves to a tab or a window of its own.
- The menu of a session, also with the right mouse button, says where it opens. Ctrl or Cmd with a click opens a tab, and Shift
  with a click a window.
- New window, beside New session in the open sidebar, opens another SessionBay with tabs of its own.
- A session is in a window once, so opening it again goes to it. Closing a pane or a tab never stops a session.
  A session that you end takes its panes with it.
- Changes in the settings that you did not save are asked about before their page closes or loads again.
- A reload brings the tabs and panes back. Each window of the browser has its own.

## Keyboard shortcuts

These work in an ordinary browser tab, in a terminal too. Outside a Mac, and in VS Code, use the ones with `Alt+Shift`
(on a Mac in VS Code, `Control+Option`).

| What | Mac | Windows and Linux |
|---|---|---|
| Split right, split down | `Cmd+D`, `Cmd+Shift+D` | `Alt+Shift+D`, `Alt+Shift+S` |
| Enlarge the pane, and back | `Cmd+Shift+Enter` | `Alt+Shift+Enter` |
| Previous, next pane | `Cmd+[`, `Cmd+]` | `Alt+Shift+[`, `Alt+Shift+]` |
| Pane on that side | `Control+Option+arrow` | `Alt+Shift+arrow` |
| New tab | `Cmd+Option+T` | `Alt+Shift+T` |
| Close the pane | `Cmd+Shift+X` | `Alt+Shift+W` |
| Bring back what was closed | `Control+Option+Z` | `Alt+Shift+Z` |
| Tab 1 to 9 | `Control+1` to `9` | `Alt+Shift+1` to `9` |
| New window | `Control+Option+N` | `Alt+Shift+N` |
| Search or start anything | `Cmd+K` | `Ctrl+K`, in a terminal `Ctrl+Shift+K` |
| To the list of sessions, and back | `F6`, not in a terminal | `F6`, not in a terminal |
| Open this list in Settings | `Cmd+/` | `Ctrl+/`, not in a terminal |
| Rename the tab that has the focus | `F2` | `F2` |
| Find in the terminal | `Cmd+F` | `Ctrl+F` |
| To the message before, the next one (terminal) | `Cmd+Up`, `Cmd+Down` | `Ctrl+Up`, `Ctrl+Down` |
| Full screen of the terminal | `Cmd+Shift+Enter` with one pane, `F11` | `F11`, `Ctrl+Shift+Enter` with one pane |
| Send now, also what is queued (Chat) | `Cmd+Enter`, `Control+Enter` | `Ctrl+Enter` |

The installed app on a Mac also has `Cmd+T`, `Cmd+W`, `Cmd+Shift+T`, `Cmd+N`, `Cmd+1` to `9`, `Cmd+Option+arrow` and, for the
previous and next tab, `Cmd+Shift+[` and `]`. In a tab the browser keeps these. The `Control+Option` keys work for the commands of
tabs and panes, though VoiceOver and some window managers take them first.

Settings, Keyboard, changes them: add keys, remove them, or give them to a command that has none, such as moving a pane to a
new tab or window. It says when another command has the keys, or when the browser or the system keeps them. Changes count at
once in every window of this browser, and are kept on the server for each kind of keyboard; other browsers get them at their next
load. Copy, paste and the keys that move within a list or a text stay as they are.

## Chat

Chat is a readable view of a running agent. Messages appear as they are written, tool calls are folded, and edits are shown
as diffs. You can:

- write to the agent, attach photos, queue messages while it works, and stop it (escape sequences and control characters in
  pasted text are taken out)
- start a line with `!` to run a shell command, as in the agent's own terminal (Claude then answers it, which costs a turn)
- answer its questions and permission requests, and approve a plan or send it back
- change the model, reasoning effort and permission mode in Chat while an agent works. Models that require a restart
  are available after the turn. Claude also needs to finish the turn if its permission shortcut would pass through a
  mode more permissive than the current and requested modes. When the agent asks before it changes the model, such as
  because the next answer would cost more, Chat shows its question and changes nothing without your yes.
  A text that was typed in Terminal and not sent stays there with Claude, which then changes the model without that
  question. With Codex, send or delete the text first
- see the model and permission mode that the agent has now, also when you changed them in the terminal during a turn
- use the agent's own slash commands, skills and MCP server menu
- follow its subagents and the commands it has running
- edit an earlier message and go on from there

Chat shows forwarded Codex tool images inline when the conversation contains their bytes. Tap or click a photo to open it.
These photos are available after reload. A local path in a message stays text.

Underneath it is still the real Claude Code or Codex in a terminal. You can switch between Chat and Terminal at any moment.

## Terminal

The agent's own screen, in a terminal of SessionBay's own. tmux runs underneath and stays out of sight. The terminal has the
colours of your palette, by day and by night, and no status line or copy mode of tmux. A session can be a plain shell, without an
agent. You can also attach from your own terminal: the session's menu gives you the tmux command.

On a computer:

- It scrolls as any page does, with the wheel, the trackpad or the scrollbar. New output does not move you while you read
  further up: a button says how many lines are new and goes to the end. A program that draws full screen, such as `vim` or
  `less`, gets the wheel itself.
- The history is all there after a reload, on another device or after a lost connection. It starts with the last 5,000 lines, and
  the rest is loaded when you scroll to the top, open the search or select all. How much a session keeps is a
  [setting](configuration.md#terminal), 50,000 lines by default.
- Selecting only selects, and a drag past the edge scrolls on. `Ctrl+C` or `Cmd+C` copies and ends the selection. Without one,
  `Ctrl+C` interrupts as usual. `Ctrl+V` or `Cmd+V` pastes, photos too, and you can drop a photo on the terminal. A right click
  opens a menu with Copy, Paste and Select all.
- `Ctrl+F` or `Cmd+F` searches the history, with match case, whole words and regular expressions, and marks on the scrollbar.
  `Enter` goes up, `Shift+Enter` down.
- The row over the terminal shows which of your messages the text belongs to. Its buttons, or `Ctrl`/`Cmd` with `Up` and `Down`,
  go from one message to the next. A click on the message goes to its start. The messages come from the conversation that Chat
  reads. In a shell the same works for commands, if the shell marks them with OSC 133: those marks do not survive a reload.
- File names are links to [VS Code](#vs-code-in-the-browser), where it is installed. Web addresses are links too. The name is
  not checked: a link can point at a file that is not there.
- `F11` or `Ctrl`/`Cmd+Shift+Enter` is full screen. The keys of search, jumps and full screen are
  [yours to change](#keyboard-shortcuts). The menu has the text size, reconnect, pause, download and clear.

On a phone, a message box and one row of keys stand under the terminal:

- The box grows with your text, and you can add a photo. The round button says **Send** with text in the box, **Stop** (`Escape`)
  while the agent works and the box is empty, and **Enter** otherwise, which confirms a dialog.
- The row has `Esc`, `⇧Tab`, `Tab`, `Ctrl`, the up and down arrows and `⋯`, which opens left and right, `Home`, `End`, the page
  keys, `Alt`, `Esc Esc` and the text size. Arrows and page keys repeat while held.
- `Ctrl` and `Alt` hold on. One tap arms the next key from the phone's keyboard, a held finger keeps it down for several, and two
  quick taps lock it. While `Ctrl` is armed, the row offers the usual keys by name, such as `C` to interrupt.
- Codex quits at `Ctrl+C` or `Ctrl+D` with an empty prompt, so while it is idle these ask for a second tap.
- A swipe scrolls and glides. A long press selects a word, dragging on extends it, and two handles correct it. Copy, Select all
  and Cancel stand next to the selection.

The terminal can differ from what tmux itself draws in a few rare cases, such as a scroll region that does not start at the
top, until the screen is next taken anew, for instance after a resize.

The browser's view of a tmux client, as SessionBay had before, is still there: set **Terminal in the browser** to tmux in the
Settings. It is also used with a tmux older than 3.2 and with a [connected server](configuration.md#connected-servers) that
runs an older SessionBay.

## Names

A session and its agent's conversation have one name. Rename either, in SessionBay or with `/rename` in the agent, and the other
follows, also when the conversation was renamed while the session was closed. Shell sessions have only the label. Some limits:

- A running Claude Code shows a name given in SessionBay from your next message on. That way it costs no tokens. One that was
  already running when you updated SessionBay gets it at its next start.
- An unlabeled session can take the title Codex generates. A name given in SessionBay takes precedence while the rename is
  pending. An open Codex keeps the old name at the bottom of its screen until it is resumed.
- A closed Claude conversation renamed in SessionBay gets the name when you resume it here. A rename made outside SessionBay that
  is buried deep in a long transcript can take until the conversation runs again to show in SessionBay.
- Neither agent can remove a name, so an empty label stays in SessionBay only.
- With Claude Code, this needs version 2.1.94 or later.

## Git

The side panel of a session opens when you ask for it. It shows the branch, the changed files with their diffs and the last commits. It opens at the
repository where the agent last edited. It can also compare with the point where the branch left the main one. SessionBay only
reads git here. The panel also has what happened to the session and the sessions that belong with it, such as all that started it,
the outermost first.

A session links to a pull request when its conversation records one confirmed creation URL. SessionBay checks the recent
conversation the first time and remembers what it found as the conversation grows. A rewind or replacement of the transcript
can change what can be confirmed. If several pull requests were created or the URL is outside the part that was checked, use
Attach PR. You can replace or remove an attachment. Open in SessionBay opens its details, and Open on GitHub opens a browser tab.

## Tickets

A project can show its tickets on a Tasks page, from Jira Cloud, GitHub Issues or SessionBay Tasks. A project has none until you
[choose its source](configuration.md#tickets). On the page you can:

- see the tickets as a **list** or in **columns**, grouped by state or by any field; as a **tree**, where what holds others stands
  above it; or in **order**: what can start now, and what comes after it. What waits for a ticket that is not listed never counts
  as ready, and where the source does not tell all, the page says so
- filter by words and by the values of the tickets. Labels with a prefix, such as `area:web`, are a field of their own. Filters,
  view, groups and sorting are in the address
- open a ticket, change it, comment on it and make a new one, as far as its source and your login allow. Jira and GitHub need
  `write` for that
- change many tickets at once, at most 100
- start a session from a ticket with one of your [actions](configuration.md#actions), and link a session to a ticket by hand
- use the keyboard: `?` lists the keys

A change is only made if the field still has the value that you saw; else the page shows both and you decide. With Jira and GitHub,
what somebody changes in the instant between that look and the write is overwritten, and the source's history keeps it.
SessionBay Tasks compares and writes in one step. It asks you before it changes a ticket that is being worked on.

SessionBay Tasks is [installed by hand](install.md#sessionbay-tasks), and its boards have settings of their own behind the gear of
the page. [How it works](tasks-design.md) describes it.

### What each source can do

| | SessionBay Tasks | Jira Cloud | GitHub Issues |
|---|---|---|---|
| Boards | its projects | my tickets, each project of `boards` | my issues, each repository of `boards` |
| Change | everything a ticket has: title, type, status, priority, component, effort, labels, models, what it waits for, text | title, status, priority, labels | title, status, labels, assignees, text, milestone, parent, sub-issues, blocked by |
| New ticket | yes | in a project, for types that ask for no more than the form has | in a repository |
| Comments | none | read and write | read and write |
| History | its log, kept since the board had one; boards in files have theirs in Git | changelog | timeline |
| Closed tickets, search in all texts | yes | in a project | in a repository, my issues too |
| Many at once | all or none | one after the other | one after the other |
| Merge, split, order in an epic | yes | no | no |

**Relations on GitHub.** `depends_on`, `members` and `parent` can be changed: an entry is `owner/repo#12`, or `#12` in the issue's own repository.
What is added has to be in one of `boards` or in the changed issue's own repository, and anything else is refused before GitHub is asked. What
is there can be taken away wherever it is. A sub-issue that has another parent is not moved by adding it: its own `parent` is changed for that.
In a repository the open milestones can be chosen. "My issues" spans several, so there the title is typed and looked up. GitHub's Projects are
not part of this.
Of an issue in none of `boards` only the key and the address are shown, not its title or status.
While it is open it still counts as what blocks an issue, and it counts among the closed sub-issues once it is closed.

A list that a source cuts short says so on the opened ticket: its sub-issues, what it waits for, what it blocks and its history.
A board has no such mark. Where a repository has more than 100 open milestones, the title is typed and looked up, and
where a project of Jira has more ticket types than the 20 that are looked at, the board says so.

A repository that was renamed or transferred has to be named anew in `boards`: GitHub follows the old name everywhere but in a
search. Until then its board says the new name and cannot be used, and nothing is written there.

A login that may not do something on one ticket does not get it offered there. In a repository of others you can change your own issues, one
at a time.

## Pull requests

SessionBay can show your open pull requests on GitHub and those that wait for your review: which failed, which can be merged,
which still run their checks and which wait for something else, with the names of the failed checks. It is off until you turn
it on in Settings, General, or on its page. It reads them with [gh](https://cli.github.com), so gh has to be installed and
logged in on the machine that runs SessionBay. Without gh there is nothing of it to see. It only reads: it merges, approves and
re-runs nothing.

It tells you when checks fail, when a pull request can be merged and when somebody asks for your review. Each of these is a
kind of its own under "Notify me about". The first read is silent, and one that is ready has to stay so for a moment before it
rings. Select a row or follow a notification to open the pull request details in SessionBay. Close the details to return to
the list with its filter. Use **Open on GitHub** to open the pull request in a new browser tab.

GitHub is asked every five minutes, every minute while checks run, and when you press the button on the page, which counts
once in ten seconds. The list has the 50 pull requests that changed last. Connected servers do not pass their pull requests on.

## Alerts

SessionBay tells you when an agent asks something, when it has finished and waits, when a usage limit has paused it, and when
a new browser logs in. A question or a dialog alerts at once, and a finished turn two minutes after it ended, unless you have
looked. An alert about a dialog of Claude Code can say only that it waits for your answer: Claude tells what it is about some
seconds later. A request that was refused by a rate limit alone, which names no time, shows on the session at once and alerts
only when the agent still stands there after five minutes. The alert can come as a browser notification, as web push to your
phone, or through [ntfy](https://ntfy.sh). Web push is off by default and needs a page that the browser trusts: HTTPS, or
localhost on the machine that runs SessionBay. ntfy needs neither, so it is the quickest way to reach a phone. The Settings
and the setup show whether push works on the device you hold, and send a test. The bell speaks of push only when it needs
you. By default a web push pop-up says only that a session needs you, has finished or is paused, what happened to a pull
request, or that a new device logged in. Turn off "Hide details in pop-ups" to read the names, titles, questions and folders
there.

With [connected servers](configuration.md#connected-servers), the main one also tells you what waits on the others.

You choose what you hear about, in the bell under "Notify me about" or in Settings, Notifications: questions, permission
requests, plans, finished turns, usage and rate limits and messages between sessions that did not arrive, and with [pull requests](#pull-requests) on, their three kinds. All
are on at first. A switch
counts at once and on every channel, for who uses this SessionBay on any device. It is read when an alert is due, so a finished
turn that you turn off within its two minutes does not ring. Turning a kind on again rings for nothing old, and bells that rang
before stay until they are answered or dismissed. A new device that logged in, and a change of the
address for your devices, are always told: no switch silences them. The home page still shows what waits. Its recent activity is made from the
bell, so questions and finished turns of a kind that is off are missing there.

On a Mac, notifications show only after you allow the browser in macOS too: System Settings → Notifications → Google Chrome, or
the browser you use. An app installed from Chrome counts as Chrome.

A running Codex session shows its quota usage in the session header. SessionBay
reads that from what Codex wrote in the session's own file, so it is as old as the session's last answer.

## On a phone

The pages are made for a phone as much as for a desktop. Over HTTPS you can install SessionBay as an app from the browser's menu. You need a way to reach
your machine from the phone first. [Remote access](remote-access.md) says how.

## Recovery

After a reboot, SessionBay reopens the sessions that were open, each in the same conversation and with the model, effort and
permission mode that it had last, also when you changed them in the terminal. A Claude session on the default model stays on that
model when the default changes. By default they wait for you.
You can also have them told to go on (the words are yours to edit in the Settings or as `recovery.prompt`), be asked for
each one, or leave them closed. This can be set for everything or for one session. An agent that crashed is listed with a
Resume button and is never restarted behind your back.

## VS Code in the browser

You can install VS Code next to SessionBay and open a session's folder in it, under the same login. In the installed app it
can have its own window, or a [pane](#tabs-and-split-panes) next to the session.

This is Microsoft's
program under Microsoft's license, and you have to accept that license first. Its web views load from a Microsoft
address, and that request seems to include the address of your SessionBay page. Leave it out if that bothers you.

In **Settings → General → VS Code in the browser**, use **Check for updates** to ask Microsoft for a stable release.
The background check follows the **Look for new releases** setting. Finding a release shows an offer, with no download
until you confirm the exact version and accept its license. You can dismiss the popup and check again in Settings.
Updating restarts VS Code and ends its terminals. The settings, extensions and project files stay, and SessionBay and
its agent sessions keep running. Settings shows the result and lets you retry a failed update.

A session often starts in a project and then works in a git worktree of it. The buttons of a session then open that
worktree and name it. The arrow beside them lists the worktrees of the repository, as git does, the one git last wrote in first, and what you pick there is
kept for the session, until you pick **Automatic** again.

By itself SessionBay takes the worktree that the agent's latest tool ran in, or else the one where it or one of its subagents
last changed a file with its editing tools, or else the session's own folder. It reads no text of a command, so an agent
that stays in one folder and works in another only through the shell is not seen: pick that worktree from the list. A
worktree in a temporary folder is taken only when you pick it. Of subagents, the 20 that wrote last are looked at, up to
64 MB, and of a very long conversation only the end.

## Browser

Install Chromium in **Settings → General → Browser** or during setup. Open **Browser** on a desktop from navigation, Search,
or the workspace picker. Each Browser pane has its own page and history. Reconnecting to that pane keeps its page while it
is still open on the daemon. Panes with the same network scope can share Chromium and its profile.

Enter an address such as `example.com` or `localhost:3000`, then press Enter or **Go**. Bare public names use HTTPS and
bare local development names use HTTP. **Back** and **Refresh** act on the page. **DevTools** opens the matching Chromium
inspector inside the pane.

The page runs in Chromium on the SessionBay host. `localhost:3000` reaches port 3000 on that host, including when you open
a pane beside a connected server's session. The address bar asks before opening a local development origin. Public browsing
and development origins have separate Chromium profiles and network scopes. Switching scopes starts a new history in that pane. If a
site opens a sign-in window, Browser may show it inside the same pane. **Return** brings the original page back.

## Settings and looks

Everything can be changed on the Settings page, including the global settings of Claude Code and Codex themselves: model,
effort, permissions, MCP servers and instructions. There are six color palettes, each in light and dark.
