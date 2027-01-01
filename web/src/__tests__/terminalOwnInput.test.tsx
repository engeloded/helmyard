import { Terminal } from '@xterm/xterm'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeProvider } from '../components/ui/theme-provider'
import { createOwnConnection, type OwnConnection, type OwnConnectionOptions } from '../components/advanced/own/ownConnection'
import { useTerminalView } from '../components/advanced/own/useTerminalView'
import { attachTerminalScroll } from '../components/advanced/terminalScroll'
import { useTerminalConnection } from '../components/advanced/useTerminalConnection'
import { KEYS_MAYBE_LOST } from '../components/advanced/terminalNotices'
import type { TerminalView } from '../api/types'

// The own view's terminal with a real xterm, and a daemon that is a fake socket.

vi.mock('@xterm/addon-fit', () => ({
  FitAddon: class {
    activate() {}
    dispose() {}
    fit() {}
    proposeDimensions() {
      return { cols: 40, rows: 10 }
    }
  },
}))
vi.mock('@xterm/addon-webgl', () => ({
  WebglAddon: class {
    activate() {}
    dispose() {}
    onContextLoss() {}
  },
}))

let sockets: FakeSocket[] = []
class FakeSocket {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 3
  readyState = 0
  binaryType = ''
  onopen: (() => void) | null = null
  onmessage: ((event: { data: unknown }) => void) | null = null
  onclose: ((event: { code: number }) => void) | null = null
  sent: (string | Uint8Array)[] = []
  constructor() {
    sockets.push(this)
  }
  send(data: string | Uint8Array) {
    this.sent.push(data)
  }
  close() {
    this.readyState = 3
  }
  open() {
    this.readyState = 1
    this.onopen?.()
  }
  fail() {
    this.readyState = 3
    this.onclose?.({ code: 1006 })
  }
  text(message: object) {
    this.onmessage?.({ data: JSON.stringify(message) })
  }
  binary(text: string) {
    this.onmessage?.({ data: new TextEncoder().encode(text).buffer })
  }
  snapshot(data: string, cols = 40, rows = 10) {
    this.text({ type: 'snapshot', cols, rows, all_history: true, bytes: new TextEncoder().encode(data).length })
    this.binary(data)
  }
  /** What the page typed and pasted, in the order the daemon gets it. */
  input(): string[] {
    return this.sent.flatMap((data) => {
      if (typeof data !== 'string') return [new TextDecoder().decode(data)]
      const message = JSON.parse(data) as { type: string; text?: string; submit?: boolean }
      return message.type === 'paste' ? [`${message.submit ? 'send' : 'paste'}:${message.text}`] : []
    })
  }
}

beforeEach(() => {
  sockets = []
  // jsdom draws nothing: xterm's canvases take what it paints and keep none of it.
  const context: object = new Proxy({}, { get: () => () => context, set: () => true })
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(context as never)
  vi.stubGlobal('WebSocket', FakeSocket)
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }))
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

/** Lets xterm parse what it was given. */
const settle = () => act(() => new Promise<void>((done) => setTimeout(done, 30)))

const text = (term: Terminal) =>
  Array.from({ length: term.buffer.active.length }, (_, n) => term.buffer.active.getLine(n)!.translateToString(true)).join('\n').trimEnd()

const nothing = () => {}
const wrapper = ({ children }: { children: ReactNode }) => <ThemeProvider>{children}</ThemeProvider>

async function connect() {
  const host = document.createElement('div')
  document.body.append(host)
  const notices = vi.fn()
  const doubts = vi.fn()
  const options = {
    onViewDoubt: doubts,
    isSearching: false,
    view: 'own' as const,
    onOldView: nothing,
    onMenu: nothing,
    onRedrawn: nothing,
    terminalRef: { current: host },
    connectUrl: 'ws://test/terminal',
    checkTerminal: async () => {},
    onNoTerminal: nothing,
    takesFocus: false,
    fontSize: 13,
    scrollback: 1000,
    onPasteRefused: nothing,
    onPhotos: nothing,
    onShowText: nothing,
    onNotice: notices,
    toggleFullscreenRef: { current: null },
    jumps: { go: { current: null }, changed: 0, canGo: { current: null }, keys: { canGo: () => false, go: () => {} }, list: () => [], attach: () => ({ list: () => [], keep: () => () => {}, dispose: nothing }) },
    search: { queryRef: { current: '' }, preferencesRef: { current: { caseSensitive: false, regex: false, wholeWord: false } }, inputRef: { current: null }, onMatches: nothing },
  }
  const hook = renderHook(() => useTerminalConnection(options), { wrapper })
  const socket = sockets[0]
  await act(async () => socket.open())
  await act(async () => socket.snapshot('\x1bc$ '))
  await settle()
  return { hook, socket, notices, doubts, term: () => hook.result.current.xtermRef.current! }
}

