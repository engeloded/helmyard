# Security

## What a login gives

**Anyone who is logged in to SessionBay can run programs as you.** The web terminal is a shell, VS Code (if installed) is
another, and the settings can change the commands that agents and secrets run, and the agents' own configuration. Such a
change stays after a logout. Treat a login as access to your user account.

## Do not expose it to the internet

SessionBay is made for your own machine. By default the daemon listens on loopback only, at `127.0.0.1:7171` and the same port
on `[::1]`. The setting `listen` can open it to your network. A login is still needed there, but the traffic is plain HTTP:
whoever can read it can take over the login, and with it run programs as you. Do that only on a network you trust. A VPN protects
the traffic only as far as its gateway. `sessionbay network` and the installer open one address and never all of them, and say this
before they do. An address that is not private needs a typed "yes" more, and so does any address when you came to the machine over
the internet, since a provider can lead a public address to a private one. With `--listen ADDRESS` nothing is asked: the flag is
your yes to plain HTTP, and such an address is refused unless you give `--public` too.

Through an SSH tunnel nothing is opened to the network. The command for a tunnel that stays runs a script on your own computer that
the server's account sends. **Whoever controls that account at that moment, its agents included, can run programs on your computer.**
To read the script first, leave out everything from the `|` on.

For remote access, put something with its own login in front of it, such as Tailscale, Cloudflare Access or a reverse
proxy with authentication, and add that HTTPS origin to `allowed_origins` in the configuration, or set it up as the
address in **Settings > Remote access** or with `sessionbay remote`. A proxy must pass the original `Host` header and
WebSockets. Never publish the port through a tunnel or proxy without authentication of its own. No proxy setup has been
verified end to end for this document yet.

Each entry of `allowed_origins`, and the address of the remote access, is as trusted as your own machine. Use HTTPS: an
`http://` origin is accepted but sends the login unencrypted. **Give SessionBay a hostname of its own.** Any other service
on that hostname, on any port or path, is sent the login cookie.

With the Tailscale way, SessionBay runs the installed `tailscale` to serve one port of your own network, and never uses
Funnel, `up`, `set`, `reset` or `logout`. It changes nothing at a port where something else is served. It looks at the entry
every two minutes, and closes the address when Funnel has made it public. After a start it stays closed until Tailscale has
answered, and it is closed while it leads to another port or program, or while the machine has another name in Tailscale:
whoever is there would get the login cookie of your devices. Each request that Tailscale marks as one of Funnel is refused at
once, whatever address it names. A version of Tailscale that does not mark them, or a Funnel that forwards plain TCP, is only
seen by the look, at any port that leads to SessionBay. Closing the address does not end such a Funnel: until you turn it off,
the login page is public, behind SessionBay's own login only. When Tailscale stops answering, an address that was private
stays open, and the page says so after some minutes. The HTTPS certificate puts the name of the machine into public logs.

With the Cloudflare way, SessionBay runs the installed `cloudflared` as a service of your user, with a tunnel and a configuration of
its own, and touches no other tunnel. The tunnel does not lead to the usual port but to a socket in the private data folder.
Whatever comes by it needs a valid token of Cloudflare Access, made for your application and your address, before anything else is
looked at: files, the login and the health check too. When the keys to check it cannot be had, nobody gets in. Open connections end with
their token. The token of the command line, the agents' hook and other SessionBays do not count there. What remains:

- Cloudflare ends HTTPS and can read and change everything, the login cookie included. Whoever takes over your Cloudflare
  account can too.
- Who can read your mail can pass Access by a one-time PIN. They still need a login of SessionBay.
- `~/.cloudflared/cert.pem` can make tunnels and names in your domain. It is yours, and stays when SessionBay is uninstalled.
- While it runs, `cloudflared` has a port of its own on this machine for its counters and diagnostics. Other users of the machine can read
  there which name and socket the tunnel has. By its source code, its keys are not among it.
- A tunnel that you made yourself, to the usual port, has none of these checks.
- It was tested with a stand-in for `cloudflared` and Access, not against Cloudflare itself.

## Protections

- A browser logs in with a one-time code, valid for 10 minutes, from `sessionbay login` or from a browser that is logged in. One from a
  browser ends with the login that made it. The login cookie cannot be read by
  scripts.
- A login ends 90 days after its last use. `sessionbay logout` ends all of them at once, and **Settings > Remote access** or
  `sessionbay remote devices remove` ends one, with its terminals and alerts. What it did before stays, as the work of any program
  of yours does: also an address that it set up. `sessionbay remote status` shows that.
- A browser that logs in is told to the others: "A new device logged in", or "A device logged in again". What it is called there is what it says of itself, so
  a stranger can choose a name that you know. Look at the time too. An alert is no lock: who is logged in can remove it.
- Browsers use a random name of your install (`<random>.sessionbay.localhost`), because a cookie for `localhost` would be
  sent to every program on every local port.
- Every request is checked for its `Host` and `Origin`, against other sites and DNS rebinding. Apart from the web app's
  static files, the login and a bare health check, a request needs a login or the token. The two
  exceptions are how Claude reports what it writes, and its model, effort and permission mode. Each has a secret of its session,
  good for nothing else. Commands that Claude runs do not inherit the second one, since the next start goes by what it reports.
- The command line uses a token that the daemon makes anew at each start, in its private data folder.
- Secrets such as API keys are read from `env`, a file or a command. They are not stored in the database or logs.

## Connected servers

One SessionBay can use another over SSH. Add a server in **Settings → Servers** or with `sessionbay servers add`. **Whoever is logged in
to the hub can then run programs as you on the other server too.**

