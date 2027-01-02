import type { Terminal } from "@xterm/xterm";

/** Saves what the terminal holds, its scrollback too, as a file. */
export function downloadText(term: Terminal): void {
  const lines: string[] = [];
  for (let i = 0; i < term.buffer.active.length; i += 1) {
    const line = term.buffer.active.getLine(i);
    if (line) lines.push(line.translateToString(true));
  }
  const blob = new Blob([lines.join("\n")], { type: "text/plain;charset=utf-8" });
  const href = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = href;
  anchor.download = `sessionbay-terminal-${new Date().toISOString().replace(/:/g, "-")}.log`;
  document.body.appendChild(anchor);
  anchor.click();
  document.body.removeChild(anchor);
  URL.revokeObjectURL(href);
}
