# Remote access: design

**Status: all three parts are built, and tried with stand-ins for Tailscale and Cloudflare only.** What users need is in
[remote-access.md](remote-access.md). This page says why it is as it is, and what was left out.

`sessionbay remote`, and **Settings > Remote access**, connect a phone or another computer to SessionBay over HTTPS. SessionBay does
the setup itself, except for what only the user can do in their own accounts. There is still no server of ours.

```
How should your devices connect?

1. Tailscale    Private. Needs the Tailscale app on your phone too.
2. Cloudflare   No app on the phone. Needs a domain at Cloudflare. Cloudflare can read the traffic.
3. Other        I have my own HTTPS address.
```

## Decisions

| Decision | Why |
|---|---|
| Two guided ways, and "Other". None is required | Some people cannot install Tailscale, others have no domain |
| Tailscale means `serve`, never Funnel | `serve` is private from the start. Funnel is public |
| Cloudflare means a tunnel **with Access**, and the daemon checks Access's token itself | A tunnel alone is public. A forgotten or removed Access rule must close the door, not open it |
| Say plainly that Cloudflare can read and change everything that passes | It ends TLS on its servers. HTTPS on this computer does not change that |
| Use the installed `tailscale` and `cloudflared`; bundle neither | They keep their own security updates |
| The web app stays the client. No native app | It works on both kinds of phone, web push included |
| SessionBay's own login stays, behind either way | A second lock |

**Looked at and left out for now**

- *Encryption of our own in the web app, with keys paired by QR code.* It stops passive reading by Cloudflare, but Cloudflare also
  delivers the JavaScript that holds the keys, so it does not stop a changed app. A service worker cannot fix that: the
  browser fetches its updates past it.
- *A native app with mTLS inside the tunnel.* It closes that gap. It costs an app to maintain, and on an iPhone a paid
  account, review and another way to send alerts.
- *Tailscale Funnel with a passkey gate in front.* TLS ends on this computer and the phone needs no app, but the gate would be public.
  It needs a prototype, a security review and a change to [SECURITY.md](../SECURITY.md) first.

## What there is already

| What | Where |
|---|---|
| One-time codes and links | `internal/api/login.go`, `cmd/sessionbay/login.go` |
| The record, the check of an address, the squares of a QR code | `internal/remote` |
| The routes of the remote access | `internal/api/remote.go` |
| The login cookie, and the `Host` and `Origin` checks | `internal/api/auth.go` |
| Logins, with `created_at`, `last_used_at` and a name | `logins` in `internal/store/schema.go`, `internal/store/logins.go` |
| The list of devices, renaming and ending one | `internal/api/devices.go`, `cmd/sessionbay/remote.go`, `web/src/components/settings/DevicesPanel.tsx` |
| "A new device logged in" | `internal/notifier/device.go` |
| Addresses at which browsers log in | `loginOrigins` in `internal/api/network.go` |
| The base of the links in alerts | `LinkBase` in `internal/config/ntfy.go` |
| Writing and running user services | `internal/service` |
| Routes closed to other SessionBays unless listed | `notForPeers` in `internal/api/peers.go` |

## Part 1: the shared part

