import { isMac } from './platform'

/** The keys of the command palette, as the user's keyboard names them. */
export const SHORTCUT = isMac() ? '⌘K' : 'Ctrl K'

/** Whether a key opens the command palette. Ctrl+K cuts the rest of the line in a shell, so within
 *  a terminal it needs Shift as well, and on a Mac, whose text boxes know it too, it is never meant. */
export function opensPalette(
  { key, ctrlKey, metaKey, altKey, shiftKey }: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'altKey' | 'shiftKey'>,
  inTerminal: boolean,
  mac = isMac(),
): boolean {
  if (key.toLowerCase() !== 'k' || altKey) return false
  return mac ? metaKey && !ctrlKey && !shiftKey : ctrlKey && !metaKey && shiftKey === inTerminal
}
