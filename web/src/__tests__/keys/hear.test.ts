import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { hearInEditor, hearShortcuts, pauseShortcuts, type Hearing } from '@/lib/keys/hear'
import { NOTHING_CHANGED, setChanged, shownKeys } from '@/lib/keys/store'
import { leftToBrowser } from '@/hooks/useSidebarKey'

const stops: (() => void)[] = []
const hear = (...hearings: Hearing[]) => stops.push(hearShortcuts(hearings))

/** Presses a key, and says whether the browser was kept from its own use of it. */
function press(code: string, more: KeyboardEventInit = {}, at: EventTarget = document.body) {
  const event = new KeyboardEvent('keydown', { code, key: /^Key/.test(code) ? code.slice(3).toLowerCase() : code, cancelable: true, bubbles: true, ...more })
  at.dispatchEvent(event)
  return event.defaultPrevented
}
const cmd = { metaKey: true }
const onMac = () => vi.spyOn(navigator, 'platform', 'get').mockReturnValue('MacIntel')
const installed = () => vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === '(display-mode: standalone)', addEventListener() {}, removeEventListener() {} }))

function place(html: string) {
  document.body.innerHTML = html
  return document.body.querySelector('input')!
}

beforeEach(() => setChanged(NOTHING_CHANGED))
afterEach(() => {
  stops.splice(0).forEach((stop) => stop())
  document.body.replaceChildren()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('the shortcuts of a page', () => {
  it('act once while a key is held, and are the page’s where they would change nothing', () => {
    const act = vi.fn()
    let idle = false
    hear({ command: 'close', act, isIdle: () => idle })
    const keys = { altKey: true, shiftKey: true }
    expect(press('KeyW', keys)).toBe(true)
    expect(press('KeyW', { ...keys, repeat: true })).toBe(true)
    expect(act).toHaveBeenCalledTimes(1)
    idle = true
    expect(press('KeyW', keys)).toBe(false)
    expect(act).toHaveBeenCalledTimes(1)
  })

  it('take from a browser only what its tab can give, and in the installed app the rest', () => {
    onMac()
    const act = vi.fn()
    hear({ command: 'close', act })
    expect(press('KeyW', cmd)).toBe(false)
    expect(press('KeyX', { ...cmd, shiftKey: true })).toBe(true)
    expect(shownKeys('close')).toBe('⌘⇧X')
    installed()
    expect(press('KeyW', cmd)).toBe(true)
    expect(shownKeys('close')).toBe('⌘W')
    expect(act).toHaveBeenCalledTimes(2)
  })

  it('never let the browser close the window behind a dialog, nor act there', () => {
    onMac()
    installed()
    const act = vi.fn()
    let idle = false
    hear({ command: 'close', act, isIdle: () => idle }, { command: 'find', act })
    place('<div role="alertdialog"></div>')
    expect(press('KeyW', cmd)).toBe(true)
    expect(press('KeyW', { ...cmd, repeat: true })).toBe(true)
    expect(press('KeyF', cmd)).toBe(false)
    idle = true
    expect(press('KeyW', cmd)).toBe(false)
    expect(act).not.toHaveBeenCalled()
  })

  it('enlarge with the keys of the full screen while there is something to enlarge', () => {
    onMac()
    const [enlarge, fill] = [vi.fn(), vi.fn()]
    let alone = false
    hear({ command: 'full screen', act: fill }, { command: 'enlarge', act: enlarge, isIdle: () => alone })
    const keys = { ...cmd, shiftKey: true }
    press('Enter', keys)
    expect([enlarge.mock.calls.length, fill.mock.calls.length]).toEqual([1, 0])
    press('F11')
    expect(fill).toHaveBeenCalledTimes(1)
    alone = true
    press('Enter', keys)
    expect([enlarge.mock.calls.length, fill.mock.calls.length]).toEqual([1, 2])
    expect([shownKeys('full screen'), shownKeys('full screen', 'enlarge')]).toEqual(['⌘⇧↩', 'F11'])
  })

  it('leave to a terminal what its programs use', () => {
    const [palette, sidebar] = [vi.fn(), vi.fn()]
    hear({ command: 'palette', act: palette }, { command: 'sidebar', act: sidebar })
    const inside = place('<div data-terminal><input /></div>')
    expect(press('KeyK', { ctrlKey: true }, inside)).toBe(false)
    expect(press('F6', {}, inside)).toBe(false)
    expect(press('KeyK', { ctrlKey: true, shiftKey: true }, inside)).toBe(true)
    expect(press('KeyK', { ctrlKey: true, shiftKey: true })).toBe(false)
    expect(press('KeyK', { ctrlKey: true })).toBe(true)
    // A key that the user chose counts there too.
    setChanged({ mac: {}, other: { sidebar: ['F6'] } })
    expect(press('F6', {}, inside)).toBe(true)
    expect([palette, sidebar].map((one) => one.mock.calls.length)).toEqual([2, 1])
  })

  it('go by what the user chose, at once, also where another window did', () => {
    const act = vi.fn()
    hear({ command: 'split right', act })
    setChanged({ mac: {}, other: { 'split right': ['Mod+KeyJ'] } })
    expect(press('KeyD', { altKey: true, shiftKey: true })).toBe(false)
    expect(press('KeyJ', { ctrlKey: true })).toBe(true)
    window.dispatchEvent(new StorageEvent('storage', { key: 'sessionbay-keys', newValue: '{"other":{"split right":[]}}' }))
    expect(press('KeyJ', { ctrlKey: true })).toBe(false)
    expect(shownKeys('split right')).toBe('')
    window.dispatchEvent(new StorageEvent('storage', { key: 'sessionbay-keys', newValue: 'nonsense' }))
    expect(shownKeys('split right')).toBe('Alt+Shift+D')
  })

  it('wait for a composed character, for their place, and while keys are recorded', () => {
    const act = vi.fn()
    const box = place('<input />')
    hear({ command: 'send now', act, at: (target) => target === box })
    expect(press('Enter', { ctrlKey: true, isComposing: true }, box)).toBe(false)
    expect(press('Enter', { ctrlKey: true })).toBe(false)
    const resume = pauseShortcuts()
    expect(press('Enter', { ctrlKey: true }, box)).toBe(false)
    resume()
    expect(press('Enter', { ctrlKey: true }, box)).toBe(true)
    expect(act).toHaveBeenCalledTimes(1)
  })
})

describe('the shortcuts in VS Code', () => {
  it('are those that it leaves, and Cmd+W closes no window that has more in it', () => {
    onMac()
    installed()
    const frame = document.body.appendChild(document.createElement('iframe'))
    const editor = frame.contentWindow!
    const act = vi.fn()
    let alone = false
    hear({ command: 'close', act, isIdle: () => alone }, { command: 'left', act }, { command: 'palette', act })
    hearInEditor(editor)
    const inside = editor.document.body
    const heard = vi.fn()
    inside.addEventListener('keydown', (event) => heard(event.defaultPrevented))
    expect(press('KeyW', { ctrlKey: true, altKey: true }, inside)).toBe(true)
    expect(act).toHaveBeenCalledTimes(1)
    expect(heard).not.toHaveBeenCalled()
    expect(press('ArrowLeft', { ctrlKey: true, altKey: true }, inside)).toBe(false)
    expect(press('KeyK', cmd, inside)).toBe(false)
    // VS Code had the key first.
    heard.mockClear()
    expect(press('KeyW', cmd, inside)).toBe(true)
    expect(heard).toHaveBeenCalledWith(false)
    alone = true
    expect(press('KeyW', cmd, inside)).toBe(false)
    expect(act).toHaveBeenCalledTimes(1)
  })
})

describe('the page of the built-in Browser', () => {
  it('gets F6 for itself, which leads to its address bar, and no other key of the app', () => {
    const inPage = place('<input data-browser-input>')
    const act = vi.fn()
    hear({ command: 'sidebar', act, at: leftToBrowser }, { command: 'split right', act })
    expect(press('F6', {}, inPage)).toBe(false)
    expect(press('KeyD', {}, inPage)).toBe(false)
    expect(act).not.toHaveBeenCalled()
    expect(press('KeyD', { altKey: true, shiftKey: true }, inPage)).toBe(true)
    expect(press('F6')).toBe(true)
    expect(act).toHaveBeenCalledTimes(2)
  })

  it('has another key to the sidebar taken like any shortcut', () => {
    const inPage = place('<input data-browser-input>')
    setChanged({ mac: {}, other: { sidebar: ['F8'] } })
    const act = vi.fn()
    hear({ command: 'sidebar', act, at: leftToBrowser })
    expect(press('F8', {}, inPage)).toBe(true)
    expect(act).toHaveBeenCalledTimes(1)
  })
})
