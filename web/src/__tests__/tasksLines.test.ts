import { afterEach, describe, expect, it, vi } from 'vitest'
import { LineStore } from '../lib/tasks/lines'

const busy = { change: { key: 'A-1', field: 'title', from: 'a', to: 'b' }, text: 'b', first: 'a', error: '', busy: true }

describe('the wait for lines that are being saved', () => {
  afterEach(() => void vi.useRealTimers())

  it('ends after its limit, but not while a question is open', async () => {
    vi.useFakeTimers()
    const store = new LineStore()
    store.of('b', 'A-1').set('title', busy)
    let isAsking = true
    const over = vi.fn()
    void store.settled(100, () => isAsking).then(over)
    await vi.advanceTimersByTimeAsync(1000)
    expect(over).not.toHaveBeenCalled()
    expect(store.isLeaving()).toBe(true)
    isAsking = false
    await vi.advanceTimersByTimeAsync(200)
    expect(over).toHaveBeenCalled()
    expect(store.isLeaving()).toBe(false)
  })

  it('ends at once where nothing is on its way', async () => {
    const store = new LineStore()
    await store.settled(60_000, () => false)
    expect(store.isLeaving()).toBe(false)
  })
})
