export const STATUS_PAIRS: { name: string; fg: string; bg: string; floor: number }[];
export const THEME_TOKENS: string[];
export const SHARED_TOKENS: string[];
export function missingStatusTokens(css: string, palettes: string[]): string[];
export function alikeStatusColours(tokens: Record<string, number[]>, where: string, toRgb: (hsl: [number, number, number]) => number[]): string[];
