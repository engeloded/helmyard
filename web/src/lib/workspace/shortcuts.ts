/** What the keys, the buttons and the menus of a window ask of its tabs and panes. Their keys are in
 *  lib/keys/registry.ts. */
export const COMMANDS = [
  'split right', 'split down', 'new tab', 'reopen', 'close', 'close ended', 'enlarge',
  'left', 'right', 'up', 'down', 'next', 'previous', 'next tab', 'previous tab',
  'to a new tab', 'to a new window',
  'tab 1', 'tab 2', 'tab 3', 'tab 4', 'tab 5', 'tab 6', 'tab 7', 'tab 8', 'tab 9',
] as const
export type Command = (typeof COMMANDS)[number]
