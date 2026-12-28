import { describe, expect, it } from 'vitest'
import { idleCommands } from '@/lib/workspace/idle'
import { commandOf, keysOf } from '@/lib/workspace/shortcuts'
import { addPane, closePane, startWith } from '@/lib/workspace/state'

const press = (code: string, more: object = {}) => ({ code, altKey: true, shiftKey: true, ctrlKey: false, metaKey: false, ...more })
const pressOnMac = (code: string, more: object = {}) => press(code, { shiftKey: false, ctrlKey: true, ...more })

describe('the keys of tabs and panes', () => {
  it('need Alt and Shift, and go by the place of the key', () => {
    expect(commandOf(press('KeyD'), 'page', false)).toBe('split right')
    expect(commandOf(press('KeyS'), 'editor', false)).toBe('split down')
    expect(commandOf(press('Digit3'), 'page', false)).toBe('tab 3')
    expect(commandOf(press('Digit0'), 'page', false)).toBeNull()
    expect(commandOf(press('KeyD', { shiftKey: false }), 'page', false)).toBeNull()
    expect(commandOf(press('constructor'), 'page', false)).toBeNull()
  })

  it('are never those that write a character: AltGr, and Option on a Mac', () => {
    // AltGr is Ctrl and Alt on Windows, and a state of its own elsewhere.
    expect(commandOf(press('KeyD', { ctrlKey: true }), 'page', false)).toBeNull()
    expect(commandOf(press('KeyD', { getModifierState: (key: string) => key === 'AltGraph' }), 'page', false)).toBeNull()
    // A backslash in German, a bracket in French, capitals in Polish.
    for (const code of ['Digit7', 'Digit5', 'KeyS', 'KeyZ', 'BracketLeft', 'ArrowLeft']) expect(commandOf(press(code), 'page', true)).toBeNull()
  })

  it('are Ctrl and Option on a Mac', () => {
    expect(commandOf(pressOnMac('KeyS'), 'page', true)).toBe('split down')
    // Firefox calls Option so there.
    expect(commandOf(pressOnMac('Digit7', { getModifierState: () => true }), 'page', true)).toBe('tab 7')
    expect(commandOf(pressOnMac('KeyS', { shiftKey: true }), 'page', true)).toBeNull()
    expect(commandOf(pressOnMac('KeyS', { metaKey: true }), 'page', true)).toBeNull()
    expect(commandOf(pressOnMac('KeyS'), 'page', false)).toBeNull()
  })

  it('leave the arrows to VS Code', () => {
    expect(commandOf(press('ArrowLeft'), 'page', false)).toBe('left')
    expect(commandOf(press('ArrowLeft'), 'editor', false)).toBeNull()
    expect(commandOf(pressOnMac('ArrowLeft'), 'editor', true)).toBeNull()
    expect(commandOf(pressOnMac('BracketRight'), 'editor', true)).toBe('next')
  })

  it('are written as the keyboard has them', () => {
    expect([keysOf('D', false), keysOf('D', true)]).toEqual(['Alt+Shift+D', '⌃⌥D'])
  })
})

describe('the commands that would change nothing', () => {
  it('are all but new ones for a page alone', () => {
    const idle = idleCommands(startWith('/'), 2)
    expect(idle).toEqual(expect.arrayContaining(['reopen', 'close', 'enlarge', 'left', 'next', 'tab 1', 'tab 7']))
    for (const command of ['split right', 'split down', 'new tab']) expect(idle).not.toContain(command)
  })

  it('go by the place of the pane', () => {
    const two = addPane(startWith('/'), '/history', 'right', 2)
    expect(idleCommands(two, 2)).toEqual(['reopen', 'left', 'up', 'down', 'tab 2', 'tab 3', 'tab 4', 'tab 5', 'tab 6', 'tab 7', 'tab 8', 'tab 9'])
    expect(idleCommands(two, 3)).toContain('right')
    expect(idleCommands(two, 3)).not.toContain('left')
    expect(idleCommands(closePane(two, 3), 2)).not.toContain('reopen')
  })
})
