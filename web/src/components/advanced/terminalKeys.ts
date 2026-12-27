// Shared special-key -> byte-sequence table for the terminal adapted-mode bars
// (the command-input bar and the special-keys bar). ONE producer: both bars import
// these, so a keystroke reaches the PTY identically whichever bar sent it.
//
// These sequences are the ANSI/application-mode control bytes a PTY expects — they
// are CONTROL BYTES, not text, and MUST be written DIRECTLY to the WebSocket
// (sendBytes -> ws.send(encode(bytes))). They MUST NOT pass through xterm's
// term.paste() (which wraps them in bracketed-paste markers \x1b[200~..\x1b[201~
// when bracketed-paste mode is active, turning a live Ctrl-b / Esc into pasted text
// and breaking vim / tmux / readline / fzf). See MobileTerminalChrome + WebTerminal
// sendBytes.

/** The bytes a special key emits (UTF-8 / ANSI). `bytes` is the APPLICATION
 *  cursor-mode (DECCKM ON) form; `normalBytes` (when present) is the NORMAL
 *  cursor-mode (DECCKM OFF) form — resolveKeyBytes picks between them from the
 *  live terminal.modes.applicationCursorKeysMode. */
export interface TerminalKey {
  /** Stable id used as the React key + test hook. */
  id: string;
  /** Glyph rendered on the key cap (short, mono). */
  label: string;
  /** Accessible label for the key button. */
  ariaLabel: string;
  /** Bytes sent in APPLICATION cursor mode (DECCKM ON) — the SS3 form. Also the
   *  default when the live mode is unknown (the bar's primary targets enable it). */
  bytes: string;
  /** Bytes sent in NORMAL cursor mode (DECCKM OFF) — the CSI form. Present only on
   *  the mode-dependent keys (arrows, Home, End); absent on mode-independent keys. */
  normalBytes?: string;
}

// Control-byte constants (kept readable as the literal escape sequences they are).
// Esc, Tab, Enter, Ctrl-C, Ctrl-D, Ctrl-Z, Ctrl-L, Ctrl-A, Ctrl-E.
export const ESC = "\x1b";
export const TAB = "\t";
export const ENTER = "\r";
export const CTRL_C = "\x03";
export const CTRL_D = "\x04";
export const CTRL_Z = "\x1a";
export const CTRL_L = "\x0c";
export const CTRL_A = "\x01";
export const CTRL_E = "\x05";

// Cursor / navigation keys — SS3 (application) AND CSI (normal) forms. xterm.js
// switches on the same DECCKM (?1) bit a physical keyboard's arrows do
// (applicationCursorKeys ? "O" : "["), so resolveKeyBytes picks the form matching
// the live terminal.modes.applicationCursorKeysMode: full-screen apps this bar
// drives (vim, tmux, less) enable DECCKM and receive SS3; the bash-prompt default
// (DECCKM off) receives CSI — the exact byte a real keyboard would send. Page keys
// have no SS3 form (same ~-sequence in both modes).
const ARROW_UP = "\x1bOA";    const ARROW_UP_NORMAL    = "\x1b[A";
const ARROW_DOWN = "\x1bOB";  const ARROW_DOWN_NORMAL  = "\x1b[B";
const ARROW_RIGHT = "\x1bOC"; const ARROW_RIGHT_NORMAL = "\x1b[C";
const ARROW_LEFT = "\x1bOD";  const ARROW_LEFT_NORMAL  = "\x1b[D";
const HOME = "\x1bOH";        const HOME_NORMAL        = "\x1b[H";
const END = "\x1bOF";         const END_NORMAL         = "\x1b[F";
// Page keys: the ~-form numeric sequences are the same in both cursor modes.
const PAGE_UP = "\x1b[5~";
const PAGE_DOWN = "\x1b[6~";

/**
 * The primary special-key bar set: Esc, Tab, Ctrl-C, arrows, Home/End, PgUp/PgDn,
 * plus `-` and `/` (shell flags / paths / vim search). Ctrl and Alt are LATCHES
 * (see composeWithLatch) — not in this list because they emit nothing on their
 * own; they compose the NEXT tap.
 */
