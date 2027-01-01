import { isMac } from "@/lib/platform";

interface TerminalShortcuts {
  onFind: () => void;
  /** To the message before or after. False where there is none: the keys are then the program's. */
  onJump?: (direction: -1 | 1) => boolean;
  /** What toggles the full screen, or null where there is none and the keys are the browser's. */
  fullscreen: () => (() => void) | null;
}

/** A text field that is not the terminal's has its own use for Ctrl or Cmd with an arrow. */
const isOtherField = (target: EventTarget | null) =>
  target instanceof HTMLElement && target.matches("input, textarea, [contenteditable='true']") && !target.classList.contains("xterm-helper-textarea");

/** The terminal's own shortcuts. They work wherever the focus is, and before xterm sees the keys:
 *  Ctrl/Cmd+F, Ctrl/Cmd+Up and Down to jump, and for the full screen F11 or, where the browser keeps that key for itself,
 *  Ctrl/Cmd+Shift+Enter. A dialog over the terminal has the keys while it is open. */
export function attachTerminalShortcuts({ onFind, onJump, fullscreen }: TerminalShortcuts): () => void {
  const onKeyDown = (event: KeyboardEvent) => {
    if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return;
    const mod = isMac() ? event.metaKey : event.ctrlKey;
    const key = event.key.toLowerCase();
    const plain = mod && !event.shiftKey && !event.altKey;
    const isFullscreenKey = key === "f11" || (mod && event.shiftKey && key === "enter");
    const direction = plain && key === "arrowup" ? -1 : plain && key === "arrowdown" ? 1 : 0;
    if (direction) {
      if (isOtherField(event.target) || !onJump?.(direction)) return;
      event.preventDefault();
      event.stopPropagation();
      return;
    }
    const act = plain && key === "f" ? onFind : isFullscreenKey ? fullscreen() : null;
    if (!act) return;
    act();
    event.preventDefault();
    event.stopPropagation();
  };
  window.addEventListener("keydown", onKeyDown, true);
  return () => window.removeEventListener("keydown", onKeyDown, true);
}
