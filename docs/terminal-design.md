# A terminal of SessionBay's own

Status: built. It replaces the browser's view of a tmux client, which stays as `terminal.view: tmux`. tmux stays underneath,
out of sight. "Why" tells how it was before.

## Why

Today each viewer is a `tmux attach` in a pseudo-terminal, and xterm.js draws what tmux draws. tmux repaints a screen, so
the browser never has more than the visible rows. Measured on `develop` with fake agents:

| What the user does | What happens |
|---|---|
| Turns the wheel, or swipes, without `mouse on` in their own tmux.conf | nothing scrolls, and the arrow keys sent instead put the last command into the prompt |
| Drags a selection past the edge | it stops at the visible rows |
| Turns the wheel while text is selected | nothing, until Esc |
| Copies while scrolled up | tmux's position, `[32/365]`, can be in the text |
| Searches | only the visible rows are searched |

A prototype that gives the browser the pane's own output fixed all of these with the page as it is. Its screen was the same
as tmux's row for row with colours, wraps, wide characters, resizes, `less` and a second viewer. A key took 15 ms to show,
as before, and 500,000 lines took 1.2 s instead of 0.6 s.

## What the user gets

- **It looks like SessionBay.** Each palette has the terminal's own colours, by day and by night, and they change with it
  (`web/scripts/term-theme.mjs`). Red, green and yellow keep their meaning in every palette. A hairline and the light of
  the horizon frame the pane; Paper and Graphite have no light. No tmux status line, no copy mode.
- **It scrolls as any page does**: wheel, trackpad, finger and scrollbar. New output never moves someone who reads further
  up. A button says how many lines are new and goes to the end.
- **Selecting only selects.** Dragging past the edge scrolls on. Ctrl+C or Cmd+C copies to the system's clipboard and ends
  the selection. Without a selection Ctrl+C is the interrupt key. Ctrl+V or Cmd+V pastes, photos too. Nothing is copied
  without being asked. A right click pastes nothing: it is the browser's own menu, or one with Copy, Paste, Select all.
- **Ctrl+F or Cmd+F searches** all of the history, with match case and regular expressions, and marks on the scrollbar.
- **Jump between messages.** The bar over the terminal says which of the user's messages the visible text belongs to, with
  buttons and Ctrl/Cmd+Up and Down.
- **The keys of search, jumps and full screen** are shortcuts of the app, which the user can change. Copy and paste stay.
- **File names are links** to the editor, where there is one. Web addresses are links as before. A name is not checked for a
  file.
- **A reload, another device or a lost connection** brings the whole history back.

### On a phone

An input of our own, in place of the command line and the long row of keys:

- A message box that grows, Add a photo, and one round button. It says **Send** with text in the box, **Stop** (Escape) while
  the agent works and the box is empty, and **Enter** when the box is empty otherwise, which confirms a dialog.
- One row of keys, always in reach over the phone's keyboard: `Esc` `⇧Tab` `Tab` `Ctrl` `↑` `↓` `⋯`. These are what Claude
  Code and Codex need and a phone lacks. `⋯` opens `←` `→` `Home` `End` `PgUp` `PgDn` `Alt`, `Esc Esc` and text size.
- **Ctrl and Alt hold on.** One tap arms the next key, which comes from the phone's own keyboard: Ctrl, then `c`. Holding it
  while other keys are pressed keeps it down for all of them. Two quick taps lock it until the next tap. An armed key is
  lit, and the box says `Ctrl + …`.
- While Ctrl is armed the row offers the usual ones by name, for one tap and no keyboard. Claude: `C` Interrupt, `O` Details,
  `B` Background, `R` History, `J` New line. Codex: `C` Interrupt, `T` Transcript, `O` Copy answer, `J` New line. A shell:
  `C`, `D`, `Z`, `R`, `L`. The lists belong to `internal/harness` or its counterpart in the web app, not to the terminal.
- **A guard.** Codex quits at one Ctrl+C or Ctrl+D with an empty, idle prompt. When the agent is not working, these ask for
  a second tap. Stop always sends Escape.
- Arrows and page keys repeat while held. A short vibration confirms a key, where the phone can.
- A swipe scrolls and glides. A long press selects a word, dragging on extends it past the edge, and two handles correct it.
  Copy, Select all and Cancel stand next to the selection. There are no Copy and Paste buttons elsewhere.

## How it works

### The stream

A viewer is a tmux control client (`tmux -C attach`). The daemon sends the browser a snapshot, then the pane's output.

