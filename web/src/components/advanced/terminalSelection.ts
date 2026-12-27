import type { Terminal } from "@xterm/xterm";
import { isMac } from "@/lib/platform";

/** Whether this press is a right click. A Mac also makes one with Ctrl. */
export function isRightPress(event: MouseEvent): boolean {
  return event.button === 2 || (isMac() && event.button === 0 && event.ctrlKey);
}

/** The modifier with which xterm selects although a program tracks the mouse. */
function forced(): MouseEventInit {
  return isMac() ? { altKey: true } : { shiftKey: true };
}

/** Tells what made the last press. Neither the mouse events that a browser makes of a tap nor, in
 *  some browsers, the context menu of a long press say so themselves. */
export function watchPointer(host: HTMLElement): { isTouch: () => boolean; isMouse: () => boolean; dispose: () => void } {
  let pointerType = "mouse";
  const handlePointer = (event: PointerEvent) => {
    pointerType = event.pointerType;
  };
  host.addEventListener("pointerdown", handlePointer, true);
  return {
    isTouch: () => pointerType === "touch",
    isMouse: () => pointerType === "mouse",
    dispose: () => host.removeEventListener("pointerdown", handlePointer, true),
  };
}

interface MouseSelectionHandlers {
  isTouch: () => boolean;
  onPress: () => void;
  /** The button is up again. The terminal may have a selection, or not. */
  onRelease: () => void;
}

/** A press that has not ended yet. */
interface Press {
  from: MouseEvent;
  /** Whether xterm knows of it. Until then it can still become a click for the program. */
  phase: "held-back" | "selecting";
}

/**
 * Lets a plain drag select text while a program tracks the mouse, as tmux and the agents do.
 * xterm would send the drag to the program, so a left press is held back until it is clear
 * what it is: a drag goes to xterm's own selection, a click goes on to the program. A second
 * and third click also select the word and the line. A finger's taps only click
 * here: see terminalTouchSelection.ts. Returns a disposer.
 */
export function attachMouseSelection(host: HTMLElement, term: Terminal, { isTouch, onPress, onRelease }: MouseSelectionHandlers): () => void {
  const tracked = () => term.modes.mouseTrackingMode !== "none";
  let press: Press | null = null;
  let replaying = false;

  const replay = (type: "mousedown" | "mouseup", from: MouseEvent, init?: MouseEventInit) => {
    replaying = true;
    from.target?.dispatchEvent(
      new MouseEvent(type, {
        bubbles: true,
        cancelable: true,
        view: window,
        detail: from.detail,
        button: 0,
        buttons: type === "mousedown" ? 1 : 0,
        clientX: from.clientX,
        clientY: from.clientY,
        shiftKey: from.shiftKey,
        altKey: from.altKey,
        ctrlKey: from.ctrlKey,
        metaKey: from.metaKey,
        ...init,
      }),
    );
    replaying = false;
  };

  /** A shaking hand moves the mouse during a click, but hardly by a whole cell. */
  const isDrag = (from: MouseEvent, to: MouseEvent) => {
    const screen = host.querySelector(".xterm-screen")?.getBoundingClientRect();
    if (!screen) return false;
    return Math.abs(to.clientX - from.clientX) >= screen.width / term.cols || Math.abs(to.clientY - from.clientY) >= screen.height / term.rows;
  };

  const handleDown = (event: MouseEvent) => {
    if (replaying || event.button !== 0 || isRightPress(event)) return;
    if (!(event.target instanceof Element) || !event.target.closest(".xterm-screen")) return;
    if (isTouch()) {
      // xterm would select a word on a double tap.
      if (event.detail < 2) return;
      event.preventDefault();
      event.stopPropagation();
      replay("mousedown", event, { detail: 1 });
      return;
    }
    end();
    onPress();
    press = { from: event, phase: tracked() ? "held-back" : "selecting" };
    document.addEventListener("mouseup", handleUp, true);
    document.addEventListener("mousemove", handleMove, true);
    if (press.phase === "selecting") return;
    event.preventDefault();
    event.stopPropagation();
  };

  const handleMove = (event: MouseEvent) => {
    if (replaying || !press) return;
    if (!(event.buttons & 1)) {
      // The button came up where the page did not see it.
      event.stopPropagation();
      const { phase } = press;
      end();
      if (phase === "selecting") replay("mouseup", event);
      onRelease();
      return;
    }
    if (press.phase === "selecting" || !isDrag(press.from, event)) return;
    // xterm listens to the document from here on, so this move already extends the selection.
    replay("mousedown", press.from, forced());
    press = { ...press, phase: "selecting" };
  };

  const handleUp = (event: MouseEvent) => {
    if (replaying || event.button !== 0 || !press) return;
    const { from, phase } = press;
    end();
    // A drag that came back to where it began selected nothing, so it was a click after all.
    if (phase === "held-back" || (tracked() && !term.hasSelection())) {
      replay("mousedown", from);
      replay("mouseup", from);
      // After the click: what goes to the program clears the selection. The release that is
      // under way ends this one.
      if (from.detail === 2 || from.detail === 3) replay("mousedown", from, forced());
    }
    onRelease();
  };

  // A program that follows the bare mouse would clear the selection at its first move.
  const handleHover = (event: MouseEvent) => {
    if (!event.buttons && tracked() && term.hasSelection()) event.stopPropagation();
  };

  const end = () => {
    press = null;
    document.removeEventListener("mouseup", handleUp, true);
    document.removeEventListener("mousemove", handleMove, true);
  };

  host.addEventListener("mousedown", handleDown, true);
  host.addEventListener("mousemove", handleHover, true);
  return () => {
    end();
    host.removeEventListener("mousedown", handleDown, true);
    host.removeEventListener("mousemove", handleHover, true);
  };
}
