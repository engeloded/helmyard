# Security

## What a login gives

**Anyone who is logged in to Helmyard can run programs as you.** The web terminal is a shell, VS Code (if installed) is
another, and the settings can change the commands that agents and secrets run, and the agents' own configuration. Such a
change stays after a logout. Treat a login as access to your user account.

## Do not expose it to the internet

Helmyard is made for your own machine. By default the daemon listens on loopback only, at `127.0.0.1:7171` and the same port
on `[::1]`. The setting `listen` can open it to your network. A login is still needed there, but the traffic is plain HTTP:
whoever can read it can read the login. Do that only on a network you trust, such as a VPN.

For remote access, put something with its own login in front of it, such as Tailscale, Cloudflare Access or a reverse
proxy with authentication, and add that HTTPS origin to `allowed_origins` in the configuration. A proxy must pass the
original `Host` header and WebSockets. Never publish the port through a tunnel or proxy without authentication of its own.
No proxy setup has been verified end to end for this document yet.

Each entry of `allowed_origins` is as trusted as your own machine. Use HTTPS: an `http://` origin is accepted but sends the
login unencrypted. **Give Helmyard a hostname of its own.** Any other service on that hostname, on any port or path, is
sent the login cookie.

## Protections

- A browser logs in with a one-time code from `helmyard login`, valid for 10 minutes. The login cookie cannot be read by
  scripts.
- A login ends 90 days after its last use. `helmyard logout` ends all of them at once.
- Browsers use a random name of your install (`<random>.helmyard.localhost`), because a cookie for `localhost` would be
  sent to every program on every local port.
- Every request is checked for its `Host` and `Origin`, against other sites and DNS rebinding. Apart from the web app's
  static files, the login and a bare health check, a request needs a login or the token. The one
  exception is the hook by which Claude reports what it writes: it has a secret of its session, good for nothing else.
- The command line uses a token that the daemon makes anew at each start, in its private data folder.
- Secrets such as API keys are read from `env`, a file or a command. They are not stored in the database or logs.

## What it does not protect against

- **Other programs running as your user**, including the agents themselves. They can read the token and the data folder.
- An agent that runs with `permissions: yolo` acts without asking.
- Other users of the machine can see the prompt a session was started with in the process list. Do not put secrets in it.
- Session files and terminal output can contain secrets. Anyone who is logged in can read them.

## Releases are not signed

Releases are unsigned for now. The installer and the updates download over HTTPS and compare a SHA-256 checksum, but the
checksum comes from the same place as the archive. It finds a damaged download. It does not protect you from somebody who can
publish releases of this repository. If that matters to you, build Helmyard from the source.

## Third parties

- Helmyard asks GitHub every few hours for a new release. The request says nothing about you or your machine, and
  `updates: { check: false }` turns it off.
- VS Code in the browser is optional and is Microsoft's program. It downloads its server from Microsoft when first
  opened, which Helmyard's checksum does not cover. Its web views load from `vscode-cdn.net`. By its source code (not
  measured), the address of your Helmyard page, with your install's secret name, is part of that request.
- Phone alerts, if turned on, go through your browser vendor's push service. Titles are hidden by default.
- ntfy alerts, if turned on, go to the ntfy server you set, `ntfy.sh` by default. They include what the agent asked or said
  unless `include_text` is off, and on a public server anyone who knows the topic can read them.
- Jira mode sends your requests and token to Atlassian.
- Claude Code and Codex send your work to their providers under their own terms.

## Reporting a vulnerability

Report it privately through the repository's **Security** tab. Please do not open a public issue for it.
Only the latest version gets fixes.
