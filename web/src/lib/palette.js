import { seasonPalette } from './seasons.ts';
/** The palettes of theme.palette in the configuration, each with its background by night and by day.
 *  The browser's own bars take that colour, and they cannot read the tokens of index.css. */
export const PALETTES = {
    bay: { dark: '#10192d', light: '#dee8f2' },
    fern: { dark: '#07130b', light: '#e2f3e8' },
    lichen: { dark: '#0c1307', light: '#eaf3e2' },
    lagoon: { dark: '#071311', light: '#e2f3f1' },
    iris: { dark: '#0b0713', light: '#e8e2f3' },
    paper: { dark: '#0a0a0a', light: '#ffffff' },
    graphite: { dark: '#121212', light: '#f0f0f0' },
};
export const DEFAULT_PALETTE = 'bay';
/** The choice of theme.palette that takes the palette of the season (seasons.ts). */
export const FOLLOW_SEASONS = 'seasons';
const STORAGE_KEY = 'sessionbay-palette';
const FOLLOW_KEY = 'sessionbay-palette-follows';
/** The season that has begun and that the user was not told of yet. */
const NOTE_KEY = 'sessionbay-season-note';
const isPalette = (name) => typeof name === 'string' && Object.hasOwn(PALETTES, name);
const listeners = new Set();
/** For what draws its own colours and cannot read the tokens, such as a terminal. */
export function onPalette(listener) {
    listeners.add(listener);
    return () => void listeners.delete(listener);
}
/** The palette of the page now. */
export function currentPalette() {
    const name = document.documentElement.dataset.palette;
    return isPalette(name) ? name : DEFAULT_PALETTE;
}
/** The browser's bars take the background of the page. */
export function paintBrowserBars() {
    const mode = document.documentElement.classList.contains('light') ? 'light' : 'dark';
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', PALETTES[currentPalette()][mode]);
}
function apply(name) {
    document.documentElement.dataset.palette = name;
    window.localStorage.setItem(STORAGE_KEY, name);
    paintBrowserBars();
    listeners.forEach((listener) => listener());
}
const follows = () => window.localStorage.getItem(FOLLOW_KEY) !== null;
/** Gives the page the palette that the daemon names, or that of the season. It is remembered, because only a
 *  browser that is logged in is told, and the next visit should start in it. A season that begins is noted
 *  for the user, but not the one in which following was switched on. */
export function setPalette(name) {
    if (name === FOLLOW_SEASONS) {
        const season = seasonPalette();
        const before = window.localStorage.getItem(STORAGE_KEY);
        if (follows() && before && before !== season)
            window.localStorage.setItem(NOTE_KEY, season);
        window.localStorage.setItem(FOLLOW_KEY, '1');
        apply(season);
    }
    else if (isPalette(name)) {
        window.localStorage.removeItem(FOLLOW_KEY);
        window.localStorage.removeItem(NOTE_KEY);
        apply(name);
    }
}
export const recallPalette = () => setPalette(follows() ? FOLLOW_SEASONS : window.localStorage.getItem(STORAGE_KEY));
/** The season to tell of, if one began and the note of it is still open. */
export const seasonNote = () => {
    const noted = window.localStorage.getItem(NOTE_KEY);
    return noted === currentPalette() ? noted : null;
};
export function dismissSeasonNote() {
    window.localStorage.removeItem(NOTE_KEY);
    listeners.forEach((listener) => listener());
}
/** Takes up a new season while the page stays open: at midnight, and when the page shows again. */
export function watchSeasons() {
    const look = () => {
        if (follows() && seasonPalette() !== currentPalette())
            setPalette(FOLLOW_SEASONS);
    };
    let timer;
    const wait = () => {
        const now = new Date();
        const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
        timer = window.setTimeout(() => {
            look();
            wait();
        }, midnight.getTime() - now.getTime() + 1000);
    };
    wait();
    document.addEventListener('visibilitychange', look);
    return () => {
        window.clearTimeout(timer);
        document.removeEventListener('visibilitychange', look);
    };
}
