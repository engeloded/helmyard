// The own view (own/) has the colours of the page's palette, by day and by night. tmux's view
// stays dark at night and white by day: its palette is that of a console.
import { mayTakeFocus } from "@/lib/workspace/pane";
import { useCallback, useEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import { isMac } from "@/lib/platform";
import { useCoarsePointer } from "@/lib/useCoarsePointer";
import { BayShore } from "@/components/scene/BayShore";
import { ConnectionBanner } from "./ConnectionBanner";
import { MobileTerminalChrome } from "./MobileTerminalChrome";
import { TerminalToolbar } from "./TerminalToolbar";
import type { TerminalNotice } from "./terminalCopyPaste";
import { NoticeTimer, TerminalNoticeBar } from "./TerminalNoticeBar";
import { TerminalSelectionOverlay } from "./TerminalSelectionOverlay";
import { TerminalPasteSheet } from "./TerminalPasteSheet";
import { createPhotoQueue } from "./terminalPhotos";
import { useFileDrop } from "./useFileDrop";
import { OwnTerminalBar } from "./own/OwnTerminalBar";
import { ownSearchColours } from "./own/ownTheme";
import { clearSearchMarks } from "./own/searchMarks";
import { TerminalMenu, type MenuPoint } from "./own/TerminalMenu";
import { JumpBar } from "./own/JumpBar";
import { MessageTicks, NewLines } from "./own/PaneMarks";
import { useJump, useJumpWiring } from "./own/useJump";
import { useTerminalView } from "./own/useTerminalView";
import { PhoneInput } from "./own/PhoneInput";
import { usePhoneKeys, type TerminalAgent } from "./own/usePhoneKeys";
import type { SearchPreferences } from "./terminalSearch";
import { TerminalTextSheet } from "./TerminalTextSheet";
import { LINE_MAYBE_LOST, NOT_SENT, useTerminalConnection } from "./useTerminalConnection";
import { useTerminalFontSize } from "./useTerminalFontSize";
import { downloadText } from "./downloadText";
import type { WebTerminalProps } from "./webTerminalProps";
import "@xterm/xterm/css/xterm.css";

export type { WebTerminalSendBytes } from "./useTerminalConnection";

const DEFAULT_SCROLLBACK = 5000;
const PLAIN_SEARCH: SearchPreferences = { caseSensitive: false, regex: false, wholeWord: false };
const UNKNOWN_AGENT: TerminalAgent = { harness: "shell", working: false, idle: false };

export type { WebTerminalProps };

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
  getViews,
  loadConversation,
  files,
  agent = UNKNOWN_AGENT,
}: WebTerminalProps) {
  // Adapted mode renders on a coarse-pointer (touch) surface, replacing the dense
  // desktop toolbar with the mobile chrome (command + special-keys bars). Composed
  // on useIsMobile (one canonical size predicate).
  const showAdaptedMode = useCoarsePointer();
  const { view, fallBack, askAgain } = useTerminalView({ connectUrl, getViews });
  const isOwn = view === "own";
  const isPhone = isOwn && showAdaptedMode;
  const [menu, setMenu] = useState<(MenuPoint & { hasSelection: boolean }) | null>(null);
  const redrawnRef = useRef<() => void>(() => {});
  const [searchQuery, setSearchQuery] = useState("");
  const [searchResultIndex, setSearchResultIndex] = useState(0);
  const [searchResultCount, setSearchResultCount] = useState(0);
  const [searchError, setSearchError] = useState<string | null>(null);
  const [searchPreferences, setSearchPreferences] = useState<SearchPreferences>(PLAIN_SEARCH);
  const { size: fontSize, adjust: changeFontSize, reset: restoreFontSize } = useTerminalFontSize();
  const terminalRef = useRef<HTMLDivElement>(null);
  const outerRef = useRef<HTMLDivElement>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const searchQueryRef = useRef("");
  const searchPreferencesRef = useRef<SearchPreferences>(PLAIN_SEARCH);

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
      // It throws at once for a pattern that is none, before anything is marked.
      if (isOwn && preferences.regex) new RegExp(query);
      const searchMethod =
        direction === "previous"
          ? searchAddonRef.current.findPrevious.bind(searchAddonRef.current)
          : searchAddonRef.current.findNext.bind(searchAddonRef.current);
      searchMethod(query, {
        incremental,
        caseSensitive: preferences.caseSensitive,
        regex: preferences.regex,
        wholeWord: preferences.wholeWord,
        decorations: isOwn ? ownSearchColours() : undefined,
      });
      setSearchError(null);
      return true;
    } catch (error) {
      const message = error instanceof Error ? error.message : "Invalid search pattern";
      setSearchError(message);
      if (isOwn) searchAddonRef.current.clearDecorations();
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
  const jumps = useJumpWiring();
  const {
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
    isEmpty,
    isOutputPaused,
    isOutputWaiting,
    copyPasteRef,
    touchSelection,
    pausedChunkCount,
    reconnect,
    toggleOutputPause,
  } = useTerminalConnection({
    isSearching: searchQuery.trim() !== "",
    view,
    onOldView: fallBack,
    onViewDoubt: askAgain,
    onMenu: (at) => setMenu({ ...at, hasSelection: Boolean(xtermRef.current?.hasSelection()) }),
    onRedrawn: () => redrawnRef.current(),
    jumps,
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
    onTyped: (data) => {
      // A key of the phone's keyboard, typed into the terminal itself.
      if (!isPhone || data.length !== 1 || !(phoneKeys.isHeld() || data === "\x03" || data === "\x04")) return false;
      phoneKeys.key(data);
      return true;
    },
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

  const jump = useJump({
    wiring: jumps, files, xtermRef, load: loadConversation,
    terminalKey: isOwn && showToolbar ? connectUrl : null,
    loadHistory: (then) => ownRef.current?.loadHistory(then),
    whenDrawn: (then) => ownRef.current?.whenDrawn(then) ?? false, notify: (text) => setNotice({ text }),
  });

  const phoneKeys = usePhoneKeys({ agent, send: (bytes) => sendKeys(bytes), notify: (text) => setNotice({ text }) });

  // The own view looks from the end of the history upwards.
  const firstDirection = isOwn ? "previous" : "next";
  // A redraw took the marks away. The match stays where it was.
  redrawnRef.current = () => {
    const query = searchQuery.trim();
    if (query && !searchError) runSearchWithAddon("previous", query, true, searchPreferences);
  };

  const isInputRefused = notice === NOT_SENT && connectionState.phase !== "connected";

  useFileDrop(outerRef, (data) => copyPasteRef.current?.dropFiles(data));

  useEffect(() => {
    const query = searchQuery.trim();
    if (!searchAddonRef.current) {
      return;
    }
    const clearMarks = () => {
      if (isOwn && xtermRef.current) clearSearchMarks(xtermRef.current, searchAddonRef.current!);
      else searchAddonRef.current!.clearDecorations();
    };
    if (!query) {
      clearMarks();
      setSearchError(null);
      setSearchMatches(0, 0);
      return;
    }
    // The addon does not mark anew by itself when only an option changed.
    if (isOwn) clearMarks();
    if (
      !runSearchWithAddon(firstDirection, query, true, searchPreferences)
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
    // The own view's search stays open, for Enter and Escape.
    if (!isOwn) focusTerminalRef.current();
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
  // All of it, so the history comes first.
  const selectAll = () => ownRef.current?.loadHistory(() => copyPasteRef.current?.selectAll());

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
    if (!xtermRef.current) return;
    downloadText(xtermRef.current);
    focusTerminalRef.current();
  };

  // What both bars take. Each has a little of its own besides.
  const bar = {
    font: { size: fontSize, onAdjust: adjustFontSize, onReset: resetFontSize },
    search: {
      query: searchQuery,
      inputRef: searchInputRef,
      preferences: searchPreferences,
      resultIndex: searchResultIndex,
      resultCount: searchResultCount,
      error: searchError,
      onQuery: setSearchQuery,
      onRun: runSearch,
      onTogglePreference: toggleSearchPreference,
      onOpen: () => ownRef.current?.loadHistory(),
    },
    isConnecting: connectionState.phase === "connecting",
    isOutputPaused,
    isFullscreen,
    onFocusTerminal: () => focusTerminalRef.current(),
    onCopy: copyByButton,
    onPaste: () => {
      focusTerminalRef.current();
      paste();
    },
    onReconnect: reconnect,
    onTogglePause: toggleOutputPause,
    onDownload: downloadTranscript,
    onClear: clearTerminal,
    onToggleFullscreen: toggleFullscreen,
  };

  return (
    <div
      ref={outerRef}
      data-terminal
      className={cn(
        "flex w-full flex-col overflow-hidden rounded-md border",
        view === "tmux" ? "border-border bg-[var(--term)]" : "border-transparent",
        className,
        // Fullscreen overlay: over the page and its tabs, under the dialogs (z-50).
        isFullscreen && "fixed inset-0 z-[45] rounded-none border-0",
        isFullscreen && isOwn && "bg-card p-1.5",
      )}
      data-view={view ?? undefined}
    >
      {/* A touch surface gets MobileTerminalChrome below instead: this toolbar would take
          most of a phone's screen. */}
      {showToolbar && !showAdaptedMode && isOwn ? (
        <OwnTerminalBar
          {...bar}
          lead={jump.isThere ? <JumpBar jump={jump} /> : null}
          notice={isInputRefused ? null : notice}
          onDismissNotice={dismissNotice}
          isOutputWaiting={isOutputWaiting}
          onSelectAll={selectAll}
        />
      ) : showToolbar && !showAdaptedMode && view !== null ? (
        <TerminalToolbar {...bar} pausedChunkCount={pausedChunkCount} />
      ) : null}
      {/* Over the terminal, not above it: a banner that comes and goes would resize the agent. */}
      <div className="relative z-10">
        <div className="pointer-events-none absolute inset-x-0 top-0">
          <ConnectionBanner state={connectionState} isInputRefused={isInputRefused} onReconnect={reconnect} />
          {overlay}
          {/* The own view's bar tells it, where there is one. */}
          {isOwn && showToolbar && !showAdaptedMode ? (
            <NoticeTimer notice={notice} onDone={dismissNotice} />
          ) : (
            <TerminalNoticeBar
              notice={notice}
              isToldElsewhere={isInputRefused}
              isOutputWaiting={isOutputWaiting}
              isTouch={touchSelection !== null}
              onDone={dismissNotice}
            />
          )}
        </div>
      </div>
      {/* On a computer the bar above has it. */}
      {showToolbar && isPhone && jump.isThere ? <JumpBar jump={jump} isPhone /> : null}
      {/* FitAddon measures the host's whole box. Keep the spacing outside that box so xterm's last
          row fits above the bottom edge. */}
      <div
        className={cn(
          "relative flex min-h-0 flex-1 flex-col",
          isOwn ? "terminal-own rounded-xl py-2.5 pl-3.5 pr-1" : "mx-2 my-1",
          isOwn && showAdaptedMode && "rounded-none py-1.5 pl-2",
          isEmpty && connectionState.phase !== "stopped" && "terminal-empty",
        )}
      >
        {/* The selection's handles are placed from the corner of the terminal itself, inside the padding. */}
        <div className="relative flex min-h-0 flex-1 flex-col">
          <div ref={terminalRef} className="terminal-shell min-h-0 flex-1 overflow-hidden" />
          {isOwn ? <MessageTicks at={jump.ticks} /> : null}
          {touchSelection && copyPasteRef.current ? (
            <TerminalSelectionOverlay
              shape={touchSelection}
              selection={copyPasteRef.current.touch}
              onCopy={() => copyPasteRef.current?.copySelection()}
              onSelectAll={isOwn ? () => ownRef.current?.loadHistory(() => copyPasteRef.current?.touch.selectAll()) : undefined}
              onCancel={() => copyPasteRef.current?.endSelection()}
            />
          ) : null}
        </div>
        {isEmpty && connectionState.phase !== "stopped" ? <BayShore /> : null}
        {isOwn && showToolbar && !showAdaptedMode ? <NewLines reading={reading} onEnd={() => xtermRef.current?.scrollToBottom()} /> : null}
      </div>
      {showToolbar && isPhone ? (
        <PhoneInput
          keys={phoneKeys}
          agent={agent}
          draftKey={connectUrl}
          send={sendMessage}
          onReturned={tellLineReturned}
          onPhotos={addPhotos}
          onZoom={changeFontSize}
          cursorKeyMode={() => xtermRef.current?.modes?.applicationCursorKeysMode ?? true}
          reading={reading}
          onEnd={() => xtermRef.current?.scrollToBottom()}
          pageBack={touchBack}
          pageControl={touchControl}
        />
      ) : showToolbar && showAdaptedMode && view === "tmux" ? (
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
      <TerminalMenu
        at={menu}
        hasSelection={menu?.hasSelection ?? false}
        onClose={() => setMenu(null)}
        onClosed={() => focusTerminalRef.current()}
        onCopy={() => copyPasteRef.current?.copySelection()}
        onPaste={paste}
        onSelectAll={selectAll}
      />
      <TerminalPasteSheet open={isPasteOpen} onOpenChange={setIsPasteOpen} onPaste={(text) => copyPasteRef.current?.paste(text)} />
      <TerminalTextSheet open={isTextOpen} onOpenChange={setIsTextOpen} loadText={loadText} onCopied={setNotice} onFocusTerminal={showAdaptedMode ? undefined : () => focusTerminalRef.current()} />
    </div>
  );
}
