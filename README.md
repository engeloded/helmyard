# SessionBay

A terminal in your browser, made for AI coding agents. Run Claude Code, Codex and plain shells on your own machine, side by
side in tabs and split panes, and use them from your desk or your phone. SessionBay shows which agent needs you, lets you answer
it without going to its terminal, and brings your sessions back after a reboot.

**[Website](https://engeloded.github.io/sessionbay/) · [Guide](https://engeloded.github.io/sessionbay/guide.html) ·
[On your phone](https://engeloded.github.io/sessionbay/phone.html) · [All features](docs/features.md)**

https://github.com/user-attachments/assets/4fd6fb6d-d567-4189-b820-5000cab6676e

| Chat and Terminal of one session, side by side | On a phone |
|---|---|
| <img src="site/img/desk-workspace.webp" width="640" alt="A window split in two: the Chat of a session on the left, its terminal on the right"> | <img src="site/img/phone-chat.webp" width="205" alt="The Chat of a session on a phone"> |

_Made-up projects and stand-in agents. The [website](https://engeloded.github.io/sessionbay/) also has a clip of the phone, and more pictures._

> **A login to SessionBay is a shell on your machine.** Read [Security](#security) before you open it to anything beyond
> localhost.

## What it does

**Terminals and agents**

- **A real terminal.** Each session is the real Claude Code, Codex or your own shell, in tmux. Scroll back through 50,000 lines,
  search them, and attach from your own terminal whenever you like.
- **Chat.** The same agent as a readable page, with diffs. Answer questions and permission requests, approve plans, queue messages,
  send photos, and change the model, effort or permission mode.
- **Tabs and split panes.** Put agents, shells, an editor and a browser next to each other. The keyboard shortcuts are yours to
  change.

**Keeping track**

- **Overview and sidebar.** What needs you is on top. Group sessions, or show those of one project or server.
- **Alerts** when an agent asks, finishes or hits a usage limit: in the browser, as web push or through [ntfy](https://ntfy.sh).
- **Recovery and Resume.** After a reboot your sessions open again in the same conversations. You can also continue any past
  conversation on the machine, even one that SessionBay never started.
- **Git and pull requests.** See the branch, the diffs and the last commits of a session, and which of your GitHub pull requests
  failed or can be merged.
- **Tickets**, optional: a page for the tickets of Jira Cloud, GitHub Issues or boards on your machine, to start sessions from.

**Wherever you work**

- **On your phone.** Every page is made for it, and the terminal has the keys that phones lack. SessionBay can help you set up a
  private address through Tailscale or Cloudflare.
- **Several machines.** Connect your other servers over SSH and see all sessions on one page.
- **VS Code and a browser**, both optional, beside your agents: edit the worktree an agent works in, and preview a local app.
- **Scripts.** The `sessionbay` command starts sessions, waits for them, sends them messages and reports progress.

[All features](docs/features.md) describes each part, and [What is missing](docs/roadmap.md) says what is not there yet.

## Install

You need:

- Linux on x86_64 with a systemd user session, or a Mac with an Apple or Intel processor
- tmux 3.2 or later, and bash
- Claude Code, Codex or both, installed and logged in. Plain shells work without them.

<!-- before-release: remove this note with the first release of SessionBay -->
> **The first release of SessionBay is on its way.** Until then the command below installs version 0.5.5, from before the new
> name and look. It lacks some of what is described here, and its own command has the old name, which the installer shows.

Run this as yourself, not as root:

```sh
curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/install.sh | sh
```

Then log your browser in, and check that all is well:

```sh
sessionbay login     # prints a link for one browser, good for 10 minutes
sessionbay doctor    # says what is wrong, and the fix
```

On a server without a screen, `sessionbay login` also says how to open it
[from your own computer](docs/install.md#on-a-server-without-a-screen).

A short setup opens in the browser. Please take the hooks it offers: they are how Claude Code and Codex tell SessionBay that
they finished or need an answer.

[Install, update and remove](docs/install.md) has the details, also for macOS and for an install by hand, without curl.

Coming from Helmyard? Once SessionBay is released, run this once: `curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/migrate-from-helmyard.sh | sh`

## How it works

SessionBay is one program that runs as a service of your user. Each agent or shell runs in its own tmux session on your machine,
with your files, your tools and your own Claude or Codex login. Closing the browser, restarting SessionBay or upgrading it
doesn't touch them.

There is no SessionBay server, no SessionBay account and no telemetry. The conversations stay in the files where Claude Code and
Codex already keep them.

## Security

Anyone logged in to SessionBay can run programs as you, so treat a login like an SSH key.

- **Never put SessionBay on the public internet with only its own login in front.** It listens on this machine only, until you
  change that. [Remote access](docs/remote-access.md) says how to reach it from elsewhere.
- **It does not sandbox the agents.** They run as your user, with the permissions you give them. `yolo` means they never ask.
- It does not protect you from other programs that run as your user. They can read SessionBay's files.
- The first install trusts GitHub, where the installer comes from.

[SECURITY.md](SECURITY.md) has the rest: what protects you, which services it talks to, and how to report a vulnerability.

## Documentation

| | |
|---|---|
| [Guide](https://engeloded.github.io/sessionbay/guide.html), [on your phone](https://engeloded.github.io/sessionbay/phone.html) | Step by step, with pictures |
| [Install, update and remove](docs/install.md) | Options, updates, macOS, and what happens when an agent updates |
| [Features](docs/features.md) | Each part in detail |
| [Configuration](docs/configuration.md) | The file, with an example, and several servers |
| [Remote access](docs/remote-access.md) | SSH, an HTTPS proxy, Tailscale, Cloudflare |
| [Command line](docs/command-line.md) | The commands, and sessions that work together |
| [Architecture](docs/architecture.md) | The internals |
| [What is missing](docs/roadmap.md) | What I plan, and what does not work yet |

## About

Your sessions are the boats in the bay. When one of them needs you, the lighthouse lights up.

I've been working on a much bigger project, which I'll show some day. While building it I ended up writing my own
framework for working with AI agents. I pulled that part out and I'm publishing it, because I wanted to use it at my day
job too, and because I think others will enjoy it. More of it is [still to come](docs/roadmap.md).

## Contributing

Bug reports, ideas and pull requests are welcome. For a bug, see [how to report it](docs/reporting-bugs.md).
[CONTRIBUTING.md](CONTRIBUTING.md) says how to build and test it.

## License

[GNU AGPL v3.0 only](LICENSE): you may use, change and share SessionBay, and if you share a changed version, or let others use it
over a network, you must offer them its source under the same license. Third-party notices are in [NOTICE](NOTICE), and each release
archive has the licenses of everything built into it in `THIRD_PARTY_LICENSES`.

SessionBay is an independent project. It is not affiliated with Anthropic, OpenAI or Microsoft.