describe('pause in the own view', () => {
  it('writes what waited when the output is resumed', async () => {
    const { hook, socket, term } = await connect()
    await act(async () => hook.result.current.toggleOutputPause())
    await act(async () => socket.binary('while paused'))
    await settle()
    expect(text(term())).toBe('$')
    await act(async () => hook.result.current.toggleOutputPause())
    await settle()
    expect(text(term())).toBe('$ while paused')
  })
})

describe('a message of several lines', () => {
  const delivery = () => ({ onArrived: vi.fn(), onLost: vi.fn() })

  it('goes as one paste whose Enter the daemon presses, into the pane that it pasted into', async () => {
    const { hook, socket, term } = await connect()
    const sent = delivery()
    act(() => {
      hook.result.current.sendMessage('one\ntwo', sent)
      hook.result.current.sendKeys('\x1b')
      term().input('x')
    })
    expect(socket.input()).toEqual(['send:one\ntwo', '\x1b', 'x'])
    expect(sent.onArrived).not.toHaveBeenCalled()
    act(() => socket.text({ type: 'pong' }))
    expect(sent.onArrived).toHaveBeenCalledOnce()
  })

  it('tells of lost messages the last one first', async () => {
    const { hook, socket } = await connect()
    const lost: string[] = []
    const named = (name: string) => ({ onArrived: vi.fn(), onLost: () => lost.push(name) })
    act(() => {
      hook.result.current.sendMessage('a\nb', named('first'))
      hook.result.current.sendLine('c', named('second'))
      hook.result.current.sendMessage('d\ne', named('third'))
      socket.fail()
    })
    expect(lost).toEqual(['third', 'second', 'first'])
  })
})

describe('input that may not have arrived', () => {
  it('is warned of after a paste', async () => {
    const { hook, socket, notices } = await connect()
    act(() => hook.result.current.copyPasteRef.current!.paste('pasted'))
    act(() => socket.fail())
    expect(notices).toHaveBeenCalledWith(KEYS_MAYBE_LOST)
  })

  it('is warned of also when a snapshot came after it', async () => {
    const { hook, socket, notices } = await connect()
    act(() => hook.result.current.sendKeys('\r'))
    await act(async () => socket.snapshot('\x1bc$ '))
    act(() => socket.fail())
    expect(notices).toHaveBeenCalledWith(KEYS_MAYBE_LOST)
  })

  it('is not warned of once the daemon has answered for it', async () => {
    const { hook, socket, notices } = await connect()
    act(() => {
      hook.result.current.sendKeys('a')
      hook.result.current.sendKeys('b')
    })
    // One ping for what was sent by then, and one more for what came since.
    act(() => socket.text({ type: 'pong' }))
    act(() => socket.text({ type: 'pong' }))
    act(() => socket.fail())
    expect(notices).not.toHaveBeenCalled()
  })
})

describe('the keys of the phone with a selection', () => {
  it('sends Escape and ends the selection', async () => {
    const { hook, socket, term } = await connect()
    act(() => hook.result.current.copyPasteRef.current!.selectAll())
    expect(term().hasSelection()).toBe(true)
    act(() => hook.result.current.sendKeys('\x1b'))
    expect(term().hasSelection()).toBe(false)
    expect(socket.input()).toEqual(['\x1b'])
  })
})

