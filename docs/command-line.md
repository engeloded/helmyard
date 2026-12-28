# Command line

Run `helmyard` alone to see every option. These are the commands you are likely to need:

| Command | What it does |
|---|---|
| `helmyard login`, `logout` | Log a browser in, or log all of them out. Over SSH, `login` also says [how to reach it](install.md#on-a-server-without-a-screen) from your computer |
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
| `helmyard servers`, `peers` | [Connect Helmyards](configuration.md#connected-servers) on several machines. `servers add ADDRESS` takes what you give to ssh, or `ssh://me@my-server:2222` for another port |
| `helmyard hooks`, `editor` | Install, remove or check the optional parts |

Session commands take `--json` for scripts. `helmyard wait` exits with 4 when the time is up.

## Sessions that work together

Agents and scripts can use the `helmyard` command too. A session can start another one, wait until it finishes, send it a
message and report progress that you see on the home page. A message is typed only when the other agent is idle, and it says
that it came from a session and not from you.

```sh
id=$(helmyard launch -- "Run the tests and list what fails" | head -n 1)
helmyard wait "$id"
helmyard send "$id" next-task.md
```
