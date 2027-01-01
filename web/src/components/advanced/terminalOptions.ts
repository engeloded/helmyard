// What useTerminalConnection sets a terminal up with.

/** A smaller grid is of no use to an agent. Where less fits, the terminal keeps this size and
 *  shows the part around the cursor. With an older server the rows include tmux's status line. */
export const MIN_GRID = { cols: 20, rows: 5 };

/** The own view's terminal: it keeps the history, and reads widths and erasing as tmux does. */
export const OWN_OPTIONS = {
  allowProposedApi: true,
  scrollOnEraseInDisplay: true,
  overviewRuler: { width: 10 },
  lineHeight: 1.2,
};

/** Ends whatever sequence the last connection was cut off in, then resets the terminal. */
export const START_AFRESH = "\x18\x1bc";

/** What xterm sends by itself: mouse reports, changes of the focus, and answers to programs. */
// eslint-disable-next-line no-control-regex
export const NOT_TYPED = /^\x1b(?:\[(?:[<M?>]|[IO]$)|[\]P].)/;

/** How much output may wait for a selection to end. Beyond it the selection is given up. */
export const SELECTION_BACKLOG_BYTES = 4 * 1024 * 1024;