Two pull requests, see [Order](#order). Useful alone: it gives a QR code and a device list to those who have an address already.

### The record

What SessionBay set up is kept in `remote.json` in the data folder, mode 0600: the way, the origin, what was created (so that it can be
undone) and how far the setup came. It holds no secret.

It is **not** written into `config.yaml`: that file is the user's, comments and all, and undoing would mean editing it again. The
effective origins are `allowed_origins`, in their order, **then** the record's origin, so that nothing changes for who has set one already.
Make them in one place and use that everywhere origins are used today:

| Use | Where |
|---|---|
| The guard | `newGuard` in `internal/api/server.go` |
| The links of `sessionbay login` | `loginOrigins` in `internal/api/network.go` |
| Not locking the asking page out | `refuseShutOut` in `internal/api/configfile.go` |
| Links in ntfy alerts, and their test | `LinkBase` in `internal/daemon/alerts.go` and `internal/api/ntfy.go`; the web's copy in `web/src/lib/ntfy.ts` |
| The contact of web push | `contact` in `internal/daemon/alerts.go` |

Built. The record has a version. One that is broken, or of a version or a way that this program does not know, adds no origin, and `doctor` says so.
`sessionbay uninstall --purge` must know the file (`internal/install/purge.go`).

The daemon owns the record; the command line goes through the API. The guard takes its origins at start, so applying means a
restart, which leaves the agents alone. `applyConfig` restarts only when `config.yaml` changed, so take the restart out of it
into something both use, with its checks: a daemon that is no service, and an editor that is being installed. Where the daemon cannot
restart itself, say what to do.

### Devices

Built.

- A migration (`schemaV11`) adds `name` to `logins`, empty for those from before ("Unknown browser" in the page). The browser proposes one at the login, such as "Safari
  on iPhone", and the user can change it. It is untrusted text: bound its length, drop control characters, show it as text.
- `GET /api/logins` lists id, name, created, last used, whether it holds a connection now, and which one asks. Never the hash. Leave out those that
  are over. `last_used_at` is written once an hour at most (`LoginUseEvery`), so the page says "active now" for an open connection, and
  otherwise nothing finer than an hour.
- A browser that logs in again takes the name of the login it replaces, which the user may have given.
- `PATCH /api/logins/{id}` renames. `DELETE /api/logins/{id}` ends one; its push subscriptions go with it through the foreign key.
  Ending the login that asks is a logout: the cookie goes too.
- Ending one login must close **that login's** connections and no others: terminals, streams, the editor, and those passed on to connected
  servers. `gate.open` only knows "a browser", so let it hold the login's id. Keep the second look at the ledger in `Server.hold`: it covers
  a connection that is let in just before its login ends. A change looks once more too, since the body of a request can come long after its
  head, and once an hour the daemon closes what is held open by a login whose 90 days are over. A logout, and a login that replaces an older one of the same browser, then close only their own as well.
- `sessionbay remote devices` and `sessionbay remote devices remove ID`. `sessionbay logout` stays: it ends all.

### Codes from a logged-in browser

Built. `POST /api/login/code` accepts a logged-in browser that names one of the https addresses in force, to show a QR code in Settings.
This gives no new power, since a login is a shell already, but a stolen login could make itself another. So:

- a code that a browser made is worth nothing once the login that made it has ended, so ending a stolen login ends its open codes as well;
- the devices that are logged in get an alert, "A new device logged in", with its name and a link to the list. Not for a browser that replaces its
  own login: that one says "A device logged in again" (the plan was no alert at all, but then whoever has a stolen cookie could log in
  with it and stay unseen). An `Event` of `internal/notifier` is about a session today: `Public()` would call this "A session needs you", and `deepLink`
  knows sessions only. With hidden titles it says "A new device logged in" without the name. It goes out once and is not
  something that waits for the user, so it must not enter `Waits`. The bell keeps it whatever `alerts.browser` says, and has it before the
  login is answered, so that whoever logs in cannot be faster. Built with 1a: the alert is of use for codes of the command line too;
- `DELETE /api/logins` (all) stays with the command line;
- the new routes stay closed to other SessionBays. Test that.

### The QR code

It holds the same link as `sessionbay login` for one HTTPS origin, with the code behind `#`. A user may have several origins, or one
in `allowed_origins` and no record: `remote qr` and the page then let them choose. Without any HTTPS origin there is no QR code, only what to do.

- The daemon makes the squares, and the terminal and the page draw the same ones. So one small Go library is enough, with a license that
  fits. No outside service, and no request that has the link in its address.
- Always dark on light with the quiet edge around it, in the dark theme and in a dark terminal too.
- A code is made when the user asks for it, not when the page opens: only five can be open, and a new one pushes out the oldest.
- **Always show the code in letters beside it.** A sign-in page on the way (Access) may lose what is behind the `#`, and an app on
  an iPhone's Home Screen may not share the login of Safari and need a code of its own.
- The login page says today to run `sessionbay login`. It should name Settings on a device that is logged in as well.

### Other: the user's own address

Take an `https://` origin, no path. Check that **this** SessionBay answers there, with the right `Host`, before saving. The guard refuses a host that it
does not know, so `/api/healthz` cannot be the check. Instead:

1. The daemon makes a random challenge and a random key, in memory, good for one check and some seconds.
2. It asks `GET <origin>/api/remote/check/<challenge>`.
3. While that check runs, and only then, the guard lets exactly this path through for exactly that host, without a login. The answer is an HMAC of the challenge and
   the `Host` that arrived, made with the key. So neither a server that repeats what it gets nor a proxy that changes `Host` passes.
   At any other time the path is refused like every other.

Built. Only one check runs at a time. Do not follow redirects, check certificates, bound time and size, and never show or log a body. The outcomes are: it is this SessionBay; something else
answers; the `Host` is changed on the way; a sign-in or a redirect stands in front; it cannot be reached from here. The last two are not failures: the address may be
right all the same, so say so and let the user save it.

### Commands and routes

```
sessionbay remote                      choose a way and set it up, or go on with a setup that stopped
sessionbay remote status [--json]
sessionbay remote qr                   a code for one more device
sessionbay remote devices [remove ID]
sessionbay remote off                  undo what SessionBay set up
```

Only the ways that are built are offered. With "Other", `remote off` only removes the record.

In the web app this is a section of its own, `remote`, "Remote access", beside "Network", which keeps `listen` and `allowed_origins`.

The page and the command use the same routes and the same steps. A setup is a list of steps, each with a check of whether it is done already, so that
"go on" is simply running it again. Each step that changes something outside SessionBay is shown first and needs a yes.

## Part 2: Tailscale

Built. What users need is in [remote-access.md](remote-access.md#tailscale).

| Step | Who | How |
|---|---|---|
| Install | User | SessionBay shows the link. It also looks for the program where it is not on the `PATH`, such as inside the app on macOS |
| Sign in | User | `tailscale status --json`; if needed SessionBay shows `sudo tailscale up`, or names the app on macOS, and looks again |
| Allow without `sudo` (Linux) | User, once | `sudo tailscale set --operator=USER`, shown only when serve is refused for it |
| MagicDNS and HTTPS certificates | User, once | Link to the console. Say that machine names then appear in public certificate logs |
| Serve | SessionBay | `tailscale serve --bg --yes --https=PORT http://127.0.0.1:<the port of the daemon>` |
| Check, record, restart, QR code | SessionBay | Part 1 |

- **SessionBay never runs `tailscale up`, `login` or `set`.** The plan was to run `up` on a machine that is not signed in. It
  needs root on Linux, and can reset settings that the user chose.
- **7443 is suggested first, 443 is the other port.** Funnel can only open 443, 8443 and 10000, so 7443 stays private whatever
  is turned on later.
- **`tailscale serve status --json` is read first, and an entry that is not ours is never replaced.** The login cookie goes to
  every service on that hostname, on any port.
- **Funnel on our port is refused.** It is checked again while the daemon runs and in `doctor`; when it was turned on later, the
  address is closed and an alert raised, until it is off again. After a start the address is closed until there was an answer. A
  request with the header `Tailscale-Funnel-Request`, which Tailscale sets itself, is refused whatever host it names.
- **The address is closed whenever it does not lead here**: after a change of the port, with something else served there, or
  under a name that the machine no longer has. Whoever is at the other end gets the login cookie of each device.
- Undo with `tailscale serve --https=PORT off`, only if the entry is still what we wrote, with Funnel on or off. One that was
  changed and still leads here stays on the list. Never `serve reset`, `down` or `logout`.
- **What is to be undone has a list of its own,** `remote-undo.json` in the data folder. A change writes to it what it made or
  is about to make, and takes away what the record does not name. So a change that stops half way, or that Tailscale refuses,
  leaves nothing that is forgotten. `sessionbay uninstall` reads the list and the record, and asks Tailscale itself.
- **The check of the address dials this machine's own address in the tailnet,** so that no name server and no proxy of the
  machine counts. It waits for the first certificate.
- The JSON is marked as subject to change. Parse only what is needed, and stop when something is missing.

## Part 3: Cloudflare

| Step | Who | How |
|---|---|---|
| A domain at Cloudflare, Zero Trust set up once | User | Links and a check list |
| Install `cloudflared` | User | A link. A download by SessionBay is left out: it would have to keep up with its security updates |
| Sign in and pick the domain | User, on Cloudflare's page | `cloudflared tunnel login`, unless its `cert.pem` is there |
| The Access application and rule | User, guided | See below. **Before** the address exists |
| Tunnel | SessionBay | `cloudflared tunnel create` with a name of our own |
| Service | SessionBay | A user service through `internal/service`, with **its own `--config`** and credentials in the data folder |
| DNS | SessionBay, last | `cloudflared tunnel route dns`, never with `--overwrite-dns` |
| Check, record, restart, QR code | SessionBay | Part 1 |

### A listener of its own

The tunnel does not lead to the daemon's port but to a Unix socket in the data folder (`service: unix:...`), mode 0600 in a folder of mode 0700. A
socket's path may have about 100 characters: check it, and say so when the data folder is too deep. So the daemon knows for
certain what came through the tunnel, instead of trusting a `Host` header. On this listener:

1. **Every request needs a valid Access token**, static files, the login and the health check included. This comes before anything else.
2. Only the tunnel's own hostname is accepted as `Host`. Loopback names are refused.
3. The command line's token, the agents' hook route and the bridge of other SessionBays do not count here.

`ownIP` and `isLocalProcess` expect TCP addresses. They should say no for a socket; test it. A `cloudflared` that someone set up
by hand to the port goes on working as today, without this check. Neither the daemon nor `doctor` can tell it from a program of this
machine, so remote-access.md says so.

### Checking the token

The header is `Cf-Access-Jwt-Assertion`. The keys are at `https://TEAM.cloudflareaccess.com/cdn-cgi/access/certs`.

- Check the signature, the issuer (the team's address), the audience (the application's tag), the expiry and the start. Accept
  only the algorithm that Cloudflare documents. Never take the address of the keys from the token.
- Keep the keys for a while; fetch again for an unknown key id, but not more often than once a minute. **No keys, no entry.**
- The user gives the team and the audience tag. They are no secrets, and stay in the record.
- Close WebSockets when the token they came with ends.
- Prefer a maintained library. `golang-jwt/jwt/v5` is an indirect dependency already.

### The Access rule

**Guided, the default.** Link to the right page, and show each value to enter: the hostname, and an Allow rule for the user's
address only. Then ask for the team and the audience tag.

**With an API token: left out.** SessionBay could make the application itself with a token that may edit Access and nothing else. It saves
some clicks once, and asks the user to make and hand over a key to the very lock that protects the address.

**The checks.** Before the DNS record is made, a request without a token sent straight to the socket must be turned away **by the daemon**. This is the lock
that counts, since Access cannot be tried before the address exists. Right after, a request without a token to the public address must be
turned away **by Access**. Access does so even when the tunnel is dead, so before the record is made `cloudflared tunnel info` must also say
that the tunnel is connected. (`tunnel list` named the connections until October 2026.) An answer that is not understood stops nothing. If either gets through, stop the service and give no QR code. The public address is asked again every 15 minutes.

**When the sign-in ends while the app is open.** Access answers a request of a page with a redirect to another site, which the page
sees as a lost connection. With the header `X-Requested-With: XMLHttpRequest` it answers 401. The daemon always gives its reason with a 401, so one without a
reason is not its own, and the app then loads its page anew, past the copy that the service worker keeps.

### Undo

Stop and remove our service, delete our tunnel, remove our files. `cloudflared` has no command that removes the DNS record, so
name the record and link to where the user deletes it; the same for the Access application. Only a name that SessionBay itself led to a tunnel is
named (`tunnel/names.json`), until the user says that it is deleted: a record that was there before is somebody else's. Leave
`cert.pem` and any other tunnel alone. Say that `cert.pem` can create tunnels on that domain and that it may be deleted if nothing else uses it.

## Together with connected servers

Remote access is how the user's devices reach this SessionBay. Connected servers (issue #35) are other SessionBays that this one
reaches. Agreed with that work:

- WebSockets passed on to a server go through `Server.hold` with the browser's own request (`heldWriter` in
  `internal/api/servers.go`). So once `hold` keeps the login's id, ending one login closes those too. Add a case with two logins
  beside `TestAForwardedSocketEndsWithTheLogin`: one ends, the other keeps its socket.
- Other SessionBays stay refused on `POST /api/login/code`, and the new routes stay out of `peer.Routes()`.
- "A new device logged in" is not forwarded from a connected server in the first version: the bell and its stream leave it out when
  another SessionBay asks. The activity of the home page never has it: a page of an older version, which the browser kept, would fail on it.
- The words: **Servers** are other SessionBays, **Remote access** is for the user's devices. "Pair" and "peer" are not used here.
- That work has `schemaV10`, and the devices have `schemaV11`.
- A login here reaches every connected server. When there are any, the setup says so before it opens an address.

**Later, and not part of this work:** connected servers use SSH only for now. An HTTPS transport could use the addresses made here. Through Tailscale or the
user's own address it would reach the normal listener. Through Cloudflare it would need an Access service token to pass Access, and the tunnel's listener
would have to accept a second kind of caller. In both cases it needs a paired token of its own, limited to `peer.Routes()`; Access alone never makes a peer.
So keep "who may pass this listener" in one place and closed by default, and build nothing for it now.

## Safety rules for all parts

- Never leave an address open half way: what the daemon itself refuses is made and checked before the address exists.
- Change nothing that SessionBay did not create.
- Run programs with argument lists, not through a shell. Check hostnames and team names strictly.
- Never log codes, tokens, sign-in links or whole outputs of these programs.
- `remote off` from a device that connects through the address being removed says that it will lose the connection, and asks.
- Uninstall undoes the remote setup, or says what is left.
- On a computer that belongs to an employer, the user needs its permission for any remote route. Say so once in the setup. SessionBay hides nothing
  and works around no restriction.

## Tests

- Fake `tailscale` and `cloudflared` programs, private folders, a private socket and free ports. **Never the real programs in
  a test:** a developer's machine may have both, signed in and in use.
- The Access check: valid, expired, not yet valid, wrong audience, wrong issuer, wrong key, unknown key id, `alg: none`, an HMAC signed
  with the public key, no header, two headers, keys that cannot be fetched.
- The tunnel's listener: every route without a token, a loopback `Host`, the command line's token, the hook route.
- The check of an address: a server that repeats what it gets, a changed `Host`, a redirect, a wrong certificate, a slow and an endless answer; the path
  before, after and beside a check, and for another host.
- A record that is missing, broken, or from a newer version.
- A login that is ended loses its WebSockets and alerts, and the others keep theirs.
- Setup stopped after each step, then continued, then undone. Entries of the user are unchanged.
- The pages at desktop and phone size.

By hand, on a real iPhone and a real Android phone, before calling it supported (SECURITY.md says that no proxy setup was verified end to end):

- [ ] Log in by QR code, in the browser and in the installed app, through both ways
- [ ] Web push with the app closed
- [ ] The terminal and Chat after the phone slept, and after a change from Wi-Fi to mobile data
- [ ] An Access session that ends while the installed app is open: it must lead back to the sign-in, not to a blank page
- [ ] Photos of the usual size
- [ ] A device that should be kept out is kept out

## Order

1. **Shared part**, in two pull requests:
   - 1a, **devices**: names, the list, ending one login, the alert.
   - 1b, **address and QR code**: the record and origins, codes from a browser, the QR code, "Other", the commands, the settings page.
2. **Tailscale.**
3. **Cloudflare**, the listener and the token check first, the guided setup after them. Run a security review before the merge.

Each is a pull request against `develop`, with its tests, `doctor` checks and changes to `remote-access.md`, `SECURITY.md`,
`command-line.md`. The website's phone guide waits for the release that has the part, since a merge publishes the website
([releasing.md](releasing.md)). Before 2 and 3, compare the commands and page names here with the current documentation of
Tailscale and Cloudflare: they were taken from the help texts of `tailscale` 1.106.6 and `cloudflared` 2026.12.0.
