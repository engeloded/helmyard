import { afterEach, describe, expect, it, vi } from 'vitest'
import { hear, post, readFromPane, readToPane } from '@/lib/workspace/messages'

const from = (message: object) => ({ from: 'sessionbay', ...message })

describe('what a window and its panes say to each other', () => {
  afterEach(() => document.body.replaceChildren())

  it('is taken only in the words that are known', () => {
    expect(readFromPane(from({ kind: 'open', href: '/sessions/a', place: 'right', alongside: true, more: 1 }))).toEqual({ kind: 'open', href: '/sessions/a', place: 'right', alongside: true })
    expect(readFromPane(from({ kind: 'open', href: '', place: 'down' }))).toEqual({ kind: 'open', href: '', place: 'down' })
    expect(readFromPane(from({ kind: 'at', href: '/history' }))).toEqual({ kind: 'at', href: '/history', stepped: false })
    expect(readFromPane(from({ kind: 'title', title: 'x'.repeat(999) }))).toMatchObject({ title: 'x'.repeat(300) })
    expect(readFromPane(from({ kind: 'command', command: 'close' }))).toEqual({ kind: 'command', command: 'close' })
    expect(readFromPane(from({ kind: 'action', action: 'login' }))).toEqual({ kind: 'action', action: 'login' })
    expect(readFromPane(from({ kind: 'focus' }))).toEqual({ kind: 'focus' })
    expect(readFromPane(from({ kind: 'ended', href: '/sessions/a' }))).toEqual({ kind: 'ended', href: '/sessions/a' })
    expect(readFromPane(from({ kind: 'edits', within: '/settings' }))).toEqual({ kind: 'edits', within: '/settings' })
    expect(readFromPane(from({ kind: 'edits', within: null }))).toEqual({ kind: 'edits', within: null })
    expect(readFromPane(from({ kind: 'typing', typing: true }))).toEqual({ kind: 'typing', typing: true })
    for (const what of [null, 'pane', { href: '/history' }]) expect(readFromPane(from({ kind: 'drag', what }))).toEqual({ kind: 'drag', what })
    expect(readToPane(from({ kind: 'go', href: '/history', replace: true }))).toEqual({ kind: 'go', href: '/history', replace: true })
    expect(readToPane(from({ kind: 'focus' }))).toEqual({ kind: 'focus' })
    expect(readToPane(from({ kind: 'place', many: true, shown: true, idle: ['close', 'rm'], others: ['/sessions/a', 'https://evil.example'] }))).toEqual({ kind: 'place', many: true, enlarged: false, focused: false, shown: true, idle: ['close'], others: ['/sessions/a'] })
  })

  it('is left alone otherwise', () => {
    for (const bad of [null, 'open', {}, { kind: 'focus' }, from({}), from({ kind: 'open', href: 'https://evil.example', place: 'here' }), from({ kind: 'open', href: '/', place: 'left of it' }), from({ kind: 'ready', href: '/login' }), from({ kind: 'at' }), from({ kind: 'ended', href: 'https://evil.example' }), from({ kind: 'title' }), from({ kind: 'command', command: 'rm' }), from({ kind: 'action', action: 'x' }), from({ kind: 'edits', within: 'settings' }), from({ kind: 'drag' }), from({ kind: 'drag', what: 'tab' }), from({ kind: 'drag', what: { href: 'https://evil.example' } })]) {
      expect(readFromPane(bad)).toBeNull()
    }
    for (const bad of [null, from({ kind: 'go', href: '//evil.example' }), from({ kind: 'place' }), from({ kind: 'open' })]) expect(readToPane(bad)).toBeNull()
  })

  it('is heard from the one frame alone, and from this address', () => {
    const [mine, other] = [document.createElement('iframe'), document.createElement('iframe')]
    document.body.append(mine, other)
    const heard = vi.fn()
    const stop = hear(() => mine.contentWindow, readFromPane, heard)
    const say = (source: Window | null, origin = window.location.origin) => window.dispatchEvent(new MessageEvent('message', { data: from({ kind: 'focus' }), origin, source }))
    say(other.contentWindow)
    say(null)
    say(mine.contentWindow, 'https://evil.example')
    expect(heard).not.toHaveBeenCalled()
    say(mine.contentWindow)
    expect(heard).toHaveBeenCalledExactlyOnceWith({ kind: 'focus' })
    stop()
    say(mine.contentWindow)
    expect(heard).toHaveBeenCalledTimes(1)
  })

  it('goes to this address and to no other', () => {
    const page = { postMessage: vi.fn() }
    post(page as unknown as Window, { kind: 'focus' })
    expect(page.postMessage).toHaveBeenCalledWith({ from: 'sessionbay', kind: 'focus' }, window.location.origin)
  })
})
