import { describe, expect, it } from 'vitest'
import { chordOf, heldOf, isChord, letterOf, printChord, sayChord } from '@/lib/keys/chord'

const NONE = { altKey: false, shiftKey: false, ctrlKey: false, metaKey: false }
const mac = (code: string, key: string, more: object = {}) => chordOf({ ...NONE, code, key, ...more }, true)
const pc = (code: string, key: string, more: object = {}) => chordOf({ ...NONE, code, key, ...more }, false)
const cmd = { metaKey: true }
const ctrl = { ctrlKey: true }

describe('what was pressed', () => {
  it('names the modifiers in one order', () => {
    expect(mac('KeyD', 'D', { metaKey: true, ctrlKey: true, altKey: true, shiftKey: true })).toBe('Mod+Ctrl+Alt+Shift+KeyD')
    expect(mac('KeyD', 'd', ctrl)).toBe('Ctrl+KeyD')
    expect(pc('KeyD', 'd', ctrl)).toBe('Mod+KeyD')
    expect(pc('F6', 'F6')).toBe('F6')
    expect(pc('NumpadEnter', 'Enter', ctrl)).toBe('Mod+Enter')
    expect(heldOf({ ...NONE, code: 'ShiftLeft', key: 'Shift', metaKey: true, shiftKey: true }, true)).toEqual(['Mod', 'Shift'])
  })

  it('is nothing for a modifier alone, the Windows key, and keys that no command can have', () => {
    expect(mac('MetaLeft', 'Meta', cmd)).toBeNull()
    expect(pc('KeyD', 'd', cmd)).toBeNull()
    expect(mac('Escape', 'Escape')).toBeNull()
    expect(pc('Numpad3', '3', ctrl)).toBeNull()
  })

  it('goes by the letter, and by the place where the keyboard types another alphabet', () => {
    expect(mac('KeyD', 'ג', cmd)).toBe('Mod+KeyD')
    expect(mac('KeyW', "'", cmd)).toBe('Mod+KeyW') // Hebrew
    expect(mac('KeyQ', '/', cmd)).toBe('Mod+KeyQ')
    expect(pc('KeyK', 'л', ctrl)).toBe('Mod+KeyK')
    expect(mac('KeyQ', 'a', cmd)).toBe('Mod+KeyA') // French
    expect(mac('Comma', 'w', cmd)).toBe('Mod+KeyW') // Dvorak, whose comma is in the place of W
    expect(mac('KeyW', ',', cmd)).toBe('Mod+Comma')
    expect(letterOf({ key: 'C', code: 'KeyC' })).toBe('c')
    expect(letterOf({ key: 'Insert', code: 'Insert' })).toBe('')
  })

  it('goes by the place alone with Option or Alt, which write other characters', () => {
    expect(mac('KeyD', '∂', { ctrlKey: true, altKey: true })).toBe('Ctrl+Alt+KeyD')
    expect(mac('KeyT', '†', { metaKey: true, altKey: true })).toBe('Mod+Alt+KeyT')
    expect(mac('Digit7', '|', { ctrlKey: true, altKey: true })).toBe('Ctrl+Alt+Digit7')
    expect(pc('KeyZ', 'Y', { altKey: true, shiftKey: true })).toBe('Alt+Shift+KeyZ')
  })

  it('takes signs by their place, but never those that zoom the page', () => {
    expect(mac('BracketLeft', '[', cmd)).toBe('Mod+BracketLeft')
    expect(mac('BracketLeft', '{', { metaKey: true, shiftKey: true })).toBe('Mod+Shift+BracketLeft')
    expect(mac('BracketLeft', 'ü', cmd)).toBe('Mod+BracketLeft') // German
    expect(mac('BracketRight', '+', cmd)).toBe('Mod+Equal')
    expect(mac('Slash', '-', cmd)).toBe('Mod+Minus')
    expect(pc('Digit6', '-', ctrl)).toBe('Mod+Minus') // French
    expect(pc('Digit1', '&', ctrl)).toBe('Mod+Digit1')
    expect(mac('BracketLeft', ']', cmd)).toBe('Mod+BracketLeft') // Hebrew
    expect(mac('Slash', '.', cmd)).toBe('Mod+Slash')
    expect(mac('BracketLeft', '/', cmd)).toBe('Mod+Slash') // Dvorak
    expect(mac('Slash', 'z', cmd)).toBe('Mod+KeyZ')
    expect(mac('Minus', '[', cmd)).toBe('Mod+BracketLeft')
  })

  it('is never what AltGr writes, which Firefox on a Mac calls Option', () => {
    const altGraph = { getModifierState: (key: string) => key === 'AltGraph' }
    expect(pc('KeyD', 'D', { altKey: true, shiftKey: true, ...altGraph })).toBeNull()
    expect(pc('Digit7', '{', { altKey: true, ctrlKey: true, ...altGraph })).toBeNull()
    expect(mac('Digit7', '7', { altKey: true, ctrlKey: true, ...altGraph })).toBe('Ctrl+Alt+Digit7')
  })
})

describe('how keys are written', () => {
  it('is as the keyboard has them', () => {
    expect(['Mod+Shift+KeyD', 'Ctrl+Alt+ArrowLeft', 'Mod+Shift+Enter', 'Mod+BracketLeft', 'F11', 'Mod+Digit3'].map((chord) => printChord(chord, true))).toEqual(['⌘⇧D', '⌃⌥←', '⌘⇧↩', '⌘[', 'F11', '⌘3'])
    expect(['Alt+Shift+KeyD', 'Mod+Slash', 'Alt+Shift+ArrowUp', 'Mod+PageUp'].map((chord) => printChord(chord, false))).toEqual(['Alt+Shift+D', 'Ctrl+/', 'Alt+Shift+Up', 'Ctrl+Page Up'])
    expect(sayChord('Mod+Alt+ArrowLeft', true)).toBe('Command+Option+Left')
    expect(sayChord('Mod+Shift+KeyK', false)).toBe('Ctrl+Shift+K')
  })

  it('is checked before it is taken', () => {
    expect(isChord('Mod+Ctrl+Alt+Shift+KeyD', true)).toBe(true)
    for (const wrong of ['Ctrl+Slash', 'Shift+Mod+Slash', 'Mod+', 'Slashes', '', 'Mod+Escape', 'constructor']) expect(isChord(wrong, false)).toBe(false)
  })
})
