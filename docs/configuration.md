# Configuration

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
  shop: { folder: ~/code/shop }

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

## Several servers

If you run Helmyard on more than one machine, list the others and the top bar gets a button that opens them (on a phone it
is under More). The command palette finds them too.

```yaml
servers:
  - { name: Desk, url: https://desk.example.com }
```

They are links and nothing more. Each server keeps its own login, and this one stores no token for them and asks them
nothing.

### Connected servers

**This is being built** ([#35](https://github.com/engeloded/helmyard/issues/35)). You add a server from the command line. The home
page then shows its live sessions with the server's name, and you can open them and type into them. "New", "Resume" and the
history ask for which server. Recent work on the home page, the bell and push alerts still know only the main server.

One Helmyard can reach another over SSH, so that only the first has to be reachable from your phone. Helmyard must be installed and
running on both, and `ssh my-vm` must work in a terminal on the first one, where you run:

```sh
helmyard servers add my-vm
```

It makes a key for this connection only. Then it shows you which line it would add to `~/.ssh/authorized_keys` on the other machine,
and how to take it back, and asks. Before you say yes nothing is changed there. If the new key does not work, the line is taken out
again.

| To | Run |
|---|---|
| See the connections | `helmyard servers` |
| End one, here | `helmyard servers remove my-vm` |
| See who may use this machine's Helmyard | `helmyard peers` |
| End that, on the machine itself | `helmyard peers remove NAME` |

- `--use-my-ssh` makes no key and changes nothing on the other machine. Your own SSH setup must then work without typing, also for a
  program in the background, which may not reach your SSH agent.
- A jump host in your SSH configuration is used too, and must also let a program in the background through.
- After a lost connection Helmyard tries again by itself. After a refused key or another host key it does not, since that could lock
  your account: `helmyard servers` says what is wrong.
- You may narrow the line in `authorized_keys` further, with `from="10.0.0.0/8"`, `expiry-time="20300101"`, `no-pty`,
  `no-port-forwarding`, `no-agent-forwarding`, `no-X11-forwarding` or `no-user-rc`. It must keep `restrict` and its command as they
  are. With any other option or command the bridge is refused, and `helmyard peers` warns of the line until you correct or remove it.
- `expiry-time` only stops new logins: SSH does not end one that is open when the time comes. `helmyard peers remove` ends it at once.
