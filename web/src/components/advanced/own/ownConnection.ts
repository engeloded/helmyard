// The own view of a terminal: what the stream brings goes to xterm, which then has the history,
// scrolls, selects and searches by itself. A snapshot replaces all of it, so the reader's place
// and the selection are found again by line, and a scroll while it is written counts over the
// place from before. While output is held, nothing is written and nothing acked, and the daemon
// waits.

import type { Terminal } from "@xterm/xterm";
import { msSinceUse, PAGE_ID } from "@/lib/pageUse";
import { createTerminalStream, terminalStreamUrl, type TerminalSnapshot, type TerminalStream } from "../terminalStream";
import type { TerminalLink, TerminalLinkState } from "../terminalLink";
import type { TerminalRefusal } from "../terminalRefusal";
import { anchorAt, locate, readLines, type Anchor, type Position } from "./bufferAnchor";
import { isReading, trackNewLines, type Reading } from "./newLines";

/** More scrollback than a snapshot brings, for what comes after it. */
const MIN_SCROLLBACK = 100_000;

export interface OwnConnectionOptions {
  term: Terminal;
  connectUrl: string;
  subprotocols?: string[];
  /** The size this viewer's host has room for, which the terminal need not have: it shows the
   *  size the snapshot names. */
  size: () => { cols: number; rows: number };
  findRefusal: () => Promise<TerminalRefusal | null>;
  onState: (state: TerminalLinkState) => void;
  onOpen: () => void;
  onRefused: (refusal: TerminalRefusal) => void;
  onInputLost: () => void;
  onOldView: () => void;
  /** Whether the terminal is to stay as it is: paused, or the user selects or has selected. */
  isHeld: () => boolean;
  /** Whether only the user's pause holds it, or a button is down: then not even more history. */
  isFrozen: () => boolean;
  /** How many messages wait because of that. */
  onHeld: (count: number) => void;
  /** Around a snapshot, which takes any selection away. */
  onReplacing: () => void;
  /** The selection is back, or gone. */
  onReplaced: () => void;
  onReading: (reading: Reading) => void;
}

export interface OwnConnection {
  link: TerminalLink;
  /** With claim, the session's window takes this size. */
  resize: (cols: number, rows: number, claim: boolean) => boolean;
  paste: TerminalStream["paste"];
  /** Asks for all of the history, once. `then` is called when it is there. */
  loadHistory: (then?: () => void) => void;
  /** If the terminal is being drawn anew, and has only part of its text, has `then` called once
   *  it is all there and says true. */
  whenDrawn: (then: () => void) => boolean;
  /** Writes what was held back, once nothing holds it. */
  release: () => void;
  dispose: () => void;
}

interface Waiting {
  snapshot?: TerminalSnapshot;
  output?: Uint8Array;
  taken: () => void;
}

/** Finds the selection again after a snapshot. */
function keepSelection(term: Terminal): () => void {
  const selection = term.getSelectionPosition();
  if (!selection) return () => {};
  const lines = readLines(term.buffer.active);
  const text = term.getSelection();
  const from = anchorAt(lines, { row: selection.start.y, col: selection.start.x });
  const to = anchorAt(lines, { row: selection.end.y, col: selection.end.x });
  return () => {
    const after = readLines(term.buffer.active);
    const select = (start: Position, end: Position) =>
      term.select(start.col, start.row, (end.row - start.row) * term.cols + end.col - start.col);
    const start = locate(after, from);
    const end = locate(after, to);
    if (start && end) select(start, end);
    // Never another text than the one that was marked.
    if (term.getSelection() !== text) term.clearSelection();
  };
}

/** Brings the reader back to their line after a snapshot, or to the end. */
function keepPlace(term: Terminal): () => void {
  const buffer = term.buffer.active;
  const top: Anchor | null = isReading(term) ? anchorAt(readLines(buffer), { row: buffer.viewportY, col: 0 }) : null;
  return () => {
    const at = top && locate(readLines(term.buffer.active), top);
    if (at) term.scrollToLine(at.row);
    else term.scrollToBottom();
  };
}

/** Calls `end` for what takes the reader to the end without a scroll or a key to tell of it
 *  while the view is there already: a wheel or a finger that goes further down, and text from an
 *  input method. */
function trackGesturesDown(term: Terminal, end: () => void): () => void {
  const element = term.element;
  if (!element) return () => {};
  const atEnd = () => term.buffer.active.viewportY === term.buffer.active.baseY;
  let finger: number | undefined;
  const listeners: [string, (event: Event) => void][] = [
    ["wheel", (event) => (event as WheelEvent).deltaY > 0 && atEnd() && end()],
    ["touchstart", (event) => (finger = (event as TouchEvent).touches[0]?.clientY)],
    [
      "touchmove",
      (event) => {
        const at = (event as TouchEvent).touches[0]?.clientY;
        if (finger !== undefined && at !== undefined && at < finger && atEnd()) end();
        finger = at;
      },
    ],
    ["compositionend", end],
  ];
  const options = { capture: true, passive: true };
  for (const [type, listener] of listeners) element.addEventListener(type, listener, options);
  return () => {
    for (const [type, listener] of listeners) element.removeEventListener(type, listener, options);
  };
}

