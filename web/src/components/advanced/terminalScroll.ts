import type { Terminal } from "@xterm/xterm";
import { closeKeyboard } from "@/lib/useHeightAboveKeyboard";
import { pansTowards } from "@/lib/zoomPan";

/** How far a finger moves before it scrolls. Less is a tap or a long press. */
export const TOUCH_SCROLL_THRESHOLD_PX = 6;
/** The least time between two batches. Claude Code takes wheel reports that come closer than
 *  about 40 ms for one fast spin and scrolls up to six times as far. It also keeps a slow
 *  connection from filling up with repaints. */
export const BATCH_INTERVAL_MS = 48;
/** The most rows of one batch. Claude Code speeds up over large ones too. */
export const MAX_BATCH_ROWS = 8;
/** The most rows that wait for later batches. The rest of a hard flick is dropped, so that
 *  scrolling ends with the gesture. */
export const MAX_WAITING_ROWS = 24;

/** A flick loses its speed at this rate, so it travels its speed (px/ms) times this. */
const MOMENTUM_TIME_MS = 325;
const MIN_MOMENTUM_SPEED = 0.05;
/** Without wheel events for this long, the next one starts a new gesture. */
const WHEEL_GESTURE_GAP_MS = 100;
const FRAME_MS = 16;
/** The last part of a drag, which tells how fast the finger left the screen. A busy phone sends
 *  its moves up to 60 ms apart, and it takes two. */
const FLICK_WINDOW_MS = 130;
/** A finger that stays this long before it leaves has stopped. */
const FINGER_REST_MS = 80;

const WHEEL_UP = 64;
const WHEEL_DOWN = 65;

interface WheelMove {
  time: number;
  /** Per frame, down for a positive one. */
  speed: number;
}

/**
 * Tells a new wheel gesture from the momentum that macOS goes on sending after a swipe: that
 * comes frame by frame, one way, and only slows down. The speed counts and not the delta, as a
 * busy browser joins the events of several frames.
 */
function startsGesture(move: WheelMove, previous: WheelMove | null, elapsed: number): boolean {
  return !previous || elapsed > WHEEL_GESTURE_GAP_MS || move.speed * previous.speed < 0 || Math.abs(move.speed) > 2 * Math.abs(previous.speed);
}

const clamp = (value: number, limit: number) => Math.max(-limit, Math.min(limit, value));

interface Point {
  clientX: number;
  clientY: number;
}

interface Drag {
  start: Point;
  last: Point;
  direction: "pending" | "vertical" | "horizontal";
  samples: { time: number; y: number }[];
}

/**
 * Scrolls the terminal by the distance of the gesture: a row for each row's height that the
 * wheel, the trackpad or the finger moved. xterm sends a program one wheel report for an event
 * of any size, and does not scroll by touch at all. Returns a disposer.
 *
 * A program that tracks the mouse gets one report for each row. What tmux scrolls itself, the
 * daemon scrolls by that many rows: see terminal_input.go. Otherwise xterm's own scrollback
 * moves, or in a full-screen program the arrow keys do.
 */