1. One command line asks for the modes, the history, the screen, the saved normal screen and the half-received escape
   sequence (`capture-pane -P -C`). tmux puts output and answers into one queue: output before the first answer is in the
   snapshot, output after the last one is not. A test holds this under constant output. The rows are taken as
   they stand, and a second capture with `-J` only says which of them wrapped, as `-J` drops blank cells with a background
   from tmux 3.4 on.
2. The snapshot sets the screen: a reset, history, screen, then the alternate screen if it is on, the scroll region, the
   cursor and the modes that tmux tells: cursor keys, keypad, mouse, wrap, insert, origin, cursor shown.
3. `%output` is unescaped as bytes. It need not be valid UTF-8, and a character can be split between two lines.
4. **Flow control.** The daemon always reads what tmux says, keeps at most 1 MiB of output for a viewer, and beyond that
   drops it and sends a new snapshot when the viewer takes again. tmux alone cannot do this: it stops reading a pane whose
   only clients are control clients that cannot take more. `pause-after` is set too, for a daemon that is itself held up;
   after `%pause` the pane is continued with a new snapshot. A slow viewer never holds up the agent, the daemon's memory or
   another viewer.
5. **Answers.** tmux answers a program's questions (DA, DSR, colours). The browser's answers are dropped, in the page and in
   the daemon. Focus reports and mouse reports still go to a program that asked.
6. **Input** goes through `send-keys -H` in batches, in order. tmux keeps a control client's commands in its log, so SessionBay's
   own server gets `message-limit` 0. A paste goes through a tmux buffer with `paste-buffer -p`, as
   tmux tells the state of bracketed paste only from 3.7 on. Buffers are deleted at once and their text is never logged.
   The page pings after what is typed, and only the answer says that it arrived. Input that did not reach its pane ends the
   connection, and nothing goes to another pane before the input to the last one is known to have arrived. A message of
   several lines is one paste with `submit`: the daemon presses its Enter, in the same pane.
7. **Size.** `refresh-client -C`. The rules of `internal/supervisor/viewers.go` stay: the viewer used last has the window. A new
   size brings a new snapshot, because xterm.js and tmux wrap differently; several in a row bring one. The reader keeps
   their place by line and not by row. While a selection exists its text stays the same. Rows borrowed for a
   plan are not shown to a viewer. Leaving the alternate screen brings a snapshot too, as only tmux knows what becomes of the
   screen behind it after a resize.
8. A window with several panes shows the active one, and follows it. If that cannot be done well, such a session uses the
   old view: say so in the pull request.

9. **The end of a viewer.** tmux from 3.2 to at least 3.8b can end, and every session with it, where it sees the end of a
   control client's input while output still waits for that client and the pane writes on (tmux issue 5905). So a viewer that
   leaves is detached first, and its input ends after that. A daemon that is killed can detach nobody: each viewer has a
   small shell beside it, its keeper, which holds the same pipes and outlives the daemon. It then kills the client and lets go
   of the pipes once tmux has. tmux learns of that end by the client's socket, and forgets the client at once.

It must work from tmux 3.2 on. Where a version lacks a format or a flag, leave it out by version and test that.

### History

SessionBay's own tmux server gets `history-limit` 50000 before a pane is made, unless the user's own tmux.conf asks for more.
It is a setting. A session that runs already keeps its old limit. The first snapshot has the last 5,000 lines. Scrolling to
the top, or opening the search, loads the rest and keeps the place and the selection. Search then runs in the browser.

### The agents' screen

Claude Code and Codex can draw full screen, on the alternate screen, with a history of their own that no terminal can scroll,
select or search. SessionBay starts them in their normal mode: `CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN=1` for Claude, and
`-c tui.alternate_screen="never"` for Codex, which old versions ignore where they would refuse `--no-alt-screen`. A setting leaves that to the agent. In the normal mode neither agent offers its side pane, so what SessionBay
reads from it applies only with `agent_screen: agent`. What the user set for the agent themselves wins, in its
configuration, the environment or the agent's `command` in SessionBay. Everything that reads the screen (dialogs, the message box,
queue, side pane, models) must be proven in both modes. A full-screen agent still works as today: the wheel reaches it.

### The old view

`terminal.view: own | tmux` in the configuration, `own` by default. `tmux` is today's view, kept for one or two releases as the
way back. It gets the small fix too: SessionBay sets `mouse on` and `status off` on its own sessions, so that it scrolls
without a tmux.conf. The daemon tells the page which views it can give. A page can show a session of a connected server that is
older: it then uses the old view. No page of one version may break with a server of the other.

### Where the two terminals differ

