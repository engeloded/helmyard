// Mobile "adapted mode" chrome for the terminal — presentation only. A command-input
// bar (Android-reliable line send) and a special-keys bar (Esc, Tab, Ctrl/Alt latches,
// arrows, Home/End, PgUp/PgDn, Ctrl-C, -, /). ALL bytes are written via the supplied
// `sendBytes` callback, which the parent wires to the live WebTerminal's direct-WS
// sendBytes ref: they are keys, not pasted text.
//
// This chrome is OUTSIDE the dark-only terminal-body waiver: it is on-token in BOTH
// light and dark (tokens from index.css via Button + cn). The terminal body itself
// stays dark-only.
import { useEffect, useRef, useState, useSyncExternalStore, type CompositionEvent, type FormEvent, type ReactNode } from "react";
import { AArrowDown, AArrowUp, ImagePlus, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import {
  SPECIAL_KEYS,
  composeWithLatch,
  resolveKeyBytes,
  type TerminalKey,
} from "./terminalKeys";
import { changeDraft, getDraft, lineArrived, lineLost, lineSent, newLineId, subscribeToDrafts } from "./commandDraft";
import type { SendLine } from "./useTerminalConnection";
import { Tip } from '@/components/ui/tip';

export interface MobileTerminalChromeProps {
  /**
   * Send raw bytes directly to the PTY WebSocket. The parent binds this to the active
   * WebTerminal's `sendBytes` ref. MUST NOT be term.paste, which marks them as pasted text.
   */
  sendBytes: (bytes: Uint8Array | string) => void;
  /** Sends the command. What it could not send, or lost on the way, stays in the box. */
  sendLine: SendLine;
  /** Names the terminal that an unsent command belongs to. */
  draftKey: string;
  /** A command that may have arrived is back in the box, also one sent before this was shown. */
  onReturned: () => void;
  /**
   * Connects anew. A lost connection comes back by itself, so this stands last among the keys.
   */
  onReconnect?: () => void;
  /**
   * Read the live DECCKM (application cursor keys) state so the arrow/Home/End keys
   * emit the SAME byte a physical keyboard would — SS3 when the host enabled
   * application cursor keys (vim/less/tmux), CSI when it did not (the bash-prompt
   * default). The parent binds this to the active xterm's
   * `term.modes.applicationCursorKeysMode`. Defaults to application mode (true) so a
   * chrome mounted without a live terminal still sends the SS3 form the bar's primary
   * targets expect.
   */
  cursorKeyMode?: () => boolean;
  /** Opens the terminal's text to select and copy from. */
  onCopy?: () => void;
  /** Pastes the clipboard into the terminal. */
  onPaste?: () => void;
  /** Takes the photos the user picked or took. */
  onPhotos?: (photos: File[]) => void;
  /** Makes the terminal's text larger or smaller. */
  onZoom?: (delta: number) => void;
  /** Navigation shares the command row so it stays visible without reducing terminal height. */
  pageBack?: ReactNode;
  /** The page's own buttons. The first one stays in view on the narrowest phone. */
  pageControl?: ReactNode;
  className?: string;
}

/** Escape and Tab answer an agent's prompts, so they show without a swipe on any phone. */
const FIRST_KEYS = SPECIAL_KEYS.slice(0, 2);
const OTHER_KEYS = SPECIAL_KEYS.slice(2);

type Latch = "ctrl" | "alt" | null;

/**
 * Diff the previous command buffer against the incoming value to find the single
 * character a soft keyboard inserted while a modifier latch was armed. A cursor
 * can sit mid-text on Android/iOS, so the inserted char is NOT necessarily the
 * trailing char (value.slice(-1) is correct only for an append-at-end edit and
 * corrupts both the composed byte and the residual buffer for a mid-buffer edit).
 * Returns the inserted char when `next` is exactly `prev` plus one character
 * inserted at any position; returns null for any other shape (deletion,
 * same-length replacement, multi-char change, or no change) so the caller can
 * disarm without composing an ambiguous byte.
 */
function findInsertedChar(prev: string, next: string): string | null {
  if (next.length !== prev.length + 1) {
    return null;
  }
  // Common prefix length (chars matching from the start).
  let prefix = 0;
  while (prefix < prev.length && prev[prefix] === next[prefix]) {
    prefix++;
  }
  // Common suffix length (chars matching from the end), without overlapping the
  // prefix region of `prev`.
  let suffix = 0;
  while (
    suffix < prev.length - prefix &&
    prev[prev.length - 1 - suffix] === next[next.length - 1 - suffix]
  ) {
    suffix++;
  }
  // `prev` is fully accounted for by prefix + suffix, so the single extra char in
  // `next` is the inserted character at position `prefix`.
  if (prefix + suffix === prev.length) {
    return next[prefix];
  }
  return null;
}

export function MobileTerminalChrome({
  sendBytes,
  sendLine,
  draftKey,
  onReturned,
  onReconnect,
  onCopy,
  onPaste,
  onPhotos,
  onZoom,
  cursorKeyMode = () => true,
  pageBack,
  pageControl,
  className,
}: MobileTerminalChromeProps) {
  const { text: commandInput, returned } = useSyncExternalStore(subscribeToDrafts, () => getDraft(draftKey));
  const setCommandInput = (text: string) => changeDraft(draftKey, (draft) => ({ ...draft, text }));
  useEffect(() => {
    if (!returned) return;
    onReturned();
    changeDraft(draftKey, (draft) => ({ ...draft, returned: false }));
  }, [returned, draftKey, onReturned]);
  const [latch, setLatch] = useState<Latch>(null);
  // True between compositionstart and compositionend: the soft keyboard is still
  // BUILDING a word (Android predictive text, iOS autocorrect, any IME). The
  // values delivered in that window are provisional — the whole word is replaced
  // on every keystroke — so a latch must not compose a byte from one of them.
  const isComposingRef = useRef(false);
  const finalizedCompositionRef = useRef<string | null>(null);
  // The buffer as of compositionstart. The latch diff needs the pre-composition
  // text, not the last provisional value, to identify the character the user
  // actually added.
  const compositionBaseRef = useRef("");
  // Each sent line starts a new input. A mobile IME keeps the just-sent line as an in-flight
  // composition even after the controlled input is cleared, and would put it before the next one.
  const [inputGeneration, setInputGeneration] = useState(0);
  const inputGenerationRef = useRef(0);
  const inputRef = useRef<HTMLInputElement>(null);

  const composing = latch !== null;

  const clearLatch = () => setLatch(null);

  const toggleLatch = (next: "ctrl" | "alt") => {
    setLatch((current) => (current === next ? null : next));
  };

  const handleSpecialKey = (key: TerminalKey) => {
    // Resolve arrow/Home/End to the byte matching the host's live DECCKM state (the
    // exact sequence a physical keyboard would send); mode-independent keys pass
    // through unchanged.
    const bytes = resolveKeyBytes(key, cursorKeyMode());
    if (latch === "ctrl") {
      const composed = composeWithLatch("ctrl", bytes);
      clearLatch();
      if (composed !== null) {
        sendBytes(composed);
      }
      return;
    }
    if (latch === "alt") {
      // Alt prefixes any key with ESC (the Meta encoding); always emits.
      sendBytes(composeWithLatch("alt", bytes) ?? bytes);
      clearLatch();
      return;
    }
    sendBytes(bytes);
  };

  /**
   * Apply a committed buffer value on top of `previous`, honouring an armed latch.
   * Shared by the plain change path and the compositionend path so an autocorrected
   * word composes exactly like a directly-typed one.
   */
  const applyCommittedValue = (previous: string, value: string) => {
    if (latch) {
      // Compose mode: a modifier latch is armed. The soft keyboard may deliver the
      // composed character ANYWHERE in the buffer (a cursor can sit mid-text on
      // Android/iOS), so derive the inserted char by DIFFING the previous buffer
      // against the incoming value — NOT value.slice(-1), which assumes an
      // append-at-end and composes the wrong byte (Ctrl-S instead of Ctrl-B) and
      // corrupts the residual buffer for a mid-buffer edit. When exactly one char
      // was inserted, compose with it and restore the pre-compose buffer (the
      // compose consumed that char); when the change is anything else (deletion,
      // multi-char, same-length replace), the gesture is not a compose — accept the
      // edit as the new buffer and disarm without sending an ambiguous byte.
      const inserted = findInsertedChar(previous, value);
      if (inserted !== null) {
        const composed = composeWithLatch(latch, inserted);
        if (composed !== null) {
          sendBytes(composed);
        }
        clearLatch();
        setCommandInput(previous);
      } else {
        clearLatch();
        setCommandInput(value);
      }
      return;
    }
    setCommandInput(value);
  };

  const handleCommandChange = (rawValue: string, generation: number) => {
    if (generation !== inputGenerationRef.current) return;
    const value = rawValue;
    const finalizedComposition = finalizedCompositionRef.current;
    // A browser may emit one input event after compositionend for the value just
    // committed. Suppress that one duplicate, but retire the marker regardless:
    // a future ordinary edit is allowed to have the same text.
    finalizedCompositionRef.current = null;
    if (finalizedComposition === value) {
      return;
    }
    if (isComposingRef.current) {
      // Provisional IME text. Render it so the input shows what the keyboard is
      // building, but defer the latch decision to compositionend — a composition
      // update rewrites the whole word, which the single-char diff would read as
      // "not an insertion" and use to silently disarm the latch mid-word.
      setCommandInput(value);
      return;
    }
    applyCommittedValue(commandInput, value);
  };

  const handleCompositionStart = (generation: number) => {
    if (generation !== inputGenerationRef.current) return;
    isComposingRef.current = true;
    compositionBaseRef.current = commandInput;
  };

  const handleCompositionEnd = (event: CompositionEvent<HTMLInputElement>, generation: number) => {
    if (generation !== inputGenerationRef.current) return;
    isComposingRef.current = false;
    // Diff against the buffer as of compositionstart, not the last provisional
    // value, so an armed latch composes from the character the user really added.
    const value = event.currentTarget.value;
    finalizedCompositionRef.current = value;
    applyCommittedValue(compositionBaseRef.current, value);
  };

  const handleCommandSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    // A browser IME may submit before compositionend. Its visible value is still
    // provisional, so retain it until the committed composition arrives.
    if (isComposingRef.current) {
      return;
    }
    if (latch) {
      // Latch armed but no character arrived: disarm without sending (treat as cancel).
      // Preserve any unsent command the user had typed — a cancel must not discard a
      // half-typed line (same buffer-preservation contract as handleCommandChange).
      clearLatch();
      return;
    }
    const line = commandInput;
    const id = newLineId();
    const isSent = sendLine(line, {
      onArrived: () => changeDraft(draftKey, (draft) => lineArrived(draft, id)),
      onLost: () => changeDraft(draftKey, (draft) => lineLost(draft, id)),
    });
    if (!isSent) return;
    changeDraft(draftKey, (draft) => lineSent(draft, id, line));
    inputGenerationRef.current += 1;
    setInputGeneration(inputGenerationRef.current);
    isComposingRef.current = false;
    finalizedCompositionRef.current = null;
    compositionBaseRef.current = "";
  };

  useEffect(() => {
    if (inputGeneration > 0) inputRef.current?.focus();
  }, [inputGeneration]);

  const latchHint = latch === "ctrl" ? "Ctrl+…" : latch === "alt" ? "Alt+…" : null;

  return (
    <div
      data-testid="mobile-terminal-chrome"
      className={cn(
        "sticky bottom-0 z-20 border-t border-border bg-background/95 backdrop-blur pb-safe",
        "flex flex-col gap-2 px-2 pt-2 landscape:flex-row landscape:items-start",
        className,
      )}
    >
      {/* Command-input bar: an Android-reliable line send. The IME hints are off so the
          soft keyboard should not autocapitalize/autocorrect/predict a shell command —
          but they are hints a keyboard may ignore, so composition is also tracked
          explicitly (see isComposingRef) rather than trusted away. */}
      <form onSubmit={handleCommandSubmit} className="flex min-w-0 items-center gap-2 landscape:flex-1">
        {pageBack}
        {onPhotos && <PhotoButton onPhotos={onPhotos} />}
        <input
          key={inputGeneration}
          ref={inputRef}
          type="text"
          value={commandInput}
          onChange={(event) => handleCommandChange(event.target.value, inputGeneration)}
          onCompositionStart={() => handleCompositionStart(inputGeneration)}
          onCompositionEnd={(event) => handleCompositionEnd(event, inputGeneration)}
          // iOS zooms the page into an input whose text is smaller than 16px (text-base).
          // Compose mode shows no buffered text; the placeholder signals the armed latch.
          placeholder={latchHint ?? "Type a command"}
          aria-label={latchHint ?? "Terminal command input"}
          autoCapitalize="off"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          className={cn(
            "h-11 min-w-0 flex-1 rounded-md border border-input bg-background px-3 font-mono text-base text-foreground",
            "outline-none transition focus:border-ring focus-visible:ring-2 focus-visible:ring-ring",
            composing && "border-ring",
          )}
        />
        <Button
          type="submit"
          size="sm"
          variant={composing ? "outline" : "default"}
          className="h-11 px-4"
          aria-label="Send command to terminal"
        >
          Send
        </Button>
      </form>

      {/* Latch + special-keys row: a SINGLE horizontally-scrollable strip (not a
          flex-wrap that grows to 3-4 rows and eats the screen) — the 13 keys stay
          reachable via a swipe, and the terminal keeps its viewport-relative
          height instead of losing more of it to a taller bar. pb-1 keeps the
          scrollbar clear of the last row's tap targets. */}
      <div className="flex min-w-0 items-center gap-1 overflow-x-auto pb-1 landscape:flex-1">
        {FIRST_KEYS.map((key) => (
          <KeyButton key={key.id} terminalKey={key} onClick={handleSpecialKey} />
        ))}
        {onCopy && (
          <ActionButton label="Copy terminal text" onClick={onCopy}>
            Copy
          </ActionButton>
        )}
        {onPaste && (
          <ActionButton label="Paste into the terminal" onClick={onPaste}>
            Paste
          </ActionButton>
        )}
        {pageControl}
        <LatchButton
          label="Ctrl"
          active={latch === "ctrl"}
          onClick={() => toggleLatch("ctrl")}
        />
        <LatchButton
          label="Alt"
          active={latch === "alt"}
          onClick={() => toggleLatch("alt")}
        />
        <div className="mx-1 h-6 w-px shrink-0 bg-border" aria-hidden="true" />
        {OTHER_KEYS.map((key) => (
          <KeyButton key={key.id} terminalKey={key} onClick={handleSpecialKey} />
        ))}
        {onZoom && (
          <>
            <ActionButton label="Make terminal text smaller" onClick={() => onZoom(-1)}>
              <AArrowDown className="h-4 w-4" />
            </ActionButton>
            <ActionButton label="Make terminal text larger" onClick={() => onZoom(1)}>
              <AArrowUp className="h-4 w-4" />
            </ActionButton>
          </>
        )}
        {onReconnect && (
          <ActionButton label="Reconnect terminal" onClick={onReconnect}>
            <RefreshCw className="h-4 w-4" />
          </ActionButton>
        )}
      </div>
    </div>
  );
}

