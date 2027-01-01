import type { Terminal } from "@xterm/xterm";
import { characterAt, wordAt, type CellRange } from "./terminalCells";
import type { SelectionEdge, SelectionShape } from "./selectionLayout";
import { TOUCH_SCROLL_THRESHOLD_PX } from "./terminalScroll";

/** How long a finger rests on the text before it selects, as on the phone's own text. */
export const LONG_PRESS_MS = 500;
const VIBRATION_MS = 10;
/** How close to the top or the bottom a finger scrolls the history on, and how often. */
const EDGE_PX = 24;
const EDGE_SCROLL_MS = 60;

/** A finger, as a touch event has it. */
export interface FingerPoint extends Point {
  identifier: number;
}

export interface Point {
  clientX: number;
  clientY: number;
}

interface TouchSelectionHandlers {
  /** A finger begins to select, or to change what is selected. */
  onPress: () => void;
  /** The finger is up again. */
  onRelease: () => void;
  /** A tap beside the selection. */
  onDismiss: () => void;
  /** Where the selection is, for its handles. Null once there is none. */
  onShape: (shape: SelectionShape | null) => void;
}

export interface TouchSelection {
  /** A finger takes one of the two handles, moves it, and lets it go. */
  grab: (edge: SelectionEdge, at: FingerPoint) => void;
  dragTo: (at: Point) => void;
  release: () => void;
  /** Selects all that is on the screen. */
  selectAll: () => void;
  /** The terminal has no selection made by touch any more. */
  forget: () => void;
  dispose: () => void;
}

/** One finger on the terminal. */
interface Finger {
  id: number;
  from: Point;
  /** What the long press selected. Null while it may still become a tap or a scroll. */
  word: CellRange | null;
  /** Its selection is gone. What the finger still does counts for nothing. */
  isSpent: boolean;
}

/** One finger on a handle. */
interface Grip {
  id: number;
  edge: SelectionEdge;
  /** From the finger to the text that it moves, which stays visible beside it. */
  offset: { x: number; y: number };
}

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(max, value));
const pointOf = ({ clientX, clientY }: Point): Point => ({ clientX, clientY });
const isMoved = (from: Point, to: Point) =>
  Math.max(Math.abs(to.clientX - from.clientX), Math.abs(to.clientY - from.clientY)) >= TOUCH_SCROLL_THRESHOLD_PX;

/**
 * Selects by touch: a long press takes the word under the finger, and dragging on extends it. The
 * handles then change it. The browser cannot do this, because the terminal is a picture to it.
 *
 * Attach it before terminalScroll.ts: it takes the finger away from scrolling once it selects.
 */
