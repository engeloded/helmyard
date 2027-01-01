import { hearShortcuts } from "@/lib/keys/hear";

interface TerminalShortcuts {
  onFind: () => void;
  /** What toggles the full screen, or null where there is none and the keys are the browser's. */
  fullscreen: () => (() => void) | null;
}

/** The terminal's own shortcuts. They work wherever the focus is, and before xterm sees the keys. */
export const attachTerminalShortcuts = ({ onFind, fullscreen }: TerminalShortcuts): (() => void) =>
  hearShortcuts([
    { command: "find", act: onFind },
    { command: "full screen", act: () => fullscreen()?.(), isIdle: () => fullscreen() === null },
  ]);