- Before installing a restricted key, Settings and the CLI show the exact line and destination and ask for approval. The line only
  starts `sessionbay bridge` and disables shell, terminal and forwarding access. The bridge can still start sessions.
- The private key is in the data folder, readable by you alone, and is used for this connection only. It has no passphrase, because
  nobody is there to type one.
- `sessionbay servers remove` on the one side or `sessionbay peers remove` on the other ends it, also for a connection that is open. SSH
  itself does not end a login when its key is taken away, and such a login can start the bridge again. So SessionBay looks for the
  line each time, and lets nobody in whose line is gone or allows more than the bridge. If you delete the line by hand, an open
  connection ends within seconds. An `expiry-time` in the line does not end one: use `sessionbay peers remove`.
- **Use existing SSH setup** and `--use-my-ssh` reuse your SSH login without installing a restricted key. `sessionbay peers`
  says how many are connected in this way, but cannot shut them out. For that, take away that login's own key.
- Another SessionBay reaches a fixed list of routes. It cannot log a browser in, or read or change the configuration.
- What a connected server answers is passed on as data only, so that one that was taken over cannot run a script in the first one's
  pages. It can still show you wrong text.
- SSH prompts in Settings require HTTPS or loopback. OpenSSH verifies host keys. The browser can confirm a new host after you
  verify its fingerprint. A changed known host key is refused. Passwords, passphrases and other prompt responses are never saved.
- Its alerts are kept in the first one's bell, and go to the push and ntfy services that the first one uses.
- The text of the other machine's sessions passes through the first one. Check that this is allowed where you work.

## What it does not protect against

- **Other programs running as your user**, including the agents themselves. They can read the token and the data folder.
- An agent that runs with `permissions: yolo` acts without asking.
- Other users of the machine can see the prompt a session was started with in the process list. Do not put secrets in it.
- Session files and terminal output can contain secrets. Anyone who is logged in can read them.

## Releases are signed

This holds from the first version that has keys in [internal/update/release-keys](internal/update/release-keys). Releases made
before that are unsigned, and only their checksum is compared.

The maintainer signs each release on his own computer, with a key that is not on GitHub. SessionBay has the public keys built in.
An update is installed only when the signature, the version and the checksum fit. Before signing, the script that the maintainer
uses builds the tagged commit again on his computer and compares it with what GitHub built. So somebody who changes the files or
the workflows on GitHub cannot update your SessionBay.

What this does not cover:

- **The source itself.** The signature says that a release comes from the tagged commit. Bad code that was merged, or that is in a
  package SessionBay is built with, would be signed too. The maintainer can also skip the rebuild, after a warning.
- **The first install.** The one-line installer verifies the signature too, but comes from the same place as the release.
  You trust GitHub then. [docs/releasing.md](docs/releasing.md) says how to check a release by hand.
- A release made before the first keys were added, and an update from a version that had no keys yet. Those have only a checksum.
- The program is not notarized by Apple.

## Third parties

- SessionBay has no telemetry and no server of its own. If an agent uses its own endpoint, SessionBay asks that endpoint which
  models it has.
- SessionBay asks GitHub every few hours for a new release. The request says nothing about you or your machine, and
  `updates: { check: false }` turns it off.
- VS Code in the browser is optional and is Microsoft's program. It downloads its server from Microsoft when first
  opened, which SessionBay's checksum does not cover. Its web views load from `vscode-cdn.net`. By its source code (not
  measured), the address of your SessionBay page, with your install's secret name, is part of that request.
- The ticket board is optional, and nothing of it is installed until you ask. `sessionbay tasks install --mcp` downloads the packages of its MCP
  server from PyPI (or the index your pip is set to), in the versions and with the checksums of
  [tasks/requirements.txt](tasks/requirements.txt), on a Mac
  [tasks/requirements-macos.txt](tasks/requirements-macos.txt). Without `--mcp` it downloads nothing. The button in the setup and the
  Settings does the same as the command with `--mcp`, and only when you press it.
- A project has no tickets until it names a source. With Jira or GitHub as the source, SessionBay asks your Jira site, or github.com through `gh`, with
  your login. It changes nothing there unless `write` is on in the `tasks` of that project and you click. With `start_moves_ticket` in a project's `tasks`, off by
  default, your start of a session from a ticket counts as such a click. Titles and texts of tickets are other people's words:
  they are shown without HTML, scripts and remote pictures, and a title goes into an agent's prompt only through an action's template
  that you can read before the start. See [docs/configuration.md](docs/configuration.md#tickets).
- Pull requests are off until you turn them on. SessionBay then asks GitHub, through `gh` and with the login it has, for your
  open pull requests, those that ask for your review and their checks: every five minutes, every minute while checks run, and
  when you ask. It holds no token and only reads. The list is kept in `pulls-cache.json` in the data folder, readable by your
  user alone. Their alerts go the ways below. Without `include_text`, ntfy gets what happened and not which repository or title.
- Remote access through Cloudflare, if you set it up, sends everything that your devices see and type through Cloudflare, and SessionBay
  fetches the keys of your team from there. Tailscale carries it encrypted from end to end, and helps the devices find each other.
- Phone alerts, if turned on, go through your browser vendor's push service. Titles are hidden by default.
- ntfy alerts, if turned on, go to the ntfy server you set, `ntfy.sh` by default. They include what the agent asked or said
  unless `include_text` is off, and on a public server anyone who knows the topic can read them.
- Claude Code and Codex send your work to their providers under their own terms.

## Reporting a vulnerability

Report it privately through the repository's **Security** tab. Please do not open a public issue for it.
Only the latest version gets fixes.