export function attachTouchSelection(
  host: HTMLElement,
  term: Terminal,
  handlers: TouchSelectionHandlers,
  { ownsHistory = false } = {},
): TouchSelection {
  let finger: Finger | null = null;
  let timer: number | null = null;
  let grip: Grip | null = null;
  let range: CellRange | null = null;

  const measure = () => {
    const screen = host.querySelector(".xterm-screen")?.getBoundingClientRect();
    if (!screen?.width || !screen.height) return null;
    return { screen, box: host.getBoundingClientRect(), width: screen.width / term.cols, height: screen.height / term.rows };
  };

  /** The cell at a point, or for a point outside the terminal the nearest one that is in view. */
  const cellAt = ({ clientX, clientY }: Point): number | null => {
    const grid = measure();
    if (!grid) return null;
    const { screen, box } = grid;
    const x = clamp(clientX, Math.max(screen.left, box.left), Math.min(screen.right, box.right) - 1) - screen.left;
    const y = clamp(clientY, Math.max(screen.top, box.top), Math.min(screen.bottom, box.bottom) - 1) - screen.top;
    const col = clamp(Math.floor(x / grid.width), 0, term.cols - 1);
    const row = clamp(Math.floor(y / grid.height), 0, term.rows - 1);
    return (term.buffer.active.viewportY + row) * term.cols + col;
  };

  /** Where a cell is, from the host's corner. */
  const placeOf = (cell: number) => {
    const grid = measure();
    if (!grid) return null;
    const left = grid.screen.left - grid.box.left + (cell % term.cols) * grid.width;
    const top = grid.screen.top - grid.box.top + (Math.floor(cell / term.cols) - term.buffer.active.viewportY) * grid.height;
    return { left, right: left + grid.width, top, bottom: top + grid.height, box: grid.box };
  };

  const tellShape = () => {
    const first = range && placeOf(range.start);
    const last = range && placeOf(range.end - 1);
    if (!first || !last) {
      handlers.onShape(null);
      return;
    }
    handlers.onShape({
      start: { x: first.left, top: first.top, bottom: first.bottom },
      end: { x: last.right, top: last.top, bottom: last.bottom },
      width: first.box.width,
      height: first.box.height,
      moving: grip ? "handle" : finger?.word ? "finger" : null,
    });
  };

  const select = (next: CellRange) => {
    if (range?.start === next.start && range.end === next.end && term.hasSelection()) return;
    range = next;
    term.select(next.start % term.cols, Math.floor(next.start / term.cols), next.end - next.start);
    tellShape();
  };

  /** Where the finger that selects is, while it stays at an edge. */
  let edge: { at: Point; timer: number } | null = null;

  const stopEdge = () => {
    if (edge) window.clearInterval(edge.timer);
    edge = null;
  };

  /** Scrolls on while the finger is at the top or the bottom, and selects what comes into view. */
  const scrollAtEdge = (at: Point, extend: (at: Point) => void) => {
    const box = ownsHistory ? measure()?.box : undefined;
    const rows = !box ? 0 : at.clientY < box.top + EDGE_PX ? -1 : at.clientY > box.bottom - EDGE_PX ? 1 : 0;
    stopEdge();
    if (!rows) return;
    edge = {
      at,
      timer: window.setInterval(() => {
        term.scrollLines(rows);
        extend(at);
      }, EDGE_SCROLL_MS),
    };
  };

  const stopTimer = () => {
    if (timer !== null) window.clearTimeout(timer);
    timer = null;
  };

  const beginSelecting = () => {
    timer = null;
    const cell = finger && cellAt(finger.from);
    if (!finger || cell === null) return;
    const word = wordAt(term, cell);
    finger = { ...finger, word };
    handlers.onPress();
    select(word);
    navigator.vibrate?.(VIBRATION_MS);
  };

  const release = () => {
    stopEdge();
    finger = null;
    grip = null;
    handlers.onRelease();
    if (range) tellShape();
  };

  const grab = (edge: SelectionEdge, at: FingerPoint) => {
    const text = range && placeOf(edge === "start" ? range.start : range.end - 1);
    if (!text) return;
    const middle = { x: text.box.left + (text.left + text.right) / 2, y: text.box.top + (text.top + text.bottom) / 2 };
    grip = { id: at.identifier, edge, offset: { x: middle.x - at.clientX, y: middle.y - at.clientY } };
    handlers.onPress();
    tellShape();
  };

  /** The handles do not pass each other: one character stays selected. */
  const dragTo = (at: Point) => {
    moveGrip(at);
    if (grip) scrollAtEdge(at, moveGrip);
  };

  const moveGrip = (at: Point) => {
    if (!grip || !range) return;
    const cell = cellAt({ clientX: at.clientX + grip.offset.x, clientY: at.clientY + grip.offset.y });
    if (cell === null) return;
    if (grip.edge === "start") select({ ...range, start: characterAt(term, Math.min(cell, range.end - 1)).start });
    else select({ ...range, end: characterAt(term, Math.max(cell, range.start)).end });
  };

  /** All of the history where the terminal has it, else what is on the screen. */
  const selectAll = () => {
    const start = ownsHistory ? 0 : term.buffer.active.viewportY * term.cols;
    const rows = ownsHistory ? term.buffer.active.length : term.rows;
    handlers.onPress();
    select({ start, end: start + rows * term.cols });
    release();
  };

  const forget = () => {
    stopEdge();
    if (!range) return;
    range = null;
    grip = null;
    handlers.onShape(null);
  };

  const touchOf = (touches: TouchList, id = finger?.id) => Array.from(touches).find(({ identifier }) => identifier === id);

  /** Lets go for a finger whose end the page is not told of. */
  const letGo = () => {
    stopTimer();
    if (grip || (finger?.word && !finger.isSpent)) release();
    else finger = null;
  };

  /** After an app switch or a system overlay the end of a touch may never come, and the next finger
   *  can have the same number. */
  const handleAnyStart = (event: TouchEvent) => {
    const id = grip?.id ?? finger?.id;
    if (id === undefined) return;
    if (touchOf(event.changedTouches, id) || !touchOf(event.touches, id)) letGo();
  };

  const handleVisibility = () => {
    if (document.visibilityState === "hidden") letGo();
  };

  /** Neither the scrolling nor the browser gets this one: no click, and no keyboard. */
  const take = (event: TouchEvent) => {
    if (event.cancelable) event.preventDefault();
    event.stopImmediatePropagation();
  };

  const handleStart = (event: TouchEvent) => {
    if (finger?.word) return;
    stopTimer();
    finger = null;
    if (event.touches.length !== 1) return;
    const touch = event.touches[0];
    finger = { id: touch.identifier, from: pointOf(touch), word: null, isSpent: false };
    timer = window.setTimeout(beginSelecting, LONG_PRESS_MS);
  };

  const handleMove = (event: TouchEvent) => {
    if (!finger) return;
    const touch = touchOf(event.touches);
    if (finger.word) take(event);
    if (finger.isSpent) return;
    if (!touch || !isMoved(finger.from, touch)) return;
    if (!finger.word) {
      stopTimer();
      finger = null;
      return;
    }
    const at = pointOf(touch);
    extendTo(at);
    scrollAtEdge(at, extendTo);
  };

  const extendTo = (at: Point) => {
    const cell = finger?.word ? cellAt(at) : null;
    if (cell === null) return;
    const character = characterAt(term, cell);
    select({ start: Math.min(finger!.word!.start, character.start), end: Math.max(finger!.word!.end, character.end) });
  };

  const handleEnd = (event: TouchEvent) => {
    if (!finger || !touchOf(event.changedTouches)) return;
    stopTimer();
    if (finger.word) {
      take(event);
      letGo();
      return;
    }
    finger = null;
    if (!range || event.type === "touchcancel") return;
    take(event);
    handlers.onDismiss();
  };

  // The handles stay with their text while the history scrolls under them, and after a redraw
  // that put the selection elsewhere.
  const follow = () => {
    const at = range && ownsHistory ? term.getSelectionPosition() : undefined;
    if (!at) return;
    range = { start: at.start.y * term.cols + at.start.x, end: at.end.y * term.cols + at.end.x };
    tellShape();
  };
  const scrolled = ownsHistory ? term.onScroll(follow) : null;

  // The program draws its screen anew for the new size, so the text will be elsewhere.
  const resized = term.onResize(() => {
    if (!range) return;
    // The finger may still be down. It must not go on as a scroll.
    if (finger) finger = { ...finger, isSpent: true };
    grip = null;
    term.clearSelection();
    handlers.onRelease();
  });

  document.addEventListener("touchstart", handleAnyStart, { passive: true, capture: true });
  document.addEventListener("visibilitychange", handleVisibility);
  host.addEventListener("touchstart", handleStart, { passive: true, capture: true });
  host.addEventListener("touchmove", handleMove, { passive: false, capture: true });
  host.addEventListener("touchend", handleEnd, { passive: false, capture: true });
  host.addEventListener("touchcancel", handleEnd, true);
  return {
    grab,
    dragTo,
    release,
    selectAll,
    forget,
    dispose: () => {
      stopTimer();
      stopEdge();
      resized.dispose();
      scrolled?.dispose();
      document.removeEventListener("touchstart", handleAnyStart, true);
      document.removeEventListener("visibilitychange", handleVisibility);
      host.removeEventListener("touchstart", handleStart, true);
      host.removeEventListener("touchmove", handleMove, true);
      host.removeEventListener("touchend", handleEnd, true);
      host.removeEventListener("touchcancel", handleEnd, true);
    },
  };
}
