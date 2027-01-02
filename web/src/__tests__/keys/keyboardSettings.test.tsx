import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { KeyboardSettings } from '@/components/settings/keys/KeyboardSettings'
import { hearShortcuts } from '@/lib/keys/hear'
import { getChanged, NOTHING_CHANGED, setChanged } from '@/lib/keys/store'

const kept = vi.hoisted(() => ({ all: { mac: {}, other: {} } as Record<string, Record<string, unknown>>, fail: false }))
vi.mock('@/api/client', () => ({
  getShortcuts: async () => kept.all,
  changeShortcuts: async (keyboard: string, changes: Record<string, unknown> | null) => {
    if (kept.fail) throw new Error('the disk is full')
    const next = changes ? Object.fromEntries(Object.entries({ ...kept.all[keyboard], ...changes }).filter(([, keys]) => keys !== null)) : {}
    return (kept.all = { ...kept.all, [keyboard]: next })
  },
}))

const press = async (code: string, more: object = {}) =>
  act(async () => void fireEvent.keyDown(document.activeElement ?? document.body, { code, key: /^Key/.test(code) ? code.slice(3).toLowerCase() : code, ...more }))
const click = async (name: string | RegExp) => act(async () => void fireEvent.click(screen.getByRole('button', { name })))
const keysOf = (title: string) => within(screen.getByRole('listitem', { name: title })).queryAllByRole('button', { name: /^Remove/ }).map((one) => one.getAttribute('aria-label')!.replace(/^Remove (.*) from .*$/, '$1'))
const show = async () => act(async () => void render(<KeyboardSettings />))

beforeEach(() => {
  kept.all = { mac: {}, other: {} }
  kept.fail = false
  setChanged(NOTHING_CHANGED)
})
afterEach(() => vi.restoreAllMocks())

describe('the page of the shortcuts', () => {
  it('takes the keys that are pressed next, also those that SessionBay uses itself', async () => {
    const split = vi.fn()
    const stop = hearShortcuts([{ command: 'split right', act: split }])
    await show()
    await click('Add keys to Close the pane')
    expect(screen.getByText('Press the keys. Escape cancels.')).toBeInTheDocument()
    await press('ControlLeft', { key: 'Control', ctrlKey: true })
    expect(screen.getByText('Ctrl+…')).toBeInTheDocument()
    await press('KeyD', { altKey: true, shiftKey: true })
    expect(split).not.toHaveBeenCalled()
    expect(screen.getByRole('group')).toHaveTextContent('Alt+Shift+D is used by “Split right”.')
    await click('Move it here')
    expect(keysOf('Close the pane')).toEqual(['Alt+Shift+W', 'Alt+Shift+D'])
    expect(keysOf('Split right')).toEqual([])
    expect(within(screen.getByRole('listitem', { name: 'Split right' })).getByText('No keys')).toBeInTheDocument()
    expect(kept.all.other).toEqual({ close: ['Alt+Shift+KeyW', 'Alt+Shift+KeyD'], 'split right': [] })
    expect(screen.getByRole('button', { name: 'Add keys to Close the pane' })).toHaveFocus()
    expect(screen.getByRole('status')).toHaveTextContent('Alt+Shift+D is now a key of Close the pane.')
    // What is recorded is over, and the shortcuts act again.
    setChanged(NOTHING_CHANGED)
    await press('KeyD', { altKey: true, shiftKey: true })
    expect(split).toHaveBeenCalledTimes(1)
    stop()
  })

  it('refuses a letter alone, and leaves everything as it is on Escape', async () => {
    await show()
    await click('Add keys to New tab')
    await press('KeyG')
    expect(screen.getByRole('group')).toHaveTextContent('G Add Ctrl or Alt, or use F1 to F12.')
    await press('KeyC', { ctrlKey: true })
    expect(screen.getByRole('group')).toHaveTextContent('This is always Copy.')
    await press('Escape')
    expect(screen.queryByRole('group')).toBeNull()
    expect(getChanged()).toEqual(NOTHING_CHANGED)
    expect(screen.getByRole('button', { name: 'Add keys to New tab' })).toHaveFocus()
  })

  it('warns of a key that the browser keeps, and takes it', async () => {
    await show()
    await click('Add keys to New tab')
    await press('KeyT', { ctrlKey: true })
    expect(keysOf('New tab')).toEqual(['Alt+Shift+T', 'Ctrl+T'])
    expect(screen.getByText(/^Ctrl\+T: The browser keeps this for itself in a tab/)).toBeInTheDocument()
  })

  it('removes and resets, one or all', async () => {
    await show()
    expect(screen.queryByRole('button', { name: 'Reset all' })).toBeNull()
    await click('Remove Alt+Shift+W from Close the pane')
    await click('Remove Alt+Shift+T from New tab')
    expect(keysOf('Close the pane')).toEqual([])
    await click('Reset the keys of Close the pane')
    expect(keysOf('Close the pane')).toEqual(['Alt+Shift+W'])
    await click('Reset all')
    await act(async () => void fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Reset all' })))
    expect(keysOf('New tab')).toEqual(['Alt+Shift+T'])
    expect(kept.all.other).toEqual({})
  })

  it('says when a change was not saved, and takes it back', async () => {
    await show()
    kept.fail = true
    await click('Remove Alt+Shift+W from Close the pane')
    expect(await screen.findByRole('alert')).toHaveTextContent('That was not saved: the disk is full')
    expect(keysOf('Close the pane')).toEqual(['Alt+Shift+W'])
  })

  it('finds a command by its name or its keys', async () => {
    await show()
    const filter = (value: string) => fireEvent.change(screen.getByRole('searchbox'), { target: { value } })
    const rows = () => screen.getAllByRole('listitem').map((one) => one.getAttribute('aria-label')).filter(Boolean)
    filter('split')
    expect(rows()).toEqual(['Split right', 'Split down'])
    filter('ctrl + k')
    expect(rows()).toEqual(['Search or start anything'])
    filter('no such thing')
    expect(screen.getByText('No command has that name or those keys.')).toBeInTheDocument()
  })

  it('shows the other keyboard, whose keys cannot be pressed here', async () => {
    await show()
    fireEvent.click(screen.getByRole('radio', { name: 'Mac' }))
    expect(keysOf('Split right')).toEqual(['Command+D', 'Control+Option+D'])
    expect(screen.queryByRole('button', { name: /^Add keys/ })).toBeNull()
    expect(screen.getByText(/the keys marked “app” stay with the browser/)).toBeInTheDocument()
    await click('Remove Command+D from Split right')
    expect(kept.all.mac).toEqual({ 'split right': ['Ctrl+Alt+KeyD'] })
  })
})
