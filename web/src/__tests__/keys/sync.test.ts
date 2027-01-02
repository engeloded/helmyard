import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ get: vi.fn(), change: vi.fn() }))
vi.mock('@/api/client', () => ({ getShortcuts: api.get, changeShortcuts: api.change }))

const load = async () => ({ ...(await import('@/lib/keys/sync')), ...(await import('@/lib/keys/store')) })
const elsewhere = (value: object) => window.dispatchEvent(new StorageEvent('storage', { key: 'sessionbay-keys', newValue: JSON.stringify(value) }))

beforeEach(() => {
  vi.resetModules()
  localStorage.clear()
  api.get.mockReset().mockResolvedValue({ mac: {}, other: {} })
  api.change.mockReset()
})

describe('the keys and the server', () => {
  it('count before it answers, from what this browser kept', async () => {
    localStorage.setItem('sessionbay-keys', '{"other":{"close":["F8"]}}')
    const { getChanged, loadKeys } = await load()
    expect(getChanged().other).toEqual({ close: ['F8'] })
    api.get.mockRejectedValue(new Error('away'))
    await loadKeys()
    expect(getChanged().other).toEqual({ close: ['F8'] })
    api.get.mockResolvedValue({ mac: {}, other: { reopen: [] } })
    await loadKeys()
    expect(getChanged().other).toEqual({ reopen: [] })
    expect(localStorage.getItem('sessionbay-keys')).toBe('{"mac":{},"other":{"reopen":[]}}')
  })

  it('change at once, are sent in their order, and are taken back when refused', async () => {
    const { getChanged, changeKeys } = await load()
    api.change.mockResolvedValueOnce({ mac: {}, other: { close: ['F8'] } }).mockRejectedValueOnce(new Error('no'))
    const first = changeKeys('other', { close: ['F8'] })
    const second = changeKeys('other', { reopen: ['F9'] })
    expect(getChanged().other).toEqual({ close: ['F8'], reopen: ['F9'] })
    await Promise.all([first, second])
    expect(api.change.mock.calls).toEqual([['other', { close: ['F8'] }], ['other', { reopen: ['F9'] }]])
    expect(getChanged().other).toEqual({ close: ['F8'] })
  })

  it('send the first keys as no change, and a reset as one', async () => {
    const { getChanged, changeKeys } = await load()
    api.change.mockResolvedValue({ mac: {}, other: {} })
    await changeKeys('other', { close: ['Alt+Shift+KeyW'] })
    expect(api.change).toHaveBeenLastCalledWith('other', { close: null })
    await changeKeys('other', null)
    expect(api.change).toHaveBeenLastCalledWith('other', null)
    expect(getChanged()).toEqual({ mac: {}, other: {} })
  })

  it('are not overwritten by an older answer, nor by one from before another window changed them', async () => {
    const { getChanged, loadKeys } = await load()
    let answer!: (all: object) => void
    api.get.mockReturnValue(new Promise((resolve) => (answer = resolve)))
    const reading = loadKeys()
    elsewhere({ mac: {}, other: { close: ['F8'] } })
    answer({ mac: {}, other: {} })
    await reading
    expect(getChanged().other).toEqual({ close: ['F8'] })
  })
})
