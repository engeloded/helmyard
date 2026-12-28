# Install, update and remove

The [guide](https://engeloded.github.io/helmyard/guide.html) shows the way from the install to the first session, with pictures. This
page has the details.

## Install

You need:

- Linux on x86_64 with a systemd user session, or a Mac with an Apple or Intel processor
- tmux 3.2 or later, bash, and curl for the installer
- Claude Code, Codex or both, installed and logged in
- git, if you want to see what the agents changed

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
[releasing.md](releasing.md#what-is-checked) says how to verify the signature, `SHA256SUMS.sig`.

## First run

```sh
helmyard login
```

It prints a link with a code that is good for one browser, for 10 minutes. Open it and press "Log in". The strange name in
the link is a random one that belongs to your install, so plain `localhost` will not log you in. [SECURITY.md](../SECURITY.md#protections)
says why.

A new install opens a short setup. It shows the agents it found, and you can add one that runs through a wrapper. Then it asks
about permissions, your project folders, alerts, what happens to sessions after a reboot, the address to listen on, the shell
and the colours, and whether a phone or another computer is to reach it ([Remote access](remote-access.md)). You can pass each step by. It offers VS Code in the browser, whose license you accept there. It also offers to
install the hooks. Please take the hooks: they are how Claude Code and Codex tell
Helmyard that they finished or need an answer. You see every line before it is written, and hooks of other tools are left
alone.

Now check the whole thing:

```sh
helmyard doctor
```

It checks tmux, the service, the agents and the configuration, and names the fix for what is wrong. It offers to run each
agent once and to resume it, which costs a few tokens.

## Updates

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

## Uninstall

```sh
helmyard uninstall
```

This stops all open sessions, so it asks first. It keeps your configuration and data unless you add `--purge`. It takes
away what Helmyard had [Tailscale serve](remote-access.md#tailscale), and names what it could not.

## macOS

Use the same one-line installer in Terminal on the Mac itself. It gets tmux through [Homebrew](https://brew.sh) if you
let it, so have that or tmux first. A few
things differ from Linux:

- The service starts when you log in, and not before.
- Agents get the `PATH` of your shell. Put other variables they need, such as keys, in `~/.zprofile`.
- Safari before macOS 26 may not open the login link. Use Chrome or Firefox, or add the line that `helmyard login` prints
  to `/etc/hosts`.
- The program is not notarized by Apple. The installer removes the download mark so that it can run.
- The changes panel needs Apple's command line tools (`xcode-select --install`).
- Secrets for a starting agent are on the disk for a moment. On Linux they stay in memory. Use FileVault.

The log is `~/.local/share/helmyard/daemon.log`. To restart the service, run
`launchctl kickstart -k gui/$(id -u)/local.helmyard`. On Linux it is `systemctl --user restart helmyard`.

## When an agent updates

Claude Code and Codex change often, and Helmyard depends on them. It starts them with their normal options, but Chat reads
their session files, and answering from the browser reads their screen. An update can break a part of that until I catch up.
The versions I built against are Claude Code 2.1.358 and Codex 0.180.0.

The terminal always works, because it shows whatever the agent shows. If something looks wrong in Chat, switch to it.