The stream passes a program's output on unchanged, so what xterm.js and tmux read differently stays different until the next
snapshot: scrolling a region that does not start at the top (only tmux keeps those lines in history), editing or stepping
back right after the last column, the cursor's column after inserting or deleting a line, writing over half of a wide
character, and the colour of a row that a wrap scrolls in. The page needs `scrollOnEraseInDisplay` and the Unicode 11 widths
to agree on the rest. With `TERM=screen`, tmux 3.2's choice, `clear` only erases down, which xterm.js does not keep in history.

A snapshot cannot tell what tmux does not: the current colour and attributes of a program in the middle of drawing, its saved
cursor, tab stops, the focus-report mode, and the first bytes of a character that a viewer joined in the middle of.

## Order of the work

Each part ends with its tests, a review and a commit on `feat/sessionbay-terminal`. A and D can go side by side, and so can
E, F and G.

| Part | What | Done when |
|---|---|---|
| A | The small fix for the old view, `history-limit`, and the settings | a clean HOME without tmux.conf scrolls by wheel and by finger; a user's own higher limit stays |
| B | The stream in `internal/tmux`, with flow control, input, paste and size | the row-for-row tests below pass on tmux 3.2 and the newest |
| C | `viewers.go`, the WebSocket, which view a server can give, connected servers | two viewers, reconnect, take-over, old and new server together |
| D | The agents' normal mode | dialogs and the message box are read in both modes, with recorded screens of both agents |
| E | The terminal on a desktop: look, scroll, select, copy, paste, search, history, new lines | the browser tests below pass in Chromium, Firefox and WebKit |
| F | The phone: input, keys, touch | the same at phone size, with composition as Android keyboards do it |
| G | Jump between messages, links to files | right after a wrap, a resize and a reload; nothing is matched by a look-alike line |
| H | Docs, settings page, and removing code that nothing uses any more | `features.md`, `configuration.md` and `architecture.md` are true |

For G, the messages come from the conversation file that Chat reads already, not from a sign in the text. Where each stands is
found by its text after the agent's prompt sign at the start of a line. For a shell, the marks of OSC 133 are used where the
shell sends them, else there is no bar. A snapshot cannot tell them, so a reload loses those of before.

## Tests

- **Unit, Go:** unescaping with split characters and broken bytes (also fuzzed), the queue of answers, snapshots of each mode,
  input batches, versions, pause and continue, a client that ends, a server that is gone.
- **Against a real tmux, private socket:** after each step the page's screen, cursor and history are those of tmux: colours,
  wraps, wide and combined characters, scroll regions, insert mode, `less`, `vim`, a full-screen program that starts and ends,
  `clear`, resizes in a burst, a viewer that joins in the middle of heavy output. Run it with made-up programs that are chosen
  at random from a fixed seed.
- **Nothing lost, nothing twice:** a counter prints without pause while viewers join, leave, resize, pause and reconnect. Each
  viewer has every number once.
- **Browser, desktop:** wheel by distance, drag past both edges, scroll with a selection, a selection that stays right while
  output comes, copy and the clipboard, no copy on release, Ctrl+C with and without a selection, Cmd on a Mac, paste of
  several lines and of photos, search with regular expressions and an invalid one, history loaded at the top, reload, lost
  connection, day, night and all six palettes with their contrast.
- **Browser, phone:** each key and its bytes, one tap, hold and lock for Ctrl and Alt, composition, the guard, Send, Stop and
  Enter, swipe, glide, long press, handles, keyboard open and closed, portrait and landscape.
- **Old behaviour:** all tests of today pass, for `terminal.view: tmux` too. A test is changed only where this document
  changes the behaviour, and the pull request lists each.
- **Cost:** key to screen within 5 ms of today in the median; 500,000 lines within 3 s; a snapshot of 5,000 lines within
  300 ms on this machine; the daemon's memory for a stuck viewer is bounded. Short runs, one at a time.

## Risks

- tmux before 3.8 has bugs with control clients that lag or leave: keep lag short, end clients cleanly, and test both. What
  kills the daemon and the keepers at the same moment, such as `systemctl --user kill` with its default of all processes,
  leaves the crash of "The end of a viewer" possible. A stop or restart of the service does not: it ends only the daemon.
- `resize-window` and `Borrow` in `internal/tmux` read a taller screen for a moment. Viewers must not flicker or lose lines then.
- Claude Code in normal mode is reported to repeat lines of its history after a resize. Measure it with its real screens, and
  resize no more often than needed.
- Tabs and split panes (`feat/tabs-and-splits`) changes the same files of the web app. Take it in as soon as it is merged. Two
  panes can show the same session.

## Not in this work

Programs that write to the clipboard by themselves (OSC 52), images in the terminal, marks for failed tests, and a view for
several tmux panes at once.
