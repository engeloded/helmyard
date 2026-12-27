import { isMac } from "@/lib/platform";

interface TerminalShortcuts {
  onFind: () => void;
  /** What toggles the full screen, or null where there is none and the keys are the browser's. */
  fullscreen: () => (() => void) | null;
}

/** The terminal's own shortcuts. They work wherever the focus is, and before xterm sees the keys:
 *  Ctrl/Cmd+F, and for the full screen F11 or, where the browser keeps that key for itself,
 *  Ctrl/Cmd+Shift+Enter. A dialog over the terminal has the keys while it is open. */
export function attachTerminalShortcuts({ onFind, fullscreen }: TerminalShortcuts): () => void {
  const onKeyDown = (event: KeyboardEvent) => {
    if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return;
    const mod = isMac() ? event.metaKey : event.ctrlKey;
    const key = event.key.toLowerCase();
    const plain = mod && !event.shiftKey && !event.altKey;
    const isFullscreenKey = key === "f11" || (mod && event.shiftKey && key === "enter");
    const act = plain && key === "f" ? onFind : isFullscreenKey ? fullscreen() : null;
    if (!act) return;
    act();
    event.preventDefault();
    event.stopPropagation();
  };
  window.addEventListener("keydown", onKeyDown, true);
  return () => window.removeEventListener("keydown", onKeyDown, true);
}
