import { useState } from "react";

export const DEFAULT_TERMINAL_FONT_SIZE = 13;
export const MIN_TERMINAL_FONT_SIZE = 8;
export const MAX_TERMINAL_FONT_SIZE = 32;

const STORAGE_KEY = "sessionbay-terminal-font-size";

const clamp = (size: number) => Math.max(MIN_TERMINAL_FONT_SIZE, Math.min(MAX_TERMINAL_FONT_SIZE, size));

function readSize(): number {
  const stored = Number.parseInt(localStorage.getItem(STORAGE_KEY) ?? "", 10);
  return Number.isNaN(stored) ? DEFAULT_TERMINAL_FONT_SIZE : clamp(stored);
}

/** The terminal's text size, which this device remembers. */
export function useTerminalFontSize() {
  const [size, setSize] = useState(readSize);
  const change = (next: number) => {
    localStorage.setItem(STORAGE_KEY, String(next));
    setSize(next);
  };
  return {
    size,
    adjust: (delta: number) => change(clamp(size + delta)),
    reset: () => change(DEFAULT_TERMINAL_FONT_SIZE),
  };
}
