import { partsOf } from './chord'
import type { Keyboard } from './rules'

// The keys that a browser or the system has for itself. From Chromium's IsReservedCommandOrKey: in a tab the
// browser keeps these, and the window of an installed app gets them. Firefox and Safari are alike.

const BROWSER: Record<Keyboard, readonly string[]> = {
  mac: [
    'Mod+KeyT', 'Mod+KeyW', 'Mod+KeyN', 'Mod+Shift+KeyT', 'Mod+Shift+KeyW', 'Mod+Shift+KeyN', 'Mod+Alt+ArrowLeft', 'Mod+Alt+ArrowRight',
    'Mod+Shift+BracketLeft', 'Mod+Shift+BracketRight', 'Ctrl+Tab', 'Ctrl+Shift+Tab',
  ],
  other: ['Mod+KeyT', 'Mod+KeyW', 'Mod+KeyN', 'Mod+Shift+KeyT', 'Mod+Shift+KeyW', 'Mod+Shift+KeyN', 'Mod+Tab', 'Mod+Shift+Tab', 'Mod+PageUp', 'Mod+PageDown'],
}

const SYSTEM: Record<Keyboard, readonly string[]> = {
  mac: ['Mod+Tab', 'Mod+Space', 'Mod+KeyQ', 'Mod+KeyH', 'Mod+KeyM', 'Mod+Shift+Digit3', 'Mod+Shift+Digit4', 'Mod+Shift+Digit5', 'Mod+Backquote'],
  other: ['Alt+Tab', 'Alt+Shift+Tab', 'Alt+F4', 'Alt+Space'],
}

/** Who may take a key before SessionBay gets it, or whose key SessionBay would take; null for nobody known. */
export function warningOf(chord: string, keyboard: Keyboard): string | null {
  if (SYSTEM[keyboard].includes(chord)) return `${keyboard === 'mac' ? 'macOS' : 'Your system'} keeps this for itself, so it may do nothing here.`
  if (BROWSER[keyboard].includes(chord)) return 'The browser keeps this for itself in a tab. It works in the installed app.'
  const { modifiers, code } = partsOf(chord)
  const only = (modifier: string) => modifiers.length === 1 && modifiers[0] === modifier
  if (keyboard === 'mac' && modifiers.includes('Alt') && modifiers.every((one) => one === 'Alt' || one === 'Shift') && !/^(?:F\d+|Arrow.*)$/.test(code)) {
    return 'Option writes characters. This one can no longer be typed.'
  }
  if (only(keyboard === 'mac' ? 'Ctrl' : 'Mod') && /^Key|^Bracket|^Backslash/.test(code)) return 'Programs in a terminal use this too, and no longer get it.'
  return null
}
