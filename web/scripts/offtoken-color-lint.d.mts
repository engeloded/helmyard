// Type declarations for the off-token color lint (consumed by the vitest suite).
// The implementation lives in the sibling .mjs (plain ESM, no emit). Mirrors
// contrast-floor-lint.d.mts's shape/convention for the OTHER standalone lint script.
export interface Violation {
  file: string;
  token: string;
  /** The literal's stable structural anchor (see anchorForNode / violationHash). */
  anchor: string;
  /** 0-based index of this token WITHIN its {file, anchor} (see violationHash). */
  occurrence: number;
  hash: string;
}
export const SRC_DIR: string;
export const ALLOWLIST_PATH: string;
export const TAILWIND_PALETTES: readonly string[];
export function findOffTokenColors(text: string): string[];
export function violationHash(
  relPath: string,
  anchor: string,
  token: string,
  occurrence: number,
): string;
export function anchorForNode(node: unknown): string;
export function toRelPosix(root: string, abs: string): string;
export function collectLiteralContexts(
  filePath: string,
  source: string,
): { text: string; anchor: string }[];
export function collectLiteralTexts(filePath: string, source: string): string[];
export function findFileViolations(
  absPath: string,
  relPath: string,
): { token: string; anchor: string; occurrence: number; hash: string }[];
export function listLintedFiles(dir: string): string[];
export function collectTreeViolations(srcDir: string, root: string): Violation[];
export function classifyOfftokenCheck(args: {
  currentHashes: Set<string>;
  allowlist: Set<string>;
}): { ok: boolean; missing: string[]; message: string };
