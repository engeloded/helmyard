export function isStatusBox(classes: string): boolean;
export function findInSource(file: string, source: string): { boxes: { line: number; classes: string }[]; looks: { line: number; classes: string }[] };
export function lintStatusBoxes(src: string): string[];
