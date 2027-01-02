# SessionBay Tasks: design

**Nothing of it is there until you install it**, and no setting turns it on. Without an install `sessionbay taskctl` only says
how to get one, `taskctl mcp` too. A project's tickets come from it when the project says `tasks.mode: builtin`.
`sessionbay tasks uninstall` deletes no board and no ticket: changes that wait to be published stay, and are sent once it is
installed again. The daemon publishes only where the engine is installed.

An optional part of SessionBay: a ticket board in Markdown files (or SQLite), for people on the command line and for agents
over MCP. It came from another repository, without its history. What belonged to that project is now a setting.

## Parts

| Where | What |
|---|---|
| `tasks/sessionbay_tasks`, `tasks/taskctl.py` | The engine, Python 3.11 or later, standard library only |
| `tasks/requirements.txt`, on a Mac `requirements-macos.txt` | The MCP server's packages, all versions fixed, with checksums |
| `tasks/embed.go`, `internal/tasks` | The engine inside the program: install, start, remove |
| `<config>/tasks/<project>.json` | One settings file for each project |
| `<data>/tasks/{engine,mcp,installed}` | What an install makes; all of it can be made again |
| `<data>/tasks/boards/<project>.db` | The tickets of a project that keeps them in a database; nothing removes them |
| `<project>.backups/` | Copies of the database, beside it |
| `<database without .db>.publish/` | Locks and a cache for publishing, beside the database; nothing removes it |

## Use

```
sessionbay tasks install [--mcp]     only --mcp downloads packages
sessionbay taskctl project add shop --root ~/shop --prefix SHOP              tickets in files, in the repository
sessionbay taskctl project add shop --root ~/shop --prefix SHOP --database   in a database, outside of it
sessionbay taskctl project import shop       move its tickets from files into a database: a rehearsal, until --apply
sessionbay taskctl project publish shop --remote ADDRESS    send every change to a private Git repository: a look, until --apply
sessionbay taskctl create --title "First" --type Task --priority P2 --component web --effort S
sessionbay taskctl restructure plan.json     merge, split, move and change tickets in one step: a look, until --apply
sessionbay taskctl mcp               the MCP server, on standard input and output
sessionbay tasks status | uninstall
```

