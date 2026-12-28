# Remote access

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

**Recipes, step by step, for [Tailscale](https://engeloded.github.io/helmyard/phone.html#tailscale) and
[Cloudflare Tunnel](https://engeloded.github.io/helmyard/phone.html#cloudflare)** are in the phone guide. Two warnings from there:

- With Tailscale use `serve`, not `funnel`: Funnel is public.
- A Cloudflare tunnel alone is public. Anyone who knows the name reaches your login page, so set up a client certificate or
  Cloudflare Access before you add the route. Cloudflare ends TLS on its own servers: it can see everything that passes,
  including your terminal.

Before you log in, open the address from a device that should be kept out. You should be turned away.

**Listening on the network** is possible with `listen: 0.0.0.0:7171`. A login is still needed, but the traffic is plain
HTTP, and whoever can read it can take over your login. Do it only inside a VPN or another network you trust.

## The devices that are logged in

**Settings > Remote access** lists every browser that is logged in, when it was used, and which one is yours. You can give each a
name, and log one out. That ends its terminals and its alerts at once and leaves the others alone. On the command line:

```sh
helmyard remote devices              # the list
helmyard remote devices remove ID    # log one out
helmyard logout                      # log all of them out
```

When a browser logs in, the others get an alert: "A new device logged in", or "A device logged in again" for one that was
logged in already. The bell in the app keeps it among its last 50 alerts, also when alerts are off. A device whose page is
closed hears of it through web push or ntfy; [Alerts](features.md#alerts) says how to turn those on. If it was not you, log
that device out and look at what it did, because a login can run programs as you.

Never put Helmyard on the public internet with only its own login in front.
