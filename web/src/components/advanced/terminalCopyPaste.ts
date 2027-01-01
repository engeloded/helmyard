import type { Terminal } from "@xterm/xterm";
import { pasteContent, readClipboard, writeClipboardText, type PasteContent } from "@/lib/clipboard";
import { isMac } from "@/lib/platform";
import type { SelectionShape } from "./selectionLayout";
import { attachMouseSelection, isRightPress, watchPointer } from "./terminalSelection";
import { copyableText, describeLines, pasteableText } from "./terminalText";
import { attachTouchSelection, type TouchSelection } from "./terminalTouchSelection";

/** What happened to a copy or a paste, in words for the user. */
export interface TerminalNotice {
  text: string;
  failed?: boolean;
  /** It is still going on: the notice stays until another one takes its place. */
  pending?: boolean;
}

export const COPY_REFUSED: TerminalNotice = {
  text: "The browser did not let this page copy. Allow it to use the clipboard, then try again.",
  failed: true,
};

const NOTHING_TO_PASTE: TerminalNotice = { text: "There is no text or photo on the clipboard.", failed: true };
const NOT_A_PHOTO: TerminalNotice = { text: "Only text and photos can be put in here, not other files.", failed: true };

interface CopyPasteOptions {
  isConnected: () => boolean;
  onNotice: (notice: TerminalNotice) => void;
  /** The browser did not let the page read the clipboard. */
  onPasteRefused: () => void;
  onPhotos: (photos: File[]) => void;
  /** A copy key without a selection: show the text to choose from. */
  onShowText: () => void;
  /** The user selects or has selected: output would change the marked text. */
  onSelecting: (selecting: boolean) => void;
  /** Where a selection made by touch is, or that there is none. */
  onTouchSelection: (shape: SelectionShape | null) => void;
  /** The terminal has the history, which a finger's selection can go into. */
  ownsHistory?: boolean;
  /** The own view: selecting only selects, a paste goes to the daemon, and the right click
   *  opens a menu. Without it, the end of a drag copies and the right click pastes. */
  own?: {
    paste: (text: string) => void;
    onMenu: (at: { x: number; y: number }) => void;
  };
}

export interface TerminalCopyPaste {
  /** Copies the user's selection and ends it. False without one. */
  copySelection: () => boolean;
  /** Ends the user's selection, as any input does. False without one. */
  endSelection: () => boolean;
  /** Whether a button or a finger is down on a selection. */
  isPressed: () => boolean;
  paste: (text: string) => void;
  /** Pastes what is on the clipboard, for a button or a menu click. */
  pasteClipboard: () => Promise<void>;
  /** Selects everything, as the user's own selection. */
  selectAll: () => void;
  /** Around a redraw of the whole terminal, which takes the selection away for a moment. */
  keepSelection: () => () => void;
  /** Takes files that were dropped. */
  dropFiles: (data: DataTransfer) => void;
  /** For the handles and the buttons of a selection made by touch. */
  touch: TouchSelection;
  dispose: () => void;
}

/** The letter key of a shortcut, also where the keyboard types another alphabet. */
function letterOf(event: KeyboardEvent): string {
  const key = event.key.toLowerCase();
  return /^[a-z]$/.test(key) ? key : event.code.replace(/^Key/, "").toLowerCase();
}

function isCopyKey(event: KeyboardEvent): boolean {
  if (event.altKey) return false;
  if (event.key === "Insert") return event.ctrlKey && !event.shiftKey;
  return (isMac() ? event.metaKey : event.ctrlKey) && letterOf(event) === "c";
}

/** The browser's own paste keys. xterm would send some of them on as control characters. */
function isPasteKey(event: KeyboardEvent): boolean {
  if (event.altKey) return false;
  if (event.key === "Insert") return event.shiftKey && !event.ctrlKey;
  return (isMac() ? event.metaKey : event.ctrlKey) && letterOf(event) === "v";
}

export const hasFiles = (data: DataTransfer) => data.types.includes("Files");

/**
 * Copy and paste for a terminal: a selection by mouse or touch, the keys, the right click, and the actions
 * for buttons. All pasted text goes through xterm's paste, which brackets it for programs that
 * ask for that, so a shell does not run it line by line.
 */
