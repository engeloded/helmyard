/** What a program gets of pasted text. Control characters could end the bracketed paste early
 *  and run the rest, and blanks from web pages that look like a space break commands. */
export function pasteableText(text: string): string {
  return text
    .replace(/\r\n?/g, "\n")
    .replace(/\u00a0/g, " ")
    // eslint-disable-next-line no-control-regex
    .replace(/[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u200b]/g, "");
}

/** What the clipboard gets of terminal text: without the blanks that fill a line to its end. */
export function copyableText(text: string): string {
  return text
    .split(/\r?\n/)
    .map((line) => line.trimEnd())
    .join("\n");
}

export function describeLines(text: string): string {
  const lines = text.split("\n").length;
  return lines === 1 ? "1 line" : `${lines} lines`;
}
