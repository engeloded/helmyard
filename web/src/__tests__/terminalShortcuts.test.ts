import { afterEach, describe, expect, it, vi } from 'vitest'
import { attachTerminalShortcuts } from '../components/advanced/terminalShortcuts'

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
})
