# Command line

`sessionbay help` shows every option, and `--help` after a command for sessions, such as `sessionbay send --help`, explains that one. These are the commands you are likely to need:

| Command | What it does |
|---|---|
| `sessionbay login`, `logout` | Log a browser in, or log all of them out. Over SSH, `login` also says how to open it from your computer |
| `sessionbay network` | Say how SessionBay is reached, and [choose how](install.md#on-a-server-without-a-screen): directly at one address of this machine, over plain HTTP, or through SSH. `--listen ADDRESS` does it without asking, with `--public` for an address that may be reached from the internet, and `--listen 127.0.0.1` closes the network again |
| `sessionbay remote` | [Set up an https address](#from-your-other-devices) for your other devices |
| `sessionbay remote devices` | See which browsers are logged in, and log one out with `remove ID` |
| `sessionbay launch -- "Fix the failing test"` | Start a session with the default agent. `--agent`, `--model`, `--effort`, `--cwd` and `--permissions` choose the rest, and `sessionbay launch --help` lists what there is |
| `sessionbay launch --shell` | Start a session that is only a shell |
| `sessionbay launch --temporary -- "..."` | Start a session that is [stopped by itself](#sessions-that-work-together) once its work is finished. `sessionbay keep` makes it a normal one |
| `sessionbay list`, `show ID` | See the sessions |
| `sessionbay stop ID`, `resume ID` | Stop a session, or bring it back |
| `sessionbay resume` | Pick one of your past conversations |
| `sessionbay wait ID`, `events` | Wait for a session, or read what happened |
| `sessionbay send ID FILE` | Send a message to a session |
| [`sessionbay progress`](#reporting-progress) | Report how far some work is |
| `sessionbay doctor` | Find what is wrong and how to fix it. A login that Jira refused is not sent again without `--fresh` |
| `sessionbay update` | Install the newest release |
| `sessionbay servers`, `peers` | [Connect SessionBays](configuration.md#connected-servers) on several machines. `servers add ADDRESS` takes what you give to ssh, or `ssh://me@my-server:2222` for another port |
| [`sessionbay tasks`, `taskctl`](#tickets) | Install or remove SessionBay Tasks, and work with its tickets |
| `sessionbay hooks`, `editor` | Install, remove or check the optional parts |
| [`sessionbay skill`](#the-skill-for-agents) | Install, remove or check the optional skill that tells your agents how to use this command |

Session commands take `--json` for scripts. `sessionbay wait` exits with 4 when the time is up.

## From your other devices

You can give SessionBay an https address at which your phone or another computer reaches it, through
[Tailscale](remote-access.md#tailscale), through Cloudflare or from a proxy or a tunnel that you run. Whoever logs in there can
run programs on this computer as you, and on the servers that you connected. On a computer of an employer, you need its
permission first.

| Command | What it does |
|---|---|
| `sessionbay remote` | Asks for the way and what it needs, checks the address, saves it and restarts SessionBay. Needs a terminal |
| `sessionbay remote status` | What is set up, whether it is in force and what to do next. `--json` for scripts |
| `sessionbay remote qr [ADDRESS]` | A QR code, a code in letters and a link that log one more device in. The picture is drawn only in a terminal that is wide enough |
| `sessionbay remote off` | Removes the address after asking; `--yes` does not ask. It takes away what SessionBay had Tailscale serve, or the tunnel that it made at Cloudflare, or tries again when that was left. Your own proxy or tunnel stays as it is |

Addresses in [`allowed_origins`](configuration.md) stay as they are, and `remote qr` works for those with `https://` too.

### Through Cloudflare

Your phone needs no app. You need a domain at Cloudflare and a Zero Trust team. Cloudflare ends the encryption, so it can read
what passes.

1. Install `cloudflared` and sign it in with `cloudflared tunnel login`, where you pick the domain.
2. Run `sessionbay remote` and choose Cloudflare. It asks for the address, such as `https://sessionbay.example.com`, and then shows
   the Access application to make for it: who may come in is your own e-mail address only.
3. Give it the team name, the Application Audience (AUD) Tag and that e-mail address. SessionBay makes the tunnel, runs it as a
   service of your user, has the name lead there and checks that Cloudflare's sign-in stands before it.

On the phone you meet Cloudflare's sign-in first. If the link of `remote qr` loses what stands behind its `#`, type the code in
letters. To change who may come in, run `sessionbay remote` again with the same address.

`remote off` and `sessionbay uninstall` delete the tunnel. Delete the DNS record of the name and the Access application yourself
on Cloudflare's dashboard: SessionBay names them until you say that this is done. `~/.cloudflared/cert.pem` stays: whoever has it can change tunnels and DNS names of your domain, so
delete it if nothing else uses it.

A `cloudflared` that you set up yourself to lead to SessionBay's port is your own: SessionBay does not check who comes through it,
and `sessionbay doctor` does not look for it.

## Tickets

These are for [SessionBay Tasks](features.md#tickets), the boards on this machine.

| Command | What it does |
|---|---|
| `sessionbay tasks install [--mcp]` | Installs it, with Python 3.11 or later. Only `--mcp` downloads packages, for the [MCP server](install.md#sessionbay-tasks) |
| `sessionbay tasks status` | Says what is installed |
| `sessionbay tasks uninstall` | Removes it. Boards, tickets and settings stay. It refuses while a project of the configuration uses it, unless `--force` |
| `sessionbay taskctl project add NAME --root FOLDER` | Makes a board: tickets as files in the repository, or with `--database` in a database outside of it |
| `sessionbay taskctl list`, `read ID`, `search`, `board` | Read tickets |
| `sessionbay taskctl create`, `update ID` | Make and change tickets |
| `sessionbay taskctl mcp` | The MCP server for agents, on standard input and output |

`taskctl` takes the project of the folder that you are in, or `--project`. `sessionbay taskctl --help` lists all, and
[the design](tasks-design.md) describes import, publishing and backups.

`sessionbay launch --ticket KEY` says which ticket a session is for, and `--action NAME` takes the agent and the reboot setting of
an [action](configuration.md#actions). Its prompt is not sent.

## Sessions that work together

Agents and scripts can use the `sessionbay` command too. A session can start another one, wait until it finishes, send it a
message and report progress that you see on the home page. A message is typed only when the other agent is idle, and it says
that it came from a session and not from you.

```sh
id=$(sessionbay launch --temporary -- "Run the tests and list what fails" | head -n 1)
sessionbay wait "$id"
sessionbay send "$id" next-task.md
```

A session launched with `--temporary` is stopped once its work is finished and it was idle for 10 minutes. It stays in
the history and can be resumed. A new turn, a message or typing in its terminal starts the 10 minutes again. It is not
stopped while it asks something, after a failed turn or a usage limit, while a session that it started or a subagent of it
works, or while a command that it left running goes on. Such a command alone keeps it for an hour. Writing to it yourself in Chat, `sessionbay keep`
(`--session ID` for another one) or resuming it makes it a normal session. The parent can still `sessionbay stop` it at once.
A shell cannot be temporary.

### The skill for agents

An agent that writes these commands from memory gets some of them wrong. `sessionbay skill install` gives Claude Code and Codex
a short skill: what SessionBay is, which commands there are, and to read their help first. It lets an agent find, message and wait
for your other sessions, and start, resume or stop sessions, also without being asked. An agent that wants another one, such as to
review its work, then starts a session that you can see and answer, and no hidden `claude -p` or `codex exec`. It is told to report
progress and change settings only when you ask. The setup and Settings > Agents offer it too, with its whole text.

The agents find the skill and decide by themselves when to read it. In Claude Code it is not in the menu of `/`, since it is nothing
for you to start. Codex has no setting for that. Its sandbox hides SessionBay from the command, so Codex may ask you to let it run
outside.

It is optional and only you install it, since it uses tokens: its name and description, about 90 tokens, are in every session of
the agent, also outside SessionBay. An agent that uses it reads about 460 more, and the help of the commands.
Codex usually lists only the name of a skill, which is less. Each message to another session starts a turn there, and each
session that an agent starts has turns of its own. Both use far more than the skill.

| Command | What it does |
|---|---|
| `sessionbay skill install [claude] [codex]` | Writes `skills/sessionbay-agent-sessions/SKILL.md` in `~/.claude` (or `CLAUDE_CONFIG_DIR`) and in `~/.agents`, where Codex looks. Without a name it is for the agents found on this machine. An update of SessionBay updates it too, unless you edited it |
| `sessionbay skill status` | Says whether it is there |
| `sessionbay skill uninstall` | Removes it. `sessionbay uninstall` does so too |

`--dry-run` only shows what would be done. Another skill with the same name is left alone, and a copy is kept of one that
you edited. A link that you made there is not changed either.

## Reporting progress

`sessionbay progress` posts a report to Overview. A report can include steps, the current step, a status, a blocker and links.
Ask the agent to call the command at milestones on tasks you want to track. The agent's instructions and tool calls use
extra model tokens. Calling the CLI directly from a script does not call a model.

From inside a SessionBay session:

```sh
sessionbay progress --title 'Add saved searches' \
  --step 'Implement' --step 'Verify' --current 1 --status 'Working'
sessionbay progress --current 2 --status 'Running checks'
```

The first step is 1. Calling the command with no updates shows the current report. Use `--blocker` or `--link LABEL=URL`
to add detail and `--clear` to remove the report. Outside a session, pass `--session ID` or `--group KEY`.
The key of a ticket's group names its project, as in `ticket:shop/AB-1` or `epic:shop/AB-1`, with the board before the
ticket where the project's boards can have the same keys. The older `ticket:AB-1` still works here and in `events` and
`wait` while only one project can have that ticket.
If a project gets another name or loses its source, a report of such a group stays under the old key.
