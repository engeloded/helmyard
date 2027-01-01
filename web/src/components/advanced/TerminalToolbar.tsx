import { useEffect, useRef, useState, type RefObject } from "react";
import {
  CaseSensitive,
  ChevronDown,
  ChevronUp,
  ClipboardPaste,
  Copy,
  Download,
  Eraser,
  Maximize,
  Minimize,
  Pause,
  Play,
  RefreshCw,
  Regex,
  Search,
  WholeWord,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import { usePanePlace } from "@/hooks/usePane";
import { useLabel } from "@/lib/keys/store";
import { isMac } from "@/lib/platform";
import { cn } from "@/lib/utils";
import type { SearchPreferences } from "./terminalSearch";
import { MAX_TERMINAL_FONT_SIZE, MIN_TERMINAL_FONT_SIZE } from "./useTerminalFontSize";
import { Tip } from '@/components/ui/tip';

const TOOL_BUTTON =
  "inline-flex h-8 w-8 items-center justify-center rounded-md border border-border/70 bg-card text-muted-foreground shadow-sm transition hover:bg-accent hover:text-accent-foreground dark:bg-transparent dark:shadow-none dark:hover:text-foreground";

interface FontSizeControlsProps {
  size: number;
  /** A held button repeats, and must keep the focus until it is let go. */
  onAdjust: (delta: number, focusTerminal: boolean) => void;
  onReset: () => void;
}

interface TerminalToolbarProps {
  font: FontSizeControlsProps;
  search: {
    query: string;
    inputRef: RefObject<HTMLInputElement | null>;
    preferences: SearchPreferences;
    resultIndex: number;
    resultCount: number;
    error: string | null;
    onQuery: (query: string) => void;
    onRun: (direction: "next" | "previous") => void;
    onTogglePreference: (key: keyof SearchPreferences) => void;
  };
  isConnecting: boolean;
  isOutputPaused: boolean;
  pausedChunkCount: number;
  isFullscreen: boolean;
  onFocusTerminal: () => void;
  onCopy: () => void;
  onPaste: () => void;
  onReconnect: () => void;
  onTogglePause: () => void;
  onDownload: () => void;
  onClear: () => void;
  onToggleFullscreen: () => void;
}

/** TerminalToolbar is the row of controls above the terminal on a desktop. */
export function TerminalToolbar({
  font,
  search,
  isConnecting,
  isOutputPaused,
  pausedChunkCount,
  isFullscreen,
  onFocusTerminal,
  onCopy,
  onPaste,
  onReconnect,
  onTogglePause,
  onDownload,
  onClear,
  onToggleFullscreen,
}: TerminalToolbarProps) {
  const [isFocused, setIsFocused] = useState(false);
  // With other panes beside it, the keys that enlarge one are not those of the full screen.
  const isBeside = usePanePlace().many;
  const fullscreenLabel = useLabel()(isFullscreen ? "Exit full screen" : "Full screen", "full screen", isBeside ? "enlarge" : undefined);
  const modifier = isMac() ? "Cmd" : "Ctrl";
  const hasActiveSearch = isFocused || search.query.trim().length > 0;
  return (
    // A pane has no height for a second row. What does not fit is reached by scrolling.
    <div className="flex flex-wrap items-center gap-2 border-b border-border/70 bg-background/70 px-3 py-2 dark:border-white/10 dark:bg-black/20 no-scrollbar in-data-pane:flex-nowrap in-data-pane:overflow-x-auto in-data-pane:px-2 in-data-pane:py-1 in-data-pane:*:shrink-0">
      <FontSizeControls {...font} />
      <div className="ml-auto flex flex-wrap items-center gap-1 in-data-pane:flex-nowrap in-data-pane:*:shrink-0">
        {isOutputPaused && pausedChunkCount > 0 ? (
          <span className="rounded border border-warning bg-warning/10 px-2 py-1 text-[11px] text-warning-foreground">
            {pausedChunkCount} buffered
          </span>
        ) : null}
        <div className="inline-flex items-center gap-1 rounded-md border border-border/70 bg-card p-1 shadow-sm dark:border-white/10 dark:bg-black/20 dark:shadow-none">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
            <input
              ref={search.inputRef}
              value={search.query}
              onChange={(event) => search.onQuery(event.target.value)}
              onFocus={() => setIsFocused(true)}
              onBlur={() => setIsFocused(false)}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  search.onRun(event.shiftKey ? "previous" : "next");
                  return;
                }
                if (event.key === "Escape") {
                  event.preventDefault();
                  search.onQuery("");
                  setIsFocused(false);
                  onFocusTerminal();
                }
              }}
              placeholder="Search terminal"
              className="h-8 w-[calc(16ch+4.75rem)] rounded-md border border-input bg-background pl-7 pr-12 text-sm text-foreground outline-none transition placeholder:text-muted-foreground focus:border-ring dark:border-white/10 dark:bg-black/20 dark:focus:border-white/20 in-data-pane:max-md:w-24 in-data-pane:max-md:pr-2 in-data-pane:max-md:focus:w-44 in-data-pane:max-md:focus:pr-12"
            />
            {hasActiveSearch ? (
              <span className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 text-[11px] text-muted-foreground">
                {search.resultCount > 0 ? `${search.resultIndex || 1}/${search.resultCount}` : "0"}
              </span>
            ) : null}
          </div>
          {search.error ? (
            <span
              className="rounded border border-destructive/50 bg-destructive/10 px-2 py-1 text-[11px] text-destructive-text"
              title={search.error}
            >
              Invalid regex
            </span>
          ) : null}
          {hasActiveSearch ? (
            <>
              <Tip label="Case sensitive search">
                <button
                  type="button"
                  aria-label="Toggle case sensitive terminal search"
                  onClick={() => search.onTogglePreference("caseSensitive")}
                  className={cn(
                    "inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition",
                    "hover:bg-accent hover:text-accent-foreground dark:hover:bg-white/5 dark:hover:text-foreground",
                    search.preferences.caseSensitive && "bg-accent text-accent-foreground dark:bg-white/10 dark:text-foreground",
                  )}
                >
                  <CaseSensitive className="h-4 w-4" />
                </button>
              </Tip>
              <Tip label="Whole word search">
                <button
                  type="button"
                  aria-label="Toggle whole word terminal search"
                  onClick={() => search.onTogglePreference("wholeWord")}
                  className={cn(
                    "inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition",
                    "hover:bg-accent hover:text-accent-foreground dark:hover:bg-white/5 dark:hover:text-foreground",
                    search.preferences.wholeWord && "bg-accent text-accent-foreground dark:bg-white/10 dark:text-foreground",
                  )}
                >
                  <WholeWord className="h-4 w-4" />
                </button>
              </Tip>
              <Tip label="Regex search">
                <button
                  type="button"
                  aria-label="Toggle regex terminal search"
                  onClick={() => search.onTogglePreference("regex")}
                  className={cn(
                    "inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition",
                    "hover:bg-accent hover:text-accent-foreground dark:hover:bg-white/5 dark:hover:text-foreground",
                    search.preferences.regex && "bg-accent text-accent-foreground dark:bg-white/10 dark:text-foreground",
                  )}
                >
                  <Regex className="h-4 w-4" />
                </button>
              </Tip>
              <Tip label="Previous match">
                <button
                  type="button"
                  aria-label="Previous terminal search match"
                  onClick={() => search.onRun("previous")}
                  className="inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition hover:bg-accent hover:text-accent-foreground dark:hover:bg-white/5 dark:hover:text-foreground"
                >
                  <ChevronUp className="h-4 w-4" />
                </button>
              </Tip>
              <Tip label="Next match">
                <button
                  type="button"
                  aria-label="Next terminal search match"
                  onClick={() => search.onRun("next")}
                  className="inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition hover:bg-accent hover:text-accent-foreground dark:hover:bg-white/5 dark:hover:text-foreground"
                >
                  <ChevronDown className="h-4 w-4" />
                </button>
              </Tip>
            </>
          ) : null}
        </div>
        <button
          type="button"
          aria-label="Copy terminal text"
          title={`Copy: drag over text, or press ${modifier}+C on a selection. Without one, opens all the text.`}
          onClick={onCopy}
          className={cn(TOOL_BUTTON, "w-auto gap-1.5 px-2 text-xs")}
        >
          <Copy className="h-4 w-4" />
          <span className="in-data-pane:max-md:hidden">Copy</span>
        </button>
        <button
          type="button"
          aria-label="Paste into the terminal"
          title={`Paste (${modifier}+V or right click)`}
          onClick={onPaste}
          className={cn(TOOL_BUTTON, "w-auto gap-1.5 px-2 text-xs")}
        >
          <ClipboardPaste className="h-4 w-4" />
          <span className="in-data-pane:max-md:hidden">Paste</span>
        </button>
        <Tip label="Reconnect terminal">
          <button
            type="button"
            aria-label="Reconnect terminal"
            onClick={onReconnect}
            className={cn(TOOL_BUTTON, "disabled:cursor-not-allowed disabled:opacity-40")}
            disabled={isConnecting}
          >
            <RefreshCw className="h-4 w-4" />
          </button>
        </Tip>
        <Tip label={isOutputPaused ? "Resume output" : "Pause output"}>
          <button
            type="button"
            aria-label={isOutputPaused ? "Resume terminal output" : "Pause terminal output"}
            onClick={onTogglePause}
            className={cn(
              TOOL_BUTTON,
              isOutputPaused && "border-warning text-warning-foreground",
            )}
          >
            {isOutputPaused ? <Play className="h-4 w-4" /> : <Pause className="h-4 w-4" />}
          </button>
        </Tip>
        <Tip label="Download terminal output">
          <button
            type="button"
            aria-label="Download terminal output"
            onClick={onDownload}
            className={TOOL_BUTTON}
          >
            <Download className="h-4 w-4" />
          </button>
        </Tip>
        <Tip label="Clear terminal">
          <button
            type="button"
            aria-label="Clear terminal output"
            onClick={onClear}
            className={TOOL_BUTTON}
          >
            <Eraser className="h-4 w-4" />
          </button>
        </Tip>
        <Tip label={fullscreenLabel}>
          <button
            type="button"
            aria-label={isFullscreen ? "Exit full screen" : "Enter full screen"}
            onClick={onToggleFullscreen}
            className={TOOL_BUTTON}
          >
            {isFullscreen ? <Minimize className="h-4 w-4" /> : <Maximize className="h-4 w-4" />}
          </button>
        </Tip>
      </div>
    </div>
  );
}