[install.md](install.md#sessionbay-tasks) says how to connect Claude Code and Codex to the MCP server.

`taskctl` is not put on the `PATH` under its own name, since another copy may have that name.

**Which project.** `--project`, else the one that the current folder belongs to:

1. The projects of the folder's own repository, seen from their checkout: `api/x` in any worktree belongs to the project
   whose `root` is `api` of the main checkout. The deepest wins. So a worktree has its project's board wherever it lies, also
   inside another project's folder. If that root does not exist, it is an error, and no outer project takes its place.
2. Else the project whose `root` holds the folder, the deepest one.

Otherwise an error that lists the projects, never a guess. `SESSIONBAY_TASKS_PROJECT` counts in a folder of no project or of the
same one. In another project's folder it is refused, as it may only be inherited. A root that now leads elsewhere, as
another branch may have a link there, is refused too. Two projects with one root are both refused,
also when they are the same folder in two worktrees. So are two with one folder of tickets, unless both use a database.
`project add` takes the main checkout and refuses a worktree beside it.
`SESSIONBAY_TASKS_DEFAULT` is weaker and counts only in a folder of no project. SessionBay sets it in its sessions: the board of the
session's ticket, else the only one of its project, so that one board can serve several folders.
Git is asked only about folders in a repository, so a project with a database needs none.

**A board that is there** is registered by its settings file: write `<config>/tasks/NAME.json`, or put the old one back, then run
`project init NAME`, before anything else uses the board. If `init` refuses, take the file away again. `init` takes a board of files
only as it is committed, so that no hidden part of it (a sparse checkout) loses its numbers. `project add` makes new boards only. It
refuses, before it writes anything, beside tickets on the disk or in the commit, beside an index of files, and beside a database at
the usual place that was not asked for. Keep the settings file: without it nobody knows a board in another folder or place.

Label contract, release mapping and test-label command are read in the project's `root`, whichever worktree asks.

## Settings

A file with only `root` is enough. Everything is strict: an unknown key, a wrong type or a bad value is refused, with the
file, the key and the reason. `taskctl project check` checks all files.

| Key | Default | Meaning |
|---|---|---|
| `version` | 1 | form of this file |
| `root` | required | the project's folder, absolute |
| `ids.prefix`, `ids.width` | `TASK`, 3 | `TASK-001` |
| `backend` | `files` | `files` or `sqlite` |
| `files.folder` | `tasks` | the board, a real folder in the project's own Git worktree |
| `files.branch` | any | tickets are written on this branch only |
| `files.clean` | `folder` | which uncommitted changes block a write: those of the board, or of the whole `repository` |
| `files.commit_prefix`, `files.index_title` | `tasks`, `Task index` | words in commits and `INDEX.md` |
| `files.max_ticket_bytes` | none | size limit of a ticket file |
| `sqlite.path` | required with `sqlite` | the database, absolute, ends in `.db`; `project add --database [FILE]` writes it |
| `publish.remote`, `publish.branch` | none, `main` | where a database is published; written by `project publish`, below |
| `backup.keep` | 7 | how many daily backups of a database are kept; 0 makes none |
| `components` | as written | `aliases` to one name, `acronyms`, and a `container` word that is no component itself |
| `labels.contract` | none | JSON file with lists of label values |
| `labels.axes[]` | none | `name`, and `values` or `contract_key`; one may be `required`, with a `fallback` |
| `release` | none | a report whether a release is ready, below |
| `test_labels` | none | the label `axis` of tests, and a `command` that knows them |

**On the page.** The gear of the Tasks page opens the settings of a board, with a field for each and the whole file as text. It uses two
commands: `project settings NAME` tells the text, its revision and what is fixed, and `project configure NAME --if-revision R [--check]` takes a
whole new file on standard input. All of it is checked first, and a refusal names the key and changes nothing. So that no ticket is left
behind, `root`, `backend` and `sqlite.path` are never changed this way, nor are `ids` and `files.folder` once there is a ticket or a
database: the answer names the command for it. `publish` can only be taken out, as where tickets go needs the owner's word. An address with a login
in it is neither shown nor taken. A refused file can be corrected there as long as it still says where the board is. An MCP server that runs
has to be started again after a change.

**Labels.** `axis:value`. Labels of an axis that is not configured are free. Each axis becomes a filter of `list` and of
the MCP tools. `required` holds for new tickets and for replaced labels; old tickets only get a warning, unless
`validate --release-enforcement` asks for more. The `fallback` value is written only by `release-migrate`.

**Release report.** An example:

```json
{"axis": "release", "target": "1.0", "mapping": "docs/labels.json", "subject": "feature", "group": "team",
 "role_axis": "role",
 "anchors": [{"field": "work", "role": "build", "counts_as": "implementation"},
             {"field": "checks", "role": "check", "counts_as": "proof"}]}
```

The contract lists for each subject the tickets that carry it. `implementation` needs a finished ticket, `proof` also
accepted evidence under `## Release Evidence`. Keys of the answer follow the settings, such as `ready_for_1_0_cut`.
Without this setting the `release-*` commands do not exist.

**Test labels.** With a `command`, SessionBay Tasks starts it in `root`, without a shell: `COMMAND catalog` prints
`{"domains": [...], "components": {domain: [...]}}`, `COMMAND expression ATOM...` prints `{"expression": "..."}`. With an
`axis` and no command, such labels are refused, as nothing can check them.

## Database

- **Place.** The settings file alone says where it is; no variable does. Refused: the project's `root`, any worktree and the Git
  folder of its repository, where Git could take it along, and SessionBay's own folders except `<data>/tasks/boards`.
- **Made** only by `project add`, `project init`, `project import` and `project restore`, whole under a temporary name and then linked to its own. Refused if side
  files of a lost database are there (`-wal`, `-shm`, `-journal`). `add` and `init` make no empty one beside ticket files. A
  database that is there and belongs to the project is used, with its tickets.
- **Whose it is.** It holds the project's name, root, prefix and width, and is refused if the settings say otherwise. After a
  project was renamed or moved, `project init NAME --adopt` takes it over. Prefix and width never change.
- **Private.** Mode 0600, in new folders of 0700. A link, a second name (hard link), a file of somebody else or one that others
  can read is refused.
- **Versions.** `PRAGMA user_version`; the steps are in `schema.py`. The first use by a newer program applies all missing
  steps or none. An older program refuses a newer database. Never change a released step.
  Version 2 added the detail texts. A board of version 1 is upgraded only while it has no tickets: some of its texts are
  the author's and some whole documents, and nothing says which. With tickets it is refused and left as it is.
  Version 3 added what publishing needs. SessionBay's daemon reads three of its facts and knows the version too
  (`internal/tasks/publish.go`, compared by a test). Version 4 added where a replaced ticket's work is now.
- **Text.** A ticket's `body` is its whole document, heading, table and text, as its file would be. The columns hold the
  fields, and every write makes the document's table from them.
- **Portable.** Only `database.py` knows SQLite. The rest is plain SQL with `?`, which `test_neutral.py` checks.
- **One connection for each transaction.** Reads see one state; a write has the database from its start, so ids are never given
  twice. The MCP server opens the board anew for each call, and stops when the project's settings have changed.
- **Revisions.** Each write raises a ticket's `revision`, a text that `read` shows. `update`, `archive`, `reopen`, `reject` and
  `chunk-attach-members` take `--if-revision` (over MCP `if_revision`): if the ticket has another by now, nothing is written.
  Without it the last write wins. A board of files has none.
- **Not supported:** replacing the file by hand while a command runs, or beside its old side files. A purge that deletes another
  SessionBay data folder inside its own `editor` folder deletes the boards in there too.

**Texts and dependencies that are given.** `create`, `create-from` and `task_create` take only ids of tickets that are there as
dependencies. An `update` checks what it adds: new dependencies, duplicates, and the cycles that new ones close. What is wrong
already stays as it is, and stops no change of another ticket or field; replace the list of the ticket to repair it. `validate`
names a missing ticket, not a cycle or an entry that is no id.

A dependency can carry a note, `TASK-007 (when merged, or later)`. Everywhere it is the ticket of that id: with another note it is no
new dependency, and beside the bare id it is there twice. A comma in parentheses belongs to the note, and each parenthesis needs its other
one. A note that would be read back as something else is refused. Line breaks in it become spaces.

`task_read`, and `detail: full` over MCP, give what the author wrote as `text`, without the heading and the table, whose rows
are the other keys. `task_update` takes that as `body`. A `body` that begins with the ticket's table of fields (for a new ticket
any), or has a bold field where it would override the table, is refused by `create`, `create-from`, `update` and `restructure`, also over MCP.
A first heading is dropped only if it is exactly this ticket's own, and any other stays.

