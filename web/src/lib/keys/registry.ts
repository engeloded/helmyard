import type { Command } from '@/lib/workspace/shortcuts'

// Every command of the app that has keys, with those that it has until the user gives it others.

export type KeyCommand = Command | 'new window' | 'palette' | 'sidebar' | 'shortcuts' | 'rename tab' | 'find' | 'full screen' | 'previous message' | 'next message' | 'send now'

export type Group = 'Tabs and panes' | 'Everywhere' | 'Terminal' | 'Chat'
export const GROUPS: readonly Group[] = ['Tabs and panes', 'Everywhere', 'Terminal', 'Chat']

/** Where a command is heard. In the same place no two have the same key, and a smaller place goes before the
 *  window around it. */
export type Place = 'window' | 'tab' | 'terminal' | 'chat'

/** A chord, with a word before it where it does not always count: "app:Mod+KeyT" only in the installed
 *  app, since a browser keeps it in a tab; "page:F6" not in a terminal; "terminal:…" only there. */
export type Key = string

export interface Shortcut {
  id: KeyCommand
  title: string
  group: Group
  place: Place
  mac: readonly Key[]
  other: readonly Key[]
}

const inTabs = (id: Command | 'new window', title: string, mac: Key[], other: Key[]): Shortcut => ({ id, title, group: 'Tabs and panes', place: 'window', mac, other })

const towards = (id: 'left' | 'right' | 'up' | 'down', title: string, arrow: string) =>
  inTabs(id, title, [`app:Mod+Alt+${arrow}`, `Ctrl+Alt+${arrow}`], [`Alt+Shift+${arrow}`])

const DIGITS = [1, 2, 3, 4, 5, 6, 7, 8, 9] as const

export const SHORTCUTS: readonly Shortcut[] = [
  inTabs('split right', 'Split right', ['Mod+KeyD', 'Ctrl+Alt+KeyD'], ['Alt+Shift+KeyD']),
  inTabs('split down', 'Split down', ['Mod+Shift+KeyD', 'Ctrl+Alt+KeyS'], ['Alt+Shift+KeyS']),
  inTabs('enlarge', 'Enlarge the pane, and back', ['Mod+Shift+Enter', 'Ctrl+Alt+Enter'], ['Alt+Shift+Enter']),
  inTabs('close', 'Close the pane', ['app:Mod+KeyW', 'Mod+Shift+KeyX', 'Ctrl+Alt+KeyW'], ['Alt+Shift+KeyW']),
  inTabs('reopen', 'Bring back what was closed', ['app:Mod+Shift+KeyT', 'Ctrl+Alt+KeyZ'], ['Alt+Shift+KeyZ']),
  inTabs('previous', 'Previous pane', ['Mod+BracketLeft', 'Ctrl+Alt+BracketLeft'], ['Alt+Shift+BracketLeft']),
  inTabs('next', 'Next pane', ['Mod+BracketRight', 'Ctrl+Alt+BracketRight'], ['Alt+Shift+BracketRight']),
  towards('left', 'Pane on the left', 'ArrowLeft'),
  towards('right', 'Pane on the right', 'ArrowRight'),
  towards('up', 'Pane above', 'ArrowUp'),
  towards('down', 'Pane below', 'ArrowDown'),
  inTabs('new tab', 'New tab', ['app:Mod+KeyT', 'Mod+Alt+KeyT', 'Ctrl+Alt+KeyT'], ['Alt+Shift+KeyT']),
  inTabs('new window', 'New window', ['app:Mod+KeyN', 'Ctrl+Alt+KeyN'], ['Alt+Shift+KeyN']),
  // No keys until the user gives them some.
  inTabs('to a new tab', 'Move the pane to a new tab', [], []),
  inTabs('to a new window', 'Move the pane to a new window', [], []),
  inTabs('previous tab', 'Previous tab', ['app:Mod+Shift+BracketLeft'], []),
  inTabs('next tab', 'Next tab', ['app:Mod+Shift+BracketRight'], []),
  ...DIGITS.map((n) => inTabs(`tab ${n}`, `Tab ${n}`, [`app:Mod+Digit${n}`, `Ctrl+Digit${n}`, `Ctrl+Alt+Digit${n}`], [`Alt+Shift+Digit${n}`])),
  { id: 'rename tab', title: 'Rename the tab that has the focus', group: 'Tabs and panes', place: 'tab', mac: ['F2'], other: ['F2'] },
  // Ctrl+K cuts the rest of the line in a shell.
  { id: 'palette', title: 'Search or start anything', group: 'Everywhere', place: 'window', mac: ['Mod+KeyK'], other: ['page:Mod+KeyK', 'terminal:Mod+Shift+KeyK'] },
  { id: 'sidebar', title: 'To the list of sessions, and back', group: 'Everywhere', place: 'window', mac: ['page:F6'], other: ['page:F6'] },
  { id: 'shortcuts', title: 'Open the keyboard shortcuts', group: 'Everywhere', place: 'window', mac: ['Mod+Slash'], other: ['page:Mod+Slash'] },
  { id: 'find', title: 'Find in the terminal', group: 'Terminal', place: 'terminal', mac: ['Mod+KeyF'], other: ['Mod+KeyF'] },
  { id: 'previous message', title: 'To the message before', group: 'Terminal', place: 'terminal', mac: ['Mod+ArrowUp'], other: ['Mod+ArrowUp'] },
  { id: 'next message', title: 'To the next message', group: 'Terminal', place: 'terminal', mac: ['Mod+ArrowDown'], other: ['Mod+ArrowDown'] },
  { id: 'full screen', title: 'Full screen, and back', group: 'Terminal', place: 'terminal', mac: ['Mod+Shift+Enter', 'F11'], other: ['F11', 'Mod+Shift+Enter'] },
  { id: 'send now', title: 'Send now, also what is queued', group: 'Chat', place: 'chat', mac: ['Mod+Enter', 'Ctrl+Enter'], other: ['Mod+Enter'] },
]

const BY_ID = new Map(SHORTCUTS.map((one) => [one.id, one]))
export const shortcutOf = (id: KeyCommand): Shortcut => BY_ID.get(id)!
export const isKeyCommand = (id: string): id is KeyCommand => BY_ID.has(id as KeyCommand)

/** What a browser, a text box or a dialog needs as it is: no command can have these, and the page of the
 *  shortcuts lists them. */
export const FIXED: readonly { title: string; mac: readonly string[]; other: readonly string[] }[] = [
  { title: 'Copy', mac: ['Mod+KeyC'], other: ['Mod+KeyC', 'Mod+Shift+KeyC', 'Mod+Insert'] },
  { title: 'Paste', mac: ['Mod+KeyV'], other: ['Mod+KeyV', 'Mod+Shift+KeyV', 'Shift+Insert'] },
  { title: 'Cut', mac: ['Mod+KeyX'], other: ['Mod+KeyX'] },
  { title: 'Select all', mac: ['Mod+KeyA'], other: ['Mod+KeyA'] },
  { title: 'Undo', mac: ['Mod+KeyZ'], other: ['Mod+KeyZ'] },
]
