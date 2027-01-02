# Install, update and remove

The [guide](https://engeloded.github.io/sessionbay/guide.html) shows the way from the install to the first session, with pictures. This
page has the details.

## Install

You need:

- Linux on x86_64 with a systemd user session, or a Mac with an Apple or Intel processor
- tmux 3.2 or later
- Claude Code, Codex or both, installed and logged in
- git, if you want to see what the agents changed

Then run this as yourself. It refuses to run as root. Only this command needs curl.

```sh
curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/install.sh | sh
```

The script downloads the newest release, verifies its checksum and, once releases are signed, its signature, and runs the
installer inside. The program goes to `~/.local/bin/sessionbay` and the service starts, now and at every boot. That is all it
installs. If tmux is missing or too old, it shows the command of brew, apt, dnf or pacman that gets it and runs it only if
you say yes. Without a terminal it asks nothing. It never installs Homebrew.

For unattended installs pass flags after `sh -s --`, such as `--hooks`, `--vscode --accept-vscode-license`, or `--browser`. `--dry-run`
only shows what would happen:

```sh
curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/install.sh | sh -s -- --dry-run
```

If you prefer to do it by hand, take the archive for your system and `SHA256SUMS` from the
[releases page](https://github.com/engeloded/sessionbay/releases), check the sum, unpack and run `./install.sh`.
[releasing.md](releasing.md#what-is-checked) says how to verify the signature, `SHA256SUMS.sig`.

## First run

```sh
sessionbay login
```

It prints a link with a code that is good for one browser, for 10 minutes. Open it and press "Log in". The strange name in
the link is a random one that belongs to your install, so plain `localhost` will not log you in. [SECURITY.md](../SECURITY.md#protections)
says why.

A new install opens a short setup. It shows the agents it found, and you can add one that runs through a wrapper. Then it asks
about permissions, your project folders, where the tickets of each project come from, alerts, what happens to sessions after a reboot, the address to listen on, the shell
and the colours, and whether a phone or another computer is to reach it ([Remote access](remote-access.md)). You can pass each step by. It offers VS Code in the browser, whose license you accept there, and the optional Chromium runtime for Browser. It also offers to
install the hooks. Please take the hooks: they are how Claude Code and Codex tell
SessionBay that they finished or need an answer. You see every line before it is written, and hooks of other tools are left
alone.

Now check the whole thing:

```sh
sessionbay doctor
```

It checks tmux, the service, the agents and the configuration, and names the fix for what is wrong. It offers to run each
agent once and to resume it, which costs a few tokens.

### Chromium for Browser

Setup and **Settings → General → Browser** can install the pinned Chromium runtime on the daemon host. The terminal
installer also accepts `--browser` or `--no-browser`. Chromium uses the host's native sandbox and system libraries.
If setup reports a missing dependency or an unavailable sandbox, fix the reported host prerequisite and retry from Settings.

On Debian and Ubuntu with a supported AMD or Intel render device, Settings and the setup wizard report if Chromium
needs a Mesa Vulkan driver or access to the render device. Chromium can still work in software. If you want hardware
acceleration, run `sessionbay browser setup` in a terminal on the daemon host. This command also works as a terminal-only
install. It installs Chromium if needed and checks how it renders. If supported host graphics prerequisites are missing,
it shows the package and account changes and waits for approval. When the account already belongs to `render` but the
service still lacks that group, Settings and the setup wizard advise a reboot when convenient.

When a SessionBay upgrade brings a newer Chromium, the desktop app offers to update the installed runtime after reload.
Choose **Update Chromium** or **Later**. You can still update from Settings later. Removing Chromium from Settings ends
the Browser session and keeps its private profiles. Purging the SessionBay data directory removes the profiles too.


## On a server without a screen

Install it there as above, over SSH. At the end the installer asks how you will open SessionBay, and does the rest. Press Enter to
change nothing: SessionBay then answers only on that machine. `sessionbay network` asks the same at any time.

**1. Directly, over your network or VPN.** You choose one address of the server, and open `http://ADDRESS:7171` on any device that
reaches it. This is plain HTTP: whoever can read the traffic can take over your login and run programs as you, and a VPN protects
it only as far as its gateway. So do it only on a network that you trust. Notifications in the browser and installing the app do
not work without HTTPS. If you came to the server over the internet, as to one at a cloud provider, the port may be reachable from
there too, also at an address that looks private: use the second way then. If the page does not open, a firewall may block the port. `sessionbay network --listen 127.0.0.1` goes back.
While the server does not have the address, as when its VPN is not up, SessionBay answers only on the server and says so in
`sessionbay network`. It answers at the address too once that is there, without a restart.

**2. Through SSH only.** Nothing is opened to the network. The installer prints one command for your own computer, a Mac or Linux,
which keeps an SSH tunnel open:

```sh
ssh me@my-server "sh -c 'PATH=~/.local/bin:\$PATH sessionbay network tunnel'" | sh -s -- me@my-server
```

Your computer runs the script that the server's account sends. So whoever controls that account at that moment, its agents
included, can run programs on your computer. To read the script first, leave out everything from the `|` on. It has a login code in
it that works once, within 10 minutes: do not pass it on.

It makes a service of yours there, with no root, that comes back after a drop, a sleep and each login. ssh has to log in without
typing for that, so with a key: with a password or a code each time, use the tunnel below. If your computer has port 7171 already,
perhaps for a SessionBay of its own, it takes another one. It ends with the link to open, and says how to remove it. If it ends
without a link, ssh could not log in. For a tunnel only while the command runs:

```sh
ssh -N -o ExitOnForwardFailure=yes -L 7171:127.0.0.1:7171 me@my-server
```

**3. From a SessionBay that you already use** on another computer. You need no login on the server. Run this on that computer:

```sh
sessionbay servers add me@my-server
```

[Connected servers](configuration.md#connected-servers) says what this changes on the server and how to take it back.

Give the address that you give to ssh. With another port than 22 it is `ssh://me@my-server:2222`.
An IPv6 address with another port needs a `Host` entry in `~/.ssh/config`, whose name you then give.

Without a terminal the installer asks nothing. `--listen ADDRESS` opens that address of the machine at once, over plain HTTP, with
the risk above. An address that is not private, or any when you came to the server over the internet, needs `--public` too. If the
address cannot be opened after the install, the exit status is 5: SessionBay is installed then, and answers as the last lines say.

In the third way nobody goes through the setup in the browser there, so the server has no hooks yet, and its sessions cannot say
that they need you.
`sessionbay servers add` tells you so and prints the command that installs them, which `sessionbay servers` repeats while they are
missing. To do it on the server itself, run `sessionbay hooks install` there, and with Codex also `sessionbay hooks approve`.

**When you log out**, SessionBay and its sessions go on only if systemd keeps your programs, which it calls linger. The installer turns
it on. Some systems refuse that without root. Then the installer and `sessionbay doctor` say so, and you run this once on the server:

```sh
sudo loginctl enable-linger "$USER"
```

If the shell does not find `sessionbay`, its folder is not in your `PATH`. The end of the install says how to add it. Until your next
login, type `~/.local/bin/sessionbay`.

Sessions get the `PATH` and the other variables of your own login shell, be it bash, zsh, fish, plain sh or another: of `$SHELL`, or
else the one of your account. If that shell hangs or fails, they start without them, and the log says so:
`journalctl --user -u sessionbay`. A profile is read without a terminal, so it cannot ask anything. After a change of your shell, log out everywhere or restart the computer, as your services keep
the old `$SHELL` until then.

HTTPS, which a phone needs for the app and its notifications, is described in [Remote access](remote-access.md).

## Updates

SessionBay asks GitHub every six hours whether there is a new release. When there is one, the app shows it with a link to its
notes. Nothing is installed until you press Update or run `sessionbay update`. Your sessions keep running through it.

Once a version has the maintainer's public keys built in, it installs an update only if one of those keys signed it. The private
keys are not on GitHub. Versions from before the first keys, such as the first betas, compare only the checksum.

If the new version does not start, the old one is put back, together with its database. The request to GitHub says nothing
about you or your machine. You can turn the check off with `updates: { check: false }`.

Accepting Codex's update question inside a session closes that session, so SessionBay starts and resumes Codex with that
check off (`-c check_for_update_on_startup=false`). This applies only to the sessions SessionBay starts, and nothing is
written into Codex's config. Update Codex with its own command, `codex update`. To keep the check, choose so in the
setup or the Settings, or set `updates: { codex: true }`.

## SessionBay Tasks

Ticket boards on this machine are optional. Nothing of them is installed until you ask for it. It needs Python
3.11 or later.

- **In the browser:** the install is in the Tasks step of the setup, and later under Settings > Projects. A project can get its
  tickets from SessionBay Tasks only once it is installed and can start. To remove it, choose something else for the projects
  that use it, apply that, and press Remove in the same place.
- **In a terminal:** run `sessionbay tasks install --mcp`. Without
  `--mcp` nothing is downloaded, and agents cannot use the boards as a tool. `sessionbay tasks status` says what is there, and
  `sessionbay tasks uninstall` removes it.

Boards and tickets stay when it is removed. `uninstall --purge` of SessionBay deletes its settings files, and names before and
after where each board is. [Tickets](configuration.md#tickets) says how a project uses it.

To let an agent use the boards as tools, connect it once to the MCP server. SessionBay registers nothing by itself. The setup and
Settings, Projects show these commands with the path of your program:

```sh
claude mcp add --scope user sessionbay-tasks -- ~/.local/bin/sessionbay taskctl mcp
codex mcp add sessionbay-tasks -- ~/.local/bin/sessionbay taskctl mcp
```

The server serves the board of the folder that the agent runs in. In a session of SessionBay in another folder of the same
[project](configuration.md#projects-and-folders), it is the board of the session's ticket, else the project's only one.
Codex passes that on only if the server's entry in its `config.toml` has `env_vars = ["SESSIONBAY_TASKS_DEFAULT"]`.

## Uninstall

```sh
sessionbay uninstall
```

This stops all open sessions, so it asks first. It keeps your configuration and data unless you add `--purge`. It takes away
what SessionBay had [Tailscale serve](remote-access.md#tailscale), and names what it could not. It refuses inside a
SessionBay session. Both `install` and `uninstall` refuse a data folder that belongs to a SessionBay in another home, as
`HOME` or `SESSIONBAY_DATA_DIR` is mostly set wrong then. If you do mean it, add `--other-home`. After such an install,
updates need no flag, and each uninstall does, from either home. An uninstall ends the sessions and removes the remote
access, VS Code, Chromium and the ticket engine for both homes. It leaves the files and hooks of the other one, but can stop
its service: `sessionbay install` there starts it again. `--purge` also deletes the shared data and the record of the other
install, whose program, service and hooks you then have to remove by hand.

If other SessionBays use this one, their lines in `~/.ssh/authorized_keys` go with `--purge`. Only lines go that are as this SessionBay
made them and that run its program; it names every other line with its mark, and says why it stays. Without `--purge` all of them
stay and are named: `sessionbay peers remove NAME` before the uninstall, or your editor after it, takes them out.

## macOS

Use the same one-line installer in Terminal on the Mac itself. It gets tmux through [Homebrew](https://brew.sh) if you
let it, so have that or tmux first. A few
things differ from Linux:

- The service starts when you log in, and not before.
- Agents get the variables of your login shell, also those of `~/.zshrc`.
- Safari before macOS 26 may not open the login link. Use Chrome or Firefox, or add the line that `sessionbay login` prints
  to `/etc/hosts`.
- The program is not notarized by Apple. The installer removes the download mark so that it can run.
- The changes panel needs Apple's command line tools (`xcode-select --install`).
- Secrets for a starting agent are on the disk for a moment. On Linux they stay in memory. Use FileVault.

The log is `~/.local/share/sessionbay/daemon.log`. To restart the service, run
`launchctl kickstart -k gui/$(id -u)/local.sessionbay`. On Linux it is `systemctl --user restart sessionbay`.

## When an agent updates

Claude Code and Codex change often, and SessionBay depends on them. It starts them with their normal options, but Chat reads
their session files, and answering from the browser reads their screen. An update can break a part of that until I catch up.
The versions I built against are Claude Code 2.1.358 and Codex 0.180.0.

The terminal always works, because it shows whatever the agent shows. If something looks wrong in Chat, switch to it.
