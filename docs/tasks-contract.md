# Tickets: one contract for every source

**Experimental and off by default.** The Tasks page, the names of sessions on the home page and the actions of tickets work with one
source for each project: SessionBay Tasks, Jira Cloud or GitHub Issues. They know only the types in `internal/tracker`. A source says itself what its
boards can do, and the page offers exactly that. No page asks which source it has.

## Turning one on

The browser setup asks for the source of each project and writes what is below. For SessionBay Tasks it also offers to install what that
needs. It offers SessionBay Tasks, Jira or none; GitHub is set in the file. Another choice later removes no board and no ticket.

```yaml
experimental: { jira: true }     # or github, or tasks for SessionBay Tasks
projects:
  shop:
    folder: ~/work/shop            # says which sessions are of the project; a source needs it
    tasks:
      mode: jira                   # off, jira, github or builtin
      site: https://company.atlassian.net
      email: me@company.example
      token: { file: ~/.config/sessionbay/jira-token }
      boards: [AB, SHOP]           # projects of Jira, or owner/repo on GitHub
      write: true                  # lets you change tickets in Jira and on GitHub; off by default
  tool:
    folder: ~/work/tool
    tasks: { mode: github, boards: [demo/tool] }
  notes: { folder: ~/notes }       # no tickets, and nobody is asked for any
```

**Each project has its own source**, with its own login, and several work at the same time. A session belongs to the project whose folder it
is in, also from a worktree of its repository; of two folders inside each other, the inner one counts. Worktrees
are known of the repository that the project's folder is in, and of those up to four folders below it (the first 2000 folders are looked
through, and none inside a linked worktree or a submodule); one that was moved without
`git worktree move` needs `git worktree repair`. So a session can only be about a
ticket of its own project, and the same key in another project is another ticket. A session keeps the project that it was linked in: if its
folder belongs to another one after a change of the configuration, or the project has a new name, its ticket is no more than a key until you
link it again. Two projects with a source cannot share a folder.

With `boards`, your own tickets in Jira are those of these boards, and nothing else of the site is shown or changed. Without it they are
all that are yours on the site. GitHub needs at least one repository, and shows your issues of those. SessionBay Tasks shows the boards whose
folder is in that of the project.

The block `tasks:` at the top of the file, which was one source for the whole app, does nothing any more, and SessionBay says so at the
start. Move it under the project that it is for.

Jira's token can be one without scopes, which may do what your account may, or one **with scopes**. Reading needs the classic
scopes `read:jira-work` and `read:jira-user`, and `write: true` needs `write:jira-work` too. A token that lacks one is told as that,
and is not taken for a refused login. A token with scopes works only with `cloud_id`.

`github` needs no login here: it runs `gh`, which has yours (`gh auth login`), and only ever asks github.com. `builtin` needs
`sessionbay tasks install` and a board in the folder (`sessionbay taskctl project add`), and neither `boards` nor `write`. `ticket_pattern` of
the block finds the keys in the names of its sessions. By default that is `owner/repo#12` with `github`, and else the `ticket_pattern` at the
top of the file.

**Starting a session can move the ticket.** With `start_moves_ticket: true` in the `tasks` of a project, off by default, a ticket that waits goes to In Progress once
you have started a session from it on the page. It goes to the status of that name, else to the only one that means work under way; with several
it stays. One that is under way or closed stays too. Off, the source is not even asked. Jira needs `write` as well. GitHub issues have no such
status, and a board that can only be read here is not changed: the page says so. As with every change in Jira, somebody else can be faster in
the moment between the look and the write.

## What each source can do

| | SessionBay Tasks | Jira Cloud | GitHub Issues |
|---|---|---|---|
| Boards | its projects | my tickets, each project of `boards` | my issues, each repository of `boards` |
| Change | everything a ticket has: title, type, status, priority, component, effort, labels, models, what it waits for, text | title, status, priority, labels | title, status, labels, assignees, text, milestone, parent, sub-issues, blocked by |
| New ticket | yes | in a project, for types that ask for no more than the form has | in a repository |
| Comments | none | read and write | read and write |
| History | its log, kept since the board had one; boards in files have theirs in Git | changelog | timeline |
| Closed tickets, search in all texts | yes | in a project | in a repository, my issues too |
| Many at once | all or none | one after the other | one after the other |
| Merge, split, order in an epic | yes | no | no |

**Relations on GitHub.** `depends_on`, `members` and `parent` can be changed: an entry is `owner/repo#12`, or `#12` in the issue's own repository.
What is added has to be in one of `boards` or in the changed issue's own repository, and anything else is refused before GitHub is asked. What
is there can be taken away wherever it is. A sub-issue that has another parent is not moved by adding it: its own `parent` is changed for that.
In a repository the open milestones can be chosen. "My issues" spans several, so there the title is typed and looked up. GitHub's Projects are
not part of this.
Of an issue in none of `boards` only the key and the address are shown, not its title or status.
While it is open it still counts as what blocks an issue, and it counts among the closed sub-issues once it is closed.

