# Helmyard

Run your AI coding agents from one web page. Helmyard starts Claude Code and Codex on your own machine, lets you answer
them from your desk or your phone, and brings them back after a reboot.

**Why the name?** The helm is where you steer a ship, and a yard is where ships are kept. Helmyard is where you steer
your fleet of agents. It has nothing to do with Helm, the Kubernetes tool.

I've been working on a much bigger project, which I'll show some day. While building it I ended up writing my own
framework for working with AI agents. I pulled that part out and I'm publishing it, because I wanted to use it at my day
job too, and because I think others will enjoy it.

What you get here is the first part: sessions, chat, alerts and recovery. A lot of the original framework hasn't moved
over yet, mainly the orchestration, where agents work through a series of steps. See
[what is missing](#what-is-missing).

> **A login to Helmyard is a shell on your machine.** Read [Security](#security) before you open it to anything beyond
> localhost.

[On your computer](#on-your-computer) · [On your phone](#on-your-phone) · [Install](#install) ·
[First run](#first-run) · [Features](#features) · [Configuration](#configuration) ·
[Remote access](#remote-access) · [Security](#security) · [Command line](#command-line) · [macOS](#macos) ·
[What is missing](#what-is-missing)

## On your computer

One page for all your agents, with the conversation, the terminal and what changed side by side.

https://github.com/user-attachments/assets/943a09eb-5395-4ff4-82e5-e8a75e5d7627

_Recorded with made-up projects and stand-in agents, without a model._

**Home** shows what needs you first, then what is running.

![The home page: a clock, one session that waits for an approval, the live sessions and the load of the machine](docs/media/home.jpg)

**Chat** shows a plan or a question as a card that you answer.

![A plan in Chat with the choices to approve it, beside the branch and the timeline of the session](docs/media/chat-plan.jpg)

**Terminal** is the agent's own screen. The panel beside it has the branch, the changed files and the last commits.

![The terminal view of a session, beside the panel with a changed file](docs/media/terminal.jpg)

**New session** takes an agent, a model, a permission mode, a folder and a first message.

![The dialog for a new session over the home page](docs/media/new-session.jpg)

**Settings** covers the app and the agents' own global settings.

![The general settings: colours, clock and how sessions are grouped](docs/media/settings.jpg)

## On your phone

The same sessions from wherever you are. Over HTTPS it installs as an app and can send you alerts.

https://github.com/user-attachments/assets/2ff821d7-b631-442c-9841-09e316d4b8f9

**Home** shows what needs you first.

![The home page on a phone: one session waits for an approval](docs/media/phone-home.jpg)

**Chat** is the conversation, with what the agent changed.

![A conversation on a phone with the change to a file and the agent's summary](docs/media/phone-chat.jpg)

**A question** of the agent is a card that you answer.

![A question with its choices on a phone](docs/media/phone-question.jpg)

**A plan** waits for your approval.

![A plan on a phone that asks for approval](docs/media/phone-plan.jpg)

**Terminal** is the agent's own screen, with the keys a phone lacks.

![The terminal of a session on a phone, with a row of keys below it](docs/media/phone-terminal.jpg)

**New session** works the same as at your desk.

![The form for a new session on a phone](docs/media/phone-new-session.jpg)

## How it works

Helmyard is one program that runs as a service of your user. Each agent runs in its own tmux session on your machine, with
your files, your tools and your own Claude or Codex login. Closing the browser, restarting Helmyard or upgrading it
doesn't touch them.

There is no Helmyard server and no Helmyard account. The conversations stay in the files where Claude Code and Codex
already keep them. If you want the internals, read [docs/architecture.md](docs/architecture.md).

## Install

You need:

- Linux on x86_64 with a systemd user session, or a Mac with an Apple or Intel processor
- tmux 3.2 or later, bash, and curl for the installer
- Claude Code, Codex or both, installed and logged in
- git, if you want to see what the agents changed
- Python 3.11 or later, only for the optional ticket board

Then run this as yourself. It refuses to run as root.

```sh
curl -fsSL https://github.com/engeloded/helmyard/releases/latest/download/install.sh | sh
```

The script downloads the newest release, verifies its checksum and, once releases are signed, its signature, and runs the
installer inside. The program goes to `~/.local/bin/helmyard` and the service starts, now and at every boot. That is all it
installs. If tmux is missing or too old, it shows the command of brew, apt, dnf or pacman that gets it and runs it only if
you say yes. Without a terminal it asks nothing. It never installs Homebrew.

For unattended installs pass flags after `sh -s --`, such as `--hooks` or `--vscode --accept-vscode-license`. `--dry-run`
only shows what would happen:

```sh
curl -fsSL https://github.com/engeloded/helmyard/releases/latest/download/install.sh | sh -s -- --dry-run
```

If you prefer to do it by hand, take the archive for your system and `SHA256SUMS` from the
[releases page](https://github.com/engeloded/helmyard/releases), check the sum, unpack and run `./install.sh`.
[docs/releasing.md](docs/releasing.md#what-is-checked) says how to verify the signature, `SHA256SUMS.sig`.

### Updates

Helmyard asks GitHub every six hours whether there is a new release. When there is one, the app shows it with a link to its
notes. Nothing is installed until you press Update or run `helmyard update`. Your sessions keep running through it.

Once a version has the maintainer's public keys built in, it installs an update only if one of those keys signed it. The private
keys are not on GitHub. Versions from before the first keys, such as the first betas, compare only the checksum.

If the new version does not start, the old one is put back, together with its database. The request to GitHub says nothing
about you or your machine. You can turn the check off with `updates: { check: false }`.

Accepting Codex's update question inside a session closes that session, so Helmyard starts and resumes Codex with that
check off (`-c check_for_update_on_startup=false`). This applies only to the sessions Helmyard starts, and nothing is
written into Codex's config. Update Codex with its own command, `codex update`. To keep the check, choose so in the
setup or the Settings, or set `updates: { codex: true }`.

### Uninstall

```sh
helmyard uninstall
```

This stops all open sessions, so it asks first. It keeps your configuration and data unless you add `--purge`.

## First run

```sh
helmyard login
```

It prints a link with a code that is good for one browser, for 10 minutes. Open it and press "Log in". The strange name in
the link is a random one that belongs to your install, so plain `localhost` will not log you in. [Security](#security)
says why.

A new install opens a short setup. It shows the agents it found, and you can add one that runs through a wrapper. Then it asks
about permissions, your project folders, alerts, what happens to sessions after a reboot, the address to listen on, the shell
and the colours. You can pass each step by. It offers VS Code in the browser, whose license you accept there. It also offers to
install the hooks. Please take the hooks: they are how Claude Code and Codex tell
Helmyard that they finished or need an answer. You see every line before it is written, and hooks of other tools are left
alone.

Now check the whole thing:

```sh
helmyard doctor
```

It checks tmux, the service, the agents and the configuration, and names the fix for what is wrong. It offers to run each
agent once and to resume it, which costs a few tokens.

## Features

### Home

The home page starts with what's waiting for you. Below that are the live sessions, each with the latest line its agent wrote,
grouped by epic, ticket, parent session or folder. A session that an agent started stands under the one that started it.
Your projects are there too, with one click to start an agent or a shell in each.

`Ctrl+K` (`Cmd+K` on a Mac) finds sessions, projects, pages, settings and actions. History keeps every session and can be
searched. Resume lists the past conversations that Claude Code and Codex have on this machine, including ones you never
started from Helmyard, and continues the one you pick.

### Chat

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

### Terminal

A full terminal in the browser with search, copy and paste, photo upload and full screen. On a phone it gets a command line
and a row of the keys that phones lack, such as Esc, Tab, Ctrl and the arrows. You can also attach from your own terminal:
the session's menu gives you the tmux command. A session can be a plain shell, without an agent.

### Changes

The side panel of a session shows the branch, the changed files with their diffs and the last commits. It opens at the
repository where the agent last edited. It can also compare with the point where the branch left the main one. Helmyard only
reads git here.

### Alerts

Helmyard tells you when an agent asks something, when it has finished and waits, and when a usage limit has paused it. The
alert can come as a browser notification, as web push to your phone, or through [ntfy](https://ntfy.sh). Web push is on
by default and needs a page that the browser trusts: HTTPS, or localhost on the machine that runs Helmyard. ntfy needs
neither, so it is the quickest way to reach a phone. The Settings and the setup show whether push works on the device you hold,
and send a test. The bell speaks of push only when it needs you. By default a web push pop-up says only that a session needs
you; turn off "Hide details in pop-ups" to read the title, the question and the folder there.

On a Mac, notifications show only after you allow the browser in macOS too: System Settings → Notifications → Google Chrome, or
the browser you use. An app installed from Chrome counts as Chrome.

### On a phone

The pages are made for a phone as much as for a desktop. Over HTTPS you can install Helmyard as an app from the browser's menu. You need a way to reach
your machine from the phone first. [Remote access](#remote-access) has recipes for Tailscale and Cloudflare.

### Recovery

After a reboot, Helmyard reopens the sessions that were open, each in the same conversation. By default they wait for you.
You can also have them told to go on (the words are yours to edit in the Settings or as `recovery.prompt`), be asked for
each one, or leave them closed. This can be set for everything or for one session. An agent that crashed is listed with a
Resume button and is never restarted behind your back.

### Sessions that work together

Agents and scripts can use the `helmyard` command too. A session can start another one, wait until it finishes, send it a
message and report progress that you see on the home page. A message is typed only when the other agent is idle, and it says
that it came from a session and not from you.

```sh
id=$(helmyard launch -- "Run the tests and list what fails" | head -n 1)
helmyard wait "$id"
helmyard send "$id" next-task.md
```

### Tickets from Jira (experimental)

This is off by default and I haven't tested it enough to offer it. Turn it on with `experimental: { jira: true }` if you
want to try it.

Connect Jira Cloud and your tickets appear on a Tasks page. You decide which buttons a ticket gets. "Fix bug" can start
Claude Code in the right folder with the prompt you wrote, and you can still edit the prompt before it starts. Helmyard
only reads from Jira, and sends your requests and token to Atlassian.

```yaml
experimental: { jira: true }

projects:
  SHOP: { folder: ~/code/shop }   # the name is the ticket prefix

tasks:
  mode: jira                      # off is the default
  site: https://example.atlassian.net
  email: me@example.com
  token: { file: ~/.config/helmyard/jira-token }

actions:                          # the first match is the main button
  fix:
    label: Fix bug
    for: { type: Bug }
    prompt: "Read {key}, find the cause and fix it."
```

### A ticket board for agents

There is also an optional ticket board of my own. It keeps tickets as Markdown files in your repository, or in a SQLite
database, and agents reach it over MCP. For now it has only a command line and no page in the app.

```sh
helmyard tasks install --mcp
helmyard taskctl project add shop --root ~/code/shop --prefix SHOP
helmyard taskctl --project shop create --title "First ticket" --type Task --priority P2 --component web --effort S
```

### VS Code in the browser

You can install VS Code next to Helmyard and open a session's folder in it, under the same login. In the installed app it
can have its own window, next to the chat. This is Microsoft's
program under Microsoft's license, and you have to accept that license first. Its web views load from a Microsoft
address, and that request seems to include the address of your Helmyard page. Leave it out if that bothers you.

### Settings and looks

Everything can be changed on the Settings page, including the global settings of Claude Code and Codex themselves: model,
effort, permissions, MCP servers and instructions. There are six color palettes, each in light and dark.

## Configuration

Helmyard works without any configuration. When you want to change something, use the Settings page or edit
`~/.config/helmyard/config.yaml`. Both change the same file, and your comments survive.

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
  SHOP: { folder: ~/code/shop }

recovery:
  default: resume                 # resume | continue | ask | off

alerts:
  ntfy: { enabled: true, topic: a-long-random-name }

theme: { palette: fern, clock: true } # fern | lichen | lagoon | iris | paper | graphite; clock: on Home
```

An agent can have its own `command`, which is how you put a wrapper in front of it. Keys and tokens are never written in the
file. You name a variable, a file or a command that has them, and a file must be readable by you alone (`chmod 600`).

A mistake in the file is refused with its line and the reason. `helmyard config check` checks it without a restart. Changes
count after a restart of Helmyard, which the Settings page offers. Your sessions keep running.

The Settings page describes every key. Data is in `~/.local/share/helmyard`.

## Remote access

By default Helmyard listens on `127.0.0.1:7171` and only this machine can reach it. There are three ways to open it from
somewhere else.

**An SSH tunnel** is the simplest for a laptop, and changes nothing on the server:

```sh
ssh -L 7171:127.0.0.1:7171 my-server
```

Then run `helmyard login` on the server and open the link on the laptop, in Chrome or Firefox.

**An HTTPS proxy that keeps others out** is what I recommend for a phone. Whichever you use, point it at
`127.0.0.1:7171`, let it pass WebSockets and the original `Host` header, and add its address to the configuration:

```yaml
allowed_origins: [https://helmyard.example.com]
```

Restart Helmyard, and `helmyard login` prints a link for that address too. Give Helmyard a hostname of its own, because the
login cookie goes to everything on that hostname.

#### Tailscale

Only devices on your tailnet can reach it.

1. In the Tailscale admin console, open **DNS**, turn on MagicDNS, then **Enable HTTPS** under HTTPS Certificates. Your
   machine names then show up in public certificate logs.
2. On the server, run `tailscale serve --bg 7171` (with `sudo` if it asks). `tailscale serve status` shows the address, and
   `tailscale serve --https=443 off` stops it.
3. Put that address in `allowed_origins`, as in `https://<machine>.<tailnet>.ts.net`.

Use `serve`, not `funnel`: Funnel is public.

#### Cloudflare Tunnel

**A tunnel alone is public.** Anyone who knows the name reaches your login page. A client certificate or Cloudflare Access
is what keeps others out, so set one of them up before you add the route. Also know that Cloudflare ends TLS on its own
servers: it can see everything that passes, including your terminal.

**A client certificate** is what I use. Only a device that holds it gets through.

1. In your domain's **SSL/TLS** > **Client Certificates**, edit **Hosts** and add `helmyard.example.com`.
2. Press **Add Certificate**, and save the certificate and the key. The key is shown only once.
3. Add a WAF custom rule with the action **Block** and this expression:

   ```
   (http.host eq "helmyard.example.com" and (not cf.tls_client_auth.cert_verified or cf.tls_client_auth.cert_revoked))
   ```

4. Pack the two files and import the result on your phone and in your browsers:

   ```sh
   openssl pkcs12 -export -out helmyard.p12 -inkey private-key.pem -in cert.pem
   ```

**Or Cloudflare Access**, which asks you to sign in. Under **Zero Trust** > **Access controls** > **Applications**, create a
**Self-hosted and private** application for the public hostname, with an Allow policy whose **Emails** selector is only your
address.

**Then the tunnel:** under **Networking** > **Tunnels**, create one and run the command it shows on the server. On its
**Routes** tab add a **Published application** for `helmyard.example.com` with the service URL `http://127.0.0.1:7171`.
Leave **HTTP Host Header** empty. WebSockets need no setting.

Before you log in, open the address from a device without the certificate, or a private window for Access. You should be
turned away.

**Listening on the network** is possible with `listen: 0.0.0.0:7171`. A login is still needed, but the traffic is plain
HTTP, and whoever can read it can take over your login. Do it only inside a VPN or another network you trust.

Never put Helmyard on the public internet with only its own login in front.

## Security

Anyone logged in to Helmyard can run programs as you, so treat a login like an SSH key.

What Helmyard does about it:

- It listens on this machine only, until you change that.
- A browser logs in with a one-time code from the command line. A login ends 90 days after its last use, and
  `helmyard logout` ends all of them at once.
- The browser uses a random hostname that belongs to your install. Cookies of `localhost` are shared with every other
  program on every local port, and this avoids that.
- Every request is checked for where it comes from, so another website cannot drive your Helmyard.
- Keys are read when an agent starts, and are not stored in the database or the logs.

What it does not do:

- It does not sandbox the agents. They run as your user, with the permissions you give them. `yolo` means they never ask.
- It does not protect you from other programs that run as your user. They can read Helmyard's files.
- **The first install trusts GitHub.** Updates are checked against the keys that your Helmyard already has, if any. The one-line
  installer comes from the same place as the release, so it would not catch someone who took over the repository.

Helmyard has no telemetry. It asks GitHub for updates. It talks to ntfy, your browser's push service or Microsoft only
if you turn those features on, and to PyPI when you install the MCP server of the ticket board. If an agent uses its own
endpoint, Helmyard asks that endpoint which models it has. Claude Code and Codex talk to their providers as they always do. The details are in
[SECURITY.md](SECURITY.md), and so is how to report a vulnerability.

## Command line

Run `helmyard` alone to see every option. These are the commands you are likely to need:

| Command | What it does |
|---|---|
| `helmyard login`, `logout` | Log a browser in, or log all of them out |
| `helmyard launch -- "Fix the failing test"` | Start a session with the default agent. `--agent`, `--model`, `--effort`, `--cwd` and `--permissions` choose the rest, and `helmyard launch --help` lists what there is |
| `helmyard launch --shell` | Start a session that is only a shell |
| `helmyard list`, `show ID` | See the sessions |
| `helmyard stop ID`, `resume ID` | Stop a session, or bring it back |
| `helmyard resume` | Pick one of your past conversations |
| `helmyard wait ID`, `events` | Wait for a session, or read what happened |
| `helmyard send ID FILE` | Send a message to a session |
| `helmyard progress` | Report how far some work is |
| `helmyard doctor` | Find what is wrong and how to fix it |
| `helmyard update` | Install the newest release |
| `helmyard hooks`, `editor`, `tasks` | Install, remove or check the optional parts |

Session commands take `--json` for scripts. `helmyard wait` exits with 4 when the time is up.

## macOS

macOS support is new and little tested. Expect rough edges, and please tell me about them.

Use the same one-line installer in Terminal on the Mac itself. It gets tmux through [Homebrew](https://brew.sh) if you
let it, so have that or tmux first. A few
things differ from Linux:

- The service starts when you log in, and not before.
- Agents get the `PATH` of your shell. Put other variables they need, such as keys, in `~/.zprofile`.
- Safari before macOS 26 may not open the login link. Use Chrome or Firefox, or add the line that `helmyard login` prints
  to `/etc/hosts`.
- The program is not notarized by Apple. The installer removes the download mark so that it can run.
- The changes panel needs Apple's command line tools (`xcode-select --install`), and the ticket board's MCP server needs an
  Apple processor.
- Secrets for a starting agent are on the disk for a moment. On Linux they stay in memory. Use FileVault.

The log is `~/.local/share/helmyard/daemon.log`. To restart the service, run
`launchctl kickstart -k gui/$(id -u)/local.helmyard`. On Linux it is `systemctl --user restart helmyard`.

## When an agent updates

Claude Code and Codex change often, and Helmyard depends on them. It starts them with their normal options, but Chat reads
their session files, and answering from the browser reads their screen. An update can break a part of that until I catch up.
The versions I built against are Claude Code 2.1.358 and Codex 0.180.0.

The terminal always works, because it shows whatever the agent shows. If something looks wrong in Chat, switch to it.

## What is missing

Many features of the original framework are not here yet. This is the pipeline, roughly by size:

- **Orchestration.** Flows described in a file, with steps, gates, reviews and workers in their own worktrees, and pages to
  follow a run. This is the largest missing part.
- **A task board in the app.** One page in the app for my own ticket board. GitHub Issues should follow as another source.
- **Model routing.** Roles that choose the right agent and model, a fallback when one is unavailable, and tokens and cost
  for each piece of work.
- **Agents without a terminal**, for work that nobody needs to watch.
- **Safer agent updates**, with a warning when Claude Code or Codex is newer than the version I tested.
- **Windows.** tmux does not run there. WSL2 with the Linux version is the likely way, but nobody has tried it yet. I would
  welcome help.

I give no dates. The [issues](https://github.com/engeloded/helmyard/issues) are the place to ask for something or to follow
it.

## Contributing

Bug reports, ideas and pull requests are welcome. For a bug, see [how to report it](docs/reporting-bugs.md).
[CONTRIBUTING.md](CONTRIBUTING.md) says how to build and test it.

## License

[GNU AGPL v3.0 only](LICENSE): you may use, change and share Helmyard, and if you share a changed version, or let others use it
over a network, you must offer them its source under the same license. Third-party notices are in [NOTICE](NOTICE), and each release
archive has the licenses of everything built into it in `THIRD_PARTY_LICENSES`.

Helmyard is an independent project. It is not affiliated with Anthropic, OpenAI, Atlassian or Microsoft.
