import { isMac } from '@/lib/platform'

/** What the keys, the buttons and the menus of a window ask of its tabs and panes. */
export const COMMANDS = [
  'split right', 'split down', 'new tab', 'reopen', 'close', 'enlarge',
  'left', 'right', 'up', 'down', 'next', 'previous',
  'to a new tab', 'to a new window',
  'tab 1', 'tab 2', 'tab 3', 'tab 4', 'tab 5', 'tab 6', 'tab 7', 'tab 8', 'tab 9',
] as const
export type Command = (typeof COMMANDS)[number]

/** Where a key was pressed. VS Code has uses of its own for some of the keys. */
export type KeyPlace = 'page' | 'editor'

// By the place of the key, so that they are the same on every keyboard. Alt alone belongs to the shell and
// to the agents. On a Mac, Option writes characters, also with Shift, and with Ctrl it writes none.
const KEYS: Record<string, Command> = {
  KeyD: 'split right', KeyS: 'split down', KeyT: 'new tab', KeyZ: 'reopen', KeyW: 'close', Enter: 'enlarge',
  BracketRight: 'next', BracketLeft: 'previous',
}
const ARROWS: Record<string, Command> = { ArrowLeft: 'left', ArrowRight: 'right', ArrowUp: 'up', ArrowDown: 'down' }

type Keys = Pick<KeyboardEvent, 'code' | 'altKey' | 'shiftKey' | 'ctrlKey' | 'metaKey'> & Partial<Pick<KeyboardEvent, 'getModifierState'>>

/** Alt+Shift, and Ctrl+Option on a Mac. AltGr writes characters. */
function isOurs(event: Keys, mac: boolean): boolean {
  if (!event.altKey || event.metaKey) return false
  // Firefox on a Mac calls Option AltGraph.
  return mac ? event.ctrlKey && !event.shiftKey : event.shiftKey && !event.ctrlKey && !event.getModifierState?.('AltGraph')
}

/** The command of a key, if it has one there. VS Code has its own use for these arrows. The brackets go
 *  from pane to pane everywhere. */
export function commandOf(event: Keys, place: KeyPlace, mac = isMac()): Command | null {
  if (!isOurs(event, mac)) return null
  const { code } = event
  if (Object.hasOwn(ARROWS, code)) return place === 'editor' ? null : ARROWS[code]
  const digit = /^Digit([1-9])$/.exec(code)?.[1]
  if (digit) return `tab ${digit}` as Command
  return Object.hasOwn(KEYS, code) ? KEYS[code] : null
}

/** How a shortcut is written on the user's keyboard. */
export const keysOf = (key: string, mac = isMac()) => (mac ? `⌃⌥${key}` : `Alt+Shift+${key}`)
