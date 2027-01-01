// The row above the terminal in the own view, on a computer. All that SessionBay adds to a
// terminal stands here and not on its text: what it has to say, the way back to the end, the
// search and a few actions. Its height never changes, so the terminal's never does.

import { useState, type ReactNode, type RefObject } from "react";
import { ArrowDown, ChevronDown, ChevronUp, ClipboardPaste, Copy, Ellipsis, Maximize, Minimize, Search, X } from "lucide-react";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Tip } from "@/components/ui/tip";
import { usePanePlace } from "@/hooks/usePane";
import { useLabel } from "@/lib/keys/store";
import { isMac } from "@/lib/platform";
import { cn } from "@/lib/utils";
import type { TerminalNotice } from "../terminalCopyPaste";
import type { SearchPreferences } from "../terminalSearch";
import { MAX_TERMINAL_FONT_SIZE, MIN_TERMINAL_FONT_SIZE } from "../useTerminalFontSize";
import type { Reading } from "./newLines";

const BUTTON =
  "inline-flex h-8 min-w-8 shrink-0 items-center justify-center rounded-full text-muted-foreground transition hover:bg-accent hover:text-accent-foreground disabled:pointer-events-none disabled:opacity-40";

function IconButton({ label, tip = label, onClick, children, className, pressed }: {
  label: string;
  tip?: string;
  onClick: () => void;
  children: ReactNode;
  className?: string;
  pressed?: boolean;
}) {
  return (
    <Tip label={tip}>
      <button type="button" aria-label={label} aria-pressed={pressed} onClick={onClick} className={cn(BUTTON, className)}>
        {children}
      </button>
    </Tip>
  );
}

export interface BarSearch {
  query: string;
  inputRef: RefObject<HTMLInputElement | null>;
  preferences: SearchPreferences;
  /** The place of the marked match from 1 on, or 0 where there are too many to say. */
  resultIndex: number;
  resultCount: number;
  error: string | null;
  onQuery: (query: string) => void;
  onRun: (direction: "next" | "previous") => void;
  onTogglePreference: (key: keyof SearchPreferences) => void;
  /** The search opened: it is to search all of the history. */
  onOpen: () => void;
}

interface OwnTerminalBarProps {
  search: BarSearch;
  /** Stands at the start of the row while there is nothing to say: what a page adds. */
  lead?: ReactNode;
  notice: TerminalNotice | null;
  onDismissNotice: () => void;
  isOutputWaiting: boolean;
  reading: Reading;
  onEnd: () => void;
  font: { size: number; onAdjust: (delta: number, focusTerminal: boolean) => void; onReset: () => void };
  isConnecting: boolean;
  isOutputPaused: boolean;
  isFullscreen: boolean;
  onFocusTerminal: () => void;
  onCopy: () => void;
  onPaste: () => void;
  onSelectAll: () => void;
  onReconnect: () => void;
  onTogglePause: () => void;
  onDownload: () => void;
  onClear: () => void;
  onToggleFullscreen: () => void;
}

function countText({ resultIndex, resultCount }: BarSearch) {
  if (resultCount === 0) return "None";
  return resultIndex > 0 ? `${resultIndex} of ${resultCount}` : `${resultCount}+`;
}

function SearchField({ search, onFocusTerminal }: { search: BarSearch; onFocusTerminal: () => void }) {
  const [isFocused, setIsFocused] = useState(false);
  const isOpen = isFocused || search.query.length > 0;
  const toggle = (key: keyof SearchPreferences, label: string, text: string, className?: string) => (
    <IconButton
      label={label}
      pressed={search.preferences[key]}
      onClick={() => search.onTogglePreference(key)}
      className={cn("font-mono text-xs aria-pressed:bg-primary aria-pressed:text-primary-foreground", className)}
    >
      {text}
    </IconButton>
  );
  return (
    <div
      // Its buttons keep it open while they are used.
      onMouseDown={(event) => !(event.target instanceof HTMLInputElement) && event.preventDefault()}
      className={cn("flex min-w-0 items-center rounded-full border border-transparent", isOpen && "border-border bg-popover pr-0.5 shadow-sm")}
    >
      <div className="relative min-w-0">
        <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
        <input
          ref={search.inputRef}
          value={search.query}
          aria-invalid={search.error ? true : undefined}
          autoComplete="off"
          spellCheck={false}
          onChange={(event) => search.onQuery(event.target.value)}
          onFocus={() => {
            setIsFocused(true);
            search.onOpen();
          }}
          onBlur={() => setIsFocused(false)}
          onKeyDown={(event) => {
            if (event.key === "Enter") {
              event.preventDefault();
              // Up first: what is looked for has mostly gone by.
              search.onRun(event.shiftKey ? "next" : "previous");
            } else if (event.key === "Escape") {
              event.preventDefault();
              search.onQuery("");
              onFocusTerminal();
            }
          }}
          placeholder="Search terminal"
          className={cn(
            "h-8 w-44 min-w-0 max-w-full rounded-full border border-input bg-transparent pl-8 pr-2 text-sm text-foreground outline-none placeholder:text-muted-foreground focus:border-ring",
            isOpen && "border-transparent focus:border-transparent",
            search.error && "text-destructive-text",
          )}
        />
      </div>
      {isOpen ? (
        <>
          <output className={cn("min-w-14 whitespace-nowrap px-1 text-right text-xs text-muted-foreground", search.error && "text-destructive-text")}>
            {search.error ? <span title={search.error}>Invalid regex</span> : search.query ? countText(search) : ""}
          </output>
          {toggle("caseSensitive", "Toggle case sensitive terminal search", "Aa")}
          {toggle("wholeWord", "Toggle whole word terminal search", "ab", "underline")}
          {toggle("regex", "Toggle regex terminal search", ".*")}
          <IconButton label="Previous terminal search match" tip="Previous match (Enter)" onClick={() => search.onRun("previous")}>
            <ChevronUp className="h-4 w-4" />
          </IconButton>
          <IconButton label="Next terminal search match" tip="Next match (Shift+Enter)" onClick={() => search.onRun("next")}>
            <ChevronDown className="h-4 w-4" />
          </IconButton>
          <IconButton
            label="Close search"
            onClick={() => {
              search.onQuery("");
              onFocusTerminal();
            }}
          >
            <X className="h-4 w-4" />
          </IconButton>
        </>
      ) : null}
    </div>
  );
}

