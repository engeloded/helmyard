# Configuration

SessionBay works without any configuration. When you want to change something, use the Settings page or edit
`~/.config/sessionbay/config.yaml`. Both change the same file, and your comments survive.

Here is a fuller example:

```yaml
agents:
  claude:
    harness: claude
    models: [opus, sonnet]        # the first one is the default
  codex:
    harness: codex
  other-provider:
    harness: claude
    base_url: https://example.com/anthropic
    api_key: { env: OTHER_API_KEY }
    models: [some-model]
default_agent: claude
permissions: ask                  # ask | accept_edits | plan | auto | yolo

projects:
  shop: { folder: ~/code/shop }
  office:
    folder: ~/work/office         # the main folder: it can hold many repositories
    folders: [~/work/billing, ~/oss/forms]  # more folders of the same project

recovery:
  default: resume                 # resume | continue | ask | off

alerts:
  seen_within_minutes: 5          # see below; 0: a visible page is enough
  ntfy: { enabled: true, topic: a-long-random-name }

theme: { palette: bay, clock: true } # seasons | bay | fern | lichen | lagoon | iris | paper | graphite; clock: on Home
```

Every palette but two draws the same cove, each in its season: `bay` at dusk, `fern` in spring, `lagoon` in summer, `lichen` in
autumn and `iris` in winter. `paper` and `graphite` are plain, with no scene. One boat lies in the cove for each open session.
`seasons` follows the year of the browser: `iris` from 1 December, `fern` from 1 March, `lagoon` from 1 June and `lichen` from
1 September, the other way round where its time zone is south of the equator. Day or night is chosen in each browser, in
Settings: day, night, as the system, or by the time (day from 7:00 to 19:00).
The Overview and the login show the whole scene. Elsewhere a small lighthouse stands beside the sidebar's menu, and a chat has
the bay around its message box. How strong that bay is, is `--cove-session-strength` in `web/src/regions.css`.

An agent can have its own `command`, which is how you put a wrapper in front of it. Keys and tokens are never written in the
file. You name a variable, a file or a command that has them, and a file must be readable by you alone (`chmod 600`).

A mistake in the file is refused with its line and the reason. `sessionbay config check` checks it without a restart. Changes
count after a restart of SessionBay, which the Settings page offers. Your sessions keep running.

A finished turn counts as seen when the page of its session is visible and you have typed, clicked, touched or scrolled
there within `alerts.seen_within_minutes` minutes. So a page that stays open on your desk while you are away takes no alert
from your phone. Returning to the page, or any input on it, marks it at once.

The Settings page describes every key. Data is in `~/.local/share/sessionbay`.

## Terminal

```yaml
terminal:
  view: own                     # own | tmux
  history_limit: 50000          # 2000 to 1000000
  agent_screen: normal          # normal | agent
```

These are the defaults, also in Settings, General.

- `view` is what shows a session in the browser: SessionBay's own [terminal](features.md#terminal), or `tmux` for the view of a
  tmux client as before.
- `history_limit` is the lines of history that each session keeps. It counts for new sessions only: one that runs already keeps
  its old limit. A higher `history-limit` of your own `tmux.conf` stays.
- `agent_screen: normal` starts Claude Code and Codex on the normal screen, so that the terminal can scroll, select and search
  what they wrote. `agent` leaves the screen to them; a full-screen agent gets the wheel and keeps its history to itself. It
  counts for agents started from then on. What you set for an agent yourself, in its own settings, the environment or its
  `command`, wins.

On the normal screen neither Claude Code nor Codex offers its side pane. So what SessionBay reads from the side pane is there only
with `agent_screen: agent`.

## Projects and folders

`folder` is the project's main one, and where its sessions open unless you choose another. If several repositories belong to one
project, either give a folder that holds them all, or name the others under `folders`, or both. Settings, Projects has a list for
them, and the browser setup too.

- A session belongs to the project that has its folder, or a folder around it, also from a git worktree of a repository there.
  Of two folders inside each other the inner one counts, whichever project it is of. A worktree belongs where its main checkout
  does, also if it lies in a folder of another project. If you name the worktree itself as a folder of a project, the list shows its
  sessions there, and its tickets stay those of the project of the main checkout, if that has some.
