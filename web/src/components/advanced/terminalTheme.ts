import type { ITerminalOptions, ITheme } from "@xterm/xterm";
import type { Palette } from "../../lib/palette.ts";
import colours from "./terminalColors.json" with { type: "json" };

type TerminalLook = Required<Pick<ITerminalOptions, "theme" | "minimumContrastRatio">>;

export interface SearchColours {
  matchBackground: string;
  matchOverviewRuler: string;
  activeMatchBackground: string;
  activeMatchColorOverviewRuler: string;
}

const of = (isDay: boolean, palette: Palette) => colours[palette][isDay ? "light" : "dark"];

/** The colours of the terminal, in the app's day or night mode. Both views have them, and the
 *  terminal of the editor. They come from scripts/term-theme.mjs. Programs that started at night
 *  go on in the pale colours of a dark terminal, so xterm darkens whatever would not be readable. */
export function terminalLook(isDay: boolean, palette: Palette): TerminalLook {
  const theme: ITheme = { ...of(isDay, palette).theme };
  return { theme, minimumContrastRatio: 4.5 };
}

/** The look while searching: the selection is then the match that is looked at, and marked as one. */
export function searchingLook(isDay: boolean, palette: Palette): TerminalLook {
  const { search, activeMatchForeground } = of(isDay, palette);
  const found = `${search.activeMatchBackground}ff`;
  const { theme, minimumContrastRatio } = terminalLook(isDay, palette);
  return {
    theme: { ...theme, selectionBackground: found, selectionInactiveBackground: found, selectionForeground: activeMatchForeground },
    minimumContrastRatio,
  };
}

/** The marks of a search. They are amber in every palette, as all that wants a look. */
export function searchColours(isDay: boolean, palette: Palette): SearchColours {
  return of(isDay, palette).search;
}
