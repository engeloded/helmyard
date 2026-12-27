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
