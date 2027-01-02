/** The palettes of theme.palette in the configuration, each with its background by night and by day.
 *  The browser's own bars take that colour, and they cannot read the tokens of index.css. */
export declare const PALETTES: {
    readonly bay: {
        readonly dark: '#10192d';
        readonly light: '#dee8f2';
    };
    readonly fern: {
        readonly dark: '#07130b';
        readonly light: '#e2f3e8';
    };
    readonly lichen: {
        readonly dark: '#0c1307';
        readonly light: '#eaf3e2';
    };
    readonly lagoon: {
        readonly dark: '#071311';
        readonly light: '#e2f3f1';
    };
    readonly iris: {
        readonly dark: '#0b0713';
        readonly light: '#e8e2f3';
    };
    readonly paper: {
        readonly dark: '#0a0a0a';
        readonly light: '#ffffff';
    };
    readonly graphite: {
        readonly dark: '#121212';
        readonly light: '#f0f0f0';
    };
};
export type Palette = keyof typeof PALETTES;
export declare const DEFAULT_PALETTE: Palette;
/** The choice of theme.palette that takes the palette of the season (seasons.ts). */
export declare const FOLLOW_SEASONS = "seasons";
/** For what draws its own colours and cannot read the tokens, such as a terminal. */
export declare function onPalette(listener: () => void): () => undefined;
/** The palette of the page now. */
export declare function currentPalette(): Palette;
/** The browser's bars take the background of the page. */
export declare function paintBrowserBars(): void;
/** Gives the page the palette that the daemon names, or that of the season. It is remembered, because only a
 *  browser that is logged in is told, and the next visit should start in it. A season that begins is noted
 *  for the user, but not the one in which following was switched on. */
export declare function setPalette(name: unknown): void;
export declare const recallPalette: () => void;
/** The season to tell of, if one began and the note of it is still open. */
export declare const seasonNote: () => "bay" | "fern" | "graphite" | "iris" | "lagoon" | "lichen" | "paper" | null;
export declare function dismissSeasonNote(): void;
/** Takes up a new season while the page stays open: at midnight, and when the page shows again. */
export declare function watchSeasons(): () => void;
