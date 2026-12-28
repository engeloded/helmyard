import { isMac } from '@/lib/platform'

/** What the keys, the buttons and the menus of a window ask of its tabs and panes. */
export const COMMANDS = [
  'split right', 'split down', 'new tab', 'reopen', 'close', 'enlarge',
  'left', 'right', 'up', 'down', 'next', 'previous',
  'to a new tab', 'to a new window',
  'tab 1', 'tab 2', 'tab 3', 'tab 4', 'tab 5', 'tab 6', 'tab 7', 'tab 8', 'tab 9',
] as const
export type Command = (typeof COMMANDS)[number]

/** Where a key was pressed. A text box and VS Code have uses of their own for some of the keys. */
export type KeyPlace = 'page' | 'terminal' | 'text' | 'editor'

// By the place of the key, so that they are the same on every keyboard: on a Mac, Option writes other
// characters. Alt alone belongs to the shell and to the agents.
const KEYS: Record<string, Command> = {
  KeyD: 'split right', KeyS: 'split down', KeyT: 'new tab', KeyZ: 'reopen', KeyW: 'close', Enter: 'enlarge',
  BracketRight: 'next', BracketLeft: 'previous',
}
const ARROWS: Record<string, Command> = { ArrowLeft: 'left', ArrowRight: 'right', ArrowUp: 'up', ArrowDown: 'down' }

type Keys = Pick<KeyboardEvent, 'code' | 'altKey' | 'shiftKey' | 'ctrlKey' | 'metaKey'>

/** The command of a key, if it has one there. VS Code selects and copies lines with these arrows, and
 *  every text box of a Mac selects by words with them. The brackets go from pane to pane everywhere. */
export function commandOf({ code, altKey, shiftKey, ctrlKey, metaKey }: Keys, place: KeyPlace, mac = isMac()): Command | null {
  if (!altKey || !shiftKey || ctrlKey || metaKey) return null
  if (Object.hasOwn(ARROWS, code)) return place === 'editor' || (place === 'text' && mac) ? null : ARROWS[code]
  const digit = /^Digit([1-9])$/.exec(code)?.[1]
  if (digit) return `tab ${digit}` as Command
  return Object.hasOwn(KEYS, code) ? KEYS[code] : null
}

/** How a shortcut is written on the user's keyboard. */
export const keysOf = (key: string, mac = isMac()) => (mac ? `⌥⇧${key}` : `Alt+Shift+${key}`)

export function placeOf(target: EventTarget | null): KeyPlace {
  if (!(target instanceof Element)) return 'page'
  if (target.closest('[data-terminal]')) return 'terminal'
  return target.closest('input, textarea, [contenteditable]') ? 'text' : 'page'
}
