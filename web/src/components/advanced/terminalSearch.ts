import type { Terminal } from "@xterm/xterm";

interface SearchMatchPosition {
  row: number;
  col: number;
}

export interface SearchPreferences {
  caseSensitive: boolean;
  regex: boolean;
  wholeWord: boolean;
}

function normalizeSearchTerm(text: string): string {
  return text.toLocaleLowerCase();
}

function matchesWholeWord(source: string, start: number, length: number): boolean {
  const left = start > 0 ? source[start - 1] : "";
  const right = start + length < source.length ? source[start + length] : "";
  const boundary = /[A-Za-z0-9_]/;
  return !boundary.test(left) && !boundary.test(right);
}

export function collectSearchMatches(
  term: Terminal,
  query: string,
  preferences: SearchPreferences,
): SearchMatchPosition[] {
  const trimmedQuery = query.trim();
  if (!trimmedQuery) {
    return [];
  }

  const matches: SearchMatchPosition[] = [];
  const { active } = term.buffer;
  const normalizedQuery = preferences.caseSensitive ? trimmedQuery : normalizeSearchTerm(trimmedQuery);
  const regex = preferences.regex
    ? (() => {
        try {
          return new RegExp(trimmedQuery, preferences.caseSensitive ? "g" : "gi");
        } catch {
          return null;
        }
      })()
    : null;

  for (let row = 0; row < active.length; row += 1) {
    const firstLine = active.getLine(row);
    if (!firstLine) {
      continue;
    }

    const segments: Array<{ row: number; text: string; length: number }> = [];
    let mergedText = "";
    let currentRow = row;

    while (currentRow < active.length) {
      const line = active.getLine(currentRow);
      if (!line) {
        break;
      }

      const text = line.translateToString(false);
      segments.push({ row: currentRow, text, length: text.length });
      mergedText += text;

      const nextLine = active.getLine(currentRow + 1);
      if (!nextLine?.isWrapped) {
        break;
      }
      currentRow += 1;
    }

    const searchableText = preferences.caseSensitive ? mergedText : normalizeSearchTerm(mergedText);

    if (regex) {
      regex.lastIndex = 0;
      for (const match of searchableText.matchAll(regex)) {
        const matchIndex = match.index ?? -1;
        const matchText = match[0] ?? "";
        if (matchIndex < 0 || !matchText) {
          continue;
        }

        if (preferences.wholeWord && !matchesWholeWord(mergedText, matchIndex, matchText.length)) {
          continue;
        }

        let offset = matchIndex;
        for (const segment of segments) {
          if (offset < segment.length) {
            matches.push({ row: segment.row, col: offset });
            break;
          }
          offset -= segment.length;
        }
      }
    } else {
      let searchFrom = 0;
      while (searchFrom <= searchableText.length - normalizedQuery.length) {
        const matchIndex = searchableText.indexOf(normalizedQuery, searchFrom);
        if (matchIndex === -1) {
          break;
        }

        if (
          preferences.wholeWord &&
          !matchesWholeWord(mergedText, matchIndex, normalizedQuery.length)
        ) {
          searchFrom = matchIndex + Math.max(1, normalizedQuery.length);
          continue;
        }

        let offset = matchIndex;
        for (const segment of segments) {
          if (offset < segment.length) {
            matches.push({ row: segment.row, col: offset });
            break;
          }
          offset -= segment.length;
        }

        searchFrom = matchIndex + Math.max(1, normalizedQuery.length);
      }
    }

    row = currentRow;
  }

  return matches;
}

export function activeSearchMatchIndex(
  term: Terminal,
  matches: SearchMatchPosition[],
): number {
  if (matches.length === 0) {
    return 0;
  }

  const selection = term.getSelection();
  const selectionPosition = term.getSelectionPosition();
  if (!selection || !selectionPosition) {
    return 0;
  }

  const index = matches.findIndex(
    (match) =>
      match.row === selectionPosition.start.y &&
      match.col === selectionPosition.start.x,
  );

  return index >= 0 ? index + 1 : 0;
}
