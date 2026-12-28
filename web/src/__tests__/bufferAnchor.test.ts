// Where a reader is, by line and not by row: a new snapshot wraps the same lines differently.
import { describe, expect, it } from "vitest";
import { anchorAt, locate, readLines, type ReadableBuffer } from "@/components/advanced/own/bufferAnchor";

/** A buffer of `cols` columns that wraps each line as a terminal does. */
function buffer(lines: string[], cols: number): ReadableBuffer {
  const rows: { text: string; isWrapped: boolean }[] = [];
  for (const line of lines) {
    for (let at = 0; at === 0 || at < line.length; at += cols) {
      rows.push({ text: line.slice(at, at + cols).padEnd(cols), isWrapped: at > 0 });
    }
  }
  return {
    length: rows.length,
    getLine: (n) =>
      rows[n] && {
        isWrapped: rows[n].isWrapped,
        length: cols,
        translateToString: (trimRight?: boolean, start = 0, end = cols) => {
          const text = rows[n].text.slice(start, end);
          return trimRight ? text.trimEnd() : text;
        },
        getCell: (col: number) =>
          col < cols ? { getChars: () => (rows[n].text[col] === " " ? "" : rows[n].text[col]), getWidth: () => 1 } : undefined,
      },
  };
}

const LINES = Array.from({ length: 40 }, (_, n) => `line ${n} ${"x".repeat(n % 7 === 0 ? 50 : 5)} end${n}`);

describe("bufferAnchor", () => {
  it("finds the same place after the width changed and lines came before and after", () => {
    const before = readLines(buffer(LINES, 80));
    const row = before[21].row;
    const anchor = anchorAt(before, { row, col: 5 });
    const after = readLines(buffer(["older 1", "older 2", ...LINES, "newer 1", "newer 2"], 20));
    const at = locate(after, anchor)!;
    expect(at.row).toBe(after[23].row);
    expect(at.col).toBe(5);
  });

  it("finds a place within a wrapped line", () => {
    const before = readLines(buffer(LINES, 80));
    const anchor = anchorAt(before, { row: before[14].row, col: 47 });
    const after = readLines(buffer(LINES, 20));
    expect(locate(after, anchor)).toEqual({ row: after[14].row + 2, col: 7 });
  });

  it("takes the one of equal lines that is as far from the end", () => {
    const same = Array.from({ length: 30 }, () => "ok");
    const before = readLines(buffer(same, 80));
    const anchor = anchorAt(before, { row: 10, col: 0 });
    expect(locate(readLines(buffer(["ok", "ok", ...same], 80)), anchor)).toEqual({ row: 12, col: 0 });
  });

  it("gives nothing for a line that is gone", () => {
    const anchor = anchorAt(readLines(buffer(LINES, 80)), { row: 3, col: 0 });
    expect(locate(readLines(buffer(["a", "b"], 80)), anchor)).toBeNull();
  });
});
