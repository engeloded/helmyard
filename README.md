# SessionBay

Run your AI coding agents from one web page. SessionBay starts Claude Code and Codex on your own machine, lets you answer
them from your desk or your phone, and brings them back after a reboot.

**[Website](https://engeloded.github.io/sessionbay/) · [Guide](https://engeloded.github.io/sessionbay/guide.html) ·
[On your phone](https://engeloded.github.io/sessionbay/phone.html)**

https://github.com/user-attachments/assets/943a09eb-5395-4ff4-82e5-e8a75e5d7627

_Recorded with made-up projects and stand-in agents, without a model. The website has more pictures._

> **A login to SessionBay is a shell on your machine.** Read [Security](#security) before you open it to anything beyond
> localhost.

## Install

You need Linux on x86_64 with a systemd user session, or a Mac with an Apple or Intel processor. You also need tmux 3.2 or
later, bash, curl, and Claude Code, Codex or both, installed and logged in.

Run this as yourself, not as root:

```sh
curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/install.sh | sh
```

Coming from Helmyard? Run this once: `curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/migrate-from-helmyard.sh | sh`

Then log your browser in, and check that all is well:

```sh
sessionbay login     # prints a link for one browser, good for 10 minutes
sessionbay doctor    # says what is wrong, and the fix
```

On a server without a screen, `sessionbay login` also says how to open it
[from your own computer](docs/install.md#on-a-server-without-a-screen).

A short setup opens in the browser. Please take the hooks it offers: they are how Claude Code and Codex tell SessionBay that
they finished or need an answer.

[Install, update and remove](docs/install.md) has the details, also for macOS and for an install by hand.

## What it does

- **Home** starts with what waits for you, then shows what is running.
- **Chat** is a readable view of an agent, with diffs. Answer its questions and permission requests, approve its plan, queue
  messages, send photos, and change its model, effort or permission mode.
- **Terminal** is the agent's own screen, always there underneath, with its history to scroll, select and search, also on a phone.
- **Git** shows the branch, the diffs, the last commits and the session’s attached pull request.
- **Pull requests** of yours on GitHub, with what failed and what can be merged, if you turn that on.
- **Alerts** tell you that an agent needs you: in the browser, as web push or through [ntfy](https://ntfy.sh).
- **Recovery** opens your sessions again after a reboot, each in the same conversation.
- **The simple view** keeps your sessions at the side, with those that need you on top. On a phone the list is the first page.
- **Connected servers** show the sessions of your other machines on the same page, over SSH.
- **Resume** continues any past conversation on the machine, also one you started in a terminal.
- **Scripts and agents** can start sessions, wait for them and send them messages.

[All features](docs/features.md)

## How it works

SessionBay is one program that runs as a service of your user. Each agent runs in its own tmux session on your machine, with
your files, your tools and your own Claude or Codex login. Closing the browser, restarting SessionBay or upgrading it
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

The helm is where you steer a ship, and a yard is where ships are kept: SessionBay is where you steer your fleet of agents.

I've been working on a much bigger project, which I'll show some day. While building it I ended up writing my own
framework for working with AI agents. I pulled that part out and I'm publishing it, because I wanted to use it at my day
job too, and because I think others will enjoy it. This is its first part: sessions, chat, alerts and recovery.

## Contributing

Bug reports, ideas and pull requests are welcome. For a bug, see [how to report it](docs/reporting-bugs.md).
[CONTRIBUTING.md](CONTRIBUTING.md) says how to build and test it.

## License

[GNU AGPL v3.0 only](LICENSE): you may use, change and share SessionBay, and if you share a changed version, or let others use it
over a network, you must offer them its source under the same license. Third-party notices are in [NOTICE](NOTICE), and each release
archive has the licenses of everything built into it in `THIRD_PARTY_LICENSES`.

SessionBay is an independent project. It is not affiliated with Anthropic, OpenAI or Microsoft.