A list that a source cuts short says so: `more` of an opened ticket names `members`, `depends_on` or `blocks`, and its history is
`truncated`. A board has no such mark. Where a repository has more than 100 open milestones, the title is typed and looked up, and
where a project of Jira has more ticket types than the 20 that are looked at, `why_not` says so.

A repository that was renamed or transferred has to be named anew in `boards`: GitHub follows the old name everywhere but in a
search. Until then its board says the new name and cannot be used, and nothing is written there.

A login that may not do something on one ticket does not get it offered there. In a repository of others you can change your own issues, one
at a time.

## The parts

- `tracker.go`: `Source`, and what goes over it. A `Board` has `fields` (kind, known values, whether it can be changed, changed for many,
  given for a new ticket), `can`, and `why_not`: what turns on what is held back. A `Ticket` has the source's word for its status and a
  `state` that means the same everywhere: `doing`, `todo`, `later`, `done`, `dropped`. A `Detail` adds the text, relations, comments and
  what **this login can do with this ticket now**: `moves`, `editable`, `can_comment`.
- What hangs together is the same everywhere: `parent` holds a ticket, at any depth, and the board's `parent` is the source's word for
  that. `parts` counts what it holds, where a list of the source says so. `blocked_by` names what it waits for and what is not done;
  with `depends_on` in `more` there is more of it than the source told. The tree, the order and the filters of the page come from these alone.
- `plan.go`: `Plan` and `Look`, for a source that can merge, split or order (`Restructurer`).
- `projects.go`: `Projects`, the source of each, and which project a folder belongs to.
- `guard.go`: `Guard` holds every use to what the board declares, so that no adapter has to.
- `shelf.go`: remembers lists of a source that is slow to ask.
- `errors.go`: reasons, with words made for the user that also say what to do next. They never hold a login, a command line or a ticket's text.
- `trackertest`: the tests that every adapter passes.

`GET /api/tasks/projects` names the projects that have tickets. Every other route takes the `project`: `GET /api/tasks`,
`/api/tasks/tickets`, `/ticket` and `/history` with `board` and `key` as parameters (`fresh=true` has the
tickets read anew), and `POST
/api/tasks/create`, `/change`, `/look`, `/apply` and `/comment`. Where no project has a source there is none of it.

A source whose boards have settings of their own is also a `SettingsKeeper` (`settings.go`). Then there are `GET` and `PUT /api/tasks/settings` and
`POST /api/tasks/settings/check`, and the board says `settings`. `POST /api/tasks/started` is what the page tells after a start. All of them name the project too, and the board of another project is not found.

## Changes and conflicts

**One change is one field of one ticket**, so it cannot succeed by half. A value goes `from` what the user saw `to` a new one. A list
gets one entry or loses one, by the source's own way to do that; a whole list is never written back.

**`from` stands for the exact value.** Titles are shown on one line, cleaned and cut. If that is not exactly what the source has, `seen` holds a
digest of the exact value and is what a change gives as `from`. So a change is never made against something that only looks the same.
Editing begins with `exact`, so an emoji or a second space that was cleaned away for showing is not lost when a word is added. A text that
cannot be shown exactly is not `editable`, nor is a title with control characters or with ones that turn the writing direction. A label is removed by the exact name that the user
was shown a cleaned form of (`names`), never by what looks like it now; `more` names the lists of which not every entry is shown. Both `from` and `to` have to be sent: one that is left out is refused, and not taken for empty.

The adapter reads the ticket itself right before it writes, past every cache. If the field is no longer `from`, nothing is written, and the
outcome has the value of now. The page shows both, and the user decides. Changes of other fields do not disturb.

**What cannot be promised.** Jira and GitHub have no write that depends on the value from before. What somebody else changes between that
last look and the write is overwritten without a word. That is usually well under a second, and has no upper bound on a slow line. The
source's own history keeps the older value.

**What the source did is checked.** GitHub and Jira are read again after a write. If the value is not there, the ticket is listed as not
changed, with what is there now. If no answer came, or the ticket could not be read again, the outcome says `unsure`: it may have
happened. A comment and a new ticket's text are compared with what was sent, too. Nothing is sent again by itself. A new ticket comes back with the names of the fields that the source did not take, or with
`unread` if it could not be looked at. The page keeps what was typed until the source has it.

Only what was sent can be unsure: a failure before that, such as of the look at the login, says that nothing happened. A list that
was being read while something was written is read once more. Jira's search stays behind for a moment after a write, so the tickets
written in the last five minutes, at most 50, are named to it to be looked up again (`reconcileIssues`). Statuses and priorities of
Jira that only look the same are told apart, and a change to a name that two of them read like is refused.