interface LatchButtonProps {
  label: string;
  active: boolean;
  onClick: () => void;
}

function LatchButton({ label, active, onClick }: LatchButtonProps) {
  return (
    <Button
      type="button"
      size="sm"
      variant={active ? "default" : "outline"}
      aria-pressed={active}
      className={cn(
        "min-tap-44 h-10 min-w-[3rem] shrink-0 font-mono text-xs",
        active && "ring-2 ring-ring",
      )}
      onClick={onClick}
    >
      {label}
    </Button>
  );
}

function ActionButton({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <Tip label={label}>
      <Button
        type="button"
        size="sm"
        variant="outline"
        aria-label={label}
        className="min-tap-44 h-10 min-w-[2.75rem] shrink-0 px-2 text-xs"
        onClick={onClick}
      >
        {children}
      </Button>
    </Tip>
  );
}

/** Opens the phone's own choice of its photos and its camera. */
function PhotoButton({ onPhotos }: { onPhotos: (photos: File[]) => void }) {
  const pickerRef = useRef<HTMLInputElement>(null);
  return (
    <>
      <input
        ref={pickerRef}
        type="file"
        accept="image/*"
        multiple
        hidden
        onChange={({ currentTarget }) => {
          const photos = Array.from(currentTarget.files ?? []);
          // Or choosing the same photo again would not be a change.
          currentTarget.value = "";
          if (photos.length > 0) onPhotos(photos);
        }}
      />
      <ActionButton label="Add a photo" onClick={() => pickerRef.current?.click()}>
        <ImagePlus className="h-4 w-4" />
      </ActionButton>
    </>
  );
}

interface KeyButtonProps {
  terminalKey: TerminalKey;
  onClick: (key: TerminalKey) => void;
}

function KeyButton({ terminalKey, onClick }: KeyButtonProps) {
  return (
    <Tip label={terminalKey.ariaLabel}>
      <Button
        type="button"
        size="sm"
        variant="outline"
        aria-label={terminalKey.ariaLabel}
        className="min-tap-44 h-10 min-w-[2.75rem] shrink-0 px-2 font-mono text-xs"
        onClick={() => onClick(terminalKey)}
      >
        {terminalKey.label}
      </Button>
    </Tip>
  );
}
