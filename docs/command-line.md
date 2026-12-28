# Command line

Run `helmyard` alone to see every option. These are the commands you are likely to need:

| Command | What it does |
|---|---|
| `helmyard login`, `logout` | Log a browser in, or log all of them out |
| `helmyard remote` | [Set up an https address](#from-your-other-devices) for your other devices |
| `helmyard remote devices` | See which browsers are logged in, and log one out with `remove ID` |
| `helmyard launch -- "Fix the failing test"` | Start a session with the default agent. `--agent`, `--model`, `--effort`, `--cwd` and `--permissions` choose the rest, and `helmyard launch --help` lists what there is |
| `helmyard launch --shell` | Start a session that is only a shell |
| `helmyard list`, `show ID` | See the sessions |
| `helmyard stop ID`, `resume ID` | Stop a session, or bring it back |
| `helmyard resume` | Pick one of your past conversations |
| `helmyard wait ID`, `events` | Wait for a session, or read what happened |
| `helmyard send ID FILE` | Send a message to a session |
| `helmyard progress` | Report how far some work is |
| `helmyard doctor` | Find what is wrong and how to fix it |
| `helmyard update` | Install the newest release |
| `helmyard servers`, `peers` | [Connect Helmyards](configuration.md#connected-servers) on several machines |
| `helmyard hooks`, `editor` | Install, remove or check the optional parts |

Session commands take `--json` for scripts. `helmyard wait` exits with 4 when the time is up.

## From your other devices

You can give Helmyard an https address at which your phone or another computer reaches it, through
[Tailscale](remote-access.md#tailscale) or from a proxy or a tunnel that you run. Whoever logs in there can
run programs on this computer as you, and on the servers that you connected. On a computer of an employer, you need its
permission first.

| Command | What it does |
|---|---|
| `helmyard remote` | Asks for the way and the address or port, checks that the address leads to this Helmyard, saves it and restarts Helmyard. Needs a terminal |
| `helmyard remote status` | What is set up, whether it is in force and what to do next. `--json` for scripts |
| `helmyard remote qr [ADDRESS]` | A QR code, a code in letters and a link that log one more device in. The picture is drawn only in a terminal that is wide enough |
| `helmyard remote off` | Removes the address after asking; `--yes` does not ask. It takes away what Helmyard had Tailscale serve, or tries again when that was left. Your proxy or tunnel stays as it is |

Addresses in [`allowed_origins`](configuration.md) stay as they are, and `remote qr` works for those with `https://` too.

## Sessions that work together

Agents and scripts can use the `helmyard` command too. A session can start another one, wait until it finishes, send it a
message and report progress that you see on the home page. A message is typed only when the other agent is idle, and it says
that it came from a session and not from you.

```sh
id=$(helmyard launch -- "Run the tests and list what fails" | head -n 1)
helmyard wait "$id"
helmyard send "$id" next-task.md
```
