// A place in a terminal's text by line and not by row. A new snapshot wraps the same lines
// differently, so a row and a column say nothing there: what says it is the line, which is
// known by its text and that of the lines after it, and the place of the character in it.

export interface ReadableLine {
  readonly isWrapped: boolean;
  readonly length: number;
  translateToString(trimRight?: boolean, startColumn?: number, endColumn?: number): string;
  getCell(col: number): { getChars(): string; getWidth(): number } | undefined;
}

/** The part of xterm's buffer that is read. */
export interface ReadableBuffer {
  readonly length: number;
  getLine(row: number): ReadableLine | undefined;
}

export interface Position {
  row: number;
  col: number;
}

/** A line as the program wrote it, over one row or more. */
export interface LogicalLine {
  /** Its first row. */
  row: number;
  /** What each of its rows has of it. */
  parts: string[];
  text: string;
  buffer: ReadableBuffer;
}

export interface Anchor {
  /** The text of the line and of the lines after it, without the blanks at their ends. */
  context: string[];
  /** How many characters of the line come before the place. */
  offset: number;
  /** How many lines come after it. */
  fromEnd: number;
}

const CONTEXT_LINES = 8;

export function readLines(buffer: ReadableBuffer): LogicalLine[] {
  const lines: LogicalLine[] = [];
  for (let row = 0; row < buffer.length; row++) {
    const line = buffer.getLine(row);
    if (!line) break;
    let part = line.translateToString(false);
    const next = buffer.getLine(row + 1);
    // A wide character that did not fit left a blank cell, which is no part of the line.
    if (next?.isWrapped && next.getCell(0)?.getWidth() === 2 && line.getCell(line.length - 1)?.getChars() === "") {
      part = part.slice(0, -1);
    }
    const last = lines.at(-1);
    if (line.isWrapped && last) {
      last.parts.push(part);
      last.text += part;
    } else {
      lines.push({ row, parts: [part], text: part, buffer });
    }
  }
  return lines;
}

/** The index of the line that has that row. */
function lineOf(lines: LogicalLine[], row: number): number {
  let low = 0;
  let high = lines.length - 1;
  while (low < high) {
    const middle = (low + high + 1) >> 1;
    if (lines[middle].row <= row) low = middle;
    else high = middle - 1;
  }
  return low;
}

export function anchorAt(lines: LogicalLine[], { row, col }: Position): Anchor {
  const index = lineOf(lines, row);
  const line = lines[index];
  const within = Math.min(row - line.row, line.parts.length - 1);
  const before = line.parts.slice(0, within).reduce((sum, part) => sum + part.length, 0);
  return {
    context: lines.slice(index, index + CONTEXT_LINES).map((each) => each.text.trimEnd()),
    offset: before + (line.buffer.getLine(row)?.translateToString(false, 0, col).length ?? 0),
    fromEnd: lines.length - 1 - index,
  };
}

function positionIn(line: LogicalLine, offset: number): Position {
  let left = offset;
  let within = 0;
  while (within < line.parts.length - 1 && left >= line.parts[within].length) left -= line.parts[within++].length;
  const row = line.row + within;
  const cells = line.buffer.getLine(row)!;
  let col = 0;
  for (; col < cells.length && left > 0; col++) {
    const cell = cells.getCell(col);
    if (cell && cell.getWidth() > 0) left -= cell.getChars().length || 1;
    if (cell?.getWidth() === 2) col++;
  }
  return { row, col };
}

/** Where the anchored place is now, or null if its line is not there. Of several lines that fit,
 *  it is the one with the most of the same lines after it, then the one as far from the end. */
export function locate(lines: LogicalLine[], { context, offset, fromEnd }: Anchor): Position | null {
  let best = -1;
  let bestScore = 0;
  let bestDistance = Infinity;
  for (let index = 0; index < lines.length; index++) {
    let score = 0;
    while (score < context.length && lines[index + score]?.text.trimEnd() === context[score]) score++;
    if (score === 0) continue;
    const distance = Math.abs(lines.length - 1 - index - fromEnd);
    if (score > bestScore || (score === bestScore && distance < bestDistance)) {
      best = index;
      bestScore = score;
      bestDistance = distance;
    }
  }
  return best < 0 ? null : positionIn(lines[best], offset);
}