## The two stores

A board gives the same answers in files and in a database, also `board-snapshot`, `history`, `validate` and the release report.
What follows from the tickets is worked out once, in `backend.py` and `release_report.py`; a store only reads and writes
them. The tests in `test_every_store*.py` run for each entry of `tests/stores.py`, so another store has to pass them too.
`tests/compare_stores.py` compares both on a clone of a real board. Only these differ:

- **Git.** A database makes no commits, asks for no branch, clean tree or finished merge, rebase, cherry-pick, revert or bisect, and ignores `--no-commit`. It keeps
  a log of changes instead (`taskctl log ID`); files have theirs in Git.
- `migrate` and `reconcile-index` are refused: a database has no index, no size limit, and no single unreadable ticket.
- `revision` and `--if-revision` exist only in a database.
- `restructure --apply` names the copy it made first (`copy_before`) in a database, and the commit before (`commit_before`) in files.
- `validate` also reports a stored field that differs from its cell in the document. What it says about files is missing.
- A bold field in the text (`**Priority:** P0`) does not override a field. `validate` reports it.
- `board` counts components by their present names. Files counts the words in the table, which can be older than an alias in
  the settings, and shows `?` for a missing effort.
- A write answers with the ticket as it is stored. Files answers with the values as given.
- Labels are checked before the status, so of two mistakes the other one may be named. An error may spell an id in full
  (`TASK-007`) where files repeats the caller's `7`.

**The log.** Since version 5 a database notes each change of a field in the same step: when, what, from and to. A text is only noted as changed. Nobody is
named, as the engine does not know who calls. Tickets from before have a log since the board came to version 5, which `since` says. An answer has the newest 200
entries, and backups and `project restore` carry the log along. The private repository has none of it: its own history is that.

**Tickets from a program.** `taskctl create-from FILE|-` makes a ticket from a JSON object with its fields, so that no text has to pass a command line.

**Detail texts.** When `migrate` shortens a file, the long text goes to `_history/<number>.md`, and the ticket keeps a link with a
digest. A database keeps such texts beside its tickets, and never shortens one itself. `taskctl history ID` prints the text after
checking it, in both stores, also when the ticket no longer names it.

## Restructuring

`taskctl restructure FILE|-`, over MCP `task_restructure`, merges, splits, moves and changes tickets in one step, all or
nothing, in files and in a database. The plan is JSON, and its operations run in their order, each on the result of the one before:

```json
{"active": ["TASK-009"],
 "operations": [
  {"op": "merge", "tickets": ["TASK-007", "TASK-008"], "into": "TASK-005"},
  {"op": "split", "ticket": "TASK-010", "original": "epic",
   "parts": [{"name": "api", "title": "The API", "body": "..."}, {"title": "The page", "depends_on": ["@api"]}]},
  {"op": "move", "tickets": ["TASK-011", "@api"], "to": "TASK-020", "before": "TASK-012"},
  {"op": "change", "tickets": ["TASK-011"], "set": {"priority": "P1"}, "add": {"labels": ["x"]}}]}
```

- **Look first.** Without `--apply` nothing changes. The answer tells what would become of which ticket, what is wrong, and a code.
  `--apply --expect CODE` does it only if every ticket that the plan names or touches is still as it was at the look.
- **merge** closes tickets into another one, which gets their dependencies, members and a line for each under `## Merged tickets`.
- **split** makes new tickets, which take from the original what they do not give. `original` says what becomes of it: `close`,
  `keep` (it goes on, smaller), or `epic` (it holds the parts and waits for them).
- **move** takes tickets out of every unfinished Epic, or only the one in `from`, and puts them into `to`, before `before` or at the
  end. `"to": null` only takes them out. Inside one Epic it gives the order. The board as a whole has none besides priority and number.
- **change** sets fields of many tickets, and adds to and removes from `labels`, `allowed_models` and `depends_on`. It can also open a `Done` ticket
  again. With `was`, the values that were seen, such as `"was": {"priority": "P2"}`, a field that has another value by now stops the plan, and the answer
  names it in `stale`.
- **Who waits goes on waiting for the same work.** A dependency on a ticket that goes becomes one on all that takes its place. A new
  cycle is refused. So is a dependency with a note, like `TASK-007 (a note)`, on a ticket that goes, and any in a list that a
  merge or split has to rewrite: set it right first. `change` keeps a note, and adds none.
- **Old ids stay.** A ticket that is merged, or split with `close`, is closed as `Rejected` and gets the field `Replaced By`, a row of its table and the
  key `replaced_by`, both only where there is something. It always names where the work is now, also after the next restructuring.
  No new dependency on such a ticket is taken.
- **Work in progress** is touched only if `active` names the ticket. The look lists those that are missing. A new order touches
  the Epic and the tickets that are moved, and not the other ones in its list.
- **Text stays letter for letter** except for what the plan changes, a new text follows the rule for all texts above, and nothing is written that `project import` or the way back
  would refuse.

**There is no undo.** Put a mistake right with another restructuring; a closed ticket stays closed. In a database an applied plan first
makes a copy like `taskctl backup`, except for a change of one single ticket, and names it. It is for an emergency: restoring it takes the whole
board back, also the later work of others, and numbers are given again. These copies stay until you delete them. In files the
commit before is that copy.

**A crash while files are written.** The old and the new content of all files first lie in `taskctl-ready`, a folder in the checkout's
Git folder. The next command finishes from it, whichever it is, a read too. After an error `taskctl-back` leads back to the old files. All is
looked at before the first file is replaced. If a file or the branch has changed since, a folder or file of the board is a link now, a
staged content is not as it was written, or the folder is of another board in the same checkout, nothing is touched and the error says what to do. A crash in the commit itself leaves the new files
uncommitted, as with every write.

**Limits.** Ids in free text (`Related`, bodies) stay as written and lead to the old ticket, which names the new one. A release contract that names
a merged ticket is edited by its owner, and so is the text of an Epic. In files, a read that began just before the
files move can see some old and some new ones, a commit hook that runs `board-snapshot` or `history` waits for ever, and a Git filter that
rewrites ticket files is not noticed. Other writes of files have no such folder.

## Moving a board

`project import NAME [--database FILE]` rehearses the move from files into a database in a private folder, and changes nothing.
With `--apply` it makes the database, at `FILE`, else at `sqlite.path` of the settings, else at the usual place, and then changes
`backend` and `sqlite.path` in the settings file. No ticket file is changed or deleted and no commit is made. From then on the files
are a copy that no command for tickets reads or updates; only `--undo` looks at them.

- **Taken along:** every ticket with its id, fields, dates and whole document, the members of each Epic, and every detail text,
  also one that no ticket names. The next number follows from the ids. Not taken: the index, the date in a list of members, the Git
  history, and what the answer names: other files in the folder and further keys in a list of members. The answer names the commit that was read.
- **Conflicts** are never settled by the program. It lists all of them, makes no database and exits with 1. Correct the files,
  commit, and run it again. A conflict is every error of `validate` except a row of the index that nobody can place, as the index is not taken along, and:
  - two files with one id; everything that refers to it is named, as only the owner knows which one is meant;
  - a value that a reader replaces by a default, a dependency on an id in another spelling (`7`, `task-7`), and `None` among the
    entries of a list;
  - a row of the ticket's table, a bold field above the first section, a key in a list of members or a link to a detail text that is
    there twice and says different things;
  - a list of members or a detail text without its ticket, of another one, or unreadable, and any other file in their folders;
  - a file that Git ignores or was told not to look at, if it is not as in the commit, and one that only the commit has.