export function OwnTerminalBar(props: OwnTerminalBarProps) {
  const { search, notice, reading, font, isFullscreen, isOutputPaused } = props;
  const modifier = isMac() ? "Cmd" : "Ctrl";
  const fullscreenLabel = isFullscreen ? "Exit full screen" : "Enter full screen";
  // With other panes beside it, the keys that enlarge one are not those of the full screen.
  const isBeside = usePanePlace().many;
  const fullscreenTip = useLabel()(fullscreenLabel, "full screen", isBeside ? "enlarge" : undefined);
  return (
    // A pane can be narrower than the row. What does not fit is reached by scrolling.
    <div data-terminal-bar className="flex h-10 shrink-0 items-center gap-0.5 px-1 pb-1 no-scrollbar in-data-pane:overflow-x-auto">
      <div role="status" className="flex min-w-0 flex-1 items-center gap-2 pl-1.5 text-xs">
        {notice ? (
          <>
            <span title={notice.text} className={cn("truncate", notice.failed ? "text-warning-foreground" : "text-foreground")}>
              {notice.text}
            </span>
            {notice.failed ? (
              <IconButton label="Dismiss" onClick={props.onDismissNotice}>
                <X className="h-3.5 w-3.5" />
              </IconButton>
            ) : null}
          </>
        ) : props.isOutputWaiting ? (
          <span className="truncate text-muted-foreground">New output waits while text is selected. Press Esc or click to go on.</span>
        ) : isOutputPaused ? (
          <span className="truncate text-warning-foreground">Output is paused.</span>
        ) : (
          props.lead
        )}
      </div>
      {reading.isUp ? (
        <button
          type="button"
          onMouseDown={(event) => event.preventDefault()}
          onClick={props.onEnd}
          className="inline-flex h-8 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full bg-primary px-3 text-xs font-medium text-primary-foreground shadow-sm"
        >
          {reading.newLines > 0 ? `${reading.newLines.toLocaleString("en-US")} new ${reading.newLines === 1 ? "line" : "lines"}` : "Latest"}
          <ArrowDown className="h-3.5 w-3.5" />
        </button>
      ) : null}
      <SearchField search={search} onFocusTerminal={props.onFocusTerminal} />
      <IconButton label="Copy terminal text" tip={`Copy (${modifier}+C). Without a selection, all the text to choose from.`} onClick={props.onCopy}>
        <Copy className="h-4 w-4" />
      </IconButton>
      <IconButton label="Paste into the terminal" tip={`Paste (${modifier}+V)`} onClick={props.onPaste}>
        <ClipboardPaste className="h-4 w-4" />
      </IconButton>
      <IconButton label={fullscreenLabel} tip={fullscreenTip} onClick={props.onToggleFullscreen}>
        {isFullscreen ? <Minimize className="h-4 w-4" /> : <Maximize className="h-4 w-4" />}
      </IconButton>
      <DropdownMenu>
        <Tip label="More terminal actions">
          <DropdownMenuTrigger asChild>
            <button type="button" aria-label="More terminal actions" className={BUTTON}>
              <Ellipsis className="h-4 w-4" />
            </button>
          </DropdownMenuTrigger>
        </Tip>
        <DropdownMenuContent align="end" className="min-w-52 data-[state=closed]:!animate-none" onCloseAutoFocus={(event) => (event.preventDefault(), props.onFocusTerminal())}>
          <DropdownMenuItem onSelect={props.onSelectAll}>Select all</DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem disabled={font.size >= MAX_TERMINAL_FONT_SIZE} onSelect={() => font.onAdjust(1, false)}>
            Larger text
          </DropdownMenuItem>
          <DropdownMenuItem disabled={font.size <= MIN_TERMINAL_FONT_SIZE} onSelect={() => font.onAdjust(-1, false)}>
            Smaller text
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={font.onReset}>Reset text size ({font.size}px)</DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem disabled={props.isConnecting} onSelect={props.onReconnect}>
            Reconnect terminal
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={props.onTogglePause}>{isOutputPaused ? "Resume terminal output" : "Pause terminal output"}</DropdownMenuItem>
          <DropdownMenuItem onSelect={props.onDownload}>Download terminal output</DropdownMenuItem>
          <DropdownMenuItem onSelect={props.onClear}>Clear terminal output</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
