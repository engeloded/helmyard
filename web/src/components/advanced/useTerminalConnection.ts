import { useEffect, useRef, useState, type RefObject } from "react";
import { FitAddon } from "@xterm/addon-fit";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { SearchAddon } from "@xterm/addon-search";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { Terminal } from "@xterm/xterm";
import { useTheme } from "@/components/ui/theme-provider";
import { msSinceUse, PAGE_ID } from "@/lib/pageUse";
import { attachCopyPaste, type TerminalCopyPaste, type TerminalNotice } from "./terminalCopyPaste";
import type { SelectionShape } from "./selectionLayout";
import { ESC } from "./terminalKeys";
import { createTerminalLink, type Delivery, type TerminalLink, type TerminalLinkState } from "./terminalLink";
import { findRefusal } from "./terminalRefusal";
import { attachTerminalScroll } from "./terminalScroll";
import { activeSearchMatchIndex, collectSearchMatches, type SearchPreferences } from "./terminalSearch";
import { attachTerminalShortcuts } from "./terminalShortcuts";
import { terminalLook } from "./terminalTheme";
import { currentPalette, onPalette } from "@/lib/palette";
import type { TerminalView } from "./terminalStream";
import { dropAnswers } from "./own/answers";
import { AT_END, type Reading } from "./own/newLines";
import { createOwnConnection, type OwnConnection } from "./own/ownConnection";
import { clearSearchMarks } from "./own/searchMarks";
import { pasteableText } from "./terminalText";
import { KEYS_MAYBE_LOST, LINE_MAYBE_LOST, NOT_SENT } from "./terminalNotices";
import { FALLBACK_FONT_FAMILY, FONT_FAMILY, isFontArriving, loadTerminalFont } from "./terminalFont";
import { onLookChange, ownLook } from "./own/ownTheme";
import { isInView, mayTakeFocus, onPanePlace } from "@/lib/workspace/pane";

/** Encode a string-or-bytes payload to the Uint8Array the PTY WS expects. */
function encodeTerminalBytes(bytes: Uint8Array | string): Uint8Array {
  if (typeof bytes === "string") {
    return new TextEncoder().encode(bytes);
  }
  return bytes;
}

/** A program takes a paste in before the Enter that sends it. */
export const SUBMIT_AFTER_PASTE_MS = 150;

/** A smaller grid is of no use to an agent. Where less fits, the terminal keeps this size and
 *  shows the part around the cursor. With an older server the rows include tmux's status line. */
const MIN_GRID = { cols: 20, rows: 5 };

/** The own view's terminal: it keeps the history, and reads widths and erasing as tmux does. */
const OWN_OPTIONS = {
  allowProposedApi: true,
  scrollOnEraseInDisplay: true,
  overviewRuler: { width: 10 },
  lineHeight: 1.2,
};

/** The bridge address for a viewer of this grid: the attach starts at the viewer's own size. The
 *  time since the last use tells the daemon whether another viewer has a better claim to the
 *  window, as when this page connects again while nobody looks at it. */
function addressFor(connectUrl: string, cols: number, rows: number): string {
  const url = new URL(connectUrl);
  url.searchParams.set("cols", String(cols));
  url.searchParams.set("rows", String(rows));
  url.searchParams.set("viewer", PAGE_ID);
  url.searchParams.set("idle_ms", String(msSinceUse()));
  return url.toString();
}

/** Ends whatever sequence the last connection was cut off in, then resets the terminal. */
const START_AFRESH = "\x18\x1bc";

/** What xterm sends by itself: mouse reports, changes of the focus, and answers to programs. */
// eslint-disable-next-line no-control-regex
const NOT_TYPED = /^\x1b(?:\[(?:[<M?>]|[IO]$)|[\]P].)/;

/** How much output may wait for a selection to end. Beyond it the selection is given up. */
const SELECTION_BACKLOG_BYTES = 4 * 1024 * 1024;

export { LINE_MAYBE_LOST, NOT_SENT };

/** Sends keys to the terminal as they are. It is not for pasted text: term.paste brackets that,
 *  and a program then does not act on Ctrl-b or Esc. */
export type WebTerminalSendBytes = (bytes: Uint8Array | string) => void;

/** Sends a line and Enter. False if it was not sent. */
export type SendLine = (line: string, delivery: Delivery) => boolean;

