# SessionBay Tasks: design

**Experimental and off by default.** Without `experimental: { tasks: true }` in `config.yaml`, `sessionbay tasks` and
`sessionbay taskctl` only say how to turn it on; only `tasks status` and `tasks uninstall` still work. That includes `taskctl mcp`, so an MCP server that an agent already has
registered does not start. One that runs goes on until its session ends. Turning it off deletes nothing.

An optional part of SessionBay: a ticket board in Markdown files (or SQLite), for people on the command line and for agents
over MCP. It came from another repository, without its history. What belonged to that project is now a setting.

## Parts

| Where | What |
|---|---|
| `tasks/sessionbay_tasks`, `tasks/taskctl.py` | The engine, Python 3.11 or later, standard library only |
| `tasks/requirements.txt` | The MCP server's packages, all versions fixed, with checksums |
| `tasks/embed.go`, `internal/tasks` | The engine inside the program: install, start, remove |
| `<config>/tasks/<project>.json` | One settings file for each project |
| `<data>/tasks/{engine,mcp,installed}` | What an install makes; all of it can be made again |
| `<data>/tasks/boards/<project>.db` | The tickets of a project that keeps them in a database; nothing removes them |

## Use

With `experimental: { tasks: true }`:

```
sessionbay tasks install [--mcp]     only --mcp downloads packages
sessionbay taskctl project add shop --root ~/shop --prefix SHOP              tickets in files, in the repository
sessionbay taskctl project add shop --root ~/shop --prefix SHOP --database   in a database, outside of it
sessionbay taskctl project import shop       move its tickets from files into a database: a rehearsal, until --apply
sessionbay taskctl create --title "First" --type Task --priority P2 --component web --effort S
sessionbay taskctl mcp               the MCP server, on standard input and output
sessionbay tasks status | uninstall
```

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
| `components` | as written | `aliases` to one name, `acronyms`, and a `container` word that is no component itself |
| `labels.contract` | none | JSON file with lists of label values |
| `labels.axes[]` | none | `name`, and `values` or `contract_key`; one may be `required`, with a `fallback` |
| `release` | none | a report whether a release is ready, below |
| `test_labels` | none | the label `axis` of tests, and a `command` that knows them |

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
- **Made** only by `project add`, `project init` and `project import`, whole under a temporary name and then linked to its own. Refused if side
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

## The two stores

A board gives the same answers in files and in a database, also `board-snapshot`, `history`, `validate` and the release report.
What follows from the tickets is worked out once, in `backend.py` and `release_report.py`; a store only reads and writes
them. The tests in `test_every_store*.py` run for each entry of `tests/stores.py`, so another store has to pass them too.
`tests/compare_stores.py` compares both on a clone of a real board. Only these differ:

- **Git.** A database makes no commits, asks for no branch, clean tree or finished merge, and ignores `--no-commit`. It has no
  log of past changes; a ticket's `revision` counts them.
- `migrate` and `reconcile-index` are refused: a database has no index, no size limit, and no single unreadable ticket.
- `revision` and `--if-revision` exist only in a database.
- `validate` also reports a stored field that differs from its cell in the document. What it says about files is missing.
- A bold field in the text (`**Priority:** P0`) does not override a field. `validate` reports it.
- `board` counts components by their present names. Files counts the words in the table, which can be older than an alias in
  the settings, and shows `?` for a missing effort.
- A write answers with the ticket as it is stored. Files answers with the values as given.
- Labels are checked before the status, so of two mistakes the other one may be named. An error may spell an id in full
  (`TASK-007`) where files repeats the caller's `7`.

**Detail texts.** When `migrate` shortens a file, the long text goes to `_history/<number>.md`, and the ticket keeps a link with a
digest. A database keeps such texts beside its tickets, and never shortens one itself. `taskctl history ID` prints the text after
checking it, in both stores, also when the ticket no longer names it.

## Moving a board

`project import NAME [--database FILE]` rehearses the move from files into a database in a private folder, and changes nothing.
With `--apply` it makes the database, at `FILE`, else at `sqlite.path` of the settings, else at the usual place, and then changes
`backend` and `sqlite.path` in the settings file. No ticket file is changed or deleted and no commit is made. From then on the files
are a copy that no command for tickets reads or updates; only `--undo` looks at them.

- **Taken along:** every ticket with its id, fields, dates and whole document, the members of each Epic, and every detail text,
  also one that no ticket names. The next number follows from the ids. Not taken: the index, the date in a list of members, the Git
  history, and what the answer names: other files in the folder and further keys in a list of members. The answer names the commit that was read.
- **Conflicts** are never settled by the program. It lists all of them, makes no database and exits with 1. Correct the files,
  commit, and run it again. A conflict is every error of `validate`, and:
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
would be lost. The database stays where it is, marked as left. Every command refuses it, except another import that finds it equal,
and the owner's `--adopt`.

## Safety

- A write takes a lock in the Git folder, checks branch, merge and uncommitted changes, writes, and commits exactly its own
  files, by name. If one of them would be ignored by Git, or other files are staged with them, it is undone and refused.
- A ticket that cannot be read keeps its number. A ticket whose id has other digits than `ids.width` gives is refused, not
  skipped. No part of the board may be a link. Another program's database is recognized and left alone.
- Git's state cannot be read: refused, not taken as clean. Inherited `GIT_*` repository variables are dropped.
- A missing board is an error that names `project init`, never an empty list. `project add` and `init` make a board of files
  only in an absent or empty folder. A folder without an index and without tickets is no board.
- No board may lie in SessionBay's data or configuration folder, so that an uninstall cannot take one along. The exception are
  databases in `<data>/tasks/boards`, which neither an uninstall nor `--purge` deletes.

## Install

- The engine is unpacked into a folder named by its content; its record in `installed/` is written last and names the Python
  and the MCP environment. A program looks only for the record of the engine that it carries. After an upgrade the first
  `taskctl` unpacks the new engine, without network. An older program that is put back finds its own.
- It is started with `python -I`, so nothing in the current folder is imported.
- `sessionbay uninstall` removes engines and environments, never settings or tickets. `--purge` also removes the projects'
  settings files, after it showed them and asked; anything else there stays and is named.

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
- `history` and `project import` are new.
- A ticket is found by the whole name of its file. A file like `TASK-007-notes.txt` beside it no longer hides it, and an id with
  other digits (`TASK-0007`) is not found.
- `validate` names a file that is not UTF-8 or cannot be read, and goes on.
- `migrate` keeps a backslash in a title. Problems of the index in `validate` are sorted. `test-labels` also works on SQLite.

## Not here yet

A command that writes a database out as files, a log of changes in a database, backup and restore, boards in a
repository of their own, a board page, the setup wizard's question. `tasks.mode` in `sessionbay.yaml` still knows only `off` and `jira`.