export function attachTerminalScroll(
  host: HTMLElement,
  term: Terminal,
  { ownsHistory = false, sendBytes }: { ownsHistory?: boolean; sendBytes?: (bytes: Uint8Array) => void } = {},
): () => void {
  let waitingPx = 0;
  let at: Point = { clientX: 0, clientY: 0 };
  let speed = 0; // px/ms, while a flick goes on
  let frame: number | null = null;
  let lastFrame = 0;
  let lastBatch = -Infinity;
  let drag: Drag | null = null;
  let lastWheel: WheelMove | null = null;
  let wheelEnded = false;

  /** xterm's own scrollback moves, not the program. */
  const isLocal = () => term.modes.mouseTrackingMode === "none" && term.buffer.active.type === "normal";
  const screenRect = () => host.querySelector(".xterm-screen")?.getBoundingClientRect();
  const rowHeight = () => (screenRect()?.height ?? 0) / term.rows;

  /** Whether the program takes mouse reports in the old encoding, as it does unless it asked
   *  for SGR. xterm has no public word for it. */
  const isOldEncoding = () =>
    (term as unknown as { _core?: { coreMouseService?: { activeEncoding?: string } } })._core?.coreMouseService?.activeEncoding === "DEFAULT";

  /** Sends `count` wheel reports for the cell under the pointer. */
  const reportWheel = (button: number, count: number) => {
    const rect = screenRect();
    if (!rect) return;
    const cell = (offset: number, size: number, cells: number) => Math.min(Math.max(Math.floor((offset / size) * cells) + 1, 1), cells);
    const col = cell(at.clientX - rect.left, rect.width, term.cols);
    // With an older server the last row of tmux's view can be its status line, where the wheel would change the window.
    const last = ownsHistory ? term.rows : Math.max(term.rows - 1, 1);
    const row = Math.min(cell(at.clientY - rect.top, rect.height, term.rows), last);
    if (sendBytes && isOldEncoding()) {
      // A byte each, from 32 on, so the last column or row it can name is 223. Past it there is
      // no report, as xterm does.
      if (col > 223 || row > 223) return;
      const report = [0x1b, 0x5b, 0x4d, 32 + button, 32 + col, 32 + row];
      sendBytes(Uint8Array.from(Array.from({ length: count }, () => report).flat()));
    } else {
      term.input(`\x1b[<${button};${col};${row}M`.repeat(count));
    }
  };

  const scrollRows = (rows: number) => {
    const count = Math.abs(rows);
    if (term.modes.mouseTrackingMode !== "none") {
      reportWheel(rows < 0 ? WHEEL_UP : WHEEL_DOWN, count);
    } else if (term.buffer.active.type === "normal") {
      term.scrollLines(rows);
    } else {
      const start = term.modes.applicationCursorKeysMode ? "\x1bO" : "\x1b[";
      term.input((start + (rows < 0 ? "A" : "B")).repeat(count));
    }
  };

  const sendBatch = (height: number) => {
    const rows = clamp(Math.trunc(waitingPx / height), MAX_BATCH_ROWS);
    waitingPx -= rows * height;
    scrollRows(rows);
  };

  const run = (now: number) => {
    frame = null;
    const height = rowHeight();
    if (!height) {
      stop();
      return;
    }
    if (speed !== 0) {
      // A frame can carry an earlier time than the touch that came before it.
      const left = Math.exp(-Math.max(now - lastFrame, 0) / MOMENTUM_TIME_MS);
      waitingPx = bounded(waitingPx + speed * MOMENTUM_TIME_MS * (1 - left), height);
      speed *= left;
      if (Math.abs(speed) < MIN_MOMENTUM_SPEED) speed = 0;
    }
    lastFrame = now;
    // The browser's own history: no program waits for it, so the text stays under the finger.
    if (ownsHistory && isLocal()) {
      const rows = Math.trunc(waitingPx / height);
      waitingPx -= rows * height;
      if (rows !== 0) term.scrollLines(rows);
    } else if (now - lastBatch >= BATCH_INTERVAL_MS && Math.abs(waitingPx) >= height) {
      lastBatch = now;
      sendBatch(height);
    }
    if (speed !== 0 || Math.abs(waitingPx) >= height) schedule();
  };

  const schedule = () => {
    frame ??= window.requestAnimationFrame(run);
  };

  const bounded = (px: number, height: number) =>
    ownsHistory && isLocal() ? px : clamp(px, (MAX_BATCH_ROWS + MAX_WAITING_ROWS) * height);

  const stop = () => {
    speed = 0;
    waitingPx = 0;
    if (frame !== null) window.cancelAnimationFrame(frame);
    frame = null;
  };

  const endGesture = () => {
    stop();
    wheelEnded = true;
  };

  // A hidden page gets no frames, and the first one after it would make up for all that time.
  const handleVisibility = () => {
    if (document.visibilityState === "hidden") stop();
  };

  const handleWheel = (event: WheelEvent) => {
    if (event.ctrlKey || event.metaKey) {
      // The browser's zoom, also a pinch on a trackpad. xterm would swallow it.
      event.stopPropagation();
      return;
    }
    if (pansTowards(event.deltaX, event.deltaY)) {
      event.stopPropagation(); // the page moves first, and xterm must not keep it from that
      return;
    }
    // xterm's own scrollback. tmux's view leaves the wheel to it. The own view, where it is the
    // history, scrolls it by the distance, at once: no program waits for it.
    const local = isLocal();
    if (local && !ownsHistory) return;
    // Also sideways: xterm would scroll by it, and the browser would go back a page.
    event.preventDefault();
    event.stopPropagation();
    if (event.shiftKey || Math.abs(event.deltaX) > Math.abs(event.deltaY)) return;
    const elapsed = event.timeStamp - (lastWheel?.time ?? 0);
    // The pause before a gesture is no part of its speed.
    const moving = elapsed > WHEEL_GESTURE_GAP_MS ? FRAME_MS : Math.max(elapsed, FRAME_MS);
    const move = { time: event.timeStamp, speed: (event.deltaY * FRAME_MS) / moving };
    if (startsGesture(move, lastWheel, elapsed)) wheelEnded = false;
    lastWheel = move;
    if (wheelEnded) return;
    // The text must not move away while it is being selected.
    if (event.buttons & 1) return;
    const height = rowHeight();
    if (!height) return;
    const px = event.deltaY * ({ [WheelEvent.DOM_DELTA_LINE]: height, [WheelEvent.DOM_DELTA_PAGE]: height * term.rows }[event.deltaMode] ?? 1);
    speed = 0;
    at = event;
    if (local) {
      waitingPx = (px * waitingPx < 0 ? 0 : waitingPx) + px;
      const rows = Math.trunc(waitingPx / height);
      waitingPx -= rows * height;
      if (rows !== 0) term.scrollLines(rows);
      return;
    }
    // A turn forgets the rows that still waited, but not the part of a row.
    waitingPx = bounded((px * waitingPx < 0 ? waitingPx % height : waitingPx) + px, height);
    schedule();
  };

  const handleTouchStart = (event: TouchEvent) => {
    const { clientX, clientY } = event.touches[0];
    const point = { clientX, clientY };
    // Two fingers are the browser's pinch.
    drag = event.touches.length === 1 ? { start: point, last: point, direction: "pending", samples: [{ time: event.timeStamp, y: clientY }] } : null;
  };

  const handleTouchMove = (event: TouchEvent) => {
    if (!drag) return;
    if (event.touches.length !== 1) {
      drag = null;
      return;
    }
    const { clientX, clientY } = event.touches[0];
    // Pinched larger, the page moves first. The terminal goes on from where the page ended.
    if (pansTowards(drag.last.clientX - clientX, drag.last.clientY - clientY)) {
      const point = { clientX, clientY };
      drag = { start: point, last: point, direction: "pending", samples: [{ time: event.timeStamp, y: clientY }] };
      return;
    }
    if (drag.direction === "pending") {
      const x = Math.abs(clientX - drag.start.clientX);
      const y = Math.abs(clientY - drag.start.clientY);
      if (Math.max(x, y) < TOUCH_SCROLL_THRESHOLD_PX) return;
      drag = { ...drag, direction: y > x ? "vertical" : "horizontal" };
    }
    if (drag.direction === "horizontal") return;
    // Without this the browser would pan the page too.
    if (event.cancelable) event.preventDefault();
    at = drag.start;
    // Who goes to older output reads.
    if (clientY - drag.start.clientY >= TOUCH_SCROLL_THRESHOLD_PX) closeKeyboard("[data-terminal]");
    // The content follows the finger: down shows what is above. Nothing is dropped, so it is back
    // where it started when the finger is. The screen's height bounds what can wait.
    waitingPx += drag.last.clientY - clientY;
    const samples = [...drag.samples, { time: event.timeStamp, y: clientY }].filter(({ time }) => event.timeStamp - time <= FLICK_WINDOW_MS);
    drag = { ...drag, last: { clientX, clientY }, samples };
    schedule();
  };

  const handleTouchEnd = (event: TouchEvent) => {
    const samples = drag?.direction === "vertical" ? drag.samples : [];
    drag = null;
    if (samples.length < 2 || window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) return;
    const first = samples[0];
    const last = samples[samples.length - 1];
    const elapsed = event.timeStamp - first.time;
    if (event.timeStamp - last.time > FINGER_REST_MS || elapsed <= 0) return;
    speed = (first.y - last.y) / elapsed;
    lastFrame = event.timeStamp;
    schedule();
  };

  const handleTouchCancel = () => {
    drag = null;
  };

  host.addEventListener("wheel", handleWheel, { passive: false, capture: true });
  host.addEventListener("touchstart", handleTouchStart, { passive: true, capture: true });
  host.addEventListener("touchmove", handleTouchMove, { passive: false, capture: true });
  host.addEventListener("touchend", handleTouchEnd, true);
  host.addEventListener("touchcancel", handleTouchCancel, true);
  // Whatever the user does next ends a flick. A key also ends what is left of a swipe on the
  // trackpad: the prompt must not scroll away.
  window.addEventListener("pointerdown", stop, true);
  window.addEventListener("keydown", endGesture, true);
  document.addEventListener("visibilitychange", handleVisibility);
  return () => {
    stop();
    host.removeEventListener("wheel", handleWheel, true);
    host.removeEventListener("touchstart", handleTouchStart, true);
    host.removeEventListener("touchmove", handleTouchMove, true);
    host.removeEventListener("touchend", handleTouchEnd, true);
    host.removeEventListener("touchcancel", handleTouchCancel, true);
    window.removeEventListener("pointerdown", stop, true);
    window.removeEventListener("keydown", endGesture, true);
    document.removeEventListener("visibilitychange", handleVisibility);
  };
}