export function attachCopyPaste(host: HTMLElement, term: Terminal, options: CopyPasteOptions): TerminalCopyPaste {
  const { isConnected, onNotice, onPasteRefused, onPhotos, onSelecting, onShowText, onTouchSelection, ownsHistory, own } = options;
  let disposed = false;
  let pressed = false;
  // Where the user selected something. The search marks its match as a selection too, which
  // must neither turn Ctrl+C into a copy nor hold the output back.
  let marked: string | null = null;
  let isKept = false;

  const place = () => (term.hasSelection() ? JSON.stringify(term.getSelectionPosition()) : null);
  const settle = () => {
    const isSelecting = pressed || marked !== null;
    if (!isSelecting) touch.forget();
    onSelecting(isSelecting);
  };

  const copy = async (text: string) => {
    const copied = await writeClipboardText(text);
    if (!disposed) onNotice(copied ? { text: `Copied ${describeLines(text)}` } : COPY_REFUSED);
  };

  const endSelection = () => {
    if (marked === null && !(pressed && term.hasSelection())) return false;
    term.clearSelection();
    return true;
  };

  const copySelection = () => {
    if (marked === null) return false;
    const text = copyableText(term.getSelection());
    // Also when the copy fails: the next Ctrl+C must interrupt.
    endSelection();
    void copy(text);
    return true;
  };

  const paste = (text: string) => {
    if (!isConnected()) {
      onNotice({ text: "Nothing was pasted: the terminal is not connected.", failed: true });
      return;
    }
    if (!own) return term.paste(pasteableText(text));
    endSelection();
    own.paste(pasteableText(text));
  };

  const accept = ({ text, photos }: PasteContent, otherwise: TerminalNotice) => {
    if (text) {
      paste(text);
    } else if (photos.length > 0) {
      endSelection();
      onPhotos(photos);
    } else {
      onNotice(otherwise);
    }
  };

  const pasteClipboard = async () => {
    const content = await readClipboard();
    if (disposed) return;
    if (content) accept(content, NOTHING_TO_PASTE);
    else onPasteRefused();
  };

  const handlePaste = (event: ClipboardEvent) => {
    event.preventDefault();
    event.stopPropagation();
    const data = event.clipboardData;
    if (data) accept(pasteContent(data), hasFiles(data) ? NOT_A_PHOTO : NOTHING_TO_PASTE);
  };

  const selectAll = () => {
    term.selectAll();
    marked = place();
    settle();
  };

  const keepSelection = () => {
    const wasMarked = marked !== null;
    isKept = true;
    return () => {
      isKept = false;
      if (!wasMarked) return;
      marked = place();
      settle();
    };
  };

  const dropFiles = (data: DataTransfer) => {
    accept(pasteContent(data), NOT_A_PHOTO);
    term.focus();
  };

  // A right click must not reach xterm: the program behind would get it too, and tmux opens a menu.
  // Nor must a middle click, at which tmux pastes its buffer, one for all its sessions. It is not
  // prevented, so that a browser still pastes its own selection where it does that.
  const handleRightPress = (event: MouseEvent) => {
    if (event.button === 1) {
      event.stopPropagation();
    } else if (isRightPress(event)) {
      event.preventDefault();
      event.stopPropagation();
    }
  };
  const handleContextMenu = (event: MouseEvent) => {
    event.preventDefault();
    event.stopPropagation();
    // A long press with a finger or a pen also opens a context menu.
    if (!pointer.isMouse()) return;
    if (own) return own.onMenu({ x: event.clientX, y: event.clientY });
    term.focus();
    void pasteClipboard();
  };

  term.attachCustomKeyEventHandler((event) => {
    if (isPasteKey(event)) return false;
    const { type } = event;
    if (isCopyKey(event)) {
      const plainCtrlC = !event.shiftKey && !event.metaKey && event.key !== "Insert";
      // Without a selection it is the interrupt key.
      if (plainCtrlC && marked === null) return true;
      event.preventDefault();
      if (type === "keydown" && !event.repeat && !copySelection()) {
        onShowText();
      }
      return false;
    }
    if (event.key === "Escape" && type === "keydown" && endSelection()) {
      event.preventDefault();
      return false;
    }
    return true;
  });

  const press = () => {
    pressed = true;
    settle();
  };
  /** Keeps what was selected, and gives its text. Blank cells count as nothing. */
  const release = (): string => {
    pressed = false;
    const text = copyableText(term.getSelection());
    if (text.trim()) marked = place();
    else term.clearSelection();
    settle();
    return text.trim() && text;
  };

  const pointer = watchPointer(host);
  const detachMouse = attachMouseSelection(host, term, {
    isTouch: pointer.isTouch,
    onPress: () => {
      touch.forget();
      press();
    },
    onRelease: () => {
      const text = release();
      if (text && !own) void copy(text);
    },
  });
  // A finger may still change the selection, so only the Copy button copies.
  const touch = attachTouchSelection(host, term, {
    onPress: press,
    onRelease: release,
    onDismiss: endSelection,
    onShape: onTouchSelection,
  }, { ownsHistory });
  const selectionChange = term.onSelectionChange(() => {
    if (isKept || marked === null || place() === marked) return;
    marked = null;
    settle();
  });

  host.addEventListener("paste", handlePaste, true);
  host.addEventListener("mousedown", handleRightPress, true);
  host.addEventListener("contextmenu", handleContextMenu, true);
  return {
    copySelection,
    endSelection,
    isPressed: () => pressed,
    paste,
    pasteClipboard,
    selectAll,
    keepSelection,
    dropFiles,
    touch,
    dispose: () => {
      disposed = true;
      pointer.dispose();
      detachMouse();
      touch.dispose();
      selectionChange.dispose();
      host.removeEventListener("paste", handlePaste, true);
      host.removeEventListener("mousedown", handleRightPress, true);
      host.removeEventListener("contextmenu", handleContextMenu, true);
    },
  };
}
