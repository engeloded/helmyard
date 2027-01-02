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

## Tickets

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
project that has its own folder, such as `CD-5` above, is then never opened in this project's folder: you have to name
the folder yourself.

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
