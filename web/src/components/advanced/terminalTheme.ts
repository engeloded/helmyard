import type { ITerminalOptions } from "@xterm/xterm";
import { PALETTES, type Palette } from "../../lib/palette.ts";

type TerminalLook = Required<Pick<ITerminalOptions, "theme" | "minimumContrastRatio">>;

const NIGHT: TerminalLook = {
  theme: {
    background: "#070b09",
    foreground: "#e2e8f0",
    cursor: "#f1f5f9",
    selectionBackground: "rgba(148, 163, 184, 0.35)",
  },
  minimumContrastRatio: 1,
};

/** Programs that started at night go on in the pale colours of a dark terminal, so on white xterm
 *  darkens whatever would not be readable. */
const DAY: TerminalLook = {
  theme: {
    background: "#ffffff",
    foreground: "#1e293b",
    cursor: "#1e293b",
    cursorAccent: "#ffffff",
    selectionBackground: "rgba(71, 85, 105, 0.25)",
    black: "#1e293b",
    red: "#b91c1c",
    green: "#15803d",
    yellow: "#a16207",
    blue: "#1d4ed8",
    magenta: "#a21caf",
    cyan: "#0e7490",
    white: "#e2e8f0",
    brightBlack: "#64748b",
    brightRed: "#dc2626",
    brightGreen: "#16a34a",
    brightYellow: "#ca8a04",
    brightBlue: "#2563eb",
    brightMagenta: "#c026d3",
    brightCyan: "#0891b2",
    brightWhite: "#f8fafc",
  },
  minimumContrastRatio: 4.5,
};

/** Each palette has its night background in index.css, as --terminal-night. */
const NIGHT_BACKGROUND: Record<Palette, string> = {
  bay: "#0c1526",
  fern: PALETTES.fern.dark,
  lichen: PALETTES.lichen.dark,
  lagoon: PALETTES.lagoon.dark,
  iris: PALETTES.iris.dark,
  paper: "#0a0a0a",
  graphite: "#121212",
};

/** The colours of the terminal, and so of tmux in it, in the app's day or night mode. */
export function terminalLook(isDay: boolean, palette: Palette): TerminalLook {
  if (isDay) return DAY;
  const background = NIGHT_BACKGROUND[palette];
  return { ...NIGHT, theme: { ...NIGHT.theme, background } };
}
