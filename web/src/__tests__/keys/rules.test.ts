import { describe, expect, it } from 'vitest'
import { isChord } from '@/lib/keys/chord'
import { FIXED, SHORTCUTS, shortcutOf } from '@/lib/keys/registry'
import { addition, chordIn, counts, fixedUseOf, keysOf, leftByEditor, notesOn, readChanged, refusalOf, usersOf, type Keyboard } from '@/lib/keys/rules'
import { warningOf } from '@/lib/keys/taken'
import { COMMANDS } from '@/lib/workspace/shortcuts'

const KEYBOARDS: Keyboard[] = ['mac', 'other']
const TAB = { installed: false, terminal: false }

describe('the first keys', () => {
  it.each(KEYBOARDS)('can be read and pressed, and no two in the same place are alike: %s', (keyboard) => {
    for (const one of SHORTCUTS) {
      for (const key of one[keyboard]) {
        expect(isChord(chordIn(key), keyboard === 'mac'), key).toBe(true)
        expect(refusalOf(chordIn(key), keyboard), key).toBeNull()
        expect(usersOf(key, one.id, {}, keyboard).same, key).toEqual([])
      }
      expect(notesOn(one, {}, keyboard)).toEqual([])
    }
    for (const { [keyboard]: chords } of FIXED) for (const chord of chords) expect(isChord(chord, keyboard === 'mac'), chord).toBe(true)
  })

  it('are there for every command of the tabs that has keys, and each has one name', () => {
    const ids = SHORTCUTS.map(({ id }) => id)
    // That one follows the end of a session, and nobody asks for it by a key.
    expect(COMMANDS.filter((command) => !(ids as string[]).includes(command))).toEqual(['close ended'])
    expect(new Set(ids).size).toBe(ids.length)
    expect(new Set(SHORTCUTS.map(({ title }) => title)).size).toBe(ids.length)
  })

  it('ask a tab of a browser on a Mac for nothing that it keeps, and leave its own tabs alone', () => {
    const inTab = SHORTCUTS.flatMap(({ mac }) => mac.filter((key) => counts(key, TAB)).map(chordIn))
    expect(inTab.filter((chord) => warningOf(chord, 'mac'))).toEqual([])
    expect(inTab.filter((chord) => /^Mod\+Digit/.test(chord))).toEqual([])
    // Each that is used often has one there without Control and Option together.
    for (const id of ['split right', 'split down', 'new tab', 'close', 'enlarge', 'next', 'previous', 'tab 1', 'tab 9'] as const) {
      expect(shortcutOf(id).mac.some((key) => counts(key, TAB) && !key.startsWith('Ctrl+Alt+')), id).toBe(true)
    }
  })

  it('keep Control and Option on a Mac', () => {
    for (const { id, group, mac, other } of SHORTCUTS) {
      if (group !== 'Tabs and panes' || id === 'rename tab' || other.length === 0) continue
      expect(mac.at(-1), id).toBe(other[0].replace('Alt+Shift', 'Ctrl+Alt'))
    }
  })
})

describe('the keys of the user', () => {
  it('take the place of the first ones, also when there are none', () => {
    expect(keysOf('close', {}, 'other')).toEqual(['Alt+Shift+KeyW'])
    expect(keysOf('close', { close: ['F8'] }, 'other')).toEqual(['F8'])
    expect(keysOf('close', { close: [] }, 'other')).toEqual([])
  })

  it('are read again with what is not known left out', () => {
    expect(readChanged({ close: ['F8', 'nonsense', 3, 'Ctrl+KeyD', 'app:Mod+KeyT'], gone: ['F9'], reopen: 'F7', constructor: [] }, 'other')).toEqual({ close: ['F8', 'app:Mod+KeyT'] })
    expect(readChanged({ close: ['Ctrl+KeyD'] }, 'mac')).toEqual({ close: ['Ctrl+KeyD'] })
    for (const raw of [null, [], 'text', 3]) expect(readChanged(raw, 'mac')).toEqual({})
  })

  it('count where their word says', () => {
    expect(counts('app:Mod+KeyT', TAB)).toBe(false)
    expect(counts('app:Mod+KeyT', { ...TAB, installed: true })).toBe(true)
    expect([counts('page:F6', TAB), counts('page:F6', { ...TAB, terminal: true })]).toEqual([true, false])
    expect([counts('terminal:F6', TAB), counts('terminal:F6', { ...TAB, terminal: true })]).toEqual([false, true])
  })
})

