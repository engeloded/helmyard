// The colours of the own view come from the palette's tokens, so they are those of the page by
// day and by night. Red, green and yellow are the same in every palette and keep their meaning.

import type { ITheme } from "@xterm/xterm";

export interface OwnLook {
  theme: ITheme;
  minimumContrastRatio: number;
}

export interface SearchColours {
  matchBackground: string;
  matchOverviewRuler: string;
  activeMatchBackground: string;
  activeMatchColorOverviewRuler: string;
}

const NIGHT = { red: "#ff9a92", green: "#79d99b", yellow: "#f0c66b", magenta: "#d9a8f0", cyan: "#7fd3d6" };
const DAY = { red: "#b3261e", green: "#176b35", yellow: "#855700", magenta: "#8a2a9c", cyan: "#0d6470" };

/** What the page's style gives where the tokens cannot be read. */
const FALLBACK = "#808080";

const hex = (channels: number[]) => "#" + channels.map((c) => Math.round(c).toString(16).padStart(2, "0")).join("");

/** Reads tokens as #rrggbb, which is all that xterm's colours and marks can have in common. */
function tokenReader(): { read: (token: string) => string; done: () => void } {
  const probe = document.createElement("i");
  document.body.append(probe);
  return {
    read: (token) => {
      probe.style.color = `hsl(var(${token}))`;
      const channels = getComputedStyle(probe).color.match(/[\d.]+/g)?.slice(0, 3).map(Number);
      return channels?.length === 3 ? hex(channels) : FALLBACK;
    },
    done: () => probe.remove(),
  };
}

const isNight = () => !document.documentElement.classList.contains("light");

/** While searching, the selection is the match that is looked at, and marked as one. */
export function ownLook(isSearching = false): OwnLook {
  const night = isNight();
  const { read, done } = tokenReader();
  const background = read("--term");
  const foreground = read("--foreground");
  const accent = read("--primary");
  const muted = read("--muted-foreground");
  done();
  const hues = night ? NIGHT : DAY;
  const found = isSearching ? searchColours().activeMatchBackground : null;
  return {
    theme: {
      ...hues,
      background,
      foreground,
      cursor: accent,
      cursorAccent: background,
      selectionBackground: found ?? accent + (night ? "4d" : "38"),
      selectionInactiveBackground: found ?? accent + (night ? "40" : "30"),
      scrollbarSliderBackground: accent + "40",
      scrollbarSliderHoverBackground: accent + "70",
      scrollbarSliderActiveBackground: accent + "90",
      overviewRulerBorder: "#00000000",
      // At night a background in "black" stands off the terminal by a little, as it does in a console.
      black: night ? "#2b302d" : foreground,
      blue: accent,
      white: night ? foreground : "#59635d",
      brightBlack: muted,
      brightRed: hues.red,
      brightGreen: hues.green,
      brightYellow: hues.yellow,
      brightBlue: accent,
      brightMagenta: hues.magenta,
      brightCyan: hues.cyan,
      brightWhite: foreground,
    },
    minimumContrastRatio: 4.5,
  };
}

/** The marks of a search. They are amber in every palette, as all that wants a look. */
export function searchColours(): SearchColours {
  const night = isNight();
  return {
    matchBackground: night ? "#4a3a0c" : "#ffe39a",
    matchOverviewRuler: "#e0a100",
    activeMatchBackground: night ? "#8f6500" : "#ffb92e",
    activeMatchColorOverviewRuler: "#ff8a00",
  };
}

/** Calls `paint` when the page takes another mode or palette. */
export function onLookChange(paint: () => void): () => void {
  const observer = new MutationObserver(paint);
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "data-palette"] });
  return () => observer.disconnect();
}