- **Told, and no conflict:** a further table of the ticket's own in its text, or a heading, with other values. The first table
  counts for every reader, and the text stays as it is.
- **The proof.** `import_proof.py` compares the finished database with the files, letter by letter, before it gets its name. It
  has its own reader and uses none of the engine's. Only these differences have a name and a count: line ends that became `\n`,
  an older name of a component, the first word of a type like `Task/Bug`, another spelling of a status, and the default for an
  optional row that is missing or empty, and a further key in a list of members. Anything else throws the new database away.
- **Fingerprint.** A checksum of all that the database holds. The same commit and settings always give the same one.
- **Cut off,** the board is still in its files. Run it again before anything else, since the database that it may have left at
  the usual place looks like any other of this project: a database that is there is used if it is proven and has the
  fingerprint of a new one, else it is refused and left. Nothing is ever overwritten.
- **Commands that run meanwhile.** Every write looks at the settings again once it has its lock, and is refused if they changed. A
  program from before this feature does not. So once, after that upgrade: end every `taskctl` that runs before the move, and start the MCP
  servers again after it.
- **The settings file** may not lie in the project's own repository, where its change would block the next write to files.

**The way back** is `project import NAME --undo`, which tells whether it can, and with `--apply` does it. It needs the files, and that
nothing was written to the database since: every ticket has its first revision and the proof holds. Otherwise it is refused, as something
would be lost (but see below). The database stays where it is, marked as left. Every command refuses it, except another import that finds it equal,
and the owner's `--adopt`. The owner's word for publishing ends with it: if the database is used again, nothing is sent before
`project publish` with `--onto` and, where it is needed, `--private`.

**After writes to the database** it is `project import NAME --undo --write`. It writes every ticket, list of members and detail text as a
file again, and a new index. The files are made in a private folder first, where the readers of files and `import_proof.py` have to find
what the database holds; with `--apply` they then replace the board's files in one commit, the database is marked as left, and the settings
name the files. A file whose ticket is as it was keeps its name and stays untouched. It needs what every write to files needs (branch, no
unfinished merge or other step, nothing uncommitted), and is refused while changes wait to be published. The look names each file that
gets another text (`replaced_files`) and each that goes (`removed_files`).

Nothing is overwritten or removed that the database did not take in or has. An import notes the SHA-256 of each file of a ticket, a list of
members and a detail text, among the rows of `ticket_changes`, so a backup has it too. A file that is neither as noted nor what the
database has now refuses the way back, by name: one that was changed after the move, or one from another branch, also if its number and
date are those of a ticket here. Keep what you need of it, remove the file and commit. A database without these notes, filled
before they were made or restored from a repository, names every file that differs from it.

Files with other names stay, and the proof is made with them: a README among the lists of members or the tickets refuses the way back, as
the readers of files refuse such a board. One among the detail texts stops no command and is left alone, but the next import names it.

- A hook of the repository that itself calls `sessionbay taskctl` waits for the lock that the way back holds, and fails.
- A Git filter that changes texts is not noticed here.
- A bold `**Priority:**` above the first section wins over the table in files. If the two differ, the ticket is named and nothing is
  written; correct its text with `update --body`.

## Publishing

Optional, only for a database, and off until the owner turns it on. Every change is sent to a private Git repository, at once, as a commit
of its own, and is tried again until it arrives. GitHub is not needed: any Git repository will do, also one in a folder.

```
sessionbay taskctl project publish shop --remote ADDRESS [--branch main] [--private]     what is there, and the command to run
sessionbay taskctl project publish shop --remote ADDRESS --onto COMMIT|none --apply      turn it on, or accept what is there
sessionbay taskctl project publish shop --drop N --onto COMMIT --apply                   never send the waiting changes up to N
sessionbay taskctl project publish shop --off --apply                                    stop; what is there stays
sessionbay taskctl publication                                                           how far it is, also as task_publication over MCP
sessionbay taskctl publish [--verify [FOLDER]]                                           send now, and compare with the database
sessionbay taskctl export FOLDER                                                         the same files, without a repository
```

**What is there.** Every word of every ticket, so the repository has to be private. Nothing of this computer: no path, address or command.