- A folder that is in two projects belongs to the one with tickets, else to the first in the file. You are warned of that.
- A folder that is gone is not offered any more, and you are warned. It stays in the file until you take it out.

## Tickets

A project has no tickets until it names a source: SessionBay Tasks, Jira Cloud or GitHub Issues. The
[Tasks page](features.md#tickets), the ticket names of sessions and the actions work with it. The browser setup asks for the source
of each project and offers SessionBay Tasks, Jira or none. GitHub Issues is chosen in Settings, Projects, or in the file.
Another choice later removes no board and no ticket.

Each project has its own source and login, and several work at the same time. All [folders of a project](#projects-and-folders)
share its tickets. These keys are under `projects.NAME.tasks`, and the project needs its `folder`:

| Key | Default | For | Meaning |
|---|---|---|---|
| `mode` | `off` | all | `off`, `jira`, `github` or `builtin` (SessionBay Tasks) |
| `site` | none | Jira, required | Such as `https://company.atlassian.net`: https, and no path |
| `email` | none | Jira, required | The account that the token is of |
| `token` | none | Jira, required | Where the token is, never the token itself: `{ env: NAME }`, `{ file: PATH }` (`chmod 600`) or `{ command: [...] }` |
| `cloud_id` | none | Jira | Only a token with scopes needs it |
| `my_tickets` | `assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC` | Jira | The JQL query of your own tickets. With `boards` it is held to those |
| `boards` | none | Jira, GitHub | Keys of Jira projects, such as `AB`, or repositories, such as `owner/repo`. GitHub needs at least one. At most 20 |
| `write` | `false` | Jira, GitHub | Lets you change tickets, write comments and make new ones there. SessionBay Tasks does not need it |
| `start_moves_ticket` | `false` | Jira, SessionBay Tasks | A ticket that waits goes to In Progress when you start a session from it. Jira needs `write` too |
| `ticket_pattern` | GitHub: `owner/repo#12`; else the file's `ticket_pattern`, `[A-Z][A-Z0-9]+-[0-9]+` | all | A regular expression that finds the project's keys in the names of its sessions |

### SessionBay Tasks

```yaml
projects:
  shop:
    folder: ~/work/shop
    tasks: { mode: builtin }
```

It needs [its install](install.md#sessionbay-tasks), and a board in a folder of the project, made once with
`sessionbay taskctl project add shop --root ~/work/shop --database`. It shows the boards whose folder is one of the project's or
in one. One board can serve all folders: a session in another folder of the project can be about its tickets too, as long as no
second board of the project has keys with the same start. `taskctl` finds that board there by itself, if the session is about a ticket
of it or the project has no other. In a folder with a board of its own it works on that one: name another with `--project`.
It needs neither `boards` nor `write`.

### Jira Cloud

```yaml
projects:
  shop:
    folder: ~/work/shop
    tasks:
      mode: jira
      site: https://company.atlassian.net
      email: me@company.example
      token: { file: ~/.config/sessionbay/jira-token }
      boards: [AB, SHOP]
      write: true
```

With `boards`, your own tickets are those of these Jira projects, and nothing else of the site is shown or changed. Without it
they are all that are yours on the site.

Jira's token can be one without scopes, which may do what your account may, or one **with scopes**. Reading needs the classic
scopes `read:jira-work` and `read:jira-user`, and `write: true` needs `write:jira-work` too. A token that lacks one is told as that,
and is not taken for a refused login. A token with scopes works only with `cloud_id`.

### GitHub Issues

```yaml
projects:
  tool:
    folder: ~/work/tool
    tasks: { mode: github, boards: [demo/tool] }
```

There is no login here: it runs `gh`, which has yours (`gh auth login`), and only ever asks github.com. It shows your issues of
the repositories in `boards`.

### Sessions and folders

A session can only be about a ticket of its own [project](#projects-and-folders), and the same key in another project is another
ticket. It can start in any folder of the project. The start of a ticket offers the folder that was last used for it, else the main
one or that of its board. Two projects with a source cannot share a folder. Worktrees are known of the repositories that the
project's folders are in, and of those up to four folders below them (the first 2000 folders below each are looked through, and none inside a linked worktree or a
submodule); one that was moved without `git worktree move` needs `git worktree repair`. A session keeps the project that it was
linked in: if its folder belongs to another one after a change of the configuration, or the project has a new name, its ticket is
no more than a key until you link it again.

`start_moves_ticket` moves to the status In Progress, else to the only one that means work under way; with several it stays. One
that is under way or closed stays too, and off, the source is not even asked. GitHub issues have no such status, and a board that
can only be read is not changed: the page says so. As with every change in Jira, somebody else can be faster in the moment between
the look and the write.

### From the older block `tasks:`

Each project has its own tickets, as `projects.NAME.tasks`. The older top-level `tasks:` block, which served all
projects, does nothing now. Give each project whose tickets you want its own block, and say with `boards` which Jira
projects are its own. Before:

```yaml
projects:
  AB: { folder: ~/code/shop }
  CD: { folder: ~/code/office }
tasks: { mode: jira, site: "https://company.atlassian.net", email: you@company.com, token: { env: JIRA_TOKEN } }
```

After:

```yaml
projects:
  AB:
    folder: ~/code/shop
    tasks: { mode: jira, boards: [AB], site: "https://company.atlassian.net", email: you@company.com, token: { env: JIRA_TOKEN } }
  CD:
    folder: ~/code/office
    tasks: { mode: jira, boards: [CD], site: "https://company.atlassian.net", email: you@company.com, token: { env: JIRA_TOKEN } }
```

Without `boards` a project lists the tickets of every Jira project. One whose key starts with the name of another
project that has its own folder, such as `CD-5` above, never opens in a folder of this project by itself: give that project
its own tickets, as above.

### Actions

`actions` are the buttons of a ticket, and without any a ticket has none. Each starts a session for it. The first that matches
is the main button, the others are in the ticket's menu.

```yaml
actions:
  fix:
    label: Fix it
    for: { type: Bug }
    prompt: "Fix {key}: {title}"
```

| Key under `actions.NAME` | Default | Meaning |
|---|---|---|
| `label` | the name | The button's text |
| `for` | every ticket | All given conditions must hold: `type`, `project`, `label`, `status`, each one value or a list. `project` is the project's name here, its board, or the part of the key before the number |
| `prompt` | `{key}` | The prompt, which you can edit before the start. One text, or one each as `claude` and `codex`. It takes `{key}`, `{url}`, `{type}`, `{project}` and `{title}`. Other people write titles and types, so these could steer the agent |
| `agent` | the default agent | The agent that starts |
| `after_reboot` | `recovery.default` | `resume`, `continue`, `ask` or `off`, for its sessions |

## Pull requests

There is nothing about them in the configuration file. Turning them on or off is a button in Settings, General, kept with
SessionBay's data. gh is found like the other programs of a session, and `GH_HOST` picks another host than github.com.

## The address

`listen` is the IP address and port that SessionBay answers at, `127.0.0.1:7171` by default, so on this machine only. With one address
of your network, such as `10.8.0.20:7171`, it answers there and on this machine. `sessionbay network` asks and writes it for you, checks
that it works, and else goes back. The traffic there is plain HTTP: [SECURITY.md](../SECURITY.md#do-not-expose-it-to-the-internet)
says what that means. HTTPS is described in [Remote access](remote-access.md).

## Connected servers

Open **Settings → Servers → Add server** on the hub. Enter an SSH config alias, `user@host`, or `ssh://user@host:2222` for a
custom port. SessionBay must be running on both machines. The browser uses the hub’s SSH configuration and can relay OpenSSH prompts
over HTTPS or loopback, including host verification, passwords, passphrases and keyboard-interactive authentication. Verify the
fingerprint before trusting a new host. Prompt responses are used for enrollment and are never saved.

By default SessionBay shows the exact path and restricted line for the remote account’s `authorized_keys`. Approve it to make
the change. The private key stays on the hub. Choose **Use existing SSH setup** to reuse the hub’s credentials without installing a
key. Reconnects must always work without prompts, including authentication to any jump host.

Sessions shows live sessions and recent work from the connected server, with its name. You can open sessions and type into them
from the hub. New, Resume and History have a server selector. Projects and activity on the home page belong to the hub.

For terminal use, run `sessionbay servers add my-vm` on the hub. The CLI accepts an SSH config alias, `me@my-vm`, or
`ssh://me@my-vm:2222` for a custom port, and asks before adding the restricted key.

A session says that it needs you through the hooks of Claude Code and Codex. If they are not installed on the other machine,
`sessionbay servers add` and `sessionbay servers` say so and print the command for it, which you run on the first machine. Nothing installs
them without you.

| To | Run |
|---|---|
| See the connections | `sessionbay servers`, or Settings, Servers |
| End one, here | `sessionbay servers remove NAME`, with the name that `sessionbay servers` shows, or Remove there |
| See who may use this machine's SessionBay | `sessionbay peers` |
| End that, on the machine itself | `sessionbay peers remove NAME` |

Questions, finished turns and usage limits of a connected server come to the bell of the main one and, as set there, to your phone,
with the server's name:

- After a lost connection, or when the main server was off or asleep, the bell gets what it missed. Push goes out only for what
  still waits, and once. What already waited when you added the server is in the bell and does not ring.
- **While the main server sleeps or is off, it sends nothing.** If it is a laptop, alerts come after you open the lid. Keep it
  awake, or keep push or ntfy of the other server on too.
- If both servers send alerts to the same device, you get two.
- The switches of the kinds of alert (in the bell) of both count. The other server decides what rings there, so a kind that is
  off there never reaches the main one. Of what does, the main one shows and sends only the kinds that are on there.
- The bell must be on at the connected server (`alerts.browser`), which it is by default. It keeps its last 50 alerts, and
  the main one the last 25 of each server.
- Dismissing an alert on the main server does not dismiss it on the other one.

When one of the two SessionBays is too old for the other, the page says which one. Until you update it, you see what runs on that
server and get its alerts, but cannot open or start sessions there. If the connected one is older, Settings, Servers can update it.
Two different releases that still fit each other work as usual.

When a server cannot be reached, such as while your VPN is off, the filter of the session list shows an icon. Which one and why,
with "Try again", is said on Overview and the Sessions page, on the page of each of its sessions, and in the list once you choose
that server:

- A connection that dies without a word is noticed within about 20 seconds. Until then, what you do there waits. After that it is
  refused at once.
- SessionBay tries again by itself, after 1 second, then 2, 4 and so on up to once a minute, for as long as it takes. It tries
  within 5 seconds when the main server wakes up or gets another network address, as when a VPN goes on. If a click or such a change
  comes while an attempt is under way, that one has 3 seconds in all, and then a new one begins. When the network changes again and
  again, each attempt gets more time than the one before, up to 27 seconds.
- A refused key is not tried again by itself, because that can lock an account. SSH never asks for a password here.
- Its sessions stay in the lists, marked as out of reach. An open terminal or chat goes on when the server is back, and what you
  typed into the message box stays. Keys typed into a terminal are not kept: the page says when some were lost.

And about the connection:

- `--use-my-ssh` makes no key and changes nothing on the other machine. Your own SSH setup must then work without typing, also for a
  program in the background, which may not reach your SSH agent.
- A jump host in your SSH configuration is used too, and must also let a program in the background through.
- After a lost connection SessionBay tries again by itself. After a refused key it does not, since that could lock your
  account, nor after a change of its line in `authorized_keys` there. A machine that shows another host key gets no key at all, so
  that is tried again once a minute: another machine can have that address while your VPN is off. `sessionbay servers` says what is
  wrong.
- You may narrow the line in `authorized_keys` further, with `from="10.0.0.0/8"`, `expiry-time="20300101"`, `no-pty`,
  `no-port-forwarding`, `no-agent-forwarding`, `no-X11-forwarding` or `no-user-rc`. It must keep `restrict` and its command as they
  are. With any other option or command the bridge is refused, and `sessionbay peers` warns of the line until you correct or remove it.
- `expiry-time` only stops new logins: SSH does not end one that is open when the time comes. `sessionbay peers remove` ends it at once.