Where a list knows the statuses that a ticket can go to (`can_go`, empty if it can go nowhere), a change of many names those that cannot before it is sent. Elsewhere
the source is asked with the change, and the page says so.

At most 100 tickets are changed at once. After a refused login, a request to wait or an end of the time, the others are not tried, and
each says so.

SessionBay Tasks differs in two ways. The engine compares and writes in one step, so nobody's change is ever overwritten. And what is being
worked on is changed only after the user said so: the outcome says `confirm`, and the key comes back in `confirmed`.

## Merge, split and order

`POST /api/tasks/look` takes a project, a board and one of these, and changes nothing:

- `merge`: `keys` close `into` another one, which takes in what they say. Who waits for them waits for that one.
- `split`: `key` becomes `parts`, and is closed and leads to them (`close`), goes on beside them (`keep`) or holds them (`hold`).
- `move`: `keys` go `to` an epic in this order, `before` another ticket there or at the end. They leave every other open epic, or
  only the one in `from`; with `from` the same as `to` it is a new order in there, which asks about nobody's work. An empty `to` takes them out of
  every open epic, and goes without `from`.

The answer tells all that would happen: what is made, what closes and where it leads, which fields of which tickets change, who is being worked on, and what is
in the way. `POST /api/tasks/apply` takes the same and the `code` of the look, and does exactly that. If a ticket that it touches has changed since, nothing
happens, and the answer is a new look with `done: false`. All of it happens or nothing. The page shows the look before every merge, split and move, and keeps
an order in the page until it is saved.

There is no undo. With a database a copy of the board is made before (`copy`); [tasks-design.md](tasks-design.md) says how to go back to it.

## Keys and folders

A key is unique in its **space**: a project of SessionBay Tasks, or all of Jira and all of GitHub. Two projects can have the same prefix, so board and
key always go together. A session belongs to the project whose folder holds its own, the deepest one, worktrees included. If that is not
clear, it has only its key and no name. Its folder is the project's root with SessionBay Tasks, else that of `projects` in the
configuration, by the part of the key before the number.

The ticket of a session is the one it was started for, else the key in its group or name. `PATCH /api/sessions/{id}` with `ticket`
(`board`, `key`) links another by hand, also from the page of the session and from the ticket. An empty key says that it is about none,
and then a key in its name links it no more. A ticket of another project than the one the session works in is refused.
A request without a key is refused too, and a key outside `ticket_pattern` is linked once the source has found the ticket.

## Views of the page

- **List** and **columns**: in groups by state, or by any field that the tickets have. **Tree**: what holds others stands above it.
- **Order**: what can start now, and what comes after it, in steps. What waits for a ticket that is not listed never counts as ready. Where
  the source does not tell all, the page says so.
- The filters are the values that the listed tickets have: one of the chosen values in each field, and all the fields. Labels with a
  prefix, such as `area:web`, are a field of their own. Filters, view, groups and sorting are in the address.

## Care with logins and texts

- Jira's token is read when it is needed and never written to disk. A login that Jira refuses is not sent again until you ask: Atlassian
  locks accounts. Every request goes through that one rule, and projects with the same site, email and token share what was refused.
  `sessionbay doctor` sends such a login only with `--fresh`.
- GitHub's login stays with `gh`. Names and texts go to it on standard input, never as arguments, which other users of the machine could
  see.
- Texts, comments and history are read when a ticket is opened and never written to disk. Titles of your Jira tickets are kept in
  `jira-cache-….json` in the private data folder, a file for each project, which goes when the project has no Jira any more.
- What others wrote is shown as Markdown without HTML, scripts or remote pictures. Control characters are taken out.

## Adding a source

1. A package below `internal/tracker` with a type that has the methods of `Source`. Return a `*tracker.Error` for what the user should read.
2. A test that calls `trackertest.Run` with a `World`: a fake of the source, and ways to change a ticket behind the adapter's back. A case is
   left out only if the board does not declare the ability, and a declared one without its case fails.
3. A mode in `internal/config` with its own `experimental` switch, and its line in `internal/daemon/tasks.go`.

## Trying it with real GitHub

The fake `gh` of the tests (`internal/tracker/github/ghtest`) cannot notice when GitHub changes. `TestLive` makes every kind of change through the
adapter on real GitHub, reads each back another way, and tries a missing login, a wrong token and no connection. No CI job has it, since it
needs a login:

```sh
gh repo create YOU/sessionbay-throwaway --private
make test-live-github REPO=YOU/sessionbay-throwaway
```

It writes only to a private repository with `throwaway` in its name, and uses your own `gh`. Its issues are made up and closed at the end.
Delete the repository yourself when you are done.