describe('a snapshot that ends in the middle of a sequence', () => {
  async function replay(data: string, rest: string) {
    const term = new Terminal({ cols: 40, rows: 10, allowProposedApi: true })
    const none = () => {}
    const connection = createOwnConnection({
      term,
      connectUrl: 'ws://test/terminal',
      size: () => ({ cols: 40, rows: 10 }),
      findRefusal: async () => null,
      isHeld: () => false,
      isFrozen: () => false,
      onState: none, onOpen: none, onRefused: none, onInputLost: none, onOldView: none,
      onHeld: none, onReplacing: none, onReplaced: none, onReading: none,
    } satisfies OwnConnectionOptions)
    connection.link.connect()
    sockets[0].open()
    sockets[0].snapshot(data)
    sockets[0].binary(rest)
    await settle()
    const shown = text(term)
    const cell = term.buffer.active.getLine(0)!.getCell(0)!
    const colour = cell.isFgDefault() ? null : cell.getFgColor()
    connection.dispose()
    term.dispose()
    return { shown, colour }
  }

  it('is completed by the output that follows', async () => {
    expect(await replay('\x1bc\x1b[31', 'mred')).toEqual({ shown: 'red', colour: 1 })
  })

  it.each([
    ['an ESC alone', '\x1bc\x1b', '[31mred'],
    ['a title', '\x1bc\x1b[31m\x1b]0;a tit', 'le\x07red'],
    ['a title with half of its end', '\x1bc\x1b[31m\x1b]0;title\x1b', '\\red'],
    ['a charset', '\x1bc\x1b[31m\x1b(', 'Bred'],
  ])('also for %s', async (_, data, rest) => {
    expect(await replay(data, rest)).toEqual({ shown: 'red', colour: 1 })
  })
})

describe('a reader who moves while the terminal is drawn anew', () => {
  const lines = (count: number) => `\x1bc${Array.from({ length: count }, (_, n) => `line ${n + 1}`).join('\r\n')}`

  /** The listeners for typed keys, which a terminal that is not on a page never calls itself. */
  const typing: (() => void)[] = []

  /** A terminal that has 100 lines, is scrolled to `from`, and is drawn anew with the same text.
   *  `move` runs at one moment of that: before the reset, or once all of the text is written. */
  async function redrawn(from: number | null, when: 'before' | 'after', move: (term: Terminal, connection: OwnConnection) => void) {
    const term = new Terminal({ cols: 40, rows: 10, allowProposedApi: true })
    Object.defineProperty(term, 'onKey', {
      value: (listener: () => void) => {
        typing.push(listener)
        return { dispose: () => typing.splice(typing.indexOf(listener), 1) }
      },
    })
    // What the gestures are heard on, which an opened terminal has.
    Object.defineProperty(term, 'element', { value: document.createElement('div') })
    const connection = createOwnConnection({
      term,
      connectUrl: 'ws://test/terminal',
      size: () => ({ cols: 40, rows: 10 }),
      findRefusal: async () => null,
      isHeld: () => false,
      isFrozen: () => false,
      onState: nothing, onOpen: nothing, onRefused: nothing, onInputLost: nothing, onOldView: nothing,
      onHeld: nothing, onReplacing: nothing, onReplaced: nothing, onReading: nothing,
    } satisfies OwnConnectionOptions)
    connection.link.connect()
    sockets[0].open()
    sockets[0].snapshot(lines(100))
    await settle()
    if (from !== null) term.scrollToLine(from)
    const write = term.write.bind(term)
    term.write = (data, done) => {
      // The reset goes first, and the end of the synchronized output after all of the text.
      if (when === 'before' && data.length === 2) move(term, connection)
      if (when === 'after' && data === '\x1b[?2026l') write('', () => move(term, connection))
      write(data, done)
    }
    sockets[0].snapshot(lines(100))
    await settle()
    const top = term.buffer.active.getLine(term.buffer.active.viewportY)!.translateToString(true)
    connection.dispose()
    term.dispose()
    return top
  }

  it.each(['before', 'after'] as const)('stays at the top that they scrolled to, %s the reset', async (when) => {
    expect(await redrawn(null, when, (term) => term.scrollToLine(0))).toBe('line 1')
  })

  it('stays as far up as they scrolled from the end', async () => {
    expect(await redrawn(null, 'after', (term) => term.scrollLines(-20))).toBe('line 71')
  })

  it('goes on from the line that they had', async () => {
    expect(await redrawn(50, 'after', (term) => term.scrollLines(-5))).toBe('line 46')
  })

  it.each(['before', 'after'] as const)('stays at the end that they went to, %s the reset', async (when) => {
    expect(await redrawn(50, when, (term) => term.scrollToBottom())).toBe('line 91')
  })

  const swipe = (element: HTMLElement) => {
    for (const [type, clientY] of [['touchstart', 300], ['touchmove', 200]] as const) {
      element.dispatchEvent(Object.assign(new Event(type), { touches: [{ clientY }] }))
    }
  }

  it.each([
    ['a wheel turned down', (element: HTMLElement) => element.dispatchEvent(new WheelEvent('wheel', { deltaY: 100 }))],
    ['a finger swiped up', swipe],
    ['text from an input method', (element: HTMLElement) => element.dispatchEvent(new Event('compositionend'))],
  ])('stays at the end after %s', async (_, gesture) => {
    expect(await redrawn(50, 'after', (term) => gesture(term.element!))).toBe('line 91')
  })

  it('stays at the end that they scrolled back to', async () => {
    const top = await redrawn(50, 'after', (term) => {
      term.scrollLines(-5)
      term.scrollLines(5)
    })
    expect(top).toBe('line 91')
  })

  it('stays at the end where they typed', async () => {
    const top = await redrawn(50, 'after', () => typing.forEach((typed) => typed()))
    expect(top).toBe('line 91')
  })

  it('has what waits for the drawing done once it is there', async () => {
    let waited = false
    const top = await redrawn(null, 'after', (term, connection) => {
      waited = connection.whenDrawn(() => term.scrollToLine(30))
    })
    expect(waited).toBe(true)
    expect(top).toBe('line 31')
  })
})

