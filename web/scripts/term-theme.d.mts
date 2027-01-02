import type { ITheme } from '@xterm/xterm'

export const jsonFile: string
export const cssFile: string
export function colours(name: string, mode: 'light' | 'dark'): { theme: Required<Omit<ITheme, 'extendedAnsi' | 'selectionForeground'>>; band: string; horizon: string[] }
export function terminalJson(): string
export function terminalCss(): string
