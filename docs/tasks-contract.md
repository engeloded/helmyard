# Tickets: one contract for every source

**A project has no tickets until it names a source.** The Tasks page, the names of sessions on the home page and the actions of tickets work with one
source for each project: SessionBay Tasks, Jira Cloud or GitHub Issues. They know only the types in `internal/tracker`. A source says itself what its
boards can do, and the page offers exactly that. No page asks which source it has.

For users: [how to turn one on and set it up](configuration.md#tickets), and
[what the Tasks page does and what each source can do](features.md#tickets). The rest is how it is built.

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

## Where a write goes

A project, a board and a key can mean another ticket once the configuration gives the project another source. So `GET /api/tasks` gives
each board an `origin`. It begins with the project's, which that answer and `GET /api/tasks/projects` have too: a digest of the mode, the site and cloud
id, the email of the login, the owners of GitHub's repositories and, with SessionBay Tasks, the project's main folder (another one that is added or leaves changes no origin). There it goes on with a digest of where
the board is: the database, or the folder of a board in files. A restore makes a new database beside the old one, so the origin of that board changes with it,
and of no other. An origin shows none of this, and no token goes into it. Which account `gh` is logged in with is not part of it.

A board whose settings cannot be read keeps the place that it had. If SessionBay was started only after that, nobody knows the place: the board then has the
origin of its project alone, and a write with its longer one is refused with the reason `not_set_up`. Its settings can still be saved, which repairs it, as
long as they are JSON and name the board's folder. Otherwise nothing tells whose board it is after such a start: it is missing until the
file is corrected by hand (`sessionbay taskctl project check NAME`).

Every write of a ticket sends it back as `origin`: `create`, `change`, `comment`, `started`, `apply`, both of the settings, and the `ticket` of
`PATCH /api/sessions/{id}` unless its key is empty. With another one, or with none, it is refused with 409 and the reason `elsewhere`, and nothing is
written. So a script reads it before it writes.

A start from a ticket sends it too: `POST /api/sessions` and `POST /api/actions/{name}/prompt` with `ticket_project` take an `origin`, and refuse
another one in the same way. One that has none is accepted there, as scripts start sessions too.

`GET /api/tasks/projects` asks no source, so one that hangs or fails holds up no other.

In the page an origin belongs to the board that was read with it, and a write sends the one of its board. No write can take a newer one, so what was
begun for one source is refused by another, also when the page does not know of the change yet. Once it does, all that is open for the board ends
together: the ticket, questions, dialogs, selections and drafts (`OfProject`). The same happens when the board is gone from the list, and when the
project has no tickets any more. What is open for another board stays. So does everything when a board only has a `problem`, which can pass: the page
keeps the board as it was read last, shows the problem above it, and leaves it to the daemon and the source to refuse a write. What was typed for something that
ends is put aside before, and a dialog shows it to be copied, without a reload. It stays in the browser's session until the user closes that dialog or the
login ends. Whatever shows or writes the tickets of a project belongs inside an `OfProject` with its board, and names what is typed in it with `useTyped`.

`create` and `comment` take an `operation`, an id that the caller makes. The same request with the same id gets the first answer and writes nothing,
also while the first still runs. A refusal that certainly wrote nothing, such as a 4xx or a 429, is not kept, so the same id can be tried
again. A success and an answer that says `unsure`, as after a crash in the middle of the write, are kept for
ten minutes. They are kept in memory only: after a restart of SessionBay the same id can write a second time. The page sends the same id again only while the daemon has not answered, such as after a lost connection.

Limits that stay:

- A GitHub repository that is replaced by another one of the same name while a page is open is not noticed.
- A database of SessionBay Tasks that is replaced by hand at the same path keeps its origin. `project restore` makes a new one and is safe.
- The origin is checked just before the source is asked. A change of the source in that instant is not noticed.
- If several Jira transitions lead to the same status, the first one without required fields is taken.
- After an answer that says `unsure`, sending again is the user's choice, and it can write twice.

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
written in the last five minutes, at most 50, are named to it to be looked up again (`reconcileIssues`). Projects with one login on one site share
that list. Statuses and priorities of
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
key always go together. A session belongs to the project with the deepest folder around its own, worktrees included. With SessionBay Tasks
the board is the deepest one around the session's folder, if it has such keys, else the only one of the project that has them. If that is
not clear, the session has only its key and no name. A new session of a ticket is offered the folder of the last one about it that is still
there, else the board's root with SessionBay Tasks and the project's main folder with the others.

The ticket of a session is the one it was started for, else the key in its group or name. `PATCH /api/sessions/{id}` with `ticket`
(`board`, `key`) links another by hand, also from the page of the session and from the ticket. An empty key says that it is about none,
and then a key in its name links it no more. A ticket of another project than the one the session works in is refused.
A request without a key is refused too, and a key outside `ticket_pattern` is linked once the source has found the ticket.

## Care with logins and texts

- Jira's token is read when it is needed and never written to disk. A login that Jira refuses is not sent again until you ask: Atlassian
  locks accounts. Every request goes through that one rule, and projects with the same site, email and token share what was refused.
  `sessionbay doctor` sends such a login only with `--fresh`, and then once, however many projects share it.
- GitHub's login stays with `gh`. Names and texts go to it on standard input, never as arguments, which other users of the machine could
  see.
- Texts, comments and history are read when a ticket is opened and never written to disk. Titles of your Jira tickets are kept in
  `jira-cache-….json` in the private data folder, a file for each project, which goes when the project has no Jira any more.
- What others wrote is shown as Markdown without HTML, scripts or remote pictures. Control characters are taken out.

## Adding a source

1. A package below `internal/tracker` with a type that has the methods of `Source`. Return a `*tracker.Error` for what the user should read.
2. A test that calls `trackertest.Run` with a `World`: a fake of the source, and ways to change a ticket behind the adapter's back. A case is
   left out only if the board does not declare the ability, and a declared one without its case fails.
3. A mode in `internal/config`, and its line in `internal/daemon/tasks.go`.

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
