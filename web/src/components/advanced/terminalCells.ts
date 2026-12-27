import type { Terminal } from "@xterm/xterm";

/** Cells in reading order, counted from the first one of the buffer. The end is not included. */
export interface CellRange {
  start: number;
  end: number;
}

const BLANK = " ";

const lineOf = (term: Terminal, cell: number) => term.buffer.active.getLine(Math.floor(cell / term.cols));
const cellAt = (term: Terminal, cell: number) => lineOf(term, cell)?.getCell(cell % term.cols);
const charsAt = (term: Terminal, { start }: CellRange) => cellAt(term, start)?.getChars() || BLANK;

/** The cell, or both cells of a wide character. */
export function characterAt(term: Terminal, cell: number): CellRange {
  const width = cellAt(term, cell)?.getWidth() ?? 1;
  // The second cell of a wide character has no width of its own.
  if (width === 0 && cell % term.cols > 0) return { start: cell - 1, end: cell + 1 };
  return { start: cell, end: cell + Math.max(width, 1) };
}

/** The character of this row that is not blank and nearest to the cell. */
function nearestCharacter(term: Terminal, cell: number): CellRange | null {
  const rowStart = cell - (cell % term.cols);
  const rowEnd = rowStart + term.cols;
  for (let distance = 0; distance < term.cols; distance += 1) {
    for (const near of [cell - distance, cell + distance]) {
      if (near < rowStart || near >= rowEnd) continue;
      const character = characterAt(term, near);
      if (charsAt(term, character) !== BLANK) return character;
    }
  }
  return null;
}

/** The word at the cell, or the one nearest to it in the row. It ends where a double click's word
 *  ends, so a path is one word, and it goes on over the end of a row that wraps. A bracket or a
 *  quote stands alone, and in an empty row so does the cell. */
export function wordAt(term: Terminal, cell: number): CellRange {
  const nearest = nearestCharacter(term, cell);
  if (!nearest) return characterAt(term, cell);
  const separators = term.options.wordSeparator ?? BLANK;
  const isInWord = (character: CellRange) => {
    const chars = charsAt(term, character);
    return chars !== BLANK && !separators.includes(chars);
  };
  if (!isInWord(nearest)) return nearest;
  const isRowJoined = (rowStart: number) => lineOf(term, rowStart)?.isWrapped ?? false;

  let { start, end } = nearest;
  while (start > 0 && (start % term.cols !== 0 || isRowJoined(start))) {
    const before = characterAt(term, start - 1);
    if (!isInWord(before)) break;
    start = before.start;
  }
  while (end % term.cols !== 0 || isRowJoined(end)) {
    const after = characterAt(term, end);
    if (!isInWord(after)) break;
    end = after.end;
  }
  return { start, end };
}
