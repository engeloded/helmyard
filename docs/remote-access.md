# Remote access

By default SessionBay listens on `127.0.0.1:7171` and only this machine can reach it. For a phone, use
[Tailscale](#tailscale) or [Cloudflare](#cloudflare), which SessionBay sets up with you, or an [HTTPS proxy](#your-own-https-address)
of your own. With Tailscale nobody else can read what passes. Cloudflare needs no app on the phone, and can read it.

**An SSH tunnel** is the simplest for a laptop, and changes nothing on the server:

```sh
ssh -L 7171:127.0.0.1:7171 my-server
```

Then run `sessionbay login` on the server and open the link on the laptop, in Chrome or Firefox.

The setup of a new install asks under **Other devices** whether you want an address for a phone or another computer. It sets
nothing up by itself: after **Finish** it opens Settings > Remote access with your choice.

## Tailscale

[Tailscale](https://tailscale.com) gives your machines a private network of their own. Only your own network reaches the
address, so your phone needs the Tailscale app, signed in to the same account. Run `sessionbay remote`, or open **Settings >
Remote access**, and choose Tailscale. SessionBay says what is still missing, with the command or the page for it, and looks
again when you ask:

| Step | What you do |
|---|---|
| Install | Install Tailscale on the computer and on the phone |
| Sign in | `sudo tailscale up` on Linux, the Tailscale app on a Mac |
| HTTPS certificates | Turn on MagicDNS and HTTPS certificates on the [DNS page](https://login.tailscale.com/admin/dns) of your network |
| Allow your user (Linux) | `sudo tailscale set --operator=YOUR_USER`, only when SessionBay says that Tailscale refused |

SessionBay never runs these: `up` and `set` change settings of the whole machine, and need `sudo`.

**The names of your machines become public.** HTTPS certificates are listed in public logs, so anybody can read the name of
the machine and of your network there. They cannot reach the address with it. Rename a machine first if its name should not
be seen.

Then choose a port. 7443 is suggested: Funnel, Tailscale's way to the public internet, cannot open that one. 443 gives an
address without a number. A port at which Tailscale serves something else is not offered, and stays as it is. The login
cookie goes to every service on the machine's name, on any port.

SessionBay runs `tailscale serve` for the port, checks that the address leads here, restarts itself and offers the QR code. The
first use of an address makes its certificate, which can take a minute.

**Never turn Funnel on for this port.** It would put your login page on the public internet. SessionBay does not set up an
address on such a port. When Funnel is turned on later, SessionBay refuses what comes by it. It also looks every two minutes,
closes the address while Funnel is on for it, and says so in an alert. After a start the address is closed until Tailscale has
answered once. `sessionbay remote status` and `sessionbay doctor` say what is wrong with an address.

**Undoing it.** `sessionbay remote off`, another address and `sessionbay uninstall` take away the entry that SessionBay made, if it
is still what SessionBay wrote. An entry that you made before, or changed since, stays; one that you changed and that still leads
to SessionBay is named. SessionBay never runs `serve reset`,
`down` or `logout`. When it cannot take an entry away, for example without Tailscale's permission, it names it with the
command:

```sh
sudo tailscale serve --https=7443 off      # on a Mac without sudo
```

**Another port in `listen`** needs the address removed first, and nothing else in Tailscale that leads to the old port, whoever made
it. SessionBay does not save or apply such a change before. When Tailscale does not answer, SessionBay only knows of what it made itself. If SessionBay starts at
another port all the same, because you changed the file yourself, it takes its own entry away and closes the address. An entry of your own
stays: change it yourself. If others use the same computer, log your devices out then, since a program of theirs could have had the
old port meanwhile.

**When the machine gets another name in Tailscale, or another account,** SessionBay closes the address with the old name. Set it up again at
another port. The old entry stays in Tailscale's settings, where nobody gets to it, and a removal does not take it away. With the old name
or account it works again: look at `tailscale serve status` then, and turn it off with the command above. For a former name of the same account
`tailscale serve reset` takes it away at once, with all other entries.

`sessionbay remote off` tries again when no address is set up any more. `sessionbay uninstall --purge` deletes SessionBay's list of
such entries with its data, so note the command that it prints.

## Cloudflare

A [Cloudflare tunnel](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/) gives SessionBay a
name in a domain of yours that is at Cloudflare. The phone needs no app. Cloudflare Access stands in front and lets only you in.

**Cloudflare can read and change everything that passes,** your terminal and your login included, because HTTPS ends on its
servers. Take Tailscale if you do not want that.

Run `sessionbay remote`, or open **Settings > Remote access**, and choose Cloudflare. SessionBay says what is still missing, and looks
again when you ask:

| Step | Who | What |
|---|---|---|
| A domain at Cloudflare, and Zero Trust turned on | You | Cloudflare asks for a way to pay there, also on the free plan |
| Install `cloudflared` | You | From [Cloudflare's downloads](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/). SessionBay brings none of its own |
| Sign in and pick the domain | You | `cloudflared tunnel login` |
| The rule of Access | You, with the values that SessionBay shows | Under **Access controls > Applications**: a self-hosted application with exactly this hostname, and a rule that allows your e-mail address only |
| Team name and AUD tag | You | The team name is under **Settings**, the tag in the application under **Additional settings**. SessionBay needs both to check who comes, and neither is a secret |
| Tunnel, service, DNS record | SessionBay | In this order. The name is made last, when the door behind it has turned away a request without Access's token, and Cloudflare says that the tunnel is connected |

For the first sign-in on the phone, Access can send a code to your e-mail address: **One-time PIN**, under **Integrations >
Identity providers**. Take a name with one part before the domain, such as `sessionbay.example.com`: the usual certificate of Cloudflare
does not cover more.

**Two locks.** Access asks who you are before it lets a request through, and gives it a signed token. SessionBay checks that token on
every request that comes by the tunnel, before anything else: the signature, your team, this application, the time, and your address. So a
rule that was deleted or forgotten closes the address. SessionBay's own login comes after both.

**"not allowed here"** after Cloudflare's sign-in comes from SessionBay: the AUD tag, the team or the e-mail address is not the one that it was
given. A rule for a whole domain has another tag than the one for this name.

After the setup, and every 15 minutes, SessionBay asks the public address without a sign-in. If Access does not turn that away, a setup is undone,
and for an address that is in use the page and `sessionbay remote status` say so. Access answers a stranger even when the tunnel behind it is
dead. So SessionBay also asks Cloudflare whether the tunnel is there and connected, as long as `cloudflared` is signed in. A firewall that
lets nothing out to port 7844 is the usual reason when it is not.

When the sign-in of Access ends while the app is open, the app loads its page again, and Cloudflare asks who you are.

**Undoing it.** `sessionbay remote off`, another address and `sessionbay uninstall` stop the service and delete the tunnel that SessionBay
made, and no other. `cloudflared` has no command for the rest, so SessionBay names it and you delete it on Cloudflare's pages: the DNS
record of the name, and the application in Access. The page and `sessionbay remote` go on naming them until you say that they are deleted. While the old DNS record is there, the same name cannot be set up again. The file `~/.cloudflared/cert.pem` from your sign-in stays. **Whoever has that file can make tunnels
and names in your domain.** Delete it if nothing else uses it.

## Your own HTTPS address

**An HTTPS proxy that keeps others out** works too. Whichever you use, point it at
`127.0.0.1:7171`, let it pass WebSockets and the original `Host` header. Then tell SessionBay its address, in **Settings > Remote access** or with

```sh
sessionbay remote
```

SessionBay asks at the address whether it really leads here before it saves it, and restarts itself; the sessions live on. Give
SessionBay a hostname of its own, because the login cookie goes to everything on that hostname.

You can also write the address into the configuration yourself. The first one there is the one that links in alerts open:

```yaml
allowed_origins: [https://sessionbay.example.com]
```

**A recipe, step by step, for [Cloudflare Tunnel](https://engeloded.github.io/sessionbay/phone.html#cloudflare)** is in the
phone guide. That is a tunnel that you make and look after yourself, to SessionBay's usual port. SessionBay cannot tell what comes
through it from a program on this machine, and **does not check Access's token there**. The guided way [above](#cloudflare) does. A warning from the guide:

- A Cloudflare tunnel alone is public. Anyone who knows the name reaches your login page, so set up a client certificate or
  Cloudflare Access before you add the route. Cloudflare ends TLS on its own servers: it can see everything that passes,
  including your terminal.

Before you log in, open the address from a device that should be kept out. You should be turned away.

**Listening on the network** is possible with `listen: 0.0.0.0:7171`. A login is still needed, but the traffic is plain
HTTP, and whoever can read it can take over your login. Do it only inside a VPN or another network you trust.

**Closing the plain address.** Once you are logged in at the https address while SessionBay still listens on the network,
Home and Settings > Remote access offer **Close the plain address**. It sets `listen` to `127.0.0.1` with the same port and
restarts SessionBay; the sessions keep running. Browsers and other SessionBays that use the plain address have to use the new
one. It is not offered when the page would be cut off, as behind a proxy on another computer, or while something is wrong
with the https address. Another proxy on another computer that leads to the plain address, under `allowed_origins`, stops
working too. A `public_url` that is a plain http address of the network stays as it is, and links in alerts go on using it:
change it to the https address, or remove it.

### What the check says

| It says | What it means |
|---|---|
| Something else answers | The proxy leads to another program, or to nothing. The address is not saved |
| The name of the host is changed | The proxy sends its own `Host` header. Let it pass the original one. The address is not saved |
| A sign-in or a redirect stands in front, or the address refused the request | That is right for a proxy that keeps others out, with a login or a client certificate. If yours does not, look at its settings. SessionBay cannot look behind it, so open the address yourself, and save it if you know that it is yours |
| Not reached from this machine | Some networks do not lead back to themselves. Save it if it opens on your phone |
| The certificate is not trusted | Your phone will most likely not trust it either |

The check shows that the address leads here. It does not show who runs it: whoever runs a proxy or tunnel sees what passes through it,
your login codes included. So give only an address that is yours. An address that was saved without the proof is marked so.

`sessionbay remote status` shows what is set up, and `sessionbay remote off` removes it. Neither changes your proxy.
For an address of your own, choose **Other**.

## Logging in a phone

**Settings > Remote access** on a device that is logged in, or `sessionbay remote qr` on the machine itself, shows a QR code. Scan it
with the camera of the phone, and press **Log in**. Where the login page is open already, as in the app on the Home Screen, tap
**Scan QR code** there instead: it is offered on phones, tablets and narrow windows, over HTTPS, and takes only a code for the address you are on.
The code in letters beside the picture does the same when you type it into the login page.
You need the letters, or the button, when a sign-in page comes first, which can lose the code of the link. The app on the Home Screen of
an iPhone can need a login of its own.

A code logs in one device, once, for 10 minutes. One that was made on a device ends when that device is logged out.

## The devices that are logged in

**Settings > Remote access** lists every browser that is logged in, when it was used, and which one is yours. You can give each a
name, and log one out. That ends its terminals and its alerts at once and leaves the others alone. On the command line:

```sh
sessionbay remote devices              # the list
sessionbay remote devices remove ID    # log one out
sessionbay logout                      # log all of them out
```

When a browser logs in, the others get an alert: "A new device logged in", or "A device logged in again" for one that was
logged in already. The bell in the app keeps it among its last 50 alerts, also when alerts are off. A device whose page is
closed hears of it through web push or ntfy; [Alerts](features.md#alerts) says how to turn those on. If it was not you, log
that device out and look at what it did, because a login can run programs as you.

Never put SessionBay on the public internet with only its own login in front.