describe('two commands with the same keys', () => {
  it('clash in the same place, and may share them in different ones', () => {
    expect(usersOf('Mod+Shift+Enter', 'enlarge', {}, 'mac')).toMatchObject({ same: [], elsewhere: [{ id: 'full screen' }] })
    expect(usersOf('Mod+KeyD', 'close', {}, 'mac').same.map(({ id }) => id)).toEqual(['split right'])
    expect(usersOf('Mod+KeyD', 'close', { 'split right': [] }, 'mac').same).toEqual([])
    // One half of the palette's keys is for terminals, the other for all else.
    expect(usersOf('terminal:Mod+KeyK', 'close', {}, 'other').same).toEqual([])
    expect(usersOf('Mod+KeyK', 'close', {}, 'other').same.map(({ id }) => id)).toEqual(['palette'])
  })

  it('give them to the one that asked last', () => {
    expect(addition('close', 'Mod+KeyD', {}, 'mac')).toEqual({
      'split right': ['Ctrl+Alt+KeyD'], close: ['app:Mod+KeyW', 'Mod+Shift+KeyX', 'Ctrl+Alt+KeyW', 'Mod+KeyD'],
    })
    // Asked for by the user, it counts in a tab too.
    expect(addition('tab 3', 'Mod+Digit3', {}, 'mac')).toEqual({ 'tab 3': ['Ctrl+Digit3', 'Ctrl+Alt+Digit3', 'Mod+Digit3'] })
  })

  it('are told apart to the user', () => {
    const both = { close: ['Mod+KeyD'], 'split right': ['Mod+KeyD'] }
    expect(notesOn(shortcutOf('close'), both, 'mac')).toEqual(['⌘D is also “Split right”. Only one of them gets it.'])
    expect(notesOn(shortcutOf('close'), { close: ['Mod+KeyF'] }, 'other')[1]).toContain('also “Find in the terminal”')
  })
})

describe('what cannot be a key, or may not work', () => {
  it('is refused without a modifier, and where it copies or pastes', () => {
    expect(refusalOf('KeyD', 'mac')).toContain('⌘')
    expect(refusalOf('Shift+KeyD', 'other')).toContain('Ctrl')
    expect(refusalOf('Shift+F2', 'other')).toBeNull()
    expect(refusalOf('Mod+KeyC', 'mac')).toBe('This is always Copy.')
    expect(fixedUseOf('Mod+Shift+KeyV', 'other')).toBe('Paste')
    expect(fixedUseOf('Mod+Shift+KeyV', 'mac')).toBeUndefined()
  })

  it('is warned of', () => {
    expect(warningOf('Mod+KeyT', 'mac')).toContain('installed app')
    expect(warningOf('Mod+KeyQ', 'mac')).toContain('macOS')
    expect(warningOf('Mod+KeyQ', 'other')).not.toContain('macOS')
    expect(warningOf('Alt+KeyL', 'mac')).toContain('writes characters')
    expect(warningOf('Mod+KeyD', 'other')).toContain('terminal')
    expect(warningOf('Alt+Shift+KeyM', 'other')).toBeNull()
  })

  it('is left to VS Code', () => {
    expect(['Ctrl+Alt+KeyD', 'Alt+Shift+KeyD'].every(leftByEditor)).toBe(true)
    expect(['Mod+KeyD', 'Mod+Alt+KeyT', 'Ctrl+Digit1', 'Alt+Shift+ArrowLeft', 'F8'].some(leftByEditor)).toBe(false)
  })
})

describe('the commands without first keys', () => {
  it('are there for the user to give them some', () => {
    for (const id of ['to a new tab', 'to a new window'] as const) {
      expect([shortcutOf(id).mac, shortcutOf(id).other]).toEqual([[], []])
    }
  })

  it('leave New window its keys: of the browser in a tab on a Mac', () => {
    expect(shortcutOf('new window').mac).toEqual(['app:Mod+KeyN', 'Ctrl+Alt+KeyN'])
    expect(shortcutOf('new window').other).toEqual(['Alt+Shift+KeyN'])
  })
})