/** Notes how far the reader scrolls while a snapshot is written, from the reset on. The text
 *  itself keeps the view at the end, and leaves one that the reader moved where it is. */
function trackScroll(term: Terminal) {
  let last = term.buffer.active.viewportY;
  let moved: { rows: number; toTop: boolean } | "end" | null = null;
  const subscription = term.onScroll(() => {
    const { viewportY, baseY } = term.buffer.active;
    if (viewportY === last) return;
    last = viewportY;
    // Back at the end after a move is the end, not the place from before.
    if (viewportY < baseY) moved = { rows: baseY - viewportY, toTop: viewportY === 0 };
    else if (moved) moved = "end";
  });
  // The half-written text is at its end already, so that going there moves nothing and no scroll
  // tells of it: the calls for it are heard themselves, and the keys, which go there too.
  const scrollToBottom = term.scrollToBottom;
  term.scrollToBottom = () => {
    moved = "end";
    scrollToBottom.call(term);
  };
  const keys = term.onKey(() => (moved = "end"));
  const gestures = trackGesturesDown(term, () => (moved = "end"));
  /** Ends the noting, and then goes that far again from where the reader is. */
  return () => {
    subscription.dispose();
    keys.dispose();
    gestures();
    term.scrollToBottom = scrollToBottom;
    return () => {
      if (moved === "end") term.scrollToBottom();
      else if (moved?.toTop) term.scrollToTop();
      else if (moved) term.scrollLines(-moved.rows);
    };
  };
}

const NEWLINE = 10;

const ESC = 0x1b;
const BEL = 7;
const CAN = 0x18;
const SUB = 0x1a;
/** What follows an ESC that begins a string: OSC, DCS, SOS, PM and APC. */
const STRINGS = new Set(Array.from("]PX^_", (char) => char.charCodeAt(0)));

/** Where the sequence begins that the data ends in the middle of, or its length if in none. */
function unfinishedAt(data: Uint8Array): number {
  let state: "ground" | "escape" | "intermediate" | "csi" | "osc" | "string" = "ground";
  let start = 0;
  for (let at = 0; at < data.length; at++) {
    const byte = data[at];
    const isString: boolean = state === "osc" || state === "string";
    if (byte === CAN || byte === SUB) state = "ground";
    else if (byte === ESC) {
      // Of the two bytes that end a string, the first may be all there is yet.
      if (isString && at === data.length - 1) break;
      if (isString && data[at + 1] === 0x5c) {
        state = "ground";
        at++;
      } else {
        state = "escape";
        start = at;
      }
    } else if (state === "escape") {
      if (byte === 0x5b) state = "csi";
      else if (STRINGS.has(byte)) state = byte === 0x5d ? "osc" : "string";
      else if (byte >= 0x20 && byte <= 0x2f) state = "intermediate";
      else if (byte >= 0x30) state = "ground";
    } else if (state === "intermediate") {
      if (byte >= 0x30) state = "ground";
    } else if (state === "csi") {
      if (byte >= 0x40 && byte <= 0x7e) state = "ground";
    } else if (state === "osc" && byte === BEL) state = "ground";
  }
  return state === "ground" ? data.length : start;
}

/** As many rows as the snapshot can have, at most. */
function rowsOf({ data, cols }: TerminalSnapshot): number {
  let lines = 0;
  for (const byte of data) if (byte === NEWLINE) lines++;
  return lines + Math.ceil(data.length / cols);
}