| File | Holds |
|---|---|
| `tickets/<id>.md` | the ticket's document |
| `json/<id>.json` | all fields as stored, the revision, an Epic's members, the SHA-256 of the document and of the detail text |
| `_history/<number>.md` | the detail text |
| `INDEX.md` | the overview by status |
| `board.json` | the form (1), the board's id, project, prefix, width, number of tickets, number of the last change, and the settings `ids`, `components`, `labels`, `release` and `files` |

Other files there stay. One change is one commit, in order, with the time of the change. Its text ends with `Change:` and `Board:`, and the last
commit of a push has `Complete: yes` below them. Between
the commits of one push the overview can be older than the tickets, and with the last one it fits.

**The branch belongs to SessionBay.** It has to be a real one, not one that points to another. Before each push the program looks which
commit is there:

1. The one that it expects: it goes on.
2. A commit that it sent itself, on top of the expected one, whose changes all still wait: the answer of a push was lost. The commit is
   taken as arrived, and it goes on after it.
3. Such a commit, but with a change that was dropped or replaced meanwhile: an old push arrived late. **It stops.**
4. Anything else, also a missing branch, a changed README, or the work of another copy of this database: **it stops.**

It never guesses whose a commit is. Each commit's id is stored in the database before it is sent, and only these ids count. A push names
the exact commit that has to be there (`--force-with-lease=BRANCH:COMMIT`), and its own commits always contain that one, so nothing of
others is overwritten.

**At a stop** nothing is lost: tickets are written as before, and their changes wait. `project publish NAME` shows what is there. If
that is right, run the command that it prints. The waiting changes and then the whole board go on top of that commit. A stop whose
cause is gone ends by itself.

**A change that the server refuses for good**, such as a text with a password, keeps all later ones waiting. `--drop N` leaves out the
waiting changes up to number N, which has to be there already, and sends the board as it is now, so correct the ticket first. A push that a server already
has cannot be called back, and the answer names those without an answer. If a secret is in one, change the secret.

**When.** A write queues its change in its own transaction, starts a process and does not wait for it. Two such processes exist at most, one
that sends and one that waits; the second sends all that was written meanwhile. Each has an end after 30 minutes at most, and leaves
nothing running. If a push fails, SessionBay's daemon tries again: it looks at its start and every 5 minutes whether something waits,
and starts nothing otherwise. Without a daemon the next write or `taskctl publish` tries again. The daemon may lack what a terminal
has, such as an SSH agent.

Copies for a single look lie in `look-…` folders in `.publish`. One that a cut left is deleted after two hours, and only if it has the mark
that SessionBay puts in there first. One of a version before the mark stays, and can be deleted by hand.

`--off` waits for an attempt that runs, so nothing begins to send after it. A command that waited looks again which database the settings
name, as a restore or a move can have changed it, and then waits for that one's turn. But `project publish --onto` refuses if it is
another one then, as the owner's word was for the board that they looked at. `project import --apply`, with and without `--undo`, waits for
the turn of the database that it leaves or takes, as `project restore` does, for 30 seconds at most. Each change of the settings needs a
new start of an MCP server that runs.

**The address.** `https`, `ssh`, `user@host:path`, `file://` or a folder's full path, and no login in it. Refused: a folder in the
project's root or in a `.publish` or `.backups` folder beside a board's database, the project's own repository by whatever path, and an address that your Git configuration changes (`insteadOf`): write the one that Git uses. A new address, or a new
branch, needs the owner's word again, also when the settings were edited by hand. It then gets the waiting changes and the whole board.
If a ticket comes first on such a branch, its commit also holds a `board.json`, with the next settings that are sent or those in
force. Older ones are not kept, since they could be what the owner has dropped.

**An `https` address that leads on to another one** (a redirect, as after a repository was renamed) is not followed, whatever your Git
configuration says, as nobody checked the other one. Give the final address. Only for `ssh` the question below follows one, since there it can
only find more that is public.

**Private.** Before each push the program asks without a login whether anybody can read the repository. If so, it is refused. If an
`https` address wants a login, it is used. In every other case, always for `ssh` and folders, nobody can tell, and `--private` is the
owner's word for it, given once for each address.

**Your Git** is used with your logins, 2.32 or later. Its configuration is read once for each attempt, so what was checked is what is
used. The copy beside the database has none of its own: what somebody else wrote into its configuration is taken out before each
attempt. What `ssh` reads itself (`~/.ssh/config`) and the names of the network are not held. Hooks, signatures and traces are off. No
question is asked. What Git says is never stored or shown, as it can hold a login: the answer has words of its own and a command to try.
A folder that you allowed by `safe.directory` is refused all the same, as Git does not hand that on. Repositories with SHA-256 ids are
not supported.

