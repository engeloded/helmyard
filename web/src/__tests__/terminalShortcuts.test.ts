import { afterEach, describe, expect, it, vi } from 'vitest'
import { attachTerminalShortcuts } from '../components/advanced/terminalShortcuts'
import { NOTHING_CHANGED, setChanged } from '../lib/keys/store'

describe('the shortcuts of the terminal', () => {
  afterEach(() => document.body.replaceChildren())

  it('are the dialog\'s keys while one is open over it', () => {
    const onFind = vi.fn()
    const toggle = vi.fn()
    const detach = attachTerminalShortcuts({ onFind, fullscreen: () => toggle })
    const press = (init: KeyboardEventInit) => {
      const event = new KeyboardEvent('keydown', { cancelable: true, bubbles: true, ...init })
      document.body.dispatchEvent(event)
      return event.defaultPrevented
    }
    const all = [{ key: 'f', ctrlKey: true }, { key: 'F11' }, { key: 'Enter', ctrlKey: true, shiftKey: true }]
    expect(all.map(press)).toEqual([true, true, true])
    for (const role of ['dialog', 'alertdialog']) {
      const dialog = document.createElement('div')
      dialog.setAttribute('role', role)
      document.body.replaceChildren(dialog)
      expect(all.map(press)).toEqual([false, false, false])
    }
    expect(onFind).toHaveBeenCalledTimes(1)
    expect(toggle).toHaveBeenCalledTimes(2)
    detach()
  })

  it('jump with the keys that the user chose, again while held, and leave other text fields theirs', () => {
    const go = vi.fn()
    let isAny = true
    const detach = attachTerminalShortcuts({ onFind: vi.fn(), jumps: { canGo: () => isAny, go }, fullscreen: () => null })
    const press = (key: string, more: KeyboardEventInit = {}, at: Element = document.body) => {
      const event = new KeyboardEvent('keydown', { key, code: key, cancelable: true, bubbles: true, ...more })
      at.dispatchEvent(event)
      return event.defaultPrevented
    }
    expect([press('ArrowUp', { ctrlKey: true }), press('ArrowDown', { ctrlKey: true, repeat: true })]).toEqual([true, true])
    expect(go.mock.calls).toEqual([[-1], [1]])
    const field = document.body.appendChild(document.createElement('textarea'))
    expect(press('ArrowUp', { ctrlKey: true }, field)).toBe(false)
    setChanged({ mac: {}, other: { 'previous message': ['F8'] } })
    expect([press('ArrowUp', { ctrlKey: true }), press('F8')]).toEqual([false, true])
    isAny = false
    expect(press('F8')).toBe(false)
    expect(go).toHaveBeenCalledTimes(3)
    setChanged(NOTHING_CHANGED)
    detach()
  })
})