export function createOwnConnection(options: OwnConnectionOptions): OwnConnection {
  const { term } = options;
  let waiting: Waiting[] = [];
  let isApplying = false;
  let isDisposed = false;
  // Whether this connection has brought all of the history, or was asked to.
  let hasAll = false;
  let isAsked = false;
  // A reload of the page starts with the end of the history; a reconnect wants all it had.
  let wantsAll = false;
  let afterHistory: (() => void)[] = [];
  const afterDrawn: (() => void)[] = [];
  const newLines = trackNewLines(term, options.onReading);

  const apply = (snapshot: TerminalSnapshot, taken: () => void) => {
    isApplying = true;
    const restoreLines = newLines.keep();
    const restoreSelection = keepSelection(term);
    // Taken before the resize, which wraps the lines anew.
    let restorePlace = keepPlace(term);
    let stopTracking = () => () => {};
    options.onReplacing();
    term.options.scrollback = Math.max(MIN_SCROLLBACK, rowsOf(snapshot) + MIN_SCROLLBACK / 2);
    term.resize(snapshot.cols, snapshot.rows);
    // Writing takes a while, and the reader may scroll before it begins and while it goes on.
    const from = term.buffer.active.viewportY;
    term.write("", () => {
      if (term.buffer.active.viewportY !== from) restorePlace = keepPlace(term);
      stopTracking = trackScroll(term);
    });
    // The data begins with a reset. Synchronized output keeps the half-written state off screen.
    term.write(snapshot.data.subarray(0, 2));
    term.write("\x1b[?2026h");
    // A sequence that the output after the snapshot completes is to stay open, and the ESC of
    // the end of the synchronized output would cancel it: that end goes before it.
    const open = unfinishedAt(snapshot.data);
    term.write(snapshot.data.subarray(2, open));
    term.write("\x1b[?2026l");
    term.write(snapshot.data.subarray(open), () => {
      if (isDisposed) return;
      const scrollAgain = stopTracking();
      restoreSelection();
      restorePlace();
      scrollAgain();
      restoreLines();
      isApplying = false;
      options.onReplaced();
      taken();
      if (snapshot.allHistory) {
        const due = afterHistory;
        afterHistory = [];
        due.forEach((then) => then());
      }
      afterDrawn.splice(0).forEach((then) => then());
      // A scroll to the top that came during the writing asked for nothing yet.
      loadAtTop();
      drain();
    });
  };

  const write = ({ snapshot, output, taken }: Waiting) => {
    if (snapshot) apply(snapshot, taken);
    else term.write(output!, taken);
  };

  const drain = () => {
    while (!isApplying && waiting.length > 0 && !options.isHeld()) write(waiting.shift()!);
    options.onHeld(waiting.length);
  };

  const onSnapshot = (snapshot: TerminalSnapshot, taken: () => void) => {
    hasAll = snapshot.allHistory;
    // After a reconnect: what is shown has more than this one, and the next one has all.
    if (wantsAll && !hasAll && isAsked) return taken();
    // It has all that the ones before it had.
    for (const old of waiting) old.taken();
    waiting = [];
    const isWanted = snapshot.allHistory && isAsked && !options.isFrozen();
    if (!isApplying && (isWanted || !options.isHeld())) {
      apply(snapshot, taken);
    } else {
      waiting.push({ snapshot, taken });
    }
    if (hasAll) isAsked = false;
    options.onHeld(waiting.length);
  };

  const onOutput = (output: Uint8Array, taken: () => void) => {
    if (!isApplying && waiting.length === 0 && !options.isHeld()) return void term.write(output, taken);
    waiting.push({ output, taken });
    // The daemon is to go on until the history is there.
    if (isAsked) taken();
    options.onHeld(waiting.length);
  };

  const stream = createTerminalStream({
    openSocket: () => {
      hasAll = false;
      isAsked = false;
      for (const old of waiting) old.taken = () => {};
      // The claim on the window is made by the resize after it opens.
      const address = terminalStreamUrl(options.connectUrl, options.size(), PAGE_ID, msSinceUse());
      return new WebSocket(address, options.subprotocols);
    },
    findRefusal: options.findRefusal,
    onState: options.onState,
    onOpen: () => {
      if (wantsAll) isAsked = stream.loadHistory();
      options.onOpen();
    },
    onRefused: options.onRefused,
    onInputLost: options.onInputLost,
    onSnapshot,
    onOutput,
    onOldView: () => options.onOldView(),
  });

  const loadHistory = (then?: () => void) => {
    wantsAll = true;
    if (hasAll && !isAsked) {
      // It may still wait to be written.
      if (waiting.some((each) => each.snapshot) || isApplying) {
        if (then) afterHistory.push(then);
      } else then?.();
      return;
    }
    if (then) afterHistory.push(then);
    if (isAsked || !stream.loadHistory()) return;
    isAsked = true;
    for (const each of waiting) each.taken();
  };

  // Scrolled to the top of what there is.
  const loadAtTop = () => {
    const buffer = term.buffer.active;
    if (!isApplying && !hasAll && !wantsAll && buffer.type === "normal" && buffer.viewportY === 0 && buffer.baseY > 0) loadHistory();
  };
  const scroll = term.onScroll(loadAtTop);

  const whenDrawn = (then: () => void) => {
    if (isApplying) afterDrawn.push(then);
    return isApplying;
  };

  return {
    link: stream.link,
    resize: stream.resize,
    paste: stream.paste,
    loadHistory,
    whenDrawn,
    release: drain,
    dispose: () => {
      isDisposed = true;
      scroll.dispose();
      newLines.dispose();
      stream.dispose();
      waiting = [];
    },
  };
}
