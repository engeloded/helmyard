// The terminal stays dark in both themes: its palette is that of a console.
import { mayTakeFocus } from "@/lib/workspace/pane";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { cn } from "@/lib/utils";
import { isMac } from "@/lib/platform";
import { useCoarsePointer } from "@/lib/useCoarsePointer";
import { ConnectionBanner } from "./ConnectionBanner";
import { MobileTerminalChrome } from "./MobileTerminalChrome";
import { TerminalToolbar } from "./TerminalToolbar";
import type { TerminalNotice } from "./terminalCopyPaste";
import { TerminalNoticeBar } from "./TerminalNoticeBar";
import { TerminalSelectionOverlay } from "./TerminalSelectionOverlay";
import { TerminalPasteSheet } from "./TerminalPasteSheet";
import { createPhotoQueue } from "./terminalPhotos";
import { useFileDrop } from "./useFileDrop";
import type { TerminalText } from "@/api/types";
import type { SearchPreferences } from "./terminalSearch";
import { TerminalTextSheet } from "./TerminalTextSheet";
import { LINE_MAYBE_LOST, NOT_SENT, useTerminalConnection } from "./useTerminalConnection";
import { useTerminalFontSize } from "./useTerminalFontSize";
import "@xterm/xterm/css/xterm.css";

export type { WebTerminalSendBytes } from "./useTerminalConnection";

const DEFAULT_SCROLLBACK = 5000;

export interface WebTerminalProps {
  className?: string;
  /** Absolute ws:/wss: URL of the terminal bridge. Required — this component
   *  never fakes a shell (the honest no-terminal state is the consumer's job,
   *  rendered BEFORE this component mounts). */
  connectUrl: string;
  /** Subprotocols to send on the WS handshake: the daemon's terminal speaks "terminal". */
  subprotocols?: string[];
  /** Optional welcome banner written once on mount (CRLF-terminated). */
  welcomeMessage?: string;
  /** Asks the daemon whether it would admit a connection. Rejects with its APIError if not. */
  checkTerminal: () => Promise<void>;
  /** Called each time the daemon says that it has no terminal for this session. */
  onNoTerminal: () => void;
  /** Show the toolbar (search, font zoom, pause, download, clear, reconnect). */
  showToolbar?: boolean;
  /** xterm scrollback line count. Defaults to 5000. */
  scrollback?: number;
  /** Reads the terminal's text with its scrollback, for the view to select and copy from. */
  loadText: () => Promise<TerminalText>;
  /** Gives the session one photo. It must reach that session also after the user left its page. */
  sendPhoto: (photo: Blob) => Promise<void>;
  /** Tells how photos ended after this terminal has gone from the page. */
  onLateNotice: (notice: TerminalNotice) => void;
  /** Called when the maximize toggle fires (Ctrl+Shift+Enter). The consumer
   *  owns the layout flip; this component just reports the intent. */
  onMaximizeToggle?: () => void;
  /** The page's own controls among the keys of a touch screen. */
  touchBack?: ReactNode;
  touchControl?: ReactNode;
  /** What the page says over the terminal, without a change of its size. */
  overlay?: ReactNode;
}