type TerminalChunk = string | Uint8Array;

interface TerminalConnectionOptions {
  /** A search is under way in the own view. */
  isSearching: boolean;
  /** Which view to show, or null while the daemon has not said which it can give. */
  view: TerminalView | null;
  /** What came was not the own view: the daemon has only tmux's. */
  onOldView: () => void;
  /** A right click in the own view. */
  onMenu: (at: { x: number; y: number }) => void;
  /** The own view has drawn all of the terminal anew. */
  onRedrawn: () => void;
  terminalRef: RefObject<HTMLDivElement | null>;
  connectUrl: string;
  subprotocols?: string[];
  welcomeMessage?: string;
  /** Asks the daemon whether it would admit a connection. Rejects with its APIError if not. */
  checkTerminal: () => Promise<void>;
  /** The daemon has no terminal to show, or none any more. */
  onNoTerminal: () => void;
  /** Whether the terminal takes the focus. On a touch screen that would open the keyboard. */
  takesFocus: boolean;
  fontSize: number;
  scrollback: number;
  /** The browser did not let the page read the clipboard for a paste. */
  onPasteRefused: () => void;
  onPhotos: (photos: File[]) => void;
  /** What was typed into the terminal. True if it was taken, and is not to be sent as it is. */
  onTyped?: (data: string) => boolean;
  onShowText: () => void;
  onNotice: (notice: TerminalNotice) => void;
  onMaximizeToggle?: () => void;
  /** Null in the touch layout, which has no full screen. */
  toggleFullscreenRef: RefObject<(() => void) | null>;
  search: {
    queryRef: RefObject<string>;
    preferencesRef: RefObject<SearchPreferences>;
    inputRef: RefObject<HTMLInputElement | null>;
    /** The place of the selected match, from 1 on, and how many there are. */
    onMatches: (index: number, count: number) => void;
  };
}

/** useTerminalConnection owns the xterm instance and its connection: it opens both for a URL,
 *  carries bytes and sizes between them, and holds back output while it is paused. The xterm
 *  outlives a lost connection, so the last screen stays readable until the next one draws. */
