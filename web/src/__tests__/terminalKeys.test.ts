import { describe, expect, it } from "vitest";
import {
  SPECIAL_KEYS,
  composeWithLatch,
  resolveKeyBytes,
  ENTER,
  ESC,
  TAB,
  CTRL_C,
  CTRL_D,
  CTRL_Z,
  CTRL_L,
  CTRL_A,
  CTRL_E,
} from "@/components/advanced/terminalKeys";

// The shared special-key -> byte table for the terminal adapted-mode bars. ONE
// producer: both the command-input bar and the special-keys bar import these, so a
// keystroke reaches the PTY identically whichever bar sent it. These tests pin every
// byte sequence + the Ctrl/Alt latch composition (the G2 design, mirrored into
// SessionBay's vendored terminal by G3).

describe("terminalKeys special-key bytes", () => {
  it("maps every special key to the exact PTY byte sequence", () => {
    const byId = new Map(SPECIAL_KEYS.map((k) => [k.id, k.bytes]));
    expect(byId.get("esc")).toBe(ESC);
    expect(byId.get("tab")).toBe(TAB);
    expect(byId.get("ctrl-c")).toBe(CTRL_C);
    // Esc / Tab / Ctrl-C are the canonical control bytes a PTY expects.
    expect(ESC).toBe("\x1b");
    expect(TAB).toBe("\t");
    expect(CTRL_C).toBe("\x03");
    // The other Ctrl constants the Ctrl-latch can compose.
    expect(CTRL_D).toBe("\x04");
    expect(CTRL_Z).toBe("\x1a");
    expect(CTRL_L).toBe("\x0c");
    expect(CTRL_A).toBe("\x01");
    expect(CTRL_E).toBe("\x05");
  });

  it("uses APPLICATION CURSOR MODE (SS3) sequences for arrows + Home/End, ~-form for Page keys", () => {
    const byId = new Map(SPECIAL_KEYS.map((k) => [k.id, k.bytes]));
    // Arrows + Home/End use the SS3 form (\x1bO..) vim/tmux expect under DECCKM.
    expect(byId.get("arrow-up")).toBe("\x1bOA");
    expect(byId.get("arrow-down")).toBe("\x1bOB");
    expect(byId.get("arrow-right")).toBe("\x1bOC");
    expect(byId.get("arrow-left")).toBe("\x1bOD");
    expect(byId.get("home")).toBe("\x1bOH");
    expect(byId.get("end")).toBe("\x1bOF");
    // Page keys use the ~-form numeric sequences (same in both cursor modes).
    expect(byId.get("page-up")).toBe("\x1b[5~");
    expect(byId.get("page-down")).toBe("\x1b[6~");
  });

  it("carries the NORMAL cursor-mode (CSI) form on the mode-dependent keys only", () => {
    // The 6 DECCKM-governed keys (arrows + Home/End) carry BOTH forms so the bar
    // can match the byte a physical keyboard sends under the host's live cursor mode
    // (the exact xterm.js emission: applicationCursorKeys ? "O" : "["). These CSI
    // forms are verified against @xterm/xterm v6's own keyboard handler.
    const normalById = new Map(SPECIAL_KEYS.map((k) => [k.id, k.normalBytes]));
    expect(normalById.get("arrow-up")).toBe("\x1b[A");
    expect(normalById.get("arrow-down")).toBe("\x1b[B");
    expect(normalById.get("arrow-right")).toBe("\x1b[C");
    expect(normalById.get("arrow-left")).toBe("\x1b[D");
    expect(normalById.get("home")).toBe("\x1b[H");
    expect(normalById.get("end")).toBe("\x1b[F");
    // Mode-independent keys have NO normalBytes (Esc, Tab, Ctrl-C, PgUp/PgDn, hyphen,
    // slash use `bytes` in both modes).
    for (const id of ["esc", "tab", "ctrl-c", "page-up", "page-down", "hyphen", "slash"]) {
      const key = SPECIAL_KEYS.find((k) => k.id === id);
      expect(key, `expected key ${id}`).toBeDefined();
      expect(key!.normalBytes).toBeUndefined();
    }
  });

  it("resolveKeyBytes returns SS3 under DECCKM-on, CSI under DECCKM-off, bytes for mode-independent keys", () => {
    const up = SPECIAL_KEYS.find((k) => k.id === "arrow-up")!;
    const home = SPECIAL_KEYS.find((k) => k.id === "home")!;
    const esc = SPECIAL_KEYS.find((k) => k.id === "esc")!;
    const pgup = SPECIAL_KEYS.find((k) => k.id === "page-up")!;
    // Application cursor mode (DECCKM on: vim/less/tmux) -> SS3 form.
    expect(resolveKeyBytes(up, true)).toBe("\x1bOA");
    expect(resolveKeyBytes(home, true)).toBe("\x1bOH");
    // Normal cursor mode (DECCKM off: bash-prompt default) -> CSI form, matching a
    // physical keyboard under xterm.js.
    expect(resolveKeyBytes(up, false)).toBe("\x1b[A");
    expect(resolveKeyBytes(home, false)).toBe("\x1b[H");
    // Mode-independent keys return `bytes` regardless of the mode bit.
    expect(resolveKeyBytes(esc, true)).toBe("\x1b");
    expect(resolveKeyBytes(esc, false)).toBe("\x1b");
    expect(resolveKeyBytes(pgup, true)).toBe("\x1b[5~");
    expect(resolveKeyBytes(pgup, false)).toBe("\x1b[5~");
  });

  it("exposes hyphen and slash as direct-byte keys (shell flags + paths / vim search)", () => {
    const byId = new Map(SPECIAL_KEYS.map((k) => [k.id, k.bytes]));
    expect(byId.get("hyphen")).toBe("-");
    expect(byId.get("slash")).toBe("/");
  });

  it("Enter is \\r (the carriage return a PTY reads for the line send)", () => {
    expect(ENTER).toBe("\r");
  });

  it("exposes a unique stable id + accessible label per key", () => {
    const ids = SPECIAL_KEYS.map((k) => k.id);
    expect(new Set(ids).size).toBe(ids.length);
    for (const key of SPECIAL_KEYS) {
      expect(key.label.length).toBeGreaterThan(0);
      expect(key.ariaLabel.length).toBeGreaterThan(0);
      expect(key.bytes.length).toBeGreaterThan(0);
    }
  });
});

