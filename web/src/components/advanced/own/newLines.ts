// How many lines came below a reader who scrolled up, and whether there is one.

import type { Terminal } from "@xterm/xterm";
import { anchorAt, locate, readLines, type Anchor } from "./bufferAnchor";

export interface Reading {
  /** The reader is above the end. */
  isUp: boolean;
  /** Lines that came since the reader left the end. */
  newLines: number;
}

export const AT_END: Reading = { isUp: false, newLines: 0 };

/** The lines above the last one that are looked for after a snapshot: the last ones themselves,
 *  a prompt or a box at the bottom, change with all that happens. */
const ABOVE_END = 6;

export function isReading(term: Terminal): boolean {
  const buffer = term.buffer.active;
  return buffer.type === "normal" && buffer.viewportY < buffer.baseY;
}

const endOf = (term: Terminal) => term.buffer.active.baseY + term.buffer.active.cursorY;

export interface NewLines {
  /** Looks again, after output or a scroll. */
  look: () => void;
  /** Keeps the count over a snapshot: call the result once the new buffer is there. */
  keep: () => () => void;
  dispose: () => void;
}

export function trackNewLines(term: Terminal, onChange: (reading: Reading) => void): NewLines {
  let seenEnd = 0;
  let shown = AT_END;
  const tell = (next: Reading) => {
    if (next.isUp === shown.isUp && next.newLines === shown.newLines) return;
    shown = next;
    onChange(next);
  };
  const look = () => {
    if (!isReading(term)) {
      seenEnd = endOf(term);
      tell(AT_END);
    } else {
      tell({ isUp: true, newLines: Math.max(0, endOf(term) - seenEnd) });
    }
  };
  const listeners = [term.onScroll(look), term.onWriteParsed(look), term.onResize(look)];
  return {
    look,
    keep: () => {
      if (!isReading(term)) return look;
      const count = endOf(term) - seenEnd;
      const row = Math.max(0, seenEnd - ABOVE_END);
      const anchor: Anchor = anchorAt(readLines(term.buffer.active), { row, col: 0 });
      return () => {
        const found = locate(readLines(term.buffer.active), anchor);
        seenEnd = found ? found.row + (seenEnd - row) : endOf(term) - count;
        look();
      };
    },
    dispose: () => listeners.forEach((listener) => listener.dispose()),
  };
}
