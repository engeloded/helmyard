/** The palettes of theme.palette in the configuration, each with its background by night and by day.
 *  The browser's own bars take that colour, and they cannot read the tokens of index.css. */
export declare const PALETTES: {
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
/** For what draws its own colours and cannot read the tokens, such as a terminal. */
export declare function onPalette(listener: () => void): () => undefined;
/** The palette of the page now. */
export declare function currentPalette(): Palette;
/** The browser's bars take the background of the page. */
export declare function paintBrowserBars(): void;
/** Gives the page the palette that the daemon names. It is remembered, because only a browser that
 *  is logged in is told, and the next visit should start in it. */
export declare function setPalette(name: unknown): void;
export declare const recallPalette: () => void;