export function WebTerminal({
  className,
  connectUrl,
  subprotocols,
  welcomeMessage,
  checkTerminal,
  onNoTerminal,
  showToolbar = true,
  scrollback = DEFAULT_SCROLLBACK,
  loadText,
  sendPhoto,
  onLateNotice,
  onMaximizeToggle,
  touchBack,
  touchControl,
  overlay,
}: WebTerminalProps) {
  const [searchQuery, setSearchQuery] = useState("");
  const [searchResultIndex, setSearchResultIndex] = useState(0);
  const [searchResultCount, setSearchResultCount] = useState(0);
  const [searchError, setSearchError] = useState<string | null>(null);
  const [searchPreferences, setSearchPreferences] = useState<SearchPreferences>({
    caseSensitive: false,
    regex: false,
    wholeWord: false,
  });
  const { size: fontSize, adjust: changeFontSize, reset: restoreFontSize } = useTerminalFontSize();
  const terminalRef = useRef<HTMLDivElement>(null);
  const outerRef = useRef<HTMLDivElement>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const searchQueryRef = useRef("");
  const searchPreferencesRef = useRef<SearchPreferences>({
    caseSensitive: false,
    regex: false,
    wholeWord: false,
  });
  // Adapted mode renders on a coarse-pointer (touch) surface, replacing the dense
  // desktop toolbar with the mobile chrome (command + special-keys bars). Composed
  // on useIsMobile (one canonical size predicate).
  const showAdaptedMode = useCoarsePointer();

  const runSearchWithAddon = (
    direction: "next" | "previous",
    query: string,
    incremental: boolean,
    preferences: SearchPreferences,
  ) => {
    if (!searchAddonRef.current) {
      return false;
    }

    try {
      const searchMethod =
        direction === "previous"
          ? searchAddonRef.current.findPrevious.bind(searchAddonRef.current)
          : searchAddonRef.current.findNext.bind(searchAddonRef.current);
      searchMethod(query, {
        incremental,
        caseSensitive: preferences.caseSensitive,
        regex: preferences.regex,
        wholeWord: preferences.wholeWord,
      });
      setSearchError(null);
      return true;
    } catch (error) {
      const message = error instanceof Error ? error.message : "Invalid search pattern";
      setSearchError(message);
      setSearchMatches(0, 0);
      return false;
    }
  };

  useEffect(() => {
    searchQueryRef.current = searchQuery;
  }, [searchQuery]);

  useEffect(() => {
    searchPreferencesRef.current = searchPreferences;
  }, [searchPreferences]);

  const [notice, setNotice] = useState<TerminalNotice | null>(null);
  const dismissNotice = useCallback(() => setNotice(null), []);
  const tellLineReturned = useCallback(() => setNotice(LINE_MAYBE_LOST), []);
  const mountedRef = useRef(false);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);
  const [sendPhotos] = useState(createPhotoQueue);
  const addPhotos = (photos: File[]) =>
    void sendPhotos(photos, sendPhoto, (result) => {
      if (mountedRef.current) setNotice(result);
      else if (!result.pending) onLateNotice(result);
    });
  const [isTextOpen, setIsTextOpen] = useState(false);
  const [isPasteOpen, setIsPasteOpen] = useState(false);
  // Filled in below, once the toggles exist: the key listeners are registered only once.
  const toggleFullscreenRef = useRef<(() => void) | null>(null);
  const setSearchMatches = (index: number, count: number) => {
    setSearchResultIndex(index);
    setSearchResultCount(count);
  };
  const {
    xtermRef,
    searchAddonRef,
    sendResizeRef,
    sendKeys,
    sendLine,
    focusTerminalRef,
    refreshSearchSummaryRef,
    connectionState,
    isOutputPaused,
    isOutputWaiting,
    copyPasteRef,
    touchSelection,
    pausedChunkCount,
    reconnect,
    toggleOutputPause,
  } = useTerminalConnection({
    terminalRef,
    connectUrl,
    subprotocols,
    welcomeMessage,
    checkTerminal,
    onNoTerminal,
    takesFocus: !showAdaptedMode,
    fontSize,
    scrollback,
    onPasteRefused: () => {
      if (showAdaptedMode) setIsPasteOpen(true);
      else setNotice({ text: `The browser did not let this page read the clipboard. Press ${isMac() ? "Cmd" : "Ctrl"}+V instead.`, failed: true });
    },
    onPhotos: addPhotos,
    onShowText: () => setIsTextOpen(true),
    onNotice: setNotice,
    onMaximizeToggle,
    toggleFullscreenRef,
    search: {
      queryRef: searchQueryRef,
      preferencesRef: searchPreferencesRef,
      inputRef: searchInputRef,
      onMatches: setSearchMatches,
    },
  });

  const isInputRefused = notice === NOT_SENT && connectionState.phase !== "connected";

  useFileDrop(outerRef, (data) => copyPasteRef.current?.dropFiles(data));

  useEffect(() => {
    const query = searchQuery.trim();
    if (!searchAddonRef.current) {
      return;
    }
    if (!query) {
      searchAddonRef.current.clearDecorations();
      setSearchError(null);
      setSearchMatches(0, 0);
      return;
    }
    if (
      !runSearchWithAddon("next", query, true, searchPreferences)
    ) {
      return;
    }
    refreshSearchSummaryRef.current();
  }, [searchQuery, searchPreferences]);

  // Zooming leaves the host's size alone, so no ResizeObserver reports the new grid.
  useEffect(() => {
    const term = xtermRef.current;
    if (!term) {
      return;
    }
    term.options.fontSize = fontSize;
    sendResizeRef.current();
  }, [fontSize]);

  const runSearch = (direction: "next" | "previous") => {
    const query = searchQuery.trim();
    if (!query || !searchAddonRef.current) {
      return;
    }
    if (!runSearchWithAddon(direction, query, false, searchPreferences)) {
      return;
    }
    refreshSearchSummaryRef.current();
  };

  const toggleSearchPreference = (key: keyof SearchPreferences) => {
    setSearchPreferences((current) => ({
      ...current,
      [key]: !current[key],
    }));
    focusTerminalRef.current();
  };

  // Full screen is a `fixed` overlay and not the browser's own, which reserves F11 in some
  // browsers. An ancestor with a `backdrop-filter` or a `transform` would keep it inside its own
  // box, so the page mounts the terminal outside of such an element. The host's ResizeObserver
  // then fits the terminal and the tmux window.
  const [isFullscreen, setIsFullscreen] = useState(false);
  const toggleFullscreen = () => setIsFullscreen((v) => !v);
  toggleFullscreenRef.current = showAdaptedMode ? null : toggleFullscreen;
  // The touch layout leaves nothing around the terminal that a full screen could cover, and has no
  // button for it. A window that turns into one leaves the full screen.
  if (isFullscreen && showAdaptedMode) setIsFullscreen(false);

  // The click that toggled left the focus on its button; typing belongs to the terminal.
  // On a touch screen that would open the keyboard over the terminal.
  useEffect(() => {
    if (!showAdaptedMode && mayTakeFocus()) focusTerminalRef.current();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isFullscreen]);

  // What is marked, or a view of all the text to choose from.
  const copyByButton = () => {
    if (!copyPasteRef.current?.copySelection()) setIsTextOpen(true);
    else if (!showAdaptedMode) focusTerminalRef.current();
  };
  const paste = () => void copyPasteRef.current?.pasteClipboard();

  const clearTerminal = () => {
    copyPasteRef.current?.endSelection();
    // Guard: a renderer that does not implement clear() (or a not-yet-open
    // terminal) must not throw + break the toolbar — clear is best-effort.
    try {
      xtermRef.current?.clear();
    } catch {
      /* clear unsupported in this state — no-op */
    }
    setSearchMatches(0, 0);
    focusTerminalRef.current?.();
  };

  const adjustFontSize = (delta: number, focusTerminal: boolean) => {
    changeFontSize(delta);
    if (focusTerminal) {
      focusTerminalRef.current();
    }
  };

  const resetFontSize = () => {
    restoreFontSize();
    focusTerminalRef.current();
  };

  const downloadTranscript = () => {
    const term = xtermRef.current;
    if (!term) {
      return;
    }
    const lines: string[] = [];
    for (let i = 0; i < term.buffer.active.length; i += 1) {
      const line = term.buffer.active.getLine(i);
      if (line) {
        lines.push(line.translateToString(true));
      }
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
    focusTerminalRef.current();
  };

  return (
    <div
      ref={outerRef}
      data-terminal
      className={cn(
        "flex w-full flex-col overflow-hidden rounded-md border border-border bg-white dark:border-white/10 dark:bg-[var(--terminal-night)]",
        className,
        // Fullscreen overlay: over the page and its tabs, under the dialogs (z-50).
        isFullscreen && "fixed inset-0 z-[45] rounded-none border-0",
      )}
    >
      {/* A touch surface gets MobileTerminalChrome below instead: this toolbar would take
          most of a phone's screen. */}
      {showToolbar && !showAdaptedMode ? (
        <TerminalToolbar
          font={{ size: fontSize, onAdjust: adjustFontSize, onReset: resetFontSize }}
          search={{
            query: searchQuery,
            inputRef: searchInputRef,
            preferences: searchPreferences,
            resultIndex: searchResultIndex,
            resultCount: searchResultCount,
            error: searchError,
            onQuery: setSearchQuery,
            onRun: runSearch,
            onTogglePreference: toggleSearchPreference,
          }}
          isConnecting={connectionState.phase === "connecting"}
          isOutputPaused={isOutputPaused}
          pausedChunkCount={pausedChunkCount}
          isFullscreen={isFullscreen}
          onFocusTerminal={() => focusTerminalRef.current()}
          onCopy={copyByButton}
          onPaste={() => {
            focusTerminalRef.current();
            paste();
          }}
          onReconnect={reconnect}
          onTogglePause={toggleOutputPause}
          onDownload={downloadTranscript}
          onClear={clearTerminal}
          onToggleFullscreen={toggleFullscreen}
        />
      ) : null}
      {/* Over the terminal, not above it: a banner that comes and goes would resize the agent. */}
      <div className="relative z-10">
        <div className="pointer-events-none absolute inset-x-0 top-0">
          <ConnectionBanner state={connectionState} isInputRefused={isInputRefused} onReconnect={reconnect} />
          {overlay}
          <TerminalNoticeBar
            notice={notice}
            isToldElsewhere={isInputRefused}
            isOutputWaiting={isOutputWaiting}
            isTouch={touchSelection !== null}
            onDone={dismissNotice}
          />
        </div>
      </div>
      {/* FitAddon measures the host's whole box. Keep the spacing outside that box so xterm's last
          row fits above the bottom edge. */}
      <div className="relative mx-2 my-1 flex min-h-0 flex-1 flex-col">
        <div ref={terminalRef} className="terminal-shell min-h-0 flex-1 overflow-hidden" />
        {touchSelection && copyPasteRef.current ? (
          <TerminalSelectionOverlay
            shape={touchSelection}
            selection={copyPasteRef.current.touch}
            onCopy={() => copyPasteRef.current?.copySelection()}
            onCancel={() => copyPasteRef.current?.endSelection()}
          />
        ) : null}
      </div>
      {showToolbar && showAdaptedMode ? (
        <MobileTerminalChrome
          sendBytes={sendKeys}
          sendLine={sendLine}
          draftKey={connectUrl}
          onReturned={tellLineReturned}
          onReconnect={reconnect}
          onCopy={copyByButton}
          onPaste={paste}
          onPhotos={addPhotos}
          onZoom={changeFontSize}
          pageBack={touchBack}
          pageControl={touchControl}
          cursorKeyMode={() => xtermRef.current?.modes?.applicationCursorKeysMode ?? true}
        />
      ) : null}
      <TerminalPasteSheet open={isPasteOpen} onOpenChange={setIsPasteOpen} onPaste={(text) => copyPasteRef.current?.paste(text)} />
      <TerminalTextSheet
        open={isTextOpen}
        onOpenChange={setIsTextOpen}
        loadText={loadText}
        onCopied={setNotice}
        onFocusTerminal={showAdaptedMode ? undefined : () => focusTerminalRef.current()}
      />
    </div>
  );
}
