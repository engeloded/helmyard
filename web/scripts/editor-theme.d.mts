export const outFile: string
export function hex(hsl: [number, number, number]): string
export function editorColors(css?: string): Record<string, Record<'light' | 'dark', Record<string, string>>>