export const SPECIAL_KEYS: readonly TerminalKey[] = Object.freeze([
  { id: "esc", label: "Esc", ariaLabel: "Escape", bytes: ESC },
  { id: "tab", label: "Tab", ariaLabel: "Tab", bytes: TAB },
  { id: "ctrl-c", label: "Ctrl-C", ariaLabel: "Control C interrupts", bytes: CTRL_C },
  { id: "arrow-up", label: "↑", ariaLabel: "Arrow up", bytes: ARROW_UP, normalBytes: ARROW_UP_NORMAL },
  { id: "arrow-down", label: "↓", ariaLabel: "Arrow down", bytes: ARROW_DOWN, normalBytes: ARROW_DOWN_NORMAL },
  { id: "arrow-left", label: "←", ariaLabel: "Arrow left", bytes: ARROW_LEFT, normalBytes: ARROW_LEFT_NORMAL },
  { id: "arrow-right", label: "→", ariaLabel: "Arrow right", bytes: ARROW_RIGHT, normalBytes: ARROW_RIGHT_NORMAL },
  { id: "home", label: "Home", ariaLabel: "Home", bytes: HOME, normalBytes: HOME_NORMAL },
  { id: "end", label: "End", ariaLabel: "End", bytes: END, normalBytes: END_NORMAL },
  { id: "page-up", label: "PgUp", ariaLabel: "Page up", bytes: PAGE_UP },
  { id: "page-down", label: "PgDn", ariaLabel: "Page down", bytes: PAGE_DOWN },
  // Shell-essential punctuation the soft keyboard makes unreliable in a PTY:
  // `-` for command flags, `/` for paths and vim's search prefix.
  { id: "hyphen", label: "-", ariaLabel: "Hyphen", bytes: "-" },
  { id: "slash", label: "/", ariaLabel: "Slash", bytes: "/" },
]);

/**
 * Resolve a key's bytes for the terminal's live cursor-key mode (DECCKM ?1),
 * matching xterm.js's own arrow/Home/End emission: SS3 (\x1bOA../\x1bOH..) when
 * application cursor keys are enabled, CSI (\x1b[A../\x1b[H..) when disabled. Keys
 * without `normalBytes` (Esc, Tab, Ctrl-C, PgUp/PgDn, punctuation) are mode-
 * independent and return `key.bytes`.
 */
export function resolveKeyBytes(
  key: TerminalKey,
  applicationCursorKeysMode: boolean,
): string {
  return applicationCursorKeysMode || !key.normalBytes ? key.bytes : key.normalBytes;
}

/**
 * Compose a latched modifier with the next tapped key's BYTES. Ctrl composes
 * a..z into control bytes (Ctrl-A=\x01), the standard C0 punctuation range
 * (@ [ \ ] ^ _ → 0x00..0x1f, plus the conventional xterm Ctrl-/ → 0x1f), and
 * Enter into \n; every other key passes through UNMODIFIED — a tap is never
 * silently dropped (Ctrl+Esc, Ctrl+arrow, Ctrl+Tab still reach the PTY as raw
 * bytes). Alt ESC-prefixes any key (\x1b<key>), the Meta encoding. Returns null
 * only when no latch is armed; the caller clears the latch after sending.
 */
export function composeWithLatch(
  latch: "ctrl" | "alt" | null,
  key: string,
): string | null {
  if (!latch) {
    return null;
  }
  const lower = key.toLowerCase();
  if (latch === "ctrl") {
    // Ctrl composes only with a single lowercase/uppercase letter a..z.
    if (lower.length === 1 && lower >= "a" && lower <= "z") {
      // Ctrl-A = 0x01 (char code of 'a' minus 96), the historical control-code mapping.
      return String.fromCharCode(lower.charCodeAt(0) - 96);
    }
    // Ctrl + Enter = \n (the canonical "Ctrl-J" newline), useful in some editors.
    if (key === ENTER) {
      return "\n";
    }
    if (key.length === 1) {
      // Standard C0 punctuation range: @, [, \, ], ^, _ map to 0x00..0x1f via the
      // historical control-code mask (char & 0x1f over the 0x40-0x5f block). These
      // are the bytes vim/readline/tmux expect for the corresponding chords —
      // Ctrl+[ is the Esc chord, Ctrl+\ the quit, etc. Without this a latched Ctrl
      // + bracket delivers the literal punctuation, losing the user's intent.
      // (Uppercase A-Z are 0x41-0x5a but already consumed by the letter branch.)
      const code = key.charCodeAt(0);
      if (code >= 0x40 && code <= 0x5f) {
        return String.fromCharCode(code & 0x1f);
      }
      // Conventional xterm Ctrl-/ = 0x1f (US), the same byte as Ctrl-_. The mask
      // alone yields 0x0f (Ctrl-O); xterm special-cases the slash so the chord
      // works in vim search and shell editors.
      if (key === "/") {
        return String.fromCharCode(0x1f);
      }
    }
    // Non-letter, non-C0-mapped keys (Esc, Tab, arrows, Home/End, PgUp/PgDn,
    // digits, hyphen, multi-byte sequences) pass through UNMODIFIED. A tap is
    // never silently dropped: Ctrl+Esc, Ctrl+arrow, Ctrl+Tab must still reach the
    // PTY as raw bytes — the exact adapted-mode interactions the bar exists to
    // make reliable.
    return key;
  }
  // Alt latch: ESC-prefix the raw key (the Meta encoding). Works for letters,
  // digits, punctuation, and the special-key byte strings alike.
  return ESC + key;
}
