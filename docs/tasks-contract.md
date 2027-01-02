# Tickets: one contract for every source

**The contract fixes the shapes of things and never the list of them.** Each source brings its own types, fields, filters and sorts, under its own
names and for the login that asks; the page draws them by their shape. A few ids mean the same everywhere, such as `state`, `type`, `priority`,
`people` and `labels`, and the named sorts below. They are a floor, not a limit.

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
- `query.go`, `form.go`, `setup.go`, `storage.go`: lists, forms and lookups, the setting up of a source, and where its boards are kept. See
  [Version 2](#version-2-what-a-board-can-declare-besides).
- `plan.go`: `Plan` and `Look`, for a source that can merge, split or order (`Restructurer`).
- `projects.go`: `Projects`, the source of each, and which project a folder belongs to.
- `guard.go` and the files beside it: `Guard` holds every use to what the board declares, so that no adapter has to.
- `shelf.go`: remembers lists of a source that is slow to ask.
- `errors.go`: reasons, with words made for the user that also say what to do next. They never hold a login, a command line or a ticket's text.
  What a source itself said of a field that it refused can, and is kept apart: see [Refused fields](#refused-fields).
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
- On Jira and GitHub an entry that somebody else adds between our last look and our write cannot be told from ours, so "change back" would
  remove it. SessionBay Tasks does not have this.

## Changes and conflicts

**One change is one field of one ticket**, or one [move with its values](#moves-that-ask), so it cannot succeed by half. A value goes `from` what the user saw `to` a new one. A list
gets one entry or loses one, by the source's own way to do that; a whole list is never written back.

**`from` stands for the exact value.** Titles are shown on one line, cleaned and cut. If that is not exactly what the source has, `seen` holds a
digest of the exact value and is what a change gives as `from`. So a change is never made against something that only looks the same.
Editing begins with `exact`, so an emoji or a second space that was cleaned away for showing is not lost when a word is added. A text that
cannot be shown exactly is not `editable`, nor is a title with control characters or with ones that turn the writing direction. A label is removed by the exact name that the user
was shown a cleaned form of (`names`), never by what looks like it now; `more` names the lists of which not every entry is shown. Both `from` and `to` have to be sent: one that is left out is refused, and not taken for empty.

**A field with `options` shows the label, and says the value beside it**: `seen[field]` for one value, `names[field][label]` for each entry of a list. It
is the value itself, not a digest. `from` is `seen[field]` where it is there, else what is shown. `remove` takes `names[field][label]` where it is there,
else the entry. `to` and `add` take an option's `value`. The select of the page marks the option whose `value` is `seen`, or without `seen` the one whose
`value` or `label` is what is shown. Nothing else looks a value up by its label for what a ticket has.

The adapter reads the ticket itself right before it writes, past every cache. If the field is no longer `from`, nothing is written, and the
outcome has the value of now. The page shows both, and the user decides. Changes of other fields do not disturb.

**What cannot be promised.** Jira and GitHub have no write that depends on the value from before. What somebody else changes between that
last look and the write is overwritten without a word. That is usually well under a second, and has no upper bound on a slow line. The
source's own history keeps the older value.

**What the source did is checked.** GitHub and Jira are read again after a write. If the value is not there, the ticket is listed as not
changed, with an `error` and, from GitHub, a `conflict` beside it that has what is there now. The words of the error have no value of the
ticket, as it can be a title. The page asks nothing then: it shows the error and what is there. Jira says nothing of what is there yet. If no answer came, or the ticket could not be read again, the outcome says `unsure`: it may have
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

## Version 2: what a board can declare besides

These are the types, what `Guard` holds to them, and the cases of the suite. **No source declares any of them yet.**
Today's page is ready for some: it shows the label of an option and sends its value, takes a type of level 1 to gather tickets under, and
only shows a field of kind `person`, `people`, `date` or `number`. It does not use the lists, the forms of a move, the setup or the storage.
There are no new routes. What a caller of today can see: an error or an outcome can have `fields`, which no source gives yet; a change that
GitHub did not take has a `conflict` beside its `error`, with what is there now; and the words of that error no longer name the value.
A new JSON field is left out while it is empty.

| Part | Declared by | Types | Not there yet |
|---|---|---|---|
| Lists: filters, sorts, groups, pages, tree, order | `Board.Lists`, `Grouper`, `FilterFinder` | `Query`, `Range`, `Listing`, `Lists`, `SortBy`, `Filter`, `Group`, `Place` | any source, the routes, sealed cursors, a helper for a source that holds all its tickets |
| Types and their levels | `Board.Types` | `Type`, `Ticket.Level` | any source, the page's filters, the setup that chooses the hidden ones |
| Moves that ask for values | `Can.Ask` | `Status.Asks` and `Move`, `Change.Move` and `With`, `Given` | any source, the page |
| Fields of one ticket | `Can.Own` | `Detail.Own`, ids that begin with `own:` | any source, the page |
| Values with ids | `Field.Options`, `Free` | `Offer` | any source, the page |
| Dates, numbers, people | the field's kind | `date`, `number`, `person`, `people` | any source, the page |
| Forms by type | `FormGiver` | `Form` | any source, the route |
| Lookups | `Field.Find`, `Filter.Find`, `Finder` | `Offer`, `At`, `Field.Me` | any source, the route |
| Change back | `Outcome.Back` | `Change` | any source, the page |
| More of a ticket | | `Detail.Fixed` and `Up`, `Ref.Words`, `Board.Note`, `tickets` as the kind of `related` | any source, the page |
| Setting a source up | `Checker` | `Setup`, `Draft`, `Checked`, `Rights` | any `Setup` or `Checker`, the route, the binding of a login to its host |
| Storage | `Storage` | `Stores`, `Job`, `StoreLook` | any source, the routes |

`Guard` does not yet give a board without `Lists` the filters and sorts that a helper could answer: an adapter would ignore them and give
everything. Such a board is asked only for `closed`, words and `fresh`, as before.

### Types

- `Board.Types` are the source's own. **A type is told apart by its `id`**, where it has one: that is what the filter `type`, `Ticket.Seen` and the
  type of a new ticket give, as with `options`. Else the name is. A board of several projects can give one type for each name and level, with an
  id that stands for several.
- A ticket can have no type, as many GitHub issues have none.
- `level` says what holds what, and the page knows no names: 0 is normal work (a story, a bug, or a type of the company's own), 1 holds that
  (an epic), 2 and up holds epics (an initiative), and below 0 is a part of one (a sub-task). `Ticket.Level` comes with each ticket. It is that of
  its type, except where the source goes by what a ticket holds: on GitHub an issue with sub-issues is level 1. `is_epic` means that the
  ticket's level is 1 or more. Where a source has no level above epics, the page promises none: the tree starts at the highest level that there is.
- A `hidden` type is left out of lists until `Query.Hidden` asks for it; by default those below 0 are. Such a ticket still shows inside the one
  that holds it, and a key that is asked for, as the whole `Text` or in `Only`, finds it. **Such a key lifts only what is hidden, and no other
  filter**: with "assignee: Ben", the key of somebody else's ticket is not found. While types are hidden, the page says so, with one
  click to show them. Which ones are hidden is chosen in the setup of the source, by name (`hide_types`, not there yet); a name that the source
  does not have is a `Board.Note` and no error.

### What a source is asked

`Boards` is the question for a source's scheme: types with levels, statuses, fields, filters, sorts and groups, under its own names and for this
login. An adapter asks the source for all that the source can tell, and knows by itself only what it cannot, such as GitHub's search words. The
answer is remembered for a while, never on disk beyond what is allowed today, and is asked anew on a refresh. A saved view or an address that
names a type, a field or a value that is gone is shown as such, by name, and never ignored in silence.

- Values offered for a field can come from other projects of a site, as labels do. That names a value and never a ticket.
- Two fields of one name get an ending that tells them apart. A shape that a source does not know is left out.

### Lists

- A `Query` names only what `Board.Lists` declares, else it is refused. Each of `groups` is a declared filter, `state` too, as its tickets are
  listed by it. A filter with `direct` finds direct ones only, such as "in a parent" where what is further below is not found. The id of a
  filter is one line of at most 100 characters (`MaxWord`), and a prefix is not empty. A filter `labels` also takes `labels:PREFIX`, and its values
  are whole labels. Such a prefix never takes `""`: a source that can answer "has none of this prefix", as SessionBay Tasks can, declares that
  prefix as a filter of its own with `none`. `Under` works with words or filters only with `tree_filters`.
- **Any field can be a filter.** `kind` is the shape of its values. A filter with `main` stands on the page at once, and the others are added when
  wanted. A source with more fields than a board can name says `more_filters`: the others are looked up by name (`FilterFinder`).
  `FindFilters` returns those whose name holds the text, and first the one whose id the text is. For a query that names a filter which the
  board does not declare, `Guard` asks for exactly that id, once for each query, and refuses the query if none has it. An exact id is answered
  from the remembered scheme, without asking the source again.
- A filter of kind `choice` or `list` has values to offer: it says `find`, or the board has a field of its id with values, or for `type`
  and `status` its `types` and `statuses`. The values of these are fixed:

| Filter | Finds |
|---|---|
| `is` | `ready`: waits to be started and nothing stands in the way. `blocked`: waits for another ticket. `loose`: in no other ticket. `holder`: holds others |
| `step` | the place in the order of work: in progress, ready, after those, then later still, put off |
| `parent` | what is in the ticket whose key is the value, at any depth unless `direct`. `""` is in none |
| `session` | tickets that have a session. The daemon knows which, and gives their keys in `Busy` |
| `chain` | the ticket whose key is the value, all that it waits for, and all that wait for it, over any number of steps |
- `where` names values of which a ticket has one, and `""` is "has none". `not` names values of which it has none: **a ticket without a value
  stays**, so an adapter whose language drops those adds them, and `""` there is "has a value". Both need `none` for `""`. Every filter takes both.
- `between` is for a filter of dates or numbers. Both ends are included, and either can be empty, not both. A date is a whole day in the time
  zone that the source uses for this login; where that is not the browser's, the filter's name says so.
- **There is no switch between mine and everyone.** The assignee is a filter like the others, whose `me` is the value of this login. The page
  offers it first as "Me", then a search over people, then "Nobody". Where a source knows the login, a project opens with it set the first time,
  as a filter that can be seen and removed, and after that with the last filters. A board that is the user's own query says `own`, and nothing
  is set there in advance.
- People in a filter can be looked up by words that the list of today's members lacks, so that somebody who left is found. Where a source cannot,
  the filter's name says that these are members only.
- `lists.raw` names the source's own search language, and `query.raw` is a condition in it. It is joined with the board's borders and can never
  widen them; an adapter proves that or refuses. The condition alone goes through the source's own strict parser, an order in it is refused, it
  is joined in parentheses with the borders, and each ticket that comes back from outside them is dropped. Such a list has no total. No source
  declares it in the first version.
- `Limit` is 1 to 100. 0 is for the daemon itself, and asks for all that is held in memory.
- A list is **cut** if the daemon does not hold every ticket that it could be about: it says `truncated`, and has no total and no counts.
- `Next` is where the next page begins, and comes back as `After`. A page can be shorter than the limit and still have one.
- `lists.sorts` are named, and the first is the default. `query.flip` turns one round that allows it. A source can have sorts of its own, such as
  by a due date or a rank. The ones below mean the same everywhere. **Without `flip`, what has no value comes last in them**, and the key's
  number makes the order total. A source's own sorts, and a flipped one, are total and steady, and no more.

| Sort | Means |
|---|---|
| `urgent` | priority, then oldest |
| `awaited` | most open tickets waiting for it, then `urgent` |
| `changed` | changed last |
| `newest`, `oldest` | when it was made |
| `small` | effort, then `urgent` |
| `number` | the key's number |

### Moves that ask

- A move of `Detail.Moves` can have an id, `move`, and `asks`: the fields that can or have to be given with it. Each has what the ticket has
  there (`now`) and what to give as `from` (`seen`). A value in `with` takes its `from` from there, never from the ticket.
- A change of `status` names the move and gives the values in `with`, each `from` what the user saw `to` a list. **A field that the user did not
  touch is left out of `with`, and keeps its value. An empty `to` clears the field**, and only what the user cleared sends one. A `to` that is
  missing is refused.
- It is one request. The adapter reads the ticket, compares the status and every `from`, and writes nothing if one differs; the conflict names
  the field. A ticket that is in the status already counts as done only for a move without values.
- **The adapter holds a move to what it asks for, as `Guard` cannot know that.** It reads the ticket right before it writes, and refuses:
  a move that the ticket does not have then, a field in `with` that the move does not ask for, an option that the field does not have
  (unless it is `free`), a value of another kind or two for one, and a move without a required value. Nothing is written then.
- `With` and `Move` are for one ticket. A change of many, and the move at a start, take only a move that requires nothing.

### Fields of one ticket, ids, forms and lookups

- `Guard` lets a change of an `own:` field through on a board with `can.own`, for one ticket. The adapter holds it to what the ticket says of
  the field, and refuses one that the ticket has not.
- Where a `choice`, a `list`, a `person` or `people` that is not `free` has `options`, a change gives an option's `value`, never its label.
  Two labels can be the same. An empty value clears a `choice` or a `person`.
- A form belongs to a type. `Guard` checks a new ticket against the form of its type, refuses one whose form has a `problem` or `blocked`
  fields, and takes no field of another type's form.
- `Made.Lost` holds field ids. An adapter that still gives names has them translated by `Guard`, which keeps the names beside them; the daemon
  answers with the names for as long as the page looks fields up by them.
- `Guard` allows a lookup where the field or filter has `find`, and for a field where it can be one of a move, of a ticket's own or of a
  type's form, also if the board has a field of that id without `find`. The adapter then refuses one that has no `find` there. At most 20
  offers are given.
- Forms and lookups never name a ticket that is outside the project's boards. `Guard` cannot know this: the adapter checks it before it answers,
  and again before it writes, by the key that the source gives back.
- A list that a source can only replace as a whole is shown, and given for a new ticket. It is never written back.
- A new ticket that the source moves outside the project's boards at once comes back `unread`, with an empty `key` and `url`: a key of outside
  the boards is not shown. An empty key without `unread` is not valid. The page says that the ticket is created and is not on this board,
  keeps what was typed, and neither opens it, links a session to it nor moves tickets into it.

### Change back

`Outcome.back` is the exact change that puts the old value back, made by the adapter from what it read before and after the write. It is sent like
any other change, and both `from` and `to` of a single value are in it also when empty, so its `from` is the value just written, and somebody else's change since then is a conflict. Without `back` there is no way
back, and nobody works one out. A status has one only if the ticket then has a move to the old status that asks for nothing, and no values went
along. New tickets, comments, merge, split and order have none.

### Refused fields

`Error.Fields` and `Outcome.Fields` hold what the source said of each field that it refused, by field id. These are its own words, which can repeat
the text of a ticket. `Guard` makes each one line and cuts it to 500 characters. They are for the reader alone: `Error()` leaves them out, nothing
logs them, and an answer that is kept for an `operation` that comes again has none. `Guard` does this for the error of every use.

### Setting up and storage

A `Checker` only reads. `Destination` names the host that a check of a draft would send the login to, without reading or sending anything, so that
the daemon can ask the user before a login goes to a new host. A login that was refused is not sent again unless `Draft.Again`. In `Rights.Can`, a
missing key means that it is not known, and `false` that it is known not to be allowed. `Storage` looks and applies with a `code`, as merge and
split do.

## What every adapter keeps

The cases are in `trackertest`. One is left out only if the board does not declare what it tries. Those of the lines 2, 3, 5, 6, 8, 9, 11 and 13
to 23 that need something new run against no adapter yet: a small source inside `trackertest` declares all of it, and
`TestEachCaseFailsWhenItsRuleIsBroken` shows that each case fails when its rule is broken.

| | The rule | Proven by the case |
|---|---|---|
| 1 | What is not declared is refused, and writes nothing | `refused`, `refused lists`, `refused values` |
| 2 | A page has at most the limit of rows, each fits the query, and following `next` gives every ticket once if nothing changes | `pages` |
| 3 | A named sort means the same everywhere, and without `flip` what has no value is last. Each sort is total | `sorts`, `pages` |
| 4 | A cut answer says `truncated` and has no total | `cut` |
| 5 | A large source is never read whole | `large` |
| 6 | Filters and groups agree: the filter of a group finds as many as the group says | `groups` |
| 7 | Words of the user are only words | `search`, `hostile` |
| 8 | A place survives changes: no error, and no row lost that did not move | `moving` |
| 9 | One change is one field, or one move with its values. Every `from` is compared right before the write. A move is held to what the ticket asks for then | `conflict`, `move with values`, `move beyond what is asked` |
| 10 | What the source did is read back. No answer is `unsure`, and nothing is sent twice | `lost writes`, `move without an answer` |
| 11 | `back` brings the exact old value, or is missing | `back`, `move with values` |
| 12 | Shown words are distinct on a ticket, and a change uses the exact value: what `seen` or `names` say, and the words only without them; a new value is an option's `value` | `exact`, `same names`, `values beside labels` |
| 13 | A form belongs to a type, required fields that cannot be given are named, and `lost` has ids | `form` |
| 14 | Lookups, forms and relations stay inside the project's boards, also for a ticket that was moved | `borders` |
| 15 | No text, title, login or reason of a field is in an error's words or in a log | `silent` |
| 16 | A check only reads, sends a login only where it says, and never one that was refused | `check`, `refused login` (`RunCheck`) |
| 17 | What `Lists` declares does something: `every`, `me`, the tree, the order of work, values to offer and how far down `parent` finds | `declared`, `every`, `me`, `tree`, `order view`, `direct` |
| 18 | Each ticket has a type of the board and its level | `types` |
| 19 | Hidden types are listed only when asked for, show in what holds them, and are found by their key, which lifts no filter | `hidden` |
| 20 | `not` keeps tickets without a value; `between` includes both ends and compares numbers as numbers | `not`, `between` |
| 21 | A filter that is looked up is found by its id, and filters | `more filters` |
| 22 | A flipped sort is another order of the same tickets; a raw search stays inside the borders, and filters hold for all of it | `flip`, `raw` |
| 23 | A new ticket that left the boards has no key and says `unread` | `moved at once` |

Where this does not hold today:

- Line 14: no adapter's test gives the suite a ticket outside its boards yet, so `borders` runs against the small source alone.
- Line 16: the daemon does not check drafts yet, so nothing binds a login to its host.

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
   left out only if the board does not declare the ability, and a declared one without its case fails. `World.Extras` has what the cases of
   version 2 need. The cases take ids for ids: where a field has options, a `World` gives their values in what it changes and expects. A field that the board can change is tried
   on the plain ticket, or, where that one's `editable` does not name it, on `World.Holder`, a ticket that can hold members. One that neither
   can change fails. A `Checker` is tried with `trackertest.RunCheck`.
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
