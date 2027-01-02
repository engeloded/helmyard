import { hearShortcuts, type Hearing } from "@/lib/keys/hear";
interface TerminalShortcuts {
  onFind: () => void;
  /** To the messages before and after. */
  jumps?: {
    /** Whether there is any to go to: without one the keys are the program's. */
    canGo: () => boolean;
    go: (direction: -1 | 1) => void;
  };
  /** What toggles the full screen, or null where there is none and the keys are the browser's. */
  fullscreen: () => (() => void) | null;
}

/** A text field that is not the terminal's has its own use for Ctrl or Cmd with an arrow. */
const isOtherField = (target: Element | null) =>
  target !== null && target.matches("input, textarea, [contenteditable='true']") && !target.classList.contains("xterm-helper-textarea");

/** The terminal's own shortcuts. They work wherever the focus is, and before xterm sees the keys. */
export function attachTerminalShortcuts({ onFind, jumps, fullscreen }: TerminalShortcuts): () => void {
  const jump = (command: "previous message" | "next message", direction: -1 | 1): Hearing => ({
    command,
    act: () => jumps?.go(direction),
    // A held key walks on through the messages.
    repeats: true,
    isIdle: () => !jumps?.canGo(),
    at: (target) => !isOtherField(target),
  });
  return hearShortcuts([
    { command: "find", act: onFind },
    { command: "full screen", act: () => fullscreen()?.(), isIdle: () => fullscreen() === null },
    jump("previous message", -1),
    jump("next message", 1),
  ]);
}
