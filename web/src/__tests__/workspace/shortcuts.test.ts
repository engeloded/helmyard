import { afterEach, describe, expect, it } from 'vitest'
import { commandOf, keysOf, placeOf } from '@/lib/workspace/shortcuts'

const press = (code: string, more: object = {}) => ({ code, altKey: true, shiftKey: true, ctrlKey: false, metaKey: false, ...more })

describe('the keys of tabs and panes', () => {
  afterEach(() => document.body.replaceChildren())

  it('need Alt and Shift, and go by the place of the key', () => {
    expect(commandOf(press('KeyD'), 'terminal')).toBe('split right')
    expect(commandOf(press('KeyS'), 'page')).toBe('split down')
    expect(commandOf(press('Digit3'), 'page')).toBe('tab 3')
    expect(commandOf(press('Digit0'), 'page')).toBeNull()
    expect(commandOf(press('KeyD', { shiftKey: false }), 'page')).toBeNull()
    // AltGr is Ctrl and Alt on Windows.
    expect(commandOf(press('KeyD', { ctrlKey: true }), 'page')).toBeNull()
    expect(commandOf(press('constructor'), 'page')).toBeNull()
  })

  it('leave the arrows to VS Code and to the text boxes of a Mac', () => {
    expect(commandOf(press('ArrowLeft'), 'terminal', true)).toBe('left')
    expect(commandOf(press('ArrowLeft'), 'text', false)).toBe('left')
    expect(commandOf(press('ArrowLeft'), 'text', true)).toBeNull()
    expect(commandOf(press('ArrowLeft'), 'editor', false)).toBeNull()
    expect(commandOf(press('BracketRight'), 'editor', true)).toBe('next')
  })

  it('know where they were pressed, and are written as the keyboard has them', () => {
    document.body.innerHTML = '<div data-terminal><textarea id="t"></textarea></div><input id="i"><p id="p"></p>'
    expect(placeOf(document.getElementById('t'))).toBe('terminal')
    expect(placeOf(document.getElementById('i'))).toBe('text')
    expect(placeOf(document.getElementById('p'))).toBe('page')
    expect(placeOf(window)).toBe('page')
    expect([keysOf('D', false), keysOf('D', true)]).toEqual(['Alt+Shift+D', '⌥⇧D'])
  })
})