describe("terminalKeys Ctrl-latch composition", () => {
  it("composes Ctrl+letter as the historical control byte (a=0x01 .. z=0x1a)", () => {
    // Ctrl-B = tmux prefix: the byte the special-keys Ctrl-latch must produce.
    expect(composeWithLatch("ctrl", "b")).toBe("\x02");
    expect(composeWithLatch("ctrl", "B")).toBe("\x02");
    expect(composeWithLatch("ctrl", "a")).toBe(CTRL_A);
    expect(composeWithLatch("ctrl", "c")).toBe(CTRL_C);
    expect(composeWithLatch("ctrl", "d")).toBe(CTRL_D);
    expect(composeWithLatch("ctrl", "e")).toBe(CTRL_E);
    expect(composeWithLatch("ctrl", "l")).toBe(CTRL_L);
    expect(composeWithLatch("ctrl", "z")).toBe(CTRL_Z);
  });

  it("composes Ctrl+Enter as a newline (Ctrl-J)", () => {
    expect(composeWithLatch("ctrl", ENTER)).toBe("\n");
  });

  it("maps the standard C0 punctuation range under Ctrl-latch (@.._ block + xterm Ctrl-/)", () => {
    // Ctrl+@.._ maps to 0x00..0x1f via the historical control-code mask
    // (char & 0x1f over the 0x40-0x5f block). Letters A-Z are handled by the
    // letter branch; the punctuation rows here are the bytes vim/readline/tmux
    // expect for the corresponding chords (Ctrl+[ is the Esc chord, etc.).
    expect(composeWithLatch("ctrl", "@")).toBe("\x00");   // NUL
    expect(composeWithLatch("ctrl", "[")).toBe("\x1b");   // ESC (vim/readline Esc chord)
    expect(composeWithLatch("ctrl", "\\")).toBe("\x1c");  // FS (Ctrl-\ quit)
    expect(composeWithLatch("ctrl", "]")).toBe("\x1d");   // GS
    expect(composeWithLatch("ctrl", "^")).toBe("\x1e");   // RS
    expect(composeWithLatch("ctrl", "_")).toBe("\x1f");   // US
    // Conventional xterm Ctrl-/ = 0x1f (same byte as Ctrl-_), NOT the 0x0f the
    // mask alone would yield — vim search + shell editors rely on this mapping.
    expect(composeWithLatch("ctrl", "/")).toBe("\x1f");
  });

  it("passes non-C0-mapped special keys through UNMODIFIED under Ctrl-latch (no silent drop)", () => {
    // Keys with no standard Ctrl mapping (Esc, Tab, arrows, Home/End, PgUp/PgDn,
    // digits, hyphen, multi-byte sequences) pass their raw bytes through unchanged.
    // Silently dropping the tap would break Ctrl+Esc, Ctrl+Tab, Ctrl+arrow, Ctrl+-
    // (shell flag) — the exact adapted-mode interactions the bar exists to make
    // reliable. The raw bytes reach sendBytes verbatim (never term.paste).
    expect(composeWithLatch("ctrl", ESC)).toBe(ESC);            // Esc (0x1b, below the 0x40 block)
    expect(composeWithLatch("ctrl", TAB)).toBe(TAB);            // Tab
    expect(composeWithLatch("ctrl", "\x1bOA")).toBe("\x1bOA");  // Arrow up (SS3)
    expect(composeWithLatch("ctrl", "\x1bOF")).toBe("\x1bOF");  // End
    expect(composeWithLatch("ctrl", "\x1b[5~")).toBe("\x1b[5~"); // Page up
    expect(composeWithLatch("ctrl", "-")).toBe("-");            // Hyphen (below the 0x40 block)
    expect(composeWithLatch("ctrl", "1")).toBe("1");            // Digit (command-input path)
    expect(composeWithLatch("ctrl", "\x1b[A")).toBe("\x1b[A");
  });

  it("Alt-latch prefixes any key with ESC (the Meta encoding)", () => {
    expect(composeWithLatch("alt", "b")).toBe("\x1bb");
    expect(composeWithLatch("alt", "\x1b[A")).toBe("\x1b\x1b[A");
  });

  it("a null latch composes nothing", () => {
    expect(composeWithLatch(null, "b")).toBeNull();
  });
});