**The check.** `publish --verify` fetches the branch anew and compares it with the database, field by field and byte by byte, with a
reader of its own (`publication_check.py`). `--verify FOLDER` does it with an export. A write meanwhile counts as a difference: run it again.

**Not in it:** the queue, and the ids of sent commits. They are in the database alone, so an older copy of the database stops at the first
look. See "Backup and restore".

**In the code.** `publication_state.py` is the queue, `export.py` makes the files, `publishing.py` is an attempt and the owner's word,
`publication_git.py` knows Git, and `publish_process.py` starts and ends processes.

## Backup and restore

```
sessionbay taskctl backup [FOLDER]                                              copy the database now
sessionbay taskctl project restore shop                                         list the backups
sessionbay taskctl project restore shop --backup FILE                           what would differ
sessionbay taskctl project restore shop --published [COMMIT]                    the same from the private repository
sessionbay taskctl project restore shop ... --apply                             do it
sessionbay taskctl project restore shop --root FOLDER --backup FILE             the settings are lost too
sessionbay taskctl project restore shop --root FOLDER --published --remote ADDRESS
```

**Backups.** Before the first write of a day (UTC) the database is copied as it is then, into `<project>.backups` beside it, also while others
use it. The newest `backup.keep` daily ones of this board are kept. A copy that a project uses as its database, or that has changed since it was
made, is never deleted, and while the settings of any project cannot be read none is. One that `taskctl backup` makes is never deleted, nor is one of another board.
A copy is one file, private like the board, and checked when it is made. Its name holds the kind, the time, the start of the board's id and
of the file's checksum, so a copy that changed later is refused. A backup that fails never stops the write: the reason is told
beside its answer (over MCP as `backup`), and the next write tries again. The folder has to be a real one: with
a link in its place no daily backup is made, as old copies are deleted in there. These copies are on the same disk. For a lost disk there is
publishing, or `taskctl backup` into a folder elsewhere.

**A restore never writes into a database that is there.** It makes a new one beside it, `<project>.<random>.db`, and compares it with its source before
it gets its name. Then it marks the old one as replaced, so that every program refuses it, and lets the settings name the new one. The old
file stays; `project init NAME --adopt` takes it back once the settings name it again. Cut off between the two, every command says so: run the restore again. A new file that a
cut left is used by nobody and can be deleted.

- **A database that you copied by hand** is refused while a `-wal` file beside it is not empty, as the newest changes are only there.
  The answer gives the command that writes them into the copy.
- **From the repository** only a commit with the line `Complete: yes` is taken, which is the last one of each push: between the others
  the files are of different moments. Without `COMMIT` it is the newest such one. `publication_check.py` compares the new board
  with every file of the commit.
- **Ids and revisions** go on as they were, but the board has a new id, so a revision that somebody read before fits no more.
- **Publishing** starts anew. Nothing is sent until the owner accepts what is in the repository, with `project publish NAME`. Changes that still
  wait to be published are only in the old database, so the restore is refused, unless `--leave-waiting` is given. With `--apply` it first
  waits up to 30 seconds for an attempt that runs, and holds off the next ones until the settings name the new database. So nothing that was left is sent
  after it.
- **With `--root`** the settings file is made too: ids, `components`, `labels`, `release` and `files`, from `board.json` or from the
  backup. A backup has them only if the board was published, and as they were last queued. They are shown, and may be old. Whatever is of one
  computer, such as the command for test labels, has to be written again.
- **Not found:** a single wrong value inside a backup that SQLite calls sound, if it was wrong when the copy was made. `validate` finds a
  field that differs from its document.
- A restored board can hold again a text that was withdrawn later, such as a password. Look before you publish it.

**In the code.** `backups.py` makes and keeps the copies, `restoring.py` makes a board again, and `returning.py` goes back to files.

## Safety

- A write takes a lock in the Git folder, checks branch, uncommitted changes, and that no merge, rebase, cherry-pick, revert or
  bisect is unfinished, writes, and commits exactly its own
  files, by name. If one of them would be ignored by Git, or other files are staged with them, it is undone and refused.
- A ticket that cannot be read keeps its number. A ticket whose id has other digits than `ids.width` gives is refused, not
  skipped. No part of the board may be a link, neither a folder nor a file in it nor `INDEX.md`: every write refuses it, and
  `validate` and `project check` name each one. Another program's database is recognized and left alone.
