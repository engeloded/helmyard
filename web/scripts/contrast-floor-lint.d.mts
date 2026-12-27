// Type declarations for the contrast-floor lint (consumed by the vitest suite).
// The implementation lives in the sibling .mjs (plain ESM, no emit).
export interface ScopeTokens {
  [token: string]: [number, number, number];
}
export interface ScopedTokens {
  root: ScopeTokens;
  dark: ScopeTokens;
}
export interface PairResult {
  scope: string;
  palette?: string;
  name: string;
  floor: number;
  ratio: number;
  pass: boolean;
  unresolved?: string;
}
export interface OpacityUsage {
  utility: string;
  fg: string;
  alpha: number;
}
export interface GroupSelfContrastHit {
  token: string;
  classText: string;
}
export interface GroupSelfContrastResult {
  file: string;
  token: string;
  classText: string;
  ratio: number;
  pass: boolean;
}
export const INDEX_CSS: string;
export const SRC_DIR: string;
export const TOKEN_PAIRS: readonly { name: string; fg: string; bg: string; floor: number }[];
export const OPACITY_VARIANT_PAIRS: readonly { utility: string; fg: string; bg: string; floor: number }[];
export const SEMANTIC_TEXT_TOKENS: readonly string[];
export const FILL_TOKENS_WITH_FOREGROUND: readonly string[];
export const DEFAULT_PALETTE: string;
export const GLASS_TEXT: Readonly<Record<'glass' | 'amber glass' | 'canopy', readonly string[]>>;
export function paletteNames(css: string): string[];
export function parseScopedTokens(css: string, palette?: string): ScopedTokens;
export function parseScopedNumbers(css: string): Record<'root' | 'dark', Record<string, number>>;
export function evaluateGlass(css: string, palette?: string): { results: PairResult[]; failures: PairResult[] };
export function parseHslTriple(value: string): [number, number, number] | null;
export function hslToRgb(hsl: [number, number, number]): [number, number, number];
export function relativeLuminance(rgb: [number, number, number]): number;
export function contrastRatio(a: [number, number, number], b: [number, number, number]): number;
export function contrastRatioWithAlpha(fg: [number, number, number], bg: [number, number, number], alpha: number): number;
export function evaluatePairs(scopes: ScopedTokens): { results: PairResult[]; failures: PairResult[] };
export function scanOpacityVariants(source: string): OpacityUsage[];
export function evaluateOpacityVariants(scopes: ScopedTokens, usages: OpacityUsage[]): { results: PairResult[]; failures: PairResult[]; uncovered: OpacityUsage[] };
export function scanGroupSelfContrast(source: string): GroupSelfContrastHit[];
export function evaluateGroupSelfContrast(sourceFiles: string[]): { results: GroupSelfContrastResult[]; failures: GroupSelfContrastResult[] };
export function lintContrastFloor(cssText: string): { results: PairResult[]; failures: PairResult[] };
export function lintOpacityVariants(cssText: string, sourceFiles: string[]): { results: PairResult[]; failures: PairResult[]; uncovered: OpacityUsage[] };
export function listSourceFiles(dir: string): string[];