export function useTerminalConnection({
  isSearching,
  view,
  onOldView,
  onMenu,
  onRedrawn,
  terminalRef,
  connectUrl,
  subprotocols,
  welcomeMessage,
  checkTerminal,
  onNoTerminal,
  takesFocus,
  fontSize,
  scrollback,
  onPasteRefused,
  onPhotos,
  onTyped,
  onShowText,
  onNotice,
  onMaximizeToggle,
  toggleFullscreenRef,
  search,
}: TerminalConnectionOptions) {
  const [connectionState, setConnectionState] = useState<TerminalLinkState>({ phase: "connecting" });
  const [isOutputPaused, setIsOutputPaused] = useState(false);
  const [pausedChunkCount, setPausedChunkCount] = useState(0);
  const xtermRef = useRef<Terminal | null>(null);
  // sendResizeRef fits the terminal and sends its new cols/rows to the PTY. A bare
  // fit() resizes only the xterm, and tmux would keep drawing for the old size.
  const sendResizeRef = useRef<() => void>(() => {});
  const linkRef = useRef<TerminalLink | null>(null);
  const searchAddonRef = useRef<SearchAddon | null>(null);
  const checkTerminalRef = useRef(checkTerminal);
  const onNoTerminalRef = useRef(onNoTerminal);
  const takesFocusRef = useRef(takesFocus);
  const focusTerminalRef = useRef<() => void>(() => {});
  const refreshSearchSummaryRef = useRef<() => void>(() => {});
  const isOutputPausedRef = useRef(false);
  // Appended to in place: a copy for each chunk would grow with all that is held already.
  const heldOutputRef = useRef<{ chunks: TerminalChunk[]; size: number }>({ chunks: [], size: 0 });
  // While the user selects, and until the selection is gone, output waits: it would put
  // other text under the marked cells, and then that text would be copied.
  const isSelectingRef = useRef(false);
  const [isSelecting, setIsSelecting] = useState(false);
  const [touchSelection, setTouchSelection] = useState<SelectionShape | null>(null);
  const copyPasteRef = useRef<TerminalCopyPaste | null>(null);
  const onPasteRefusedRef = useRef(onPasteRefused);
  const onPhotosRef = useRef(onPhotos);
  const onTypedRef = useRef(onTyped);
  // Counts the times that the connection was not there.
  const gapsRef = useRef(0);
  const onShowTextRef = useRef(onShowText);
  const onNoticeRef = useRef(onNotice);
  const ownRef = useRef<OwnConnection | null>(null);
  const [reading, setReading] = useState<Reading>(AT_END);
  const onOldViewRef = useRef(onOldView);
  const onMenuRef = useRef(onMenu);
  const onRedrawnRef = useRef(onRedrawn);

  const dropHeldOutput = () => {
    heldOutputRef.current = { chunks: [], size: 0 };
    setPausedChunkCount(0);
  };

  const send = (bytes: Uint8Array | string) => {
    if (!linkRef.current?.sendInput(encodeTerminalBytes(bytes), true)) {
      onNoticeRef.current(NOT_SENT);
      return;
    }
    // These bytes bypass xterm's own input path, which returns a scrolled-up viewport to the
    // prompt on every keystroke.
    xtermRef.current?.scrollToBottom();
  };

  /** Sends the keys of the touch screen's own controls. Like any input they end a selection, and
   *  an Escape that did so has done its work. */
  const sendKeys: WebTerminalSendBytes = (bytes) => {
    const ended = copyPasteRef.current?.endSelection() ?? false;
    if (!ended || bytes !== ESC) send(bytes);
  };

  const sendLine: SendLine = (line, delivery) => {
    copyPasteRef.current?.endSelection();
    const sent = linkRef.current?.sendConfirmed(encodeTerminalBytes(`${line}\r`), delivery);
    if (!sent) onNoticeRef.current(NOT_SENT);
    else xtermRef.current?.scrollToBottom();
    return Boolean(sent);
  };

  /** Sends a message and Enter, in the own view. Several lines go as one paste, so that their
   *  ends send nothing early. */
  const sendMessage: SendLine = (message, delivery) => {
    if (!message.includes("\n")) return sendLine(message, delivery);
    copyPasteRef.current?.endSelection();
    const link = linkRef.current;
    if (!link?.isOpen() || !ownRef.current?.paste(pasteableText(message))) {
      onNoticeRef.current(link?.isOpen() ? { text: "That is too much to send at once.", failed: true } : NOT_SENT);
      return false;
    }
    const gaps = gapsRef.current;
    window.setTimeout(() => {
      // Never on another connection: what it would send is not known.
      const isSame = linkRef.current === link && gapsRef.current === gaps;
      if (!isSame || !link.sendConfirmed(encodeTerminalBytes("\r"), delivery)) delivery.onLost();
    }, SUBMIT_AFTER_PASTE_MS);
    xtermRef.current?.scrollToBottom();
    return true;
  };

  /** Writes the output that was held back, once neither the user's pause nor a selection holds it. */
  const releaseOutput = () => {
    if (isOutputPausedRef.current || isSelectingRef.current) return;
    if (ownRef.current) return ownRef.current.release();
    const { chunks } = heldOutputRef.current;
    if (chunks.length === 0) return;
    dropHeldOutput();
    for (const chunk of chunks) xtermRef.current?.write(chunk);
    refreshSearchSummaryRef.current();
  };

  // A new mode recolours the open terminal: a new one would lose its scrollback.
  const isDay = useTheme().mode === "light";
  const isDayRef = useRef(isDay);
  useEffect(() => {
    isDayRef.current = isDay;
    const paint = () => {
      if (!xtermRef.current) return;
      Object.assign(xtermRef.current.options, view === "own" ? ownLook(isSearching) : terminalLook(isDay, currentPalette()));
    };
    paint();
    // The own view reads the page's tokens, which are in place when the page's mode and palette are.
    if (view === "own") return onLookChange(paint);
    return onPalette(paint);
  }, [isDay, view, isSearching]);

  useEffect(() => {
    isOutputPausedRef.current = isOutputPaused;
  }, [isOutputPaused]);

  useEffect(() => {
    checkTerminalRef.current = checkTerminal;
    onNoTerminalRef.current = onNoTerminal;
    takesFocusRef.current = takesFocus;
    onPasteRefusedRef.current = onPasteRefused;
    onPhotosRef.current = onPhotos;
    onTypedRef.current = onTyped;
    onShowTextRef.current = onShowText;
    onNoticeRef.current = onNotice;
    onOldViewRef.current = onOldView;
    onMenuRef.current = onMenu;
    onRedrawnRef.current = onRedrawn;
  }, [checkTerminal, onNoTerminal, takesFocus, onPasteRefused, onPhotos, onTyped, onShowText, onNotice, onOldView, onMenu, onRedrawn]);

  useEffect(() => {
    if (!terminalRef.current || view === null) return;
    const isOwn = view === "own";
    const host = terminalRef.current;

    // The cells take their size from the font, so no grid counts before it has loaded or failed.
    const font = `${fontSize}px ${FONT_FAMILY}`;
    let fontSettled = document.fonts.check(font) && !isFontArriving();

    const fitAddon = new FitAddon();
    const searchAddon = new SearchAddon(isOwn ? { highlightLimit: 5000 } : undefined);
    const webLinksAddon = new WebLinksAddon((event, uri) => {
      event.preventDefault();
      window.open(uri, "_blank", "noopener,noreferrer");
    });
    const term = new Terminal({
      ...(isOwn ? { ...ownLook(), ...OWN_OPTIONS } : terminalLook(isDayRef.current, currentPalette())),
      fontFamily: fontSettled ? FONT_FAMILY : FALLBACK_FONT_FAMILY,
      fontSize,
      cursorBlink: true,
      // Selects while a program tracks the mouse, on a Mac: see terminalSelection.ts.
      macOptionClickForcesSelection: true,
      scrollback,
    });

    term.loadAddon(fitAddon);
    term.loadAddon(searchAddon);
    term.loadAddon(webLinksAddon);
    if (isOwn) {
      term.loadAddon(new Unicode11Addon());
      term.unicode.activeVersion = "11";
    }
    const undropAnswers = isOwn ? dropAnswers(term) : undefined;
    const matches = isOwn ? searchAddon.onDidChangeResults(({ resultIndex, resultCount }) => search.onMatches(resultIndex + 1, resultCount)) : undefined;
    term.open(terminalRef.current);
    if (takesFocusRef.current && mayTakeFocus()) term.focus();
    searchAddonRef.current = searchAddon;

    // xterm textarea hardening (xtermjs #2403): the hidden IME <textarea> xterm
    // attaches is the broken path on Android soft keyboards (predictive text /
    // autocap mangle keystrokes). Best-effort suppress those hints as a SECONDARY
    // fallback — the command-input bar + direct-WS sendBytes are the primary
    // reliable path. The textarea is exposed once attached; if xterm changes its
    // DOM this no-ops cleanly.
    const hardenXtermTextarea = () => {
      const textarea = terminalRef.current?.querySelector<HTMLTextAreaElement>(
        ".xterm-helper-textarea",
      );
      if (!textarea) {
        return false;
      }
      textarea.setAttribute("autocomplete", "off");
      textarea.setAttribute("autocapitalize", "off");
      textarea.setAttribute("autocorrect", "off");
      textarea.setAttribute("spellcheck", "false");
      return true;
    };
    if (!hardenXtermTextarea()) {
      // xterm attaches the textarea lazily on first focus; retry once next frame.
      window.requestAnimationFrame(() => {
        if (!didUnmount) hardenXtermTextarea();
      });
    }

    let didUnmount = false;
    const focusTerminal = () => {
      term.focus();
    };

    const refreshSearchSummary = () => {
      // The own view's search counts by itself.
      if (isOwn) return;
      const query = search.queryRef.current.trim();
      if (!query) {
        search.onMatches(0, 0);
        return;
      }
      const matches = collectSearchMatches(term, query, search.preferencesRef.current);
      search.onMatches(activeSearchMatchIndex(term, matches), matches.length);
    };

    void import("@xterm/addon-webgl")
      .then(({ WebglAddon }) => {
        if (didUnmount) {
          return;
        }
        try {
          const webgl = new WebglAddon();
          // A browser takes the oldest ones back when many terminals are open, and an empty screen would stay.
          webgl.onContextLoss(() => webgl.dispose());
          term.loadAddon(webgl);
          // Its cells are whole pixels wide, so another number of them fits than was measured before.
          sendResizeRef.current();
        } catch (error) {
          console.debug("Terminal WebGL renderer unavailable; continuing with default renderer.", error);
        }
      })
      .catch((error) => {
        console.debug("Terminal WebGL addon failed to load; continuing with default renderer.", error);
      });

    const writeIncomingChunk = (chunk: TerminalChunk) => {
      if (isOutputPausedRef.current || isSelectingRef.current) {
        const held = heldOutputRef.current;
        held.chunks.push(chunk);
        held.size += chunk.length;
        setPausedChunkCount(held.chunks.length);
        if (!isOutputPausedRef.current && held.size > SELECTION_BACKLOG_BYTES) copyPaste.endSelection();
        return;
      }
      // xterm already follows output while the viewport is at the bottom. Scrolling
      // here too would pull a reader who scrolled up back down on every chunk, and
      // tmux sends one for each status-line clock refresh.
      term.write(chunk);
      refreshSearchSummary();
    };

    focusTerminalRef.current = focusTerminal;
    refreshSearchSummaryRef.current = refreshSearchSummary;

    const copyPaste = attachCopyPaste(terminalRef.current, term, {
      isConnected: () => link.isOpen(),
      onPasteRefused: () => onPasteRefusedRef.current(),
      onPhotos: (photos) => onPhotosRef.current(photos),
      onShowText: () => onShowTextRef.current(),
      onNotice: (notice) => onNoticeRef.current(notice),
      onSelecting: (selecting) => {
        isSelectingRef.current = selecting;
        setIsSelecting(selecting);
        releaseOutput();
      },
      onTouchSelection: setTouchSelection,
      ownsHistory: isOwn,
      own: isOwn
        ? {
            paste: (text) => {
              if (!ownRef.current?.paste(text)) onNoticeRef.current({ text: "That is too much to paste at once.", failed: true });
              else term.scrollToBottom();
            },
            onMenu: (at) => onMenuRef.current(at),
          }
        : undefined,
    });
    copyPasteRef.current = copyPaste;
    // After the selection, which takes a finger that selects away from it.
    const detachScroll = attachTerminalScroll(terminalRef.current, term, { ownsHistory: isOwn });

    const detachShortcuts = attachTerminalShortcuts({
      onFind: () => {
        search.inputRef.current?.focus();
        search.inputRef.current?.select();
      },
      fullscreen: () => {
        const toggle = toggleFullscreenRef.current;
        return toggle && (() => {
          toggle();
          onMaximizeToggle?.();
        });
      },
    });

    if (welcomeMessage) {
      term.write(welcomeMessage.replace(/\r?\n/g, "\r\n"));
      refreshSearchSummary();
    }

    // tmux repaints the whole client on every resize, even to the same size, and
    // output repainted in place never reaches xterm's scrollback. Refits fire on
    // every layout change, so only a changed size is sent, except by claimSize. The window
    // follows a changed size, which comes of something the user did.
    // A page that is not on screen, or a pane in a tab that is not, keeps out: a size it sent would become the window's.
    let sentSize = "";
    let connectStarted = false;
    let isClaimDue = false;
    /** Scrolls a terminal that is larger than its host to its last rows, or less far where the
     *  cursor would leave the view. Only the screen's own overflow counts: after the grid shrinks,
     *  xterm can leave its hidden textarea where the cursor was, below the screen. */
    const showCursor = () => {
      const host = terminalRef.current;
      const screen = host?.querySelector(".xterm-screen");
      if (!host || !screen) return;
      const cursorTop = (screen.clientHeight / term.rows) * term.buffer.active.cursorY;
      host.scrollTop = Math.min(cursorTop, Math.max(screen.clientHeight - host.clientHeight, 0));
    };
    term.onCursorMove(showCursor);
    // A new grid has its height only once it is drawn, and the cursor need not move after that.
    term.onRender(showCursor);
    /** Fits the terminal to its host and tells tmux. The first grid measured starts the connection. */
    // What the host has room for. In tmux's view the terminal has that size; in the own view it
    // has the size of the snapshot, which another viewer may have given the window.
    let wanted = { cols: term.cols, rows: term.rows };
    const grid = () => (isOwn ? wanted : { cols: term.cols, rows: term.rows });
    const gridName = () => `${grid().cols}x${grid().rows}`;
    const sendResize = () => {
      const room = !isInView() || !fontSettled ? undefined : fitAddon.proposeDimensions();
      // Without a layout the grid is NaN.
      if (!room || Number.isNaN(room.cols) || Number.isNaN(room.rows)) return;
      wanted = { cols: Math.max(room.cols, MIN_GRID.cols), rows: Math.max(room.rows, MIN_GRID.rows) };
      // Until the first snapshot the own view's terminal has the wanted size too.
      if (isOwn) {
        if (!connectStarted) term.resize(wanted.cols, wanted.rows);
      } else if (room.cols < MIN_GRID.cols || room.rows < MIN_GRID.rows) {
        term.resize(wanted.cols, wanted.rows);
      } else {
        fitAddon.fit();
      }
      showCursor();
      const size = gridName();
      if (!connectStarted) {
        connectStarted = true;
        link.connect();
      } else if (isClaimDue || size !== sentSize) {
        sendSize(true);
      }
    };
    const sendSize = (claim: boolean) => {
      if (!link.sendControl({ type: "resize", ...grid(), claim })) return;
      sentSize = gridName();
      isClaimDue = false;
    };
    sendResizeRef.current = sendResize;

    // Set when a connection opens: the screen of the one before stays until there is a new one.
    let startsAfresh = false;
    let hasShownTerminal = false;
    const onOpen = () => {
      startsAfresh = hasShownTerminal;
      // The layout may have changed since the attach, or the user come back.
      if (isClaimDue || sentSize !== gridName()) sendSize(isClaimDue);
    };
    let restoreSelection: (() => void) | undefined;
    const onState = (state: TerminalLinkState) => {
      if (state.phase !== "connected") gapsRef.current++;
      setConnectionState(state);
    };
    const own = isOwn
      ? createOwnConnection({
          term,
          connectUrl,
          subprotocols,
          size: () => {
            sentSize = gridName();
            isClaimDue = false;
            return wanted;
          },
          findRefusal: () => findRefusal(checkTerminalRef.current),
          onState,
          onOpen,
          onRefused: ({ noTerminal }) => {
            if (noTerminal) onNoTerminalRef.current();
          },
          onInputLost: () => onNoticeRef.current(KEYS_MAYBE_LOST),
          onOldView: () => onOldViewRef.current(),
          isHeld: () => isOutputPausedRef.current || isSelectingRef.current,
          isFrozen: () => isOutputPausedRef.current || copyPaste.isPressed(),
          onHeld: setPausedChunkCount,
          onReplacing: () => {
            // While their rows are there: xterm cannot take away the marks of rows that are gone.
            clearSearchMarks(term, searchAddon);
            restoreSelection = copyPaste.keepSelection();
          },
          onReplaced: () => {
            restoreSelection?.();
            showCursor();
            onRedrawnRef.current();
          },
          onReading: setReading,
        })
      : null;
    ownRef.current = own;
    const link = own?.link ?? createTerminalLink({
      openSocket: () => {
        sentSize = gridName();
        isClaimDue = false;
        // The token rides as the second subprotocol: a browser cannot set a header here.
        return new WebSocket(addressFor(connectUrl, term.cols, term.rows), subprotocols);
      },
      findRefusal: () => findRefusal(checkTerminalRef.current),
      onState,
      onOpen,
      onOutput: (output) => {
        if (startsAfresh) {
          startsAfresh = false;
          dropHeldOutput();
          writeIncomingChunk(START_AFRESH);
        }
        hasShownTerminal = true;
        writeIncomingChunk(output);
      },
      onRefused: ({ noTerminal }) => {
        if (noTerminal) onNoTerminalRef.current();
      },
      onInputLost: () => onNoticeRef.current(KEYS_MAYBE_LOST),
    });
    linkRef.current = link;
    // Also while the font loads, before there is a connection.
    setConnectionState({ phase: "connecting" });

    term.onData((data) => {
      const typed = !NOT_TYPED.test(data);
      if (typed && onTypedRef.current?.(data)) return;
      if (!link.sendInput(encodeTerminalBytes(data), typed) && typed) onNoticeRef.current(NOT_SENT);
    });
    // Mouse reports of the old encoding, which are bytes and no text.
    if (isOwn) term.onBinary((data) => link.sendInput(Uint8Array.from(data, (char) => char.charCodeAt(0)), false));
    // Who scrolls or clicks in a terminal that has another viewer's size uses this one now.
    const claimOnUse = () => {
      if (term.cols !== wanted.cols || term.rows !== wanted.rows) claimSize();
    };
    if (isOwn) {
      host.addEventListener("wheel", claimOnUse, { passive: true, capture: true });
      host.addEventListener("pointerdown", claimOnUse, true);
    }

    xtermRef.current = term;
    // For the E2E tests and the browser's console: the terminal, and the sender of its touch keys.
    (window as unknown as { __helmyardXterm?: typeof term }).__helmyardXterm = term;
    (window as unknown as { __helmyardSendBytes?: WebTerminalSendBytes }).__helmyardSendBytes =
      sendKeys;

    sendResize();
    let resizeFrame: number | null = null;
    const scheduleResize = () => {
      if (resizeFrame !== null) return;
      resizeFrame = window.requestAnimationFrame(() => {
        resizeFrame = null;
        sendResize();
      });
    };
    const resizeObserver = new ResizeObserver(scheduleResize);
    resizeObserver.observe(terminalRef.current);
    // tmux sizes the window for the viewer used last. The one the user comes back to
    // sends its size again, which takes the window back from the other viewers.
    const claimSize = () => {
      isClaimDue = true;
      scheduleResize();
    };
    const onReturn = () => (mayTakeFocus() ? claimSize() : scheduleResize());
    // A pane that comes on the screen has the size of its place there, which may have changed.
    let wasInView = isInView();
    const stopHearingPlace = onPanePlace(() => {
      const isBack = isInView() && !wasInView;
      wasInView = isInView();
      if (isBack) onReturn();
    });
    window.addEventListener("focus", claimSize);
    document.addEventListener("visibilitychange", onReturn);
    if (!fontSettled) {
      void loadTerminalFont(font).then((fontFamily) => {
        if (didUnmount) return;
        term.options.fontFamily = fontFamily;
        fontSettled = true;
        sendResize();
      });
    }

    return () => {
      didUnmount = true;
      if (own) own.dispose();
      else link.dispose();
      linkRef.current = null;
      ownRef.current = null;
      host.removeEventListener("wheel", claimOnUse, true);
      host.removeEventListener("pointerdown", claimOnUse, true);
      undropAnswers?.();
      matches?.dispose();
      setReading(AT_END);
      resizeObserver.disconnect();
      if (resizeFrame !== null) window.cancelAnimationFrame(resizeFrame);
      window.removeEventListener("focus", claimSize);
      document.removeEventListener("visibilitychange", onReturn);
      stopHearingPlace();
      detachScroll();
      copyPaste.dispose();
      copyPasteRef.current = null;
      isSelectingRef.current = false;
      setIsSelecting(false);
      setTouchSelection(null);
      dropHeldOutput();
      detachShortcuts();
      term.dispose();
      delete (window as unknown as { __helmyardXterm?: unknown }).__helmyardXterm;
      delete (window as unknown as { __helmyardSendBytes?: unknown }).__helmyardSendBytes;
    };
  }, [
    welcomeMessage,
    connectUrl,
    subprotocols,
    scrollback,
    view,
  ]);

  useEffect(() => {
    if (isOutputPaused) {
      return;
    }
    if (heldOutputRef.current.chunks.length === 0) {
      return;
    }
    releaseOutput();
    xtermRef.current?.scrollToBottom();
  }, [isOutputPaused]);

  const reconnect = () => {
    linkRef.current?.reconnect();
    if (takesFocusRef.current && mayTakeFocus()) focusTerminalRef.current();
  };

  const toggleOutputPause = () => {
    setIsOutputPaused((paused) => !paused);
    focusTerminalRef.current();
  };

  return {
    ownRef,
    reading,
    xtermRef,
    searchAddonRef,
    sendResizeRef,
    sendKeys,
    sendLine,
    sendMessage,
    focusTerminalRef,
    refreshSearchSummaryRef,
    connectionState,
    isOutputPaused,
    isOutputWaiting: isSelecting && !isOutputPaused && pausedChunkCount > 0,
    copyPasteRef,
    touchSelection,
    pausedChunkCount,
    reconnect,
    toggleOutputPause,
  };
}