- Git's state cannot be read: refused, not taken as clean. Inherited `GIT_*` repository variables are dropped.
- A merge of two branches can leave several rows of one ticket in `INDEX.md`. The next write of the ticket makes one of those that
  lead to its file or are the same. If one in the engine's form leads elsewhere, the write is refused, `validate` says so, and
  `migrate --apply` writes the index anew. A row in a table of another form stays.
- A missing board is an error that names `project init`, never an empty list. `project add` and `init` make a board of files
  only in an absent or empty folder. A folder without an index and without tickets is no board.
- No board may lie in SessionBay's data or configuration folder, so that an uninstall cannot take one along. The exception are
  databases in `<data>/tasks/boards`, which neither an uninstall nor `--purge` deletes, nor the `.publish` and `.backups` folders beside them. So a
  process that outlives an uninstall and one of a new install use the same locks.

## Install

- The engine is unpacked into a folder named by its content; its record in `installed/` is written last and names the Python
  and the MCP environment. A program looks only for the record of the engine that it carries. After an upgrade the first
  `taskctl` unpacks the new engine, without network. An older program that is put back finds its own.
- It is started with `python -I`, so nothing in the current folder is imported.
- `sessionbay uninstall` removes engines and environments, never settings or tickets. `--purge` also removes the projects'
  settings files, after it showed them and asked; anything else there stays and is named.

## Tried and measured

`WITH_TASKS=1 test/lxc/run.sh ...` tries a new install in a container: writes from three checkouts and an MCP server at once, a
move into a database and back, publishing while the repository is away, across a restart of the daemon, a reboot and a hard
stop during writes, each way of `project restore`, and an uninstall. With a real server, an empty private repository and an empty home:

    env -i HOME=EMPTY-FOLDER PATH=FOLDER-OF-SESSIONBAY:/usr/bin:/bin LANG=C.UTF-8 python3 test/lxc/tasks.py github \
        SSH-ADDRESS HTTPS-ADDRESS ADDRESS-OF-A-PUBLIC-REPOSITORY

`tasks/tests/measure.py` compares this engine with the one it was taken from. On copies of a board with about 1,900
tickets, on a busy computer with 32 threads, the median of 20 rounds:

| Command | Engine before, files | This one, files | This one, database |
|---|---|---|---|
| `read` | 65 ms | 125 ms | 121 ms |
| `list` | 150 ms | 211 ms | 150 ms |
| `board-snapshot` | 367 ms | 448 ms | 218 ms |
| `search` | 386 ms | 454 ms | 228 ms |
| `create` | 435 ms | 260 ms | 132 ms |
| `update` | 476 ms | 555 ms | 202 ms |

- `read` is slower than before: nearly all of it is the start of the program and of Python. An open MCP server answers it in 21 ms.
  `list` takes as long as before.
- The daemon starts no engine while nothing waits, and needs 0.01 CPU seconds a minute more than without the ticket board.
- With publishing on, a new ticket needs 0.5 CPU seconds more, those of the process that sends it included.
- The first write of a day makes the backup, 0.1 s more.

## Differences from the engine it was taken from

`tests/compare_engines.py` runs both on clones of a real board and compares answers, errors, exit codes, files, staged state
and commits. Only these differ:

- `check-branch` answers `on_branch`, and messages name the project's branch instead of documents.
- Help texts and descriptions of the MCP tools.
- Label filters need no `--contract` if the settings name one.
- A test label is refused while the settings name an axis without a command.
- A write is refused when Git's state cannot be read. Untracked files block it also if Git is set to hide them.
- A board with a link in it, with ids of another width, or without index and status folders is refused.
- `migrate` lets the list of members follow an Epic that gets another id, and stops if it is
  unclear whose list it is.
- SQLite checks labels with the contract as well.
- The MCP server refuses all calls once the project's settings have changed.
- Variables: `SESSIONBAY_TASKS_PROJECT` instead of several that gave paths.
- `history`, `project import`, `project publish`, `publish`, `publication`, `export`, `backup`, `project restore`, `restructure`, `log` and `create-from` are new, and so are `task_publication`
  and `task_restructure` over MCP.
- A row `Replaced By` in a ticket's table is a field, and a new dependency on a ticket that has one is refused.
- A ticket is found by the whole name of its file. A file like `TASK-007-notes.txt` beside it no longer hides it, and an id with
  other digits (`TASK-0007`) is not found.
- `validate` names a file that is not UTF-8 or cannot be read, and goes on.
- `migrate` keeps a backslash in a title. Problems of the index in `validate` are sorted. `test-labels` also works on SQLite.

## Not here yet

Boards of files in a repository of their own. The page and the contract behind it are in
[tasks-contract.md](tasks-contract.md).