describe('the view, when the terminal cannot connect', () => {
  it('asks again which views there are, and takes tmux’s where the own one is gone', async () => {
    let views: TerminalView[] = ['own', 'tmux']
    let fails = false
    const getViews = async () => {
      if (fails) throw new Error('down')
      return views
    }
    const hook = renderHook(() => useTerminalView({ connectUrl: 'ws://test/a', getViews }))
    await settle()
    expect(hook.result.current.view).toBe('own')
    fails = true
    await act(async () => hook.result.current.askAgain())
    expect(hook.result.current.view).toBe('own')
    fails = false
    views = ['tmux']
    await act(async () => hook.result.current.askAgain())
    expect(hook.result.current.view).toBe('tmux')
  })
})

describe('the own view, when a socket is refused for no reason that the daemon gives', () => {
  it('has the views asked for again', async () => {
    const { socket, doubts } = await connect()
    vi.useFakeTimers()
    act(() => socket.fail())
    expect(doubts).not.toHaveBeenCalled()
    await act(async () => void (await vi.advanceTimersByTimeAsync(1000)))
    await act(async () => sockets[1].fail())
    expect(doubts).toHaveBeenCalledOnce()
  })
})

describe('wheel reports', () => {
  async function wheelled(modes: string, ownsHistory: boolean, at = { x: 5, y: 5 }) {
    const term = new Terminal({ cols: 250, rows: 10, allowProposedApi: true })
    const host = document.createElement('div')
    const screen = document.createElement('div')
    screen.className = 'xterm-screen'
    screen.getBoundingClientRect = () => new DOMRect(0, 0, 2500, 200)
    host.append(screen)
    const typed: string[] = []
    const bytes: number[][] = []
    term.onData((data) => typed.push(data))
    const dispose = attachTerminalScroll(host, term, { ownsHistory, sendBytes: (data) => bytes.push([...data]) })
    await new Promise<void>((done) => term.write(modes, done))
    screen.dispatchEvent(new WheelEvent('wheel', { deltaY: 20, clientX: at.x, clientY: at.y, bubbles: true, cancelable: true }))
    await settle()
    dispose()
    term.dispose()
    return { typed, bytes }
  }

  it('are in the old encoding for a program that did not ask for SGR, as bytes', async () => {
    const { typed, bytes } = await wheelled('\x1b[?1000h', true, { x: 1505, y: 45 })
    expect(typed).toEqual([])
    expect(bytes).toEqual([[0x1b, 0x5b, 0x4d, 32 + 65, 32 + 151, 32 + 3]])
  })

  it('are not sent past the last column that the old encoding can name', async () => {
    expect((await wheelled('\x1b[?1000h', true, { x: 2235, y: 45 })).bytes).toEqual([])
    expect((await wheelled('\x1b[?1000h', true, { x: 2225, y: 45 })).bytes).toHaveLength(1)
  })

  it('are SGR for one that did, until it is reset', async () => {
    expect((await wheelled('\x1b[?1000h\x1b[?1006h', true)).typed).toEqual(['\x1b[<65;1;1M'])
    expect((await wheelled('\x1b[?1006h\x1bc\x1b[?1000h', true)).bytes).toHaveLength(1)
  })

  it('name the last row in the own view, and keep off tmux’s status row in its view', async () => {
    const at = { x: 5, y: 195 }
    expect((await wheelled('\x1b[?1000h\x1b[?1006h', true, at)).typed).toEqual(['\x1b[<65;1;10M'])
    expect((await wheelled('\x1b[?1000h\x1b[?1006h', false, at)).typed).toEqual(['\x1b[<65;1;9M'])
  })
})