function FontSizeControls({ size, onAdjust, onReset }: FontSizeControlsProps) {
  const fontRepeatTimeoutRef = useRef<number | null>(null);
  const fontRepeatIntervalRef = useRef<number | null>(null);
  const suppressFontClickRef = useRef(false);

  useEffect(() => {
    return () => {
      if (fontRepeatTimeoutRef.current !== null) {
        window.clearTimeout(fontRepeatTimeoutRef.current);
      }
      if (fontRepeatIntervalRef.current !== null) {
        window.clearInterval(fontRepeatIntervalRef.current);
      }
    };
  }, []);

  const stopFontSizeRepeat = () => {
    if (fontRepeatTimeoutRef.current !== null) {
      window.clearTimeout(fontRepeatTimeoutRef.current);
      fontRepeatTimeoutRef.current = null;
    }
    if (fontRepeatIntervalRef.current !== null) {
      window.clearInterval(fontRepeatIntervalRef.current);
      fontRepeatIntervalRef.current = null;
    }
  };

  const startFontSizeRepeat = (delta: number) => {
    suppressFontClickRef.current = true;
    onAdjust(delta, false);
    stopFontSizeRepeat();
    fontRepeatTimeoutRef.current = window.setTimeout(() => {
      fontRepeatIntervalRef.current = window.setInterval(() => {
        onAdjust(delta, false);
      }, 75);
    }, 300);
  };

  const handleFontSizeButtonClick = (delta: number) => {
    if (suppressFontClickRef.current) {
      suppressFontClickRef.current = false;
      return;
    }
    onAdjust(delta, true);
  };

  return (
    <div className="inline-flex items-center gap-1 rounded-md border border-border/70 bg-card p-1 shadow-sm dark:border-white/10 dark:bg-black/20 dark:shadow-none">
      <Tip label="Smaller text">
        <button
          type="button"
          aria-label="Make terminal text smaller"
          onClick={() => handleFontSizeButtonClick(-1)}
          onPointerDown={() => startFontSizeRepeat(-1)}
          onPointerUp={stopFontSizeRepeat}
          onPointerLeave={stopFontSizeRepeat}
          onPointerCancel={stopFontSizeRepeat}
          onBlur={stopFontSizeRepeat}
          className="inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition hover:bg-accent hover:text-accent-foreground disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-white/5 dark:hover:text-foreground"
          disabled={size <= MIN_TERMINAL_FONT_SIZE}
        >
          <ZoomOut className="h-4 w-4" />
        </button>
      </Tip>
      <button
        type="button"
        aria-label="Reset terminal text size"
        title="Reset text size"
        onClick={onReset}
        className="inline-flex h-8 min-w-12 items-center justify-center rounded-md px-2 text-xs text-muted-foreground transition hover:bg-accent hover:text-accent-foreground dark:hover:bg-white/5 dark:hover:text-foreground"
      >
        {size}px
      </button>
      <Tip label="Larger text">
        <button
          type="button"
          aria-label="Make terminal text larger"
          onClick={() => handleFontSizeButtonClick(1)}
          onPointerDown={() => startFontSizeRepeat(1)}
          onPointerUp={stopFontSizeRepeat}
          onPointerLeave={stopFontSizeRepeat}
          onPointerCancel={stopFontSizeRepeat}
          onBlur={stopFontSizeRepeat}
          className="inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition hover:bg-accent hover:text-accent-foreground disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-white/5 dark:hover:text-foreground"
          disabled={size >= MAX_TERMINAL_FONT_SIZE}
        >
          <ZoomIn className="h-4 w-4" />
        </button>
      </Tip>
    </div>
  );
}
